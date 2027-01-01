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

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
)

// The parts of a command in front of pa (11.5 layer 3).
const (
	assignWord = "[A-Za-z_][A-Za-z0-9_]*=(?:\"[^\"\n]*\"|'[^'\n]*'|[^\\s;&|(`\"'])*"
	pathPrefix = "(?:[^\\s;&|(`\"'<>]*/)?"
	noBare     = "\\s;&|(`\"'<>" // the signs that no bare word holds
	wordValue  = "[ \t]+(?:\"[^\"\n]*\"|'[^'\n]*'|[^" + noBare + "])+"
	// The words in front of a file that a command writes.
	writeSign = `(?:>(?:>|\|)?\s*|\btee\s+(?:-\S+\s+)*)`
	// The options of a shell in front of its text. One of them holds c.
	shellOption = "(?:[ \t]+(?:[-+][A-Za-z]*[oO][ \t]+[a-z_]+|--(?:rcfile|init-file)" + wordValue + "|[-+][A-Za-z-]+))*"
	shellGiven  = shellOption + "[ \t]+-[A-Za-z]*c[A-Za-z]*(?:[ \t]+pipefail)?" + shellOption
)

// optionWords matches the options of a wrapper word. taking are the letters of
// those with a value, as in wrappers; never are letters of no option.
func optionWords(taking, never string) string {
	return "-(?:[^" + taking + never + noBare + "][^" + noBare + "]*)?|-[" + taking + "](?:[^" + noBare + "]+|" + wordValue + ")"
}

var (
	envWord = pathPrefix + "env(?:[ \t]+(?:" + assignWord + "|" + optionWords("uPC", "S") + "))*"
	// A word that runs the words after it, with its options. env -S runs the
	// words of its value.
	wrapperWord = "(?:" + envWord + "|" + pathPrefix + "(?:command(?:[ \t]+-[p-])*|nohup|exec(?:[ \t]+(?:" + optionWords("a", "") +
		"))*|time(?:[ \t]+(?:" + optionWords("fo", "") + "))*|xargs(?:[ \t]+(?:" + optionWords("nIPLsEJRSda", "") + "))*))"
	envText = envWord + "[ \t]+-S[ \t]*[\"']?[ \t]*"
)

// The patterns of the PreToolUse guard (11.5 layer 3).
var (
	// A command position is the text start or the place after one of these.
	commandStart = regexp.MustCompile("[;&|(`\n\r]|^")
	// Only blanks before the command: a line end is a position of its own.
	// Group 1 holds the words in front, group 2 the sign after pa hook; group 3
	// is set for a shell with -c.
	paCommand = regexp.MustCompile("^[ \t]*(?:(?:if|then|elif|else|while|until|do|!|\\{)[ \t]+)*((?:(?:" + assignWord + "|" + wrapperWord + ")[ \t]+|" + envText + ")*)" + pathPrefix +
		"(?:(?:pa|plotarmor)\\s+(?:act|hook)([\\s;&|()`<>]|$)|((?:sh|bash|zsh)" + shellGiven + "[ \t]+))")
	// One shell word, its quoted parts, and an escape inside double quotes.
	shellWord    = regexp.MustCompile("^(?:'[^']*'|\"(?:\\\\[\\s\\S]|[^\"\\\\])*\"|\\\\[\\s\\S]|[^\\s;&|<>()'\"\\\\])+")
	shellQuoting = regexp.MustCompile("'[^']*'|\"(?:\\\\[\\s\\S]|[^\"\\\\])*\"|\\\\[\\s\\S]")
	quotedEscape = regexp.MustCompile("\\\\([$`\"\\\\])")
	// `pa migrate` with the argument run in any position (rule pa_command). No
	// PA_HOME value makes an exception, and a line end ends the command.
	paMigrateRun = regexp.MustCompile("(?:^|[;&|(`\n\r])[ \t]*(?:[A-Za-z_][A-Za-z0-9_]*=(?:\"[^\"\n]*\"|'[^'\n]*'|\\$\\([^()\n]*\\)|`[^`\n]*`|[^\\s;&|(`\"'])*[ \t]+)*" +
		"(?:[^\\s;&|(`\"'<>]*/)?pa[ \t]+migrate(?:[ \t]+(?:\"[^\"\n]*\"|'[^'\n]*'|[^\\s;&|()`\"'])+)*?[ \t]+run(?:[\\s;&|()`<>]|$)")
	// The words in front of a command, each from its start: -u NAME, NAME=value or another word.
	frontWords   = regexp.MustCompile("(?:-u[ \t]+[A-Za-z_][A-Za-z0-9_]*|" + assignWord + "|[^ \t]+)")
	pathToken    = regexp.MustCompile(`[^\s'";|&<>()]+`)
	writeTarget  = regexp.MustCompile(writeSign + `["']?([^\s'";|&<>()]+)`)
	quotedTarget = regexp.MustCompile(writeSign + `((?:'[^'\n]*'|"[^"\n]*"|[^\s'";|&<>()])+)`) // the whole word
	// The file after >&, and no file for 2>&1. It is no part of writeSign: there the 2>&1 of a quoted
	// text would take the quote with it and hide the sign after it.
	ampersandTarget = regexp.MustCompile(`>&(?:\d+|\s*((?:'[^'\n]*'|"[^"\n]*"|[^\s'";|&<>()])+))`)
	decodeToShell   = regexp.MustCompile(`(base64\s+(-d|-D|--decode)|xxd\s+-r)\b[^|;&]*\|\s*(env\s+(\S+\s+)*)?(\S*/)?(sh|bash|zsh)\b`)
	loaderWord      = regexp.MustCompile(`\b(runpy|importlib)\b`)

	// The option that names the target folder of cp, mv and install.
	targetOption = regexp.MustCompile(`^(?:--target-directory=?|-[A-Za-su-z]*t)(.*)$`)
	inPlace      = regexp.MustCompile(`^(?:-[nErsz]*i|--in-place)`) // of sed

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
	targets = append(targets, ampersandTarget.FindAllStringSubmatch(command, -1)...)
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
	// Last, so that a command that a rule above denies keeps its rule word.
	return g.wordRule(command, targets), nil
}

