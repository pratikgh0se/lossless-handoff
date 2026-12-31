package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/mdsync"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

func gitRun(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func put(t *testing.T, path, data string) {
	t.Helper()
	err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(data), 0o600))
	if err != nil {
		t.Fatal(err)
	}
}

// repoFixture is mdFixture with a git repo at the root.
func repoFixture(t *testing.T) (home, root string) {
	home, root = mdFixture(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(filepath.Dir(home), "xdg"))
	gitRun(t, "init", "-q", root)
	return home, root
}

// mdCheck gives the md_files check of the doctor.
func mdCheck(t *testing.T, home string) check {
	t.Helper()
	a := &app{home: home, files: []string{store.Path(home, "ab")}}
	return a.checkMD()
}

const keptLines = mdsync.Begin + "\n## Plot Armor critical rules (always follow)\nmine\n" + mdsync.End + "\n"

const oldSection = mdsync.Begin + "\n## Plot Armor critical rules (always follow)\n" + ruleLine + "\nmine\n" + mdsync.End + "\n"

// wantRefused runs md sync and tests the results for a file that is not private.
func wantRefused(t *testing.T, home, path, want string) {
	t.Helper()
	mdRun(t, "nightly", "--no-backup")
	data, err := os.ReadFile(path)
	if string(data) != want || (want == "") != errors.Is(err, os.ErrNotExist) {
		t.Errorf("file %q, %v; want %q", data, err, want)
	}
	if state := mdState(t, home); state != mdsync.WriteFailed {
		t.Errorf("state %q", state)
	}
	if got := logOf(t, home, "md_not_private"); len(got) != 1 || !strings.Contains(got[0], path) {
		t.Errorf("log %v", got)
	}
}

func TestR_pa_78_AnIgnoredFileGetsItsLines(t *testing.T) {
	home, root := repoFixture(t)
	mdRun(t, "nightly", "--no-backup")
	if got := projectMD(t, root); !strings.Contains(got, ruleLine) || mdState(t, home) != mdsync.OK {
		t.Fatalf("file %q, state %q", got, mdState(t, home))
	}
}

func TestR_pa_78_ATrackedFileGetsNoSection(t *testing.T) {
	home, root := repoFixture(t)
	path := filepath.Join(root, localMD)
	put(t, path, "owner\n")
	gitRun(t, "-C", root, "add", localMD)
	wantRefused(t, home, path, "owner\n")
}

func TestR_pa_78_ANegatedRuleMakesNoFile(t *testing.T) {
	home, root := repoFixture(t)
	put(t, filepath.Join(root, ".gitignore"), "!CLAUDE.local.md\n")
	wantRefused(t, home, filepath.Join(root, localMD), "")
}

func TestR_pa_78_ASectionLosesItsMarkedLines(t *testing.T) {
	home, root := repoFixture(t)
	path := filepath.Join(root, localMD)
	put(t, path, "a\n"+oldSection+"b\n")
	gitRun(t, "-C", root, "add", "-f", localMD)
	wantRefused(t, home, path, "a\n"+keptLines+"b\n")
}

// A root in a folder of a repo gets the same test and no exclude line.
func TestR_pa_78_ARootInAFolderOfARepoIsTested(t *testing.T) {
	home, root := mdFixture(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(filepath.Dir(home), "xdg"))
	gitRun(t, "init", "-q", filepath.Dir(root))
	wantRefused(t, home, filepath.Join(root, localMD), "")
	data, err := os.ReadFile(filepath.Join(filepath.Dir(root), ".git", "info", "exclude"))
	if err == nil && strings.Contains(string(data), localMD) {
		t.Errorf("exclude %q", data)
	}
}

func TestR_pa_78_ARootWithAGitFileGetsItsLines(t *testing.T) {
	home, root := mdFixture(t)
	gitDir := filepath.Join(filepath.Dir(home), "apart.git")
	gitRun(t, "init", "-q", "--separate-git-dir", gitDir, root)
	mdRun(t, "nightly", "--no-backup")
	if got := projectMD(t, root); !strings.Contains(got, ruleLine) || mdState(t, home) != mdsync.OK {
		t.Fatalf("file %q, state %q", got, mdState(t, home))
	}
	data, err := os.ReadFile(filepath.Join(gitDir, "info", "exclude"))
	if err != nil || !strings.Contains(string(data), "\n"+localMD+"\n") {
		t.Errorf("exclude %q, %v", data, err)
	}
}

