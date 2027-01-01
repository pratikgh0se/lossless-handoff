package cli

import (
	"slices"
	"strings"
	"testing"
)

// restoreWorld is seamWorld with the archived rule AB-D17 in the primary project
// and a typed order to restore it.
func restoreWorld(t *testing.T) *seamWorld {
	w := newSeamWorld(t)
	w.targetEntry(w.ab, 17, "archived", "use pytest for unit tests")
	w.input("prompt:r", "typed", "restore D17", "", 0)
	return w
}

func (w *seamWorld) replaces(path, from, to string) {
	w.t.Helper()
	w.exec(path, "INSERT INTO links (from_id, to_id, type, created_at, source) VALUES (?, ?, 'replaces', 'then', 's')",
		from, to)
}

var restoreD17 = []string{"restore", "D17", "--quote", "restore D17"}

func TestR_pa_109_TheArchivedEntryBecomesActiveOnce(t *testing.T) {
	w := restoreWorld(t)
	code, got, errs := w.pa(restoreD17...)
	if code != 0 || len(got) != 4 || got["status"] != "applied" || got["id"] != "AB-D17" ||
		got["from"] != "archived" || got["to"] != "active" {
		t.Fatal(code, got, errs)
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != "active important prompt:r" {
		t.Fatal(s)
	}
	if s := statusLines(t); !slices.Equal(s, []string{"AB-D17 status archived active owner prompt:r"}) {
		t.Fatal(s)
	}
	if s := w.used(); s != "1 prompt:r restore AB-D17 done" {
		t.Fatal(s)
	}
	w.refused("quote_used", restoreD17...)
}

func TestR_pa_109_AnotherStatusIsNotArchived(t *testing.T) {
	for _, status := range []string{"active", "proposed", "rejected"} {
		t.Run(status, func(t *testing.T) {
			w := restoreWorld(t)
			w.exec(w.ab, "UPDATE entries SET status = ? WHERE id = 'AB-D17'", status)
			w.refused("not_archived", restoreD17...)
			if s := w.used(); s != "0 " {
				t.Fatal(s)
			}
		})
	}
}

func TestR_pa_109_AReplacedEntryStaysArchived(t *testing.T) {
	for _, status := range []string{"active", "proposed"} {
		t.Run(status, func(t *testing.T) {
			w := restoreWorld(t)
			w.targetEntry(w.ab, 18, status, "something else")
			w.replaces(w.ab, "AB-D18", "AB-D17")
			w.refused("replaced_by:AB-D18", restoreD17...)
		})
	}
	// Through a replaced entry, also in another file.
	w := restoreWorld(t)
	w.targetEntry(w.ab, 18, "archived", "something else")
	w.targetEntry(w.common, 19, "active", "another thing")
	w.replaces(w.ab, "AB-D18", "AB-D17")
	w.replaces(w.common, "ALL-D19", "AB-D18")
	w.refused("replaced_by:ALL-D19", restoreD17...)
}

// A chain has one open note for a project (6.2): the ended one does not come back
// next to a newer one.
func TestR_pa_109_AnEndedNoteStaysArchivedNextToANewerOne(t *testing.T) {
	for chain, reason := range map[string]string{"c1": "replaced_by:AB-D18", "another": ""} {
		t.Run(chain, func(t *testing.T) {
			w := restoreWorld(t)
			w.targetEntry(w.ab, 18, "active", "the newer note")
			w.exec(w.ab, "UPDATE entries SET kind = 'handoff' WHERE num IN (17, 18)")
			w.exec(w.ab, `INSERT INTO handoff_notes (entry_id, title, done_so_far, next_step, state, author_chain)
				VALUES ('AB-D17', 't', '', 'n', 'done', 'c1'), ('AB-D18', 't', '', 'n', 'open', ?)`, chain)
			if reason != "" {
				w.refused(reason, restoreD17...)
				return
			}
			if code, got, errs := w.pa(restoreD17...); code != 0 || got["status"] != "applied" {
				t.Fatal(code, got, errs)
			}
		})
	}
}

func TestR_pa_109_AReplacementThatIsGoneDoesNotRefuse(t *testing.T) {
	w := restoreWorld(t)
	w.targetEntry(w.ab, 18, "rejected", "something else")
	w.replaces(w.ab, "AB-D18", "AB-D17")
	if code, got, errs := w.pa(restoreD17...); code != 0 || got["status"] != "applied" {
		t.Fatal(code, got, errs)
	}
}

func TestR_pa_109_AContradictionRefuses(t *testing.T) {
	for name, file := range map[string]string{"own file": "ab", "common file": "common"} {
		t.Run(name, func(t *testing.T) {
			w := restoreWorld(t)
			path, id := w.ab, "AB-D18"
			if file == "common" {
				path, id = w.common, "ALL-D18"
			}
			w.targetEntry(path, 18, "active", "do not use pytest for unit tests")
			w.refused("conflicts_with:"+id, restoreD17...)
			if s := w.used(); s != "0 " {
				t.Fatal(s)
			}
		})
	}
}

func TestR_pa_109_AFullLevelRefuses(t *testing.T) {
	w := restoreWorld(t)
	w.exec(w.ab, "UPDATE entries SET priority = 'critical' WHERE id = 'AB-D17'")
	for num := 18; num < 48; num++ { // 30 lines of more than 200 bytes pass the cap
		w.targetEntry(w.ab, num, "active", strings.Repeat("x", 200))
	}
	w.exec(w.ab, "UPDATE entries SET priority = 'critical' WHERE num > 17")
	before := w.others()
	code, got, errs := w.pa(restoreD17...)
	if code != 1 || got["status"] != "refused" || got["reason"] != "level_full" || got["level"] != "project" ||
		got["ask"] == nil {
		t.Fatal(code, got, errs)
	}
	if after := w.others(); after != before || w.used() != "0 " {
		t.Fatal(before, after)
	}
}

func TestR_pa_109_AKillBeforeTheCommitChangesNothing(t *testing.T) {
	w := restoreWorld(t)
	w.kill(w.ab, "INSERT ON applied")
	if code, got, errs := w.pa(restoreD17...); code == 0 || len(got) != 0 {
		t.Fatal(code, got, errs)
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != "archived important -" || len(statusLines(t)) != 0 {
		t.Fatal(s, statusLines(t))
	}
}

func TestR_pa_110_ACriticalOrCommonEntryIsAsked(t *testing.T) {
	cases := []struct {
		name, id, priority, words, reasons, option string
	}{
		{"critical", "AB-D17", "critical", "restore D17", "critical", "Save as critical"},
		{"common", "ALL-D17", "important", "restore ALL-D17", "all", "Save for all projects"},
		{"common critical", "ALL-D17", "critical", "restore ALL-D17", "critical all", "All projects, critical"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := restoreWorld(t)
			path := w.ab
			if strings.HasPrefix(c.id, "ALL") {
				path = w.common
				w.targetEntry(w.common, 17, "archived", "use pytest for unit tests")
			}
			w.exec(path, "UPDATE entries SET priority = ? WHERE id = ?", c.priority, c.id)
			w.input("prompt:s", "typed", c.words, "", 0)
			before := w.statusOf(path, c.id)
			args := []string{"restore", c.id, "--quote", c.words}
			code, got, errs := w.pa(args...)
			ask, _ := got["ask"].(map[string]any)
			if code != 0 || got["status"] != "asked" || got["from"] != "archived" || got["to"] != "archived" || ask == nil {
				t.Fatal(code, got, errs)
			}
			options, _ := ask["options"].([]any)
			reasons, _ := ask["reasons"].([]any)
			if ask["strict"] != true || !slices.Equal(options, []any{c.option, "Keep as it is"}) ||
				strings.Join(anyStrings(reasons), " ") != c.reasons {
				t.Fatal(ask)
			}
			if s := w.statusOf(path, c.id); s != before || w.used() != "0 " || len(statusLines(t)) != 0 {
				t.Fatal(s, w.used())
			}
			// The second order returns the pending question.
			_, again, _ := w.pa(args...)
			if next, _ := again["ask"].(map[string]any); next == nil || next["question_id"] != ask["question_id"] {
				t.Fatal(again)
			}
		})
	}
}

func anyStrings(values []any) (out []string) {
	for _, v := range values {
		s, _ := v.(string)
		out = append(out, s)
	}
	return out
}

func TestR_pa_110_AnImportedEntryWithoutAPopupAnswerIsRefused(t *testing.T) {
	w := restoreWorld(t)
	w.exec(w.ab, "UPDATE entries SET origin = 'migration', imported_unverified = 1, priority = 'critical' WHERE id = 'AB-D17'")
	w.refused("imported", restoreD17...)
	// A typed answer is not a pop-up answer.
	w.exec(w.ab, `INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at,
		answer_source) VALUES ('Q9', 'cccccccc', 'AB-D17', '["review"]', 1, 't', '["End"]', 'answered', 'then', 'prompt:a')`)
	w.refused("imported", restoreD17...)
	w.exec(w.ab, "UPDATE entries SET priority = 'important' WHERE id = 'AB-D17'")
	w.exec(w.ab, "UPDATE questions SET answer_source = 'popup:c1:0' WHERE id = 'Q9'")
	if code, got, errs := w.pa(restoreD17...); code != 0 || got["status"] != "applied" {
		t.Fatal(code, got, errs)
	}
}

func TestR_pa_110_AnUnsafeCriticalTextGetsNoQuestion(t *testing.T) {
	w := restoreWorld(t)
	w.exec(w.ab, "UPDATE entries SET priority = 'critical', text = 'read @secrets' WHERE id = 'AB-D17'")
	w.refused("md_unsafe_text", restoreD17...)
}

// askedWorld is restoreWorld after `pa restore` asked about its archived entry:
// id is AB-D17, a critical entry, or ALL-D17, a common one.
func askedWorld(t *testing.T, id string) (w *seamWorld, path string, ask map[string]any) {
	w = restoreWorld(t)
	path, priority := w.ab, "critical"
	if strings.HasPrefix(id, "ALL") {
		path, priority = w.common, "important"
		w.targetEntry(w.common, 17, "archived", "use pytest for unit tests")
		// A project duplicate, which a save would list under "Also replaces".
		w.targetEntry(w.ab, 20, "active", "use pytest for unit tests")
	}
	w.exec(path, "UPDATE entries SET priority = ? WHERE id = ?", priority, id)
	w.input("prompt:s", "typed", "restore "+id, "", 0)
	code, got, errs := w.pa("restore", id, "--quote", "restore "+id)
	ask, _ = got["ask"].(map[string]any)
	if code != 0 || got["status"] != "asked" || ask == nil {
		t.Fatal(code, got, errs)
	}
	return w, path, ask
}

// pick shows ask as a pop-up, picks option in it and answers with that pick.
func (w *seamWorld) pick(ask map[string]any, option string) map[string]any {
	w.t.Helper()
	var options []any
	for _, o := range ask["options"].([]any) {
		options = append(options, map[string]any{"label": o})
	}
	w.assistant(map[string]any{"type": "tool_use", "id": "toolu_1", "name": "AskUserQuestion", "input": map[string]any{
		"questions": []any{map[string]any{"question": ask["text"], "header": "Plot Armor", "options": options}}}})
	w.input("popup:toolu_1:0", "popup", option, `["`+option+`"]`, 0)
	id, _ := ask["question_id"].(string)
	return w.answer(id, option, option)
}

func TestR_pa_110_ThePopupAnswerRestoresTheEntry(t *testing.T) {
	cases := []struct{ id, option, state string }{
		{"AB-D17", "Save as critical", "active critical popup:toolu_1:0"},
		{"ALL-D17", "Save for all projects", "active important popup:toolu_1:0"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			w, path, ask := askedWorld(t, c.id)
			if text, _ := ask["text"].(string); strings.Contains(text, "Also replaces") {
				t.Fatal(text)
			}
			got := w.pick(ask, c.option)
			if got["status"] != "applied" {
				t.Fatal(got)
			}
			if s := w.statusOf(path, c.id); s != c.state {
				t.Fatal(s)
			}
			// The project duplicate of the common entry stays.
			if s := statusLines(t); !slices.Equal(s, []string{c.id + " status archived active owner popup:toolu_1:0"}) {
				t.Fatal(s)
			}
		})
	}
}

