package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

func mergeText(also string) string {
	return `Save ALL-D4 for all your projects? "use spaces" (why: x; quote: "none") Also replaces: ` + also + " [q:bbbbbbbb]"
}

// addCD adds the project CD with its own store file and gives its path.
func (w *seamWorld) addCD() string {
	w.t.Helper()
	home := os.Getenv("PA_HOME")
	db, err := store.OpenProject(home, store.Project{ID: 3, Prefix: "CD", Name: "cd", Key: "cd"})
	if err != nil {
		w.t.Fatal(err)
	}
	db.Close()
	w.exec(w.common, `INSERT INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (3, ?, 'CD', 'cd', 'cd', 'then')`, w.t.TempDir())
	return store.Path(home, "cd")
}

func (w *seamWorld) listed(path, prefix string, num int, status string) {
	w.t.Helper()
	w.exec(path, `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, trust, origin,
		created_at, changed_at, changed_chain, content_hash) VALUES (?, (SELECT v FROM meta WHERE k = 'project_id'),
		?, 'rule', 'use spaces', 'spaces', 0, 'important', ?, 'owner', 'pa_save', 'then',
		'2026-12-01T10:00:00.000Z', 'c', 'h')`, fmt.Sprintf("%s-D%d", prefix, num), num, status)
}

// mergeWorld is seamWorld whose question of ALL-D4 lists also, with a pop-up of
// it whose pick is pick. AB holds AB-D5 (active), AB-D6 (archived), AB-D7
// (proposed) and AB-D8 (active, not listed by default); CD holds CD-D1 (active).
func mergeWorld(t *testing.T, also, pick string, options []string) (*seamWorld, string) {
	w := newSeamWorld(t)
	cd := w.addCD()
	for num, status := range map[int]string{5: "active", 6: "archived", 7: "proposed", 8: "active"} {
		w.listed(w.ab, "AB", num, status)
	}
	w.listed(cd, "CD", 1, "active")
	stored, err := json.Marshal(options)
	if err != nil {
		t.Fatal(err)
	}
	w.exec(w.common, "UPDATE questions SET text = ?, options = ? WHERE id = 'Q2'", mergeText(also), string(stored))
	var shown []any
	for _, o := range options {
		shown = append(shown, map[string]any{"label": o})
	}
	w.assistant(map[string]any{"type": "tool_use", "id": "toolu_1", "name": "AskUserQuestion", "input": map[string]any{
		"questions": []any{map[string]any{"question": mergeText(also), "header": "Plot Armor", "options": shown}}}})
	w.input("popup:toolu_1:0", "popup", pick, `["`+pick+`"]`, 0)
	return w, cd
}

func plainMerge(t *testing.T, also string) (*seamWorld, string) {
	return mergeWorld(t, also, "Save for all projects", upOptions)
}

// old is status and moved_to of the entry id.
func (w *seamWorld) old(path, id string) string {
	w.t.Helper()
	return w.count(path, fmt.Sprintf("SELECT status || '|' || coalesce(moved_to, '') AS v FROM entries WHERE id = '%s'", id))
}

func (w *seamWorld) links() string {
	w.t.Helper()
	return w.count(w.common, `SELECT coalesce(group_concat(from_id || '>' || to_id, ' '), '') AS v FROM
		(SELECT * FROM links WHERE source GLOB 'move:*' ORDER BY to_id)`)
}

