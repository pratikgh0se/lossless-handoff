package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

func cleanExec(t *testing.T, home, key, query string, args ...any) {
	t.Helper()
	db, err := store.OpenWrite(store.Path(home, key))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

// cleanHome is sweepHome with the live chat "live" and the dead chat "dead".
func cleanHome(t *testing.T) string {
	t.Helper()
	home := sweepHome(t)
	for chain, seen := range map[string]string{"live": "2026-12-02T09:00:00.000Z", "dead": "2026-11-30T09:00:00.000Z"} {
		cleanExec(t, home, "common", "INSERT INTO chains (chain, created_at) VALUES (?, 'then')", chain)
		cleanExec(t, home, "common", `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at)
			VALUES (?1, ?1, '', '', 'then', ?2)`, chain, seen)
	}
	return home
}

func cleanQuestion(t *testing.T, home, key, id string, entry, conflict, chain any, reasons string) {
	t.Helper()
	cleanExec(t, home, key, `INSERT INTO questions (id, tag, entry_id, conflict_id, chain, reasons, strict, text,
		options, status, asked_at) VALUES (?1, ?1, ?2, ?3, ?4, ?5, 0, 'q', '["a","b"]', 'pending', 'then')`,
		id, entry, conflict, chain, reasons)
}

// cleanRows gives "status chain" of each question of the file, by id.
func cleanRows(t *testing.T, home, key string) map[string]string {
	t.Helper()
	rows, err := query(store.Path(home, key), "SELECT id, status, COALESCE(chain, '-') AS chain FROM questions")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range rows {
		out[fmt.Sprint(r["id"])] = fmt.Sprint(r["status"], " ", r["chain"])
	}
	return out
}

func TestR_pa_141_QuestionsOfDeadAndLiveChats(t *testing.T) {
	home := cleanHome(t)
	sweepAdd(t, home, "cd", "CD-D1", "rule", "proposed", "one")
	sweepAdd(t, home, "cd", "CD-D2", "rule", "proposed", "two")
	cleanQuestion(t, home, "cd", "entry-dead", "CD-D1", nil, "dead", `["critical"]`)
	cleanQuestion(t, home, "cd", "entry-live", "CD-D2", nil, "live", `["critical"]`)
	cleanQuestion(t, home, "common", "link-dead", nil, nil, "dead", `["link","project:2"]`)
	cleanQuestion(t, home, "common", "full-dead", nil, nil, "dead", `["linked_full","project:2"]`)
	cleanQuestion(t, home, "common", "link-live", nil, nil, "live", `["link","project:3"]`)
	cleanQuestion(t, home, "common", "full-live", nil, nil, "live", `["linked_full","project:3"]`)
	cleanQuestion(t, home, "common", "usage-dead", nil, nil, "dead", `["usage"]`)
	mdRun(t, "nightly", "--no-backup")
	got := fmt.Sprint(cleanRows(t, home, "cd"), cleanRows(t, home, "common"))
	want := fmt.Sprint(map[string]string{"entry-dead": "pending -", "entry-live": "pending live"},
		map[string]string{"link-dead": "moot dead", "full-dead": "moot dead", "link-live": "pending live",
			"full-live": "pending live", "usage-dead": "pending -"})
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

// cleanConflict makes in ab a held critical entry id with a conflict question
// against old.
func cleanConflict(t *testing.T, home, id, old string) {
	t.Helper()
	sweepAdd(t, home, "ab", id, "rule", "proposed", "new "+id)
	cleanExec(t, home, "ab", "UPDATE entries SET hold = 1, priority = 'critical' WHERE id = ?", id)
	cleanExec(t, home, "ab", `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES (?1, ?2, ?3, 'contradiction', 1, 'polarity', 'open', 'then')`, "c-"+id, id, old)
	cleanQuestion(t, home, "ab", "q-"+id, id, "c-"+id, "live", `["conflict","critical"]`)
}

func TestR_pa_141_ConflictQuestionWithAnEndedOldEntry(t *testing.T) {
	home := cleanHome(t)
	// The old entries are in another file. 3 and 4 moved to an active and to an ended copy.
	sweepAdd(t, home, "cd", "CD-D1", "rule", "active", "old one")
	sweepAdd(t, home, "cd", "CD-D2", "rule", "proposed", "old two")
	sweepAdd(t, home, "cd", "CD-D3", "rule", "archived", "old three")
	sweepAdd(t, home, "cd", "CD-D4", "rule", "archived", "old four")
	sweepAdd(t, home, "cd", "CD-D5", "rule", "archived", "old five")
	sweepAdd(t, home, "cd", "CD-D6", "rule", "rejected", "old six")
	sweepAdd(t, home, "common", "ALL-D1", "rule", "active", "copy three")
	sweepAdd(t, home, "common", "ALL-D2", "rule", "archived", "copy four")
	cleanExec(t, home, "cd", "UPDATE entries SET moved_to = 'ALL-D1' WHERE id = 'CD-D3'")
	cleanExec(t, home, "cd", "UPDATE entries SET moved_to = 'ALL-D2' WHERE id = 'CD-D4'")
	for i := 1; i <= 6; i++ {
		cleanConflict(t, home, fmt.Sprintf("AB-D%d", i+1), fmt.Sprintf("CD-D%d", i))
	}
	mdRun(t, "nightly", "--no-backup")
	rows := cleanRows(t, home, "ab")
	for id, want := range map[string]string{"q-AB-D2": "pending", "q-AB-D3": "pending", "q-AB-D4": "pending",
		"q-AB-D5": "moot", "q-AB-D6": "moot", "q-AB-D7": "moot"} {
		if got, _, _ := strings.Cut(rows[id], " "); got != want {
			t.Errorf("%s: %q, want %s", id, rows[id], want)
		}
	}
	closed, err := query(store.Path(home, "ab"), "SELECT id FROM conflicts WHERE status = 'moot' ORDER BY id")
	if err != nil || fmt.Sprint(closed) != "[map[id:c-AB-D5] map[id:c-AB-D6] map[id:c-AB-D7]]" {
		t.Errorf("conflicts %v %v", closed, err)
	}
	// The held entry asks its next question in the same run.
	next, err := query(store.Path(home, "ab"), `SELECT entry_id FROM questions WHERE status = 'pending'
		AND conflict_id IS NULL ORDER BY entry_id`)
	if err != nil || fmt.Sprint(next) != "[map[entry_id:AB-D5] map[entry_id:AB-D6] map[entry_id:AB-D7]]" {
		t.Errorf("next questions %v %v", next, err)
	}
}

// cleanChecker configures a gate 2 checker.
func cleanChecker(t *testing.T, home, path string) {
	t.Helper()
	data := fmt.Sprintf(`{"mode":"live","gate2_checker":%q}`, path)
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestR_pa_142_ConfiguredCheckerStarts(t *testing.T) {
	home := cleanHome(t)
	t.Setenv("PA_NO_SPAWN", "1") // holds back `pa job run` only
	dir := t.TempDir()
	program, mark := filepath.Join(dir, "check"), filepath.Join(dir, "ran")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho ran > '"+mark+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cleanChecker(t, home, program)
	mdRun(t, "nightly", "--no-backup")
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if data, _ := os.ReadFile(mark); string(data) == "ran\n" {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the checker did not run")
		}
	}
}

func TestR_pa_142_CheckerIsTheLastStep(t *testing.T) {
	steps := (&app{}).nightSteps(true, new(bool))
	if last := steps[len(steps)-1].name; last != "gate2_checker" {
		t.Errorf("last step %s", last)
	}
}

func TestR_pa_142_NoCheckerNoError(t *testing.T) {
	home := cleanHome(t)
	mdRun(t, "nightly", "--no-backup")
	for _, m := range sweepLines(t, home, "error") {
		t.Errorf("error line %v", m)
	}
	for _, m := range sweepLines(t, home, "nightly_part_skipped") {
		if m["part"] == "gate2_checker" || m["part"] == "question_normalisation" {
			t.Errorf("skipped %v", m)
		}
	}
	a := &app{home: home}
	if err := a.startChecker(); err != nil {
		t.Errorf("no checker: %v", err)
	}
	cleanChecker(t, home, filepath.Join(home, "missing"))
	if err := a.startChecker(); err == nil {
		t.Error("a checker that cannot start must give an error")
	}
}
