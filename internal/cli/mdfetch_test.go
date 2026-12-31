package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The index names a .gitignore whose object is missing, and the config of the
// repo names the program that would fetch it.
func TestR_pa_78_TheGitTestRunsNoProgramOfTheRepo(t *testing.T) {
	dir, marker := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"},
			args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	t.Setenv("GIT_SSH_COMMAND", "") // `go test` sets it, and it hides core.sshCommand
	if err := os.Unsetenv("GIT_SSH_COMMAND"); err != nil {
		t.Fatal(err)
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(localMD+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".gitignore")
	git("commit", "-q", "-m", "one")
	git("update-index", "--skip-worktree", ".gitignore")
	blob := git("rev-parse", "HEAD:.gitignore")
	for _, f := range []string{filepath.Join(dir, ".git", "objects", blob[:2], blob[2:]), filepath.Join(dir, ".gitignore")} {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range map[string]string{"core.repositoryformatversion": "1", "extensions.partialClone": "origin",
		"remote.origin.url": "ssh://host.invalid/x", "remote.origin.promisor": "true",
		"core.sshCommand": "touch '" + marker + "'; false"} {
		git("config", k, v)
	}
	_, _ = repoGit(dir, "check-ignore", "-q", "--", localMD)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("git ran the program that the repo names")
	}
}
