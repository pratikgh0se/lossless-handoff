package cli

// The end of `pa install --switch` (LLD 15.2 step 5 f to h): settings.json, md
// sync, the state `live` and the report. It needs only install.json, the present
// files and the mode, so it asks for no answer and also ends a resume.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/mdsync"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// switchRestarts is how often (f) starts again for a settings.json that changes
// under it.
const switchRestarts = 3

// switchError stops a switch after the mode is live: the state stays `switching`.
type switchError string

func (e switchError) Error() string { return string(e) }

var errMoved = errors.New("settings.json changed during the write")

// switchRecord is what the end of a switch reads from install.json.
type switchRecord struct {
	PA      string          `json:"pa"`
	Old     []oldEntry      `json:"old_entries"`
	Backups json.RawMessage `json:"switch_backups"`
	// Question is the id of the operation question of the run that made the record.
	Question string `json:"question"`
}

func (a *app) switchRecord() (rec switchRecord, err error) {
	data, err := os.ReadFile(filepath.Join(a.home, "install.json"))
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return rec, fmt.Errorf("install.json: %w", err)
	}
	return rec, nil
}

// setRecord sets one key of install.json; each other key stays.
func (a *app) setRecord(key string, value any) error {
	path := filepath.Join(a.home, "install.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var record map[string]json.RawMessage
	if err := json.Unmarshal(data, &record); err != nil {
		return fmt.Errorf("install.json: %w", err)
	}
	if record[key], err = json.Marshal(value); err != nil {
		return err
	}
	if data, err = json.MarshalIndent(record, "", "  "); err != nil {
		return err
	}
	return a.writeFile(path, append(data, '\n'))
}

// finishSwitch ends a switch after the mode is live. extra holds what a resume
// adds to the report.
func (a *app) finishSwitch(extra map[string]any) error {
	rec, err := a.switchRecord()
	if err != nil {
		return err
	}
	path, p, err := a.writeSwitchSettings(rec.PA)
	var stop switchError
	if errors.As(err, &stop) {
		a.logEvent("error", map[string]any{"message": stop.Error()})
		if err := a.printJSON(map[string]any{"status": "error", "error": stop.Error(), "state": "switching"}); err != nil {
			return err
		}
		return errRefused // exit 1
	} else if err != nil {
		return err
	}
	if err := switchStop("settings"); err != nil {
		return err
	}
	files, notWritten, err := a.switchMD()
	if err != nil {
		return err
	}
	if err := switchStop("md"); err != nil {
		return err
	}
	if err := a.setRecord("state", "live"); err != nil {
		return err
	}
	if err := switchStop("state"); err != nil {
		return err
	}
	out := map[string]any{"status": "applied", "mode": "live", "settings": path,
		"diff":        unifiedDiff(p.before, p.after, "settings.json", "settings.json (after)"),
		"status_line": p.statusLine, "md_files": files, "not_written": notWritten}
	maps.Copy(out, extra)
	return a.reportSwitch(out, len(p.removed))
}

// writeSwitchSettings is step (f): the new text is made from the present file,
// its 0.25 entries are in the record before the write, and a file that another
// program changes under it is made again.
func (a *app) writeSwitchSettings(pa string) (path string, p switchText, err error) {
	for range 1 + switchRestarts {
		var data []byte
		if path, data, err = readSettings(); err != nil {
			return path, p, err
		}
		if p, err = switchSettings(data, pa); err != nil {
			return path, p, switchError(err.Error())
		}
		if !hasPaHook(data) { // without them the 0.25 entries are the only system
			return path, p, switchError("the Plot Armor hooks are not in settings.json: run pa uninstall, then pa install --capture")
		}
		if p.before == p.after {
			return path, p, nil
		}
		if err := a.recordEntries(p.removed); err != nil {
			return path, p, err
		}
		err = writeSettings(path, p.after, func() error { return unchanged(data) })
		if !errors.Is(err, errMoved) {
			return path, p, err
		}
	}
	return path, p, switchError("settings_changed")
}

// hasPaHook reports a pa hook in a text that switchSettings has read.
func hasPaHook(data []byte) bool {
	var root map[string]any
	if json.Unmarshal(data, &root) != nil {
		return false
	}
	handlers, _ := paHandlers(root)
	return len(handlers) > 0
}

// unchanged is the last check before the rename of settings.json.
func unchanged(data []byte) error {
	if err := switchStop("temp"); err != nil {
		return err
	}
	_, now, err := readSettings()
	if err == nil && !bytes.Equal(now, data) {
		return errMoved
	}
	return err
}

// recordEntries adds to old_entries each entry that is not there. The record only
// grows.
func (a *app) recordEntries(found []oldEntry) error {
	rec, err := a.switchRecord()
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, e := range rec.Old {
		key, err := entryKey(e)
		if err != nil {
			return err
		}
		seen[key] = true
	}
	all := rec.Old
	for _, e := range found {
		key, err := entryKey(e)
		if err != nil {
			return err
		}
		if !seen[key] {
			all = append(all, e)
		}
	}
	if len(all) == len(rec.Old) {
		return nil
	}
	if err := a.setRecord("old_entries", all); err != nil {
		return err
	}
	return switchStop("entries")
}

// entryKey is one entry without the layout of its handler.
func entryKey(e oldEntry) (string, error) {
	handler, err := parseOrdered(e.Handler)
	if err != nil {
		return "", fmt.Errorf("install.json: old_entries: %w", err)
	}
	return fmt.Sprintf("%q %v %s", e.Event, e.Matcher, canonical(handler)), nil
}

// switchMD is step (g): md sync for each file of mdFiles. A file that is not
// written is listed and does not stop the run.
func (a *app) switchMD() (files, notWritten []map[string]any, err error) {
	want, err := a.mdFiles()
	if err != nil {
		return nil, nil, err
	}
	targets, err := a.mdTargets()
	if err != nil {
		return nil, nil, err
	}
	files, notWritten = []map[string]any{}, []map[string]any{}
	for _, t := range targets {
		if !slices.Contains(want, t.path) {
			continue
		}
		result := a.syncResult(t)
		files = append(files, map[string]any{"path": t.path, "result": result})
		if result != mdsync.OK {
			notWritten = append(notWritten, map[string]any{"path": t.path, "reason": result})
		}
	}
	return files, notWritten, nil
}

// syncResult syncs one file and gives its state, or why it has none.
func (a *app) syncResult(t mdTarget) string {
	since := a.clock().Format(logx.TimeFormat) // an older row is of an earlier run
	if err := a.syncFile(t); err != nil {
		a.logEvent("error", map[string]any{"message": "md sync: " + err.Error()})
		return err.Error()
	}
	rows, err := query(store.Path(a.home, "common"), "SELECT state FROM md_files WHERE path = ? AND synced_at >= ?", t.path, since)
	if err != nil {
		return err.Error()
	}
	if len(rows) == 0 { // syncFile makes no row if another run holds the file
		return "lock_timeout"
	}
	return rowText(rows[0])("state")
}

// reportSwitch is step (h) after the state `live`: doctor, the restart list and
// the launchd jobs of 0.25. A failed check does not take the switch back.
func (a *app) reportSwitch(out map[string]any, removed int) error {
	rec, err := a.switchRecord()
	if err != nil {
		return err
	}
	checks, failed := a.runChecks()
	recent, older, err := a.switchRestartList()
	if err != nil {
		return err
	}
	jobs, err := oldJobs()
	if err != nil {
		return err
	}
	out["doctor"] = map[string]any{"ok": len(failed) == 0, "checks": checks}
	out["backups"], out["restart_list"], out["may still be open"], out["launchd_jobs"] = rec.Backups, recent, older, jobs
	a.logEvent("install", map[string]any{"mode": "live", "status": "applied", "state": "live", "removed": removed})
	return a.printJSON(out)
}

// oldJobs lists the launchd jobs of 0.25 that exist. It only reads the folder:
// pa never touches these jobs (15.2 step 7).
func oldJobs() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	found, err := filepath.Glob(filepath.Join(home, "Library", "LaunchAgents", "com.lossless-handoff.*.plist"))
	return append([]string{}, found...), err
}
