package cli

// The chat files that the index of a project holds (LLD 9.1; contract S6A3).

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/project"
	"github.com/pratikgh0se/lossless-handoff/internal/recall"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

var g2Name = regexp.MustCompile(`^[A-Za-z0-9_-]+$`) // of a session or agent in a hit id (B.4)

var detectProject = project.Detect // a test counts the detections

type chatFile struct{ path, sid, chain, cwd string }

type detected struct {
	root string
	ok   bool
}

// indexRun is the work of one job on the index file of one project.
type indexRun struct {
	a     *app
	index *sql.DB
	fence func() error
	roots map[string]detected // one detection for each cwd
	clock func() time.Time
	until time.Time // the end of the limit of this run
	over  bool      // the limit was passed after a committed part
}

// more reads the clock after a committed part and reports time for another one.
func (r *indexRun) more() bool {
	r.over = !r.clock().Before(r.until)
	return !r.over
}

func (r *indexRun) detect(cwd string) detected {
	d, seen := r.roots[cwd]
	if !seen {
		d.root, d.ok = detectProject(cwd)
		r.roots[cwd] = d
	}
	return d
}

func (r *indexRun) scratch(cwd string) bool {
	if cwd == "" || paths.Scratch(r.a.home) { // no detection for nothing
		return false
	}
	root := cwd
	if d := r.detect(cwd); d.ok {
		root = d.root
	}
	return owner.ScratchSession(r.a.home, cwd, root)
}

// indexChats reads the chat files of the project of j into the index file at
// path: first those of the sessions of its chains, then those of its folder that
// have no session. At the limit it stops and queues a job for the rest.
func (a *app) indexChats(db *sql.DB, j *job, path string) error {
	chats, err := sessionChats(db, j)
	if err != nil {
		return err
	}
	index, err := store.OpenWrite(path)
	if err != nil {
		return err
	}
	defer index.Close()
	clock := j.clock
	if clock == nil { // a job that no drain runs, as in a test
		clock = time.Now
	}
	r := &indexRun{a: a, index: index, fence: func() error { return j.fence(db) }, roots: map[string]detected{},
		clock: clock, until: clock().Add(indexLimit)}
	err = r.all(db, j, chats)
	if errors.Is(err, errAtLimit) {
		return a.queueContinue(db, j, clock())
	}
	return err
}

// all reads the files of the chats, then those with no session.
func (r *indexRun) all(db *sql.DB, j *job, chats []chatFile) error {
	for _, c := range chats {
		if r.scratch(c.cwd) {
			continue
		}
		if err := r.chat(c); err != nil {
			return err
		}
	}
	return r.unlisted(db, j)
}

