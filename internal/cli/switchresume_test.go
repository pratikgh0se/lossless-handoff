package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// srOutput is the output of a resume.
type srOutput struct {
	Status, Mode string
	DeltaNotRun  string           `json:"delta_not_run"`
	NotWritten   []map[string]any `json:"not_written"`
	Delta        deltaOutput      `json:"delta"`
}

// srKill runs a confirmed switch that stops after the seam point, and gives the
// question id.
func srKill(t *testing.T, x xwEnv, seam string) string {
	t.Helper()
	old := switchStop
	sfStop(t, func(after string) error {
		if after == seam {
			return errors.New("killed")
		}
		return nil
	})
	qid := xwAsk(t, x)
	if code, out := xwConfirm(qid); code == 0 {
		t.Fatal("not stopped", out)
	}
	switchStop = old
	return qid
}

func srResume(t *testing.T, args ...string) (o srOutput) {
	t.Helper()
	code, out := f28Pa(append([]string{"install", "--switch"}, args...)...)
	if err := json.Unmarshal([]byte(out), &o); err != nil || code != 0 || o.Status != "applied" || o.Mode != "live" {
		t.Fatalf("exit %d %s %v", code, out, err)
	}
	return o
}

// srOneSystem fails if neither the 0.25 hooks nor the pa hooks in live mode are on.
func srOneSystem(t *testing.T, x xwEnv) {
	t.Helper()
	files := xwFiles(x)
	old := strings.Contains(files[0], "recall.py session-end")
	live := strings.Contains(files[0], "/pa hook ") && strings.Contains(files[1], `"live"`)
	if !old && !live {
		t.Fatalf("no memory system: %s %s", files[0], files[1])
	}
}

// srState is the end state of a switch with the folders of the test taken out.
func srState(t *testing.T, x xwEnv) string {
	t.Helper()
	rec := sfRecord(t, x)
	old, err := json.Marshal([]any{rec["old_entries"], rec["status_line_before"], rec["state"]})
	if err != nil {
		t.Fatal(err)
	}
	mode := "not live"
	if strings.Contains(xwFiles(x)[1], `"live"`) {
		mode = "live"
	}
	text := strings.Join([]string{xwFiles(x)[0], mode, string(old), sfRead(t, filepath.Join(x.claude, "CLAUDE.md")),
		sfRead(t, filepath.Join(x.root, localMD))}, "\n---\n")
	return strings.NewReplacer(x.root, "ROOT", x.claude, "CLAUDE", os.Getenv("HOME"), "HOME", x.prefix, "PREFIX").Replace(text)
}

// srEntry adds a 0.25 entry between steps (d) and (f), as install.sh can.
func srEntry(t *testing.T, x xwEnv) {
	t.Helper()
	data := sfRead(t, sfPath(x))
	s9Write(t, sfPath(x), strings.Replace(data, `"Stop": [`,
		`"Stop": [{"hooks": [{"type": "command", "command": "python3 /new/auto-recall.py"}]},`, 1))
}

