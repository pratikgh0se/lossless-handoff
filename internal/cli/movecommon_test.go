package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const seamUp = "Save AB-D5 for all your projects? \"prefer pytest fixtures\" [q:cccccccc]"

var upOptions = []string{"Save for all projects", "Only this project", "Do not save"}

var bothOptions = []string{"All projects, critical", "All projects, important", "Only this project, critical",
	"Do not save"}

// upWorld is seamWorld with the active entry AB-D5 of the project file, its
// "all" question Q3 with text, and a pop-up of it whose pick is pick.
func upWorld(t *testing.T, text, pick, reasons string, options []string) *seamWorld {
	w := newSeamWorld(t)
	w.targetEntry(w.ab, 5, "active", "prefer pytest fixtures")
	stored, err := json.Marshal(options)
	if err != nil {
		t.Fatal(err)
	}
	w.exec(w.ab, `INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at)
		VALUES ('Q3', 'cccccccc', 'AB-D5', ?, 1, ?, ?, 'pending', 'then')`, reasons, text, string(stored))
	var shown []any
	for _, o := range options {
		shown = append(shown, map[string]any{"label": o})
	}
	w.assistant(map[string]any{"type": "tool_use", "id": "toolu_1", "name": "AskUserQuestion", "input": map[string]any{
		"questions": []any{map[string]any{"question": text, "header": "Plot Armor", "options": shown}}}})
	w.input("popup:toolu_1:0", "popup", pick, `["`+pick+`"]`, 0)
	return w
}

func plainUp(t *testing.T) *seamWorld {
	return upWorld(t, seamUp, "Save for all projects", `["all"]`, upOptions)
}

func (w *seamWorld) up(choice string) map[string]any {
	w.t.Helper()
	return w.answer("Q3", choice, choice)
}

// upID is the id of the common entry that AB-D5 moved to.
func (w *seamWorld) upID() string {
	w.t.Helper()
	return w.count(w.common, "SELECT from_id AS v FROM links WHERE to_id = 'AB-D5' AND source GLOB 'move:*'")
}

// kept is what a refused move must leave as it is.
func (w *seamWorld) kept() string {
	w.t.Helper()
	var out strings.Builder
	for _, path := range []string{w.common, w.ab} {
		for _, q := range []string{"SELECT * FROM entries", "SELECT * FROM links", "SELECT * FROM applied",
			"SELECT id, status, answer FROM questions WHERE id = 'Q3'"} {
			rows, err := query(path, q)
			if err != nil {
				w.t.Fatal(err)
			}
			fmt.Fprintln(&out, rows)
		}
	}
	consumed, err := query(w.common, "SELECT * FROM consumed")
	if err != nil {
		w.t.Fatal(err)
	}
	fmt.Fprintln(&out, consumed)
	return out.String()
}

func TestR_pa_68_SaveForAllProjectsMovesTheEntry(t *testing.T) {
	w := plainUp(t)
	got := w.up("Save for all projects")
	id := w.upID()
	if got["status"] != "applied" || !strings.HasPrefix(id, "ALL-D") {
		t.Fatal(got, id)
	}
	row := w.count(w.common, fmt.Sprintf(`SELECT concat_ws('|', project_id, status, priority, origin, hold) AS v
		FROM entries WHERE id = '%s'`, id))
	old := w.count(w.ab, "SELECT status || '|' || moved_to AS v FROM entries WHERE id = 'AB-D5'")
	question := w.count(w.ab, "SELECT status || '|' || answer AS v FROM questions WHERE id = 'Q3'")
	found := w.count(w.common, `SELECT e.id AS v FROM entries_fts f JOIN entries e ON e.rowid = f.rowid
		WHERE entries_fts MATCH 'pytest'`)
	if row != "1|active|important|move|0" || old != "archived|"+id || question != "answered|Save for all projects" ||
		found != id {
		t.Fatal(row, old, question, found)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("PA_HOME"), "logs", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	moved := ""
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, `"field":"moved_to"`) {
			moved = line
		}
	}
	if !strings.Contains(moved, `"project":"AB"`) || !strings.Contains(moved, `"`+id+`"`) {
		t.Fatal(moved)
	}
}

func TestR_pa_68_AllProjectsImportantSetsThePriority(t *testing.T) {
	w := upWorld(t, seamUp, "All projects, important", `["critical","all"]`, bothOptions)
	w.exec(w.ab, "UPDATE entries SET priority = 'critical', status = 'proposed', hold = 1 WHERE id = 'AB-D5'")
	got := w.up("All projects, important")
	id := w.upID()
	row := w.count(w.common, fmt.Sprintf(`SELECT concat_ws('|', status, priority, hold) AS v FROM entries
		WHERE id = '%s'`, id))
	if got["status"] != "applied" || row != "active|important|0" {
		t.Fatal(got, row)
	}
}

