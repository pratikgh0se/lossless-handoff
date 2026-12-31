package cli

// `pa link` and `pa link --decline` on the words of the owner (10.2, 11.1).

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

const linkUsage = `usage: pa link <name|PREFIX> [--quote "<2-300 bytes>"] | pa link --decline [<name|PREFIX>] [--quote "<2-300 bytes>"]`

// linkOrder is one `pa link` of a chat.
type linkOrder struct {
	chain, name, quote     string // name is "" for the pending link question
	decline, quoted, named bool
}

// link gives the chain of the session a role for a project.
func (a *app) link(args []string) error {
	o, err := linkArgs(args)
	if err != nil {
		return err
	}
	sid := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if sid == "" {
		return usageError("no_session: CLAUDE_CODE_SESSION_ID is not set")
	}
	// Claim recovery and the spool go before the command's own work (2.1).
	if err := a.recoverClaims(); err != nil {
		return err
	}
	defer a.syncChanged() // 10.4: recovery can change a critical set
	if err := store.ReplaySpool(a.home, spoolLimit, store.Wait, a.logEvent); err != nil {
		return err
	}
	chain, lastHook, err := a.liveSession(sid)
	if err != nil {
		return err
	}
	if t, err := time.Parse(time.RFC3339Nano, lastHook); err != nil || a.now.Sub(t) > liveFor {
		return a.refuse("session_not_live", nil)
	}
	o.chain = chain
	return a.orderLink(o)
}

func linkArgs(args []string) (o linkOrder, err error) {
	flags := flag.NewFlagSet("link", flag.ContinueOnError)
	decline := flags.Bool("decline", false, "")
	quote := flags.String("quote", "", "")
	rest, err := parse(flags, args)
	if err != nil {
		return o, err
	}
	o = linkOrder{decline: *decline, quote: owner.Flatten(*quote), named: len(rest) == 1}
	flags.Visit(func(f *flag.Flag) { o.quoted = o.quoted || f.Name == "quote" })
	if len(rest) > 1 || !o.named && !o.decline {
		return o, usageError(linkUsage)
	}
	if o.quoted && (!utf8.ValidString(*quote) || len(o.quote) < 2 || len(o.quote) > 300) {
		return o, usageError("usage: --quote holds 2 to 300 bytes of UTF-8")
	}
	if o.named {
		o.name = rest[0]
	}
	return o, nil
}

