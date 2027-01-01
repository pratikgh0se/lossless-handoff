package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

var f22Now = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

// f22Home is a temp PA_HOME with a common file.
func f22Home(t *testing.T) *app {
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
	if err := store.EnsureCommon(home, f22Now); err != nil {
		t.Fatal(err)
	}
	return &app{home: home, now: f22Now, stdout: io.Discard, logEvent: func(string, map[string]any) {}}
}

func TestR_pa_140_NightlyDeletesOldSpoolTempsAndKeepsBriefMarks(t *testing.T) {
	a := f22Home(t)
	tmp := filepath.Join(a.home, "tmp")
	mark := "brief/sid-" + strings.Repeat("a", 64)
	a.now = time.Now().Add(48 * time.Hour) // the link itself is then old too
	old, fresh := a.now.Add(-25*time.Hour), a.now.Add(-23*time.Hour)
	files := map[string]time.Time{"spool-1": old, "spool-2": fresh, "other": old, mark: old,
		"brief/sid-" + strings.Repeat("b", 64): fresh, "brief/other": old}
	for name, at := range files {
		path := filepath.Join(tmp, name)
		if err := errors.Join(os.WriteFile(path, nil, 0o600), os.Chtimes(path, at, at)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Symlink(filepath.Join(tmp, "other"), filepath.Join(tmp, "spool-link")),
		os.Mkdir(filepath.Join(tmp, "spool-dir"), 0o700), os.Chtimes(filepath.Join(tmp, "spool-dir"), old, old)); err != nil {
		t.Fatal(err)
	}
	ran := false
	for _, step := range a.nightSteps(false, new(bool)) {
		if step.name != "claim_locks" {
			continue
		}
		ran = true
		if err := step.run(); err != nil {
			t.Fatal(err)
		}
	}
	if !ran {
		t.Error("the night job has no claim_locks step")
	}
	for name, want := range map[string]bool{"spool-1": false, mark: true, "spool-2": true, "other": true,
		"brief/sid-" + strings.Repeat("b", 64): true, "brief/other": true, "spool-link": true, "spool-dir": true} {
		_, err := os.Lstat(filepath.Join(tmp, name))
		if got := err == nil; got != want {
			t.Errorf("%s present = %v, want %v", name, got, want)
		}
	}
}

func TestR_pa_140_NightlyDeletesNothingInALinkedFolder(t *testing.T) {
	a := f22Home(t)
	tmp, other := filepath.Join(a.home, "tmp"), t.TempDir()
	path, old := filepath.Join(other, "spool-notes"), a.now.Add(-25*time.Hour)
	if err := errors.Join(os.WriteFile(path, nil, 0o600), os.Chtimes(path, old, old), os.Rename(tmp, tmp+"-old"),
		os.Symlink(other, tmp), a.sweepSpoolTemps()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatal(err)
	}
}
