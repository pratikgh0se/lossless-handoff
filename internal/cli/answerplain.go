package cli

// A question with no entry (4.10): level_full here, link and others from their
// own files.

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// plainAnswer answers the questions of one reason.
type plainAnswer struct {
	words func(label string) []string // more words of an option than listWords gives (4.11), or nil
	// apply sets write (a change in the file of the question) and out of the
	// effect. It only reads.
	apply func(a *app, q *asked, option string) (effect, error)
}

// plainAnswers are the answers by the first reason. Each file adds its own in init.
var plainAnswers = map[string]plainAnswer{
	"level_full": {apply: (*app).levelList},
}

// listWords are the words of the list options, in each question that has them
// except review_rest (4.11).
func listWords(label string) []string {
	switch label {
	case "Show me the list":
		return []string{"yes", "ok", "okay", "show me", "list"}
	case "Not now":
		return []string{"no", "not now", "later"}
	}
	return nil
}

func (a *app) plainEffect(q *asked, option string) (effect, error) {
	h, ok := plainAnswers[firstReason(q)]
	if !ok {
		return effect{}, fmt.Errorf("question %s has no answer in this stage", q.id)
	}
	return h.apply(a, q, option)
}

func firstReason(q *asked) string {
	if len(q.reasons) == 0 {
		return ""
	}
	return q.reasons[0]
}

// plain reports a question with no entry. A ref to an entry that was never asked
// has no question id.
func (q *asked) plain() bool { return q.id != "" && q.entryID == "" }

// readPlain reads a question with no entry. body is its text without the tag,
// which a shown record must hold (4.11).
func readPlain(path string, id any) (*asked, error) {
	db, err := store.OpenRead(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	q := &asked{path: path, num: -1} // no owner words name it
	var reasons, options string
	err = db.QueryRow("SELECT id, tag, text, status, chain, reasons, options FROM questions WHERE id = ?", id).
		Scan(&q.id, &q.tag, &q.text, &q.status, &q.chain, &reasons, &options)
	if err != nil {
		return nil, fmt.Errorf("question %v: %w", id, err)
	}
	q.body = strings.TrimSuffix(q.text, " [q:"+q.tag+"]")
	if err := json.Unmarshal([]byte(reasons), &q.reasons); err != nil {
		return nil, err
	}
	return q, json.Unmarshal([]byte(options), &q.options)
}

// ensurePlain gives the pending question of the file with the reasons, chain and
// op of want and a text that starts with head; else it stores want, with a new id
// and tag. want.Text is the text without its tag.
func (a *app) ensurePlain(path, head string, want question) (q *question, made bool, err error) {
	taken, err := a.askedBefore("")
	if err != nil {
		return nil, false, err
	}
	want = a.numbered(want, taken)
	reasons, _ := json.Marshal(want.Reasons) // strings always encode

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
	var old question
	var oldOptions string
	err = tx.QueryRow(`SELECT id, tag, text, options FROM questions
		WHERE status = 'pending' AND reasons = ? AND instr(text, ?) = 1 AND chain IS ? AND op IS ?`,
		string(reasons), head, want.chain, want.op).
		Scan(&old.ID, &old.Tag, &old.Text, &oldOptions)
	if err == nil {
		old.Reasons, old.Strict = want.Reasons, want.Strict
		return &old, false, json.Unmarshal([]byte(oldOptions), &old.Options)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}
	if err := insertPlain(tx, want, a.now.Format(logx.TimeFormat)); err != nil {
		return nil, false, err
	}
	return &want, true, tx.Commit()
}

// numbered gives a question with no entry its id and tag, also in its text.
func (a *app) numbered(q question, taken askedQuestions) question {
	q.ID, q.Tag = store.ULIDAfter(a.now, taken.newest), newTag(taken.tags)
	q.Text += " [q:" + q.Tag + "]"
	return q
}

// insertPlain stores a pending question with no entry.
func insertPlain(exec execer, q question, now string) error {
	reasons, _ := json.Marshal(q.Reasons) // strings always encode
	options, _ := json.Marshal(q.Options)
	_, err := exec.Exec(`INSERT INTO questions (id, tag, chain, reasons, op, strict, text, options, status, asked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?)`, q.ID, q.Tag, q.chain, string(reasons), q.op, q.Strict,
		q.Text, string(options), now)
	return err
}

var plainMarks = strings.NewReplacer(",", " ", ".", " ", ";", " ", ":", " ", "!", " ", "?", " ",
	`"`, " ", "(", " ", ")", " ")

func plainNorm(s string) string {
	return strings.Join(strings.Fields(plainMarks.Replace(owner.Norm(s))), " ")
}

// choosePlain is choose() of 4.11 step 7 for a question with no entry, whose
// words textrules does not hold: the one option that words name, or "". Words of
// a link or linked_full question that name another project name none (step 7e).
func choosePlain(words string, q *asked) string {
	w := plainNorm(words)
	type phrase struct{ text, option string }
	var phrases []phrase
	for _, o := range q.options {
		if w == plainNorm(o) {
			return o
		}
		var more []string
		if firstReason(q) != "review_rest" { // it takes its labels only (4.11)
			more = listWords(o)
		}
		if h := plainAnswers[firstReason(q)]; h.words != nil {
			more = append(more, h.words(o)...)
		}
		for _, p := range append(more, o) {
			phrases = append(phrases, phrase{plainNorm(p), o})
		}
	}
	slices.SortStableFunc(phrases, func(a, b phrase) int { return cmp.Compare(len(b.text), len(a.text)) })
	left := w // w with each matched phrase as "|", so the places stay
	option, found := "", map[string]bool{}
	for _, p := range phrases {
		// has_word; no phrase matches across a deletion
		for at := textrules.Places(left, p.text); len(at) > 0; at = textrules.Places(left, p.text) {
			left = left[:at[0]] + strings.Repeat("|", len(p.text)) + left[at[0]+len(p.text):]
			option, found[p.option] = p.option, true
		}
	}
	if len(found) != 1 || option != "Not now" && option != doNotLink && option != doNotProceed && textrules.Negative(left) {
		return ""
	}
	if namesOtherProject(q, w, left) {
		return ""
	}
	return option
}
