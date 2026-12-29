package cli

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const rejectedFor = 30 * 24 * time.Hour // a rejected entry still blocks its duplicate (4.8)

// stored is a save that passed V1 to V4.
type stored struct {
	args                        saveArgs
	chain, sid                  string
	target                      store.Project
	tokens, depends             []string
	replaces                    string // full id, or ""
	trust, sourceKind, sourceID string
	verified                    bool
	quoteTS                     string // time of the owner input that holds the quote
	// fence is set for a distiller line only. It reports a job that lost its row.
	fence func() error
	scan  owner.Scanner // looks for the quote of a distiller line
}

type conflict struct {
	ID      string `json:"id"`
	With    string `json:"with"`
	OldText string `json:"old_text"`
	OldWhy  string `json:"old_why"`
	Type    string `json:"type"`
}

// store runs V5 and V6 and writes the result of 4.8 into res. A refusal reason
// means that nothing is stored.
func (a *app) store(in *stored, res *saveResult) (reason string, err error) {
	s := in.args
	common := s.scope == "all"
	path := store.Path(a.home, in.target.Key)
	commonPath := store.Path(a.home, "common")

	// The candidate files of V5; those of V6 are the common file and v6File.
	files, v6File := []string{commonPath, path}, path
	if common {
		files = a.files
		_, key, err := a.lookup(primary, in.chain)
		if err != nil {
			return "", err
		}
		v6File = store.Path(a.home, key)
	}
	inV6 := func(c candidate) bool { return c.path == commonPath || c.path == v6File }

	// Model call and reads of other files come before the lock (4.4).
	vec := a.embed(s.text+"\n"+s.why, in.chain)
	if vec != nil {
		res.Verifier.Meaning = "on"
	}
	var cands []candidate
	for _, f := range files {
		if f != path && slices.Contains(a.files, f) {
			list, err := a.candidatesOf(f)
			if err != nil {
				return "", err
			}
			cands = append(cands, list...)
		}
	}
	info, err := a.projectInfo(in.target.ID)
	if err != nil {
		return "", err
	}
	mdDup, mdConflict, err := a.mdLines(in, info, common)
	if err != nil {
		return "", err
	}
	asked, err := a.askedBefore(path)
	if err != nil {
		return "", err
	}

	// The duplicate of 4.7, by the precedence active, proposed, rejected, archived.
	rank := func(c candidate) int {
		switch c.status {
		case "active":
			return 0
		case "proposed":
			return 1
		case "rejected":
			if t, err := time.Parse(time.RFC3339Nano, c.changed); err == nil && a.now.Sub(t) <= rejectedFor {
				return 2
			}
			return -1
		}
		return 3
	}
	// duplicate also gives the project entries that a common save replaces.
	duplicate := func() (dup *candidate, also []string) {
		var matches []candidate
		for _, c := range cands {
			switch {
			case !in.duplicateOf(c) || rank(c) < 0:
			case common && c.path != commonPath && c.status == "active":
				also = append(also, c.id)
			default:
				matches = append(matches, c)
			}
		}
		slices.Sort(also)
		if len(matches) == 0 {
			return nil, also
		}
		best := slices.MinFunc(matches, func(x, y candidate) int { return cmp.Or(rank(x)-rank(y), newest(x, y)) })
		switch rank(best) {
		case 3:
			return nil, also
		case 2:
			if in.verified && in.quoteTS > best.changed {
				return nil, also
			}
		}
		return &best, also
	}
	replaced := func() *candidate {
		for _, c := range cands {
			if c.id == in.replaces && inV6(c) && c.ruled() {
				return &c
			}
		}
		return nil
	}

	// A project file is made only when this save writes to it.
	dup, also := duplicate()
	var db store.Querier
	var commit func() error
	var exec execer
	release := func() {} // gives up the lock on the target file
	if slices.Contains(a.files, path) || dup == nil && (in.replaces == "" || replaced() != nil) {
		open := func() (*sql.DB, error) { return store.OpenProject(a.home, in.target) }
		if common {
			open = func() (*sql.DB, error) { return store.OpenWrite(path) }
		}
		file, err := open()
		if err != nil {
			return "", err
		}
		defer file.Close()
		tx, err := file.Begin()
		if err != nil {
			return "", err
		}
		defer tx.Rollback()
		list, err := candidates(tx, path, a.embedModel())
		if err != nil {
			return "", err
		}
		cands = append(cands, list...)
		db, exec, commit = tx, tx, tx.Commit
		release = func() { tx.Rollback() }
		dup, also = duplicate()
	}

	if dropped, err := a.dropLine(in, res, cands, dup, also); dropped || err != nil {
		return "", err
	}

	now := a.clock().Format(logx.TimeFormat) // read after the lock (F10-5)
	if dup != nil {
		// Nothing goes into the target file for a duplicate in another one, and
		// the common file is never locked after a project file (2.1).
		if dup.path != path {
			release()
		}
		if err := a.duplicated(in, res, *dup, path, db, exec, commit); err != nil {
			return "", err
		}
		a.logBoth(in, dup)
		return "", nil
	}

	// V6.
	var old *candidate
	kind, why, score := "contradiction", "", 0.0
	switch {
	case in.replaces != "":
		if old = replaced(); old == nil {
			return "", usageError("unknown_id: --replaces takes an active or proposed rule or decision: " + echo(in.replaces))
		}
		kind, why, score = "replace", "explicit", textrules.Jaccard(in.tokens, old.tokens)
	case s.kind == "rule" || s.kind == "decision":
		neg := textrules.Negative(s.text)
		for _, c := range cands {
			if !inV6(c) || !c.ruled() {
				continue
			}
			r := textrules.Contradiction(in.tokens, neg, c.tokens, c.neg)
			j := textrules.Jaccard(in.tokens, c.tokens)
			if r != "" && (old == nil || j > score || j == score && newest(c, *old) < 0) {
				old, why, score = &c, r, j
			}
		}
	}

	flags, details, ok := textFlags(in, res.Verifier.Flags, cands, vec, mdDup, mdConflict)
	if !ok {
		return "reserved_text", nil
	}
	res.Verifier.Flags = flags
	if old != nil && (owner.HasReserved(old.text) || owner.HasReserved(old.why)) {
		return "reserved_text", nil
	}

	reasons := openReasons(old != nil, res.Priority, common, flags)
	hold := 0
	res.Delivered = "now"
	if len(reasons) > 0 {
		hold, res.Delivered = 1, "after_answer"
	}
	res.Hold = hold

	origin, changedChain := in.origin()
	id, num, err := store.NextEntryID(exec)
	if err != nil {
		return "", err
	}
	if _, err := exec.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status,
		hold, trust, origin, labels, created_at, created_sid, created_chain, changed_at, changed_chain, content_hash)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'proposed', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.target.ID, num, s.kind, s.text, s.why, strings.Join(in.tokens, " "), textrules.Negative(s.text), res.Priority,
		hold, in.trust, origin, strings.Join(s.labels, ","), now, in.sid, in.chain, now, changedChain,
		store.ContentHash(s.kind, s.text, s.why, res.Priority, "proposed", hold, 1)); err != nil {
		return "", err
	}
	if err := a.entryParts(exec, id, in, vec, now); err != nil {
		return "", err
	}

	var con *conflict
	var conflictID any
	if old != nil {
		con = &conflict{With: old.id, OldText: old.text, OldWhy: old.why, Type: kind}
		var n int64
		if err := exec.QueryRow("SELECT COALESCE(MAX(CAST(substr(id, 2) AS INTEGER)), 0) + 1 FROM conflicts").Scan(&n); err != nil {
			return "", err
		}
		con.ID = fmt.Sprintf("C%d", n)
		conflictID = con.ID
		if _, err := exec.Exec(`INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
			VALUES (?, ?, ?, ?, ?, ?, 'open', ?)`, con.ID, id, old.id, kind, score, why, now); err != nil {
			return "", err
		}
		res.Status, res.Conflict = "conflict", con
	}

	var q *question
	ask, err := in.mayAsk(db, reasons)
	if err != nil {
		return "", err
	}
	if ask {
		own, err := questionsOf(db)
		if err != nil {
			return "", err
		}
		asked.add(own)
		p := questionParts{id: id, name: info.name, md: info.md, text: s.text, why: s.why, quote: s.quote, verified: in.verified,
			conflict: con, also: also}
		for _, f := range flags {
			p.flags = append(p.flags, cmp.Or(details[f], f))
		}
		q = &question{ID: store.ULIDAfter(a.now, asked.newest), Tag: newTag(asked.tags), Reasons: reasons}
		q.Text, q.Options, q.Strict = p.build(reasons, q.Tag)
		if err := insertQuestion(exec, q, id, conflictID, in.questionChain(), now); err != nil {
			return "", err
		}
		res.Ask = q
	}
	if err := commit(); err != nil {
		return "", err
	}
	res.ID = id
	a.afterStore(in, res, why, score)
	return "", nil
}

