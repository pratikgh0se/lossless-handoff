package cli

// Scan, distill and index triggers and the drain spawn (LLD 1.2, 7.2, 7.6 queue
// limit, 7.7 queue rule and drain, 9.6; contract S5-2A to S5-2H, W2-2A to W2-2K
// and S6A8).

import (
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	scanBytes      = 65536 // unread bytes at which a prompt queues a scan (1.2)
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

// hookJobs queues the scan, distill and index jobs that a main-chat event makes
// due, then starts a drain. It never fails the hook.
func (a *app) hookJobs(event string, in hookInput) {
	moment, block := classify(event, in, "")
	keyMoment := moment != nil || block != nil
	compact := event == "session-start" && in.Source == "compact"
	if event != "prompt" && event != "pre-compact" && event != "session-end" && !compact && !keyMoment {
		return
	}
	if err := a.queueFromHook(event, in, keyMoment); err != nil {
		a.logEvent("error", map[string]any{"message": "job queue: " + err.Error()})
	}
}

// scanTrigger names the scan trigger of a hook event and says if a scan job is
// due: always before a compaction and at the end, at a prompt only when the main
// transcript grew by scanBytes past its cursor. A file that the scan does not read
// has no cursor, so it makes none due at a prompt. It does not read the mode (1.2).
func scanTrigger(db *sql.DB, event, sid, transcript string) (string, bool, error) {
	switch event {
	case "pre-compact":
		return "pre_compact", true, nil
	case "session-end":
		return "session_end", true, nil
	case "prompt":
		var off int64
		err := db.QueryRow("SELECT off FROM scan_cursors WHERE path = ?", transcript).Scan(&off)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", false, err
		}
		size := transcriptSize(transcript)
		if size < off {
			off = 0 // the file was rewritten: all of it is unread
		}
		due := size-off >= scanBytes && owner.OwnFile(transcript, sid)
		return "prompt", due, nil
	}
	return "", false, nil
}

// indexTriggers names the index trigger of the events that always make one (9.6).
// Of session-start only source compact comes this far.
var indexTriggers = map[string]string{"pre-compact": "pre_compact", "session-end": "session_end", "session-start": "compact"}

// queueFromHook queues the scan job, then the distill job, then the index job (7.6).
func (a *app) queueFromHook(event string, in hookInput, keyMoment bool) error {
	distill := false
	var modeErr error // it stops the distill job only
	if event != "prompt" && event != "session-start" {
		distill, modeErr = a.live()
	}
	db, err := store.OpenWriteWait(store.Path(a.home, "common"), a.lockWait)
	if err != nil {
		return errors.Join(modeErr, err)
	}
	defer db.Close()
	// Read before the write lock: most prompts make no job due.
	scanName, scan, err := scanTrigger(db, event, in.SessionID, in.Transcript)
	if err != nil || !scan && !distill && indexTriggers[event] == "" {
		return errors.Join(modeErr, err)
	}
	if !scan {
		scanName = ""
	}
	queued, drops, err := a.queueDue(db, event, in.SessionID, scanName, distill)
	if err != nil {
		return errors.Join(modeErr, err)
	}
	a.logDrops(in.SessionID, drops)
	if queued {
		a.spawnDrain(db)
	}
	return modeErr
}

// queueDue queues in one transaction the scan job (scanName is its trigger, ""
// for none), with distill the distill job that the event makes due, and last the
// index jobs of the primary project: index_words (a key moment has one only when
// its distill job waits), then index_meaning at SessionEnd and SessionStart
// compact. queued is true when a job was inserted or joined.
func (a *app) queueDue(db *sql.DB, event, sid, scanName string, distill bool) (queued bool, drops []map[string]any, err error) {
	tx, err := db.Begin()
	if err != nil {
		return false, nil, err
	}
	defer tx.Rollback()
	s, err := readDistillSession(tx, sid)
	if err != nil {
		return false, nil, err
	}
	if scanName != "" {
		if queued, drops, err = queueJob(tx, jobKey{"scan", s.project, sid}, scanName, a.now); err != nil {
			return false, nil, err
		}
	}
	indexName := indexTriggers[event]
	if distill && s.interactive.Int64 == 1 {
		added, more, err := a.queueDueDistill(tx, event, sid, s)
		if err != nil {
			return false, nil, err
		}
		queued, drops = queued || added, append(drops, more...)
		if added && indexName == "" {
			indexName = "key_moment"
		}
	}
	if indexName != "" && s.project.Valid {
		added, more, err := a.queueDueIndex(tx, event, indexName, s.project.Int64)
		if err != nil {
			return false, nil, err
		}
		queued, drops = queued || added, append(drops, more...)
	}
	return queued, drops, tx.Commit()
}

