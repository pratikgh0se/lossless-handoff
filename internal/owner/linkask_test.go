package owner

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// linkDirs makes a parent folder with the repos a and b and the plain folder
// docs, and a repo outside it.
func linkDirs(t *testing.T) (cwd, outside string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cwd, outside = root+"/code", root+"/out"
	for _, repo := range []string{cwd + "/a", cwd + "/b", outside} {
		gitRun(t, "init", "-q", repo)
	}
	if err := os.MkdirAll(cwd+"/docs", 0o700); err != nil {
		t.Fatal(err)
	}
	return cwd, outside
}

func gitRun(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// toolLine is an assistant record with one tool use.
func toolLine(id, name, key, value string) string {
	line, _ := json.Marshal(map[string]any{"type": "assistant", "uuid": id, "timestamp": "2026-12-02T10:00:00.000Z",
		"message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": id, "name": name,
			"input": map[string]string{key: value}}}}})
	return string(line)
}

// reads are n Read lines of a file of dir.
func reads(prefix string, n int, dir string) (out []string) {
	for i := range n {
		out = append(out, toolLine(fmt.Sprintf("%s%d", prefix, i), "Read", "file_path", dir+"/f.go"))
	}
	return out
}

// linkScan scans chain "s" of a store whose transcript holds lines and gives the
// roots of the projects that it asked for.
func linkScan(t *testing.T, home string, whole bool) (roots []string) {
	t.Helper()
	s := Scanner{Home: home, Now: now, Whole: whole, Log: func(string, map[string]any) {},
		Ask: func(_ *sql.Tx, chain string, p store.Project) error {
			roots = append(roots, chain+" "+p.Root)
			return nil
		}}
	if err := s.Scan("s"); err != nil {
		t.Fatal(err)
	}
	return roots
}

func linkHome(t *testing.T, cwd string, lines ...string) string {
	t.Helper()
	home := setup(t, 1, lines...)
	run(t, home, "UPDATE sessions SET cwd = ?", cwd)
	return home
}

func TestR_pa_5_Thresholds(t *testing.T) {
	cwd, _ := linkDirs(t)
	for name, c := range map[string]struct {
		a, b, docs int
		ask        bool
	}{
		"nine counted":              {9, 0, 5, false},
		"ten counted":               {10, 0, 0, true},
		"sixty percent":             {6, 4, 0, true},
		"under sixty percent":       {11, 9, 0, false},
		"share of the counted uses": {6, 4, 10, true},
	} {
		lines := slices.Concat(reads("d", c.docs, cwd+"/docs"), reads("a", c.a, cwd+"/a"), reads("b", c.b, cwd+"/b"))
		home := linkHome(t, cwd, lines...)
		got := linkScan(t, home, true)
		if c.ask != (len(got) == 1) || c.ask && got[0] != "s "+cwd+"/a" {
			t.Errorf("%s: asked %v", name, got)
		}
		if want := map[bool]string{true: "2", false: "1"}[c.ask]; get(t, home, "SELECT count(*) FROM projects") != want {
			t.Errorf("%s: project rows", name)
		}
	}
}

func TestR_pa_60_LastTwentyUses(t *testing.T) {
	cwd, _ := linkDirs(t)
	// 30 uses of a, then 12 of b: the last 20 hold 8 of a and 12 of b.
	home := linkHome(t, cwd, append(reads("a", 30, cwd+"/a"), reads("b", 12, cwd+"/b")...)...)
	if got := linkScan(t, home, true); len(got) != 1 || got[0] != "s "+cwd+"/b" {
		t.Fatal(got)
	}
	// Uses of no repo take places of the 20.
	home = linkHome(t, cwd, append(reads("a", 30, cwd+"/a"), reads("d", 11, cwd+"/docs")...)...)
	if got := linkScan(t, home, true); got != nil {
		t.Fatal(got)
	}
}

