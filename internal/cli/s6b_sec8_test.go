package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

func s6bExec(t *testing.T, path, query string) {
	t.Helper()
	db, err := store.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
}

// s6bDrain runs `pa job run --drain`.
func s6bDrain(t *testing.T) {
	t.Helper()
	if code, out := f28Pa("job", "run", "--drain"); code != 0 {
		t.Fatalf("drain: exit %d, %q", code, out)
	}
}

const s6bJob = `SELECT status, attempts, result, not_before IS NOT NULL AS later FROM jobs WHERE type = 'embed_entries'`

// SEC4_4: a save whose call failed queues one job of the project.
func TestSEC4_4_SaveQueuesRepair(t *testing.T) {
	e := s5Setup(t, "")
	t.Setenv("PA_EMBED_URL", "http://127.0.0.1:1")
	s6bSave(t, e, "Rotate the staging certificate each quarter")
	s6bSave(t, e, "Measure the dashboard latency after the migration")
	got := f28Rows(t, store.Path(e.home, "common"), "SELECT trigger, status, attempts, sid IS NULL AS nosid FROM jobs WHERE type = 'embed_entries'")
	if len(got) != 1 || got[0]["trigger"] != `["save"]` || got[0]["status"] != "queued" ||
		got[0]["attempts"] != int64(0) || got[0]["nosid"] != int64(1) {
		t.Fatalf("jobs: %v", got)
	}
}

// SEC9_6: the job gives the vectors; a busy store file puts it back.
func TestSEC9_6_EmbedEntries(t *testing.T) {
	e := s5Setup(t, "")
	t.Setenv("PA_EMBED_URL", "http://127.0.0.1:1")
	s6bSave(t, e, "Rotate the staging certificate each quarter")

	lock, err := store.OpenWrite(e.db)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	tx, err := lock.Begin()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	s6bDrain(t)
	if took := time.Since(start); took > 3*time.Second { // the wait is 1 s
		t.Errorf("busy: %v", took)
	}
	if got := f28Rows(t, store.Path(e.home, "common"), s6bJob)[0]; got["status"] != "queued" || got["attempts"] != int64(0) || got["later"] != int64(1) {
		t.Fatalf("busy: %v", got)
	}
	tx.Rollback()

	// The service is still off: the job fails with the reason.
	s6bExec(t, store.Path(e.home, "common"), "UPDATE jobs SET not_before = NULL WHERE type = 'embed_entries'")
	s6bDrain(t)
	if got := f28Rows(t, store.Path(e.home, "common"), s6bJob)[0]; got["status"] != "failed" || got["result"] != "embed_unreachable" {
		t.Fatalf("off: %v", got)
	}

	_, stub, bodies := embedStub(t)
	// embedStub sets its own home: set the home of e again.
	t.Setenv("PA_HOME", e.home)
	t.Setenv("PA_EMBED_URL", stub.URL)
	s6bExec(t, store.Path(e.home, "common"), "UPDATE jobs SET status = 'queued', attempts = 0 WHERE type = 'embed_entries'")
	s6bDrain(t)
	if got := f28Rows(t, store.Path(e.home, "common"), s6bJob)[0]; got["status"] != "done" || len(*bodies) != 1 {
		t.Fatalf("on: %v, %d requests", got, len(*bodies))
	}
	if got := f28Rows(t, e.db, "SELECT length(vec) AS n FROM entry_vecs"); len(got) != 1 || got[0]["n"] != int64(4*vecDims) {
		t.Fatalf("vectors: %v", got)
	}
}

// SEC2_3: each run builds the word index again.
func TestSEC2_3_RebuildEachRun(t *testing.T) {
	e := s5Setup(t, "")
	t.Setenv("PA_EMBED_URL", "http://127.0.0.1:1")
	s6bSave(t, e, "Rotate the staging certificate each quarter")
	s6bExec(t, e.db, "UPDATE entries SET text = 'Renew the production licence each spring'")
	s6bDrain(t)
	s6bIndexed(t, e, "licence")

	s6bDropIndex(t, e)
	s6bExec(t, store.Path(e.home, "common"), "UPDATE jobs SET status = 'queued', attempts = 0 WHERE type = 'embed_entries'")
	s6bDrain(t)
	s6bIndexed(t, e, "licence")
}

// A vector is always of the present text: an entry that changes during the call
// gets none, and a new guard line drops the vector of the old one.
func TestSEC9_6_VectorOfPresentText(t *testing.T) {
	e := s5Setup(t, "")
	t.Setenv("PA_EMBED_URL", "http://127.0.0.1:1")
	s6bSave(t, e, "Rotate the staging certificate each quarter")
	calls := 0
	bodies := meaningStub(t, func(inputs []any) any {
		if calls++; calls == 1 {
			s6bExec(t, e.db, "UPDATE entries SET text = 'Renew the production licence each spring' WHERE num = 1")
		}
		return meaningVecs(len(inputs))
	})
	run := func() int {
		t.Helper()
		s6bExec(t, store.Path(e.home, "common"), "UPDATE jobs SET status = 'queued', attempts = 0 WHERE type = 'embed_entries'")
		s6bDrain(t)
		return len(f28Rows(t, e.db, "SELECT entry_id FROM entry_vecs"))
	}
	if n := run(); n != 0 {
		t.Fatalf("%d vectors of the old text", n)
	}
	if n := run(); n != 1 || !strings.HasPrefix((*bodies)[1]["input"].([]any)[0].(string), "Renew the production") {
		t.Fatalf("%d vectors, requests %v", n, *bodies)
	}

	db, err := store.OpenWrite(e.db)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	entry := guardEntry{status: "active", rev: 1}
	if err := tx.QueryRow("SELECT id, text FROM entries").Scan(&entry.id, &entry.text); err != nil {
		t.Fatal(err)
	}
	if err := (&app{}).putGuardLine(tx, 2, &entry, "Guard dcg blocks here: a new line"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := tx.QueryRow("SELECT COUNT(*) FROM entry_vecs").Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d vectors of the old line, %v", left, err)
	}
}

// SEC9_4: the job masks the whole text of an entry. SEC7_7: a job that lost its
// row during the call stores nothing.
func TestSEC9_6_EntriesMaskAndFence(t *testing.T) {
	e := s5Setup(t, "")
	t.Setenv("PA_EMBED_URL", "http://127.0.0.1:1")
	s6bSave(t, e, "Rotate the staging certificate each quarter") // queues the job
	s6bExec(t, e.db, "UPDATE entries SET status = 'archived' WHERE num = 1")
	s6bEntry(t, e, 9, "normal", "Paint the dock", "gh"+"p_"+strings.Repeat("A1b2C3d4E5", 3))
	common := store.Path(e.home, "common")
	lose := true
	bodies := meaningStub(t, func(inputs []any) any {
		if lose {
			s6bExec(t, common, "UPDATE jobs SET attempts = attempts + 1 WHERE type = 'embed_entries'")
		}
		return meaningVecs(len(inputs))
	})
	for _, want := range []int{0, 1} {
		s6bExec(t, common, "UPDATE jobs SET status = 'queued', attempts = 0, lease_until = NULL WHERE type = 'embed_entries'")
		s6bDrain(t)
		if got := f28Rows(t, e.db, "SELECT entry_id FROM entry_vecs"); len(got) != want {
			t.Fatalf("lost row %v: vectors %v", lose, got)
		}
		lose = false
	}
	for _, body := range *bodies {
		if got := body["input"].([]any); len(got) != 1 || got[0] != "Paint the dock\n[REDACTED:github]" {
			t.Errorf("input %q", got)
		}
	}
}
