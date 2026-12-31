package cli

// `pa install --switch` (LLD 15.2 step 5): the operation question and the dry
// run. Neither one changes a setting or the mode. The run with --confirm is not
// built yet.

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// oldHooks mark the hook commands of 0.25 (15.2 step 5 f).
var oldHooks = []string{"postcompact-inject.py", "precompact-handoff.py", "handoff-nudge.py", "auto-recall.py",
	"recall.py session-end"}

// isOldHook reports a hook command of 0.25.
func isOldHook(command string) bool {
	return slices.ContainsFunc(oldHooks, func(s string) bool { return strings.Contains(command, s) })
}

const (
	switchReason = "new hooks load at session start (UNVERIFIED C10); restart this chat, so that it drops the 0.25 hooks"
	bothReason   = "has both hook sets: until its restart it can get two blocks"

	statusSet     = "set"
	statusForeign = "kept: settings.json has a statusLine of another program"
)

// isSwitch reports a --switch flag, in each form that the flag package takes.
func isSwitch(args []string) bool {
	return slices.ContainsFunc(args, func(arg string) bool {
		name, _, _ := strings.Cut(arg, "=")
		return name == "--switch" || name == "-switch"
	})
}

// switchCmd is `pa install --switch [--dry-run | --confirm <qid>]`.
func (a *app) switchCmd(args []string) error {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	sw := flags.Bool("switch", false, "")
	dry := flags.Bool("dry-run", false, "")
	flags.String("confirm", "", "")
	rest, err := parse(flags, args)
	confirm := false
	flags.Visit(func(f *flag.Flag) { confirm = confirm || f.Name == "confirm" })
	if err != nil || len(rest) > 0 || !*sw || *dry && confirm {
		return usageError("usage: pa install --switch [--dry-run | --confirm <qid>]")
	}
	if confirm {
		if os.Getenv("CLAUDECODE") == "1" || os.Getenv("CLAUDE_CODE_SESSION_ID") != "" {
			a.logEvent("guard_deny", map[string]any{"rule": "migrate_in_chat"})
			return a.refuse("in_chat", nil)
		}
		return a.refuse("not_built", nil)
	}
	if err := a.checkSwitchStage(); err != nil {
		return err
	}
	if *dry {
		return a.switchDryRun()
	}
	return a.askSwitch()
}

// checkSwitchStage refuses a switch with no finished import or no capture
// install. The resume and the repair of a switched install (15.2) go before
// checkStage, which refuses it as already_live.
func (a *app) checkSwitchStage() error {
	if err := a.checkStage(); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(a.home, "install.json")); errors.Is(err, fs.ErrNotExist) {
		return a.refuse("wrong_stage", nil)
	} else if err != nil {
		return err
	}
	return nil
}

