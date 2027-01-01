package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// afterFixture is mdFixture with a live session and a critical entry that
// changed now.
func afterFixture(t *testing.T) (home, root string) {
	home, root = mdFixture(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s")
	mdExec(t, home, "INSERT INTO chains (chain, created_at) VALUES ('c', 'then')")
	mdExec(t, home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
		VALUES ('s', 'c', '/none', ?, '2026-12-02T10:00:00.000Z', '2026-12-02T10:00:00.000Z', 1)`, root)
	abExec(t, home, "UPDATE entries SET changed_at = '2026-12-02T10:00:00.000Z'")
	return home, root
}

func abExec(t *testing.T, home, query string) {
	t.Helper()
	db, err := store.OpenWrite(store.Path(home, "ab"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
}

// saveTask runs a save that adds no critical entry and gives its printed result.
func saveTask(t *testing.T, text string) string {
	t.Helper()
	var out, errs strings.Builder
	code := Run([]string{"save", "--kind", "task", "--project", "AB", "--text", text}, &out, &errs)
	if code != 0 || !strings.Contains(out.String(), `"status"`) || errs.Len() != 0 {
		t.Fatalf("save: exit %d, out %q, err %q", code, out.String(), errs.String())
	}
	return out.String()
}

func projectMD(t *testing.T, root string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, localMD))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func events(t *testing.T, home, ev string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "logs", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), `"ev":"`+ev+`"`)
}

const ruleLine = "- run the tests <!-- pa:AB-D1 -->"

func TestR_pa_2_SaveSyncsTheChangedStore(t *testing.T) {
	home, root := afterFixture(t)
	saveTask(t, "write the report")
	if got := projectMD(t, root); !strings.Contains(got, ruleLine) || mdState(t, home) != "ok" {
		t.Fatalf("file %q, state %q", got, mdState(t, home))
	}
}

// A change that no sync took (a kill after the commit) goes into the file with
// the next write command: a retired entry loses its line.
func TestR_pa_2_StaleFileIsSyncedByTheNextWrite(t *testing.T) {
	home, root := afterFixture(t)
	saveTask(t, "write the report")
	t.Setenv("PA_NOW", "2026-12-02T11:00:00Z")
	mdExec(t, home, "UPDATE sessions SET last_hook_at = '2026-12-02T11:00:00.000Z'")
	abExec(t, home, "UPDATE entries SET status = 'archived', changed_at = '2026-12-02T10:30:00.000Z' WHERE id = 'AB-D1'")
	mdRun(t, "list", "--project", "ALL")
	mdRun(t, "handoff", "list", "--project", "AB")
	if got := projectMD(t, root); !strings.Contains(got, ruleLine) {
		t.Fatalf("a read command wrote the file: %q", got)
	}
	saveTask(t, "send the report")
	if got := projectMD(t, root); strings.Contains(got, ruleLine) {
		t.Fatalf("the retired line stays: %q", got)
	}
}

func TestR_pa_2_RefusedSyncKeepsExitAndResult(t *testing.T) {
	home, root := afterFixture(t)
	bad := "<!-- plot-armor:begin edited -->\n"
	if err := os.WriteFile(filepath.Join(root, localMD), []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	saveTask(t, "write the report")
	if got := projectMD(t, root); got != bad || mdState(t, home) != "markers_bad" || events(t, home, "md_markers_bad") != 1 {
		t.Fatalf("file %q, state %q", got, mdState(t, home))
	}
	// Each run sets synced_at, so a command with no entry change says it once.
	t.Setenv("PA_NOW", "2026-12-02T11:00:00Z")
	abExec(t, home, "UPDATE entries SET changed_at = '2026-12-02T09:00:00.000Z'")
	var out strings.Builder // a refused save changes no entry; its session is old
	mdExec(t, home, "UPDATE sessions SET last_hook_at = '2026-11-01T00:00:00.000Z'")
	if code := Run([]string{"save", "--kind", "task", "--project", "AB", "--text", "x y"}, &out, &out); code != exitRefused {
		t.Fatalf("save: exit %d %q", code, out.String())
	}
	if n := events(t, home, "md_markers_bad"); n != 1 {
		t.Fatalf("md_markers_bad lines = %d", n)
	}
}

// With no md_files row and no change in this run, only pa nightly repairs.
func TestR_pa_2_NoRowAndNoChangeWaitsForNightly(t *testing.T) {
	home, root := afterFixture(t)
	abExec(t, home, "UPDATE entries SET changed_at = '2026-12-02T09:00:00.000Z'")
	mdExec(t, home, "UPDATE sessions SET last_hook_at = '2026-11-01T00:00:00.000Z'")
	var out strings.Builder
	code := Run([]string{"save", "--kind", "task", "--project", "AB", "--text", "x y"}, &out, &out)
	if code != exitRefused || projectMD(t, root) != "" || mdState(t, home) != "" {
		t.Fatalf("exit %d %q, state %q", code, out.String(), mdState(t, home))
	}
}

// replaceFixture has the file with the line of AB-D1 and an open question whose
// "Use new" retires AB-D1. The owner has typed that answer. It gives the args of
// the pa answer that applies it.
func replaceFixture(t *testing.T) (home, root string, answer []string) {
	home, root = afterFixture(t)
	mdRun(t, "nightly", "--no-backup")
	if got := projectMD(t, root); !strings.Contains(got, ruleLine) {
		t.Fatalf("file before the answer: %q", got)
	}
	t.Setenv("PA_NOW", "2026-12-02T11:00:00Z")
	abExec(t, home, `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, hold, trust,
		origin, created_at, changed_at, changed_chain, content_hash) VALUES ('AB-D2', 2, 2, 'rule', 'skip the tests',
		'skip tests', 0, 'important', 'proposed', 1, 'owner', 'pa_save', '2026-12-02T10:00:00.000Z',
		'2026-12-02T10:00:00.000Z', 'c', 'h2')`)
	abExec(t, home, `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES ('C1', 'AB-D2', 'AB-D1', 'contradiction', 1, 'polarity', 'open', '2026-12-02T10:00:00.000Z')`)
	abExec(t, home, `INSERT INTO questions (id, tag, entry_id, conflict_id, chain, reasons, strict, text, options, status,
		asked_at) VALUES ('q1', 'abcd1234', 'AB-D2', 'C1', 'c', '["conflict"]', 0, 'Which? [q:abcd1234]',
		'["Use new","Keep old","Keep both"]', 'pending', '2026-12-02T10:00:00.000Z')`)

	dir := filepath.Join(os.Getenv("PA_CLAUDE_HOME"), "projects", "p")
	transcript := filepath.Join(dir, "s.jsonl")
	said := `{"type":"assistant","uuid":"a1","sessionId":"s","timestamp":"2026-12-02T10:58:00.000Z",` +
		`"message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"AskUserQuestion","input":{"questions":` +
		`[{"question":"Which? [q:abcd1234]","header":"Plot Armor","options":[{"label":"Use new"},{"label":"Keep old"},` +
		`{"label":"Keep both"}]}]}}]}}` + "\n"
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(transcript, []byte(said), 0o600)); err != nil {
		t.Fatal(err)
	}
	mdExec(t, home, "UPDATE sessions SET transcript = ?", transcript)
	mdExec(t, home, `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, question, labels, text_sha, ts, confirmed)
		VALUES ('popup:toolu_1:0', 's', 'c', 'popup', 'Use new', '', '["Use new"]', 'x', '2026-12-02T10:59:00.000Z', 1)`)
	return home, root, []string{"answer", "q1", "--choice", "Use new", "--quote", "Use new"}
}

// retired reports that the answer is stored: AB-D1 is archived.
func retired(t *testing.T, home string) bool {
	t.Helper()
	db, err := store.OpenRead(store.Path(home, "ab"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var status string
	if err := db.QueryRow("SELECT status FROM entries WHERE id = 'AB-D1'").Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status == "archived"
}

func TestR_pa_2_AnswerUseNewRemovesTheRetiredLine(t *testing.T) {
	home, root, answer := replaceFixture(t)
	var out strings.Builder
	if code := Run(answer, &out, &out); code != 0 || !strings.Contains(out.String(), `"applied"`) {
		t.Fatalf("answer: exit %d %q", code, out.String())
	}
	if got := projectMD(t, root); !retired(t, home) || strings.Contains(got, "pa:AB-D1") || mdState(t, home) != "ok" {
		t.Fatalf("file %q, state %q", got, mdState(t, home))
	}
}

// A process that stops between the commit and the rename leaves the old file
// whole, and the next write command brings it up to date.
func TestR_pa_2_KillBetweenCommitAndRename(t *testing.T) {
	// Before the fixture changes HOME, which the go command reads.
	bin := filepath.Join(t.TempDir(), "pa")
	build, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(build, "go", "build", "-o", bin, "../../cmd/pa").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	home, root, answer := replaceFixture(t)
	old := projectMD(t, root)
	backups := func() int {
		found, err := filepath.Glob(filepath.Join(home, "backups", "claude-md-ab-*"))
		if err != nil {
			t.Fatal(err)
		}
		return len(found)
	}
	had := backups()

	run, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	var out bytes.Buffer
	cmd := exec.CommandContext(run, bin, answer...)
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.Env = append(os.Environ(), "PA_MD_SYNC_PAUSE_MS=10000", "PA_NO_LAUNCHD=1", "PA_NO_SPAWN=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// The sync makes its backup directly before the pause.
	for deadline := time.Now().Add(8 * time.Second); backups() == had; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatalf("no backup, so no pause: %v %q", cmd.Wait(), out.String())
		}
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil || cmd.ProcessState.Exited() {
		t.Fatalf("the process ended before the kill: %v %q", err, out.String())
	}
	if got := projectMD(t, root); !retired(t, home) || got != old {
		t.Fatalf("after the kill: stored %v, file %q, want %q", retired(t, home), got, old)
	}

	saveTask(t, "write the report")
	if got := projectMD(t, root); strings.Contains(got, "pa:AB-D1") {
		t.Fatalf("the retired line stays: %q", got)
	}
}

func TestR_pa_2_CaptureModeWritesNothing(t *testing.T) {
	home, root := afterFixture(t)
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"mode":"capture"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	saveTask(t, "write the report")
	if projectMD(t, root) != "" || mdState(t, home) != "" {
		t.Fatalf("capture mode wrote: state %q", mdState(t, home))
	}
}
