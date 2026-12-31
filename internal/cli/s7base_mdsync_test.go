package cli

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/mdsync"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// mdFixture is a live PA_HOME with a project AB that has one critical rule.
func mdFixture(t *testing.T) (home, root string) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, root = filepath.Join(dir, "pa"), filepath.Join(dir, "repo")
	for k, v := range map[string]string{"HOME": dir, "PA_HOME": home, "PA_CLAUDE_HOME": filepath.Join(dir, "claude"),
		"PA_SCRATCH_ROOTS": dir, "PA_NOW": "2026-12-02T10:00:00Z"} {
		t.Setenv(k, v)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	mdRun(t, "list", "--project", "ALL")
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"mode":"live"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := store.Project{ID: 2, Prefix: "AB", Name: "ab", Key: "ab"}
	db, err := store.OpenProject(home, p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, trust,
		origin, created_at, changed_at, changed_chain, content_hash) VALUES ('AB-D1', 2, 1, 'rule', 'run the tests',
		'run tests', 0, 'critical', 'active', 'owner', 'pa_save', 'then', 'then', 'c', 'h')`); err != nil {
		t.Fatal(err)
	}
	mdExec(t, home, `INSERT INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (2, ?, 'AB', 'ab', 'ab', 'then')`, root)
	return home, root
}

func mdRun(t *testing.T, args ...string) {
	t.Helper()
	var errs strings.Builder
	if code := Run(args, io.Discard, &errs); code != 0 {
		t.Fatalf("pa %v: exit %d %s", args, code, errs.String())
	}
}

func mdExec(t *testing.T, home, query string, args ...any) {
	t.Helper()
	db, err := store.OpenWrite(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

// mdState is the state of the md_files row of AB, "" with no row.
func mdState(t *testing.T, home string) string {
	t.Helper()
	db, err := store.OpenRead(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, state, err := mdRow(db, 2)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// After the nightly run, the file has one marked line: the line of the one
// critical entry of its store.
func TestI6_MdSectionHasOneMarkedLineForTheEntry(t *testing.T) {
	_, root := mdFixture(t)
	mdRun(t, "nightly", "--no-backup")
	data, err := os.ReadFile(filepath.Join(root, localMD))
	if err != nil || strings.Count(string(data), "<!-- pa:") != 1 || !strings.Contains(string(data), "- run the tests <!-- pa:AB-D1 -->") {
		t.Fatalf("%q %v", data, err)
	}
}

// A lost store file must not take the rules out of the md file.
func TestI6_MdSectionStaysWithNoStoreFile(t *testing.T) {
	home, root := mdFixture(t)
	mdRun(t, "nightly", "--no-backup")
	md := filepath.Join(root, localMD)
	before, err := os.ReadFile(md)
	if err != nil {
		t.Fatal(err)
	}
	for _, end := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(store.Path(home, "ab") + end); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	mdRun(t, "nightly", "--no-backup")
	if after, err := os.ReadFile(md); err != nil || string(after) != string(before) {
		t.Fatalf("%q %v", after, err)
	}
}

// Probe C24: the file is CLAUDE.local.md, and a repo with an AGENTS.md and no
// CLAUDE file gets none.
func TestC24_MdAgentsFileIsNotShadowed(t *testing.T) {
	home, root := mdFixture(t)
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mdRun(t, "nightly", "--no-backup")
	if _, err := os.Lstat(filepath.Join(root, localMD)); !os.IsNotExist(err) || mdState(t, home) != "" {
		t.Fatalf("project file made: %v, row %q", err, mdState(t, home))
	}
}

func TestSEC5_2_MdStartReadsThePathOfTheRow(t *testing.T) {
	home, root := mdFixture(t)
	mdRun(t, "nightly", "--no-backup")
	a := &app{home: home}
	projects := []scoped{{id: 2, root: root}}
	loaded, err := a.mdLoaded(projects, root)
	if err != nil || !loaded[2].holds(startEntry{id: "AB-D1", text: "run the tests"}) {
		t.Fatalf("mdLoaded = %v, %v", loaded, err)
	}
	mdExec(t, home, "DELETE FROM md_files")
	if loaded, err = a.mdLoaded(projects, root); err != nil || len(loaded) != 0 {
		t.Fatalf("with no row: %v, %v", loaded, err)
	}
}

func TestSEC4_7_MdSaveCheckReadsOnlyTheRowPath(t *testing.T) {
	p := projectInfo{root: "/r", mdPath: "/r/CLAUDE.local.md"}
	if got := mdFiles("/h", p, false); len(got) != 2 || got[1] != p.mdPath {
		t.Errorf("with a row: %v", got)
	}
	p.mdPath = ""
	if got := mdFiles("/h", p, false); len(got) != 3 {
		t.Errorf("with no row: %v", got)
	}
}

func TestSEC4_2_MdReservedTextGetsNoLine(t *testing.T) {
	home, root := mdFixture(t)
	db, err := store.OpenWrite(store.Path(home, "ab"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE entries SET text = 'a <!-- plot-armor:end -->'"); err != nil {
		t.Fatal(err)
	}
	mdRun(t, "nightly", "--no-backup")
	data, err := os.ReadFile(filepath.Join(root, localMD))
	if err != nil || strings.Count(string(data), "plot-armor:end") != 1 || mdState(t, home) != "ok" {
		t.Fatalf("%q %v", data, err)
	}
}

// The scratch guard also holds when PA_HOME is itself the scratch root.
func TestSEC10_4_MdScratchGuard(t *testing.T) {
	home, root := mdFixture(t)
	t.Setenv("PA_SCRATCH_ROOTS", home)
	mdRun(t, "nightly", "--no-backup")
	if _, err := os.Lstat(filepath.Join(root, localMD)); !os.IsNotExist(err) || mdState(t, home) != scratchGuard {
		t.Fatalf("project file: %v, row %q", err, mdState(t, home))
	}
}

// S7-M6: text that names plot-armor is no marker line.
func TestSEC10_4_MdNoMarkerNoEntryStaysUntouched(t *testing.T) {
	home, _ := mdFixture(t)
	claude := os.Getenv("PA_CLAUDE_HOME")
	path := filepath.Join(claude, "CLAUDE.md")
	const in = "note: the plot-armor: tool is described here\n"
	if err := errors.Join(os.MkdirAll(claude, 0o700), os.WriteFile(path, []byte(in), 0o600)); err != nil {
		t.Fatal(err)
	}
	mdRun(t, "nightly", "--no-backup")
	if got, err := os.ReadFile(path); err != nil || string(got) != in {
		t.Errorf("user file = %q, %v", got, err)
	}
	if got, err := filepath.Glob(filepath.Join(home, "backups", "claude-md-common-*")); err != nil || len(got) != 0 {
		t.Errorf("backups %v, %v", got, err)
	}
	db, err := store.OpenRead(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got, state, err := mdRow(db, 1); err != nil || got != "" {
		t.Errorf("row %q %q, %v", got, state, err)
	}
}

// The error of one target does not stop the targets after it.
func TestSEC10_4_MdErrorOfOneTargetKeepsTheOthers(t *testing.T) {
	home, root := mdFixture(t)
	next := root + "2"
	if err := os.MkdirAll(next, 0o700); err != nil {
		t.Fatal(err)
	}
	mdExec(t, home, `INSERT INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (3, ?, 'CD', 'cd', 'cd', 'then')`, next)
	db, err := store.OpenProject(home, store.Project{ID: 3, Key: "cd", Prefix: "CD"})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := os.WriteFile(filepath.Join(next, localMD), []byte(mdsync.Begin+"\n"+mdsync.End+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A folder in the place of the lock file makes the sync of AB fail.
	lock := fmt.Sprintf("md-%x.lock", sha256.Sum256([]byte(filepath.Join(root, localMD))))
	if err := os.MkdirAll(filepath.Join(home, "tmp", lock), 0o700); err != nil {
		t.Fatal(err)
	}
	var errs strings.Builder
	if code := Run([]string{"nightly", "--no-backup"}, io.Discard, &errs); code == 0 || !strings.Contains(errs.String(), lock) {
		t.Errorf("exit %d %q", code, errs.String())
	}
	if data, err := os.ReadFile(filepath.Join(next, localMD)); err != nil || !strings.Contains(string(data), "## Plot Armor") {
		t.Errorf("the target after the error: %q, %v", data, err)
	}
}

// md sync writes no exclude line through a link.
func TestSEC10_4_MdExcludeFollowsNoLink(t *testing.T) {
	for _, link := range []string{".git", ".git/info", ".git/info/exclude"} {
		t.Run(link, func(t *testing.T) {
			home, root := mdFixture(t)
			outside := filepath.Join(filepath.Dir(root), "outside")
			// The tree of a .git folder, outside the repo.
			exclude := filepath.Join(outside, ".git", "info", "exclude")
			path := filepath.Join(root, filepath.FromSlash(link))
			if err := errors.Join(os.MkdirAll(filepath.Dir(exclude), 0o700), os.WriteFile(exclude, []byte("keep\n"), 0o600),
				os.MkdirAll(filepath.Dir(path), 0o700), os.Symlink(filepath.Join(outside, filepath.FromSlash(link)), path)); err != nil {
				t.Fatal(err)
			}
			mdRun(t, "nightly", "--no-backup")
			if got, err := os.ReadFile(exclude); err != nil || string(got) != "keep\n" {
				t.Errorf("exclude = %q, %v", got, err)
			}
			if mdState(t, home) != "write_failed" {
				t.Errorf("state %q", mdState(t, home))
			}
		})
	}
}
