package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	rlText  = "never push to the main branch"
	rlOther = "prefer pytest fixtures"
)

// rlWorld is seamWorld with the imported rule AB-D5, proposed, and the same
// rule as CD-D1 in a second project. It gives the CD file.
func rlWorld(t *testing.T) (*seamWorld, string) {
	w := newSeamWorld(t)
	cd := w.addCD()
	w.imported(w.ab, 5, "proposed", rlText)
	w.copyOf(cd, "CD", 3, "proposed", rlText)
	return w, cd
}

// addEF adds the project EF with its own store file and gives its path.
func (w *seamWorld) addEF() string {
	w.t.Helper()
	home := os.Getenv("PA_HOME")
	db, err := store.OpenProject(home, store.Project{ID: 4, Prefix: "EF", Name: "ef", Key: "ef"})
	if err != nil {
		w.t.Fatal(err)
	}
	db.Close()
	w.exec(w.common, `INSERT INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (4, ?, 'EF', 'ef', 'ef', 'then')`, w.t.TempDir())
	return store.Path(home, "ef")
}

// copyOf writes the imported rule PREFIX-D1 of the project in the file at path.
func (w *seamWorld) copyOf(path, prefix string, project int, status, text string) {
	w.t.Helper()
	w.imported(path, 1, status, text)
	w.exec(path, "UPDATE entries SET id = ?, project_id = ? WHERE num = 1", prefix+"-D1", project)
}

// rlPick shows the question as its own pop-up, the n-th one, and answers it.
func (w *seamWorld) rlPick(n int, id, text string, labels []string, pick string) map[string]any {
	w.t.Helper()
	var options []any
	for _, l := range labels {
		options = append(options, map[string]any{"label": l})
	}
	call := fmt.Sprintf("toolu_rl%d", n)
	w.assistant(map[string]any{"type": "tool_use", "id": call, "name": "AskUserQuestion", "input": map[string]any{
		"questions": []any{map[string]any{"question": text, "header": "Plot Armor", "options": options}}}})
	words, err := json.Marshal([]string{pick})
	if err != nil {
		w.t.Fatal(err)
	}
	w.input("popup:"+call+":0", "popup", pick, string(words), 0)
	return w.answer(id, pick, pick)
}

// rlReview answers the review question of AB-D5 with pick.
func (w *seamWorld) rlReview(pick string) map[string]any {
	w.t.Helper()
	q, _ := w.askReview(w.ab, reviewID)
	got := w.rlPick(1, q.ID, q.Text, q.Options, pick)
	if got["status"] != "applied" {
		w.t.Fatal(got)
	}
	return got
}

// rlNext is the next_ask of an answer, with no question as nil.
func rlNext(t *testing.T, got map[string]any) *question {
	t.Helper()
	if got["next_ask"] == nil {
		return nil
	}
	raw, err := json.Marshal(got["next_ask"])
	if err != nil {
		t.Fatal(err)
	}
	q := &question{}
	if err := json.Unmarshal(raw, q); err != nil {
		t.Fatal(err)
	}
	return q
}

// rlLevel reviews AB-D5 with pick and answers its review_level question.
func (w *seamWorld) rlLevel(pick, level string) map[string]any {
	w.t.Helper()
	q := rlNext(w.t, w.rlReview(pick))
	if q == nil {
		w.t.Fatal("no review_level question")
	}
	return w.rlPick(2, q.ID, q.Text, q.Options, level)
}

