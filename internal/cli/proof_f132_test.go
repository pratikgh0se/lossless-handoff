package cli

import (
	"database/sql"
	"os"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// F132: at the queue limit, the continue job of distillPieces logs each drop.
func TestProofF132ContinueDropLogged(t *testing.T) {
	for name, c := range map[string]struct {
		oldest string // trigger of the oldest of the 200 queued jobs
		jobID  any    // job_id of the job_drop line
		added  int    // continue jobs after the call
	}{
		"dropped key-moment job":   {`["key_moment"]`, "old", 1},
		"dropped continue trigger": {`["pre_compact"]`, nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			e := s5Setup(t, "")
			e.exec("DELETE FROM jobs")
			e.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 199)
				INSERT INTO jobs (id, type, sid, trigger, status, created_at)
				SELECT printf('01%024d', i), 'distill', 'fill-' || i, '["pre_compact"]', 'queued', ? FROM n`, s5Now)
			e.exec("INSERT INTO jobs (id, type, sid, trigger, status, created_at) VALUES ('old', 'distill', 'fill-old', ?, 'queued', '2026-12-01T00:00:00.000Z')", c.oldest)
			e.exec(`INSERT INTO jobs (id, type, sid, trigger, status, pid, attempts, created_at, lease_until)
				VALUES ('j', 'distill', ?, '["pre_compact"]', 'running', ?, 1, ?, ?)`, s5Sid, os.Getpid(), s5Now, s5Now)
			var drops []map[string]any
			a := e.scanApp(func(ev string, f map[string]any) {
				if ev == "job_drop" {
					drops = append(drops, f)
				}
			})
			db, err := store.OpenWrite(store.Path(e.home, "common"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			j := e.claimed("distill")
			j.more = true // no pieces left in this job: only the continue step runs
			if err := a.distillPieces(db, j, projectID(e)); err != nil {
				t.Fatal(err)
			}
			if got := len(e.rows(`SELECT id FROM jobs WHERE sid = '` + s5Sid + `' AND trigger = '["continue"]'`)); got != c.added {
				t.Errorf("%d continue jobs, want %d", got, c.added)
			}
			if len(drops) != 1 || drops[0]["sid"] != s5Sid || drops[0]["job_id"] != c.jobID {
				t.Errorf("job_drop lines %v, want one with sid %s and job_id %v", drops, s5Sid, c.jobID)
			}
		})
	}
}

func projectID(e s5Env) sql.NullInt64 { return sql.NullInt64{Int64: e.project.(int64), Valid: true} }
