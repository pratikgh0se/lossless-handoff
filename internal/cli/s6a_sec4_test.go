package cli

// Step 4 of s6a-word-recall: the parts, the limit and the continue job of an
// index_words job (LLD 9.6 row 1, 7.7; contract S6A4).

import (
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

const s6aPart = 2000 // lines of one part

// s6aLimited runs the work of the running index job J1 with clock.
func s6aLimited(t *testing.T, e *s6aEnv, clock func() time.Time) error {
	t.Helper()
	j := &job{id: "J1", pid: os.Getpid(), attempts: 1, clock: clock}
	if _, err := e.db.Exec(`INSERT OR REPLACE INTO jobs (id, type, project_id, trigger, status, pid, attempts, created_at)
		VALUES (?, 'index_words', 2, '["nightly"]', 'running', ?, 1, '2026-12-02T10:00:00.000Z')`, j.id, j.pid); err != nil {
		t.Fatal(err)
	}
	err := e.a.indexWords(e.db, j)
	j.unlock()
	return err
}

func s6aStill() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) }

// s6aPast moves 31 s at each reading, so the limit is passed after one part.
func s6aPast() func() time.Time {
	now := s6aStill()
	return func() time.Time {
		now = now.Add(31 * time.Second)
		return now
	}
}

// s6aQueued gives the trigger lists of the queued index jobs.
func s6aQueued(t *testing.T, e *s6aEnv) string {
	t.Helper()
	var s sql.NullString
	if err := e.db.QueryRow("SELECT group_concat(trigger, ' ') FROM jobs WHERE type = 'index_words' AND status = 'queued'").Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s.String
}

// s6aNext writes content, if any, to the main file and runs one job.
func s6aNext(t *testing.T, e *s6aEnv, content string, clock func() time.Time) {
	t.Helper()
	if content != "" {
		if err := os.WriteFile(e.chat, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.db.Exec("DELETE FROM jobs"); err != nil {
		t.Fatal(err)
	}
	if err := s6aLimited(t, e, clock); err != nil {
		t.Fatal(err)
	}
}

// s6aWant checks the rows of the main file, their last line, the cursor and the queue.
func s6aWant(t *testing.T, e *s6aEnv, index *sql.DB, content string, rows int, queued string) {
	t.Helper()
	lines := strings.SplitAfter(content, "\n")
	got := [3]int{
		s6aCount(t, index, "SELECT COUNT(*) FROM msgs WHERE path = ?", e.chat),
		s6aCount(t, index, "SELECT MAX(line) FROM msgs WHERE path = ?", e.chat),
		s6aCount(t, index, "SELECT off FROM files WHERE path = ?", e.chat),
	}
	if exp := [3]int{rows, rows, len(strings.Join(lines[:rows], ""))}; got != exp {
		t.Fatalf("rows, last line, off: %v, want %v", got, exp)
	}
	if q := s6aQueued(t, e); q != queued {
		t.Fatalf("queued %q, want %q", q, queued)
	}
}

func TestSEC9_6_PartsAndLimit(t *testing.T) {
	e := s6aSetup(t)
	index := e.run(t, "")
	run := func(content string, clock func() time.Time) { t.Helper(); s6aNext(t, e, content, clock) }
	want := func(content string, rows int, queued string) {
		t.Helper()
		s6aWant(t, e, index, content, rows, queued)
	}
	long := strings.Repeat(s6aUser("alpha"), s6aPart+500)
	run(long, s6aPast())
	want(long, s6aPart, `["continue"]`)
	run("", s6aStill)
	want(long, s6aPart+500, "")

	// A shorter file that needs two parts: no old row stays after the first one.
	short := strings.Repeat(s6aUser("beta"), s6aPart+100)
	run(short, s6aPast())
	want(short, s6aPart, `["continue"]`)
	if n := s6aCount(t, index, "SELECT COUNT(*) FROM msgs WHERE text = 'alpha'"); n != 0 {
		t.Fatalf("%d old rows", n)
	}
	run("", s6aStill)
	want(short, s6aPart+100, "")

	// The limit passes with the last part of the main file: the subagent file is left.
	s6aWrite(t, e, "-r/s1/subagents/agent-a1.jsonl", s6aUser("sub"))
	short += s6aUser("beta")
	run(short, s6aPast())
	want(short, s6aPart+101, `["continue"]`)
	if n := s6aCount(t, index, "SELECT COUNT(*) FROM msgs WHERE text = 'sub'"); n != 0 {
		t.Fatal("a part was read after the limit")
	}
	// The next run has nothing left after its one part: no job.
	run("", s6aPast())
	want(short, s6aPart+101, "")
}

func TestSEC7_7_ContinueJoinsQueue(t *testing.T) {
	e := s6aSetup(t)
	e.run(t, "")
	if err := os.WriteFile(e.chat, []byte(strings.Repeat(s6aUser("alpha"), 3*s6aPart)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`DELETE FROM jobs; INSERT INTO jobs (id, type, project_id, trigger, status, created_at)
		VALUES ('W', 'index_words', 2, '["session_end"]', 'queued', '2026-12-02T10:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	if err := s6aLimited(t, e, s6aPast()); err != nil {
		t.Fatal(err)
	}
	if got := s6aQueued(t, e); got != `["session_end","continue"]` {
		t.Fatalf("queued %q", got)
	}

	// The job loses its row after its first part is committed: it queues no job.
	if _, err := e.db.Exec("DELETE FROM jobs"); err != nil {
		t.Fatal(err)
	}
	readings := 0
	err := s6aLimited(t, e, func() time.Time {
		if readings++; readings == 1 {
			return s6aStill()
		}
		if _, err := e.db.Exec("UPDATE jobs SET attempts = 9 WHERE id = 'J1'"); err != nil {
			t.Fatal(err)
		}
		return s6aStill().Add(time.Hour)
	})
	if !errors.Is(err, errLeaseLost) || s6aQueued(t, e) != "" {
		t.Fatalf("lost row: %v, queued %q", err, s6aQueued(t, e))
	}
}
