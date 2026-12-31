package owner

// The link ask of a chain with no project (LLD 10.2). The paths come from tool
// inputs that the model wrote: each is checked on the disk as it is now.

import (
	"bytes"
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/project"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	linkUses    = 20      // the last uses of a chain that count
	linkCounted = 10      // of them, inside repos, before a question
	linkShare   = 60      // percent of the counted uses that one repo has
	linkBack    = 2 << 20 // bytes read first before a cursor
)

// use is one path of a tool use of a main chat.
type use struct{ ts, path, cwd string }

const hasPrimary = "SELECT EXISTS (SELECT 1 FROM chat_projects WHERE chain = ? AND role = 'primary')"

// linkAsk registers the repo that a chain with no project works mostly in and
// gives it to s.Ask, in one transaction.
func (s Scanner) linkAsk(db *sql.DB, chain string, sessions []session) error {
	var primary bool
	if err := db.QueryRow(hasPrimary, chain).Scan(&primary); err != nil || primary {
		return err
	}
	uses, err := lastUses(db, sessions)
	if err != nil {
		return err
	}
	root := mostly(uses) // git runs before the write lock is taken
	if root == "" {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.Fence != nil {
		if err := s.Fence(tx); err != nil {
			return err
		}
	}
	if err := tx.QueryRow(hasPrimary, chain).Scan(&primary); err != nil || primary {
		return err
	}
	p, err := store.Register(tx, root, s.Now)
	if err != nil {
		return err
	}
	if err := s.Ask(tx, chain, p); err != nil {
		return err
	}
	return tx.Commit()
}

// lastUses gives the last uses in the main transcripts of the sessions, up to
// their cursors. A record that a later file repeats is one use.
func lastUses(db *sql.DB, sessions []session) (out []use, err error) {
	seen := map[string]bool{}
	want := func(line []byte) bool { return bytes.Contains(line, []byte(`"tool_use"`)) }
	for _, one := range sessions {
		path := one.transcript
		if !OwnFile(path, one.sid) || !paths.InClaudeProjects(path) || distillerChat(path) {
			continue
		}
		var off int64
		err := db.QueryRow("SELECT off FROM scan_cursors WHERE path = ?", path).Scan(&off)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return nil, err
		}
		// A large tool result can fill the part before the cursor: read more until
		// it holds enough uses. A line that the start cuts does not parse.
		for back := int64(linkBack); ; back *= 4 {
			var found []use
			known := maps.Clone(seen)
			err := between(path, max(0, off-back), off, want, func(r transcriptRecord) {
				found = addUses(found, known, r, one.cwd)
			})
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
			if err != nil || len(found) >= linkUses || back >= off {
				out, seen = append(out, found...), known
				break
			}
		}
	}
	slices.SortStableFunc(out, func(a, b use) int { return cmp.Compare(a.ts, b.ts) })
	return out[max(0, len(out)-linkUses):], nil
}

// addUses adds the paths of the tool uses of a main-chat record.
func addUses(out []use, seen map[string]bool, r transcriptRecord, cwd string) []use {
	if r.Type != "assistant" || r.IsSidechain || r.Message == nil {
		return out
	}
	for _, b := range blocks(r.Message.Content) {
		if b.Type != "tool_use" || seen[b.ID] {
			continue
		}
		seen[b.ID] = true
		var in struct {
			FilePath     string `json:"file_path"`
			NotebookPath string `json:"notebook_path"`
			Command      string `json:"command"`
		}
		if json.Unmarshal(b.Input, &in) != nil {
			continue
		}
		var list []string
		switch b.Name {
		case "Read", "Edit", "Write", "NotebookEdit":
			// NotebookEdit names its file notebook_path.
			list = []string{cmp.Or(in.FilePath, in.NotebookPath)}
		case "Bash":
			list = shellPaths(in.Command)
		}
		for _, p := range list {
			if p != "" {
				out = append(out, use{r.Timestamp, p, cwd})
			}
		}
	}
	return out
}

// mostly gives the root of the repo that has the share of the counted uses, or "".
func mostly(uses []use) string {
	counts, counted := map[string]int{}, 0
	roots := map[string]string{} // of each child folder: git runs one time for it
	for _, u := range uses {
		if root := childRepo(roots, u.cwd, u.path); root != "" {
			counts[root]++
			counted++
		}
	}
	if counted < linkCounted {
		return ""
	}
	for root, n := range counts {
		if n*100 >= counted*linkShare {
			return root
		}
	}
	return ""
}

// childRepo gives the project root of path when path, with links resolved, is in
// a direct child folder of cwd that is a git repo. A worktree belongs to its
// repo, which has to be a direct child too.
func childRepo(roots map[string]string, cwd, path string) string {
	if !filepath.IsAbs(cwd) {
		return ""
	}
	base, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return ""
	}
	if !filepath.IsAbs(path) {
		path = cwd + "/" + path // not Join: ".." after a link resolves as the open does
	}
	real, ok := resolve(path)
	if !ok {
		return ""
	}
	rest, ok := strings.CutPrefix(real, base+"/")
	if !ok {
		return ""
	}
	name, _, _ := strings.Cut(rest, "/")
	child := filepath.Join(base, name)
	root, seen := roots[child]
	if !seen {
		root = repoRoot(base, child)
		roots[child] = root
	}
	return root
}

