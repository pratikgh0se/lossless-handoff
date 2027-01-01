package cli

import (
	"database/sql"
	"errors"
	"flag"
	"slices"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const evidenceMax = 200 // bytes of --evidence (3.1)

// closing is one `pa handoff done` or `--withdraw`.
type closing struct{ id, state, evidence string }

// handoffDone closes the note of another chain (6.4).
func (a *app) handoffDone(args []string) error {
	flags := flag.NewFlagSet("handoff done", flag.ContinueOnError)
	evidence := flags.String("evidence", "", "")
	rest, err := parse(flags, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return usageError(`usage: pa handoff done <id> [--evidence "<text>"]`)
	}
	if !utf8.ValidString(*evidence) {
		return usageError("usage: a value is not UTF-8")
	}
	c := closing{id: rest[0], state: "done", evidence: owner.Flatten(*evidence)}
	if len(c.evidence) > evidenceMax {
		return usageError("usage: --evidence holds at most 200 bytes")
	}
	return a.closeHandoff(c)
}

// handoffWithdraw takes back the note of this chain (6.4).
func (a *app) handoffWithdraw(args []string) error {
	if len(args) != 1 {
		return usageError("usage: pa handoff --withdraw <id>")
	}
	return a.closeHandoff(closing{id: args[0], state: "withdrawn"})
}

// closeHandoff runs c for the chat of the session and prints its result.
func (a *app) closeHandoff(c closing) error {
	m := fullID.FindStringSubmatch(c.id)
	if m == nil {
		return usageError("unknown_id: " + echo(c.id))
	}
	sid, chain, err := a.noteSession()
	if err != nil {
		return err
	}
	key, err := a.projectKey(m[1])
	if err != nil {
		return err
	}
	path := store.Path(a.home, key)
	if key == "" || !slices.Contains(a.files, path) {
		return usageError("unknown_id: " + echo(c.id))
	}
	if owner.HasReserved(c.evidence) {
		return a.refuse("reserved_text", nil)
	}
	if kind := owner.SecretKind(c.evidence); kind != "" {
		return a.refuse("secret:"+kind, nil)
	}
	rev, reason, err := a.closeNote(path, chain, c)
	if err != nil {
		return err
	}
	if reason != "" {
		return a.refuse(reason, nil)
	}
	a.logEvent("handoff_done", map[string]any{"sid": sid, "chain": chain, "project": m[1], "id": c.id, "rev": rev})
	return a.printJSON(map[string]any{"status": "applied", "id": c.id, "state": c.state})
}

// closeNote sets the state of the note and archives its entry in one
// transaction. A refusal reason means that nothing changed.
func (a *app) closeNote(path, chain string, c closing) (rev int64, reason string, err error) {
	db, err := store.OpenWrite(path)
	if err != nil {
		return 0, "", err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()
	var kind, state, author string
	err = tx.QueryRow(`SELECT e.kind, e.rev, COALESCE(h.state, ''), COALESCE(h.author_chain, '')
		FROM entries e LEFT JOIN handoff_notes h ON h.entry_id = e.id WHERE e.id = ?`, c.id).Scan(&kind, &rev, &state, &author)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return 0, "", usageError("unknown_id: " + echo(c.id))
	case err != nil:
		return 0, "", err
	case kind != "handoff":
		return 0, "not_handoff", nil
	case state != "open":
		return 0, "not_open", nil
	case c.state == "done" && author == chain:
		return 0, "author_cannot_close", nil
	case c.state == "withdrawn" && author != chain:
		return 0, "not_author", nil
	}
	now := a.clock() // read after the lock (F10-5)
	if _, err := tx.Exec("UPDATE handoff_notes SET state = ?, closed_by_chain = ?, closed_at = ? WHERE entry_id = ?",
		c.state, chain, now.Format(logx.TimeFormat), c.id); err != nil {
		return 0, "", err
	}
	// An entry that the owner already ended stays as the owner left it.
	if err := store.Retire(tx, c.id, now, chain, "model:"+c.evidence); err != nil {
		return 0, "", err
	}
	return rev, "", tx.Commit()
}
