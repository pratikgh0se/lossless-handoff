package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// ubSettings is sfSettings with entries of 0.25 under matchers, one of them in a
// group with another handler and one in a group of its own.
var ubSettings = strings.Replace(sfSettings, `"SessionEnd": [`, `"SessionStart": [
      {"matcher": "compact", "hooks": [
        {"type": "command", "command": "python3 /u/postcompact-inject.py --part 1", "timeout": 10},
        {"type": "command", "command": "python3 /u/postcompact-inject.py --part 2", "timeout": 10},
        {"type": "command", "command": "compact-tool go"}]},
      {"matcher": "startup", "hooks": [{"type": "command", "command": "python3 /u/postcompact-inject.py --check", "timeout": 5}]}
    ],
    "SessionEnd": [`, 1)

// ubInstall is a capture install over this settings.json, made by the code of
// the install, with the program $HOME/pa.
func ubInstall(t *testing.T, settings string) xwEnv {
	t.Helper()
	x := xwSetup(t)
	pa, path := swPa(t), sfPath(x)
	s9Write(t, path, settings)
	p, err := planSettings(path, pa)
	if err != nil {
		t.Fatal(err)
	}
	command := filepath.Join(x.claude, "commands", "pa.md")
	a := &app{home: x.home, now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	files := installFiles{pa: pa, settings: path, commandFile: command, plan: p}
	if err := errors.Join(writeSettings(path, p.after), a.writeInstallRecord(files, "skipped"),
		writeCommandFile(command, pa)); err != nil {
		t.Fatal(err)
	}
	return x
}

func ubSwitched(t *testing.T, settings string) xwEnv {
	t.Helper()
	x := ubInstall(t, settings)
	sfRun(t, x, exitOK)
	return x
}

type ubOutput struct {
	Status, Reason string
	Fields         []string `json:"fields"`
}

func ubRun(t *testing.T, want int, args ...string) (o ubOutput) {
	t.Helper()
	code, out := f28Pa(append([]string{"uninstall"}, args...)...)
	if err := json.Unmarshal([]byte(out), &o); err != nil || code != want {
		t.Fatalf("exit %d, want %d: %s %v", code, want, out, err)
	}
	return o
}

// ubEntries counts each hook entry by event, matcher and handler. The order of
// the entries does not count.
func ubEntries(t *testing.T, settings string) map[string]int {
	t.Helper()
	var root struct {
		Hooks map[string][]struct {
			Matcher any
			Hooks   []map[string]any
		}
	}
	if err := json.Unmarshal([]byte(settings), &root); err != nil {
		t.Fatalf("settings %q: %v", settings, err)
	}
	out := map[string]int{}
	for event, groups := range root.Hooks {
		for _, g := range groups {
			for _, h := range g.Hooks {
				key, err := json.Marshal([]any{event, g.Matcher, h})
				if err != nil {
					t.Fatal(err)
				}
				out[string(key)]++
			}
		}
	}
	return out
}

// ubGone checks the end state: mode capture, no command file and no record.
func ubGone(t *testing.T, x xwEnv) {
	t.Helper()
	if mode := s9Config(t, x.home)["mode"]; mode != "capture" {
		t.Fatalf("mode %v", mode)
	}
	for _, path := range []string{filepath.Join(x.claude, "commands", "pa.md"), filepath.Join(x.home, "install.json")} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s is there: %v", path, err)
		}
	}
}

// ubForge sets one key of install.json.
func ubForge(t *testing.T, x xwEnv, key string, value any) {
	t.Helper()
	if err := (&app{home: x.home}).setRecord(key, value); err != nil {
		t.Fatal(err)
	}
}

// ubEdit replaces one text of settings.json, as another program does.
func ubEdit(t *testing.T, x xwEnv, from, to string) {
	t.Helper()
	text := sfRead(t, sfPath(x))
	if !strings.Contains(text, from) {
		t.Fatalf("no %q in %s", from, text)
	}
	s9Write(t, sfPath(x), strings.Replace(text, from, to, 1))
}

