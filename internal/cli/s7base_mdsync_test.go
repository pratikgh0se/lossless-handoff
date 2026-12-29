package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

// The nightly run writes the section and no secret comes from anywhere else.
func TestI6_MdSectionHoldsOnlyTheEntry(t *testing.T) {
	_, root := mdFixture(t)
	mdRun(t, "nightly", "--no-backup")
	data, err := os.ReadFile(filepath.Join(root, localMD))
	if err != nil || strings.Count(string(data), "<!-- pa:") != 1 || !strings.Contains(string(data), "- run the tests <!-- pa:AB-D1 -->") {
		t.Fatalf("%q %v", data, err)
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
