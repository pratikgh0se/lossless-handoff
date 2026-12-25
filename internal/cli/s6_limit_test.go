//go:build s6limit

package cli

// Gate tests of step 4 of s6a-word-recall (contract clauses S6A4-A to S6A4-F; LLD 9.6 row 1).
//
// An index_words job reads a chat file in parts of at most 2,000 lines and commits each part. It tests its
// 30 s limit only after a committed part. At the limit it ends done and queues one job with the trigger
// continue.
//
// The build tag keeps this file out of `go vet ./...` and `go test ./...`: only the gate of step 4 sets it
// (`-tags s6limit`).
//
// The tests use these names of internal/cli, which each step keeps as they are: the methods claim, runJob
// and work of app; the type lease with the fields clock and every; the field clock of job; the constant
// distillMax; the fields home, now and logEvent of app. The work of an index_words job reads the time only
// from the clock field of its job.

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/project"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	s6Now     = "2026-12-02T10:00:00Z"
	s6Sid     = "5f0c2a9e-1111-4222-8333-444455556666"
	s6Project = 2
	s6Part    = 2000 // lines of one part
)

type s6Env struct {
	t                 *testing.T
	a                 *app
	db                *sql.DB // the common file
	home, root, index string
	transcript, text  string
	now               time.Time
	jobs              int
}

// s6Setup makes a temp PA_HOME with one registered project (id 2, prefix LH).
func s6Setup(t *testing.T) *s6Env {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now, err := time.Parse(time.RFC3339, s6Now)
	if err != nil {
		t.Fatal(err)
	}
	e := &s6Env{t: t, home: filepath.Join(dir, "pa"), root: filepath.Join(dir, "roots", "lossless-handoff"), now: now}
	claude := filepath.Join(dir, "claude")
	e.transcript = filepath.Join(claude, "projects", "-r", s6Sid+".jsonl")
	for k, v := range map[string]string{"HOME": filepath.Join(dir, "home"), "PA_HOME": e.home, "PA_CLAUDE_HOME": claude,
		"PA_NOW": s6Now, "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1", "PA_TZ": "UTC", "PA_EMBED_URL": "http://127.0.0.1:9",
		"PA_CLAUDE_BIN": filepath.Join(dir, "stub", "model")} {
		t.Setenv(k, v)
	}
	for _, d := range []string{e.root, filepath.Join(dir, "home"), filepath.Dir(e.transcript)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []func() error{
		func() error { return paths.Ensure(e.home) },
		func() error { return config.Ensure(e.home) },
		func() error { return store.EnsureCommon(e.home, now) },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if e.db, err = store.OpenWrite(store.Path(e.home, "common")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.db.Close() })
	key := project.Key(e.root)
	e.index = filepath.Join(e.home, "recall", key+".db")
	e.exec("INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES (?, ?, 'LH', 'lossless-handoff', ?, ?)",
		s6Project, e.root, key, s6Now)
	e.a = &app{home: e.home, now: now, logEvent: func(string, map[string]any) {}}
	return e
}

func (e *s6Env) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(query, args...); err != nil {
		e.t.Fatal(err)
	}
}

// chat writes one chat file of the project with n lines. Each line is one typed user record.
func (e *s6Env) chat(n int) {
	e.t.Helper()
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, `{"type":"user","uuid":"u%06d","timestamp":"2026-12-02T10:00:00.000Z","cwd":%q,"message":{"role":"user","content":"line %06d of the chat about the heron"}}`+"\n",
			i, e.root, i)
	}
	e.text = b.String()
	if err := os.WriteFile(e.transcript, []byte(e.text), 0o600); err != nil {
		e.t.Fatal(err)
	}
	e.exec("INSERT INTO chains (chain, cycle, created_at, provisional) VALUES (?, 0, ?, 0)", s6Sid, s6Now)
	e.exec("INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive) VALUES (?, ?, ?, ?, ?, ?, 1)",
		s6Sid, s6Sid, e.transcript, e.root, s6Now, s6Now)
	e.exec("INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES (?, ?, 'primary', 'hook', ?)",
		s6Sid, s6Project, s6Now)
}

// after is the byte offset after the first n lines of the chat file.
func (e *s6Env) after(n int) int64 {
	return int64(len(strings.Join(strings.SplitAfter(e.text, "\n")[:n], "")))
}