// afterStore logs what the commit of an entry opened, and queues the repair of a
// pa save with no vector (4.4).
func (a *app) afterStore(in *stored, res *saveResult, why string, score float64) {
	if res.Verifier.Meaning != "on" && in.fence == nil {
		a.queueEmbed(in.target.ID, in.chain)
	}
	if con, ok := res.Conflict.(*conflict); ok {
		a.logEvent("conflict_open", map[string]any{"chain": in.chain, "project": in.target.Prefix, "conflict_id": con.ID,
			"new_id": res.ID, "old_id": con.With, "type": con.Type, "reason": why, "score": score})
	}
	if q, ok := res.Ask.(*question); ok {
		a.logEvent("question", map[string]any{"chain": in.chain, "project": in.target.Prefix, "question_id": q.ID,
			"entry_id": res.ID, "reasons": q.Reasons})
	}
}

// duplicateOf tells if c is a duplicate of the save, in any status (4.7).
func (in *stored) duplicateOf(c candidate) bool {
	return c.kind == in.args.kind && textrules.Duplicate(in.args.text, in.tokens, c.text, c.tokens)
}

// origin gives the columns origin and changed_chain of a new entry.
func (in *stored) origin() (origin, changedChain string) {
	if in.fence != nil {
		return "distiller", "distiller"
	}
	return "pa_save", in.chain
}

