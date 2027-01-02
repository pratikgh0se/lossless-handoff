package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

type rrWorld struct {
	*capWorld
	e  f28Env
	p  store.Project
	db string
}

// rrSetup is a project "one" and a terminal chat s1 of chain c1 with a
// transcript. The project is active only with rrActive.
func rrSetup(t *testing.T) *rrWorld {
	t.Helper()
	e := rvSetup(t)
	p, db := rvProject(t, e, "one", "ONE")
	common := store.Path(e.home, "common")
	chat := filepath.Join(os.Getenv("PA_CLAUDE_HOME"), "projects", "p", "s1.jsonl")
	if err := os.MkdirAll(filepath.Dir(chat), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chat, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	dExec(t, common, fmt.Sprintf("INSERT INTO chains (chain, created_at) VALUES ('c1', '%s')", rvNow))
	dExec(t, common, fmt.Sprintf(`INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at,
		interactive) VALUES ('s1', 'c1', '%s', '', '%s', '%s', 1)`, chat, rvNow, rvNow))
	return &rrWorld{capWorld: &capWorld{t: t, home: e.home, common: common, path: chat}, e: e, p: p, db: db}
}

func (w *rrWorld) rrActive() {
	rvSession(w.t, w.e, w.p, "act", rvNow)
}

func (w *rrWorld) decision(num int, text string) string {
	id := rvRule(w.t, w.p, w.db, num, text)
	dExec(w.t, w.db, "UPDATE entries SET kind = 'decision' WHERE id = '"+id+"'")
	return id
}

type rrOutput struct {
	Status, Reason string
	Count          int
	Ask            *question
}

func (w *rrWorld) rest() (int, rrOutput, string) {
	w.t.Helper()
	code, out := f28Pa("migrate", "review", "--rest", "--project", "ONE")
	var got rrOutput
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		w.t.Fatalf("exit %d: %s", code, out)
	}
	return code, got, out
}

// popup picks label of the question in a pop-up and runs `pa answer`.
func (w *rrWorld) popup(q *question, label string) map[string]any {
	w.t.Helper()
	w.t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	defer w.t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	w.pick(q.Text, q.Options, label)
	return w.answer(q.ID, label, label)
}

func (w *rrWorld) states() string {
	w.t.Helper()
	var out []string
	for _, r := range f28Rows(w.t, w.db, "SELECT id, status, priority, status_source FROM entries ORDER BY num") {
		source, _, _ := strings.Cut(fmt.Sprint(r["status_source"]), ":")
		out = append(out, fmt.Sprintf("%v %v %v %s", r["id"], r["status"], r["priority"], source))
	}
	return strings.Join(out, "; ")
}

func TestR_pa_157_OneQuestionWithTheNumber(t *testing.T) {
	w := rrSetup(t)
	w.rrActive()
	rvRule(t, w.p, w.db, 1, "use tabs")
	w.decision(2, "never rebase") // a decision with a hard word does not block
	reviewed := rvRule(t, w.p, w.db, 3, "read by the owner")
	dExec(t, w.db, "UPDATE entries SET status_source = 'popup:x' WHERE id = '"+reviewed+"'")

	code, got, raw := w.rest()
	q := got.Ask
	if code != 0 || got.Count != 2 || q == nil || !q.Strict ||
		!strings.HasPrefix(q.Text, "Keep the other 2 imported rules and decisions of one as important, without a review of each one? [q:") ||
		!slices.Equal(q.Options, []string{"Keep them", "Show me the list", "Not now"}) || q.Reasons[0] != "review_rest" {
		t.Fatal(raw)
	}
	if _, again, raw := w.rest(); again.Ask == nil || again.Ask.ID != q.ID {
		t.Fatal(raw)
	}
	rows := f28Rows(t, w.db, "SELECT entry_id, chain, strict FROM questions")
	if len(rows) != 1 || rows[0]["entry_id"] != nil {
		t.Fatal(rows)
	}
}

