package cli

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// TestF39LostRace: another writer changes the store between the read of the
// deferred questions and their write transaction (contract f39 B6).
func TestF39LostRace(t *testing.T) {
	const ask = `INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at)
		VALUES (?1, ?1, ?2, '["all"]', 1, 'seeded', '["a","b"]', 'pending', '2026-12-02T10:00:00.000Z')`
	for _, c := range []struct {
		name, change  string
		args          []any
		rows, ofEntry int // pending questions of the waiting entry: all, and made by the part
		free          int // places before the change; 0 is 1
	}{
		{name: "none", rows: 1, ofEntry: 1},
		// A place stays free, so only the check of the entry stops a second row.
		{name: "asked", change: ask, args: []any{"other", "ALL-D1"}, rows: 1, free: 2},
		{name: "full", change: ask, args: []any{"other", "ALL-D11"}},
		{name: "released", change: "UPDATE entries SET hold = 0 WHERE id = 'ALL-D1'"},
		{name: "rejected", change: "UPDATE entries SET status = 'rejected' WHERE id = 'ALL-D1'"},
	} {
		t.Run(c.name, func(t *testing.T) {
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
			defer db.Close()
			exec := func(q string, args ...any) {
				if _, err := db.Exec(q, args...); err != nil {
					t.Fatal(err)
				}
			}
			// D1 waits, D2 to the last one hold a pending question, the rest is not held.
			last := maxPending + 1 - max(c.free, 1)
			for n := 1; n <= 11; n++ {
				id, hold := "ALL-D"+strconv.Itoa(n), 1
				if n > last {
					hold = 0
				}
				exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
					trust, origin, created_at, changed_at, changed_chain, content_hash) VALUES (?, 1, ?, 'rule', ?, 'why', '',
					0, 'important', 'proposed', ?, 'claude', 'distiller', '2026-12-02', '2026-12-02', 'distiller', '')`,
					id, n, "Keep note "+id, hold)
				if n >= 2 && n <= last {
					exec(ask, "q"+id, id)
				}
			}
			logged := 0
			a := &app{home: home, now: now, files: []string{path}, logEvent: func(ev string, _ map[string]any) {
				if ev == "question" {
					logged++
				}
			}}
			old := beforeDeferred
			t.Cleanup(func() { beforeDeferred = old })
			beforeDeferred = func() {
				if c.change != "" {
					exec(c.change, c.args...)
				}
			}
			if err := a.deferredQuestions(); err != nil {
				t.Fatal(err)
			}
			var rows int
			if err := db.QueryRow("SELECT COUNT(*) FROM questions WHERE entry_id = 'ALL-D1' AND status = 'pending'").
				Scan(&rows); err != nil {
				t.Fatal(err)
			}
			if rows != c.rows || logged != c.ofEntry {
				t.Errorf("%d rows and %d log lines, want %d and %d", rows, logged, c.rows, c.ofEntry)
			}
		})
	}
}

// TestF39OneBadProject: a project folder that cannot be read gives an error and
// does not stop the questions of the other store files.
func TestF39OneBadProject(t *testing.T) {
	home, root, now := t.TempDir(), t.TempDir(), time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	t.Setenv("PA_CLAUDE_HOME", t.TempDir())
	if err := paths.Ensure(home); err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureCommon(home, now); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "CLAUDE.md"), 0o700); err != nil { // a folder, so no read
		t.Fatal(err)
	}
	common, err := store.OpenWrite(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer common.Close()
	if _, err := common.Exec(`INSERT INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (2, ?, 'BAD', 'bad', 'bad-1', '2026-12-02')`, root); err != nil {
		t.Fatal(err)
	}
	project, err := store.OpenProject(home, store.Project{ID: 2, Prefix: "BAD", Key: "bad-1"})
	if err != nil {
		t.Fatal(err)
	}
	defer project.Close()
	for id, db := range map[string]*sql.DB{"BAD-D1": project, "ALL-D1": common} {
		if _, err := db.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status,
			hold, trust, origin, created_at, changed_at, changed_chain, content_hash) VALUES (?, ?, 1, 'rule',
			'Keep a note', 'why', '', 0, 'important', 'proposed', 1, 'claude', 'distiller', '2026-12-02', '2026-12-02',
			'distiller', '')`, id, map[string]int{"BAD-D1": 2, "ALL-D1": 1}[id]); err != nil {
			t.Fatal(err)
		}
	}
	a := &app{home: home, now: now, files: []string{store.Path(home, "bad-1"), store.Path(home, "common")},
		logEvent: func(string, map[string]any) {}}
	if err := a.deferredQuestions(); err == nil || !strings.Contains(err.Error(), "bad-1") {
		t.Errorf("error %v does not name the file of the bad project", err)
	}
	var rows int
	if err := common.QueryRow("SELECT COUNT(*) FROM questions WHERE entry_id = 'ALL-D1' AND status = 'pending'").
		Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Errorf("%d questions in the good file, want 1", rows)
	}
}

// TestF39OverLimit: with more than 10 pending questions there is no free place
// (a negative LIMIT would mean no limit in SQLite).
func TestF39OverLimit(t *testing.T) {
	a, db := f39Common(t)
	for n := 1; n <= maxPending+3; n++ {
		f39Hold(t, db, n, "important", "2026-11-01")
		if n <= maxPending+1 {
			if _, err := db.Exec(`INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at)
				VALUES (?1, ?1, ?2, '["all"]', 1, 'seeded', '["a","b"]', 'pending', '2026-12-02')`,
				"q"+strconv.Itoa(n), "ALL-D"+strconv.Itoa(n)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got, want := f39Asked(t, a, db), "D1 D2 D3 D4 D5 D6 D7 D8 D9 D10 D11"; got != want {
		t.Errorf("asked %s, want %s", got, want)
	}
}

// TestF39UnverifiedQuote: with no verified source the question has the newest
// source quote.
func TestF39UnverifiedQuote(t *testing.T) {
	a, db := f39Common(t)
	f39Hold(t, db, 1, "important", "2026-11-01")
	for _, quote := range []string{"an older quote", "the newest quote"} {
		if _, err := db.Exec(`INSERT INTO sources (entry_id, quote, source_id, source_kind, verified, created_at)
			VALUES ('ALL-D1', ?, 's', 'claude', 0, '2026-11-01')`, quote); err != nil {
			t.Fatal(err)
		}
	}
	f39Asked(t, a, db)
	var text string
	if err := db.QueryRow("SELECT text FROM questions WHERE entry_id = 'ALL-D1'").Scan(&text); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, `"the newest quote"`) {
		t.Errorf("question %q does not have the newest quote", text)
	}
}
