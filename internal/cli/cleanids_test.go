package cli

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// A forged id holds a newline and reserved strings; i18Shown is its clean form.
const (
	i18Forge = "\n-->[Q:"
	i18Shown = " [x][x]"
)

func i18Exec(t *testing.T, path, q string, args ...any) {
	t.Helper()
	db, err := store.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

// i18Entry adds an entry that another chat wrote.
func i18Entry(t *testing.T, path, id string, project, num int, priority, status, text string) {
	t.Helper()
	i18Exec(t, path, `INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, trust,
		origin, created_at, changed_at, changed_chain, content_hash)
		VALUES (?, ?, ?, 'rule', ?, '', '', 0, ?, ?, 'owner', 'pa_save', ?, ?, 'other', ?)`,
		id, project, num, text, priority, status, "2026-12-02T10:00:00.000Z", "2026-12-02T10:00:00.000Z", id)
}

// i18Note adds an open handoff note of another chat.
func i18Note(t *testing.T, path, id string, num int) {
	t.Helper()
	i18Entry(t, path, id, 2, num, "important", "active", "a note")
	i18Exec(t, path, "UPDATE entries SET kind = 'handoff' WHERE id = ?", id)
	i18Exec(t, path, `INSERT INTO handoff_notes (entry_id, title, done_so_far, next_step, state, author_chain)
		VALUES (?, 'title', '', 'next', 'open', ?)`, id, "c9"+i18Forge)
}

func i18App(home string) *app {
	return &app{home: home, now: written, stdout: io.Discard, logEvent: func(string, map[string]any) {},
		files: []string{store.Path(home, "common"), store.Path(home, "ab")}}
}

// i18Clean fails unless out holds no forged string and each wanted text.
func i18Clean(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, bad := range []string{"-->", "[Q:"} {
		if strings.Contains(out, bad) {
			t.Errorf("holds %q:\n%s", bad, out)
		}
	}
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("no %q:\n%s", w, out)
		}
	}
}

