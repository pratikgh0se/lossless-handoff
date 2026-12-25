package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPrefix(t *testing.T) {
	taken := map[string]bool{"LH": true}
	for name, want := range map[string]string{
		"capsule-corp": "CC", "p": "PX", "ab": "AB", "repo": "REP", "2024": "PRJ", "all": "ALL2",
		"a_b.c d-e-f": "ABCD", "lossless-handoff": "LH2", "v2 9-api": "VA",
	} {
		if got, err := Prefix(name, func(s string) bool { return taken[s] }); got != want || err != nil {
			t.Errorf("Prefix(%q) = %q, %v; want %q", name, got, err, want)
		}
	}
	if got, err := Prefix("repo", func(string) bool { return true }); err == nil {
		t.Errorf("all taken gave %q", got)
	}
}

func TestKey(t *testing.T) {
	if got := Key("/tmp/my repo"); got != "my_repo-67031985" {
		t.Errorf("Key = %q", got)
	}
}

func TestDetect(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", top)
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	a, b, tree := filepath.Join(top, "a"), filepath.Join(top, "b"), filepath.Join(top, "plain", "tree")
	run("init", "-q", a)
	run("-C", a, "commit", "-q", "--allow-empty", "-m", "x")
	run("-C", a, "worktree", "add", "-q", tree)
	sub := filepath.Join(a, "docs")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	check := func(cwd, root string, ok bool) {
		t.Helper()
		if r, o := Detect(cwd); r != root || o != ok {
			t.Errorf("Detect(%s) = %s, %v", cwd, r, o)
		}
	}
	check(sub, a, true)
	check(tree, a, true)
	check(top, top, true) // one child repo
	run("init", "-q", b)
	check(top, top, false) // a parent folder of repos
}

// A git hook sets GIT_DIR for the programs that it starts. The folder decides, not GIT_DIR.
func TestDetectIgnoresGitDirOfTheCaller(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	one, two := filepath.Join(base, "one"), filepath.Join(base, "two")
	for _, dir := range []string{one, two} {
		if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
			t.Fatalf("git init: %v: %s", err, out)
		}
	}
	t.Setenv("GIT_DIR", filepath.Join(one, ".git"))
	t.Setenv("GIT_WORK_TREE", one)
	t.Setenv("GIT_COMMON_DIR", filepath.Join(one, ".git"))
	t.Setenv("GIT_CEILING_DIRECTORIES", base)
	if root, ok := Detect(two); !ok || root != two {
		t.Fatalf("Detect(two) = %s, %v", root, ok)
	}
}
