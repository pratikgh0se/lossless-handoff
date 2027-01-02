package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/project"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	activeWindow = 30 * 24 * time.Hour
	chatLineMax  = 4 << 20 // a longer line of a chat file is passed over
)

// activity finds which of the known projects are active (12.4).
type activity struct {
	roots       map[string]string // resolved root folder to the root as it is known
	active      map[string]bool   // by resolved root
	entrypoints []string
	cwds        map[string]string // cwd to its project root
	lines       *bufio.Reader
}

// add takes a project root and gives its resolved folder. A root whose folder
// is gone is not taken, so it is never active.
func (s *activity) add(root string) string {
	dir, err := filepath.EvalSymlinks(root)
	if err != nil || !filepath.IsAbs(root) {
		return ""
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return ""
	}
	s.roots[dir] = root
	return dir
}

// activeRoots is the sorted roots of the active projects (12.4), of those that
// are registered or have an included ledger.
func (a *app) activeRoots(ledgers []*ledger) ([]string, error) {
	entrypoints, err := config.InteractiveEntrypoints(a.home)
	if err != nil {
		return nil, err
	}
	s := &activity{roots: map[string]string{}, active: map[string]bool{}, entrypoints: entrypoints,
		cwds: map[string]string{}, lines: bufio.NewReaderSize(nil, chatLineMax)}
	for _, l := range ledgers {
		if l.Included && l.root != "" {
			s.add(l.root)
		}
	}
	withSession, err := a.activeProjects()
	if err != nil {
		return nil, err
	}
	rows, err := query(store.Path(a.home, "common"), "SELECT id, root FROM projects")
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		root, _ := r["root"].(string)
		if dir := s.add(root); dir != "" && withSession[r["id"].(int64)] {
			s.active[dir] = true
		}
	}
	claude, err := paths.ClaudeHome()
	if err != nil {
		return nil, err
	}
	s.chats(filepath.Join(claude, "projects"), a.now.Add(-activeWindow))
	out := []string{}
	for dir := range s.active {
		out = append(out, s.roots[dir])
	}
	slices.Sort(out)
	return out, nil
}

// chats reads each main chat file under dir that changed since. It follows no
// link, and a folder or file that cannot be read makes no project active.
func (s *activity) chats(dir string, since time.Time) {
	slugs, _ := os.ReadDir(dir)
	for _, slug := range slugs {
		if !slug.IsDir() {
			continue
		}
		folder := filepath.Join(dir, slug.Name())
		files, _ := os.ReadDir(folder)
		for _, f := range files {
			// All projects are active already: no file can add one.
			if len(s.active) == len(s.roots) {
				return
			}
			if !f.Type().IsRegular() || !strings.HasSuffix(f.Name(), ".jsonl") {
				continue
			}
			if info, err := f.Info(); err == nil && !info.ModTime().Before(since) {
				s.chat(filepath.Join(folder, f.Name()))
			}
		}
	}
}

// chat reads the file at path and marks the project of each typed record of the
// owner, because one chat can work in more than one project. It stops when all
// projects are active.
func (s *activity) chat(path string) {
	f, err := openTranscript(path)
	if err != nil {
		return
	}
	defer f.Close()
	s.lines.Reset(f)
	long := false
	for {
		line, err := s.lines.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			long = true
			continue
		}
		if err != nil {
			return // a line with no end is still being written
		}
		if !long {
			s.markTyped(line)
			if len(s.active) == len(s.roots) {
				return
			}
		}
		long = false
	}
}

// markTyped marks a known project active when line is a typed record of the
// owner in it from an interactive entry point.
func (s *activity) markTyped(line []byte) {
	if !bytes.Contains(line, []byte(`"human"`)) { // parse only these
		return
	}
	var r struct {
		Type, Cwd, Entrypoint string
		IsSidechain           bool
		Origin                struct{ Kind string }
	}
	if json.Unmarshal(line, &r) != nil || r.Type != "user" || r.IsSidechain || r.Origin.Kind != "human" ||
		!slices.Contains(s.entrypoints, r.Entrypoint) || !filepath.IsAbs(r.Cwd) {
		return
	}
	// A tool result, a meta record or a wrapper text gives no user message.
	if !slices.ContainsFunc(owner.Messages(line), func(m owner.Message) bool { return m.Role == "user" }) {
		return
	}
	root, seen := s.cwds[r.Cwd]
	if !seen {
		if detected, ok := project.Detect(r.Cwd); ok {
			root = detected
		}
		s.cwds[r.Cwd] = root
	}
	if _, known := s.roots[root]; known {
		s.active[root] = true
	}
}
