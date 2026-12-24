package cli

// A model call with no answer (LLD 7.7 "Distill failure"; f41 contract R4 to R9):
// the job waits and tries the same part again, and gives the part up after a week.

import (
	"database/sql"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	giveUpAfter = 7 * 24 * time.Hour // from the first no answer
	giveUpTries = 5                  // no answers in a row, at least
)

// noAnswerSteps are the waits after the first tries; later ones go to midnight.
var noAnswerSteps = []time.Duration{15 * time.Minute, time.Hour, 4 * time.Hour}

// noAnswerForm is jobs.result of a waiting job: no_answer:<count>:<first time>.
var noAnswerForm = regexp.MustCompile(`^no_answer:([1-9][0-9]*):(.+)$`)

// noAnswers reads the count and the first time of a jobs.result; any other value
// is a count of 0.
func noAnswers(result string) (n int, first time.Time) {
	m := noAnswerForm.FindStringSubmatch(result)
	if m == nil {
		return 0, time.Time{}
	}
	first, err := time.Parse(logx.TimeFormat, m[2])
	if err != nil {
		return 0, time.Time{}
	}
	n, err = strconv.Atoi(m[1])
	if err != nil {
		return 0, time.Time{}
	}
	return n, first
}

// clearNoAnswers ends the count of no answers when distill_off of the session moves.
// It covers each open distill job of the session: a waiting one can have another
// project, and its next call reads a new part.
func clearNoAnswers(tx *sql.Tx, sid string) error {
	_, err := tx.Exec("UPDATE jobs SET result = NULL WHERE type = 'distill' AND sid = ? AND status IN ('queued', 'running')", sid)
	return err
}

// waitOrGiveUp puts j back in the queue after no answer, or gives up the piece of
// the call: then distill_off moves over that piece only, and a continue job takes
// the rest of the window.
func (a *app) waitOrGiveUp(tx *sql.Tx, j *job, project sql.NullInt64, c call, at time.Time) (end callEnd, err error) {
	var result sql.NullString
	if err := tx.QueryRow("SELECT result FROM jobs WHERE id = ?", j.id).Scan(&result); err != nil {
		return end, err
	}
	n, first := noAnswers(result.String)
	if n == 0 {
		first = at
	}
	n++
	if n < giveUpTries || at.Sub(first) < giveUpAfter {
		notBefore, err := a.requeueNoAnswer(tx, j, n, first, at)
		return callEnd{waits: true, ev: "distill_retry", fields: map[string]any{"job_id": j.id, "sid": j.sid,
			"n": n, "not_before": notBefore}}, err
	}
	var off int64
	if err := tx.QueryRow("SELECT distill_off FROM sessions WHERE sid = ?", j.sid).Scan(&off); err != nil {
		return end, err
	}
	end = callEnd{moved: true, ev: "distill_skip", fields: map[string]any{"sid": j.sid,
		"window": fmt.Sprintf("%d-%d", off, c.piece.end), "why": "no_answer"}}
	if _, err := tx.Exec("UPDATE sessions SET distill_off = ?, distill_fails = 0 WHERE sid = ?", c.piece.end, j.sid); err != nil {
		return end, err
	}
	if c.rest {
		_, end.drops, err = queueDistill(tx, project, j.sid, "continue", a.now)
	}
	return end, err
}

// requeueNoAnswer puts the row of j back after its n-th no answer, at the time at,
// and takes back the attempt of its claim. A queued job of its session joins it.
// It gives the not_before of the row.
func (a *app) requeueNoAnswer(tx *sql.Tx, j *job, n int, first, at time.Time) (notBefore string, err error) {
	if n <= len(noAnswerSteps) {
		notBefore = at.Add(noAnswerSteps[n-1]).Format(logx.TimeFormat)
	} else if _, _, _, notBefore, err = a.capState(tx, at); err != nil {
		return "", err
	}
	if _, err := tx.Exec("UPDATE jobs SET status = 'queued', attempts = attempts - 1, not_before = ?, result = ? WHERE id = ?",
		notBefore, "no_answer:"+strconv.Itoa(n)+":"+first.Format(logx.TimeFormat), j.id); err != nil {
		return "", err
	}
	if err := mergeQueued(tx, j.id, at.Format(logx.TimeFormat)); err != nil {
		return "", err
	}
	err = tx.QueryRow("SELECT not_before FROM jobs WHERE id = ?", j.id).Scan(&notBefore)
	return notBefore, err
}

// mergeQueued merges each other queued job of the type, project and session of the
// job id into that job: it takes their triggers and the later not_before.
func mergeQueued(tx *sql.Tx, id, now string) error {
	others, err := store.Rows(tx, `SELECT k.id, k.trigger, k.not_before FROM jobs k, jobs j
		WHERE j.id = ? AND k.id <> j.id AND k.type = j.type AND k.project_id IS j.project_id AND k.sid IS j.sid AND k.status = 'queued'
		ORDER BY unixepoch(k.created_at, 'subsec'), k.id`, id)
	if err != nil {
		return err
	}
	for _, other := range others {
		var trigger string
		if err := tx.QueryRow("SELECT trigger FROM jobs WHERE id = ?", id).Scan(&trigger); err != nil {
			return err
		}
		more, _ := other["trigger"].(string)
		merged, err := mergeTriggers(trigger, more)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE jobs SET trigger = ?1, not_before = CASE
			WHEN ?2 IS NOT NULL AND (not_before IS NULL OR unixepoch(not_before, 'subsec') < unixepoch(?2, 'subsec')) THEN ?2
			ELSE not_before END WHERE id = ?3`, merged, other["not_before"], id); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE jobs SET status = 'dropped', result = ?, ended_at = ? WHERE id = ?",
			"merged:"+id, now, other["id"]); err != nil {
			return err
		}
	}
	return nil
}
