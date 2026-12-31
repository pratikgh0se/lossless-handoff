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
	roots       map[string]string          // resolved root folder to the root as it is known
	active      map[string]map[string]bool // by resolved root: the ids of its chats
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

// activeRoot is an active project and the number of its chats.
type activeRoot struct {
	root  string
	chats int
}

// count makes the chat id one of the chats of the project at dir.
func (s *activity) count(dir, id string) {
	if s.active[dir] == nil {
		s.active[dir] = map[string]bool{}
	}
	s.active[dir][id] = true
}

// activeRoots is the active projects (12.4), sorted by root, of those that are
// registered or have an included ledger.
func (a *app) activeRoots(ledgers []*ledger) ([]activeRoot, error) {
	entrypoints, err := config.InteractiveEntrypoints(a.home)
	if err != nil {
		return nil, err
	}
	s := &activity{roots: map[string]string{}, active: map[string]map[string]bool{}, entrypoints: entrypoints,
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
		dir := s.add(root)
		if dir == "" {
			continue
		}
		for _, sid := range withSession[r["id"].(int64)] {
			s.count(dir, sid)
		}
	}
	claude, err := paths.ClaudeHome()
	if err != nil {
		return nil, err
	}
	s.chats(filepath.Join(claude, "projects"), a.now.Add(-activeWindow))
	out := []activeRoot{}
	for dir, chats := range s.active {
		out = append(out, activeRoot{root: s.roots[dir], chats: len(chats)})
	}
	slices.SortFunc(out, func(x, y activeRoot) int { return strings.Compare(x.root, y.root) })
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
			if !f.Type().IsRegular() || !strings.HasSuffix(f.Name(), ".jsonl") {
				continue
			}
			if info, err := f.Info(); err == nil && !info.ModTime().Before(since) {
				s.chat(filepath.Join(folder, f.Name()))
			}
		}
	}
}

// chat reads the file at path and counts the chat for the project of each typed
// record of the owner, because one chat can work in more than one project.
func (s *activity) chat(path string) {
	f, err := openTranscript(path)
	if err != nil {
		return
	}
	defer f.Close()
	s.lines.Reset(f)
	id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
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
			s.countTyped(line, id)
		}
		long = false
	}
}

// countTyped counts the chat id for a known project when line is a typed record
// of the owner in it from an interactive entry point.
func (s *activity) countTyped(line []byte, id string) {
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
		s.count(root, id)
	}
}