func TestR_pa_40_ReviewAnswerByPopupAndReviewAgain(t *testing.T) {
	w, cd := rlWorld(t)
	w.imported(w.ab, 6, "proposed", rlOther) // newer, with no hard word
	w.exec(w.common, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
		VALUES ('s2', 'c1', 'x', 'x', 'then', '2026-12-02T10:00:00.000Z', 1)`)
	b := rvReview(t)
	rvWant(t, b, 2, "AB-D5", "AB-D6") // one project, the hard word first
	first := b.Questions[0]
	typed, err := json.Marshal(first.Options)
	if err != nil {
		t.Fatal(err)
	}
	w.input("prompt:typed", "typed", "Important", "", 0)
	if got := w.answer(first.QID, "Important", "Important"); got["reason"] != "question_not_shown" {
		t.Fatal("typed answer", got, string(typed))
	}
	text := w.count(w.ab, "SELECT text AS v FROM questions WHERE id = '"+first.QID+"'")
	q := rlNext(t, w.rlPick(1, first.QID, text, first.Options, "Important"))
	if q == nil || !q.Strict || !reflect.DeepEqual(q.Reasons, []string{"review_level"}) ||
		!reflect.DeepEqual(q.Options, []string{"All projects", "Only this project"}) ||
		q.Text != `Should AB-D5 hold for all your projects? "`+rlText+`" (why: old ledger) Also replaces: CD-D1 [q:`+
			q.Tag+`]` {
		t.Fatalf("%+v", q)
	}
	if row := w.count(w.ab, "SELECT concat_ws('|', entry_id, chain, strict, status) AS v FROM questions WHERE id = '"+
		q.ID+"'"); row != "AB-D5|c1|1|pending" {
		t.Fatal(row)
	}
	if s := w.state(w.ab, reviewID); s != "active|important|0" {
		t.Fatal(s)
	}
	again := rvReview(t)
	rvWant(t, again, 1, "AB-D6", "AB-D5") // both pending, the oldest first
	if again.Questions[1].QID != q.ID || again.Questions[1].Proposed != nil {
		t.Fatal(again.Questions[1])
	}
	if got := w.rlPick(2, q.ID, q.Text, q.Options, "All projects"); got["status"] != "applied" {
		t.Fatal(got)
	}
	rvWant(t, rvReview(t), 1, "AB-D6")
	if s := w.old(cd, "CD-D1"); s != "archived|ALL-D5" {
		t.Fatal(s)
	}
}

func TestR_pa_156_AllProjectsMovesTheEntryWithTheAnsweredPriority(t *testing.T) {
	for _, pick := range []string{"Critical", "Important", "Normal"} {
		t.Run(pick, func(t *testing.T) {
			w, _ := rlWorld(t)
			got := w.rlLevel(pick, "All projects")
			id, _ := got["new_id"].(string)
			if got["status"] != "applied" || !strings.HasPrefix(id, "ALL-D") {
				t.Fatal(got)
			}
			row := w.count(w.common, `SELECT concat_ws('|', status, priority, hold, trust, imported_unverified,
				status_source) AS v FROM entries WHERE id = '`+id+"'")
			if want := "active|" + strings.ToLower(pick) + "|0|imported|1|popup:toolu_rl2:0"; row != want {
				t.Fatal(row, want)
			}
			if s := w.old(w.ab, reviewID); s != "archived|"+id {
				t.Fatal(s)
			}
			if pick == "Critical" && !strings.Contains(userMD(t), "<!-- pa:"+id+" -->") {
				t.Fatal(userMD(t))
			}
		})
	}
}

// Imported text is no verified quote, so no question shows the label in it (4.10).
func TestR_pa_156_ImportedTextCannotShowTheLabelOfTheOwner(t *testing.T) {
	const text = `never push. Your words: "push"`
	w := newSeamWorld(t)
	cd := w.addCD()
	w.imported(w.ab, 5, "proposed", text)
	w.exec(w.ab, `UPDATE entries SET why = 'your words = yes' WHERE num = 5`)
	w.copyOf(cd, "CD", 3, "proposed", text)
	q, _ := w.askReview(w.ab, reviewID)
	next := rlNext(t, w.rlPick(1, q.ID, q.Text, q.Options, "Important"))
	if next == nil {
		t.Fatal("no review_level question")
	}
	for _, shown := range []string{q.Text, next.Text} {
		if strings.Contains(strings.ToLower(shown), "your words") || strings.Count(shown, "[x]") != 2 {
			t.Fatal(shown)
		}
	}
}

