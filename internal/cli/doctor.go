package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	minClaude   = "2.1.326"
	originFiles = 20
	originBytes = 1 << 20
)

// check is one doctor check (P16): name, status, detail and its extra keys.
type check map[string]any

func newCheck(name, status, detail string, extra ...any) check {
	c := check{"name": name, "status": status, "detail": detail}
	for i := 0; i+1 < len(extra); i += 2 {
		c[extra[i].(string)] = extra[i+1]
	}
	return c
}

// doctor is `pa doctor [--json]` (P16). It writes no file of its own.
func (a *app) doctor(args []string) error {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "")
	rest, err := parse(flags, args)
	if err != nil || len(rest) > 0 {
		return usageError("usage: pa doctor [--json]")
	}

	checks, failed := a.runChecks()
	ok := len(failed) == 0
	a.logEvent("doctor", map[string]any{"ok": ok, "failed": failed})

	if *asJSON {
		if err := a.printJSON(map[string]any{"ok": ok, "checks": checks}); err != nil {
			return err
		}
	} else {
		for _, c := range checks {
			line := fmt.Sprintf("%s: %s", c["name"], c["status"])
			if d := c["detail"].(string); d != "" {
				line += " " + d
			}
			fmt.Fprintln(a.stdout, line)
		}
		fmt.Fprintln(a.stdout, "doctor: "+map[bool]string{true: "ok", false: "fail"}[ok])
	}
	if !ok {
		return errRefused
	}
	return nil
}

// runChecks runs the 12 checks of P16, adds the faults of the switch states and
// names the checks that failed.
func (a *app) runChecks() (checks []check, failed []string) {
	checks = []check{
		newCheck("binary", "ok", binaryVersion()),
		a.checkClaude(),
		a.checkStores(),
		a.checkHooks(),
		a.checkSpool(),
		a.checkOllama(), newCheck("pane", "not available", ""), a.checkDistillerFlags(), a.checkMD(),
		a.checkOrigin(),
		a.checkOwnerSkipped(),
		a.checkLevelDuplicate(),
	}
	checks = append(checks, a.switchFaults()...)
	failed = []string{}
	for _, c := range checks {
		if c["status"] == "fail" {
			failed = append(failed, c["name"].(string))
		}
	}
	return checks, failed
}

func binaryVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "unknown"
}

var versionRE = regexp.MustCompile(`\d+\.\d+\.\d+`)

// versionParts reads "2.1.326" into numbers.
func versionParts(v string) (out [3]int) {
	for i, p := range strings.Split(v, ".") {
		out[i], _ = strconv.Atoi(p)
	}
	return out
}

func (a *app) checkClaude() check {
	bin := os.Getenv("PA_CLAUDE_BIN")
	if bin == "" {
		bin = "claude"
	}
	fail := func(detail string) check { return newCheck("claude", "fail", detail, "version", nil) }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.WaitDelay = 200 * time.Millisecond // a child that keeps stdout open must not hold the doctor past the limit
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return fail("not_found")
	}
	version := versionRE.FindString(string(out))
	if err != nil || version == "" {
		return fail("unreadable")
	}
	have, want := versionParts(version), versionParts(minClaude)
	if slices.Compare(have[:], want[:]) < 0 {
		return fail("too_old")
	}
	return newCheck("claude", "ok", "", "version", version)
}

// checkStores reports the result of the bootstrap check of every store file.
func (a *app) checkStores() check {
	switch {
	case errors.Is(a.storeErr, store.ErrNewer):
		return newCheck("stores", "fail", "schema_version", "files", len(a.files))
	case a.storeErr != nil:
		return newCheck("stores", "fail", "unreadable", "files", len(a.files))
	}
	return newCheck("stores", "ok", "", "files", len(a.files))
}

// pa hook entries of P17, by event.
var hookEntries = []struct{ event, matcher, word string }{
	{"SessionStart", "startup|resume|clear|compact", "session-start"},
	{"UserPromptSubmit", "", "prompt"},
	{"PostToolUse", "Bash|AskUserQuestion", "post-tool"},
	{"PostToolUseFailure", "Bash", "post-tool-failure"},
	{"PreCompact", "", "pre-compact"},
	{"SessionEnd", "", "session-end"},
	{"PreToolUse", "Bash|Write|Edit|Task|Agent", "pre-tool"},
}

