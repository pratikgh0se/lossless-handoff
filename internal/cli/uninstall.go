package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
)

const uninstallReason = "removed hooks stay loaded until the session restarts (UNVERIFIED C10); " +
	"restart this chat to unload the Plot Armor hooks"

// installRec is the part of install.json that uninstall reads (P20 step 6).
type installRec struct {
	Pa       string           `json:"pa"`
	Settings lenient          `json:"settings"`
	Backup   any              `json:"backup"`
	After    string           `json:"settings_sha256_after"`
	Added    []map[string]any `json:"added"`
	Created  struct {
		HooksKey bool     `json:"hooks_key"`
		Events   []string `json:"events"`
	} `json:"created"`
	CommandFile   lenient `json:"command_file"`
	CommandSHA256 string  `json:"command_sha256"`
	// Of a switch (15.2 step 5 d); uninstallback.go reads them.
	State      lenient         `json:"state"`
	Old        json.RawMessage `json:"old_entries"`
	LineBefore json.RawMessage `json:"status_line_before"`
}

// lenient is a string field that stays empty when the JSON value is not a string,
// so a forged record reaches the install_record_mismatch check and not a decode error.
type lenient string

func (l *lenient) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*l = lenient(s)
	}
	return nil
}

// checkRecord compares the record with the paths that uninstall computes itself
// (F28-U1, U2, U6). It refuses install_record_mismatch and touches nothing.
func (a *app) checkRecord(rec *installRec, fromBackup bool) error {
	claude, err := paths.ClaudeHome()
	if err != nil {
		return err
	}
	settings := filepath.Join(claude, "settings.json")
	commands := filepath.Join(claude, "commands")
	command := filepath.Join(commands, "pa.md")
	bad := map[string]bool{}
	if string(rec.Settings) != settings {
		bad["settings"] = true
	}
	if string(rec.CommandFile) != command {
		bad["command_file"] = true
	}
	if isLink(claude) {
		bad["settings"], bad["command_file"] = true, true
	}
	if isLink(settings) {
		bad["settings"] = true
	}
	if isLink(commands) || isLink(command) {
		bad["command_file"] = true
	}
	if fromBackup && !a.backupInPlace(rec.Backup) {
		bad["backup"] = true
	}
	if len(bad) == 0 {
		return nil
	}
	fields := make([]string, 0, len(bad))
	for f := range bad {
		fields = append(fields, f)
	}
	slices.Sort(fields)
	return a.refuse("install_record_mismatch", map[string]any{"fields": fields})
}

