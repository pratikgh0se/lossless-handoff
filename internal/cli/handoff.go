package cli

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const handoffUsage = "usage: pa handoff write|prompt|done|list|--withdraw"

// note holds the cleaned fields of a handoff note (6.2).
type note struct{ title, done, next, verify, refs string }

func (n note) fields() []string { return []string{n.title, n.done, n.next, n.verify, n.refs} }

func (a *app) handoff(args []string) error {
	commands := map[string]func([]string) error{"write": a.handoffWrite, "prompt": a.handoffPrompt, "list": a.handoffList,
		"done": a.handoffDoneOrder, "--withdraw": a.handoffWithdraw}
	if len(args) == 0 { // `/pa handoff` with no word (11.4)
		_, err := fmt.Fprintln(a.stdout, handoffReminder)
		return err
	}
	if commands[args[0]] == nil {
		return usageError(handoffUsage)
	}
	return commands[args[0]](args[1:])
}

// parseHandoff checks the schema and sizes of 6.2; each failure is exit 2.
func parseHandoff(args []string) (n note, project string, err error) {
	fs := flag.NewFlagSet("handoff write", flag.ContinueOnError)
	fs.StringVar(&n.title, "title", "", "")
	fs.StringVar(&n.done, "done", "", "")
	fs.StringVar(&n.next, "next", "", "")
	fs.StringVar(&n.verify, "verify", "", "")
	fs.StringVar(&n.refs, "refs", "", "")
	fs.StringVar(&project, "project", "", "")
	rest, err := parse(fs, args)
	if err != nil {
		return n, project, err
	}
	if len(rest) > 0 {
		return n, project, usageError("usage: unexpected argument " + echo(rest[0]))
	}
	for _, v := range []*string{&n.title, &n.done, &n.next, &n.verify, &n.refs} {
		if !utf8.ValidString(*v) {
			return n, project, usageError("usage: a value is not UTF-8")
		}
		*v = owner.Flatten(*v)
	}
	var bad string
	switch {
	case len(n.title) < 1 || len(n.title) > 80:
		bad = "--title holds 1 to 80 bytes"
	case len(n.done) > 600:
		bad = "--done holds at most 600 bytes"
	case len(n.next) < 1 || len(n.next) > 300:
		bad = "--next holds 1 to 300 bytes"
	case len(n.verify) > 300 || len(n.refs) > 300:
		bad = "--verify and --refs hold at most 300 bytes"
	}
	if bad != "" {
		return n, project, usageError("usage: " + bad)
	}
	return n, project, nil
}

// entryText is the text of the entry of n, before the cut to 300 bytes.
func (n note) entryText() string { return n.title + ": " + n.next }

// refusal is the reason that stops the write of n, or "" (4.2, V4).
func (n note) refusal() string {
	texts := append(n.fields(), n.entryText()) // the join can make a secret of two harmless parts
	if slices.ContainsFunc(texts, owner.HasReserved) {
		return "reserved_text"
	}
	for _, f := range append(texts, n.prompt("", "")) { // a secret can be split over two fields (6.2)
		if kind := owner.SecretKind(f); kind != "" {
			return "secret:" + kind
		}
	}
	return ""
}

// noteSession gives the sid and chain of a command that changes a note; it
// needs a live session (G.1).
func (a *app) noteSession() (sid, chain string, err error) {
	sid = os.Getenv("CLAUDE_CODE_SESSION_ID")
	if sid == "" {
		return "", "", usageError("no_session: CLAUDE_CODE_SESSION_ID is not set")
	}
	// Claim recovery and the spool go before the command's own work (2.1).
	if err := a.recoverClaims(); err != nil {
		return "", "", err
	}
	if err := store.ReplaySpool(a.home, spoolLimit, store.Wait, a.logEvent); err != nil {
		return "", "", err
	}
	chain, lastHook, err := a.liveSession(sid)
	if err != nil {
		return "", "", err
	}
	if t, err := time.Parse(time.RFC3339Nano, lastHook); err != nil || a.now.Sub(t) > liveFor {
		return "", "", a.refuse("session_not_live", nil)
	}
	return sid, chain, nil
}

