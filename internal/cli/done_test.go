package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// runDone calls `pa done` as Run does, with the app of the fixture.
func runDone(t *testing.T, home string, args ...string) (out string, err error) {
	t.Helper()
	files, err := openStores(nil, home, time.Date(2026, 12, 2, 10, 1, 0, 0, time.UTC), func(string, map[string]any) {})
	if err != nil {
		t.Fatal(err)
	}
	var o strings.Builder
	a := &app{home: home, now: time.Date(2026, 12, 2, 10, 1, 0, 0, time.UTC), files: files, stdout: &o,
		logEvent: newLogger(home, time.Date(2026, 12, 2, 10, 1, 0, 0, time.UTC), &o)}
	err = a.done(args)
	return o.String(), err
}

// taskFixture is noteFixture with the entry AB-D9.
func taskFixture(t *testing.T, kind, status, priority string, hold int) string {
	t.Helper()
	home := noteFixture(t)
	noteDB(t, home, fmt.Sprintf(`INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, hold,
		trust, origin, created_at, changed_at, changed_chain, content_hash) VALUES ('AB-D9', 2, 9, '%s', 'ship it', 'x', 0,
		'%s', '%s', %d, 'claude', 'pa_save', 'then', '2026-12-01T10:00:00.000Z', 'c', 'h')`, kind, priority, status, hold))
	return home
}

func taskRow(t *testing.T, home string) string {
	r := noteRows(t, home, "SELECT status, COALESCE(status_source, '-') AS s FROM entries WHERE id = 'AB-D9'")[0]
	return fmt.Sprintf("%v %v", r["status"], r["s"])
}

func TestR_pa_113_ActiveOrProposedTaskIsArchived(t *testing.T) {
	for _, status := range []string{"active", "proposed"} {
		t.Run(status, func(t *testing.T) {
			home := taskFixture(t, "task", status, "important", 0)
			noteDB(t, home, `INSERT INTO questions (id, tag, entry_id, reasons, strict, text, options, status, asked_at)
				VALUES ('Q9', 'abcdabcd', 'AB-D9', '["flag"]', 0, 'q', '[]', 'pending', 'then')`)
			out, err := runDone(t, home, "AB-D9", "--evidence", "tests pass")
			if err != nil || out != `{"id":"AB-D9","status":"applied"}`+"\n" {
				t.Fatal(out, err)
			}
			if got := taskRow(t, home); got != "archived model:tests pass" {
				t.Fatal(got)
			}
			if q := noteRows(t, home, "SELECT status FROM questions WHERE id = 'Q9'"); q[0]["status"] != "moot" {
				t.Fatal(q)
			}
		})
	}
}

func TestR_pa_113_Refusals(t *testing.T) {
	for _, c := range []struct {
		kind, status, priority string
		hold                   int
		reason                 string
	}{
		{"rule", "active", "important", 0, "not_task"},
		{"task", "archived", "important", 0, "not_open"},
		{"task", "rejected", "important", 0, "not_open"},
		{"task", "proposed", "important", 1, "not_open"},
		{"task", "active", "critical", 0, "critical_task"},
		{"task", "proposed", "critical", 0, "critical_task"},
	} {
		t.Run(c.reason+c.status, func(t *testing.T) {
			home := taskFixture(t, c.kind, c.status, c.priority, c.hold)
			before := noteState(t, home)
			out, err := runDone(t, home, "AB-D9")
			if !errors.Is(err, errRefused) || !strings.Contains(out, `"`+c.reason+`"`) || noteState(t, home) != before {
				t.Fatal(out, err)
			}
		})
	}
}

func TestR_pa_113_BadCallChangesNothing(t *testing.T) {
	home := taskFixture(t, "task", "active", "normal", 0)
	before := noteState(t, home)
	var usage usageError
	for _, args := range [][]string{{}, {"D9"}, {"AB-D77"}, {"ZZ-D9"}, {"AB-D9", "AB-D9"},
		{"AB-D9", "--evidence", strings.Repeat("a", 201)}} {
		if out, err := runDone(t, home, args...); !errors.As(err, &usage) {
			t.Fatal(args, out, err)
		}
	}
	out, err := runDone(t, home, "AB-D9", "--evidence", "a [plot armor] b")
	if !errors.Is(err, errRefused) || noteState(t, home) != before {
		t.Fatal(out, err)
	}
}

