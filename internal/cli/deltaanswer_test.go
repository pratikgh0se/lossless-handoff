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
	dChange(t, e, w.ab, dMiss) // no held save contradicts it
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

// daCommonOld is a world in which the entry that D1 stands for is ALL-D9, in the
// common file, with a held save for all projects against it, and D1 changed.
func daCommonOld(t *testing.T) (w *seamWorld, e f28Env) {
	t.Helper()
	w, e, prefix := daWorld(t, dRule)
	daEntry(w, w.common, "ALL-D9", 9, "use port 1", "active", 0)
	daEntry(w, w.common, "ALL-D500", 500, "never use port 500", "proposed", 1)
	w.exec(w.common, `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES ('C500', 'ALL-D500', 'ALL-D9', 'contradiction', 0.5, 'polarity', 'open', 'x')`)
	w.exec(w.common, `INSERT INTO questions (id, tag, entry_id, conflict_id, chain, reasons, strict, text, options,
		status, asked_at) VALUES ('Q500', 'Q500', 'ALL-D500', 'C500', 'c', '["conflict","all"]', 1, 't',
		'["a","b"]', 'pending', 'x')`)
	w.exec(w.ab, "UPDATE entries SET status = 'archived', moved_to = 'ALL-D9' WHERE id = ?", prefix+"-D1")
	dChange(t, e, w.ab, daChanged)
	return w, e
}

// daEntry puts a rule into the file at path.
func daEntry(w *seamWorld, path, id string, num int, text, status string, hold int) {
	w.t.Helper()
	w.exec(path, `INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold, trust,
		origin, created_at, changed_at, changed_chain, status_source, content_hash) VALUES (?, 1, ?, 'rule',
		?, 'w', 'x', 0, 'important', ?, ?, 'imported', 'migration', 'x', 'x', 'c', 's', 'h')`,
		id, num, text, status, hold)
}

// daCommonState is the old entry, the held save and its pending question.
func daCommonState(t *testing.T, path string) []map[string]any {
	t.Helper()
	return f28Rows(t, path, `SELECT e.id, e.status, e.hold, e.priority, e.moved_to, e.changed_chain,
		(SELECT q.reasons FROM questions q WHERE q.entry_id = e.id AND q.status = 'pending') AS pending
		FROM entries e WHERE e.id IN ('ALL-D9', 'ALL-D500') ORDER BY e.num`)
}

func daWantCommon(t *testing.T, path string) {
	t.Helper()
	got := daCommonState(t, path)
	if got[0]["status"] != "archived" || got[0]["moved_to"] != nil || got[0]["changed_chain"] != "c1" {
		t.Fatalf("old entry %v", got[0])
	}
	if got[1]["status"] != "proposed" || got[1]["hold"] != int64(1) || got[1]["pending"] != `["all"]` {
		t.Fatalf("held save %v", got[1])
	}
}

func TestR_pa_31_AHeldSaveForAllProjectsKeepsItsAllQuestion(t *testing.T) {
	w, _ := daCommonOld(t)
	daAnswer(w, daNew(t, w.ab), "Important")
	daWantCommon(t, w.common)
}

func TestR_pa_31_RecoveryFinishesTheArchiveOfAStoppedAnswer(t *testing.T) {
	w, e := daCommonOld(t)
	id := daNew(t, w.ab)
	w.exec(w.common, "CREATE TRIGGER kill BEFORE UPDATE ON entries BEGIN SELECT RAISE(ABORT, 'kill'); END")
	q, _ := w.askReview(w.ab, id)
	w.showPick(q.Text, q.Options, "Important")
	var out, errs strings.Builder
	if code := Run([]string{"answer", q.ID, "--choice", "Important", "--quote", "Important"}, &out, &errs); code == 0 {
		t.Fatalf("answer: %s", out.String())
	}
	if got := []string{daStatus(t, w.ab, id), daStatus(t, w.common, "ALL-D9")}; !reflect.DeepEqual(got,
		[]string{"active important", "active important"}) {
		t.Fatalf("stopped state %v", got)
	}
	w.exec(w.common, "DROP TRIGGER kill")
	w.exec(w.common, "UPDATE consumed SET ts = '2000-01-01T00:00:00.000Z' WHERE state = 'claimed'")
	files, err := store.Files(e.home, func(string, map[string]any) {})
	if err != nil {
		t.Fatal(err)
	}
	now, _ := paths.Now(e.home)
	var logs []map[string]any
	a := &app{home: e.home, now: now, files: files, logEvent: func(event string, fields map[string]any) {
		if event == "status" && fields["id"] == "ALL-D9" {
			logs = append(logs, fields)
		}
	}}
	if err := a.recoverClaims(); err != nil {
		t.Fatal(err)
	}
	daWantCommon(t, w.common)
	if len(logs) != 1 || logs[0]["from"] != "active" || logs[0]["to"] != "archived" {
		t.Fatalf("log lines %v", logs)
	}
	if n := w.count(w.common, "SELECT COUNT(*) AS v FROM consumed WHERE state <> 'done'"); n != "0" {
		t.Fatalf("open claims %s", n)
	}
}

