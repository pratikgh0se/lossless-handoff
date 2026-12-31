package cli

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// snapshot is each name under dir with its mode, size, time and content hash.
// The -wal and -shm files of SQLite do not count.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	seen := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if os.IsNotExist(err) && path == dir {
			return nil
		}
		if err != nil || strings.HasSuffix(path, "-wal") || strings.HasSuffix(path, "-shm") {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		var data []byte
		if !d.IsDir() {
			if data, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		seen[path] = fmt.Sprintf("%v %d %d %x", info.Mode(), info.Size(), info.ModTime().UnixNano(), sha256.Sum256(data))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return seen
}

// waitingHome is a home with a store, a waiting spool file, a claim older than
// 30 s with no applied write, and a pending question q1.
func waitingHome(t *testing.T) string {
	t.Helper()
	home, _ := mdFixture(t)
	mdExec(t, home, `INSERT INTO consumed (source_id, command, target, ts, state, claim)
		VALUES ('s1', 'answer', '*', '2026-12-02T09:00:00.000Z', 'claimed', '01HALFDONE')`)
	abExec(t, home, `INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at)
		VALUES ('q1', '0123abcd', 'AB-D1', '[]', 0, 'Keep it?', '["Yes","No"]', 'pending', 'then')`)
	records := []store.Record{{Type: "compact_marks", Payload: map[string]any{"sid": "s", "ts": "2026-12-02T09:00:00.000Z", "uuids": []any{"u1"}}}}
	if err := store.WriteSpool(home, records, (&app{}).now); err != nil {
		t.Fatal(err)
	}
	return home
}

// writeOpenWork reports the spool files and the claimed rows of a home.
func writeOpenWork(t *testing.T, home string) string {
	t.Helper()
	spool := snapshot(t, filepath.Join(home, "spool"))
	delete(spool, filepath.Join(home, "spool")) // the folder itself
	rows, err := query(store.Path(home, "common"), "SELECT claim FROM consumed WHERE state = 'claimed'")
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(spool, rows)
}

func TestR_pa_18_StatuslineWritesNothing(t *testing.T) {
	for name, setup := range map[string]func(*testing.T) string{
		"no home": func(t *testing.T) string {
			home := filepath.Join(t.TempDir(), "pa")
			t.Setenv("PA_HOME", home)
			return home
		},
		"empty home": func(t *testing.T) string {
			home := t.TempDir()
			t.Setenv("PA_HOME", home)
			return home
		},
		"waiting work and wrong modes": func(t *testing.T) string {
			home := waitingHome(t)
			for path, mode := range map[string]os.FileMode{store.Path(home, "common"): 0o644,
				filepath.Join(home, "stores"): 0o755, filepath.Join(home, "config.json"): 0o644} {
				if err := os.Chmod(path, mode); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PA_SCRATCH_ROOTS", t.TempDir()) // PA_NOW is now one to ignore and log
			return home
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := setup(t)
			before := snapshot(t, home)
			var errs strings.Builder
			code := Run([]string{"statusline"}, io.Discard, &errs)
			if code != exitUsage || !strings.HasPrefix(errs.String(), "pa: usage: pa ") {
				t.Errorf("exit %d %q", code, errs.String())
			}
			if after := snapshot(t, home); !maps.Equal(before, after) {
				t.Errorf("home changed:\nbefore %v\nafter  %v", before, after)
			}
		})
	}
}

func TestR_pa_18_ReadCommandsReplayAndRecoverNothing(t *testing.T) {
	home := waitingHome(t)
	before := writeOpenWork(t, home)
	for _, args := range [][]string{{"list", "--project", "AB"}, {"show", "AB-D1"}, {"ask", "q1"}} {
		mdRun(t, args...)
		if after := writeOpenWork(t, home); after != before {
			t.Fatalf("pa %v: before %s, after %s", args, before, after)
		}
	}
	// The same home has work that a write process takes.
	mdRun(t, "nightly", "--no-backup")
	if after := writeOpenWork(t, home); after != "map[] []" {
		t.Fatalf("the fixture has no live work: %s", after)
	}
}
