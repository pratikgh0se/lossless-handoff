package cli

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// rereadLedger reads a ledger once more after the delta parsed it. A test
// changes it to stand in for a 0.25 write during the read.
var rereadLedger = os.ReadFile

// deltaLine names one line of one ledger; ID is set where it has an entry.
type deltaLine struct {
	Key   string `json:"key"`
	OldID string `json:"old_id"`
	ID    string `json:"id,omitempty"`
}

// deltaOutput is the output of `pa migrate run --delta`.
type deltaOutput struct {
	Status      string         `json:"status"`
	Ledgers     []ledgerResult `json:"ledgers"`
	NewRules    []string       `json:"new_rules"`
	NumberTaken []deltaLine    `json:"number_taken"`
	Changed     int            `json:"changed"` // the count of changed lines that the delta leaves as they are
	Gone        []deltaLine    `json:"gone"`
}

// migrateDelta is `pa migrate run --delta [--plan <sha>]` (12.5): the lines of
// each imported ledger that have no import become new entries. The latch
// migrate_done does not stop it. A ledger with no import is imported only when
// the plan sha is given.
func (a *app) migrateDelta(sha string) error {
	out, err := a.runDelta(sha)
	if err != nil {
		return err
	}
	return a.printJSON(out)
}

// runDelta is the delta without its output; only a refusal prints.
func (a *app) runDelta(sha string) (out deltaOutput, err error) {
	runs, records, err := a.finishedRuns()
	if err != nil {
		return out, err
	}
	if runs == 0 {
		return out, a.refuse("wrong_stage", nil)
	}
	from, err := resolveFrom("")
	if err != nil {
		return out, err
	}
	prefixes, err := importedLedgers(records)
	if err != nil {
		return out, err
	}
	order, missing, unimported, err := a.deltaOrder(sha, from, prefixes)
	if err != nil {
		return out, err
	}
	var backups map[string]any
	if len(unimported) > 0 {
		if backups, err = a.runBackups(filepath.Dir(from)); err != nil {
			return out, err
		}
	}
	out = deltaOutput{Status: "applied", Ledgers: []ledgerResult{}, NewRules: []string{},
		NumberTaken: []deltaLine{}, Gone: []deltaLine{}}
	var first []ledgerResult // the ledgers that got their first import
	for _, in := range append(order, missing...) {
		isNew := prefixes[in.planned.Key] == ""
		res, err := a.deltaLedger(in, isNew, &out)
		if err != nil {
			return out, err
		}
		out.Ledgers = append(out.Ledgers, res)
		if isNew && res.Status == "imported" {
			first = append(first, res)
		}
	}
	if len(first) > 0 {
		if err := a.recordRun(sha, from, backups, first); err != nil {
			return out, err
		}
	}
	a.logLedgers(out.Ledgers)
	return out, nil
}

// deltaOrder reads the ledgers of a delta before the first write: order holds
// the imported ones and then, with a plan sha, the new ones of that plan.
func (a *app) deltaOrder(sha, from string, prefixes map[string]string) (order, missing []ledgerImport,
	unimported []*ledger, err error) {
	if sha != "" {
		if unimported, err = a.newInPlan(sha, from, prefixes); err != nil {
			return nil, nil, nil, err
		}
	}
	present, missing, err := importedFiles(from, prefixes)
	if err != nil {
		return nil, nil, nil, err
	}
	present.Ledgers = append(present.Ledgers, unimported...)
	if order, err = a.steadyOrder(present, from); err != nil {
		return nil, nil, nil, err
	}
	// The imported ledgers first, so that their new lines keep their numbers.
	slices.SortStableFunc(order, func(x, y ledgerImport) int {
		return btoi(prefixes[x.planned.Key] == "") - btoi(prefixes[y.planned.Key] == "")
	})
	return order, missing, unimported, nil
}

// importedFiles splits the imported ledgers into those with a file and those
// whose file is gone. A gone one is read as one with no line.
func importedFiles(from string, prefixes map[string]string) (present plan, missing []ledgerImport, err error) {
	for _, key := range slices.Sorted(maps.Keys(prefixes)) {
		l := &ledger{Key: key, Prefix: prefixes[key], Included: true}
		if info, err := os.Stat(filepath.Join(from, key, "decisions.md")); errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, ledgerImport{planned: l, fresh: &ledger{}})
		} else if err != nil {
			return present, nil, err
		} else if !info.Mode().IsRegular() { // a read of a pipe blocks
			return present, nil, fmt.Errorf("the ledger %s is no regular file", filepath.Join(from, key, "decisions.md"))
		} else {
			present.Ledgers = append(present.Ledgers, l)
		}
	}
	return present, missing, nil
}

