package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// sfSettings is settings.json with the 0.25 entries as install.sh writes them,
// another handler in one of their groups and a key that pa does not know.
const sfSettings = `{
  "unknownKey": {
    "n": 1.50,
    "s": "<a> & é"
  },
  "hooks": {
    "UserPromptSubmit": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "python3 /u/.claude/hooks/handoff-nudge.py"
          },
          {
            "type": "command",
            "command": "other-tool go",
            "timeout": 3
          },
          {
            "type": "command",
            "command": "python3 /u/.claude/hooks/auto-recall.py"
          }
        ]
      }
    ],
    "SessionEnd": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "python3 /u/.claude/hooks/recall.py session-end"
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "stop-tool go",
            "timeout": 10
          }
        ]
      }
    ]
  }
}
`

const sfAfter = `{
  "unknownKey": {
    "n": 1.50,
    "s": "<a> & é"
  },
  "hooks": {
    "UserPromptSubmit": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "other-tool go",
            "timeout": 3
          }
        ]
      }
    ],
    "SessionEnd": [],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "stop-tool go",
            "timeout": 10
          }
        ]
      }
    ]
  },
  "statusLine": {
    "type": "command",
    "command": "/opt/pa/pa statusline"
  }
}
`

const sfForeign = `"statusLine": {"type": "command", "command": "their-line"},`

// sfOutput is the printed object of a switch.
type sfOutput struct {
	Status, Mode, Settings, Diff, Error, State string
	Line                                       string           `json:"status_line"`
	Files                                      []map[string]any `json:"md_files"`
	NotWritten                                 []map[string]any `json:"not_written"`
	Recent                                     []map[string]any `json:"restart_list"`
	Older                                      []map[string]any `json:"may still be open"`
	Jobs                                       []string         `json:"launchd_jobs"`
	Backups                                    switchBackup
	Doctor                                     struct {
		OK     bool
		Checks []map[string]any
	}
}

// sfSetup is xwSetup with this settings.json, and critical rules if asked.
func sfSetup(t *testing.T, settings string, critical bool) xwEnv {
	t.Helper()
	x := xwSetup(t)
	s9Write(t, sfPath(x), swHooked(t, settings))
	if critical {
		swCritical(t, x.f28Env, x.path, x.prefix)
	}
	return x
}

func sfPath(x xwEnv) string { return filepath.Join(x.claude, "settings.json") }

func sfRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// sfStop runs f at each seam point of a switch.
func sfStop(t *testing.T, f func(after string) error) {
	t.Helper()
	old := switchStop
	t.Cleanup(func() { switchStop = old })
	switchStop = f
}

func sfRun(t *testing.T, x xwEnv, wantCode int) (o sfOutput) {
	t.Helper()
	code, out := xwConfirm(xwAsk(t, x))
	if err := json.Unmarshal([]byte(out), &o); err != nil || code != wantCode {
		t.Fatalf("exit %d, want %d: %s %v", code, wantCode, out, err)
	}
	return o
}

func sfRecord(t *testing.T, x xwEnv) (rec map[string]any) {
	t.Helper()
	if err := json.Unmarshal([]byte(xwFiles(x)[2]), &rec); err != nil {
		t.Fatal(err)
	}
	return rec
}

// sfCommands are the commands of old_entries.
func sfCommands(t *testing.T, x xwEnv) (out []string) {
	t.Helper()
	for _, v := range sfRecord(t, x)["old_entries"].([]any) {
		out = append(out, v.(map[string]any)["handler"].(map[string]any)["command"].(string))
	}
	return out
}

func TestR_pa_42_ARefusedCheckChangesNothing(t *testing.T) {
	x := sfSetup(t, sfSettings, true)
	qid := xwAsk(t, x)
	xwStub(t, x.stub, "1.0.0")
	sfStop(t, func(after string) error {
		t.Error("a write:", after)
		return nil
	})
	xwRefused(t, x, qid, "doctor_failed")
}

