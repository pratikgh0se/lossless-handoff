package cli

// Rules of a call with no answer (LLD 7.7) that no hidden test of f41 covers.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// f41Extra is one more job row of the session.
type f41Extra struct {
	id, typ, status            string
	project, notBefore, result any
}

func f41Add(e s5Env, x f41Extra) {
	e.t.Helper()
	e.exec(`INSERT INTO jobs (id, type, project_id, sid, trigger, status, created_at, attempts, not_before, result)
		VALUES (?, ?, ?, ?, '["session_end"]', ?, '2026-12-02T10:00:00.001Z', 0, ?, ?)`,
		x.id, x.typ, x.project, s5Sid, x.status, x.notBefore, x.result)
}

// f41Job gives the status and the result of one job row.
func f41Job(e s5Env, id string) string {
	e.t.Helper()
	r := e.rows("SELECT status, result FROM jobs WHERE id = '" + id + "'")
	if len(r) != 1 {
		e.t.Fatalf("job %s: %v", id, r)
	}
	return fmt.Sprintf("%v %v", r[0]["status"], r[0]["result"])
}

// A job that goes back takes in the queued distill rows only: a scan of the
// session still runs, and a row that ended keeps what it had.
func TestF41MergeTakesQueuedDistillRowsOnly(t *testing.T) {
	e := s5Setup(t, "")
	e.write(filepath.Join(e.stub, "envelope"), "", 0o600)
	e.job("queued", 0, nil)
	f41Add(e, f41Extra{id: "scan", typ: "scan", status: "queued", project: e.project})
	f41Add(e, f41Extra{id: "ended", typ: "distill", status: "done", project: e.project})
	e.drain()
	if got := f41Row0(e); !strings.HasPrefix(got, "queued no_answer:1:") {
		t.Fatalf("the waiting job: %s", got)
	}
	if got := f41Job(e, "scan"); got != "done <nil>" {
		t.Errorf("the scan: %s (want done)", got)
	}
	if got := f41Job(e, "ended"); got != "done <nil>" {
		t.Errorf("the ended row: %s (want no change)", got)
	}
}

// f41Row0 is f41Job of the row that s5Env.job seeds.
func f41Row0(e s5Env) string { return f41Job(e, "01000000000000000000000001") }

// The skip after 2 bad answers moves the bookmark too, so it ends the count of a
// waiting job of the session.
func TestF41BadAnswerSkipEndsTheCount(t *testing.T) {
	e := s5Setup(t, "")
	e.write(filepath.Join(e.stub, "envelope"), s5JSON(map[string]any{"is_error": true, "usage": map[string]any{"output_tokens": 5}}), 0o600)
	e.exec("UPDATE sessions SET distill_fail_off = 0, distill_fails = 1 WHERE sid = ?", s5Sid)
	e.job("queued", 0, nil)
	f41Add(e, f41Extra{id: "waits", typ: "distill", status: "queued", notBefore: "2026-12-03T00:00:00.000Z", result: "no_answer:4:2026-11-24T10:00:00.000Z"})
	e.drain()
	if got := e.rows("SELECT distill_off > 0 AS moved FROM sessions WHERE sid = '" + s5Sid + "'"); fmt.Sprint(got) != "[map[moved:1]]" {
		t.Fatalf("no skip: %v", got)
	}
	if got := f41Job(e, "waits"); got != "queued <nil>" {
		t.Fatalf("the waiting job: %s", got)
	}
}

// A give-up from a bookmark above 0 logs the bytes of its piece, and the count of
// bad answers starts again.
func TestF41GiveUpFromALaterPart(t *testing.T) {
	e := s5Setup(t, "")
	text := e.read(e.transcript)
	off := strings.Index(text, "\n") + 1
	e.write(filepath.Join(e.stub, "envelope"), "", 0o600)
	e.exec("UPDATE sessions SET distill_off = ?, distill_fail_off = ?, distill_fails = 1 WHERE sid = ?", off, off, s5Sid)
	e.job("queued", 0, nil)
	e.exec("UPDATE jobs SET result = 'no_answer:4:2026-11-24T10:00:00.000Z' WHERE type = 'distill'")
	e.drain()
	got := e.rows("SELECT distill_off, distill_fails FROM sessions WHERE sid = '" + s5Sid + "'")
	if want := fmt.Sprintf("[map[distill_fails:0 distill_off:%d]]", len(text)); fmt.Sprint(got) != want {
		t.Errorf("session %v (want %s)", got, want)
	}
	if want := fmt.Sprintf(`"window":"%d-%d"`, off, len(text)); !strings.Contains(e.read(e.home, "logs", "events.jsonl"), want) {
		t.Errorf("no distill_skip line with %s", want)
	}
}

// A job with a count of 1 that returns after an expired lease stays, and the
// queued job joins it.
func TestF41ExpiredLeaseKeepsACountOfOne(t *testing.T) {
	e := s5Setup(t, "")
	e.write(filepath.Join(e.stub, "envelope"), "", 0o600)
	e.job("running", 1, "2026-12-02T09:00:00.000Z")
	e.exec("UPDATE jobs SET pid = 1, result = 'no_answer:1:2026-12-02T08:00:00.000Z' WHERE type = 'distill'")
	f41Add(e, f41Extra{id: "new", typ: "distill", status: "queued", project: e.project})
	e.drain()
	if got := f41Row0(e); got != "queued no_answer:2:2026-12-02T08:00:00.000Z" {
		t.Errorf("the returned job: %s", got)
	}
	if got := f41Job(e, "new"); got != "dropped merged:01000000000000000000000001" {
		t.Errorf("the queued job: %s", got)
	}
}

// F32: a call with no answer stops the distill calls of the drain, also when its
// job lost the row during the call.
func TestF41LostRowStopsTheDrainToo(t *testing.T) {
	e := s5Setup(t, "")
	e.write(filepath.Join(e.stub, "envelope"), "", 0o600)
	wait := `i=0; while [ ! -e "$d/go" ] && [ $i -lt 200 ]; do sleep 0.05; i=$((i+1)); done` + "\n"
	e.write(filepath.Join(e.stub, "model"), strings.Replace(s5Stub, `cat "$d/envelope"`, wait+`cat "$d/envelope"`, 1), 0o700)
	e.job("queued", 0, nil)
	f41Add(e, f41Extra{id: "next", typ: "distill", status: "queued"})
	took := make(chan error, 1)
	go func() { // another run takes the row while the model works
		took <- func() error {
			for i := 0; i < 200; i++ {
				if _, err := os.Stat(filepath.Join(e.stub, "calls")); err == nil {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			db, err := store.OpenWrite(store.Path(e.home, "common"))
			if err != nil {
				return err
			}
			defer db.Close()
			if _, err = db.Exec("UPDATE jobs SET status = 'failed' WHERE status = 'running'"); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(e.stub, "go"), nil, 0o600)
		}()
	}()
	e.drain()
	if err := <-took; err != nil {
		t.Fatal(err)
	}
	if got := e.read(e.stub, "calls"); got != "x\n" {
		t.Errorf("calls: %q (want one)", got)
	}
	if got := f41Job(e, "next"); got != "queued <nil>" {
		t.Errorf("the next job: %s", got)
	}
	if log := e.read(e.home, "logs", "events.jsonl"); !strings.Contains(log, `"lease_lost"`) || !strings.Contains(log, `"why":"no_answer"`) {
		t.Error("no lease_lost line, or a job_drain line with another why")
	}
}