// daReplaced gives the review question of the new entry of a changed D1, and then
// lets X take the place of the old entry that it names.
func daReplaced(t *testing.T) (w *seamWorld, id, x string, q *question) {
	t.Helper()
	w, e, prefix := daWorld(t, dRule)
	old := prefix + "-D1"
	w.exec(w.ab, "UPDATE entries SET status = 'active', status_source = 'typed:owner' WHERE id = ?", old)
	dChange(t, e, w.ab, daChanged)
	id, x = daNew(t, w.ab), prefix+"-D900"
	q, _ = w.askReview(w.ab, id)
	if want := `(why: w) It replaces ` + old + `: "use port 1". [q:`; !strings.Contains(q.Text, want) {
		t.Fatalf("text %q", q.Text)
	}
	daEntry(w, w.ab, x, 900, "use port 9", "active", 0)
	w.exec(w.ab, "UPDATE entries SET status = 'archived' WHERE id = ?", old)
	w.exec(w.ab, "INSERT INTO links (from_id, to_id, type, created_at, source) VALUES (?, ?, 'replaces', 'x', 'typed:x')",
		x, old)
	return w, id, x, q
}

func TestR_pa_198_AnAnswerToAQuestionThatNamesAnotherEntryAsksAgain(t *testing.T) {
	w, id, x, q := daReplaced(t)
	w.showPick(q.Text, q.Options, "Normal")
	if got := w.answer(q.ID, "Normal", "Normal"); got["status"] != "asked" {
		t.Fatal(got)
	}
	if got := []string{daStatus(t, w.ab, id), daStatus(t, w.ab, x)}; !reflect.DeepEqual(got,
		[]string{"proposed important", "active important"}) {
		t.Fatalf("applied: %v", got)
	}
	r := f28Rows(t, w.ab, "SELECT text FROM questions WHERE status = 'pending'")
	if len(r) != 1 || !strings.Contains(r[0]["text"].(string), `It replaces `+x+`: "use port 9".`) {
		t.Fatalf("new question %v", r)
	}
	// The pop-up of the helper has one id: forget the first one.
	w.exec(w.common, "DELETE FROM owner_inputs")
	w.exec(w.common, "DELETE FROM consumed")
	if err := os.Truncate(w.path, 0); err != nil {
		t.Fatal(err)
	}
	daAnswer(w, id, "Normal")
	if got := daStatus(t, w.ab, x); got != "archived important" {
		t.Fatalf("X %s", got)
	}
}

func TestR_pa_198_WithNothingLeftToReplaceTheAnswerApplies(t *testing.T) {
	w, id, x, q := daReplaced(t)
	w.exec(w.ab, "UPDATE entries SET status = 'archived' WHERE id = ?", x)
	w.showPick(q.Text, q.Options, "Normal")
	if got := w.answer(q.ID, "Normal", "Normal"); got["status"] != "applied" {
		t.Fatal(got)
	}
	if got := daStatus(t, w.ab, id); got != "active normal" {
		t.Fatalf("new %s", got)
	}
}

func TestR_pa_198_AnEntryReplacedDuringTheAnswerStopsIt(t *testing.T) {
	w, e, prefix := daWorld(t, dRule)
	old, x := prefix+"-D1", prefix+"-D900"
	w.exec(w.ab, "UPDATE entries SET status = 'active', status_source = 'typed:owner' WHERE id = ?", old)
	dChange(t, e, w.ab, daChanged)
	id := daNew(t, w.ab)
	q, _ := w.askReview(w.ab, id)
	beforeAnswerLock = func() {
		daEntry(w, w.ab, x, 900, "use port 9", "active", 0)
		w.exec(w.ab, "UPDATE entries SET status = 'archived' WHERE id = ?", old)
		w.exec(w.ab, "INSERT INTO links (from_id, to_id, type, created_at, source) VALUES (?, ?, 'replaces', 'x', 'typed:x')",
			x, old)
	}
	defer func() { beforeAnswerLock = func() {} }()
	w.showPick(q.Text, q.Options, "Normal")
	if got := w.answer(q.ID, "Normal", "Normal"); got["reason"] != "question_closed" {
		t.Fatal(got)
	}
	if got := []string{daStatus(t, w.ab, id), daStatus(t, w.ab, x)}; !reflect.DeepEqual(got,
		[]string{"proposed important", "active important"}) {
		t.Fatalf("applied: %v", got)
	}
	if got := f28Rows(t, w.ab, "SELECT id FROM questions WHERE status = 'pending'"); len(got) != 1 {
		t.Fatalf("pending %v", got)
	}
}

