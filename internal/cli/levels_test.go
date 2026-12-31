package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/mdsync"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// seedEntry stores one entry of a file; its id is <prefix>-D<num>.
func seedEntry(t *testing.T, path, prefix string, num int, priority, status, text string) string {
	t.Helper()
	id := fmt.Sprintf("%s-D%d", prefix, num)
	project := map[string]int{"ALL": 1, "AB": 2}[prefix]
	sqlRun(t, path, `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, trust,
		origin, created_at, changed_at, changed_chain, content_hash) VALUES (?, ?, ?, 'rule', ?, 'x', 0, ?, ?, 'owner',
		'pa_save', ?, 'then', 'c', 'h')`, id, project, num, text, priority, status, fmt.Sprintf("%04d", num))
	return id
}

func sqlRun(t *testing.T, path, q string, args ...any) {
	t.Helper()
	db, err := store.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

// guarded runs one UPDATE under the cap check and commits it when it passes.
func guarded(t *testing.T, path string, common bool, q string, args ...any) error {
	t.Helper()
	db, err := store.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := guardLevels(tx, common, func() error {
		_, err := tx.Exec(q, args...)
		return err
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// fill seeds active entries, numbered from num, whose lines are bytes in total.
func fill(t *testing.T, path, prefix, priority string, num, bytes int) {
	t.Helper()
	for ; bytes > 0; num++ {
		size := min(bytes, 200)
		if bytes > 200 && bytes < 400 {
			size = bytes / 2
		}
		id := fmt.Sprintf("%s-D%d", prefix, num)
		seedEntry(t, path, prefix, num, priority, "active", textOfSize(id, priority == "critical", size))
		bytes -= size
	}
}

// textOfSize is a text that makes the line of an entry exactly size bytes.
func textOfSize(id string, critical bool, size int) string {
	var empty string
	if critical {
		empty, _ = mdsync.Line(mdsync.Entry{ID: id})
	} else {
		empty = commonLine(startEntry{id: id, kind: "rule", trust: "owner"})
	}
	return strings.Repeat("x", size-len(empty)-1)
}

func TestR_pa_1_CapOfEachLevel(t *testing.T) {
	for _, c := range []struct {
		name, prefix, priority string
		max                    int
	}{
		{"project", "AB", "critical", projectMDMax},
		{"user", "ALL", "critical", userMDMax},
		{"common", "ALL", "important", commonMax},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, _ := mdFixture(t)
			path, common := store.Path(home, "ab"), c.prefix == "ALL"
			if common {
				path = store.Path(home, "common")
			}
			sqlRun(t, path, "UPDATE entries SET status = 'archived'")
			critical := c.priority == "critical"
			fill(t, path, c.prefix, c.priority, 11, c.max-100)
			second := seedEntry(t, path, c.prefix, 90, c.priority, "proposed", textOfSize(c.prefix+"-D90", critical, 101))
			activate := "UPDATE entries SET status = 'active' WHERE id = ?"

			err := guarded(t, path, common, activate, second)
			var full *levelFull
			if !errors.As(err, &full) || full.level.name != c.name || full.used != c.max-100 || full.level.max != c.max {
				t.Fatalf("one byte over: %v %+v", err, full)
			}
			sqlRun(t, path, "UPDATE entries SET text = substr(text, 2) WHERE id = ?", second)
			if err := guarded(t, path, common, activate, second); err != nil {
				t.Fatalf("exactly the cap: %v", err)
			}

			// Over its cap: a removal passes, an addition does not.
			sqlRun(t, path, "UPDATE entries SET text = text || 'xxxxxxxxxx' WHERE id = ?", second)
			third := seedEntry(t, path, c.prefix, 91, c.priority, "proposed", "t")
			if err := guarded(t, path, common, activate, third); !errors.As(err, &full) {
				t.Fatalf("addition to a set over its cap: %v", err)
			}
			if err := guarded(t, path, common, "UPDATE entries SET why = '' WHERE id = ?", second); err != nil {
				t.Fatalf("a change that adds nothing: %v", err)
			}
			if err := guarded(t, path, common, "UPDATE entries SET status = 'archived' WHERE id = ?", c.prefix+"-D11"); err != nil {
				t.Fatalf("removal: %v", err)
			}
		})
	}
}

func TestR_pa_52_OneQuestionForEachLevel(t *testing.T) {
	home, _ := mdFixture(t)
	a := &app{home: home, files: []string{store.Path(home, "common"), store.Path(home, "ab")},
		logEvent: func(string, map[string]any) {}}
	ask := func(path string, l level) *question {
		q, err := a.askLevelFull(&levelFull{level: l, used: 7, path: path}, "AB-D1")
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	common, project := store.Path(home, "common"), store.Path(home, "ab")
	user, other, own := levelsOf(true)[0], levelsOf(true)[1], levelsOf(false)[0]
	one, two, three := ask(common, user), ask(common, other), ask(project, own)
	if one.ID == two.ID || two.ID == three.ID || ask(common, user).ID != one.ID || ask(project, own).ID != three.ID {
		t.Fatalf("%s %s %s", one.ID, two.ID, three.ID)
	}
	want := "The critical list of ab is full (7 of 5200 bytes). Demote or end an entry before AB-D1 can be added? [q:" + three.Tag + "]"
	if three.Text != want || strings.Join(three.Options, "/") != "Show me the list/Not now" || three.Strict {
		t.Fatalf("%q %v", three.Text, three.Options)
	}
	rows, err := query(project, "SELECT 1 FROM questions WHERE entry_id IS NULL AND chain IS NULL AND status = 'pending'")
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
}
