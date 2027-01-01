package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInClaudeProjects(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PA_CLAUDE_HOME", filepath.Join(root, "claude"))
	proj := filepath.Join(root, "claude", "projects", "p")
	if err := os.MkdirAll(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(proj, "s.jsonl")
	outside := filepath.Join(root, "other.jsonl")
	for _, f := range []string{inside, outside} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(proj, "link.jsonl")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(proj, "dangling.jsonl")
	if err := os.Symlink(filepath.Join(root, "gone.jsonl"), dangling); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "gone"), filepath.Join(proj, "deaddir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("loop", filepath.Join(proj, "loop")); err != nil {
		t.Fatal(err)
	}
	// ".." after a link leaves projects, though the cleaned text stays inside.
	away := filepath.Join(root, "away", "d")
	if err := os.MkdirAll(away, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(away, filepath.Join(proj, "dir")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(root, "away", "s.jsonl"), inside} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]bool{
		proj + "/dir/../s.jsonl": false,
		inside:                   true,
		filepath.Join(proj, "..", "..", "x.jsonl"):    false,
		filepath.Join(proj, "new.jsonl"):              true, // not written yet
		outside:                                       false,
		link:                                          false,
		dangling:                                      false,
		proj + "/deaddir/s.jsonl":                     false, // a folder link with no target
		proj + "/deaddir/new/s.jsonl":                 false,
		proj + "/loop/s.jsonl":                        false,
		proj + "/new/../dir/../s.jsonl":               false,
		filepath.Dir(proj) + "/q/s.jsonl":             true, // the first chat of a project
		filepath.Dir(proj) + "/q/s/subagents/a.jsonl": true,
		"s.jsonl":                                     false,
		filepath.Join(root, "claude", "projects"):     false,
	} {
		if got := InClaudeProjects(path); got != want {
			t.Errorf("%s: got %v, want %v", path, got, want)
		}
	}
}

func TestInClaudeProjectsRelativeHome(t *testing.T) {
	t.Setenv("PA_CLAUDE_HOME", "")
	t.Setenv("HOME", "gone")
	if InClaudeProjects(filepath.Join(t.TempDir(), "s.jsonl")) {
		t.Error("a path is accepted with no Claude folder")
	}
}

// The Claude folder can itself be a link. The first chat of a project names a
// folder that does not exist yet.
func TestInClaudeProjectsBehindALink(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "claude")
	if err := os.MkdirAll(filepath.Join(root, "dotfiles", "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "dotfiles"), home); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PA_CLAUDE_HOME", home)
	if !InClaudeProjects(filepath.Join(home, "projects", "q", "s.jsonl")) {
		t.Error("the first chat of a project is refused")
	}
	if InClaudeProjects(filepath.Join(home, "other", "q", "s.jsonl")) {
		t.Error("a path beside projects is accepted")
	}
}