func TestR_pa_198_OldTextsThatDoNotFitAreNamedByID(t *testing.T) {
	long := strings.Repeat("a", 300)
	old := []mappedEntry{{id: "AB-D1", text: long}, {id: "AB-D2", text: long}, {id: "AB-D3", text: long}}
	got := reviewBody("AB-D4", "decision", long, long, "0123abcd", old)
	if len(got) > strictMax || !strings.Contains(got, `It replaces AB-D1: "`+long+`".`) ||
		!strings.HasSuffix(got, " It also replaces AB-D3. [q:0123abcd]") {
		t.Fatalf("%d bytes: %s", len(got), got)
	}
}

// daHeld has an acted D1 with a held save against it, changes the line to line
// and answers the review question of the new entry with pick.
func daHeld(t *testing.T, line, pick, reasons string) (w *seamWorld, prefix, id string) {
	t.Helper()
	w, e, prefix := daWorld(t, dRule)
	dAsk(t, w.ab, "Q1", "1", "review", "answered")
	dHeld(t, w.ab, prefix, "500", "1", "important", reasons)
	dChange(t, e, w.ab, line)
	// The old entry stays until the answer, and so does the question.
	if _, _, c := dHeldState(t, w.ab); !slices.Equal(c, []string{"500 open 1"}) {
		t.Fatalf("conflicts %v", c)
	}
	id = daNew(t, w.ab)
	daAnswer(w, id, pick)
	return w, prefix, id
}

func TestR_pa_197_TheReviewAnswerComparesTheHeldSaveWithTheNewEntry(t *testing.T) {
	for pick, want := range map[string][]string{"Use new": {"500 active 0", "archived"}, "Keep old": {"500 rejected 0", "active"}} {
		t.Run(pick, func(t *testing.T) {
			w, _, id := daHeld(t, dHit, "Normal", `["conflict"]`)
			dWantNew(t, w.ab, "500", id, "c")
			q := f28Rows(t, w.ab, "SELECT id, text FROM questions WHERE status = 'pending'")
			// The pop-up of the helper has one id: forget the first one.
			w.exec(w.common, "DELETE FROM owner_inputs")
			w.exec(w.common, "DELETE FROM consumed")
			if err := os.Truncate(w.path, 0); err != nil {
				t.Fatal(err)
			}
			text := q[0]["text"].(string)
			w.showPick(text, []string{"Use new", "Keep old", "Keep both"}, pick)
			if got := w.answer(q[0]["id"].(string), pick, pick); got["status"] != "applied" {
				t.Fatal(got)
			}
			entries, pending, _ := dHeldState(t, w.ab)
			if !slices.Equal(entries, want[:1]) || len(pending) != 0 || !strings.HasPrefix(daStatus(t, w.ab, id), want[1]+" ") {
				t.Fatalf("held %v, new %s, pending %v", entries, daStatus(t, w.ab, id), pending)
			}
		})
	}
}

func TestR_pa_197_TheReviewAnswerWithNoHitReleasesTheHeldSave(t *testing.T) {
	for reasons, want := range map[string][]string{
		`["conflict"]`: {"500 proposed 0"}, `["conflict","flag"]`: {"500 proposed 1", `500 ["flag"]`},
	} {
		t.Run(reasons, func(t *testing.T) {
			w, _, _ := daHeld(t, dMiss, "Normal", reasons)
			entries, pending, conflicts := dHeldState(t, w.ab)
			if got := append(entries, pending...); !slices.Equal(got, want) || !slices.Equal(conflicts, []string{"500 moot 1"}) {
				t.Fatalf("held %v, conflicts %v", got, conflicts)
			}
		})
	}
}

func TestR_pa_197_TheAnswerEndLeavesTheHeldSaveAsItIs(t *testing.T) {
	w, _, _ := daHeld(t, dHit, "End", `["conflict"]`)
	entries, pending, conflicts := dHeldState(t, w.ab)
	if !slices.Equal(entries, []string{"500 proposed 1"}) || !slices.Equal(pending, []string{`500 ["conflict"]`}) ||
		!slices.Equal(conflicts, []string{"500 open 1"}) {
		t.Fatalf("entries %v, pending %v, conflicts %v", entries, pending, conflicts)
	}
}
