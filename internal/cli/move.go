package cli

import (
	"cmp"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

func init() {
	levelEffects["Only this project"] = (*app).onlyThisProject
	levelEffects["Save for all projects"] = (*app).forAllProjects
	levelEffects["All projects, important"] = (*app).forAllProjects
}

// onlyThisProject moves an entry of the common file into the file of the primary
// project of the chat that made it (4.12).
func (a *app) onlyThisProject(q *asked, _ string) (effect, bool, error) {
	p, err := a.moveTarget(q)
	if err != nil {
		return effect{}, false, err
	}
	return a.moveEffect(q, p, q.priority), true, nil
}

// forAllProjects moves an entry of a project file into the common file, with the
// priority of the option (4.12). A question with "Also replaces" is a merge
// (10.3), which is not built.
func (a *app) forAllProjects(q *asked, option string) (effect, bool, error) {
	if alsoReplaces.MatchString(q.text) {
		return effect{}, false, nil
	}
	if q.kind != "rule" && q.kind != "decision" { // the common file holds no other kind (10.3)
		return effect{}, false, usageError("usage: only a rule or a decision goes to all projects")
	}
	if err := noPendingConflict(q); err != nil {
		return effect{}, false, err
	}
	priority := q.priority
	if option == "All projects, important" {
		priority = "important"
	}
	return a.moveEffect(q, store.Project{ID: 1, Prefix: "ALL", Key: "common"}, priority), true, nil
}

// moveEffect moves the entry of q into the file of p: an active copy there with
// priority, then the archive of the old entry (10.3, 2.1).
func (a *app) moveEffect(q *asked, p store.Project, priority string) effect {
	newID := ""
	move := func(w write) store.Move {
		return store.Move{Old: q.entryID, Status: "active", Priority: priority, ProjectID: p.ID, Claim: w.claim,
			Chain: w.chain, Source: w.in.SourceID, Now: w.at}
	}
	path := store.Path(a.home, p.Key)
	old, _, _ := strings.Cut(q.entryID, "-")
	return effect{status: "active", priority: priority,
		before: []target{{path, func(tx *sql.Tx, w write) (err error) {
			other, err := a.otherFile(path, w.chain)
			if err != nil {
				return err
			}
			if err := a.moveClash(tx, q, path, other); err != nil {
				return err
			}
			newID, err = a.copyInto(tx, q, move(w), w)
			return err
		}}},
		write: func(tx *sql.Tx, w write) error { return store.ArchiveOld(tx, move(w), newID) },
		done: func(w write) {
			a.logEvent("move", map[string]any{"chain": w.chain, "project": p.Prefix, "old_id": q.entryID, "new_id": newID})
			a.logEvent("status", map[string]any{"chain": w.chain, "project": old, "id": q.entryID, "field": "moved_to",
				"from": "", "to": newID, "actor": "owner", "source": w.in.SourceID})
		},
	}
}

// otherFile is the second file of the candidate set of a move into path (4.7):
// for the common file that of the chain's primary project, "" with none, and for
// a project file the common one.
func (a *app) otherFile(path, chain string) (string, error) {
	common := store.Path(a.home, "common")
	if path != common {
		return common, nil
	}
	_, key, err := a.lookup(primary, chain)
	if file := store.Path(a.home, key); err == nil && slices.Contains(a.files, file) {
		return file, nil
	}
	return "", err
}

// noPendingConflict refuses the move of an entry with a pending conflict
// question (4.10).
func noPendingConflict(q *asked) error {
	pending, err := query(q.path, `SELECT 1 FROM questions WHERE entry_id = ? AND status = 'pending'
		AND conflict_id IS NOT NULL`, q.entryID)
	if err == nil && len(pending) > 0 {
		err = refusal("answer_needed")
	}
	return err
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
	if err := noPendingConflict(q); err != nil {
		return p, err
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
// that file (4.7), or a contradiction in it or in the file at other, "" for none
// (4.6).
func (a *app) moveClash(tx *sql.Tx, q *asked, path, other string) error {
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
	if other != "" {
		more, err := a.candidatesOf(other)
		if err != nil {
			return err
		}
		there = append(there, more...)
	}
	var hits []candidate
	neg := textrules.Negative(q.body)
	for _, c := range there {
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
