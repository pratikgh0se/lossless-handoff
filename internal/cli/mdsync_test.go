package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/mdsync"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// logOf gives the lines of the log that hold the event name.
func logOf(t *testing.T, home, event string) (out []string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(home, "logs", "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, `"`+event+`"`) {
				out = append(out, line)
			}
		}
	}
	return out
}

// oldTemp is a temp file of a killed run, older than the clock of mdFixture.
func oldTemp(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, ".pa-md-123")
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(path, nil, 0o600), os.Chtimes(path, at, at)); err != nil {
		t.Fatal(err)
	}
	return path
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestR_pa_74_AWriteCommandRefusesALargeFile(t *testing.T) {
	home, root := afterFixture(t)
	path := filepath.Join(root, "CLAUDE.local.md")
	big := strings.Repeat("x", 1_000_001)
	if err := os.WriteFile(path, []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	saveTask(t, "write the notes")
	if state := mdState(t, home); state != mdsync.WriteFailed {
		t.Errorf("state %q", state)
	}
	if got := logOf(t, home, "error"); len(got) != 1 || !strings.Contains(got[0], "md sync: over 1 MB") {
		t.Errorf("log %v", got)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != big {
		t.Errorf("the file changed: %v", err)
	}
}

// A project with no store file and no entry has a state too.
func TestR_pa_74_ALargeFileWithNoStoreFileIsRefused(t *testing.T) {
	home, root := mdFixture(t)
	if err := os.Remove(store.Path(home, "ab")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.local.md"), make([]byte, 1_000_001), 0o600); err != nil {
		t.Fatal(err)
	}
	mdRun(t, "nightly", "--no-backup")
	if state := mdState(t, home); state != mdsync.WriteFailed {
		t.Errorf("state %q", state)
	}
}

func TestR_pa_75_TheLogCountsTheLinesOfTheOwner(t *testing.T) {
	home, root := mdFixture(t)
	path := filepath.Join(root, "CLAUDE.local.md")
	data := mdsync.Begin + "\n## Plot Armor critical rules (always follow)\nmine\nalso mine\n" + mdsync.End + "\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	mdRun(t, "nightly", "--no-backup") // writes
	mdRun(t, "nightly", "--no-backup") // checks
	var got []string
	for _, line := range logOf(t, home, "md_sync") {
		if strings.Contains(line, path) {
			got = append(got, line)
		}
	}
	if len(got) != 2 || !strings.Contains(got[0], `"unmarked_lines":2`) || !strings.Contains(got[1], `"unmarked_lines":2`) {
		t.Errorf("log %v", got)
	}
}

func TestR_pa_76_SyncRemovesTheTempFile(t *testing.T) {
	_, root := mdFixture(t)
	old := oldTemp(t, root)
	mdRun(t, "nightly", "--no-backup")
	if exists(old) {
		t.Error("the temp file is there")
	}
}

// The user file has no entry and no section here: its run writes nothing.
func TestR_pa_76_ARunWithNothingToManageRemovesTheTempFile(t *testing.T) {
	home, _ := mdFixture(t)
	old := oldTemp(t, filepath.Join(filepath.Dir(home), "claude"))
	mdRun(t, "nightly", "--no-backup")
	if exists(old) {
		t.Error("the temp file is there")
	}
}

func TestR_pa_76_CaptureModeRemovesNothing(t *testing.T) {
	home, root := mdFixture(t)
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"mode":"capture"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	old := oldTemp(t, root)
	mdRun(t, "nightly", "--no-backup")
	if !exists(old) {
		t.Error("removed in mode capture")
	}
}

func TestR_pa_76_TheScratchGuardRemovesNothing(t *testing.T) {
	home, root := mdFixture(t)
	t.Setenv("PA_SCRATCH_ROOTS", home) // the root of the project is not scratch
	old := []string{oldTemp(t, root), oldTemp(t, filepath.Join(filepath.Dir(home), "claude"))}
	mdRun(t, "nightly", "--no-backup")
	for _, path := range old {
		if !exists(path) {
			t.Errorf("removed under the scratch guard: %s", path)
		}
	}
}

func TestR_pa_76_ALostStoreFileRemovesNothing(t *testing.T) {
	home, root := mdFixture(t)
	mdRun(t, "nightly", "--no-backup")
	if err := os.Remove(store.Path(home, "ab")); err != nil {
		t.Fatal(err)
	}
	old := oldTemp(t, root)
	mdRun(t, "nightly", "--no-backup")
	if !exists(old) {
		t.Error("removed after a refusal")
	}
}

// Another process holds the lock: the run takes 10 s.
func TestR_pa_77_ALockedFileIsLeftAlone(t *testing.T) {
	home, root := afterFixture(t)
	path := filepath.Join(root, "CLAUDE.local.md")
	mdRun(t, "nightly", "--no-backup")
	mdExec(t, home, "UPDATE md_files SET synced_at = 'before' WHERE project_id = 2")
	data := []byte("owner\n")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	old := oldTemp(t, root)
	a := &app{home: home}
	unlock, err := a.lockMD(path)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	start := time.Now()
	saveTask(t, "write the notes") // exit 0, its result and no error text
	if waited := time.Since(start); waited < 10*time.Second || waited > 15*time.Second {
		t.Errorf("waited %v", waited)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(data) || !exists(old) {
		t.Errorf("file %q, temp there %v, %v", got, exists(old), err)
	}
	rows, err := (&app{home: home}).readQuery(store.Path(home, "common"), "SELECT synced_at FROM md_files WHERE path = ?", path)
	if err != nil || len(rows) != 1 || rowText(rows[0])("synced_at") != "before" {
		t.Errorf("row %v, %v", rows, err)
	}
	if lines := logOf(t, home, "md_lock_timeout"); len(lines) != 1 || !strings.Contains(lines[0], path) {
		t.Errorf("log %v", lines)
	}
}
