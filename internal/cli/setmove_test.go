package cli

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// cdWorld is endWorld with the second project CD, which the owner calls billing.
func cdWorld(t *testing.T) (w *seamWorld, cd string) {
	w = endWorld(t)
	cd = w.addCD()
	w.exec(w.common, "UPDATE projects SET name = 'billing', created_at = '2026-12-01T00:00:00.000Z' WHERE id = 3")
	return w, cd
}

// order types words and runs `pa set` with them as the quote.
func (w *seamWorld) setBy(words, id string, flags ...string) (int, map[string]any, string) {
	w.t.Helper()
	w.input("prompt:"+words, "typed", words, "", 0)
	return w.pa(append([]string{"set", id, "--quote", words}, flags...)...)
}

// moved runs a move and wants the applied result and the old entry archived.
func (w *seamWorld) moved(words, path, id, field, old, new string) string {
	w.t.Helper()
	value := new
	code, got, errs := w.setBy(words, id, "--"+field, value)
	if field == "scope" {
		old, new = "all", "project"
	}
	newID, _ := got["new_id"].(string)
	if code != 0 || got["status"] != "applied" || got["id"] != id || got["field"] != field || got["old"] != old ||
		got["new"] != new || newID == "" || len(got) != 6 {
		w.t.Fatal(code, got, errs)
	}
	s := w.count(path, "SELECT status || ' ' || moved_to AS v FROM entries WHERE id = '"+id+"'")
	if s != "archived "+newID || w.count(w.common, "SELECT state AS v FROM consumed") != "done" {
		w.t.Fatal(s)
	}
	return newID
}

// refusedMove wants the refusal reason and no change.
func (w *seamWorld) refusedMove(reason, words, id string, flags ...string) {
	w.t.Helper()
	w.input("prompt:"+words, "typed", words, "", 0)
	w.refused(reason, append([]string{"set", id, "--quote", words}, flags...)...)
	if s := w.used(); s != "0 " {
		w.t.Fatal(s)
	}
}

func (w *seamWorld) row(path, id string) string {
	w.t.Helper()
	return w.count(path, `SELECT concat_ws('|', status, priority, hold, text, trust, origin) AS v
		FROM entries WHERE id = '`+id+`'`)
}

func (w *seamWorld) pending(path, id string) string {
	w.t.Helper()
	return w.count(path, `SELECT COALESCE(group_concat(reasons || ' ' || chain), '') AS v FROM questions
		WHERE entry_id = '`+id+`' AND status = 'pending'`)
}

func TestR_pa_27_AMoveWritesTheNewEntryByTheRulesOfAMove(t *testing.T) {
	w, cd := cdWorld(t)
	w.exec(w.ab, `INSERT INTO sources (entry_id, quote, source_id, source_kind, verified, created_at)
		VALUES ('AB-D17', 'use pytest', 'prompt:old', 'typed', 1, 'then')`)
	id := w.moved("move D17 to CD", w.ab, "AB-D17", "project", "AB", "CD")
	if s := w.row(cd, id); s != "active|important|0|use pytest|owner|move" {
		t.Fatal(s)
	}
	if s := w.count(cd, "SELECT source_id AS v FROM sources WHERE entry_id = '"+id+"'"); s != "prompt:old" {
		t.Fatal(s)
	}
	lines := statusLines(t)
	if want := "AB-D17 moved_to  " + id + " owner prompt:move D17 to CD"; !slices.Contains(lines, want) {
		t.Fatal(lines)
	}
}

func TestR_pa_27_AMovedHandoffKeepsItsNote(t *testing.T) {
	w, cd := cdWorld(t)
	w.exec(w.ab, "UPDATE entries SET kind = 'handoff' WHERE id = 'AB-D17'")
	w.exec(w.ab, `INSERT INTO handoff_notes (entry_id, title, done_so_far, next_step, state, author_chain)
		VALUES ('AB-D17', 'the goal', 'half', 'the rest', 'open', 'x')`)
	id := w.moved("move D17 to CD", w.ab, "AB-D17", "project", "AB", "CD")
	note := "SELECT concat_ws('|', title, done_so_far, next_step, state, author_chain) AS v FROM handoff_notes WHERE entry_id = '"
	if s := w.count(cd, note+id+"'"); s != "the goal|half|the rest|open|x" {
		t.Fatal(s)
	}
	if s := w.count(w.ab, note+"AB-D17'"); s != "the goal|half|the rest|withdrawn|x" {
		t.Fatal(s)
	}
}

