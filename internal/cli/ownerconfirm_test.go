package cli

import (
	"slices"
	"strings"
	"testing"
)

// proposedWorld is seamWorld with the proposed rule AB-D17 and the typed words.
func proposedWorld(t *testing.T, words string) *seamWorld {
	w := newSeamWorld(t)
	w.targetEntry(w.ab, 17, "proposed", "use pytest")
	w.input("prompt:e", "typed", words, "", 0)
	return w
}

// flagAsked gives AB-D17 a pending flag question of the chain c1.
func (w *seamWorld) flagAsked(shown bool) {
	const text = `Save AB-D17? "use pytest" [q:cccccccc]`
	w.exec(w.ab, `INSERT INTO questions (id, tag, entry_id, chain, reasons, strict, text, options, status, asked_at)
		VALUES ('Q7', 'cccccccc', 'AB-D17', 'c1', '["flag"]', 0, ?, '["Save","Do not save"]', 'pending', 'then')`, text)
	if shown {
		w.assistant(map[string]any{"type": "text", "text": text})
	}
}

func (w *seamWorld) applied(command, from, to string) {
	w.t.Helper()
	code, got, errs := w.pa(command, "AB-D17", "--quote", command+" AB-D17")
	if code != 0 || got["status"] != "applied" || got["id"] != "AB-D17" || got["from"] != from || got["to"] != to {
		w.t.Fatal(code, got, errs)
	}
}

// asks runs command on AB-D17 and wants the result asked with no change of an
// entry; it gives the question.
func (w *seamWorld) asks(command, id string) map[string]any {
	w.t.Helper()
	before := w.others()
	code, got, errs := w.pa(command, id, "--quote", command+" "+id)
	ask, _ := got["ask"].(map[string]any)
	if code != 0 || got["status"] != "asked" || got["id"] != id || got["from"] != got["to"] || ask == nil {
		w.t.Fatal(code, got, errs)
	}
	if after := w.others(); after != before || w.used() != "0 " {
		w.t.Fatal(before, after, w.used())
	}
	return ask
}

func TestR_pa_24_ConfirmAndRejectChangeTheEntryOnce(t *testing.T) {
	for command, to := range map[string]string{"confirm": "active", "reject": "rejected"} {
		t.Run(command, func(t *testing.T) {
			w := proposedWorld(t, command+" AB-D17")
			w.applied(command, "proposed", to)
			if s := w.statusOf(w.ab, "AB-D17"); s != to+" important prompt:e" {
				t.Fatal(s)
			}
			if s := statusLines(t); !slices.Equal(s, []string{"AB-D17 status proposed " + to + " owner prompt:e"}) {
				t.Fatal(s)
			}
			if s := w.used(); s != "1 prompt:e "+command+" AB-D17 done" {
				t.Fatal(s)
			}
			w.refused("quote_used", command, "AB-D17", "--quote", command+" AB-D17")
			w.input("prompt:f", "typed", "yes, "+command+" AB-D17", "", 0)
			w.refused("not_proposed", command, "AB-D17", "--quote", "yes, "+command)
		})
	}
}

func TestR_pa_24_NoTypedWordsNoChange(t *testing.T) {
	w := proposedWorld(t, "keep D17")
	w.input("prompt:p", "typed", "save D17", "", 1)
	for _, command := range []string{"confirm", "reject"} {
		w.refused("quote_not_owner_command", command, "D17", "--quote", "keep D17")
		w.refused("quote_not_found", command, "D17", "--quote", "other words")
	}
	w.refused("quote_in_paste", "confirm", "D17", "--quote", "save D17")
	if s := w.used(); s != "0 " {
		t.Fatal(s)
	}
}