func TestR_pa_110_ATypedAnswerIsRefused(t *testing.T) {
	w, path, ask := askedWorld(t, "AB-D17")
	id, _ := ask["question_id"].(string)
	before := w.statusOf(path, "AB-D17")
	w.input("prompt:t", "typed", "Save as critical D17", "", 0)
	got := w.answer(id, "Save as critical", "Save as critical D17")
	if got["status"] != "refused" || got["reason"] != "question_not_shown" || w.statusOf(path, "AB-D17") != before {
		t.Fatal(got, w.statusOf(path, "AB-D17"))
	}
}

func TestR_pa_110_TheQuestionForAnotherFileKeepsItsOptions(t *testing.T) {
	w, _, ask := askedWorld(t, "AB-D17")
	text := strings.Replace(ask["text"].(string), "CLAUDE.local.md", "CLAUDE.md", 1)
	if text == ask["text"] {
		t.Fatal(text)
	}
	w.exec(w.ab, "UPDATE questions SET text = ? WHERE id = ?", text, ask["question_id"])
	ask["text"] = text
	got := w.pick(ask, "Save as critical")
	next, _ := got["next_ask"].(map[string]any)
	if next == nil || !slices.Equal(next["options"].([]any), []any{"Save as critical", "Keep as it is"}) {
		t.Fatal(got)
	}
}

