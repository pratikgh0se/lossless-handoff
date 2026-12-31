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
	q, made, err = a.reviewIn(path, id, chain, false)
	if q != nil {
		q.Text, q.Options = forPopup(q.Text, q.Options)
	}
	return q, made, err
}

// reviewIn is addReview in its own transaction, with the log line. It gives the
// question as stored.
func (a *app) reviewIn(path, id string, chain any, acted bool) (q *question, made bool, err error) {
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
	q, made, err = a.addReview(tx, id, chain, acted)
	if err != nil || !made {
		return q, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	a.logReview(q, id, chain)
	return q, true, nil
}

// addReview gives the pending question of the entry, or adds its review question
// in tx. acted asks also about an entry that has no import mark any more: a
// changed 0.25 line can ask for it again (12.5).
func (a *app) addReview(tx *sql.Tx, id string, chain any, acted bool) (q *question, made bool, err error) {
	if q, err = pendingQuestion(tx, id); err != nil || q != nil {
		return q, false, err
	}
	q, err = a.reviewQuestion(tx, id, acted)
	if err != nil || q == nil {
		return nil, false, err
	}
	err = insertQuestion(tx, q, id, nil, chain, a.clock().Format(logx.TimeFormat))
	return q, err == nil, err
}

// logReview logs a new review question, after its commit.
func (a *app) logReview(q *question, id string, chain any) {
	prefix, _, _ := strings.Cut(id, "-")
	line := map[string]any{"chain": "", "project": prefix, "question_id": q.ID, "entry_id": id, "reasons": q.Reasons}
	if chain != nil {
		line["chain"] = chain
	}
	a.logEvent("question", line)
}

// reviewQuestion builds the review question of a marked entry, or of any open
// one with acted, else nil. The text is stored as the pop-up shows it, so that
// the answer can equal it.
func (a *app) reviewQuestion(tx *sql.Tx, id string, acted bool) (*question, error) {
	var kind, text, why string
	var marked bool
	err := tx.QueryRow("SELECT kind, text, why, "+unreviewedCol+
		" FROM entries WHERE id = ? AND status IN ('active', 'proposed')", id).Scan(&kind, &text, &why, &marked)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !marked && !acted {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	old, err := a.replacedNow(tx, id)
	if err != nil {
		return nil, err
	}
	q, err := a.newReview(id, kind, text, why, old)
	if err != nil {
		return nil, err
	}
	q.Options = []string{"Critical", "Important", "Normal", "End"}
	if !mdSafe(text, why) {
		q.Options = q.Options[1:]
	}
	return q, nil
}

// newReview is a review question with a new id and tag, and no options yet.
func (a *app) newReview(id, kind, text, why string, old []mappedEntry) (*question, error) {
	taken, err := a.askedBefore("")
	if err != nil {
		return nil, err
	}
	tag := newTag(taken.tags)
	return &question{ID: store.ULIDAfter(a.now, taken.newest), Tag: tag,
		Text: popupText(reviewBody(id, kind, text, why, tag, old)), Reasons: []string{"review"}, Strict: true}, nil
}

// reviewBody is the text of a review question. It names each entry of old, which
// the answer that keeps the entry archives. When all their texts do not fit in a
// strict question, the last ones are named by id only: no text is cut.
func reviewBody(id, kind, text, why, tag string, old []mappedEntry) string {
	for full := len(old); ; full-- {
		body := fmt.Sprintf(`Review %s (%s): "%s" (why: %s)`, id, kind, unlabel(text), unlabel(why))
		for i, e := range old {
			if i < full {
				body += fmt.Sprintf(` It replaces %s: "%s".`, e.id, unlabel(e.text))
			} else {
				body += fmt.Sprintf(` It also replaces %s.`, e.id)
			}
		}
		body += " [q:" + tag + "]"
		if full == 0 || len(popupText(body)) <= strictMax {
			return body
		}
	}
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