// wordRule reads the words of a Bash command without their quotes. It gives
// store_path for a word, the value after its = or a redirected file that is a
// store path, and transcript_write for a command that writes a transcript.
// targets are the files that a redirect or tee writes. It does not read the
// text inside a quoted word or a here-document.
func (g guardPaths) wordRule(command string, targets [][]string) string {
	p, _ := parseShell(command) // of a text with no end it gives what it read
	files := p.input
	for _, m := range targets {
		files = append(files, strings.NewReplacer(`"`, "", "'", "").Replace(m[1]))
	}
	if slices.ContainsFunc(files, g.stored) {
		return "store_path"
	}
	for _, words := range p.commands {
		for _, word := range words {
			if _, value, _ := strings.Cut(word, "="); g.stored(word) || g.stored(value) {
				return "store_path"
			}
		}
		if g.writesTranscript(words) {
			return "transcript_write"
		}
	}
	return ""
}

// writesTranscript is true for a dd, sed, cp, mv or install command that changes
// a file under the projects folder, or takes one away.
func (g guardPaths) writesTranscript(words []string) bool {
	// Drop the words in front of the command name. front is not used here: its
	// time is not linear for many env -S words.
	wrapper := "" // the last one: some of its options take the next word
	for len(words) > 0 {
		word := words[0]
		if _, ok := wrappers[filepath.Base(word)]; ok {
			wrapper = filepath.Base(word)
		} else if slices.Contains(wrappers[wrapper], word) {
			words = words[1:] // the value of the option
		} else if !slices.Contains(keywords, word) && !strings.Contains(word, "=") && !strings.HasPrefix(word, "-") {
			break
		}
		words = words[min(1, len(words)):]
	}
	if len(words) == 0 {
		return false
	}
	name, args := filepath.Base(words[0]), words[1:]
	switch name {
	case "dd":
		return slices.ContainsFunc(args, func(arg string) bool {
			path, ok := strings.CutPrefix(arg, "of=")
			return ok && g.transcript(path)
		})
	case "sed":
		return slices.ContainsFunc(args, inPlace.MatchString) && slices.ContainsFunc(args, g.transcript)
	case "cp", "mv", "install":
		var files []string
		target := ""
		for i := 0; i < len(args); i++ {
			if m := targetOption.FindStringSubmatch(args[i]); m != nil {
				target = m[1]
				if target == "" && i+1 < len(args) {
					i++
					target = args[i]
				}
			} else if !strings.HasPrefix(args[i], "-") {
				files = append(files, args[i])
			}
		}
		if target == "" && len(files) > 0 {
			target = files[len(files)-1]
		}
		// A file in a folder is under projects also when the folder is projects.
		under := func(path string) bool { return path != "" && g.transcript(path+"/x") }
		// mv takes each of its sources away.
		return under(target) || name == "mv" && slices.ContainsFunc(files, under)
	}
	return false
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
	inWord             bool // the text is one word of a command: its start is no command position
	budget             *int // the bytes that shellRunsPA may still read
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
	budget := 16*len(text) + 1<<16
	g.budget = &budget
	if g.written && g.runsPA(text, false, 0) || !g.written && g.shellRunsPA(text, false, 0) {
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

// runsPA is the rule for written text, which can be a script or prose, and for a
// command that shellRunsPA cannot read. It is true when pa act or pa hook is at a
// command position of text, or of the quoted text of a shell in it. elsewhere says
// that a PA_HOME word in front of that shell aims the command at another store.
func (g guardPaths) runsPA(text string, elsewhere bool, depth int) bool {
	read := 0 // the end of the last shell text, whose own positions are read there
	inWord := g.inWord
	g.inWord = false
	for _, at := range commandStart.FindAllStringIndex(text, -1) {
		if inWord && at[1] == 0 {
			continue
		}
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
			if word == "-" || word == "-i" {
				away = false // env takes each variable away
			}
			if value, ok := strings.CutPrefix(word, "PA_HOME="); ok {
				value = strings.NewReplacer(`"`, "", "'", "").Replace(value)
				away = value != "" && g.full(value) != g.home // pa reads an empty value as the default
			}
		}
		if m[3] == "" {
			// With a sign after them, the bare words are a name or a pattern, such as
			// (pa act|pa hook), and so is `env pa act`. In one word of a command also their end says no more.
			pattern := (inWord || m[1] == "" && m[2] != "" || m[2] == "\x60") && strings.TrimSpace(m[2]) == m[2]
			if !away && !pattern {
				return true
			}
			continue
		}
		from := at[1] + len(m[0])
		if from < read || depth == shellDepth || from == len(text) || (text[from] != '\'' && text[from] != '"') {
			continue
		}
		word := shellWord.FindString(text[from:])
		read = from + len(word)
		if g.runsPA(unquote(word), away, depth+1) {
			return true
		}
	}
	return false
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
				shown = fmt.Sprintf("%s -> %s", id, owner.Deliver(fmt.Sprint(next)))
			}
		}
		ids, list = append(ids, id), append(list, shown)
	}
	return ids, list, nil
}
