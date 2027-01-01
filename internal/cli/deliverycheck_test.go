package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// deliveryFixture is a chat "c" with the session "s" and its transcript path.
func deliveryFixture(t *testing.T) (home, transcript string) {
	t.Helper()
	home, root := mdFixture(t) // PA_NOW is 2026-12-02T10:00:00Z
	transcript = filepath.Join(os.Getenv("PA_CLAUDE_HOME"), "projects", "slug", "s.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	mdExec(t, home, "INSERT INTO chains (chain, created_at) VALUES ('c', 'then')")
	mdExec(t, home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
		VALUES ('s', 'c', ?, ?, 'then', '2026-12-02T09:00:00.000Z', 1)`, transcript, root)
	return home, transcript
}

func deliveryReceipt(t *testing.T, home, id, ts, chain string) {
	t.Helper()
	mdExec(t, home, `INSERT INTO receipts (id, ts, hook, sid, chain, cycle, bytes, items, scope, sha256, marker)
		VALUES (?1, ?2, 'start', 's', ?3, 1, 1, '[]', '[]', 'h', 'PA-R' || ?1)`, id, ts, chain)
}

// deliveryRecord is one transcript line that holds the marker of the receipt id.
func deliveryRecord(record, kind, event, ts, id string) string {
	data, _ := json.Marshal(map[string]any{"type": record, "timestamp": ts, "attachment": map[string]any{
		"type": kind, "hookEvent": event, "content": []string{"[Plot Armor] AB · PA-R" + id + "\nrules"}}})
	return string(data) + "\n"
}

func deliveredLine(event, ts, id string) string {
	return deliveryRecord("attachment", "hook_additional_context", event, ts, id)
}

// deliveryLines runs the night job and gives "receipt delivered" of each line.
func deliveryLines(t *testing.T, home string) string {
	t.Helper()
	mdRun(t, "nightly", "--no-backup")
	var out []string
	for _, m := range sweepLines(t, home, "delivery_check") {
		out = append(out, fmt.Sprint(m["receipt"], " ", m["delivered"]))
	}
	return fmt.Sprint(out)
}

func TestR_pa_151_OnlyAHookContextRecordWithinSixtySecondsCounts(t *testing.T) {
	home, transcript := deliveryFixture(t)
	const sent, soon = "2026-12-02T09:00:00.000Z", "2026-12-02T09:00:05.000Z"
	cases := []struct{ id, line string }{
		{"01", deliveredLine("SessionStart", soon, "01")},
		{"02", deliveredLine("UserPromptSubmit", "2026-12-02T09:01:00.000Z", "02")},
		{"03", deliveredLine("SessionStart", "2026-12-02T09:01:00.001Z", "03")},
		{"04", deliveredLine("SessionStart", "2026-12-02T08:59:59.999Z", "04")},
		{"05", deliveredLine("PostToolUse", soon, "05")},
		{"06", deliveryRecord("attachment", "hook_success", "SessionStart", soon, "06")},
		{"07", deliveryRecord("user", "hook_additional_context", "SessionStart", soon, "07")},
		{"08", deliveredLine("SessionStart", soon, "other")},
		{"09", deliveredLine("SessionStart", sent, "09")},
	}
	data := "not json hook_additional_context\n"
	for _, c := range cases {
		deliveryReceipt(t, home, c.id, sent, "c")
		data += c.line
	}
	if err := os.WriteFile(transcript, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "[01 true 02 true 03 false 04 false 05 false 06 false 07 false 08 false 09 true]"
	if got := deliveryLines(t, home); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if m := sweepLines(t, home, "delivery_check")[0]; m["sid"] != "s" || m["chain"] != "c" {
		t.Errorf("sid %v chain %v", m["sid"], m["chain"])
	}
}

func TestR_pa_151_ReceiptsOfTheLast24Hours(t *testing.T) {
	home, _ := deliveryFixture(t) // no transcript file
	deliveryReceipt(t, home, "old", "2026-12-01T09:59:59.999Z", "c")
	deliveryReceipt(t, home, "edge", "2026-12-01T10:00:00.000Z", "c")
	deliveryReceipt(t, home, "new", "2026-12-02T09:00:00.000Z", "c")
	if got, want := deliveryLines(t, home), "[edge false new false]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A receipt whose 60 seconds are not over waits for the next run, when it has no
// record yet.
func TestR_pa_151_EachReceiptGetsOneLine(t *testing.T) {
	home, transcript := deliveryFixture(t)
	deliveryReceipt(t, home, "early", "2026-12-02T09:00:00.000Z", "c")
	deliveryReceipt(t, home, "full", "2026-12-02T09:59:00.000Z", "c")
	deliveryReceipt(t, home, "young", "2026-12-02T09:59:00.001Z", "c")
	deliveryReceipt(t, home, "quick", "2026-12-02T09:59:50.000Z", "c")
	records := deliveredLine("SessionStart", "2026-12-02T09:59:51.000Z", "quick")
	write := func() {
		t.Helper()
		if err := os.WriteFile(transcript, []byte(records), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	want := "early false full false quick true"
	if got := deliveryLines(t, home); got != "["+want+"]" {
		t.Errorf("first run: got %s, want [%s]", got, want)
	}
	deliveryReceipt(t, home, "last", "2026-12-02T09:59:55.000Z", "c")
	deliveryReceipt(t, home, "spooled", "2026-12-02T08:00:00.000Z", "c") // older than the last run
	t.Setenv("PA_NOW", "2026-12-02T10:00:10Z")
	records += deliveredLine("SessionStart", "2026-12-02T10:00:00.001Z", "young")
	write()
	want += " spooled false young true"
	if got := deliveryLines(t, home); got != "["+want+"]" {
		t.Errorf("second run: got %s, want [%s]", got, want)
	}
	// The next night starts more than an hour late.
	t.Setenv("PA_NOW", "2026-12-03T11:10:00Z")
	want += " last false"
	for range 2 {
		if got := deliveryLines(t, home); got != "["+want+"]" {
			t.Errorf("late night: got %s, want [%s]", got, want)
		}
	}
}

// A damaged record of the last run is reported one time and written again.
func TestR_pa_151_ADamagedRecordOfTheLastRunStopsNoCheck(t *testing.T) {
	home, _ := deliveryFixture(t)
	deliveryReceipt(t, home, "a", "2026-12-02T09:00:00.000Z", "c")
	mdExec(t, home, "INSERT INTO meta (k, v) VALUES ('delivery_checked', '{')")
	if code := Run([]string{"nightly", "--no-backup"}, os.Stdout, os.Stderr); code == 0 {
		t.Error("exit 0 with a damaged record")
	}
	if got, want := deliveryLines(t, home), "[a false]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestR_pa_151_TranscriptsOfTheChat(t *testing.T) {
	home, transcript := deliveryFixture(t)
	const sent, soon = "2026-12-02T09:00:00.000Z", "2026-12-02T09:00:05.000Z"
	// A second session of the chat, and one of another chat.
	mdExec(t, home, "INSERT INTO chains (chain, created_at) VALUES ('d', 'then')")
	for sid, chain := range map[string]string{"s2": "c", "x": "d"} {
		path := filepath.Join(filepath.Dir(transcript), sid+".jsonl")
		mdExec(t, home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at)
			VALUES (?, ?, ?, '/', 'then', ?)`, sid, chain, path, sent)
		id := map[string]string{"s2": "second", "x": "foreign"}[sid]
		if err := os.WriteFile(path, []byte(deliveredLine("SessionStart", soon, id)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	deliveryReceipt(t, home, "foreign", sent, "c")
	deliveryReceipt(t, home, "second", sent, "c")
	// The chain of this receipt was merged into "c": no session has it now.
	deliveryReceipt(t, home, "third", sent, "s")
	if err := os.WriteFile(transcript, []byte(deliveredLine("SessionStart", soon, "third")), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := deliveryLines(t, home), "[foreign false second true third true]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestR_pa_151_AnUnreadableTranscriptStillGivesEachLine(t *testing.T) {
	home, transcript := deliveryFixture(t)
	if err := os.Mkdir(transcript, 0o700); err != nil {
		t.Fatal(err)
	}
	deliveryReceipt(t, home, "a", "2026-12-02T09:00:00.000Z", "c")
	deliveryReceipt(t, home, "b", "2026-12-02T09:00:01.000Z", "c")
	if code := Run([]string{"nightly", "--no-backup"}, os.Stdout, os.Stderr); code == 0 {
		t.Error("exit 0 with a transcript that cannot be read")
	}
	if got := len(sweepLines(t, home, "delivery_check")); got != 2 {
		t.Errorf("%d delivery_check lines, want 2", got)
	}
}
