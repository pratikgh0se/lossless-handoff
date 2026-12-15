package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestReplayVetsSessionBeforeGit is the F32 test: replay runs no git in the cwd
// of a session record that it refuses, and still runs it for a good one.
func TestReplayVetsSessionBeforeGit(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{"stores", "spool"} {
		if err := os.Mkdir(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := EnsureCommon(home, now); err != nil {
		t.Fatal(err)
	}
	var seen []string
	old := detect
	detect = func(cwd string) (string, bool) { seen = append(seen, cwd); return "", false }
	defer func() { detect = old }()

	write := func(name string, payload map[string]any) {
		data, err := json.Marshal([]map[string]any{{"type": "session", "payload": payload}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "spool", name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	session := func(sid, cwd string) map[string]any {
		return map[string]any{"sid": sid, "chain": sid, "cwd": cwd, "transcript": "/t/" + sid + ".jsonl",
			"started_at": "2026-12-02T10:00:00.000Z", "last_hook_at": "2026-12-02T10:00:00.000Z", "interactive": 1}
	}
	bad := session("s-bad", "/untrusted/repo")
	bad["pred_sid"] = "other" // a spooled new session never names a predecessor
	write("01JBAD0000000000000000000A.json", bad)
	write("01JBAD0000000000000000000B.json", session("s-good", "/trusted/repo"))

	if err := ReplaySpool(home, 200, time.Second, func(string, map[string]any) {}); err != nil {
		t.Fatal(err)
	}
	for _, cwd := range seen {
		if cwd == "/untrusted/repo" {
			t.Fatalf("git ran in the cwd of a refused record: %v", seen)
		}
	}
	if len(seen) != 1 || seen[0] != "/trusted/repo" {
		t.Fatalf("detect calls = %v, want one for /trusted/repo", seen)
	}
}
