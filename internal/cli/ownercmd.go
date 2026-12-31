package cli

// The frame of the owner commands (11.1, G.1): the command-quote rule, the claim
// of the owner input and the edge. And `pa end`.

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// ownerOrder is one command of the owner on one entry, after the tests of its words.
type ownerOrder struct {
	command, id, path, chain, quote string
	in                              owner.Input
}

// ownerArgs reads `<id> [--quote q]` and the flags that the caller put into fs.
// quote is nil without --quote.
func ownerArgs(fs *flag.FlagSet, args []string) (ref string, quote *string, err error) {
	text := fs.String("quote", "", "")
	rest, err := parse(fs, args)
	if err != nil {
		return "", nil, err
	}
	usage := usageError("usage: pa " + fs.Name() + ` <id> [--quote "<2-300 bytes>"]`)
	if len(rest) != 1 {
		return "", nil, usage
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "quote" {
			quote = text
		}
	})
	if quote != nil {
		if !utf8.ValidString(*quote) {
			return "", nil, usageError("usage: a value is not UTF-8")
		}
		*quote = owner.Flatten(*quote)
		if len(*quote) < 2 || len(*quote) > 300 {
			return "", nil, usage
		}
	}
	return rest[0], quote, nil
}

// ownerChain is the start of an owner command: recovery and the spool (2.1), then
// the chain of the live session.
func (a *app) ownerChain() (string, error) {
	sid := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if sid == "" {
		return "", usageError("no_session: CLAUDE_CODE_SESSION_ID is not set")
	}
	if err := store.RecoverClaims(a.home, a.files, a.now, a.logEvent); err != nil {
		return "", err
	}
	if err := store.ReplaySpool(a.home, spoolLimit, store.Wait, a.logEvent); err != nil {
		return "", err
	}
	chain, lastHook, err := a.liveSession(sid)
	if err != nil {
		return "", err
	}
	if t, err := time.Parse(time.RFC3339Nano, lastHook); err != nil || a.now.Sub(t) > liveFor {
		return "", a.refuse("session_not_live", nil)
	}
	return chain, nil
}

// order runs the tests that each owner command has: the session, the id, the
// command-quote rule on the words (11.1) and then the use of the owner input.
// c holds the action and, for a command that names a project, its names. A
// refusal is printed.
func (a *app) order(command string, c textrules.Command, ref string, quote *string) (o ownerOrder, err error) {
	o.command = command
	if o.chain, err = a.ownerChain(); err != nil {
		return o, err
	}
	ids, err := a.dependencies([]string{ref}, o.chain)
	if err != nil {
		return o, err
	}
	o.id = ids[0]
	if o.path, err = a.ownerTarget(&c, o.chain, o.id); err != nil {
		return o, err
	}
	var reason, say string
	if quote == nil {
		o.in, reason, say, err = a.typedOrder(o.chain, c)
	} else {
		o.quote = *quote
		o.in, reason, say, err = a.quotedWords(o.chain, o.quote, c)
	}
	if err != nil {
		return o, err
	}
	if reason != "" {
		if say != "" {
			fmt.Fprintln(os.Stderr, "pa: "+say)
		}
		return o, a.refuse(reason, nil)
	}
	used, err := query(store.Path(a.home, "common"),
		"SELECT 1 FROM consumed WHERE source_id = ? AND command = ? AND target = ?", o.in.SourceID, command, o.id)
	if err == nil && len(used) > 0 {
		err = a.refuse("quote_used", nil)
	}
	return o, err
}

// ownerTarget gives the file of the entry id and sets what c needs of the target.
func (a *app) ownerTarget(c *textrules.Command, chain, id string) (path string, err error) {
	prefix, number, _ := strings.Cut(id, "-D")
	c.Prefix = prefix
	if c.Number, err = strconv.ParseInt(number, 10, 64); err != nil {
		return "", err
	}
	key, err := a.projectKey(prefix)
	if err != nil {
		return "", err
	}
	projects, err := a.scopeOf(chain)
	if err != nil {
		return "", err
	}
	keys := []string{"common"}
	for _, p := range projects {
		keys = append(keys, p.key)
	}
	held, inScope := 0, false // held: files of the scope set with this number
	for _, k := range keys {
		file := store.Path(a.home, k)
		inScope = inScope || k == key
		if !slices.Contains(a.files, file) {
			continue
		}
		rows, err := query(file, "SELECT 1 FROM entries WHERE num = ?", c.Number)
		if err != nil {
			return "", err
		}
		held += min(len(rows), 1)
	}
	c.Shared = held > 1 || !inScope
	return store.Path(a.home, key), nil
}

