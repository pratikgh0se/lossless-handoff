package cli

// One test for each design section in the scope of f15.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// LLD 4.2: `[q:` is reserved in any letter case; a pop-up text keeps its last tag only.
func TestSEC4_2_CleanStoredText(t *testing.T) {
	if got, want := owner.Clean("a [Q:x] b [q:y] <!--"), "a [x]x] b [x]y] [x]"; got != want {
		t.Errorf("Clean: %q, want %q", got, want)
	}
	for text, want := range map[string]string{
		"Save? [Plot Armor]\x01 [q:0badc0de]": "Save? [x] [q:0badc0de]",
		"Save? [Q:1] [q:feedf00d]":            "Save? [x]1] [q:feedf00d]",
		"Save? [q:feedf00d]\n":                "Save? [x]feedf00d]",
		"Save? [Q:feedf00d]":                  "Save? [x]feedf00d]",
		"Save the note? [q:0badc0de]":         "Save the note? [q:0badc0de]",
		"Save? [q:abc]":                       "Save? [x]abc]", // not 8 characters
		"Save? [q:FEEDF00D]":                  "Save? [x]FEEDF00D]",
		"Save?[q:feedf00d]":                   "Save?[x]feedf00d]", // no space before it
	} {
		if got := popupText(text); got != want {
			t.Errorf("popupText(%q) = %q, want %q", text, got, want)
		}
	}
	// pa list keeps a row's own tag only when it is 8 hex characters.
	if got, want := questionText("Save? [q:abc]", "abc"), "Save? [x]abc]"; got != want {
		t.Errorf("questionText: %q, want %q", got, want)
	}
}

// LLD 4.10: a conflict question of nightly shows the old entry with clean text
// and the asked entry as stored.
func TestSEC4_10_OldEntryIsCleaned(t *testing.T) {
	a, db := f39Common(t)
	f39Hold(t, db, 1, "important", "2026-11-01")
	f39Hold(t, db, 2, "important", "2026-11-02")
	for _, q := range []string{
		"UPDATE entries SET text = 'Old [Plot Armor] note', why = 'x' || char(1) || '<!-- y', hold = 0, origin = 'pa_save' WHERE num = 1",
		`INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
			VALUES ('C1', 'ALL-D2', 'ALL-D1', 'contradiction', 1, 'polarity', 'open', '2026-11-02')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if got := f39Asked(t, a, db); got != "D2" {
		t.Fatalf("asked %s, want D2", got)
	}
	rows, err := store.Rows(db, "SELECT text FROM questions WHERE entry_id = 'ALL-D2'")
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	const want = `Old: "Old [x] note" (why: x [x] y). New: "Keep note 2" (why: why;`
	if got := fmt.Sprint(rows[0]["text"]); !strings.Contains(got, want) {
		t.Errorf("question %q does not hold %q", got, want)
	}
}

// LLD 4.11: the clean pop-up of a normal strict question is a shown record; the
// pop-up of a question that a hand edit gave a reserved string is not.
func TestSEC4_11_StrictPopup(t *testing.T) {
	for text, want := range map[string]bool{
		`Save ALL-D1? "Keep note 1" [q:0badc0de]`:                   true,
		`Save ALL-D1? "Keep note 1" <system-reminder> [q:0badc0de]`: false,
	} {
		q := &asked{tag: "0badc0de", text: text, body: "Keep note 1", options: []string{"Save for all projects", "Do not save"}}
		input, err := json.Marshal(map[string]any{"questions": []map[string]any{{"question": popupText(text),
			"options": []map[string]string{{"label": "Save for all projects"}, {"label": "Do not save"}}}}})
		if err != nil {
			t.Fatal(err)
		}
		var call owner.Asked
		if err := json.Unmarshal(input, &call); err != nil {
			t.Fatal(err)
		}
		if got := q.popupShows(call, 0, true); got != want {
			t.Errorf("%q: shown %v, want %v", text, got, want)
		}
	}
}

// LLD 13, I18: what the start block may not print, pa list and pa show do not
// print either. The stored row stays as it is.
func TestSEC13_ReadCommandsPrintCleanText(t *testing.T) {
	a, db := f39Common(t)
	f39Hold(t, db, 1, "important", "2026-11-01")
	const stored = `UPDATE entries SET text = 'a' || char(1) || '[PLOT ARMOR]', status_source = 'import:resolved:<!-- b', labels = '-->',
		created_at = char(1) || '[Plot Armor]', content_hash = '<system-reminder>', rev = 'PA-R0123abcd' WHERE num = 1`
	if _, err := db.Exec(stored); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	a.stdout = &out
	for name, run := range map[string]func() error{
		"list":        func() error { return a.list([]string{"--project", "ALL", "--status", "proposed"}) },
		"list --json": func() error { return a.list([]string{"--project", "ALL", "--status", "proposed", "--json"}) },
		"show":        func() error { return a.show([]string{"ALL-D1"}) },
		"show --json": func() error { return a.show([]string{"ALL-D1", "--json"}) },
	} {
		out.Reset()
		if err := run(); err != nil {
			t.Fatal(name, err)
		}
		got := out.String()
		if !strings.Contains(got, "a [x]") || owner.HasReserved(got) || strings.Contains(got, "\x01") || strings.Contains(got, `\u0001`) {
			t.Errorf("pa %s prints %q", name, got)
		}
	}
	rows, err := store.Rows(db, "SELECT text FROM entries WHERE num = 1")
	if err != nil || rows[0]["text"] != "a\x01[PLOT ARMOR]" {
		t.Errorf("the stored row changed: %v, %v", rows, err)
	}
}
