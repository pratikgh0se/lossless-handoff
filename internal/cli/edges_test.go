package cli

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// statusLines is each `status` line of the log as "id field from to actor source".
func statusLines(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("PA_HOME"), "logs", "events.jsonl"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		var l struct{ Ev, ID, Field, From, To, Actor, Source string }
		if json.Unmarshal([]byte(line), &l) == nil && l.Ev == "status" {
			out = append(out, strings.Join([]string{l.ID, l.Field, l.From, l.To, l.Actor, l.Source}, " "))
		}
	}
	return out
}

// state is "status priority status_source" of the entry id in the file at path.
func (w *seamWorld) statusOf(path, id string) string {
	w.t.Helper()
	return w.count(path, "SELECT status || ' ' || priority || ' ' || COALESCE(status_source, '-') AS v "+
		"FROM entries WHERE id = '"+id+"'")
}

// flagWorld is seamWorld with Q1, of the flagged entry ALL-D3, shown before the
// typed words.
func flagWorld(t *testing.T, words string) *seamWorld {
	w := newSeamWorld(t)
	w.assistant(map[string]any{"type": "text", "text": seamFlag})
	w.input("prompt:typed", "typed", words, "", 0)
	return w
}

func TestR_pa_94_AStatusChangeHasItsSourceAndOneLine(t *testing.T) {
	for _, c := range []struct{ choice, words, to string }{
		{"Save", "yes save it", "active"},
		{"Do not save", "do not save it", "rejected"},
	} {
		t.Run(c.to, func(t *testing.T) {
			w := flagWorld(t, c.words)
			if got := w.answer("Q1", c.choice, c.words); got["status"] != "applied" {
				t.Fatal(got)
			}
			if got := w.statusOf(w.common, "ALL-D3"); got != c.to+" important prompt:typed" {
				t.Fatal(got)
			}
			want := []string{"ALL-D3 status proposed " + c.to + " owner prompt:typed"}
			if got := statusLines(t); !slices.Equal(got, want) {
				t.Fatal(got)
			}
		})
	}
}

