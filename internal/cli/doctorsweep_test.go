package cli

import (
	"io"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// sweepCritical makes the entry id of the store file of key critical.
func sweepCritical(t *testing.T, home, key, id string) {
	t.Helper()
	db, err := store.OpenWrite(store.Path(home, key))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE entries SET priority = 'critical' WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
}

// sweepCount returns the status and count of the level_duplicate check.
func sweepCount(home string) (any, any) {
	c := (&app{home: home}).checkLevelDuplicate()
	return c["status"], c["count"]
}

// sweepPairsLogged returns the pairs of each level_sweep line.
func sweepPairsLogged(t *testing.T, home string) (pairs []float64) {
	t.Helper()
	for _, m := range sweepLines(t, home, "level_sweep") {
		pairs = append(pairs, m["pairs"].(float64))
	}
	return pairs
}

func TestR_pa_186_NoPairsGiveOneSweepLine(t *testing.T) {
	home := sweepHome(t)
	sweepPairs(t, home)
	if got := sweepPairsLogged(t, home); len(got) != 1 || got[0] != 0 {
		t.Errorf("level_sweep %v, want [0]", got)
	}
	if status, n := sweepCount(home); status != "ok" || n != 0 {
		t.Errorf("doctor %v %v, want ok 0", status, n)
	}
}

func TestR_pa_186_CriticalProjectEntryIsNotCounted(t *testing.T) {
	home := sweepHome(t)
	sweepCritical(t, home, "ab", "AB-D1")
	sweepAdd(t, home, "common", "ALL-D1", "rule", "active", "run the tests")
	sweepPairs(t, home)
	lines := sweepLines(t, home, "level_duplicate")
	if len(lines) != 1 || lines[0]["kept_critical"] != true {
		t.Errorf("level_duplicate %v", lines)
	}
	if got := sweepPairsLogged(t, home); len(got) != 1 || got[0] != 0 {
		t.Errorf("level_sweep %v, want [0]", got)
	}
	if status, n := sweepCount(home); status != "ok" || n != 0 {
		t.Errorf("doctor %v %v, want ok 0", status, n)
	}
}

func TestR_pa_186_OtherCriticalPairsAreCounted(t *testing.T) {
	for name, critical := range map[string][]string{
		"both":         {"common", "ALL-D1", "ab", "AB-D1"},
		"common only":  {"common", "ALL-D1"},
		"two projects": {"cd", "CD-D1"},
	} {
		t.Run(name, func(t *testing.T) {
			home := sweepHome(t)
			key, id := "common", "ALL-D1"
			if name == "two projects" {
				key, id = "cd", "CD-D1"
			}
			sweepAdd(t, home, key, id, "rule", "active", "run the tests")
			for i := 0; i < len(critical); i += 2 {
				sweepCritical(t, home, critical[i], critical[i+1])
			}
			sweepPairs(t, home)
			lines := sweepLines(t, home, "level_duplicate")
			if len(lines) != 1 || lines[0]["kept_critical"] != nil {
				t.Errorf("level_duplicate %v", lines)
			}
			if got := sweepPairsLogged(t, home); len(got) != 1 || got[0] != 1 {
				t.Errorf("level_sweep %v, want [1]", got)
			}
		})
	}
}

func TestR_pa_186_DoctorReadsTheNewestSweepLine(t *testing.T) {
	home := sweepHome(t)
	logEvent := newLogger(home, time.Now(), io.Discard)
	logEvent("level_duplicate", map[string]any{"ids": []string{"A-D1"}})
	logEvent("level_duplicate", map[string]any{"ids": []string{"A-D2"}})
	logEvent("level_duplicate", map[string]any{"ids": []string{"A-D3"}, "kept_critical": true})
	if status, n := sweepCount(home); status != "ok" || n != 2 {
		t.Errorf("no sweep line: doctor %v %v, want ok 2", status, n)
	}
	logEvent("level_sweep", map[string]any{"pairs": 7})
	logEvent("level_sweep", map[string]any{"pairs": 4})
	logEvent("level_duplicate", map[string]any{"ids": []string{"A-D4"}})
	if status, n := sweepCount(home); status != "ok" || n != 4 {
		t.Errorf("doctor %v %v, want ok 4", status, n)
	}
}