// checkSwitchReady refuses with the first part of the 12.4 switch condition that
// is false, after an open rollback.
func (a *app) checkSwitchReady() error {
	if _, err := os.Lstat(a.rollbackRecordPath()); err == nil {
		return a.refuse("rollback_open", nil)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_, _, unreviewed, err := a.reviewCounts()
	if err != nil {
		return err
	}
	if len(unreviewed) > 0 {
		return a.refuse("unreviewed_rules", map[string]any{"projects": unreviewed})
	}
	reason, extra, err := a.switchCondition()
	if err != nil || reason == "" {
		return err
	}
	return a.refuse(reason, extra)
}

// askSwitch asks the operation question of the switch (15.3). It names the
// number of 0.25 hook entries and of md files.
func (a *app) askSwitch() error {
	if err := a.checkSwitchReady(); err != nil {
		return err
	}
	_, data, err := readSettings()
	if err != nil {
		return err
	}
	p, err := switchSettings(data, "")
	if err != nil {
		return err
	}
	files, err := a.mdFiles()
	if err != nil {
		return err
	}
	return a.askOperation(fmt.Sprintf("switch entries:%d files:%d", p.removed, len(files)),
		fmt.Sprintf("switch to live: Plot Armor starts to give the rules, and 0.25 stops. The number of 0.25 hook "+
			"entries that go out of settings.json: %d. The number of md files that get the critical rules: %d.",
			p.removed, len(files)))
}

// switchDryRun prints what the switch would do and writes nothing.
func (a *app) switchDryRun() error {
	pa, err := a.checkPaPath()
	if err != nil {
		return err
	}
	settings, data, err := readSettings()
	if err != nil {
		return err
	}
	p, err := switchSettings(data, pa)
	if err != nil {
		return err
	}
	delta, err := a.deltaCounts()
	if err != nil {
		return err
	}
	files, err := a.mdFiles()
	if err != nil {
		return err
	}
	recent, older, err := a.switchRestartList()
	if err != nil {
		return err
	}
	return a.printJSON(map[string]any{"status": "dry_run", "mode": "live", "settings": settings, "delta": delta,
		"diff":        unifiedDiff(p.before, p.after, "settings.json", "settings.json (after)"),
		"status_line": p.statusLine, "md_files": files, "restart_list": recent, "may still be open": older})
}

// readSettings gives the path of settings.json and its text, "{}" if it is missing.
func readSettings() (path string, data []byte, err error) {
	claude, err := paths.ClaudeHome()
	if err != nil {
		return "", nil, err
	}
	path = filepath.Join(claude, "settings.json")
	data, err = os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, []byte("{}"), nil
	}
	return path, data, err
}

// switchText is settings.json before and after the switch, both in canonical form.
type switchText struct {
	before, after string
	removed       int    // the 0.25 hook entries that go out
	statusLine    string // statusSet or statusForeign
}

// switchSettings makes the text of settings.json after the switch: the 0.25
// hook entries go out, and `pa statusline` is set if there is no statusLine.
func switchSettings(data []byte, pa string) (p switchText, err error) {
	tree, err := parseOrdered(data)
	if err != nil {
		return p, fmt.Errorf("settings.json: %w", err)
	}
	root, ok := tree.(*omap)
	if !ok {
		return p, errors.New("settings.json: not an object")
	}
	p.before = canonical(root)
	if p.removed, err = dropOldHooks(root); err != nil {
		return p, err
	}
	p.statusLine = setStatusLine(root, pa+" statusline")
	p.after = canonical(root)
	return p, nil
}

// dropOldHooks takes the 0.25 handlers out of the hooks of root and returns
// their number. A group that gets empty by this goes out.
func dropOldHooks(root *omap) (removed int, err error) {
	v, ok := root.get("hooks")
	if !ok {
		return 0, nil
	}
	hooks, ok := v.(*omap)
	if !ok {
		return 0, errors.New("settings.json: hooks is not an object")
	}
	for _, event := range hooks.keys {
		groups, ok := hooks.vals[event].([]any)
		if !ok {
			return 0, fmt.Errorf("settings.json: hooks.%s is not a list", event)
		}
		kept := []any{}
		for _, group := range groups {
			n, empty := dropFromGroup(group)
			removed += n
			if !empty {
				kept = append(kept, group)
			}
		}
		hooks.set(event, kept)
	}
	return removed, nil
}

// dropFromGroup takes the 0.25 handlers out of one group. empty reports a group
// that lost its last handler by this.
func dropFromGroup(group any) (removed int, empty bool) {
	g, ok := group.(*omap)
	if !ok {
		return 0, false
	}
	v, _ := g.get("hooks")
	handlers, ok := v.([]any)
	if !ok {
		return 0, false
	}
	kept := slices.DeleteFunc(slices.Clone(handlers), func(h any) bool {
		m, ok := h.(*omap)
		if !ok {
			return false
		}
		command, _ := m.vals["command"].(string)
		return isOldHook(command)
	})
	removed = len(handlers) - len(kept)
	if removed > 0 {
		g.set("hooks", kept)
	}
	return removed, removed > 0 && len(kept) == 0
}

