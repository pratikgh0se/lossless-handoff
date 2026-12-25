package cli

import (
	"database/sql"
	"errors"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const indexQueueLimit = 200 // queued jobs of any type (7.6)

// queueIndex is the one place that queues an index job (contract R15). The
// trigger name joins the queued index_words job of the project, also in a full
// queue; else a job is inserted. In a full queue the new job is dropped and
// pushes out no other one: drops then has one entry, as of queueJob, and the
// caller logs it (logDrops) after its commit. queued is true when a job waits
// for the trigger.
func queueIndex(tx *sql.Tx, project int64, name string, now time.Time) (queued bool, drops []map[string]any, err error) {
	var id, trigger string
	err = tx.QueryRow(`SELECT id, trigger FROM jobs WHERE type = 'index_words' AND status = 'queued'
		AND project_id IS ? AND sid IS NULL ORDER BY unixepoch(created_at, 'subsec'), id LIMIT 1`, project).Scan(&id, &trigger)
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
		VALUES (?, 'index_words', ?, NULL, ?, 'queued', ?)`,
		store.NewULID(now), project, `["`+name+`"]`, now.Format(logx.TimeFormat))
	return err == nil, nil, err
}
