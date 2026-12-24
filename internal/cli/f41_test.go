package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// f41Row is the job and the bookmark of the one session of a test.
func f41Row(e s5Env) string {
	e.t.Helper()
	r := e.rows(`SELECT j.status, j.attempts, j.calls, j.not_before, j.result, s.distill_off > 0 AS moved, s.distill_fails
		FROM jobs j JOIN sessions s ON s.sid = j.sid`)
	if len(r) != 1 {
		e.t.Fatalf("jobs: %v (want one)", r)
	}
	return fmt.Sprintf("%v attempts=%v calls=%v moved=%v fails=%v", r[0]["status"], r[0]["attempts"], r[0]["calls"], r[0]["moved"], r[0]["distill_fails"])
}

func f41Result(e s5Env) string {
	return fmt.Sprint(e.rows("SELECT result FROM jobs")[0]["result"])
}

// SEC7_4: a call with an empty stdout leaves the part unread, and the next try reads it.
func TestSEC7_4_NoAnswerIsTriedAgain(t *testing.T) {
	e := s5Setup(t, "")
	e.write(filepath.Join(e.stub, "envelope"), "", 0o600)
	e.job("queued", 0, nil)
	e.drain()
	if got := f41Row(e); got != "queued attempts=0 calls=1 moved=0 fails=0" || !strings.HasPrefix(f41Result(e), "no_answer:1:2026-12-02T10:0") {
		t.Fatalf("after no answer: %s, result %s", got, f41Result(e))
	}
	first := e.read(e.stub, "stdin")
	t.Setenv("PA_NOW", "2026-12-02T10:10:00.000Z") // before the 15 minutes
	e.drain()
	if got := e.read(e.stub, "calls"); got != "x\n" {
		t.Fatalf("calls before not_before: %q (want one)", got)
	}
	t.Setenv("PA_NOW", "2026-12-02T10:30:00.000Z")
	e.answer()
	e.drain()
	if got := f41Row(e); got != "done attempts=1 calls=2 moved=1 fails=0" || f41Result(e) != "<nil>" {
		t.Fatalf("after the answer: %s, result %s", got, f41Result(e))
	}
	if e.read(e.stub, "stdin") != first {
		t.Fatal("the second try did not read the same part")
	}
}

// SEC7_6: a call with no answer counts in the cap day, with the tokens that it reports.
func TestSEC7_6_NoAnswerCountsInTheDay(t *testing.T) {
	e := s5Setup(t, "")
	e.write(filepath.Join(e.stub, "envelope"), s5JSON(map[string]any{"is_error": true, "usage": map[string]any{"input_tokens": 12}}), 0o600)
	e.job("queued", 0, nil)
	e.drain()
	if got := fmt.Sprint(e.rows("SELECT calls, tokens FROM cap_days")); got != "[map[calls:1 tokens:12]]" {
		t.Fatalf("cap day: %s", got)
	}
}

// SEC7_7: a part is given up only after 7 days and at least 5 tries.
func TestSEC7_7_GiveUpNeedsDaysAndTries(t *testing.T) {
	for _, c := range []struct{ result, want string }{
		{"no_answer:1:2026-11-24T10:00:00.000Z", "queued attempts=0 calls=1 moved=0 fails=0"},
		{"no_answer:9:2026-11-27T10:00:00.000Z", "queued attempts=0 calls=1 moved=0 fails=0"},
		{"no_answer:4:2026-11-24T10:00:00.000Z", "failed attempts=1 calls=1 moved=1 fails=0"},
	} {
		t.Run(c.result, func(t *testing.T) {
			e := s5Setup(t, "")
			e.write(filepath.Join(e.stub, "envelope"), "", 0o600)
			e.job("queued", 0, nil)
			e.exec("UPDATE jobs SET result = ? WHERE type = 'distill'", c.result)
			e.drain()
			if got := f41Row(e); got != c.want {
				t.Fatalf("job %s (want %s)", got, c.want)
			}
		})
	}
}

// F35: when a job moves the bookmark of a session, a waiting job of that session with
// another project starts its count again. It must not give up a new part at once.
func TestF41CountEndsForEachJobOfTheSession(t *testing.T) {
	for _, name := range []string{"after a call", "with no call"} {
		t.Run(name, func(t *testing.T) {
			e := s5Setup(t, "")
			if name == "with no call" { // complete lines that give no segment
				e.write(e.transcript, "{}\n{}\n", 0o600)
			}
			e.answer()
			e.job("queued", 0, nil)
			e.exec(`INSERT INTO jobs (id, type, project_id, sid, trigger, status, created_at, attempts, not_before, result)
				VALUES ('01000000000000000000000002', 'distill', NULL, ?, '["session_end"]', 'queued', ?, 0,
				'2026-12-03T00:00:00.000Z', 'no_answer:4:2026-11-24T10:00:00.000Z')`, s5Sid, s5Now)
			e.drain()
			got := fmt.Sprint(e.rows(`SELECT j.status, j.result, s.distill_off > 0 AS moved FROM jobs j
				JOIN sessions s ON s.sid = j.sid WHERE j.project_id IS NULL`))
			if got != "[map[moved:1 result:<nil> status:queued]]" {
				t.Fatalf("the waiting job: %s", got)
			}
		})
	}
}
