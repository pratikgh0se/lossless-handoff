package cli

import (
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
)

const uninstallReason = "removed hooks stay loaded until the session restarts (UNVERIFIED C10); " +
	"restart this chat to unload the Plot Armor hooks"

// installRec is the part of install.json that uninstall reads (P20 step 6).
type installRec struct {
	Pa       string           `json:"pa"`
	Settings string           `json:"settings"`
	Backup   *string          `json:"backup"`
	After    string           `json:"settings_sha256_after"`
	Added    []map[string]any `json:"added"`
	Created  struct {
		HooksKey bool     `json:"hooks_key"`
		Events   []string `json:"events"`
	} `json:"created"`
	CommandFile   string `json:"command_file"`
	CommandSHA256 string `json:"command_sha256"`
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
	rec, err := a.loadInstall()
	if err != nil {
		return err
	}
	current, readErr := os.ReadFile(rec.Settings)
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		return readErr
	}
	var backup []byte
	if fromBackup {
		if backup, err = a.checkBackup(&rec, current, readErr); err != nil {
			return err
		}
	}
	after, removed, missing, err := newSettings(fromBackup, backup, current, &rec)
	if err != nil {
		return err
	}
	diff := unifiedDiff(string(current), after, "settings.json", "settings.json (after)")
	if readErr == nil && after != string(current) {
		if err := writeSettings(rec.Settings, after); err != nil {
			return err
		}
	}
	commandFile, err := removeCommandFile(&rec)
	if err != nil {
		return err
	}
	launchd, err := unloadIfEnabled()
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(a.home, "install.json")); err != nil {
		return err
	}

	a.logEvent("uninstall", map[string]any{"from_backup": fromBackup, "status": "applied", "removed": len(removed)})
	return a.printJSON(map[string]any{"status": "applied", "from_backup": fromBackup, "removed": removed,
		"missing": missing, "diff": diff, "command_file": commandFile, "launchd": launchd,
		"restart_list": a.restartList(uninstallReason)})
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
// is missing or when settings.json changed after the install.
func (a *app) checkBackup(rec *installRec, current []byte, readErr error) ([]byte, error) {
	var backup []byte
	var err error
	if rec.Backup != nil {
		backup, err = os.ReadFile(*rec.Backup)
	}
	if rec.Backup == nil || errors.Is(err, fs.ErrNotExist) {
		return nil, a.refuse("no_backup", nil)
	} else if err != nil {
		return nil, err
	}
	if readErr != nil || sha256Hex(current) != rec.After {
		return nil, a.refuse("settings_changed", map[string]any{
			"diff": unifiedDiff(string(backup), string(current), "settings.json", "settings.json (after)")})
	}
	return backup, nil
}

// newSettings returns the new settings text, the entries removed and the entries missing.
func newSettings(fromBackup bool, backup, current []byte, rec *installRec) (string, []map[string]any, []map[string]any, error) {
	if fromBackup {
		return string(backup), rec.Added, []map[string]any{}, nil
	}
	return removeHooks(current, rec)
}

// removeCommandFile removes the pa command file when it is unchanged.
func removeCommandFile(rec *installRec) (string, error) {
	cmd, err := os.ReadFile(rec.CommandFile)
	if err != nil {
		return "absent", nil
	}
	if sha256Hex(cmd) != rec.CommandSHA256 {
		return "kept", nil
	}
	if err := os.Remove(rec.CommandFile); err != nil {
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
