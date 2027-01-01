package cli

// `pa set --priority` (3.1, 3.2, 11.1): the priority change and, for critical,
// its strict question.

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const setUsage = usageError("usage: pa set <id> --priority critical|important|normal")

var setPriorities = map[string]textrules.Action{"critical": textrules.SetCritical,
	"important": textrules.SetImportant, "normal": textrules.SetNormal}

// set is `pa set <id> --priority p [--quote q]`. --scope and --project are not
// built.
func (a *app) set(args []string) error {
	fs := flag.NewFlagSet("set", flag.ContinueOnError)
	priority := fs.String("priority", "", "")
	fs.String("scope", "", "")
	fs.String("project", "", "")
	ref, quote, err := ownerArgs(fs, args)
	if err != nil {
		return err
	}
	var given []string
	fs.Visit(func(f *flag.Flag) {
		if f.Name != "quote" {
			given = append(given, f.Name)
		}
	})
	action, ok := setPriorities[*priority]
	if len(given) != 1 || given[0] != "priority" || !ok {
		return setUsage
	}
	o, err := a.order("set", textrules.Command{Action: action}, ref, quote)
	if err != nil {
		return err
	}
	// An answer that moves or merges entries holds this lock between its files.
	unlock, err := a.lockMD("answer")
	if err != nil {
		return err
	}
	defer unlock()
	out, err := a.setPriority(o, *priority)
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
		if no == "md_unsafe_text" {
			fmt.Fprintln(os.Stderr, "pa: reword it, or put the path in backticks")
		}
		return a.refuse(string(no), nil)
	case err != nil:
		return err
	}
	return a.printJSON(out)
}

// setPriority gives the entry of o the priority to, or asks for the pop-up
// answer that critical needs.
func (a *app) setPriority(o ownerOrder, to string) (map[string]any, error) {
	e, marked, err := a.decidedEntry(o)
	if err != nil {
		return nil, err
	}
	result := func(status, value string) map[string]any {
		return map[string]any{"status": status, "id": o.id, "field": "priority", "old": e.priority, "new": value}
	}
	asked := func(q *question, err error) (map[string]any, error) {
		if err != nil {
			return nil, err
		}
		out := result("asked", e.priority)
		out["ask"] = q
		return out, nil
	}
	switch {
	case e.state != "active" && e.state != "proposed":
		return nil, refusal("not_active")
	case marked: // an imported entry changes by a pop-up answer only (11.1)
		q, _, err := a.askReview(o.path, o.id, o.chain)
		return asked(q, err)
	case e.priority == to && e.state == "proposed":
		return nil, refusal("no_change")
	case e.priority == to:
		return result("applied", to), a.useInput(o)
	case to != "critical":
		next, err := a.questionAfter(e, to)
		if err != nil {
			return nil, err
		}
		out := result("applied", to)
		if err := a.consume(o, priorityEdit(o.id, to, next)); err != nil {
			return nil, err
		}
		if q := next.question; q != nil {
			prefix, _, _ := strings.Cut(o.id, "-")
			a.logEvent("question", map[string]any{"chain": next.chain, "project": prefix, "question_id": q.ID,
				"entry_id": o.id, "reasons": q.Reasons})
			q.Text, q.Options = forPopup(q.Text, q.Options)
			out["ask"] = q
		}
		return out, nil
	}
	// Every refusal and the cap check come before the question.
	if err := a.noOpenConflict(e); err != nil {
		return nil, err
	}
	if err := a.tryEdit(o, priorityEdit(o.id, to, afterChange{})); err != nil {
		return nil, err
	}
	reasons := []string{"critical"}
	if o.path == store.Path(a.home, "common") {
		reasons = append(reasons, "all")
	}
	return asked(a.askStrict(e, reasons, o.chain))
}

// afterChange is what a priority change does for the pending question of its
// entry (4.10 Moot): question takes its place, and free ends the hold.
type afterChange struct {
	question        *question
	chain, conflict any
	free            bool
}

// questionAfter gives the question for the reasons that stay when the entry e
// gets the priority to. It reads other files, so it runs before the lock.
func (a *app) questionAfter(e *asked, to string) (next afterChange, err error) {
	rows, err := query(e.path, "SELECT id FROM questions WHERE entry_id = ? AND status = 'pending'", e.entryID)
	if err != nil || len(rows) == 0 {
		return next, err
	}
	q, err := a.movedQuestion(e.path, rows[0]["id"])
	if err != nil || q.state != "proposed" || q.hold != 1 {
		return next, err
	}
	c, err := a.conflictOf(q)
	if err != nil {
		return next, err
	}
	if c != nil {
		next.conflict = c.ID
	}
	var flags []string
	if slices.Contains(q.reasons, "flag") {
		flags = []string{"flag"}
	}
	reasons := openReasons(c != nil, to, e.path == store.Path(a.home, "common"), flags)
	if len(reasons) == 0 {
		next.free = true
		return next, nil
	}
	next.chain = q.chain
	chain, _ := q.chain.(string)
	next.question, err = a.reask(q, reasons, chain)
	return next, err
}

// useInput uses the owner input of o for an order that changes nothing.
func (a *app) useInput(o ownerOrder) error {
	if err := a.stillHere(o.id); err != nil {
		return err
	}
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	res, err := db.Exec(`INSERT OR IGNORE INTO consumed (source_id, command, target, ts, state, claim)
		VALUES (?, ?, ?, ?, 'done', ?)`, o.in.SourceID, o.command, o.id, a.now.Format(logx.TimeFormat),
		store.NewULID(a.now))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, refusal("quote_used"))
	}
	return nil
}

// priorityEdit sets the priority of the active or proposed entry id. For
// critical it is only tried: the pop-up answer applies that change (3.2). The
// pending question of the entry becomes moot, and next follows it (4.10).
func priorityEdit(id, to string, next afterChange) editFunc {
	return func(tx *sql.Tx, w write) error {
		var kind, trust, status, priority, text, why string
		var hold int
		if err := tx.QueryRow("SELECT kind, trust, status, priority, hold, text, why FROM entries WHERE id = ?", id).
			Scan(&kind, &trust, &status, &priority, &hold, &text, &why); err != nil {
			return err
		}
		switch {
		case status != "active" && status != "proposed":
			return refusal("not_active")
		case to == "critical" && (kind == "handoff" || trust == "code"):
			return refusal("not_allowed")
		case to == "critical" && !mdSafe(text, why):
			return refusal("md_unsafe_text")
		case to != "critical" && status == "active" && priority == "critical":
			return refusal("level_move_not_built") // needs leave_critical (3.2)
		}
		if next.free && hold == 1 {
			hold = 0
			prefix, _, _ := strings.Cut(id, "-")
			*w.lines = append(*w.lines, map[string]any{"chain": w.chain, "project": prefix, "id": id, "field": "hold",
				"from": 1, "to": 0, "actor": "code", "source": w.in.SourceID})
		}
		lines, err := writeEdge(tx, ownerEdge{id: id, status: status, priority: to, hold: hold, chain: w.chain,
			source: w.in.SourceID, at: w.at})
		if err != nil {
			return err
		}
		*w.lines = append(*w.lines, lines...)
		if _, err := tx.Exec(`UPDATE questions SET status = 'moot', answered_at = ?, answer_source = ?
			WHERE entry_id = ? AND status = 'pending'`, w.at.Format(logx.TimeFormat), w.in.SourceID, id); err != nil {
			return err
		}
		if next.question != nil {
			return insertQuestion(tx, next.question, id, next.conflict, next.chain, w.now)
		}
		return nil
	}
}