// repoRoot is the project root of a child folder of base that is a git repo.
func repoRoot(base, child string) string {
	if _, err := os.Stat(filepath.Join(child, ".git")); err != nil {
		return ""
	}
	if root, ok := project.Detect(child); ok && filepath.Dir(root) == base {
		return root
	}
	return ""
}

// resolve is the real path of an absolute path that does not have to exist. ok
// is false when a link of it cannot be followed.
func resolve(path string) (string, bool) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real, true
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return "", false // a dangling link, a loop or a file used as a folder
	}
	i := strings.LastIndexByte(path, '/')
	if i <= 0 || path[i+1:] == ".." {
		return "", false
	}
	dir, ok := resolve(path[:i])
	return filepath.Join(dir, path[i+1:]), ok
}

var assignment = regexp.MustCompile(`^[A-Za-z_]\w*=`)

// shellPaths gives the literal paths after cd and git -C of a command.
func shellPaths(command string) (out []string) {
	for _, words := range shellCommands(command) {
		arg := dirWord(words)
		if arg.expands || arg.text == "" {
			continue
		}
		if arg.tilde {
			home, err := os.UserHomeDir()
			rest, ok := strings.CutPrefix(arg.text, "~/")
			if err != nil || !ok {
				continue // ~user is not a literal path
			}
			arg.text = home + "/" + rest
		}
		out = append(out, arg.text)
	}
	return out
}

// dirWord is the folder word of a cd or git -C command, or an empty word.
func dirWord(words []shellWord) shellWord {
	for len(words) > 0 && assignment.MatchString(words[0].text) {
		words = words[1:]
	}
	switch {
	case len(words) > 1 && words[0].text == "cd":
		rest := words[1:]
		for len(rest) > 1 && strings.HasPrefix(rest[0].text, "-") {
			rest = rest[1:] // -P, -L and --
		}
		if !strings.HasPrefix(rest[0].text, "-") {
			return rest[0]
		}
	case len(words) > 2 && words[0].text == "git" && words[1].text == "-C":
		return words[2]
	}
	return shellWord{}
}

// shellWord is a word of a command without its quotes. expands marks one that
// the shell changes (a variable, a substitution, a pattern); tilde one that
// starts with an unquoted ~.
type shellWord struct {
	text           string
	expands, tilde bool
}

// lexer splits a command into the words of its simple commands.
type lexer struct {
	s       string
	i       int
	word    shellWord
	text    []byte // of word; a string would be copied for each byte
	inWord  bool
	words   []shellWord
	out     [][]shellWord
	heredoc bool // the lines after this one are data
}

func shellCommands(command string) [][]shellWord {
	l := &lexer{s: command}
	for l.i < len(l.s) {
		c := l.s[l.i]
		l.i++
		switch {
		case c == ' ' || c == '\t' || c == '<' || c == '>':
			l.heredoc = l.heredoc || c == '<' && strings.HasPrefix(l.s[l.i:], "<")
			l.endWord()
		case strings.IndexByte("\n;&|()", c) >= 0:
			l.endCommand()
			if c == '\n' && l.heredoc {
				return l.out
			}
		case c == '#' && !l.inWord:
			for l.i < len(l.s) && l.s[l.i] != '\n' {
				l.i++
			}
		default:
			l.take(c)
		}
	}
	l.endCommand()
	return l.out
}

// take adds c, and what a quote or a backslash binds to it, to the word.
func (l *lexer) take(c byte) {
	if c == '\\' && strings.HasPrefix(l.s[l.i:], "\n") {
		l.i++
		return
	}
	l.word.tilde = l.word.tilde || c == '~' && !l.inWord
	l.inWord = true
	switch c {
	case '\'':
		end := strings.IndexByte(l.s[l.i:], '\'')
		if end < 0 {
			l.word.expands, l.i = true, len(l.s) // no end: not a command
			return
		}
		l.text = append(l.text, l.s[l.i:l.i+end]...)
		l.i += end + 1
	case '"':
		l.quoted()
	case '\\':
		if l.i < len(l.s) {
			l.text = append(l.text, l.s[l.i])
			l.i++
		}
	default:
		l.word.expands = l.word.expands || strings.IndexByte("$`*?[{", c) >= 0
		l.text = append(l.text, c)
	}
}

// quoted reads the rest of a double-quoted part.
func (l *lexer) quoted() {
	for l.i < len(l.s) {
		c := l.s[l.i]
		l.i++
		if c == '"' {
			return
		}
		if c == '\\' && l.i < len(l.s) && strings.IndexByte("$`\"\\\n", l.s[l.i]) >= 0 {
			if l.s[l.i] != '\n' {
				l.text = append(l.text, l.s[l.i])
			}
			l.i++
			continue
		}
		l.word.expands = l.word.expands || c == '$' || c == '`'
		l.text = append(l.text, c)
	}
	l.word.expands = true // no end: not a command
}

func (l *lexer) endWord() {
	if l.inWord {
		l.word.text = string(l.text)
		l.words = append(l.words, l.word)
	}
	l.word, l.text, l.inWord = shellWord{}, l.text[:0], false
}

func (l *lexer) endCommand() {
	l.endWord()
	if len(l.words) > 0 {
		l.out = append(l.out, l.words)
	}
	l.words = nil
}
