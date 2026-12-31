package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
)

// Move is the move of one entry into another file (10.3).
type Move struct {
	Old, Status          string // the entry to move and the status of its copy
	ProjectID            int64  // of the target file
	Claim, Chain, Source string // of the owner write that moves
	Now                  time.Time
}

// CopyMoved writes in tx, the transaction of the target file, the entry m.Old of
// src as a new entry with its sources and its vector, origin move. It writes the
// links row that recovery reads (2.1) in the same transaction and returns the
// new id. The caller writes the word index row.
func CopyMoved(tx *sql.Tx, src Querier, m Move) (string, error) {
	rows, err := Rows(src, `SELECT kind, text, why, tokens, neg, priority, trust, labels, imported_unverified,
		created_at, created_sid, created_chain, rev FROM entries WHERE id = ?`, m.Old)
	if err != nil || len(rows) == 0 {
		return "", fmt.Errorf("move %s: no entry: %v", m.Old, err)
	}
	e := rows[0]
	id, num, err := NextEntryID(tx)
	if err != nil {
		return "", err
	}
	at := m.Now.Format(logx.TimeFormat)
	rev, _ := e["rev"].(int64)
	hash := ContentHash(fmt.Sprint(e["kind"]), fmt.Sprint(e["text"]), fmt.Sprint(e["why"]),
		fmt.Sprint(e["priority"]), m.Status, 0, int(rev))
	if _, err := tx.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status,
		trust, origin, labels, imported_unverified, created_at, created_sid, created_chain, changed_at, changed_chain,
		status_source, rev, content_hash) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'move', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, m.ProjectID, num, e["kind"], e["text"], e["why"], e["tokens"], e["neg"], e["priority"], m.Status,
		e["trust"], e["labels"], e["imported_unverified"], e["created_at"], e["created_sid"], e["created_chain"],
		at, m.Chain, m.Source, rev, hash); err != nil {
		return "", err
	}
	if err := copyParts(tx, src, m.Old, id); err != nil {
		return "", err
	}
	_, err = tx.Exec("INSERT INTO links (from_id, to_id, type, created_at, source) VALUES (?, ?, 'replaces', ?, ?)",
		id, m.Old, at, "move:"+m.Claim)
	return id, err
}

// copyParts copies the sources and the vector of the entry old to the entry id.
func copyParts(tx *sql.Tx, src Querier, old, id string) error {
	sources, err := Rows(src, `SELECT quote, source_id, source_kind, verified, created_at FROM sources
		WHERE entry_id = ? ORDER BY id`, old)
	if err != nil {
		return err
	}
	for _, s := range sources {
		if _, err := tx.Exec(`INSERT INTO sources (entry_id, quote, source_id, source_kind, verified, created_at)
			VALUES (?, ?, ?, ?, ?, ?)`, id, s["quote"], s["source_id"], s["source_kind"], s["verified"],
			s["created_at"]); err != nil {
			return err
		}
	}
	vecs, err := Rows(src, "SELECT model, vec FROM entry_vecs WHERE entry_id = ?", old)
	if err != nil {
		return err
	}
	for _, v := range vecs {
		if _, err := tx.Exec("INSERT INTO entry_vecs (entry_id, model, vec) VALUES (?, ?, ?)",
			id, v["model"], v["vec"]); err != nil {
			return err
		}
	}
	return nil
}

// ArchiveOld archives the moved entry with moved_to = id, in the transaction of
// its file. It closes no conflict.
func ArchiveOld(tx *sql.Tx, m Move, id string) error {
	var kind, text, why, priority string
	var rev int
	if err := tx.QueryRow("SELECT kind, text, why, priority, rev FROM entries WHERE id = ?", m.Old).
		Scan(&kind, &text, &why, &priority, &rev); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE entries SET status = 'archived', hold = 0, moved_to = ?, changed_at = ?,
		changed_chain = ?, status_source = ?, content_hash = ? WHERE id = ?`, id, m.Now.Format(logx.TimeFormat),
		m.Chain, m.Source, ContentHash(kind, text, why, priority, "archived", 0, rev), m.Old)
	return err
}
