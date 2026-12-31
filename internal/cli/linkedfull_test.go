package cli

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// newLinkedWorld is newLinkWorld with CD as the primary project of chat c1 and
// AB, which has a file, as its linked project.
func newLinkedWorld(t *testing.T) (*capWorld, string) {
	w := newLinkWorld(t)
	sqlRun(t, w.common, "UPDATE chat_projects SET role = 'linked' WHERE project_id = 2")
	sqlRun(t, w.common, `INSERT INTO chat_projects (chain, project_id, role, source, created_at)
		VALUES ('c1', 3, 'primary', 'x', 'then')`)
	ab := store.Path(w.home, "ab")
	sqlRun(t, ab, "UPDATE entries SET status = 'archived'")
	return w, ab
}

// linkedApp is an app on the files of w at the given day of December 2026.
func (w *capWorld) linkedApp(day int, events *[]string) *app {
	return &app{home: w.home, now: time.Date(2026, 12, day, 10, 0, 0, 0, time.UTC), lockWait: store.Wait,
		files: []string{w.common, store.Path(w.home, "ab")},
		logEvent: func(name string, f map[string]any) {
			*events = append(*events, strings.TrimSpace(fmt.Sprint(name, " ", f["message"])))
		}}
}

// linkedBlock builds the start block of the chain and gives its text and the
// names of the events of the block.
func (w *capWorld) linkedBlock(chain string, day int) (string, string) {
	w.t.Helper()
	var logged, names []string
	block, err := w.linkedApp(day, &logged).startBlock(chain, "/nowhere")
	if err != nil {
		w.t.Fatal(err)
	}
	for _, l := range logged {
		if strings.HasPrefix(l, "error") {
			w.t.Fatal(l)
		}
	}
	for _, e := range block.events {
		names = append(names, fmt.Sprint(e.name, " ", e.fields["project"]))
	}
	return strings.Join(block.sections, "\n\n"), strings.Join(names, ",")
}

func (w *capWorld) linkedQuestions() []map[string]any {
	w.t.Helper()
	rows, err := query(w.common, `SELECT id, tag, chain, text, options, status, strict FROM questions
		WHERE reasons = '["linked_full","project:2"]' ORDER BY id`)
	if err != nil {
		w.t.Fatal(err)
	}
	return rows
}

func TestR_pa_100_IndexCutShowsCountLineAsksAndLogs(t *testing.T) {
	w, ab := newLinkedWorld(t)
	fill(t, ab, "AB", "important", 10, 20000)
	block, events := w.linkedBlock("c1", 2)
	if !strings.Contains(block, " entries not shown (pa list --project AB)") || events != "linked_index_cut AB" {
		t.Fatal(events, block)
	}
	got := w.linkedQuestions()
	if len(got) != 1 {
		t.Fatal(got)
	}
	var k int
	if _, err := fmt.Sscanf(block[strings.Index(block, "- AB: "):], "- AB: %d entries", &k); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("The Plot Armor index of linked project ab does not fit in this chat "+
		"(%d entries shown only as a count). Show the list now? [q:%s]", k, got[0]["tag"])
	if got[0]["text"] != want || got[0]["options"] != `["Show me the list","Unlink ab","Not now"]` ||
		got[0]["chain"] != "c1" || got[0]["strict"] != int64(0) || got[0]["status"] != "pending" {
		t.Fatalf("%v, want %q", got[0], want)
	}
}

func TestR_pa_100_CriticalCutShowsCountLineAsksAndLogs(t *testing.T) {
	w, ab := newLinkedWorld(t)
	fill(t, ab, "AB", "critical", 10, 6000)
	block, events := w.linkedBlock("c1", 2)
	if !strings.Contains(block, " critical entries not shown (pa list --project AB --priority critical)") ||
		events != "linked_critical_cut AB" || len(w.linkedQuestions()) != 1 {
		t.Fatal(events, block, w.linkedQuestions())
	}
}

func TestR_pa_100_NoCutNoQuestion(t *testing.T) {
	w, ab := newLinkedWorld(t)
	fill(t, ab, "AB", "important", 10, 1000)
	if _, events := w.linkedBlock("c1", 2); events != "" || len(w.linkedQuestions()) != 0 {
		t.Fatal(events, w.linkedQuestions())
	}
}

func TestR_pa_100_OneQuestionPerChatAndProjectInSevenDays(t *testing.T) {
	w, ab := newLinkedWorld(t)
	fill(t, ab, "AB", "critical", 10, 6000)
	fill(t, ab, "AB", "important", 100, 20000) // both cuts of one block make one
	count := func(chain string, day, want int) {
		t.Helper()
		if _, events := w.linkedBlock(chain, day); events != "linked_critical_cut AB,linked_index_cut AB" {
			t.Fatal(events)
		}
		if got := w.linkedQuestions(); len(got) != want {
			t.Fatalf("day %d of %s: %v", day, chain, got)
		}
	}
	count("c1", 2, 1)
	count("c1", 12, 1) // still pending
	sqlRun(t, w.common, "UPDATE questions SET status = 'answered'")
	count("c1", 8, 1)
	count("c1", 10, 2)
	sqlRun(t, w.common, `INSERT INTO chat_projects (chain, project_id, role, source, created_at)
		SELECT 'c2', project_id, role, source, created_at FROM chat_projects WHERE chain = 'c1'`)
	count("c2", 10, 3)
}

