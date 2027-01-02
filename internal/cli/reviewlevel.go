package cli

// The review_level question of a reviewed entry and its answer (4.10, 4.12, 12.4).

import (
	"database/sql"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const levelReason = "review_level"

// levelReplaces ends a review_level question that lists duplicates. With no list
// the text ends with the ")" of why, so why cannot pose as one.
var levelReplaces = regexp.MustCompile(`\) Also replaces: ([A-Z0-9, …-]+) \[q:[0-9a-f]{8}\]$`)

// levelAsk is the review_level question that follows a review answer which keeps
// the entry of q, or nil. writeEntry stores it with the answer.
func (a *app) levelAsk(q *asked) (*question, error) {
	if q.path == store.Path(a.home, "common") {
		return nil, nil
	}
	also, err := a.mergeCandidates(q)
	ask := len(also) > 0
	if err == nil && !ask {
		var proposed []map[string]any // of the Fable pass (12.4)
		proposed, err = query(q.path, "SELECT 1 FROM import_proposals WHERE entry_id = ? AND level = 'all'", q.entryID)
		ask = len(proposed) > 0
	}
	if err != nil || !ask {
		return nil, err
	}
	taken, err := a.askedBefore("")
	if err != nil {
		return nil, err
	}
	tag := newTag(taken.tags)
	body := fmt.Sprintf(`Should %s hold for all your projects? "%s" (why: %s)`, q.entryID, unlabel(q.body), unlabel(q.why))
	if len(also) > 0 {
		body += " Also replaces: " + cut(strings.Join(also, ", "), partCut)
	}
	body += " [q:" + tag + "]"
	return &question{ID: store.ULIDAfter(a.now, taken.newest), Tag: tag, Text: popupText(body),
		Options: []string{"All projects", "Only this project"}, Reasons: []string{levelReason}, Strict: true}, nil
}

// mergeCandidates are the imported rules of the other projects that have the
// rule of q, with a token Jaccard of 0.80 or more (12.4). Each registered project
// with a store file counts, active or not. The new entry of a changed line whose
// own review waits is none: its answer must also archive the entry that it
// replaces (12.5).
func (a *app) mergeCandidates(q *asked) (ids []string, err error) {
	if q.kind != "rule" {
		return nil, nil
	}
	projects, err := query(store.Path(a.home, "common"), "SELECT project_key FROM projects WHERE id <> 1")
	if err != nil {
		return nil, err
	}
	tokens, neg := textrules.Tokens(q.body), textrules.Negative(q.body)
	for _, p := range projects {
		path := store.Path(a.home, fmt.Sprint(p["project_key"]))
		if path == q.path || !slices.Contains(a.files, path) {
			continue
		}
		rows, err := query(path, `SELECT id, text FROM entries
			WHERE origin = 'migration' AND kind = 'rule' AND status IN ('active', 'proposed')`)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			text := fmt.Sprint(r["text"])
			other := textrules.Tokens(text)
			// The opposite of the rule has the same tokens: it is no duplicate.
			if textrules.Jaccard(tokens, other) >= 0.80 &&
				textrules.Contradiction(tokens, neg, other, textrules.Negative(text)) == "" {
				id := fmt.Sprint(r["id"])
				waits, err := a.waitsToReplace(path, id)
				if err != nil {
					return nil, err
				}
				if !waits {
					ids = append(ids, id)
				}
			}
		}
	}
	slices.Sort(ids)
	return ids, nil
}

// waitsToReplace reports that the answer to the review question of the entry id
// must still archive another entry.
func (a *app) waitsToReplace(path, id string) (bool, error) {
	db, err := store.OpenRead(path)
	if err != nil {
		return false, err
	}
	defer db.Close()
	old, err := a.replacedNow(db, id)
	return len(old) > 0, err
}

// levelAnswer is the effect of a review_level answer (4.12). "All projects" is a
// merge (10.3).
func (a *app) levelAnswer(q *asked, option string) (effect, error) {
	if option == "All projects" {
		return a.levelMerge(q)
	}
	return effect{status: q.state, priority: q.priority, write: func(*sql.Tx, write) error { return nil }}, nil
}

// levelMerge moves the entry into the common file and archives each duplicate
// that the question shows, proposed ones too.
func (a *app) levelMerge(q *asked) (effect, error) {
	var ids []string
	if m := levelReplaces.FindStringSubmatch(q.text); m != nil {
		ids = listIDs(m[1])
	}
	files, err := a.filesOf(ids)
	if err != nil {
		return effect{}, err
	}
	e := a.moveEffect(q, store.Project{ID: 1, Prefix: "ALL", Key: "common"}, q.priority)
	m := &merged{priority: q.priority, proposed: true, files: files, live: map[string]string{}}
	copied, moved := e.before[0].edit, e.done
	e.before[0].edit = func(tx *sql.Tx, w write) error {
		if err := copied(tx, w); err != nil {
			return err
		}
		// The new id, from the row of the move that recovery reads.
		if err := tx.QueryRow("SELECT from_id FROM links WHERE to_id = ? AND source = ?",
			q.entryID, "move:"+w.claim).Scan(&m.newID); err != nil {
			return err
		}
		return m.link(tx, w)
	}
	e.after = m.targets()
	e.done = func(w write) {
		moved(w)
		a.logMerged(m, w)
	}
	return e, nil
}
