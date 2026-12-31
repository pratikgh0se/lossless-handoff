package cli

import (
	"cmp"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

func init() { levelEffects["Only this project"] = (*app).onlyThisProject }

// onlyThisProject moves an entry of the common file into the file of the primary
// project of the chat that made it (4.12).
func (a *app) onlyThisProject(q *asked, _ string) (effect, bool, error) {
	p, err := a.moveTarget(q)
	if err != nil {
		return effect{}, false, err
	}
	newID := ""
	out := map[string]any{}
	move := func(w write) store.Move {
		return store.Move{Old: q.entryID, Status: "active", ProjectID: p.ID, Claim: w.claim, Chain: w.chain,
			Source: w.in.SourceID, Now: w.at}
	}
	path := store.Path(a.home, p.Key)
	return effect{status: "active", priority: q.priority, out: out,
		before: []target{{path, func(tx *sql.Tx, w write) (err error) {
			if err := a.moveClash(tx, q, path); err != nil {
				return err
			}
			newID, err = a.copyInto(tx, q, move(w), w)
			out["new_id"] = newID
			return err
		}}},
		write: func(tx *sql.Tx, w write) error { return store.ArchiveOld(tx, move(w), newID) },
		done: func(w write) {
			a.logEvent("move", map[string]any{"chain": w.chain, "project": p.Prefix, "old_id": q.entryID, "new_id": newID})
			a.logEvent("status", map[string]any{"chain": w.chain, "project": "ALL", "id": q.entryID, "field": "moved_to",
				"from": "", "to": newID, "actor": "owner", "source": w.in.SourceID})
		},
	}, true, nil
}

// moveTarget is the project that the entry of q goes to. It makes the store file
// of a project that has none yet (2.1).
func (a *app) moveTarget(q *asked) (p store.Project, err error) {
	rows, err := query(q.path, `SELECT p.id, p.prefix, p.name, p.project_key FROM entries e
		JOIN chat_projects c ON c.chain = e.created_chain AND c.role = 'primary'
		JOIN projects p ON p.id = c.project_id WHERE e.id = ?`, q.entryID)
	if err != nil {
		return p, err
	}
	if len(rows) == 0 {
		return p, refusal("no_project")
	}
	pending, err := query(q.path, `SELECT 1 FROM questions WHERE entry_id = ? AND status = 'pending'
		AND conflict_id IS NOT NULL`, q.entryID)
	if err != nil {
		return p, err
	}
	if len(pending) > 0 {
		return p, refusal("answer_needed")
	}
	text := rowText(rows[0])
	p = store.Project{Prefix: text("prefix"), Name: text("name"), Key: text("project_key")}
	p.ID, _ = rows[0]["id"].(int64)
	db, err := store.OpenProject(a.home, p)
	if err != nil {
		return p, err
	}
	return p, db.Close()
}

// copyInto writes the new entry of a move and what belongs to it. A flagged
// entry that the owner accepts gets the answer as a source (4.4).
func (a *app) copyInto(tx *sql.Tx, q *asked, m store.Move, w write) (string, error) {
	src, err := store.OpenRead(q.path)
	if err != nil {
		return "", err
	}
	defer src.Close()
	id, err := store.CopyMoved(tx, src, m)
	if err != nil {
		return "", err
	}
	if err := indexEntry(tx, id); err != nil {
		return "", err
	}
	if !slices.Contains(q.reasons, "flag") {
		return id, nil
	}
	if err := addSource(tx, id, w.quote, w.in.SourceID, w.in.Kind, true, w.now); err != nil {
		return "", err
	}
	_, err = tx.Exec("UPDATE entries SET trust = 'owner' WHERE id = ?", id)
	return id, err
}

// moveClash refuses a move into the file at path: a duplicate of the entry in
// that file (4.7), or a contradiction in it or in the common file (4.6).
func (a *app) moveClash(tx *sql.Tx, q *asked, path string) error {
	there, err := candidates(tx, path, a.embedModel())
	if err != nil {
		return err
	}
	tokens := textrules.Tokens(q.body)
	if dup := a.duplicateIn(there, q, tokens); dup != "" {
		return refusal("duplicate:" + dup)
	}
	if q.kind != "rule" && q.kind != "decision" {
		return nil
	}
	common, err := a.candidatesOf(q.path)
	if err != nil {
		return err
	}
	var hits []candidate
	neg := textrules.Negative(q.body)
	for _, c := range append(there, common...) {
		if c.id != q.entryID && c.ruled() && textrules.Contradiction(tokens, neg, c.tokens, c.neg) != "" {
			hits = append(hits, c)
		}
	}
	if len(hits) == 0 {
		return nil
	}
	best := slices.MinFunc(hits, func(x, y candidate) int {
		return cmp.Or(cmp.Compare(textrules.Jaccard(tokens, y.tokens), textrules.Jaccard(tokens, x.tokens)), newest(x, y))
	})
	return refusal(fmt.Sprintf("conflicts_with:%s", best.id))
}

// duplicateIn is the id of the duplicate of the entry of q among cands, with the
// precedence of 4.7, or "". An archived entry and an old rejected one are none.
func (a *app) duplicateIn(cands []candidate, q *asked, tokens []string) string {
	rank := map[string]int{"active": 1, "proposed": 2, "rejected": 3}
	var hits []candidate
	for _, c := range cands {
		if c.status == "rejected" {
			if t, err := time.Parse(time.RFC3339Nano, c.changed); err != nil || a.now.Sub(t) > rejectedFor {
				continue
			}
		}
		if rank[c.status] > 0 && c.kind == q.kind && textrules.Duplicate(q.body, tokens, c.text, c.tokens) {
			hits = append(hits, c)
		}
	}
	if len(hits) == 0 {
		return ""
	}
	return slices.MinFunc(hits, func(x, y candidate) int { return cmp.Or(rank[x.status]-rank[y.status], newest(x, y)) }).id
}
