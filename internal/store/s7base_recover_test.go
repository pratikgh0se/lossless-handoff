package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// halfMove seeds a move of AB-D1 into the common file that stopped after its
// first target file. It returns the common file and the file of AB.
func halfMove(t *testing.T, now time.Time) (home string, common, old *sql.DB) {
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PA_HOME", home)
	t.Setenv("PA_CLAUDE_HOME", home)
	if err := os.Mkdir(filepath.Join(home, "stores"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := EnsureCommon(home, now); err != nil {
		t.Fatal(err)
	}
	common, err := OpenWrite(Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { common.Close() })
	p := Project{ID: 2, Prefix: "AB", Name: "ab", Key: "ab"}
	mustExec(t, common, `INSERT INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (2, '/ab', 'AB', 'ab', 'ab', 'now')`)
	if old, err = OpenProject(home, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { old.Close() })
	entry := `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, trust, origin,
		created_at, changed_at, changed_chain, content_hash) VALUES (?, ?, 1, 'rule', 'x', 'x', 0, 'normal',
		'active', 'owner', 'move', 'then', 'then', ?, 'h')`
	mustExec(t, old, entry, "AB-D1", 2, "before")
	mustExec(t, common, entry, "ALL-D1", 1, "mover")
	mustExec(t, common, "INSERT INTO applied VALUES ('C', 'then')")
	mustExec(t, common, "INSERT INTO links VALUES ('ALL-D1', 'AB-D1', 'replaces', 'then', 'move:C')")
	mustExec(t, common, "INSERT INTO consumed VALUES ('s', 'set', 'AB-D1', ?, 'claimed', 'C')",
		"2026-12-02T09:59:00.000Z")
	mustExec(t, old, `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES ('C1', 'AB-D1', 'ALL-D9', 'replace', 1, 'explicit', 'open', 'then')`)
	return home, common, old
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func recoverMove(t *testing.T, home string, now time.Time) {
	t.Helper()
	files := []string{Path(home, "common"), Path(home, "ab")}
	if err := RecoverClaims(home, files, now, func(string, map[string]any) {}); err != nil {
		t.Fatal(err)
	}
}

func wantValue(t *testing.T, db *sql.DB, query, want string) {
	t.Helper()
	var got string
	if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
		t.Fatalf("%s: got %q, %v; want %q", query, got, err, want)
	}
}

func TestSEC2_1_MoveRecoveryArchivesTheOldEntry(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	home, common, old := halfMove(t, now)
	recoverMove(t, home, now)
	wantValue(t, old, "SELECT status || ' ' || moved_to || ' ' || changed_chain FROM entries", "archived ALL-D1 mover")
	wantValue(t, old, "SELECT status FROM conflicts", "open")
	wantValue(t, old, "SELECT claim FROM applied", "C")
	wantValue(t, common, "SELECT state FROM consumed", "done")
}

func TestI21_MoveRecoveryLeavesOneLiveCopy(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	home, common, old := halfMove(t, now)
	recoverMove(t, home, now)
	recoverMove(t, home, now)
	wantValue(t, old, "SELECT count(*) FROM entries WHERE status = 'active'", "0")
	wantValue(t, common, "SELECT id || ' ' || status FROM entries", "ALL-D1 active")
	wantValue(t, common, "SELECT count(*) FROM consumed WHERE state = 'claimed'", "0")
}

func TestR_pa_9_OneFailedClaimDoesNotStopTheOthers(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	home, common, old := halfMove(t, now)
	// The claim C cannot finish; B has no applied row and A has nothing to do.
	mustExec(t, old, "CREATE TRIGGER kill BEFORE UPDATE ON entries BEGIN SELECT RAISE(ABORT, 'kill'); END")
	mustExec(t, common, "INSERT INTO applied VALUES ('A', 'then')")
	mustExec(t, common, `INSERT INTO consumed VALUES ('a', 'answer', '*', '2026-12-02T09:59:00.000Z', 'claimed', 'A'),
		('b', 'answer', '*', '2026-12-02T09:59:00.000Z', 'claimed', 'B')`)
	files := []string{Path(home, "common"), Path(home, "ab")}
	if err := RecoverClaims(home, files, now, func(string, map[string]any) {}); err == nil {
		t.Fatal("no error")
	}
	wantValue(t, common, `SELECT group_concat(claim || '=' || state, ' ' ORDER BY claim) FROM consumed`,
		"A=done C=claimed")
}
