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

// consumeOperation checks the answer and uses it up in one immediate
// transaction, so of two runs at the same moment only one goes on.
func (a *app) consumeOperation(qid, op string) (bool, error) {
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
	var source, answered, given string
	err = tx.QueryRow(`SELECT q.answer_source, q.answered_at, i.ts FROM questions q
		JOIN owner_inputs i ON i.source_id = q.answer_source
		WHERE q.id = ? AND q.reasons = '["operation"]' AND q.op = ? AND q.status = 'answered' AND q.answer = ?`,
		qid, op, proceed).Scan(&source, &answered, &given)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now := a.clock()                               // read after the lock (F10-5)
	for _, ts := range []string{given, answered} { // the pick of the owner and its use as the answer
		at, err := time.Parse(time.RFC3339, ts)
		if err != nil {
			return false, err
		}
		if age := now.Sub(at); age < 0 || age >= confirmFor {
			return false, nil
		}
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