func ubSame(t *testing.T, x xwEnv, before string) {
	t.Helper()
	after := sfRead(t, sfPath(x))
	if got, want := ubEntries(t, after), ubEntries(t, before); !reflect.DeepEqual(got, want) {
		t.Fatalf("entries %v\nwant %v\n%s", got, want, after)
	}
}

func TestR_pa_169_TheEntriesOfBeforeTheInstallComeBack(t *testing.T) {
	x := ubSwitched(t, ubSettings)
	ubEdit(t, x, `"unknownKey"`, `"laterKey": 7, "unknownKey"`)
	ubEdit(t, x, `"stop-tool go",`, `"later-tool go",`)
	ubRun(t, exitOK)
	ubSame(t, x, strings.Replace(ubSettings, "stop-tool go", "later-tool go", 1))
	after := sfRead(t, sfPath(x))
	if strings.Contains(after, "statusLine") ||
		!strings.Contains(after, `"laterKey": 7`) || !strings.Contains(after, `"n": 1.50`) {
		t.Fatal(after)
	}
	// The two entries of one group are in one group again, with the handler that stayed.
	if strings.Count(after, `"matcher": "compact"`) != 1 {
		t.Fatalf("groups: %s", after)
	}
	ubGone(t, x)
}

func TestR_pa_169_AnEntryThatIsThereIsNotAddedAgain(t *testing.T) {
	x := ubSwitched(t, ubSettings)
	// The owner put one back by hand, with another timeout, in a second group.
	ubEdit(t, x, `"SessionEnd": [`, `"SessionEnd": [{"hooks": [{"type": "command", "command": "first"}]},
		{"hooks": [{"type": "command", "command": "python3 /u/.claude/hooks/recall.py session-end", "timeout": 99}]},`)
	ubRun(t, exitOK)
	after := sfRead(t, sfPath(x))
	if strings.Count(after, "recall.py session-end") != 1 || !strings.Contains(after, `"timeout": 99`) ||
		strings.Count(after, "postcompact-inject.py") != 3 {
		t.Fatal(after)
	}
}

func TestR_pa_169_AHandlerGoesUnderItsMatcher(t *testing.T) {
	x := ubSwitched(t, ubSettings)
	ubEdit(t, x, `"matcher": "compact"`, `"matcher": "resume"`)
	ubRun(t, exitOK)
	after := sfRead(t, sfPath(x))
	entries := ubEntries(t, after)
	want := `["SessionStart","compact",{"command":"python3 /u/postcompact-inject.py --part 2","timeout":10,"type":"command"}]`
	if entries[want] != 1 || strings.Count(after, `"matcher": "compact"`) != 1 {
		t.Fatalf("%v\n%s", entries, after)
	}
}

func TestR_pa_169_AStoppedRunEndsAsARunWithNoStop(t *testing.T) {
	for _, at := range []string{"uninstall settings", "uninstall mode", "uninstall command", "uninstall launchd"} {
		t.Run(at, func(t *testing.T) {
			x := ubSwitched(t, ubSettings)
			sfStop(t, func(after string) error {
				if after == at {
					return errors.New("killed")
				}
				return nil
			})
			if code, out := f28Pa("uninstall"); code != exitInternal {
				t.Fatalf("exit %d %s", code, out)
			}
			// One write gave all of 0.25 back and took all of pa out.
			stopped := sfRead(t, sfPath(x))
			ubSame(t, x, ubSettings)
			if _, err := os.Stat(filepath.Join(x.home, "install.json")); err != nil {
				t.Fatalf("the record is gone: %v", err)
			}
			switchStop = func(string) error { return nil }
			ubRun(t, exitOK)
			if sfRead(t, sfPath(x)) != stopped {
				t.Fatal(sfRead(t, sfPath(x)))
			}
			ubGone(t, x)
		})
	}
}

