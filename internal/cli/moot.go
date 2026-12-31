package cli

// The entry of a conflict question that recovery made moot (LLD 4.10 Moot).

import (
	"errors"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// held selects the moot question of each entry that a moot conflict left
// proposed, with hold 1 and no pending question.
const held = `SELECT q.id, q.answer_source FROM questions q JOIN conflicts c ON c.id = q.conflict_id AND c.status = 'moot'
	JOIN entries e ON e.id = q.entry_id AND e.status = 'proposed' AND e.hold = 1
	WHERE q.status = 'moot' AND NOT EXISTS (SELECT 1 FROM questions p WHERE p.entry_id = e.id AND p.status = 'pending')`

// recoverClaims is store.RecoverClaims, then the next question or the end of the
// hold of each entry whose conflict became moot. It reads the store state, so a
// run after a kill does what is left.
func (a *app) recoverClaims() error {
	if err := store.RecoverClaims(a.home, a.files, a.now, a.logEvent); err != nil {
		return err
	}
	var errs []error
	for _, path := range a.files {
		rows, err := query(path, held)
		if err != nil {
			return err
		}
		for _, r := range rows {
			errs = append(errs, a.afterMoot(path, r["id"], r["answer_source"]))
		}
	}
	return errors.Join(errs...)
}

// afterMoot asks for the reasons that stay after the moot question id, with the
// same chain; with none it ends the hold (3.1).
func (a *app) afterMoot(path string, id, source any) error {
	q, err := a.movedQuestion(path, id)
	if err != nil {
		return err
	}
	var flags []string
	if slices.Contains(q.reasons, "flag") {
		flags = []string{"flag"}
	}
	var next *question
	if reasons := openReasons(false, q.priority, path == store.Path(a.home, "common"), flags); len(reasons) > 0 {
		chain, _ := q.chain.(string)
		if next, err = a.reask(q, reasons, chain); err != nil {
			return err
		}
	}
	db, err := store.OpenWrite(path)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Another process can have done it since the read.
	still, err := store.Rows(tx, held+" AND q.id = ?", id)
	if err != nil || len(still) == 0 {
		return err
	}
	now := a.clock().Format(logx.TimeFormat)
	if next != nil {
		err = insertQuestion(tx, next, q.entryID, nil, q.chain, now)
	} else {
		_, err = tx.Exec(`UPDATE entries SET hold = 0, changed_at = ?1, content_hash = ?2,
			status_source = ?3 WHERE id = ?4`, now,
			store.ContentHash(q.kind, q.body, q.why, q.priority, q.state, 0, q.rev), source, q.entryID)
	}
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	prefix, _, _ := strings.Cut(q.entryID, "-")
	if next != nil {
		a.logEvent("question", map[string]any{"chain": q.chain, "project": prefix, "question_id": next.ID,
			"entry_id": q.entryID, "reasons": next.Reasons})
		return nil
	}
	a.logEvent("status", map[string]any{"chain": q.chain, "project": prefix, "id": q.entryID, "field": "hold",
		"from": 1, "to": 0, "actor": "code", "source": source})
	return nil
}
