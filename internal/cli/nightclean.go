package cli

// The night job: the question clean-up (LLD 4.10) and the start of the gate 2
// checker (G.1).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// cleanQuestions frees the questions of dead chats, then writes moot on the
// conflict questions whose old entry ended. recoverClaims then asks the next
// question, or ends the hold, of each entry that such a question leaves held.
func (a *app) cleanQuestions() error {
	// The chats first, so that a next question takes the freed chain.
	for _, path := range a.files {
		if err := a.freeDeadChats(path); err != nil {
			return err
		}
	}
	for _, path := range a.files {
		if err := a.mootEnded(path); err != nil {
			return err
		}
	}
	return a.recoverClaims()
}

// freeDeadChats makes the link and linked_full questions of dead chats moot and
// sets the chain of each other pending question of a dead chat to NULL.
func (a *app) freeDeadChats(path string) error {
	rows, err := query(path, `SELECT id, chain, json_extract(reasons, '$[0]') AS reason FROM questions
		WHERE status = 'pending' AND chain IS NOT NULL`)
	if err != nil || len(rows) == 0 {
		return err
	}
	db, err := store.OpenWrite(path)
	if err != nil {
		return err
	}
	defer db.Close()
	for _, r := range rows {
		dead, err := a.deadChain(r["chain"])
		if err != nil {
			return err
		}
		if !dead {
			continue
		}
		if r["reason"] == "link" || r["reason"] == "linked_full" {
			_, err = db.Exec(`UPDATE questions SET status = 'moot', answered_at = ?, answer_source = 'code'
				WHERE id = ? AND status = 'pending'`, a.clock().Format(logx.TimeFormat), r["id"])
		} else {
			_, err = db.Exec("UPDATE questions SET chain = NULL WHERE id = ? AND status = 'pending'", r["id"])
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// mootEnded writes moot on each pending conflict question of the file whose old
// entry, followed through moved_to, is no longer active or proposed.
func (a *app) mootEnded(path string) error {
	rows, err := query(path, `SELECT q.id, q.entry_id, q.conflict_id, c.old_id FROM questions q
		JOIN conflicts c ON c.id = q.conflict_id WHERE q.status = 'pending'`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		open, err := a.isOpen("pending", r["old_id"])
		if err != nil {
			return err
		}
		if open {
			continue
		}
		if err := a.mootConflict(path, r); err != nil {
			return err
		}
	}
	return nil
}

// mootConflict makes the question moot and closes its conflict, in one
// transaction. The source is that of the change of the old entry.
func (a *app) mootConflict(path string, r map[string]any) error {
	old, err := store.FollowMoved(fmt.Sprint(r["old_id"]), a.queryAll)
	if err != nil {
		return err
	}
	ended, err := a.queryAll(`SELECT COALESCE(status_source, '') AS source, changed_chain FROM entries
		WHERE id = ?`, old)
	if err != nil || len(ended) == 0 {
		return err
	}
	source, at := ended[0]["source"], a.clock().Format(logx.TimeFormat)
	db, err := store.OpenWrite(path)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE questions SET status = 'moot', answered_at = ?, answer_source = ?
		WHERE id = ? AND status = 'pending'`, at, source, r["id"]); err != nil {
		return err
	}
	res, err := tx.Exec(`UPDATE conflicts SET status = 'moot', closed_at = ?, close_source = ?
		WHERE id = ? AND status = 'open'`, at, source, r["conflict_id"])
	if err != nil {
		return err
	}
	closed, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if closed > 0 {
		project, _, _ := strings.Cut(fmt.Sprint(r["entry_id"]), "-")
		a.logEvent("conflict_close", map[string]any{"chain": ended[0]["changed_chain"], "project": project,
			"conflict_id": r["conflict_id"], "new_id": r["entry_id"], "old_id": old, "close_source": source})
	}
	return nil
}

// startChecker starts config.gate2_checker, the path of a program, and does not
// wait for it. With no value it starts nothing.
func (a *app) startChecker() error {
	data, err := os.ReadFile(filepath.Join(a.home, "config.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var cfg struct {
		Checker string `json:"gate2_checker"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil || cfg.Checker == "" {
		return err
	}
	cmd := exec.Command(cfg.Checker)
	// Its own session: launchd stops what stays in the group of the night job.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
