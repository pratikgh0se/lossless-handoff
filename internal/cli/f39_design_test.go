package cli

// One test for each design section in the scope of f39.

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// f39Common gives an app whose only store file is a new common file.
func f39Common(t *testing.T) (*app, *sql.DB) {
	t.Helper()
	home, now := t.TempDir(), time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	t.Setenv("PA_CLAUDE_HOME", t.TempDir())
	if err := paths.Ensure(home); err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureCommon(home, now); err != nil {
		t.Fatal(err)
	}
	path := store.Path(home, "common")
	db, err := store.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &app{home: home, now: now, files: []string{path}, logEvent: func(string, map[string]any) {}}, db
}

// f39Hold stores the held distiller entry ALL-D<n> with no question.
func f39Hold(t *testing.T, db *sql.DB, n int, priority, created string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
		trust, origin, created_at, changed_at, changed_chain, content_hash) VALUES (?, 1, ?, 'rule', ?, 'why', '', 0, ?,
		'proposed', 1, 'claude', 'distiller', ?, ?, 'distiller', '')`,
		fmt.Sprintf("ALL-D%d", n), n, fmt.Sprintf("Keep note %d", n), priority, created, created); err != nil {
		t.Fatal(err)
	}
}

// f39Asked gives the ids of the entries with a pending question, by number.
func f39Asked(t *testing.T, a *app, db *sql.DB) string {
	t.Helper()
	if err := a.deferredQuestions(); err != nil {
		t.Fatal(err)
	}
	rows, err := store.Rows(db, `SELECT e.id FROM entries e JOIN questions q ON q.entry_id = e.id
		WHERE q.status = 'pending' ORDER BY e.num`)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range rows {
		ids = append(ids, strings.TrimPrefix(fmt.Sprint(r["id"]), "ALL-"))
	}
	return strings.Join(ids, " ")
}

// LLD 4.8: at most 10 pending distiller questions; nightly asks when a place is free.
func TestSEC4_8_DeferredQuestions(t *testing.T) {
	a, db := f39Common(t)
	for n := 1; n <= 12; n++ { // D12 is the oldest
		f39Hold(t, db, n, "important", fmt.Sprintf("2026-11-%02d", 30-n))
	}
	const first = "D3 D4 D5 D6 D7 D8 D9 D10 D11 D12"
	for range 2 { // a second run adds none
		if got := f39Asked(t, a, db); got != first {
			t.Fatalf("asked %s, want %s", got, first)
		}
	}
	for _, q := range []string{
		"UPDATE questions SET status = 'answered', answered_at = '2026-12-02' WHERE entry_id = 'ALL-D5'",
		"UPDATE entries SET status = 'rejected', hold = 0 WHERE id = 'ALL-D5'",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := f39Asked(t, a, db), "D2 D3 D4 D6 D7 D8 D9 D10 D11 D12"; got != want {
		t.Errorf("after an answer: asked %s, want %s", got, want)
	}
}

// LLD 4.10: the reasons pick the template and the options, and a question of the
// distiller or of nightly belongs to no chain.
func TestSEC4_10_DistillerQuestion(t *testing.T) {
	a, db := f39Common(t)
	f39Hold(t, db, 1, "important", "2026-11-01")
	f39Hold(t, db, 2, "critical", "2026-11-02")
	f39Asked(t, a, db)
	for id, want := range map[string][3]string{
		"ALL-D1": {`["all"]`, "Save ALL-D1 for all your projects?", `["Save for all projects","Only this project","Do not save"]`},
		"ALL-D2": {`["critical","all"]`, "Save ALL-D2 as a critical rule for all your projects?",
			`["All projects, critical","All projects, important","Only this project, critical","Do not save"]`},
	} {
		rows, err := store.Rows(db, "SELECT chain, reasons, text, options, strict FROM questions WHERE entry_id = ?", id)
		if err != nil || len(rows) != 1 {
			t.Fatalf("%s: rows %v, error %v", id, rows, err)
		}
		r := rows[0]
		if r["chain"] != nil || r["strict"] != int64(1) || r["reasons"] != want[0] || r["options"] != want[2] ||
			!strings.HasPrefix(fmt.Sprint(r["text"]), want[1]) {
			t.Errorf("%s: question %v, want %v with no chain", id, r, want)
		}
	}

	if got := (&stored{chain: "c1", fence: func() error { return nil }}).questionChain(); got != nil {
		t.Errorf("chain of a distiller question: %v, want none", got)
	}
	if got := (&stored{chain: "c1"}).questionChain(); got != "c1" {
		t.Errorf("chain of a pa save question: %v, want c1", got)
	}
}
