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
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
)

// The patterns of the PreToolUse guard (11.5 layer 3).
var (
	// A command position is the text start or the place after one of these.
	commandStart = regexp.MustCompile("^|[;&|(`\n\r]")
	// Only blanks before the command: a line end is a position of its own.
	paCommand = regexp.MustCompile("^[ \t]*((?:[A-Za-z_][A-Za-z0-9_]*=(?:\"[^\"\n]*\"|'[^'\n]*'|[^\\s;&|(`\"'])*[ \t]+)*)" +
		"(?:[^\\s;&|(`\"'<>]*/)?(?:pa\\s+(?:act|hook)|plotarmor\\s+act)(?:\\s|$)")
	paHomeWord    = regexp.MustCompile(`(?:^|\s)PA_HOME=("[^"]*"|'[^']*'|\S*)`)
	pathToken     = regexp.MustCompile(`[^\s'";|&<>()]+`)
	writeTarget   = regexp.MustCompile(`(?:>>?\s*|\btee\s+(?:-\S+\s+)*)["']?([^\s'";|&<>()]+)`)
	decodeToShell = regexp.MustCompile(`(base64\s+(-d|-D|--decode)|xxd\s+-r)\b[^|;&]*\|\s*(env\s+(\S+\s+)*)?(\S*/)?(sh|bash|zsh)\b`)
	loaderWord    = regexp.MustCompile(`\b(runpy|importlib)\b`)

	// The brief id check (9.8).
	headlessRun = regexp.MustCompile(`(^|[;&|(]\s*)claude\s+([^;&|]*\s)?(-p|--print)(\s|$)`)
	idRun       = regexp.MustCompile(`[\p{L}\p{N}-]+`)
	markSID     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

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
	// A field that is missing or not a string stays "", which matches nothing.
	field := func(key string) string {
		s, _ := input[key].(string)
		return s
	}
	var command, file, content string
	switch tool {
	case "Bash":
		command = field("command")
	case "Write":
		file, content = field("file_path"), field("content")
	case "Edit":
		file, content = field("file_path"), field("new_string")
	default:
		return "", nil
	}
	claude, err := paths.ClaudeHome()
	if err != nil {
		return "", err
	}
	// full writes out the variable or ~ at the start of a path, and resolves "."
	// and ".." as text.
	user := os.Getenv("HOME")
	full := func(p string) string {
		name, rest, slash := strings.Cut(p, "/")
		value := map[string]string{"$PA_HOME": a.home, "${PA_HOME}": a.home,
			"$PA_CLAUDE_HOME": claude, "${PA_CLAUDE_HOME}": claude,
			"~": user, "$HOME": user, "${HOME}": user}[name]
		if value != "" {
			p = value
			if slash {
				p += "/" + rest
			}
		}
		return filepath.Clean(p)
	}
	transcript := func(p string) bool { return strings.HasPrefix(full(p), filepath.Join(claude, "projects")+"/") }
	stored := func(p string) bool {
		p = full(p)
		return strings.HasPrefix(p, a.home+"/") &&
			(strings.HasSuffix(p, ".db") || strings.HasSuffix(p, "pane.token") || strings.HasSuffix(p, "config.json"))
	}

	if transcript(file) {
		return "transcript_write", nil
	}
	if stored(file) { // the whole path: it may hold a space
		return "store_path", nil
	}
	for _, text := range []string{command, content} {
		for _, at := range commandStart.FindAllStringIndex(text, -1) {
			m := paCommand.FindStringSubmatch(text[at[1]:])
			if m == nil {
				continue
			}
			// Another PA_HOME aims the command at another store.
			other := paHomeWord.FindStringSubmatch(m[1])
			if other == nil || full(strings.NewReplacer(`"`, "", "'", "").Replace(other[1])) == a.home {
				return "pa_command", nil
			}
		}
		loader := loaderWord.MatchString(text)
		for _, token := range pathToken.FindAllString(text, -1) {
			if stored(token) {
				return "store_path", nil
			}
			if base := filepath.Base(token); loader && (base == "pa" || base == "plotarmor") {
				return "run_binary", nil
			}
		}
	}
	for _, m := range writeTarget.FindAllStringSubmatch(command, -1) {
		if transcript(m[1]) {
			return "transcript_write", nil
		}
	}
	if decodeToShell.MatchString(command) {
		return "decode_to_shell", nil
	}
	return "", nil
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
