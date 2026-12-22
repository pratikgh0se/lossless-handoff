package cli

// Distill triggers and the drain spawn (LLD 7.2, 7.6 queue limit, 7.7 queue rule
// and drain; contract S5-2A to S5-2H).

import (
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	queueLimit     = 200 // queued jobs (7.6)
	closeBytes     = 1000
	keyMomentBytes = 4000
	keyMomentGap   = 15 * time.Minute
	missedAfter    = 24 * time.Hour
)

// distillSession is what the due rules read of a session.
type distillSession struct {
	interactive sql.NullInt64
	transcript  string
	off         int64
	lastMoment  sql.NullString
	project     sql.NullInt64 // the primary project of its chain
}

func readDistillSession(q interface{ QueryRow(string, ...any) *sql.Row }, sid string) (s distillSession, err error) {
	err = q.QueryRow(`SELECT interactive, transcript, distill_off, last_key_moment_distill,
		(SELECT p.project_id FROM chat_projects p WHERE p.chain = sessions.chain AND p.role = 'primary')
		FROM sessions WHERE sid = ?`, sid).Scan(&s.interactive, &s.transcript, &s.off, &s.lastMoment, &s.project)
	return s, err
}

// open is the transcript size minus distill_off.
func (s distillSession) open() int64 { return transcriptSize(s.transcript) - s.off }

// transcriptSize is the byte size of a regular file, 0 for any other path.
func transcriptSize(path string) int64 {
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return info.Size()
	}
	return 0
}

// live is true in mode live. A distill job is queued only then (7.2).
func (a *app) live() (bool, error) {
	mode, err := config.Mode(a.home)
	return mode == "live", err
}

// hookDistill queues the distill job that a main-chat event makes due, then
// starts a drain. It never fails the hook: a missed job is queued by pa nightly.
func (a *app) hookDistill(event string, in hookInput) {
	moment, block := classify(event, in, "")
	keyMoment := moment != nil || block != nil
	if event != "pre-compact" && event != "session-end" && !keyMoment {
		return
	}
	if err := a.queueFromHook(event, in.SessionID, keyMoment); err != nil {
		a.logEvent("error", map[string]any{"message": "distill queue: " + err.Error()})
	}
}

func (a *app) queueFromHook(event, sid string, keyMoment bool) error {
	if on, err := a.live(); err != nil || !on {
		return err
	}
	db, err := store.OpenWriteWait(store.Path(a.home, "common"), a.lockWait)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	s, err := readDistillSession(tx, sid)
	if err != nil || s.interactive.Int64 != 1 {
		return err
	}
	name, due := distillTrigger(event, s, a.now)
	if !due {
		return nil
	}
	queued, drops, err := queueDistill(tx, s.project, sid, name, a.now)
	if err == nil && queued && name == "key_moment" {
		_, err = tx.Exec("UPDATE sessions SET last_key_moment_distill = ? WHERE sid = ?", a.now.Format(logx.TimeFormat), sid)
	}
	if err = errors.Join(err, tx.Commit()); err != nil {
		return err
	}
	a.logDrops(sid, drops)
	if queued {
		a.spawnDrain(db)
	}
	return nil
}

// distillTrigger names the trigger of a hook event and says if a job is due by
// the 7.2 rules: enough open bytes, and for a key moment the gap since the last one.
func distillTrigger(event string, s distillSession, now time.Time) (string, bool) {
	name, need := "pre_compact", int64(closeBytes)
	if event == "session-end" {
		name = "session_end"
	}
	if event != "pre-compact" && event != "session-end" {
		name, need = "key_moment", keyMomentBytes
		if s.lastMoment.Valid {
			if t, err := time.Parse(time.RFC3339Nano, s.lastMoment.String); err == nil && now.Sub(t) < keyMomentGap {
				return name, false
			}
		}
	}
	return name, s.open() >= need
}