func (a *app) queueDueIndex(tx *sql.Tx, event, name string, project int64) (queued bool, drops []map[string]any, err error) {
	types := []string{"index_words"} // first: the meaning job reads its rows
	if event == "session-end" || event == "session-start" {
		types = append(types, "index_meaning")
	}
	for _, typ := range types {
		added, more, err := queueIndexJob(tx, typ, project, name, a.now)
		if err != nil {
			return false, nil, err
		}
		queued, drops = queued || added, append(drops, more...)
	}
	return queued, drops, nil
}

func (a *app) queueDueDistill(tx *sql.Tx, event, sid string, s distillSession) (bool, []map[string]any, error) {
	name, due := distillTrigger(event, s, a.now)
	if !due {
		return false, nil, nil
	}
	added, drops, err := queueDistill(tx, s.project, sid, name, a.now)
	if err == nil && added && name == "key_moment" {
		_, err = tx.Exec("UPDATE sessions SET last_key_moment_distill = ? WHERE sid = ?", a.now.Format(logx.TimeFormat), sid)
	}
	return added, drops, err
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

// queueDistill is queueJob for a distill job.
func queueDistill(tx *sql.Tx, project sql.NullInt64, sid, name string, now time.Time) (bool, []map[string]any, error) {
	return queueJob(tx, jobKey{"distill", project, sid}, name, now)
}

// jobKey is what one queued job stands for (7.7).
type jobKey struct {
	typ     string
	project sql.NullInt64
	sid     string
}

// queueJob adds a trigger to the queued job of k, or inserts a job (7.7), within the queue limit (7.6). It returns each dropped job.
func queueJob(tx *sql.Tx, k jobKey, name string, now time.Time) (bool, []map[string]any, error) {
	var id, trigger string
	err := tx.QueryRow(`SELECT id, trigger FROM jobs WHERE type = ? AND status = 'queued'
		AND project_id IS ? AND sid = ? ORDER BY unixepoch(created_at, 'subsec'), id LIMIT 1`, k.typ, k.project, k.sid).Scan(&id, &trigger)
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
	drop, room, err := store.MakeRoom(tx, now)
	if drop != nil {
		drops = append(drops, drop)
	}
	if err != nil || !room {
		return false, drops, err
	}
	_, err = tx.Exec(`INSERT INTO jobs (id, type, project_id, sid, trigger, status, created_at)
		VALUES (?, ?, ?, ?, ?, 'queued', ?)`,
		store.NewULID(now), k.typ, k.project, k.sid, `["`+name+`"]`, now.Format(logx.TimeFormat))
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
// ?2 the distill slots of the machine. A scan has 1 slot per session, a
// guard_line and each index job 1 per project; a running row with an expired
// lease takes none. An index job needs a registered project and no session; only
// embed_entries also takes project 1, the common file.
const claimable = `q.status = 'queued' AND q.type IN ('distill', 'scan', 'guard_line', 'index_words', 'index_meaning', 'embed_entries')
	AND (q.type = 'guard_line' OR q.type IN ('index_words', 'index_meaning') AND q.project_id IN (SELECT id FROM projects WHERE id <> 1)
		OR q.type = 'embed_entries' AND q.project_id IN (SELECT id FROM projects)
		OR q.type IN ('distill', 'scan') AND EXISTS (SELECT 1 FROM sessions s WHERE s.sid = q.sid))
	AND (q.not_before IS NULL OR unixepoch(q.not_before, 'subsec') <= unixepoch(?1, 'subsec'))
	AND (q.type <> 'distill' OR (SELECT COUNT(*) FROM jobs WHERE type = 'distill' AND status = 'running' AND unixepoch(lease_until, 'subsec') >= unixepoch(?1, 'subsec')) < ?2)
	AND NOT EXISTS (SELECT 1 FROM jobs r WHERE r.type = q.type AND r.status = 'running' AND unixepoch(r.lease_until, 'subsec') >= unixepoch(?1, 'subsec')
		AND CASE WHEN q.type IN ('guard_line', 'index_words', 'index_meaning', 'embed_entries') THEN r.project_id IS q.project_id ELSE r.sid IS q.sid END)`

// claimableExists is 1 when a drain can claim a job.
const claimableExists = "SELECT EXISTS (SELECT 1 FROM jobs q WHERE " + claimable + ")"
