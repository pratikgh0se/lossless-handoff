package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/mdsync"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// unusableMD makes, at path, each md file that is not usable. The big file holds
// section, so that a reader without the limit would find it.
var unusableMD = map[string]func(path, section string) error{
	"folder": func(path, _ string) error { return os.Mkdir(path, 0o700) },
	"pipe":   func(path, _ string) error { return syscall.Mkfifo(path, 0o600) },
	"mode 000": func(path, section string) error {
		return errors.Join(os.WriteFile(path, []byte(section), 0o600), os.Chmod(path, 0))
	},
	"over the limit": func(path, section string) error {
		return os.WriteFile(path, []byte(section+strings.Repeat("x", 1_000_001-len(section))), 0o600)
	},
}

// inTime fails the test when run waits, as an open of a pipe does.
func inTime(t *testing.T, run func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		run()
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("still waiting")
	}
}

func TestR_pa_187_ASaveGoesOnWithAnUnusableFile(t *testing.T) {
	for name, make := range unusableMD {
		t.Run(name, func(t *testing.T) {
			home, root := afterFixture(t)
			path := filepath.Join(root, "CLAUDE.md")
			if err := make(path, "owner\n"); err != nil {
				t.Fatal(err)
			}
			var out, errs strings.Builder
			var code int
			inTime(t, func() {
				code = Run([]string{"save", "--kind", "task", "--project", "AB", "--text", "write the notes"}, &out, &errs)
			})
			if code != 0 || !strings.Contains(out.String(), `"status"`) || errs.Len() != 0 {
				t.Fatalf("save: exit %d, out %q, err %q", code, out.String(), errs.String())
			}
			got := logOf(t, home, "md_not_read")
			if len(got) != 1 || !strings.Contains(got[0], `"file":"`+path+`"`) || !strings.Contains(got[0], `"project":"AB"`) {
				t.Errorf("log %v", got)
			}
		})
	}
}

func TestR_pa_187_AMissingFileMakesNoLogLine(t *testing.T) {
	home, _ := afterFixture(t)
	saveTask(t, "write the notes")
	if got := logOf(t, home, "md_not_read"); len(got) != 0 {
		t.Errorf("log %v", got)
	}
}

func TestR_pa_187_TheStartBlockHoldsTheEntriesOfAnUnusableFile(t *testing.T) {
	for name, make := range unusableMD {
		t.Run(name, func(t *testing.T) {
			home, root := afterFixture(t)
			mdExec(t, home, "INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES ('c', 2, 'primary', 'save', 'then')")
			mdRun(t, "nightly", "--no-backup")
			path := filepath.Join(root, localMD)
			section, err := os.ReadFile(path)
			if err != nil || !strings.Contains(string(section), "<!-- pa:AB-D1 -->") {
				t.Fatalf("%q %v", section, err)
			}
			if err := errors.Join(os.Remove(path), make(path, string(section))); err != nil {
				t.Fatal(err)
			}
			var got []map[string]any
			a := &app{home: home, now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
				files: []string{store.Path(home, "common"), store.Path(home, "ab")},
				logEvent: func(event string, fields map[string]any) {
					if event == "md_not_read" {
						got = append(got, fields)
					}
				}}
			var b startBlock
			inTime(t, func() { b, err = a.startBlock("c", root) })
			if err != nil || !slices.ContainsFunc(b.items, func(e startEntry) bool { return e.id == "AB-D1" }) {
				t.Fatalf("items %v, %v", b.items, err)
			}
			if len(got) != 1 || got[0]["file"] != path || got[0]["project"] != "AB" {
				t.Errorf("log %v", got)
			}
		})
	}
}

// A file of the limit is read, also through a link.
func TestR_pa_187_AFileOfTheLimitIsRead(t *testing.T) {
	dir := t.TempDir()
	path, link := filepath.Join(dir, "CLAUDE.md"), filepath.Join(dir, "link")
	if err := errors.Join(os.WriteFile(path, make([]byte, 1_000_000), 0o600), os.Symlink(path, link)); err != nil {
		t.Fatal(err)
	}
	if data, err := mdsync.ReadText(link); err != nil || len(data) != 1_000_000 {
		t.Errorf("%d bytes, %v", len(data), err)
	}
}
