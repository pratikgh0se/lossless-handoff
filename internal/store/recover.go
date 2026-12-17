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

// staleAfter is the age a claim must have before recovery looks at it (2.1).
const staleAfter = 30 * time.Second

// RecoverClaims finishes or releases each stale claim of the common file (2.1
// recovery) whose claim lock is free. files are the store files that hold a schema. A claim that no file
// applied is released. An applied one is done, after the archive edge of a "Use
// new" answer, which can have a second target file.
func RecoverClaims(home string, files []string, now time.Time, logEvent func(string, map[string]any)) error {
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
	for _, claim := range claims {
		f, free, err := tryClaim(home, claim)
		if err != nil {
			return err
		}
		if free {
			defer f.Close() // nil without a lock file, which Close accepts
			dead = append(dead, claim)
		}
	}
	if claims = dead; len(claims) == 0 {
		return nil
	}
	applied, err := appliedClaims(files)
	if err != nil {
		return err // an unread file must not release a claim
	}
	// Before the common file is locked: it can be the second target.
	for _, claim := range claims {
		if applied[claim] {
			if err := finishArchive(home, files, claim); err != nil {
				return err
			}
		}
	}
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
// answer does. The answer closed its conflict at the time of its applied row.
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
			id := fmt.Sprint(r["old_id"])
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
	if err := Retire(tx, id, now, chain, source); err != nil {
		return err
	}
	return tx.Commit()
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
	_, err = tx.Exec(`UPDATE conflicts SET status = CASE WHEN new_id = ?1 AND ?2 = 'rejected' THEN 'keep_old'
		ELSE 'moot' END, closed_at = ?3, close_source = ?4 WHERE status = 'open' AND (new_id = ?1 OR old_id = ?1)`,
		id, next, at, source)
	return err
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
