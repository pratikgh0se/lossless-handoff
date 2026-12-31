package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// typed stores a confirmed typed message of chat c1, newer than each before.
func (w *capWorld) typed(n int, words string, paste int) {
	w.t.Helper()
	sqlRun(w.t, w.common, `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, question, labels, paste_suspect,
		text_sha, ts, confirmed) VALUES (?1, 's1', 'c1', 'typed', ?2, '', '', ?3, ?1, ?4, 1)`,
		fmt.Sprint("prompt:", n), words, paste, fmt.Sprintf("2026-12-02T10:00:%02d.000Z", n))
}

func linkRun(args ...string) (code int, out map[string]any, errs string) {
	var o, e strings.Builder
	code = Run(append([]string{"link"}, args...), &o, &e)
	_ = json.Unmarshal([]byte(o.String()), &out) // no object on a usage error
	return code, out, e.String()
}

func (w *capWorld) applied(project, role string, args ...string) {
	w.t.Helper()
	code, out, errs := linkRun(args...)
	if code != 0 || out["status"] != "applied" || out["chain"] != "c1" || out["project"] != project || out["role"] != role {
		w.t.Fatalf("%v: exit %d %v %s, want %s %s", args, code, out, errs, project, role)
	}
}

func (w *capWorld) refused(reason string, args ...string) {
	w.t.Helper()
	before, used := w.roles(), w.column("SELECT source_id AS v FROM consumed")
	code, out, errs := linkRun(args...)
	if code != 1 || out["status"] != "refused" || out["reason"] != reason {
		w.t.Fatalf("%v: exit %d %v %s, want %s", args, code, out, errs, reason)
	}
	if got := w.column("SELECT source_id AS v FROM consumed"); w.roles() != before || got != used {
		w.t.Fatal("a refusal changed", w.roles(), got)
	}
}

func TestR_pa_102_FirstIsPrimaryAndLaterAreLinked(t *testing.T) {
	w := newLinkWorld(t)
	w.noPrimary()
	w.typed(1, "link cd", 0)
	w.applied("CD", "primary", "cd")
	w.typed(2, "link this chat to AB", 0)
	w.applied("AB", "linked", "AB")
	w.typed(3, "link cd", 0)
	w.applied("CD", "primary", "CD") // the role that the chat has stays
	if got := w.roles(); got != "c1:2:linked,c1:3:primary" {
		t.Fatal(got)
	}
	if lines := w.linkLines(); len(lines) != 2 || !strings.Contains(lines[1], `"role":"linked"`) {
		t.Fatal(lines)
	}
}

func TestR_pa_102_ADeclinedProjectIsLinkedAgain(t *testing.T) {
	w := newLinkWorld(t)
	w.typed(1, "don't link cd", 0)
	w.applied("CD", "declined", "--decline", "cd")
	w.typed(2, "link cd", 0)
	w.applied("CD", "linked", "cd")
	if got := w.roles(); got != "c1:2:primary,c1:3:linked" {
		t.Fatal(got)
	}
}

func TestR_pa_103_ANameOfTwoProjectsIsAmbiguous(t *testing.T) {
	w := newLinkWorld(t)
	sqlRun(t, w.common, `INSERT INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (4, '/y/cd', 'CD2', 'cd', 'cd2', '2026-12-01T10:00:00.000Z')`)
	w.typed(1, "link cd", 0)
	code, out, errs := linkRun("cd")
	if code != 2 || out != nil || errs != "pa: ambiguous_project: CD, CD2\n" {
		t.Fatal(code, out, errs)
	}
	w.typed(2, "link CD2", 0)
	w.applied("CD2", "linked", "CD2") // a prefix names one project
}

func TestR_pa_188_LinkNameOfTwoProjectsNeedsThePrefix(t *testing.T) {
	w := newLinkWorld(t)
	sqlRun(t, w.common, `INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES
		(4, '/y/a', 'API', 'api', 'a1', '2026-12-01T10:00:00.000Z'),
		(5, '/y/b', 'AP2', 'api', 'a2', '2026-12-01T10:00:00.000Z')`)
	w.typed(1, "link api", 0)
	w.refused("quote_not_owner_command", "API")
	w.refused("quote_not_owner_command", "AP2")
	w.typed(2, "link AP2", 0)
	w.applied("AP2", "linked", "AP2")
}

