package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A busy store during the vet of a session record is a wait, not a refusal:
// the replay stops with a busy error and keeps the file, and the next replay
// gives the new session the project of its cwd (K3, F107).
func TestReplayBusyVetKeepsProject(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{"stores", "spool"} {
		if err := os.Mkdir(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := EnsureCommon(home, time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	old := detect
	detect = func(string) (string, bool) { return root, true }
	defer func() { detect = old }()
	data, _ := json.Marshal([]map[string]any{{"type": "session", "payload": map[string]any{
		"sid": "s-new", "chain": "s-new", "cwd": root, "transcript": "/t/s-new.jsonl",
		"started_at": "2026-12-02T10:00:00.000Z", "last_hook_at": "2026-12-02T10:00:00.000Z", "interactive": 1}}})
	file := filepath.Join(home, "spool", "01JBUSYVET0000000000000000A.json")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}

	locker, err := OpenWrite(Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Close()
	tx, err := locker.Begin() // another hook holds the write lock
	if err != nil {
		t.Fatal(err)
	}
	// Held longer than one busy wait (300 ms), shorter than two: the vet sees
	// busy, and a later write in the same replay would get the lock.
	done := make(chan struct{})
	go func() { time.Sleep(450 * time.Millisecond); tx.Rollback(); close(done) }()
	err = ReplaySpool(home, 5, 300*time.Millisecond, func(string, map[string]any) {})
	<-done
	if err != nil && !Busy(err) {
		t.Fatalf("busy replay: %v, want nil or a busy error", err)
	}
	count := func() (sessions, primary int) {
		db, err := OpenRead(Path(home, "common"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if err := db.QueryRow(`SELECT (SELECT count(*) FROM sessions WHERE sid = 's-new'),
			(SELECT count(*) FROM chat_projects WHERE chain = 's-new' AND role = 'primary')`).Scan(&sessions, &primary); err != nil {
			t.Fatal(err)
		}
		return
	}
	if s, p := count(); s == 1 && p != 1 {
		t.Fatalf("session replayed with no primary project: sessions=%d primary=%d", s, p)
	}
	if err := ReplaySpool(home, 5, 300*time.Millisecond, func(string, map[string]any) {}); err != nil {
		t.Fatalf("free replay: %v", err)
	}
	if s, p := count(); s != 1 || p != 1 {
		t.Fatalf("after free replay: sessions=%d primary=%d, want 1 and 1", s, p)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("spool file still there after a free replay: %v", err)
	}
}
