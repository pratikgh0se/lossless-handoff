// Package config writes config.json (LLD G.3).
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	// A temp file and a link: no reader sees half a file.
	tmp, err := writeTemp(home, defaults)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if err := os.Link(tmp, path); !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}

// SetCapture writes mode "capture" to config.json (15.2).
func SetCapture(home string) error { return setMode(home, "capture") }

// SetLive writes mode "live" to config.json (15.2 step 5).
func SetLive(home string) error { return setMode(home, "live") }

// setMode writes the mode. The other keys of a file that holds a JSON object
// stay. A file that cannot be read as one is written again with the defaults.
func setMode(home, mode string) error {
	value := maps.Clone(defaults)
	value["mode"] = mode
	var all map[string]json.RawMessage
	path := filepath.Join(home, "config.json")
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &all) == nil && all != nil {
		all["mode"] = json.RawMessage(strconv.Quote(mode))
		return Replace(home, all)
	}
	return Replace(home, value)
}

// Defaults is the object that Ensure writes.
func Defaults() (all map[string]json.RawMessage, err error) {
	data, err := json.Marshal(defaults)
	if err != nil {
		return nil, err
	}
	return all, json.Unmarshal(data, &all)
}

// Replace writes value as config.json, through a temp file and a rename.
func Replace(home string, value any) error {
	tmp, err := writeTemp(home, value)
	if err != nil {
		return err
	}
	defer os.Remove(tmp) // gone after the rename
	return os.Rename(tmp, filepath.Join(home, "config.json"))
}

// writeTemp writes value to a new file (mode 0600) in PA_HOME/tmp and returns its path.
func writeTemp(home string, value any) (string, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(filepath.Join(home, "tmp"), "config-*")
	if err != nil {
		return "", err
	}
	_, err = f.Write(append(data, '\n'))
	if err = errors.Join(err, f.Chmod(0o600), f.Close()); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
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

// Mode is config.mode (15.2): "live" only for the exact JSON string "live".
// Each other value, no value and a file that cannot be read are "capture". The
// error is always nil.
func Mode(home string) (string, error) {
	var all map[string]json.RawMessage
	data, err := os.ReadFile(filepath.Join(home, "config.json"))
	if err == nil && json.Unmarshal(data, &all) == nil && string(all["mode"]) == `"live"` {
		return "live", nil
	}
	return "capture", nil
}

// DistillDailyCap is config.distill_daily_cap: model calls per cap day (7.6).
func DistillDailyCap(home string) (int, error) { return read[int](home, "distill_daily_cap") }

// InteractiveEntrypoints is config.interactive_entrypoints (4.3).
func InteractiveEntrypoints(home string) ([]string, error) {
	return read[[]string](home, "interactive_entrypoints")
}

// DefaultEntrypoints is the default of config.interactive_entrypoints.
func DefaultEntrypoints() []string {
	list, _ := defaults["interactive_entrypoints"].([]string)
	return slices.Clone(list)
}

// MeaningSearch is config.meaning_search (4.7).
func MeaningSearch(home string) (bool, error) { return read[bool](home, "meaning_search") }
