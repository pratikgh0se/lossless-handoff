package cli

import (
	"database/sql"
	"errors"
	"os"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const indexQueueLimit = 200 // queued jobs of any type (7.6)

// queueContinue queues the job for the rest of the work of j. A job that lost
// its row queues none.
func (a *app) queueContinue(db *sql.DB, j *job, now time.Time) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := j.fence(tx); err != nil {
		return err
	}
	var project int64
	if err := tx.QueryRow("SELECT project_id FROM jobs WHERE id = ?", j.id).Scan(&project); err != nil {
		return err
	}
	_, drops, err := queueIndex(tx, project, "continue", now)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.logDrops("", drops)
	return nil
}

// queueIndex queues the index_words job of the project.
func queueIndex(tx *sql.Tx, project int64, name string, now time.Time) (bool, []map[string]any, error) {
	return queueIndexJob(tx, "index_words", project, name, now)
}

// queueIndexJob is the one place that queues an index job (contract R15). The
// trigger name joins the queued job of the type and project, also in a full
// queue; else a job is inserted. In a full queue the new job is dropped and
// pushes out no other one: drops then has one entry, as of queueJob, and the
// caller logs it (logDrops) after its commit. queued is true when a job waits
// for the trigger.
func queueIndexJob(tx *sql.Tx, typ string, project int64, name string, now time.Time) (queued bool, drops []map[string]any, err error) {
	var id, trigger string
	err = tx.QueryRow(`SELECT id, trigger FROM jobs WHERE type = ? AND status = 'queued'
		AND project_id IS ? AND sid IS NULL ORDER BY unixepoch(created_at, 'subsec'), id LIMIT 1`, typ, project).Scan(&id, &trigger)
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
	var waiting int
	if err := tx.QueryRow("SELECT COUNT(*) FROM jobs WHERE status = 'queued'").Scan(&waiting); err != nil {
		return false, nil, err
	}
	if waiting >= indexQueueLimit {
		return false, []map[string]any{{}}, nil
	}
	_, err = tx.Exec(`INSERT INTO jobs (id, type, project_id, sid, trigger, status, created_at)
		VALUES (?, ?, ?, NULL, ?, 'queued', ?)`,
		store.NewULID(now), typ, project, `["`+name+`"]`, now.Format(logx.TimeFormat))
	return err == nil, nil, err
}

const nightlyIndexLimit = time.Hour // of the whole loop; tested before each job

// indexCatchUp is the index part of pa nightly (9.6 row 4, G.1; contract S6B10).
// The run does the index jobs in its own process. It logs a job line for each job
// that it ends, and no job_drain line.
func (a *app) indexCatchUp() error {
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	keys, err := indexKeys(db)
	if err != nil {
		return err
	}
	start := time.Now()
	clock := a.runClock(start)
	limit, every := a.seam("PA_NIGHTLY_INDEX_LIMIT_S", nightlyIndexLimit), a.seam("PA_JOB_RENEW_S", renewEvery)
	for time.Since(start) < limit {
		j, rest, err := a.nextNightlyJob(db, keys, clock())
		if err != nil || j == nil {
			return err
		}
		keys = rest
		j.clock = clock
		// A job that found its file locked is queued again for later.
		if err := a.runJob(db, j, a.work, lease{clock: clock, every: every}); err != nil && !errors.Is(err, errLocked) {
			return err
		}
	}
	return nil
}

// nextNightlyJob claims the next waiting index job. With none it makes the job of
// the first key that has no job, and rest is the keys after it. It gives nil when
// no work is left. All is one transaction, so a job that is queued at any time
// goes before each job that is made after it.
func (a *app) nextNightlyJob(db *sql.DB, keys []indexKey, at time.Time) (j *job, rest []indexKey, err error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	if err := returnExpired(tx, at.Format(logx.TimeFormat)); err != nil {
		return nil, nil, err
	}
	if j, err = a.claimIn(tx, at, 0, true); err != nil {
		return nil, nil, err
	}
	for j == nil && len(keys) > 0 {
		if j, err = newNightlyJob(tx, keys[0], at); err != nil {
			return nil, nil, err
		}
		keys = keys[1:]
	}
	return j, keys, tx.Commit()
}

// indexKey names the index work of one type for one project.
type indexKey struct {
	typ     string
	project int64
}

// indexKeys gives the keys of all projects in the order of the nightly run.
func indexKeys(db *sql.DB) (keys []indexKey, err error) {
	rows, err := db.Query("SELECT id FROM projects ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if id != 1 { // the common file has entries and no chats
			keys = append(keys, indexKey{"index_words", id}, indexKey{"index_meaning", id})
		}
		keys = append(keys, indexKey{"embed_entries", id})
	}
	return keys, rows.Err()
}

// newNightlyJob makes the job of the key as a claimed one, so no drain ever sees
// it queued. It gives nil when a job of the key is queued or running with a live
// lease.
func newNightlyJob(tx *sql.Tx, k indexKey, at time.Time) (*job, error) {
	j := &job{id: store.NewULID(at), typ: k.typ, trigger: `["nightly"]`, pid: os.Getpid(), attempts: 1}
	made, err := tx.Exec(`INSERT INTO jobs (id, type, project_id, sid, trigger, status, created_at, started_at, pid, attempts, lease_until)
		SELECT ?1, ?2, ?3, NULL, ?4, 'running', ?5, ?5, ?6, ?7, ?8
		WHERE NOT EXISTS (SELECT 1 FROM jobs WHERE type = ?2 AND project_id = ?3
			AND (status = 'queued' OR status = 'running' AND unixepoch(lease_until, 'subsec') >= unixepoch(?5, 'subsec')))`,
		j.id, k.typ, k.project, j.trigger, at.Format(logx.TimeFormat), j.pid, j.attempts, at.Add(leaseFor).Format(logx.TimeFormat))
	if err != nil {
		return nil, err
	}
	if n, err := made.RowsAffected(); err != nil || n == 0 {
		return nil, err
	}
	return j, nil
}
