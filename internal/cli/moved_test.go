package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const seamConflict = "AB-D5 conflicts with AB-D7. New: \"use two spaces\" [q:cccccccc]"

// movedOld marks the entry id of the file at path as moved to the entry to.
func (w *seamWorld) movedOld(path, id, to string) {
	w.t.Helper()
	w.exec(path, "UPDATE entries SET status = 'archived', hold = 0, moved_to = ? WHERE id = ?", to, id)
}

// movedConflict is seamWorld with a conflict question Q9 about AB-D5, whose old
// entry ALL-D3 moved to copyID, which has the status given.
func movedConflict(t *testing.T, copyID, status string) (w *seamWorld, copyPath string) {
	w = newSeamWorld(t)
	w.exec(w.common, "UPDATE questions SET status = 'answered' WHERE entry_id = 'ALL-D3'")
	copyPath = w.ab
	var num int
	if _, err := fmt.Sscanf(copyID, "AB-D%d", &num); err != nil {
		copyPath = w.common
		if _, err := fmt.Sscanf(copyID, "ALL-D%d", &num); err != nil {
			t.Fatal(err)
		}
	}
	w.targetEntry(copyPath, num, status, "use tabs")
	w.movedOld(w.common, "ALL-D3", copyID)
	w.targetEntry(w.ab, 5, "proposed", "use two spaces")
	w.exec(w.ab, `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES ('C1', 'AB-D5', 'ALL-D3', 'contradiction', 1, 'polarity', 'open', 'then')`)
	w.exec(w.ab, `INSERT INTO questions (id, tag, entry_id, conflict_id, reasons, strict, text, options, status, asked_at)
		VALUES ('Q9', 'cccccccc', 'AB-D5', 'C1', '["conflict"]', 0, ?, '["Use new","Keep old","Keep both"]', 'pending',
		'then')`, seamConflict)
	w.assistant(map[string]any{"type": "text", "text": seamConflict + " use two spaces"})
	w.input("prompt:use", "typed", "use new", "", 0)
	return w, copyPath
}

func run(args ...string) (string, int) {
	var out, errs strings.Builder
	code := Run(args, &out, &errs)
	return out.String() + errs.String(), code
}

func TestR_pa_71_UseNewArchivesTheMovedCopy(t *testing.T) {
	for _, c := range []struct{ copyID, status, want string }{
		{"AB-D7", "active", "archived"},
		{"AB-D7", "proposed", "rejected"},
		{"ALL-D8", "active", "archived"}, // another file than the question
	} {
		t.Run(c.copyID+" "+c.status, func(t *testing.T) {
			w, path := movedConflict(t, c.copyID, c.status)
			if out, code := run("ask", "Q9"); code != 0 || !strings.Contains(out, "cccccccc") {
				t.Fatal(code, out)
			}
			got := w.answer("Q9", "Use new", "use new")
			if got["status"] != "applied" || got["new_id"] != nil {
				t.Fatal(got)
			}
			old := w.count(path, "SELECT status AS v FROM entries WHERE id = '"+c.copyID+"'")
			conflict := w.count(w.ab, "SELECT status AS v FROM conflicts WHERE id = 'C1'")
			link := w.count(w.ab, "SELECT to_id AS v FROM links WHERE from_id = 'AB-D5'")
			if old != c.want || conflict != "use_new" || link != c.copyID {
				t.Fatal(old, conflict, link)
			}
		})
	}
}

func TestR_pa_71_ACopyThatEndedClosesTheQuestion(t *testing.T) {
	w, _ := movedConflict(t, "ALL-D8", "archived")
	out, _ := run("ask", "Q9")
	if !strings.Contains(out, "question_closed") {
		t.Fatal(out)
	}
	if got := w.count(w.ab, "SELECT status AS v FROM questions WHERE id = 'Q9'"); got != "pending" {
		t.Fatal("a read wrote", got)
	}
	w.answer("Q2", "Save for all projects", "never said") // a write command
	row := w.count(w.ab, `SELECT q.status || '|' || c.status || '|' || (q.answered_at IS NOT NULL) AS v
		FROM questions q JOIN conflicts c ON c.id = q.conflict_id WHERE q.id = 'Q9'`)
	if row != "moot|moot|1" {
		t.Fatal(row)
	}
}

