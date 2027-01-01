package cli

import (
	"strings"
	"testing"
)

// The owner rejects the entry in another process after an answer read its
// question and before the answer writes. The answer must not make the entry
// active again with the status that it read.
func TestR_pa_65_AnAnswerDoesNotOverwriteANewerStatus(t *testing.T) {
	w := moveWorld(t)
	w.assistant(map[string]any{"type": "text", "text": seamAll})
	w.input("prompt:no", "typed", "reject ALL-D4", "", 0)
	move, before := levelEffects["Only this project"], ""
	levelEffects["Only this project"] = func(a *app, q *asked, option string) (effect, bool, error) {
		e, built, err := move(a, q, option)
		var out, errs strings.Builder
		if code := Run([]string{"reject", "ALL-D4", "--quote", "reject ALL-D4"}, &out, &errs); code != 0 {
			t.Error(code, out.String(), errs.String())
		}
		before = w.rows()
		return e, built, err
	}
	got := w.move()
	if got["status"] != "refused" || got["reason"] != "question_closed" {
		t.Fatal(got)
	}
	if status := w.count(w.common, "SELECT status AS v FROM entries WHERE id = 'ALL-D4'"); status != "rejected" {
		t.Error(status)
	}
	if after := w.rows(); after != before {
		t.Errorf("changed:\n%s\n%s", before, after)
	}
}
