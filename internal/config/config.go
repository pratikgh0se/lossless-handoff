// Package config writes config.json (LLD G.3).
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

var defaults = map[string]any{
	"mode":                    "capture",
	"distill_daily_cap":       100,
	"weekly_limit_tokens":     nil,
	"usage_alert_share":       0.02,
	"priority_pass_model":     "fable",
	"meaning_search":          true,
	"interactive_entrypoints": []string{"cli", "claude-desktop"},
	"harness_scripted_owner":  false,
	"status_compose":          "",
	"export_vault":            false,
	"export_common":           false,
	"gate2_checker":           "",
}

// Ensure writes config.json with the defaults. An existing file is not rewritten.
func Ensure(home string) error {
	path := filepath.Join(home, "config.json")
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	data, err := json.MarshalIndent(defaults, "", "  ")
	if err != nil {
		return err
	}
	// A temp file (mode 0600) and a link: no reader sees half a file.
	f, err := os.CreateTemp(filepath.Join(home, "tmp"), "config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(data, '\n'))
	if err = errors.Join(err, f.Chmod(0o600), f.Close()); err != nil {
		return err
	}
	if err := os.Link(f.Name(), path); !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}

// InteractiveEntrypoints is config.interactive_entrypoints (4.3).
func InteractiveEntrypoints(home string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(home, "config.json"))
	if err != nil {
		return nil, err
	}
	var c struct {
		Entrypoints []string `json:"interactive_entrypoints"`
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	if c.Entrypoints == nil {
		return defaults["interactive_entrypoints"].([]string), nil
	}
	return c.Entrypoints, nil
}