// A later scan job reads back before its cursor: no count is kept.
func TestR_pa_60_ReadsBackBeforeTheCursor(t *testing.T) {
	cwd, _ := linkDirs(t)
	home := linkHome(t, cwd, reads("a", 6, cwd+"/a")...)
	if got := linkScan(t, home, true); got != nil {
		t.Fatal(got)
	}
	appendLines(t, home+"/projects/p/s.jsonl", reads("n", 4, cwd+"/a"))
	if got := linkScan(t, home, true); len(got) != 1 {
		t.Fatal(got)
	}
	// Uses more than 2 MB before the cursor are not read.
	home = linkHome(t, cwd, append(reads("a", 10, cwd+"/a"), `{"type":"x","pad":"`+strings.Repeat("p", linkBack)+`"}`)...)
	if got := linkScan(t, home, true); got != nil {
		t.Fatal(got)
	}
}

func appendLines(t *testing.T, path string, lines []string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		t.Fatal(err)
	}
}

func TestR_pa_60_NoSubagentUseAndNoRepeatedRecord(t *testing.T) {
	cwd, _ := linkDirs(t)
	var side []string
	for _, l := range reads("s", 10, cwd+"/a") {
		side = append(side, strings.Replace(l, `{`, `{"isSidechain":true,`, 1))
	}
	home := linkHome(t, cwd, append(side, reads("a", 6, cwd+"/a")...)...)
	sub := home + "/projects/p/s/subagents"
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sub+"/agent-x.jsonl", []byte(strings.Join(reads("g", 10, cwd+"/a"), "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A second session of the chain repeats the records of the first.
	next := home + "/projects/p/t.jsonl"
	if err := os.WriteFile(next, []byte(strings.Join(reads("a", 6, cwd+"/a"), "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, home, "INSERT INTO sessions (sid, chain, transcript, cwd, started_at) VALUES ('t', 's', ?, ?, 'y')", next, cwd)
	if got := linkScan(t, home, true); got != nil {
		t.Fatal(got)
	}
	appendLines(t, next, reads("n", 4, cwd+"/a"))
	if got := linkScan(t, home, true); len(got) != 1 {
		t.Fatal(got)
	}
}

func TestR_pa_60_Tools(t *testing.T) {
	cwd, _ := linkDirs(t)
	var lines []string
	for i, u := range [][3]string{
		{"Read", "file_path", cwd + "/a/f"}, {"Edit", "file_path", "a/f"}, {"Write", "file_path", cwd + "/a/new/deep/f"},
		{"NotebookEdit", "file_path", cwd + "/a/n.ipynb"}, {"NotebookEdit", "notebook_path", cwd + "/a/n.ipynb"},
		{"Bash", "command", "cd a && ls"}, {"Bash", "command", "git -C " + cwd + "/a status"},
		{"Bash", "command", `cd "a" 2>/dev/null; true`}, {"Bash", "command", "cd -P -- 'a'"},
		{"Bash", "command", "X=1 git -C a log | head"},
		// None of these is a file use.
		{"Grep", "file_path", cwd + "/b/f"}, {"Glob", "path", cwd + "/b"}, {"Bash", "command", "ls " + cwd + "/b"},
		{"Bash", "command", "echo cd b"}, {"Bash", "command", "# cd b"}, {"Bash", "command", "cat <<EOF\ncd b\nEOF"},
		{"Bash", "command", `echo "x; cd b"`},
	} {
		lines = append(lines, toolLine(fmt.Sprint("t", i), u[0], u[1], u[2]))
	}
	home := linkHome(t, cwd, lines...)
	if got := linkScan(t, home, true); len(got) != 1 || got[0] != "s "+cwd+"/a" {
		t.Fatal(got)
	}
	s := []use{}
	seen := map[string]bool{}
	for _, l := range lines {
		r, _ := parse([]byte(l))
		s = addUses(s, seen, r, cwd)
	}
	if len(s) != 10 {
		t.Fatal(len(s), s)
	}
}

func TestR_pa_60_ShellPaths(t *testing.T) {
	t.Setenv("HOME", "/h")
	for in, want := range map[string]string{
		"cd /x/y && git -C z status": "/x/y z",
		"(cd a); cd b\ncd c":         "a b c",
		`cd My\ Dir`:                 "My Dir",
		"cd ~/r":                     "/h/r",
		`cd "~/r"`:                   "~/r",
		"cd \\\n a":                  "a",
		// Nothing is expanded.
		"cd $HOME/r":           "",
		`cd "${D}/r"`:          "",
		"git -C $(pwd) status": "",
		"cd `pwd`/a":           "",
		"cd r*":                "",
		"cd {a,b}":             "",
		"cd ~bob/r":            "",
		"cd -":                 "",
		"cd":                   "",
		"cd 'open":             "",
		`cd "open`:             "",
		"git status -C a":      "",
		"echo git -C a":        "",
	} {
		if got := strings.Join(shellPaths(in), " "); got != want {
			t.Errorf("shellPaths(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestR_pa_60_PathsOfTheModel(t *testing.T) {
	cwd, outside := linkDirs(t)
	link := func(target, at string) {
		if err := os.Symlink(target, at); err != nil {
			t.Fatal(err)
		}
	}
	link(outside, cwd+"/linked")          // a child that is a link to a repo outside
	link(outside, cwd+"/a/away")          // a link that leaves a repo
	link(cwd+"/a", cwd+"/b/to-a")         // a link from repo to repo
	link(outside+"/gone", cwd+"/a/ghost") // a link with no target
	link("loop", cwd+"/a/loop")
	gitRun(t, "-C", cwd+"/a", "-c", "user.name=n", "-c", "user.email=n@n", "commit", "-q", "--allow-empty", "-m", "m")
	gitRun(t, "-C", cwd+"/a", "worktree", "add", "-q", cwd+"/a-wt")
	gitRun(t, "-C", outside, "-c", "user.name=n", "-c", "user.email=n@n", "commit", "-q", "--allow-empty", "-m", "m")
	gitRun(t, "-C", outside, "worktree", "add", "-q", cwd+"/out-wt")
	a, b := cwd+"/a", cwd+"/b"
	for path, want := range map[string]string{
		a:                        a,
		"a/f":                    a,
		a + "/no/such/file":      a,
		cwd + "/a-wt/f":          a, // a worktree of a child repo
		cwd + "/b/to-a/f":        a,
		cwd + "/b/to-a/new":      a,
		cwd + "/b/to-a/..":       "", // ".." after the link is the parent folder
		a + "/../b/f":            b,
		a + "/../../out/f":       "",
		"../out/f":               "",
		a + "/no/../f":           "", // the open fails
		outside + "/f":           "",
		cwd + "/linked/f":        "",
		a + "/away/f":            "",
		a + "/ghost":             "",
		a + "/ghost/f":           "",
		a + "/loop/f":            "",
		cwd + "/out-wt/f":        "", // its repo is outside
		cwd + "/docs/f":          "",
		cwd + "/f":               "",
		cwd:                      "",
		cwd + "/$HOME/f":         "",
		"/etc/hosts":             "",
		a + "/f\x00/../../out/f": "",
	} {
		if got := childRepo(map[string]string{}, cwd, path); got != want {
			t.Errorf("childRepo(%q) = %q, want %q", path, got, want)
		}
	}
	if got := childRepo(map[string]string{}, "", a+"/f"); got != "" {
		t.Error("a session with no cwd", got)
	}
}

func TestR_pa_61_OnlyAScanJobWithNoPrimary(t *testing.T) {
	cwd, _ := linkDirs(t)
	home := linkHome(t, cwd, reads("a", 10, cwd+"/a")...)
	if got := linkScan(t, home, false); got != nil {
		t.Fatal("an inline scan asked", got)
	}
	run(t, home, "INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES ('s', 1, 'primary', 'hook', 'x')")
	if got := linkScan(t, home, true); got != nil || get(t, home, "SELECT count(*) FROM projects") != "1" {
		t.Fatal("a chain with a primary project", got)
	}
}

func TestR_pa_60_LongWordIsReadInLinearTime(t *testing.T) {
	long := strings.Repeat("a", 2<<20)
	start := time.Now()
	got := shellPaths("echo " + long + "; echo \"" + long + "\"; cd repo")
	if !slices.Equal(got, []string{"repo"}) || time.Since(start) > 2*time.Second {
		t.Fatalf("%d paths in %v", len(got), time.Since(start))
	}
}