// handoffWrite makes or updates the open note of the chain for one project.
func (a *app) handoffWrite(args []string) error {
	n, project, err := parseHandoff(args)
	if err != nil {
		return err
	}
	sid, chain, err := a.noteSession()
	if err != nil {
		return err
	}
	target, err := a.target(saveArgs{scope: "project", project: project}, chain)
	if err != nil {
		return err
	}
	if reason := n.refusal(); reason != "" {
		return a.refuse(reason, nil)
	}
	info, err := a.projectInfo(target.ID)
	if err != nil {
		return err
	}
	id, rev, ended, err := a.storeNote(target, chain, sid, n)
	if err != nil {
		return err
	}
	if ended != "" {
		a.logEvent("handoff_done", map[string]any{"sid": sid, "chain": chain, "project": target.Prefix, "id": ended})
	}
	status := "created"
	if rev > 1 {
		status = "updated"
	}
	a.logEvent("handoff_write", map[string]any{"sid": sid, "chain": chain, "project": target.Prefix, "id": id, "rev": rev})
	return a.printJSON(map[string]any{"status": status, "id": id, "rev": rev, "prompt": n.prompt(id, info.name)})
}

// storeNote writes the entry and the note row in one transaction. A new note
// has rev 1; the open note of the chain is updated in place. ended is the id of
// an open note that this write closed, or "".
func (a *app) storeNote(target store.Project, chain, sid string, n note) (id string, rev int64, ended string, err error) {
	db, err := store.OpenProject(a.home, target)
	if err != nil {
		return "", 0, "", err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return "", 0, "", err
	}
	defer tx.Rollback()
	now := a.clock().Format(logx.TimeFormat) // read after the lock (F10-5)
	if id, rev, ended, err = openNote(tx, chain, now); err != nil {
		return "", 0, "", err
	}
	text := cut(n.entryText(), 300)
	tokens, neg := strings.Join(textrules.Tokens(text), " "), textrules.Negative(text)
	hash := func() string {
		return store.ContentHash("handoff", text, "", "important", "active", 0, int(rev))
	}
	if rev == 0 {
		var num int64
		if id, num, err = store.NextEntryID(tx); err != nil {
			return "", 0, "", err
		}
		rev = 1
		if _, err := tx.Exec(`INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status,
			trust, origin, created_at, created_sid, created_chain, changed_at, changed_chain, content_hash)
			VALUES (?, ?, ?, 'handoff', ?, ?, ?, 'important', 'active', 'claude', 'handoff', ?, ?, ?, ?, ?, ?)`,
			id, target.ID, num, text, tokens, neg, now, sid, chain, now, chain, hash()); err != nil {
			return "", 0, "", err
		}
		if _, err := tx.Exec(`INSERT INTO handoff_notes (entry_id, title, done_so_far, next_step, verify, refs, state,
			author_chain) VALUES (?, ?, ?, ?, ?, ?, 'open', ?)`, id, n.title, n.done, n.next, n.verify, n.refs, chain); err != nil {
			return "", 0, "", err
		}
		err = indexEntry(tx, id)
	} else {
		if _, err := tx.Exec(`UPDATE entries SET text = ?, tokens = ?, neg = ?, status = 'active', rev = ?,
			changed_at = ?, changed_chain = ?, content_hash = ? WHERE id = ?`,
			text, tokens, neg, rev, now, chain, hash(), id); err != nil {
			return "", 0, "", err
		}
		err = updateNote(tx, id, n)
	}
	if err != nil {
		return "", 0, "", err
	}
	return id, rev, ended, tx.Commit()
}

// openNote gives the id and next rev of the open note of the chain, or "" and 0.
// A note whose entry the owner ended is set to done here and given as ended;
// its entry stays as it is (6.2).
func openNote(tx *sql.Tx, chain, now string) (id string, rev int64, ended string, err error) {
	var status string
	err = tx.QueryRow(`SELECT e.id, e.rev + 1, e.status FROM handoff_notes h JOIN entries e ON e.id = h.entry_id
		WHERE h.state = 'open' AND h.author_chain = ?`, chain).Scan(&id, &rev, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, "", nil
	}
	if err != nil || status == "active" {
		return id, rev, "", err
	}
	_, err = tx.Exec("UPDATE handoff_notes SET state = 'done', closed_at = ? WHERE entry_id = ?", now, id)
	return "", 0, id, err
}

