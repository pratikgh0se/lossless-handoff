package cli

// `pa confirm` and `pa reject` (3.1, 4.12, 11.1): the proposed → active and
// proposed → rejected edges, and the questions that a confirm asks or answers.

import (
	"database/sql"
	"errors"
	"flag"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// confirm is `pa confirm <id> [--quote q]`.
func (a *app) confirm(args []string) error { return a.decide("confirm", textrules.Confirm, args) }

// reject is `pa reject <id> [--quote q]`.
func (a *app) reject(args []string) error { return a.decide("reject", textrules.Reject, args) }

// decide runs confirm or reject and prints the result or the refusal.
func (a *app) decide(command string, action textrules.Action, args []string) error {
	ref, quote, err := ownerArgs(flag.NewFlagSet(command, flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	o, err := a.order(command, textrules.Command{Action: action}, ref, quote)
	if err != nil {
		return err
	}
	out, err := a.decided(o)
	var full *levelFull
	var no refusal
	switch {
	case errors.As(err, &full):
		ask, err := a.askLevelFull(full, o.id)
		if err != nil {
			return err
		}
		return a.refuse("level_full", map[string]any{"level": full.level.name, "ask": ask})
	case errors.As(err, &no):
		return a.refuse(string(no), nil)
	case err != nil:
		return err
	}
	return a.printJSON(out)
}

// decided does what o orders on its entry and gives the result.
func (a *app) decided(o ownerOrder) (map[string]any, error) {
	e, marked, err := a.decidedEntry(o)
	if err != nil {
		return nil, err
	}
	// An imported entry changes by a pop-up answer only (11.1).
	if marked && (e.state == "active" || e.state == "proposed") {
		q, _, err := a.askReview(o.path, o.id, o.chain)
		if err != nil {
			return nil, err
		}
		return askedResult(o.id, e.state, q), nil
	}
	if e.state != "proposed" {
		return nil, refusal("not_proposed")
	}
	if o.command == "reject" {
		return a.changeProposed(o, rejectEdit(o.id), "rejected")
	}
	q, err := a.firstQuestion([]string{o.path}, "entry_id = ? AND status = 'pending'", o.id)
	if err != nil {
		return nil, err
	}
	if q != nil {
		return a.confirmAsked(o, e, q)
	}
	return a.confirmUnasked(o, e)
}

// confirmUnasked is confirm of a proposed entry with no pending question.
func (a *app) confirmUnasked(o ownerOrder, e *asked) (map[string]any, error) {
	if err := a.noOpenConflict(e); err != nil {
		return nil, err
	}
	// A critical or common entry becomes active by a pop-up answer only (3.2).
	var reasons []string
	if e.priority == "critical" {
		reasons = []string{"critical"}
	}
	if o.path == store.Path(a.home, "common") {
		reasons = append(reasons, "all")
	}
	if reasons == nil {
		return a.changeProposed(o, confirmEdit(o.id), "active")
	}
	if e.priority == "critical" && !mdSafe(e.body, e.why) {
		return nil, refusal("md_unsafe_text")
	}
	if err := a.tryEdit(o, confirmEdit(o.id)); err != nil {
		return nil, err
	}
	ask, err := a.askStrict(e, reasons, o.chain)
	if err != nil {
		return nil, err
	}
	return askedResult(o.id, e.state, ask), nil
}

// noOpenConflict refuses an entry whose conflict the owner has not answered yet.
// A held entry over the limit of maxPending has no question: it gets one now if
// a place is free, else when one is free (4.8).
func (a *app) noOpenConflict(e *asked) error {
	if err := noPendingConflict(e); err != nil {
		return err
	}
	db, err := store.OpenRead(e.path)
	if err != nil {
		return err
	}
	defer db.Close()
	held, err := store.Rows(db, waiting+" AND id = ?", e.entryID)
	if err != nil || len(held) == 0 {
		return err
	}
	c, err := a.openConflict(db, e.entryID)
	if err != nil || c == nil {
		return err
	}
	if err := a.deferredIn(e.path); err != nil {
		return err
	}
	return refusal("answer_needed")
}

func askedResult(id, state string, q *question) map[string]any {
	return map[string]any{"status": "asked", "id": id, "from": state, "to": state, "ask": q}
}

// decidedEntry reads the entry of o as a question needs it, and its import mark.
func (a *app) decidedEntry(o ownerOrder) (e *asked, marked bool, err error) {
	db, err := store.OpenRead(o.path)
	if err != nil {
		return nil, false, err
	}
	defer db.Close()
	e = &asked{path: o.path, entryID: o.id}
	err = db.QueryRow("SELECT kind, priority, status, text, why, project_id, "+unreviewedCol+" FROM entries WHERE id = ?", o.id).
		Scan(&e.kind, &e.priority, &e.state, &e.body, &e.why, &e.projectID, &marked)
	return e, marked, err
}

// confirmAsked is confirm of an entry with a pending question: the answer of its
// first option with the same owner input (4.12).
func (a *app) confirmAsked(o ownerOrder, e *asked, q *asked) (map[string]any, error) {
	if firstReason(q) == "conflict" {
		return nil, refusal("answer_needed")
	}
	if slices.Contains(strictOptions, q.options[0]) {
		ask, err := a.askStrict(e, q.reasons, o.chain) // gives the pending one
		if err != nil {
			return nil, err
		}
		return askedResult(o.id, e.state, ask), nil
	}
	if err := a.takesAnswer(q, o.chain); err != nil {
		return nil, err
	}
	in, err := a.ownerInput(o.in.SourceID)
	if err != nil {
		return nil, err
	}
	option, eff, w, err := a.answerWith(q, o.chain, q.options[0], o.quote, in)
	if err != nil {
		return nil, err
	}
	if _, err := a.applied(q, eff, w, map[string]any{"chain": o.chain, "question_id": q.id, "entry_id": q.entryID,
		"reasons": q.reasons, "choice": option, "answer_source": in.SourceID}); err != nil {
		return nil, err
	}
	out := map[string]any{"status": "applied", "id": o.id, "from": e.state, "to": eff.status}
	if eff.next != nil {
		out["ask"] = eff.next
	}
	return out, nil
}

// askStrict gives the pending question of the entry e, or makes one with reasons.
func (a *app) askStrict(e *asked, reasons []string, chain string) (*question, error) {
	db, err := store.OpenWrite(e.path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	q, err := pendingQuestion(db, e.entryID)
	if err != nil {
		return nil, err
	}
	if q == nil {
		if q, err = a.reask(e, reasons, chain); err != nil {
			return nil, err
		}
		if err := insertQuestion(db, q, e.entryID, nil, chain, a.clock().Format(logx.TimeFormat)); err != nil {
			return nil, err
		}
		prefix, _, _ := strings.Cut(e.entryID, "-")
		a.logEvent("question", map[string]any{"chain": chain, "project": prefix, "question_id": q.ID,
			"entry_id": e.entryID, "reasons": q.Reasons})
	}
	q.Text, q.Options = forPopup(q.Text, q.Options)
	return q, nil
}

// changeProposed uses the owner input for edit and gives the result.
func (a *app) changeProposed(o ownerOrder, edit editFunc, to string) (map[string]any, error) {
	// An answer that moves or merges entries holds this lock between its files.
	unlock, err := a.lockMD("answer")
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := a.consume(o, edit); err != nil {
		return nil, err
	}
	return map[string]any{"status": "applied", "id": o.id, "from": "proposed", "to": to}, nil
}

// proposed refuses an entry that is no longer proposed and gives its priority.
func proposed(tx *sql.Tx, id string) (priority string, err error) {
	var status string
	if err := tx.QueryRow("SELECT status, priority FROM entries WHERE id = ?", id).Scan(&status, &priority); err != nil {
		return "", err
	}
	if status != "proposed" {
		return "", refusal("not_proposed")
	}
	return priority, nil
}

// confirmEdit makes the proposed entry id active.
func confirmEdit(id string) editFunc {
	return func(tx *sql.Tx, w write) error {
		priority, err := proposed(tx, id)
		if err != nil {
			return err
		}
		lines, err := writeEdge(tx, ownerEdge{id: id, status: "active", priority: priority, chain: w.chain,
			source: w.in.SourceID, at: w.at})
		if err != nil {
			return err
		}
		*w.lines = append(*w.lines, lines...)
		return nil
	}
}

// rejectEdit rejects the proposed entry id; its question becomes moot and its
// conflicts close (4.10).
func rejectEdit(id string) editFunc {
	return func(tx *sql.Tx, w write) error {
		if _, err := proposed(tx, id); err != nil {
			return err
		}
		return w.retire(tx, id)
	}
}