// importedLedgers maps the key of each imported ledger to the prefix of its
// project.
func importedLedgers(records []json.RawMessage) (map[string]string, error) {
	prefixes := map[string]string{}
	for _, raw := range records {
		var r ledgerResult
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		if r.Status == "imported" {
			// The key is joined to the --from folder.
			if r.Key == "." || r.Key == ".." || r.Key != filepath.Base(r.Key) || r.Key == "/" {
				return nil, fmt.Errorf("run.json: the ledger key %q is not a folder name", r.Key)
			}
			prefixes[r.Key] = r.Prefix
		}
	}
	return prefixes, nil
}

// steadyOrder is importOrder over ledgers that did not change during the read.
// A change gives two more reads, then ledger_busy.
func (a *app) steadyOrder(p plan, from string) ([]ledgerImport, error) {
	for try := 0; ; try++ {
		order, err := a.importOrder(p, from)
		if err != nil {
			return nil, err
		}
		steady := true
		for _, in := range order {
			data, err := rereadLedger(filepath.Join(from, in.planned.Key, "decisions.md"))
			if err != nil {
				return nil, err
			}
			steady = steady && fmt.Sprintf("%x", sha256.Sum256(data)) == in.fresh.SHA
		}
		if steady {
			return order, nil
		}
		if try == 2 {
			return nil, a.refuse("ledger_busy", nil)
		}
	}
}

// deltaLedger writes the lines of one ledger that have no import, and adds what
// it finds to out. The counts of the result are those of the new lines, but for
// lines, parsed, unparsed and duplicates, which are those of the file. A ledger
// with isNew gets its first import, by the rules of 12.5.
func (a *app) deltaLedger(in ledgerImport, isNew bool, out *deltaOutput) (ledgerResult, error) {
	key, fresh := in.planned.Key, in.fresh
	res := ledgerResult{Key: key, Prefix: in.planned.Prefix, Status: "imported", SHA: fresh.SHA, Lines: fresh.lines}
	if isNew && fresh.root == "" {
		res.Status = "no_root"
		return res, nil
	}
	proj, err := a.deltaProject(in, isNew)
	if err != nil {
		return res, err
	}
	res.Prefix = proj.Prefix
	db, err := a.openImport(proj)
	if err != nil {
		return res, err
	}
	defer db.Close()

	added, changed, err := compareLines(db, key, fresh, out)
	if err != nil {
		return res, err
	}
	only := *fresh
	only.accepted, only.parsed = added, fresh.parsed-(len(fresh.accepted)-len(added))
	rows := a.rowsOf(proj, key, &only, &res)
	res.Parsed, res.Imported = fresh.parsed, len(rows)
	if len(rows)+len(changed) == 0 && !isNew {
		return res, nil
	}
	// Before the first entry, as in the first import.
	if err := store.RaiseFloor(db, in.floor); err != nil {
		return res, err
	}
	if err := numberRawLines(db, key, rows); err != nil {
		return res, err
	}
	second, err := secondLedger(db, key, isNew)
	if err != nil {
		return res, err
	}
	if err := writeBatches(db, key, rows, second); err != nil {
		return res, err
	}
	if res.NoLink, err = writeLinks(db, key, rows); err != nil {
		return res, err
	}
	listNewRows(out, proj.Prefix, key, rows)
	// After the new lines, so that a new number takes none of theirs.
	return res, a.deltaAllChanged(db, proj, changed, out)
}

// deltaProject is the project of a ledger. That of a new one is registered,
// unless a hook did so already.
func (a *app) deltaProject(in ledgerImport, isNew bool) (store.Project, error) {
	if isNew {
		return a.registerProject(in.root, in.planned.Prefix)
	}
	return a.projectOf(in.planned.Prefix)
}