func TestR_pa_118_ScopeAllAsksAndTheAnswerMoves(t *testing.T) {
	cases := []struct{ priority, option string }{
		{"important", "Save for all projects"},
		{"critical", "All projects, critical"},
	}
	for _, c := range cases {
		t.Run(c.priority, func(t *testing.T) {
			w := endWorld(t)
			w.exec(w.ab, "UPDATE entries SET priority = ? WHERE id = 'AB-D17'", c.priority)
			before := w.row(w.ab, "AB-D17")
			code, got, errs := w.setBy("set D17 to all projects", "D17", "--scope", "all")
			ask, _ := got["ask"].(map[string]any)
			if code != 0 || got["status"] != "asked" || got["field"] != "scope" || got["old"] != "project" ||
				got["new"] != "project" || ask == nil {
				t.Fatal(code, got, errs)
			}
			if o := labels(ask); !slices.Equal(o, []string{c.option, "Keep as it is"}) {
				t.Fatal(o)
			}
			if w.row(w.ab, "AB-D17") != before || w.used() != "0 " || len(statusLines(t)) != 0 {
				t.Fatal(w.row(w.ab, "AB-D17"), w.used())
			}
			qid, _ := ask["question_id"].(string)
			w.input("prompt:t", "typed", c.option+" D17", "", 0)
			if a := w.answer(qid, c.option, c.option+" D17"); a["reason"] != "question_not_shown" {
				t.Fatal(a)
			}
			a := w.pick(ask, c.option)
			id, _ := a["new_id"].(string)
			if a["status"] != "applied" || !strings.HasPrefix(id, "ALL-D") {
				t.Fatal(a)
			}
			if s := w.row(w.common, id); s != "active|"+c.priority+"|0|use pytest|owner|move" {
				t.Fatal(s)
			}
			s := w.count(w.ab, "SELECT status || ' ' || moved_to AS v FROM entries WHERE id = 'AB-D17'")
			if s != "archived "+id {
				t.Fatal(s)
			}
		})
	}
}

func TestR_pa_118_ATaskHasNoAllProjects(t *testing.T) {
	w := endWorld(t)
	w.exec(w.ab, "UPDATE entries SET kind = 'task' WHERE id = 'AB-D17'")
	before := w.rows()
	code, got, errs := w.setBy("set D17 to all projects", "D17", "--scope", "all")
	if code != 2 || len(got) != 0 || w.count(w.ab, "SELECT count(*) AS v FROM questions") != "0" {
		t.Fatal(code, got, errs, before)
	}
}

func TestR_pa_119_AnEntryOfTheCommonFileMovesIntoTheProject(t *testing.T) {
	w := endWorld(t)
	w.targetEntry(w.common, 30, "active", "prefer short names")
	id := w.moved("keep ALL-D30 for this project only", w.common, "ALL-D30", "scope", "all", "project")
	if !strings.HasPrefix(id, "AB-D") || w.row(w.ab, id) != "active|important|0|prefer short names|owner|move" {
		t.Fatal(id, w.row(w.ab, id))
	}
}

func TestR_pa_119_NothingMoves(t *testing.T) {
	cases := []struct{ name, change, reason string }{
		{"critical", "UPDATE entries SET priority = 'critical' WHERE id = 'ALL-D30'", "level_move_not_built"},
		{"archived", "UPDATE entries SET status = 'archived' WHERE id = 'ALL-D30'", "not_active"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := endWorld(t)
			w.targetEntry(w.common, 30, "active", "prefer short names")
			w.exec(w.common, c.change)
			w.refusedMove(c.reason, "keep ALL-D30 for this project only", "ALL-D30", "--scope", "project")
		})
	}
}

