package cli

// The job runner (LLD 7.7; contract S5-1A to S5-1L and W2-1A to W2-1I). It
// claims distill, scan, guard_line, index_words, index_meaning and embed_entries
// jobs: the other job types keep their queued rows.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	leaseFor    = 90 * time.Second
	renewEvery  = 30 * time.Second
	drainLimit  = 600 * time.Second
	jobAttempts = 3 // then an expired lease fails the job
	distillMax  = 2 // running distill jobs on the machine
)

var errLeaseLost = errors.New("lease_lost")

// errCaptured says that the mode became capture while a distill job ran. The
// job writes nothing more, as one that lost its row.
var errCaptured = fmt.Errorf("mode capture: %w", errLeaseLost)

// job is a claimed row.
type job struct {
	id, typ, sid, trigger string
	pid                   int
	attempts              int64
	// The window fixed at the claim (byte offsets in the transcript).
	windowFrom, windowTo int64
	// Of the work: what the calls send. more is true when the window has more
	// pieces than one job runs (a continue job takes the rest).
	pieces  []piece
	more    bool
	context []string
	// Of the work, for the job line.
	linesValid, linesInvalid int
	clock                    func() time.Time // the drain clock
	capped                   bool             // the claim found the day at the cap
	noAnswer                 bool             // the last call gave no answer
	unlock                   func()           // frees the index lock after the row has ended
	captured                 func() bool      // of a running job: the mode is capture
}

// fence reports errLeaseLost when the row of j is no longer its own, and
// errCaptured when j is a distill job and the mode is capture. The work calls it
// before each model call and inside each store write.
func (j *job) fence(q interface{ QueryRow(string, ...any) *sql.Row }) error {
	var one int
	err := q.QueryRow("SELECT 1 FROM jobs WHERE id = ? AND status = 'running' AND pid = ? AND attempts = ?",
		j.id, j.pid, j.attempts).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return errLeaseLost
	}
	if err == nil && j.typ == "distill" && j.captured != nil && j.captured() {
		return errCaptured
	}
	return err
}

// captured is true in mode capture (LLD 7.2). A config that cannot be read is not
// capture: no distill job makes a call with one, because its cap cannot be read.
func (a *app) captured() bool {
	mode, err := config.Mode(a.home)
	return err == nil && mode == "capture"
}