func TestR_pa_188_LinkTakesAProjectWithItsNameAsPrefix(t *testing.T) {
	w := newLinkWorld(t)
	sqlRun(t, w.common, `INSERT INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (4, '/y/a', 'API', 'api', 'a1', '2026-12-01T10:00:00.000Z')`)
	w.typed(1, "link api", 0)
	w.applied("API", "linked", "api")
}

func TestR_pa_188_LinkOfAProjectRegisteredAfterTheMessage(t *testing.T) {
	w := newLinkWorld(t)
	sqlRun(t, w.common, "UPDATE projects SET created_at = '2026-12-02T10:00:30.000Z' WHERE prefix = 'CD'")
	w.typed(1, "link cd", 0)
	w.refused("quote_not_owner_command", "cd")
	w.refused("quote_not_owner_command", "cd", "--quote", "link cd")
}

func TestR_pa_102_LinkAndDeclineMakeThePendingQuestionsMoot(t *testing.T) {
	for _, c := range []struct {
		words string
		args  []string
	}{
		{"link cd", []string{"cd"}},
		{"don't link cd", []string{"--decline", "cd"}},
	} {
		t.Run(c.words, func(t *testing.T) {
			w := newLinkWorld(t)
			w.askFor("c1", 3, "cd")
			sqlRun(t, w.common, `INSERT INTO questions (id, tag, chain, reasons, strict, text, options, status, asked_at)
				VALUES ('QF', 'bbbbbbbb', 'c1', '["linked_full","project:3"]', 0, 'q', '[]', 'pending', 'then')`)
			w.typed(1, c.words, 0)
			if code, out, errs := linkRun(c.args...); code != 0 {
				t.Fatal(code, out, errs)
			}
			got := w.column(`SELECT status || ' ' || COALESCE(answer_source, '-') AS v FROM questions
				WHERE reasons LIKE '%"project:3"%'`)
			if got != "moot prompt:1,moot prompt:1" {
				t.Fatal(got)
			}
		})
	}
}

func TestR_pa_102_ALinkedProjectAlsoSettlesItsQuestion(t *testing.T) {
	w := newLinkWorld(t)
	w.typed(1, "link cd", 0)
	w.applied("CD", "linked", "cd")
	sqlRun(t, w.common, `INSERT INTO questions (id, tag, chain, reasons, strict, text, options, status, asked_at)
		VALUES ('QF', 'bbbbbbbb', 'c1', '["linked_full","project:3"]', 0, 'q', '[]', 'pending', 'then')`)
	w.typed(2, "link CD", 0)
	w.applied("CD", "linked", "cd")
	if got := w.column("SELECT status AS v FROM questions WHERE id = 'QF'"); got != "moot" {
		t.Fatal(got)
	}
}

func TestR_pa_103_AnUnknownProjectAndUsage(t *testing.T) {
	w := newLinkWorld(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"zz"}, "pa: no_project: zz"},
		{[]string{"ALL"}, "pa: no_project: ALL"},
		{[]string{"--decline"}, "pa: no_project: no link question"},
		{nil, "pa: usage: pa link"},
		{[]string{"ab", "cd"}, "pa: usage: pa link"},
		{[]string{"cd", "--quote", "x"}, "pa: usage: --quote"},
	} {
		if code, _, errs := linkRun(c.args...); code != 2 || !strings.HasPrefix(errs, c.want) {
			t.Fatal(c.args, code, errs)
		}
	}
	if got := w.roles(); got != "c1:2:primary" {
		t.Fatal(got)
	}
}

func TestR_pa_103_ThePrimaryProjectIsNotDeclined(t *testing.T) {
	w := newLinkWorld(t)
	w.typed(1, "unlink ab", 0)
	w.refused("is_primary", "--decline", "ab")
}

func TestR_pa_103_TheWordsMustNameTheProjectAndTheAction(t *testing.T) {
	w := newLinkWorld(t)
	w.refused("input_not_confirmed", "cd") // the chat has no typed message
	for n, c := range []struct {
		words, reason string
		args          []string
	}{
		{"link it", "quote_not_owner_command", []string{"cd"}},
		{"use cd", "quote_not_owner_command", []string{"cd"}},
		{"no link cd", "quote_not_owner_command", []string{"cd"}},
		{"link cd", "quote_not_owner_command", []string{"--decline", "cd"}},
		{"link cd?", "owner_question", []string{"cd"}},
		{"maybe link cd", "ambiguous_owner_words", []string{"cd"}},
	} {
		w.typed(n+1, c.words, 0)
		w.refused(c.reason, c.args...)
	}
	w.typed(20, "link cd", 1)
	w.refused("quote_in_paste", "cd")
}

