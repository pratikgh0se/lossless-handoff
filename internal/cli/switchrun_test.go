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

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const xwAnswered = "2026-12-02T10:00:00.000Z"

// xwRecord is swRecord with keys of a capture install that must stay.
const xwRecord = `{"version":1,"mode":"capture","installed_at":"2026-12-01T12:00:00.000Z","backup":"/b/s.json",` +
	`"added":[{"event":"Stop"}]}`

type xwEnv struct {
	f28Env
	path, prefix, stub string
}

// xwSetup is swSetup with a model program that passes the doctor.
func xwSetup(t *testing.T, lines ...string) (x xwEnv) {
	t.Helper()
	if len(lines) == 0 {
		lines = []string{s9Line(1, "one")}
	}
	x.f28Env, x.path, x.prefix = swSetup(t, lines...)
	s9Write(t, filepath.Join(x.home, "install.json"), xwRecord)
	x.stub = filepath.Join(t.TempDir(), "claude-stub")
	xwStub(t, x.stub, "2.1.400")
	t.Setenv("PA_CLAUDE_BIN", x.stub)
	return x
}

func xwStub(t *testing.T, path, version string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho "+version+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

// xwAsk asks the question of the switch and answers it with Proceed.
func xwAsk(t *testing.T, x xwEnv) string {
	t.Helper()
	code, out := f28Pa("install", "--switch")
	var got struct {
		Ask struct {
			ID string `json:"question_id"`
		}
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || got.Ask.ID == "" {
		t.Fatalf("ask: exit %d %s", code, out)
	}
	rbExec(t, store.Path(x.home, "common"), `INSERT OR IGNORE INTO owner_inputs (source_id, sid, chain, kind, words, text_sha, ts)
		VALUES ('src-1', 's', 's', 'popup', 'Proceed', 'x', ?)`, xwAnswered)
	rbExec(t, store.Path(x.home, "common"), `UPDATE questions SET status = 'answered', answer = 'Proceed',
		answer_source = 'src-1', answered_at = ? WHERE id = ?`, xwAnswered, got.Ask.ID)
	return got.Ask.ID
}

func xwConfirm(qid string) (int, string) { return f28Pa("install", "--switch", "--confirm", qid) }

// xwFiles is the bytes of settings.json, config.json and install.json.
func xwFiles(x xwEnv) (out []string) {
	for _, f := range []string{filepath.Join(x.claude, "settings.json"), filepath.Join(x.home, "config.json"),
		filepath.Join(x.home, "install.json")} {
		data, _ := os.ReadFile(f)
		out = append(out, string(data))
	}
	return out
}

func xwUsed(t *testing.T, x xwEnv) int {
	t.Helper()
	return len(f28Rows(t, store.Path(x.home, "common"), "SELECT 1 FROM consumed WHERE command = 'op'"))
}

// xwRefused runs the confirm, wants this refusal and no change of a setting, the
// mode or the answer.
func xwRefused(t *testing.T, x xwEnv, qid, reason string) string {
	t.Helper()
	before := xwFiles(x)
	code, out := xwConfirm(qid)
	if code != exitRefused || !strings.Contains(out, `"reason":"`+reason+`"`) || strings.Count(out, "\n") != 1 {
		t.Fatalf("exit %d %s, want %s", code, out, reason)
	}
	if after := xwFiles(x); !reflect.DeepEqual(before, after) || xwUsed(t, x) != 0 {
		t.Fatalf("%s: a file changed or the answer is used: %v", reason, after)
	}
	return out
}

func xwRuns(t *testing.T, qid string) {
	t.Helper()
	if code, out := xwConfirm(qid); code != 0 || !strings.Contains(out, `"status":"switching"`) {
		t.Fatalf("exit %d %s", code, out)
	}
}

// xwDuringDelta runs f one time while the delta reads the ledgers.
func xwDuringDelta(t *testing.T, f func()) {
	t.Helper()
	old, done := rereadLedger, false
	t.Cleanup(func() { rereadLedger = old })
	rereadLedger = func(path string) ([]byte, error) {
		data, err := old(path)
		if !done {
			done = true
			f()
		}
		return data, err
	}
}

// Every check fails at the start; each step repairs the first one. This is the
// first round: the delta must not run.
func TestR_pa_162_AndR_pa_163_OrderOfTheFirstRound(t *testing.T) {
	x := xwSetup(t, "- D1 [2026-11-01] [rule] a rule | why: w")
	qid := xwAsk(t, x)
	rbActive(t, x.f28Env, x.root)
	record := filepath.Join(x.home, "install.json")
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	s9Write(t, rbApp(t).rollbackRecordPath(), "{}")
	t.Setenv("CLAUDECODE", "1")
	s9Ledger(t, "z-new", x.root, s9Line(1, "more"))
	xwStub(t, x.stub, "1.0.0")
	xwDuringDelta(t, func() { t.Error("the delta ran in a refused first round") })

	xwRefused(t, x, "no-such-question", "wrong_stage")
	s9Write(t, record, xwRecord)
	xwRefused(t, x, "no-such-question", "rollback_open")
	if err := os.Remove(rbApp(t).rollbackRecordPath()); err != nil {
		t.Fatal(err)
	}
	xwRefused(t, x, "no-such-question", "in_chat")
	t.Setenv("CLAUDECODE", "")
	xwRefused(t, x, "no-such-question", "unreviewed_rules")
	rbExec(t, x.path, "UPDATE entries SET status = 'archived' WHERE kind = 'rule'")
	xwRefused(t, x, "no-such-question", "new_ledger")
	if err := os.RemoveAll(filepath.Join(os.Getenv("HOME"), ".local", "state", "claude-handoffs", "projects", "z-new")); err != nil {
		t.Fatal(err)
	}
	xwRefused(t, x, "no-such-question", "op_not_confirmed")
	xwRefused(t, x, qid, "doctor_failed")
}

func TestR_pa_162_AnAnswerThatDoesNotFitIsRefused(t *testing.T) {
	for name, change := range map[string]string{
		"other choice": "UPDATE questions SET answer = 'Do not proceed' WHERE id = ?",
		"not answered": "UPDATE questions SET status = 'pending' WHERE id = ?",
		"old pick": "UPDATE owner_inputs SET ts = '2026-12-02T09:30:00.000Z' " +
			"WHERE source_id = (SELECT answer_source FROM questions WHERE id = ?)",
		"30 minutes": "UPDATE questions SET answered_at = '2026-12-02T09:30:00.000Z' WHERE id = ?",
		"other op":   "UPDATE questions SET op = 'switch entries:1 files:0' WHERE id = ?",
	} {
		t.Run(name, func(t *testing.T) {
			x := xwSetup(t)
			qid := xwAsk(t, x)
			rbExec(t, store.Path(x.home, "common"), change, qid)
			xwRefused(t, x, qid, "op_not_confirmed")
		})
	}
	t.Run("the number of entries changed", func(t *testing.T) {
		x := xwSetup(t)
		qid := xwAsk(t, x)
		s9Write(t, filepath.Join(x.claude, "settings.json"), "{}")
		xwRefused(t, x, qid, "op_not_confirmed")
	})
}

func TestR_pa_163_TheAnswerStillWorksAfterEachRefusal(t *testing.T) {
	record := func(x xwEnv) string { return filepath.Join(x.home, "install.json") }
	stateDir := func(key string) string {
		return filepath.Join(os.Getenv("HOME"), ".local", "state", "claude-handoffs", "projects", key)
	}
	for reason, c := range map[string]struct{ break_, repair func(*testing.T, xwEnv) }{
		"wrong_stage": {func(t *testing.T, x xwEnv) { _ = os.Remove(record(x)) },
			func(t *testing.T, x xwEnv) { s9Write(t, record(x), xwRecord) }},
		"rollback_open": {func(t *testing.T, x xwEnv) { s9Write(t, rbApp(t).rollbackRecordPath(), "{}") },
			func(t *testing.T, x xwEnv) { _ = os.Remove(rbApp(t).rollbackRecordPath()) }},
		"in_chat": {func(t *testing.T, x xwEnv) { t.Setenv("CLAUDE_CODE_SESSION_ID", "s") },
			func(t *testing.T, x xwEnv) { t.Setenv("CLAUDE_CODE_SESSION_ID", "") }},
		"new_ledger": {func(t *testing.T, x xwEnv) { s9Ledger(t, "z-new", x.root, s9Line(1, "more")) },
			func(t *testing.T, x xwEnv) { _ = os.RemoveAll(stateDir("z-new")) }},
		"doctor_failed": {func(t *testing.T, x xwEnv) { xwStub(t, x.stub, "1.0.0") },
			func(t *testing.T, x xwEnv) { xwStub(t, x.stub, "2.1.400") }},
	} {
		t.Run(reason, func(t *testing.T) {
			x := xwSetup(t)
			qid := xwAsk(t, x)
			dAppend(t, "r-key", s9Line(2, "two"))
			c.break_(t, x)
			xwRefused(t, x, qid, reason)
			c.repair(t, x)
			xwRuns(t, qid)
		})
	}
}

// Each of these comes only with the delta: the checks before it pass.
func TestR_pa_162_AndR_pa_163_TheSecondRound(t *testing.T) {
	rule := "- D2 [2026-11-01] [rule] a new rule | why: w"
	for name, c := range map[string]struct {
		ledger []string // the lines of the ledger at the confirm
		active bool
		during func(*testing.T, xwEnv)
		want   string // "" = the switch runs
		text   string // the entry of the delta
	}{
		"new rule": {ledger: []string{s9Line(1, "one"), rule}, active: true, want: "unreviewed_rules", text: "a new rule"},
		"new rule that is ended": {ledger: []string{s9Line(1, "one"),
			"- D2 [2026-11-01] RESOLVED [2026-11-02]: done | was: [rule] an ended rule | why: w"},
			active: true, want: "unreviewed_rules", text: "an ended rule"},
		"new review question": {ledger: []string{s9Line(1, "one, changed")}, active: true,
			want: "unreviewed_rules", text: "one, changed"},
		"rule of a project that is not active": {ledger: []string{s9Line(1, "one"), rule}, text: "a new rule"},
		"new decision":                         {ledger: []string{s9Line(1, "one"), s9Line(2, "two")}, active: true, text: "two"},
		"new ledger": {ledger: []string{s9Line(1, "one"), s9Line(2, "two")}, want: "new_ledger", text: "two",
			during: func(t *testing.T, x xwEnv) { s9Ledger(t, "z-new", x.root, s9Line(1, "more")) }},
		"settings changed": {ledger: []string{s9Line(1, "one"), s9Line(2, "two")}, want: "op_not_confirmed", text: "two",
			during: func(t *testing.T, x xwEnv) { s9Write(t, filepath.Join(x.claude, "settings.json"), "{}") }},
		"doctor": {ledger: []string{s9Line(1, "one"), s9Line(2, "two")}, want: "doctor_failed", text: "two",
			during: func(t *testing.T, x xwEnv) { xwStub(t, x.stub, "1.0.0") }},
	} {
		t.Run(name, func(t *testing.T) {
			x := xwSetup(t)
			rbExec(t, x.path, "UPDATE entries SET status_source = 'typed-1' WHERE num = 1") // an owner act
			if c.active {
				rbActive(t, x.f28Env, x.root)
			}
			qid := xwAsk(t, x)
			s9Ledger(t, "r-key", x.root, c.ledger...)
			before := xwFiles(x)
			if c.during != nil {
				xwDuringDelta(t, func() { c.during(t, x); before = xwFiles(x) })
			}
			code, out := xwConfirm(qid)
			if c.want == "" {
				if code != 0 {
					t.Fatalf("exit %d %s", code, out)
				}
			} else {
				if code != exitRefused || !strings.Contains(out, `"reason":"`+c.want+`"`) || strings.Count(out, "\n") != 1 {
					t.Fatalf("exit %d %s, want %s", code, out, c.want)
				}
				if !reflect.DeepEqual(before, xwFiles(x)) || xwUsed(t, x) != 0 {
					t.Fatalf("a file changed or the answer is used: %v", xwFiles(x))
				}
			}
			if rows := f28Rows(t, x.path, "SELECT 1 FROM entries WHERE text = '"+c.text+"'"); len(rows) != 1 {
				t.Fatalf("entry %q of the delta: %v", c.text, rows)
			}
		})
	}
}

func TestR_pa_163_AnErrorInTheBackupsChangesNothing(t *testing.T) {
	x := xwSetup(t)
	qid := xwAsk(t, x)
	dir := filepath.Join(x.home, "backups")
	if err := os.Rename(dir, dir+".away"); err != nil {
		t.Fatal(err)
	}
	s9Write(t, dir, "not a folder")
	before := xwFiles(x)
	if code, out := xwConfirm(qid); code == 0 || !reflect.DeepEqual(before, xwFiles(x)) || xwUsed(t, x) != 0 {
		t.Fatalf("exit %d %s", code, out)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	xwRuns(t, qid)
}

func TestR_pa_164_BackupsRecordModeAndAnswer(t *testing.T) {
	x := xwSetup(t)
	statusLine := `{"type":"command",   "command": "their <line> & more"}`
	settings := strings.Replace(swSettings, `"model": "m",`, `"model": "m", "statusLine": `+statusLine+`,`, 1)
	s9Write(t, filepath.Join(x.claude, "settings.json"), settings)
	s9Write(t, filepath.Join(x.home, "config.json"), `{"mode":"capture","weekly_limit_tokens":7,"own_key":"kept"}`)
	qid := xwAsk(t, x)
	stores, err := filepath.Glob(filepath.Join(x.home, "stores", "*.db"))
	if err != nil || len(stores) < 2 {
		t.Fatal(stores, err)
	}
	config := xwFiles(x)[1]
	code, out := xwConfirm(qid)
	var got struct {
		Status  string
		Backups switchBackup
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || got.Status != "switching" {
		t.Fatalf("exit %d %s", code, out)
	}
	b := got.Backups
	for path, want := range map[string]string{b.Settings.(string): settings, b.Config: config} {
		data, err := os.ReadFile(path)
		info, statErr := os.Stat(path)
		if err != nil || statErr != nil || string(data) != want || info.Mode().Perm() != 0o600 ||
			filepath.Dir(path) != filepath.Join(x.home, "backups") {
			t.Fatalf("backup %s: %q %v %v", path, data, err, statErr)
		}
	}
	for _, path := range stores {
		copied := filepath.Join(b.Stores, filepath.Base(path))
		query := "SELECT count(*) AS n FROM entries"
		if !reflect.DeepEqual(f28Rows(t, copied, query), f28Rows(t, path, query)) {
			t.Fatal("store copy", copied)
		}
	}
	xwCheckRecord(t, x, b, statusLine)
	var cfg map[string]any
	if err := json.Unmarshal([]byte(xwFiles(x)[1]), &cfg); err != nil ||
		cfg["mode"] != "live" || cfg["own_key"] != "kept" || cfg["weekly_limit_tokens"] != float64(7) {
		t.Fatal(cfg, err)
	}
	if xwUsed(t, x) != 1 || xwFiles(x)[0] != settings {
		t.Fatal("answer not used, or settings.json changed")
	}
	if code, out := xwConfirm(qid); code != exitRefused || !strings.Contains(out, `"already_live"`) {
		t.Fatalf("second run: exit %d %s", code, out)
	}
}

func xwCheckRecord(t *testing.T, x xwEnv, b switchBackup, statusLine string) {
	t.Helper()
	var rec, capture map[string]any
	if err := json.Unmarshal([]byte(xwFiles(x)[2]), &rec); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(xwRecord), &capture); err != nil {
		t.Fatal(err)
	}
	for k, v := range capture {
		if !reflect.DeepEqual(rec[k], v) {
			t.Fatalf("key %s: %v", k, rec[k])
		}
	}
	backups := map[string]any{"settings": b.Settings, "config": b.Config, "stores": b.Stores}
	if rec["state"] != "switching" || rec["switched_at"] != xwAnswered || rec["status_line_before"] != statusLine ||
		!reflect.DeepEqual(rec["switch_backups"], backups) {
		t.Fatalf("record %v", rec)
	}
	var entries []string
	for _, v := range rec["old_entries"].([]any) {
		e := v.(map[string]any)
		h := e["handler"].(map[string]any)
		matcher, _ := e["matcher"].(string)
		entries = append(entries, e["event"].(string)+" "+matcher+" "+h["type"].(string)+" "+h["command"].(string))
	}
	want := []string{"SessionStart compact command python3 /h/postcompact-inject.py --part 1",
		"PreCompact  command python3 /h/precompact-handoff.py",
		"UserPromptSubmit  command python3 /h/handoff-nudge.py", "UserPromptSubmit  command python3 /h/auto-recall.py",
		"SessionEnd  command python3 /h/recall.py session-end"}
	if !slices.Equal(entries, want) {
		t.Fatalf("entries %q", entries)
	}
}

func TestR_pa_164_NoSettingsFileAndNoStatusLine(t *testing.T) {
	x := xwSetup(t)
	if err := os.Remove(filepath.Join(x.claude, "settings.json")); err != nil {
		t.Fatal(err)
	}
	xwRuns(t, xwAsk(t, x))
	var rec map[string]any
	if err := json.Unmarshal([]byte(xwFiles(x)[2]), &rec); err != nil {
		t.Fatal(err)
	}
	line, has := rec["status_line_before"]
	if !has || line != nil || rec["switch_backups"].(map[string]any)["settings"] != nil {
		t.Fatalf("record %v", rec)
	}
}

// A kill after each write shows the order: backups, record, mode, answer.
func TestR_pa_164_Order(t *testing.T) {
	for _, step := range []string{"backups", "record", "mode"} {
		t.Run(step, func(t *testing.T) {
			x := xwSetup(t)
			qid := xwAsk(t, x)
			before := xwFiles(x)
			old := switchStop
			t.Cleanup(func() { switchStop = old })
			switchStop = func(after string) error {
				if after == step {
					return errors.New("killed")
				}
				return nil
			}
			if code, out := xwConfirm(qid); code == 0 {
				t.Fatal(out)
			}
			after := xwFiles(x)
			copies, err := filepath.Glob(filepath.Join(x.home, "backups", "config-*.json"))
			sets, setErr := filepath.Glob(filepath.Join(x.home, "backups", "2026*", "common.db"))
			if err != nil || setErr != nil || len(copies) != 1 || len(sets) != 1 {
				t.Fatal("backups", copies, sets)
			}
			if wrote := before[2] != after[2]; wrote != (step != "backups") {
				t.Fatal("record", after[2])
			}
			if live := strings.Contains(after[1], `"live"`); live != (step == "mode") {
				t.Fatal("mode", after[1])
			}
			if xwUsed(t, x) != 0 {
				t.Fatal("the answer is used before the end")
			}
		})
	}
}

func TestR_pa_164_AnAnswerThatGetsOldDuringTheDeltaStillCounts(t *testing.T) {
	x := xwSetup(t)
	qid := xwAsk(t, x)
	xwDuringDelta(t, func() {
		if err := os.Setenv("PA_NOW", "2026-12-02T11:00:00Z"); err != nil {
			t.Error(err)
		}
	})
	xwRuns(t, qid)
	if xwUsed(t, x) != 1 {
		t.Fatal("the answer is not used")
	}
}

func TestR_pa_164_OneAnswerGivesOneRunAlsoAtTheSameMoment(t *testing.T) {
	x := xwSetup(t)
	qid := xwAsk(t, x)
	out := make(chan string, 2)
	for range 2 {
		go func() {
			_, got := xwConfirm(qid)
			out <- got
		}()
	}
	got := []string{<-out, <-out}
	slices.Sort(got)
	if !strings.Contains(got[0], `"switching"`) || !strings.Contains(got[1], `"already_live"`) || xwUsed(t, x) != 1 {
		t.Fatal(got)
	}
	sets, err := filepath.Glob(filepath.Join(x.home, "backups", "config-*.json"))
	if err != nil || len(sets) != 1 {
		t.Fatal(sets, err)
	}
}