// secondLedger reports a new ledger whose project file holds the import of
// another one: it gets new numbers (12.5).
func secondLedger(db *sql.DB, key string, isNew bool) (second bool, err error) {
	if !isNew {
		return false, nil
	}
	err = db.QueryRow("SELECT EXISTS (SELECT 1 FROM import_map WHERE ledger_key <> ?)", key).Scan(&second)
	return second, err
}

// listNewRows adds to out the new rules and the lines that got another number.
func listNewRows(out *deltaOutput, prefix, key string, rows []entryRow) {
	for _, r := range rows {
		if r.kind == "rule" {
			out.NewRules = append(out.NewRules, r.id)
		}
		if r.id != fmt.Sprintf("%s-D%d", prefix, r.num) {
			out.NumberTaken = append(out.NumberTaken, deltaLine{key, fmt.Sprintf("D%d", r.num), r.id})
		}
	}
}

// deltaAllChanged applies the changed lines of one ledger and adds to out those
// that stay and the new rules.
func (a *app) deltaAllChanged(db *sql.DB, proj store.Project, changed []changedLine, out *deltaOutput) error {
	for _, c := range changed {
		made, left, err := a.deltaChanged(db, proj, c)
		if err != nil {
			return err
		}
		if left {
			out.Changed++
		}
		if made.kind == "rule" {
			out.NewRules = append(out.NewRules, made.id)
		}
	}
	return nil
}

// changedLine is a known line whose hash is not the seen one.
type changedLine struct {
	deltaLine
	line fileLine
	seen string // the hash that the read found
}

