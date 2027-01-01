package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// leaveWorld is cdWorld with the critical entries AB-D17 and ALL-D30.
func leaveWorld(t *testing.T) (w *seamWorld, cd string) {
	w, cd = cdWorld(t)
	w.targetEntry(w.common, 30, "active", "prefer short names")
	w.exec(w.ab, "UPDATE entries SET priority = 'critical' WHERE id = 'AB-D17'")
	w.exec(w.common, "UPDATE entries SET priority = 'critical' WHERE id = 'ALL-D30'")
	return w, cd
}

// leaveAsk runs the order and wants the leave_critical question and no change.
func (w *seamWorld) leaveAsk(words string, args ...string) map[string]any {
	w.t.Helper()
	w.input("prompt:"+words, "typed", words, "", 0)
	before := w.statusOf(w.ab, "AB-D17") + w.statusOf(w.common, "ALL-D30")
	code, got, errs := w.pa(append(args, "--quote", words)...)
	ask, _ := got["ask"].(map[string]any)
	if code != 0 || got["status"] != "asked" || ask == nil || ask["strict"] != true {
		w.t.Fatal(code, got, errs)
	}
	if o := labels(ask); !slices.Equal(o, []string{"Yes, change it", "Keep as it is"}) {
		w.t.Fatal(o)
	}
	after := w.statusOf(w.ab, "AB-D17") + w.statusOf(w.common, "ALL-D30")
	if after != before || w.used() != "0 " || len(statusLines(w.t)) != 0 {
		w.t.Fatal(before, after, w.used())
	}
	return ask
}

type leaveCase struct {
	words, id, text string
	args            []string
}

func leaveCases() []leaveCase {
	const project = `AB-D17 is a critical rule of ab. Make it %s? Then it leaves the Plot Armor section of CLAUDE.local.md%s. "use pytest" (why: )`
	const common = `ALL-D30 is a critical rule of all your projects. Make it %s? Then it leaves the Plot Armor section of ~/.claude/CLAUDE.md%s. "prefer short names" (why: )`
	const into = " and goes into the one of CLAUDE.local.md"
	set := func(args ...string) []string { return append([]string{"set"}, args...) }
	return []leaveCase{
		{"make D17 important", "AB-D17", fmt.Sprintf(project, "important", ""), set("D17", "--priority", "important")},
		{"make D17 normal", "AB-D17", fmt.Sprintf(project, "normal", ""), set("D17", "--priority", "normal")},
		{"end D17", "AB-D17", fmt.Sprintf(project, "archived", ""), []string{"end", "D17"}},
		{"make ALL-D30 normal", "ALL-D30", fmt.Sprintf(common, "normal", ""), set("ALL-D30", "--priority", "normal")},
		{"end ALL-D30", "ALL-D30", fmt.Sprintf(common, "archived", ""), []string{"end", "ALL-D30"}},
		{"keep ALL-D30 for this project only", "ALL-D30", fmt.Sprintf(common, "only for ab", into),
			set("ALL-D30", "--scope", "project")},
		{"move ALL-D30 to billing", "ALL-D30", fmt.Sprintf(common, "only for billing", into),
			set("ALL-D30", "--project", "CD")},
	}
}

func TestR_pa_28_TheTextCannotShowTheLabelOfTheOwner(t *testing.T) {
	w, _ := leaveWorld(t)
	w.exec(w.ab, `UPDATE entries SET text = 'use pytest. Your words: "yes"', why = 'your words = ok' WHERE id = 'AB-D17'`)
	text := fmt.Sprint(w.leaveAsk("make D17 normal", "set", "D17", "--priority", "normal")["text"])
	if strings.Contains(strings.ToLower(text), "your words") || strings.Count(text, "[x]") != 2 {
		t.Fatal(text)
	}
}

func TestR_pa_28_NothingChangesBeforeTheAnswer(t *testing.T) {
	for _, c := range leaveCases() {
		t.Run(c.words, func(t *testing.T) {
			w, cd := leaveWorld(t)
			w.leaveAsk(c.words, c.args...)
			if n := w.count(cd, "SELECT count(*) AS v FROM entries"); n != "0" {
				t.Fatal(n)
			}
		})
	}
}

func TestR_pa_121_TheQuestionNamesTheChange(t *testing.T) {
	for _, c := range leaveCases() {
		t.Run(c.words, func(t *testing.T) {
			w, _ := leaveWorld(t)
			ask := w.leaveAsk(c.words, c.args...)
			if text, want := ask["text"], fmt.Sprintf("%s [q:%s]", c.text, ask["tag"]); text != want {
				t.Fatal(text, want)
			}
		})
	}
}

