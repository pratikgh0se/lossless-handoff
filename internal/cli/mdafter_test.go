package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