// quotedWords is the command-quote rule with --quote (11.1): the confirmed owner
// input that holds quote, when its full words order c.
func (a *app) quotedWords(chain, quote string, c textrules.Command) (in owner.Input, reason, say string, err error) {
	match, found, err := a.scanner().Lookup(chain, quote)
	switch {
	case err != nil:
		return in, "", "", err
	case !found:
		return in, "quote_not_found", "", nil
	case match.Paste:
		return in, "quote_in_paste", "", nil
	}
	rows, err := query(store.Path(a.home, "common"),
		"SELECT kind, words FROM owner_inputs WHERE source_id = ?", match.SourceID)
	if err != nil || len(rows) == 0 {
		return in, "quote_not_found", "", err
	}
	text := rowText(rows[0])
	if reason, say = textrules.Quote(text("words"), c); reason != "" {
		return in, reason, say, nil
	}
	return owner.Input{SourceID: match.SourceID, Kind: text("kind"), Words: text("words")}, "", "", nil
}

// consume is the cross-file write of 2.1 for a command with one target file:
// claim the owner input, edit, finish. After a refusal or a full level nothing
// changed and nothing is used.
func (a *app) consume(o ownerOrder, edit editFunc) error {
	if err := a.stillHere(o.id); err != nil {
		return err
	}
	common, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer common.Close()
	w := write{claim: store.NewULID(a.now), chain: o.chain, quote: o.quote, now: a.now.Format(logx.TimeFormat), in: o.in}
	release, unlock, err := store.LockClaim(a.home, w.claim)
	if err != nil {
		return err
	}
	defer unlock() // after an error the file stays, for recovery
	res, err := common.Exec(`INSERT OR IGNORE INTO consumed (source_id, command, target, ts, state, claim)
		VALUES (?, ?, ?, ?, 'claimed', ?)`, o.in.SourceID, o.command, o.id, w.now, w.claim)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		release()
		return refusal("quote_used")
	}
	if err := a.inFile(target{o.path, edit}, w); err != nil {
		var full *levelFull
		var no refusal
		if errors.As(err, &full) || errors.As(err, &no) {
			if _, err := common.Exec("DELETE FROM consumed WHERE claim = ?", w.claim); err != nil {
				return err
			}
			release()
		}
		return err // else recovery settles the claim
	}
	res, err = common.Exec("UPDATE consumed SET state = 'done' WHERE claim = ?", w.claim)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	release()
	if n == 0 {
		a.logEvent("claim_lost", map[string]any{"claim": w.claim})
		return errors.New("the claim was lost before the finish step")
	}
	return nil
}

// stillHere refuses an entry with a move that stopped between its writes:
// recovery finishes it, and the copy would not get the change.
func (a *app) stillHere(id string) error {
	files, err := store.Files(a.home, a.logEvent) // a stopped move can have made a file
	if err != nil {
		return err
	}
	stopped, err := store.StoppedWrite(a.home, files, id)
	if err == nil && stopped {
		err = refusal("not_active")
	}
	return err
}

// end is `pa end <id> [--quote q]`.
func (a *app) end(args []string) error {
	ref, quote, err := ownerArgs(flag.NewFlagSet("end", flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	o, err := a.order("end", textrules.Command{Action: textrules.End}, ref, quote)
	if err != nil {
		return err
	}
	// An answer that moves or merges entries holds this lock between its files.
	unlock, err := a.lockMD("answer")
	if err != nil {
		return err
	}
	defer unlock()
	// An imported rule or decision changes by a pop-up answer only (11.1).
	rows, err := query(o.path, "SELECT status FROM entries WHERE id = ? AND status IN ('active', 'proposed')"+
		" AND kind IN ('rule', 'decision') AND (SELECT "+unreviewedCol+" FROM entries WHERE id = ?)", o.id, o.id)
	if err != nil {
		return err
	}
	if len(rows) > 0 {
		q, _, err := a.askReview(o.path, o.id, o.chain)
		if err != nil {
			return err
		}
		status := rows[0]["status"]
		return a.printJSON(map[string]any{"status": "asked", "id": o.id, "from": status, "to": status, "ask": q})
	}
	err = a.consume(o, endEdit(o.id))
	var no refusal
	if errors.As(err, &no) {
		return a.refuse(string(no), nil)
	}
	if err != nil {
		return err
	}
	return a.printJSON(map[string]any{"status": "applied", "id": o.id, "from": "active", "to": "archived"})
}

// endEdit archives the active entry id. A critical one needs the pop-up of
// leave_critical (3.2), which is not built.
func endEdit(id string) editFunc {
	return func(tx *sql.Tx, w write) error {
		var status, priority string
		if err := tx.QueryRow("SELECT status, priority FROM entries WHERE id = ?", id).Scan(&status, &priority); err != nil {
			return err
		}
		switch {
		case status != "active":
			return refusal("not_active")
		case priority == "critical":
			return refusal("level_move_not_built")
		}
		return w.retire(tx, id)
	}
}
