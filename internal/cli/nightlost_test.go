package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// lostHome is nightHome after one good run, with 13 older sets, so that the next
// good run removes one set. The row "late" is old enough to be purged.
func lostHome(t *testing.T) string {
	t.Helper()
	t.Setenv("PA_NO_LAUNCHD", "1")
	t.Setenv("PA_NO_SPAWN", "1")
	home := nightHome(t)
	mdRun(t, "nightly")
	for n := range setsKept - 1 {
		if err := os.MkdirAll(filepath.Join(home, "backups", "202611"+strconv.Itoa(10+n)+"T100000Z"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	lateRow(t, home)
	return home
}

func lateRow(t *testing.T, home string) {
	t.Helper()
	mdExec(t, home, `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, text_sha, ts)
		VALUES ('late', 's', 'c', 'typed', 'late words', 'h', '2026-10-01T00:00:00.000Z')`)
}

func lateWords(t *testing.T, home string) any {
	t.Helper()
	return f28Rows(t, store.Path(home, "common"), "SELECT words FROM owner_inputs WHERE source_id = 'late'")[0]["words"]
}

func removeStore(t *testing.T, home, key string) {
	t.Helper()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(store.Path(home, key) + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
}

func makeAgain(t *testing.T, home string) {
	t.Helper()
	db, err := store.OpenProject(home, store.Project{ID: 2, Prefix: "AB", Name: "ab", Key: "ab"})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
}

func putBack(t *testing.T, home, key string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "backups", nightTS, key+".db"))
	if err != nil {
		t.Fatal(err)
	}
	removeStore(t, home, key)
	if err := os.WriteFile(store.Path(home, key), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// nightNames are the night sets; backups/ also holds other copies.
func nightNames(t *testing.T, home string) []string {
	t.Helper()
	return slices.DeleteFunc(backupNames(t, home), func(name string) bool { return !setName.MatchString(name) })
}

// refused runs the night job and expects the lost file: a new set, no removed
// set and the late words still there.
func refused(t *testing.T, home, file string) {
	t.Helper()
	before := nightNames(t, home)
	var errs strings.Builder
	code := Run([]string{"nightly"}, io.Discard, &errs)
	want := "the store file " + file + " is lost: put it back from backups/" + nightTS + ","
	if code == 0 || !strings.Contains(errs.String(), want) {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	after := nightNames(t, home)
	for _, name := range before {
		if !slices.Contains(after, name) {
			t.Errorf("set %s was removed", name)
		}
	}
	if len(after) != len(before)+1 {
		t.Errorf("sets %v", after)
	}
	if got := lateWords(t, home); got != "late words" {
		t.Errorf("late words: %q", got)
	}
	if len(sweepLines(t, home, "error")) == 0 {
		t.Error("no error line")
	}
}

// passed runs the night job and expects the removal of old sets and the purge.
func passed(t *testing.T, home string) {
	t.Helper()
	if len(f28Rows(t, store.Path(home, "common"), "SELECT 1 FROM owner_inputs WHERE source_id = 'late'")) == 0 {
		lateRow(t, home)
	}
	mdRun(t, "nightly")
	if got := len(nightNames(t, home)); got > setsKept {
		t.Errorf("%d sets", got)
	}
	if got := lateWords(t, home); got != "" {
		t.Errorf("late words: %q", got)
	}
}

func TestR_pa_193_ALostProjectFileStopsRemovalAndPurge(t *testing.T) {
	home := lostHome(t)
	removeStore(t, home, "ab")
	refused(t, home, "ab.db")
	refused(t, home, "ab.db") // also the next night
	putBack(t, home, "ab")
	passed(t, home)
}

func TestR_pa_193_ALostCommonFileStopsRemovalAndPurge(t *testing.T) {
	home := lostHome(t)
	removeStore(t, home, "common") // the run makes it again, with a later made_at
	var errs strings.Builder
	if code := Run([]string{"nightly"}, io.Discard, &errs); code == 0 || !strings.Contains(errs.String(), "common.db is lost") {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	lateRow(t, home)
	refused(t, home, "common.db")
}

// The set of the run in between holds the file that was made again. It is not a
// lost file when the old one is back.
func TestR_pa_193_ASetThatCannotBeReadStopsRemovalAndPurge(t *testing.T) {
	home := lostHome(t)
	set := filepath.Join(home, "backups", nightTS)
	if err := os.Chmod(set, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(set, 0o700) })
	before := nightNames(t, home)
	var errs strings.Builder
	if code := Run([]string{"nightly"}, io.Discard, &errs); code == 0 || !strings.Contains(errs.String(), nightTS+": permission denied") {
		t.Errorf("exit %d: %s", code, errs.String())
	}
	if after := nightNames(t, home); len(after) != len(before)+1 {
		t.Errorf("sets %v", after)
	}
	if got := lateWords(t, home); got != "late words" {
		t.Errorf("late words: %q", got)
	}
	if err := os.Chmod(set, 0o700); err != nil {
		t.Fatal(err)
	}
	passed(t, home)
}

func TestR_pa_193_AFileMadeAgainIsLostUntilItIsPutBack(t *testing.T) {
	home := lostHome(t)
	removeStore(t, home, "ab")
	makeAgain(t, home)
	refused(t, home, "ab.db")
	putBack(t, home, "ab")
	passed(t, home)
}

func TestR_pa_193_MovedSetsAndNewStoreFilesGiveNoError(t *testing.T) {
	home := lostHome(t)
	moved := filepath.Join(home, "backups", "purged-"+nightTS)
	if err := os.MkdirAll(moved, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(home, "backups", nightTS), filepath.Join(moved, nightTS)); err != nil {
		t.Fatal(err)
	}
	removeStore(t, home, "ab")
	makeAgain(t, home)
	passed(t, home)
	if _, err := os.Stat(filepath.Join(moved, nightTS, "ab.db")); err != nil {
		t.Error("the moved set is gone", err)
	}
}

func TestR_pa_193_AFileWithNoMadeAtCountsAsOlder(t *testing.T) {
	for name, c := range map[string]struct{ set, stores, lost bool }{
		// set, stores: the made_at row is taken out there.
		"both none":     {true, true, false},
		"none in store": {false, true, false},
		"none in set":   {true, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			home := lostHome(t)
			drop := func(path string) {
				db, err := store.OpenWrite(path)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				if _, err := db.Exec("DELETE FROM meta WHERE k = 'made_at'"); err != nil {
					t.Fatal(err)
				}
			}
			if c.set {
				drop(filepath.Join(home, "backups", nightTS, "ab.db"))
			}
			if c.stores {
				drop(store.Path(home, "ab"))
			}
			if c.lost {
				refused(t, home, "ab.db")
			} else {
				passed(t, home)
			}
		})
	}
}

func TestR_pa_193_EachStoreFileHoldsWhenItWasMade(t *testing.T) {
	home := nightHome(t)
	for _, key := range []string{"common", "ab"} {
		at, err := madeAt(store.Path(home, key))
		if err != nil || at == "" || strings.HasPrefix(at, "2026-12-02T10:00:00") { // not PA_NOW
			t.Errorf("%s: made_at %q %v", key, at, err)
		}
	}
}