func TestR_pa_119_AChatWithNoProjectIsAUsageError(t *testing.T) {
	w := endWorld(t)
	w.targetEntry(w.common, 30, "active", "prefer short names")
	w.exec(w.common, "DELETE FROM chat_projects")
	before := w.row(w.common, "ALL-D30")
	code, got, errs := w.setBy("keep ALL-D30 for this project only", "ALL-D30", "--scope", "project")
	if code != 2 || len(got) != 0 || !strings.Contains(errs, "no_project") || w.row(w.common, "ALL-D30") != before {
		t.Fatal(code, got, errs)
	}
}

func TestR_pa_119_AProjectEntryStays(t *testing.T) {
	w := endWorld(t)
	before := w.row(w.ab, "AB-D17")
	code, got, errs := w.setBy("keep D17 for this project only", "D17", "--scope", "project")
	if code != 0 || got["status"] != "applied" || got["old"] != "project" || got["new"] != "project" ||
		got["new_id"] != nil || w.row(w.ab, "AB-D17") != before || len(statusLines(t)) != 0 {
		t.Fatal(code, got, errs)
	}
}

func TestR_pa_120_TheWordsNameTheTargetAndTheMove(t *testing.T) {
	w, cd := cdWorld(t)
	for _, words := range []string{"set D17 to CD", "move D17", "move D17 to AB"} {
		w.input("prompt:"+words, "typed", words, "", 0)
		w.refused("quote_not_owner_command", "set", "D17", "--project", "CD", "--quote", words)
	}
	id := w.moved("move D17 to billing", w.ab, "AB-D17", "project", "AB", "CD")
	if !strings.HasPrefix(id, "CD-D") || w.row(cd, id) == "" {
		t.Fatal(id)
	}
}

func TestR_pa_120_TheTargetRefusesTheMove(t *testing.T) {
	cases := []struct{ name, text, reason string }{
		{"duplicate", "use pytest", "duplicate:CD-D1"},
		{"contradiction", "do not use pytest in the yaml folder", "conflicts_with:CD-D1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, cd := cdWorld(t)
			w.targetEntry(cd, 90, "active", c.text)
			w.exec(cd, "UPDATE entries SET id = 'CD-D1', project_id = 3, num = 1 WHERE num = 90")
			w.refusedMove(c.reason, "move D17 to CD", "D17", "--project", "CD")
		})
	}
}

func TestR_pa_120_AnActiveCriticalEntryDoesNotMove(t *testing.T) {
	w, _ := cdWorld(t)
	w.targetEntry(w.common, 30, "active", "prefer short names")
	w.exec(w.ab, "UPDATE entries SET priority = 'critical' WHERE id = 'AB-D17'")
	w.exec(w.common, "UPDATE entries SET priority = 'critical' WHERE id = 'ALL-D30'")
	w.refusedMove("demote_first", "move D17 to CD", "D17", "--project", "CD")
	w.refusedMove("level_move_not_built", "move ALL-D30 to CD", "ALL-D30", "--project", "CD")
}

// held makes AB-D17 proposed and held with a pending question of reasons.
func (w *seamWorld) held(path, id, priority, reasons string) {
	w.t.Helper()
	w.exec(path, "UPDATE entries SET status = 'proposed', hold = 1, priority = ? WHERE id = ?", priority, id)
	if reasons != "" {
		w.exec(path, `INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at)
			VALUES ('Q9', 'dddddddd', ?, ?, 0, 'q', '["Save","Do not save"]', 'pending', 'then')`, id, reasons)
	}
}

