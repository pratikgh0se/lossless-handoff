package cli

// `pa done` of the model (3.1) and `pa handoff done` on the words of the owner
// (6.4, 11.1).

import (
	"database/sql"
	"errors"
	"flag"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// done archives a task that is not critical, on the word of the model.
func (a *app) done(args []string) error {
	flags := flag.NewFlagSet("done", flag.ContinueOnError)
	evidence := flags.String("evidence", "", "")
	rest, err := parse(flags, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 || !utf8.ValidString(*evidence) {
		return usageError(`usage: pa done <id> [--evidence "<text>"]`)
	}
	text := owner.Flatten(*evidence)
	if len(text) > evidenceMax {
		return usageError("usage: --evidence holds at most 200 bytes")
	}
	id := rest[0]
	m := fullID.FindStringSubmatch(id)
	if m == nil {
		return usageError("unknown_id: " + echo(id))
	}
	_, chain, err := a.noteSession()
	if err != nil {
		return err
	}
	key, err := a.projectKey(m[1])
	if err != nil {
		return err
	}
	path := store.Path(a.home, key)
	if key == "" || !slices.Contains(a.files, path) {
		return usageError("unknown_id: " + echo(id))
	}
	if owner.HasReserved(text) {
		return a.refuse("reserved_text", nil)
	}
	if kind := owner.SecretKind(text); kind != "" {
		return a.refuse("secret:"+kind, nil)
	}
	lines, reason, err := a.archiveTask(path, id, chain, "model:"+text)
	if err != nil {
		return err
	}
	if reason != "" {
		return a.refuse(reason, nil)
	}
	for _, line := range lines {
		a.logEvent("status", line)
	}
	return a.printJSON(map[string]any{"status": "applied", "id": id})
}

// archiveTask is the edge of `pa done` in one transaction, with its log line. A
// refusal reason means that nothing changed.
func (a *app) archiveTask(path, id, chain, source string) (lines []map[string]any, reason string, err error) {
	db, err := store.OpenWrite(path)
	if err != nil {
		return nil, "", err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()
	var kind, status, priority string
	var hold int
	err = tx.QueryRow("SELECT kind, status, priority, hold FROM entries WHERE id = ?", id).
		Scan(&kind, &status, &priority, &hold)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, "", usageError("unknown_id: " + echo(id))
	case err != nil:
		return nil, "", err
	case kind != "task":
		return nil, "not_task", nil
	case status != "active" && (status != "proposed" || hold != 0):
		return nil, "not_open", nil
	case priority == "critical":
		return nil, "critical_task", nil
	}
	// Retire rejects a proposed entry; a task that is done is archived (3.1).
	if _, err := tx.Exec("UPDATE entries SET status = 'active' WHERE id = ?", id); err != nil {
		return nil, "", err
	}
	if err := store.Retire(tx, id, a.clock(), chain, source); err != nil {
		return nil, "", err
	}
	lines = statusLine(ownerEdge{id: id, chain: chain, source: source}, "status", status, "archived")
	lines[0]["actor"] = "model"
	return lines, "", tx.Commit()
}

// noteOrder is one `pa handoff done` that the words of the owner can order.
type noteOrder struct {
	id, prefix, path, sid, chain, quote string
	quoted, author                      bool
}

// handoffDoneOrder is `pa handoff done`. With --quote, and in the chat that wrote
// the note, the words of the owner close it and are its source. Every other case
// is handoffDone, the close by another chat.
func (a *app) handoffDoneOrder(args []string) error {
	flags := flag.NewFlagSet("handoff done", flag.ContinueOnError)
	evidence := flags.String("evidence", "", "")
	quote := flags.String("quote", "", "")
	rest, err := parse(flags, args)
	if err != nil {
		return err
	}
	o := noteOrder{quote: owner.Flatten(*quote)}
	flags.Visit(func(f *flag.Flag) { o.quoted = o.quoted || f.Name == "quote" })
	if o.quoted && (!utf8.ValidString(*quote) || len(o.quote) < 2 || len(o.quote) > 300) {
		return usageError("usage: --quote holds 2 to 300 bytes of UTF-8")
	}
	var plain []string // the args without --quote
	if len(rest) == 1 {
		plain = []string{"--evidence=" + *evidence, rest[0]}
		o.id = rest[0]
	}
	m := fullID.FindStringSubmatch(o.id)
	if m == nil {
		return a.handoffDone(plain)
	}
	o.prefix = m[1]
	if o.sid, o.chain, err = a.noteSession(); err != nil {
		return err
	}
	open, err := a.openNoteOf(&o)
	if err != nil {
		return err
	}
	if !open || !o.quoted && !o.author {
		return a.handoffDone(plain)
	}
	return a.closeByOwner(o, plain)
}

// openNoteOf fills the file of the note and its author. open is false for each
// id that is no open handoff note: handoffDone names the reason.
func (a *app) openNoteOf(o *noteOrder) (open bool, err error) {
	key, err := a.projectKey(o.prefix)
	if err != nil {
		return false, err
	}
	o.path = store.Path(a.home, key)
	if key == "" || !slices.Contains(a.files, o.path) {
		return false, nil
	}
	rows, err := query(o.path, `SELECT h.author_chain FROM handoff_notes h JOIN entries e ON e.id = h.entry_id
		WHERE e.id = ? AND e.kind = 'handoff' AND h.state = 'open'`, o.id)
	if err != nil || len(rows) == 0 {
		return false, err
	}
	o.author = rows[0]["author_chain"] == o.chain
	return true, nil
}

// closeByOwner closes the note when the words of the owner order it.
func (a *app) closeByOwner(o noteOrder, plain []string) error {
	c, err := a.doneCommand(o)
	if err != nil {
		return err
	}
	var in owner.Input
	var reason, say string
	if o.quoted {
		in, reason, say, err = a.quotedOrder(o.chain, o.quote, c)
	} else {
		in, reason, say, err = a.typedOrder(o.chain, c)
		var none bool
		if none, err = a.gaveNoWords(o.chain, reason, err); none {
			return a.handoffDone(plain) // refused author_cannot_close
		}
	}
	if err != nil {
		return err
	}
	if reason == "" {
		reason, err = a.applyNoteClose(o, in)
		if err != nil {
			return err
		}
	}
	if reason != "" {
		var extra map[string]any
		if say != "" {
			extra = map[string]any{"say": say}
		}
		return a.refuse(reason, extra)
	}
	a.logEvent("handoff_done", map[string]any{"sid": o.sid, "chain": o.chain, "project": o.prefix, "id": o.id, "source_id": in.SourceID})
	return a.printJSON(map[string]any{"status": "applied", "id": o.id, "state": "done"})
}

// gaveNoWords reports that the chat has no words of the owner for this close:
// its newest typed message orders none, or it has no typed message.
func (a *app) gaveNoWords(chain, reason string, failed error) (bool, error) {
	switch {
	case failed != nil:
		return false, failed
	case reason == "quote_not_owner_command":
		return true, nil
	case reason != "input_not_confirmed":
		return false, nil
	}
	rows, err := query(store.Path(a.home, "common"),
		"SELECT 1 FROM owner_inputs WHERE chain = ? AND kind = 'typed' LIMIT 1", chain)
	return err == nil && len(rows) == 0, err
}

// doneCommand is what the words must order: handoff done of the entry number.
func (a *app) doneCommand(o noteOrder) (c textrules.Command, err error) {
	_, num, _ := strings.Cut(o.id, "-D")
	c = textrules.Command{Action: textrules.HandoffDone, Prefix: o.prefix}
	if c.Number, err = strconv.ParseInt(num, 10, 64); err != nil {
		return c, usageError("unknown_id: " + echo(o.id))
	}
	scope, err := a.scopeOf(o.chain)
	if err != nil {
		return c, err
	}
	holding := 0 // files of the scope set with this number
	for _, p := range scope {
		path := store.Path(a.home, p.key)
		if !slices.Contains(a.files, path) {
			continue
		}
		rows, err := query(path, "SELECT 1 FROM entries WHERE num = ?", c.Number)
		if err != nil {
			return c, err
		}
		holding += min(len(rows), 1)
	}
	// A note of a project outside the scope set needs its prefix too.
	c.Shared = holding > 1 || !slices.ContainsFunc(scope, func(p scoped) bool { return p.prefix == o.prefix })
	return c, nil
}

// quotedOrder is the command-quote rule with --quote (11.1): the quote locates
// one of the last 10 confirmed owner inputs of the chain, and the tests run on
// its full words. say is as of textrules.Quote.
func (a *app) quotedOrder(chain, quote string, c textrules.Command) (in owner.Input, reason, say string, err error) {
	match, found, err := a.scanner().Lookup(chain, quote)
	if err != nil || !found {
		return in, "quote_not_found", "", err
	}
	rows, err := query(store.Path(a.home, "common"), `SELECT words FROM (SELECT source_id, words FROM owner_inputs
		WHERE chain = ? AND confirmed = 1 ORDER BY ts DESC, rowid DESC LIMIT 10) WHERE source_id = ?`, chain, match.SourceID)
	switch {
	case err != nil || len(rows) == 0:
		return in, "quote_not_found", "", err
	case match.Paste:
		return in, "quote_in_paste", "", nil
	}
	words, _ := rows[0]["words"].(string)
	if reason, say = textrules.Quote(words, c); reason == "" {
		in.SourceID = match.SourceID
	}
	return in, reason, say, nil
}

// applyNoteClose is the cross-file write of 2.1: claim the owner input, close the
// note in its file, finish. A refusal reason means that nothing changed.
func (a *app) applyNoteClose(o noteOrder, in owner.Input) (reason string, err error) {
	common, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return "", err
	}
	defer common.Close()
	w := write{claim: store.NewULID(a.now), chain: o.chain, now: a.now.Format(logx.TimeFormat), in: in}
	release, unlock, err := store.LockClaim(a.home, w.claim)
	if err != nil {
		return "", err
	}
	defer unlock() // after an error the file stays, for recovery
	res, err := common.Exec(`INSERT OR IGNORE INTO consumed (source_id, command, target, ts, state, claim)
		VALUES (?, 'handoff done', ?, ?, 'claimed', ?)`, in.SourceID, o.id, w.now, w.claim)
	if err != nil {
		return "", err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			release()
		}
		return "quote_used", err
	}
	err = a.inFile(target{o.path, func(tx *sql.Tx, w write) error { return closeNoteEdge(tx, o.id, w) }}, w)
	var no refusal
	if errors.As(err, &no) { // nothing changed: the words are not used up
		if _, err := common.Exec("DELETE FROM consumed WHERE claim = ?", w.claim); err != nil {
			return "", err
		}
		release()
		return string(no), nil
	}
	if err != nil {
		return "", err // else recovery releases the claim
	}
	if _, err := common.Exec("UPDATE consumed SET state = 'done' WHERE claim = ?", w.claim); err != nil {
		return "", err
	}
	release()
	return "", nil
}

// closeNoteEdge sets the open note done and archives its entry.
func closeNoteEdge(tx *sql.Tx, id string, w write) error {
	res, err := tx.Exec(`UPDATE handoff_notes SET state = 'done', closed_by_chain = ?, closed_at = ?
		WHERE entry_id = ? AND state = 'open'`, w.chain, w.at.Format(logx.TimeFormat), id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, refusal("not_open")) // another process was first
	}
	// An entry that the owner already ended stays as the owner left it.
	lines, err := retireEdge(tx, id, w.at, w.chain, w.in.SourceID)
	*w.lines = append(*w.lines, lines...)
	return err
}