func TestR_pa_68_AFullCommonLevelRefusesTheMove(t *testing.T) {
	w := plainUp(t)
	for num := 9; num < 15; num++ { // over COMMON_MAX
		w.targetEntry(w.common, num, "active", strings.Repeat("zebra ", 45))
	}
	before := w.kept()
	got := w.up("Save for all projects")
	if got["reason"] != "level_full" || got["level"] != "common" || got["ask"] == nil {
		t.Fatal(got)
	}
	if after := w.kept(); after != before {
		t.Fatalf("changed:\n%s\n%s", before, after)
	}
}

func TestR_pa_68_ARefusedMoveChangesNothing(t *testing.T) {
	const against = "do not prefer pytest fixtures for database tests"
	cases := map[string]struct {
		seed   func(w *seamWorld)
		reason string
	}{
		"duplicate": {func(w *seamWorld) {
			w.targetEntry(w.common, 9, "active", "prefer pytest fixtures")
		}, "duplicate:ALL-D9"},
		"contradiction in the common file": {func(w *seamWorld) {
			w.targetEntry(w.common, 9, "active", against)
		}, "conflicts_with:ALL-D9"},
		"contradiction in the primary project": {func(w *seamWorld) {
			w.targetEntry(w.ab, 7, "active", against)
		}, "conflicts_with:AB-D7"},
		"conflict question": {func(w *seamWorld) {
			w.exec(w.ab, `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
				VALUES ('C1', 'AB-D5', 'AB-D1', 'contradiction', 1, 'polarity', 'open', 'then')`)
			w.exec(w.ab, `INSERT INTO questions (id, tag, entry_id, conflict_id, reasons, strict, text, options, status,
				asked_at) VALUES ('Q4', 'dddddddd', 'AB-D5', 'C1', '["conflict"]', 0, 't', '[]', 'pending', 'then')`)
		}, "answer_needed"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := plainUp(t)
			c.seed(w)
			before := w.kept()
			if got := w.up("Save for all projects"); got["reason"] != c.reason {
				t.Fatal(got)
			}
			if after := w.kept(); after != before {
				t.Fatalf("changed:\n%s\n%s", before, after)
			}
		})
	}
}

// A question with "Also replaces" is a merge, which is not built.
func TestR_pa_68_AlsoReplacesMovesNothing(t *testing.T) {
	text := "Save AB-D5 for all your projects? \"prefer pytest fixtures\" (why: x; quote: \"none\")" +
		" Also replaces: AB-D1 [q:cccccccc]"
	w := upWorld(t, text, "Save for all projects", `["all"]`, upOptions)
	before := w.kept()
	if got := w.up("Save for all projects"); got["reason"] != "level_move_not_built" {
		t.Fatal(got)
	}
	if after := w.kept(); after != before {
		t.Fatalf("changed:\n%s\n%s", before, after)
	}
}

func TestR_pa_8_AKillBetweenTheWritesOfAMoveUpIsRecovered(t *testing.T) {
	w := plainUp(t)
	// The second write fails, as after a kill: the claim stays.
	w.exec(w.ab, "CREATE TRIGGER kill BEFORE UPDATE ON questions BEGIN SELECT RAISE(ABORT, 'kill'); END")
	var out, errs strings.Builder
	code := Run([]string{"answer", "Q3", "--choice", "Save for all projects", "--quote", "Save for all projects"},
		&out, &errs)
	id := w.upID()
	old := w.count(w.ab, "SELECT status AS v FROM entries WHERE id = 'AB-D5'")
	if code == 0 || old != "active" || w.count(w.common, "SELECT state AS v FROM consumed") != "claimed" {
		t.Fatal(code, old, errs.String())
	}
	w.exec(w.ab, "DROP TRIGGER kill")
	now, err := time.Parse(time.RFC3339Nano, w.count(w.common, "SELECT ts AS v FROM consumed"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PA_NOW", now.Add(31*time.Second).Format(time.RFC3339))
	w.answer("Q1", "Save", "never said") // any write command recovers first
	old = w.count(w.ab, "SELECT status || '|' || moved_to AS v FROM entries WHERE id = 'AB-D5'")
	live := w.count(w.common, "SELECT group_concat(id) AS v FROM entries WHERE origin = 'move' AND status = 'active'")
	question := w.count(w.ab, "SELECT status AS v FROM questions WHERE id = 'Q3'")
	if old != "archived|"+id || live != id || question != "moot" ||
		w.count(w.common, "SELECT state AS v FROM consumed") != "done" {
		t.Fatal(old, live, question)
	}
}

// A strict option settles each reason, so no question stays for either entry.
func TestR_pa_69_TheQuestionOfTheOldEntryIsClosed(t *testing.T) {
	w := upWorld(t, seamUp, "All projects, important", `["critical","all","flag"]`, bothOptions)
	w.exec(w.ab, "UPDATE entries SET priority = 'critical', status = 'proposed', hold = 1 WHERE id = 'AB-D5'")
	got := w.up("All projects, important")
	id := w.upID()
	question := w.count(w.ab, "SELECT status AS v FROM questions WHERE id = 'Q3'")
	asked := w.count(w.common, fmt.Sprintf("SELECT count(*) AS v FROM questions WHERE entry_id = '%s'", id))
	if got["status"] != "applied" || got["next_ask"] != nil || question != "answered" || asked != "0" {
		t.Fatal(got, question, asked)
	}
}
