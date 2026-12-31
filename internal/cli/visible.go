package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// visibleQuestions gives the pending questions of the files of projects that are
// still true, oldest first (4.10). For a chat it gives only those of the chain,
// of no chain and of a dead chain; the start block, the per-message block and
// pa list share it. A caller that is no chat gets those of every chain.
func (a *app) visibleQuestions(chain string, chat bool, projects []scoped) ([]map[string]any, error) {
	var out []map[string]any
	for _, p := range projects {
		rows, err := a.fileRows(p, `SELECT q.id, q.chain, q.tag, q.text, q.options, q.strict, q.asked_at, c.old_id
			FROM questions q LEFT JOIN conflicts c ON c.id = q.conflict_id LEFT JOIN entries e ON e.id = q.entry_id
			WHERE q.status = 'pending' AND (q.entry_id IS NULL OR e.status IN ('active', 'proposed'))`)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if chat && r["chain"] != nil && r["chain"] != chain {
				dead, err := a.goneChain(r["chain"])
				if err != nil {
					return nil, err
				}
				if !dead {
					continue
				}
			}
			open, err := a.isOpen("pending", r["old_id"])
			if err != nil {
				return nil, err
			}
			if open {
				r["project"] = p.id
				out = append(out, r)
			}
		}
	}
	slices.SortStableFunc(out, func(x, y map[string]any) int {
		return cmp.Or(strings.Compare(fmt.Sprint(x["asked_at"]), fmt.Sprint(y["asked_at"])),
			strings.Compare(fmt.Sprint(x["id"]), fmt.Sprint(y["id"])))
	})
	return out, nil
}

// goneChain reports a dead chain (4.10): no open session of the last 24 hours,
// or a newer chain came from it by clear. A clear moves the session to the chain
// <sid>:<n>; its receipts and owner inputs keep the chain that it left.
func (a *app) goneChain(chain any) (bool, error) {
	dead, err := a.deadChain(chain)
	if dead || err != nil {
		return dead, err
	}
	rows, err := a.readQuery(store.Path(a.home, "common"), `SELECT 1 FROM sessions s
		WHERE s.chain <> ?1 AND instr(s.chain, s.sid || ':') = 1
		AND (EXISTS (SELECT 1 FROM receipts r WHERE r.sid = s.sid AND r.chain = ?1)
			OR EXISTS (SELECT 1 FROM owner_inputs o WHERE o.sid = s.sid AND o.chain = ?1)) LIMIT 1`, chain)
	return len(rows) > 0, err
}
