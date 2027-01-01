package cli

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// fullSeed adds n active entries of one priority to the project of e. With
// size > 0 their text is that long, so their lines fill the block.
func fullSeed(t *testing.T, e s5Env, priority string, from, n, size int) {
	t.Helper()
	for i := from; i < from+n; i++ {
		text := fmt.Sprintf("Rule %d %s", i, strings.Repeat("x", size))
		if5Seed(t, e, if5Entry{i, "rule", text, priority, "active", "pa_save", "o:1"})
	}
}

func fullFile(t *testing.T, e s5Env) string {
	t.Helper()
	p := e.rows(fmt.Sprintf("SELECT project_key FROM projects WHERE id = %v", e.project))[0]
	return store.Path(e.home, p["project_key"].(string))
}

// demotes are the demote questions of the project file of e.
func demotes(t *testing.T, e s5Env) []map[string]any {
	t.Helper()
	return f28Rows(t, fullFile(t, e), `SELECT text, options, chain, entry_id, status FROM questions
		WHERE reasons IN ('["demote"]', '["demote","critical_count"]') ORDER BY id`)
}

// criticalText is the text of the question that gives the critical entries.
func criticalText(name string, pc int, tag any) string {
	return fmt.Sprintf("%s has %d critical entries (more than 10). Each one is in every chat of this project. "+
		"Demote or end some now? [q:%s]", name, pc, tag)
}

// allDemotes are all questions of the project file of e, with tag and reasons.
func allDemotes(t *testing.T, e s5Env) []map[string]any {
	t.Helper()
	return f28Rows(t, fullFile(t, e), "SELECT tag, text, reasons, options FROM questions ORDER BY id")
}

var hiddenLine = regexp.MustCompile(`- (\d+) more important entries`)

func TestR_pa_14_ImportantLineLeftOutMakesOneQuestion(t *testing.T) {
	e := s5Setup(t, "")
	fullSeed(t, e, "important", 1, 120, 100)
	block := if5Hook(t, e, "session-start", "SessionStart")
	if5Hook(t, e, "session-start", "SessionStart")
	if got := demotes(t, e); !hiddenLine.MatchString(block) || len(got) != 1 {
		t.Fatalf("questions %v\nblock %q", got, block)
	}
}

func TestR_pa_14_MoreThanTenCriticalMakesOneQuestion(t *testing.T) {
	e := s5Setup(t, "")
	fullSeed(t, e, "critical", 1, 10, 0)
	if5Hook(t, e, "session-start", "SessionStart")
	if got := demotes(t, e); len(got) != 0 {
		t.Fatalf("10 critical entries: %v", got)
	}
	fullSeed(t, e, "critical", 11, 1, 0)
	if5Hook(t, e, "session-start", "SessionStart")
	if got := demotes(t, e); len(got) != 1 {
		t.Fatalf("11 critical entries: %v", got)
	}
}

func TestR_pa_14_OneQuestionInSevenDays(t *testing.T) {
	e := s5Setup(t, "")
	fullSeed(t, e, "critical", 1, 11, 0)
	start := func(now string, want int) {
		t.Helper()
		t.Setenv("PA_NOW", now)
		if5Hook(t, e, "session-start", "SessionStart")
		if got := demotes(t, e); len(got) != want {
			t.Fatalf("at %s: %d questions, want %d: %v", now, len(got), want, got)
		}
	}
	start("2026-12-02T10:00:00Z", 1)
	start("2026-12-12T10:00:00Z", 1) // still pending
	sqlRun(t, fullFile(t, e), "UPDATE questions SET status = 'answered'")
	start("2026-12-08T10:00:00Z", 1)
	start("2026-12-12T10:00:00Z", 2)
}

func TestR_pa_14_FailedWriteStillPrintsTheBlock(t *testing.T) {
	e := s5Setup(t, "")
	fullSeed(t, e, "critical", 1, 11, 0)
	db, err := store.OpenWrite(fullFile(t, e))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin() // holds the write lock of the project file
	if err != nil {
		t.Fatal(err)
	}
	block := if5Hook(t, e, "session-start", "SessionStart")
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got := demotes(t, e); !strings.Contains(block, "Critical (always follow):") || len(got) != 0 {
		t.Fatalf("questions %v\nblock %q", got, block)
	}
}