func TestR_pa_157_NothingToKeepMakesNoQuestion(t *testing.T) {
	w := rrSetup(t)
	code, got, raw := w.rest()
	if code != 0 || got.Count != 0 || got.Ask != nil || len(f28Rows(t, w.db, "SELECT id FROM questions")) != 0 {
		t.Fatal(code, raw)
	}
}

func TestR_pa_41_ActiveProjectRefusesWhileAHardRuleIsNotRead(t *testing.T) {
	w := rrSetup(t)
	w.rrActive()
	rvRule(t, w.p, w.db, 1, "never push to main")
	rvRule(t, w.p, w.db, 2, "use tabs")
	code, got, raw := w.rest()
	if code == 0 || got.Status != "refused" || got.Reason != "hard_words_first" || got.Count != 1 ||
		len(f28Rows(t, w.db, "SELECT id FROM questions")) != 0 {
		t.Fatal(code, raw)
	}
}

func TestR_pa_41_KeepThemActivatesTheRest(t *testing.T) {
	w := rrSetup(t) // not active: a hard word does not block
	rvRule(t, w.p, w.db, 1, "never push to main")
	w.decision(2, "use sqlite")
	rvAsked(t, w.db, "QR", "ONE-D1", "review", "NULL")
	_, got, _ := w.rest()
	out := w.popup(got.Ask, "Keep them")
	if out["status"] != "applied" {
		t.Fatal(out)
	}
	if s := w.states(); s != "ONE-D1 active important rest; ONE-D2 active important rest" {
		t.Fatal(s)
	}
	for _, r := range f28Rows(t, w.db, "SELECT "+unreviewedCol+", imported_unverified FROM entries") {
		if r["unreviewed"] != int64(0) || r["imported_unverified"] != int64(1) {
			t.Fatal(r)
		}
	}
	if r := f28Rows(t, w.db, "SELECT status FROM questions WHERE id = 'QR'"); r[0]["status"] != "moot" {
		t.Fatal(r)
	}
}

func TestR_pa_41_ProjectThatBecameActiveRefusesTheAnswer(t *testing.T) {
	w := rrSetup(t)
	rvRule(t, w.p, w.db, 1, "never push to main")
	_, got, _ := w.rest()
	w.rrActive()
	out := w.popup(got.Ask, "Keep them")
	if out["reason"] != "hard_words_first" || out["count"] != float64(1) || w.states() != "ONE-D1 proposed important <nil>" {
		t.Fatal(out, w.states())
	}
}

func TestR_pa_158_AChangedSetAsksAgain(t *testing.T) {
	w := rrSetup(t)
	rvRule(t, w.p, w.db, 1, "use tabs")
	_, got, _ := w.rest()
	rvRule(t, w.p, w.db, 2, "use spaces")
	out := w.popup(got.Ask, "Keep them")
	next, _ := out["next_ask"].(map[string]any)
	if out["status"] != "asked" || next == nil || !strings.HasPrefix(fmt.Sprint(next["text"]), "Keep the other 2 ") {
		t.Fatal(out)
	}
	if s := w.states(); s != "ONE-D1 proposed important <nil>; ONE-D2 proposed important <nil>" {
		t.Fatal(s)
	}
	rows := f28Rows(t, w.db, "SELECT status, answer, chain FROM questions ORDER BY asked_at, id")
	if len(rows) != 2 || rows[0]["status"] != "moot" || rows[0]["answer"] != nil || rows[1]["status"] != "pending" {
		t.Fatal(rows)
	}
}

func TestR_pa_158_AChangedRevisionAppliesNothing(t *testing.T) {
	w := rrSetup(t)
	rvRule(t, w.p, w.db, 1, "use tabs")
	_, got, _ := w.rest()
	dExec(t, w.db, "UPDATE entries SET rev = rev + 1")
	if out := w.popup(got.Ask, "Keep them"); out["status"] != "asked" || w.states() != "ONE-D1 proposed important <nil>" {
		t.Fatal(out, w.states())
	}
}