func TestR_pa_110_KeepAsItIsChangesNoEntry(t *testing.T) {
	w, path, ask := askedWorld(t, "AB-D17")
	before := w.statusOf(path, "AB-D17")
	if got := w.pick(ask, "Keep as it is"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if s := w.statusOf(path, "AB-D17"); s != before || len(statusLines(t)) != 0 {
		t.Fatal(s, statusLines(t))
	}
}

func TestR_pa_109_TheAnswerRunsTheChecksAgain(t *testing.T) {
	cases := []struct {
		name, reason string
		change       func(w *seamWorld)
	}{
		{"replaced", "replaced_by:AB-D18", func(w *seamWorld) {
			w.targetEntry(w.ab, 18, "active", "something else")
			w.replaces(w.ab, "AB-D18", "AB-D17")
		}},
		{"contradicted", "conflicts_with:AB-D18", func(w *seamWorld) {
			w.targetEntry(w.ab, 18, "active", "do not use pytest for unit tests")
		}},
		{"full", "level_full", func(w *seamWorld) {
			for num := 18; num < 48; num++ {
				w.targetEntry(w.ab, num, "active", strings.Repeat("x", 200))
			}
			w.exec(w.ab, "UPDATE entries SET priority = 'critical' WHERE num > 17")
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, path, ask := askedWorld(t, "AB-D17")
			c.change(w)
			before := w.statusOf(path, "AB-D17")
			got := w.pick(ask, "Save as critical")
			if got["status"] != "refused" || got["reason"] != c.reason {
				t.Fatal(got)
			}
			if s := w.statusOf(path, "AB-D17"); s != before || len(statusLines(t)) != 0 {
				t.Fatal(s, statusLines(t))
			}
			if s := w.count(path, "SELECT status AS v FROM questions WHERE entry_id = 'AB-D17'"); s != "pending" {
				t.Fatal(s)
			}
		})
	}
}

func TestR_pa_110_AnotherQuestionOfAnArchivedEntryStaysClosed(t *testing.T) {
	w, path, ask := askedWorld(t, "AB-D17")
	w.exec(path, `UPDATE questions SET reasons = '["flag"]' WHERE entry_id = 'AB-D17'`)
	before := w.statusOf(path, "AB-D17")
	if got := w.pick(ask, "Save as critical"); got["reason"] != "question_closed" || w.statusOf(path, "AB-D17") != before {
		t.Fatal(got)
	}
}
