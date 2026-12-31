package cli

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// endWorld is seamWorld with the active rule AB-D17 in the primary project.
func endWorld(t *testing.T) *seamWorld {
	w := newSeamWorld(t)
	w.targetEntry(w.ab, 17, "active", "use pytest")
	return w
}

// pa runs one command and gives its exit code, its JSON object and its stderr.
func (w *seamWorld) pa(args ...string) (int, map[string]any, string) {
	w.t.Helper()
	var out, errs strings.Builder
	code := Run(args, &out, &errs)
	got := map[string]any{}
	if out.Len() > 0 {
		if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
			w.t.Fatalf("exit %d %s %s", code, out.String(), errs.String())
		}
	}
	return code, got, errs.String()
}

// refused runs args and wants the refusal reason, with no change of an entry.
func (w *seamWorld) refused(reason string, args ...string) {
	w.t.Helper()
	before := w.others()
	code, got, errs := w.pa(args...)
	if code != 1 || got["status"] != "refused" || got["reason"] != reason {
		w.t.Fatal(code, got, errs)
	}
	if after := w.others(); after != before {
		w.t.Fatal(before, after)
	}
}

func (w *seamWorld) used() string {
	w.t.Helper()
	return w.count(w.common, "SELECT count(*) || ' ' || COALESCE(group_concat(source_id || ' ' || command || ' ' || "+
		"target || ' ' || state), '') AS v FROM consumed")
}

func TestR_pa_106_EndArchivesTheEntryOnce(t *testing.T) {
	w := endWorld(t)
	w.input("prompt:e", "typed", "ok, end D17 now", "", 0)
	code, got, errs := w.pa("end", "D17", "--quote", "end D17")
	want := map[string]any{"status": "applied", "id": "AB-D17", "from": "active", "to": "archived"}
	if code != 0 || len(got) != len(want) {
		t.Fatal(code, got, errs)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatal(got)
		}
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != "archived important prompt:e" {
		t.Fatal(s)
	}
	if s := statusLines(t); !slices.Equal(s, []string{"AB-D17 status active archived owner prompt:e"}) {
		t.Fatal(s)
	}
	if s := w.used(); s != "1 prompt:e end AB-D17 done" {
		t.Fatal(s)
	}
	// The words are tested before the state of the entry.
	w.refused("quote_used", "end", "AB-D17", "--quote", "end D17")
	w.input("prompt:f", "typed", "drop AB-D17", "", 0)
	w.refused("not_active", "end", "AB-D17", "--quote", "drop AB-D17")
	if s := w.used(); s != "1 prompt:e end AB-D17 done" {
		t.Fatal(s)
	}
}

func TestR_pa_106_EndRefusesAndChangesNothing(t *testing.T) {
	w := endWorld(t)
	w.targetEntry(w.ab, 18, "proposed", "use go")
	w.targetEntry(w.ab, 19, "active", "use make")
	w.targetEntry(w.common, 19, "active", "use just")
	w.input("prompt:a", "typed", "end D18", "", 0)
	w.input("prompt:b", "typed", "end D19", "", 0)
	w.input("prompt:c", "typed", "keep D17", "", 0)
	w.input("prompt:d", "typed", "retire D17 please", "", 1)
	w.refused("not_active", "end", "D18", "--quote", "end D18")
	w.refused("ambiguous_owner_words", "end", "AB-D19", "--quote", "end D19")
	w.refused("quote_not_owner_command", "end", "D17", "--quote", "keep D17")
	w.refused("quote_not_found", "end", "D17", "--quote", "archive D17")
	w.refused("quote_in_paste", "end", "D17", "--quote", "retire D17")
	for _, args := range [][]string{{"end"}, {"end", "D17", "--quote", "x"}, {"end", "D17", "--quote", ""},
		{"end", "D17", "D18"}, {"end", "D99"}} {
		if code, got, _ := w.pa(args...); code != 2 || len(got) != 0 {
			t.Fatal(args, code, got)
		}
	}
	w.exec(w.common, "UPDATE sessions SET last_hook_at = '2026-11-01T10:00:00.000Z'")
	w.refused("session_not_live", "end", "D17", "--quote", "end D17")
	if s := w.used(); s != "0 " {
		t.Fatal(s)
	}
}

// A model that names another entry with the same number gets no use of the words.
func TestR_pa_189_AnEntryOfAnotherProjectNeedsItsPrefix(t *testing.T) {
	w := endWorld(t)
	cd := w.addCD()
	w.targetEntry(cd, 17, "active", "use tabs")
	w.exec(cd, "UPDATE entries SET id = 'CD-D17', project_id = 3 WHERE num = 17")
	w.input("prompt:a", "typed", "end D17", "", 0)
	w.refused("ambiguous_owner_words", "end", "CD-D17", "--quote", "end D17")
	w.refused("ambiguous_owner_words", "end", "CD-D17")
	w.input("prompt:b", "typed", "end CD-D17", "", 0)
	if code, got, errs := w.pa("end", "CD-D17", "--quote", "end CD-D17"); code != 0 || got["status"] != "applied" {
		t.Fatal(code, got, errs)
	}
}