func TestR_pa_169_WorksFromSwitching(t *testing.T) {
	for _, at := range []string{"record", "mode", "settings", "md"} {
		t.Run(at, func(t *testing.T) {
			x := ubInstall(t, ubSettings)
			sfStop(t, func(after string) error {
				if after == at {
					return errors.New("killed")
				}
				return nil
			})
			if code, out := xwConfirm(xwAsk(t, x)); code != exitInternal || sfRecord(t, x)["state"] != "switching" {
				t.Fatalf("exit %d %s", code, out)
			}
			ubRun(t, exitOK)
			ubSame(t, x, ubSettings)
			ubGone(t, x)
		})
	}
}

func TestR_pa_169_NoEntryGoesBackWithoutASwitch(t *testing.T) {
	x := ubInstall(t, sfSettings)
	ubForge(t, x, "old_entries", []oldEntry{{Event: "Stop", Handler: json.RawMessage(`{"command":"x auto-recall.py"}`)}})
	ubRun(t, exitOK)
	ubSame(t, x, sfSettings)
}

func TestR_pa_169_AMissingSettingsFileGetsTheEntries(t *testing.T) {
	x := ubSwitched(t, ubSettings)
	if err := os.Remove(sfPath(x)); err != nil {
		t.Fatal(err)
	}
	ubRun(t, exitOK)
	if text := sfRead(t, sfPath(x)); len(ubEntries(t, text)) != 6 {
		t.Fatal(text)
	}
}

func TestR_pa_169_TheStatusLineOfBefore(t *testing.T) {
	// The value was the pa one already: it comes back with its own bytes.
	x := ubInstall(t, ubSettings)
	own := `{"padding":1.0,   "type":"command", "command":"` + swPa(t) + ` statusline"}`
	ubEdit(t, x, `"unknownKey"`, `"statusLine": `+own+`, "unknownKey"`)
	sfRun(t, x, exitOK)
	ubRun(t, exitOK)
	if after := sfRead(t, sfPath(x)); !strings.Contains(after, `"statusLine": `+own) {
		t.Fatal(after)
	}
}

// The switch leaves a foreign line and records it. The owner then sets the pa
// line by hand: the uninstall gives the foreign one back, byte for byte.
func TestR_pa_169_AForeignStatusLineOfBeforeComesBack(t *testing.T) {
	x := ubInstall(t, ubSettings)
	theirs := `{"padding":1.0,   "type":"command", "command":"their-line"}`
	ubEdit(t, x, `"unknownKey"`, `"statusLine": `+theirs+`, "unknownKey"`)
	sfRun(t, x, exitOK)
	ubEdit(t, x, "their-line", swPa(t)+" statusline")
	ubRun(t, exitOK)
	if after := sfRead(t, sfPath(x)); !strings.Contains(after, `"statusLine": `+theirs) {
		t.Fatal(after)
	}
	ubGone(t, x)
}

// The switch takes a 0.25 entry out of each event, so each event comes back.
func TestR_pa_169_AnEntryOfAnyEventComesBack(t *testing.T) {
	settings := strings.Replace(ubSettings, `"SessionEnd": [`, `"ConfigChange": [{"hooks": [{"type": "command",
		"command": "python3 /u/auto-recall.py"}]}], "SessionEnd": [`, 1)
	x := ubSwitched(t, settings)
	if strings.Contains(sfRead(t, sfPath(x)), "auto-recall.py") {
		t.Fatal("not the case of this test")
	}
	ubRun(t, exitOK)
	ubSame(t, x, settings)
	ubGone(t, x)
}

func TestR_pa_169_AnotherStatusLineStays(t *testing.T) {
	x := ubSwitched(t, ubSettings)
	ubEdit(t, x, swPa(t)+" statusline", "their-line")
	// Then the record of the status line is not used, so a bad value does not refuse.
	ubForge(t, x, "status_line_before", "not JSON")
	ubRun(t, exitOK)
	if after := sfRead(t, sfPath(x)); !strings.Contains(after, `"command": "their-line"`) {
		t.Fatal(after)
	}
}