// queue inserts a queued index_words job of the project and returns its id.
func (e *s6Env) queue(trigger string) string {
	e.t.Helper()
	e.jobs++
	id := fmt.Sprintf("J%025d", e.jobs)
	e.exec("INSERT INTO jobs (id, type, project_id, sid, trigger, status, created_at) VALUES (?, 'index_words', ?, NULL, ?, 'queued', ?)",
		id, s6Project, trigger, fmt.Sprintf("2026-12-02T10:00:%02d.000Z", e.jobs))
	return id
}

// claim claims the next job, which must be an index_words job.
func (e *s6Env) claim() *job {
	e.t.Helper()
	j, err := e.a.claim(e.db, e.now, distillMax)
	if err != nil {
		e.t.Fatal(err)
	}
	if j == nil {
		e.t.Fatal("no job is claimable: the runner does not claim an index_words job")
	}
	if j.typ != "index_words" {
		e.t.Fatalf("claimed a %s job, want index_words", j.typ)
	}
	return j
}

// finish runs the work of a claimed job with the clock of the test and ends the job row.
func (e *s6Env) finish(j *job, clock func() time.Time) {
	e.t.Helper()
	j.clock = clock
	if err := e.a.runJob(e.db, j, e.a.work, lease{clock: clock, every: time.Hour}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *s6Env) run(clock func() time.Time) *job {
	e.t.Helper()
	j := e.claim()
	e.finish(j, clock)
	return j
}

// read gives one number of the index file, or -1 when the file or the row is not there yet.
func (e *s6Env) read(query string, args ...any) int64 {
	if _, err := os.Stat(e.index); err != nil {
		return -1
	}
	db, err := store.OpenReadWait(e.index, 50*time.Millisecond)
	if err != nil {
		return -1
	}
	defer db.Close()
	var n sql.NullInt64
	if err := db.QueryRow(query, args...).Scan(&n); err != nil || !n.Valid {
		return -1
	}
	return n.Int64
}

func (e *s6Env) rows() int64 { return e.read("SELECT COUNT(*) FROM msgs") }

func (e *s6Env) off() int64 {
	return e.read("SELECT off FROM files WHERE path = ?", e.transcript)
}

// one gives one text of the common file.
func (e *s6Env) one(query string, args ...any) string {
	e.t.Helper()
	var s sql.NullString
	if err := e.db.QueryRow(query, args...).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s.String
}

func (e *s6Env) status(id string) string {
	e.t.Helper()
	return e.one("SELECT status FROM jobs WHERE id = ?", id)
}

// waiting gives the trigger lists of the queued index_words jobs of the project, joined with a blank.
func (e *s6Env) waiting() string {
	e.t.Helper()
	return e.one(`SELECT COALESCE(group_concat(trigger, ' '), '') FROM (SELECT trigger FROM jobs
		WHERE type = 'index_words' AND status = 'queued' AND project_id = ? AND sid IS NULL ORDER BY created_at, id)`, s6Project)
}

// want fails the test unless the index holds rows messages and the cursor is at off.
func (e *s6Env) want(rows int, off int64) {
	e.t.Helper()
	if got := e.rows(); got != int64(rows) {
		e.t.Fatalf("msgs rows: %d, want %d", got, rows)
	}
	if got := e.off(); got != off {
		e.t.Fatalf("files.off: %d, want %d", got, off)
	}
}

// The clocks of the tests. A run starts its 30 s at its claim or at its first reading of the clock: each
// clock below gives the same result for both.

// fixed never passes the limit.
func (e *s6Env) fixed() time.Time { return e.now }

// afterRows passes the limit as soon as the index holds n committed msgs rows.
func (e *s6Env) afterRows(n int64) func() time.Time {
	return func() time.Time {
		if e.rows() >= n {
			return e.now.Add(31 * time.Second)
		}
		return e.now
	}
}

// stepping moves 31 s at each reading: the limit is passed before the first part is read.
func (e *s6Env) stepping() func() time.Time {
	calls := 0
	return func() time.Time {
		calls++
		return e.now.Add(time.Duration(calls) * 31 * time.Second)
	}
}

func TestS6WordsLimitStops(t *testing.T) {
	e := s6Setup(t)
	e.chat(3 * s6Part)
	id := e.queue(`["session_end"]`)
	// The clock passes 30 s after the first of 3 parts is committed.
	e.run(e.afterRows(s6Part))
	e.want(s6Part, e.after(s6Part)) // the rows of part 1, and no byte of the parts 2 and 3
	if got := e.read("SELECT MAX(line) FROM msgs"); got != s6Part {
		t.Fatalf("last indexed line: %d, want %d", got, s6Part)
	}
	if got := e.status(id); got != "done" {
		t.Fatalf("job that stopped at the limit: status %s, want done", got)
	}
	if got := e.waiting(); got != `["continue"]` {
		t.Fatalf("work is left: queued index_words jobs %q, want one with the trigger continue", got)
	}
}

func TestS6WordsContinueQueued(t *testing.T) {
	t.Run("the continue job reads the rest", func(t *testing.T) {
		e := s6Setup(t)
		e.chat(3 * s6Part)
		first := e.queue(`["session_end"]`)
		e.run(e.afterRows(s6Part))
		if got := e.waiting(); got != `["continue"]` {
			t.Fatalf("after the limit: queued index_words jobs %q, want one with the trigger continue", got)
		}
		next := e.run(e.fixed)
		if next.id == first {
			t.Fatal("the continue job is the job that ended")
		}
		e.want(3*s6Part, int64(len(e.text)))
		if got := e.status(first) + " " + e.status(next.id); got != "done done" {
			t.Fatalf("job rows: %s, want done done", got)
		}
		if got := e.waiting(); got != "" {
			t.Fatalf("no work is left: queued index_words jobs %q, want none", got)
		}
	})
	t.Run("a job inside the limit queues none", func(t *testing.T) {
		e := s6Setup(t)
		e.chat(s6Part + 500)
		id := e.queue(`["session_end"]`)
		e.run(e.fixed)
		e.want(s6Part+500, int64(len(e.text)))
		if got := e.status(id) + "/" + e.waiting(); got != "done/" {
			t.Fatalf("status and queued jobs: %q, want done and none", got)
		}
	})
	t.Run("continue joins a waiting job", func(t *testing.T) {
		e := s6Setup(t)
		e.chat(3 * s6Part)
		e.queue(`["pre_compact"]`)
		j := e.claim()
		e.queue(`["session_end"]`) // a trigger came while the job runs
		e.finish(j, e.afterRows(s6Part))
		if got := e.waiting(); got != `["session_end","continue"]` {
			t.Fatalf("queued index_words jobs %q, want one with the triggers session_end and continue", got)
		}
	})
}

func TestS6WordsOnePartPastLimit(t *testing.T) {
	e := s6Setup(t)
	e.chat(3 * s6Part)
	id := e.queue(`["session_end"]`)
	// The limit is passed at the start. The run still commits one part, so its cursor moves.
	e.run(e.stepping())
	e.want(s6Part, e.after(s6Part))
	if got := e.status(id) + "/" + e.waiting(); got != `done/["continue"]` {
		t.Fatalf("status and queued jobs: %q, want done and one continue job", got)
	}
}

func TestS6WordsLastPartCommitted(t *testing.T) {
	e := s6Setup(t)
	e.chat(s6Part + 500)
	id := e.queue(`["session_end"]`)
	// The clock notes what a reader of the index file sees at each reading.
	type state struct{ rows, off int64 }
	var seen []state
	e.run(func() time.Time {
		seen = append(seen, state{e.rows(), e.off()})
		return e.now
	})
	part1 := false
	for _, s := range seen {
		switch {
		case s.rows <= 0:
		case s.rows == s6Part && s.off == e.after(s6Part):
			part1 = true
		case s.rows == s6Part+500 && s.off == int64(len(e.text)):
		default:
			t.Fatalf("a reader saw %d rows with files.off %d: a part is not one commit of at most %d lines", s.rows, s.off, s6Part)
		}
	}
	if !part1 {
		t.Fatalf("no reading of the clock saw the first part of %d lines committed alone (readings: %v)", s6Part, seen)
	}
	e.want(s6Part+500, int64(len(e.text))) // the short last part is committed too
	if got := e.status(id) + "/" + e.waiting(); got != "done/" {
		t.Fatalf("status and queued jobs: %q, want done and none", got)
	}
}
