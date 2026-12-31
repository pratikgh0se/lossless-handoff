package cli

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// capWorld is noteFixture with a transcript and a full common list: ALL-D10 and
// the next ones are active, ALL-D3 is proposed with a pending "all" question.
type capWorld struct {
	t                  *testing.T
	home, common, path string
	inputs             int
}

const capText = "Save ALL-D3 for all your projects? \"use tabs\" [q:aaaaaaaa]"

func newCapWorld(t *testing.T) *capWorld {
	home := noteFixture(t)
	w := &capWorld{t: t, home: home, common: store.Path(home, "common"),
		path: filepath.Join(os.Getenv("PA_CLAUDE_HOME"), "projects", "p", "s1.jsonl")}
	if err := os.MkdirAll(filepath.Dir(w.path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	sqlRun(t, w.common, "UPDATE sessions SET transcript = ? WHERE sid = 's1'", w.path)
	fill(t, w.common, "ALL", "important", 10, commonMax)
	seedEntry(t, w.common, "ALL", 3, "important", "proposed", "use tabs")
	sqlRun(t, w.common, `INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at)
		VALUES ('Q1', 'aaaaaaaa', 'ALL-D3', '["all"]', 1, ?, '["Save for all projects","Only this project","Do not save"]',
		'pending', 'then')`, capText)
	return w
}

// assistant appends one assistant record to the transcript.
func (w *capWorld) assistant(content map[string]any) {
	line, err := json.Marshal(map[string]any{"type": "assistant", "uuid": fmt.Sprint("u", w.inputs), "sessionId": "s1",
		"timestamp": "2026-12-02T09:59:00.000Z", "message": map[string]any{"role": "assistant", "content": []any{content}}})
	if err != nil {
		w.t.Fatal(err)
	}
	f, err := os.OpenFile(w.path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		w.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		w.t.Fatal(err)
	}
}

// input stores one confirmed owner input.
func (w *capWorld) input(source, kind, words, labels string, paste int) {
	sqlRun(w.t, w.common, `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, question, labels, paste_suspect,
		text_sha, ts, confirmed) VALUES (?, 's1', 'c1', ?, ?, '', ?, ?, ?, '2026-12-02T10:00:00.000Z', 1)`,
		source, kind, words, labels, paste, source)
}

// pick shows a question as a pop-up and picks one label of it.
func (w *capWorld) pick(text string, options []string, label string) {
	w.inputs++
	call := fmt.Sprint("toolu_", w.inputs)
	var list []any
	for _, o := range options {
		list = append(list, map[string]any{"label": o})
	}
	w.assistant(map[string]any{"type": "tool_use", "id": call, "name": "AskUserQuestion", "input": map[string]any{
		"questions": []any{map[string]any{"question": text, "header": "Plot Armor", "options": list}}}})
	w.input("popup:"+call+":0", "popup", label, `["`+label+`"]`, 0)
}

func (w *capWorld) answer(target, choice, quote string) map[string]any {
	w.t.Helper()
	var out, errs strings.Builder
	code := Run([]string{"answer", target, "--choice", choice, "--quote", quote}, &out, &errs)
	got := map[string]any{}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		w.t.Fatalf("exit %d %s %s", code, out.String(), errs.String())
	}
	return got
}

func (w *capWorld) column(q string) string {
	w.t.Helper()
	rows, err := query(w.common, q)
	if err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		out = append(out, fmt.Sprint(r["v"]))
	}
	return strings.Join(out, ",")
}

var allOptions = []string{"Save for all projects", "Only this project", "Do not save"}

// refuseFull answers the "all" question and gives the level_full question.
func (w *capWorld) refuseFull() (id, text string) {
	w.t.Helper()
	w.pick(capText, allOptions, "Save for all projects")
	got := w.answer("Q1", "Save for all projects", "Save for all projects")
	if got["reason"] != "level_full" || got["level"] != "common" {
		w.t.Fatal(got)
	}
	ask := got["ask"].(map[string]any)
	return ask["question_id"].(string), ask["text"].(string)
}

func TestR_pa_1_FullLevelChangesNothing(t *testing.T) {
	w := newCapWorld(t)
	id, _ := w.refuseFull()
	again, _ := w.refuseFull()
	state := w.column(`SELECT status AS v FROM entries WHERE id = 'ALL-D3' UNION ALL SELECT status FROM questions WHERE id = 'Q1'
		UNION ALL SELECT count(*) FROM consumed UNION ALL SELECT count(*) FROM applied
		UNION ALL SELECT count(*) FROM questions WHERE entry_id IS NULL`)
	if state != "proposed,pending,0,0,1" || id != again {
		t.Fatal(state, id, again)
	}
}

