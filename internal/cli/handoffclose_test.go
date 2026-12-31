package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// otherChat makes a live session s2 of chain c2 and makes it the present one.
func otherChat(t *testing.T, home string) {
	t.Helper()
	mdExec(t, home, "INSERT INTO chains (chain, created_at) VALUES ('c2', 'then')")
	mdExec(t, home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
		VALUES ('s2', 'c2', 'x', 'x', 'then', '2026-12-02T10:00:00.000Z', 1)`)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s2")
}

func noteDB(t *testing.T, home, q string) {
	t.Helper()
	db, err := store.OpenWrite(store.Path(home, "ab"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q); err != nil {
		t.Fatal(err)
	}
}

// noteState is every row of the entries and notes of AB.
func noteState(t *testing.T, home string) string {
	return fmt.Sprint(noteRows(t, home, "SELECT * FROM entries ORDER BY id"),
		noteRows(t, home, "SELECT * FROM handoff_notes ORDER BY entry_id"))
}

// noteRow is the note AB-D2 joined with its entry.
func noteRow(t *testing.T, home string) string {
	rows := noteRows(t, home, `SELECT h.state, h.closed_by_chain, h.closed_at, e.status, e.status_source
		FROM handoff_notes h JOIN entries e ON e.id = h.entry_id WHERE e.id = 'AB-D2'`)
	r := rows[0]
	return fmt.Sprintf("%v %v %v %v %v", r["state"], r["closed_by_chain"], r["closed_at"] != nil, r["status"], r["status_source"])
}

func doneLines(t *testing.T, home string) (n int) {
	t.Helper()
	err := filepath.Walk(home, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.Name() != "events.jsonl" {
			return err
		}
		data, err := os.ReadFile(path)
		n += strings.Count(string(data), `"handoff_done"`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestR_pa_3_OtherChatClosesTheNote(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	otherChat(t, home)
	code, out, errs := noteRun("done", "AB-D2", "--evidence", "tests pass")
	if code != 0 || out != `{"id":"AB-D2","state":"done","status":"applied"}`+"\n" {
		t.Fatal(code, out, errs)
	}
	if got := noteRow(t, home); got != "done c2 true archived model:tests pass" {
		t.Fatal(got)
	}
}

func TestR_pa_3_AuthorWithdrawsTheNote(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	code, out, errs := noteRun("--withdraw", "AB-D2")
	if code != 0 || !strings.Contains(out, `"withdrawn"`) {
		t.Fatal(code, out, errs)
	}
	if got := noteRow(t, home); got != "withdrawn c1 true archived model:" {
		t.Fatal(got)
	}
}

// Without words of the owner: --quote is no argument of this work.
func TestR_pa_3_AQuoteIsAUsageError(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	before := noteState(t, home)
	for _, args := range [][]string{{"done", "AB-D2", "--quote", "mark AB-D2 done"}, {"--withdraw", "AB-D2", "--quote", "x"},
		{"done"}, {"done", "AB-D2", "AB-D3"}, {"--withdraw"}, {"--withdraw", "D2"}, {"done", "AB-D9"}, {"done", "ZZ-D2"}} {
		if code, out, errs := noteRun(args...); code != 2 {
			t.Fatal(args, code, out, errs)
		}
	}
	if got := noteState(t, home); got != before {
		t.Fatal(got)
	}
}

// refusedNote runs args and wants the reason, with no row changed and no log line.
func refusedNote(t *testing.T, home, reason string, args ...string) {
	t.Helper()
	before, lines := noteState(t, home), doneLines(t, home)
	code, out, errs := noteRun(args...)
	if code != 1 || !strings.Contains(out, `"`+reason+`"`) {
		t.Fatal(args, code, out, errs)
	}
	if got := noteState(t, home); got != before || doneLines(t, home) != lines {
		t.Fatal(args, got)
	}
}

func TestR_pa_55_AuthorCannotClose(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	refusedNote(t, home, "author_cannot_close", "done", "AB-D2")
}

func TestR_pa_55_WithdrawByAnotherChat(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	otherChat(t, home)
	refusedNote(t, home, "not_author", "--withdraw", "AB-D2")
}

func TestR_pa_55_NoteThatIsNotOpen(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	if code, out, errs := noteRun("--withdraw", "AB-D2"); code != 0 {
		t.Fatal(code, out, errs)
	}
	refusedNote(t, home, "not_open", "--withdraw", "AB-D2")
	refusedNote(t, home, "not_open", "done", "AB-D2")
	otherChat(t, home)
	refusedNote(t, home, "not_open", "done", "AB-D2")
}

func TestR_pa_55_EntryOfAnotherKind(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	noteDB(t, home, "UPDATE entries SET kind = 'task' WHERE id = 'AB-D2'")
	refusedNote(t, home, "not_handoff", "done", "AB-D2")
	refusedNote(t, home, "not_handoff", "--withdraw", "AB-D2")
}

func TestR_pa_55_EvidenceWithASecretOrReservedText(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	otherChat(t, home)
	refusedNote(t, home, "secret:aws", "done", "AB-D2", "--evidence", "key AK"+"IAQWERTYUIOPASDFGH")
	refusedNote(t, home, "reserved_text", "done", "AB-D2", "--evidence", "a [plot armor] b")
}

func TestR_pa_56_EvidenceLimitAndOneLogLine(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	otherChat(t, home)
	before := noteState(t, home)
	code, _, errs := noteRun("done", "AB-D2", "--evidence", strings.Repeat("a", 201))
	if code != 2 || noteState(t, home) != before || doneLines(t, home) != 0 {
		t.Fatal(code, errs)
	}
	if code, out, errs := noteRun("done", "AB-D2", "--evidence", strings.Repeat("a", 200)); code != 0 {
		t.Fatal(code, out, errs)
	}
	if n := doneLines(t, home); n != 1 {
		t.Fatal(n)
	}
}

func TestR_pa_56_WriteAfterACloseMakesANewNote(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	otherChat(t, home)
	if code, out, errs := noteRun("done", "AB-D2"); code != 0 {
		t.Fatal(code, out, errs)
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	if out := noteWrite(t); !strings.Contains(out, `"AB-D3"`) || !strings.Contains(out, `"created"`) {
		t.Fatal(out)
	}
}

// A close that stops after its first write leaves no half state.
func TestR_pa_56_StoppedCloseChangesNothing(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	otherChat(t, home)
	noteDB(t, home, "CREATE TRIGGER stop BEFORE UPDATE ON entries BEGIN SELECT RAISE(ABORT, 'stop'); END")
	before := noteState(t, home)
	if code, out, _ := noteRun("done", "AB-D2"); code == 0 || noteState(t, home) != before || doneLines(t, home) != 0 {
		t.Fatal(code, out)
	}
	noteDB(t, home, "DROP TRIGGER stop")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	if out := noteWrite(t); !strings.Contains(out, `"updated"`) {
		t.Fatal(out)
	}
}

// endEntry is what the owner's end of AB-D2 leaves: the note stays open.
func endEntry(t *testing.T, home string) {
	noteDB(t, home, "UPDATE entries SET status = 'archived', status_source = 'owner-input' WHERE id = 'AB-D2'")
}

func TestR_pa_57_WriteAfterTheOwnerEndedTheEntry(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	endEntry(t, home)
	if out := noteWrite(t); !strings.Contains(out, `"AB-D3"`) || !strings.Contains(out, `"created"`) {
		t.Fatal(out)
	}
	if got := noteRow(t, home); got != "done <nil> true archived owner-input" {
		t.Fatal(got)
	}
	if n := doneLines(t, home); n != 1 {
		t.Fatal(n)
	}
}

// A write that stops at the new note keeps the old one open; the next write repairs.
func TestR_pa_57_StoppedWriteIsRepairedByTheNextOne(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	endEntry(t, home)
	noteDB(t, home, "CREATE TRIGGER stop BEFORE INSERT ON handoff_notes BEGIN SELECT RAISE(ABORT, 'stop'); END")
	before := noteState(t, home)
	if code, out, _ := noteRun("write", "--title", "t", "--next", "n"); code == 0 || noteState(t, home) != before {
		t.Fatal(code, out)
	}
	noteDB(t, home, "DROP TRIGGER stop")
	if out := noteWrite(t); !strings.Contains(out, `"created"`) || !strings.HasPrefix(noteRow(t, home), "done ") {
		t.Fatal(out, noteRow(t, home))
	}
}

// The owner ended the entry: another chat still closes the note, and the entry stays.
func TestR_pa_3_CloseKeepsAnEndedEntry(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	endEntry(t, home)
	otherChat(t, home)
	if code, out, errs := noteRun("done", "AB-D2"); code != 0 {
		t.Fatal(code, out, errs)
	}
	if got := noteRow(t, home); got != "done c2 true archived owner-input" {
		t.Fatal(got)
	}
}

func TestR_pa_58_SecretSplitOverDoneAndNext(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	marker := "PRIVATE " + "KEY-----"
	begin, end := "-----BEGIN "+marker+" aaaa", "bbbb -----END "+marker
	refusedNote(t, home, "secret:pem", "write", "--title", "t", "--done", begin, "--next", end)
	refusedNote(t, home, "secret:pem", "write", "--title", "t", "--next", begin, "--refs", end)
}

func TestSEC4_4_HandoffSearchRowFollowsTheNote(t *testing.T) {
	home := noteFixture(t)
	hits := func(word string) int {
		return len(noteRows(t, home, "SELECT rowid FROM entries_fts WHERE entries_fts MATCH '"+word+"'"))
	}
	noteWrite(t)
	if hits("parser") != 1 {
		t.Fatal("a new note has no search row")
	}
	noteDB(t, home, "INSERT INTO entry_vecs (entry_id, model, vec) VALUES ('AB-D2', 'm', x'00')")
	if code, out, errs := noteRun("write", "--title", "Ship the lexer", "--next", "Tag it"); code != 0 {
		t.Fatal(code, out, errs)
	}
	if hits("parser") != 0 || hits("lexer") != 1 || len(noteRows(t, home, "SELECT 1 FROM entry_vecs")) != 0 {
		t.Fatal(hits("parser"), hits("lexer"))
	}
}