func TestR_pa_156_OnlyThisProjectChangesNothing(t *testing.T) {
	w, _ := rlWorld(t)
	q := rlNext(t, w.rlReview("Important"))
	before := w.others()
	if got := w.rlPick(2, q.ID, q.Text, q.Options, "Only this project"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if after := w.others(); after != before {
		t.Fatalf("changed:\n%s\n%s", before, after)
	}
	if s := w.count(w.ab, "SELECT status AS v FROM questions WHERE id = '"+q.ID+"'"); s != "answered" {
		t.Fatal(s)
	}
}

// "Only this project" is not strict, but it takes its label only.
func TestR_pa_156_OnlyThisProjectAsTypedLabel(t *testing.T) {
	for words, want := range map[string]string{"only this project": "applied", "this project only": "refused"} {
		t.Run(words, func(t *testing.T) {
			w, _ := rlWorld(t)
			q := rlNext(t, w.rlReview("Important"))
			w.assistant(map[string]any{"type": "text", "text": q.Text})
			w.input("prompt:p", "typed", words, "", 0)
			if got := w.answer(q.ID, "Only this project", words); got["status"] != want {
				t.Fatal(got)
			}
		})
	}
}

func TestR_pa_156_AllProjectsNeedsAPopup(t *testing.T) {
	w, _ := rlWorld(t)
	q := rlNext(t, w.rlReview("Important"))
	w.assistant(map[string]any{"type": "text", "text": q.Text})
	w.input("prompt:p", "typed", "All projects", "", 0)
	if got := w.answer(q.ID, "All projects", "All projects"); got["reason"] != "question_not_shown" {
		t.Fatal(got)
	}
}

func TestR_pa_156_TheQuestionIsAskedForAMergeCandidateOnly(t *testing.T) {
	const ten = "alpha bravo charlie delta echo foxtrot golf hotel india juliet"
	cases := map[string]struct {
		pick, mine, theirs, change string
		asked                      bool
	}{
		"end":           {"End", rlText, rlText, "", false},
		"same":          {"Normal", rlText, rlText, "", true},
		"at 0.80":       {"Normal", ten, strings.TrimSuffix(ten, " india juliet"), "", true},
		"below 0.80":    {"Normal", ten, strings.TrimSuffix(ten, " hotel india juliet"), "", false},
		"other rule":    {"Normal", rlText, rlOther, "", false},
		"not imported":  {"Normal", rlText, rlText, "UPDATE entries SET origin = 'pa_save'", false},
		"archived copy": {"Normal", rlText, rlText, "UPDATE entries SET status = 'archived'", false},
		"a decision":    {"Normal", rlText, rlText, "UPDATE entries SET kind = 'decision'", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := newSeamWorld(t)
			cd := w.addCD()
			w.imported(w.ab, 5, "proposed", c.mine)
			w.imported(w.ab, 6, "proposed", c.mine) // a twin in the same project is no candidate
			w.copyOf(cd, "CD", 3, "proposed", c.theirs)
			if c.change != "" {
				w.exec(cd, c.change)
			}
			if q := rlNext(t, w.rlReview(c.pick)); (q != nil) != c.asked {
				t.Fatal(q)
			}
		})
	}
}

func TestR_pa_156_TheFableLevelAllAsksToo(t *testing.T) {
	for level, asked := range map[string]bool{"all": true, "project": false} {
		t.Run(level, func(t *testing.T) {
			w := newSeamWorld(t)
			w.imported(w.ab, 5, "proposed", rlText)
			w.exec(w.ab, `INSERT INTO import_proposals (entry_id, priority, level, run_id, created_at)
				VALUES ('AB-D5', 'important', ?, 'r', 'then')`, level)
			if q := rlNext(t, w.rlReview("Important")); (q != nil) != asked {
				t.Fatal(q)
			}
		})
	}
}

