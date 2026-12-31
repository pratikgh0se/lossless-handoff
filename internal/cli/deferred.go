package cli

// The questions of the held distiller entries that the save left without one,
// because their file had maxPending distiller questions (LLD 4.8, G.1).

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// beforeDeferred runs between the read and the write transaction of deferredIn.
// Only a test changes it.
var beforeDeferred = func() {}

// waiting selects the held distiller entries with no pending question.
const waiting = `SELECT id, project_id, kind, priority, text, why FROM entries e
	WHERE origin = 'distiller' AND status = 'proposed' AND hold = 1
	AND NOT EXISTS (SELECT 1 FROM questions q WHERE q.entry_id = e.id AND q.status = 'pending')`

// freeSlots is how many more distiller questions a store file takes.
func freeSlots(db store.Querier) (int, error) {
	rows, err := store.Rows(db, `SELECT q.id FROM questions q JOIN entries e ON e.id = q.entry_id
		WHERE q.status = 'pending' AND e.origin = 'distiller' LIMIT ?`, maxPending)
	return maxPending - len(rows), err
}

// deferredQuestions does every store file, also after an error in one of them.
// A project that cannot be read would else stop the others each night.
func (a *app) deferredQuestions() error {
	var errs []error
	for _, path := range a.files {
		if err := a.deferredIn(path); err != nil {
			errs = append(errs, fmt.Errorf("questions of %s: %w", filepath.Base(path), err))
		}
	}
	return errors.Join(errs...)
}

// deferred is the question of one waiting entry, not yet tagged.
type deferred struct {
	parts   questionParts
	reasons []string
}

// deferredIn asks about the oldest waiting entries of one store file that fit
// its free slots.
func (a *app) deferredIn(path string) error {
	// Reads of other files come before the lock (4.4).
	list, err := a.readDeferred(path)
	if err != nil || len(list) == 0 {
		return err
	}
	asked, err := a.askedBefore(path)
	if err != nil {
		return err
	}
	beforeDeferred()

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
	made, err := a.askDeferred(tx, list, asked)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, fields := range made {
		a.logEvent("question", fields)
	}
	return nil
}

// askDeferred inserts the questions of list that still hold under the lock, and
// gives their log lines.
func (a *app) askDeferred(tx *sql.Tx, list []deferred, asked askedQuestions) (made []map[string]any, err error) {
	own, err := questionsOf(tx)
	if err != nil {
		return nil, err
	}
	asked.add(own)
	free, err := freeSlots(tx)
	if err != nil {
		return nil, err
	}
	now := a.clock().Format(logx.TimeFormat)
	for _, d := range list {
		if len(made) >= free {
			break
		}
		// Another writer can have changed the entry since it was read.
		still, err := store.Rows(tx, waiting+" AND id = ?", d.parts.id)
		if err != nil {
			return nil, err
		}
		if len(still) == 0 {
			continue
		}
		q := &question{ID: store.ULIDAfter(a.now, asked.newest), Tag: newTag(asked.tags), Reasons: d.reasons}
		q.Text, q.Options, q.Strict = d.parts.build(d.reasons, q.Tag)
		var conflictID any
		if d.reasons[0] == "conflict" {
			conflictID = d.parts.conflict.ID
		}
		if err := insertQuestion(tx, q, d.parts.id, conflictID, nil, now); err != nil {
			return nil, err
		}
		asked.add([]map[string]any{{"id": q.ID, "tag": q.Tag}})
		prefix, _, _ := strings.Cut(d.parts.id, "-")
		made = append(made, map[string]any{"chain": "", "project": prefix, "question_id": q.ID,
			"entry_id": d.parts.id, "reasons": q.Reasons})
	}
	return made, nil
}

// readDeferred builds the questions of a store file from its stored state, the
// oldest entry first.
func (a *app) readDeferred(path string) ([]deferred, error) {
	db, err := store.OpenRead(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	free, err := freeSlots(db)
	if err != nil || free <= 0 {
		return nil, err
	}
	rows, err := store.Rows(db, waiting+" ORDER BY created_at, num LIMIT ?", free)
	if err != nil {
		return nil, err
	}
	var out []deferred
	for _, r := range rows {
		id, priority := fmt.Sprint(r["id"]), fmt.Sprint(r["priority"])
		projectID, _ := r["project_id"].(int64)
		p, err := a.storedParts(&asked{path: path, entryID: id, projectID: projectID,
			kind: fmt.Sprint(r["kind"]), body: fmt.Sprint(r["text"]), why: fmt.Sprint(r["why"])}, true)
		if err != nil {
			return nil, err
		}
		if p.conflict, err = a.openConflict(db, id); err != nil {
			return nil, err
		}
		reasons := openReasons(p.conflict != nil, priority, path == store.Path(a.home, "common"), p.flags)
		if len(reasons) == 0 {
			reasons = []string{"flag"} // the owner decides; code never releases the entry
		}
		out = append(out, deferred{p, reasons})
	}
	return out, nil
}

// openConflict is the open conflict of a new entry whose old entry, in any store
// file, is still active or proposed, or nil.
func (a *app) openConflict(db store.Querier, id string) (*conflict, error) {
	rows, err := store.Rows(db, "SELECT id, old_id, type FROM conflicts WHERE new_id = ? AND status = 'open'", id)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	c := &conflict{ID: fmt.Sprint(rows[0]["id"]), Type: fmt.Sprint(rows[0]["type"])}
	if c.With, err = store.FollowMoved(fmt.Sprint(rows[0]["old_id"]), a.queryAll); err != nil {
		return nil, err
	}
	old, err := a.queryAll("SELECT text, why, status FROM entries WHERE id = ?", c.With)
	if err != nil || len(old) == 0 {
		return nil, err
	}
	if s := old[0]["status"]; s != "active" && s != "proposed" {
		return nil, nil
	}
	// The old entry's words are cleaned before they go into a new question.
	c.OldText, c.OldWhy = owner.Deliver(fmt.Sprint(old[0]["text"])), owner.Deliver(fmt.Sprint(old[0]["why"]))
	return c, nil
}