// questionChain gives questions.chain of a new entry: a question of the distiller
// belongs to any chain of the scope (4.10).
func (in *stored) questionChain() any {
	if in.fence != nil {
		return nil
	}
	return in.chain
}

// dropLine drops a distiller line that matches only rejected or archived entries,
// or a rejected one first (4.8). It also stops a job that lost its row. A pa save
// passes.
func (a *app) dropLine(in *stored, res *saveResult, cands []candidate, dup *candidate, also []string) (bool, error) {
	if in.fence == nil {
		return false, nil
	}
	match := dup
	if i := slices.IndexFunc(cands, in.duplicateOf); dup == nil && len(also) == 0 && i >= 0 {
		match = &cands[i]
	}
	if match != nil && (dup == nil || dup.status == "rejected") {
		res.Status = "dropped"
		a.logEvent("distill_drop", map[string]any{"sid": in.sid, "chain": in.chain, "project": in.target.Prefix, "entry_id": match.id})
		return true, nil
	}
	return false, in.fence()
}

// logBoth logs a distiller line that a pa save had already stored (7.5).
func (a *app) logBoth(in *stored, dup *candidate) {
	if in.fence != nil && dup.origin == "pa_save" {
		a.logEvent("capture_both", map[string]any{"sid": in.sid, "chain": in.chain, "project": in.target.Prefix, "entry_id": dup.id})
	}
}

// maxPending is the pending distiller questions of one project file (4.8).
const maxPending = 10

// mayAsk tells if a new entry gets a question. A held distiller line over the
// limit is stored with no question (4.8).
func (in *stored) mayAsk(db store.Querier, reasons []string) (bool, error) {
	if len(reasons) == 0 || in.fence == nil {
		return len(reasons) > 0, nil
	}
	free, err := freeSlots(db)
	return free > 0, err
}

// openReasons gives the open reasons of a new entry, in the order of 4.10.
func openReasons(conflict bool, priority string, common bool, flags []string) (reasons []string) {
	if conflict {
		reasons = append(reasons, "conflict")
	}
	if priority == "critical" {
		reasons = append(reasons, "critical")
	}
	if common {
		reasons = append(reasons, "all")
	}
	if len(flags) > 0 {
		reasons = append(reasons, "flag")
	}
	return reasons
}

// textFlags adds the flags of 4.7 (near_duplicate, md_duplicate, md_conflict)
// to flags. details is what a flag question shows beside a flag name. ok is
// false when a text to be shown holds a reserved string.
func textFlags(in *stored, flags []string, cands []candidate, vec []float32, mdDup, mdConflict *mdLine) (
	out []string, details map[string]string, ok bool) {
	details = map[string]string{}
	near := nearest(cands, in.args.kind, in.tokens, vec)
	if near != nil && !textrules.Duplicate(in.args.text, in.tokens, near.text, near.tokens) && near.cosine >= nearCosine {
		if owner.HasReserved(near.text) {
			return nil, nil, false
		}
		flag := "near_duplicate:" + near.id
		flags = append(flags, flag)
		details[flag] = fmt.Sprintf("near_duplicate %s \"%s\"", near.id, cut(near.text, partCut))
	}
	for _, m := range []*mdLine{mdDup, mdConflict} {
		if m != nil {
			flag := fmt.Sprintf("%s:%s:%d", m.flag, m.file, m.line)
			flags = append(flags, flag)
			details[flag] = fmt.Sprintf("%s %s line %d \"%s\"", m.flag, m.file, m.line, cut(m.text, partCut))
		}
	}
	return flags, details, true
}