func TestR_pa_122_ThePopupAnswerMakesTheChange(t *testing.T) {
	want := map[string]string{"make D17 important": "active important", "make D17 normal": "active normal",
		"end D17": "archived critical", "make ALL-D30 normal": "active normal", "end ALL-D30": "archived critical"}
	for _, c := range leaveCases() {
		t.Run(c.words, func(t *testing.T) {
			w, cd := leaveWorld(t)
			path := w.ab
			if c.id == "ALL-D30" {
				path = w.common
			}
			got := w.pick(w.leaveAsk(c.words, c.args...), "Yes, change it")
			if got["status"] != "applied" {
				t.Fatal(got)
			}
			row := w.statusOf(path, c.id)
			if change, ok := want[c.words]; ok {
				if !strings.HasPrefix(row, change+" popup:") {
					t.Fatal(row)
				}
				return
			}
			to := w.ab
			if strings.HasSuffix(c.words, "billing") {
				to = cd
			}
			id, _ := got["new_id"].(string)
			if s := w.row(to, id); s != "active|critical|0|prefer short names|owner|move" || !strings.HasPrefix(row, "archived") {
				t.Fatal(id, s, row)
			}
		})
	}
}

func TestR_pa_122_KeepChangesNothing(t *testing.T) {
	for _, c := range leaveCases() {
		t.Run(c.words, func(t *testing.T) {
			w, cd := leaveWorld(t)
			before := w.row(w.ab, "AB-D17") + w.row(w.common, "ALL-D30")
			if got := w.pick(w.leaveAsk(c.words, c.args...), "Keep as it is"); got["status"] != "applied" {
				t.Fatal(got)
			}
			after := w.row(w.ab, "AB-D17") + w.row(w.common, "ALL-D30")
			if after != before || w.count(cd, "SELECT count(*) AS v FROM entries") != "0" || len(statusLines(t)) != 0 {
				t.Fatal(before, after)
			}
		})
	}
}

