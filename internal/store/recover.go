package store

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
)

// WaitingLink is the source of the replaces link from the new entry of a changed
// 0.25 line to an entry that the owner acted on (12.5).
const WaitingLink = "migration:delta"

// staleAfter is the age a claim must have before recovery looks at it (2.1).
const staleAfter = 30 * time.Second

// MaxHops is how many moves or replaces links a reader follows (2.2).
const MaxHops = 10

// RecoverClaims finishes or releases each stale claim of the common file (2.1
// recovery) whose claim lock is free. files are the store files that hold a schema. A claim that no file
// applied is released. An applied one is done, after the archive edge of a "Use
// new" answer, of a move or of a merge, which can have more target files. A
// claim that fails does not stop the others. Then it writes the moot questions
// of moved entries.
func RecoverClaims(home string, files []string, now time.Time, logEvent func(string, map[string]any)) error {
	return errors.Join(recoverStale(home, files, now, logEvent), mootMoved(home, files, logEvent))
}

func recoverStale(home string, files []string, now time.Time, logEvent func(string, map[string]any)) error {
	db, err := OpenWrite(Path(home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	read, err := OpenRead(Path(home, "common"))
	if err != nil {
		return err
	}
	defer read.Close()
	claims, err := column(read, "SELECT claim FROM consumed WHERE state = 'claimed' AND ts < ?",
		now.Add(-staleAfter).Format(logx.TimeFormat))
	if err != nil || len(claims) == 0 {
		return err
	}
	// Only claims of dead processes. The locks stay until the rows are settled,
	// and they come before the applied rows: a live claimer can still add one.
	var dead []string
	var errs []error
	for _, claim := range claims {
		f, free, err := tryClaim(home, claim)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if free {
			defer f.Close() // nil without a lock file, which Close accepts
			dead = append(dead, claim)
		}
	}
	if len(dead) == 0 {
		return errors.Join(errs...)
	}
	applied, err := appliedClaims(files)
	if err != nil {
		return err // an unread file must not release a claim
	}
	// Before the common file is locked: it can be the second target.
	finished, err := finishEdges(home, files, dead, applied, logEvent)
	return errors.Join(append(errs, err, settleClaims(db, finished, applied, logEvent))...)
}

// finishEdges does the rest of the writes of each claim that a file applied. It
// gives the claims to settle: a claim that failed stays claimed.
func finishEdges(home string, files, claims []string, applied map[string]bool,
	logEvent func(string, map[string]any)) (finished []string, err error) {
	var errs []error
	for _, claim := range claims {
		if applied[claim] {
			err := finishArchive(home, files, claim)
			if err == nil {
				err = finishReplaced(home, files, claim, logEvent)
			}
			if err == nil {
				err = finishMove(home, files, claim, logEvent)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("claim %s: %w", claim, err))
				continue
			}
		}
		finished = append(finished, claim)
	}
	return finished, errors.Join(errs...)
}

// settleClaims ends each applied claim and releases each other one.
func settleClaims(db *sql.DB, claims []string, applied map[string]bool, logEvent func(string, map[string]any)) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var released []string
	for _, claim := range claims {
		// The claimer can have ended its claim since the read above.
		query := "UPDATE consumed SET state = 'done' WHERE claim = ? AND state = 'claimed'"
		if !applied[claim] {
			query = "DELETE FROM consumed WHERE claim = ? AND state = 'claimed'"
		}
		res, err := tx.Exec(query, claim)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 1 && !applied[claim] {
			released = append(released, claim)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, claim := range released {
		logEvent("claim_released", map[string]any{"claim": claim})
	}
	return nil
}

// finishArchive retires each old entry that the answer of claim replaced and
// that is still live, only in the file that the prefix of its id names, as pa
// answer does. An old entry that moved is the entry that moved_to names, also
// after more moves. The answer closed its conflict at the time of its applied row.
func finishArchive(home string, files []string, claim string) error {
	for _, path := range files {
		db, err := OpenRead(path)
		if err != nil {
			return err
		}
		rows, err := Rows(db, `SELECT c.old_id, c.close_source, e.changed_chain FROM conflicts c
			JOIN applied a ON a.ts = c.closed_at JOIN entries e ON e.id = c.new_id
			WHERE a.claim = ? AND c.status = 'use_new'`, claim)
		if err := errors.Join(err, db.Close()); err != nil {
			return err
		}
		for _, r := range rows {
			id, err := FollowMoved(fmt.Sprint(r["old_id"]), inFiles(files))
			if err != nil {
				return err
			}
			target, err := fileOf(home, id)
			if err != nil {
				return err
			}
			// No row, or a row whose file holds no schema: nothing to retire.
			if !slices.Contains(files, target) {
				continue
			}
			if err := retireIn(home, target, id,
				fmt.Sprint(r["changed_chain"]), fmt.Sprint(r["close_source"])); err != nil {
				return err
			}
		}
	}
	return nil
}

// finishReplaced archives each entry that a review answer of claim replaced and
// that is still live: the answer keeps the new entry of a changed line, and its
// waiting links name them (12.5). The answered question is the mark that the
// first write left. It is no move: the old entry gets no moved_to.
func finishReplaced(home string, files []string, claim string, logEvent func(string, map[string]any)) error {
	for _, path := range files {
		rows, err := fileRows(path, `SELECT l.to_id, e.changed_chain, q.answer_source, a.ts FROM applied a
			JOIN questions q ON q.answered_at = a.ts AND q.status = 'answered' AND q.reasons LIKE '["review"%'
				AND q.answer IN ('Critical', 'Important', 'Normal')
			JOIN entries e ON e.id = q.entry_id
			JOIN links l ON l.from_id = e.id AND l.type = 'replaces' AND l.source = ?
			WHERE a.claim = ?`, WaitingLink, claim)
		if err != nil {
			return err
		}
		for _, r := range rows {
			id, err := entryAt(files, fmt.Sprint(r["to_id"]), r["ts"])
			if err != nil {
				return err
			}
			target, err := fileOf(home, id)
			if err != nil {
				return err
			}
			if !slices.Contains(files, target) {
				continue
			}
			from := ""
			if err := writeIn(home, target, func(tx *sql.Tx, now time.Time) (err error) {
				from, err = archiveAnswered(tx, edge{id, nil, r["changed_chain"], r["answer_source"],
					now.Format(logx.TimeFormat)})
				return err
			}); err != nil {
				return err
			}
			if from != "" {
				project, _, _ := strings.Cut(id, "-")
				logEvent("status", map[string]any{"chain": r["changed_chain"], "project": project, "id": id,
					"field": "status", "from": from, "to": "archived", "actor": "owner", "source": r["answer_source"]})
			}
		}
	}
	return nil
}

// archiveAnswered archives the replaced entry e.old as the answer does, and
// gives the status that it had, or "" for one that is not live. Its questions and
// conflicts become moot, and so does the question of each save that waited on a
// conflict with it: the caller asks again or ends the hold (4.10 Moot).
func archiveAnswered(tx *sql.Tx, e edge) (from string, err error) {
	err = tx.QueryRow("SELECT status FROM entries WHERE id = ? AND status IN ('active', 'proposed')", e.old).Scan(&from)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err == nil {
		_, err = archiveEdge(tx, e)
	}
	if err != nil {
		return "", err
	}
	for _, q := range []string{
		`UPDATE questions SET status = 'moot', answered_at = ?1, answer_source = ?2
			WHERE entry_id = ?3 AND status = 'pending'`,
		`UPDATE conflicts SET status = 'moot', closed_at = ?1, close_source = ?2
			WHERE status = 'open' AND (new_id = ?3 OR old_id = ?3)`,
		`UPDATE questions SET status = 'moot', answered_at = ?1, answer_source = ?2 WHERE status = 'pending'
			AND conflict_id IN (SELECT id FROM conflicts WHERE status = 'moot' AND old_id = ?3)`,
	} {
		if _, err := tx.Exec(q, e.at, e.source, e.old); err != nil {
			return "", err
		}
	}
	return from, nil
}

// entryAt is the entry that stood for id at the time at: it follows the moves and
// each replaces link of that time or before, but no link of the import.
func entryAt(files []string, id string, at any) (string, error) {
	all := inFiles(files)
	for range MaxHops {
		next, err := all(`SELECT from_id AS id, created_at FROM links WHERE type = 'replaces'
			AND source NOT GLOB 'migration*' AND to_id = ?1 AND created_at <= ?2
			UNION ALL SELECT moved_to, '' FROM entries WHERE id = ?1 AND moved_to IS NOT NULL`, id, at)
		if err != nil || len(next) == 0 {
			return id, err
		}
		id = fmt.Sprint(slices.MaxFunc(next, func(x, y map[string]any) int {
			return strings.Compare(fmt.Sprint(x["created_at"]), fmt.Sprint(y["created_at"]))
		})["id"])
	}
	return id, nil
}

// fileOf is the store file of the prefix of an entry id, or "" for a prefix
// that has no project.
func fileOf(home, id string) (string, error) {
	db, err := OpenRead(Path(home, "common"))
	if err != nil {
		return "", err
	}
	defer db.Close()
	prefix, _, _ := strings.Cut(id, "-")
	keys, err := column(db, "SELECT project_key FROM projects WHERE prefix = ?", prefix)
	if err != nil || len(keys) == 0 {
		return "", err
	}
	return Path(home, keys[0]), nil
}

func retireIn(home, path, id, chain, source string) error {
	return writeIn(home, path, func(tx *sql.Tx, now time.Time) error {
		return Retire(tx, id, now, chain, source)
	})
}

// writeIn runs edit in one write transaction on the store file at path.
func writeIn(home, path string, edit func(*sql.Tx, time.Time) error) error {
	db, err := OpenWrite(path)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now, _ := paths.Now(home) // read after the lock (F10-5)
	if err := edit(tx, now); err != nil {
		return err
	}
	return tx.Commit()
}

// finishMove does the archive edge of a move or a merge (2.1): each entry that a
// links row with the mark of claim names, only in the file that the prefix of
// its id names. The row is in the file of the new entry. Each entry that it
// archives gets its log lines.
func finishMove(home string, files []string, claim string, logEvent func(string, map[string]any)) error {
	for _, path := range files {
		db, err := OpenRead(path)
		if err != nil {
			return err
		}
		moves, err := Rows(db, `SELECT l.to_id, e.id, e.changed_chain, e.status_source FROM links l
			JOIN entries e ON e.id = l.from_id WHERE l.type = 'replaces' AND l.source = 'move:' || ?`, claim)
		if err := errors.Join(err, db.Close()); err != nil {
			return err
		}
		for _, m := range moves {
			target, err := fileOf(home, fmt.Sprint(m["to_id"]))
			if err != nil {
				return err
			}
			// No row, or a row whose file holds no schema: nothing to archive.
			if !slices.Contains(files, target) {
				continue
			}
			changed := false
			if err := writeIn(home, target, func(tx *sql.Tx, now time.Time) (err error) {
				changed, err = archiveMoved(tx, claim, m, now)
				return err
			}); err != nil {
				return err
			}
			if changed {
				logMove(m, logEvent)
			}
		}
	}
	return nil
}

// logMove writes the two log lines of a move that recovery finished, as pa
// answer writes them. move is a row of finishMove.
func logMove(move map[string]any, logEvent func(string, map[string]any)) {
	newID, old := fmt.Sprint(move["id"]), fmt.Sprint(move["to_id"])
	project, _, _ := strings.Cut(newID, "-")
	logEvent("move", map[string]any{"chain": move["changed_chain"], "project": project, "old_id": old, "new_id": newID})
	project, _, _ = strings.Cut(old, "-")
	logEvent("status", map[string]any{"chain": move["changed_chain"], "project": project, "id": old,
		"field": "moved_to", "from": "", "to": newID, "actor": "owner", "source": move["status_source"]})
}

// archiveMoved archives the old entry move["to_id"] with moved_to = the new
// entry move["id"], marks claim applied in this file and reports true. An entry
// that is not active or proposed stays. It closes no conflict, so it is not
// Retire.
func archiveMoved(tx *sql.Tx, claim string, move map[string]any, now time.Time) (bool, error) {
	old, source := move["to_id"], move["status_source"]
	at := now.Format(logx.TimeFormat)
	changed, err := archiveEdge(tx, edge{old, move["id"], move["changed_chain"], source, at})
	if err != nil || !changed {
		return false, err
	}
	if _, err := tx.Exec(`UPDATE questions SET status = 'moot', answered_at = ?, answer_source = ?
		WHERE entry_id = ? AND status = 'pending'`, at, source, old); err != nil {
		return false, err
	}
	_, err = tx.Exec("INSERT OR IGNORE INTO applied (claim, ts) VALUES (?, ?)", claim, at)
	return err == nil, err
}

// Retire takes a replaced entry out of use: active to archived, proposed to
// rejected. Its pending question becomes moot and its open conflicts close
// (4.10 Moot). An entry that this file lacks, or that is not live, stays.
func Retire(tx *sql.Tx, id string, now time.Time, chain, source string) error {
	var kind, text, why, priority, status string
	var rev int
	err := tx.QueryRow(`SELECT kind, text, why, priority, status, rev FROM entries
		WHERE id = ? AND status IN ('active', 'proposed')`, id).Scan(&kind, &text, &why, &priority, &status, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	next := "archived"
	if status == "proposed" {
		next = "rejected"
	}
	at := now.Format(logx.TimeFormat)
	if _, err := tx.Exec(`UPDATE entries SET status = ?, hold = 0, changed_at = ?, changed_chain = ?,
		status_source = ?, content_hash = ? WHERE id = ?`, next, at, chain, source,
		ContentHash(kind, text, why, priority, next, 0, rev), id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE questions SET status = 'moot', answered_at = ?, answer_source = ?
		WHERE entry_id = ? AND status = 'pending'`, at, source, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE conflicts SET status = CASE WHEN new_id = ?1 AND ?2 = 'rejected' THEN 'keep_old'
		ELSE 'moot' END, closed_at = ?3, close_source = ?4 WHERE status = 'open' AND (new_id = ?1 OR old_id = ?1)`,
		id, next, at, source); err != nil {
		return err
	}
	// The question of a conflict against this entry stands on the new entry.
	_, err = tx.Exec(`UPDATE questions SET status = 'moot', answered_at = ?1, answer_source = ?2 WHERE status = 'pending'
		AND conflict_id IN (SELECT id FROM conflicts WHERE status = 'moot' AND old_id = ?3)`, at, source, id)
	return err
}

// FollowMoved gives the id of the entry that id names after its moves (2.2). all
// runs a query on every store file.
func FollowMoved(id string, all func(string, ...any) ([]map[string]any, error)) (string, error) {
	for range MaxHops {
		rows, err := all("SELECT moved_to FROM entries WHERE id = ? AND status = 'archived' AND moved_to IS NOT NULL", id)
		if err != nil || len(rows) == 0 {
			return id, err
		}
		id = fmt.Sprint(rows[0]["moved_to"])
	}
	return id, nil
}

func fileRows(path, q string, args ...any) ([]map[string]any, error) {
	db, err := OpenRead(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return Rows(db, q, args...)
}

// inFiles runs a query on each of the files.
func inFiles(files []string) func(string, ...any) ([]map[string]any, error) {
	return func(q string, args ...any) (out []map[string]any, err error) {
		for _, path := range files {
			rows, err := fileRows(path, q, args...)
			if err != nil {
				return nil, err
			}
			out = append(out, rows...)
		}
		return out, nil
	}
}

// mootMoved writes moot on each pending conflict question whose old entry moved
// and whose moved copy is no longer active or proposed, and closes its conflict
// (4.10). A copy that moved on, past the hop limit of FollowMoved, did not end.
func mootMoved(home string, files []string, logEvent func(string, map[string]any)) error {
	all := inFiles(files)
	for _, path := range files {
		open, err := fileRows(path, `SELECT q.id, q.entry_id, q.conflict_id, c.old_id FROM questions q
			JOIN conflicts c ON c.id = q.conflict_id WHERE q.status = 'pending'`)
		if err != nil {
			return err
		}
		for _, q := range open {
			old := fmt.Sprint(q["old_id"])
			id, err := FollowMoved(old, all)
			if err != nil {
				return err
			}
			if id == old {
				continue
			}
			gone, err := all(`SELECT COALESCE(status_source, '') AS status_source, changed_chain FROM entries
				WHERE id = ? AND status NOT IN ('active', 'proposed')
				AND (status <> 'archived' OR moved_to IS NULL)`, id)
			if err != nil {
				return err
			}
			if len(gone) == 0 {
				continue
			}
			closed, err := mootQuestion(home, path, q["id"], q["conflict_id"], gone[0]["status_source"])
			if err != nil {
				return err
			}
			if closed {
				project, _, _ := strings.Cut(fmt.Sprint(q["entry_id"]), "-")
				logEvent("conflict_close", map[string]any{"chain": gone[0]["changed_chain"], "project": project,
					"conflict_id": q["conflict_id"], "new_id": q["entry_id"], "old_id": id,
					"close_source": gone[0]["status_source"]})
			}
		}
	}
	return nil
}

// mootQuestion reports whether it closed the conflict.
func mootQuestion(home, path string, question, conflict, source any) (closed bool, err error) {
	err = writeIn(home, path, func(tx *sql.Tx, now time.Time) error {
		at := now.Format(logx.TimeFormat)
		if _, err := tx.Exec(`UPDATE questions SET status = 'moot', answered_at = ?, answer_source = ?
			WHERE id = ? AND status = 'pending'`, at, source, question); err != nil {
			return err
		}
		res, err := tx.Exec(`UPDATE conflicts SET status = 'moot', closed_at = ?, close_source = ?
			WHERE id = ? AND status = 'open'`, at, source, conflict)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		closed = n > 0
		return err
	})
	return closed && err == nil, err
}

// StoppedWrite reports an unfinished claim that moved the entry id, or that
// closed a conflict "Use new" against it (2.1): the old entry of the conflict, or
// the moved copy that the replaces link of the answer names. Under the answer
// lock that write stopped between two files, and recovery finishes it.
func StoppedWrite(home string, files []string, id string) (bool, error) {
	for _, path := range files {
		wrote, err := fileRows(path, `SELECT substr(source, 6) AS claim, '' AS source FROM links
			WHERE to_id = ?1 AND source GLOB 'move:*'
			UNION ALL SELECT '', close_source FROM conflicts WHERE old_id = ?1 AND status = 'use_new'
			UNION ALL SELECT '', source FROM links WHERE to_id = ?1 AND type = 'replaces'`, id)
		if err != nil {
			return false, err
		}
		for _, w := range wrote {
			claimed, err := fileRows(Path(home, "common"), `SELECT 1 FROM consumed WHERE state = 'claimed'
				AND (claim = ? OR source_id = ? AND command = 'answer')`, w["claim"], w["source"])
			if err != nil || len(claimed) > 0 {
				return len(claimed) > 0, err
			}
		}
	}
	return false, nil
}

// ContentHash is entries.content_hash.
func ContentHash(kind, text, why, priority, status string, hold, rev int) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%s|%s|%s|%s|%d|%d", kind, text, why, priority, status, hold, rev))
	return fmt.Sprintf("%x", sum)
}

func appliedClaims(files []string) (map[string]bool, error) {
	applied := map[string]bool{}
	for _, path := range files {
		db, err := OpenRead(path)
		if err != nil {
			return nil, err
		}
		claims, err := column(db, "SELECT claim FROM applied")
		if err := errors.Join(err, db.Close()); err != nil {
			return nil, err
		}
		for _, c := range claims {
			applied[c] = true
		}
	}
	return applied, nil
}

// column returns the one text column of a query.
func column(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, query string, args ...any) (out []string, err error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
