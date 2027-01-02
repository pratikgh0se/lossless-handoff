package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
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
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
)

const launchdLabel = "com.plotarmor.nightly"

var safePathRE = regexp.MustCompile(`^[A-Za-z0-9_.+/-]+$`)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// writeAtomic writes a file through a temp file in its folder and a rename. A
// check runs just before the rename, and its error keeps the file as it is.
func writeAtomic(path string, data []byte, perm os.FileMode, checks ...func() error) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".pa-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone after the rename
	_, err = f.Write(data)
	if err = errors.Join(err, f.Chmod(perm), f.Close()); err != nil {
		return err
	}
	for _, check := range checks {
		if err := check(); err != nil {
			return err
		}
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

// jobPath is the PATH of the launchd job: launchd gives a job only the system
// folders, so the folder of the model program is added. A program that is found
// through a relative folder of PATH gives an error, and no folder is added.
func jobPath() string {
	path := "/usr/bin:/bin:/usr/sbin:/sbin"
	if bin, err := exec.LookPath("claude"); err == nil {
		path += ":" + filepath.Dir(bin)
	}
	return path
}

// plistText is the launchd job (P23).
func plistText(pa string) string {
	var path strings.Builder
	_ = xml.EscapeText(&path, []byte(jobPath())) // a Builder gives no error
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
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key>
		<string>` + path.String() + `</string>
	</dict>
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

// restartList is P24, the list of uninstall: the transcripts that were written in the last 24 hours.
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

// parseInstallArgs reads the flags of `pa install` and returns --dry-run.
func parseInstallArgs(args []string) (bool, error) {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	capture := flags.Bool("capture", false, "")
	dry := flags.Bool("dry-run", false, "")
	rest, err := parse(flags, args)
	if err != nil || len(rest) > 0 || !*capture {
		return false, usageError("usage: pa install --capture [--dry-run]")
	}
	return *dry, nil
}

// checkNotLive refuses an install over a switched one (15.2). A record that
// cannot be read could be one, so it stops the run.
func (a *app) checkNotLive() error {
	data, err := os.ReadFile(filepath.Join(a.home, "install.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var rec struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return fmt.Errorf("install.json: %w", err)
	}
	if rec.State == "live" || rec.State == "switching" {
		return a.refuse("already_live", nil)
	}
	return nil
}

// checkStage holds the first refusals: no switched install (15.2), and a run
// must be finished (P19).
func (a *app) checkStage() error {
	if err := a.checkNotLive(); err != nil {
		return err
	}
	if done, err := a.finishedRun(); err != nil {
		return err
	} else if !done {
		return a.refuse("wrong_stage", nil)
	}
	return nil
}

// checkPaPath is the second P19 refusal: the path of this binary must be safe.
func (a *app) checkPaPath() (string, error) {
	pa, err := os.Executable()
	if err != nil {
		return "", err
	}
	if pa, err = filepath.Abs(pa); err != nil {
		return "", err
	}
	if !safePathRE.MatchString(pa) || filepath.Base(pa) != "pa" {
		return "", a.refuse("bad_path", nil)
	}
	return pa, nil
}

// checkCommandFile is the third P19 refusal: commands/pa.md must be absent or ours.
func (a *app) checkCommandFile(commandFile, pa string) error {
	if data, err := os.ReadFile(commandFile); err == nil && string(data) != commandText(pa) {
		return a.refuse("command_exists", nil)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// checkDoctor is the fourth P19 refusal: doctor must pass.
func (a *app) checkDoctor(leftOut ...string) ([]check, map[string]any, error) {
	checks, failed := a.runChecks()
	checks = slices.DeleteFunc(checks, func(c check) bool { return slices.Contains(leftOut, fmt.Sprint(c["name"])) })
	failed = slices.DeleteFunc(failed, func(name string) bool { return slices.Contains(leftOut, name) })
	preflight := map[string]any{"ok": len(failed) == 0, "checks": checks}
	if len(failed) > 0 {
		return nil, nil, a.refuse("doctor_failed", map[string]any{"doctor": preflight})
	}
	return checks, preflight, nil
}

// settingsPlan is the change to settings.json that install makes.
type settingsPlan struct {
	old      []byte
	existed  bool
	after    string
	diff     string
	added    []map[string]any
	hooksKey bool
	events   []string
}

// planSettings reads settings.json and adds the hooks in memory (P20).
func planSettings(settings, pa string) (*settingsPlan, error) {
	p := &settingsPlan{old: []byte("{}")}
	if data, err := os.ReadFile(settings); err == nil {
		p.old, p.existed = data, true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	tree, err := parseOrdered(p.old)
	if err != nil {
		return nil, err
	}
	root, ok := tree.(*omap)
	if !ok {
		return nil, errors.New("settings.json: not an object")
	}
	before := canonical(root)
	if p.added, p.hooksKey, p.events, err = addHooks(root, pa); err != nil {
		return nil, err
	}
	p.after = canonical(root)
	p.diff = unifiedDiff(before, p.after, "settings.json", "settings.json (after)")
	return p, nil
}

// backupIfExisted backs up the old settings.json; the result is nil if there was none.
func (a *app) backupIfExisted(p *settingsPlan) (any, error) {
	if !p.existed {
		return nil, nil
	}
	path, err := a.backupSettings(p.old)
	if err != nil {
		return nil, err
	}
	return path, nil
}

// writeSettings writes the new settings.json; a link stays and its target is written.
func writeSettings(settings, after string, checks ...func() error) error {
	perm := os.FileMode(0o600)
	if info, err := os.Stat(settings); err == nil {
		perm = info.Mode().Perm()
	}
	target := settings
	if resolved, err := filepath.EvalSymlinks(settings); err == nil {
		target = resolved
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	return writeAtomic(target, []byte(after), perm, checks...)
}

// writeCommandFile writes commands/pa.md (P22).
func writeCommandFile(commandFile, pa string) error {
	if err := os.MkdirAll(filepath.Dir(commandFile), 0o755); err != nil {
		return err
	}
	return writeAtomic(commandFile, []byte(commandText(pa)), 0o644)
}

// installFiles names the files of one install, for its record.
type installFiles struct {
	pa, settings, commandFile string
	plan                      *settingsPlan
	backup                    any
}

// installRecord is the text of install.json (P24).
func (a *app) installRecord(f installFiles, launchdState any) ([]byte, error) {
	pa, settings, commandFile, p, backup := f.pa, f.settings, f.commandFile, f.plan, f.backup
	var shaBefore any
	if p.existed {
		shaBefore = sha256Hex(p.old)
	}
	return json.MarshalIndent(map[string]any{"version": 1, "mode": "capture", "installed_at": a.now.Format(logx.TimeFormat),
		"pa": pa, "settings": settings, "settings_existed": p.existed, "backup": backup,
		"settings_sha256_before": shaBefore, "settings_sha256_after": sha256Hex([]byte(p.after)), "added": p.added,
		"created": map[string]any{"hooks_key": p.hooksKey, "events": p.events}, "command_file": commandFile,
		"command_sha256": sha256Hex([]byte(commandText(pa))), "launchd": launchdState}, "", "  ")
}

// install is `pa install --capture [--dry-run]` (P19 to P24).
func (a *app) install(args []string) error {
	if isSwitch(args) {
		return a.switchCmd(args)
	}
	dry, err := parseInstallArgs(args)
	if err != nil {
		return err
	}
	if err := a.checkStage(); err != nil {
		return err
	}
	pa, err := a.checkPaPath()
	if err != nil {
		return err
	}
	claude, err := paths.ClaudeHome()
	if err != nil {
		return err
	}
	commandFile := filepath.Join(claude, "commands", "pa.md")
	if err := a.checkCommandFile(commandFile, pa); err != nil {
		return err
	}
	checks, preflight, err := a.checkDoctor()
	if err != nil {
		return err
	}

	settings := filepath.Join(claude, "settings.json")
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	launchd := map[string]any{"label": launchdLabel, "state": "skipped", "plist_text": plistText(pa),
		"plist": filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist")}
	recent, older, err := a.captureRestartList(installReason)
	if err != nil {
		return err
	}
	out := map[string]any{"status": "applied", "mode": "capture", "dry_run": dry, "pa": pa, "settings": settings,
		"backup": nil, "added": []map[string]any{}, "diff": "", "command_file": commandFile, "launchd": launchd,
		"restart_list": recent, "may still be open": older, "doctor": preflight}
	if hooks := checks[3]; hooks["state"] == "installed" {
		return a.keepInstall(out, dry)
	}

	p, err := planSettings(settings, pa)
	if err != nil {
		return err
	}
	out["added"], out["diff"] = p.added, p.diff
	if os.Getenv("PA_NO_LAUNCHD") != "1" {
		launchd["state"] = "planned"
	}
	if dry {
		out["status"] = "dry_run"
		return a.finishInstall(out, len(p.added))
	}
	return a.applyInstall(out, pa, settings, commandFile, p)
}

// keepInstall ends an install that has no hook to add: it sets the mode only.
func (a *app) keepInstall(out map[string]any, dry bool) error {
	if dry {
		out["status"] = "dry_run"
	} else if err := config.SetCapture(a.home); err != nil {
		return err
	}
	return a.finishInstall(out, 0)
}

// applyInstall does the writes of a real install, in this order: backup, mode
// capture, settings.json, install.json (launchd planned), commands/pa.md, launchd,
// install.json again (launchd loaded).
func (a *app) applyInstall(out map[string]any, pa, settings, commandFile string, p *settingsPlan) error {
	backup, err := a.backupIfExisted(p)
	if err != nil {
		return err
	}
	// Before the hooks, so that no hook of this install sees another mode.
	if err := config.SetCapture(a.home); err != nil {
		return err
	}
	if err := writeSettings(settings, p.after); err != nil {
		return err
	}
	launchd := out["launchd"].(map[string]any)
	files := installFiles{pa: pa, settings: settings, commandFile: commandFile, plan: p, backup: backup}
	// The record is written right after settings.json, before commands/pa.md
	// and launchctl, so that a failed pa.md write or a failed or hung load
	// leaves a record that uninstall can undo (the launchd state stays planned).
	if err := a.writeInstallRecord(files, launchd["state"]); err != nil {
		return err
	}
	if err := writeCommandFile(commandFile, pa); err != nil {
		return err
	}
	if os.Getenv("PA_NO_LAUNCHD") != "1" {
		if err := loadLaunchd(launchd["plist"].(string), plistText(pa)); err != nil {
			return err
		}
		launchd["state"] = "loaded"
		if err := a.writeInstallRecord(files, launchd["state"]); err != nil {
			return err
		}
	}
	out["backup"] = backup
	checks, failed := a.runChecks()
	out["doctor"] = map[string]any{"ok": len(failed) == 0, "checks": checks}
	return a.finishInstall(out, len(p.added))
}

// finishInstall logs and prints the result of an install that did not refuse.
func (a *app) finishInstall(out map[string]any, added int) error {
	a.logEvent("install", map[string]any{"mode": "capture", "dry_run": out["dry_run"], "status": out["status"], "added": added})
	return a.printJSON(out)
}

// backupSettings copies the old settings.json to backups/settings-<ts>.json.
func (a *app) backupSettings(data []byte) (string, error) {
	return a.backupFile("settings", data)
}

// backupFile writes data to a new file backups/<name>-<ts>.json.
func (a *app) backupFile(name string, data []byte) (string, error) {
	dir := filepath.Join(a.home, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	ts := a.now.Format("20060102T150405Z")
	path := filepath.Join(dir, name+"-"+ts+".json")
	for n := 2; ; n++ {
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			break
		}
		path = filepath.Join(dir, name+"-"+ts+"-"+strconv.Itoa(n)+".json")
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "launchctl", "load", plist)
	cmd.WaitDelay = 200 * time.Millisecond
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl load: %v: %s", err, out)
	}
	return nil
}

// writeInstallRecord writes PA_HOME/install.json with the given launchd state.
func (a *app) writeInstallRecord(f installFiles, launchdState any) error {
	record, err := a.installRecord(f, launchdState)
	if err != nil {
		return err
	}
	return a.writeFile(filepath.Join(a.home, "install.json"), append(record, '\n'))
}