func TestR_pa_114_BareHandoffPrintsTheReminder(t *testing.T) {
	home := noteFixture(t)
	before := noteState(t, home)
	code, out, errs := noteRun()
	if code != 0 || out != handoffReminder+"\n" || errs != "" || noteState(t, home) != before {
		t.Fatal(code, out, errs)
	}
}

// ownerNote writes the note AB-D2 in chat s1 and gives the world of its transcript.
func ownerNote(t *testing.T) (*seamWorld, string) {
	t.Helper()
	w := newSeamWorld(t)
	noteWrite(t)
	return w, strings.TrimSuffix(w.ab, "/stores/ab.db")
}

func wantClosed(t *testing.T, home, chain, source string) {
	t.Helper()
	if got := noteRow(t, home); got != "done "+chain+" true archived "+source {
		t.Fatal(got)
	}
	rows := noteRows(t, home, "SELECT 1 FROM entries WHERE id = 'AB-D2'")
	if len(rows) != 1 || doneLines(t, home) != 1 {
		t.Fatal(rows, doneLines(t, home))
	}
}

func TestR_pa_25_TypedWordsCloseInTheAuthorChat(t *testing.T) {
	w, home := ownerNote(t)
	w.typedSays("p1", "00", "AB-D2 done")
	code, out, errs := noteRun("done", "AB-D2")
	if code != 0 || out != `{"id":"AB-D2","state":"done","status":"applied"}`+"\n" {
		t.Fatal(code, out, errs)
	}
	wantClosed(t, home, "c1", "prompt:p1")
	got := w.count(w.common, `SELECT command || ' ' || target || ' ' || state AS v FROM consumed`)
	if !strings.Contains(got, "handoff done AB-D2 done") {
		t.Fatal(got)
	}
}

func TestR_pa_25_QuotedWordsCloseInTheAuthorChat(t *testing.T) {
	w, home := ownerNote(t)
	w.input("prompt:q1", "typed", "mark D2 done", "", 0)
	code, out, errs := noteRun("done", "AB-D2", "--quote", "mark D2 done")
	if code != 0 {
		t.Fatal(code, out, errs)
	}
	wantClosed(t, home, "c1", "prompt:q1")
}

func TestR_pa_25_QuotedWordsInAnotherChatAreTheSource(t *testing.T) {
	w, home := ownerNote(t)
	otherChat(t, home)
	w.input("prompt:q1", "typed", "AB-D2 done", "", 0)
	w.exec(w.common, "UPDATE owner_inputs SET chain = 'c2'")
	if code, out, errs := noteRun("done", "AB-D2", "--quote", "AB-D2 done"); code != 0 {
		t.Fatal(code, out, errs)
	}
	wantClosed(t, home, "c2", "prompt:q1")
}

func TestR_pa_25_WordsThatOrderNothingCloseNothing(t *testing.T) {
	for _, c := range []struct{ name, words, quote, reason string }{
		{"question", "is AB-D2 done?", "is AB-D2 done", "owner_question"},
		{"more words", "AB-D2 done maybe later", "AB-D2 done", "ambiguous_owner_words"},
		{"other entry", "AB-D7 done", "AB-D7 done", "quote_not_owner_command"},
		{"not said", "AB-D2 done", "write it all", "quote_not_found"},
		{"typed, other", "do handoff", "", "author_cannot_close"},
		{"typed, question", "is AB-D2 done?", "", "owner_question"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, home := ownerNote(t)
			args := []string{"done", "AB-D2"}
			if c.quote == "" {
				w.typedSays("p1", "00", c.words)
			} else {
				w.input("prompt:q1", "typed", c.words, "", 0)
				args = append(args, "--quote", c.quote)
			}
			refusedNote(t, home, c.reason, args...)
		})
	}
}