func TestR_pa_42_NoPaHooksIsTheWrongStage(t *testing.T) {
	for name, gone := range map[string]func(t *testing.T, x xwEnv){
		"no pa hook": func(t *testing.T, x xwEnv) { s9Write(t, sfPath(x), sfSettings) },
		"no settings.json": func(t *testing.T, x xwEnv) {
			if err := os.Remove(sfPath(x)); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			x := sfSetup(t, sfSettings, true)
			qid := xwAsk(t, x)
			gone(t, x)
			before := xwFiles(x)
			for _, args := range [][]string{{"--switch"}, {"--switch", "--dry-run"}, {"--switch", "--confirm", qid}} {
				code, out := f28Pa(append([]string{"install"}, args...)...)
				if code != exitRefused || !strings.Contains(out, `"reason":"wrong_stage"`) {
					t.Fatalf("%v: exit %d %s", args, code, out)
				}
			}
			if !reflect.DeepEqual(before, xwFiles(x)) || xwUsed(t, x) != 0 || len(swQuestions(t, x.f28Env)) != 1 {
				t.Fatal("something changed", xwFiles(x))
			}
		})
	}
	t.Run("the second round", func(t *testing.T) {
		x := sfSetup(t, sfSettings, false)
		qid := xwAsk(t, x)
		dAppend(t, "r-key", s9Line(2, "two"))
		xwDuringDelta(t, func() { s9Write(t, sfPath(x), sfSettings) })
		code, out := xwConfirm(qid)
		if code != exitRefused || !strings.Contains(out, `"reason":"wrong_stage"`) || xwUsed(t, x) != 0 ||
			strings.Contains(xwFiles(x)[1], `"live"`) || xwFiles(x)[2] != xwRecord {
			t.Fatalf("exit %d %s", code, out)
		}
	})
}

func TestR_pa_42_HooksThatGoDuringTheSwitchKeepTheOldOnes(t *testing.T) {
	for _, seam := range []string{"mode", "temp"} { // before the write and during it
		t.Run(seam, func(t *testing.T) {
			x := sfSetup(t, sfSettings, false)
			sfStop(t, func(after string) error {
				if after == seam {
					s9Write(t, sfPath(x), sfSettings)
				}
				return nil
			})
			o := sfRun(t, x, exitRefused)
			if o.Status != "error" || !strings.Contains(o.Error, "Plot Armor hooks are not in settings.json") ||
				o.State != "switching" || sfRecord(t, x)["state"] != "switching" || sfRead(t, sfPath(x)) != sfSettings {
				t.Fatalf("%+v", o)
			}
		})
	}
}

// A stop after each write shows that the mode is live before a 0.25 hook goes
// out, so that one system is on at each moment.
func TestR_pa_42_LiveModeIsSetBeforeTheOldHooksGo(t *testing.T) {
	steps := []string{"backups", "record", "mode", "temp", "settings", "md", "state"}
	for i, step := range steps {
		t.Run(step, func(t *testing.T) {
			x := sfSetup(t, sfSettings, true)
			var seen []string
			sfStop(t, func(after string) error {
				seen = append(seen, after)
				if after == step {
					return errors.New("killed")
				}
				return nil
			})
			if code, out := xwConfirm(xwAsk(t, x)); code == 0 {
				t.Fatal(out)
			}
			if !slices.Equal(seen, steps[:i+1]) {
				t.Fatal("order", seen)
			}
			settings, config := xwFiles(x)[0], xwFiles(x)[1]
			live := strings.Contains(config, `"live"`)
			old := strings.Contains(settings, "recall.py session-end")
			_, mdErr := os.Stat(filepath.Join(x.claude, "CLAUDE.md"))
			if live != (i >= 2) || old != (i < 4) || !old && !live || !strings.Contains(settings, "stop-tool go") {
				t.Fatalf("live %v, old hooks %v: %s", live, old, settings)
			}
			if (mdErr == nil) != (i >= 5) {
				t.Fatal("md", mdErr)
			}
			if i > 0 && (sfRecord(t, x)["state"] == "live") != (step == "state") {
				t.Fatal("state", sfRecord(t, x)["state"])
			}
		})
	}
}

func TestR_pa_165_OnlyTheOldEntriesGoAndTheStatusLineIsSet(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	if err := os.Chmod(sfPath(x), 0o640); err != nil {
		t.Fatal(err)
	}
	o := sfRun(t, x, 0)
	info, err := os.Stat(sfPath(x))
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatal(info, err)
	}
	if got := sfRead(t, sfPath(x)); got != swHooked(t, sfAfter) || !o.Doctor.OK {
		t.Fatalf("settings:\n%s", got)
	}
	if o.Line != statusSet || o.Settings != sfPath(x) || !strings.Contains(o.Diff, `-            "command": "python3`) {
		t.Fatalf("output %+v", o)
	}
}