func TestR_pa_71_ALiveCopyKeepsTheQuestion(t *testing.T) {
	w, _ := movedConflict(t, "AB-D7", "active")
	w.answer("Q2", "Save for all projects", "never said")
	row := w.count(w.ab, `SELECT q.status || '|' || c.status AS v FROM questions q
		JOIN conflicts c ON c.id = q.conflict_id WHERE q.id = 'Q9'`)
	if row != "pending|open" {
		t.Fatal(row)
	}
}

// A "Use new" that stopped after the file of its question: the old entry must not
// move before recovery finishes it.
func TestR_pa_71_AStoppedUseNewKeepsTheOldEntry(t *testing.T) {
	w := moveWorld(t)
	w.targetEntry(w.ab, 5, "active", "use two spaces")
	w.exec(w.ab, `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at, close_source)
		VALUES ('C1', 'AB-D5', 'ALL-D4', 'replace', 1, 'explicit', 'use_new', 'then', 'prompt:use')`)
	w.exec(w.common, `INSERT INTO consumed (source_id, command, target, ts, state, claim)
		VALUES ('prompt:use', 'answer', '*', '2026-12-02T10:00:00.000Z', 'claimed', 'X')`)
	t.Setenv("PA_NOW", "2026-12-02T10:00:10Z")
	if got := w.move(); got["reason"] != "question_closed" {
		t.Fatal(got)
	}
}

func TestR_pa_71_UseNewWaitsForAStoppedMoveOfTheOldEntry(t *testing.T) {
	w, _ := movedConflict(t, "AB-D7", "active")
	// The move of the copy to the common file stopped after its first write.
	w.targetEntry(w.common, 8, "active", "use tabs")
	w.exec(w.common, `INSERT INTO links (from_id, to_id, type, created_at, source)
		VALUES ('ALL-D8', 'AB-D7', 'replaces', 'then', 'move:Y')`)
	w.exec(w.common, `INSERT INTO consumed (source_id, command, target, ts, state, claim)
		VALUES ('prompt:move', 'answer', '*', '2026-12-02T10:00:00.000Z', 'claimed', 'Y')`)
	t.Setenv("PA_NOW", "2026-12-02T10:00:10Z")
	if got := w.answer("Q9", "Use new", "use new"); got["reason"] != "question_closed" {
		t.Fatal(got)
	}
}

func TestR_pa_9_AnAnswerThatNamesTheOldIDUsesTheCopy(t *testing.T) {
	w := newSeamWorld(t)
	w.targetEntry(w.ab, 7, "proposed", "use tabs")
	w.movedOld(w.common, "ALL-D3", "AB-D7")
	w.exec(w.ab, `INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at)
		VALUES ('Q9', 'cccccccc', 'AB-D7', '["flag"]', 0, 'Save AB-D7? "use tabs" [q:cccccccc]', '["Save","Do not save"]',
		'pending', 'then')`)
	w.assistant(map[string]any{"type": "text", "text": "Save AB-D7? \"use tabs\" [q:cccccccc]"})
	w.input("prompt:yes", "typed", "yes save it", "", 0)
	got := w.answer("ALL-D3", "Save", "yes save it")
	if got["status"] != "applied" || got["entry_id"] != "AB-D7" {
		t.Fatal(got)
	}
}

func TestR_pa_9_ADeferredQuestionNamesTheCopy(t *testing.T) {
	w, _ := movedConflict(t, "ALL-D8", "active")
	a := &app{home: strings.TrimSuffix(w.common, "/stores/common.db"), files: []string{w.ab, w.common}}
	db, err := store.OpenRead(w.ab)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c, err := a.openConflict(db, "AB-D5")
	if err != nil || c == nil || c.With != "ALL-D8" || c.OldText != "use tabs" {
		t.Fatal(c, err)
	}
}

