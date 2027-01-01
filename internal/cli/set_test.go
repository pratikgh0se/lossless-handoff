package cli

import (
	"slices"
	"strings"
	"testing"
)

// setWorld is endWorld with a typed order to give D17 the priority to.
func setWorld(t *testing.T, to string) *seamWorld {
	w := endWorld(t)
	w.input("prompt:p", "typed", "make D17 "+to, "", 0)
	return w
}

func setD17(to string) []string {
	return []string{"set", "D17", "--priority", to, "--quote", "make D17 " + to}
}

// applies runs args and wants the applied result old → new.
func (w *seamWorld) applies(old, new string, args ...string) {
	w.t.Helper()
	code, got, errs := w.pa(args...)
	if code != 0 || len(got) != 5 || got["status"] != "applied" || got["id"] != "AB-D17" ||
		got["field"] != "priority" || got["old"] != old || got["new"] != new {
		w.t.Fatal(code, got, errs)
	}
}

// noConsumed is every row of both files but the used inputs.
func (w *seamWorld) noConsumed() string {
	return strings.Join(slices.DeleteFunc(strings.Split(w.rows(), "\n"),
		func(s string) bool { return strings.HasPrefix(s, "consumed ") }), "\n")
}

// fillCritical fills the critical level of the primary project.
func (w *seamWorld) fillCritical() {
	for num := 18; num < 48; num++ {
		w.targetEntry(w.ab, num, "active", strings.Repeat("x", 200))
	}
	w.exec(w.ab, "UPDATE entries SET priority = 'critical' WHERE num > 17")
}

func TestR_pa_26_ThePriorityChangesWithOneLine(t *testing.T) {
	w := setWorld(t, "normal")
	w.applies("important", "normal", setD17("normal")...)
	if s := w.statusOf(w.ab, "AB-D17"); s != "active normal prompt:p" {
		t.Fatal(s)
	}
	if s := statusLines(t); !slices.Equal(s, []string{"AB-D17 priority important normal owner prompt:p"}) {
		t.Fatal(s)
	}
	if s := w.used(); s != "1 prompt:p set AB-D17 done" {
		t.Fatal(s)
	}
	w.refused("quote_used", setD17("normal")...)
}

func TestR_pa_26_AFullLevelAsksNoCriticalQuestion(t *testing.T) {
	w := setWorld(t, "critical")
	w.fillCritical()
	code, got, errs := w.pa(setD17("critical")...)
	ask, _ := got["ask"].(map[string]any)
	if code != 1 || got["reason"] != "level_full" || got["level"] != "project" || ask == nil {
		t.Fatal(code, got, errs)
	}
	if s := w.count(w.ab, "SELECT count(*) AS v FROM questions WHERE entry_id = 'AB-D17'"); s != "0" {
		t.Fatal(s)
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != "active important -" || w.used() != "0 " {
		t.Fatal(s, w.used())
	}
}

func TestR_pa_115_NormalBecomesImportant(t *testing.T) {
	w := setWorld(t, "important")
	w.exec(w.ab, "UPDATE entries SET priority = 'normal' WHERE id = 'AB-D17'")
	w.applies("normal", "important", setD17("important")...)
	if s := w.statusOf(w.ab, "AB-D17"); s != "active important prompt:p" {
		t.Fatal(s)
	}
}

func TestR_pa_115_AProposedEntryChangesAndStaysHeld(t *testing.T) {
	w := setWorld(t, "normal")
	w.exec(w.ab, "UPDATE entries SET status = 'proposed', hold = 1 WHERE id = 'AB-D17'")
	w.applies("important", "normal", setD17("normal")...)
	if s := w.count(w.ab, "SELECT status || ' ' || priority || ' ' || hold AS v FROM entries WHERE id = 'AB-D17'"); s != "proposed normal 1" {
		t.Fatal(s)
	}
}

func TestR_pa_115_ThePresentValueUsesTheInputOnly(t *testing.T) {
	for _, priority := range []string{"important", "critical"} {
		t.Run(priority, func(t *testing.T) {
			w := setWorld(t, priority)
			w.exec(w.ab, "UPDATE entries SET priority = ? WHERE id = 'AB-D17'", priority)
			before := w.noConsumed()
			w.applies(priority, priority, setD17(priority)...)
			if after := w.noConsumed(); after != before || len(statusLines(t)) != 0 {
				t.Fatal(before, after)
			}
			if s := w.used(); s != "1 prompt:p set AB-D17 done" {
				t.Fatal(s)
			}
			w.refused("quote_used", setD17(priority)...)
		})
	}
}

func TestR_pa_115_Refusals(t *testing.T) {
	cases := []struct{ name, change, to, reason string }{
		{"proposed, present value", "status = 'proposed'", "important", "no_change"},
		{"critical to important", "priority = 'critical'", "important", "level_move_not_built"},
		{"critical to normal", "priority = 'critical'", "normal", "level_move_not_built"},
		{"archived", "status = 'archived'", "normal", "not_active"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := setWorld(t, c.to)
			w.exec(w.ab, "UPDATE entries SET "+c.change+" WHERE id = 'AB-D17'")
			w.refused(c.reason, setD17(c.to)...)
			if s := w.used(); s != "0 " {
				t.Fatal(s)
			}
		})
	}
}

