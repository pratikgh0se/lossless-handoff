package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const daChanged = "- D1 [2026-11-01] [rule] use port 2 | why: w"

// daWorld imports D1 and gives its file a chat that can answer.
func daWorld(t *testing.T, lines ...string) (w *seamWorld, e f28Env, prefix string) {
	t.Helper()
	e, path, prefix := dSetup(t, lines...)
	w = &seamWorld{t: t, common: store.Path(e.home, "common"), ab: path,
		path: filepath.Join(os.Getenv("PA_CLAUDE_HOME"), "projects", "p", "s1.jsonl")}
	if err := os.MkdirAll(filepath.Dir(w.path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	now, _ := paths.Now(e.home)
	w.exec(w.common, "INSERT INTO chains (chain, created_at) VALUES ('c1', 'then')")
	w.exec(w.common, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
		VALUES ('s1', 'c1', ?, 'x', 'then', ?, 1)`, w.path, now.Format(logx.TimeFormat))
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	return w, e, prefix
}

// daPending lists "num reasons" of the pending questions of the file.
func daPending(t *testing.T, path string) (out []string) {
	t.Helper()
	for _, r := range f28Rows(t, path, `SELECT e.num || ' ' || q.reasons AS s FROM questions q
		JOIN entries e ON e.id = q.entry_id WHERE q.status = 'pending' ORDER BY e.num`) {
		out = append(out, r["s"].(string))
	}
	return out
}

// daAnswer answers the pending review question of the entry id with pick.
func daAnswer(w *seamWorld, id, pick string) {
	w.t.Helper()
	q, made := w.askReview(w.ab, id)
	if q == nil {
		// An entry with no import mark gets no new one; read the pending one.
		r := f28Rows(w.t, w.ab, "SELECT id, text FROM questions WHERE status = 'pending' AND entry_id = '"+id+"'")
		q = &question{ID: r[0]["id"].(string), Text: r[0]["text"].(string),
			Options: []string{"Critical", "Important", "Normal", "End"}}
	} else if made {
		w.t.Fatalf("the delta made no question for %s", id)
	}
	w.showPick(q.Text, q.Options, pick)
	if got := w.answer(q.ID, pick, pick); got["status"] != "applied" {
		w.t.Fatal(got)
	}
}

// daStatus is "status priority" of the entry id.
func daStatus(t *testing.T, path, id string) string {
	t.Helper()
	r := f28Rows(t, path, "SELECT status || ' ' || priority AS s FROM entries WHERE id = '"+id+"'")
	return r[0]["s"].(string)
}

// daNew is the entry that import_map names for D1.
func daNew(t *testing.T, path string) string {
	t.Helper()
	return f28Rows(t, path, "SELECT new_id FROM import_map WHERE old_id = 'D1'")[0]["new_id"].(string)
}

func TestR_pa_31_TheAnswerArchivesTheOldOrTheNewEntry(t *testing.T) {
	for _, pick := range []string{"Critical", "Important", "Normal", "End"} {
		for _, status := range []string{"active", "proposed"} {
			t.Run(pick+" "+status, func(t *testing.T) {
				w, e, prefix := daWorld(t, dRule)
				old := prefix + "-D1"
				w.exec(w.ab, "UPDATE entries SET status = ?, status_source = 'typed:owner' WHERE id = ?", status, old)
				dChange(t, e, w.ab, daChanged)
				id := daNew(t, w.ab)
				daAnswer(w, id, pick)
				want := []string{"archived important", "active " + strings.ToLower(pick)}
				if pick == "End" {
					want = []string{status + " important", "archived important"}
				}
				if got := []string{daStatus(t, w.ab, old), daStatus(t, w.ab, id)}; !reflect.DeepEqual(got, want) {
					t.Fatalf("old and new %v, want %v", got, want)
				}
			})
		}
	}
}

func TestR_pa_31_ASecondChangeKeepsTheOldEntryInTheQuestion(t *testing.T) {
	for _, first := range []string{"unanswered", "End"} {
		t.Run(first, func(t *testing.T) {
			w, e, prefix := daWorld(t, dRule)
			dAsk(t, w.ab, "Q1", "1", "review", "answered")
			dChange(t, e, w.ab, daChanged)
			if first == "End" {
				daAnswer(w, daNew(t, w.ab), "End")
				// The pop-up of the helper has one id: forget the first one.
				w.exec(w.common, "DELETE FROM owner_inputs")
				w.exec(w.common, "DELETE FROM consumed")
				if err := os.Truncate(w.path, 0); err != nil {
					t.Fatal(err)
				}
			}
			dChange(t, e, w.ab, "- D1 [2026-11-01] [rule] use port 3 | why: w")
			id := daNew(t, w.ab)
			if p := daPending(t, w.ab); len(p) != 1 {
				t.Fatalf("pending %v", p)
			}
			daAnswer(w, id, "Normal")
			if got := daStatus(t, w.ab, prefix+"-D1"); got != "archived important" {
				t.Fatalf("old %s", got)
			}
		})
	}
}

func TestR_pa_31_AHeldSaveOfTheArchivedOldEntryIsReleasedOrAskedAgain(t *testing.T) {
	w, e, prefix := daWorld(t, dRule)
	dAsk(t, w.ab, "Q1", "1", "review", "answered")
	dHeld(t, w.ab, prefix, "500", "1", "important", `["conflict"]`)
	dHeld(t, w.ab, prefix, "501", "1", "critical", `["conflict","critical"]`)
	dChange(t, e, w.ab, daChanged)
	daAnswer(w, daNew(t, w.ab), "Normal")
	rows := f28Rows(t, w.ab, "SELECT num, status, hold FROM entries WHERE num IN (500, 501) ORDER BY num")
	if rows[0]["hold"] != int64(0) || rows[0]["status"] != "proposed" || rows[1]["hold"] != int64(1) {
		t.Fatalf("entries %v", rows)
	}
	if p := daPending(t, w.ab); !slices.Equal(p, []string{`501 ["critical"]`}) {
		t.Fatalf("pending %v", p)
	}
}

func TestR_pa_31_AnOldEntryInTheCommonFileIsArchivedThere(t *testing.T) {
	w, e, prefix := daWorld(t, dRule)
	w.exec(w.common, `INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, trust,
		origin, created_at, changed_at, changed_chain, status_source, content_hash) VALUES ('ALL-D9', 1, 9, 'rule',
		'use port 1', 'w', 'x', 0, 'important', 'active', 'imported', 'migration', 'x', 'x', 'c', 's', 'h')`)
	w.exec(w.ab, "UPDATE entries SET status = 'archived', moved_to = 'ALL-D9' WHERE id = ?", prefix+"-D1")
	dChange(t, e, w.ab, daChanged)
	daAnswer(w, daNew(t, w.ab), "Important")
	if got := daStatus(t, w.common, "ALL-D9"); got != "archived important" {
		t.Fatalf("common entry %s", got)
	}
}

func TestR_pa_31_AKillLeavesNoHalfState(t *testing.T) {
	e, path, _ := dSetup(t, dRule)
	dAsk(t, path, "Q1", "1", "review", "answered")
	dExec(t, path, "CREATE TRIGGER kill BEFORE INSERT ON questions BEGIN SELECT RAISE(ABORT, 'kill'); END")
	before := s9State(t, path)
	s9Ledger(t, "r-key", e.root, daChanged)
	if code, out := f28Pa("migrate", "run", "--delta"); code == 0 {
		t.Fatalf("delta: %s", out)
	}
	if after := s9State(t, path); !reflect.DeepEqual(before[1:], after[1:]) {
		t.Fatalf("half state:\n%v\n%v", before, after)
	}
	dExec(t, path, "DROP TRIGGER kill")
	dChange(t, e, path, daChanged)
	if p := daPending(t, path); len(p) != 1 {
		t.Fatalf("pending %v", p)
	}
}

func TestR_pa_131_TheAnswerKeepsOrEndsTheEntry(t *testing.T) {
	for pick, want := range map[string]string{"Important": "active important", "End": "archived important"} {
		t.Run(pick, func(t *testing.T) {
			w, e, prefix := daWorld(t, dRule)
			id := prefix + "-D1"
			w.exec(w.ab, "UPDATE entries SET status = 'active', status_source = 'typed:owner' WHERE id = ?", id)
			dChange(t, e, w.ab, dSup)
			daAnswer(w, id, pick)
			if got := daStatus(t, w.ab, id); got != want {
				t.Fatalf("entry %s, want %s", got, want)
			}
		})
	}
}

func TestR_pa_131_APendingQuestionOfAnotherKindLeavesTheLineForLater(t *testing.T) {
	e, path, prefix := dSetup(t, dRule)
	dAsk(t, path, "Q1", "1", "review", "answered")
	dAsk(t, path, "Q2", "1", "review_level", "pending")
	s9Ledger(t, "r-key", e.root, dSup)
	code, got, raw := dDelta(t)
	if want := []deltaLine{{"r-key", "D1", prefix + "-D1"}}; code != 0 || !reflect.DeepEqual(got.Changed, want) {
		t.Fatalf("delta: exit %d %s", code, raw)
	}
	dExec(t, path, "UPDATE questions SET status = 'answered' WHERE id = 'Q2'")
	dChange(t, e, path, dSup)
	if p := daPending(t, path); !slices.Equal(p, []string{`1 ["review"]`}) {
		t.Fatalf("pending %v", p)
	}
}

func TestR_pa_131_AnEntryThatOnlyReviewRestKeptIsArchived(t *testing.T) {
	for _, line := range []string{dSup, dRes} {
		e, path, _ := dSetup(t, dRule)
		dExec(t, path, "UPDATE entries SET status = 'active', status_source = 'rest:x'")
		dChange(t, e, path, line)
		if p := daPending(t, path); len(p) != 0 || !strings.Contains(fmt.Sprint(dEntries(t, path)), "1 archived import:") {
			t.Fatalf("pending %v, entries %v", p, dEntries(t, path))
		}
	}
}

func TestR_pa_131_ASupersededNewEntryAsksAboutTheOldOne(t *testing.T) {
	e, path, _ := dSetup(t, dRule)
	dAsk(t, path, "Q1", "1", "review", "answered")
	dChange(t, e, path, daChanged)
	dChange(t, e, path, "- D1 [2026-11-01] SUPERSEDED by D9 [2026-11-03]: use port 2 | because: x")
	if p := daPending(t, path); !slices.Equal(p, []string{`1 ["review"]`}) {
		t.Fatalf("pending %v, entries %v", p, dEntries(t, path))
	}
}
