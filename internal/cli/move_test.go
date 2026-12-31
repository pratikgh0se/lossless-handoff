package cli

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// moveWorld is seamWorld with ALL-D4 made in the chat c1, whose primary project
// is AB, and with Q2 shown as a pop-up whose pick is "Only this project".
func moveWorld(t *testing.T) *seamWorld {
	w := newSeamWorld(t)
	w.only(levelEffects["Only this project"])
	w.exec(w.common, `UPDATE entries SET created_chain = 'c1', why = 'keeps things tidy', labels = 'style',
		created_at = '2026-12-01T09:00:00.000Z' WHERE id = 'ALL-D4'`)
	w.exec(w.common, `INSERT INTO sources (entry_id, quote, source_id, source_kind, verified, created_at)
		VALUES ('ALL-D4', 'use spaces', 'prompt:old', 'typed', 1, 'then')`)
	return w
}

func (w *seamWorld) move() map[string]any {
	w.t.Helper()
	return w.answer("Q2", "Only this project", "Only this project")
}

// movedID is the id of the new entry of the move.
func (w *seamWorld) movedID() string {
	w.t.Helper()
	return w.count(w.ab, "SELECT from_id AS v FROM links WHERE to_id = 'ALL-D4'")
}

// logged counts the move and status lines of the move of ALL-D4 to id.
func logged(t *testing.T, id string) (moves, statuses int) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("PA_HOME"), "logs", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		both := strings.Contains(line, `"ALL-D4"`) && strings.Contains(line, `"`+id+`"`)
		if both && strings.Contains(line, `"ev":"move"`) {
			moves++
		}
		if both && strings.Contains(line, `"ev":"status"`) && strings.Contains(line, `"field":"moved_to"`) {
			statuses++
		}
	}
	return moves, statuses
}

// targetEntry adds an entry to the file at path.
func (w *seamWorld) targetEntry(path string, num int, status, text string) {
	w.t.Helper()
	prefix, project := "AB", 2
	if path == w.common {
		prefix, project = "ALL", 1
	}
	w.exec(path, `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, trust, origin,
		created_at, changed_at, changed_chain, content_hash) VALUES (?, ?, ?, 'rule', ?, ?, ?, 'important', ?, 'owner',
		'pa_save', 'then', '2026-12-01T10:00:00.000Z', 'c', 'h')`, fmt.Sprintf("%s-D%d", prefix, num), project, num, text,
		strings.Join(textrules.Tokens(text), " "), textrules.Negative(text), status)
}

func TestR_pa_64_TheEntryMovesIntoTheProjectFile(t *testing.T) {
	w := moveWorld(t)
	got := w.move()
	id := w.movedID()
	if got["status"] != "applied" || got["new_id"] != nil || !strings.HasPrefix(id, "AB-D") {
		t.Fatal(got)
	}
	row := w.count(w.ab, fmt.Sprintf(`SELECT concat_ws('|', status, kind, text, why, priority, trust, labels, origin,
		created_at, hold) AS v FROM entries WHERE id = '%s'`, id))
	if row != "active|rule|use spaces|keeps things tidy|important|owner|style|move|2026-12-01T09:00:00.000Z|0" {
		t.Fatal(row)
	}
	source := w.count(w.ab, fmt.Sprintf("SELECT quote || '|' || source_id AS v FROM sources WHERE entry_id = '%s'", id))
	old := w.count(w.common, "SELECT status || '|' || moved_to AS v FROM entries WHERE id = 'ALL-D4'")
	question := w.count(w.common, "SELECT status || '|' || answer AS v FROM questions WHERE id = 'Q2'")
	link := w.count(w.ab, "SELECT from_id || '|' || to_id || '|' || type AS v FROM links WHERE source GLOB 'move:*'")
	if source != "use spaces|prompt:old" || old != "archived|"+id || question != "answered|Only this project" ||
		link != id+"|ALL-D4|replaces" {
		t.Fatal(source, old, question, link)
	}
	found := w.count(w.ab, `SELECT e.id AS v FROM entries_fts f JOIN entries e ON e.rowid = f.rowid
		WHERE entries_fts MATCH 'spaces'`)
	if found != id {
		t.Fatal(found)
	}
}