var paHandlerRE = regexp.MustCompile(`^(/[^ ]*/pa) hook ([a-z-]+)$`)

func hasKeys(m map[string]any, keys ...string) bool {
	if len(m) != len(keys) {
		return false
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return false
		}
	}
	return true
}

type hookHandler struct{ event, matcher, word, path string }

// readHookSettings reads settings.json. ok is false if it is unreadable;
// missing is true if the file does not exist.
func readHookSettings() (root map[string]any, missing, ok bool) {
	claude, err := paths.ClaudeHome()
	if err != nil {
		return nil, false, false
	}
	data, err := os.ReadFile(filepath.Join(claude, "settings.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true, true
	}
	if err != nil || json.Unmarshal(data, &root) != nil || root == nil {
		return nil, false, false
	}
	return root, false, true
}

// paGroupValid is true for a pa group: its own group, one handler, the keys of P17.
func paGroupValid(group map[string]any, list []any, handler map[string]any) bool {
	matcher, hasMatcher := group["matcher"].(string)
	keys := []string{"hooks"}
	if _, ok := group["matcher"]; ok {
		keys = append(keys, "matcher")
	}
	if !hasMatcher && slices.Contains(keys, "matcher") || hasMatcher && matcher == "" || !hasKeys(group, keys...) {
		return false
	}
	return len(list) == 1 && hasKeys(handler, "type", "command", "timeout") &&
		handler["type"] == "command" && handler["timeout"] == float64(10)
}

// groupHandlers returns the pa handlers of one hook group.
func groupHandlers(event string, group map[string]any) (handlers []hookHandler, valid bool) {
	valid = true
	list, _ := group["hooks"].([]any)
	for _, h := range list {
		handler, _ := h.(map[string]any)
		cmd, _ := handler["command"].(string)
		m := paHandlerRE.FindStringSubmatch(cmd)
		if m == nil {
			continue
		}
		matcher, _ := group["matcher"].(string)
		if !paGroupValid(group, list, handler) {
			valid = false
		}
		handlers = append(handlers, hookHandler{event: event, matcher: matcher, word: m[2], path: m[1]})
	}
	return handlers, valid
}

// paHandlers returns the pa handlers of all events, and whether all are valid.
func paHandlers(root map[string]any) (handlers []hookHandler, valid bool) {
	valid = true
	hooks, _ := root["hooks"].(map[string]any)
	for event, v := range hooks {
		groups, _ := v.([]any)
		for _, g := range groups {
			group, _ := g.(map[string]any)
			hs, ok := groupHandlers(event, group)
			handlers = append(handlers, hs...)
			valid = valid && ok
		}
	}
	return handlers, valid
}

// hookEntriesMatch is true if each expected entry is found once, with one path.
func hookEntriesMatch(handlers []hookHandler) bool {
	for _, want := range hookEntries {
		n := 0
		for _, h := range handlers {
			if h.event == want.event && h.word == want.word && h.matcher == want.matcher && h.path == handlers[0].path {
				n++
			}
		}
		if n != 1 {
			return false
		}
	}
	return true
}

// checkHooks is the `hooks` check (P17).
func (a *app) checkHooks() check {
	mismatch := func(detail string) check { return newCheck("hooks", "fail", detail, "state", "mismatch") }
	root, missing, ok := readHookSettings()
	if !ok {
		return mismatch("settings_unreadable")
	}
	if missing {
		return newCheck("hooks", "ok", "", "state", "not_installed")
	}
	handlers, valid := paHandlers(root)
	if len(handlers) == 0 {
		return newCheck("hooks", "ok", "", "state", "not_installed")
	}
	if !valid || len(handlers) != len(hookEntries) || !hookEntriesMatch(handlers) {
		return mismatch("")
	}
	if info, err := os.Stat(handlers[0].path); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return mismatch("")
	}
	return newCheck("hooks", "ok", "", "state", "installed")
}

