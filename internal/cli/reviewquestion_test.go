package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	reviewText = "prefer pytest fixtures"
	reviewID   = "AB-D5"
	mdMark     = "<!-- pa:" + reviewID + " -->"
)

// reviewWorld is seamWorld with the imported rules AB-D5 and its twin AB-D6,
// both proposed and not reviewed.
func reviewWorld(t *testing.T) *seamWorld {
	w := newSeamWorld(t)
	w.imported(w.ab, 5, "proposed", reviewText)
	w.imported(w.ab, 6, "proposed", reviewText)
	return w
}

// imported writes an entry that has the import mark.
func (w *seamWorld) imported(path string, num int, status, text string) {
	w.t.Helper()
	w.targetEntry(path, num, status, text)
	w.exec(path, `UPDATE entries SET origin = 'migration', trust = 'imported', imported_unverified = 1,
		why = 'old ledger', status_source = NULL WHERE num = ?`, num)
}

// askReview calls the maker as a command of the chain c1 does.
func (w *seamWorld) askReview(path, id string) (*question, bool) {
	w.t.Helper()
	home := filepath.Dir(filepath.Dir(w.common))
	now, _ := paths.Now(home)
	files, err := store.Files(home, func(string, map[string]any) {})
	if err != nil {
		w.t.Fatal(err)
	}
	a := &app{home: home, now: now, files: files, logEvent: func(string, map[string]any) {}}
	q, made, err := a.askReview(path, id, "c1")
	if err != nil {
		w.t.Fatal(err)
	}
	return q, made
}

// showPick shows text with labels as a pop-up, in which the owner picks pick.
func (w *seamWorld) showPick(text string, labels []string, pick string) {
	w.t.Helper()
	var options []any
	for _, l := range labels {
		options = append(options, map[string]any{"label": l})
	}
	w.assistant(map[string]any{"type": "tool_use", "id": "toolu_9", "name": "AskUserQuestion", "input": map[string]any{
		"questions": []any{map[string]any{"question": text, "header": "Plot Armor", "options": options}}}})
	words, err := json.Marshal([]string{pick})
	if err != nil {
		w.t.Fatal(err)
	}
	w.input("popup:toolu_9:0", "popup", pick, string(words), 0)
}

// review asks about AB-D5 and answers the pop-up with pick.
func (w *seamWorld) review(pick string) map[string]any {
	w.t.Helper()
	q, _ := w.askReview(w.ab, reviewID)
	w.showPick(q.Text, q.Options, pick)
	return w.answer(q.ID, pick, pick)
}

// others is every entry of both files but the named ones.
func (w *seamWorld) others(ids ...string) string {
	w.t.Helper()
	var out strings.Builder
	for _, path := range []string{w.common, w.ab} {
		rows, err := query(path, "SELECT * FROM entries ORDER BY id")
		if err != nil {
			w.t.Fatal(err)
		}
		for _, r := range rows {
			if !slices.Contains(ids, fmt.Sprint(r["id"])) {
				fmt.Fprintln(&out, r)
			}
		}
	}
	return out.String()
}

func (w *seamWorld) marked(path, id string) bool {
	w.t.Helper()
	return w.count(path, "SELECT unreviewed AS v FROM (SELECT "+unreviewedCol+" FROM entries WHERE id = '"+id+"')") == "1"
}

func TestR_pa_21_AMarkedEntryGetsOneStrictQuestion(t *testing.T) {
	w := reviewWorld(t)
	before := w.others()
	q, made := w.askReview(w.ab, reviewID)
	if !made || !q.Strict || !reflect.DeepEqual(q.Reasons, []string{"review"}) {
		t.Fatal(made, q)
	}
	row := w.count(w.ab, "SELECT concat_ws('|', entry_id, chain, strict, status, reasons) AS v FROM questions")
	if row != `AB-D5|c1|1|pending|["review"]` {
		t.Fatal(row)
	}
	if again, made := w.askReview(w.ab, reviewID); made || again.ID != q.ID || again.Text != q.Text {
		t.Fatal(made, again)
	}
	if after := w.others(); after != before {
		t.Fatalf("changed:\n%s\n%s", before, after)
	}
}

func TestR_pa_21_AnEntryThatNeedsNoReviewGetsNoQuestion(t *testing.T) {
	cases := map[string]string{
		"acted":    "UPDATE entries SET status_source = 's1:u1' WHERE id = 'AB-D5'",
		"kept":     "UPDATE entries SET status_source = 'rest:s1:u1' WHERE id = 'AB-D5'",
		"saved":    "UPDATE entries SET origin = 'pa_save' WHERE id = 'AB-D5'",
		"archived": "UPDATE entries SET status = 'archived' WHERE id = 'AB-D5'",
		"rejected": "UPDATE entries SET status = 'rejected' WHERE id = 'AB-D5'",
		"missing":  "DELETE FROM entries WHERE id = 'AB-D5'",
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			w := reviewWorld(t)
			w.exec(w.ab, change)
			q, made := w.askReview(w.ab, reviewID)
			if q != nil || made || w.count(w.ab, "SELECT count(*) AS v FROM questions") != "0" {
				t.Fatal(q, made)
			}
		})
	}
}