func TestR_pa_43_AKillAtEachStepEndsAsAWholeRun(t *testing.T) {
	settings := strings.Replace(sfSettings, "{", `{"statusLine": {"type": "command", "command": "their-line"},`, 1)
	// add puts a new 0.25 entry in between steps (d) and (f).
	run := func(t *testing.T, seam string, add bool) string {
		x := sfSetup(t, settings, true)
		added := !add
		old := switchStop
		sfStop(t, func(after string) error {
			if after == "mode" && !added {
				added = true
				srEntry(t, x)
			}
			if after == seam {
				return errors.New("killed")
			}
			return nil
		})
		code, out := xwConfirm(xwAsk(t, x))
		switchStop = old
		if seam == "" {
			if code != 0 {
				t.Fatal(out)
			}
			return srState(t, x)
		}
		if code == 0 {
			t.Fatal("not stopped", out)
		}
		srOneSystem(t, x)
		switch seam {
		case "backups", "record": // before the mode live: the checks and a new answer
			if code, out := xwConfirm(xwAsk(t, x)); code != 0 {
				t.Fatal(out)
			}
		case "state": // the switch is whole
			if code, out := f28Pa("install", "--switch"); code != exitRefused || !strings.Contains(out, `"already_live"`) {
				t.Fatal(code, out)
			}
		default:
			srResume(t)
		}
		srOneSystem(t, x)
		if len(swQuestions(t, x.f28Env)) > 1 && seam != "backups" && seam != "record" {
			t.Fatal("asked again")
		}
		return srState(t, x)
	}
	// whole and plain are runs that were not stopped, with and without the new entry.
	var whole, plain string
	t.Run("whole", func(t *testing.T) { whole = run(t, "", true) })
	t.Run("plain", func(t *testing.T) { plain = run(t, "", false) })
	if !strings.Contains(whole, "/new/auto-recall.py") || plain == "" {
		t.Fatal(whole)
	}
	for _, seam := range []string{"backups", "record", "mode", "entries", "temp", "settings", "md", "state"} {
		t.Run(seam, func(t *testing.T) {
			add, want := true, whole
			if seam == "backups" || seam == "record" { // the run stops before the entry comes
				add, want = false, plain
			}
			if got := run(t, seam, add); got != want {
				t.Fatalf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestR_pa_168_BeforeTheModeTheChecksRunAgain(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	srKill(t, x, "record")
	if sfRecord(t, x)["state"] != "switching" {
		t.Fatal(sfRecord(t, x))
	}
	// A refusal for the answer: no setting, no mode, and the state goes back.
	settings := xwFiles(x)[0]
	code, out := xwConfirm("01JX")
	if code != exitRefused || !strings.Contains(out, `"op_not_confirmed"`) || sfRecord(t, x)["state"] != "capture" ||
		xwFiles(x)[0] != settings || strings.Contains(xwFiles(x)[1], `"live"`) || xwUsed(t, x) != 0 {
		t.Fatal(code, out, sfRecord(t, x))
	}
}

// A question that is refused after a kill before the mode live puts the state
// back too, and so does one in a chat.
func TestR_pa_163_ARefusedQuestionPutsTheStateBack(t *testing.T) {
	for _, chat := range []string{"", "1"} {
		t.Run("chat"+chat, func(t *testing.T) {
			x := sfSetup(t, sfSettings, false)
			srKill(t, x, "record")
			s9Ledger(t, "z-new", x.root, s9Line(1, "more"))
			t.Setenv("CLAUDECODE", chat)
			before := xwFiles(x)
			code, out := f28Pa("install", "--switch")
			if code != exitRefused || !strings.Contains(out, `"new_ledger"`) || sfRecord(t, x)["state"] != "capture" ||
				xwFiles(x)[0] != before[0] || xwFiles(x)[1] != before[1] || xwUsed(t, x) != 0 {
				t.Fatal(code, out, sfRecord(t, x))
			}
		})
	}
}

// The dry run of a killed switch writes nothing, in each state.
func TestR_pa_168_DryRunOfAKilledSwitch(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	srKill(t, x, "mode")
	before := xwFiles(x)
	code, out := f28Pa("install", "--switch", "--dry-run")
	if code != exitRefused || !strings.Contains(out, `"already_live"`) || !slices.Equal(before, xwFiles(x)) {
		t.Fatal(code, out)
	}
}

func TestR_pa_168_OnlySwitchOpenIsLeftOutOfTheDoctor(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	srKill(t, x, "record")
	qid := xwAsk(t, x) // the question works in the state switching
	xwStub(t, x.stub, "1.0.0")
	code, out := xwConfirm(qid)
	if code != exitRefused || !strings.Contains(out, `"doctor_failed"`) || strings.Contains(out, "switch_open") {
		t.Fatal(code, out)
	}
	xwStub(t, x.stub, "2.1.400")
	if code, out := xwConfirm(qid); code != 0 || sfRecord(t, x)["state"] != "live" {
		t.Fatal(code, out)
	}
}

func TestR_pa_168_InAChatTheResumeIsRefused(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	qid := srKill(t, x, "mode")
	dAppend(t, "r-key", s9Line(2, "two"))
	before := xwFiles(x)
	rows := len(srRows(t, store.Path(x.home, "common"), "SELECT * FROM consumed"))
	t.Setenv("CLAUDECODE", "1")
	for _, args := range [][]string{nil, {"--dry-run"}, {"--confirm", qid}} {
		code, out := f28Pa(append([]string{"install", "--switch"}, args...)...)
		if code != exitRefused || !strings.Contains(out, `"in_chat"`) {
			t.Fatal(args, code, out)
		}
	}
	if !slices.Equal(before, xwFiles(x)) || len(srRows(t, store.Path(x.home, "common"), "SELECT * FROM consumed")) != rows ||
		len(srRows(t, x.path, "SELECT 1 FROM entries WHERE text LIKE '%two%'")) != 0 {
		t.Fatal("something changed")
	}
}

func TestR_pa_168_TheDeltaRunsFirstAndItsQuestionsDoNotStop(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	qid := srKill(t, x, "mode")
	if xwUsed(t, x) != 0 {
		t.Fatal("used before the resume")
	}
	dAppend(t, "r-key", s9Line(2, "a late rule"))
	rbExec(t, store.Path(x.home, "common"), "UPDATE questions SET answered_at = '2020-01-01T00:00:00.000Z' WHERE id = ?", qid)
	rbExec(t, store.Path(x.home, "common"), "UPDATE owner_inputs SET ts = '2020-01-01T00:00:00.000Z' WHERE source_id = 'src-1'")
	// The answer is old now: the resume needs no valid one.
	old := switchStop
	sfStop(t, func(after string) error {
		if after == "settings" && len(srRows(t, x.path, "SELECT 1 FROM entries WHERE text LIKE '%late rule%'")) != 1 {
			t.Error("no delta before step (f)")
		}
		return nil
	})
	o := srResume(t, "--confirm", "01JX")
	switchStop = old
	if len(o.Delta.Ledgers) != 1 || o.Delta.Ledgers[0].Imported != 1 { // the report names what came late
		t.Fatalf("%+v", o.Delta)
	}
	if o.DeltaNotRun != "" || xwUsed(t, x) != 1 || sfRecord(t, x)["state"] != "live" {
		t.Fatalf("%+v used %d", o, xwUsed(t, x))
	}
}

func TestR_pa_168_AUsedAnswerAndABusyLedgerDoNotStop(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	srKill(t, x, "temp") // after the answer was used
	dAppend(t, "r-key", s9Line(2, "two"))
	old := rereadLedger
	t.Cleanup(func() { rereadLedger = old })
	rereadLedger = func(string) ([]byte, error) { return []byte("changed"), nil }
	o := srResume(t)
	if o.DeltaNotRun != "ledger_busy" || xwUsed(t, x) != 1 || sfRecord(t, x)["state"] != "live" {
		t.Fatalf("%+v", o)
	}
}

// A ledger that cannot be read ends the delta with an error. The finish goes on,
// or both systems stay on for ever.
func TestR_pa_168_AnErrorOfTheDeltaDoesNotStop(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	srKill(t, x, "mode")
	old := rereadLedger
	t.Cleanup(func() { rereadLedger = old })
	rereadLedger = func(string) ([]byte, error) { return nil, errors.New("disk error") }
	dAppend(t, "r-key", s9Line(2, "two"))
	o := srResume(t)
	if !strings.Contains(o.DeltaNotRun, "disk error") || xwUsed(t, x) != 1 || sfRecord(t, x)["state"] != "live" {
		t.Fatalf("%+v", o)
	}
	if _, data, err := readSettings(); err != nil || strings.Contains(string(data), "recall.py session-end") {
		t.Fatalf("the 0.25 entries stay: %v %s", err, data)
	}
}

// One pa hook is no memory system: the 0.25 entries stay.
func TestR_pa_43_AnIncompleteHookSetStopsTheResume(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	srKill(t, x, "mode")
	path, data, err := readSettings()
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(string(data), " hook ", " hooks ", 1)
	if broken == string(data) {
		t.Fatal("no pa hook in the fixture")
	}
	s9Write(t, path, broken)
	code, out := f28Pa("install", "--switch")
	if code != exitRefused || !strings.Contains(out, "Plot Armor hooks are not in settings.json") {
		t.Fatalf("exit %d %s", code, out)
	}
	if _, after, err := readSettings(); err != nil || string(after) != broken {
		t.Fatalf("settings.json changed: %v %s", err, after)
	}
}

func TestR_pa_168_AMdFileThatIsHeldIsListed(t *testing.T) {
	x := sfSetup(t, sfSettings, true)
	srKill(t, x, "md")
	common := store.Path(x.home, "common")
	rbExec(t, common, "UPDATE md_files SET synced_at = '2020-01-01T00:00:00.000Z'") // the rows of an earlier run
	path := filepath.Join(x.claude, "CLAUDE.md")
	unlock, err := rbApp(t).flockMD(path, syscall.LOCK_EX)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	o := srResume(t)
	want := map[string]any{"path": path, "reason": "lock_timeout"}
	if len(o.NotWritten) != 1 || o.NotWritten[0]["path"] != want["path"] || o.NotWritten[0]["reason"] != want["reason"] {
		t.Fatalf("%+v", o.NotWritten)
	}
}

// A config.json that is lost after step (f): the 0.25 hooks are out, so only the
// resume gives a memory system again.
func TestR_pa_43_ALostConfigAfterTheOldHooksWentIsFinished(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	srKill(t, x, "settings")
	config := filepath.Join(x.home, "config.json")
	s9Write(t, config, "{damaged")
	o := srResume(t)
	if sfRecord(t, x)["state"] != "live" {
		t.Fatalf("%+v", o)
	}
	srOneSystem(t, x)
}

// With the 0.25 hooks still there a lost config can be of a run before step (e):
// it starts again at the checks.
func TestR_pa_168_ALostConfigWithTheOldHooksStartsAgain(t *testing.T) {
	x := sfSetup(t, sfSettings, false)
	srKill(t, x, "record")
	if err := os.Remove(filepath.Join(x.home, "config.json")); err != nil {
		t.Fatal(err)
	}
	if code, out := f28Pa("install", "--switch"); code != 0 || !strings.Contains(out, `"asked"`) {
		t.Fatal(code, out)
	}
	srOneSystem(t, x)
}

func srRows(t *testing.T, path, q string) []map[string]any {
	t.Helper()
	rows, err := query(path, q)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
