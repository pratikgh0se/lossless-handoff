package cli

// chain_repair of pa nightly (LLD 9.7 rules 4 and 6; contract N11, N12, N20).

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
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

// failRepair puts a job with no result back, or ends it and its provisional
// chain after the last attempt.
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
	err = db.QueryRow("SELECT transcript, started_at FROM sessions WHERE sid = ?", sid).Scan(&transcript, &startedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return none(nil)
	}
	if err != nil {
		return err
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

// longestRun picks the predecessor of the successor at path among the files of
// its folder (9.7 rule 4 a to e), with the offset of the run. pred is "" when
// no file holds U or two share the longest run.
func (a *app) longestRun(db *sql.DB, path, startedAt string, lead *transcriptHead) (pred string, off int64, err error) {
	rows, err := store.Rows(db, "SELECT sid, started_at FROM sessions")
	if err != nil {
		return "", 0, err
	}
	started := map[string]time.Time{}
	for _, row := range rows {
		sid, _ := row["sid"].(string)
		at, _ := row["started_at"].(string)
		started[sid], _ = time.Parse(time.RFC3339Nano, at) // zero is not known
	}
	// firstSeen is the earlier of the two times of a file that are known.
	firstSeen := func(sid string, info fs.FileInfo) time.Time {
		at, birth := started[sid], birthTime(info)
		if at.IsZero() || !birth.IsZero() && birth.Before(at) {
			return birth
		}
		return at
	}

	own, err := os.Stat(path)
	if err != nil {
		return "", 0, err
	}
	ownName := filepath.Base(path)
	ownSeen := firstSeen(strings.TrimSuffix(ownName, ".jsonl"), own)
	boundary, _ := time.Parse(time.RFC3339Nano, lead.Timestamp)

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return "", 0, err
	}
	type candidate struct {
		sid, path string
		modified  time.Time
	}
	var candidates []candidate
	for _, e := range entries {
		sid, ok := strings.CutSuffix(e.Name(), ".jsonl")
		if !ok || e.Name() == ownName {
			continue
		}
		file := filepath.Join(filepath.Dir(path), e.Name())
		info, err := os.Stat(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", 0, err
		}
		seen := firstSeen(sid, info)
		if !info.Mode().IsRegular() || !seen.IsZero() && !ownSeen.IsZero() && !seen.Before(ownSeen) ||
			!info.ModTime().After(boundary.Add(-time.Hour)) {
			continue
		}
		candidates = append(candidates, candidate{sid, file, info.ModTime()})
	}
	slices.SortStableFunc(candidates, func(x, y candidate) int { return y.modified.Compare(x.modified) })
	candidates = candidates[:min(len(candidates), candidateLimit)]

	// The records of S that are younger than its session mark a copy of S.
	since, _ := time.Parse(time.RFC3339Nano, startedAt)
	var late []string
	f, err := openTranscript(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	if err := records(f, func(r *transcriptHead, _ int64) bool {
		if r != nil && r.UUID != "" {
			if at, err := time.Parse(time.RFC3339Nano, r.Timestamp); err == nil && at.After(since) {
				late = append(late, r.UUID)
			}
		}
		return true
	}); err != nil {
		return "", 0, err
	}

	best, tie := -1, false
	for _, c := range candidates {
		uuids, holds, err := fileUUIDs(c.path, []byte(`"uuid":"`+lead.Parent+`"`))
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

// fileUUIDs gives the uuid values of a transcript and whether it holds needle.
func fileUUIDs(path string, needle []byte) (uuids map[string]bool, holds bool, err error) {
	f, err := openTranscript(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	uuids = map[string]bool{}
	for lines := bufio.NewReader(f); ; {
		line, err := lines.ReadBytes('\n')
		holds = holds || bytes.Contains(line, needle)
		for _, m := range uuidValue.FindAllSubmatch(line, -1) {
			uuids[string(m[1])] = true
		}
		if errors.Is(err, io.EOF) {
			return uuids, holds, nil
		}
		if err != nil {
			return nil, false, err
		}
	}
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
	cycle := old == sid
	for seen := map[string]bool{}; !cycle && before.Valid && !seen[before.String]; {
		cycle = before.String == sid
		seen[before.String] = true
		err := tx.QueryRow("SELECT pred_sid FROM sessions WHERE sid = ?", before.String).Scan(&before)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return err
		}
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

	m, err := planMerge(tx, sid, pred, old, transcript, off, interactive)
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

// planRows gives the change of each row of table that set alters. keys are the
// primary key columns.
func planRows(db store.Querier, file, table string, keys []string, set func(row, values map[string]any),
	where string, args ...any) ([]rowChange, error) {
	rows, err := store.Rows(db, "SELECT * FROM "+table+" WHERE "+where, args...)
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
		changes, err := planRows(db, file, t.table, []string{t.key}, func(row, values map[string]any) {
			for _, column := range t.columns {
				if row[column] == from {
					values[column] = to
				}
			}
		}, t.where, from)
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

// planMerge lists what the merge of chain sid into old changes in the common
// file (N12).
func planMerge(tx *sql.Tx, sid, pred, old, transcript string, off int64, interactive sql.NullInt64) (*merge, error) {
	const file = "common.db"
	m := &merge{newChain: sid, oldChain: old}
	if err := tx.QueryRow("SELECT (SELECT cycle FROM chains WHERE chain = ?), (SELECT cycle FROM chains WHERE chain = ?)",
		old, sid).Scan(&m.oldCycle, &m.newCycle); err != nil {
		return nil, err
	}
	var err error
	add := func(changes []rowChange, failed error) {
		m.common, err = append(m.common, changes...), errors.Join(err, failed)
	}
	move := func(_, values map[string]any) { values["chain"] = old }
	shift := func(row, values map[string]any) {
		cycle, _ := row["cycle"].(int64)
		values["chain"], values["cycle"] = old, cycle+m.oldCycle
	}
	add(planRows(tx, file, "chains", []string{"chain"}, func(_, values map[string]any) {
		values["cycle"] = m.oldCycle + m.newCycle
	}, "chain = ?", old))
	// provisional goes to 0 only after the project files.
	add(planRows(tx, file, "chains", []string{"chain"}, func(_, values map[string]any) {
		values["merged_into"] = old
	}, "chain = ?", sid))
	// The undo record covers that last write too.
	for i := range m.common {
		if m.common[i].Key["chain"] == sid {
			m.common[i].Before["provisional"] = int64(1)
		}
	}
	add(planRows(tx, file, "sessions", []string{"sid"}, func(row, values map[string]any) {
		if row["chain"] == sid {
			values["chain"] = old
		}
		if row["sid"] == sid {
			values["pred_sid"], values["distill_off"] = pred, off
			if row["interactive"] == nil && interactive.Valid { // 4.3 (e)
				values["interactive"] = interactive.Int64
			}
		}
	}, "chain = ?1 OR sid = ?1", sid))
	add(planRows(tx, file, "receipts", []string{"id"}, shift, "chain = ?", sid))
	add(planRows(tx, file, "deliveries", []string{"chain", "cycle", "item", "content_hash"}, shift, "chain = ?", sid))
	add(planRows(tx, file, "owner_inputs", []string{"source_id"}, move, "chain = ?", sid))
	add(missingProjects(tx, sid, old))
	cursors, failed := store.Rows(tx, "SELECT 1 FROM scan_cursors WHERE path = ?", transcript)
	if len(cursors) == 0 {
		add([]rowChange{{File: file, Table: "scan_cursors", Key: map[string]any{"path": transcript},
			set: map[string]any{"path": transcript, "sid": sid, "off": off}}}, failed)
	} else {
		add(planRows(tx, file, "scan_cursors", []string{"path"}, func(_, values map[string]any) {
			values["sid"], values["off"] = sid, off
		}, "path = ?", transcript))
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
