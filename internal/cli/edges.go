package cli

// The edges of the owner (3.1): the change, its source and its log line. The
// caller gives the transaction and logs the lines after the commit.

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// The two forms of the command-quote rule. Each gives the owner input that
// orders c: reason is "" then, and in.SourceID is the source of the change. say
// is as of textrules.Quote.

// typedOrder is the command-quote rule with no --quote (11.1): the newest typed
// message of the chain, when it orders c.
func (a *app) typedOrder(chain string, c textrules.Command) (in owner.Input, reason, say string, err error) {
	in, reason, err = a.scanner().Newest(chain)
	if err == nil && reason == "" {
		reason, say, err = a.ordered(in, c)
	}
	if reason != "" || err != nil {
		in = owner.Input{} // refused words order nothing
	}
	return in, reason, say, err
}

// quotedOrder is the command-quote rule with --quote (11.1, R-pa-189): the quote
// locates the newest of the last 10 confirmed owner inputs of the chain that
// holds it, and the tests run on the full words of that input.
func (a *app) quotedOrder(chain, quote string, c textrules.Command) (in owner.Input, reason, say string, err error) {
	want := owner.Norm(quote)
	if len(quote) < 2 || len(quote) > 300 || want == "" {
		return in, "quote_not_found", "", nil
	}
	match, paste, found, err := a.quoted(chain, want, 1)
	if err != nil {
		return in, "", "", err
	}
	_, _, pending, err := a.quoted(chain, want, 0)
	if err == nil && (!found || paste || pending) { // scan before a refusal (4.3)
		if err = a.scanner().Scan(chain); err == nil {
			match, paste, found, err = a.quoted(chain, want, 1)
		}
	}
	switch {
	case err != nil:
	case !found:
		reason = "quote_not_found"
	case paste: // no older match takes its place
		reason = "quote_in_paste"
	default:
		reason, say, err = a.ordered(match, c)
	}
	if reason == "" && err == nil {
		in = match
	}
	return in, reason, say, err
}

// quoted is the newest of the last 10 rows of the chain with this confirmed value
// whose words hold want, a normal form.
func (a *app) quoted(chain, want string, confirmed int) (in owner.Input, paste, found bool, err error) {
	rows, err := query(store.Path(a.home, "common"), `SELECT source_id, kind, words, labels, text_sha, ts,
		paste_suspect FROM owner_inputs WHERE chain = ? AND confirmed = ? ORDER BY ts DESC, rowid DESC LIMIT 10`,
		chain, confirmed)
	if err != nil {
		return in, false, false, err
	}
	for _, r := range rows {
		s := func(column string) string { return fmt.Sprint(r[column]) }
		if strings.Contains(owner.Norm(s("words")), want) {
			in = owner.Input{SourceID: s("source_id"), Kind: s("kind"), Words: s("words"), Labels: s("labels"),
				TextSHA: s("text_sha"), TS: s("ts")}
			return in, s("paste_suspect") != "0", true, nil
		}
	}
	return in, false, false, nil
}

// ordered runs the tests of the rule on the words of in.
func (a *app) ordered(in owner.Input, c textrules.Command) (reason, say string, err error) {
	if c.Named, c.Others, err = a.namesAt(c.Project, in.TS); err != nil {
		return "", "", err
	}
	reason, say = textrules.Quote(in.Words, c)
	return reason, say, nil
}

// namesAt gives the name and the prefix of the project with the prefix project
// that count in words of the time at (R-pa-188): none for a project that was
// registered at or after that time, and not one that another project also has.
// others are the names and prefixes of each other registered project, of any
// time; the common file is no project.
func (a *app) namesAt(project, at string) (named, others []string, err error) {
	if project == "" {
		return nil, nil, nil
	}
	rows, err := query(store.Path(a.home, "common"), "SELECT id, prefix, name, created_at FROM projects")
	if err != nil {
		return nil, nil, err
	}
	i := slices.IndexFunc(rows, func(r map[string]any) bool { return r["prefix"] == project })
	if i < 0 {
		return nil, nil, nil
	}
	created, err := time.Parse(time.RFC3339Nano, fmt.Sprint(rows[i]["created_at"]))
	if err != nil {
		return nil, nil, err
	}
	said, err := time.Parse(time.RFC3339Nano, at)
	if err != nil || !created.Before(said) {
		return nil, nil, err
	}
	name, prefix := shownName(rows[i]["name"]), project
	for _, r := range slices.Delete(slices.Clone(rows), i, i+1) {
		other := owner.Norm(shownName(r["name"]))
		if r["id"] != int64(1) {
			others = append(others, other, fmt.Sprint(r["prefix"]))
		}
		if n := owner.Norm(name); n == other || n == owner.Norm(fmt.Sprint(r["prefix"])) {
			name = ""
		}
		if owner.Norm(prefix) == other {
			prefix = ""
		}
	}
	return []string{name, prefix}, others, nil
}

// shownName is a stored name of a project as the program shows it. The name is a
// folder name: it is cleaned as other text that code takes.
func shownName(v any) string { return owner.Clean(owner.Printable(fmt.Sprint(v), false)) }

// ownerEdge is what the owner sets on one entry. source is the owner source id.
type ownerEdge struct {
	id, status, priority, chain, source string
	hold                                int
	at                                  time.Time
}

// writeEdge writes e in tx and gives one `status` log line for each of status
// and priority that it changes.
func writeEdge(tx *sql.Tx, e ownerEdge) ([]map[string]any, error) {
	var kind, text, why, status, priority string
	var rev int
	if err := tx.QueryRow("SELECT kind, text, why, status, priority, rev FROM entries WHERE id = ?", e.id).
		Scan(&kind, &text, &why, &status, &priority, &rev); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE entries SET status = ?, priority = ?, hold = ?, changed_at = ?,
		changed_chain = ?, status_source = ?, content_hash = ? WHERE id = ?`,
		e.status, e.priority, e.hold, e.at.Format(logx.TimeFormat), e.chain, e.source,
		store.ContentHash(kind, text, why, e.priority, e.status, e.hold, rev), e.id); err != nil {
		return nil, err
	}
	lines := statusLine(e, "status", status, e.status)
	return append(lines, statusLine(e, "priority", priority, e.priority)...), nil
}

// retireEdge is store.Retire, the writer for a replaced entry, with the log line
// of the status that it changes.
func retireEdge(tx *sql.Tx, id string, at time.Time, chain, source string) ([]map[string]any, error) {
	const read = "SELECT status FROM entries WHERE id = ?"
	var from, to string
	err := tx.QueryRow(read, id).Scan(&from)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil // Retire leaves an entry that this file lacks
	}
	if err != nil {
		return nil, err
	}
	if err := store.Retire(tx, id, at, chain, source); err != nil {
		return nil, err
	}
	if err := tx.QueryRow(read, id).Scan(&to); err != nil {
		return nil, err
	}
	return statusLine(ownerEdge{id: id, chain: chain, source: source}, "status", from, to), nil
}

// statusLine is the log line of one changed field (Appendix D), or none.
func statusLine(e ownerEdge, field, from, to string) []map[string]any {
	if from == to {
		return nil
	}
	project, _, _ := strings.Cut(e.id, "-")
	return []map[string]any{{"chain": e.chain, "project": project, "id": e.id, "field": field,
		"from": from, "to": to, "actor": "owner", "source": e.source}}
}
