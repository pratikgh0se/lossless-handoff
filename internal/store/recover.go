package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
)

// staleAfter is the age after which a claim has no live writer (2.1).
const staleAfter = 30 * time.Second

// RecoverClaims finishes or releases each stale claim of the common file (2.1
// recovery). files are the store files that hold a schema. In S1 a claim has one
// target file, so no half-applied move exists: a claim that a file applied is
// done.
func RecoverClaims(home string, files []string, now time.Time, logEvent func(string, map[string]any)) error {
	db, err := OpenWrite(Path(home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	claims, err := column(tx, "SELECT claim FROM consumed WHERE state = 'claimed' AND ts < ?",
		now.Add(-staleAfter).Format(logx.TimeFormat))
	if err != nil || len(claims) == 0 {
		return err
	}
	applied, err := appliedClaims(files)
	if err != nil {
		return err // an unread file must not release a claim
	}
	var released []string
	for _, claim := range claims {
		query := "UPDATE consumed SET state = 'done' WHERE claim = ?"
		if !applied[claim] {
			query = "DELETE FROM consumed WHERE claim = ?"
			released = append(released, claim)
		}
		if _, err := tx.Exec(query, claim); err != nil {
			return err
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
