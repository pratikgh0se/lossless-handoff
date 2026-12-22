package cli

// The daily cap of model calls (LLD 7.6; contract S5-6A to S5-6G, R16).

import (
	"database/sql"
	"errors"
	"os"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/logx"
)

// errCapped says that the job went back to the queue for the cap; its row is
// already written.
var errCapped = errors.New("distill_capped")

// capState reads the cap day of at: its date in PA_TZ (default: the system
// zone), the calls counted in it, the cap, and the next local midnight.
func (a *app) capState(tx *sql.Tx, at time.Time) (day string, calls, limit int, midnight string, err error) {
	loc := time.Local
	if tz := os.Getenv("PA_TZ"); tz != "" {
		if loc, err = time.LoadLocation(tz); err != nil {
			return
		}
	}
	y, m, d := at.In(loc).Date()
	day = at.In(loc).Format(time.DateOnly)
	midnight = time.Date(y, m, d+1, 0, 0, 0, 0, loc).UTC().Format(logx.TimeFormat)
	if limit, err = config.DistillDailyCap(a.home); err != nil {
		return
	}
	err = tx.QueryRow("SELECT calls FROM cap_days WHERE day = ?", day).Scan(&calls)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

// requeueCapped puts the row of j back until notBefore. undo takes back the
// attempt of a claim that made no call.
func requeueCapped(tx *sql.Tx, j *job, notBefore string, undo bool) error {
	_, err := tx.Exec("UPDATE jobs SET status = 'queued', not_before = ?, attempts = attempts - ? WHERE id = ?",
		notBefore, undo, j.id)
	return err
}

// takeCall counts the next call of j in its cap day, inside the fence, and says
// if this call reaches the cap. When the day is full, or stop says that the
// call before reached the cap, the job goes back instead: errCapped.
func (a *app) takeCall(db *sql.DB, j *job, first, stop bool) (day string, full bool, err error) {
	tx, err := db.Begin()
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	if err := j.fence(tx); err != nil {
		return "", false, err
	}
	day, calls, limit, midnight, err := a.capState(tx, j.clock())
	if err != nil {
		return "", false, err
	}
	if stop || calls >= limit {
		if err := errors.Join(requeueCapped(tx, j, midnight, first), tx.Commit()); err != nil {
			return "", false, err
		}
		return "", false, errCapped
	}
	if _, err := tx.Exec(`INSERT INTO cap_days (day, calls, tokens) VALUES (?, 1, 0)
		ON CONFLICT (day) DO UPDATE SET calls = calls + 1`, day); err != nil {
		return "", false, err
	}
	return day, calls+1 >= limit, tx.Commit()
}