func TestR_pa_70_ShowPrintsTheOldAndTheNewID(t *testing.T) {
	w := newSeamWorld(t)
	w.targetEntry(w.ab, 7, "proposed", "use tabs")
	w.movedOld(w.common, "ALL-D3", "AB-D7")
	if out, _ := run("show", "ALL-D3"); !strings.Contains(out, "\nid: ALL-D3\n") { // none: the old entry
		t.Fatal(out)
	}
	first := func(id string) string {
		out, code := run("show", id)
		if code != 0 {
			t.Fatal(out)
		}
		line, _, _ := strings.Cut(out, "\n")
		return line
	}
	if got := first("ALL-D3"); got != "ALL-D3 -> AB-D7" { // no active successor yet
		t.Fatal(got)
	}
	w.targetEntry(w.common, 8, "active", "use tabs")
	w.movedOld(w.ab, "AB-D7", "ALL-D8")
	if got := first("ALL-D3"); got != "ALL-D3 -> ALL-D8" {
		t.Fatal(got)
	}
	// The fields are those of the newest active successor.
	if out, _ := run("show", "ALL-D3"); !strings.Contains(out, "\nid: ALL-D8\n") || !strings.Contains(out, "\nstatus: active\n") {
		t.Fatal(out)
	}
	if got := first("ALL-D4"); strings.Contains(got, "->") {
		t.Fatal(got)
	}
	out, _ := run("show", "ALL-D3", "--json")
	var entry map[string]any
	if err := json.Unmarshal([]byte(out), &entry); err != nil || entry["resolved_to"] != "ALL-D8" {
		t.Fatal(out, err)
	}
}

func TestR_pa_70_ALoopShowsTheEntryAndLogsAnError(t *testing.T) {
	w := newSeamWorld(t)
	w.targetEntry(w.ab, 7, "active", "use tabs")
	w.movedOld(w.common, "ALL-D3", "AB-D7")
	w.movedOld(w.ab, "AB-D7", "ALL-D3")
	out, code := run("show", "ALL-D3")
	if code != 0 || strings.Contains(out, "->") || !strings.Contains(out, "\nid: ALL-D3\n") {
		t.Fatal(code, out)
	}
	log, err := os.ReadFile(filepath.Join(os.Getenv("PA_HOME"), "logs", "events.jsonl"))
	if err != nil || !strings.Contains(string(log), "successor loop") {
		t.Fatal(err, string(log))
	}
}

func TestR_pa_70_AtMostTenHops(t *testing.T) {
	w := newSeamWorld(t)
	for n := 10; n <= 22; n++ {
		w.targetEntry(w.ab, n, "active", "use tabs")
		if n > 10 {
			w.movedOld(w.ab, fmt.Sprint("AB-D", n-1), fmt.Sprint("AB-D", n))
		}
	}
	out, _ := run("show", "AB-D10")
	if line, _, _ := strings.Cut(out, "\n"); line != "AB-D10 -> AB-D20" {
		t.Fatal(out)
	}
}

func TestR_pa_181_OnlyAMoveHasANewID(t *testing.T) {
	w := moveWorld(t)
	got := w.move()
	if got["entry_id"] != "ALL-D4" || got["new_id"] != w.movedID() {
		t.Fatal(got)
	}
	w.assistant(map[string]any{"type": "text", "text": seamFlag})
	w.input("prompt:yes", "typed", "yes save it", "", 0)
	got = w.answer("Q1", "Save", "yes save it")
	if _, has := got["new_id"]; has || got["status"] != "applied" {
		t.Fatal(got)
	}
}