func TestR_pa_116_AnImportedEntryGetsItsReviewQuestion(t *testing.T) {
	for _, status := range []string{"active", "proposed"} {
		t.Run(status, func(t *testing.T) {
			w := setWorld(t, "normal")
			w.exec(w.ab, "DELETE FROM entries WHERE id = 'AB-D17'")
			w.imported(w.ab, 17, status, reviewText)
			before := w.statusOf(w.ab, "AB-D17")
			code, got, errs := w.pa(setD17("normal")...)
			ask, _ := got["ask"].(map[string]any)
			if code != 0 || got["status"] != "asked" || ask == nil || got["old"] != got["new"] {
				t.Fatal(code, got, errs)
			}
			if r, _ := ask["reasons"].([]any); len(r) != 1 || r[0] != "review" {
				t.Fatal(ask)
			}
			if s := w.statusOf(w.ab, "AB-D17"); s != before || w.used() != "0 " || len(statusLines(t)) != 0 {
				t.Fatal(s, w.used())
			}
		})
	}
}

func TestR_pa_116_OneOfTheThreeFlags(t *testing.T) {
	cases := map[string][]string{
		"none":     {},
		"two":      {"--priority", "normal", "--scope", "all"},
		"other":    {"--scope", "all", "--project", "AB"},
		"value":    {"--priority", "high"},
		"empty":    {"--priority", ""},
		"notBuilt": {"--scope", "all"},
		"move":     {"--project", "AB"},
	}
	for name, flags := range cases {
		t.Run(name, func(t *testing.T) {
			w := setWorld(t, "normal")
			before := w.rows()
			code, got, errs := w.pa(append([]string{"set", "D17"}, flags...)...)
			if code != 2 || len(got) != 0 || w.rows() != before {
				t.Fatal(code, got, errs)
			}
		})
	}
}

// criticalAsk orders D17 critical and gives the question; no entry changes.
func (w *seamWorld) criticalAsk(path, id string) map[string]any {
	w.t.Helper()
	before := w.statusOf(path, id)
	w.input("prompt:c", "typed", "make "+id+" critical", "", 0)
	code, got, errs := w.pa("set", id, "--priority", "critical", "--quote", "make "+id+" critical")
	ask, _ := got["ask"].(map[string]any)
	if code != 0 || got["status"] != "asked" || got["field"] != "priority" || got["new"] != got["old"] || ask == nil {
		w.t.Fatal(code, got, errs)
	}
	if s := w.statusOf(path, id); s != before || w.used() != "0 " || len(statusLines(w.t)) != 0 {
		w.t.Fatal(s, w.used())
	}
	return ask
}