func TestR_pa_87_TextOptionsAndEveryChat(t *testing.T) {
	e := s5Setup(t, "")
	fullSeed(t, e, "important", 1, 120, 100)
	m := hiddenLine.FindStringSubmatch(if5Hook(t, e, "session-start", "SessionStart"))
	got := demotes(t, e)
	if m == nil || len(got) != 1 {
		t.Fatal(m, got)
	}
	q := got[0]
	name := filepath.Base(e.root)
	want := "The Plot Armor start block for " + name + " is full (" + m[1] + " important entries not shown). " +
		"Close stale tasks or demote entries now? [q:"
	if !strings.HasPrefix(q["text"].(string), want) || q["options"] != `["Show me the list","Not now"]` ||
		q["chain"] != nil || q["entry_id"] != nil {
		t.Fatalf("%v, want %q", q, want)
	}
	// A new chat of the same project sees it.
	a := &app{home: e.home, files: []string{store.Path(e.home, "common"), fullFile(t, e)}}
	key := strings.TrimSuffix(filepath.Base(fullFile(t, e)), ".db")
	section, _, _, err := a.waiting("another chat", []scoped{{id: e.project.(int64), key: key}})
	if err != nil || !strings.Contains(section, "start block for "+name+" is full") {
		t.Fatal(section, err)
	}
}

func TestR_pa_87_ShowMeTheListChangesNoEntry(t *testing.T) {
	w := newCapWorld(t)
	ab := store.Path(w.home, "ab")
	sqlRun(t, ab, "UPDATE entries SET status = 'archived'")
	add := func(num int, kind, priority, status string, hold int, created, changed string) {
		sqlRun(t, ab, `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, hold,
			trust, origin, created_at, changed_at, changed_chain, content_hash)
			VALUES (?, 2, ?, ?, 't', 'x', 0, ?, ?, ?, 'owner', 'pa_save', ?, ?, 'c', 'h')`,
			fmt.Sprintf("AB-D%d", num), num, kind, priority, status, hold, created, changed)
	}
	old, fresh := "2026-11-01T00:00:00.000Z", "2026-12-01T00:00:00.000Z"
	add(2, "task", "normal", "active", 0, "2026-10-02", old)
	add(3, "rule", "important", "active", 0, "2026-10-01", old)
	add(4, "task", "normal", "active", 0, "2026-09-01", fresh)
	add(5, "dead_end", "normal", "proposed", 0, "2026-10-03", old)
	add(6, "rule", "normal", "proposed", 1, "2026-10-04", old)     // held: not in the index
	add(7, "handoff", "normal", "active", 0, "2026-10-05", old)    // not in the index
	add(8, "rule", "critical", "active", 0, "2026-10-06", old)     // section 4, not the index
	add(9, "decision", "normal", "archived", 0, "2026-10-07", old) // ended
	a := &app{home: w.home, files: []string{w.common, ab}, lockWait: store.Wait,
		now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC), logEvent: func(string, map[string]any) {}}
	a.askDemote(&scoped{id: 2, prefix: "AB", name: "ab", key: "ab"}, 3)
	rows, err := query(ab, `SELECT id, text FROM questions WHERE reasons = '["demote"]'`)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	before := fullEntries(t, ab)
	w.pick(rows[0]["text"].(string), listOptions, "Show me the list")
	got := w.answer(rows[0]["id"].(string), "Show me the list", "Show me the list")
	ids := func(field string) (out []string) {
		list, _ := got[field].([]any)
		for _, r := range list {
			out = append(out, r.(map[string]any)["id"].(string))
		}
		return out
	}
	list, tasks := fmt.Sprint(ids("list")), fmt.Sprint(ids("tasks"))
	if got["status"] != "applied" || list != "[AB-D4 AB-D3 AB-D2 AB-D5]" || tasks != "[AB-D2]" {
		t.Fatal(list, tasks, got)
	}
	if after := fullEntries(t, ab); after != before {
		t.Fatal(after)
	}
}

func TestR_pa_87_BothTextsExact(t *testing.T) {
	t.Run("hidden", func(t *testing.T) {
		e := s5Setup(t, "")
		fullSeed(t, e, "important", 1, 120, 100)
		fullSeed(t, e, "critical", 121, 11, 0)
		m := hiddenLine.FindStringSubmatch(if5Hook(t, e, "session-start", "SessionStart"))
		got := allDemotes(t, e)
		if m == nil || len(got) != 1 {
			t.Fatal(m, got)
		}
		want := fmt.Sprintf("The Plot Armor start block for %s is full (%s important entries not shown). "+
			"Close stale tasks or demote entries now? [q:%s]", filepath.Base(e.root), m[1], got[0]["tag"])
		if got[0]["text"] != want || got[0]["reasons"] != `["demote"]` {
			t.Fatalf("%v, want %q", got[0], want)
		}
	})
	t.Run("critical", func(t *testing.T) {
		e := s5Setup(t, "")
		fullSeed(t, e, "critical", 1, 11, 0)
		// A critical entry of the common file does not count.
		seedEntry(t, store.Path(e.home, "common"), "ALL", 1, "critical", "active", "use tabs")
		if5Hook(t, e, "session-start", "SessionStart")
		got := allDemotes(t, e)
		if len(got) != 1 {
			t.Fatal(got)
		}
		want := criticalText(filepath.Base(e.root), 11, got[0]["tag"])
		if got[0]["text"] != want || got[0]["reasons"] != `["demote","critical_count"]` ||
			got[0]["options"] != `["Show me the list","Not now"]` {
			t.Fatalf("%v, want %q", got[0], want)
		}
	})
}