func (a *app) job(args []string) error {
	flags := flag.NewFlagSet("job", flag.ContinueOnError)
	drain := flags.Bool("drain", false, "")
	rest, err := parse(flags, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 || rest[0] != "run" || !*drain {
		return usageError("usage: pa job run --drain")
	}
	// A drain is of no chat: each job names its own (LLD 7.2). The chat of the
	// process that started it must not reach a log line or a model call.
	if err := os.Unsetenv("CLAUDE_CODE_SESSION_ID"); err != nil {
		return err
	}
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	return a.drain(db, a.work)
}

// work does what the type of j asks for.
func (a *app) work(db *sql.DB, j *job) error {
	switch j.typ {
	case "distill":
		return a.distill(db, j)
	case "scan":
		var chain string
		if err := db.QueryRow("SELECT chain FROM sessions WHERE sid = ?", j.sid).Scan(&chain); err != nil {
			return err
		}
		s := a.jobScanner(j)
		s.Whole = true
		return s.Scan(chain)
	case "guard_line":
		return a.guardLine(db, j)
	case "index_words":
		return a.indexWords(db, j)
	case "index_meaning":
		return a.indexMeaning(db, j)
	case "embed_entries":
		return a.embedEntries(db, j)
	}
	return nil
}

// seam is a duration that a test can change, under a scratch root only.
func (a *app) seam(name string, def time.Duration) time.Duration {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n >= 1 && paths.Scratch(a.home) {
		return time.Duration(n) * time.Second
	}
	return def
}

// drain claims and runs jobs one by one until none is claimable or the limit passes.
func (a *app) drain(db *sql.DB, work func(*sql.DB, *job) error) error {
	start := time.Now()
	clock := a.runClock(start)
	limit, every := a.seam("PA_DRAIN_LIMIT_S", drainLimit), a.seam("PA_JOB_RENEW_S", renewEvery)
	claimed, why := 0, "empty"
	// With no model program (the PATH of launchd has none) the distill jobs stay
	// queued: a claim would count a call that nothing made, and two of them skip
	// the window. slots is 0 when no distill job may be claimed.
	slots := distillMax
	if _, err := exec.LookPath(modelProgram()); err != nil {
		slots, why = 0, "no_program"
	}
	for {
		if time.Since(start) >= limit {
			why = "limit"
			break
		}
		j, err := a.claim(db, clock(), slots)
		if err != nil {
			return err
		}
		if j == nil {
			break
		}
		claimed++
		if j.capped {
			err = errCapped
		} else {
			j.clock = clock
			err = a.runJob(db, j, work, lease{clock: clock, every: every})
		}
		if errors.Is(err, errCapped) {
			a.logEvent("distill_capped", map[string]any{"job_id": j.id})
			slots, why = 0, "capped" // the other types go on
			continue
		}
		if j.noAnswer { // also a given-up piece: no other distill job in this drain
			slots, why = 0, "no_answer"
		}
		if errors.Is(err, errNoAnswer) || errors.Is(err, errLocked) {
			continue
		}
		if err != nil {
			return err
		}
	}
	a.logEvent("job_drain", map[string]any{"pid": os.Getpid(), "claimed": claimed, "why": why})
	return nil
}

// runClock gives the time now to a run of jobs that began at start; a PA_NOW that
// is in use moves on with the real time.
func (a *app) runClock(start time.Time) func() time.Time {
	return func() time.Time {
		if t, _ := paths.Now(a.home); !t.Equal(a.now) {
			return t
		}
		return a.now.Add(time.Since(start))
	}
}

// claim returns the expired jobs, in mode capture drops the waiting distill jobs,
// and claims the next job, in one transaction (BEGIN IMMEDIATE). It gives nil
// when no job is claimable. slots is the number of distill jobs that may run.
func (a *app) claim(db *sql.DB, at time.Time, slots int) (*job, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := returnExpired(tx, at.Format(logx.TimeFormat)); err != nil {
		return nil, err
	}
	var dropped []map[string]any // the fields of the job_drop lines
	if a.captured() {
		if dropped, err = store.Rows(tx, `UPDATE jobs SET status = 'dropped', ended_at = MAX(?, created_at)
			WHERE type = 'distill' AND status = 'queued' RETURNING id AS job_id, sid`, at.Format(logx.TimeFormat)); err != nil {
			return nil, err
		}
	}
	j, err := a.claimIn(tx, at, slots, false)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for _, fields := range dropped {
		a.logEvent("job_drop", fields)
	}
	return j, nil
}

// claimIn claims the next job in tx, with indexOnly among the index jobs.
func (a *app) claimIn(tx *sql.Tx, at time.Time, slots int, indexOnly bool) (*job, error) {
	j := &job{pid: os.Getpid()}
	// A distill job with a no-answer count goes last, so a part that never gets an
	// answer does not take the call of another chat.
	err := tx.QueryRow(`UPDATE jobs SET status = 'running', pid = ?3, attempts = attempts + 1, started_at = ?1, lease_until = ?4
		WHERE id = (SELECT id FROM jobs q WHERE `+claimable+`
			AND (?5 = 0 OR q.type IN ('index_words', 'index_meaning', 'embed_entries'))
			ORDER BY IFNULL(q.type = 'distill' AND q.result GLOB 'no_answer:*', 0), not_before IS NULL, unixepoch(not_before, 'subsec'), unixepoch(created_at, 'subsec'), id LIMIT 1)
		RETURNING id, type, COALESCE(sid, ''), trigger, attempts`,
		at.Format(logx.TimeFormat), slots, j.pid, at.Add(leaseFor).Format(logx.TimeFormat), indexOnly).Scan(&j.id, &j.typ, &j.sid, &j.trigger, &j.attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if j.typ != "distill" {
		return j, nil // no cap and no window
	}
	// The cap check comes first (LLD 7.6): at the cap the claim is undone.
	_, calls, limit, midnight, err := a.capState(tx, at)
	if err != nil {
		return nil, err
	}
	if j.capped = calls >= limit; j.capped {
		if err := requeueCapped(tx, j, midnight, true); err != nil {
			return nil, err
		}
		return j, nil
	}
	return j, fixWindow(tx, j)
}

// fixWindow sets the window of a claimed distill job (LLD 7.7, contract R6 and
// S5-3A): window_from = the distill_off of its session, window_to = the size of
// its transcript, both at the claim. A session with no row or no readable
// transcript gets an empty window at distill_off.
func fixWindow(tx *sql.Tx, j *job) error {
	var from int64
	var transcript sql.NullString
	err := tx.QueryRow("SELECT distill_off, transcript FROM sessions WHERE sid = ?", j.sid).Scan(&from, &transcript)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	to := from
	if transcript.Valid && transcript.String != "" {
		if info, err := os.Stat(transcript.String); err == nil && info.Mode().IsRegular() {
			to = info.Size()
		}
	}
	j.windowFrom, j.windowTo = from, to
	_, err = tx.Exec("UPDATE jobs SET window_from = ?, window_to = ? WHERE id = ?", from, to, j.id)
	return err
}

// returnExpired puts each running job with an expired lease back in the queue,
// merges it into a queued job of its type, project and session, or fails it. A
// job with a no-answer count stays and takes in the queued one. A job with no
// lease (chain_repair) stays.
func returnExpired(tx *sql.Tx, now string) error {
	expired, err := store.Rows(tx, `SELECT id, type, project_id, sid, trigger, attempts, result FROM jobs
		WHERE status = 'running' AND unixepoch(lease_until, 'subsec') < unixepoch(?, 'subsec') ORDER BY unixepoch(created_at, 'subsec'), id`, now)
	if err != nil {
		return err
	}
	for _, row := range expired {
		if attempts, _ := row["attempts"].(int64); attempts >= jobAttempts {
			if _, err := tx.Exec("UPDATE jobs SET status = 'failed', ended_at = ? WHERE id = ?", now, row["id"]); err != nil {
				return err
			}
			continue
		}
		result, _ := row["result"].(string)
		if n, _ := noAnswers(result); n > 0 {
			id, _ := row["id"].(string)
			if _, err := tx.Exec("UPDATE jobs SET status = 'queued' WHERE id = ?", id); err != nil {
				return err
			}
			if err := mergeQueued(tx, id, now); err != nil {
				return err
			}
			continue
		}
		var id, trigger string
		err := tx.QueryRow(`SELECT id, trigger FROM jobs WHERE type = ? AND status = 'queued'
			AND project_id IS ? AND sid IS ? ORDER BY unixepoch(created_at, 'subsec'), id LIMIT 1`, row["type"], row["project_id"], row["sid"]).Scan(&id, &trigger)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.Exec("UPDATE jobs SET status = 'queued' WHERE id = ?", row["id"]); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		returning, _ := row["trigger"].(string)
		merged, err := mergeTriggers(trigger, returning)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE jobs SET trigger = ? WHERE id = ?", merged, id); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE jobs SET status = 'dropped', result = ?, ended_at = ? WHERE id = ?",
			"merged:"+id, now, row["id"]); err != nil {
			return err
		}
	}
	return nil
}

// mergeTriggers appends each name of more that list does not have (both JSON arrays).
func mergeTriggers(list, more string) (string, error) {
	var names, added []string
	if err := errors.Join(json.Unmarshal([]byte(list), &names), json.Unmarshal([]byte(more), &added)); err != nil {
		return "", err
	}
	for _, n := range added {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	out, err := json.Marshal(names)
	return string(out), err
}

// lease holds the drain clock and the renewal interval of a running job.
type lease struct {
	clock func() time.Time
	every time.Duration
}

// runJob does the work of j while it renews the lease, and ends the row. A job
// that lost its row writes nothing.
func (a *app) runJob(db *sql.DB, j *job, work func(*sql.DB, *job) error, l lease) error {
	j.captured = a.captured
	clock := l.clock
	began := time.Now()
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		tick := time.NewTicker(l.every)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				if _, err := db.Exec("UPDATE jobs SET lease_until = ? WHERE id = ? AND status = 'running' AND pid = ? AND attempts = ?",
					clock().Add(leaseFor).Format(logx.TimeFormat), j.id, j.pid, j.attempts); err != nil {
					a.logEvent("error", map[string]any{"message": "lease of job " + j.id + ": " + err.Error()})
				}
			}
		}
	}()
	defer func() {
		if j.unlock != nil {
			j.unlock()
		}
	}()
	err := work(db, j)
	close(stop)
	<-stopped
	if errors.Is(err, errCapped) || errors.Is(err, errNoAnswer) || errors.Is(err, errLocked) {
		return err // the row is queued again: it has not ended
	}

	status := "done"
	if errors.Is(err, errCallFailed) {
		status, err = "failed", nil
	} else if err != nil && !errors.Is(err, errLeaseLost) {
		a.logEvent("error", map[string]any{"message": "job " + j.id + ": " + err.Error()})
		status, err = "failed", nil
	}
	if err == nil {
		err = a.endJob(db, j, status, clock(), time.Since(began))
	}
	if errors.Is(err, errCaptured) {
		return a.dropRunning(db, j, clock())
	}
	if errors.Is(err, errLeaseLost) {
		a.logEvent("lease_lost", map[string]any{"job_id": j.id})
		return nil
	}
	return err
}

