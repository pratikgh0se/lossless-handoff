package cli

import (
	"database/sql"
	"errors"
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