func TestR_pa_165_AStatusLineOfAnotherProgramStays(t *testing.T) {
	x := sfSetup(t, strings.Replace(sfSettings, "{", "{"+sfForeign, 1), false)
	o := sfRun(t, x, 0)
	got := sfRead(t, sfPath(x))
	if o.Line != statusForeign || !strings.Contains(got, `"their-line"`) || strings.Contains(got, "pa statusline") ||
		strings.Contains(got, "handoff-nudge") {
		t.Fatalf("%s %s", o.Line, got)
	}
}

func TestR_pa_165_NothingToChangeDoesNotWrite(t *testing.T) {
	text := `{` + sfForeign + `"hooks":{}}`
	x := sfSetup(t, text, false)
	text = sfRead(t, sfPath(x))
	sfStop(t, func(after string) error {
		if after == "temp" {
			t.Error("a write of settings.json")
		}
		return nil
	})
	if o := sfRun(t, x, 0); o.Diff != "" || sfRead(t, sfPath(x)) != text {
		t.Fatalf("diff %q", o.Diff)
	}
}

func TestR_pa_165_ALinkStaysAndItsTargetIsWritten(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	target := filepath.Join(t.TempDir(), "real.json")
	s9Write(t, target, swHooked(t, sfSettings))
	if err := errors.Join(os.Remove(sfPath(x)), os.Symlink(target, sfPath(x))); err != nil {
		t.Fatal(err)
	}
	sfRun(t, x, 0)
	if link, err := os.Readlink(sfPath(x)); err != nil || link != target || sfRead(t, target) != swHooked(t, sfAfter) {
		t.Fatal(link, err, sfRead(t, target))
	}
}

// sfAnother is the change of another program: a new key and a new 0.25 entry.
func sfAnother(n int) string {
	return strings.Replace(sfSettings, "{", fmt.Sprintf(`{"theirs":%d,`, n), 1)
}

func TestR_pa_165_AChangeDuringTheWriteStartsItAgain(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	added := "python3 /new/auto-recall.py"
	tries := 0
	sfStop(t, func(after string) error {
		if after == "temp" {
			if tries++; tries == 1 {
				s9Write(t, sfPath(x), swHooked(t, strings.Replace(sfAnother(1), "python3 /u/.claude/hooks/auto-recall.py", added, 1)))
			}
		}
		return nil
	})
	sfRun(t, x, 0)
	got := sfRead(t, sfPath(x))
	if tries != 2 || !strings.Contains(got, `"theirs": 1`) || strings.Contains(got, added) {
		t.Fatal(tries, got)
	}
	want := []string{"python3 /u/.claude/hooks/handoff-nudge.py", "python3 /u/.claude/hooks/auto-recall.py",
		"python3 /u/.claude/hooks/recall.py session-end", added}
	if got := sfCommands(t, x); !slices.Equal(got, want) {
		t.Fatalf("old_entries %q", got)
	}
}

func TestR_pa_165_AChangeAtEachTryStopsAfter3NewStarts(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	tries, last := 0, ""
	sfStop(t, func(after string) error {
		if after == "temp" {
			tries++
			last = swHooked(t, sfAnother(tries))
			s9Write(t, sfPath(x), last)
		}
		return nil
	})
	o := sfRun(t, x, exitRefused)
	if tries != 4 || o.Error != "settings_changed" || o.State != "switching" || sfRecord(t, x)["state"] != "switching" {
		t.Fatal(tries, o)
	}
	left, err := filepath.Glob(filepath.Join(x.claude, ".pa-*"))
	if err != nil || len(left) != 0 || sfRead(t, sfPath(x)) != last || !strings.Contains(xwFiles(x)[1], `"live"`) {
		t.Fatal(left, err)
	}
}

func TestR_pa_165_SettingsThatAreNoJSONStayAsTheyAre(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	sfStop(t, func(after string) error {
		if after == "mode" {
			s9Write(t, sfPath(x), "{not json")
		}
		return nil
	})
	o := sfRun(t, x, exitRefused)
	if !strings.HasPrefix(o.Error, "settings.json: ") || sfRead(t, sfPath(x)) != "{not json" ||
		sfRecord(t, x)["state"] != "switching" {
		t.Fatal(o)
	}
}