func TestR_pa_94_APriorityChangeHasItsSourceAndOneLine(t *testing.T) {
	w := flagWorld(t, "save as important")
	w.exec(w.common, "UPDATE entries SET priority = 'normal' WHERE id = 'ALL-D3'")
	w.exec(w.common, `UPDATE questions SET options = '["Save as important","Do not save"]' WHERE id = 'Q1'`)
	if got := w.answer("Q1", "Save as important", "save as important"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if got := w.statusOf(w.common, "ALL-D3"); got != "proposed important prompt:typed" {
		t.Fatal(got)
	}
	want := []string{"ALL-D3 priority normal important owner prompt:typed"}
	if got := statusLines(t); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestR_pa_94_BothChangesHaveOneLineEach(t *testing.T) {
	w := newSeamWorld(t)
	const choice = "All projects, important"
	w.exec(w.common, "UPDATE entries SET priority = 'normal' WHERE id = 'ALL-D4'")
	w.exec(w.common, `UPDATE questions SET options = '["All projects, important","Do not save"]' WHERE id = 'Q2'`)
	w.assistant(map[string]any{"type": "tool_use", "id": "toolu_1", "name": "AskUserQuestion", "input": map[string]any{
		"questions": []any{map[string]any{"question": seamAll, "header": "Plot Armor", "options": []any{
			map[string]any{"label": choice}, map[string]any{"label": "Do not save"}}}}}})
	w.input("popup:toolu_1:0", "popup", choice, `["`+choice+`"]`, 0)
	if got := w.answer("Q2", choice, choice); got["status"] != "applied" {
		t.Fatal(got)
	}
	if got := w.statusOf(w.common, "ALL-D4"); got != "active important popup:toolu_1:0" {
		t.Fatal(got)
	}
	want := []string{"ALL-D4 status proposed active owner popup:toolu_1:0",
		"ALL-D4 priority normal important owner popup:toolu_1:0"}
	if got := statusLines(t); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

// useNewWorld has the project entry AB-D31 in conflict with the entry old of the
// file of the entry, shown before the typed words "Use new".
func useNewWorld(t *testing.T, oldID string) *seamWorld {
	w := newSeamWorld(t)
	w.exec(w.ab, `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, trust,
		origin, created_at, changed_at, changed_chain, content_hash)
		SELECT 'AB-D31', project_id, 31, 'rule', 'use four tabs', 'x', 0, 'important', 'proposed', 'owner', 'pa_save',
		'then', '2026-12-01T10:00:00.000Z', 'c', 'h' FROM (SELECT v AS project_id FROM meta WHERE k = 'project_id')`)
	if strings.HasPrefix(oldID, "AB-") {
		w.exec(w.ab, `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, trust,
			origin, created_at, changed_at, changed_chain, content_hash)
			SELECT ?, project_id, 30, kind, 'use two tabs', tokens, neg, priority, 'active', trust, origin, created_at,
			changed_at, changed_chain, content_hash FROM entries WHERE id = 'AB-D31'`, oldID)
	}
	w.exec(w.ab, `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES ('C9', 'AB-D31', ?, 'replace', 1, 'explicit', 'open', 'then')`, oldID)
	const text = `Replace it with "use four tabs"? [q:cccccccc]`
	w.exec(w.ab, `INSERT INTO questions (id, tag, entry_id, conflict_id, reasons, strict, text, options, status,
		asked_at) VALUES ('Q3', 'cccccccc', 'AB-D31', 'C9', '["conflict"]', 0, ?,
		'["Use new","Keep old","Keep both"]', 'pending', 'then')`, text)
	w.assistant(map[string]any{"type": "text", "text": text})
	w.input("prompt:new", "typed", "Use new", "", 0)
	return w
}

func TestR_pa_94_TheReplacedEntryHasItsSourceAndOneLine(t *testing.T) {
	for _, c := range []struct{ name, old, from, to string }{
		{"same file", "AB-D30", "active", "archived"},
		{"other file", "ALL-D4", "proposed", "rejected"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := useNewWorld(t, c.old)
			path := w.ab
			if c.old == "ALL-D4" {
				path = w.common
			}
			if got := w.answer("Q3", "Use new", "Use new"); got["status"] != "applied" {
				t.Fatal(got)
			}
			if got := w.statusOf(path, c.old); got != c.to+" important prompt:new" {
				t.Fatal(got)
			}
			want := []string{"AB-D31 status proposed active owner prompt:new",
				c.old + " status " + c.from + " " + c.to + " owner prompt:new"}
			if got := statusLines(t); !slices.Equal(got, want) {
				t.Fatal(got)
			}
		})
	}
}

// kill makes the write of an answer fail, as a kill before its commit does.
func (w *seamWorld) kill(path, at string) {
	w.exec(path, "CREATE TRIGGER kill BEFORE "+at+" BEGIN SELECT RAISE(ABORT, 'kill'); END")
}

func TestR_pa_94_AKillBeforeTheCommitShowsNoChange(t *testing.T) {
	w := flagWorld(t, "yes save it")
	w.kill(w.common, "INSERT ON applied") // after the change, the last write of the transaction
	var out, errs strings.Builder
	code := Run([]string{"answer", "Q1", "--choice", "Save", "--quote", "yes save it"}, &out, &errs)
	if got := w.statusOf(w.common, "ALL-D3"); code == 0 || got != "proposed important -" {
		t.Fatal(code, got, errs.String())
	}
	if got := statusLines(t); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestR_pa_94_AKillBetweenTheFilesShowsTheChangeWithItsSource(t *testing.T) {
	w := useNewWorld(t, "ALL-D4")
	w.kill(w.common, "UPDATE ON entries") // the second file
	var out, errs strings.Builder
	code := Run([]string{"answer", "Q3", "--choice", "Use new", "--quote", "Use new"}, &out, &errs)
	if code == 0 {
		t.Fatal(out.String(), errs.String())
	}
	if got := w.statusOf(w.ab, "AB-D31"); got != "active important prompt:new" {
		t.Fatal(got)
	}
	if got := w.statusOf(w.common, "ALL-D4"); got != "proposed important -" {
		t.Fatal(got)
	}
	want := []string{"AB-D31 status proposed active owner prompt:new"}
	if got := statusLines(t); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}
