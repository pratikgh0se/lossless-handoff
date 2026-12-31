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
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// sweepAdd inserts one entry into the store file of key.
func sweepAdd(t *testing.T, home, key, id, kind, status, text string) {
	t.Helper()
	db, err := store.OpenWrite(store.Path(home, key))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, trust,
		origin, created_at, changed_at, changed_chain, content_hash) VALUES (?, ?, ?, ?, ?, ?, 0, 'normal', ?, 'owner',
		'pa_save', 'then', 'then', 'c', ?)`, id, map[string]int{"common": 1, "ab": 2, "cd": 3}[key], id[len(id)-1:], kind, text,
		strings.Join(textrules.Tokens(text), " "), status, id); err != nil {
		t.Fatal(err)
	}
}

// sweepHome is mdFixture (AB-D1 "run the tests" in ab) with a second project cd.
func sweepHome(t *testing.T) string {
	t.Helper()
	home, _ := mdFixture(t)
	db, err := store.OpenProject(home, store.Project{ID: 3, Key: "cd", Prefix: "CD"})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	return home
}

// sweepPairs runs the night job and returns the ids of each level_duplicate line, sorted.
func sweepPairs(t *testing.T, home string) (pairs []string) {
	t.Helper()
	mdRun(t, "nightly", "--no-backup")
	for _, m := range sweepLines(t, home, "level_duplicate") {
		var ids []string
		for _, id := range m["ids"].([]any) {
			ids = append(ids, id.(string))
		}
		slices.Sort(ids)
		pairs = append(pairs, strings.Join(ids, "+"))
	}
	slices.Sort(pairs)
	return pairs
}

func sweepLines(t *testing.T, home, ev string) (lines []map[string]any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "logs", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil && m["ev"] == ev {
			lines = append(lines, m)
		}
	}
	return lines
}

func sweepDump(t *testing.T, home string) string {
	t.Helper()
	var all []any
	for _, key := range []string{"common", "ab", "cd"} {
		all = append(all, f28Rows(t, store.Path(home, key), "SELECT * FROM entries ORDER BY id"))
	}
	return fmt.Sprint(all)
}

func TestR_pa_6_OneLinePerPairAndNoRowChanges(t *testing.T) {
	home := sweepHome(t)
	sweepAdd(t, home, "common", "ALL-D1", "rule", "active", "Run the tests.")
	sweepAdd(t, home, "cd", "CD-D1", "rule", "active", "run the tests")
	// Duplicates by the tokens, not by the text.
	sweepAdd(t, home, "ab", "AB-D2", "rule", "active", "rotate staging certificate every quarter")
	sweepAdd(t, home, "cd", "CD-D2", "rule", "active", "every quarter rotate the staging certificate")
	before := sweepDump(t, home)
	want := []string{"AB-D1+ALL-D1", "AB-D1+CD-D1", "AB-D2+CD-D2", "ALL-D1+CD-D1"}
	if got := sweepPairs(t, home); !slices.Equal(got, want) {
		t.Errorf("pairs %v, want %v", got, want)
	}
	if after := sweepDump(t, home); after != before {
		t.Errorf("rows changed:\n%s\n%s", before, after)
	}
}

func TestR_pa_6_NoLineWithoutAnActivePairAtTwoLevels(t *testing.T) {
	home := sweepHome(t)
	for i, status := range []string{"proposed", "rejected", "archived"} {
		sweepAdd(t, home, "common", fmt.Sprintf("ALL-D%d", i+1), "rule", status, "run the tests")
	}
	sweepAdd(t, home, "ab", "AB-D2", "rule", "active", "run the tests") // one level with AB-D1
	sweepAdd(t, home, "cd", "CD-D1", "rule", "active", "pin the compiler version")
	if got := sweepPairs(t, home); len(got) != 0 {
		t.Errorf("pairs %v", got)
	}
}

func TestR_pa_62_TwoKindsMakeNoPair(t *testing.T) {
	home := sweepHome(t)
	sweepAdd(t, home, "common", "ALL-D1", "decision", "active", "run the tests")
	sweepAdd(t, home, "cd", "CD-T1", "task", "active", "run the tests")
	if got := sweepPairs(t, home); len(got) != 0 {
		t.Errorf("pairs %v", got)
	}
}

func TestR_pa_62_LineHoldsBothIDsAndNoSkippedPart(t *testing.T) {
	home := sweepHome(t)
	sweepAdd(t, home, "cd", "CD-D1", "rule", "active", "run the tests")
	if got := sweepPairs(t, home); !slices.Equal(got, []string{"AB-D1+CD-D1"}) {
		t.Errorf("pairs %v", got)
	}
	skipped := sweepLines(t, home, "nightly_part_skipped")
	if len(skipped) == 0 {
		t.Fatal("no nightly_part_skipped line")
	}
	for _, m := range skipped {
		if m["part"] == "level_sweep" {
			t.Errorf("skipped: %v", m)
		}
	}
}
