package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// Replay stores a session record whose transcript is outside the projects
// folder; repair must treat that file as missing and not read it.
func TestRelaxedOutsideTranscriptNotRead(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "pa")
	t.Setenv("PA_CLAUDE_HOME", filepath.Join(root, "claude"))
	for _, d := range []string{filepath.Join(home, "stores"), filepath.Join(home, "spool"), filepath.Join(root, "other")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(root, "other", "s.jsonl")
	boundary := `{"type":"system","subtype":"compact_boundary","logicalParentUuid":"p","uuid":"b"}` + "\n"
	if err := os.WriteFile(outside, []byte(boundary), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureCommon(home, time.Now()); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal([]map[string]any{{"type": "session", "payload": map[string]any{
		"sid": "s", "chain": "s", "cwd": "/work/repo", "transcript": outside,
		"started_at": "2026-12-02T10:00:00.000Z", "last_hook_at": "2026-12-02T10:00:00.000Z", "interactive": 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "spool", "01JRELAX00000000000000000C.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaySpool(home, 200, time.Second, func(string, map[string]any) {}); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenWrite(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var stored string
	if err := db.QueryRow("SELECT transcript FROM sessions WHERE sid = 's'").Scan(&stored); err != nil || stored != outside {
		t.Fatalf("replay stored %q (%v), want the outside path as is", stored, err)
	}
	if _, err := db.Exec("UPDATE chains SET provisional = 1 WHERE chain = 's'"); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	a := &app{home: home, logEvent: func(ev string, f map[string]any) {
		if ev == "chain_unresolved" {
			got = append(got, f)
		}
	}}
	if err := a.repair(db, "s"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["why"] != "no_file" {
		t.Fatalf("chain_unresolved lines = %v, want one with why no_file", got)
	}
}