func TestR_pa_25_PastedWordsCloseNothing(t *testing.T) {
	w, home := ownerNote(t)
	w.input("prompt:q1", "typed", "AB-D2 done", "", 1)
	refusedNote(t, home, "quote_in_paste", "done", "AB-D2", "--quote", "AB-D2 done")
}

func TestR_pa_25_OneMessageOrdersOneTime(t *testing.T) {
	w, home := ownerNote(t)
	w.input("prompt:q1", "typed", "AB-D2 done", "", 0)
	w.exec(w.common, `INSERT INTO consumed (source_id, command, target, ts, state, claim)
		VALUES ('prompt:q1', 'handoff done', 'AB-D2', '2026-12-02T10:00:00.000Z', 'done', 'x')`)
	refusedNote(t, home, "quote_used", "done", "AB-D2", "--quote", "AB-D2 done")
}

// A close that stops after the claim changes no note; recovery frees the words.
func TestR_pa_25_StoppedCloseChangesNothing(t *testing.T) {
	w, home := ownerNote(t)
	w.input("prompt:q1", "typed", "AB-D2 done", "", 0)
	noteDB(t, home, "CREATE TRIGGER stop BEFORE UPDATE ON entries BEGIN SELECT RAISE(ABORT, 'stop'); END")
	before := noteState(t, home)
	code, out, _ := noteRun("done", "AB-D2", "--quote", "AB-D2 done")
	if code == 0 || noteState(t, home) != before || doneLines(t, home) != 0 {
		t.Fatal(code, out)
	}
	noteDB(t, home, "DROP TRIGGER stop")
	w.exec(w.common, "UPDATE consumed SET ts = '2026-12-02T09:00:00.000Z'")
	if code, out, errs := noteRun("done", "AB-D2", "--quote", "AB-D2 done"); code != 0 {
		t.Fatal(code, out, errs)
	}
	wantClosed(t, home, "c1", "prompt:q1")
}

func TestR_pa_25_QuoteLengthIsChecked(t *testing.T) {
	_, home := ownerNote(t)
	before := noteState(t, home)
	for _, q := range []string{"", "x", strings.Repeat("a", 301)} {
		if code, out, errs := noteRun("done", "AB-D2", "--quote", q); code != exitUsage || noteState(t, home) != before {
			t.Fatal(q, code, out, errs)
		}
	}
}

// A number that the common file holds too needs its prefix (11.1 test 2).
func TestR_pa_25_SharedNumberNeedsThePrefix(t *testing.T) {
	w, home := ownerNote(t)
	w.exec(w.common, "UPDATE entries SET num = 2 WHERE id = 'ALL-D4'")
	w.input("prompt:q1", "typed", "D2 done", "", 0)
	refusedNote(t, home, "ambiguous_owner_words", "done", "AB-D2", "--quote", "D2 done")
}

// The project of the note is not in the scope set, so the short form could mean
// a note of another project.
func TestR_pa_25_NoteOutsideTheScopeSetNeedsThePrefix(t *testing.T) {
	w, home := ownerNote(t)
	w.exec(w.common, "DELETE FROM chat_projects")
	w.input("prompt:q1", "typed", "D2 done", "", 0)
	refusedNote(t, home, "ambiguous_owner_words", "done", "AB-D2", "--quote", "D2 done")
	w.input("prompt:q2", "typed", "AB-D2 done", "", 0)
	if code, out, errs := noteRun("done", "AB-D2", "--quote", "AB-D2 done"); code != 0 {
		t.Fatal(code, out, errs)
	}
	wantClosed(t, home, "c1", "prompt:q2")
}

func TestR_pa_25_NoteInTheScopeSetTakesTheShortForm(t *testing.T) {
	w, home := ownerNote(t)
	w.input("prompt:q1", "typed", "D2 done", "", 0)
	if code, out, errs := noteRun("done", "AB-D2", "--quote", "D2 done"); code != 0 {
		t.Fatal(code, out, errs)
	}
	wantClosed(t, home, "c1", "prompt:q1")
}
