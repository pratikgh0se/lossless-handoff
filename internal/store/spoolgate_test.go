package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// blockRecord is a spooled guard block of sid that names project.
func blockRecord(sid, use string, project int) map[string]any {
	return map[string]any{"type": "guard_block", "payload": map[string]any{"tool_use_id": use, "project_id": project,
		"tool": "Bash", "guard": "dcg", "reason": "no", "shape": "git push", "sid": sid, "ts": "2026-12-02T09:00:00.000Z"}}
}

// An id over 200 bytes, a tool over 64 and a block of no session are refused. A
// key moment of no session is not: a subagent event can spool one.
func TestR_pa_148_ReplayRefusesLongIDsAndUnknownBlocks(t *testing.T) {
	home := bindHome(t)
	replayRecords(t, home, "01JGATE000000000000000000A.json", sessionRecord(filepath.Dir(home), "v"))
	long := strings.Repeat("x", SpoolIDMax+1)
	moment := func(sid, use string) map[string]any {
		return map[string]any{"type": "key_moment", "payload": map[string]any{"sid": sid, "tool_use_id": use,
			"ts": "2026-12-02T10:00:01.000Z", "type": "commit", "detail": "git commit"}}
	}
	block := func(field, value string) map[string]any {
		r := blockRecord("v", "toolu_b", 1)
		r["payload"].(map[string]any)[field] = value
		return r
	}
	bad := []map[string]any{moment(long, "toolu_m"), moment("v", long), block("tool", strings.Repeat("t", 65)),
		block("agent_id", long), block("tool_use_id", long), block("sid", long), blockRecord("nobody", "toolu_n", 1)}
	for i, r := range bad {
		name := "01JGATE00000000000000001" + string(rune('A'+i)) + "0.json"
		replayRecords(t, home, name, r)
		if _, err := os.Stat(filepath.Join(home, "spool", "bad", name)); err != nil {
			t.Errorf("record %d: not refused", i)
		}
	}
	replayRecords(t, home, "01JGATE000000000000000000Z.json", moment("nobody", "toolu_ok"))
	if n := count(t, home, "SELECT COUNT(*) FROM key_moments"); n != 1 {
		t.Errorf("key moments = %d, want 1", n)
	}
}

// A record that makes the file too big is left out; the rest reaches the store.
func TestR_pa_147_SpoolWriterLeavesOutTheLargestRecord(t *testing.T) {
	home := bindHome(t)
	if err := os.MkdirAll(filepath.Join(home, "tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal([]map[string]any{
		sessionRecord(filepath.Dir(home), "v"),
		inputRecord("v", "prompt:big", "typed", strings.Repeat("x", 11<<20/10), ""),
		inputRecord("v", "prompt:1", "typed", "hello", TextSHA("hello")),
	})
	if err != nil {
		t.Fatal(err)
	}
	var records []Record
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	var left []string
	err = WriteSpool(home, records, time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC), func(_ string, r Record) {
		left = append(left, r.Payload["source_id"].(string))
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplaySpool(home, 5, time.Second, func(string, map[string]any) {}); err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0] != "prompt:big" {
		t.Errorf("left out %v, want prompt:big", left)
	}
	if s, w := count(t, home, "SELECT COUNT(*) FROM sessions"), count(t, home, "SELECT COUNT(*) FROM owner_inputs WHERE source_id = 'prompt:1'"); s != 1 || w != 1 {
		t.Errorf("sessions %d, words %d, want 1 and 1", s, w)
	}
}
