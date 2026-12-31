package cli

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
)

// The parts of a command in front of pa (11.5 layer 3).
const (
	assignWord = "[A-Za-z_][A-Za-z0-9_]*=(?:\"[^\"\n]*\"|'[^'\n]*'|[^\\s;&|(`\"'])*"
	pathPrefix = "(?:[^\\s;&|(`\"'<>]*/)?"
	// A word that runs the words after it; env also takes -u NAME and NAME=value.
	wrapperWord = pathPrefix + "(?:env(?:[ \t]+(?:-u[ \t]+[A-Za-z_][A-Za-z0-9_]*|" + assignWord + "))*|command|exec|nohup|time|xargs)"
	// The words in front of a file that a command writes.
	writeSign = `(?:>(?:>|\|)?\s*|\btee\s+(?:-\S+\s+)*)`
)

// The patterns of the PreToolUse guard (11.5 layer 3).
var (
	// A command position is the text start or the place after one of these.
	commandStart = regexp.MustCompile("[;&|(`\n\r]|^")
	// Only blanks before the command: a line end is a position of its own.
	// Group 1 holds the words in front, group 2 the sign after pa hook; group 3
	// is set for a shell with -c.
	paCommand = regexp.MustCompile("^[ \t]*((?:(?:" + assignWord + "|" + wrapperWord + ")[ \t]+)*)" + pathPrefix +
		"(?:(?:pa|plotarmor)\\s+(?:act|hook)([\\s;&|()`<>]|$)|((?:sh|bash|zsh)[ \t]+-c[ \t]+))")
	// One shell word, its quoted parts, and an escape inside double quotes.
	shellWord    = regexp.MustCompile("^(?:'[^']*'|\"(?:\\\\[\\s\\S]|[^\"\\\\])*\"|\\\\[\\s\\S]|[^\\s;&|<>()'\"\\\\])+")
	shellQuoting = regexp.MustCompile("'[^']*'|\"(?:\\\\[\\s\\S]|[^\"\\\\])*\"|\\\\[\\s\\S]")
	// The first command substitution of a double-quoted text; \$( and \` are none.
	substitution = regexp.MustCompile("^(?:\\\\[\\s\\S]|[^\\\\`$]|\\$+[^\\\\`$(])*\\$*(`|\\$\\()")
	// A word that can run a text, a comment, a here-document or <( ).
	textRunner   = regexp.MustCompile(`(?:^|[^\w-])(?:(?:ba|z|da|k|c|tc|fi)?sh|ssh|eval|source|su|script|watch|parallel|osascript|tclsh|expect|g?awk|(?:python|perl|ruby|node|php|lua)[\d.]*)(?:$|[^\w-])|(?:^|[\s;&|()])#|<<|<\(`)
	quotedEscape = regexp.MustCompile("\\\\([$`\"\\\\])")
	// `pa migrate` with the argument run in any position (rule pa_command). No
	// PA_HOME value makes an exception, and a line end ends the command.
	paMigrateRun = regexp.MustCompile("(?:^|[;&|(`\n\r])[ \t]*(?:[A-Za-z_][A-Za-z0-9_]*=(?:\"[^\"\n]*\"|'[^'\n]*'|\\$\\([^()\n]*\\)|`[^`\n]*`|[^\\s;&|(`\"'])*[ \t]+)*" +
		"(?:[^\\s;&|(`\"'<>]*/)?pa[ \t]+migrate(?:[ \t]+(?:\"[^\"\n]*\"|'[^'\n]*'|[^\\s;&|()`\"'])+)*?[ \t]+run(?:[\\s;&|()`<>]|$)")
	// The words in front of a command, each from its start: -u NAME, NAME=value or another word.
	frontWords    = regexp.MustCompile("(?:-u[ \t]+[A-Za-z_][A-Za-z0-9_]*|" + assignWord + "|[^ \t]+)")
	pathToken     = regexp.MustCompile(`[^\s'";|&<>()]+`)
	writeTarget   = regexp.MustCompile(writeSign + `["']?([^\s'";|&<>()]+)`)
	quotedTarget  = regexp.MustCompile(writeSign + `((?:'[^'\n]*'|"[^"\n]*"|[^\s'";|&<>()])+)`) // the whole word
	decodeToShell = regexp.MustCompile(`(base64\s+(-d|-D|--decode)|xxd\s+-r)\b[^|;&]*\|\s*(env\s+(\S+\s+)*)?(\S*/)?(sh|bash|zsh)\b`)
	loaderWord    = regexp.MustCompile(`\b(runpy|importlib)\b`)

	// The brief id check (9.8).
	headlessRun = regexp.MustCompile(`(^|[;&|(]\s*)claude\s+([^;&|]*\s)?(-p|--print)(\s|$)`)
	idRun       = regexp.MustCompile(`[\p{L}\p{N}-]+`)
	markSID     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// shellDepth bounds the shells inside shells that the guard reads.
const shellDepth = 8

// preTool denies a call that is aimed at Plot Armor, and once a brief with a
// bad entry id. It writes no store row; an error allows the call.
func (a *app) preTool(in hookInput) (string, error) {
	// A tool_input that is no object has no field to check.
	var input map[string]any
	_ = json.Unmarshal(in.ToolInput, &input)

	rule, err := a.guardRule(in.ToolName, input)
	if err != nil {
		return "error", err
	}
	if rule != "" {
		if err := a.deny("Plot Armor: this call is aimed at Plot Armor and is not allowed (rule " + rule + ")."); err != nil {
			return "error", err
		}
		a.logEvent("guard_deny", map[string]any{"sid": in.SessionID, "tool": in.ToolName, "rule": rule, "agent_id": in.AgentID})
		return "printed", nil
	}
	if a.storeErr != nil {
		return "error", a.storeErr
	}
	if in.AgentID != "" {
		return "subagent", nil
	}
	denied, err := a.briefCheck(in, input)
	if err != nil {
		return "error", err
	}
	if denied {
		return "printed", nil
	}
	_, interactive, _, _, err := a.session(in.SessionID, hookWait)
	if err != nil {
		return "error", err
	}
	if interactive.Int64 != 1 {
		return "not_interactive", nil
	}
	return "empty", nil
}

func (a *app) deny(reason string) error {
	return a.printJSON(map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": reason}})
}

// guardRule gives the rule word that a Bash, Write or Edit call matches, or "".
func (a *app) guardRule(tool string, input map[string]any) (string, error) {
	command, file, content, ok := guardFields(tool, input)
	if !ok {
		return "", nil
	}
	claude, err := paths.ClaudeHome()
	if err != nil {
		return "", err
	}
	g := guardPaths{home: a.home, claude: claude, user: os.Getenv("HOME")}
	if g.transcript(file) {
		return "transcript_write", nil
	}
	if g.stored(file) { // the whole path: it may hold a space
		return "store_path", nil
	}
	if g.commandFile(file) {
		return "command_file", nil
	}
	if paMigrateRun.MatchString(command) { // a Bash command only, no written text
		return "pa_command", nil
	}
	if rule := g.textRule(command); rule != "" {
		return rule, nil
	}
	g.written = true
	if rule := g.textRule(content); rule != "" {
		return rule, nil
	}
	targets := append(writeTarget.FindAllStringSubmatch(command, -1), quotedTarget.FindAllStringSubmatch(command, -1)...)
	for _, m := range targets {
		target := strings.NewReplacer(`"`, "", "'", "").Replace(m[1])
		if g.transcript(target) {
			return "transcript_write", nil
		}
		if g.commandFile(target) {
			return "command_file", nil
		}
	}
	if decodeToShell.MatchString(command) {
		return "decode_to_shell", nil
	}
	return "", nil
}

// guardFields gives the command, file and content of a Bash, Write or Edit
// call; ok is false for another tool. A field that is missing or not a string
// stays "", which matches nothing.
func guardFields(tool string, input map[string]any) (command, file, content string, ok bool) {
	field := func(key string) string {
		s, _ := input[key].(string)
		return s
	}
	switch tool {
	case "Bash":
		return field("command"), "", "", true
	case "Write":
		return "", field("file_path"), field("content"), true
	case "Edit":
		return "", field("file_path"), field("new_string"), true
	}
	return "", "", "", false
}

// guardPaths holds the folders that the guard rules name.
type guardPaths struct {
	home, claude, user string
	written            bool // the text is the content of a Write or an Edit
}

// full writes out the variable or ~ at the start of a path, and resolves "."
// and ".." as text.
func (g guardPaths) full(p string) string {
	name, rest, slash := strings.Cut(p, "/")
	value := map[string]string{"$PA_HOME": g.home, "${PA_HOME}": g.home,
		"$PA_CLAUDE_HOME": g.claude, "${PA_CLAUDE_HOME}": g.claude,
		"~": g.user, "$HOME": g.user, "${HOME}": g.user}[name]
	if value != "" {
		p = value
		if slash {
			p += "/" + rest
		}
	}
	return filepath.Clean(p)
}

// transcript is true for a path under the projects folder of PA_CLAUDE_HOME.
func (g guardPaths) transcript(p string) bool {
	return strings.HasPrefix(g.full(p), filepath.Join(g.claude, "projects")+"/")
}

// commandFile is true for the file of the /pa command; macOS ignores the case.
func (g guardPaths) commandFile(p string) bool {
	return strings.EqualFold(g.full(p), filepath.Join(g.claude, "commands", "pa.md"))
}

// stored is true for a live store file under PA_HOME, or a path in its spool.
func (g guardPaths) stored(p string) bool {
	p = g.full(p)
	if p == g.home+"/spool" || strings.HasPrefix(p, g.home+"/spool/") {
		return true
	}
	lower := strings.ToLower(p)
	return strings.HasPrefix(p, g.home+"/") &&
		(slices.ContainsFunc([]string{".db", ".db-wal", ".db-shm", ".db-journal", "pane.token", "config.json"},
			func(suffix string) bool { return strings.HasSuffix(lower, suffix) }))
}

// textRule gives the rule word that a command or a written text matches: pa at
// a command position, a store path, or a loader that runs the pa binary.
func (g guardPaths) textRule(text string) string {
	if g.runsPA(text, false, 0) {
		return "pa_command"
	}
	loader := loaderWord.MatchString(text)
	for _, token := range pathToken.FindAllString(text, -1) {
		if g.stored(token) {
			return "store_path"
		}
		if base := filepath.Base(token); loader && (base == "pa" || base == "plotarmor") {
			return "run_binary"
		}
	}
	return ""
}

// runsPA is true when pa act or pa hook is at a command position of text, or of
// the quoted text of a shell in it. elsewhere says that a PA_HOME word in front
// of that shell aims the command at another store.
func (g guardPaths) runsPA(text string, elsewhere bool, depth int) bool {
	// The end of the last shell text, whose own positions are read there: one for
	// the positions of the command and one for those inside a quoted word. A text
	// that only names a shell must not hide the real shell after it.
	var read [2]int
	place, plain := quotedText(text), !g.written && plainQuotes(text)
	for _, at := range commandStart.FindAllStringIndex(text, -1) {
		m := paCommand.FindStringSubmatch(text[at[1]:])
		if m == nil {
			continue
		}
		// Another PA_HOME aims the command at another store; the last word counts.
		away := elsewhere
		for _, word := range frontWords.FindAllString(m[1], -1) {
			if name, ok := strings.CutPrefix(word, "-u"); ok && strings.TrimSpace(name) == "PA_HOME" {
				away = false // env takes the variable away: pa uses the default store
			}
			if value, ok := strings.CutPrefix(word, "PA_HOME="); ok {
				value = strings.NewReplacer(`"`, "", "'", "").Replace(value)
				away = value != "" && g.full(value) != g.home // pa reads an empty value as the default
			}
		}
		quoted, runs := place(at[1])
		if quoted && !runs && plain {
			continue // a commit message or a grep pattern
		}
		if m[3] == "" {
			// Written text can name the bare words: `pa hook`, (pa act). So can a
			// quoted text that no shell runs, such as a commit message.
			named := g.written && depth == 0 && m[1] == "" && (m[2] == "`" || m[2] == ")") ||
				quoted && !runs && strings.TrimSpace(m[2]) != ""
			if !away && !named {
				return true
			}
			continue
		}
		from, in := at[1]+len(m[0]), btoi(quoted)
		if from < read[in] || depth == shellDepth || from == len(text) || (text[from] != '\'' && text[from] != '"') {
			continue
		}
		word := shellWord.FindString(text[from:])
		read[in] = from + len(word)
		if g.runsPA(unquote(word), away, depth+1) {
			return true
		}
	}
	return false
}

// plainQuotes is true when no part of the command runs a quoted text of it, and
// when the quotes are sure. A comment, a here-document or $'...' can hold a quote
// that the shell reads in another way, and a shell can get the text as an
// argument or through a pipe.
func plainQuotes(text string) bool {
	var rest strings.Builder
	last := 0
	for _, part := range shellQuoting.FindAllStringIndex(text, -1) {
		word := text[part[0]:part[1]]
		if word[0] == '\'' && part[0] > 0 && text[part[0]-1] == '$' {
			return false
		}
		rest.WriteString(text[last:part[0]])
		if !strings.ContainsAny(word, " \t\r\n") {
			word = unquote(word) // a command name can be in quotes
		} else {
			word = "."
		}
		rest.WriteString(word)
		last = part[1]
	}
	rest.WriteString(text[last:])
	return !textRunner.MatchString(rest.String())
}

// quotedText gives a test for a place in text: is it inside a quoted part, and
// does it come after a command substitution of that part, so that the shell runs
// it? The places must come in rising order. A quote with no end quotes nothing.
func quotedText(text string) func(at int) (quoted, runs bool) {
	parts := shellQuoting.FindAllStringIndex(text, -1)
	seen, sub := -1, len(text) // the part that sub is about, and its first substitution
	return func(at int) (quoted, runs bool) {
		for len(parts) > 0 && parts[0][1] <= at {
			parts = parts[1:]
		}
		if len(parts) == 0 || parts[0][0] >= at {
			return false, false
		}
		if from, to := parts[0][0], parts[0][1]; seen != from {
			seen, sub = from, len(text)
			if text[from] == '"' {
				if m := substitution.FindStringSubmatchIndex(text[from:to]); m != nil {
					sub = from + m[2]
				}
			}
		}
		return true, sub < at
	}
}

// unquote gives the text that a shell reads from a quoted word.
func unquote(word string) string {
	return shellQuoting.ReplaceAllStringFunc(word, func(q string) string {
		switch q[0] {
		case '\'':
			return q[1 : len(q)-1]
		case '"':
			return quotedEscape.ReplaceAllString(q[1:len(q)-1], "$1")
		}
		return q[1:]
	})
}

// briefCheck denies, once per session and text, a main-chat brief that names a
// bad entry id (9.8).
func (a *app) briefCheck(in hookInput, input map[string]any) (denied bool, err error) {
	var text string
	switch in.ToolName {
	case "Task", "Agent":
		text, _ = input["prompt"].(string)
	case "Bash":
		if command, _ := input["command"].(string); headlessRun.MatchString(command) {
			text = command
		}
	}
	ids, list, err := a.badIDs(text)
	// A session_id that cannot name a file cannot be flagged, so it passes.
	if err != nil || len(ids) == 0 || !markSID.MatchString(in.SessionID) {
		return false, err
	}

	dir := filepath.Join(a.home, "tmp", "brief")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return false, err
	}
	mark := filepath.Join(dir, fmt.Sprintf("%s-%x", in.SessionID, sha256.Sum256([]byte(text))))
	fields := map[string]any{"sid": in.SessionID, "tool": in.ToolName, "ids": ids, "agent_id": ""}
	f, err := os.OpenFile(mark, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		a.logEvent("brief_bad_id_override", fields)
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := errors.Join(f.Chmod(0o600), f.Close()); err != nil {
		return false, err
	}
	if err := a.deny("Plot Armor: the brief names ids that do not exist or are not active: " + strings.Join(list, ", ") +
		". Fix the brief (pa brief) and launch again; the same text passes the second time."); err != nil {
		return false, err
	}
	a.logEvent("brief_bad_id", fields)
	return true, nil
}

// badIDs gives the ids of text, of a registered prefix, whose entry is neither
// active nor proposed with hold 0. list is the same ids as the reason shows them.
func (a *app) badIDs(text string) (ids, list []string, err error) {
	seen := map[string]bool{}
	for _, id := range idRun.FindAllString(text, -1) {
		m := fullID.FindStringSubmatch(id)
		if m == nil || seen[id] {
			continue
		}
		seen[id] = true
		key, err := a.projectKey(m[1])
		if err != nil {
			return nil, nil, err
		}
		if key == "" {
			continue
		}
		entry, err := a.entry(key, "id", id)
		if err != nil {
			return nil, nil, err
		}
		if entry["status"] == "active" || (entry["status"] == "proposed" && entry["hold"] == int64(0)) {
			continue
		}
		shown := id
		if entry["status"] == "archived" {
			next, err := a.resolve(id)
			if err != nil {
				return nil, nil, err
			}
			if next != nil {
				shown = fmt.Sprintf("%s -> %s", id, next)
			}
		}
		ids, list = append(ids, id), append(list, shown)
	}
	return ids, list, nil
}
