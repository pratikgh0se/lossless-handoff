package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

// pgApp is an app over a PA_HOME with two store files, two night sets and other
// files in both folders.
func pgApp(t *testing.T) *app {
	t.Helper()
	a := &app{home: t.TempDir(), now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	for name, text := range map[string]string{
		"stores/common.db": "a", "stores/common.db-wal": "b", "stores/p.db": "c", "stores/note.txt": "stays",
		"backups/20261130T030000Z/common.db": "d", "backups/20261201T030000Z/common.db": "e",
		"backups/settings-20261129T030000Z.json": "stays",
	} {
		path := filepath.Join(a.home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		s9Write(t, path, text)
	}
	return a
}

// pgFiles lists the files under PA_HOME by their relative path, without the lock.
func pgFiles(t *testing.T, a *app) []string {
	t.Helper()
	var out []string
	for path, text := range swTree(t, a.home) {
		rel, err := filepath.Rel(a.home, path)
		if err != nil {
			t.Fatal(err)
		}
		if text != "dir" && filepath.Base(rel) != ".lock" {
			out = append(out, rel)
		}
	}
	slices.Sort(out)
	return out
}

func TestR_pa_170_PurgeMovesTheSetsAndDeletesOnlyTheStores(t *testing.T) {
	a := pgApp(t)
	if sets, err := nightSets(filepath.Join(a.home, "backups")); err != nil || len(sets) != 2 {
		t.Fatalf("not the case of this test: %v %v", sets, err)
	}
	if err := a.purgeStores(); err != nil {
		t.Fatal(err)
	}
	want := []string{"backups/purged-20261202T100000Z/20261130T030000Z/common.db",
		"backups/purged-20261202T100000Z/20261201T030000Z/common.db",
		"backups/settings-20261129T030000Z.json", "stores/note.txt"}
	if got := pgFiles(t, a); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	if _, err := os.Stat(filepath.Join(a.home, "stores", "common.db-wal")); !os.IsNotExist(err) {
		t.Fatalf("the wal file stays: %v", err)
	}
	// The moved folder is no night set, and a second run has nothing to do.
	if sets, err := nightSets(filepath.Join(a.home, "backups")); err != nil || len(sets) != 0 {
		t.Fatalf("%v %v", sets, err)
	}
	if err := a.purgeStores(); err != nil || !reflect.DeepEqual(pgFiles(t, a), want) {
		t.Fatalf("%v %v", err, pgFiles(t, a))
	}
}

func TestR_pa_170_PurgeFollowsNoLink(t *testing.T) {
	for name, other := range map[string]string{"stores": "backups", "backups": "stores"} {
		t.Run(name, func(t *testing.T) {
			a := pgApp(t)
			dir, real := filepath.Join(a.home, name), filepath.Join(t.TempDir(), "real")
			other := filepath.Join(a.home, other)
			if err := os.Rename(dir, real); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, dir); err != nil {
				t.Fatal(err)
			}
			before := swTree(t, real, other)
			if err := a.purgeStores(); err == nil {
				t.Fatal("no error")
			}
			if !reflect.DeepEqual(swTree(t, real, other), before) {
				t.Fatal("something changed")
			}
		})
	}
}

// A folder of the same second holds the sets of another purge. Without a place
// for the night sets, no store file may go.
func TestR_pa_170_PurgeDeletesNothingWhenTheSetsCannotMove(t *testing.T) {
	a := pgApp(t)
	old := filepath.Join(a.home, "backups", "purged-20261202T100000Z")
	if err := os.Mkdir(old, 0o700); err != nil {
		t.Fatal(err)
	}
	s9Write(t, filepath.Join(old, "other.db"), "other")
	before := pgFiles(t, a)
	if err := a.purgeStores(); err == nil {
		t.Fatal("no error")
	}
	if got := pgFiles(t, a); !reflect.DeepEqual(got, before) {
		t.Fatalf("%v, before %v", got, before)
	}
}
