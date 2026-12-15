package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
)

const launchdLabel = "com.plotarmor.nightly"

var safePathRE = regexp.MustCompile(`^[A-Za-z0-9_.+/-]+$`)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// writeAtomic writes a file through a temp file in its folder and a rename.
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".pa-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone after the rename
	_, err = f.Write(data)
	if err = errors.Join(err, f.Chmod(perm), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// finishedRun is true when run.json has at least one run (P14).
func (a *app) finishedRun() (bool, error) {
	data, err := os.ReadFile(filepath.Join(a.home, "migrate", "run.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	var rec struct {
		Runs []json.RawMessage `json:"runs"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return false, err
	}
	return len(rec.Runs) > 0, nil
}

// commandText is the text of commands/pa.md (P22).
func commandText(pa string) string {
	return "---\ndescription: Run a Plot Armor command\n---\nRun `" + pa + " $ARGUMENTS` with the Bash tool and show its output as it is.\n"
}

// plistText is the launchd job (P23).
func plistText(pa string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + launchdLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + pa + `</string>
		<string>nightly</string>
	</array>
	<key>StartCalendarInterval</key>
	<dict>
		<key>Hour</key>
		<integer>3</integer>
		<key>Minute</key>
		<integer>30</integer>
	</dict>
</dict>
</plist>
`
}

// paGroup is one pa group of P17, keys in that order.
func paGroup(pa, matcher, word string) *omap {
	handler := newOmap()
	handler.set("type", "command")
	handler.set("command", pa+" hook "+word)
	handler.set("timeout", json.Number("10"))
	group := newOmap()
	if matcher != "" {
		group.set("matcher", matcher)
	}
	group.set("hooks", []any{handler})
	return group
}

// addHooks appends the 7 pa groups to root (P20 step 2). It returns the
// `added` entries and what it created.
func addHooks(root *omap, pa string) (added []map[string]any, hooksKey bool, events []string, err error) {
	hooks := newOmap()
	if v, ok := root.get("hooks"); ok {
		if hooks, ok = v.(*omap); !ok {
			return nil, false, nil, errors.New("settings.json: hooks is not an object")
		}
	} else {
		hooksKey = true
		root.set("hooks", hooks)
	}
	events = []string{}
	for _, e := range hookEntries {
		list := []any{}
		if v, ok := hooks.get(e.event); ok {
			if list, ok = v.([]any); !ok {
				return nil, false, nil, fmt.Errorf("settings.json: hooks.%s is not a list", e.event)
			}
		} else {
			events = append(events, e.event)
		}
		hooks.set(e.event, append(list, paGroup(pa, e.matcher, e.word)))
		var matcher any
		if e.matcher != "" {
			matcher = e.matcher
		}
		added = append(added, map[string]any{"event": e.event, "matcher": matcher,
			"command": pa + " hook " + e.word, "timeout": 10})
	}
	return added, hooksKey, events, nil
}

// restartList is P24: the transcripts that were written in the last 24 hours.
func (a *app) restartList(reason string) []map[string]any {
	list := []map[string]any{}
	claude, err := paths.ClaudeHome()
	if err != nil {
		return list
	}
	files, _ := filepath.Glob(filepath.Join(claude, "projects", "*", "*.jsonl"))
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil || !info.Mode().IsRegular() || info.ModTime().Before(a.now.Add(-24*time.Hour)) {
			continue
		}
		idle := max(0, int(a.now.Sub(info.ModTime())/time.Minute))
		list = append(list, map[string]any{"sid": filepath.Base(f[:len(f)-len(".jsonl")]), "transcript": f,
			"idle_minutes": idle, "reason": reason})
	}
	slices.SortFunc(list, func(x, y map[string]any) int {
		if c := x["idle_minutes"].(int) - y["idle_minutes"].(int); c != 0 {
			return c
		}
		return slices.Compare([]byte(x["transcript"].(string)), []byte(y["transcript"].(string)))
	})
	return list
}

const installReason = "new hooks load at session start (UNVERIFIED C10); restart this chat to load the Plot Armor hooks; " +
	"the pre-tool guard can then deny a tool call"

// install is `pa install --capture [--dry-run]` (P19 to P24).
func (a *app) install(args []string) error {
	if ok, err := a.notBuilt(args, "--switch"); ok {
		return err
	}
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	capture := flags.Bool("capture", false, "")
	dry := flags.Bool("dry-run", false, "")
	rest, err := parse(flags, args)
	if err != nil || len(rest) > 0 || !*capture {
		return usageError("usage: pa install --capture [--dry-run]")
	}

	if done, err := a.finishedRun(); err != nil {
		return err
	} else if !done {
		return a.refuse("wrong_stage", nil)
	}
	pa, err := os.Executable()
	if err != nil {
		return err
	}
	if pa, err = filepath.Abs(pa); err != nil {
		return err
	}
	if !safePathRE.MatchString(pa) || filepath.Base(pa) != "pa" {
		return a.refuse("bad_path", nil)
	}
	claude, err := paths.ClaudeHome()
	if err != nil {
		return err
	}
	commandFile := filepath.Join(claude, "commands", "pa.md")
	if data, err := os.ReadFile(commandFile); err == nil && string(data) != commandText(pa) {
		return a.refuse("command_exists", nil)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	checks, failed := a.runChecks()
	preflight := map[string]any{"ok": len(failed) == 0, "checks": checks}
	if len(failed) > 0 {
		return a.refuse("doctor_failed", map[string]any{"doctor": preflight})
	}

	settings := filepath.Join(claude, "settings.json")
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	launchd := map[string]any{"label": launchdLabel, "state": "skipped", "plist_text": plistText(pa),
		"plist": filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist")}
	out := map[string]any{"status": "applied", "mode": "capture", "dry_run": *dry, "pa": pa, "settings": settings,
		"backup": nil, "added": []map[string]any{}, "diff": "", "command_file": commandFile, "launchd": launchd,
		"restart_list": a.restartList(installReason), "doctor": preflight}
	if hooks := checks[3]; hooks["state"] == "installed" { // nothing to add: write nothing
		return a.finishInstall(out, 0)
	}

	old, existed := []byte("{}"), false
	if data, err := os.ReadFile(settings); err == nil {
		old, existed = data, true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tree, err := parseOrdered(old)
	if err != nil {
		return err
	}
	root, ok := tree.(*omap)
	if !ok {
		return errors.New("settings.json: not an object")
	}
	before := canonical(root)
	added, hooksKey, events, err := addHooks(root, pa)
	if err != nil {
		return err
	}
	after := canonical(root)
	out["added"], out["diff"] = added, unifiedDiff(before, after, "settings.json", "settings.json (after)")
	if os.Getenv("PA_NO_LAUNCHD") != "1" {
		launchd["state"] = "planned"
	}
	if *dry {
		out["status"] = "dry_run"
		return a.finishInstall(out, len(added))
	}

	var backup any
	if existed {
		path, err := a.backupSettings(old)
		if err != nil {
			return err
		}
		backup = path
	}
	perm := os.FileMode(0o600)
	if info, err := os.Stat(settings); err == nil {
		perm = info.Mode().Perm()
	}
	target := settings
	if resolved, err := filepath.EvalSymlinks(settings); err == nil { // a link stays; its target is written
		target = resolved
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	if err := writeAtomic(target, []byte(after), perm); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(commandFile), 0o755); err != nil {
		return err
	}
	if err := writeAtomic(commandFile, []byte(commandText(pa)), 0o644); err != nil {
		return err
	}
	if os.Getenv("PA_NO_LAUNCHD") != "1" {
		if err := loadLaunchd(launchd["plist"].(string), plistText(pa)); err != nil {
			return err
		}
		launchd["state"] = "loaded"
	}

	var shaBefore any
	if existed {
		shaBefore = sha256Hex(old)
	}
	record, err := json.MarshalIndent(map[string]any{"version": 1, "mode": "capture", "installed_at": a.now.Format(logx.TimeFormat),
		"pa": pa, "settings": settings, "settings_existed": existed, "backup": backup,
		"settings_sha256_before": shaBefore, "settings_sha256_after": sha256Hex([]byte(after)), "added": added,
		"created": map[string]any{"hooks_key": hooksKey, "events": events}, "command_file": commandFile,
		"command_sha256": sha256Hex([]byte(commandText(pa))), "launchd": launchd["state"]}, "", "  ")
	if err != nil {
		return err
	}
	if err := a.writeFile(filepath.Join(a.home, "install.json"), append(record, '\n')); err != nil {
		return err
	}
	out["backup"] = backup
	checks, failed = a.runChecks()
	out["doctor"] = map[string]any{"ok": len(failed) == 0, "checks": checks}
	return a.finishInstall(out, len(added))
}

// finishInstall logs and prints the result of an install that did not refuse.
func (a *app) finishInstall(out map[string]any, added int) error {
	a.logEvent("install", map[string]any{"mode": "capture", "dry_run": out["dry_run"], "status": out["status"], "added": added})
	return a.printJSON(out)
}

// backupSettings copies the old settings.json to backups/settings-<ts>.json.
func (a *app) backupSettings(data []byte) (string, error) {
	dir := filepath.Join(a.home, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	ts := a.now.Format("20060102T150405Z")
	path := filepath.Join(dir, "settings-"+ts+".json")
	for n := 2; ; n++ {
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			break
		}
		path = filepath.Join(dir, "settings-"+ts+"-"+strconv.Itoa(n)+".json")
	}
	return path, writeNew(path, data)
}

// loadLaunchd writes the plist and loads it with the launchctl on PATH (P23).
func loadLaunchd(plist, text string) error {
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		return err
	}
	if err := writeAtomic(plist, []byte(text), 0o644); err != nil {
		return err
	}
	if out, err := exec.Command("launchctl", "load", plist).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl load: %v: %s", err, out)
	}
	return nil
}
