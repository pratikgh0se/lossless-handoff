package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
)

// Move is the move of one entry into another file (10.3).
type Move struct {
	Old, Status          string // the entry to move and the status of its copy
	Priority             string // of the copy
	ProjectID            int64  // of the target file
	Claim, Chain, Source string // of the owner write that moves
	Now                  time.Time
}

// CopyMoved writes in tx, the transaction of the target file, the entry m.Old of
// src as a new entry with its sources and its vector, origin move. It writes the
// links row that recovery reads (2.1) in the same transaction and returns the
// new id. The caller writes the word index row.
func CopyMoved(tx *sql.Tx, src Querier, m Move) (string, error) {
	rows, err := Rows(src, `SELECT kind, text, why, tokens, neg, trust, labels, imported_unverified,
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
		m.Priority, m.Status, 0, int(rev))
	if _, err := tx.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status,
		trust, origin, labels, imported_unverified, created_at, created_sid, created_chain, changed_at, changed_chain,
		status_source, rev, content_hash) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'move', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, m.ProjectID, num, e["kind"], e["text"], e["why"], e["tokens"], e["neg"], m.Priority, m.Status,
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
	return copyNote(tx, src, old, id)
}

// copyNote copies the note row of a handoff.
func copyNote(tx *sql.Tx, src Querier, old, id string) error {
	notes, err := Rows(src, `SELECT title, done_so_far, next_step, verify, refs, state, author_chain, closed_by_chain,
		closed_at FROM handoff_notes WHERE entry_id = ?`, old)
	if err != nil {
		return err
	}
	for _, n := range notes {
		if _, err := tx.Exec(`INSERT INTO handoff_notes (entry_id, title, done_so_far, next_step, verify, refs, state,
			author_chain, closed_by_chain, closed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, n["title"],
			n["done_so_far"], n["next_step"], n["verify"], n["refs"], n["state"], n["author_chain"],
			n["closed_by_chain"], n["closed_at"]); err != nil {
			return err
		}
	}
	return nil
}

// ArchiveOld archives the moved entry with moved_to = id, in the transaction of
// its file.
func ArchiveOld(tx *sql.Tx, m Move, id string) error {
	changed, err := archiveEdge(tx, edge{m.Old, id, m.Chain, m.Source, m.Now.Format(logx.TimeFormat)})
	if err == nil && !changed {
		err = fmt.Errorf("move %s: the entry is not live", m.Old)
	}
	return err
}

// edge is the archive edge of a move: old goes to moved_to = id.
type edge struct {
	old, id, chain, source any
	at                     string
}

// archiveEdge archives an active or proposed entry and reports whether it did.
// It closes no conflict.
func archiveEdge(tx *sql.Tx, e edge) (bool, error) {
	var kind, text, why, priority string
	var rev int
	err := tx.QueryRow(`SELECT kind, text, why, priority, rev FROM entries
		WHERE id = ? AND status IN ('active', 'proposed')`, e.old).Scan(&kind, &text, &why, &priority, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(`UPDATE entries SET status = 'archived', hold = 0, moved_to = ?, changed_at = ?,
		changed_chain = ?, status_source = ?, content_hash = ? WHERE id = ?`, e.id, e.at, e.chain, e.source,
		ContentHash(kind, text, why, priority, "archived", 0, rev), e.old)
	if err == nil && kind == "handoff" { // the next note of its chat must not open the archived one again
		_, err = tx.Exec(`UPDATE handoff_notes SET state = 'withdrawn', closed_by_chain = ?, closed_at = ?
			WHERE entry_id = ? AND state = 'open'`, e.chain, e.at, e.old)
	}
	return err == nil, err
}