// queueDistill adds a trigger to the queued distill job of (project, sid), or
// inserts a job (7.7), within the queue limit (7.6). It returns each dropped job.
func queueDistill(tx *sql.Tx, project sql.NullInt64, sid, name string, now time.Time) (bool, []map[string]any, error) {
	var id, trigger string
	err := tx.QueryRow(`SELECT id, trigger FROM jobs WHERE type = 'distill' AND status = 'queued'
		AND project_id IS ? AND sid = ? ORDER BY unixepoch(created_at, 'subsec'), id LIMIT 1`, project, sid).Scan(&id, &trigger)
	if err == nil {
		merged, err := mergeTriggers(trigger, `["`+name+`"]`)
		if err != nil {
			return false, nil, err
		}
		_, err = tx.Exec("UPDATE jobs SET trigger = ? WHERE id = ?", merged, id)
		return err == nil, nil, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, nil, err
	}
	var drops []map[string]any
	var queued int
	if err := tx.QueryRow("SELECT COUNT(*) FROM jobs WHERE status = 'queued'").Scan(&queued); err != nil {
		return false, nil, err
	}
	if queued >= queueLimit {
		// The oldest job that only key moments queued; none: the new trigger is dropped.
		err := tx.QueryRow(`SELECT id FROM jobs WHERE type = 'distill' AND status = 'queued'
			AND NOT EXISTS (SELECT 1 FROM json_each(trigger) WHERE value <> 'key_moment')
			ORDER BY unixepoch(created_at, 'subsec'), id LIMIT 1`).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return false, []map[string]any{{}}, nil
		} else if err != nil {
			return false, nil, err
		}
		if _, err := tx.Exec("UPDATE jobs SET status = 'dropped', ended_at = ? WHERE id = ?", now.Format(logx.TimeFormat), id); err != nil {
			return false, nil, err
		}
		drops = append(drops, map[string]any{"job_id": id})
	}
	_, err = tx.Exec(`INSERT INTO jobs (id, type, project_id, sid, trigger, status, created_at)
		VALUES (?, 'distill', ?, ?, ?, 'queued', ?)`,
		store.NewULID(now), project, sid, `["`+name+`"]`, now.Format(logx.TimeFormat))
	return err == nil, drops, err
}

func (a *app) logDrops(sid string, drops []map[string]any) {
	for _, d := range drops {
		d["sid"] = sid
		a.logEvent("job_drop", d)
	}
}

// missedDistill queues a job for each interactive session that has no hook for
// 24 hours and enough open bytes: the recovery of a lost SessionEnd (7.2).
func (a *app) missedDistill() error {
	if on, err := a.live(); err != nil || !on {
		return err
	}
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := store.Rows(db, `SELECT sid FROM sessions WHERE interactive = 1 AND distill_fails < 2
		AND last_hook_at < ? ORDER BY sid`, a.now.Add(-missedAfter).Format(logx.TimeFormat))
	if err != nil {
		return err
	}
	for _, row := range rows {
		sid, _ := row["sid"].(string)
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		var drops []map[string]any
		s, err := readDistillSession(tx, sid)
		if err == nil && s.open() >= closeBytes {
			_, drops, err = queueDistill(tx, s.project, sid, "nightly", a.now)
		}
		if err = errors.Join(err, tx.Commit()); err != nil {
			return err
		}
		a.logDrops(sid, drops)
	}
	a.spawnDrain(db)
	return nil
}

// spawnDrain starts one detached `pa job run --drain`, only if a claimable job
// exists (7.7). PA_NO_SPAWN=1 starts nothing (contract R17).
func (a *app) spawnDrain(db *sql.DB) {
	if os.Getenv("PA_NO_SPAWN") == "1" {
		return
	}
	var found bool
	err := db.QueryRow(claimableExists,
		a.now.Format(logx.TimeFormat), distillMax).Scan(&found)
	if err != nil || !found {
		if err != nil {
			a.logEvent("error", map[string]any{"message": "drain check: " + err.Error()})
		}
		return
	}
	exe, err := os.Executable()
	if err == nil {
		cmd := exec.Command(exe, "job", "run", "--drain")
		cmd.Env = os.Environ()
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // its own session; no std stream is shared
		if err = cmd.Start(); err == nil {
			err = cmd.Process.Release()
		}
	}
	if err != nil {
		a.logEvent("error", map[string]any{"message": "drain spawn: " + err.Error()})
	}
}

// claimable is true of a jobs row q that a drain can claim: ?1 is the time now,
// ?2 the distill slots of the machine. A scan has 1 slot per session and a
// guard_line 1 per project; a running row with an expired lease takes none.
const claimable = `q.status = 'queued' AND q.type IN ('distill', 'scan', 'guard_line')
	AND (q.type = 'guard_line' OR EXISTS (SELECT 1 FROM sessions s WHERE s.sid = q.sid))
	AND (q.not_before IS NULL OR unixepoch(q.not_before, 'subsec') <= unixepoch(?1, 'subsec'))
	AND (q.type <> 'distill' OR (SELECT COUNT(*) FROM jobs WHERE type = 'distill' AND status = 'running' AND unixepoch(lease_until, 'subsec') >= unixepoch(?1, 'subsec')) < ?2)
	AND NOT EXISTS (SELECT 1 FROM jobs r WHERE r.type = q.type AND r.status = 'running' AND unixepoch(r.lease_until, 'subsec') >= unixepoch(?1, 'subsec')
		AND CASE q.type WHEN 'guard_line' THEN r.project_id IS q.project_id ELSE r.sid IS q.sid END)`

// claimableExists is 1 when a drain can claim a job.
const claimableExists = "SELECT EXISTS (SELECT 1 FROM jobs q WHERE " + claimable + ")"