func labels(ask map[string]any) (out []string) {
	for _, o := range ask["options"].([]any) {
		out = append(out, o.(string))
	}
	return out
}

func TestR_pa_117_ThePopupAnswerMakesTheEntryCritical(t *testing.T) {
	cases := []struct{ id, option string }{
		{"AB-D17", "Save as critical"},
		{"ALL-D17", "All projects, critical"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			w := endWorld(t)
			path := w.ab
			if c.id == "ALL-D17" {
				path = w.common
				w.targetEntry(w.common, 17, "active", "use pytest")
			}
			ask := w.criticalAsk(path, c.id)
			if got := labels(ask); !slices.Equal(got, []string{c.option, "Keep as it is"}) {
				t.Fatal(got)
			}
			if text, _ := ask["text"].(string); strings.Contains(text, "Also replaces") {
				t.Fatal(text)
			}
			if got := w.pick(ask, c.option); got["status"] != "applied" {
				t.Fatal(got)
			}
			if s := w.statusOf(path, c.id); s != "active critical popup:toolu_1:0" {
				t.Fatal(s)
			}
			want := []string{c.id + " priority important critical owner popup:toolu_1:0"}
			if s := statusLines(t); !slices.Equal(s, want) {
				t.Fatal(s)
			}
		})
	}
}

func TestR_pa_117_KeepAsItIsAndTypedTextChangeNothing(t *testing.T) {
	w := endWorld(t)
	ask := w.criticalAsk(w.ab, "AB-D17")
	before := w.statusOf(w.ab, "AB-D17")
	id, _ := ask["question_id"].(string)
	w.input("prompt:t", "typed", "Save as critical D17", "", 0)
	got := w.answer(id, "Save as critical", "Save as critical D17")
	if got["reason"] != "question_not_shown" || w.statusOf(w.ab, "AB-D17") != before {
		t.Fatal(got)
	}
	if got := w.pick(ask, "Keep as it is"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != before || len(statusLines(t)) != 0 {
		t.Fatal(s, statusLines(t))
	}
}

func TestR_pa_117_TheAnswerRunsTheCapCheck(t *testing.T) {
	w := endWorld(t)
	ask := w.criticalAsk(w.ab, "AB-D17")
	w.fillCritical()
	if got := w.pick(ask, "Save as critical"); got["reason"] != "level_full" {
		t.Fatal(got)
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != "active important -" {
		t.Fatal(s)
	}
}

func TestR_pa_117_Refusals(t *testing.T) {
	cases := []struct{ name, change, reason string }{
		{"handoff", "kind = 'handoff'", "not_allowed"},
		{"guard line", "trust = 'code'", "not_allowed"},
		{"md-unsafe", "text = 'read @secrets'", "md_unsafe_text"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := setWorld(t, "critical")
			w.exec(w.ab, "UPDATE entries SET "+c.change+" WHERE id = 'AB-D17'")
			w.refused(c.reason, setD17("critical")...)
			if s := w.used(); s != "0 " {
				t.Fatal(s)
			}
		})
	}
}

func TestR_pa_117_AProposedEntryGetsItsCriticalQuestion(t *testing.T) {
	w := endWorld(t)
	w.exec(w.ab, "UPDATE entries SET status = 'proposed' WHERE id = 'AB-D17'")
	ask := w.criticalAsk(w.ab, "AB-D17")
	if got := labels(ask); !slices.Equal(got, []string{"Save as critical", "Save as important", "Do not save"}) {
		t.Fatal(got)
	}
}

const setQuestions = `SELECT group_concat(v, ', ') AS v FROM (SELECT status || ' ' || reasons || ' ' || ifnull(answer_source, '-') ||
	' ' || ifnull(conflict_id, '-') AS v FROM questions WHERE entry_id LIKE '%-D17' ORDER BY id)`

// A priority change makes the pending question of its entry moot (4.10 Moot).
func TestR_pa_26_ThePendingQuestionOfAProposedEntryEnds(t *testing.T) {
	const moot = `moot ["critical"] prompt:p -`
	conflicted := `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES ('C5', 'AB-D17', 'AB-D5', 'contradiction', 1, 'polarity', 'open', 'then')`
	for _, c := range []struct{ name, setup, questions, entry, option string }{
		{"no reason stays", "", moot, "proposed normal 0", ""},
		{"flag", `UPDATE questions SET reasons = '["critical","flag"]'`,
			`moot ["critical","flag"] prompt:p -, pending ["flag"] - -`, "proposed normal 1", "Save"},
		{"conflict", conflicted, moot + `, pending ["conflict"] - C5`, "proposed normal 1", "Use new"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := endWorld(t)
			w.targetEntry(w.ab, 5, "active", "use unittest")
			w.exec(w.ab, "UPDATE entries SET status = 'proposed', hold = 1 WHERE id = 'AB-D17'")
			old := w.criticalAsk(w.ab, "AB-D17")
			w.exec(w.ab, "UPDATE entries SET priority = 'critical' WHERE id = 'AB-D17'")
			if c.setup != "" {
				w.exec(w.ab, c.setup)
			}
			w.input("prompt:p", "typed", "make D17 normal", "", 0)
			code, got, errs := w.pa(setD17("normal")...)
			if code != 0 || got["status"] != "applied" {
				t.Fatal(code, got, errs)
			}
			ask, _ := got["ask"].(map[string]any)
			if (ask == nil) != (c.option == "") || ask != nil && labels(ask)[0] != c.option {
				t.Fatal(got)
			}
			if s := w.count(w.ab, setQuestions); s != c.questions {
				t.Fatal(s)
			}
			const entry = "SELECT status || ' ' || priority || ' ' || hold AS v FROM entries WHERE id = 'AB-D17'"
			if s := w.count(w.ab, entry); s != c.entry {
				t.Fatal(s)
			}
			if got := w.pick(old, "Save as important"); got["status"] == "applied" || w.count(w.ab, entry) != c.entry {
				t.Fatal(got)
			}
		})
	}
}