func (a *app) checkSpool() check {
	count := func(dir, suffix string) int {
		entries, _ := os.ReadDir(dir)
		n := 0
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), suffix) {
				n++
			}
		}
		return n
	}
	spool := filepath.Join(a.home, "spool")
	n, bad := count(spool, ".json"), count(filepath.Join(spool, "bad"), "")
	status := "ok"
	if n > spoolLimit {
		status = "fail"
	}
	return newCheck("spool", status, "", "count", n, "bad", bad)
}

// checkOrigin is P18: typed records of recent interactive sessions that have
// an origin.kind of human.
func (a *app) checkOrigin() check {
	since := a.now.Add(-7 * 24 * time.Hour).Format(logx.TimeFormat)
	// On a bad store file the common file may still answer; else no session.
	rows, _ := query(store.Path(a.home, "common"), `SELECT transcript FROM sessions
		WHERE interactive = 1 AND last_hook_at >= ? ORDER BY last_hook_at DESC LIMIT ?`, since, originFiles)
	typed, human := 0, 0
	for _, r := range rows {
		path, _ := r["transcript"].(string)
		if !paths.InClaudeProjects(path) {
			continue
		}
		t, h := countTyped(path)
		typed, human = typed+t, human+h
	}
	if typed >= 1 && human == 0 {
		return newCheck("origin", "fail", "no_origin", "typed", typed, "human", human)
	}
	return newCheck("origin", "ok", "", "typed", typed, "human", human)
}

// countTyped counts the typed records (J.1) in the last 1 MiB of a transcript.
func countTyped(path string) (typed, human int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	size, _ := f.Seek(0, io.SeekEnd)
	start := max(0, size-originBytes)
	f.Seek(start, io.SeekStart)
	data, err := io.ReadAll(f)
	if err != nil {
		return 0, 0
	}
	lines := strings.Split(string(data), "\n")
	if start > 0 {
		lines = lines[1:] // the first line is cut
	}
	for _, line := range lines {
		var r struct {
			Type             string `json:"type"`
			PromptID         string `json:"promptId"`
			IsMeta           bool   `json:"isMeta"`
			IsCompactSummary bool   `json:"isCompactSummary"`
			Origin           *struct {
				Kind string `json:"kind"`
			} `json:"origin"`
			Message *struct {
				Content any `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(line), &r) != nil || r.Type != "user" || r.PromptID == "" || r.IsMeta ||
			r.IsCompactSummary || r.Message == nil {
			continue
		}
		if _, isString := r.Message.Content.(string); !isString {
			continue
		}
		typed++
		if r.Origin != nil && r.Origin.Kind == "human" {
			human++
		}
	}
	return typed, human
}

// logLines calls fn with every line of events.jsonl that decodes.
func (a *app) logLines(fn func(map[string]any)) {
	logFileLines(filepath.Join(a.home, "logs", "events.jsonl"), fn)
}

// logFileLines is logLines for one log file, which can be an older one.
func logFileLines(path string, fn func(map[string]any)) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		var m map[string]any
		if json.Unmarshal(line, &m) == nil {
			fn(m)
		}
		if err != nil {
			return
		}
	}
}

func (a *app) checkOwnerSkipped() check {
	since := a.now.Add(-7 * 24 * time.Hour).Format(logx.TimeFormat)
	counts := map[string]int{"not_interactive": 0, "scratch": 0, "missing": 0, "no_origin": 0}
	a.logLines(func(m map[string]any) {
		ts, _ := m["ts"].(string)
		why, _ := m["why"].(string)
		if _, known := counts[why]; m["ev"] == "owner_input_skipped" && ts >= since && known {
			counts[why]++
		}
	})
	return newCheck("owner_input_skipped", "ok", "", "counts", counts)
}

// checkLevelDuplicate gives the pairs of the newest level sweep, and, while the
// log holds no `level_sweep` line, the number of `level_duplicate` lines that
// count (4.7). It never fails.
func (a *app) checkLevelDuplicate() check {
	n, swept := 0, -1
	a.logLines(func(m map[string]any) {
		switch m["ev"] {
		case "level_duplicate":
			if m["kept_critical"] != true {
				n++
			}
		case "level_sweep":
			if pairs, ok := m["pairs"].(float64); ok {
				swept = int(pairs)
			}
		}
	})
	if swept >= 0 {
		n = swept
	}
	return newCheck("level_duplicate", "ok", "", "count", n)
}
