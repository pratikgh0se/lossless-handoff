package cli

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/mdsync"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	scratchGuard = "scratch_guard"
	localMD      = "CLAUDE.local.md"
)

// mdTarget is an md file and its project; root is "" for the user file.
type mdTarget struct {
	project                 int64
	prefix, key, root, path string
}

// syncMD runs md sync for the user file and the file of every project (10.4).
// A refusal is a state of the file, not an error. The error of one file does not
// stop the files after it.
func (a *app) syncMD() error {
	return a.syncFiles(func(mdTarget) (bool, error) { return true, nil })
}

// syncFiles is syncMD for the files that want takes.
func (a *app) syncFiles(want func(mdTarget) (bool, error)) error {
	mode, err := config.Mode(a.home)
	if err != nil || mode != "live" {
		return err
	}
	targets, err := a.mdTargets()
	if err != nil {
		return err
	}
	var errs []error
	for _, t := range targets {
		ok, err := want(t)
		if ok {
			err = a.syncFile(t)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (a *app) mdTargets() ([]mdTarget, error) {
	claude, err := paths.ClaudeHome()
	if err != nil {
		return nil, err
	}
	db, err := store.OpenRead(store.Path(a.home, "common"))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := store.Rows(db, "SELECT id, prefix, project_key, root FROM projects ORDER BY id")
	if err != nil {
		return nil, err
	}
	var targets []mdTarget
	for _, r := range rows {
		text := rowText(r)
		t := mdTarget{project: r["id"].(int64), prefix: text("prefix"), key: text("project_key"),
			path: filepath.Join(claude, "CLAUDE.md")}
		if t.project != 1 {
			t.root = text("root")
			path, _, err := mdRow(db, t.project)
			if err != nil {
				return nil, err
			}
			if path == "" {
				path = filepath.Join(t.root, localMD)
			}
			t.path = path
		}
		targets = append(targets, t)
	}
	return targets, nil
}

// mdRow gives the md_files row of a project; path is "" with no row.
func mdRow(db store.Querier, project int64) (path, state string, err error) {
	rows, err := store.Rows(db, "SELECT path, state FROM md_files WHERE project_id = ? ORDER BY synced_at DESC, path LIMIT 1", project)
	if err != nil || len(rows) == 0 {
		return "", "", err
	}
	return rowText(rows[0])("path"), rowText(rows[0])("state"), nil
}

// lockMD keeps other pa processes away from one md file.
func (a *app) lockMD(path string) (unlock func(), err error) { return a.flockMD(path, syscall.LOCK_EX) }

// lockMDWithin is lockMD with a limit: after wait it fails with EWOULDBLOCK.
func (a *app) lockMDWithin(path string, wait time.Duration) (unlock func(), err error) {
	for end := time.Now().Add(wait); ; time.Sleep(20 * time.Millisecond) {
		unlock, err = a.flockMD(path, syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(end) {
			return unlock, err
		}
	}
}

func (a *app) flockMD(path string, how int) (unlock func(), err error) {
	name := fmt.Sprintf("md-%x.lock", sha256.Sum256([]byte(path)))
	f, err := os.OpenFile(filepath.Join(a.home, "tmp", name), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

func criticalEntries(path string) ([]mdsync.Entry, error) {
	db, err := store.OpenRead(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := store.Rows(db, "SELECT id, text, why FROM entries WHERE status = 'active' AND priority = 'critical' ORDER BY num")
	if err != nil {
		return nil, err
	}
	var out []mdsync.Entry
	for _, r := range rows {
		text := rowText(r)
		out = append(out, mdsync.Entry{ID: text("id"), Text: text("text"), Why: text("why")})
	}
	return out, nil
}

// mdPause is the test seam of mdsync.File.Pause; only a scratch home has one.
func (a *app) mdPause() time.Duration {
	ms, err := strconv.Atoi(os.Getenv("PA_MD_SYNC_PAUSE_MS"))
	if err != nil || ms < 1 || ms > 10000 || !a.scratchHome() {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

func (a *app) syncFile(t mdTarget) error {
	unlock, err := a.lockMDWithin(t.path, store.Wait)
	if errors.Is(err, syscall.EWOULDBLOCK) { // the file waits for a later run
		a.logEvent("md_lock_timeout", map[string]any{"file": t.path, "project": t.prefix})
		return nil
	}
	if err != nil {
		return err
	}
	defer unlock()
	// Read under the lock, so that a run that waited has the entries of now.
	at := a.clock() // synced_at: a later change is not in this run
	var entries []mdsync.Entry
	path := store.Path(a.home, t.key)
	stored := slices.Contains(a.files, path)
	if stored {
		if entries, err = criticalEntries(path); err != nil {
			return err
		}
	}
	f := mdsync.File{Path: t.path, Entries: entries, Backups: filepath.Join(a.home, "backups"), Key: t.key, Now: a.now, Pause: a.mdPause()}
	var r mdsync.Result
	switch {
	case f.Idle() || t.root != "" && shadowsAgents(t):
		if !a.guarded(t.path) {
			f.Sweep()
		}
	case !stored && !f.TooBig(): // a lost store file: the section can hold the only copy of the rules
		a.logEvent("error", map[string]any{"message": "md sync: no store file for the section of " + t.path})
	case a.guarded(t.path):
		r.State = scratchGuard
	default:
		r = f.Sync()
	}
	a.logSync(t, r)
	if r.State == mdsync.OK && t.root != "" && filepath.Base(t.path) == localMD {
		if err := excludeLocal(t.root); err != nil {
			a.logEvent("error", map[string]any{"message": err.Error()})
		}
	}
	return a.setMDRow(t, r, at)
}

// guarded reports a target that the scratch guard keeps: PA_HOME is under a
// scratch root and the file is not.
func (a *app) guarded(path string) bool {
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(dir, filepath.Base(path))
	}
	return a.scratchHome() && !paths.Scratch(path)
}

// scratchHome reports a PA_HOME under a scratch root, also one that is a scratch
// root itself: the test of a file in it.
func (a *app) scratchHome() bool { return paths.Scratch(filepath.Join(a.home, "config.json")) }

// shadowsAgents reports a missing project file that would stop Claude Code from
// reading an AGENTS.md (10.4).
func shadowsAgents(t mdTarget) bool {
	if _, err := os.Lstat(t.path); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	claude, _ := paths.ClaudeHome()
	user := filepath.Join(claude, "CLAUDE.md")
	agents := false
	for dir := t.root; ; dir = filepath.Dir(dir) {
		has := func(name string) bool {
			path := filepath.Join(dir, name)
			_, err := os.Stat(path)
			return err == nil && path != user
		}
		if has("CLAUDE.md") || has(".claude/CLAUDE.md") || has(localMD) {
			return false
		}
		agents = agents || has("AGENTS.md") || has(".claude/AGENTS.md")
		if dir == filepath.Dir(dir) {
			return agents
		}
	}
}

func (a *app) logSync(t mdTarget, r mdsync.Result) {
	log := func(ev string, more map[string]any) {
		more["file"], more["project"] = t.path, t.prefix
		a.logEvent(ev, more)
	}
	if r.Err != nil {
		a.logEvent("error", map[string]any{"message": "md sync: " + r.Err.Error()})
	}
	if r.State == mdsync.MarkersBad {
		log("md_markers_bad", map[string]any{})
	}
	if r.State != mdsync.OK {
		return
	}
	for _, id := range r.Restored {
		log("md_line_restored", map[string]any{"entry_id": id})
	}
	log("md_sync", map[string]any{"lines": r.Lines, "unmarked_lines": r.Unmarked,
		"outside_sha_before": r.Before, "outside_sha_after": r.After})
}

// excludeLocal adds CLAUDE.local.md to .git/info/exclude of a repo whose .git is
// a folder. It writes through no link.
func excludeLocal(root string) error {
	git := filepath.Join(root, ".git")
	if info, err := os.Lstat(git); err != nil || !info.IsDir() {
		return nil
	}
	dir := filepath.Join(git, "info")
	if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
		return nil
	}
	path := filepath.Join(dir, "exclude")
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if slices.Contains(strings.Split(string(data), "\n"), localMD) {
		return nil
	}
	line := localMD + "\n"
	if len(data) > 0 && data[len(data)-1] != '\n' {
		line = "\n" + line
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line)
	return errors.Join(err, f.Close())
}

// setMDRow sets the md_files row. A run with nothing to manage makes no row.
func (a *app) setMDRow(t mdTarget, r mdsync.Result, at time.Time) error {
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	now := at.Format(logx.TimeFormat)
	if r.State == "" {
		_, err = db.Exec("UPDATE md_files SET synced_at = ? WHERE path = ?", now, t.path)
		return err
	}
	_, err = db.Exec(`INSERT INTO md_files (path, project_id, sha256, synced_at, state) VALUES (?, ?, NULLIF(?, ''), ?, ?)
		ON CONFLICT (path) DO UPDATE SET project_id = excluded.project_id, sha256 = COALESCE(excluded.sha256, sha256),
		synced_at = excluded.synced_at, state = excluded.state`, t.path, t.project, r.SHA, now, r.State)
	return err
}