func TestR_pa_64_AFlaggedEntryGetsTheAnswerAsASource(t *testing.T) {
	w := moveWorld(t)
	w.exec(w.common, `UPDATE entries SET trust = 'claude' WHERE id = 'ALL-D4'`)
	w.exec(w.common, `UPDATE questions SET reasons = '["all","flag"]' WHERE id = 'Q2'`)
	got := w.move()
	id := w.movedID()
	row := w.count(w.ab, fmt.Sprintf(`SELECT trust || '|' || (SELECT count(*) FROM sources WHERE entry_id = e.id) AS v
		FROM entries e WHERE id = '%s'`, id))
	if got["status"] != "applied" || row != "owner|2" {
		t.Fatal(got, row)
	}
}

func TestR_pa_64_NoPrimaryProjectIsRefused(t *testing.T) {
	w := moveWorld(t)
	w.exec(w.common, "DELETE FROM chat_projects")
	before := w.rows()
	if got := w.move(); got["reason"] != "no_project" {
		t.Fatal(got)
	}
	if after := w.rows(); after != before {
		t.Fatalf("changed:\n%s\n%s", before, after)
	}
}

func TestR_pa_65_AKillBetweenTheWritesIsRecovered(t *testing.T) {
	w := moveWorld(t)
	// The second write fails, as after a kill: the claim stays.
	w.exec(w.common, "CREATE TRIGGER kill BEFORE UPDATE ON questions BEGIN SELECT RAISE(ABORT, 'kill'); END")
	var out, errs strings.Builder
	code := Run([]string{"answer", "Q2", "--choice", "Only this project", "--quote", "Only this project"}, &out, &errs)
	state := w.count(w.common, "SELECT state AS v FROM consumed")
	old := w.count(w.common, "SELECT status AS v FROM entries WHERE id = 'ALL-D4'")
	if code == 0 || state != "claimed" || old != "proposed" {
		t.Fatal(code, state, old, errs.String())
	}
	w.exec(w.common, "DROP TRIGGER kill")
	now, err := time.Parse(time.RFC3339Nano, w.count(w.common, "SELECT ts AS v FROM consumed"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PA_NOW", now.Add(31*time.Second).Format(time.RFC3339))
	if moves, statuses := logged(t, w.movedID()); moves != 0 || statuses != 0 {
		t.Fatal(moves, statuses)
	}
	w.answer("Q1", "Save", "never said") // any write command recovers first
	old = w.count(w.common, "SELECT status || '|' || moved_to AS v FROM entries WHERE id = 'ALL-D4'")
	id := w.count(w.ab, "SELECT from_id AS v FROM links WHERE to_id = 'ALL-D4'")
	if old != "archived|"+id || w.count(w.common, "SELECT state AS v FROM consumed") != "done" {
		t.Fatal(old, id, w.rows())
	}
	for range 2 { // the second recovery logs nothing more
		if moves, statuses := logged(t, id); moves != 1 || statuses != 1 {
			t.Fatal(moves, statuses)
		}
		w.answer("Q1", "Save", "never said")
	}
}

// A second answer at once after a stopped move is refused, and recovery leaves
// the copy in the project file as the one live entry.
func TestR_pa_65_TheFirstAnswerWinsAfterAStoppedMove(t *testing.T) {
	for _, second := range []string{"Do not save", "Save for all projects"} {
		t.Run(second, func(t *testing.T) {
			w := moveWorld(t)
			w.exec(w.common, "CREATE TRIGGER kill BEFORE UPDATE ON questions BEGIN SELECT RAISE(ABORT, 'kill'); END")
			var out, errs strings.Builder
			Run([]string{"answer", "Q2", "--choice", "Only this project", "--quote", "Only this project"}, &out, &errs)
			w.exec(w.common, "DROP TRIGGER kill")
			id := w.movedID()
			w.assistant(map[string]any{"type": "tool_use", "id": "toolu_2", "name": "AskUserQuestion", "input": map[string]any{
				"questions": []any{map[string]any{"question": seamAll, "header": "Plot Armor", "options": []any{
					map[string]any{"label": "Save for all projects"}, map[string]any{"label": "Only this project"},
					map[string]any{"label": "Do not save"}}}}}})
			w.input("popup:toolu_2:0", "popup", second, `["`+second+`"]`, 0)
			before := w.rows()
			if got := w.answer("Q2", second, second); got["reason"] != "question_closed" {
				t.Fatal(got)
			}
			if after := w.rows(); after != before {
				t.Fatalf("changed:\n%s\n%s", before, after)
			}
			now, err := time.Parse(time.RFC3339Nano, w.count(w.common, "SELECT ts AS v FROM consumed"))
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("PA_NOW", now.Add(31*time.Second).Format(time.RFC3339))
			w.answer("Q1", "Save", "never said") // any write command recovers first
			old := w.count(w.common, "SELECT status || '|' || moved_to AS v FROM entries WHERE id = 'ALL-D4'")
			live := w.count(w.ab, "SELECT group_concat(id) AS v FROM entries WHERE origin = 'move' AND status = 'active'")
			if old != "archived|"+id || live != id {
				t.Fatal(old, live, id)
			}
		})
	}
}

// Do not save starts between the two writes of a move. It must not commit there
// and leave the new entry with no owner.
func TestR_pa_65_DoNotSaveCannotWinBetweenTheWrites(t *testing.T) {
	w := moveWorld(t)
	w.assistant(map[string]any{"type": "text", "text": seamAll})
	w.input("prompt:no", "typed", "do not save", "", 0)
	move := levelEffects["Only this project"]
	other := make(chan string, 1)
	db, err := store.OpenProject(os.Getenv("PA_HOME"), store.Project{ID: 3, Prefix: "CD", Name: "cd", Key: "cd"})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	third := store.Path(os.Getenv("PA_HOME"), "cd")
	levelEffects["Only this project"] = func(a *app, q *asked, option string) (effect, bool, error) {
		e, built, err := move(a, q, option)
		// The edit of a third file runs after the commit of the target file and
		// before the file of the question.
		e.before = append(e.before, target{third, func(*sql.Tx, write) error {
			go func() {
				var out, errs strings.Builder
				Run([]string{"answer", "Q2", "--choice", "Do not save", "--quote", "do not save"}, &out, &errs)
				other <- out.String() + errs.String()
			}()
			time.Sleep(500 * time.Millisecond)
			return nil
		}})
		return e, built, err
	}
	got := w.move()
	if second := <-other; got["status"] != "applied" || !strings.Contains(second, "question_closed") {
		t.Fatal(got, second)
	}
	if n := w.count(w.ab, "SELECT count(*) AS v FROM entries WHERE origin = 'move' AND status = 'active'"); n != "1" {
		t.Fatal(n)
	}
}

func TestR_pa_66_LogLinesAndNoImportMark(t *testing.T) {
	w := moveWorld(t)
	w.exec(w.common, "UPDATE entries SET origin = 'migration', imported_unverified = 1 WHERE id = 'ALL-D4'")
	w.move()
	id := w.movedID()
	moves, statuses := logged(t, id)
	unreviewed := w.count(w.ab, fmt.Sprintf("SELECT %s FROM entries WHERE id = '%s'",
		strings.Replace(unreviewedCol, "AS unreviewed", "AS v", 1), id))
	if moves != 1 || statuses != 1 || unreviewed != "0" {
		t.Fatal(moves, statuses, unreviewed)
	}
}

func TestR_pa_67_ARefusedMoveChangesNothing(t *testing.T) {
	cases := map[string]struct {
		seed   func(w *seamWorld)
		reason string
	}{
		"duplicate": {func(w *seamWorld) { w.targetEntry(w.ab, 7, "active", "use spaces") }, "duplicate:AB-D7"},
		"contradiction in the target": {func(w *seamWorld) {
			w.targetEntry(w.ab, 7, "proposed", "do not use spaces in yaml files")
		}, "conflicts_with:AB-D7"},
		"contradiction in the common file": {func(w *seamWorld) {
			w.targetEntry(w.common, 9, "active", "do not use spaces in yaml files")
		}, "conflicts_with:ALL-D9"},
		"conflict question": {func(w *seamWorld) {
			w.exec(w.common, `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
				VALUES ('C1', 'ALL-D4', 'ALL-D3', 'contradiction', 1, 'polarity', 'open', 'then')`)
			w.exec(w.common, `INSERT INTO questions (id, tag, entry_id, conflict_id, reasons, strict, text, options, status,
				asked_at) VALUES ('Q3', 'cccccccc', 'ALL-D4', 'C1', '["conflict"]', 0, 't', '[]', 'pending', 'then')`)
		}, "answer_needed"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := moveWorld(t)
			c.seed(w)
			before := w.rows()
			if got := w.move(); got["reason"] != c.reason {
				t.Fatal(got)
			}
			if after := w.rows(); after != before {
				t.Fatalf("changed:\n%s\n%s", before, after)
			}
		})
	}
}