// popup stores the row that the hook makes of a pop-up answer.
func (w *seamWorld) popup(answer string) string {
	w.t.Helper()
	var asked owner.Asked
	data := fmt.Sprintf(`{"questions":[{"question":%q,"options":[{"label":"Save"},{"label":"Do not save"}]}],
		"answers":{%q:%q}}`, seamFlag, seamFlag, answer)
	if err := json.Unmarshal([]byte(data), &asked); err != nil {
		w.t.Fatal(err)
	}
	r := owner.Popup("s1", "c1", "toolu_9", asked, time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))[0]
	w.assistant(map[string]any{"type": "tool_use", "id": "toolu_9", "name": "AskUserQuestion", "input": asked})
	words := r.Payload["words"].(string)
	w.input("popup:toolu_9:0", "popup", words, r.Payload["labels"].(string), r.Payload["paste_suspect"].(int))
	return words
}

func TestR_pa_182_APastedPopupAnswerDecidesNothing(t *testing.T) {
	w := newSeamWorld(t)
	w.popup("save it please\n" + strings.Repeat("more\n", 31))
	before := w.rows()
	if got := w.answer("Q1", "Save", "save it please"); got["reason"] != "quote_in_paste" {
		t.Fatal(got)
	}
	if after := w.rows(); after != before {
		t.Fatalf("changed:\n%s\n%s", before, after)
	}
	out, _ := run("save", "--kind", "rule", "--text", "save it please every time", "--why", "the owner said so",
		"--quote", "save it please")
	if !strings.Contains(out, "quote_in_paste") {
		t.Fatal(out)
	}
}

// The links row of a move stays. With no claimed claim, as after a restore, it
// refuses nothing.
func TestR_pa_9_AFinishedMoveLinkRefusesNoAnswer(t *testing.T) {
	w := newSeamWorld(t)
	w.targetEntry(w.ab, 7, "rejected", "use tabs")
	w.exec(w.ab, `INSERT INTO links (from_id, to_id, type, created_at, source)
		VALUES ('AB-D7', 'ALL-D3', 'replaces', 'then', 'move:Z')`)
	w.assistant(map[string]any{"type": "text", "text": seamFlag})
	w.input("prompt:yes", "typed", "yes save it", "", 0)
	if got := w.answer("Q1", "Save", "yes save it"); got["status"] != "applied" {
		t.Fatal(got)
	}
}

// endedCopy is movedConflict with a copy that ended and a held new entry, after
// one write command ran recovery.
func endedCopy(t *testing.T, priority string) (w *seamWorld, state func() string) {
	w, _ = movedConflict(t, "ALL-D8", "archived")
	w.exec(w.ab, "UPDATE entries SET hold = 1, priority = ? WHERE id = 'AB-D5'", priority)
	w.exec(w.ab, "UPDATE questions SET chain = 'c1' WHERE id = 'Q9'")
	w.answer("Q2", "Save for all projects", "never said")
	return w, func() string {
		return w.count(w.ab, `SELECT concat_ws('|', hold, (SELECT group_concat(concat_ws(' ', chain, reasons))
			FROM questions WHERE entry_id = e.id AND status = 'pending')) AS v FROM entries e WHERE id = 'AB-D5'`)
	}
}

func TestR_pa_71_AMootConflictWithNoReasonLeftEndsTheHold(t *testing.T) {
	w, state := endedCopy(t, "important")
	if got := state(); got != "0" {
		t.Fatal(got)
	}
	log, err := os.ReadFile(filepath.Join(os.Getenv("PA_HOME"), "logs", "events.jsonl"))
	if err != nil || strings.Count(string(log), `"ev":"conflict_close"`) != 1 {
		t.Fatal(err, string(log))
	}
	w.answer("Q2", "Save for all projects", "never said")
	if got := state(); got != "0" {
		t.Fatal(got)
	}
}

func TestR_pa_71_AMootConflictAsksTheReasonsThatStay(t *testing.T) {
	w, state := endedCopy(t, "critical")
	want := `1|c1 ["critical"]`
	if got := state(); got != want {
		t.Fatal(got)
	}
	w.answer("Q2", "Save for all projects", "never said") // asked once
	if got := state(); got != want {
		t.Fatal(got)
	}
}