// The text of commands/pa.md passes the words of /pa to pa as they are, so it
// needs no change for these commands.
func TestR_pa_24_TheSlashCommandConfirms(t *testing.T) {
	if !strings.Contains(commandText("pa"), "`pa $ARGUMENTS`") {
		t.Fatal(commandText("pa"))
	}
	w := newSeamWorld(t)
	w.targetEntry(w.ab, 17, "proposed", "use pytest")
	w.typedSays("p1", "00", "<command-message>pa</command-message>\n<command-name>/pa</command-name>\n"+
		"<command-args>confirm D17</command-args>")
	if code, got, errs := w.pa("confirm", "D17"); code != 0 || got["status"] != "applied" {
		t.Fatal(code, got, errs)
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != "active important prompt:p1" {
		t.Fatal(s)
	}
}

func TestR_pa_24_AKillBeforeTheCommitChangesNothing(t *testing.T) {
	for _, command := range []string{"confirm", "reject"} {
		t.Run(command, func(t *testing.T) {
			w := proposedWorld(t, command+" AB-D17")
			w.kill(w.ab, "INSERT ON applied")
			if code, got, errs := w.pa(command, "AB-D17", "--quote", command+" AB-D17"); code == 0 || len(got) != 0 {
				t.Fatal(code, got, errs)
			}
			if s := w.statusOf(w.ab, "AB-D17"); s != "proposed important -" || len(statusLines(t)) != 0 {
				t.Fatal(s, statusLines(t))
			}
		})
	}
}

func TestR_pa_111_AFlagQuestionIsAnsweredWithSave(t *testing.T) {
	w := proposedWorld(t, "confirm AB-D17")
	w.flagAsked(true)
	w.applied("confirm", "proposed", "active")
	got := w.count(w.ab, "SELECT status || ' ' || answer || ' ' || answer_source AS v FROM questions")
	if got != "answered Save prompt:e" {
		t.Fatal(got)
	}
	if got := w.count(w.ab, "SELECT trust AS v FROM entries WHERE id = 'AB-D17'"); got != "owner" {
		t.Fatal(got)
	}
	if s := w.used(); s != "1 prompt:e answer * done" {
		t.Fatal(s)
	}
}

// With no --quote the source of the answer keeps the words of the typed message.
func TestR_pa_111_AFlagQuestionIsAnsweredByASlashCommand(t *testing.T) {
	w := newSeamWorld(t)
	w.targetEntry(w.ab, 17, "proposed", "use pytest")
	w.flagAsked(true)
	w.typedSays("p1", "59", "<command-message>pa</command-message>\n<command-name>/pa</command-name>\n"+
		"<command-args>confirm D17</command-args>")
	if code, got, errs := w.pa("confirm", "D17"); code != 0 || got["status"] != "applied" || got["to"] != "active" {
		t.Fatal(code, got, errs)
	}
	got := w.count(w.ab, "SELECT quote || ' ' || source_id AS v FROM sources WHERE verified = 1 AND entry_id = 'AB-D17'")
	if got != "confirm D17 prompt:p1" {
		t.Fatal(got)
	}
	if s := w.used(); s != "1 prompt:p1 answer * done" {
		t.Fatal(s)
	}
}

func TestR_pa_111_TheRulesOfAnAnswerHold(t *testing.T) {
	w := proposedWorld(t, "confirm AB-D17")
	w.flagAsked(false)
	w.refused("question_not_shown", "confirm", "AB-D17", "--quote", "confirm AB-D17")
	w.exec(w.ab, "UPDATE questions SET chain = 'c2'")
	w.exec(w.common, "INSERT OR IGNORE INTO chains (chain, created_at) VALUES ('c2', 'then')")
	w.exec(w.common, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at)
		SELECT 's2', 'c2', transcript, cwd, started_at, last_hook_at FROM sessions WHERE sid = 's1'`)
	w.refused("wrong_chain", "confirm", "AB-D17", "--quote", "confirm AB-D17")
	if s := w.used(); s != "0 " {
		t.Fatal(s)
	}
}

func TestR_pa_111_AStrictFirstOptionIsAsked(t *testing.T) {
	w := proposedWorld(t, "confirm AB-D17")
	w.exec(w.ab, "UPDATE entries SET priority = 'critical' WHERE id = 'AB-D17'")
	ask := w.asks("confirm", "AB-D17")
	if options, _ := ask["options"].([]any); len(options) == 0 || options[0] != "Save as critical" {
		t.Fatal(ask)
	}
	// The second confirm gives the same pending question.
	if again := w.asks("confirm", "AB-D17"); again["question_id"] != ask["question_id"] {
		t.Fatal(ask, again)
	}
	if n := w.count(w.ab, "SELECT count(*) AS v FROM questions"); n != "1" {
		t.Fatal(n)
	}
}

func TestR_pa_111_ACommonEntryIsAsked(t *testing.T) {
	w := newSeamWorld(t)
	w.targetEntry(w.common, 17, "proposed", "use pytest")
	w.input("prompt:e", "typed", "confirm ALL-D17", "", 0)
	ask := w.asks("confirm", "ALL-D17")
	if options, _ := ask["options"].([]any); len(options) == 0 || options[0] != "Save for all projects" {
		t.Fatal(ask)
	}
}

func TestR_pa_111_AFullLevelOrAnUnsafeTextAsksNothing(t *testing.T) {
	w := proposedWorld(t, "confirm AB-D17")
	w.exec(w.ab, "UPDATE entries SET priority = 'critical', why = 'see @notes' WHERE id = 'AB-D17'")
	w.refused("md_unsafe_text", "confirm", "AB-D17", "--quote", "confirm AB-D17")
	w.exec(w.ab, "UPDATE entries SET why = '' WHERE id = 'AB-D17'")
	for num := 18; num < 18+projectMDMax/300+1; num++ { // more bytes than the cap
		w.targetEntry(w.ab, num, "active", strings.Repeat("x", 300))
	}
	w.exec(w.ab, "UPDATE entries SET priority = 'critical' WHERE status = 'active'")
	code, got, errs := w.pa("confirm", "AB-D17", "--quote", "confirm AB-D17")
	if code != 1 || got["reason"] != "level_full" || got["level"] != "project" || got["ask"] == nil {
		t.Fatal(code, got, errs)
	}
	n := w.count(w.ab, "SELECT count(*) AS v FROM questions WHERE entry_id = 'AB-D17'")
	if s := w.statusOf(w.ab, "AB-D17"); s != "proposed critical -" || n != "0" || w.used() != "0 " {
		t.Fatal(s, n, w.used())
	}
}

func TestR_pa_111_AConflictQuestionNeedsAnAnswer(t *testing.T) {
	w := proposedWorld(t, "confirm AB-D17")
	w.flagAsked(true)
	w.exec(w.ab, `UPDATE questions SET reasons = '["conflict"]', options = '["Use new","Keep old"]'`)
	w.refused("answer_needed", "confirm", "AB-D17", "--quote", "confirm AB-D17")
}

// unasked makes AB-D17 a held distiller entry with an open conflict and no
// question, as the save leaves it over the limit of the file.
func (w *seamWorld) unasked(priority string) {
	w.t.Helper()
	w.targetEntry(w.ab, 5, "active", "use unittest")
	w.exec(w.ab, `UPDATE entries SET origin = 'distiller', status = 'proposed', hold = 1, priority = ?
		WHERE id = 'AB-D17'`, priority)
	w.exec(w.ab, `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES ('C5', 'AB-D17', 'AB-D5', 'contradiction', 1, 'polarity', 'open', 'then')`)
}

func TestR_pa_111_AnUnaskedConflictIsAskedFirst(t *testing.T) {
	const reasons = "SELECT count(*) || ' ' || max(reasons) || ' ' || max(conflict_id) AS v FROM questions WHERE entry_id = 'AB-D17'"
	for _, c := range []struct {
		name, priority, words string
		args                  []string
	}{
		{"confirm", "important", "confirm AB-D17", []string{"confirm", "AB-D17"}},
		{"confirm of a critical entry", "critical", "confirm AB-D17", []string{"confirm", "AB-D17"}},
		{"to critical", "important", "make AB-D17 critical", []string{"set", "AB-D17", "--priority", "critical"}},
		{"to all projects", "important", "set AB-D17 to all projects", []string{"set", "AB-D17", "--scope", "all"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := proposedWorld(t, c.words)
			w.unasked(c.priority)
			for range 2 { // the second time the question is there
				w.refused("answer_needed", append(c.args, "--quote", c.words)...)
				if s := w.count(w.ab, reasons); !strings.HasPrefix(s, `1 ["conflict"`) || !strings.HasSuffix(s, " C5") {
					t.Fatal(s)
				}
			}
			if w.used() != "0 " {
				t.Fatal(w.used())
			}
		})
	}
}

func TestR_pa_111_AnUnaskedConflictWithAnEndedEntryIsNoConflict(t *testing.T) {
	w := proposedWorld(t, "confirm AB-D17")
	w.unasked("important")
	w.exec(w.ab, "UPDATE entries SET status = 'archived' WHERE id = 'AB-D5'")
	w.applied("confirm", "proposed", "active")
}

func TestR_pa_111_AnEntryThatIsNotProposedIsRefused(t *testing.T) {
	for _, status := range []string{"active", "archived", "rejected"} {
		t.Run(status, func(t *testing.T) {
			w := proposedWorld(t, "confirm AB-D17")
			w.exec(w.ab, "UPDATE entries SET status = ? WHERE id = 'AB-D17'", status)
			w.refused("not_proposed", "confirm", "AB-D17", "--quote", "confirm AB-D17")
			if s := w.used(); s != "0 " {
				t.Fatal(s)
			}
		})
	}
}

func TestR_pa_112_RejectMakesTheQuestionMoot(t *testing.T) {
	w := proposedWorld(t, "reject AB-D17")
	w.flagAsked(false)
	w.applied("reject", "proposed", "rejected")
	got := w.count(w.ab, "SELECT status || ' ' || answer_source AS v FROM questions")
	if got != "moot prompt:e" {
		t.Fatal(got)
	}
}

// The question of a conflict ends in the write that ends one of its entries
// (4.10 Moot); the next write ends the hold that only the conflict gave.
func TestR_pa_112_TheEndOfTheOldEntryEndsTheConflictQuestion(t *testing.T) {
	w := newSeamWorld(t)
	w.targetEntry(w.ab, 17, "proposed", "use pytest")
	w.unasked("important")
	w.flagAsked(true)
	w.exec(w.ab, `UPDATE questions SET reasons = '["conflict"]', options = '["Use new","Keep old"]', conflict_id = 'C5'
		WHERE id = 'Q7'`)
	w.input("prompt:e", "typed", "end AB-D5", "", 0)
	end := []string{"end", "AB-D5", "--quote", "end AB-D5"}
	if code, got, errs := w.pa(end...); code != 0 {
		t.Fatal(code, got, errs)
	}
	got := w.count(w.ab, `SELECT q.status || ' ' || COALESCE(q.answer_source, '') || ' ' || c.status AS v
		FROM questions q JOIN conflicts c ON c.id = q.conflict_id`)
	if got != "moot prompt:e moot" {
		t.Fatal(got)
	}
	w.pa(end...) // refused, but each owner command starts with the recovery
	if got := w.count(w.ab, "SELECT status || ' ' || hold AS v FROM entries WHERE id = 'AB-D17'"); got != "proposed 0" {
		t.Fatal(got)
	}
}

func TestR_pa_112_AnImportedEntryIsAskedForItsReview(t *testing.T) {
	for _, command := range []string{"confirm", "reject"} {
		for _, status := range []string{"proposed", "active"} {
			t.Run(command+" "+status, func(t *testing.T) {
				w := newSeamWorld(t)
				w.imported(w.ab, 5, status, reviewText)
				w.input("prompt:e", "typed", command+" AB-D5", "", 0)
				ask := w.asks(command, reviewID)
				got := w.count(w.ab, "SELECT reasons || ' ' || status AS v FROM questions")
				if got != `["review"] pending` || ask["question_id"] == "" {
					t.Fatal(got, ask)
				}
			})
		}
	}
}
