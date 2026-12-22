package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A drain that may not read the transcript keeps distill_off, so the next normal
// nightly run reads the part and confirms the owner rows again (f42).
func TestF42UnreadChatStays(t *testing.T) {
	e := s5Setup(t, "")
	ask := map[string]any{"questions": []any{map[string]any{"question": "Which colour?",
		"options": []any{map[string]any{"label": "Blue"}, map[string]any{"label": "Green"}}}}}
	result := map[string]any{"questions": ask["questions"], "answers": map[string]any{"Which colour?": "Green"}}
	record := func(kind, uuid string, block, answer map[string]any) string {
		return s5JSON(map[string]any{"type": kind, "uuid": uuid, "sessionId": s5Sid, "timestamp": s5Now, "cwd": e.root,
			"message": map[string]any{"role": kind, "content": []any{block}}, "toolUseResult": answer}) + "\n"
	}
	e.write(e.transcript, e.read(e.transcript)+
		record("assistant", "q1", map[string]any{"type": "tool_use", "id": "toolu_1", "name": "AskUserQuestion", "input": ask}, nil)+
		record("user", "q2", map[string]any{"type": "tool_result", "tool_use_id": "toolu_1", "content": "ok"}, result), 0o600)
	e.exec(`INSERT INTO owner_inputs (source_id, sid, chain, kind, words, text_sha, ts)
		SELECT 'popup:toolu_1:0', sid, chain, 'popup', 'Green', 'x', ts FROM owner_inputs`)

	const session = "SELECT distill_off, interactive FROM sessions"
	const inputs = "SELECT source_id, confirmed FROM owner_inputs ORDER BY source_id"
	nightlyDrain := func() {
		t.Helper()
		if code, _ := f28Pa("nightly", "--no-backup"); code != 0 {
			t.Fatalf("nightly: exit %d", code)
		}
		if got := e.rows("SELECT id FROM jobs WHERE type = 'distill' AND status = 'queued'"); len(got) != 1 {
			t.Fatalf("queued distill jobs: %v, want 1", got)
		}
		e.drain()
	}
	before := e.rows(session)
	if got := e.rows(inputs); len(got) != 2 || got[0]["confirmed"] != int64(0) || got[1]["confirmed"] != int64(0) {
		t.Fatalf("owner rows of the hooks: %v", got)
	}

	home := os.Getenv("PA_CLAUDE_HOME")
	t.Setenv("PA_NOW", "2026-12-03T11:00:00.000Z") // the rows and the last hook are 25 hours old
	t.Setenv("PA_CLAUDE_HOME", filepath.Join(filepath.Dir(home), "other"))
	nightlyDrain()
	if got := e.rows(session); !reflect.DeepEqual(got, before) {
		t.Fatalf("session after a drain that read nothing: %v, want %v", got, before)
	}
	if calls := e.read(e.stub, "calls"); calls != "" {
		t.Fatalf("model calls: %q", calls)
	}
	if !strings.Contains(e.read(e.home, "logs", "events.jsonl"), `"transcript_outside"`) {
		t.Fatal("no transcript_outside event")
	}

	t.Setenv("PA_CLAUDE_HOME", home)
	nightlyDrain()
	if !strings.Contains(e.read(e.stub, "stdin"), "OWNER typed: "+s5Owner) {
		t.Fatal("the model did not get the chat part")
	}
	if got := e.rows(session); got[0]["distill_off"] != int64(len(e.read(e.transcript))) {
		t.Fatalf("distill_off after the normal drain: %v", got)
	}
	want := []map[string]any{{"source_id": "popup:toolu_1:0", "confirmed": int64(1)}, {"source_id": "prompt:p1", "confirmed": int64(1)}}
	if got := e.rows(inputs); !reflect.DeepEqual(got, want) {
		t.Fatalf("owner rows: %v, want %v", got, want)
	}
}