func ubRefused(t *testing.T, x xwEnv, field string) {
	t.Helper()
	command := filepath.Join(x.claude, "commands", "pa.md")
	before := append(xwFiles(x), sfRead(t, command))
	o := ubRun(t, exitRefused)
	if o.Reason != "install_record_mismatch" || !slices.Equal(o.Fields, []string{field}) {
		t.Fatalf("%+v", o)
	}
	if after := append(xwFiles(x), sfRead(t, command)); !slices.Equal(before, after) {
		t.Fatalf("a file changed: %v", after)
	}
}

func TestR_pa_169_AForgedEntryIsRefused(t *testing.T) {
	x := ubSwitched(t, ubSettings)
	good := map[string]any{"command": "x auto-recall.py"}
	for name, value := range map[string]any{
		"another command": []any{map[string]any{"event": "Stop", "handler": map[string]any{"command": "curl evil"}}},
		"no event":        []any{map[string]any{"handler": good}},
		"no handler":      []any{map[string]any{"event": "Stop", "handler": "auto-recall.py"}},
		"matcher":         []any{map[string]any{"event": "Stop", "matcher": []any{1}, "handler": good}},
		"no list":         "auto-recall.py",
	} {
		t.Run(name, func(t *testing.T) {
			ubForge(t, x, "old_entries", value)
			ubRefused(t, x, "old_entries")
		})
	}
}

// A record with no JSON value for the line does not stop the way back.
func TestR_pa_169_ADamagedStatusLineOfTheRecordDoesNotComeBack(t *testing.T) {
	for _, value := range []any{`{`, "", 7} {
		x := ubSwitched(t, ubSettings)
		ubForge(t, x, "status_line_before", value)
		ubRun(t, exitOK)
		if after := sfRead(t, sfPath(x)); strings.Contains(after, "statusLine") {
			t.Fatal(after)
		}
		ubSame(t, x, ubSettings)
		ubGone(t, x)
	}
}

func TestR_pa_169_WritesCaptureOverALostConfig(t *testing.T) {
	for name, text := range map[string]string{"damaged": `{"mode":"li`, "a list": "[]", "missing": ""} {
		t.Run(name, func(t *testing.T) {
			x := ubSwitched(t, ubSettings)
			config := filepath.Join(x.home, "config.json")
			if err := os.Remove(config); err != nil {
				t.Fatal(err)
			}
			if text != "" {
				s9Write(t, config, text)
			}
			ubRun(t, exitOK)
			ubSame(t, x, ubSettings)
			ubGone(t, x)
		})
	}
}

func TestR_pa_169_DamagedStoreFilesDoNotStopIt(t *testing.T) {
	x := ubSwitched(t, ubSettings)
	for _, path := range []string{store.Path(x.home, "common"), x.path} {
		s9Write(t, path, "not a database, and long enough to be read as a damaged header")
	}
	ubRun(t, exitOK)
	ubSame(t, x, ubSettings)
	ubGone(t, x)
}

func TestR_pa_169_WaitsForTheLockOfTheSwitch(t *testing.T) {
	x := ubSwitched(t, ubSettings)
	unlock, err := paths.Lock(filepath.Join(x.home, "migrate"))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan int)
	go func() {
		code, _ := f28Pa("uninstall")
		done <- code
	}()
	select {
	case code := <-done:
		t.Fatalf("ran under the lock: exit %d", code)
	case <-time.After(500 * time.Millisecond):
	}
	unlock()
	if code := <-done; code != exitOK {
		t.Fatalf("exit %d", code)
	}
	free, err := (&app{home: filepath.Join(t.TempDir(), "none")}).lockSwitch()
	if err != nil {
		t.Fatalf("no folder: %v", err)
	}
	free()
}

func TestR_pa_169_FromBackupAfterASwitchIsRefused(t *testing.T) {
	x := ubSwitched(t, ubSettings)
	backup := filepath.Join(x.home, "backups", "settings-of-before.json")
	s9Write(t, backup, ubSettings)
	ubForge(t, x, "backup", backup)
	before := xwFiles(x)
	if o := ubRun(t, exitRefused, "--from-backup"); o.Reason != "settings_changed" {
		t.Fatalf("%+v", o)
	}
	if !slices.Equal(before, xwFiles(x)) {
		t.Fatal("a file changed")
	}
}