func TestR_pa_158_TypedWordsDoNotKeep(t *testing.T) {
	w := rrSetup(t)
	rvRule(t, w.p, w.db, 1, "use tabs")
	_, got, _ := w.rest()
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	w.say(got.Ask.Text)
	w.input("prompt:1", "typed", "Keep them", "")
	out := w.answer(got.Ask.ID, "Keep them", "Keep them")
	if out["status"] != "refused" || w.states() != "ONE-D1 proposed important <nil>" {
		t.Fatal(out, w.states())
	}
}

func TestR_pa_158_ShowMeTheListChangesNone(t *testing.T) {
	w := rrSetup(t)
	rvRule(t, w.p, w.db, 1, "use tabs")
	w.decision(2, "use sqlite")
	_, got, _ := w.rest()
	out := w.popup(got.Ask, "Show me the list")
	list, _ := out["entries"].([]any)
	if out["status"] != "applied" || len(list) != 2 || list[1].(map[string]any)["text"] != "use sqlite" ||
		w.states() != "ONE-D1 proposed important <nil>; ONE-D2 proposed important <nil>" {
		t.Fatal(out, w.states())
	}
}

// status is `pa migrate status`.
func (w *rrWorld) status() string {
	w.t.Helper()
	code, out := f28Pa("migrate", "status")
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); code != 0 || err != nil {
		w.t.Fatal(code, out)
	}
	for _, key := range []string{"import_done", "ledgers"} {
		if _, ok := got[key]; !ok {
			w.t.Fatal(out)
		}
	}
	return fmt.Sprint(got["rules_total"], got["rules_reviewed"], got["active_projects_unreviewed"], got["switch_ready"])
}