func TestR_pa_1_ListByPopupIsOldestFirstAndStoredOnce(t *testing.T) {
	w := newCapWorld(t)
	id, text := w.refuseFull()
	options := []string{"Show me the list", "Not now"}

	// A pop-up with other labels is not a shown record of the question.
	w.pick(text, []string{"Show me the list", "Later"}, "Show me the list")
	if got := w.answer(id, "Show me the list", "Show me the list"); got["reason"] != "question_not_shown" {
		t.Fatal(got)
	}
	sqlRun(t, w.common, "DELETE FROM owner_inputs")
	w.pick(text, options, "Show me the list")
	got := w.answer(id, "Show me the list", "Show me the list")
	list, _ := json.Marshal(got["list"])
	if got["status"] != "applied" || got["entry_id"] != nil || got["transition"] != nil ||
		!strings.HasPrefix(string(list), `[{"id":"ALL-D10"`) || !strings.Contains(string(list), `"id":"ALL-D11"`) {
		t.Fatal(got)
	}
	state := w.column("SELECT status AS v FROM questions WHERE id = '" + id + "' UNION ALL SELECT state FROM consumed")
	if state != "answered,done" {
		t.Fatal(state)
	}
	if got := w.answer(id, "Show me the list", "Show me the list"); got["reason"] != "question_closed" {
		t.Fatal(got)
	}
}

func TestR_pa_1_TypedAnswerOfAPlainQuestion(t *testing.T) {
	w := newCapWorld(t)
	id, text := w.refuseFull()
	w.assistant(map[string]any{"type": "text", "text": text})
	w.input("prompt:pasted", "typed", "yes pasted", "", 1)
	if got := w.answer(id, "Show me the list", "yes pasted"); got["reason"] != "quote_in_paste" {
		t.Fatal(got)
	}
	w.input("prompt:later", "typed", "not now", "", 0)
	if got := w.answer(id, "Not now", "not now"); got["status"] != "applied" || got["list"] != nil {
		t.Fatal(got)
	}
}

func TestR_pa_1_ChooseForAPlainQuestion(t *testing.T) {
	q := &asked{reasons: []string{"level_full"}, options: []string{"Show me the list", "Not now"}}
	for words, want := range map[string]string{
		"yes": "Show me the list", "OK, show me the list.": "Show me the list", "list": "Show me the list",
		"no": "Not now", "later": "Not now", "not now": "Not now", "Show me the list": "Show me the list",
		"yes, later": "", "yesterday": "", "": "", "ok but not the old ones": "",
	} {
		if got := choosePlain(words, q); got != want {
			t.Errorf("choosePlain(%q) = %q, want %q", words, got, want)
		}
	}
}

func TestR_pa_1_TargetBeforeTheQuestionFile(t *testing.T) {
	w := newCapWorld(t)
	sqlRun(t, w.common, "UPDATE entries SET status = 'archived' WHERE status = 'active'")
	ab := store.Path(w.home, "ab")
	sqlRun(t, ab, "UPDATE entries SET status = 'archived'")
	fill(t, ab, "AB", "critical", 20, projectMDMax)
	text := "a moved copy"
	was := levelEffects["Only this project"]
	t.Cleanup(func() { levelEffects["Only this project"] = was })
	levelEffects["Only this project"] = func(a *app, q *asked, _ string) (effect, bool, error) {
		return effect{status: "archived", priority: q.priority, out: map[string]any{"new_id": "AB-D9"},
			before: []target{{ab, func(tx *sql.Tx, wr write) error {
				_, err := tx.Exec(`INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, trust,
					origin, created_at, changed_at, changed_chain, content_hash) VALUES ('AB-D9', 2, 9, 'rule', ?, 'x', 0,
					'critical', 'active', 'owner', 'move', ?, ?, ?, 'h')`, text, wr.now, wr.now, wr.chain)
				return err
			}}},
			write: func(tx *sql.Tx, wr write) error {
				_, err := tx.Exec("UPDATE entries SET status = 'archived', moved_to = 'AB-D9' WHERE id = ?", q.entryID)
				return err
			}}, true, nil
	}
	// "Only this project" of a common entry is not built without a handler.
	w.pick(capText, allOptions, "Only this project")
	got := w.answer("Q1", "Only this project", "Only this project")
	if got["reason"] != "level_full" || got["level"] != "project" {
		t.Fatal(got)
	}
	sqlRun(t, ab, "UPDATE entries SET status = 'archived' WHERE id = 'AB-D20'")
	got = w.answer("Q1", "Only this project", "Only this project")
	if got["status"] != "applied" || got["new_id"] != "AB-D9" {
		t.Fatal(got)
	}
	rows, err := query(ab, "SELECT 1 FROM applied")
	if err != nil || len(rows) != 1 || w.column("SELECT moved_to AS v FROM entries WHERE id = 'ALL-D3'") != "AB-D9" {
		t.Fatal(rows, err)
	}

	// A question that another process closed gets no target.
	a := &app{home: w.home, files: []string{w.common, ab}, logEvent: func(string, map[string]any) {}}
	eff := effect{before: []target{{ab, func(*sql.Tx, write) error {
		t.Fatal("the target of a closed question ran")
		return nil
	}}}}
	if done, err := a.applyFiles(&asked{path: w.common, id: "Q1"}, eff, "x", write{claim: "c2"}); done != 0 ||
		err != refusal("question_closed") {
		t.Fatal(done, err)
	}
}
