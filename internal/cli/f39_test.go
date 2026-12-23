package cli

import (
	"strconv"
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
	}{
		{name: "none", rows: 1, ofEntry: 1},
		{name: "asked", change: ask, args: []any{"other", "ALL-D1"}, rows: 1},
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
			// D1 waits, D2 to D10 hold nine questions, D11 is not held.
			for n := 1; n <= 11; n++ {
				id, hold := "ALL-D"+strconv.Itoa(n), 1
				if n == 11 {
					hold = 0
				}
				exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
					trust, origin, created_at, changed_at, changed_chain, content_hash) VALUES (?, 1, ?, 'rule', ?, 'why', '',
					0, 'important', 'proposed', ?, 'claude', 'distiller', '2026-12-02', '2026-12-02', 'distiller', '')`,
					id, n, "Keep note "+id, hold)
				if n >= 2 && n <= 10 {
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
