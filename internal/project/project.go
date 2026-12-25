// Package project finds the project of a folder and names it (LLD 1.3, 10.1).
package project

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const gitTimeout = 2 * time.Second

// Detect gives the project root of cwd. ok is false for a parent folder of
// repositories, which belongs to no project.
func Detect(cwd string) (root string, ok bool) {
	if r, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = r
	}
	common, err := git(cwd, "--path-format=absolute", "--git-common-dir")
	if err == nil {
		// All worktrees of a repo share the folder that holds .git.
		if r, found := strings.CutSuffix(common, "/.git"); found {
			return r, true
		}
		if top, err := git(cwd, "--show-toplevel"); err == nil {
			return top, true
		}
		return cwd, true
	}
	return cwd, !parentOfRepos(cwd)
}

// repoVars name a repo or limit the search for one, so git would not look at the
// folder that it gets. A git hook sets GIT_DIR for each program that it starts.
var repoVars = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_CEILING_DIRECTORIES"}

func git(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false", "-C", dir, "rev-parse"}, args...)...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains(repoVars, name)
	})
	out, err := cmd.Output()
	return strings.TrimSuffix(string(out), "\n"), err
}

// parentOfRepos reports at least 2 direct child folders that are git repos.
func parentOfRepos(dir string) bool {
	children, _ := os.ReadDir(dir) // an unreadable folder has no known child
	repos := 0
	for _, c := range children {
		if !c.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, c.Name(), ".git")); err == nil {
			repos++
		}
	}
	return repos >= 2
}

var unsafeChar = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// Key is project_key(root), the name of the project's store file.
func Key(root string) string {
	base := unsafeChar.ReplaceAllString(filepath.Base(root), "_")
	sum := sha1.Sum([]byte(root))
	return fmt.Sprintf("%.40s-%x", base, sum[:4])
}

var notLetter = regexp.MustCompile(`[^A-Za-z]+`)

// Prefix is the id prefix of a new project with this name. taken reports a
// prefix that another project has; ALL is always taken.
func Prefix(name string, taken func(string) bool) (string, error) {
	base := ""
	for _, part := range strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune("-_. ", r) }) {
		if l := notLetter.ReplaceAllString(part, ""); l != "" {
			base += l[:1]
		}
	}
	if len(base) < 2 {
		letters := notLetter.ReplaceAllString(name, "")
		switch len(letters) {
		case 0:
			base = "PRJ"
		case 1:
			base = letters + "X"
		default:
			base = letters[:min(3, len(letters))]
		}
	}
	base = strings.ToUpper(base[:min(4, len(base))])
	for n, p := 2, base; n <= 100; n++ {
		if p != "ALL" && !taken(p) {
			return p, nil
		}
		p = fmt.Sprintf("%s%d", base, n)
	}
	return "", errors.New("no free prefix for " + base)
}
