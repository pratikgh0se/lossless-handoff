package cli

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// At PA_NOW of mdFixture, the row "edge" is exactly 30 days old.
const nightTS = "20261202T100000Z"

// nightHome is mdFixture with one owner input and one mark on each side of 30 days.
func nightHome(t *testing.T) string {
	t.Helper()
	home, _ := mdFixture(t)
	for id, ts := range map[string]string{"old": "2026-11-02T09:59:59.999Z", "edge": "2026-11-02T10:00:00.000Z"} {
		mdExec(t, home, `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, text_sha, ts)
			VALUES (?, 's', 'c', 'typed', 'owner words', 'h', ?)`, id, ts)
		mdExec(t, home, "INSERT INTO compact_marks (uuid, sid, ts) VALUES (?, 's', ?)", id, ts)
	}
	return home
}

func nightWords(t *testing.T, db string) string {
	t.Helper()
	var out []string
	for _, r := range f28Rows(t, db, "SELECT source_id, words FROM owner_inputs ORDER BY source_id") {
		out = append(out, fmt.Sprintf("%s=%s", r["source_id"], r["words"]))
	}
	for _, r := range f28Rows(t, db, "SELECT uuid FROM compact_marks ORDER BY uuid") {
		out = append(out, fmt.Sprint("mark ", r["uuid"]))
	}
	return strings.Join(out, ",")
}

const (
	nightAll    = "edge=owner words,old=owner words,mark edge,mark old"
	nightPurged = "edge=owner words,old=,mark edge"
)

// backupNames are the names in PA_HOME/backups.
func backupNames(t *testing.T, home string) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(home, "backups"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// damage makes the backup fail: a store file that the run has listed is no
// database when the copy starts.
func damage(t *testing.T, home string) {
	t.Helper()
	if err := os.WriteFile(store.Path(home, "zz"), []byte(strings.Repeat("not a database ", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// nightApp is the app of a run that has read the store files already.
func nightApp(t *testing.T, home string) *app {
	t.Helper()
	files, err := store.Files(home, func(string, map[string]any) {})
	if err != nil {
		t.Fatal(err)
	}
	a := &app{home: home, files: files, stdout: io.Discard, logEvent: func(string, map[string]any) {}}
	a.now, _ = paths.Now(home) // PA_NOW
	return a
}

func TestR_pa_139_NoFlagRunsAndAStepErrorDoesNotStopTheRun(t *testing.T) {
	home := nightHome(t)
	mdRun(t, "nightly")
	// A folder in the place of the lock file makes md sync of AB fail.
	root := filepath.Join(filepath.Dir(home), "repo")
	lock := filepath.Join(home, "tmp", fmt.Sprintf("md-%x.lock", sha256.Sum256([]byte(filepath.Join(root, localMD)))))
	if err := errors.Join(os.RemoveAll(lock), os.MkdirAll(lock, 0o700)); err != nil {
		t.Fatal(err)
	}
	mdExec(t, home, "UPDATE owner_inputs SET words = 'owner words'")
	var errs strings.Builder
	code := Run([]string{"nightly"}, io.Discard, &errs)
	logged := sweepLines(t, home, "error")
	if code == 0 || len(logged) == 0 || logged[0]["step"] != "md_sync" {
		t.Fatalf("exit %d, %q, log %v", code, errs.String(), logged)
	}
	if got := len(backupNames(t, home)); got != 2 {
		t.Errorf("%d sets after the step with the error", got)
	}
	if got := nightWords(t, store.Path(home, "common")); got != "edge=owner words,old=,mark edge" {
		t.Errorf("after the error: %s", got)
	}
}

func TestR_pa_140_SetOfEveryStoreThenPurge(t *testing.T) {
	home := nightHome(t)
	mdRun(t, "nightly")
	set := filepath.Join(home, "backups", nightTS)
	for _, key := range []string{"common", "ab"} {
		info, err := os.Stat(filepath.Join(set, key+".db"))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", key, info, err)
		}
	}
	for _, dir := range []string{set, filepath.Dir(set)} {
		if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v %v", dir, info, err)
		}
	}
	if got := nightWords(t, filepath.Join(set, "common.db")); got != nightAll {
		t.Errorf("copy: %s", got)
	}
	if got := nightWords(t, store.Path(home, "common")); got != nightPurged {
		t.Errorf("store: %s", got)
	}
}

func TestR_pa_140_NoBackupPurgesNothing(t *testing.T) {
	home := nightHome(t)
	mdRun(t, "nightly", "--no-backup")
	if got := nightWords(t, store.Path(home, "common")); got != nightAll {
		t.Errorf("store: %s", got)
	}
	if got := backupNames(t, home); len(got) != 0 {
		t.Errorf("sets %v", got)
	}
}

func TestR_pa_140_FailedBackupPurgesAndPushesOutNothing(t *testing.T) {
	home := nightHome(t)
	var want []string
	for n := 10; n < 24; n++ {
		want = append(want, fmt.Sprintf("202611%dT100000Z", n))
		if err := os.MkdirAll(filepath.Join(home, "backups", want[len(want)-1]), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	a := nightApp(t, home)
	damage(t, home)
	if err := a.nightly(nil); err == nil || !strings.Contains(err.Error(), "backup: ") {
		t.Fatalf("error %v", err)
	}
	if got := nightWords(t, store.Path(home, "common")); got != nightAll {
		t.Errorf("store: %s", got)
	}
	if got := backupNames(t, home); !slices.Equal(got, want) {
		t.Errorf("sets %v", got)
	}
}

func TestR_pa_140_KeepsFourteenSets(t *testing.T) {
	home := nightHome(t)
	dir := filepath.Join(home, "backups")
	others := []string{"pre-import-20260101T000000Z", "upgrade-20260101T000000Z"}
	var sets []string
	for n := 10; n < 23; n++ {
		sets = append(sets, fmt.Sprintf("202611%dT100000Z", n))
	}
	for _, name := range append(slices.Concat(sets, others), partial+"dead") {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	mdRun(t, "nightly") // the 14th set
	want := slices.Concat(sets, []string{nightTS}, others)
	if got := backupNames(t, home); !slices.Equal(got, want) {
		t.Errorf("14 sets: %v", got)
	}
	mdRun(t, "nightly") // the 15th, in the same second
	want = slices.Concat(sets[1:], []string{nightTS, nightTS + "-2"}, others)
	if got := backupNames(t, home); !slices.Equal(got, want) {
		t.Errorf("15 sets: %v", got)
	}
}

// A store that was cut to nothing is in the older sets only: they stay, and the
// owner words stay too.
func TestR_pa_140_StoreWithNoSchemaRemovesNothing(t *testing.T) {
	home := nightHome(t)
	for n := range setsKept {
		if err := os.MkdirAll(filepath.Join(home, "backups", fmt.Sprintf("202611%02dT100000Z", n+1)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "stores", "cut.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := nightApp(t, home).nightly(nil); err == nil || !strings.Contains(err.Error(), "cut.db holds no schema") {
		t.Fatal(err)
	}
	names := backupNames(t, home)
	if len(names) != setsKept+1 || !slices.Contains(names, nightTS) {
		t.Error(names)
	}
	if got := nightWords(t, store.Path(home, "common")); got != nightAll {
		t.Error(got)
	}
}