// updateNote writes the new fields of a note and drops what was made from its
// old text: the vector and the rows of the word index (4.4).
func updateNote(tx *sql.Tx, id string, n note) error {
	if _, err := tx.Exec("UPDATE handoff_notes SET title = ?, done_so_far = ?, next_step = ?, verify = ?, refs = ? WHERE entry_id = ?",
		n.title, n.done, n.next, n.verify, n.refs, id); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM entry_vecs WHERE entry_id = ?", id); err != nil {
		return err
	}
	return rebuildFTS(tx)
}

// prompt is the paste-ready text of 6.3, with no line break at its end.
func (n note) prompt(id, project string) string {
	id = owner.Deliver(id)
	lines := []string{fmt.Sprintf("Continue the work from Plot Armor handoff %s (project %s).", id, cut(owner.Mask(owner.Deliver(project)), nameCut))}
	for _, f := range []struct{ label, value string }{{"Goal", n.title}, {"Done so far", n.done},
		{"Next step", n.next}, {"Check with", n.verify}, {"Refs", n.refs}} {
		if f.value != "" {
			lines = append(lines, f.label+": "+owner.Deliver(f.value))
		}
	}
	return strings.Join(append(lines, "First run: pa show "+id,
		"When you finish the next step, run: pa handoff done "+id), "\n")
}

// handoffPrompt prints the 6.3 text of the note with a full id.
func (a *app) handoffPrompt(args []string) error {
	if len(args) != 1 {
		return usageError("usage: pa handoff prompt <id>")
	}
	m := fullID.FindStringSubmatch(args[0])
	if m == nil {
		return usageError("unknown_id: " + echo(args[0]))
	}
	p, err := a.target(saveArgs{scope: "project", project: m[1]}, "")
	if err != nil {
		return err
	}
	var rows []map[string]any
	if path := store.Path(a.home, p.Key); slices.Contains(a.files, path) {
		rows, err = query(path, "SELECT title, done_so_far, next_step, verify, refs FROM handoff_notes WHERE entry_id = ?", args[0])
		if err != nil {
			return err
		}
	}
	if len(rows) == 0 {
		return usageError("unknown_id: " + echo(args[0]))
	}
	info, err := a.projectInfo(p.ID)
	if err != nil {
		return err
	}
	text := rowText(rows[0])
	n := note{text("title"), text("done_so_far"), text("next_step"), text("verify"), text("refs")}
	_, err = fmt.Fprintln(a.stdout, n.prompt(args[0], info.name))
	return err
}

// ageText is the age form of noteLine: minutes, hours from 1 hour, days from 24 hours.
func ageText(age time.Duration) string {
	switch {
	case age >= 24*time.Hour:
		return fmt.Sprintf("%dd", int(age/(24*time.Hour)))
	case age >= time.Hour:
		return fmt.Sprintf("%dh", int(age/time.Hour))
	}
	return fmt.Sprintf("%dm", int(age/time.Minute))
}

// handoffList prints the open notes of the context project, newest first; with
// --all also the closed ones.
func (a *app) handoffList(args []string) error {
	flags := flag.NewFlagSet("handoff list", flag.ContinueOnError)
	project := flags.String("project", "", "")
	all := flags.Bool("all", false, "")
	rest, err := parse(flags, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError("usage: pa handoff list [--project P] [--all]")
	}
	_, key, err := a.context(*project)
	if err != nil {
		return err
	}
	path := store.Path(a.home, key)
	if !slices.Contains(a.files, path) {
		return nil
	}
	rows, err := query(path, `SELECT e.id, e.changed_at, h.state, h.title
		FROM handoff_notes h JOIN entries e ON e.id = h.entry_id
		WHERE h.state = 'open' OR ? ORDER BY e.changed_at DESC, e.num DESC`, *all)
	if err != nil {
		return err
	}
	for _, r := range rows {
		deliverRow(r)
		text := rowText(r)
		changed, _ := time.Parse(time.RFC3339, text("changed_at")) // a bad time counts as old
		fmt.Fprintf(a.stdout, "- %s %s %s %s\n", text("id"), text("state"), ageText(a.now.Sub(changed)), text("title"))
	}
	return nil
}
