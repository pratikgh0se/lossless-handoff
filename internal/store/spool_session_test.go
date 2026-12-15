package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestReplaySessionPaths: a spooled session record keeps the values that the
// hook path writes: an absolute cwd. A transcript outside the projects folder is
// written; the readers check it themselves.
func TestReplaySessionPaths(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "pa")
	t.Setenv("PA_CLAUDE_HOME", filepath.Join(root, "claude"))
	projects := filepath.Join(root, "claude", "projects", "p")
	for _, d := range []string{filepath.Join(home, "stores"), filepath.Join(home, "spool"), projects} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := EnsureCommon(home, time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	old := detect
	detect = func(string) (string, bool) { return "", false }
	defer func() { detect = old }()

	inside := filepath.Join(projects, "s.jsonl")
	cases := []struct {
		name, sid, transcript, cwd string
		written                    bool
	}{
		{"01JPATH000000000000000000A.json", "s-ok", inside, "/work/repo", true},
		{"01JPATH000000000000000000B.json", "s-out", filepath.Join(root, "other", "x.jsonl"), "/work/repo", true},
		{"01JPATH000000000000000000C.json", "s-rel", inside, "repo", false},
	}
	for _, c := range cases {
		data, _ := json.Marshal([]map[string]any{{"type": "session", "payload": map[string]any{
			"sid": c.sid, "chain": c.sid, "cwd": c.cwd, "transcript": c.transcript,
			"started_at": "2026-12-02T10:00:00.000Z", "last_hook_at": "2026-12-02T10:00:00.000Z", "interactive": 1}}})
		if err := os.WriteFile(filepath.Join(home, "spool", c.name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := ReplaySpool(home, 200, time.Second, func(string, map[string]any) {}); err != nil {
		t.Fatal(err)
	}
	db, err := OpenRead(Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, c := range cases {
		var n int
		if err := db.QueryRow("SELECT count(*) FROM sessions WHERE sid = ?", c.sid).Scan(&n); err != nil {
			t.Fatal(err)
		}
		_, badErr := os.Stat(filepath.Join(home, "spool", "bad", c.name))
		if c.written && (n != 1 || badErr == nil) {
			t.Errorf("%s: rows %d, quarantined %v; want written", c.sid, n, badErr == nil)
		}
		if !c.written && (n != 0 || badErr != nil) {
			t.Errorf("%s: rows %d, quarantined %v; want refused", c.sid, n, badErr == nil)
		}
	}
}
