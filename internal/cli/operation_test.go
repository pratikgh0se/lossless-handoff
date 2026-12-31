package cli

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	opName = "migrate rollback 2 ledgers 7 lines"
	opText = "add 7 lines to 2 ledgers."
)

// opApp is the app of one command run, as Run makes it.
func opApp(t *testing.T, w *capWorld, out io.Writer) *app {
	t.Helper()
	now, _ := paths.Now(w.home)
	logEvent := newLogger(w.home, now, io.Discard)
	files, err := store.Files(w.home, logEvent)
	if err != nil {
		t.Fatal(err)
	}
	return &app{home: w.home, now: now, files: files, stdout: out, logEvent: logEvent}
}

func (w *capWorld) askOp(op, text string) (id, shown string) {
	w.t.Helper()
	var out strings.Builder
	if err := opApp(w.t, w, &out).askOperation(op, text); err != nil {
		w.t.Fatal(err)
	}
	var got struct {
		Status string
		Ask    question
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil || got.Status != "asked" || !got.Ask.Strict ||
		!slices.Equal(got.Ask.Options, []string{"Proceed", "Do not proceed"}) {
		w.t.Fatal(out.String(), err)
	}
	return got.Ask.ID, got.Ask.Text
}

func (w *capWorld) popOp(id, text, label string) map[string]any {
	w.t.Helper()
	w.pick(text, []string{"Proceed", "Do not proceed"}, label)
	return w.answer(id, label, label)
}

// confirm runs the check of --confirm and reports a permitted run.
func (w *capWorld) confirm(id, op string) bool {
	w.t.Helper()
	var out strings.Builder
	err := opApp(w.t, w, &out).confirmOperation(id, op)
	if err == nil && out.Len() == 0 {
		return true
	}
	if !errors.Is(err, errRefused) || !strings.Contains(out.String(), `"reason":"op_not_confirmed"`) {
		w.t.Fatal(out.String(), err)
	}
	return false
}

func (w *capWorld) opLines() (out []string) {
	w.t.Helper()
	data, err := os.ReadFile(filepath.Join(w.home, "logs", "events.jsonl"))
	if err != nil {
		w.t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		var l map[string]any
		if json.Unmarshal([]byte(line), &l) == nil && l["ev"] == "operation" {
			out = append(out, l["question_id"].(string)+" "+l["op"].(string)+" "+l["result"].(string))
		}
	}
	return out
}

func TestR_pa_38_OneAnswerPermitsOneRun(t *testing.T) {
	w := newLinkWorld(t)
	id, text := w.askOp(opName, opText)
	if !strings.Contains(text, opText) {
		t.Fatal("the question does not name the operation: " + text)
	}
	if got := w.popOp(id, text, "Proceed"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if !w.confirm(id, opName) {
		t.Fatal("first run refused")
	}
	if w.confirm(id, opName) {
		t.Fatal("second run permitted")
	}
	got := w.column("SELECT source_id || ' ' || command || ' ' || target || ' ' || state AS v FROM consumed WHERE command = 'op'")
	if got != "popup:toolu_1:0 op "+opName+" done" {
		t.Fatal(got)
	}
}

func TestR_pa_38_OfTwoRunsAtOnceOneGoesOn(t *testing.T) {
	w := newLinkWorld(t)
	id, text := w.askOp(opName, opText)
	w.popOp(id, text, "Proceed")
	apps := []*app{opApp(t, w, io.Discard), opApp(t, w, io.Discard), opApp(t, w, io.Discard), opApp(t, w, io.Discard)}
	start, runs := make(chan struct{}), make(chan bool, len(apps))
	var wg sync.WaitGroup
	for _, a := range apps {
		wg.Go(func() {
			<-start
			ok, err := a.consumeOperation(id, opName)
			if err != nil {
				t.Error(err)
			}
			runs <- ok
		})
	}
	close(start)
	wg.Wait()
	permitted := 0
	for range apps {
		if <-runs {
			permitted++
		}
	}
	if permitted != 1 {
		t.Fatalf("%d runs permitted", permitted)
	}
}

func TestR_pa_149_TheQuestionOfAChat(t *testing.T) {
	w := newLinkWorld(t)
	id, text := w.askOp(opName, opText)
	row := w.column(`SELECT chain || '|' || reasons || '|' || op || '|' || strict || '|' || options || '|' || text || '|' ||
		(entry_id IS NULL) AS v FROM questions`)
	tag := w.column("SELECT tag AS v FROM questions")
	want := `c1|["operation"]|` + opName + `|1|["Proceed","Do not proceed"]|Plot Armor: ` + opText + ` Proceed? [q:` + tag + `]|1`
	if row != want || text != "Plot Armor: "+opText+" Proceed? [q:"+tag+"]" {
		t.Fatal(row, text)
	}
	if again, _ := w.askOp(opName, opText); again != id {
		t.Fatal("a second ask made a new question")
	}
	if other, _ := w.askOp("migrate rollback 2 ledgers 8 lines", "add 8 lines to 2 ledgers."); other == id {
		t.Fatal("a changed operation gave the old question")
	}
	if other, shown := w.askOp(opName, "another text."); other == id || !strings.Contains(shown, "another text.") {
		t.Fatal("a changed text gave the old question", shown)
	}
}

// sees reports that the chat of chain sees the question id.
func (w *capWorld) sees(chain, id string) bool {
	w.t.Helper()
	a := opApp(w.t, w, io.Discard)
	projects, err := a.scopeOf(chain)
	if err != nil {
		w.t.Fatal(err)
	}
	rows, err := a.visibleQuestions(chain, true, projects)
	if err != nil {
		w.t.Fatal(err)
	}
	return slices.ContainsFunc(rows, func(r map[string]any) bool { return r["id"] == id })
}

func TestR_pa_149_WhoSeesTheQuestion(t *testing.T) {
	w := newLinkWorld(t)
	id, _ := w.askOp(opName, opText)
	w.noPrimary()
	sqlRun(t, w.common, "INSERT INTO chains (chain, created_at) VALUES ('c2', 'then')")
	if !w.sees("c1", id) || w.sees("c2", id) {
		t.Fatal("only the chat of a live chain sees it")
	}
	sqlRun(t, w.common, "UPDATE sessions SET ended_at = 'now' WHERE sid = 's1'")
	if !w.sees("c2", id) {
		t.Fatal("a dead chain hides it")
	}
}

func TestR_pa_149_ACommandOutsideAChat(t *testing.T) {
	w := newLinkWorld(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	id, _ := w.askOp(opName, opText)
	if got := w.column("SELECT COUNT(*) AS v FROM questions WHERE chain IS NULL"); got != "1" {
		t.Fatal(got)
	}
	if again, _ := w.askOp(opName, opText); again != id {
		t.Fatal("a second ask made a new question")
	}
	if !w.sees("c1", id) || !w.sees("c2", id) {
		t.Fatal("each chat sees a question with no chain")
	}
}

func TestR_pa_149_OnlyAPopupAppliesProceed(t *testing.T) {
	w := newLinkWorld(t)
	id, text := w.askOp(opName, opText)
	w.say(text)
	w.typed(1, "Proceed", 0)
	if got := w.answer(id, "Proceed", "Proceed"); got["reason"] != "question_not_shown" {
		t.Fatal(got)
	}
	if w.confirm(id, opName) {
		t.Fatal("a typed answer permitted a run")
	}
}

func TestR_pa_149_OtherWordsOfThePopup(t *testing.T) {
	for words, choice := range map[string]string{"Proceed": "Proceed", "no, do not proceed": "Do not proceed"} {
		t.Run(choice, func(t *testing.T) {
			w := newLinkWorld(t)
			id, text := w.askOp(opName, opText)
			w.pick(text, []string{"Proceed", "Do not proceed"}, choice)
			sqlRun(t, w.common, "UPDATE owner_inputs SET words = ?, labels = ''", words)
			if got := w.answer(id, choice, words); got["status"] != "applied" {
				t.Fatal(got)
			}
		})
	}
}

func TestR_pa_150_RefusedWithoutAnAppliedProceed(t *testing.T) {
	w := newLinkWorld(t)
	id, text := w.askOp(opName, opText)
	if w.confirm("nothing", opName) || w.confirm(id, opName) {
		t.Fatal("a pending question permitted a run")
	}
	w.popOp(id, text, "Do not proceed")
	if w.confirm(id, opName) {
		t.Fatal("Do not proceed permitted a run")
	}
	want := []string{id + " " + opName + " asked", "nothing " + opName + " refused", id + " " + opName + " refused",
		id + " " + opName + " refused"}
	if got := w.opLines(); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestR_pa_150_TheSameOperationLessThan30MinutesOld(t *testing.T) {
	w := newLinkWorld(t)
	id, text := w.askOp(opName, opText)
	w.popOp(id, text, "Proceed") // at 10:00:00
	for now, op := range map[string]string{
		"2026-12-02T10:30:00Z": opName, // 30 minutes old
		"2026-12-02T09:59:59Z": opName, // an answer of the future
		"2026-12-02T10:01:00Z": "migrate rollback 2 ledgers 8 lines",
	} {
		t.Setenv("PA_NOW", now)
		if w.confirm(id, op) {
			t.Fatal("permitted", now, op)
		}
	}
	t.Setenv("PA_NOW", "2026-12-02T10:29:59.999Z")
	if !w.confirm(id, opName) {
		t.Fatal("refused inside 30 minutes")
	}
	if got := w.opLines(); got[len(got)-1] != id+" "+opName+" run" {
		t.Fatal(got)
	}
}

// The program can use an old pick much later: the 30 minutes count from the pick.
func TestR_pa_150_AnOldPickThatIsUsedLate(t *testing.T) {
	w := newLinkWorld(t)
	id, text := w.askOp(opName, opText)
	w.popOp(id, text, "Proceed")
	sqlRun(t, w.common, "UPDATE owner_inputs SET ts = '2026-12-02T09:30:00.000Z' WHERE kind = 'popup'")
	if w.confirm(id, opName) {
		t.Fatal("an old pick permitted a run")
	}
}