func TestR_pa_183_TheNewEntryGetsANewQuestion(t *testing.T) {
	cases := []struct{ name, priority, old, want string }{
		{"flag", "important", `["flag"]`, `["flag"] c1`},
		{"critical", "critical", `["critical"]`, `["critical"] c1`},
		{"critical and flag", "critical", `["critical","flag"]`, `["critical","flag"] c1`},
		{"held with no question", "important", "", `["flag"] c1`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, cd := cdWorld(t)
			w.exec(w.ab, `INSERT INTO sources (entry_id, quote, source_id, source_kind, verified, created_at)
				VALUES ('AB-D17', 'always pytest', 'prompt:old', 'typed', 1, 'then')`)
			w.held(w.ab, "AB-D17", c.priority, c.old)
			id := w.moved("move D17 to CD", w.ab, "AB-D17", "project", "AB", "CD")
			if s := w.pending(cd, id); s != c.want {
				t.Fatal(s)
			}
			if s := w.row(cd, id); s != "proposed|"+c.priority+"|1|use pytest|owner|move" {
				t.Fatal(s)
			}
			text := w.count(cd, "SELECT text AS v FROM questions WHERE entry_id = '"+id+"'")
			if !strings.Contains(text, id) || !strings.Contains(text, "always pytest") {
				t.Fatal(text)
			}
			if c.old != "" {
				if s := w.count(w.ab, "SELECT status AS v FROM questions WHERE id = 'Q9'"); s != "moot" {
					t.Fatal(s)
				}
			}
		})
	}
}

func TestR_pa_183_NoReasonNoQuestion(t *testing.T) {
	w := endWorld(t)
	w.targetEntry(w.common, 30, "active", "prefer short names")
	w.held(w.common, "ALL-D30", "important", `["all"]`)
	id := w.moved("keep ALL-D30 for this project only", w.common, "ALL-D30", "scope", "all", "project")
	if s := w.pending(w.ab, id); s != "" || w.row(w.ab, id) != "proposed|important|0|prefer short names|owner|move" {
		t.Fatal(s, w.row(w.ab, id))
	}
	if s := w.count(w.common, "SELECT status AS v FROM questions WHERE id = 'Q9'"); s != "moot" {
		t.Fatal(s)
	}
}

func TestR_pa_183_AKillBetweenTheTwoFilesKeepsTheQuestion(t *testing.T) {
	w, cd := cdWorld(t)
	w.held(w.ab, "AB-D17", "important", `["flag"]`)
	w.exec(w.ab, "CREATE TRIGGER kill BEFORE UPDATE ON questions BEGIN SELECT RAISE(ABORT, 'kill'); END")
	code, _, errs := w.setBy("move D17 to CD", "D17", "--project", "CD")
	id := w.count(cd, "SELECT from_id AS v FROM links WHERE to_id = 'AB-D17'")
	if code == 0 || w.count(w.common, "SELECT state AS v FROM consumed") != "claimed" {
		t.Fatal(code, errs)
	}
	// A second move of the same entry makes no second copy.
	w.exec(w.ab, "DROP TRIGGER kill")
	w.refusedAgain("not_active", "move D17 to billing", "D17", "--project", "CD")
	now, err := time.Parse(time.RFC3339Nano, w.count(w.common, "SELECT ts AS v FROM consumed"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PA_NOW", now.Add(31*time.Second).Format(time.RFC3339))
	w.answer("Q1", "Save", "never said") // any write command recovers first
	old := w.count(w.ab, "SELECT status || ' ' || moved_to AS v FROM entries WHERE id = 'AB-D17'")
	q := w.count(w.ab, "SELECT status AS v FROM questions WHERE id = 'Q9'")
	if old != "archived "+id || q != "moot" || w.pending(cd, id) != `["flag"] c1` {
		t.Fatal(old, q, w.pending(cd, id))
	}
	if n := w.count(cd, fmt.Sprintf("SELECT count(*) AS v FROM entries WHERE origin = 'move' AND id <> '%s'", id)); n != "0" {
		t.Fatal(n)
	}
}

// refusedAgain is a refusal of a new input, after an input that is in use.
func (w *seamWorld) refusedAgain(reason, words, id string, flags ...string) {
	w.t.Helper()
	w.input("prompt:"+words, "typed", words, "", 0)
	code, got, errs := w.pa(append([]string{"set", id, "--quote", words}, flags...)...)
	if code != 1 || got["reason"] != reason {
		w.t.Fatal(code, got, errs)
	}
}