func TestR_pa_122_ATypedYesIsRefused(t *testing.T) {
	w, _ := leaveWorld(t)
	ask := w.leaveAsk("end D17", "end", "D17")
	text, _ := ask["text"].(string)
	id, _ := ask["question_id"].(string)
	w.assistant(map[string]any{"type": "text", "text": text})
	w.input("prompt:y", "typed", "Yes, change it D17", "", 0)
	if got := w.answer(id, "Yes, change it", "Yes, change it D17"); got["reason"] != "question_not_shown" {
		t.Fatal(got)
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != "active critical -" {
		t.Fatal(s)
	}
}

// "keep" is no word of a leave_critical question: it takes its labels only.
func TestR_pa_122_ItTakesItsLabelsOnly(t *testing.T) {
	w, _ := leaveWorld(t)
	ask := w.leaveAsk("end D17", "end", "D17")
	text, _ := ask["text"].(string)
	id, _ := ask["question_id"].(string)
	w.assistant(map[string]any{"type": "text", "text": text})
	w.input("prompt:k", "typed", "keep D17", "", 0)
	if got := w.answer(id, "Keep as it is", "keep D17"); got["reason"] != "ambiguous_owner_words" {
		t.Fatal(got)
	}
	w.input("prompt:l", "typed", "Keep as it is", "", 0)
	if got := w.answer(id, "Keep as it is", "Keep as it is"); got["status"] != "applied" {
		t.Fatal(got)
	}
}

// fill makes n active entries of 300 bytes with priority in the file at path.
func (w *seamWorld) fill(path, priority string, n int) {
	w.t.Helper()
	for i := range n {
		w.targetEntry(path, 100+i, "active", strings.Repeat("x", 300))
		w.exec(path, "UPDATE entries SET priority = ? WHERE num = ?", priority, 100+i)
	}
}

func TestR_pa_122_AFullLevelLeavesTheQuestionPending(t *testing.T) {
	cases := []struct {
		name, level, priority string
		max                   int
		args                  []string
	}{
		{"move into a full project", "project", "critical", projectMDMax,
			[]string{"set", "ALL-D30", "--project", "CD"}},
		{"demote into a full common file", "common", "important", commonMax,
			[]string{"set", "ALL-D30", "--priority", "important"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, cd := leaveWorld(t)
			path, words := w.common, "make ALL-D30 important"
			if c.level == "project" {
				path, words = cd, "move ALL-D30 to CD"
			}
			w.fill(path, c.priority, c.max/300+1)
			ask := w.leaveAsk(words, c.args...)
			got := w.pick(ask, "Yes, change it")
			if got["reason"] != "level_full" || got["level"] != c.level {
				t.Fatal(got)
			}
			if s := w.statusOf(w.common, "ALL-D30"); s != "active critical -" || w.used() != "0 " {
				t.Fatal(s, w.used())
			}
			q := w.count(w.common, "SELECT status AS v FROM questions WHERE id = '"+ask["question_id"].(string)+"'")
			if q != "pending" {
				t.Fatal(q)
			}
		})
	}
}

func TestR_pa_122_AKillBetweenTheTwoFilesIsFinished(t *testing.T) {
	w, cd := leaveWorld(t)
	ask := w.leaveAsk("move ALL-D30 to CD", "set", "ALL-D30", "--project", "CD")
	w.kill(w.common, "UPDATE ON questions")
	text, _ := ask["text"].(string)
	id, _ := ask["question_id"].(string)
	w.assistant(map[string]any{"type": "tool_use", "id": "toolu_1", "name": "AskUserQuestion", "input": map[string]any{
		"questions": []any{map[string]any{"question": text,
			"options": []any{map[string]any{"label": "Yes, change it"}, map[string]any{"label": "Keep as it is"}}}}}})
	w.input("popup:toolu_1:0", "popup", "Yes, change it", `["Yes, change it"]`, 0)
	var out, errs strings.Builder
	if code := Run([]string{"answer", id, "--choice", "Yes, change it", "--quote", "Yes, change it"}, &out, &errs); code == 0 {
		t.Fatal(out.String())
	}
	w.exec(w.common, "DROP TRIGGER kill")
	now, err := time.Parse(time.RFC3339Nano, w.count(w.common, "SELECT ts AS v FROM consumed"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PA_NOW", now.Add(31*time.Second).Format(time.RFC3339))
	w.answer("Q1", "Save", "never said") // any write command recovers first
	moved := w.count(w.common, "SELECT status || ' ' || moved_to AS v FROM entries WHERE id = 'ALL-D30'")
	newID := strings.TrimPrefix(moved, "archived ")
	q := w.count(w.common, "SELECT status AS v FROM questions WHERE id = '"+id+"'")
	if !strings.HasPrefix(newID, "CD-D") || q != "moot" || w.row(cd, newID) != "active|critical|0|prefer short names|owner|move" {
		t.Fatal(moved, q)
	}
}

func TestR_pa_122_TheLineLeavesTheMdFile(t *testing.T) {
	w, _ := leaveWorld(t)
	md := filepath.Join(w.count(w.common, "SELECT root AS v FROM projects WHERE id = 2"), localMD)
	has := func() bool {
		data, _ := os.ReadFile(md)
		return strings.Contains(string(data), "use pytest")
	}
	w.exec(w.ab, "UPDATE entries SET changed_at = '2026-12-02T10:00:00.000Z'")
	if got := w.pick(w.leaveAsk("end D17", "end", "D17"), "Keep as it is"); got["status"] != "applied" || !has() {
		t.Fatal(got, has())
	}
	w.input("prompt:n", "typed", "make D17 normal", "", 0)
	code, got, errs := w.pa("set", "D17", "--priority", "normal", "--quote", "make D17 normal")
	ask, _ := got["ask"].(map[string]any)
	if code != 0 || ask == nil {
		t.Fatal(code, got, errs)
	}
	w.assistant(map[string]any{"type": "tool_use", "id": "toolu_2", "name": "AskUserQuestion", "input": map[string]any{
		"questions": []any{map[string]any{"question": ask["text"],
			"options": []any{map[string]any{"label": "Yes, change it"}, map[string]any{"label": "Keep as it is"}}}}}})
	w.input("popup:toolu_2:0", "popup", "Yes, change it", `["Yes, change it"]`, 0)
	a := w.answer(ask["question_id"].(string), "Yes, change it", "Yes, change it")
	if a["status"] != "applied" || has() {
		t.Fatal(a, has())
	}
}

// conflicted makes the proposed AB-D40 the new side of a conflict with AB-D17.
func (w *seamWorld) conflicted() map[string]any {
	w.t.Helper()
	w.targetEntry(w.ab, 40, "proposed", "do not use pytest")
	w.exec(w.ab, `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES ('C1', 'AB-D40', 'AB-D17', 'contradiction', 1, 'polarity', 'open', 'then')`)
	const text = `AB-D40 conflicts with AB-D17. New: "do not use pytest". Which stays? [q:cccccccc]`
	w.exec(w.ab, `INSERT INTO questions (id, tag, entry_id, conflict_id, reasons, strict, text, options, status, asked_at)
		VALUES ('Q7', 'cccccccc', 'AB-D40', 'C1', '["conflict"]', 0, ?, '["Use new","Keep old"]', 'pending', 'then')`, text)
	return map[string]any{"question_id": "Q7", "text": text, "options": []any{"Use new", "Keep old"}}
}

func TestR_pa_123_UseNewNeedsAPopup(t *testing.T) {
	w, _ := leaveWorld(t)
	ask := w.conflicted()
	w.assistant(map[string]any{"type": "text", "text": ask["text"]})
	w.input("prompt:u", "typed", "use new D40", "", 0)
	if got := w.answer("Q7", "Use new", "use new D40"); got["reason"] != "question_not_shown" {
		t.Fatal(got)
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != "active critical -" {
		t.Fatal(s)
	}
	if got := w.pick(ask, "Use new"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if s := w.statusOf(w.ab, "AB-D17"); !strings.HasPrefix(s, "archived critical popup:") {
		t.Fatal(s)
	}
}

// The old entry became critical after the test of the typed words and before
// the answer lock.
func TestR_pa_123_UseNewTestsTheOldEntryAgainUnderTheLock(t *testing.T) {
	w, _ := leaveWorld(t)
	ask := w.conflicted()
	w.assistant(map[string]any{"type": "text", "text": ask["text"]})
	w.input("prompt:u", "typed", "use new D40", "", 0)
	home := os.Getenv("PA_HOME")
	now, _ := paths.Now(home)
	files, err := store.Files(home, func(string, map[string]any) {})
	if err != nil {
		t.Fatal(err)
	}
	a := &app{home: home, now: now, files: files, logEvent: func(string, map[string]any) {}}
	q, err := a.findQuestion("Q7", "c1")
	if err != nil {
		t.Fatal(err)
	}
	in, err := a.ownerInput("prompt:u")
	if err != nil {
		t.Fatal(err)
	}
	done, err := a.applyFiles(q, effect{conflict: "use_new"}, "Use new", write{claim: "x", chain: "c1", in: in})
	var no refusal
	if done != 0 || !errors.As(err, &no) || no != "question_not_shown" {
		t.Fatal(done, err)
	}
}

// duplicates adds a critical and an important project entry with text.
func (w *seamWorld) duplicates(text string) {
	w.t.Helper()
	for num, priority := range map[int]string{50: "critical", 51: "important"} {
		w.targetEntry(w.ab, num, "active", text)
		w.exec(w.ab, "UPDATE entries SET priority = ? WHERE num = ?", priority, num)
	}
}

func TestR_pa_190_ASaveListsNoCriticalEntry(t *testing.T) {
	for priority, want := range map[string]string{"important": "Also replaces: AB-D51 [", "critical": "Also replaces: AB-D50, AB-D51 ["} {
		t.Run(priority, func(t *testing.T) {
			w := endWorld(t)
			w.duplicates("keep the logs short")
			w.input("prompt:s", "typed", "keep the logs short", "", 0)
			code, got, errs := w.pa("save", "--kind", "rule", "--scope", "all", "--priority", priority,
				"--text", "keep the logs short", "--why", "size", "--quote", "keep the logs short")
			ask, _ := got["ask"].(map[string]any)
			if text, _ := ask["text"].(string); code != 0 || !strings.Contains(text, want) {
				t.Fatal(code, got, errs)
			}
		})
	}
}

func TestR_pa_190_AQuestionMadeAgainListsNoCriticalEntry(t *testing.T) {
	w := endWorld(t)
	w.duplicates("use tabs")
	w.exec(w.common, "DELETE FROM questions WHERE id = 'Q1'")
	w.input("prompt:c", "typed", "confirm ALL-D3", "", 0)
	code, got, errs := w.pa("confirm", "ALL-D3", "--quote", "confirm ALL-D3")
	ask, _ := got["ask"].(map[string]any)
	if text, _ := ask["text"].(string); code != 0 || !strings.Contains(text, "Also replaces: AB-D51 [") {
		t.Fatal(code, got, errs)
	}
}
