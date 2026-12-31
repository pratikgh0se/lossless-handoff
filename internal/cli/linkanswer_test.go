package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// newLinkWorld is noteFixture (chat c1, session s1, primary project AB) with a
// transcript and a second project CD.
func newLinkWorld(t *testing.T) *capWorld {
	home := noteFixture(t)
	w := &capWorld{t: t, home: home, common: store.Path(home, "common"),
		path: filepath.Join(os.Getenv("PA_CLAUDE_HOME"), "projects", "p", "s1.jsonl")}
	if err := os.MkdirAll(filepath.Dir(w.path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	sqlRun(t, w.common, "UPDATE sessions SET transcript = ? WHERE sid = 's1'", w.path)
	sqlRun(t, w.common, `INSERT INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (3, '/x/cd', 'CD', 'cd', 'cd', 'then')`)
	// The names of a project count only after it was registered (R-pa-188).
	sqlRun(t, w.common, "UPDATE projects SET created_at = '2026-12-01T10:00:00.000Z' WHERE id <> 1")
	return w
}

func (w *capWorld) noPrimary() { sqlRun(w.t, w.common, "DELETE FROM chat_projects") }

// askFor runs the ask of the scan job and gives the newest link question.
func (w *capWorld) askFor(chain string, project int64, name string) (id, text string) {
	w.t.Helper()
	a := &app{home: w.home, now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC), files: []string{w.common}}
	db, err := store.OpenWrite(w.common)
	if err != nil {
		w.t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		w.t.Fatal(err)
	}
	defer tx.Rollback()
	if err := a.askLink(tx, chain, store.Project{ID: project, Name: name}); err != nil {
		w.t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		w.t.Fatal(err)
	}
	rows, err := query(w.common, "SELECT id, text FROM questions ORDER BY id DESC LIMIT 1")
	if err != nil || len(rows) != 1 {
		w.t.Fatal(rows, err)
	}
	return rows[0]["id"].(string), rows[0]["text"].(string)
}

func (w *capWorld) pickLink(id, text, name, label string) map[string]any {
	w.t.Helper()
	w.pick(text, []string{"Link " + name, "Do not link"}, label)
	return w.answer(id, label, label)
}

func (w *capWorld) roles() string {
	return w.column("SELECT chain || ':' || project_id || ':' || role AS v FROM chat_projects ORDER BY chain, project_id")
}

func (w *capWorld) linkLines() (out []string) {
	w.t.Helper()
	data, err := os.ReadFile(filepath.Join(w.home, "logs", "events.jsonl"))
	if err != nil {
		w.t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, `"ev":"link"`) {
			out = append(out, line)
		}
	}
	return out
}

func (w *capWorld) header() string {
	w.t.Helper()
	a := &app{home: w.home, now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
		files: []string{w.common, store.Path(w.home, "ab")}, logEvent: func(string, map[string]any) {}}
	block, err := a.startBlock("c1", "/nowhere")
	if err != nil {
		w.t.Fatal(err)
	}
	return block.title
}

func TestR_pa_72_LinkGivesAPrimaryProject(t *testing.T) {
	w := newLinkWorld(t)
	w.noPrimary()
	id, text := w.askFor("c1", 3, "cd")
	if got := w.pickLink(id, text, "cd", "Link cd"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if got := w.roles(); got != "c1:3:primary" {
		t.Fatal(got)
	}
	lines := w.linkLines()
	if len(lines) != 1 || !strings.Contains(lines[0], `"project":"CD"`) || !strings.Contains(lines[0], `"role":"primary"`) {
		t.Fatal(lines)
	}
	if got := w.header(); !strings.Contains(got, "cd (CD)") {
		t.Fatal(got)
	}
}

func TestR_pa_72_LinkOfASecondProjectIsLinked(t *testing.T) {
	w := newLinkWorld(t)
	id, text := w.askFor("c1", 3, "cd")
	if got := w.pickLink(id, text, "cd", "Link cd"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if got := w.roles(); got != "c1:2:primary,c1:3:linked" {
		t.Fatal(got)
	}
	if lines := w.linkLines(); len(lines) != 1 || !strings.Contains(lines[0], `"role":"linked"`) {
		t.Fatal(lines)
	}
	if got := w.header(); !strings.Contains(got, "ab (AB)") {
		t.Fatal(got)
	}
}

func TestR_pa_72_DoNotLinkDeclines(t *testing.T) {
	w := newLinkWorld(t)
	w.noPrimary()
	id, text := w.askFor("c1", 3, "cd")
	if got := w.pickLink(id, text, "cd", "Do not link"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if got := w.roles(); got != "c1:3:declined" {
		t.Fatal(got)
	}
	if lines := w.linkLines(); len(lines) != 0 {
		t.Fatal(lines)
	}
}

func TestR_pa_10_RefusedProjectIsNotAskedAgain(t *testing.T) {
	w := newLinkWorld(t)
	id, text := w.askFor("c1", 3, "cd")
	if got := w.pickLink(id, text, "cd", "Do not link"); got["status"] != "applied" {
		t.Fatal(got)
	}
	w.askFor("c1", 3, "cd")
	if got := w.column("SELECT status AS v FROM questions"); got != "answered" {
		t.Fatal(got)
	}
}

func TestR_pa_73_TypedWords(t *testing.T) {
	for words, want := range map[string]string{
		"yes": "Link cd", "ok": "Link cd", "okay": "Link cd", "link": "Link cd",
		"no": "Do not link", "don't": "Do not link", "do not link": "Do not link",
		"don't link": "Do not link", "no link": "Do not link", "no, do not link": "Do not link",
	} {
		t.Run(words, func(t *testing.T) {
			w := newLinkWorld(t)
			id, text := w.askFor("c1", 3, "cd")
			w.say(text)
			w.input("typed:1", "typed", words, "")
			if got := w.answer(id, want, words); got["status"] != "applied" {
				t.Fatal(got)
			}
			if got := w.column("SELECT answer AS v FROM questions"); got != want {
				t.Fatal(got)
			}
		})
	}
}

func TestR_pa_73_AnotherChat(t *testing.T) {
	w := newLinkWorld(t)
	sqlRun(t, w.common, "INSERT INTO chains (chain, created_at) VALUES ('c2', 'then')")
	sqlRun(t, w.common, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
		VALUES ('s2', 'c2', 'x', 'x', 'then', '2026-12-02T10:00:00.000Z', 1)`)
	id, text := w.askFor("c2", 3, "cd")
	if got := w.pickLink(id, text, "cd", "Link cd"); got["reason"] != "wrong_chain" {
		t.Fatal(got)
	}
	sqlRun(t, w.common, "UPDATE sessions SET ended_at = 'then' WHERE sid = 's2'")
	if got := w.pickLink(id, text, "cd", "Link cd"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if got := w.roles(); got != "c1:2:primary,c2:3:primary" {
		t.Fatal(got)
	}
}
