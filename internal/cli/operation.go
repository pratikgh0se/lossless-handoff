package cli

// The `operation` question (4.10, 4.11, 15.3): a paid run, the switch and a
// change that cannot come back run only after a `Proceed` pop-up answer, and one
// answer permits one run. The commands that need it call askOperation without
// --confirm and confirmOperation with it.

import (
	"database/sql"
	"errors"
	"os"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	operationReason = "operation"
	proceed         = "Proceed"
	doNotProceed    = "Do not proceed"
	confirmFor      = 30 * time.Minute // an answer permits a run for less than this
)

func init() {
	// The answer changes only its question: confirmOperation reads it.
	plainAnswers[operationReason] = plainAnswer{apply: func(*app, *asked, string) (effect, error) { return effect{}, nil }}
}

// askOperation asks whether the operation op may run and prints the result
// `asked`. op is the name of the operation and its key numbers, text is what the
// owner reads of it. The pending question of the same op, text and chat is
// given again.
func (a *app) askOperation(op, text string) error {
	var chain any // none outside a chat
	if sid := os.Getenv("CLAUDE_CODE_SESSION_ID"); sid != "" {
		c, _, err := a.liveSession(sid)
		if err != nil {
			return err
		}
		if c != "" {
			chain = c
		}
	}
	text = "Plot Armor: " + text + " Proceed?"
	q, _, err := a.ensurePlain(store.Path(a.home, "common"), text, question{Reasons: []string{operationReason},
		Text: text, Options: []string{proceed, doNotProceed}, Strict: true,
		chain: chain, op: op})
	if err != nil {
		return err
	}
	q.Text, q.Options = forPopup(q.Text, q.Options)
	a.logOperation(q.ID, op, "asked")
	return a.printJSON(map[string]any{"status": "asked", "ask": q})
}

// confirmOperation permits one run of op for the question qid, or refuses it
// with op_not_confirmed. The command runs only on a nil error.
func (a *app) confirmOperation(qid, op string) error {
	ok, err := a.consumeOperation(qid, op)
	if err != nil {
		return err
	}
	if !ok {
		a.logOperation(echo(qid), op, "refused")
		return a.refuse("op_not_confirmed", nil)
	}
	a.logOperation(qid, op, "run")
	return nil
}

// operationAnswer is the test of an answer, with no write: qid has an applied
// `Proceed` answer for op that is not used and is less than confirmFor old at
// the time at. source is the key under which the answer is used up.
func operationAnswer(db interface {
	QueryRow(string, ...any) *sql.Row
}, qid, op string, at time.Time) (source string, ok bool, err error) {
	var given, answered string
	err = db.QueryRow(`SELECT q.answer_source, i.ts, q.answered_at FROM questions q
		JOIN owner_inputs i ON i.source_id = q.answer_source
		WHERE q.id = ? AND q.reasons = '["operation"]' AND q.op = ? AND q.status = 'answered' AND q.answer = ?
		AND NOT EXISTS (SELECT 1 FROM consumed c WHERE c.source_id = q.answer_source AND c.command = 'op'
		AND c.target = q.op)`, qid, op, proceed).Scan(&source, &given, &answered)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	for _, ts := range []string{given, answered} { // the pick of the owner and its use as the answer
		when, err := time.Parse(time.RFC3339, ts)
		if err != nil {
			return "", false, err
		}
		if age := at.Sub(when); age < 0 || age >= confirmFor {
			return "", false, nil
		}
	}
	return source, true, nil
}

// consumeOperation checks the answer and uses it up in one immediate
// transaction, so of two runs at the same moment only one goes on. A run that
// tested the answer before gives the time of that test as asOf; its age counts
// then.
func (a *app) consumeOperation(qid, op string, asOf ...time.Time) (bool, error) {
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return false, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	now := a.clock() // read after the lock (F10-5)
	source, ok, err := operationAnswer(tx, qid, op, append(asOf, now)[0])
	if err != nil || !ok {
		return false, err
	}
	res, err := tx.Exec(`INSERT OR IGNORE INTO consumed (source_id, command, target, ts, state, claim)
		VALUES (?, 'op', ?, ?, 'done', ?)`, source, op, now.Format(logx.TimeFormat), store.NewULID(now))
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	return true, tx.Commit()
}

func (a *app) logOperation(qid, op, result string) {
	a.logEvent("operation", map[string]any{"question_id": qid, "op": op, "result": result})
}
