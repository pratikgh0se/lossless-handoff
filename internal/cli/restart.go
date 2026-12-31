package cli

// The restart list of `pa install --capture` (LLD 15.2 step 3.4). It only reads:
// it restarts, stops and signals no chat.

import (
	"bufio"
	"cmp"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/project"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	restartWindow = 30 * 24 * time.Hour // a chat file older than this is not listed
	openAfter     = 24 * time.Hour      // an older one is in "may still be open"
	chatHeadBytes = 4 << 20             // how much of a chat file is read
	titleBytes    = 60
)

// chatStart is what the start of a chat file says about the chat.
type chatStart struct {
	cwd, entrypoint, title, words string
	started                       string // the time of the first record
	human                         bool   // a record with words has the origin of the owner
}

// readChatStart reads the first chatHeadBytes of a chat file. It stops early
// when it has each fact.
func readChatStart(path, sid string) (c chatStart) {
	f, err := os.Open(path)
	if err != nil {
		return c // gone since the listing
	}
	defer f.Close()
	lines := bufio.NewReader(io.LimitReader(f, chatHeadBytes))
	for c.cwd == "" || c.entrypoint == "" || c.title == "" || c.words == "" || !c.human {
		line, err := lines.ReadBytes('\n')
		c.add(line, sid)
		if err != nil {
			break
		}
	}
	return c
}

func (c *chatStart) add(line []byte, sid string) {
	var r struct {
		Type, Cwd, Entrypoint, AiTitle, Timestamp string
		IsSidechain                               bool
		Origin                                    *struct{ Kind string }
	}
	if json.Unmarshal(line, &r) != nil || r.IsSidechain {
		return
	}
	c.cwd = cmp.Or(c.cwd, r.Cwd)
	c.started = cmp.Or(c.started, r.Timestamp)
	if r.Type == "ai-title" {
		c.title = cmp.Or(r.AiTitle, c.title)
	}
	if r.Type != "user" {
		return
	}
	c.entrypoint = cmp.Or(c.entrypoint, r.Entrypoint)
	if r.Origin != nil && r.Origin.Kind != "human" {
		return
	}
	for _, m := range owner.Messages(line) {
		if m.Role != "user" {
			continue
		}
		// The owner words of a typed message; the id only makes the row valid.
		row, ok := owner.Typed(sid, sid, "restart", m.Text, time.Time{})
		if ok {
			words, _ := row.Payload["words"].(string)
			c.words = cmp.Or(c.words, words)
			c.human = c.human || r.Origin != nil
		}
	}
}

// shownText makes text of a file or folder safe to print: secrets are masked
// and no control character stays. The mask runs before and after the control
// characters go: such a character can hide a secret, or split one.
func shownText(s string) string { return owner.Clean(owner.Printable(owner.Clean(s), false)) }

// restartLister holds what the chats of one list share.
type restartLister struct {
	rules    owner.Rules
	sessions map[string]map[string]any // by sid, from the common file
	names    map[string]string         // project name by cwd
}

func (a *app) newRestartLister() (*restartLister, error) {
	rules, err := owner.LoadRules(a.home)
	if err != nil { // the install writes the defaults over a damaged config.json
		rules = owner.DefaultRules(a.home)
	}
	rows, err := a.readQuery(store.Path(a.home, "common"), `SELECT s.sid, s.started_at, s.ended_at, s.interactive, s.cwd, p.name
		FROM sessions s LEFT JOIN chat_projects c ON c.chain = s.chain AND c.role = 'primary'
		LEFT JOIN projects p ON p.id = c.project_id`)
	if err != nil {
		return nil, err
	}
	l := &restartLister{rules: rules, sessions: map[string]map[string]any{}, names: map[string]string{}}
	for _, r := range rows {
		sid, _ := r["sid"].(string)
		l.sessions[sid] = r
	}
	return l, nil
}

// entry gives the list fields of an interactive main chat that did not end, and
// the time it started. The store decides where it knows; else the rules of 4.3
// read the chat file.
func (l *restartLister) entry(path, sid string) (fields map[string]any, started string, ok bool) {
	known := l.sessions[sid]
	interactive, decided := known["interactive"].(int64)
	if known["ended_at"] != nil || decided && interactive == 0 {
		return nil, "", false
	}
	start := readChatStart(path, sid)
	stored, _ := known["cwd"].(string)
	cwd := cmp.Or(stored, start.cwd)
	if !decided {
		value, _ := l.rules.Hook(start.entrypoint, cwd, path)
		if value == 0 || value == nil && !start.human {
			return nil, "", false
		}
	}
	name, _ := known["name"].(string)
	first, _ := known["started_at"].(string)
	return map[string]any{"sid": shownText(sid), "transcript": shownText(path),
		"project": shownText(cmp.Or(name, l.folderName(cwd))),
		"title":   owner.Cap(shownText(cmp.Or(start.title, start.words)), titleBytes)}, cmp.Or(first, start.started), true
}

// folderName is the name of the project folder of a chat that the store gives
// no project. The cwd is text of a file: git gets an absolute path only.
func (l *restartLister) folderName(cwd string) string {
	if !filepath.IsAbs(cwd) {
		return ""
	}
	name, seen := l.names[cwd]
	if !seen {
		root, _ := project.Detect(cwd)
		name = filepath.Base(root)
		l.names[cwd] = name
	}
	return name
}

type chatAge struct {
	path string
	age  time.Duration
}

// recentChats gives the main chat files that changed in the last 30 days, the
// newest first.
func (a *app) recentChats() ([]chatAge, error) {
	claude, err := paths.ClaudeHome()
	if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(claude, "projects", "*", "*.jsonl"))
	if err != nil {
		return nil, err
	}
	var out []chatAge
	for _, f := range files {
		// A pipe is not opened, and a link may not lead out of the folder.
		info, err := os.Stat(f)
		if err != nil || !info.Mode().IsRegular() || !paths.InClaudeProjects(f) {
			continue
		}
		if age := a.now.Sub(info.ModTime()); age <= restartWindow {
			out = append(out, chatAge{f, max(0, age)})
		}
	}
	slices.SortFunc(out, func(x, y chatAge) int {
		return cmp.Or(cmp.Compare(x.age/time.Minute, y.age/time.Minute), strings.Compare(x.path, y.path))
	})
	return out, nil
}

// captureRestartList gives the chats of the last 24 hours and, apart, the older
// ones that may still be open.
func (a *app) captureRestartList(reason string) (recent, older []map[string]any, err error) {
	return a.chatList(func(string) string { return reason })
}

// chatList is that list with the reason that reasonOf gives for the start time
// of a chat.
func (a *app) chatList(reasonOf func(started string) string) (recent, older []map[string]any, err error) {
	recent, older = []map[string]any{}, []map[string]any{}
	chats, err := a.recentChats()
	if err != nil {
		return nil, nil, err
	}
	l, err := a.newRestartLister()
	if err != nil {
		return nil, nil, err
	}
	for _, c := range chats {
		e, started, ok := l.entry(c.path, strings.TrimSuffix(filepath.Base(c.path), ".jsonl"))
		if !ok {
			continue
		}
		e["idle_minutes"], e["reason"] = int(c.age/time.Minute), reasonOf(started)
		if c.age > openAfter {
			older = append(older, e)
		} else {
			recent = append(recent, e)
		}
	}
	return recent, older, nil
}