// sessionChats gives the file of each session of the primary and linked chains.
func sessionChats(db *sql.DB, j *job) (out []chatFile, err error) {
	rows, err := db.Query(`SELECT s.transcript, s.sid, s.chain, s.cwd FROM jobs j
		JOIN chat_projects c ON c.project_id = j.project_id AND c.role IN ('primary', 'linked')
		JOIN sessions s ON s.chain = c.chain WHERE j.id = ? ORDER BY s.transcript`, j.id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c chatFile
		if err := rows.Scan(&c.path, &c.sid, &c.chain, &c.cwd); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// unlisted reads the main files with no sessions row whose folder is in the
// project, for example of a chat in a git worktree.
func (r *indexRun) unlisted(db *sql.DB, j *job) error {
	var root string
	if err := db.QueryRow("SELECT p.root FROM jobs j JOIN projects p ON p.id = j.project_id WHERE j.id = ?",
		j.id).Scan(&root); err != nil {
		return err
	}
	known, err := sessionIDs(db)
	if err != nil {
		return err
	}
	claude, err := paths.ClaudeHome()
	if err != nil {
		return err
	}
	projects := filepath.Join(claude, "projects")
	for _, slug := range r.entries(projects) {
		if !slug.IsDir() {
			continue
		}
		dir := filepath.Join(projects, slug.Name())
		for _, e := range r.entries(dir) {
			sid, jsonl := strings.CutSuffix(e.Name(), ".jsonl")
			if !jsonl || known[sid] {
				continue
			}
			c := chatFile{path: filepath.Join(dir, e.Name()), sid: sid, chain: sid}
			if err := r.unlistedChat(c, root); err != nil {
				return err
			}
		}
	}
	return nil
}

// unlistedChat reads c if it is indexed already, or if its first cwd is in the
// project at root. An indexed file needs no folder any more.
func (r *indexRun) unlistedChat(c chatFile, root string) error {
	var indexed bool
	if err := r.index.QueryRow("SELECT EXISTS (SELECT 1 FROM files WHERE path = ?)", c.path).Scan(&indexed); err != nil {
		return err
	}
	if !indexed {
		cwd, _, ok := r.head(c.path)
		// The cwd is text of the file: git gets an absolute path only.
		if !ok || !filepath.IsAbs(cwd) {
			return nil
		}
		if !mayBelong(cwd, root) {
			return nil
		}
		if d := r.detect(cwd); !d.ok || d.root != root || r.scratch(cwd) {
			return nil
		}
	}
	return r.chat(c)
}

// mayBelong is false when cwd is surely in no project at root, so that a job
// starts no git for each folder that has a chat. A folder outside root can only
// belong to it as a linked worktree: then a folder above it, or cwd itself, has
// a .git that is no folder and names root/.git or a folder in it.
func mayBelong(cwd, root string) bool {
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	cwd = filepath.Clean(cwd)
	if inside(cwd, root) {
		return true
	}
	for dir := cwd; ; dir = filepath.Dir(dir) {
		git := filepath.Join(dir, ".git")
		if info, err := os.Lstat(git); err == nil && !info.IsDir() && linksTo(git, root) {
			return true
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

// linksTo reports that the .git file may name root/.git or a folder in it. What
// it cannot read it leaves to git.
func linksTo(git, root string) bool {
	if info, err := os.Stat(git); err != nil || !info.Mode().IsRegular() || info.Size() > 8192 {
		return true
	}
	data, err := os.ReadFile(git)
	target, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if err != nil || !ok {
		return true
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(git), target)
	}
	real, err := filepath.EvalSymlinks(target)
	return err != nil || inside(real, filepath.Join(root, ".git"))
}

// inside reports that path is dir or is below it. It compares the folders and
// not only their names: one folder can have two spellings on a disk that
// ignores case.
func inside(path, dir string) bool {
	want, err := os.Stat(dir)
	for ; ; path = filepath.Dir(path) {
		if path == dir {
			return true
		}
		if err == nil {
			if info, err := os.Stat(path); err == nil && os.SameFile(info, want) {
				return true
			}
		}
		if path == filepath.Dir(path) {
			return false
		}
	}
}

func sessionIDs(db *sql.DB) (map[string]bool, error) {
	rows, err := db.Query("SELECT sid FROM sessions")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var sid string
		if err := rows.Scan(&sid); err != nil {
			return nil, err
		}
		out[sid] = true
	}
	return out, rows.Err()
}

// chat reads a main file and its subagent files. A chat with a model prompt of
// pa is left out with its subagent files. A sessions row can name the file of
// another chat, also of another project: only the own file of the chat is read.
func (r *indexRun) chat(c chatFile) error {
	if !g2Name.MatchString(c.sid) || !owner.OwnFile(c.path, c.sid) {
		return nil
	}
	if _, distiller, ok := r.head(c.path); !ok || distiller {
		return nil
	}
	if err := r.file(c.path, c, ""); err != nil {
		return err
	}
	folder := strings.TrimSuffix(c.path, ".jsonl")
	dir := filepath.Join(folder, "subagents")
	for _, d := range []string{folder, dir} {
		if info, err := os.Lstat(d); err != nil || !info.IsDir() { // a link can lead to another project
			return nil
		}
	}
	for _, e := range r.entries(dir) {
		name, jsonl := strings.CutSuffix(e.Name(), ".jsonl")
		agent, prefixed := strings.CutPrefix(name, "agent-")
		path := filepath.Join(dir, e.Name())
		if !jsonl || !prefixed || !g2Name.MatchString(agent) || !readable(path) {
			continue
		}
		if err := r.file(path, c, agent); err != nil {
			return err
		}
	}
	return nil
}

// readable reports a regular file, not a link, inside the projects folder
// (contract R14). Only such a file is opened.
func readable(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && paths.InClaudeProjects(path)
}

// head gives what decides about a main file; ok is false for a file that is not read.
func (r *indexRun) head(path string) (cwd string, distiller, ok bool) {
	if !readable(path) {
		return "", false, false
	}
	f, err := recall.Open(path)
	if err == nil {
		defer f.Close()
		cwd, distiller, err = owner.ChatHead(f)
	}
	if err != nil {
		r.fail(err)
		return "", false, false
	}
	return cwd, distiller, true
}

// file indexes one file of the chat c. An error of the file itself does not end
// the job. Past the limit it reads no part: errAtLimit reports a line that is
// left, in this file or in a later one.
func (r *indexRun) file(path string, c chatFile, agent string) (err error) {
	if !r.over {
		err = recall.Index(r.index, recall.File{Path: path, SID: c.sid, Chain: c.chain, Agent: agent}, r.fence, r.more)
	}
	var left bool
	if err == nil && r.over {
		left, err = recall.Pending(r.index, path)
	}
	if errors.As(err, new(*fs.PathError)) {
		r.fail(err)
		return nil
	}
	if left {
		return errAtLimit
	}
	return err
}

// entries gives the entries of a folder by name; a missing folder has none.
func (r *indexRun) entries(dir string) []os.DirEntry {
	list, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		r.fail(err)
	}
	return list
}

// fail logs an error of a chat file or folder. The next index job tries it again.
func (r *indexRun) fail(err error) {
	r.a.logEvent("error", map[string]any{"message": "chat file: " + err.Error()})
}