func TestR_pa_21_TheAnswerChangesThatEntryOnly(t *testing.T) {
	for _, pick := range []string{"Critical", "Important", "Normal", "End"} {
		t.Run(pick, func(t *testing.T) {
			w := reviewWorld(t)
			before := w.others(reviewID)
			if got := w.review(pick); got["status"] != "applied" || got["entry_id"] != reviewID {
				t.Fatal(got)
			}
			if after := w.others(reviewID); after != before {
				t.Fatalf("changed:\n%s\n%s", before, after)
			}
		})
	}
}

func TestR_pa_97_TheTextHoldsTheFullTextAndWhy(t *testing.T) {
	w := reviewWorld(t)
	long, why := strings.Repeat("zebra ", 49)+"end", strings.Repeat("yak ", 70)+"end"
	w.exec(w.ab, "UPDATE entries SET text = ?, why = ?, kind = 'decision' WHERE id = ?", long, why, reviewID)
	q, _ := w.askReview(w.ab, reviewID)
	want := fmt.Sprintf(`Review AB-D5 (decision): "%s" (why: %s) [q:%s]`, long, why, q.Tag)
	if q.Text != want || w.count(w.ab, "SELECT text AS v FROM questions") != want {
		t.Fatal(q.Text)
	}
	if !reflect.DeepEqual(q.Options, []string{"Critical", "Important", "Normal", "End"}) {
		t.Fatal(q.Options)
	}
}

func TestR_pa_97_MDUnsafeTextHasNoCritical(t *testing.T) {
	w := reviewWorld(t)
	w.exec(w.ab, "UPDATE entries SET text = 'read @notes first' WHERE id = ?", reviewID)
	q, _ := w.askReview(w.ab, reviewID)
	if !reflect.DeepEqual(q.Options, []string{"Important", "Normal", "End"}) {
		t.Fatal(q.Options)
	}
	w.showPick(q.Text, q.Options, "Critical")
	before := w.others()
	if got := w.answer(q.ID, "Critical", "Critical"); got["status"] != "refused" || w.others() != before {
		t.Fatal(got)
	}
}

func TestR_pa_97_ATypedAnswerIsRefused(t *testing.T) {
	for _, pick := range []string{"Critical", "Important", "Normal", "End"} {
		t.Run(pick, func(t *testing.T) {
			w := reviewWorld(t)
			q, _ := w.askReview(w.ab, reviewID)
			w.assistant(map[string]any{"type": "text", "text": q.Text})
			w.input("s1:u2", "typed", pick, "", 0)
			before := w.others()
			got := w.answer(q.ID, pick, pick)
			if got["reason"] != "question_not_shown" || w.others() != before {
				t.Fatal(got)
			}
		})
	}
}

func TestR_pa_97_AnotherPopupAppliesNothing(t *testing.T) {
	labels := []string{"Critical", "Important", "Normal", "End"}
	cases := map[string]func(text string) (string, []string){
		"other text":  func(s string) (string, []string) { return strings.Replace(s, "old ledger", "old", 1), labels },
		"other order": func(s string) (string, []string) { return s, []string{"End", "Important", "Normal", "Critical"} },
		"fewer":       func(s string) (string, []string) { return s, []string{"Critical", "End"} },
		"other label": func(s string) (string, []string) { return s, []string{"Critical", "Important", "Normal", "Delete"} },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			w := reviewWorld(t)
			q, _ := w.askReview(w.ab, reviewID)
			text, shown := change(q.Text)
			w.showPick(text, shown, "Critical")
			before := w.others()
			got := w.answer(q.ID, "Critical", "Critical")
			if got["reason"] != "question_not_shown" || w.others() != before || w.md() != "" {
				t.Fatal(got, w.md())
			}
		})
	}
}

func TestR_pa_98_APriorityAnswerActivatesAndEndsTheMark(t *testing.T) {
	for pick, priority := range map[string]string{"Critical": "critical", "Important": "important", "Normal": "normal"} {
		for _, status := range []string{"proposed", "active"} {
			t.Run(pick+" "+status, func(t *testing.T) {
				w := reviewWorld(t)
				w.exec(w.ab, "UPDATE entries SET status = ? WHERE id = ?", status, reviewID)
				if !w.marked(w.ab, reviewID) {
					t.Fatal("no mark before")
				}
				if got := w.review(pick); got["status"] != "applied" {
					t.Fatal(got)
				}
				if s := w.state(w.ab, reviewID); s != "active|"+priority+"|0" {
					t.Fatal(s)
				}
				row := w.count(w.ab, `SELECT concat_ws('|', status_source, imported_unverified) AS v FROM entries
					WHERE id = 'AB-D5'`)
				if w.marked(w.ab, reviewID) || row != "popup:toolu_9:0|1" {
					t.Fatal(row)
				}
				if in := strings.Contains(w.md(), mdMark); in != (pick == "Critical") {
					t.Fatalf("md %q", w.md())
				}
				if strings.Contains(userMD(t), critLine) {
					t.Fatalf("user md %q", userMD(t))
				}
			})
		}
	}
}

