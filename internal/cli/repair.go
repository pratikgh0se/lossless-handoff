package cli

// chain_repair of pa nightly (LLD 9.7 rules 4 and 6; contract N11, N12, N20).

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	repairAttempts = 3  // then the chain stays on its own
	candidateLimit = 50 // newest files that are searched
)

// queueRepair adds a chain_repair job for sid unless one waits (7.7).
func queueRepair(db interface {
	Exec(string, ...any) (sql.Result, error)
}, sid, trigger string, now time.Time) error {
	_, err := db.Exec(`INSERT INTO jobs (id, type, sid, trigger, status, created_at)
		SELECT ?1, 'chain_repair', ?2, ?4, 'queued', ?3 WHERE NOT EXISTS
		(SELECT 1 FROM jobs WHERE type = 'chain_repair' AND sid = ?2 AND status = 'queued')`,
		store.NewULID(now), sid, now.Format(logx.TimeFormat), trigger)
	return err
}

// repairChains queues a job for every provisional chain and runs the jobs until
// none is queued.
func (a *app) repairChains() error {
	// One repair at a time, so a job that is still running has no process.
	unlock, err := paths.Lock(filepath.Join(a.home, "tmp"))
	if err != nil {
		return err
	}
	defer unlock()
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()

	if err := a.queueProvisional(db); err != nil {
		return err
	}

	now := a.now.Format(logx.TimeFormat)
	for {
		var id, sid string
		var attempts int64
		err := db.QueryRow(`UPDATE jobs SET status = 'running', attempts = attempts + 1, started_at = ? WHERE id =
			(SELECT id FROM jobs WHERE type = 'chain_repair' AND status = 'queued' ORDER BY created_at, id LIMIT 1)
			RETURNING id, COALESCE(sid, ''), attempts`, now).Scan(&id, &sid, &attempts)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := a.repair(db, sid); err != nil {
			a.logEvent("error", map[string]any{"message": "chain_repair " + sid + ": " + err.Error()})
			if err := a.failRepair(db, id, sid, attempts); err != nil {
				return err
			}
			continue
		}
		if _, err := db.Exec("UPDATE jobs SET status = 'done', ended_at = ? WHERE id = ?", now, id); err != nil {
			return err
		}
	}
}

// queueProvisional fails the jobs that a stopped run left running, and queues a
// job for every provisional chain.
func (a *app) queueProvisional(db *sql.DB) error {
	left, err := store.Rows(db, "SELECT id, sid, attempts FROM jobs WHERE type = 'chain_repair' AND status = 'running'")
	if err != nil {
		return err
	}
	for _, job := range left {
		id, _ := job["id"].(string)
		sid, _ := job["sid"].(string)
		attempts, _ := job["attempts"].(int64)
		if err := a.failRepair(db, id, sid, attempts); err != nil {
			return err
		}
	}
	chains, err := store.Rows(db, "SELECT chain FROM chains WHERE provisional = 1 ORDER BY created_at, chain")
	if err != nil {
		return err
	}
	for _, row := range chains {
		chain, _ := row["chain"].(string)
		if err := queueRepair(db, chain, `["nightly"]`, a.now); err != nil {
			return err
		}
	}
	return nil
}

// failRepair puts a job with no result back, or ends it and its provisional
// chain after the last attempt; a partial merge stays provisional (O7).
func (a *app) failRepair(db *sql.DB, id, sid string, attempts int64) error {
	if attempts < repairAttempts {
		_, err := db.Exec("UPDATE jobs SET status = 'queued' WHERE id = ?", id)
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE jobs SET status = 'failed', ended_at = ? WHERE id = ?",
		a.now.Format(logx.TimeFormat), id); err != nil {
		return err
	}
	var merged sql.NullString
	if err := tx.QueryRow("SELECT merged_into FROM chains WHERE chain = ?", sid).Scan(&merged); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if merged.Valid {
		return tx.Commit() // a partial merge stays provisional; the next nightly finishes it
	}
	return a.unresolved(tx, sid, nil)
}

// settle ends the provisional state of a chain that is not merged, and commits.
func settle(tx *sql.Tx, chain string) error {
	if _, err := tx.Exec("UPDATE chains SET provisional = 0 WHERE chain = ?", chain); err != nil {
		return err
	}
	return tx.Commit()
}

