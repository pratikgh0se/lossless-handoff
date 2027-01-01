package cli

// The demote question of a full start block (4.10, 5.2) and its answer (4.12).

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	manyCritical = 10                 // more active critical entries ask too (5.2)
	demoteAgain  = 7 * 24 * time.Hour // one demote question per project in this time
)

// demoteDue holds when the file of a project gets a new demote question. Its
// arguments are the important lines left out, manyCritical and the oldest time
// that still counts as recent. No question expires, so a pending one counts too.
// The two reasons values are the two forms of the question (4.10).
const demoteDue = `(? > 0 OR (SELECT count(*) FROM entries WHERE status = 'active' AND priority = 'critical') > ?)
	AND NOT EXISTS (SELECT 1 FROM questions WHERE reasons IN ('["demote"]', '["demote","critical_count"]')
		AND (status = 'pending' OR asked_at > ?))`

func init() { plainAnswers["demote"] = plainAnswer{apply: (*app).demoteList} }

// askDemote makes the demote question of the primary project p of a start block
// that left out hidden important lines, when it is due. p is nil for a chat with
// no primary project. A failure is logged only: the block is still printed.
func (a *app) askDemote(p *scoped, hidden int) {
	if p == nil {
		return
	}
	if err := a.makeDemote(*p, hidden); err != nil {
		a.logEvent("error", map[string]any{"message": "demote question: " + err.Error()})
	}
}

func (a *app) makeDemote(p scoped, hidden int) error {
	since := a.now.Add(-demoteAgain).Format(logx.TimeFormat)
	// Read first, so that most starts take no write lock.
	rows, err := a.fileRows(p, `SELECT (SELECT count(*) FROM entries WHERE status = 'active' AND priority = 'critical') AS pc
		WHERE `+demoteDue, hidden, manyCritical, since)
	if err != nil || len(rows) == 0 {
		return err
	}
	taken, err := a.askedBefore("")
	if err != nil {
		return err
	}
	id, tag := store.ULIDAfter(a.now, taken.newest), newTag(taken.tags)
	name := cut(owner.Clean(p.name), nameCut)
	text := fmt.Sprintf("The Plot Armor start block for %s is full (%d important entries not shown). "+
		"Close stale tasks or demote entries now? [q:%s]", name, hidden, tag)
	reasons := []string{"demote"}
	if hidden == 0 { // then the critical entries of the file are the cause
		text = fmt.Sprintf("%s has %d critical entries (more than %d). Each one is in every chat of this project. "+
			"Demote or end some now? [q:%s]", name, rows[0]["pc"], manyCritical, tag)
		reasons = append(reasons, "critical_count")
	}
	reasonsJSON, _ := json.Marshal(reasons) // strings always encode
	options, _ := json.Marshal([]string{"Show me the list", "Not now"})

	db, err := store.OpenWriteWait(store.Path(a.home, p.key), a.lockWait)
	if err != nil {
		return err
	}
	defer db.Close()
	// One statement: another chat cannot add a question between test and insert.
	res, err := db.Exec(`INSERT INTO questions (id, tag, reasons, strict, text, options, status, asked_at)
		SELECT ?, ?, ?, 0, ?, ?, 'pending', ? WHERE `+demoteDue, id, tag, string(reasonsJSON), text, string(options),
		a.now.Format(logx.TimeFormat), hidden, manyCritical, since)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	a.logEvent("question", map[string]any{"chain": "", "project": p.prefix, "question_id": id,
		"entry_id": "", "reasons": reasons})
	return nil
}

// demoteList is the answer of a demote question: "Show me the list" gives the
// entries of the project's index and the open tasks that did not change for 14
// days, both oldest first. When the text gave the number of critical entries,
// the active critical ones come before the index. It changes no entry.
func (a *app) demoteList(q *asked, option string) (effect, error) {
	// levelList reads the tasks. A demote text names no level, so its list is empty.
	e, err := a.levelList(q, option)
	if err != nil || e.out == nil {
		return e, err
	}
	list, err := query(q.path, `SELECT id, kind, text FROM entries
		WHERE priority <> 'critical' AND kind <> 'handoff' AND (status = 'active' OR status = 'proposed' AND hold = 0)
			OR ? AND priority = 'critical' AND status = 'active'
		ORDER BY priority = 'critical' DESC, created_at, num`, slices.Contains(q.reasons, "critical_count"))
	if err != nil {
		return effect{}, err
	}
	for _, r := range list {
		deliverRow(r)
	}
	e.out["list"] = list
	return e, nil
}