func TestR_pa_13_SaveForAllProjectsArchivesTheListedDuplicates(t *testing.T) {
	w, cd := plainMerge(t, "AB-D5, CD-D1")
	w.exec(w.ab, `INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at)
		VALUES ('Q9', 'eeeeeeee', 'AB-D5', '["critical"]', 1, 'x [q:eeeeeeee]', '["Do not save"]', 'pending', 'then')`)
	got := w.answer("Q2", "Save for all projects", "Save for all projects")
	if got["status"] != "applied" || got["entry_id"] != "ALL-D4" {
		t.Fatal(got)
	}
	if s := w.state(w.common, "ALL-D4"); s != "active|important|0" {
		t.Fatal(s)
	}
	for path, id := range map[string]string{w.ab: "AB-D5", cd: "CD-D1"} {
		if s := w.old(path, id); s != "archived|ALL-D4" {
			t.Fatal(id, s)
		}
	}
	if s := w.old(w.ab, "AB-D8"); s != "active|" {
		t.Fatal("not listed", s)
	}
	if s := w.count(w.ab, "SELECT status AS v FROM questions WHERE id = 'Q9'"); s != "moot" {
		t.Fatal(s)
	}
	if l := w.links(); l != "ALL-D4>AB-D5 ALL-D4>CD-D1" {
		t.Fatal(l)
	}
	log := readMD(t, filepath.Join(os.Getenv("PA_HOME"), "logs", "events.jsonl"))
	if n := strings.Count(log, `"field":"moved_to"`); n != 2 {
		t.Fatal(n, log)
	}
}

