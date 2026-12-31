package cli

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// capWorld is noteFixture with a transcript and a full common list: ALL-D10 and
// the next ones are active, ALL-D3 is proposed with a pending "all" question.
type capWorld struct {
	t                  *testing.T
	home, common, path string
	inputs, code       int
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

// say shows a text in the chat.
func (w *capWorld) say(text string) {
	w.inputs++
	w.assistant(map[string]any{"type": "text", "text": text})
}

// input stores one confirmed owner input.
func (w *capWorld) input(source, kind, words, labels string) {
	sqlRun(w.t, w.common, `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, question, labels, paste_suspect,
		text_sha, ts, confirmed) VALUES (?, 's1', 'c1', ?, ?, '', ?, 0, ?, '2026-12-02T10:00:00.000Z', 1)`,
		source, kind, words, labels, source)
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
	w.input("popup:"+call+":0", "popup", label, `["`+label+`"]`)
}

func (w *capWorld) answer(target, choice, quote string) map[string]any {
	w.t.Helper()
	var out, errs strings.Builder
	w.code = Run([]string{"answer", target, "--choice", choice, "--quote", quote}, &out, &errs)
	got := map[string]any{}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		w.t.Fatalf("exit %d %s %s", w.code, out.String(), errs.String())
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

// entries is every entry, conflict and link of the common file.
func (w *capWorld) entries() string {
	w.t.Helper()
	var out strings.Builder
	for _, table := range []string{"entries", "conflicts", "links"} {
		rows, err := query(w.common, "SELECT * FROM "+table)
		if err != nil {
			w.t.Fatal(err)
		}
		fmt.Fprintln(&out, rows)
	}
	return out.String()
}

var (
	allOptions  = []string{"Save for all projects", "Only this project", "Do not save"}
	listOptions = []string{"Show me the list", "Not now"}
)

// saveForAll picks "Save for all projects" in the pop-up of Q1.
func (w *capWorld) saveForAll() map[string]any {
	w.t.Helper()
	w.pick(capText, allOptions, "Save for all projects")
	return w.answer("Q1", "Save for all projects", "Save for all projects")
}

// refuseFull answers the "all" question and gives the level_full question.
func (w *capWorld) refuseFull() (id, text string) {
	w.t.Helper()
	got := w.saveForAll()
	if got["reason"] != "level_full" || got["level"] != "common" {
		w.t.Fatal(got)
	}
	ask := got["ask"].(map[string]any)
	return ask["question_id"].(string), ask["text"].(string)
}

const openWork = `SELECT status AS v FROM entries WHERE id = 'ALL-D3'
	UNION ALL SELECT status FROM questions WHERE id = 'Q1' UNION ALL SELECT count(*) FROM consumed
	UNION ALL SELECT count(*) FROM applied UNION ALL SELECT count(*) FROM questions WHERE entry_id IS NULL`

func TestR_pa_1_AnswerAboveTheCapChangesNoEntry(t *testing.T) {
	w := newCapWorld(t)
	before := w.entries()
	id, _ := w.refuseFull()
	made := w.column("SELECT reasons AS v FROM questions WHERE id = '" + id + "'")
	if after := w.entries(); after != before || made != `["level_full"]` {
		t.Fatal(made, after)
	}
}

func TestR_pa_1_AnswerWithNoEntryIsStoredOnce(t *testing.T) {
	w := newCapWorld(t)
	id, text := w.refuseFull()
	w.pick(text, listOptions, "Not now")
	if got := w.answer(id, "Not now", "Not now"); got["status"] != "applied" {
		t.Fatal(got)
	}
	w.pick(text, listOptions, "Show me the list")
	if got := w.answer(id, "Show me the list", "Show me the list"); got["reason"] != "question_closed" {
		t.Fatal(got)
	}
	state := w.column(`SELECT answer AS v FROM questions WHERE id = '` + id + `' UNION ALL SELECT state FROM consumed
		UNION ALL SELECT count(*) FROM applied`)
	if state != "Not now,done,1" {
		t.Fatal(state)
	}
}

// A move writes its target before the file of the question; the cap holds there.
func TestR_pa_1_TargetAboveTheCap(t *testing.T) {
	w := newCapWorld(t)
	ab := store.Path(w.home, "ab")
	sqlRun(t, ab, "UPDATE entries SET status = 'archived'")
	fill(t, ab, "AB", "critical", 20, projectMDMax)
	was := levelEffects["Only this project"]
	t.Cleanup(func() { levelEffects["Only this project"] = was })
	levelEffects["Only this project"] = func(a *app, q *asked, _ string) (effect, bool, error) {
		return effect{status: "archived", priority: q.priority, out: map[string]any{"new_id": "AB-D9"},
			before: []target{{ab, func(tx *sql.Tx, wr write) error {
				_, err := tx.Exec(`INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, trust,
					origin, created_at, changed_at, changed_chain, content_hash) VALUES ('AB-D9', 2, 9, 'rule', 'a moved copy', 'x', 0,
					'critical', 'active', 'owner', 'move', ?, ?, ?, 'h')`, wr.now, wr.now, wr.chain)
				return err
			}}},
			write: func(tx *sql.Tx, wr write) error {
				_, err := tx.Exec("UPDATE entries SET status = 'archived', moved_to = 'AB-D9' WHERE id = ?", q.entryID)
				return err
			}}, true, nil
	}
	w.pick(capText, allOptions, "Only this project")
	got := w.answer("Q1", "Only this project", "Only this project")
	rows, err := query(ab, "SELECT 1 FROM entries WHERE id = 'AB-D9'")
	if got["reason"] != "level_full" || got["level"] != "project" || err != nil || len(rows) != 0 {
		t.Fatal(got, rows, err)
	}
	if state := w.column(openWork); state != "proposed,pending,0,0,0" {
		t.Fatal(state)
	}
	sqlRun(t, ab, "UPDATE entries SET status = 'archived' WHERE id = 'AB-D20'")
	got = w.answer("Q1", "Only this project", "Only this project")
	if got["status"] != "applied" || got["new_id"] != "AB-D9" {
		t.Fatal(got)
	}
}

// room leaves active common entries so that the line of ALL-D3 goes over
// COMMON_MAX by over bytes.
func (w *capWorld) room(over int) {
	line := commonLine(startEntry{id: "ALL-D3", kind: "rule", text: "use tabs", trust: "owner"})
	sqlRun(w.t, w.common, "UPDATE entries SET status = 'archived' WHERE status = 'active'")
	fill(w.t, w.common, "ALL", "important", 100, commonMax-len(line)-1+over)
}

func TestR_pa_51_OneByteOverTheCommonCap(t *testing.T) {
	w := newCapWorld(t)
	w.room(1)
	before := w.entries()
	got := w.saveForAll()
	if got["status"] != "refused" || got["reason"] != "level_full" || got["level"] != "common" || w.code != 1 {
		t.Fatal(w.code, got)
	}
	state := w.column(openWork)
	if w.entries() != before || state != "proposed,pending,0,0,1" || commonMax != 1500 {
		t.Fatal(state)
	}
}

func TestR_pa_51_ExactlyTheCommonCapIsAccepted(t *testing.T) {
	w := newCapWorld(t)
	w.room(0)
	if got := w.saveForAll(); got["status"] != "applied" || w.code != 0 {
		t.Fatal(w.code, got)
	}
	if state := w.column(openWork); state != "active,answered,1,1,0" {
		t.Fatal(state)
	}
}

func TestR_pa_52_OneQuestionWhileItIsPending(t *testing.T) {
	w := newCapWorld(t)
	id, text := w.refuseFull()
	again, textAgain := w.refuseFull()
	want := fmt.Sprintf("The common list of all your projects is full (%d of %d bytes).", commonMax, commonMax)
	made := w.column("SELECT count(*) AS v FROM questions WHERE entry_id IS NULL")
	if !strings.HasPrefix(text, want) || id != again || text != textAgain || made != "1" {
		t.Fatal(text, id, again, made)
	}
}

// task stores one task of the common file that last changed at changed.
func (w *capWorld) task(num int, status, changed string) {
	id := seedEntry(w.t, w.common, "ALL", num, "normal", status, "a task")
	sqlRun(w.t, w.common, "UPDATE entries SET kind = 'task', changed_at = ? WHERE id = ?", changed, id)
}

func ids(list any) string {
	var out []string
	for _, item := range list.([]any) {
		out = append(out, item.(map[string]any)["id"].(string))
	}
	return strings.Join(out, " ")
}

func TestR_pa_53_ShowMeTheList(t *testing.T) {
	w := newCapWorld(t)
	id, text := w.refuseFull()
	w.task(91, "active", "2000-01-01T00:00:00.000Z")
	w.task(90, "active", "2000-01-02T00:00:00.000Z")
	w.task(92, "active", "2999-01-01T00:00:00.000Z")   // changed lately
	w.task(93, "archived", "2000-01-01T00:00:00.000Z") // not open
	before := w.entries()
	w.pick(text, listOptions, "Show me the list")
	got := w.answer(id, "Show me the list", "Show me the list")
	if got["status"] != "applied" || got["entry_id"] != nil || got["transition"] != nil {
		t.Fatal(got)
	}
	// The open tasks are active common entries too, so the list has them.
	list := ids(got["list"])
	if !strings.HasPrefix(list, "ALL-D10 ALL-D11 ") || strings.Contains(list, "ALL-D3 ") {
		t.Fatal(list)
	}
	if tasks := ids(got["tasks"]); tasks != "ALL-D90 ALL-D91" {
		t.Fatal(tasks)
	}
	if after := w.entries(); after != before {
		t.Fatal(after)
	}
}

func TestR_pa_53_TaskOfExactly14Days(t *testing.T) {
	w := newCapWorld(t)
	_, text := w.refuseFull()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	w.task(90, "active", now.Add(-14*24*time.Hour).Format(logx.TimeFormat))
	w.task(91, "active", now.Add(-14*24*time.Hour+time.Second).Format(logx.TimeFormat))
	a := &app{home: w.home, now: now}
	e, err := a.levelList(&asked{path: w.common, text: text}, "Show me the list")
	if err != nil {
		t.Fatal(err)
	}
	if tasks := e.out["tasks"].([]map[string]any); len(tasks) != 1 || tasks[0]["id"] != "ALL-D90" {
		t.Fatal(tasks)
	}
}

func TestR_pa_53_NotNowChangesNothingElse(t *testing.T) {
	w := newCapWorld(t)
	id, text := w.refuseFull()
	before := w.entries()
	w.say(text)
	w.input("prompt:later", "typed", "later", "")
	got := w.answer(id, "Not now", "later")
	if got["status"] != "applied" || got["list"] != nil || got["tasks"] != nil {
		t.Fatal(got)
	}
	state := w.column("SELECT status AS v FROM questions ORDER BY id = 'Q1'")
	if w.entries() != before || state != "answered,pending" {
		t.Fatal(state)
	}
}

func TestR_pa_53_TypedWords(t *testing.T) {
	// Each question with these options takes the words, not only level_full.
	for _, reason := range []string{"level_full", "demote"} {
		q := &asked{reasons: []string{reason}, options: listOptions}
		for words, want := range map[string]string{
			"yes": "Show me the list", "ok": "Show me the list", "okay": "Show me the list",
			"show me": "Show me the list", "list": "Show me the list", "OK, show me the list.": "Show me the list",
			"no": "Not now", "not now": "Not now", "later": "Not now", "Show me the list": "Show me the list",
			"yes, later": "", "yesterday": "", "": "", "ok but not the old ones": "",
		} {
			if got := choosePlain(words, q); got != want {
				t.Errorf("%s: choosePlain(%q) = %q, want %q", reason, words, got, want)
			}
		}
	}
}

func TestR_pa_54_TypedAnswerNeedsTheFullText(t *testing.T) {
	w := newCapWorld(t)
	id, text := w.refuseFull()
	w.input("prompt:yes", "typed", "yes", "")
	for _, shown := range []string{"", "The common list is full " + text[strings.LastIndex(text, "[q:"):]} {
		if shown != "" {
			w.say(shown)
		}
		if got := w.answer(id, "Show me the list", "yes"); got["reason"] != "question_not_shown" {
			t.Fatal(shown, got)
		}
	}
	w.say("A question: " + text)
	if got := w.answer(id, "Show me the list", "yes"); got["status"] != "applied" {
		t.Fatal(got)
	}
}

func TestR_pa_54_PopupNeedsTheOptionLabels(t *testing.T) {
	w := newCapWorld(t)
	id, text := w.refuseFull()
	w.pick(text, []string{"Show me the list", "Later"}, "Show me the list")
	if got := w.answer(id, "Show me the list", "Show me the list"); got["reason"] != "question_not_shown" {
		t.Fatal(got)
	}
	sqlRun(t, w.common, "DELETE FROM owner_inputs")
	w.pick(text, listOptions, "Show me the list")
	if got := w.answer(id, "Show me the list", "Show me the list"); got["status"] != "applied" {
		t.Fatal(got)
	}
}

func TestR_pa_54_AskPrintsTheQuestion(t *testing.T) {
	w := newCapWorld(t)
	id, text := w.refuseFull()
	var out, errs strings.Builder
	code := Run([]string{"ask", id}, &out, &errs)
	var got struct{ Questions []askQuestion }
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil || code != 0 || len(got.Questions) != 1 {
		t.Fatal(code, out.String(), errs.String())
	}
	q := got.Questions[0]
	if q.Question != text || len(q.Options) != 2 || q.Options[0].Label != listOptions[0] || q.Options[1].Label != listOptions[1] {
		t.Fatal(q)
	}
}

func TestR_pa_53_ReviewRestTakesLabelsOnly(t *testing.T) {
	q := &asked{reasons: []string{"review_rest"}, options: append([]string{"Keep them"}, listOptions...)}
	for words, want := range map[string]string{
		"yes": "", "ok": "", "okay": "", "show me": "", "list": "", "no": "", "later": "",
		"Show me the list": "Show me the list", "not now": "Not now", "Keep them.": "Keep them",
	} {
		if got := choosePlain(words, q); got != want {
			t.Errorf("choosePlain(%q) = %q, want %q", words, got, want)
		}
	}
}