func TestR_pa_103_OneInputOrdersOnce(t *testing.T) {
	w := newLinkWorld(t)
	w.typed(1, "link cd", 0)
	w.applied("CD", "linked", "cd")
	w.refused("quote_used", "cd")
}

func TestR_pa_103_AQuoteLocatesTheOwnerInput(t *testing.T) {
	w := newLinkWorld(t)
	w.typed(1, "link cd", 0)
	w.typed(2, "thanks", 0)
	w.refused("quote_not_owner_command", "cd") // the newest message orders nothing
	w.refused("quote_not_found", "cd", "--quote", "please link it")
	w.refused("quote_not_owner_command", "cd", "--quote", "thanks")
	w.applied("CD", "linked", "cd", "--quote", "link cd")
}

func TestR_pa_103_DeclineWithNoNameTakesThePendingQuestion(t *testing.T) {
	w := newLinkWorld(t)
	id, _ := w.askFor("c1", 3, "cd")
	w.typed(1, "don't link", 0)
	w.refused("quote_not_owner_command", "--decline") // the words name no project
	w.typed(2, "don't link cd", 0)
	w.applied("CD", "declined", "--decline")
	got := w.column("SELECT status || ' ' || answer_source AS v FROM questions WHERE id = '" + id + "'")
	if got != "moot prompt:2" {
		t.Fatal(got)
	}
	if lines := w.column("SELECT command || ' ' || target || ' ' || state AS v FROM consumed"); lines != "link --decline CD done" {
		t.Fatal(lines)
	}
}

func TestR_pa_103_ASessionThatIsNotLiveIsRefused(t *testing.T) {
	w := newLinkWorld(t)
	w.typed(1, "link cd", 0)
	sqlRun(t, w.common, "UPDATE sessions SET last_hook_at = '2026-11-01T10:00:00.000Z'")
	w.refused("session_not_live", "cd")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	if code, _, errs := linkRun("cd"); code != 2 || !strings.HasPrefix(errs, "pa: no_session") {
		t.Fatal(code, errs)
	}
}

func TestR_pa_22_LinkAsksOneLinkedFullQuestionAndDeclineRemoves(t *testing.T) {
	w := newLinkWorld(t)
	w.noPrimary()
	w.typed(1, "link cd", 0)
	w.applied("CD", "primary", "cd")
	w.typed(2, "link ab", 0)
	w.applied("AB", "linked", "ab")
	ab := store.Path(w.home, "ab")
	sqlRun(t, ab, "UPDATE entries SET status = 'archived'")
	fill(t, ab, "AB", "important", 10, 20000)
	for _, day := range []int{2, 8} {
		w.linkedBlock("c1", day)
		if got := w.linkedQuestions(); len(got) != 1 || got[0]["status"] != "pending" {
			t.Fatal(day, got)
		}
	}
	w.typed(3, "unlink ab", 0)
	w.applied("AB", "declined", "--decline", "ab")
	if got := w.linkedQuestions(); got[0]["status"] != "moot" {
		t.Fatal(got)
	}
	if block, _ := w.linkedBlock("c1", 20); strings.Contains(block, "(pa list --project AB)") {
		t.Fatal(block)
	}
}

func TestR_pa_195_LinkAndDeclineTakeTheLongestName(t *testing.T) {
	w := newLinkWorld(t)
	sqlRun(t, w.common, "UPDATE projects SET name = 'scrap' WHERE id = 3")
	sqlRun(t, w.common, `INSERT INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (4, '/x/si', 'SI', 'scrap.it', 'si', '2026-12-01T10:00:00.000Z')`)
	w.typed(1, "link scrap.it", 0)
	w.refused("quote_not_owner_command", "CD")
	w.applied("SI", "linked", "SI") // the refusal used up nothing
	w.typed(2, "don't link scrap.it", 0)
	w.refused("quote_not_owner_command", "--decline", "CD")
	w.askFor("c1", 3, "scrap")
	w.refused("quote_not_owner_command", "--decline") // the pending question
	w.applied("SI", "declined", "--decline", "SI")
	w.typed(3, "link scrap", 0)
	w.applied("CD", "linked", "CD")
}
