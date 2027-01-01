package cli

import (
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

var raceNow = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

// raceHome is a temp PA_HOME with a common file.
func raceHome(t *testing.T) *app {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "pa")
	for k, v := range map[string]string{"HOME": filepath.Join(root, "home"), "PA_HOME": home,
		"PA_CLAUDE_HOME": filepath.Join(root, "claude"), "PA_NOW": "2026-12-02T10:00:00.000Z",
		"PA_NO_LAUNCHD": "1", "PA_NO_SPAWN": "1", "ZENKAI_NO_OPEN": "1", "PA_CLAUDE_BIN": "/usr/bin/false",
		"PA_DISTILLER": ""} {
		t.Setenv(k, v)
	}
	for _, d := range []string{"stores", "spool", "logs", "tmp/brief"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.EnsureCommon(home, raceNow); err != nil {
		t.Fatal(err)
	}
	return &app{home: home, now: raceNow, stdout: io.Discard, logEvent: func(string, map[string]any) {}}
}

// raceMerged makes the session s of chain s, then lets merge() join it into old.
func raceMerged(t *testing.T, a *app) (merge func()) {
	t.Helper()
	mdExec(t, a.home, `INSERT INTO chains (chain, cycle, created_at, provisional) VALUES
		('old', 3, '2026-12-02T09:00:00.000Z', 0), ('s', 0, '2026-12-02T10:00:00.000Z', 1)`)
	mdExec(t, a.home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
		VALUES ('s', 's', '', '/x', '2026-12-02T10:00:00.000Z', '2026-12-02T10:00:00.000Z', 1)`)
	return func() {
		mdExec(t, a.home, "UPDATE chains SET merged_into = 'old', provisional = 0 WHERE chain = 's'")
		mdExec(t, a.home, "UPDATE sessions SET chain = 'old' WHERE sid = 's'")
	}
}

func raceChains(t *testing.T, a *app, table string) string {
	t.Helper()
	var got []string
	for _, row := range f28Rows(t, store.Path(a.home, "common"), "SELECT chain, cycle FROM (SELECT chain, "+
		map[string]string{"owner_inputs": "0", "receipts": "cycle", "deliveries": "cycle"}[table]+" AS cycle FROM "+table+")") {
		got = append(got, row["chain"].(string)+":"+string(rune('0'+row["cycle"].(int64))))
	}
	return strings.Join(got, " ")
}

// The hook reads its chain, the merge runs, then the hook writes the words.
func TestR_pa_37_WordsFollowAMergeAfterTheRead(t *testing.T) {
	a := raceHome(t)
	merge := raceMerged(t, a)
	r := &hookRun{event: "prompt", wait: time.Second,
		in: hookInput{SessionID: "s", Cwd: "/x", PromptID: "p", Prompt: "keep the blue one"}}
	if err := errors.Join(a.load(r), a.build(r)); err != nil {
		t.Fatal(err)
	}
	merge()
	if spooled, err := a.writeRun(r); err != nil || spooled {
		t.Fatalf("writeRun: spooled %v, err %v", spooled, err)
	}
	if got := raceChains(t, a, "owner_inputs"); got != "old:0" {
		t.Fatalf("owner_inputs = %q, want old:0", got)
	}
}

// The same for the receipt of a block and its deliveries.
func TestR_pa_147_ReceiptFollowsAMergeAfterTheRead(t *testing.T) {
	a := raceHome(t)
	merge := raceMerged(t, a)
	merge() // the caller still holds the chain s
	block := startBlock{title: "t", items: []startEntry{{id: "AB-D1", hash: "h", form: "full"}}}
	if _, _, err := a.receipt(hookInput{SessionID: "s"}, "s", "prompt", block); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"receipts", "deliveries"} {
		if got := raceChains(t, a, table); got != "old:3" {
			t.Errorf("%s = %q, want old:3", table, got)
		}
	}
}

// The same for a scan that finds the words in the transcript.
func TestR_pa_37_ScannedWordsFollowAMergeAfterTheRead(t *testing.T) {
	w := newSeamWorld(t)
	w.typedSays("p1", "00", "keep the blue one")
	w.exec(w.common, "INSERT OR IGNORE INTO chains (chain, created_at) VALUES (?, ?)", "c9", "then")
	s := owner.Scanner{Home: filepath.Dir(filepath.Dir(w.common)), Now: raceNow, Log: func(string, map[string]any) {},
		Fence: func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE chains SET merged_into = ? WHERE chain = ?", "c9", "c1")
			return err
		}}
	if err := s.Scan("c1"); err != nil {
		t.Fatal(err)
	}
	if got := w.count(w.common, "SELECT chain || confirmed AS v FROM owner_inputs WHERE source_id = 'prompt:p1'"); got != "c91" {
		t.Fatal(got)
	}
}