func TestR_pa_100_LastStepGivesOneLineAndAsksForEachProject(t *testing.T) {
	w, _ := newLinkedWorld(t)
	parts := startParts{critical: []projectEntries{{id: 1, prefix: "ALL"}}}
	var projects []scoped
	for i := range 250 {
		prefix := fmt.Sprintf("P%d", i)
		projects = append(projects, scoped{id: int64(10 + i), role: "linked", prefix: prefix, name: prefix})
		parts.linked = append(parts.linked, projectEntries{id: int64(10 + i), prefix: prefix,
			entries: []startEntry{{id: prefix + "-D1", kind: "rule", text: strings.Repeat("x", 90)}}})
	}
	var logged []string
	a := w.linkedApp(2, &logged)
	a.files = []string{w.common}
	b := startBlock{title: "t"}
	b.fit(parts)
	a.askLinkedFull("c1", projects, parts, b.events)
	rows, err := query(w.common, "SELECT count(*) AS n FROM questions")
	if err != nil || b.step != 6 || !strings.Contains(strings.Join(b.sections, "\n"), "- linked projects: P0 1, ") ||
		rows[0]["n"] != int64(250) {
		t.Fatal(b.step, rows, err, logged[:min(1, len(logged))])
	}
}

// linkedQuestion makes the question of AB and gives its id, text and options.
func (w *capWorld) linkedQuestion() (id, text string, options []string) {
	w.t.Helper()
	var logged []string
	w.linkedApp(2, &logged).askLinkedFull("c1", []scoped{{id: 2, prefix: "AB", name: "ab"}},
		startParts{linked: []projectEntries{{prefix: "AB", entries: make([]startEntry, 3)}}},
		[]event{{"linked_index_cut", map[string]any{"project": "AB"}}})
	got := w.linkedQuestions()
	if len(got) != 1 {
		w.t.Fatal(got, logged)
	}
	return got[0]["id"].(string), got[0]["text"].(string), []string{"Show me the list", "Unlink ab", "Not now"}
}

func (w *capWorld) linkedState(ab string) string {
	w.t.Helper()
	return w.roles() + "|" + fullEntries(w.t, ab)
}

func TestR_pa_101_ShowMeTheListChangesNothing(t *testing.T) {
	w, ab := newLinkedWorld(t)
	add := func(num int, kind, priority, status string, hold int, created, changed string) {
		sqlRun(t, ab, `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status, hold,
			trust, origin, created_at, changed_at, changed_chain, content_hash)
			VALUES (?, 2, ?, ?, 't', 'x', 0, ?, ?, ?, 'owner', 'pa_save', ?, ?, 'c', 'h')`,
			fmt.Sprintf("AB-D%d", num), num, kind, priority, status, hold, created, changed)
	}
	old, fresh := "2026-11-01T00:00:00.000Z", "2026-12-01T00:00:00.000Z"
	add(30, "task", "normal", "active", 0, "2026-10-02", old)
	add(31, "rule", "important", "active", 0, "2026-10-01", old)
	add(32, "task", "normal", "active", 0, "2026-09-01", fresh)
	add(33, "rule", "critical", "active", 0, "2026-10-03", old)
	add(34, "rule", "normal", "proposed", 1, "2026-10-04", old) // held: never shown
	add(35, "handoff", "normal", "active", 0, "2026-10-05", old)
	add(36, "decision", "normal", "archived", 0, "2026-10-06", old)
	id, text, options := w.linkedQuestion()
	before := w.linkedState(ab)
	w.pick(text, options, "Show me the list")
	got := w.answer(id, "Show me the list", "Show me the list")
	ids := func(field string) (out []string) {
		list, _ := got[field].([]any)
		for _, r := range list {
			out = append(out, r.(map[string]any)["id"].(string))
		}
		return out
	}
	list, tasks := fmt.Sprint(ids("list")), fmt.Sprint(ids("tasks"))
	if got["status"] != "applied" || list != "[AB-D32 AB-D31 AB-D30 AB-D33]" || tasks != "[AB-D30]" {
		t.Fatal(list, tasks, got)
	}
	if after := w.linkedState(ab); after != before {
		t.Fatal(after)
	}
}

func TestR_pa_101_UnlinkDeclinesTheProjectForThisChat(t *testing.T) {
	for _, typed := range []bool{false, true} {
		t.Run(fmt.Sprint("typed ", typed), func(t *testing.T) {
			w, ab := newLinkedWorld(t)
			sqlRun(t, w.common, `INSERT INTO chat_projects (chain, project_id, role, source, created_at)
				VALUES ('c2', 2, 'linked', 'x', 'then')`)
			id, text, options := w.linkedQuestion()
			entries := fullEntries(t, ab)
			if typed {
				w.say(text)
				w.input("typed:1", "typed", "unlink", "[]")
			} else {
				w.pick(text, options, "Unlink ab")
			}
			quote := "Unlink ab"
			if typed {
				quote = "unlink"
			}
			got := w.answer(id, "Unlink ab", quote)
			if got["status"] != "applied" || w.roles() != "c1:2:declined,c1:3:primary,c2:2:linked" ||
				fullEntries(t, ab) != entries {
				t.Fatal(got, w.roles())
			}
		})
	}
}

func TestR_pa_101_NotNowChangesNothing(t *testing.T) {
	w, ab := newLinkedWorld(t)
	id, text, options := w.linkedQuestion()
	before := w.linkedState(ab)
	w.pick(text, options, "Not now")
	got := w.answer(id, "Not now", "Not now")
	if got["status"] != "applied" || got["list"] != nil || w.linkedState(ab) != before {
		t.Fatal(got, w.roles())
	}
}
