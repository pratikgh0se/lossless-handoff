package cli

// `pa set` (3.1, 3.2, 10.3, 11.1): the priority change and, for critical, its
// strict question; the change of level or project.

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

const setUsage = usageError("usage: pa set <id> --priority critical|important|normal | --scope project|all | --project <PREFIX>")

var setPriorities = map[string]textrules.Action{"critical": textrules.SetCritical,
	"important": textrules.SetImportant, "normal": textrules.SetNormal}

// set is `pa set <id> [--quote q]` with one of --priority, --scope, --project.
func (a *app) set(args []string) error {
	fs := flag.NewFlagSet("set", flag.ContinueOnError)
	priority := fs.String("priority", "", "")
	scope := fs.String("scope", "", "")
	project := fs.String("project", "", "")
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
	if len(given) != 1 {
		return setUsage
	}
	var command textrules.Command
	var change func(ownerOrder) (map[string]any, error)
	switch {
	case given[0] == "priority" && setPriorities[*priority] != "":
		command.Action = setPriorities[*priority]
		change = func(o ownerOrder) (map[string]any, error) { return a.setPriority(o, *priority) }
	case given[0] == "scope" && (*scope == "all" || *scope == "project"):
		command.Action = textrules.SetScopeAll
		if *scope == "project" {
			command.Action = textrules.SetScopeProject
		}
		change = func(o ownerOrder) (map[string]any, error) { return a.setPlace(o, "scope", *scope) }
	case given[0] == "project" && *project != "":
		if _, _, err := a.context(*project); err != nil { // a registered prefix
			return err
		}
		command = textrules.Command{Action: textrules.SetProject, Project: *project}
		change = func(o ownerOrder) (map[string]any, error) { return a.setPlace(o, "project", *project) }
	default:
		return setUsage
	}
	o, err := a.order("set", command, ref, quote)
	if err != nil {
		return err
	}
	// An answer that moves or merges entries holds this lock between its files.
	unlock, err := a.lockMD("answer")
	if err != nil {
		return err
	}
	defer unlock()
	out, err := change(o)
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
	case e.activeCritical():
		return asked(a.askStrict(e, []string{leaveReason, to}, o.chain))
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

// setPlace moves the entry of o to another level or project (10.3), or asks the
// `all` question. field is "scope" with to "all" or "project", or "project"
// with to the prefix of the target.
func (a *app) setPlace(o ownerOrder, field, to string) (map[string]any, error) {
	e, marked, err := a.decidedEntry(o)
	if err != nil {
		return nil, err
	}
	common := o.path == store.Path(a.home, "common")
	old := placeOf(o.id, field, common)
	out := map[string]any{"status": "applied", "id": o.id, "field": field, "old": old, "new": to}
	asked := func(q *question, err error) (map[string]any, error) {
		out["status"], out["new"], out["ask"] = "asked", old, q
		return out, err
	}
	switch {
	case e.state != "active" && e.state != "proposed":
		return nil, refusal("not_active")
	case marked: // an imported entry changes by a pop-up answer only (11.1)
		q, _, err := a.askReview(o.path, o.id, o.chain)
		return asked(q, err)
	case to == "all" && e.kind != "rule" && e.kind != "decision":
		return nil, usageError("usage: only a rule or a decision goes to all projects")
	case old == to && e.state == "proposed":
		return nil, refusal("no_change")
	case old == to:
		return out, a.useInput(o)
	case to == "all":
		return asked(a.askAll(e, o.chain))
	case to == "ALL":
		return nil, usageError("usage: pa set <id> --scope all moves an entry to all projects")
	case common && e.activeCritical():
		return asked(a.askLeaveMove(o, e, field, to))
	}
	out["new_id"], err = a.moveByOrder(o, e, field, to)
	return out, err
}

// placeOf is the present value of field for the entry id: its prefix, or for the
// scope "all" or "project".
func placeOf(id, field string, common bool) string {
	switch {
	case field != "scope":
		prefix, _, _ := strings.Cut(id, "-")
		return prefix
	case common:
		return "all"
	}
	return "project"
}

// askAll gives the strict question that moves the project entry e to all
// projects. Its answer moves it.
func (a *app) askAll(e *asked, chain string) (*question, error) {
	if err := a.noOpenConflict(e); err != nil {
		return nil, err
	}
	reasons := []string{"all"}
	if e.priority == "critical" {
		if !mdSafe(e.body, e.why) {
			return nil, refusal("md_unsafe_text")
		}
		reasons = []string{"critical", "all"}
	}
	return a.askStrict(e, reasons, chain)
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
			return refusal("not_allowed") // only the leave_critical answer does that (3.2)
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
