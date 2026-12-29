package cli

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const s6bNightJobs = `SELECT type, project_id, status, attempts, trigger FROM jobs
	WHERE type IN ('index_words', 'index_meaning', 'embed_entries') ORDER BY project_id, type`

func s6bNight(t *testing.T) {
	t.Helper()
	if code, out := f28Pa("nightly", "--no-backup"); code != 0 || out != "" {
		t.Fatalf("nightly: exit %d, %q", code, out)
	}
}

// s6bNightSetup makes a home with one project, one entry and no job.
func s6bNightSetup(t *testing.T, mode string) (common string) {
	t.Helper()
	e := s5Setup(t, "")
	e.write(filepath.Join(e.home, "config.json"), `{"mode":"`+mode+`"}`, 0o600)
	t.Setenv("PA_EMBED_URL", "http://127.0.0.1:1")
	s6bSave(t, e, "Rotate the staging certificate each quarter")
	common = store.Path(e.home, "common")
	s6bExec(t, common, "DELETE FROM jobs")
	return common
}

// SEC9_6: each job of the run is running from its insert, and a second run makes
// new ones.
func TestSEC9_6_NightlyCatchUp(t *testing.T) {
	common := s6bNightSetup(t, "live")
	// A row that is not running is refused, so each job must be inserted as running.
	s6bExec(t, common, `CREATE TRIGGER only_running BEFORE INSERT ON jobs WHEN NEW.status <> 'running'
		AND NEW.type IN ('index_words', 'index_meaning', 'embed_entries')
		BEGIN SELECT RAISE(ABORT, 'not running'); END`)
	s6bNight(t)
	got := f28Rows(t, common, s6bNightJobs)
	if len(got) != 4 { // 2 of the project, embed_entries of the project and of the common file
		t.Fatalf("jobs: %v", got)
	}
	for _, j := range got {
		if j["attempts"] != int64(1) || j["trigger"] != `["nightly"]` || j["status"] == "running" || j["status"] == "queued" {
			t.Fatalf("job: %v", j)
		}
	}
	s6bNight(t)
	if got := f28Rows(t, common, s6bNightJobs); len(got) != 8 {
		t.Fatalf("jobs after 2 runs: %v", got)
	}
}

// SEC7_7: a waiting index job runs, one of another type does not, and a key with
// a job that is not claimable yet gets no new one.
func TestSEC7_7_NightlyClaimOrder(t *testing.T) {
	common := s6bNightSetup(t, "live")
	s6bExec(t, common, `INSERT INTO jobs (id, type, project_id, trigger, status, created_at, not_before)
		SELECT 'waiting', 'index_words', id, '["save"]', 'queued', '2000-01-01T00:00:00.000Z', NULL FROM projects WHERE id <> 1
		UNION ALL SELECT 'later', 'embed_entries', 1, '["save"]', 'queued', '2000-01-01T00:00:00.000Z', '2999-01-01T00:00:00.000Z'
		UNION ALL SELECT 'guard', 'guard_line', 1, '["save"]', 'queued', '2000-01-01T00:00:00.000Z', NULL`)
	s6bNight(t)
	for id, want := range map[string]string{"waiting": "done", "later": "queued", "guard": "queued"} {
		if got := f28Rows(t, common, "SELECT status FROM jobs WHERE id = '"+id+"'"); got[0]["status"] != want {
			t.Fatalf("%s: %v", id, got)
		}
	}
	if got := f28Rows(t, common, "SELECT id FROM jobs WHERE type = 'embed_entries' AND project_id = 1"); len(got) != 1 {
		t.Fatalf("common jobs: %v", got)
	}
}

// SEC15_2: the catch-up runs in mode capture and in mode live.
func TestSEC15_2_NightlyEachMode(t *testing.T) {
	for _, mode := range []string{"capture", "live"} {
		t.Run(mode, func(t *testing.T) {
			common := s6bNightSetup(t, mode)
			s6bNight(t)
			if got := f28Rows(t, common, s6bNightJobs); len(got) != 4 {
				t.Fatalf("jobs: %v", got)
			}
		})
	}
}

// SEC9_6: a job that another process queues goes before the next new job, also
// when the keys before it have a job that cannot run yet.
func TestSEC9_6_NightlyQueuedFirst(t *testing.T) {
	common := s6bNightSetup(t, "live")
	db, err := store.OpenWrite(common)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	keys, err := indexKeys(db)
	if err != nil || len(keys) != 4 {
		t.Fatalf("keys %v, %v", keys, err)
	}
	s6bExec(t, common, `INSERT INTO jobs (id, type, project_id, trigger, status, created_at, not_before)
		VALUES ('later', 'embed_entries', 1, '["save"]', 'queued', '2000-01-01T00:00:00.000Z', '2999-01-01T00:00:00.000Z')`)
	a, now := &app{}, time.Now()
	next := func(want indexKey, id string, left int) {
		t.Helper()
		var j *job
		if j, keys, err = a.nextNightlyJob(db, keys, now); err != nil || j == nil {
			t.Fatal(j, err)
		}
		if j.typ != want.typ || id != "" && j.id != id || len(keys) != left {
			t.Fatalf("job %s %s, %d keys left", j.id, j.typ, len(keys))
		}
		if _, err := db.Exec("UPDATE jobs SET status = 'done' WHERE id = ?", j.id); err != nil {
			t.Fatal(err)
		}
	}
	words, meaning, entries := keys[1], keys[2], keys[3]
	next(words, "", 2) // the key of the job that waits is left out
	s6bExec(t, common, `INSERT INTO jobs (id, type, project_id, trigger, status, created_at)
		SELECT 'queued', 'index_words', id, '["save"]', 'queued', '2999-01-01T00:00:00.000Z' FROM projects WHERE id <> 1`)
	next(words, "queued", 2)
	next(meaning, "", 1)
	next(entries, "", 0)
	if j, _, err := a.nextNightlyJob(db, keys, now); j != nil || err != nil {
		t.Fatal(j, err)
	}
}
