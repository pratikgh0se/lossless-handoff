package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// swSettings holds 5 hook entries of 0.25, one in a group with a handler of
// another program, and one handler that only looks like one of 0.25.
const swSettings = `{"model": "m", "hooks": {
"SessionStart": [{"matcher": "compact", "hooks": [{"type": "command", "command": "python3 /h/postcompact-inject.py --part 1"},
  {"type": "command", "command": "other-tool go"}]}],
"PreCompact": [{"hooks": [{"type": "command", "command": "python3 /h/precompact-handoff.py"}]}],
"UserPromptSubmit": [{"hooks": [{"type": "command", "command": "python3 /h/handoff-nudge.py"},
  {"type": "command", "command": "python3 /h/auto-recall.py"}]}],
"SessionEnd": [{"hooks": [{"type": "command", "command": "python3 /h/recall.py session-end"}]}],
"Stop": [{"hooks": [{"type": "command", "command": "python3 /h/recall.py search x"}]}]}}
`

const swRecord = `{"version":1,"mode":"capture","installed_at":"2026-12-01T12:00:00.000Z"}`

// swPa is the program of the pa hooks: a file named pa in the HOME of the test.
func swPa(t *testing.T) string {
	t.Helper()
	pa := filepath.Join(os.Getenv("HOME"), "pa")
	if err := os.WriteFile(pa, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return pa
}

// swHooked is settings with the pa hooks, as the capture install adds them.
func swHooked(t *testing.T, settings string) string {
	t.Helper()
	tree, err := parseOrdered([]byte(settings))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := addHooks(tree.(*omap), swPa(t)); err != nil {
		t.Fatal(err)
	}
	return canonical(tree)
}

// swSetup is a capture install after one import of these ledger lines.
func swSetup(t *testing.T, lines ...string) (e f28Env, path, prefix string) {
	t.Helper()
	e, path, prefix = dSetup(t, lines...)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	s9Write(t, filepath.Join(e.home, "install.json"), swRecord)
	s9Write(t, filepath.Join(e.claude, "settings.json"), swHooked(t, swSettings))
	return e, path, prefix
}

// swCritical gives the common file and the project file one critical rule each.
func swCritical(t *testing.T, e f28Env, path, prefix string) {
	t.Helper()
	common := store.Path(e.home, "common")
	rbEntry(t, common, "ALL-D2000", 2000, "rule", "active", "for all")
	rbEntry(t, path, prefix+"-D2000", 2000, "rule", "active", "for one")
	for _, p := range []string{common, path} {
		rbExec(t, p, "UPDATE entries SET priority = 'critical' WHERE num = 2000")
	}
}

// swTree is each file under the folders with its bytes, without the -wal and
// -shm files of SQLite.
func swTree(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || strings.HasSuffix(path, "-wal") || strings.HasSuffix(path, "-shm") {
				return err
			}
			if d.IsDir() {
				out[path] = "dir"
				return nil
			}
			data, err := os.ReadFile(path)
			out[path] = string(data)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func swQuestions(t *testing.T, e f28Env) []map[string]any {
	t.Helper()
	return f28Rows(t, store.Path(e.home, "common"), `SELECT op, text FROM questions WHERE reasons = '["operation"]'`)
}

// swRefused runs the ask and wants this refusal, no question and no change of
// the three files.
func swRefused(t *testing.T, e f28Env, want ...string) {
	t.Helper()
	files := []string{filepath.Join(e.claude, "settings.json"), filepath.Join(e.home, "config.json"),
		filepath.Join(e.home, "install.json")}
	read := func() (out []string) {
		for _, f := range files {
			data, _ := os.ReadFile(f)
			out = append(out, string(data))
		}
		return out
	}
	before := read()
	code, out := f28Pa("install", "--switch")
	for _, w := range want {
		if code != exitRefused || !strings.Contains(out, w) {
			t.Fatalf("exit %d %s, want %s", code, out, w)
		}
	}
	if q := swQuestions(t, e); len(q) != 0 || !reflect.DeepEqual(before, read()) {
		t.Fatalf("questions %v, or a file changed", q)
	}
}

func TestR_pa_160_AsksWithBothNumbersAndChangesNothing(t *testing.T) {
	e, path, prefix := swSetup(t, s9Line(1, "one"))
	swCritical(t, e, path, prefix)
	files := []string{filepath.Join(e.claude, "settings.json"), filepath.Join(e.home, "config.json"),
		filepath.Join(e.home, "install.json"), filepath.Join(e.claude, "CLAUDE.md"),
		filepath.Join(e.root, localMD)}
	read := func() (out []string) {
		for _, f := range files {
			data, _ := os.ReadFile(f)
			out = append(out, string(data))
		}
		return out
	}
	before := read()
	code, out := f28Pa("install", "--switch")
	var got struct {
		Status string
		Ask    struct {
			Text string `json:"text"`
		}
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || got.Status != "asked" {
		t.Fatalf("exit %d %s %v", code, out, err)
	}
	for _, w := range []string{"Plot Armor starts to give the rules, and 0.25 stops", "settings.json: 5.", "critical rules: 2."} {
		if !strings.Contains(got.Ask.Text, w) {
			t.Fatalf("question %q lacks %q", got.Ask.Text, w)
		}
	}
	if q := swQuestions(t, e); len(q) != 1 || q[0]["op"] != "switch entries:5 files:2" {
		t.Fatalf("questions %v", q)
	}
	if !reflect.DeepEqual(before, read()) {
		t.Fatal("a file changed")
	}
}

func TestR_pa_160_StageRefusals(t *testing.T) {
	for name, c := range map[string]struct{ record, want string }{
		"no capture install": {"", "wrong_stage"},
		"live":               {`{"state":"live"}`, "already_live"},
	} {
		t.Run(name, func(t *testing.T) {
			e, _, _ := swSetup(t, s9Line(1, "one"))
			if c.want == "already_live" { // with another mode the run repairs it
				s9Write(t, filepath.Join(e.home, "config.json"), `{"mode":"live"}`)
			}
			record := filepath.Join(e.home, "install.json")
			if c.record == "" {
				if err := os.Remove(record); err != nil {
					t.Fatal(err)
				}
			} else {
				s9Write(t, record, c.record)
			}
			swRefused(t, e, `"`+c.want+`"`)
		})
	}
	t.Run("no finished import", func(t *testing.T) {
		e := f28Setup(t)
		t.Setenv("CLAUDE_CODE_SESSION_ID", "")
		f28Plan(t)
		s9Write(t, filepath.Join(e.home, "install.json"), swRecord)
		swRefused(t, e, `"wrong_stage"`)
	})
}

func TestR_pa_160_RollbackOpen(t *testing.T) {
	e, _, _ := swSetup(t, s9Line(1, "one"))
	s9Write(t, rbApp(t).rollbackRecordPath(), "{}")
	swRefused(t, e, `"rollback_open"`)
}

func TestR_pa_160_NewLedger(t *testing.T) {
	e, _, _ := swSetup(t, s9Line(1, "one"))
	s9Ledger(t, "z-new", e.root, s9Line(1, "more"))
	swRefused(t, e, `"new_ledger"`, `"keys":["z-new"]`)
}

func TestR_pa_160_UnreviewedRules(t *testing.T) {
	e, _, prefix := swSetup(t, "- D1 [2026-11-01] [rule] a rule | why: w")
	rbActive(t, e, e.root)
	swRefused(t, e, `"unreviewed_rules"`, `"projects":["`+prefix+`"]`)
}

func TestR_pa_160_OtherArgumentsAreAUsageError(t *testing.T) {
	e, _, _ := swSetup(t, s9Line(1, "one"))
	for _, args := range [][]string{{"--switch", "--capture"}, {"--switch", "--dry-run", "--confirm", "01JX"},
		{"--switch", "now"}, {"--switch", "--purge"}, {"--switch=false"}} {
		if code, out := f28Pa(append([]string{"install"}, args...)...); code != exitUsage || out != "" {
			t.Fatalf("%v: exit %d %s", args, code, out)
		}
	}
	if q := swQuestions(t, e); len(q) != 0 {
		t.Fatalf("questions %v", q)
	}
}

func TestR_pa_161_SettingsText(t *testing.T) {
	p, err := switchSettings([]byte(swSettings), "/x/pa")
	if err != nil {
		t.Fatal(err)
	}
	want := `{"model": "m", "hooks": {
"SessionStart": [{"matcher": "compact", "hooks": [{"type": "command", "command": "other-tool go"}]}],
"PreCompact": [], "UserPromptSubmit": [], "SessionEnd": [],
"Stop": [{"hooks": [{"type": "command", "command": "python3 /h/recall.py search x"}]}]},
"statusLine": {"type": "command", "command": "/x/pa statusline"}}`
	tree, err := parseOrdered([]byte(want))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.removed) != 5 || p.statusLine != statusSet || p.after != canonical(tree) {
		t.Fatalf("removed %d, %s:\n%s", len(p.removed), p.statusLine, p.after)
	}
	foreign := `{"statusLine": {"type": "command", "command": "their-line"}}`
	p, err = switchSettings([]byte(foreign), "/x/pa")
	if err != nil || p.statusLine != statusForeign || p.after != p.before || !strings.Contains(p.after, "their-line") {
		t.Fatalf("%+v %v", p, err)
	}
}

type swDry struct {
	Status, Mode, Diff string
	Delta              []ledgerDelta
	Files              []string         `json:"md_files"`
	Recent             []map[string]any `json:"restart_list"`
	Older              []map[string]any `json:"may still be open"`
}

func TestR_pa_161_DryRunPrintsAllAndWritesNothing(t *testing.T) {
	bin := s9Binary(t) // before the fixture changes HOME, which the go command reads
	e, path, prefix := swSetup(t, s9Line(1, "one"), s9Line(2, "two"), s9Line(3, "three"))
	swCritical(t, e, path, prefix)
	s9Ledger(t, "r-key", e.root, s9Line(1, "one, changed"), s9Line(2, "two"), s9Line(4, "four"), s9Line(5, "five"))
	for name, start := range map[string]string{"after": "2026-12-01T13:00:00.000Z", "before": "2026-12-01T11:00:00.000Z"} {
		said := s9Said("cli", "hi")
		said["timestamp"] = start
		s9Chat(t, e.claude, name, time.Hour, said)
	}
	s9Chat(t, e.claude, "idle", 48*time.Hour, s9Said("cli", "hi"))
	state := filepath.Join(os.Getenv("HOME"), ".local")
	before := swTree(t, e.home, e.claude, e.root, state)

	out := s9Pa(t, bin, "install", "--switch", "--dry-run")
	if after := swTree(t, e.home, e.claude, e.root, state); !reflect.DeepEqual(before, after) {
		for name := range after {
			if before[name] != after[name] {
				t.Error("changed:", name)
			}
		}
		t.Fatal("the dry run wrote")
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var got swDry
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "dry_run" || got.Mode != "live" {
		t.Fatalf("%+v", got)
	}
	if want := []ledgerDelta{{Key: "r-key", New: 2, Changed: 1, Gone: 1}}; !reflect.DeepEqual(got.Delta, want) {
		t.Fatalf("delta %+v", got.Delta)
	}
	for _, w := range []string{`-            "command": "python3 /h/precompact-handoff.py"`, bin + ` statusline"`} {
		if !strings.Contains(got.Diff, w) {
			t.Fatalf("diff lacks %q:\n%s", w, got.Diff)
		}
	}
	slices.Sort(got.Files)
	want := []string{filepath.Join(e.claude, "CLAUDE.md"), filepath.Join(e.root, localMD)}
	slices.Sort(want)
	if !reflect.DeepEqual(got.Files, want) {
		t.Fatalf("md files %v", got.Files)
	}
	reasons := map[any]any{}
	for _, c := range got.Recent {
		reasons[c["sid"]] = c["reason"]
	}
	if len(got.Recent) != 2 || reasons["after"] != bothReason || reasons["before"] != switchReason ||
		len(got.Older) != 1 || got.Older[0]["sid"] != "idle" {
		t.Fatalf("restart %v %v", got.Recent, got.Older)
	}
}

func TestR_pa_161_DryRunWorksWhenNotReadyAndInAChat(t *testing.T) {
	bin := s9Binary(t)
	e, _, _ := swSetup(t, "- D1 [2026-11-01] [rule] a rule | why: w")
	rbActive(t, e, e.root)
	s9Ledger(t, "z-new", e.root, s9Line(1, "more"))
	t.Setenv("CLAUDECODE", "1")
	if got := s9Pa(t, bin, "install", "--switch", "--dry-run"); got["status"] != "dry_run" {
		t.Fatalf("%v", got)
	}
	if q := swQuestions(t, e); len(q) != 0 {
		t.Fatalf("questions %v", q)
	}
}

func TestR_pa_161_ConfirmInAChatIsRefused(t *testing.T) {
	e, _, _ := swSetup(t, s9Line(1, "one"))
	for _, name := range []string{"CLAUDECODE", "CLAUDE_CODE_SESSION_ID"} {
		t.Setenv("CLAUDECODE", "")
		t.Setenv("CLAUDE_CODE_SESSION_ID", "")
		t.Setenv(name, "1")
		before := swTree(t, e.claude)
		code, out := f28Pa("install", "--switch", "--confirm", "01JX")
		if code != exitRefused || !strings.Contains(out, `"reason":"in_chat"`) || !reflect.DeepEqual(before, swTree(t, e.claude)) {
			t.Fatalf("%s: exit %d %s", name, code, out)
		}
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	if code, out := f28Pa("install", "--switch", "--confirm", "01JX"); code != exitRefused || !strings.Contains(out, `"op_not_confirmed"`) {
		t.Fatalf("terminal: exit %d %s", code, out)
	}
}