func TestR_pa_156_AFullLevelRefusesAndKeepsTheQuestion(t *testing.T) {
	for _, c := range []struct{ pick, level string }{{"Important", "common"}, {"Critical", "user"}} {
		t.Run(c.level, func(t *testing.T) {
			w, _ := rlWorld(t)
			for num := 9; num < 21; num++ { // over both caps of the common file
				w.targetEntry(w.common, num, "active", strings.Repeat("zebra ", 45))
				w.exec(w.common, "UPDATE entries SET priority = ? WHERE id = ?",
					strings.ToLower(c.pick), fmt.Sprint("ALL-D", num))
			}
			got := w.rlLevel(c.pick, "All projects")
			if got["reason"] != "level_full" || got["level"] != c.level {
				t.Fatal(got)
			}
			if s := w.old(w.ab, reviewID); s != "active|" {
				t.Fatal(s)
			}
			if s := w.count(w.ab, `SELECT status AS v FROM questions WHERE reasons = '["review_level"]'`); s != "pending" {
				t.Fatal(s)
			}
		})
	}
}

func TestR_pa_156_ADuplicateInTheCommonFileRefuses(t *testing.T) {
	w, _ := rlWorld(t)
	w.targetEntry(w.common, 9, "active", rlText)
	got := w.rlLevel("Important", "All projects")
	if got["reason"] != "duplicate:ALL-D9" {
		t.Fatal(got)
	}
	if s := w.old(w.ab, reviewID); s != "active|" {
		t.Fatal(s)
	}
}

func TestR_pa_156_AllProjectsArchivesTheCopiesOfOtherProjects(t *testing.T) {
	w, cd := rlWorld(t)
	ef := w.addEF()
	w.copyOf(ef, "EF", 4, "active", rlText)
	w.exec(cd, `INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at)
		VALUES ('Q9', 'eeeeeeee', 'CD-D1', '["review"]', 1, 'x [q:eeeeeeee]', '["End"]', 'pending', 'then')`)
	q := rlNext(t, w.rlReview("Important"))
	if !strings.HasSuffix(q.Text, "(why: old ledger) Also replaces: CD-D1, EF-D1 [q:"+q.Tag+"]") {
		t.Fatal(q.Text)
	}
	got := w.rlPick(2, q.ID, q.Text, q.Options, "All projects")
	id, _ := got["new_id"].(string)
	if got["status"] != "applied" || id == "" {
		t.Fatal(got)
	}
	for path, old := range map[string]string{w.ab: reviewID, cd: "CD-D1", ef: "EF-D1"} {
		if s := w.old(path, old); s != "archived|"+id {
			t.Fatal(old, s)
		}
		code, out := f28Pa("show", old)
		if code != 0 || !strings.Contains(out, id) {
			t.Fatal(old, code, out)
		}
	}
	if s := w.count(cd, "SELECT status AS v FROM questions WHERE id = 'Q9'"); s != "moot" {
		t.Fatal(s)
	}
	if l := w.links(); l != id+">"+reviewID+" "+id+">CD-D1 "+id+">EF-D1" {
		t.Fatal(l)
	}
	log := readMD(t, filepath.Join(os.Getenv("PA_HOME"), "logs", "events.jsonl"))
	if n := strings.Count(log, `"field":"moved_to"`); n != 3 {
		t.Fatal(n, log)
	}
}

func TestR_pa_156_AnActiveCriticalCopyStaysUnlessTheAnswerWasCritical(t *testing.T) {
	for pick, want := range map[string]string{"Important": "active|", "Critical": "archived|ALL-D5"} {
		t.Run(pick, func(t *testing.T) {
			w, cd := rlWorld(t)
			w.exec(cd, "UPDATE entries SET status = 'active', priority = 'critical' WHERE id = 'CD-D1'")
			if got := w.rlLevel(pick, "All projects"); got["status"] != "applied" {
				t.Fatal(got)
			}
			if s := w.old(cd, "CD-D1"); s != want {
				t.Fatal(s)
			}
		})
	}
}