// GIT_DIR of another repo, as in a git hook, must not answer for the root.
func TestR_pa_78_TheGitVariablesAreNotUsed(t *testing.T) {
	home, root := repoFixture(t)
	other := filepath.Join(filepath.Dir(home), "other")
	gitRun(t, "init", "-q", other)
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, ".git", "index"))
	mdRun(t, "nightly", "--no-backup")
	if got := projectMD(t, root); !strings.Contains(got, ruleLine) {
		t.Fatalf("file %q, state %q", got, mdState(t, home))
	}
}

func TestR_pa_78_AFailureOfGitIsNotPrivate(t *testing.T) {
	for name, script := range map[string]string{"no program": "", "failure": "exit 128", "timeout": "exec /bin/sleep 20"} {
		t.Run(name, func(t *testing.T) {
			home, root := repoFixture(t)
			bin := t.TempDir()
			if script != "" {
				if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", bin)
			start := time.Now()
			wantRefused(t, home, filepath.Join(root, localMD), "")
			if time.Since(start) > 8*time.Second {
				t.Errorf("waited %v", time.Since(start))
			}
		})
	}
}

func TestR_pa_80_NoKnownFileIsOK(t *testing.T) {
	home, _ := mdFixture(t)
	if c := mdCheck(t, home); c["status"] != "ok" || c["detail"] != "" || c["unsafe_at"] != 0 {
		t.Errorf("check %v", c)
	}
}

func TestR_pa_80_DamagedMarkersFail(t *testing.T) {
	home, root := repoFixture(t)
	path := filepath.Join(root, localMD)
	put(t, path, mdsync.Begin+"\n")
	mdRun(t, "nightly", "--no-backup")
	if c := mdCheck(t, home); c["status"] != "fail" || !strings.Contains(c["detail"].(string), path+": damaged markers") {
		t.Errorf("check %v", c)
	}
	var out strings.Builder
	if code := Run([]string{"doctor"}, &out, &out); code != exitRefused || !strings.Contains(out.String(), "md_files: fail "+path) {
		t.Errorf("doctor: exit %d %s", code, out.String())
	}
}

func TestR_pa_11_DoctorNamesAFileThatGitDoesNotIgnore(t *testing.T) {
	home, root := repoFixture(t)
	path := filepath.Join(root, localMD)
	put(t, path, "owner\n")
	gitRun(t, "-C", root, "add", localMD)
	mdRun(t, "nightly", "--no-backup")
	c := mdCheck(t, home)
	for _, want := range []string{path, "git does not ignore it", "a commit made before can still hold the lines"} {
		if c["status"] != "warn" || !strings.Contains(c["detail"].(string), want) {
			t.Errorf("check %v lacks %q", c, want)
		}
	}
	var out strings.Builder
	Run([]string{"doctor"}, &out, &out)
	if !strings.Contains(out.String(), "md_files: warn "+path) || strings.Contains(out.String(), "md_files: fail") {
		t.Errorf("doctor: %s", out.String())
	}
}

func TestR_pa_11_DoctorNamesTheFileOfAnUnsafeAt(t *testing.T) {
	home, root := repoFixture(t)
	abExec(t, home, "UPDATE entries SET text = 'read @~/x'")
	mdRun(t, "nightly", "--no-backup")
	if got := projectMD(t, root); strings.Contains(got, "@~/x") {
		t.Fatalf("file %q", got)
	}
	c := mdCheck(t, home)
	want := filepath.Join(root, localMD) + ": 1 critical entries have no md line because of an @"
	if c["status"] != "ok" || c["unsafe_at"] != 1 || !strings.Contains(c["detail"].(string), want) {
		t.Errorf("check %v", c)
	}
}

func TestR_pa_80_AnAgentsFileIsNamed(t *testing.T) {
	home, root := mdFixture(t)
	put(t, filepath.Join(root, "AGENTS.md"), "agents\n")
	mdRun(t, "nightly", "--no-backup")
	c := mdCheck(t, home)
	if c["status"] != "ok" || !strings.Contains(c["detail"].(string), root+": AGENTS.md stopped the md file") {
		t.Errorf("check %v", c)
	}
}

// The start block shows in section 4 an entry that has no line because of an @.
func TestR_pa_79_AnUnsafeEntryIsNotMdLoaded(t *testing.T) {
	home, root := mdFixture(t)
	abExec(t, home, "UPDATE entries SET text = 'read **@~/x**'")
	mdRun(t, "nightly", "--no-backup")
	a := &app{home: home}
	got, err := a.mdLoaded([]scoped{{id: 2, root: root}}, root)
	if err != nil || got[2].holds(startEntry{id: "AB-D1", text: "read **@~/x**"}) {
		t.Errorf("loaded %v, %v", got, err)
	}
}