func TestR_pa_106_AnEntryOfAStoppedMoveWaitsForRecovery(t *testing.T) {
	w := endWorld(t)
	cd := w.addCD()
	w.targetEntry(cd, 1, "active", "use pytest")
	w.exec(cd, `INSERT INTO links (from_id, to_id, type, created_at, source)
		VALUES ((SELECT id FROM entries), 'AB-D17', 'replaces', 'now', 'move:C1')`)
	w.exec(w.common, `INSERT INTO consumed (source_id, command, target, ts, state, claim)
		VALUES ('prompt:m', 'answer', '*', '2026-12-02T10:00:00.000Z', 'claimed', 'C1')`)
	t.Setenv("PA_NOW", "2026-12-02T10:00:10Z") // recovery does not run yet
	w.input("prompt:e", "typed", "end D17", "", 0)
	w.refused("not_active", "end", "AB-D17", "--quote", "end D17")
	w.input("prompt:s", "typed", "make D17 important", "", 0) // no change is also an answer about its place
	w.refused("not_active", "set", "AB-D17", "--priority", "important", "--quote", "make D17 important")
	if s := w.statusOf(w.ab, "AB-D17"); s != "active important -" {
		t.Fatal(s)
	}
}

func TestR_pa_106_ACriticalEntryStaysWithoutAPopup(t *testing.T) {
	w := endWorld(t)
	w.exec(w.ab, "UPDATE entries SET priority = 'critical' WHERE id = 'AB-D17'")
	w.input("prompt:e", "typed", "end D17", "", 0)
	code, got, errs := w.pa("end", "D17", "--quote", "end D17")
	if code != 0 || got["status"] != "asked" || got["from"] != "active" || got["to"] != "active" || got["ask"] == nil {
		t.Fatal(code, got, errs)
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != "active critical -" || w.used() != "0 " || len(statusLines(t)) != 0 {
		t.Fatal(s, w.used())
	}
}

func TestR_pa_106_AKillBeforeTheCommitChangesNothing(t *testing.T) {
	w := endWorld(t)
	w.input("prompt:e", "typed", "end D17", "", 0)
	w.kill(w.ab, "INSERT ON applied") // the last write of the transaction of the entry
	if code, got, errs := w.pa("end", "D17", "--quote", "end D17"); code == 0 || len(got) != 0 {
		t.Fatal(code, got, errs)
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != "active important -" || len(statusLines(t)) != 0 {
		t.Fatal(s, statusLines(t))
	}
}

func TestR_pa_107_TheSlashCommandEndsTheEntry(t *testing.T) {
	w := endWorld(t)
	w.typedSays("p1", "00", "<command-message>pa</command-message>\n<command-name>/pa</command-name>\n"+
		"<command-args>end D17</command-args>")
	if code, got, errs := w.pa("end", "D17"); code != 0 || got["status"] != "applied" {
		t.Fatal(code, got, errs)
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != "archived important prompt:p1" {
		t.Fatal(s)
	}
	w.refused("quote_used", "end", "D17")
}

func TestR_pa_107_OtherNewestWordsChangeNothing(t *testing.T) {
	for name, c := range map[string]struct{ words, reason string }{
		"not":   {"do not end D17", "ambiguous_owner_words"},
		"paste": {"end D17\n```\n" + strings.Repeat("log\n", 40) + "```", "quote_in_paste"},
	} {
		t.Run(name, func(t *testing.T) {
			w := endWorld(t)
			w.typedSays("p1", "00", "end D17") // an older order never counts
			w.typedSays("p2", "20", c.words)
			w.refused(c.reason, "end", "D17")
			if s := w.used(); s != "0 " {
				t.Fatal(s)
			}
		})
	}
}

func TestR_pa_108_AnImportedRuleOrDecisionIsAsked(t *testing.T) {
	for _, c := range []struct{ kind, status string }{{"rule", "proposed"}, {"decision", "active"}} {
		t.Run(c.kind, func(t *testing.T) {
			w := newSeamWorld(t)
			w.imported(w.ab, 17, c.status, reviewText)
			w.exec(w.ab, "UPDATE entries SET kind = ? WHERE id = 'AB-D17'", c.kind)
			w.input("prompt:e", "typed", "end D17", "", 0)
			before := w.others()
			code, got, errs := w.pa("end", "D17", "--quote", "end D17")
			if code != 0 || got["status"] != "asked" || got["id"] != "AB-D17" || got["from"] != c.status || got["to"] != c.status {
				t.Fatal(code, got, errs)
			}
			ask, _ := got["ask"].(map[string]any)
			if text, _ := ask["text"].(string); !strings.HasPrefix(text, "Review AB-D17 ("+c.kind+")") {
				t.Fatal(got)
			}
			stored := w.count(w.ab, "SELECT group_concat(id) AS v FROM questions WHERE entry_id = 'AB-D17' AND status = 'pending'")
			if stored != ask["question_id"] || w.others() != before || w.used() != "0 " || len(statusLines(t)) != 0 {
				t.Fatal(stored, got, w.used())
			}
		})
	}
}

func TestR_pa_108_AnImportedTaskIsEnded(t *testing.T) {
	w := newSeamWorld(t)
	w.imported(w.ab, 17, "active", reviewText)
	w.exec(w.ab, "UPDATE entries SET kind = 'task' WHERE id = 'AB-D17'")
	w.input("prompt:e", "typed", "end D17", "", 0)
	if code, got, errs := w.pa("end", "D17", "--quote", "end D17"); code != 0 || got["status"] != "applied" {
		t.Fatal(code, got, errs)
	}
	if s := w.statusOf(w.ab, "AB-D17"); s != "archived important prompt:e" {
		t.Fatal(s)
	}
}
