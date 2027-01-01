package cli

// The review question of one imported entry and its answer (4.10 to 4.12, 12.4).

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// askReview gives the pending question of the entry id of the file at path, or
// makes its review question (4.10, 12.4). chain is the caller's chain, or nil
// for the distiller and pa nightly. q is nil when the entry needs no review: it
// has no import mark, or it is not active or proposed. It changes no entry.
func (a *app) askReview(path, id string, chain any) (q *question, made bool, err error) {
	taken, err := a.askedBefore("")
	if err != nil {
		return nil, false, err
	}
	db, err := store.OpenWrite(path)
	if err != nil {
		return nil, false, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	if q, err = pendingQuestion(tx, id); err != nil {
		return nil, false, err
	}
	if q == nil {
		q, err = reviewQuestion(tx, id, store.ULIDAfter(a.now, taken.newest), newTag(taken.tags))
		if err != nil || q == nil {
			return nil, false, err
		}
		if err := insertQuestion(tx, q, id, nil, chain, a.clock().Format(logx.TimeFormat)); err != nil {
			return nil, false, err
		}
		if err := tx.Commit(); err != nil {
			return nil, false, err
		}
		made = true
		prefix, _, _ := strings.Cut(id, "-")
		line := map[string]any{"chain": "", "project": prefix, "question_id": q.ID, "entry_id": id, "reasons": q.Reasons}
		if chain != nil {
			line["chain"] = chain
		}
		a.logEvent("question", line)
	}
	q.Text, q.Options = forPopup(q.Text, q.Options)
	return q, made, nil
}

// reviewQuestion builds the review question of a marked entry, or nil. The text
// is stored as the pop-up shows it, so that the answer can equal it.
func reviewQuestion(tx *sql.Tx, id, qid, tag string) (*question, error) {
	var kind, text, why string
	var marked bool
	err := tx.QueryRow("SELECT kind, text, why, "+unreviewedCol+
		" FROM entries WHERE id = ? AND status IN ('active', 'proposed')", id).Scan(&kind, &text, &why, &marked)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !marked {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	options := []string{"Critical", "Important", "Normal", "End"}
	if !mdSafe(text, why) {
		options = options[1:]
	}
	body := fmt.Sprintf(`Review %s (%s): "%s" (why: %s) [q:%s]`, id, kind, unlabel(text), unlabel(why), tag)
	return &question{ID: qid, Tag: tag, Text: popupText(body), Options: options,
		Reasons: []string{"review"}, Strict: true}, nil
}

// reviewEffect is the effect of an answer to a review question (4.12). The
// answer source that writeEdge stores ends the import mark.
func reviewEffect(q *asked, option string) (effect, bool, error) {
	switch {
	case option == "End":
		return effect{status: "archived", priority: q.priority}, true, nil
	case option == "Critical" && !mdSafe(q.body, q.why):
		return effect{}, false, refusal("md_unsafe_text")
	}
	return effect{status: "active", priority: strings.ToLower(option)}, true, nil
}

// replacesMarked reports a conflict whose old entry has the import mark. There
// "Use new" is strict (4.11).
func (a *app) replacesMarked(q *asked) (bool, error) {
	if q.oldID == nil {
		return false, nil
	}
	rows, err := a.queryAll("SELECT "+unreviewedCol+" FROM entries WHERE id = ?", q.oldID)
	return len(rows) > 0 && rows[0]["unreviewed"] == int64(1), err
}