// entryParts writes what belongs to the new entry id in other tables: its word
// index row, its source, its depends_on links and its vector.
func (a *app) entryParts(exec execer, id string, in *stored, vec []float32, now string) error {
	if err := indexEntry(exec, id); err != nil {
		return err
	}
	if quote := in.args.quote; quote != "" {
		if err := addSource(exec, id, quote, in.sourceID, in.sourceKind, in.verified, now); err != nil {
			return err
		}
	}
	for _, to := range in.depends {
		if _, err := exec.Exec(`INSERT OR IGNORE INTO links (from_id, to_id, type, created_at, source)
			VALUES (?, ?, 'depends_on', ?, 'pa_save')`, id, to, now); err != nil {
			return err
		}
	}
	if vec == nil {
		return nil
	}
	_, err := exec.Exec("INSERT INTO entry_vecs (entry_id, model, vec) VALUES (?, ?, ?)", id, a.embedModel(), encodeVec(vec))
	return err
}

// indexEntry writes the entries_fts row of the new entry id in the transaction
// that inserted it (LLD 4.4). A file with no table gets it, built for all entries.
func indexEntry(exec execer, id string) error {
	var tables int
	if err := exec.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name = 'entries_fts'").Scan(&tables); err != nil {
		return err
	}
	if tables == 0 {
		return rebuildFTS(exec) // the build has the new row
	}
	_, err := exec.Exec("INSERT INTO entries_fts (rowid, text, why, labels) SELECT rowid, text, why, labels FROM entries WHERE id = ?", id)
	return err
}

// rebuildFTS makes a missing entries_fts and builds it again from entries.
func rebuildFTS(exec execer) error {
	if _, err := exec.Exec(store.FTSIfMissing); err != nil {
		return err
	}
	_, err := exec.Exec("INSERT INTO entries_fts(entries_fts) VALUES('rebuild')")
	return err
}

func insertQuestion(exec execer, q *question, entryID string, conflictID any, chain any, now string) error {
	reasons, _ := json.Marshal(q.Reasons) // strings always encode
	options, _ := json.Marshal(q.Options)
	_, err := exec.Exec(`INSERT INTO questions (id, tag, entry_id, conflict_id, chain, reasons, strict, text, options,
		status, asked_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?)`, q.ID, q.Tag, entryID, conflictID, chain,
		string(reasons), q.Strict, q.Text, string(options), now)
	return err
}

// duplicated is the result for a duplicate (4.8). db, exec and commit are the
// transaction on the target file; they are nil when that file does not exist.
func (a *app) duplicated(in *stored, res *saveResult, dup candidate, target string,
	db store.Querier, exec execer, commit func() error) error {
	res.Status, res.ID, res.Priority = "duplicate", dup.id, dup.priority
	res.Hold, res.Verifier.DuplicateOf = dup.hold, dup.id
	switch {
	case dup.status == "rejected":
		res.Delivered = "never"
	case dup.hold == 1:
		res.Delivered = "after_answer"
	default:
		res.Delivered = "now"
	}

	// The duplicate is in the target file, or in another one.
	if dup.path != target {
		file, err := store.OpenWrite(dup.path)
		if err != nil {
			return err
		}
		defer file.Close()
		tx, err := file.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		db, exec, commit = tx, tx, tx.Commit
	}
	if dup.status == "proposed" && dup.hold == 1 {
		q, err := pendingQuestion(db, dup.id)
		if err != nil {
			return err
		}
		if q != nil {
			q.Text, q.Options = forPopup(q.Text, q.Options)
			res.Ask = q
		}
	}
	// A verified owner quote confirms an imported entry (4.7).
	if dup.unverified && in.verified && dup.status != "rejected" {
		now := a.now.Format(logx.TimeFormat)
		if err := addSource(exec, dup.id, in.args.quote, in.sourceID, in.sourceKind, true, now); err != nil {
			return err
		}
		if _, err := exec.Exec("UPDATE entries SET imported_unverified = 0 WHERE id = ?", dup.id); err != nil {
			return err
		}
	}
	return commit()
}

func addSource(exec execer, id, quote, sourceID, kind string, verified bool, now string) error {
	_, err := exec.Exec(`INSERT INTO sources (entry_id, quote, source_id, source_kind, verified, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, id, quote, sourceID, kind, verified, now)
	return err
}

// clock reads the clock again. A writer calls it after it holds the write lock,
// so a wait for the lock does not make the stamp old (F10-5). PA_NOW still fixes it.
func (a *app) clock() time.Time {
	now, _ := paths.Now(a.home)
	return now
}