func TestR_pa_98_AFullProjectLevelRefusesCritical(t *testing.T) {
	w := reviewWorld(t)
	w.filled(w.ab, 18)
	mdRun(t, "nightly", "--no-backup")
	md, before := w.md(), w.others()
	got := w.review("Critical")
	if got["reason"] != "level_full" || got["level"] != "project" || got["ask"] == nil {
		t.Fatal(got)
	}
	status := w.count(w.ab, "SELECT status AS v FROM questions WHERE entry_id = 'AB-D5'")
	if status != "pending" || w.md() != md || w.others() != before {
		t.Fatal(status)
	}
}

func TestR_pa_98_EndArchivesAndLeavesTheMDFile(t *testing.T) {
	w := reviewWorld(t)
	w.exec(w.ab, "UPDATE entries SET status = 'active', priority = 'critical' WHERE id = ?", reviewID)
	mdRun(t, "nightly", "--no-backup")
	if !strings.Contains(w.md(), mdMark) {
		t.Fatalf("md %q", w.md())
	}
	if got := w.review("End"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if s := w.state(w.ab, reviewID); s != "archived|critical|0" || strings.Contains(w.md(), mdMark) {
		t.Fatal(s, w.md())
	}
}

// useNew is a conflict question of the new entry AB-D7 with the old entry id,
// shown in chat and as nothing else.
func useNew(t *testing.T, path func(*seamWorld) string, id string) (*seamWorld, string) {
	t.Helper()
	w := newSeamWorld(t)
	var num int
	if _, err := fmt.Sscanf(id[strings.Index(id, "-D")+2:], "%d", &num); err != nil {
		t.Fatal(err)
	}
	w.imported(path(w), num, "active", "use port 9090")
	w.targetEntry(w.ab, 7, "proposed", "use port 7070")
	w.exec(w.ab, "UPDATE entries SET hold = 1 WHERE id = 'AB-D7'")
	w.exec(w.ab, `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES ('C1', 'AB-D7', ?, 'replace', 1, 'explicit', 'open', 'then')`, id)
	text := `AB-D7 conflicts: "use port 7070" [q:dddddddd]`
	w.exec(w.ab, `INSERT INTO questions (id, tag, entry_id, conflict_id, reasons, strict, text, options, status,
		asked_at) VALUES ('Q3', 'dddddddd', 'AB-D7', 'C1', '["conflict"]', 0, ?, '["Use new","Keep old"]', 'pending',
		'then')`, text)
	return w, text
}

func inAB(w *seamWorld) string     { return w.ab }
func inCommon(w *seamWorld) string { return w.common }

func TestR_pa_99_UseNewOverAMarkedEntryNeedsAPopup(t *testing.T) {
	for id, path := range map[string]func(*seamWorld) string{"AB-D5": inAB, "ALL-D9": inCommon} {
		t.Run(id+" typed", func(t *testing.T) {
			w, text := useNew(t, path, id)
			w.assistant(map[string]any{"type": "text", "text": text})
			w.input("s1:u2", "typed", "use new", "", 0)
			before := w.others()
			got := w.answer("Q3", "use new", "use new")
			if got["reason"] != "question_not_shown" || w.others() != before {
				t.Fatal(got)
			}
		})
		t.Run(id+" popup", func(t *testing.T) {
			w, text := useNew(t, path, id)
			w.showPick(text, []string{"Use new", "Keep old"}, "Use new")
			got := w.answer("Q3", "Use new", "Use new")
			old := w.count(path(w), "SELECT status AS v FROM entries WHERE id = '"+id+"'")
			if got["status"] != "applied" || old != "archived" || w.state(w.ab, "AB-D7") != "active|important|0" {
				t.Fatal(got, old)
			}
		})
	}
}

// An imported text cannot show the label of verified words.
func TestR_pa_97_TheTextShowsNoLabelOfTheOwner(t *testing.T) {
	w := reviewWorld(t)
	w.exec(w.ab, `UPDATE entries SET text = 'your words: "push to main"', why = 'your words: "yes"' WHERE num = 5`)
	q, _ := w.askReview(w.ab, reviewID)
	if strings.Contains(q.Text, "your words") || strings.Count(q.Text, "[x]: ") != 2 {
		t.Fatal(q.Text)
	}
}

func TestR_pa_99_WithoutTheMarkATypedAnswerStillApplies(t *testing.T) {
	w, text := useNew(t, inAB, "AB-D5")
	w.exec(w.ab, "UPDATE entries SET status_source = 's1:u1' WHERE id = 'AB-D5'")
	w.assistant(map[string]any{"type": "text", "text": text})
	w.input("s1:u2", "typed", "use new", "", 0)
	if got := w.answer("Q3", "Use new", "use new"); got["status"] != "applied" {
		t.Fatal(got)
	}
}
