package cli

// Step 8 of s6a-word-recall: the hooks queue the index job (LLD 1.2, 9.6, 7.6,
// 7.7; contract S6A8).

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const s6aIndexRows = "SELECT trigger FROM jobs WHERE type = 'index_words' AND status = 'queued' AND sid IS NULL ORDER BY id"

// s6aHooks is a chat with a primary project in mode, with no job.
func s6aHooks(t *testing.T, mode string) s5Env {
	t.Helper()
	e := s5Setup(t, "")
	e.write(filepath.Join(e.home, "config.json"), `{"mode":"`+mode+`"}`, 0o600)
	e.exec("DELETE FROM jobs")
	return e
}

// s6aHook runs a hook with the fields of extra.
func s6aHook(e s5Env, event, name string, extra map[string]any) {
	e.t.Helper()
	in := map[string]any{"session_id": s5Sid, "transcript_path": e.transcript, "cwd": e.root, "hook_event_name": name}
	for k, v := range extra {
		in[k] = v
	}
	path := filepath.Join(e.stub, "hook.json")
	e.write(path, s5JSON(in), 0o600)
	f, err := os.Open(path)
	if err != nil {
		e.t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = old; f.Close() }()
	f28Pa("hook", event)
}

func s6aCommit(e s5Env, id string) {
	s6aHook(e, "post-tool", "PostToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": id,
		"tool_input": map[string]any{"command": "git commit -m x"}, "tool_response": map[string]any{"stdout": "ok"}})
}

func s6aTriggers(e s5Env, want ...string) {
	e.t.Helper()
	var got []string
	for _, r := range e.rows(s6aIndexRows) {
		got = append(got, fmt.Sprint(r["trigger"]))
	}
	if !reflect.DeepEqual(got, want) {
		e.t.Fatalf("index jobs %q, want %q", got, want)
	}
}

func TestSEC1_2_HookIndexTriggers(t *testing.T) {
	for _, mode := range []string{"capture", "live"} {
		t.Run(mode, func(t *testing.T) {
			e := s6aHooks(t, mode)
			e.hook("prompt", "UserPromptSubmit")
			for _, source := range []string{"startup", "resume", "clear"} {
				s6aHook(e, "session-start", "SessionStart", map[string]any{"source": source})
			}
			s6aTriggers(e)
			s6aHook(e, "session-start", "SessionStart", map[string]any{"source": "compact"})
			s6aTriggers(e, `["compact"]`)
			e.want(e.rows("SELECT type FROM jobs ORDER BY type"),
				map[string]any{"type": "index_meaning"}, map[string]any{"type": "index_words"})
		})
	}
}

func TestSEC9_6_TriggerNames(t *testing.T) {
	e := s6aHooks(t, "capture")
	e.write(e.transcript, e.read(e.transcript)+s5Pair("t0", "ls", strings.Repeat("y", 5000), false), 0o600)
	s6aCommit(e, "c1")
	s6aTriggers(e) // no distill job in mode capture, so no index job

	e.write(filepath.Join(e.home, "config.json"), `{"mode":"live"}`, 0o600)
	e.hook("pre-compact", "PreCompact")
	s6aTriggers(e, `["pre_compact"]`)
	s6aCommit(e, "c2") // joins the waiting distill job
	s6aTriggers(e, `["pre_compact","key_moment"]`)
	e.exec("DELETE FROM jobs WHERE type = 'index_words'")
	s6aCommit(e, "c3") // within 15 minutes: no distill job
	s6aTriggers(e)
	e.hook("session-end", "SessionEnd")
	s6aTriggers(e, `["session_end"]`)
}

// s6aFill seeds n queued scan jobs of other sessions.
func s6aFill(e s5Env, n int) {
	e.t.Helper()
	e.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO jobs (id, type, sid, trigger, status, created_at)
		SELECT printf('%026d', i), 'scan', 'other-' || i, '["prompt"]', 'queued', ? FROM n`, n, s5Now)
}

func TestSEC7_6_FullQueueDropsIndexJob(t *testing.T) {
	// The scan job and the distill job of the run take the last 2 places.
	e := s6aHooks(t, "live")
	s6aFill(e, 198)
	e.hook("pre-compact", "PreCompact")
	s6aTriggers(e)
	e.want(e.rows("SELECT type FROM jobs WHERE sid = '"+s5Sid+"' ORDER BY type"),
		map[string]any{"type": "distill"}, map[string]any{"type": "scan"})
	if got := strings.Count(e.read(e.home, "logs", "events.jsonl"), `"job_drop"`); got != 1 {
		t.Fatalf("job_drop lines: %d", got)
	}
}

func TestSEC7_7_TriggerJoinsWaitingJob(t *testing.T) {
	e := s6aHooks(t, "capture")
	e.hook("pre-compact", "PreCompact")
	s6aFill(e, 198) // with the scan job and the index job: 200
	e.hook("session-end", "SessionEnd")
	s6aTriggers(e, `["pre_compact","session_end"]`)
}