// orderLink applies o when the words of the owner order it, and prints the result.
func (a *app) orderLink(o linkOrder) error {
	p, err := a.linkTarget(o)
	if err != nil {
		return err
	}
	c := textrules.Command{Action: textrules.Link, Prefix: p.Prefix,
		Named: []string{cut(owner.Clean(owner.Printable(p.Name, false)), nameCut), p.Prefix}}
	if o.decline {
		c.Action = textrules.LinkDecline
	}
	var in owner.Input
	var reason, say string
	if o.quoted {
		in, reason, say, err = a.quotedOrder(o.chain, o.quote, c)
	} else {
		in, reason, say, err = a.typedOrder(o.chain, c)
	}
	if err != nil {
		return err
	}
	var role string
	if reason == "" {
		if role, reason, err = a.applyLink(o.chain, p, c.Action, in.SourceID); err != nil {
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
	return a.printJSON(map[string]any{"status": "applied", "chain": o.chain, "project": p.Prefix, "role": role})
}

// linkTarget is the project of o: the one that the name or prefix names, else
// the one of the oldest pending link question of the chain, which is the one
// that the chat shows.
func (a *app) linkTarget(o linkOrder) (p store.Project, err error) {
	common := store.Path(a.home, "common")
	var asked int64
	if !o.named {
		rows, err := query(common, `SELECT reasons FROM questions WHERE chain = ? AND status = 'pending'
			AND reasons LIKE '["link",%' ORDER BY asked_at, id LIMIT 1`, o.chain)
		if err != nil {
			return p, err
		}
		if len(rows) == 0 {
			return p, usageError("no_project: no link question is pending, give a name or a prefix")
		}
		if _, err := fmt.Sscanf(fmt.Sprint(rows[0]["reasons"]), `["link","project:%d"]`, &asked); err != nil {
			return p, fmt.Errorf("a link question names no project: %w", err)
		}
	}
	rows, err := query(common, "SELECT id, prefix, name FROM projects WHERE id <> 1 ORDER BY id")
	if err != nil {
		return p, err
	}
	var found []store.Project
	for _, r := range rows {
		one := store.Project{ID: r["id"].(int64), Prefix: fmt.Sprint(r["prefix"]), Name: fmt.Sprint(r["name"])}
		switch {
		case !o.named:
			if one.ID == asked {
				found = append(found, one)
			}
		case one.Prefix == o.name: // a prefix is unique
			return one, nil
		case strings.EqualFold(one.Name, o.name) || strings.EqualFold(one.Prefix, o.name):
			found = append(found, one)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return p, usageError("no_project: " + echo(o.name))
	}
	var prefixes []string
	for _, one := range found {
		prefixes = append(prefixes, one.Prefix)
	}
	return p, usageError("ambiguous_project: " + strings.Join(prefixes, ", "))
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

// applyLink uses up the owner input and writes the role in one transaction of
// the common file, which holds both. A refusal reason means nothing changed.
func (a *app) applyLink(chain string, p store.Project, action textrules.Action, source string) (role, reason string, err error) {
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return "", "", err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback()
	now := a.clock().Format(logx.TimeFormat)
	res, err := tx.Exec(`INSERT OR IGNORE INTO consumed (source_id, command, target, ts, state, claim)
		VALUES (?, ?, ?, ?, 'done', ?)`, source, string(action), p.Prefix, now, store.NewULID(a.now))
	if err != nil {
		return "", "", err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return "", "quote_used", err
	}
	was, role, err := linkRoles(tx, chain, p.ID, action)
	if err != nil {
		return "", "", err
	}
	if action == textrules.LinkDecline && was == "primary" {
		return "", "is_primary", nil
	}
	changed := role != was
	if changed {
		if err := writeRole(tx, chain, p.ID, role, source, now); err != nil {
			return "", "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", "", err
	}
	if changed && slices.Contains([]string{"primary", "linked"}, role) {
		a.logEvent("link", map[string]any{"chain": chain, "project": p.Prefix, "role": role, "source_id": source})
	}
	return role, "", nil
}

// linkRoles gives the role that the chain has for the project, "" for none, and
// the role that the action gives it.
func linkRoles(tx *sql.Tx, chain string, project int64, action textrules.Action) (was, role string, err error) {
	err = tx.QueryRow("SELECT role FROM chat_projects WHERE chain = ? AND project_id = ?", chain, project).Scan(&was)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", "", err
	}
	switch {
	case action == textrules.LinkDecline:
		return was, "declined", nil
	case was == "primary" || was == "linked":
		return was, was, nil
	}
	err = tx.QueryRow(`SELECT CASE WHEN EXISTS (SELECT 1 FROM chat_projects WHERE chain = ? AND role = 'primary')
		THEN 'linked' ELSE 'primary' END`, chain).Scan(&role)
	return was, role, err
}

// writeRole sets the role and makes moot the pending questions about it (4.10).
func writeRole(tx *sql.Tx, chain string, project int64, role, source, now string) error {
	if _, err := tx.Exec(`INSERT INTO chat_projects (chain, project_id, role, source, created_at)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (chain, project_id)
		DO UPDATE SET role = excluded.role, source = excluded.source, created_at = excluded.created_at`,
		chain, project, role, source, now); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE questions SET status = 'moot', answered_at = ?, answer = NULL, answer_source = ?
		WHERE chain = ? AND status = 'pending' AND reasons IN (?, ?)`, now, source, chain,
		fmt.Sprintf(`["link","project:%d"]`, project), fmt.Sprintf(`["linked_full","project:%d"]`, project))
	return err
}