// The end of the switch needs no answer: a later run gives the same record and
// adds no entry twice.
func TestR_pa_165_ASecondEndAddsNoEntryTwice(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	sfRun(t, x, 0)
	first, line := sfCommands(t, x), sfRecord(t, x)["status_line_before"]
	s9Write(t, sfPath(x), swHooked(t, sfSettings))
	a := rbApp(t)
	a.stdout = &strings.Builder{}
	if err := a.finishSwitch(nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(first, sfCommands(t, x)) || sfRead(t, sfPath(x)) != swHooked(t, sfAfter) ||
		!reflect.DeepEqual(line, sfRecord(t, x)["status_line_before"]) {
		t.Fatal(sfCommands(t, x))
	}
}

func TestR_pa_166_MDSyncStateDoctorAndTheReport(t *testing.T) {
	x := sfSetup(t, sfSettings, true)
	for name, start := range map[string]string{"after": "2026-12-01T13:00:00.000Z", "before": "2026-12-01T11:00:00.000Z"} {
		said := s9Said("cli", "hi")
		said["timestamp"] = start
		s9Chat(t, x.claude, name, time.Hour, said)
	}
	s9Chat(t, x.claude, "idle", 48*time.Hour, s9Said("cli", "hi"))
	agents := filepath.Join(os.Getenv("HOME"), "Library", "LaunchAgents")
	if err := os.MkdirAll(agents, 0o700); err != nil {
		t.Fatal(err)
	}
	job := filepath.Join(agents, "com.lossless-handoff.recall-index.plist")
	s9Write(t, job, "x")
	s9Write(t, filepath.Join(agents, "com.other.plist"), "x")

	o := sfRun(t, x, 0)
	for _, path := range []string{filepath.Join(x.claude, "CLAUDE.md"), filepath.Join(x.root, localMD)} {
		if !strings.Contains(sfRead(t, path), "-D2000") {
			t.Fatal("md", path)
		}
	}
	reasons := map[string]any{}
	for _, e := range o.Recent {
		reasons[e["sid"].(string)] = e["reason"]
	}
	if reasons["after"] != bothReason || reasons["before"] != switchReason || len(o.Older) != 1 {
		t.Fatal(o.Recent, o.Older)
	}
	if o.Status != "applied" || o.Mode != "live" || len(o.Files) != 2 || o.Files[0]["result"] != "ok" ||
		len(o.NotWritten) != 0 || !o.Doctor.OK || len(o.Doctor.Checks) == 0 || o.Diff == "" || o.Backups.Config == "" ||
		!slices.Equal(o.Jobs, []string{job}) || sfRead(t, job) != "x" {
		t.Fatalf("%+v", o)
	}
	rec := sfRecord(t, x)
	if rec["state"] != "live" || rec["backup"] != "/b/s.json" || rec["switched_at"] != xwAnswered {
		t.Fatal(rec)
	}
	logs, err := filepath.Glob(filepath.Join(x.home, "logs", "events.jsonl"))
	if err != nil || len(logs) == 0 {
		t.Fatal(logs, err)
	}
	if text := sfRead(t, logs[len(logs)-1]); !strings.Contains(text, `"install"`) || !strings.Contains(text, `"live"`) {
		t.Fatal(text)
	}
}

func TestR_pa_166_AFileThatCannotBeWrittenIsListed(t *testing.T) {
	x := sfSetup(t, sfSettings, true)
	if err := os.Chmod(x.root, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(x.root, 0o700) })
	o := sfRun(t, x, 0)
	want := []map[string]any{{"path": filepath.Join(x.root, localMD), "reason": "write_failed"}}
	if !reflect.DeepEqual(o.NotWritten, want) || o.Status != "applied" || sfRecord(t, x)["state"] != "live" {
		t.Fatalf("%+v", o)
	}
}

func TestR_pa_166_AnErrorOfMDSyncIsListed(t *testing.T) {
	x := sfSetup(t, sfSettings, true)
	sfStop(t, func(after string) error {
		if after == "settings" { // every row of md_files fails to be set
			rbExec(t, store.Path(x.home, "common"), `CREATE TRIGGER no_md BEFORE INSERT ON md_files
				BEGIN SELECT RAISE(ABORT, 'no row'); END`)
		}
		return nil
	})
	o := sfRun(t, x, 0)
	if len(o.NotWritten) != 2 || !strings.Contains(o.NotWritten[0]["reason"].(string), "no row") ||
		sfRecord(t, x)["state"] != "live" {
		t.Fatalf("%+v", o.NotWritten)
	}
}

func TestR_pa_166_AFailedDoctorCheckDoesNotTakeTheSwitchBack(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	sfStop(t, func(after string) error {
		if after == "state" {
			xwStub(t, x.stub, "1.0.0")
		}
		return nil
	})
	o := sfRun(t, x, 0)
	if o.Status != "applied" || o.Doctor.OK || sfRecord(t, x)["state"] != "live" || sfRead(t, sfPath(x)) != swHooked(t, sfAfter) {
		t.Fatalf("%+v", o)
	}
}