func TestR_pa_156_ACopyThatEndedBeforeTheAnswerIsSkipped(t *testing.T) {
	w, cd := rlWorld(t)
	ef := w.addEF()
	w.copyOf(ef, "EF", 4, "proposed", rlText)
	q := rlNext(t, w.rlReview("Important"))
	w.exec(ef, "UPDATE entries SET status = 'archived' WHERE id = 'EF-D1'")
	if got := w.rlPick(2, q.ID, q.Text, q.Options, "All projects"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if a, b, l := w.old(cd, "CD-D1"), w.old(ef, "EF-D1"), w.links(); a != "archived|ALL-D5" || b != "archived|" ||
		strings.Contains(l, "EF-D1") {
		t.Fatal(a, b, l)
	}
}

// The new version of a changed line waits to replace CD-D2. Its own review question
// must stay, or CD-D2 stays active and nobody asks about it.
func TestR_pa_156_ANewVersionThatWaitsToReplaceAnOpenEntryIsNoCopy(t *testing.T) {
	for status, want := range map[string]string{"active": "EF-D1", "archived": "CD-D1, EF-D1"} {
		t.Run(status, func(t *testing.T) {
			w, cd := rlWorld(t)
			w.imported(cd, 2, status, "another old text")
			w.exec(cd, "UPDATE entries SET id = 'CD-D2', project_id = 3 WHERE num = 2")
			w.exec(cd, `INSERT INTO links (from_id, to_id, type, created_at, source)
				VALUES ('CD-D1', 'CD-D2', 'replaces', 'then', ?)`, waitingLink)
			w.copyOf(w.addEF(), "EF", 4, "proposed", rlText)
			q := rlNext(t, w.rlReview("Important"))
			if q == nil || !strings.HasSuffix(q.Text, ") Also replaces: "+want+" [q:"+q.Tag+"]") {
				t.Fatal(q)
			}
		})
	}
}

// The copy says the opposite, and its project is the primary one of the chat, so
// the move reads its file (4.6).
func TestR_pa_156_TheOppositeRuleIsNoCopy(t *testing.T) {
	w := newSeamWorld(t)
	cd := w.addCD()
	w.imported(w.ab, 5, "proposed", rlText)
	w.copyOf(cd, "CD", 3, "active", "push to the main branch")
	if got := w.rlReview("Important"); got["status"] != "applied" || got["next_ask"] != nil {
		t.Fatal(got)
	}
	if s := w.old(cd, "CD-D1"); s != "active|" {
		t.Fatal(s)
	}
}

// The file of the reviewed entry refuses its write, as a kill after the first one.
func TestR_pa_156_TheNextWriteAfter30sFinishesAStoppedMerge(t *testing.T) {
	w, cd := rlWorld(t)
	q := rlNext(t, w.rlReview("Important"))
	w.exec(w.ab, "CREATE TRIGGER boom BEFORE UPDATE ON entries BEGIN SELECT RAISE(ABORT, 'boom'); END")
	var options []any
	for _, l := range q.Options {
		options = append(options, map[string]any{"label": l})
	}
	w.assistant(map[string]any{"type": "tool_use", "id": "toolu_k", "name": "AskUserQuestion", "input": map[string]any{
		"questions": []any{map[string]any{"question": q.Text, "header": "Plot Armor", "options": options}}}})
	w.input("popup:toolu_k:0", "popup", "All projects", `["All projects"]`, 0)
	var out, errs strings.Builder
	code := Run([]string{"answer", q.ID, "--choice", "All projects", "--quote", "All projects"}, &out, &errs)
	if code == 0 || w.old(w.ab, reviewID) != "active|" || w.old(cd, "CD-D1") != "proposed|" {
		t.Fatal(code, out.String(), errs.String())
	}
	w.exec(w.ab, "DROP TRIGGER boom")
	t.Setenv("PA_NOW", "2026-12-02T10:00:31Z")
	w.answer("Q1", "Save", "Save") // any write command; its own result does not matter
	if a, b := w.old(w.ab, reviewID), w.old(cd, "CD-D1"); a != "archived|ALL-D5" || b != "archived|ALL-D5" {
		t.Fatal(a, b)
	}
	if s := w.count(w.common, "SELECT count(*) AS v FROM consumed WHERE state = 'claimed'"); s != "0" {
		t.Fatal(s)
	}
}
