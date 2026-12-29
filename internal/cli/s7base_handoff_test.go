package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// noteFixture is mdFixture with a live session s1 of chain c1 whose primary project is AB.
func noteFixture(t *testing.T) string {
	home, _ := mdFixture(t)
	mdExec(t, home, "INSERT INTO chains (chain, created_at) VALUES ('c1', 'then')")
	mdExec(t, home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
		VALUES ('s1', 'c1', 'x', 'x', 'then', '2026-12-02T10:00:00.000Z', 1)`)
	mdExec(t, home, `INSERT INTO chat_projects (chain, project_id, role, source, created_at)
		VALUES ('c1', 2, 'primary', 'x', 'then')`)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	return home
}

func noteRun(args ...string) (code int, out, errs string) {
	var o, e strings.Builder
	code = Run(append([]string{"handoff"}, args...), &o, &e)
	return code, o.String(), e.String()
}

func noteWrite(t *testing.T, extra ...string) string {
	t.Helper()
	code, out, errs := noteRun(append([]string{"write", "--title", "Finish the parser", "--next", "Write the parser tests"}, extra...)...)
	if code != 0 {
		t.Fatalf("exit %d %s %s", code, out, errs)
	}
	return out
}

func noteRows(t *testing.T, home, q string) []map[string]any {
	t.Helper()
	rows, err := query(store.Path(home, "ab"), q)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// openNotes counts the handoff entries of AB.
func openNotes(t *testing.T, home string) int {
	return len(noteRows(t, home, "SELECT 1 FROM entries WHERE kind = 'handoff'"))
}

func TestSEC6_1_HandoffPhraseAsksForAWrite(t *testing.T) {
	var a app
	a.home = noteFixture(t)
	head, err := a.promptHead(&startBlock{}, "please do handoff", "c1", nil, nil)
	if err != nil || len(head) != 1 || head[0].text != handoffReminder {
		t.Fatalf("%v %v", head, err)
	}
}

func TestSEC6_2_HandoffSecondWriteUpdatesTheOpenNote(t *testing.T) {
	home := noteFixture(t)
	first, second := noteWrite(t), noteWrite(t)
	rows := noteRows(t, home, "SELECT e.id, e.rev FROM handoff_notes h JOIN entries e ON e.id = h.entry_id")
	if !strings.Contains(first, `"created"`) || !strings.Contains(second, `"updated"`) || len(rows) != 1 || rows[0]["rev"] != int64(2) {
		t.Fatalf("%s %s %v", first, second, rows)
	}
}

func TestSEC6_3_HandoffPromptLeavesOutEmptyFields(t *testing.T) {
	noteFixture(t)
	noteWrite(t)
	code, out, _ := noteRun("prompt", "AB-D2")
	want := "Continue the work from Plot Armor handoff AB-D2 (project ab).\nGoal: Finish the parser\n" +
		"Next step: Write the parser tests\nFirst run: pa show AB-D2\nWhen you finish the next step, run: pa handoff done AB-D2\n"
	if code != 0 || out != want {
		t.Fatalf("%d %q", code, out)
	}
}

func TestSEC4_2_HandoffReservedTextRefuses(t *testing.T) {
	home := noteFixture(t)
	code, out, _ := noteRun("write", "--title", "a [PLOT armor] b", "--next", "n")
	if code != 1 || !strings.Contains(out, `"reserved_text"`) || openNotes(t, home) != 0 {
		t.Fatalf("%d %s", code, out)
	}
}

func TestV4_HandoffSecretRefusesAndIsNotStored(t *testing.T) {
	home := noteFixture(t)
	key := "AK" + "IA" + "QWERTYUIOPASDFGH"
	code, out, _ := noteRun("write", "--title", "t", "--next", "n", "--refs", "the key "+key+" is old")
	if code != 1 || !strings.Contains(out, `"secret:aws"`) || openNotes(t, home) != 0 {
		t.Fatalf("%d %s", code, out)
	}
}

// The entry text joins the title and the next step, so a secret can be split over them.
func TestV4_HandoffSecretSplitOverTitleAndNextRefuses(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	code, out, _ := noteRun("write", "--title", "the password", "--next", "Zq7Lm2Xv"+"9Rt4Kp8w")
	rows := noteRows(t, home, "SELECT e.rev FROM entries e WHERE e.kind = 'handoff'")
	if code != 1 || !strings.Contains(out, `"secret:secret"`) || len(rows) != 1 || rows[0]["rev"] != int64(1) {
		t.Fatalf("%d %s %v", code, out, rows)
	}
}

func TestSEC6_3_HandoffPromptCleansTheProjectName(t *testing.T) {
	text := note{title: "t", next: "n"}.prompt("AB-D2", "x [q:1] y")
	if first, _, _ := strings.Cut(text, "\n"); strings.Contains(first, "[q:") {
		t.Fatal(first)
	}
}

func TestI6_HandoffLogHoldsNoFieldText(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t, "--done", "the lexer is fully done now")
	logs, _ := filepath.Glob(filepath.Join(home, "*", "events.jsonl"))
	logs = append(logs, filepath.Join(home, "events.jsonl"))
	var all []byte
	for _, path := range logs {
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		all = append(all, data...)
	}
	text := string(all)
	if !strings.Contains(text, "handoff_write") || strings.Contains(text, "parser") || strings.Contains(text, "lexer") {
		t.Fatal(text)
	}
}

func TestSEC3_1_HandoffEntryIsAnActiveClaudeNote(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	got := noteRows(t, home, "SELECT status, trust, origin, priority, hold FROM entries WHERE kind = 'handoff'")
	if len(got) != 1 || got[0]["status"] != "active" || got[0]["trust"] != "claude" || got[0]["origin"] != "handoff" ||
		got[0]["priority"] != "important" || got[0]["hold"] != int64(0) {
		t.Fatal(got)
	}
}

func TestSEC4_3_HandoffWriteNeedsASession(t *testing.T) {
	home := noteFixture(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	code, _, errs := noteRun("write", "--title", "t", "--next", "n")
	if code != 2 || !strings.Contains(errs, "no_session") || openNotes(t, home) != 0 {
		t.Fatalf("%d %s", code, errs)
	}
}

func TestSEC4_1_HandoffExitCodesAndTarget(t *testing.T) {
	home := noteFixture(t)
	for _, args := range [][]string{{"--title", strings.Repeat("a", 81), "--next", "n"}, {"--title", "t"},
		{"--title", "t", "--next", "n", "--project", "ALL"}, {"--title", "t", "--next", "n", "--project", "ZZ"}} {
		if code, _, errs := noteRun(append([]string{"write"}, args...)...); code != 2 {
			t.Fatalf("%v: %d %s", args, code, errs)
		}
	}
	if openNotes(t, home) != 0 {
		t.Fatal("a usage error stored a note")
	}
}

// startNotes is section 6 of a chain that is not the author.
func startNotes(t *testing.T, home string, now time.Time) string {
	t.Helper()
	a := app{home: home, now: now, files: []string{store.Path(home, "ab")}}
	section, _, _, err := a.handoffNotes("c2", scoped{id: 2, key: "ab"})
	if err != nil {
		t.Fatal(err)
	}
	return section
}

var written = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func TestSEC5_2_HandoffStartSectionIsForOtherChains(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	if got := startNotes(t, home, written); !strings.HasPrefix(got, "Open handoff notes:\n- AB-D2 [handoff by Claude") {
		t.Fatal(got)
	}
	a := app{home: home, now: written, files: []string{store.Path(home, "ab")}}
	if own, _, _, err := a.handoffNotes("c1", scoped{id: 2, key: "ab"}); err != nil || own != "" {
		t.Fatal(own, err)
	}
}

// noteLines are the note lines of a per-message block of chain c2 at a time.
func noteLines(t *testing.T, home string, now time.Time) []changeLine {
	t.Helper()
	a := app{home: home, now: now, files: []string{store.Path(home, "ab")}, stdout: io.Discard}
	var g changeGroups
	if err := a.noteChanges(&g, scoped{id: 2, key: "ab"}, "c2", ""); err != nil {
		t.Fatal(err)
	}
	return g.notes
}

func TestSEC5_4_HandoffOtherChainGetsALine(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	if got := noteLines(t, home, written); len(got) != 1 || !strings.Contains(got[0].line, "from chat c1 (0m): Finish the parser.") {
		t.Fatal(got)
	}
}

func TestSEC6_4_HandoffNoteOlderThanSevenDaysIsOnlyCounted(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	young, old := written.Add(noteFresh), written.Add(noteFresh+time.Second)
	if got := startNotes(t, home, young); !strings.Contains(got, "Finish the parser") {
		t.Fatal(got)
	}
	if got := startNotes(t, home, old); got != "Open handoff notes:\n- 1 more handoff notes (pa handoff list)" {
		t.Fatal(got)
	}
}

// The target of a write is --project, else the primary project of the chain.
func TestSEC4_7_HandoffTargetWithNoPrimaryProject(t *testing.T) {
	home := noteFixture(t)
	mdExec(t, home, "DELETE FROM chat_projects")
	if code, _, errs := noteRun("write", "--title", "t", "--next", "n"); code != 2 || !strings.Contains(errs, "no_project") {
		t.Fatalf("%d %s", code, errs)
	}
	if out := noteWrite(t, "--project", "AB"); !strings.Contains(out, `"AB-D2"`) {
		t.Fatal(out)
	}
}
