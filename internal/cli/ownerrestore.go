package cli

// `pa restore` (3.1): the archived → active edge, its refusals and, for a critical
// or common entry, its strict question (3.2).

import (
	"cmp"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// restore is `pa restore <id> [--quote q]`.
func (a *app) restore(args []string) error {
	ref, quote, err := ownerArgs(flag.NewFlagSet("restore", flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	o, err := a.order("restore", textrules.Command{Action: textrules.Restore}, ref, quote)
	if err != nil {
		return err
	}
	// An answer that moves or merges entries holds this lock between its files.
	unlock, err := a.lockMD("answer")
	if err != nil {
		return err
	}
	defer unlock()
	out, err := a.restoreOrAsk(o)
	var full *levelFull
	var no refusal
	switch {
	case errors.As(err, &full):
		ask, err := a.askLevelFull(full, o.id)
		if err != nil {
			return err
		}
		return a.refuse("level_full", map[string]any{"level": full.level.name, "ask": ask})
	case errors.As(err, &no):
		return a.refuse(string(no), nil)
	case err != nil:
		return err
	}
	return a.printJSON(out)
}

// restoreOrAsk makes the entry of o active, or asks for the pop-up answer that a
// critical or common entry needs.
func (a *app) restoreOrAsk(o ownerOrder) (map[string]any, error) {
	e, err := a.archivedEntry(o)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"status": "applied", "id": o.id, "from": e.state, "to": "active"}
	if e.priority != "critical" && o.path != store.Path(a.home, "common") {
		return out, a.consume(o, a.restoreEdit(o.id, o.path))
	}
	// Every refusal and the cap check come before the question.
	if err := a.tryEdit(o, a.restoreEdit(o.id, o.path)); err != nil {
		return nil, err
	}
	q, err := a.askRestore(e, o.chain)
	if err != nil {
		return nil, err
	}
	out["status"], out["to"], out["ask"] = "asked", e.state, q
	return out, nil
}

// archivedEntry reads the entry of o as a question needs it.
func (a *app) archivedEntry(o ownerOrder) (*asked, error) {
	db, err := store.OpenRead(o.path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	e := &asked{path: o.path, entryID: o.id}
	err = db.QueryRow("SELECT kind, priority, status, text, why, project_id FROM entries WHERE id = ?", o.id).
		Scan(&e.kind, &e.priority, &e.state, &e.body, &e.why, &e.projectID)
	return e, err
}

// restores reports a question of `pa restore`: no other question with only these
// reasons is open while its entry is archived, because the edge to archived
// closes the questions of an entry (4.10 Moot).
func (q *asked) restores() bool {
	return q.state == "archived" && len(q.reasons) > 0 &&
		!slices.ContainsFunc(q.reasons, func(r string) bool { return r != "critical" && r != "all" })
}

// restoreEdit makes the archived entry id of the file at path active, after its
// refusals.
func (a *app) restoreEdit(id, path string) editFunc {
	return func(tx *sql.Tx, w write) error {
		var kind, status, priority, text string
		var imported bool
		// An imported entry needs an applied pop-up answer of its own (11.1).
		err := tx.QueryRow(`SELECT kind, status, priority, text, origin = 'migration' AND imported_unverified = 1
			AND NOT EXISTS (SELECT 1 FROM questions WHERE entry_id = entries.id AND status = 'answered'
			AND answer_source GLOB 'popup:*') FROM entries WHERE id = ?`, id).
			Scan(&kind, &status, &priority, &text, &imported)
		switch {
		case err != nil:
			return err
		case status != "archived":
			return refusal("not_archived")
		case imported:
			return refusal("imported")
		}
		by, err := a.replacement(id)
		if err != nil {
			return err
		}
		if by != "" {
			return refusal("replaced_by:" + by)
		}
		switch kind {
		case "handoff":
			err = newerNote(tx, id)
		case "rule", "decision":
			err = a.restoreClash(tx, path, w.chain, text)
		}
		if err != nil {
			return err
		}
		lines, err := writeEdge(tx, ownerEdge{id: id, status: "active", priority: priority, chain: w.chain,
			source: w.in.SourceID, at: w.at})
		if err != nil {
			return err
		}
		*w.lines = append(*w.lines, lines...)
		return nil
	}
}

// newerNote refuses the restore of a handoff note when its author chain has
// written another one since: a project has one open note for each chain (6.2).
func newerNote(tx *sql.Tx, id string) error {
	var by string
	err := tx.QueryRow(`SELECT e.id FROM handoff_notes old JOIN entries o ON o.id = old.entry_id
		JOIN handoff_notes h ON h.author_chain = old.author_chain AND h.entry_id <> old.entry_id AND h.state = 'open'
		JOIN entries e ON e.id = h.entry_id AND e.project_id = o.project_id AND e.status = 'active'
		WHERE old.entry_id = ?`, id).Scan(&by)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	}
	return refusal("replaced_by:" + by)
}

// replacement is an active or proposed entry that replaces id, directly or
// through entries that were replaced in turn, or "".
func (a *app) replacement(id string) (string, error) {
	seen := map[string]bool{id: true}
	for next := []string{id}; len(next) > 0; next = next[1:] {
		rows, err := a.queryAll(`SELECT e.id, e.status FROM links l JOIN entries e ON e.id = l.from_id
			WHERE l.type = 'replaces' AND l.to_id = ? ORDER BY e.created_at DESC, e.num DESC`, next[0])
		if err != nil {
			return "", err
		}
		for _, r := range rows {
			text := rowText(r)
			by, status := text("id"), text("status")
			if status == "active" || status == "proposed" {
				return by, nil
			}
			if !seen[by] {
				seen[by], next = true, append(next, by)
			}
		}
	}
	return "", nil
}

// restoreClash is the detected test of V6 against the candidate set that the
// entry has after the restore (4.6).
func (a *app) restoreClash(tx *sql.Tx, path, chain, body string) error {
	there, err := candidates(tx, path, a.embedModel())
	if err != nil {
		return err
	}
	other, err := a.otherFile(path, chain)
	if err != nil {
		return err
	}
	if other != "" {
		more, err := a.candidatesOf(other)
		if err != nil {
			return err
		}
		there = append(there, more...)
	}
	tokens, neg := textrules.Tokens(body), textrules.Negative(body)
	hits := slices.DeleteFunc(there, func(c candidate) bool {
		return !c.ruled() || textrules.Contradiction(tokens, neg, c.tokens, c.neg) == ""
	})
	if len(hits) == 0 {
		return nil
	}
	best := slices.MinFunc(hits, func(x, y candidate) int {
		return cmp.Or(cmp.Compare(textrules.Jaccard(tokens, y.tokens), textrules.Jaccard(tokens, x.tokens)), newest(x, y))
	})
	return refusal(fmt.Sprintf("conflicts_with:%s", best.id))
}

// tryEdit runs edit and the cap check as consume does, and rolls them back.
func (a *app) tryEdit(o ownerOrder, edit editFunc) error {
	db, err := store.OpenWrite(o.path)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	w := write{chain: o.chain, in: o.in, at: a.clock(), lines: new([]map[string]any)}
	err = guardLevels(tx, o.path == store.Path(a.home, "common"), func() error { return edit(tx, w) })
	var full *levelFull
	if errors.As(err, &full) {
		full.path = o.path
	}
	return err
}

// askRestore gives the pending question of the entry e, or makes the strict one.
// Its options are those of an active entry (4.10): the second keeps it archived.
func (a *app) askRestore(e *asked, chain string) (*question, error) {
	var reasons []string
	if e.priority == "critical" {
		if !mdSafe(e.body, e.why) {
			return nil, refusal("md_unsafe_text")
		}
		reasons = []string{"critical"}
	}
	if e.path == store.Path(a.home, "common") {
		reasons = append(reasons, "all")
	}
	db, err := store.OpenWrite(e.path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	q, err := pendingQuestion(db, e.entryID)
	if err != nil {
		return nil, err
	}
	if q == nil {
		e.reasons = reasons
		if q, err = a.reask(e, e.reasons, chain); err != nil {
			return nil, err
		}
		if err := insertQuestion(db, q, e.entryID, nil, chain, a.clock().Format(logx.TimeFormat)); err != nil {
			return nil, err
		}
		prefix, _, _ := strings.Cut(e.entryID, "-")
		a.logEvent("question", map[string]any{"chain": chain, "project": prefix, "question_id": q.ID,
			"entry_id": e.entryID, "reasons": q.Reasons})
	}
	q.Text, q.Options = forPopup(q.Text, q.Options)
	return q, nil
}