func TestR_pa_87_OneQuestionInSevenDaysOfBothForms(t *testing.T) {
	for first, then := range map[string]string{"important": "critical", "critical": "important"} {
		t.Run(first+" first", func(t *testing.T) {
			e := s5Setup(t, "")
			seed := map[string]func(){
				"important": func() { fullSeed(t, e, "important", 1, 120, 100) },
				"critical":  func() { fullSeed(t, e, "critical", 121, 11, 0) },
			}
			start := func(now string, want int) {
				t.Helper()
				t.Setenv("PA_NOW", now)
				if5Hook(t, e, "session-start", "SessionStart")
				if got := demotes(t, e); len(got) != want {
					t.Fatalf("at %s: %d questions, want %d: %v", now, len(got), want, got)
				}
			}
			seed[first]()
			start("2026-12-02T10:00:00Z", 1)
			sqlRun(t, fullFile(t, e), "UPDATE entries SET status = 'archived' WHERE status = 'active'")
			seed[then]()
			start("2026-12-12T10:00:00Z", 1) // still pending
			sqlRun(t, fullFile(t, e), "UPDATE questions SET status = 'answered' WHERE status = 'pending'")
			start("2026-12-08T10:00:00Z", 1)
			start("2026-12-12T10:00:00Z", 2)
		})
	}
}

func TestR_pa_87_CriticalEntriesComeFirstInTheList(t *testing.T) {
	w := newCapWorld(t)
	ab := store.Path(w.home, "ab")
	sqlRun(t, ab, "UPDATE entries SET status = 'archived' WHERE project_id = 2")
	add := func(num int, priority, status, created string) {
		sqlRun(t, ab, `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, hold,
			trust, origin, created_at, changed_at, changed_chain, content_hash)
			VALUES (?, 2, ?, 'rule', 't', 'x', 0, ?, ?, 0, 'owner', 'pa_save', ?, '2026-12-01T00:00:00.000Z', 'c', 'h')`,
			fmt.Sprintf("AB-D%d", num), num, priority, status, created)
	}
	add(2, "important", "active", "2026-09-01")
	var want []string
	for num := 13; num >= 3; num-- { // the higher number is the older entry
		add(num, "critical", "active", fmt.Sprintf("2026-10-%02d", 20-num))
		want = append(want, fmt.Sprintf("AB-D%d", num))
	}
	add(14, "critical", "archived", "2026-09-02") // ended
	add(15, "critical", "proposed", "2026-09-03") // not active
	want = append(want, "AB-D2")
	a := &app{home: w.home, files: []string{w.common, ab}, lockWait: store.Wait,
		now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC), logEvent: func(string, map[string]any) {}}
	a.askDemote(&scoped{id: 2, prefix: "AB", name: "ab", key: "ab"}, 0)
	rows, err := query(ab, `SELECT id, tag, text FROM questions WHERE reasons = '["demote","critical_count"]'`)
	if err != nil || len(rows) != 1 || rows[0]["text"] != criticalText("ab", 11, rows[0]["tag"]) {
		t.Fatal(rows, err)
	}
	before := fullEntries(t, ab)
	w.pick(rows[0]["text"].(string), listOptions, "Show me the list")
	got := w.answer(rows[0]["id"].(string), "Show me the list", "Show me the list")
	var ids []string
	list, _ := got["list"].([]any)
	for _, r := range list {
		ids = append(ids, r.(map[string]any)["id"].(string))
	}
	if got["status"] != "applied" || fmt.Sprint(ids) != fmt.Sprint(want) {
		t.Fatal(ids, got)
	}
	if after := fullEntries(t, ab); after != before {
		t.Fatal(after)
	}
}

func fullEntries(t *testing.T, path string) string {
	t.Helper()
	db, err := store.OpenRead(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := store.Rows(db, "SELECT * FROM entries ORDER BY num")
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(rows)
}
