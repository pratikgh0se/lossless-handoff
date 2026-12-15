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
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fromBackup := flags.Bool("from-backup", false, "")
	rest, err := parse(flags, args)
	if err != nil || len(rest) > 0 {
		return usageError("usage: pa uninstall [--from-backup]")
	}
	data, err := os.ReadFile(filepath.Join(a.home, "install.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return a.refuse("not_installed", nil)
	} else if err != nil {
		return err
	}
	var rec installRec
	if err := json.Unmarshal(data, &rec); err != nil {
		return err
	}

	current, readErr := os.ReadFile(rec.Settings)
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		return readErr
	}
	var backup []byte
	if *fromBackup {
		if rec.Backup != nil {
			backup, err = os.ReadFile(*rec.Backup)
		}
		if rec.Backup == nil || errors.Is(err, fs.ErrNotExist) {
			return a.refuse("no_backup", nil)
		} else if err != nil {
			return err
		}
		if readErr != nil || sha256Hex(current) != rec.After {
			return a.refuse("settings_changed", map[string]any{
				"diff": unifiedDiff(string(backup), string(current), "settings.json", "settings.json (after)")})
		}
	}

	removed, missing := rec.Added, []map[string]any{}
	after := string(backup)
	if !*fromBackup {
		if after, removed, missing, err = removeHooks(current, &rec); err != nil {
			return err
		}
	}
	diff := unifiedDiff(string(current), after, "settings.json", "settings.json (after)")
	if readErr == nil && after != string(current) {
		if err := writeSettings(rec.Settings, after); err != nil {
			return err
		}
	}

	commandFile := "absent"
	if cmd, err := os.ReadFile(rec.CommandFile); err == nil {
		commandFile = "kept"
		if sha256Hex(cmd) == rec.CommandSHA256 {
			if err := os.Remove(rec.CommandFile); err != nil {
				return err
			}
			commandFile = "removed"
		}
	}
	launchd := map[string]any{"label": launchdLabel, "state": "skipped"}
	if os.Getenv("PA_NO_LAUNCHD") != "1" {
		if err := unloadLaunchd(); err != nil {
			return err
		}
		launchd["state"] = "unloaded"
	}
	if err := os.Remove(filepath.Join(a.home, "install.json")); err != nil {
		return err
	}

	a.logEvent("uninstall", map[string]any{"from_backup": *fromBackup, "status": "applied", "removed": len(removed)})
	return a.printJSON(map[string]any{"status": "applied", "from_backup": *fromBackup, "removed": removed,
		"missing": missing, "diff": diff, "command_file": commandFile, "launchd": launchd,
		"restart_list": a.restartList(uninstallReason)})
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
		event, _ := e["event"].(string)
		matcher, _ := e["matcher"].(string)
		command, _ := e["command"].(string)
		want := canonical(paGroup(rec.Pa, matcher, strings.TrimPrefix(command, rec.Pa+" hook ")))
		found := false
		if hooks != nil {
			if list, ok := hooks.vals[event].([]any); ok {
				for i, g := range list {
					if canonical(g) == want {
						hooks.set(event, append(list[:i:i], list[i+1:]...))
						found = true
						break
					}
				}
			}
		}
		if found {
			removed = append(removed, e)
		} else {
			missing = append(missing, e)
		}
	}
	if hooks != nil {
		for _, event := range rec.Created.Events {
			if list, ok := hooks.vals[event].([]any); ok && len(list) == 0 {
				hooks.delete(event)
			}
		}
		if rec.Created.HooksKey && len(hooks.keys) == 0 {
			root.delete("hooks")
		}
	}
	return canonical(root), removed, missing, nil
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
