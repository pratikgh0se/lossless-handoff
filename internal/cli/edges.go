package cli

// The edges of the owner (3.1): the change, its source and its log line. The
// caller gives the transaction and logs the lines after the commit.

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// typedOrder is the command-quote rule with no --quote (11.1): the newest typed
// message of the chain, when it orders c. reason is "" then, and in.SourceID is
// the source of the change. say is as of textrules.Quote.
func (a *app) typedOrder(chain string, c textrules.Command) (in owner.Input, reason, say string, err error) {
	in, reason, err = a.scanner().Newest(chain)
	if err == nil && reason == "" {
		reason, say = textrules.Quote(in.Words, c)
	}
	if reason != "" {
		in = owner.Input{} // refused words order nothing
	}
	return in, reason, say, err
}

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
