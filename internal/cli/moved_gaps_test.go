package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// A "Use new" that stopped between its two writes, with the copy of the old
// entry in another file than the question.
func TestR_pa_71_RecoveryOfAStoppedUseNewArchivesTheMovedCopy(t *testing.T) {
	w, _ := movedConflict(t, "ALL-D8", "active")
	w.exec(w.common, "CREATE TRIGGER kill BEFORE UPDATE ON entries BEGIN SELECT RAISE(ABORT, 'kill'); END")
	out, code := run("answer", "Q9", "--choice", "Use new", "--quote", "use new")
	if code == 0 || !strings.Contains(out, "recovery finishes the claim") {
		t.Fatal(code, out)
	}
	w.exec(w.common, "DROP TRIGGER kill")
	home := strings.TrimSuffix(w.common, "/stores/common.db")
	stopped, err := store.StoppedWrite(home, []string{w.ab, w.common}, "ALL-D8")
	if err != nil || !stopped {
		t.Fatal("stopped write not seen", stopped, err)
	}
	const copyRow = "SELECT status || '|' || changed_at AS v FROM entries WHERE id = 'ALL-D8'"
	t.Setenv("PA_NOW", "2026-12-02T10:05:00Z")
	w.answer("Q2", "Save for all projects", "never said") // a write command
	first := w.count(w.common, copyRow)
	state := w.count(w.common, "SELECT state AS v FROM consumed WHERE source_id = 'prompt:use'")
	if !strings.HasPrefix(first, "archived|") || state != "done" {
		t.Fatal(first, state)
	}
	t.Setenv("PA_NOW", "2026-12-02T10:10:00Z")
	w.answer("Q2", "Save for all projects", "never said")
	if got := w.count(w.common, copyRow); got != first {
		t.Fatal("archived again", first, got)
	}
}

// The copy moves after the answer read the question and before it has the answer
// lock: the trigger on its claim is that move.
func TestR_pa_71_UseNewRefusesACopyThatMovedBeforeTheLock(t *testing.T) {
	w, _ := movedConflict(t, "ALL-D8", "active")
	w.targetEntry(w.ab, 9, "active", "use tabs")
	w.exec(w.common, `CREATE TRIGGER mv AFTER INSERT ON consumed BEGIN
		UPDATE entries SET status = 'archived', moved_to = 'AB-D9' WHERE id = 'ALL-D8'; END`)
	if got := w.answer("Q9", "Use new", "use new"); got["reason"] != "question_closed" {
		t.Fatal(got)
	}
	row := w.count(w.ab, `SELECT q.status || '|' || c.status || '|' || (SELECT status FROM entries WHERE id = 'AB-D9')
		AS v FROM questions q JOIN conflicts c ON c.id = q.conflict_id WHERE q.id = 'Q9'`)
	if row != "pending|open|active" || w.count(w.common, "SELECT count(*) AS v FROM consumed") != "0" {
		t.Fatal(row)
	}
}

func TestR_pa_71_TheHopLimitDoesNotMakeTheConflictMoot(t *testing.T) {
	w, _ := movedConflict(t, "AB-D10", "active")
	for n := 11; n <= 22; n++ {
		w.targetEntry(w.ab, n, "active", "use tabs")
		w.movedOld(w.ab, fmt.Sprint("AB-D", n-1), fmt.Sprint("AB-D", n))
	}
	w.answer("Q2", "Save for all projects", "never said") // a write command
	row := w.count(w.ab, `SELECT q.status || '|' || c.status AS v FROM questions q
		JOIN conflicts c ON c.id = q.conflict_id WHERE q.id = 'Q9'`)
	if row != "pending|open" {
		t.Fatal(row)
	}
}

// The hook stored the pop-up answer with no flag, and the record shows that it
// is pasted text.
func TestR_pa_182_TheScanFlagsAnUnflaggedHookRow(t *testing.T) {
	w := newSeamWorld(t)
	words := "save it please\n" + strings.Repeat("more\n", 31)
	var asked owner.Asked
	data := fmt.Sprintf(`{"questions":[{"question":%q,"options":[{"label":"Save"},{"label":"Do not save"}]}],
		"answers":{%q:%q}}`, seamFlag, seamFlag, words)
	if err := json.Unmarshal([]byte(data), &asked); err != nil {
		t.Fatal(err)
	}
	w.assistant(map[string]any{"type": "tool_use", "id": "toolu_9", "name": "AskUserQuestion", "input": asked})
	w.record(map[string]any{"type": "user", "uuid": "u2", "sessionId": "s1", "timestamp": "2026-12-02T10:00:00.000Z",
		"toolUseResult": asked, "message": map[string]any{"role": "user",
			"content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_9", "content": "ok"}}}})
	w.input("popup:toolu_9:0", "popup", "save it please", "", 0)
	w.exec(w.common, "UPDATE owner_inputs SET confirmed = 0")
	got := w.answer("Q1", "Save", "save it please")
	flag := w.count(w.common, "SELECT paste_suspect || '|' || confirmed AS v FROM owner_inputs")
	if flag != "1|1" || got["reason"] != "quote_in_paste" {
		t.Fatal(flag, got)
	}
}
