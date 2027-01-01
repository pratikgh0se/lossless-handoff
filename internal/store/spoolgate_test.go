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

// A block of a settled chat gets its primary project, whatever the record names,
// also after a merge; the words beside it stay. A provisional chat changes nothing.
func TestR_pa_148_ReplayBlockGetsThePrimaryProject(t *testing.T) {
	home := bindHome(t)
	detect = func(string) (string, bool) { return "/work/repo", true }
	replayRecords(t, home, "01JGATE000000000000000000A.json", sessionRecord(filepath.Dir(home), "v"), blockRecord("v", "toolu_0", 76))
	if got := count(t, home, "SELECT project_id FROM guard_blocks WHERE tool_use_id = 'toolu_0'"); got != 76 {
		t.Errorf("project_id of a provisional chat = %d, want 76", got)
	}
	db, err := OpenWrite(Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE chains SET provisional = 0 WHERE chain = 'v'"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	replayRecords(t, home, "01JGATE000000000000000000B.json",
		blockRecord("v", "toolu_1", 77), inputRecord("v", "prompt:1", "typed", "hello", TextSHA("hello")))
	primary := "SELECT project_id FROM chat_projects WHERE chain = 'v' AND role = 'primary'"
	want := count(t, home, primary)
	if got := count(t, home, "SELECT project_id FROM guard_blocks WHERE tool_use_id = 'toolu_1'"); got != want {
		t.Errorf("project_id = %d, want %d", got, want)
	}
	if n := count(t, home, "SELECT COUNT(*) FROM jobs WHERE type = 'guard_line' AND project_id = 77"); n != 0 {
		t.Errorf("guard_line jobs of the forged project = %d", n)
	}
	if n := count(t, home, "SELECT COUNT(*) FROM owner_inputs"); n != 1 {
		t.Errorf("owner inputs = %d, want 1", n)
	}

	if db, err = OpenWrite(Path(home, "common")); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"INSERT INTO chains (chain, created_at) VALUES ('into', '2026-12-02T10:00:00.000Z')",
		"INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES (5, '/work/other', 'OT', 'other', 'other-1', '2026-12-02T10:00:00.000Z')",
		"INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES ('into', 5, 'primary', 'hook', '2026-12-02T10:00:00.000Z')",
		"UPDATE chains SET merged_into = 'into' WHERE chain = 'v'",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	replayRecords(t, home, "01JGATE000000000000000000C.json", blockRecord("v", "toolu_2", want))
	if got := count(t, home, "SELECT project_id FROM guard_blocks WHERE tool_use_id = 'toolu_2'"); got != 5 {
		t.Errorf("project_id after the merge = %d, want 5", got)
	}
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