func TestR_pa_85_OnlyTheEntriesThatAreActiveAreArchived(t *testing.T) {
	w, _ := plainMerge(t, "AB-D5, AB-D6, AB-D7, AB-D99, ZZ-D1")
	if got := w.answer("Q2", "Save for all projects", "Save for all projects"); got["status"] != "applied" {
		t.Fatal(got)
	}
	got := []string{w.old(w.ab, "AB-D5"), w.old(w.ab, "AB-D6"), w.old(w.ab, "AB-D7"), w.links()}
	if want := []string{"archived|ALL-D4", "archived|", "proposed|", "ALL-D4>AB-D5"}; !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestR_pa_85_AnIDThatIsNotShownInFullStays(t *testing.T) {
	for _, c := range []struct{ list, ab8, cd string }{
		{"AB-D5, AB-D8…", "active|", "active|"}, // AB-D8 can be the start of a longer id
		{"AB-D5, AB-D8,…", "archived|ALL-D4", "active|"},
		{"AB-D5, AB-D8, CD…", "archived|ALL-D4", "active|"},
		{"AB-D5, AB-D8, …", "archived|ALL-D4", "active|"},
	} {
		w, cd := plainMerge(t, c.list)
		if got := w.answer("Q2", "Save for all projects", "Save for all projects"); got["status"] != "applied" {
			t.Fatal(c.list, got)
		}
		if a, b, d := w.old(w.ab, "AB-D5"), w.old(w.ab, "AB-D8"), w.old(cd, "CD-D1"); a != "archived|ALL-D4" ||
			b != c.ab8 || d != c.cd {
			t.Fatal(c.list, a, b, d)
		}
	}
}

// The second project file refuses its write, as a kill after the first one.
func TestR_pa_85_TheNextWriteAfter30sFinishesAStoppedMerge(t *testing.T) {
	w, cd := plainMerge(t, "AB-D5, CD-D1")
	w.exec(cd, "CREATE TRIGGER boom BEFORE UPDATE ON entries BEGIN SELECT RAISE(ABORT, 'boom'); END")
	var out, errs strings.Builder
	code := Run([]string{"answer", "Q2", "--choice", "Save for all projects", "--quote", "Save for all projects"},
		&out, &errs)
	if code == 0 || w.old(w.ab, "AB-D5") != "archived|ALL-D4" || w.old(cd, "CD-D1") != "active|" {
		t.Fatal(code, out.String(), errs.String())
	}
	w.exec(cd, "DROP TRIGGER boom")
	for _, c := range []struct{ now, want string }{
		{"2026-12-02T10:00:29Z", "active|"}, {"2026-12-02T10:00:31Z", "archived|ALL-D4"},
	} {
		t.Setenv("PA_NOW", c.now)
		w.answer("Q1", "Save", "Save") // any write command; its own result does not matter
		if s := w.old(cd, "CD-D1"); s != c.want {
			t.Fatal(c.now, s)
		}
	}
	if s := w.count(w.common, "SELECT state AS v FROM consumed WHERE command = 'answer'"); s != "done" {
		t.Fatal(s)
	}
}

func TestR_pa_86_AllProjectsImportantDoesTheMerge(t *testing.T) {
	w, cd := mergeWorld(t, "AB-D5, CD-D1", "All projects, important", bothOptions)
	w.exec(w.common, "UPDATE questions SET reasons = '[\"critical\",\"all\"]' WHERE id = 'Q2'")
	w.exec(w.common, "UPDATE entries SET priority = 'critical', hold = 1 WHERE id = 'ALL-D4'")
	got := w.answer("Q2", "All projects, important", "All projects, important")
	if got["status"] != "applied" || w.state(w.common, "ALL-D4") != "active|important|0" {
		t.Fatal(got, w.state(w.common, "ALL-D4"))
	}
	if a, d := w.old(w.ab, "AB-D5"), w.old(cd, "CD-D1"); a != "archived|ALL-D4" || d != "archived|ALL-D4" {
		t.Fatal(a, d)
	}
}

func TestR_pa_86_AllProjectsCriticalDoesTheMerge(t *testing.T) {
	w, cd := mergeWorld(t, "AB-D1, CD-D1", "All projects, critical", bothOptions)
	w.exec(w.common, "UPDATE questions SET reasons = '[\"critical\",\"all\"]' WHERE id = 'Q2'")
	got := w.answer("Q2", "All projects, critical", "All projects, critical")
	if got["status"] != "applied" || w.state(w.common, "ALL-D4") != "active|critical|0" {
		t.Fatal(got, w.state(w.common, "ALL-D4"))
	}
	if a, d := w.old(w.ab, "AB-D1"), w.old(cd, "CD-D1"); a != "archived|ALL-D4" || d != "archived|ALL-D4" {
		t.Fatal(a, d)
	}
	if md := userMD(t); !strings.Contains(md, "<!-- pa:ALL-D4 -->") {
		t.Fatal(md)
	}
}

func TestR_pa_86_TheCapOfTheLevelRefusesTheMerge(t *testing.T) {
	for _, c := range []struct{ choice, level, priority string }{
		{"All projects, important", "common", "important"}, {"All projects, critical", "user", "critical"},
	} {
		w, cd := mergeWorld(t, "AB-D5, CD-D1", c.choice, bothOptions)
		for num := 9; num < 21; num++ { // over both caps of the common file
			w.targetEntry(w.common, num, "active", strings.Repeat("zebra ", 45))
			w.exec(w.common, "UPDATE entries SET priority = ? WHERE id = ?", c.priority, fmt.Sprint("ALL-D", num))
		}
		got := w.answer("Q2", c.choice, c.choice)
		if got["reason"] != "level_full" || got["level"] != c.level {
			t.Fatal(c.choice, got)
		}
		if a, d, l := w.old(w.ab, "AB-D5"), w.old(cd, "CD-D1"), w.links(); a != "active|" || d != "active|" || l != "" {
			t.Fatal(c.choice, a, d, l)
		}
	}
}

// A critical rule leaves its level only by its own question (R-pa-28).
func TestR_pa_85_ACriticalDuplicateStaysUnlessTheNewEntryIsCritical(t *testing.T) {
	for option, want := range map[string]string{"All projects, important": "active|", "All projects, critical": "archived|ALL-D4"} {
		t.Run(option, func(t *testing.T) {
			w, cd := mergeWorld(t, "AB-D5, CD-D1", option, []string{option, "Do not save"})
			w.exec(w.ab, "UPDATE entries SET priority = 'critical' WHERE id = 'AB-D5'")
			if got := w.answer("Q2", option, option); got["status"] != "applied" {
				t.Fatal(got)
			}
			if s := w.old(w.ab, "AB-D5"); s != want {
				t.Fatal(s)
			}
			if s := w.old(cd, "CD-D1"); s != "archived|ALL-D4" {
				t.Fatal(s)
			}
		})
	}
}