// compareLines returns the lines of fresh with no import and those with another
// hash than the seen one. It lists in out the imported lines that are gone.
func compareLines(db *sql.DB, key string, fresh *ledger, out *deltaOutput) (added []fileLine, changed []changedLine, err error) {
	rows, err := db.Query(`SELECT m.old_id, m.new_id, COALESCE(s.line_sha, '') FROM import_map m
		LEFT JOIN import_seen s ON s.ledger_key = m.ledger_key AND s.old_id = m.old_id
		WHERE m.ledger_key = ? ORDER BY CAST(substr(m.old_id, 2) AS INTEGER)`, key)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var known []deltaLine
	seen := map[string]string{}
	for rows.Next() {
		l, sha := deltaLine{Key: key}, ""
		if err := rows.Scan(&l.OldID, &l.ID, &sha); err != nil {
			return nil, nil, err
		}
		known = append(known, l)
		seen[l.OldID] = sha
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	inFile := map[string]bool{}
	for _, line := range fresh.accepted {
		old := fmt.Sprintf("D%d", line.num)
		inFile[old] = true
		sha, ok := seen[old]
		if !ok {
			added = append(added, line)
		} else if sha != lineSHA(owner.Mask(line.raw)) {
			i := slices.IndexFunc(known, func(l deltaLine) bool { return l.OldID == old })
			changed = append(changed, changedLine{known[i], line, sha})
		}
	}
	for _, l := range known {
		if !inFile[l.OldID] {
			out.Gone = append(out.Gone, l)
		}
	}
	return added, changed, nil
}

// numberRawLines gives each cut row the next free line_no of its ledger in
// import_lines: after the first import it is a running number (12.5).
func numberRawLines(db *sql.DB, key string, rows []entryRow) error {
	var last int
	if err := db.QueryRow("SELECT COALESCE(MAX(line_no), 0) FROM import_lines WHERE ledger = ?", key).Scan(&last); err != nil {
		return err
	}
	for i := range rows {
		if rows[i].cut {
			last++
			rows[i].line = last
		}
	}
	return nil
}

// projectOf is the registered project with this prefix.
func (a *app) projectOf(prefix string) (store.Project, error) {
	rows, err := query(store.Path(a.home, "common"),
		"SELECT id, root, name, project_key FROM projects WHERE prefix = ?", prefix)
	if err != nil {
		return store.Project{}, err
	}
	if len(rows) != 1 {
		return store.Project{}, fmt.Errorf("no project for the imported prefix %s", prefix)
	}
	r := rows[0]
	return store.Project{ID: r["id"].(int64), Prefix: prefix, Root: fmt.Sprint(r["root"]),
		Name: fmt.Sprint(r["name"]), Key: fmt.Sprint(r["project_key"])}, nil
}

// deltaChanged applies one changed line (12.5) in one write transaction. made is
// the new entry, if it made one. left is true when it does nothing, so that a
// later run sees the line again.
func (a *app) deltaChanged(db *sql.DB, proj store.Project, c changedLine) (made entryRow, left bool, err error) {
	row, ok := a.entryOf(proj, c.Key, c.line)
	if !ok {
		return made, true, nil // no text is left after the mapping
	}
	tx, err := db.Begin()
	if err != nil {
		return made, false, err
	}
	defer tx.Rollback()
	var mapped, sha string
	if err := tx.QueryRow(`SELECT m.new_id, COALESCE(s.line_sha, '') FROM import_map m LEFT JOIN import_seen s
		ON s.ledger_key = m.ledger_key AND s.old_id = m.old_id WHERE m.ledger_key = ? AND m.old_id = ?`,
		c.Key, c.OldID).Scan(&mapped, &sha); err != nil || sha == lineSHA(row.raw) { // another run did it
		return made, false, err
	}
	// Another run stored another line since the read: do not put old text back.
	if sha != c.seen {
		return made, true, nil
	}
	old, err := a.mappedOf(proj, mapped)
	if err != nil {
		return made, false, err
	}
	made, left, logs, err := a.applyChanged(tx, proj, c, row, old)
	if err != nil || left {
		return entryRow{}, left, err
	}
	if err := tx.Commit(); err != nil {
		return entryRow{}, false, err
	}
	for _, log := range logs {
		log()
	}
	return made, false, nil
}

// applyChanged writes in tx what the changed line causes on old, the entry that
// stands for it. After left the caller keeps none of the writes. logs writes the
// events after the commit.
func (a *app) applyChanged(tx *sql.Tx, proj store.Project, c changedLine, row entryRow,
	old mappedEntry) (made entryRow, left bool, logs []func(), err error) {
	form, at := formOf(row.statusSource), a.clock().Format(logx.TimeFormat)
	sameText := old.reads(row)
	raw := true // the raw line of a new entry is kept only when it was cut
	switch {
	case sameText && form == formOf(old.source):
	case old.id == "": // no entry stands for the line
		return made, true, nil, nil
	case form != "act" && (old.acted || form != formOf(old.source)):
		if !old.acted {
			err = archiveEntry(tx, old, row.statusSource, at)
		}
		if err == nil {
			logs, left, err = a.askEnded(tx, proj, old)
		}
	case !sameText:
		if made, err = replaceEntry(tx, c, row, old, at); err == nil {
			logs, err = a.askNew(tx, made.id)
		}
		raw = row.cut
	default: // only the form differs, and the line is active again
		return made, true, nil, nil
	}
	if err != nil || left {
		return made, left, nil, err
	}
	released, err := a.releaseHeld(tx, proj, old.id, successor(old, made), at)
	if err == nil {
		err = seeLine(tx, c, row.raw, raw)
	}
	return made, false, append(logs, released...), err
}

// successor is made when its write archived old, else no entry: an old entry
// with an owner act, or an ended one, was not archived.
func successor(old mappedEntry, made entryRow) entryRow {
	if old.acted || old.status != "active" && old.status != "proposed" {
		return entryRow{}
	}
	return made
}

// releaseHeld is 4.10 Moot and 3.1 for each entry whose conflict with old was
// closed by the archive of old: its question becomes moot, then it gets a new
// question, else its hold ends. next is the entry that takes the place of old,
// or no entry. A held entry that contradicts it gets a new conflict (12.5).
// logs writes the events after the commit.
func (a *app) releaseHeld(tx *sql.Tx, proj store.Project, old string, next entryRow, at string) (logs []func(), err error) {
	// A held distiller entry can wait with no question (4.8).
	rows, err := store.Rows(tx, `SELECT q.id, c.close_source, c.new_id, e.text FROM conflicts c
		JOIN entries e ON e.id = c.new_id LEFT JOIN questions q ON q.conflict_id = c.id AND q.status = 'pending'
		WHERE c.status = 'moot' AND c.old_id = ?1
		AND (q.id IS NOT NULL OR c.closed_at = ?2 AND e.status = 'proposed' AND e.hold = 1)`, old, at)
	if err != nil {
		return nil, err
	}
	next = testedAgainst(proj, next)
	for _, r := range rows {
		var q *asked
		if r["id"] != nil {
			if q, err = a.mootHeld(tx, proj, r, at); err != nil {
				return nil, err
			}
			if q.state != "proposed" || q.hold != 1 {
				continue
			}
		}
		con, opened, err := openHeld(tx, proj, q, r, next, at)
		if err != nil {
			return nil, err
		}
		if con != nil {
			logs = append(logs, func() { a.logEvent("conflict_open", opened) })
		}
		if q == nil {
			continue // deferredQuestions asks later
		}
		event, fields, err := a.askHeld(tx, proj, q, con, at)
		if err != nil {
			return nil, err
		}
		logs = append(logs, func() { a.logEvent(event, fields) })
	}
	return logs, nil
}

// testedAgainst is next, when the held entries of the file of proj are compared
// with it: a rule or decision that is active or proposed. A held entry of the
// common file is not tested: its all question stays (12.5).
func testedAgainst(proj store.Project, next entryRow) entryRow {
	if proj.Key == "common" || next.kind != "rule" && next.kind != "decision" ||
		next.status != "active" && next.status != "proposed" {
		return entryRow{}
	}
	return next
}

// mootHeld makes the question of a closed conflict moot and reads it.
func (a *app) mootHeld(tx *sql.Tx, proj store.Project, r map[string]any, at string) (*asked, error) {
	if _, err := tx.Exec("UPDATE questions SET status = 'moot', answered_at = ?, answer_source = ? WHERE id = ?",
		at, r["close_source"], r["id"]); err != nil {
		return nil, err
	}
	return readQuestion(store.Path(a.home, proj.Key), r["id"])
}

// openHeld runs the detected test of 4.6 between the held entry of r, as the new
// side, and next. On a hit it stores the conflict; opened is its log line.
func openHeld(tx *sql.Tx, proj store.Project, q *asked, r map[string]any, next entryRow, at string) (
	con *conflict, opened map[string]any, err error) {
	if next.id == "" {
		return nil, nil, nil
	}
	held := fmt.Sprint(r["text"])
	mine, theirs := textrules.Tokens(held), textrules.Tokens(next.text)
	why := textrules.Contradiction(mine, textrules.Negative(held), theirs, textrules.Negative(next.text))
	if why == "" {
		return nil, nil, nil
	}
	var n int64
	if err := tx.QueryRow("SELECT COALESCE(MAX(CAST(substr(id, 2) AS INTEGER)), 0) + 1 FROM conflicts").Scan(&n); err != nil {
		return nil, nil, err
	}
	con = &conflict{ID: fmt.Sprintf("C%d", n), With: next.id, Type: "contradiction",
		OldText: owner.Deliver(next.text), OldWhy: owner.Deliver(next.why)}
	score := textrules.Jaccard(mine, theirs)
	if _, err := tx.Exec(`INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES (?, ?, ?, ?, ?, ?, 'open', ?)`, con.ID, r["new_id"], next.id, con.Type, score, why, at); err != nil {
		return nil, nil, err
	}
	var chain any
	if q != nil {
		chain = q.chain
	}
	return con, map[string]any{"chain": chain, "project": proj.Prefix, "conflict_id": con.ID,
		"new_id": r["new_id"], "old_id": next.id, "type": con.Type, "reason": why, "score": score}, nil
}

// askHeld asks the held entry of the moot question q for con and the reasons
// that stay, else it ends its hold. It gives the log event of what it did.
func (a *app) askHeld(tx *sql.Tx, proj store.Project, q *asked, con *conflict, at string) (
	event string, fields map[string]any, err error) {
	var flags []string
	if slices.Contains(q.reasons, "flag") {
		flags = []string{"flag"}
	}
	common := q.path == store.Path(a.home, "common")
	reasons := openReasons(con != nil, q.priority, common, flags)
	if len(reasons) == 0 {
		_, err = tx.Exec(`UPDATE entries SET hold = 0, changed_at = ?, changed_chain = 'migration',
			status_source = 'code', content_hash = ? WHERE id = ?`, at,
			store.ContentHash(q.kind, q.body, q.why, q.priority, q.state, 0, q.rev), q.entryID)
		return "status", map[string]any{"chain": q.chain, "project": proj.Prefix, "id": q.entryID,
			"field": "hold", "from": 1, "to": 0, "actor": "code", "source": "code"}, err
	}
	p, err := a.storedParts(q, len(flags) > 0)
	if err != nil {
		return "", nil, err
	}
	var conflictID any
	if con != nil {
		p.conflict, conflictID = con, con.ID
	}
	taken, err := a.askedBefore("")
	if err != nil {
		return "", nil, err
	}
	own, err := questionsOf(tx) // with those of this transaction
	if err != nil {
		return "", nil, err
	}
	taken.add(own)
	next := &question{ID: store.ULIDAfter(a.now, taken.newest), Tag: newTag(taken.tags), Reasons: reasons}
	next.Text, next.Options, next.Strict = p.build(reasons, next.Tag)
	if err := insertQuestion(tx, next, q.entryID, conflictID, q.chain, at); err != nil {
		return "", nil, err
	}
	return "question", map[string]any{"chain": q.chain, "project": proj.Prefix,
		"question_id": next.ID, "entry_id": q.entryID, "reasons": next.Reasons}, nil
}

// formOf is the 12.3 form that an import status_source stands for.
func formOf(source string) string {
	switch {
	case source == "import:superseded":
		return "sup"
	case strings.HasPrefix(source, "import:resolved:"):
		return "res"
	}
	return "act"
}

// mappedEntry is the entry that stands for a ledger line. acted is true when the
// owner acted on it.
type mappedEntry struct {
	id, kind, text, why, priority, status, source string
	rev                                           int
	acted                                         bool
}

// reads reports the same kind, text and why as those of the line.
func (e mappedEntry) reads(r entryRow) bool {
	return e.kind == r.kind && e.text == r.text && e.why == r.why
}

// waitingLink is the source of the replaces link from the new entry of a changed
// line to one that the owner acted on. The review answer of the new entry
// archives one of the two.
const waitingLink = store.WaitingLink

// mappedOf follows replaces and moved_to from id. The links of the import and of
// the delta are not followed: a sup line links 2 lines, and each keeps its own entry. An
// entry that left the file of proj counts as acted on.
func (a *app) mappedOf(proj store.Project, id string) (e mappedEntry, err error) {
	for seen := map[string]bool{}; !seen[id]; {
		seen[id] = true
		next, err := a.queryAll(`SELECT e.id, e.created_at FROM links l JOIN entries e ON e.id = l.from_id
			WHERE l.type = 'replaces' AND l.source NOT GLOB 'migration*' AND l.to_id = ?1
			UNION ALL SELECT moved_to, '' FROM entries WHERE id = ?1 AND moved_to IS NOT NULL`, id)
		if err != nil {
			return e, err
		}
		if len(next) == 0 {
			break
		}
		id = fmt.Sprint(slices.MaxFunc(next, func(x, y map[string]any) int {
			return strings.Compare(fmt.Sprint(x["created_at"]), fmt.Sprint(y["created_at"]))
		})["id"])
	}
	rows, err := a.queryAll(`SELECT kind, text, why, priority, status, rev, COALESCE(status_source, '') AS source,
		EXISTS (SELECT 1 FROM questions q WHERE q.entry_id = e.id AND q.status = 'answered'
		AND (q.reasons LIKE '%"review"%' OR q.reasons LIKE '%"review_level"%')) AS reviewed
		FROM entries e WHERE id = ?1`, id)
	if err != nil || len(rows) != 1 {
		return mappedEntry{acted: true}, err
	}
	r := rows[0]
	e = mappedEntry{id: id, kind: fmt.Sprint(r["kind"]), text: fmt.Sprint(r["text"]), why: fmt.Sprint(r["why"]),
		priority: fmt.Sprint(r["priority"]), status: fmt.Sprint(r["status"]), source: fmt.Sprint(r["source"]),
		rev: int(r["rev"].(int64))}
	// A command or an answer writes its input as the source; a review_rest
	// answer (rest:) is no act.
	byOwner := e.source != "" && !strings.HasPrefix(e.source, "import:") && !strings.HasPrefix(e.source, "rest:")
	e.acted = byOwner || r["reviewed"] != int64(0) || !strings.HasPrefix(id, proj.Prefix+"-")
	return e, nil
}

// archiveEntry archives e with the import source; its pending questions and
// open conflicts become moot (4.10).
func archiveEntry(tx *sql.Tx, e mappedEntry, source, at string) error {
	if _, err := tx.Exec(`UPDATE entries SET status = 'archived', hold = 0, status_source = ?, changed_at = ?,
		changed_chain = 'migration', content_hash = ? WHERE id = ?`, source, at,
		store.ContentHash(e.kind, e.text, e.why, e.priority, "archived", 0, e.rev), e.id); err != nil {
		return err
	}
	return mootAbout(tx, e.id, source, at)
}

// mootAbout makes the pending questions and open conflicts of an entry moot.
func mootAbout(tx *sql.Tx, id, source, at string) error {
	if _, err := tx.Exec(`UPDATE questions SET status = 'moot', answered_at = ?, answer_source = ?
		WHERE entry_id = ? AND status = 'pending'`, at, source, id); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE conflicts SET status = 'moot', closed_at = ?1, close_source = ?2
		WHERE status = 'open' AND (new_id = ?3 OR old_id = ?3)`, at, source, id)
	return err
}

// replaceEntry makes the new entry of a changed line with a new number, names it
// in import_map and links it to old with replaces. It archives old, unless the
// owner acted on it: then the review answer of the new entry does (12.5).
func replaceEntry(tx *sql.Tx, c changedLine, r entryRow, old mappedEntry, at string) (entryRow, error) {
	id, num, err := store.NextEntryID(tx)
	if err != nil {
		return r, err
	}
	r.id = id
	if _, err := tx.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
		trust, origin, labels, imported_unverified, created_at, changed_at, changed_chain, status_source, rev, content_hash)
		VALUES (?, (SELECT v FROM meta WHERE k = 'project_id'), ?, ?, ?, ?, ?, ?, ?, ?, 0, 'imported', 'migration', '', 1,
		?, ?, 'migration', NULLIF(?, ''), 1, ?)`,
		id, num, r.kind, r.text, r.why, strings.Join(textrules.Tokens(r.text), " "), textrules.Negative(r.text),
		r.priority, r.status, r.createdAt, r.changedAt, r.statusSource,
		store.ContentHash(r.kind, r.text, r.why, r.priority, r.status, 0, 1)); err != nil {
		return r, err
	}
	if _, err := tx.Exec(`INSERT INTO entries_fts (rowid, text, why, labels)
		SELECT rowid, text, why, labels FROM entries WHERE id = ?`, id); err != nil {
		return r, err
	}
	if r.source != "" {
		if err := addSource(tx, id, r.source, "import:"+c.Key+":"+c.OldID, "imported", false, r.createdAt); err != nil {
			return r, err
		}
	}
	if _, err := tx.Exec("UPDATE import_map SET new_id = ? WHERE ledger_key = ? AND old_id = ?",
		id, c.Key, c.OldID); err != nil {
		return r, err
	}
	source := "migration"
	if old.acted {
		source = waitingLink
	}
	// What waited for the answer about old waits for the one about the new entry.
	if _, err := tx.Exec(`INSERT INTO links (from_id, to_id, type, created_at, source)
		SELECT ?1, ?2, 'replaces', ?3, ?4 UNION ALL
		SELECT ?1, to_id, type, ?3, source FROM links WHERE from_id = ?2 AND source = ?5`,
		id, old.id, at, source, waitingLink); err != nil {
		return r, err
	}
	// An archived entry keeps the source of its own end.
	if old.acted || old.status != "active" && old.status != "proposed" {
		return r, nil
	}
	return r, archiveEntry(tx, old, "import:superseded", at)
}

// seeLine stores the hash of a changed line and, with keep, the raw line under
// the next free line_no of its ledger.
func seeLine(tx *sql.Tx, c changedLine, raw string, keep bool) error {
	if _, err := tx.Exec(`INSERT INTO import_seen (ledger_key, old_id, line_sha) VALUES (?, ?, ?)
		ON CONFLICT (ledger_key, old_id) DO UPDATE SET line_sha = excluded.line_sha`,
		c.Key, c.OldID, lineSHA(raw)); err != nil || !keep {
		return err
	}
	_, err := tx.Exec(`INSERT INTO import_lines (ledger, line_no, raw)
		SELECT ?1, COALESCE(MAX(line_no), 0) + 1, ?2 FROM import_lines WHERE ledger = ?1`, c.Key, raw)
	return err
}
