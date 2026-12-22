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

// read gives the value of one key of config.json, or its default.
func read[T any](home, key string) (value T, err error) {
	data, err := os.ReadFile(filepath.Join(home, "config.json"))
	if err != nil {
		return value, err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		return value, err
	}
	if raw, ok := all[key]; ok && string(raw) != "null" {
		err = json.Unmarshal(raw, &value)
		return value, err
	}
	value, _ = defaults[key].(T)
	return value, nil
}

// Mode is config.mode: "capture" or "live" (15.2).
func Mode(home string) (string, error) { return read[string](home, "mode") }

// DistillDailyCap is config.distill_daily_cap: model calls per cap day (7.6).
func DistillDailyCap(home string) (int, error) { return read[int](home, "distill_daily_cap") }

// InteractiveEntrypoints is config.interactive_entrypoints (4.3).
func InteractiveEntrypoints(home string) ([]string, error) {
	return read[[]string](home, "interactive_entrypoints")
}

// MeaningSearch is config.meaning_search (4.7).
func MeaningSearch(home string) (bool, error) { return read[bool](home, "meaning_search") }
