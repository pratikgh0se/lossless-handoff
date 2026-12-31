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

// seamWorld is noteFixture with a transcript and two entries of the common
// file: ALL-D3 waits for a "flag" answer, ALL-D4 for an "all" answer.
type seamWorld struct {
	t                *testing.T
	common, ab, path string
}

const (
	seamFlag = "Save ALL-D3? \"use tabs\" [q:aaaaaaaa]"
	seamAll  = "Save ALL-D4 for all your projects? \"use spaces\" [q:bbbbbbbb]"
)

func newSeamWorld(t *testing.T) *seamWorld {
	home := noteFixture(t)
	w := &seamWorld{t: t, common: store.Path(home, "common"), ab: store.Path(home, "ab"),
		path: filepath.Join(os.Getenv("PA_CLAUDE_HOME"), "projects", "p", "s1.jsonl")}
	if err := os.MkdirAll(filepath.Dir(w.path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.exec(w.common, "UPDATE sessions SET transcript = ? WHERE sid = 's1'", w.path)
	for num, text := range map[int]string{3: "use tabs", 4: "use spaces"} {
		w.exec(w.common, `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, trust,
			origin, created_at, changed_at, changed_chain, content_hash) VALUES (?, 1, ?, 'rule', ?, 'x', 0, 'important',
			'proposed', 'owner', 'pa_save', 'then', 'then', 'c', 'h')`, fmt.Sprint("ALL-D", num), num, text)
	}
	w.exec(w.common, `INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at)
		VALUES ('Q1', 'aaaaaaaa', 'ALL-D3', '["flag"]', 0, ?, '["Save","Do not save"]', 'pending', 'then'),
		('Q2', 'bbbbbbbb', 'ALL-D4', '["all"]', 1, ?, '["Save for all projects","Only this project","Do not save"]',
		'pending', 'then')`, seamFlag, seamAll)
	// "then" is after each real time, so md sync would take the entries as new.
	for _, path := range []string{w.common, w.ab} {
		w.exec(path, "UPDATE entries SET changed_at = '2026-12-01T10:00:00.000Z' WHERE changed_at = 'then'")
	}
	return w
}

func (w *seamWorld) exec(path, q string, args ...any) {
	w.t.Helper()
	db, err := store.OpenWrite(path)
	if err != nil {
		w.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		w.t.Fatal(err)
	}
}

// assistant appends one assistant record to the transcript.
func (w *seamWorld) assistant(content map[string]any) {
	w.record(map[string]any{"type": "assistant", "uuid": "u1", "sessionId": "s1",
		"timestamp": "2026-12-02T09:59:00.000Z", "message": map[string]any{"role": "assistant", "content": []any{content}}})
}

// record appends one record to the transcript.
func (w *seamWorld) record(rec map[string]any) {
	line, err := json.Marshal(rec)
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
func (w *seamWorld) input(source, kind, words, labels string, paste int) {
	w.exec(w.common, `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, question, labels, paste_suspect,
		text_sha, ts, confirmed) VALUES (?, 's1', 'c1', ?, ?, '', ?, ?, ?, '2026-12-02T10:00:00.000Z', 1)`,
		source, kind, words, labels, paste, source)
}

func (w *seamWorld) answer(target, choice, quote string) map[string]any {
	w.t.Helper()
	var out, errs strings.Builder
	code := Run([]string{"answer", target, "--choice", choice, "--quote", quote}, &out, &errs)
	got := map[string]any{}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		w.t.Fatalf("exit %d %s %s", code, out.String(), errs.String())
	}
	return got
}

// rows is every row of every table of both store files.
func (w *seamWorld) rows() string {
	w.t.Helper()
	var out strings.Builder
	for _, path := range []string{w.common, w.ab} {
		tables, err := query(path, "SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name")
		if err != nil {
			w.t.Fatal(err)
		}
		for _, table := range tables {
			rows, err := query(path, fmt.Sprintf(`SELECT * FROM "%s"`, table["name"]))
			if err != nil {
				w.t.Fatal(err)
			}
			fmt.Fprintln(&out, table["name"], rows)
		}
	}
	return out.String()
}

// only shows Q2 as a pop-up whose pick is "Only this project". builtEffect does
// not do that for a common entry, so h is the handler that answers it.
func (w *seamWorld) only(h levelHandler) {
	was := levelEffects["Only this project"]
	w.t.Cleanup(func() { levelEffects["Only this project"] = was })
	levelEffects["Only this project"] = h
	var options []any
	for _, o := range []string{"Save for all projects", "Only this project", "Do not save"} {
		options = append(options, map[string]any{"label": o})
	}
	w.assistant(map[string]any{"type": "tool_use", "id": "toolu_1", "name": "AskUserQuestion", "input": map[string]any{
		"questions": []any{map[string]any{"question": seamAll, "header": "Plot Armor", "options": options}}}})
	w.input("popup:toolu_1:0", "popup", "Only this project", `["Only this project"]`, 0)
}

// moveEdit is a handler with one edit of the project file before the file of
// the question and one write in that file.
func (w *seamWorld) moveEdit(ran *int, first func(), edit error) levelHandler {
	return func(_ *app, q *asked, _ string) (effect, bool, error) {
		first()
		return effect{status: "archived", priority: q.priority, out: map[string]any{"new_id": "AB-D9"},
			before: []target{{w.ab, func(tx *sql.Tx, wr write) error {
				*ran++
				if _, err := tx.Exec("UPDATE entries SET why = 'moved'"); err != nil {
					return err
				}
				return edit
			}}},
			write: func(tx *sql.Tx, wr write) error {
				*ran++
				_, err := tx.Exec("UPDATE entries SET status = 'archived' WHERE id = ?", q.entryID)
				return err
			}}, true, nil
	}
}

func (w *seamWorld) count(path, q string) string {
	w.t.Helper()
	rows, err := query(path, q)
	if err != nil {
		w.t.Fatal(err)
	}
	return fmt.Sprint(rows[0]["v"])
}

func TestR_pa_50_LostRaceRunsNoEdit(t *testing.T) {
	w := newSeamWorld(t)
	ran, before := 0, ""
	w.only(w.moveEdit(&ran, func() { // another process closes the question
		w.exec(w.common, "UPDATE questions SET status = 'answered' WHERE id = 'Q2'")
		before = w.rows()
	}, nil))
	if got := w.answer("Q2", "Only this project", "Only this project"); got["reason"] != "question_closed" {
		t.Fatal(got)
	}
	if after := w.rows(); ran != 0 || after != before {
		t.Fatalf("ran %d\n%s\n%s", ran, before, after)
	}
}

func TestR_pa_50_EditBeforeTheQuestionFile(t *testing.T) {
	w := newSeamWorld(t)
	ran := 0
	w.only(w.moveEdit(&ran, func() {}, nil))
	got := w.answer("Q2", "Only this project", "Only this project")
	if got["status"] != "applied" || got["new_id"] != "AB-D9" || ran != 2 {
		t.Fatal(got, ran)
	}
	const rows = "SELECT count(*) AS v FROM applied"
	state := w.count(w.common, "SELECT state AS v FROM consumed")
	if w.count(w.common, rows) != "1" || w.count(w.ab, rows) != "1" || state != "done" {
		t.Fatal(state, w.rows())
	}
}

func TestR_pa_50_RefusalOfAHandlerChangesNothing(t *testing.T) {
	refused := func(w *seamWorld, ran *int) levelHandler {
		return func(*app, *asked, string) (effect, bool, error) { return effect{}, false, refusal("no_project") }
	}
	edit := func(w *seamWorld, ran *int) levelHandler {
		return w.moveEdit(ran, func() {}, refusal("no_project"))
	}
	for name, h := range map[string]func(*seamWorld, *int) levelHandler{"effect": refused, "edit": edit} {
		t.Run(name, func(t *testing.T) {
			w := newSeamWorld(t)
			ran := 0
			w.only(h(w, &ran))
			before := w.rows()
			if got := w.answer("Q2", "Only this project", "Only this project"); got["reason"] != "no_project" {
				t.Fatal(got)
			}
			if after := w.rows(); after != before {
				t.Fatalf("changed:\n%s\n%s", before, after)
			}
		})
	}
}

func TestR_pa_49_PastedQuoteAnswersNoQuestion(t *testing.T) {
	w := newSeamWorld(t)
	w.assistant(map[string]any{"type": "text", "text": seamFlag})
	w.input("prompt:pasted", "typed", "yes save it", "", 1)
	before := w.rows()
	if got := w.answer("Q1", "Save", "yes save it"); got["reason"] != "quote_in_paste" {
		t.Fatal(got)
	}
	if after := w.rows(); after != before {
		t.Fatalf("changed:\n%s\n%s", before, after)
	}
	w.input("prompt:typed", "typed", "yes save it", "", 0)
	if got := w.answer("Q1", "Save", "yes save it"); got["status"] != "applied" {
		t.Fatal(got)
	}
}
