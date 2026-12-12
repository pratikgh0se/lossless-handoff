package logx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRotationKeepsFive(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "logs")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "events.jsonl")
	full := strings.Repeat("x", rotateAt)
	for name, body := range map[string]string{path: full, path + ".1": "1", path + ".4": "4", path + ".5": "5"} {
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := Write(home, time.Now().UTC(), "mode_fixed", nil); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{path + ".1": full, path + ".2": "1", path + ".5": "4"} {
		got, err := os.ReadFile(name)
		if err != nil || string(got) != want {
			t.Errorf("%s: wrong content (%d bytes, %v)", filepath.Base(name), len(got), err)
		}
		if info, err := os.Stat(name); err == nil && info.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %o", filepath.Base(name), info.Mode().Perm())
		}
	}
	if _, err := os.Stat(path + ".6"); !os.IsNotExist(err) {
		t.Error("a .6 file exists")
	}
	if got, _ := os.ReadFile(path); strings.Count(string(got), "\n") != 1 {
		t.Errorf("new log: %q", got)
	}
}