// installed writes the records of the capture install and of one import.
func (w *rrWorld) installed(install, run bool) {
	w.t.Helper()
	files := map[string]bool{filepath.Join(w.e.home, "install.json"): install,
		filepath.Join(w.e.home, "migrate", "run.json"): run}
	for path, on := range files {
		os.Remove(path)
		if !on {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			w.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{"runs":[{}]}`), 0o600); err != nil {
			w.t.Fatal(err)
		}
	}
}

func TestR_pa_159_SwitchReady(t *testing.T) {
	w := rrSetup(t)
	w.rrActive()
	id := rvRule(t, w.p, w.db, 1, "use tabs")
	w.decision(2, "use sqlite") // a decision does not count
	if code, out := f28Pa("migrate", "plan", "--leave-out", "r-key"); code != 0 {
		t.Fatal(out)
	}
	w.installed(true, true)
	want := func(s string) {
		t.Helper()
		if got := w.status(); got != s {
			t.Fatalf("got %s, want %s", got, s)
		}
	}
	want("1 0 [ONE] false")
	for _, source := range []string{"popup:x", "rest:popup:x"} {
		dExec(t, w.db, "UPDATE entries SET status = 'active', status_source = '"+source+"' WHERE id = '"+id+"'")
		want("1 1 [] true")
	}
	dExec(t, w.db, "UPDATE entries SET status = 'archived', status_source = 'import:superseded' WHERE id = '"+id+"'")
	want("0 0 [] true")
	dExec(t, w.db, "UPDATE entries SET status = 'rejected', status_source = 'popup:x' WHERE id = '"+id+"'")
	want("0 0 [] true")
	for _, reason := range []string{"review", "review_level"} {
		rvAsked(t, w.db, "Q"+reason, id, reason, "NULL")
		want("0 0 [ONE] false")
		dExec(t, w.db, "UPDATE questions SET status = 'answered'")
	}
	w.installed(false, true)
	want("0 0 [] false")
	w.installed(true, false)
	want("0 0 [] false")
	w.installed(true, true)
	s9Ledger(t, "n-key", nRoot(t, w.e, "newone"), s9Line(1, "new one"))
	want("0 0 [] false")
}

// hook runs one hook of the chat sid in the project and gives its context.
func (w *rrWorld) hook(name, sid, now string) string {
	w.t.Helper()
	w.t.Setenv("PA_NOW", now)
	w.t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	root := filepath.Join(filepath.Dir(w.e.root), "one")
	chat := filepath.Join(os.Getenv("PA_CLAUDE_HOME"), "projects", "p", sid+".jsonl")
	event := map[string]any{"session_id": sid, "transcript_path": chat, "cwd": root, "source": "startup",
		"hook_event_name": "SessionStart"}
	if name == "prompt" {
		event["hook_event_name"], event["prompt"] = "UserPromptSubmit", "hello"
	}
	data, err := json.Marshal(event)
	if err != nil {
		w.t.Fatal(err)
	}
	stdin := filepath.Join(w.t.TempDir(), "hook.json")
	if err := os.WriteFile(stdin, data, 0o600); err != nil {
		w.t.Fatal(err)
	}
	in, err := os.Open(stdin)
	if err != nil {
		w.t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = old; in.Close() }()
	code, out := f28Pa("hook", name)
	if code != 0 {
		w.t.Fatal(code, out)
	}
	return out
}

func TestR_pa_41_TheKeptMarkShows(t *testing.T) {
	w := rrSetup(t)
	rvRule(t, w.p, w.db, 1, "use tabs")
	_, got, _ := w.rest()
	// Blocks are printed in mode live only.
	if err := os.WriteFile(filepath.Join(w.e.home, "config.json"), []byte(`{"mode":"live"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	w.hook("session-start", "s2", "2026-12-02T10:00:00Z")
	t.Setenv("PA_NOW", "2026-12-02T10:01:00Z")
	if out := w.popup(got.Ask, "Keep them"); out["status"] != "applied" {
		t.Fatal(out)
	}
	line := "use tabs"
	check := func(where, out string) {
		t.Helper()
		if !strings.Contains(out, line) || !strings.Contains(out, "[imported, kept, not read]") ||
			strings.Contains(out, "use tabs [imported, not reviewed]") {
			t.Fatalf("%s: %s", where, out)
		}
	}
	check("per message", w.hook("prompt", "s2", "2026-12-02T10:02:00Z"))
	check("start block", w.hook("session-start", "s3", "2026-12-02T10:03:00Z"))
	_, list := f28Pa("list", "--project", "ONE")
	check("list", list)
	// An owner act on this one entry ends the mark.
	dExec(t, w.db, "UPDATE entries SET status_source = 'popup:y'")
	if _, list := f28Pa("list", "--project", "ONE"); strings.Contains(list, "[imported") {
		t.Fatal(list)
	}
}

func TestR_pa_157_AChangedLineKeepsItsOwnQuestion(t *testing.T) {
	w, e, prefix := daWorld(t, dRule)
	old := prefix + "-D1"
	w.exec(w.ab, "UPDATE entries SET status = 'active', status_source = 'typed:owner' WHERE id = ?", old)
	dChange(t, e, w.ab, daChanged, "- D2 [2026-11-02] [rule] use tabs | why: w")
	changed := daNew(t, w.ab)
	rest := func() rrOutput {
		t.Helper()
		code, out := f28Pa("migrate", "review", "--rest", "--project", prefix)
		var got rrOutput
		if err := json.Unmarshal([]byte(out), &got); code != 0 || err != nil || got.Ask == nil {
			t.Fatal(code, out)
		}
		return got
	}
	got := rest()
	if got.Count != 1 {
		t.Fatal(got.Count)
	}
	w.showPick(got.Ask.Text, got.Ask.Options, "Keep them")
	if out := w.answer(got.Ask.ID, "Keep them", "Keep them"); out["status"] != "applied" {
		t.Fatal(out)
	}
	if s := daStatus(t, w.ab, changed); s != "proposed important" {
		t.Fatal(s)
	}
	if p := daPending(t, w.ab); len(p) != 1 || !strings.HasSuffix(p[0], `["review"]`) {
		t.Fatal(p)
	}
	// With the old entry gone, the new one is part of the rest.
	w.exec(w.ab, "UPDATE entries SET status = 'archived' WHERE id = ?", old)
	if got := rest(); got.Count != 1 {
		t.Fatal(got.Count)
	}
}
