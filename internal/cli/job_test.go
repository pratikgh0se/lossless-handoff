package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// events gives the log lines of one event.
func (e s5Env) events(ev string) (out []map[string]any) {
	e.t.Helper()
	for _, line := range strings.Split(e.read(e.home, "logs", "events.jsonl"), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil && m["ev"] == ev {
			out = append(out, m)
		}
	}
	return out
}

func (e s5Env) mode(mode string) {
	e.write(filepath.Join(e.home, "config.json"), `{"mode":"`+mode+`"}`, 0o600)
}

func (e s5Env) calls() int { return strings.Count(e.read(e.stub, "calls"), "x") }

// waiting seeds a distill job of the session, queued or running with an expired lease.
func (e s5Env) waiting(id, status string, notBefore any) {
	e.t.Helper()
	e.exec(`INSERT INTO jobs (id, type, project_id, sid, trigger, status, created_at, attempts, lease_until, not_before)
		VALUES (?, 'distill', ?, ?, '["pre_compact"]', ?, ?, 1, '2026-12-02T09:00:00.000Z', ?)`,
		id, e.project, s5Sid, status, s5Now, notBefore)
}

func TestR_pa_33_CaptureMakesNoCallAndDropsEachWaitingJob(t *testing.T) {
	for name, program := range map[string]string{"model": "", "no model program": "/nonexistent/model"} {
		t.Run(name, func(t *testing.T) {
			e := s5Setup(t, "")
			if program != "" {
				t.Setenv("PA_CLAUDE_BIN", program)
			}
			e.exec("DELETE FROM jobs")
			e.waiting("now", "queued", nil)
			e.waiting("later", "queued", "2026-12-09T00:00:00.000Z")
			e.mode("capture")
			e.drain()
			if n := e.calls(); n != 0 {
				t.Fatalf("calls: %d", n)
			}
			e.want(e.rows("SELECT id, status, substr(ended_at, 1, 19) AS ended_at FROM jobs ORDER BY id"),
				map[string]any{"id": "later", "status": "dropped", "ended_at": s5Now[:19]},
				map[string]any{"id": "now", "status": "dropped", "ended_at": s5Now[:19]})
		})
	}
}

func TestR_pa_134_DrainLogsEachDropAndKeepsOtherJobs(t *testing.T) {
	e := s5Setup(t, "")
	e.exec("DELETE FROM jobs")
	e.waiting("a", "queued", nil)
	e.waiting("b", "running", nil)                             // its lease is over: it waits again
	e.exec("UPDATE jobs SET project_id = NULL WHERE id = 'b'") // else it joins "a"
	e.exec(`INSERT INTO jobs (id, type, sid, trigger, status, created_at) VALUES ('s', 'scan', ?, '["prompt"]', 'queued', ?)`, s5Sid, s5Now)
	e.mode("capture")
	e.drain()
	e.drain() // a dropped job is not dropped again
	e.want(e.rows("SELECT id, status FROM jobs WHERE id IN ('a', 'b', 's') ORDER BY id"),
		map[string]any{"id": "a", "status": "dropped"}, map[string]any{"id": "b", "status": "dropped"},
		map[string]any{"id": "s", "status": "done"})
	got := map[any]any{}
	lines := e.events("job_drop")
	for _, l := range lines {
		got[l["job_id"]] = l["sid"]
	}
	if len(lines) != 2 || got["a"] != s5Sid || got["b"] != s5Sid {
		t.Fatalf("job_drop lines: %v", lines)
	}
}

func TestR_pa_134_RunningJobMakesNoFurtherCall(t *testing.T) {
	e := s5Setup(t, "")
	long := s5JSON(map[string]any{"type": "assistant", "sessionId": s5Sid, "timestamp": s5Now,
		"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": strings.Repeat("y ", 700)}}}})
	e.write(e.transcript, e.read(e.transcript)+strings.Repeat(long+"\n", 60), 0o600) // more than one piece
	// The mode changes while the first call runs.
	e.write(filepath.Join(e.stub, "model"), strings.Replace(s5Stub, `cat "$d/envelope"`,
		`printf '{"mode":"capture"}' > "$PA_HOME/config.json"`+"\n"+`cat "$d/envelope"`, 1), 0o700)
	e.exec("DELETE FROM jobs")
	e.job("queued", 0, nil)
	e.drain()
	if n := e.calls(); n != 1 {
		t.Fatalf("calls: %d", n)
	}
	e.want(e.rows("SELECT status FROM jobs WHERE type = 'distill'"), map[string]any{"status": "dropped"})
	if got := e.events("job_drop"); len(got) != 1 || got[0]["sid"] != s5Sid {
		t.Fatalf("job_drop lines: %v", got)
	}
	if got := e.events("error"); len(got) != 0 {
		t.Fatalf("errors: %v", got)
	}
}

func TestR_pa_134_HookQueuesNoDistillJobInCapture(t *testing.T) {
	e := s5Setup(t, "")
	e.exec("DELETE FROM jobs")
	e.mode("capture")
	e.hook("pre-compact", "PreCompact")
	e.hook("session-end", "SessionEnd")
	e.want(e.rows("SELECT id FROM jobs WHERE type = 'distill'"))
}

func TestR_pa_135_DrainTakesTheChatFromTheStoredJob(t *testing.T) {
	// The process that starts the drain is another chat, in another folder.
	const other = "99999999-9999-9999-9999-999999999999"
	starter := func(t *testing.T) {
		t.Setenv("CLAUDE_CODE_SESSION_ID", other)
		t.Setenv("CLAUDE_PROJECT_DIR", "/nonexistent")
		t.Chdir(t.TempDir())
	}
	t.Run("work", func(t *testing.T) {
		e := s5Setup(t, "")
		e.answer(s5Line("rule", "Run the smoke test before each release", s5Quote))
		e.exec("DELETE FROM jobs")
		e.job("queued", 0, nil)
		starter(t)
		e.drain()
		if stdin := e.read(e.stub, "stdin"); !strings.Contains(stdin, s5Owner) {
			t.Fatalf("the call did not read the transcript of the job: %s", stdin)
		}
		if got := f28Rows(t, e.db, "SELECT id FROM entries"); len(got) != 1 {
			t.Fatalf("entries in the project of the job: %v", got)
		}
		for _, ev := range []string{"job", "save"} {
			if got := e.events(ev); len(got) != 1 || got[0]["sid"] != s5Sid {
				t.Fatalf("%s lines: %v", ev, got)
			}
		}
	})
	t.Run("capped", func(t *testing.T) {
		e := s5Setup(t, `,"distill_daily_cap":0`)
		e.exec("DELETE FROM jobs")
		e.job("queued", 0, nil)
		starter(t)
		e.drain()
		for _, ev := range []string{"distill_capped", "job_drain"} {
			if got := e.events(ev); len(got) != 1 || got[0]["sid"] == other {
				t.Fatalf("%s lines: %v", ev, got)
			}
		}
	})
}