// dropRunning drops the row of a running distill job that found mode capture.
func (a *app) dropRunning(db *sql.DB, j *job, at time.Time) error {
	res, err := db.Exec(`UPDATE jobs SET status = 'dropped', ended_at = MAX(?, created_at)
		WHERE id = ? AND status = 'running' AND pid = ? AND attempts = ?`, at.Format(logx.TimeFormat), j.id, j.pid, j.attempts)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	a.logEvent("job_drop", map[string]any{"job_id": j.id, "sid": j.sid})
	return nil
}

// endJob ends the row of j and logs its job line.
func (a *app) endJob(db *sql.DB, j *job, status string, at time.Time, took time.Duration) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := j.fence(tx); err != nil {
		return err
	}
	var calls, tokensIn, tokensOut, cost any
	// A job that is done has no count of no answers, also when it made no call.
	if err := tx.QueryRow(`UPDATE jobs SET status = ?1, ended_at = ?2, result = CASE ?1 WHEN 'done' THEN NULL ELSE result END
		WHERE id = ?3 RETURNING calls, tokens_in, tokens_out, cost_usd`,
		status, at.Format(logx.TimeFormat), j.id).Scan(&calls, &tokensIn, &tokensOut, &cost); err != nil {
		return err
	}
	// The common fields of the line (Appendix D) name the job's session, chain and project.
	var chain, prefix sql.NullString
	if err := tx.QueryRow(`SELECT s.chain, p.prefix FROM jobs j LEFT JOIN sessions s ON s.sid = j.sid
		LEFT JOIN projects p ON p.id = j.project_id WHERE j.id = ?`, j.id).Scan(&chain, &prefix); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.logEvent("job", map[string]any{"sid": j.sid, "chain": chain.String, "project": prefix.String,
		"job_id": j.id, "type": j.typ, "trigger": json.RawMessage(j.trigger),
		"status": status, "attempts": j.attempts, "ms": took.Milliseconds(), "calls": calls, "tokens_in": tokensIn,
		"tokens_out": tokensOut, "cost_usd": cost, "lines_valid": j.linesValid, "lines_invalid": j.linesInvalid})
	return nil
}