// isLink reports a path that is itself a link (not followed).
func isLink(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// backupInPlace reports a backup that is null, a regular file directly in
// PA_HOME/backups once links are resolved, or a missing path directly there.
func (a *app) backupInPlace(backup any) bool {
	if backup == nil {
		return true
	}
	b, ok := backup.(string)
	if !ok || !filepath.IsAbs(b) {
		return false
	}
	dir := filepath.Join(a.home, "backups")
	real, err := filepath.EvalSymlinks(b)
	if errors.Is(err, fs.ErrNotExist) {
		return filepath.Dir(filepath.Clean(b)) == dir
	} else if err != nil {
		return false
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	fi, err := os.Stat(real)
	return err == nil && fi.Mode().IsRegular() && filepath.Dir(real) == realDir
}

// uninstall is `pa uninstall [--from-backup]` (P25).
func (a *app) uninstall(args []string) error {
	if ok, err := a.notBuilt(args, "--purge", "--remove-md"); ok {
		return err
	}
	fromBackup, err := parseUninstallArgs(args)
	if err != nil {
		return err
	}
	unlock, err := a.lockSwitch()
	if err != nil {
		return err
	}
	defer unlock()
	rec, err := a.loadInstall()
	if err != nil {
		return err
	}
	if err := a.checkRecord(&rec, fromBackup); err != nil {
		return err
	}
	current, readErr := os.ReadFile(string(rec.Settings))
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		return readErr
	}
	after, removed, missing, back, err := a.newSettings(fromBackup, current, readErr, &rec)
	if err != nil {
		return err
	}
	diff := unifiedDiff(string(current), after, "settings.json", "settings.json (after)")
	// A missing settings.json is made only for the 0.25 entries that go back.
	write := (readErr == nil || len(back.restored) > 0) && after != string(current)
	err = writeUninstalled(string(rec.Settings), after, write, func() error { return sameFile(string(rec.Settings), current, readErr) })
	if errors.Is(err, errMoved) {
		return a.refuse("settings_changed", nil)
	} else if err != nil {
		return err
	}
	commandFile, launchd, err := a.finishUninstall(&rec)
	if err != nil {
		return err
	}

	a.logEvent("uninstall", map[string]any{"from_backup": fromBackup, "status": "applied", "removed": len(removed)})
	out := map[string]any{"status": "applied", "from_backup": fromBackup, "removed": removed,
		"missing": missing, "diff": diff, "command_file": commandFile, "launchd": launchd,
		"restart_list": a.restartList(uninstallReason)}
	if !fromBackup {
		out["restored"], out["kept"], out["status_line"] = back.restored, back.kept, back.statusLine
	}
	return a.printJSON(out)
}

// sameFile gives errMoved if another program changed path after the read that
// gave data and readErr.
func sameFile(path string, data []byte, readErr error) error {
	if err := switchStop("uninstall temp"); err != nil {
		return err
	}
	now, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if (err == nil) != (readErr == nil) || !bytes.Equal(now, data) {
		return errMoved
	}
	return nil
}

// writeUninstalled is the one write of settings.json of an uninstall.
func writeUninstalled(settings, after string, write bool, check func() error) error {
	if write {
		if err := writeSettings(settings, after, check); err != nil {
			return err
		}
	}
	return switchStop("uninstall settings")
}

// finishUninstall sets the mode capture, removes the command file, unloads the
// nightly job when it is on, and removes install.json, in this order.
func (a *app) finishUninstall(rec *installRec) (string, map[string]any, error) {
	if err := config.SetCapture(a.home); err != nil {
		return "", nil, err
	}
	if err := switchStop("uninstall mode"); err != nil {
		return "", nil, err
	}
	commandFile, err := removeCommandFile(rec)
	if err != nil {
		return "", nil, err
	}
	if err := switchStop("uninstall command"); err != nil {
		return "", nil, err
	}
	launchd, err := unloadIfEnabled()
	if err != nil {
		return "", nil, err
	}
	if err := switchStop("uninstall launchd"); err != nil {
		return "", nil, err
	}
	return commandFile, launchd, os.Remove(filepath.Join(a.home, "install.json"))
}

// parseUninstallArgs reads the flags of `pa uninstall`.
func parseUninstallArgs(args []string) (bool, error) {
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fromBackup := flags.Bool("from-backup", false, "")
	rest, err := parse(flags, args)
	if err != nil || len(rest) > 0 {
		return false, usageError("usage: pa uninstall [--from-backup]")
	}
	return *fromBackup, nil
}

// loadInstall reads install.json or refuses with not_installed.
func (a *app) loadInstall() (installRec, error) {
	var rec installRec
	data, err := os.ReadFile(filepath.Join(a.home, "install.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return rec, a.refuse("not_installed", nil)
	} else if err != nil {
		return rec, err
	}
	return rec, json.Unmarshal(data, &rec)
}

// checkBackup reads the backup for --from-backup. It refuses when the backup
// is missing, when settings.json changed after the install, or when the backup
// lacks the 0.25 entries that a switch took out.
func (a *app) checkBackup(rec *installRec, current []byte, readErr error) ([]byte, error) {
	var backup []byte
	var err error
	path, _ := rec.Backup.(string) // checkRecord left only null or a string
	if rec.Backup != nil {
		backup, err = os.ReadFile(path)
	}
	if rec.Backup == nil || errors.Is(err, fs.ErrNotExist) {
		return nil, a.refuse("no_backup", nil)
	} else if err != nil {
		return nil, err
	}
	if readErr != nil || sha256Hex(current) != rec.After || losesOld(rec, backup) {
		return nil, a.refuse("settings_changed", map[string]any{
			"diff": unifiedDiff(string(backup), string(current), "settings.json", "settings.json (after)")})
	}
	return backup, nil
}

// newSettings returns the new settings text, the entries removed, the entries
// missing and, with no flag, what went back.
func (a *app) newSettings(fromBackup bool, current []byte, readErr error, rec *installRec) (after string,
	removed, missing []map[string]any, back wayBack, err error) {
	if fromBackup {
		backup, err := a.checkBackup(rec, current, readErr)
		return string(backup), rec.Added, []map[string]any{}, back, err
	}
	if after, removed, missing, err = removeHooks(current, rec); err == nil {
		after, back, err = a.putBack(after, rec)
	}
	return after, removed, missing, back, err
}

// removeCommandFile removes the pa command file when it is unchanged.
func removeCommandFile(rec *installRec) (string, error) {
	cmd, err := os.ReadFile(string(rec.CommandFile))
	if err != nil {
		return "absent", nil
	}
	if sha256Hex(cmd) != rec.CommandSHA256 {
		return "kept", nil
	}
	if err := os.Remove(string(rec.CommandFile)); err != nil {
		return "", err
	}
	return "removed", nil
}

// unloadIfEnabled unloads the launchd job unless PA_NO_LAUNCHD=1.
func unloadIfEnabled() (map[string]any, error) {
	launchd := map[string]any{"label": launchdLabel, "state": "skipped"}
	if os.Getenv("PA_NO_LAUNCHD") != "1" {
		if err := unloadLaunchd(); err != nil {
			return nil, err
		}
		launchd["state"] = "unloaded"
	}
	return launchd, nil
}

// removeHooks takes the recorded pa groups out of settings.json (P25 plain). It
// returns the new text, the entries removed and the entries not found.
func removeHooks(current []byte, rec *installRec) (string, []map[string]any, []map[string]any, error) {
	if current == nil {
		current = []byte("{}")
	}
	tree, err := parseOrdered(current)
	if err != nil {
		return "", nil, nil, err
	}
	root, ok := tree.(*omap)
	if !ok {
		return "", nil, nil, errors.New("settings.json: not an object")
	}
	hooks, _ := rootHooks(root)
	removed, missing := []map[string]any{}, []map[string]any{}
	for _, e := range rec.Added {
		if removeGroup(hooks, rec, e) {
			removed = append(removed, e)
		} else {
			missing = append(missing, e)
		}
	}
	dropEmptyHooks(root, hooks, rec)
	return canonical(root), removed, missing, nil
}

// removeGroup takes the recorded pa group e out of hooks and reports if it was found.
func removeGroup(hooks *omap, rec *installRec, e map[string]any) bool {
	if hooks == nil {
		return false
	}
	event, _ := e["event"].(string)
	matcher, _ := e["matcher"].(string)
	command, _ := e["command"].(string)
	want := canonical(paGroup(rec.Pa, matcher, strings.TrimPrefix(command, rec.Pa+" hook ")))
	list, ok := hooks.vals[event].([]any)
	if !ok {
		return false
	}
	for i, g := range list {
		if canonical(g) == want {
			hooks.set(event, append(list[:i:i], list[i+1:]...))
			return true
		}
	}
	return false
}

// dropEmptyHooks deletes the event lists and the hooks key that install created and that are now empty.
func dropEmptyHooks(root, hooks *omap, rec *installRec) {
	if hooks == nil {
		return
	}
	for _, event := range rec.Created.Events {
		if list, ok := hooks.vals[event].([]any); ok && len(list) == 0 {
			hooks.delete(event)
		}
	}
	if rec.Created.HooksKey && len(hooks.keys) == 0 {
		root.delete("hooks")
	}
}

func rootHooks(root *omap) (*omap, bool) {
	v, _ := root.get("hooks")
	h, ok := v.(*omap)
	return h, ok
}

// unloadLaunchd unloads the job with the launchctl on PATH and removes the plist (P23).
func unloadLaunchd() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	plist := filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist")
	if _, err := os.Stat(plist); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "launchctl", "unload", plist)
	cmd.WaitDelay = 200 * time.Millisecond
	cmd.Run() // a job that is not loaded is no error here
	return os.Remove(plist)
}

// delete removes key k from the ordered object m.
func (m *omap) delete(k string) {
	delete(m.vals, k)
	m.keys = slices.DeleteFunc(m.keys, func(x string) bool { return x == k })
}
