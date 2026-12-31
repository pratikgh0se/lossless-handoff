package cli

// The repair of a switched install whose config.json is missing, damaged or not
// in mode live (LLD 15.2 step 5, "Repair").

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
)

// configBackupRE is the name of a config backup (backupFile): the time and the
// number of a second file of the same second.
var configBackupRE = regexp.MustCompile(`^config-(\d{8}T\d{6}Z)(?:-(\d+))?\.json$`)

// repairMode makes the mode live again and prints what it did. It asks nothing:
// the owner gave the answer at the switch.
func (a *app) repairMode(dry bool) error {
	out, err := a.restoreConfig(dry)
	if err != nil {
		return err
	}
	out["status"] = "dry_run"
	if !dry {
		out["status"] = "repaired"
		a.logEvent("install", map[string]any{"mode": "live", "status": "repaired", "state": "live"})
	}
	return a.printJSON(out)
}

// restoreConfig makes config.json again in mode live. A file that the owner set
// to another mode keeps its keys. A missing or damaged one, and one with only
// the defaults (the file that config.Ensure makes before each command), gets the
// values of the newest backup. A damaged file is moved aside first.
func (a *app) restoreConfig(dry bool) (map[string]any, error) {
	path := filepath.Join(a.home, "config.json")
	out := map[string]any{"backup": nil, "moved": nil}
	all, err := readObject(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		if out["moved"], err = a.moveAside(path, dry); err != nil {
			return nil, err
		}
	}
	defaults, err := config.Defaults()
	if err != nil {
		return nil, err
	}
	if all == nil || sameObject(all, defaults) {
		var from string
		if all, from, err = a.newestConfigBackup(); err != nil {
			return nil, err
		}
		if all != nil {
			out["backup"] = from
		}
	}
	all, out["default_keys"] = fillDefaults(all, defaults)
	all["mode"] = json.RawMessage(`"live"`)
	if dry {
		return out, nil
	}
	return out, config.Replace(a.home, all)
}

// fillDefaults gives each key that all lacks its default value, and lists these
// keys. The mode is set by the repair, so it is not one of them.
func fillDefaults(all, defaults map[string]json.RawMessage) (map[string]json.RawMessage, []string) {
	if all == nil {
		all = map[string]json.RawMessage{}
	}
	filled := []string{}
	for _, key := range slices.Sorted(maps.Keys(defaults)) {
		if _, ok := all[key]; !ok && key != "mode" {
			all[key] = defaults[key]
			filled = append(filled, key)
		}
	}
	return all, filled
}

// readObject reads a file that holds a JSON object.
func readObject(path string) (all map[string]json.RawMessage, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, err
	}
	if all == nil {
		return nil, errors.New("not a JSON object")
	}
	return all, nil
}

// sameObject compares the values of two objects without their layout.
func sameObject(x, y map[string]json.RawMessage) bool {
	a, errA := json.Marshal(x)
	b, errB := json.Marshal(y)
	return errA == nil && errB == nil && string(a) == string(b)
}

// moveAside renames a damaged file into backups, under a name that is free and
// is not the name of a config backup. It deletes nothing.
func (a *app) moveAside(path string, dry bool) (string, error) {
	dir := filepath.Join(a.home, "backups")
	name := filepath.Join(dir, "config.json-"+a.now.Format("20060102T150405Z"))
	to := name
	for n := 2; ; n++ {
		if _, err := os.Lstat(to); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return "", err
		}
		to = name + "-" + strconv.Itoa(n)
	}
	if dry {
		return to, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return to, os.Rename(path, to)
}

// newestConfigBackup is the newest config backup that can be read and holds a
// JSON object; nil if there is none.
func (a *app) newestConfigBackup() (map[string]json.RawMessage, string, error) {
	dir := filepath.Join(a.home, "backups")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, "", err
	}
	order := map[string]string{} // a key that sorts by time and number -> name
	for _, e := range entries {
		if m := configBackupRE.FindStringSubmatch(e.Name()); m != nil {
			n, _ := strconv.Atoi(m[2]) // no number: the first of its second
			order[m[1]+" "+strconv.Itoa(1_000_000+n)] = e.Name()
		}
	}
	keys := slices.Sorted(maps.Keys(order))
	for _, key := range slices.Backward(keys) {
		path := filepath.Join(dir, order[key])
		if all, err := readObject(path); err == nil {
			return all, path, nil
		}
	}
	return nil, "", nil
}