// unresolved settles a chain and logs that no predecessor was taken.
func (a *app) unresolved(tx *sql.Tx, chain string, fields map[string]any) error {
	if err := settle(tx, chain); err != nil {
		return err
	}
	line := map[string]any{"new_chain": chain}
	maps.Copy(line, fields)
	a.logEvent("chain_unresolved", line)
	return nil
}

// repair decides the provisional chain of sid. An error is a failed attempt.
func (a *app) repair(db *sql.DB, sid string) error {
	var provisional bool
	var merged sql.NullString
	err := db.QueryRow("SELECT provisional, merged_into FROM chains WHERE chain = ?", sid).Scan(&provisional, &merged)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !provisional {
		return nil
	}
	if err != nil {
		return err
	}
	if merged.Valid { // the common file is done already
		return a.finishMerge(db, sid, merged.String)
	}
	return a.repairOpen(db, sid)
}

// repairOpen decides a provisional chain of sid that no merge has started on.
func (a *app) repairOpen(db *sql.DB, sid string) error {
	// finish runs one of the ends that need no predecessor.
	finish := func(end func(*sql.Tx) error) error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		return end(tx)
	}
	none := func(fields map[string]any) error {
		return finish(func(tx *sql.Tx) error { return a.unresolved(tx, sid, fields) })
	}
	var transcript, startedAt string
	err := db.QueryRow("SELECT transcript, started_at FROM sessions WHERE sid = ?", sid).Scan(&transcript, &startedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return none(nil)
	}
	if err != nil {
		return err
	}
	if transcript != "" && !paths.InClaudeProjects(transcript) {
		return none(map[string]any{"why": "no_file"})
	}
	lead, err := leadingRecord(transcript)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return none(map[string]any{"why": "no_file"})
	case err != nil:
		return err
	case lead == nil || lead.Type != "system" || lead.Subtype != "compact_boundary" || lead.Parent == "":
		return finish(func(tx *sql.Tx) error { return settle(tx, sid) })
	}
	pred, off, err := a.longestRun(db, transcript, startedAt, lead)
	if err != nil {
		return err
	}
	if pred == "" {
		return none(nil)
	}
	return a.attach(db, sid, pred, transcript, off)
}