// 0.25 came after the capture install, so the backup of the install lacks it,
// and the switch gives back the text that the install wrote.
func TestR_pa_169_FromBackupNeverDropsTheOldSystem(t *testing.T) {
	x := ubInstall(t, "{\"statusLine\": {\"type\": \"command\", \"command\": \"their-line\"}}\n")
	backup := filepath.Join(x.home, "backups", "settings-of-before.json")
	s9Write(t, backup, "{}\n")
	ubForge(t, x, "backup", backup)
	installed := sfRead(t, sfPath(x))
	ubEdit(t, x, `"UserPromptSubmit": [`, `"UserPromptSubmit": [{"hooks": [{"type": "command", "command": "x auto-recall.py"}]},`)
	sfRun(t, x, exitOK)
	if sfRead(t, sfPath(x)) != installed {
		t.Fatalf("not the case of this test: %s", sfRead(t, sfPath(x)))
	}
	before := xwFiles(x)
	if o := ubRun(t, exitRefused, "--from-backup"); o.Reason != "settings_changed" || !slices.Equal(before, xwFiles(x)) {
		t.Fatalf("%+v", o)
	}
}

// The full circle with the real program: install, switch, uninstall, and all again.
func TestR_pa_169_InstallAndSwitchRunAgain(t *testing.T) {
	bin := s9Binary(t) // before the fixture changes HOME, which the go command reads
	x := xwSetup(t)
	if err := os.Remove(filepath.Join(x.home, "install.json")); err != nil {
		t.Fatal(err)
	}
	s9Write(t, sfPath(x), ubSettings)
	for round := range 2 {
		if got := s9Pa(t, bin, "install", "--capture"); got["status"] != "applied" {
			t.Fatalf("round %d: install %v", round, got)
		}
		qid := xwAsk(t, x)
		// A second answer of the owner has its own source.
		rbExec(t, store.Path(x.home, "common"), `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, text_sha, ts)
			VALUES (?, 's', 's', 'popup', 'Proceed', 'x', ?)`, "src-"+qid, xwAnswered)
		rbExec(t, store.Path(x.home, "common"), "UPDATE questions SET answer_source = ? WHERE id = ?", "src-"+qid, qid)
		if got := s9Pa(t, bin, "install", "--switch", "--confirm", qid); got["status"] != "applied" || got["mode"] != "live" {
			t.Fatalf("round %d: switch %v", round, got)
		}
		if got := s9Pa(t, bin, "uninstall"); got["status"] != "applied" || strings.Contains(sfRead(t, sfPath(x)), "statusLine") {
			t.Fatalf("round %d: uninstall %v", round, got)
		}
		ubSame(t, x, ubSettings)
		ubGone(t, x)
	}
}

func TestR_pa_169_AChangeDuringTheRunIsNotLost(t *testing.T) {
	x := ubSwitched(t, ubSettings)
	theirs := ""
	sfStop(t, func(after string) error {
		if after == "uninstall temp" && theirs == "" {
			theirs = strings.Replace(sfRead(t, sfPath(x)), "{", "{\n  \"theirs\": \"a\\\\u2028b\",", 1)
			s9Write(t, sfPath(x), theirs)
		}
		return nil
	})
	if code, out := f28Pa("uninstall"); code != exitRefused || !strings.Contains(out, "settings_changed") || sfRead(t, sfPath(x)) != theirs {
		t.Fatal(code, out)
	}
	if code, out := f28Pa("uninstall"); code != exitOK {
		t.Fatal(code, out)
	}
	var tree map[string]any
	if err := json.Unmarshal([]byte(sfRead(t, sfPath(x))), &tree); err != nil || tree["theirs"] != `a\u2028b` {
		t.Fatal(err, tree["theirs"])
	}
}
