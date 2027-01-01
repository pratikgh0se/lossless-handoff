// Package paths holds the PA_HOME layout, its modes and the clock (LLD 0, 1.3).
package paths

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Home is PA_HOME, or ~/.local/state/plot-armor.
func Home() (string, error) {
	if h := os.Getenv("PA_HOME"); h != "" {
		return filepath.Abs(h)
	}
	h, err := os.UserHomeDir()
	return filepath.Join(h, ".local", "state", "plot-armor"), err
}

// ClaudeHome is PA_CLAUDE_HOME, or ~/.claude.
func ClaudeHome() (string, error) {
	if h := os.Getenv("PA_CLAUDE_HOME"); h != "" {
		return filepath.Abs(h)
	}
	h, err := os.UserHomeDir()
	return filepath.Join(h, ".claude"), err
}

// InClaudeProjects reports a path inside $PA_CLAUDE_HOME/projects/ (J.1). Links
// are resolved, also in front of a part that does not exist yet. A link with no
// target in any part gives false: it can get a target outside later.
func InClaudeProjects(path string) bool {
	home, err := ClaudeHome()
	if err != nil || !filepath.IsAbs(path) {
		return false
	}
	real, ok := resolved(path)
	projects, known := resolved(filepath.Join(home, "projects"))
	return ok && known && strings.HasPrefix(real, projects+string(filepath.Separator))
}

// resolved gives the real path of the part of path that exists, with the missing
// part after it. It gives false for a link with no target and for a missing part
// that holds "..". No Clean first: ".." after a link must resolve as the file
// open does.
func resolved(path string) (string, bool) {
	rest := ""
	for path != "" {
		if _, err := os.Lstat(path); err == nil {
			real, err := filepath.EvalSymlinks(path)
			return filepath.Join(real, rest), err == nil
		}
		i := strings.LastIndexByte(path, filepath.Separator)
		if i < 0 || path[i+1:] == ".." { // i < 0: a relative HOME
			return "", false
		}
		path, rest = path[:i], path[i:]+rest
	}
	return filepath.Join(string(filepath.Separator), rest), true
}

// Ensure creates what is missing of the PA_HOME folders and sets them to 0700.
func Ensure(home string) error {
	for _, sub := range []string{"", "stores", "spool", "logs", "migrate", "tmp"} {
		dir := filepath.Join(home, sub)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// Lock takes an exclusive flock on a folder and returns the unlock function.
func Lock(dir string) (func(), error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// Now is the UTC clock. PA_NOW replaces it only when home is under a scratch
// root (B.5); ignored reports a PA_NOW that was not used.
func Now(home string) (now time.Time, ignored bool) {
	v := os.Getenv("PA_NOW")
	if v == "" {
		return time.Now().UTC(), false
	}
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil && Scratch(home) {
		return t.UTC(), false
	}
	return time.Now().UTC(), true
}

// Scratch reports a path under a scratch root (B.5).
func Scratch(path string) bool {
	roots := []string{"/tmp", "/private/tmp", "/var/folders", "/private/var/folders", os.Getenv("TMPDIR")}
	if !under(path, roots) {
		return false
	}
	if v := os.Getenv("PA_SCRATCH_ROOTS"); v != "" {
		return under(path, filepath.SplitList(v))
	}
	return true
}

func under(path string, roots []string) bool {
	path = realPath(path)
	for _, r := range roots {
		if r != "" && strings.HasPrefix(path, realPath(r)+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}