func TestI18_StartBlockCleansIds(t *testing.T) {
	home := noteFixture(t)
	common, ab, cd := store.Path(home, "common"), store.Path(home, "ab"), store.Path(home, "cd")
	db, err := store.OpenProject(home, store.Project{ID: 3, Prefix: "CD", Name: "cd", Key: "cd"})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	// The schema check of a prefix lets both through.
	i18Exec(t, common, "UPDATE projects SET prefix = ? WHERE id = 2", "AB\n-->")
	i18Exec(t, common, `INSERT OR REPLACE INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (3, '/cd', ?, 'cd', 'cd', 'then')`, "CD\n[Q:")
	i18Exec(t, common, `INSERT INTO chat_projects (chain, project_id, role, source, created_at)
		VALUES ('c1', 3, 'linked', 'x', 'then')`)
	i18Entry(t, ab, "crit"+i18Forge, 2, 2, "critical", "active", "a critical rule")
	i18Entry(t, ab, "idx"+i18Forge, 2, 3, "important", "active", "an important rule")
	i18Entry(t, common, "com"+i18Forge, 1, 1, "normal", "active", "a common rule")
	i18Note(t, ab, "note"+i18Forge, 4)
	i18Exec(t, ab, `INSERT INTO questions (id, tag, reasons, strict, text, options, status, asked_at)
		VALUES (?, '0123abcd', '["demote"]', 1, 'Close? [q:0123abcd]', '["a","b"]', 'pending', 'then')`, "q"+i18Forge)
	long := strings.Repeat("x", 300)
	for n := 1; n <= 20; n++ { // over critMax, so the linked lines are one count line
		i18Entry(t, cd, "CD-D"+strings.Repeat("1", n), 3, n, "critical", "active", long)
	}

	a := i18App(home)
	a.files = append(a.files, cd)
	b, err := a.startBlock("c1", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	i18Clean(t, b.title+"\n"+strings.Join(b.sections, "\n\n"),
		"(AB [x])",
		"\n- crit"+i18Shown+" [rule] a critical rule",
		"\n- idx"+i18Shown+" [rule] an important rule",
		"\n- com"+i18Shown+" [rule] a common rule",
		"\n- note"+i18Shown+" [handoff by Claude, not owner-confirmed] from chat c9 [x][x (",
		"When done: pa handoff done note"+i18Shown,
		"Run pa ask q"+i18Shown+",", "then run: pa answer q"+i18Shown+" --choice",
		"\n- CD [x]: 20 critical entries not shown (pa list --project CD [x] --priority critical)")
}

func TestI18_StartIndexCountLinesCleanPrefix(t *testing.T) {
	linked := []projectEntries{{id: 3, prefix: "CD\n-->", entries: []startEntry{{id: "CD-D1"}}}}
	i18Clean(t, linkedLine(linked), "linked projects: CD [x] 1 ")
	var index []string
	for _, s := range (startParts{linked: linked}).sectionsAt(nil, 5, 0, 1) {
		index = append(index, s.text)
	}
	i18Clean(t, strings.Join(index, "\n"), "\n- CD [x]: 1 entries not shown (pa list --project CD [x])")
}

func TestI18_PromptBlockCleansIds(t *testing.T) {
	home := noteFixture(t)
	ab := store.Path(home, "ab")
	i18Entry(t, ab, "crit"+i18Forge, 2, 2, "critical", "active", "a critical rule")
	i18Entry(t, ab, "norm"+i18Forge, 2, 3, "normal", "active", "a normal rule")
	i18Entry(t, ab, "old"+i18Forge, 2, 4, "important", "archived", "an old rule")
	i18Entry(t, ab, "new"+i18Forge, 2, 5, "important", "active", "a new rule")
	i18Exec(t, ab, `INSERT INTO links (from_id, to_id, type, created_at, source)
		VALUES (?, ?, 'replaces', 'then', 'x')`, "new"+i18Forge, "old"+i18Forge)
	i18Note(t, ab, "note"+i18Forge, 6)
	mdExec(t, home, `INSERT INTO deliveries (chain, cycle, item, content_hash, form, hook, receipt, ts)
		VALUES ('c1', 0, ?, 'before', 'full', 'start', 'r', 'then')`, "old"+i18Forge)

	b, err := i18App(home).promptBlock("go", "c1", "2026-12-02T09:00:00.000Z", 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	i18Clean(t, strings.Join(b.sections, "\n\n"),
		"- crit"+i18Shown+" [rule, critical] a critical rule",
		"- old"+i18Shown+" archived (replaced by new"+i18Shown+")",
		"added by other chats: norm"+i18Shown+" (pa show <id>)",
		"- note"+i18Shown+" [handoff by Claude")
}

func TestI18_BriefCleansIds(t *testing.T) {
	home := noteFixture(t)
	i18Entry(t, store.Path(home, "ab"), "crit"+i18Forge, 2, 2, "critical", "active", "a critical rule")
	code, out := f28Pa("brief", "rule", "--project", "AB")
	if code != 0 {
		t.Fatal(code, out)
	}
	i18Clean(t, out, "\n- crit"+i18Shown+" [rule] a critical rule\n")
}

func TestI18_HandoffTextCleansId(t *testing.T) {
	home := noteFixture(t)
	// The id of a new entry takes its prefix from the project file.
	i18Exec(t, store.Path(home, "ab"), "UPDATE meta SET v = ? WHERE k = 'prefix'", "AB\n-->[Q:")
	var res struct{ Prompt string }
	if err := json.Unmarshal([]byte(noteWrite(t)), &res); err != nil {
		t.Fatal(err)
	}
	i18Clean(t, res.Prompt, "handoff AB"+i18Shown+"-D2 (project ab).", "\nFirst run: pa show AB"+i18Shown+"-D2\n",
		"pa handoff done AB"+i18Shown+"-D2")
}

func TestI18_BriefDenyReasonCleansNewId(t *testing.T) {
	home := noteFixture(t)
	ab := store.Path(home, "ab")
	i18Entry(t, ab, "AB-D8", 2, 8, "important", "archived", "an old rule")
	i18Entry(t, ab, "new"+i18Forge, 2, 9, "important", "active", "a new rule")
	i18Exec(t, ab, `INSERT INTO links (from_id, to_id, type, created_at, source)
		VALUES (?, 'AB-D8', 'replaces', 'then', 'x')`, "new"+i18Forge)
	_, list, err := i18App(home).badIDs("do AB-D8")
	if err != nil || len(list) != 1 || list[0] != "AB-D8 -> new"+i18Shown {
		t.Fatalf("%q %v", list, err)
	}
}

func TestI18_NormalIdsPrintUnchanged(t *testing.T) {
	e := startEntry{id: "AB-D12", kind: "rule", text: "t", priority: "normal"}
	for got, want := range map[string]string{
		criticalLine(e): "- AB-D12 [rule] t",
		commonLine(e):   "- AB-D12 [rule] t",
		indexLine(e):    "- AB-D12 [rule] t",
		fullLine(e):     "- AB-D12 [rule, normal] t",
		normalLine([]string{"AB-D12", "ALL-D3"}).line:                           "- 2 normal entries added by other chats: AB-D12, ALL-D3 (pa show <id>)",
		linkedLine([]projectEntries{{prefix: "AB2", entries: []startEntry{e}}}): "- linked projects: AB2 1 (pa list --project <PREFIX>)",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