// leadingRecord is the first non-metadata record of a transcript, read with no
// byte limit; nil when there is none.
func leadingRecord(path string) (lead *transcriptHead, err error) {
	f, err := openTranscript(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	err = records(f, func(r *transcriptHead, _ int64) bool {
		if r != nil && (r.Type == "user" || r.Type == "assistant" || r.Type == "system") {
			lead = r
		}
		return lead == nil
	})
	return lead, err
}

// predFile is a file that may hold the predecessor of a successor.
type predFile struct {
	sid, path string
	modified  time.Time
}

// longestRun picks the predecessor of the successor at path among the files of
// its folder (9.7 rule 4 a to e), with the offset of the run. pred is "" when
// no file holds U or two share the longest run.
func (a *app) longestRun(db *sql.DB, path, startedAt string, lead *transcriptHead) (pred string, off int64, err error) {
	started, err := startTimes(db)
	if err != nil {
		return "", 0, err
	}
	boundary, _ := time.Parse(time.RFC3339Nano, lead.Timestamp)
	candidates, err := olderFiles(path, started, boundary)
	if err != nil {
		return "", 0, err
	}
	late, err := lateUUIDs(path, startedAt)
	if err != nil {
		return "", 0, err
	}
	return bestRun(path, lead.Parent, candidates, late)
}

// startTimes gives the start time of every known session; zero is not known.
func startTimes(db *sql.DB) (map[string]time.Time, error) {
	rows, err := store.Rows(db, "SELECT sid, started_at FROM sessions")
	if err != nil {
		return nil, err
	}
	started := map[string]time.Time{}
	for _, row := range rows {
		sid, _ := row["sid"].(string)
		at, _ := row["started_at"].(string)
		started[sid], _ = time.Parse(time.RFC3339Nano, at) // zero is not known
	}
	return started, nil
}

// firstSeen is the earlier of the two times of a file that are known.
func firstSeen(started map[string]time.Time, sid string, info fs.FileInfo) time.Time {
	at, birth := started[sid], birthTime(info)
	if at.IsZero() || !birth.IsZero() && birth.Before(at) {
		return birth
	}
	return at
}

// olderFiles gives the newest files of the folder of path that were first seen
// before path and were changed within an hour of boundary, newest first.
func olderFiles(path string, started map[string]time.Time, boundary time.Time) ([]predFile, error) {
	own, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	ownName := filepath.Base(path)
	ownSeen := firstSeen(started, strings.TrimSuffix(ownName, ".jsonl"), own)

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	var candidates []predFile
	for _, e := range entries {
		sid, ok := strings.CutSuffix(e.Name(), ".jsonl")
		if !ok || e.Name() == ownName {
			continue
		}
		file := filepath.Join(filepath.Dir(path), e.Name())
		info, err := os.Lstat(file) // a link is no regular file
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		seen := firstSeen(started, sid, info)
		if !info.Mode().IsRegular() || !seen.IsZero() && !ownSeen.IsZero() && !seen.Before(ownSeen) ||
			!info.ModTime().After(boundary.Add(-time.Hour)) {
			continue
		}
		candidates = append(candidates, predFile{sid, file, info.ModTime()})
	}
	slices.SortStableFunc(candidates, func(x, y predFile) int { return y.modified.Compare(x.modified) })
	return candidates[:min(len(candidates), candidateLimit)], nil
}

// lateUUIDs gives the uuids of the records of S that are younger than its
// session; they mark a copy of S.
func lateUUIDs(path, startedAt string) ([]string, error) {
	since, _ := time.Parse(time.RFC3339Nano, startedAt)
	var late []string
	f, err := openTranscript(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	err = records(f, func(r *transcriptHead, _ int64) bool {
		if r != nil && r.UUID != "" {
			if at, err := time.Parse(time.RFC3339Nano, r.Timestamp); err == nil && at.After(since) {
				late = append(late, r.UUID)
			}
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	return late, nil
}

// bestRun gives the candidate that holds parent and has the longest run with
// the file at path, and the offset of the run. pred is "" when two share it.
func bestRun(path, parent string, candidates []predFile, late []string) (pred string, off int64, err error) {
	best, tie := -1, false
	for _, c := range candidates {
		uuids, holds, err := fileUUIDs(c.path, parent)
		if err != nil {
			return "", 0, err
		}
		if !holds || slices.ContainsFunc(late, func(u string) bool { return uuids[u] }) {
			continue
		}
		run, end, err := runOffset(path, uuids)
		if err != nil {
			return "", 0, err
		}
		switch {
		case run > best:
			best, tie, pred, off = run, false, c.sid, end
		case run == best:
			tie = true
		}
	}
	if tie {
		return "", 0, nil
	}
	return pred, off, nil
}

// fileUUIDs gives the top-level uuid of each record of a transcript and
// whether one of them is parent.
func fileUUIDs(path, parent string) (uuids map[string]bool, holds bool, err error) {
	f, err := openTranscript(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	uuids = map[string]bool{}
	err = records(f, func(r *transcriptHead, _ int64) bool {
		if r != nil && r.UUID != "" {
			uuids[r.UUID] = true
			holds = holds || r.UUID == parent
		}
		return true
	})
	if err != nil {
		return nil, false, err
	}
	return uuids, holds, nil
}

// attach forks or merges the provisional chain of sid once its predecessor is
// known, unless that would make a cycle.
func (a *app) attach(db *sql.DB, sid, pred, transcript string, off int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var old string
	var interactive sql.NullInt64
	var before sql.NullString
	err = tx.QueryRow("SELECT chain, interactive, pred_sid FROM sessions WHERE sid = ?", pred).
		Scan(&old, &interactive, &before)
	if errors.Is(err, sql.ErrNoRows) { // a file of no session has no chain
		return a.unresolved(tx, sid, nil)
	}
	if err != nil {
		return err
	}
	cycle, err := makesCycle(tx, sid, old, before)
	if err != nil {
		return err
	}
	if cycle {
		return a.unresolved(tx, sid, map[string]any{"old_chain": old})
	}
	var taken bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM sessions WHERE pred_sid = ? AND sid <> ?)", pred, sid).
		Scan(&taken); err != nil {
		return err
	}
	if taken {
		return a.fork(tx, sid, pred, old)
	}

	m, err := planMerge(tx, mergeInput{sid, pred, old, transcript, off, interactive})
	if err != nil {
		return err
	}
	undo, err := a.writeUndo(m)
	if err != nil {
		return err
	}
	err = applyChanges(tx, m.common)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		os.Remove(undo) // the merge did not start
		return err
	}
	return a.finishMerge(db, sid, old)
}

// makesCycle tells if sid is old or is on the line of predecessors that starts
// at before.
func makesCycle(tx *sql.Tx, sid, old string, before sql.NullString) (bool, error) {
	cycle := old == sid
	for seen := map[string]bool{}; !cycle && before.Valid && !seen[before.String]; {
		cycle = before.String == sid
		seen[before.String] = true
		err := tx.QueryRow("SELECT pred_sid FROM sessions WHERE sid = ?", before.String).Scan(&before)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return false, err
		}
	}
	return cycle, nil
}

// fork leaves the chain of sid as a second branch of old (9.7 rule 6).
func (a *app) fork(tx *sql.Tx, sid, pred, old string) error {
	added, err := missingProjects(tx, old, sid)
	if err != nil {
		return err
	}
	if err := applyChanges(tx, added); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE chains SET forked_from = ? WHERE chain = ?", old, sid); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE sessions SET pred_sid = ? WHERE sid = ?", pred, sid); err != nil {
		return err
	}
	if err := settle(tx, sid); err != nil {
		return err
	}
	a.logEvent("chain_fork", map[string]any{"old_chain": old, "new_chain": sid})
	return nil
}

// rowChange is one row that a merge updates or adds; it is also its undo record.
type rowChange struct {
	File   string         `json:"file"`
	Table  string         `json:"table"`
	Key    map[string]any `json:"key"`              // after the merge
	Before map[string]any `json:"before,omitempty"` // nil for an added row

	set map[string]any // the new values; the whole row for an added one
}

// rowSetter fills values with the new values of row.
type rowSetter func(row, values map[string]any)

// rowPlan names the rows of table that planRows reads. keys are the primary key
// columns. set gives the new values of a row.
type rowPlan struct {
	file, table string
	keys        []string
	set         rowSetter
	where       string
	args        []any
}

// planRows gives the change of each row of the plan that set alters.
func planRows(db store.Querier, rp rowPlan) ([]rowChange, error) {
	file, table, keys, set := rp.file, rp.table, rp.keys, rp.set
	rows, err := store.Rows(db, "SELECT * FROM "+table+" WHERE "+rp.where, rp.args...)
	if err != nil {
		return nil, err
	}
	var out []rowChange
	for _, row := range rows {
		values := map[string]any{}
		set(row, values)
		c := rowChange{File: file, Table: table, Key: map[string]any{}, Before: map[string]any{}, set: values}
		for column, v := range values {
			if row[column] != v {
				c.Before[column] = row[column]
			}
		}
		if len(c.Before) == 0 {
			continue
		}
		for _, k := range keys {
			c.Key[k] = row[k]
			if v, changed := values[k]; changed {
				c.Key[k] = v
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// planColumns gives the changes of the chain columns that every store file has.
func planColumns(db store.Querier, file, from, to string) ([]rowChange, error) {
	var out []rowChange
	for _, t := range []struct {
		table, key, where string
		columns           []string
	}{
		{"questions", "id", "chain = ?1", []string{"chain"}},
		{"handoff_notes", "entry_id", "author_chain = ?1 OR closed_by_chain = ?1", []string{"author_chain", "closed_by_chain"}},
		{"entries", "id", "created_chain = ?1 OR changed_chain = ?1", []string{"created_chain", "changed_chain"}},
	} {
		changes, err := planRows(db, rowPlan{file: file, table: t.table, keys: []string{t.key},
			set: func(row, values map[string]any) {
				for _, column := range t.columns {
					if row[column] == from {
						values[column] = to
					}
				}
			}, where: t.where, args: []any{from}})
		if err != nil {
			return nil, err
		}
		out = append(out, changes...)
	}
	return out, nil
}

// missingProjects gives the chat_projects rows of from that the chain to does
// not have. A chain keeps at most one primary project.
func missingProjects(db store.Querier, from, to string) ([]rowChange, error) {
	const file = "common.db"
	rows, err := store.Rows(db, `SELECT * FROM chat_projects WHERE chain = ?1
		AND project_id NOT IN (SELECT project_id FROM chat_projects WHERE chain = ?2)`, from, to)
	if err != nil {
		return nil, err
	}
	primary, err := store.Rows(db, "SELECT 1 FROM chat_projects WHERE chain = ? AND role = 'primary'", to)
	if err != nil {
		return nil, err
	}
	var out []rowChange
	for _, row := range rows {
		row["chain"] = to
		if row["role"] == "primary" && len(primary) > 0 {
			row["role"] = "linked"
		}
		out = append(out, rowChange{File: file, Table: "chat_projects",
			Key: map[string]any{"chain": to, "project_id": row["project_id"]}, set: row})
	}
	return out, nil
}

// merge is the plan of one merge and the head of its undo record.
type merge struct {
	newChain, oldChain string
	oldCycle, newCycle int64
	common             []rowChange
}

// mergeInput is what planMerge needs to know of the merge of chain sid into old.
type mergeInput struct {
	sid, pred, old, transcript string
	off                        int64
	interactive                sql.NullInt64
}

// moveSession is the setter of the sessions rows of the merge: the chain of
// each row, and the predecessor, offset and kind of the session itself.
func (in mergeInput) moveSession(row, values map[string]any) {
	if row["chain"] == in.sid {
		values["chain"] = in.old
	}
	if row["sid"] == in.sid {
		values["pred_sid"], values["distill_off"] = in.pred, in.off
		if row["interactive"] == nil && in.interactive.Valid { // 4.3 (e)
			values["interactive"] = in.interactive.Int64
		}
	}
}

// planMerge lists what the merge of chain in.sid into in.old changes in the
// common file (N12).
func planMerge(tx *sql.Tx, in mergeInput) (*merge, error) {
	const file = "common.db"
	sid, old := in.sid, in.old
	m := &merge{newChain: sid, oldChain: old}
	if err := tx.QueryRow("SELECT (SELECT cycle FROM chains WHERE chain = ?), (SELECT cycle FROM chains WHERE chain = ?)",
		old, sid).Scan(&m.oldCycle, &m.newCycle); err != nil {
		return nil, err
	}
	var err error
	add := func(changes []rowChange, failed error) {
		m.common, err = append(m.common, changes...), errors.Join(err, failed)
	}
	// plan reads the rows of table of the common file that match where with arg.
	plan := func(table string, keys []string, set rowSetter, where, arg string) ([]rowChange, error) {
		return planRows(tx, rowPlan{file: file, table: table, keys: keys, set: set, where: where, args: []any{arg}})
	}
	move := func(_, values map[string]any) { values["chain"] = old }
	shift := func(row, values map[string]any) {
		cycle, _ := row["cycle"].(int64)
		values["chain"], values["cycle"] = old, cycle+m.oldCycle
	}
	add(plan("chains", []string{"chain"}, func(_, values map[string]any) {
		values["cycle"] = m.oldCycle + m.newCycle
	}, "chain = ?", old))
	// provisional goes to 0 only after the project files.
	add(plan("chains", []string{"chain"}, func(_, values map[string]any) {
		values["merged_into"] = old
	}, "chain = ?", sid))
	// The undo record covers that last write too.
	for i := range m.common {
		if m.common[i].Key["chain"] == sid {
			m.common[i].Before["provisional"] = int64(1)
		}
	}
	add(plan("sessions", []string{"sid"}, in.moveSession, "chain = ?1 OR sid = ?1", sid))
	add(plan("receipts", []string{"id"}, shift, "chain = ?", sid))
	add(plan("deliveries", []string{"chain", "cycle", "item", "content_hash"}, shift, "chain = ?", sid))
	add(plan("owner_inputs", []string{"source_id"}, move, "chain = ?", sid))
	add(missingProjects(tx, sid, old))
	cursors, failed := store.Rows(tx, "SELECT 1 FROM scan_cursors WHERE path = ?", in.transcript)
	if len(cursors) == 0 {
		add([]rowChange{{File: file, Table: "scan_cursors", Key: map[string]any{"path": in.transcript},
			set: map[string]any{"path": in.transcript, "sid": sid, "off": in.off}}}, failed)
	} else {
		add(plan("scan_cursors", []string{"path"}, func(_, values map[string]any) {
			values["sid"], values["off"] = sid, in.off
		}, "path = ?", in.transcript))
	}
	add(planColumns(tx, file, sid, old))
	return m, err
}

// writeUndo writes and syncs the record that keeps a merge reversible by hand,
// before the first write of the merge (N20). It gives the path of the file.
func (a *app) writeUndo(m *merge) (string, error) {
	changed, added := []rowChange{}, []rowChange{}
	list := func(changes []rowChange) {
		for _, c := range changes {
			if c.Before == nil {
				added = append(added, c)
			} else {
				changed = append(changed, c)
			}
		}
	}
	list(m.common)
	for _, path := range a.projectFiles() {
		db, err := store.OpenRead(path)
		if err != nil {
			return "", err
		}
		changes, err := planColumns(db, filepath.Base(path), m.newChain, m.oldChain)
		db.Close()
		if err != nil {
			return "", err
		}
		list(changes)
	}
	data, err := json.Marshal(map[string]any{"new_chain": m.newChain, "old_chain": m.oldChain,
		"old_cycle": m.oldCycle, "new_cycle": m.newCycle, "changed": changed, "added": added})
	if err != nil {
		return "", err
	}
	dir := filepath.Join(a.home, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	name := "merge-" + unsafeName.ReplaceAllString(m.newChain, "_") + "-" + store.NewULID(a.now) + ".json"
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Chmod(0o600), f.Sync(), f.Close(), syncDir(dir), syncDir(a.home)); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// projectFiles are the store files other than the common one.
func (a *app) projectFiles() []string {
	return slices.DeleteFunc(slices.Clone(a.files), func(path string) bool { return path == store.Path(a.home, "common") })
}

// finishMerge changes the project files, one transaction each, and then ends
// the provisional state. A rerun finishes a partial merge.
func (a *app) finishMerge(db *sql.DB, sid, old string) error {
	one := func(path string) error {
		file, err := store.OpenWrite(path)
		if err != nil {
			return err
		}
		defer file.Close()
		tx, err := file.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		changes, err := planColumns(tx, filepath.Base(path), sid, old)
		if err != nil {
			return err
		}
		if err := applyChanges(tx, changes); err != nil {
			return err
		}
		return tx.Commit()
	}
	for _, path := range a.projectFiles() {
		if err := one(path); err != nil {
			return err
		}
	}
	if _, err := db.Exec("UPDATE chains SET provisional = 0 WHERE chain = ?", sid); err != nil {
		return err
	}
	a.logEvent("chain_merge", map[string]any{"old_chain": old, "new_chain": sid})
	return nil
}

// applyChanges writes planned changes. Only the fixed table and column names of
// the plan reach the SQL text.
func applyChanges(tx *sql.Tx, changes []rowChange) error {
	for _, c := range changes {
		var columns []string
		var args []any
		for column, v := range c.set {
			columns, args = append(columns, column), append(args, v)
		}
		var query string
		if c.Before == nil {
			query = "INSERT INTO " + c.Table + " (" + strings.Join(columns, ", ") + ") VALUES (" +
				strings.TrimSuffix(strings.Repeat("?, ", len(columns)), ", ") + ")"
		} else {
			var where []string
			for k, v := range c.Key {
				if old, changed := c.Before[k]; changed {
					v = old
				}
				where, args = append(where, k+" IS ?"), append(args, v)
			}
			query = "UPDATE " + c.Table + " SET " + strings.Join(columns, " = ?, ") + " = ? WHERE " +
				strings.Join(where, " AND ")
		}
		if _, err := tx.Exec(query, args...); err != nil {
			return err
		}
	}
	return nil
}