func TestR_pa_26_ThePendingQuestionOfAnActiveEntryEnds(t *testing.T) {
	w := endWorld(t)
	old := w.criticalAsk(w.ab, "AB-D17")
	w.input("prompt:p", "typed", "make D17 normal", "", 0)
	w.applies("important", "normal", setD17("normal")...)
	if s := w.count(w.ab, setQuestions); s != `moot ["critical"] prompt:p -` {
		t.Fatal(s)
	}
	if got := w.pick(old, "Save as critical"); got["status"] == "applied" || w.statusOf(w.ab, "AB-D17") != "active normal prompt:p" {
		t.Fatal(got, w.statusOf(w.ab, "AB-D17"))
	}
}

func TestR_pa_26_ACommonEntryIsAskedAgain(t *testing.T) {
	w := endWorld(t)
	w.targetEntry(w.common, 17, "proposed", "use pytest")
	w.exec(w.common, "UPDATE entries SET hold = 1 WHERE id = 'ALL-D17'")
	w.criticalAsk(w.common, "ALL-D17")
	w.input("prompt:p", "typed", "make ALL-D17 normal", "", 0)
	code, got, errs := w.pa("set", "ALL-D17", "--priority", "normal", "--quote", "make ALL-D17 normal")
	if ask, _ := got["ask"].(map[string]any); code != 0 || ask == nil || labels(ask)[0] != "Save for all projects" {
		t.Fatal(code, got, errs)
	}
	if s := w.count(w.common, setQuestions); s != `moot ["critical","all"] prompt:p -, pending ["all"] - -` {
		t.Fatal(s)
	}
}