// setStatusLine sets the status line command if root has no statusLine. One of
// another program stays (11.3).
func setStatusLine(root *omap, command string) string {
	if v, ok := root.get("statusLine"); ok {
		if m, ok := v.(*omap); ok && m.vals["command"] == command {
			return statusSet
		}
		return statusForeign
	}
	line := newOmap()
	line.set("type", "command")
	line.set("command", command)
	root.set("statusLine", line)
	return statusSet
}

// mdFiles is the md files that md sync writes at the switch: those of the
// targets that have active critical entries.
func (a *app) mdFiles() ([]string, error) {
	targets, err := a.mdTargets()
	if err != nil {
		return nil, err
	}
	files := []string{}
	for _, t := range targets {
		path := store.Path(a.home, t.key)
		if !slices.Contains(a.files, path) {
			continue
		}
		entries, err := criticalEntries(path)
		if err != nil {
			return nil, err
		}
		if len(entries) > 0 && (t.root == "" || !shadowsAgents(t)) {
			files = append(files, t.path)
		}
	}
	return files, nil
}

// ledgerDelta is what a delta would find in one imported ledger.
type ledgerDelta struct {
	Key     string `json:"key"`
	New     int    `json:"new"`
	Changed int    `json:"changed"`
	Gone    int    `json:"gone"`
}

// deltaCounts reads and compares the imported ledgers as `pa migrate run
// --delta` does, and writes nothing.
func (a *app) deltaCounts() ([]ledgerDelta, error) {
	_, records, err := a.finishedRuns()
	if err != nil {
		return nil, err
	}
	prefixes, err := importedLedgers(records)
	if err != nil {
		return nil, err
	}
	from, err := resolveFrom("")
	if err != nil {
		return nil, err
	}
	order, missing, _, err := a.deltaOrder("", from, prefixes)
	if err != nil {
		return nil, err
	}
	counts := []ledgerDelta{}
	for _, in := range append(order, missing...) {
		c, err := a.countDelta(in, prefixes[in.planned.Key])
		if err != nil {
			return nil, err
		}
		counts = append(counts, c)
	}
	slices.SortFunc(counts, func(x, y ledgerDelta) int { return strings.Compare(x.Key, y.Key) })
	return counts, nil
}

func (a *app) countDelta(in ledgerImport, prefix string) (c ledgerDelta, err error) {
	c.Key = in.planned.Key
	proj, err := a.projectOf(prefix)
	if err != nil {
		return c, err
	}
	db, err := store.OpenRead(store.Path(a.home, proj.Key))
	if err != nil {
		return c, err
	}
	defer db.Close()
	var out deltaOutput
	added, changed, err := compareLines(db, c.Key, in.fresh, &out)
	if err != nil {
		return c, err
	}
	for _, line := range added {
		if _, ok := a.entryOf(proj, c.Key, line); ok { // the delta leaves a line with no text
			c.New++
		}
	}
	c.Changed, c.Gone = len(changed), len(out.Gone)
	return c, nil
}

// switchRestartList is the restart list of the switch: a chat that started
// after the capture install has both hook sets.
func (a *app) switchRestartList() (recent, older []map[string]any, err error) {
	data, err := os.ReadFile(filepath.Join(a.home, "install.json"))
	if err != nil {
		return nil, nil, err
	}
	var rec struct {
		At string `json:"installed_at"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, nil, fmt.Errorf("install.json: %w", err)
	}
	installed, err := time.Parse(time.RFC3339Nano, rec.At)
	if err != nil {
		return nil, nil, fmt.Errorf("install.json: installed_at: %w", err)
	}
	return a.chatList(func(started string) string {
		if at, err := time.Parse(time.RFC3339Nano, started); err == nil && at.After(installed) {
			return bothReason
		}
		return switchReason
	})
}

// rollbackRecordPath is the record of a rollback. It is open while it is there.
func (a *app) rollbackRecordPath() string {
	return filepath.Join(a.home, "migrate", "rollback.json")
}
