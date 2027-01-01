package cli

import (
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// visibleExec runs one statement on the file of key.
func visibleExec(t *testing.T, home, key, q string, args ...any) {
	t.Helper()
	db, err := store.OpenWrite(store.Path(home, key))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

// visibleAsk stores a pending question; chain "" is no chain.
func visibleAsk(t *testing.T, home, key, id, chain, asked string) {
	t.Helper()
	var c any
	if chain != "" {
		c = chain
	}
	visibleExec(t, home, key, `INSERT INTO questions (id, tag, chain, reasons, strict, text, options, status, asked_at)
		VALUES (?, ?, ?, '["flag"]', 0, ?, '["Yes","No"]', 'pending', ?)`, id, "t"+id, c, "Save "+id+"?", asked)
}

// visibleChat stores a chain with one session that had its last hook at hook.
func visibleChat(t *testing.T, home, chain, sid, hook string) {
	t.Helper()
	mdExec(t, home, "INSERT OR IGNORE INTO chains (chain, created_at) VALUES (?, 'then')", chain)
	mdExec(t, home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
		VALUES (?, ?, 'x', 'x', 'then', ?, 1)`, sid, chain, hook)
}

const visibleNow = "2026-12-02T10:00:00.000Z"

// visibleListed gives the ids of pa list --questions, in order.
func visibleListed(t *testing.T, args ...string) []string {
	t.Helper()
	var out, errs strings.Builder
	if code := Run(append([]string{"list", "--questions", "--json"}, args...), &out, &errs); code != 0 {
		t.Fatal(code, errs.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out.String()), &rows); err != nil {
		t.Fatal(err, out.String())
	}
	ids := []string{}
	for _, r := range rows {
		if len(r) != 3 {
			t.Fatal("keys of a row", r)
		}
		ids = append(ids, r["id"].(string))
	}
	return ids
}

// visibleBlocks gives the count and the question of the start block and the
// question of the per-message block of chain c1.
func visibleBlocks(t *testing.T, home string) (count int, start, prompt string) {
	t.Helper()
	a := app{home: home, now: written, stdout: io.Discard, logEvent: func(string, map[string]any) {},
		files: []string{store.Path(home, "common"), store.Path(home, "ab")}}
	projects, err := a.scopeOf("c1")
	if err != nil {
		t.Fatal(err)
	}
	_, item, count, err := a.waiting("c1", projects)
	if err != nil {
		t.Fatal(err)
	}
	b, err := a.promptBlock("hello", "c1", "", 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range b.items {
		if i.form == "question" {
			prompt = i.id
		}
	}
	return count, item.id, prompt
}

func visibleSame(t *testing.T, home string, want ...string) {
	t.Helper()
	if got := visibleListed(t); !slices.Equal(got, want) {
		t.Errorf("pa list shows %v, want %v", got, want)
	}
	first := ""
	if len(want) > 0 {
		first = want[0]
	}
	if count, start, prompt := visibleBlocks(t, home); count != len(want) || start != first || prompt != first {
		t.Errorf("start block %d %q, per-message block %q, want %d %q", count, start, prompt, len(want), first)
	}
}

func TestR_pa_20_ListShowsTheSetOfTheStartBlock(t *testing.T) {
	home := noteFixture(t)
	visibleChat(t, home, "live", "s2", visibleNow)
	visibleAsk(t, home, "ab", "Q1", "live", "2026-12-01")
	visibleAsk(t, home, "ab", "Q2", "c1", "2026-12-02")
	visibleAsk(t, home, "common", "Q3", "", "2026-12-03")
	visibleSame(t, home, "Q2", "Q3")
	if got := visibleListed(t, "--project", "AB"); !slices.Equal(got, []string{"Q2"}) {
		t.Error("--project AB shows", got)
	}
	if got := visibleListed(t, "--limit", "1"); !slices.Equal(got, []string{"Q2"}) {
		t.Error("--limit 1 shows", got)
	}
}

func TestR_pa_20_AQuestionThatIsNoLongerTrueIsNotShown(t *testing.T) {
	home := noteFixture(t)
	// The entry of Q1 is archived; the old entry of the conflict of Q2, in the
	// common file, is archived; Q3 is moot.
	visibleExec(t, home, "ab", `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES ('C1', 'AB-D1', 'ALL-D1', 'contradiction', 1, 'polarity', 'open', 'then')`)
	visibleExec(t, home, "common", `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status,
		trust, origin, created_at, changed_at, changed_chain, content_hash) VALUES ('ALL-D1', 1, 1, 'rule', 'old',
		'old', 0, 'normal', 'archived', 'owner', 'pa_save', 'then', 'then', 'c', 'h')`)
	for _, id := range []string{"Q1", "Q2", "Q3"} {
		visibleAsk(t, home, "ab", id, "", "2026-12-01")
	}
	visibleExec(t, home, "ab", "UPDATE questions SET conflict_id = 'C1' WHERE id = 'Q2'")
	visibleExec(t, home, "ab", "UPDATE questions SET status = 'moot' WHERE id = 'Q3'")
	visibleExec(t, home, "ab", "UPDATE questions SET entry_id = 'AB-D1' WHERE id = 'Q1'")
	visibleExec(t, home, "ab", "UPDATE entries SET status = 'archived' WHERE id = 'AB-D1'")
	visibleSame(t, home)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "") // no chat: still only true questions
	if got := visibleListed(t, "--project", "AB"); len(got) != 0 {
		t.Error("outside a chat pa list shows", got)
	}
}

func TestR_pa_96_ADeadChainGivesUpItsQuestion(t *testing.T) {
	const old = "2026-12-01T09:59:59.000Z" // more than 24 hours before the hook
	for name, c := range map[string]struct {
		setup []string
		dead  bool
	}{
		"a hook 24 hours ago": {[]string{"UPDATE sessions SET last_hook_at = '2026-12-01T10:00:00.000Z' WHERE sid = 's2'"}, false},
		"no hook for longer":  {[]string{"UPDATE sessions SET last_hook_at = '" + old + "' WHERE sid = 's2'"}, true},
		"ended":               {[]string{"UPDATE sessions SET ended_at = 'then' WHERE sid = 's2'"}, true},
		"one session still open": {[]string{"UPDATE sessions SET ended_at = 'then' WHERE sid = 's2'",
			`INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at)
				VALUES ('s3', 'other', 'x', 'x', 'then', '` + visibleNow + `')`}, false},
		"cleared, a sibling still open": {[]string{
			`INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at)
				VALUES ('s3', 'other', 'x', 'x', 'then', '` + visibleNow + `')`,
			"INSERT INTO chains (chain, created_at) VALUES ('s2:2', 'then')",
			"UPDATE sessions SET chain = 's2:2' WHERE sid = 's2'",
			`INSERT INTO receipts (id, ts, hook, sid, chain, cycle, bytes, items, scope, sha256, marker)
				VALUES ('r', 'then', 'start', 's2', 'other', 1, 0, '[]', '[]', 'x', 'x')`}, true},
		"cleared, known by an owner input": {[]string{
			`INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at)
				VALUES ('s3', 'other', 'x', 'x', 'then', '` + visibleNow + `')`,
			"INSERT INTO chains (chain, created_at) VALUES ('s2:2', 'then')",
			"UPDATE sessions SET chain = 's2:2' WHERE sid = 's2'",
			`INSERT INTO owner_inputs (source_id, sid, chain, kind, words, text_sha, ts)
				VALUES ('o', 's2', 'other', 'typed', '', 'x', 'then')`}, true},
	} {
		t.Run(name, func(t *testing.T) {
			home := noteFixture(t)
			visibleChat(t, home, "other", "s2", visibleNow)
			for _, q := range c.setup {
				mdExec(t, home, q)
			}
			visibleAsk(t, home, "ab", "Q1", "other", "2026-12-01")
			if c.dead {
				visibleSame(t, home, "Q1")
			} else {
				visibleSame(t, home)
			}
		})
	}
}

func TestR_pa_96_OldestFirstOfTheScopeSet(t *testing.T) {
	home := noteFixture(t)
	visibleAsk(t, home, "ab", "Q1", "c1", "2026-12-03")
	visibleAsk(t, home, "common", "Q2", "", "2026-12-01")
	visibleAsk(t, home, "ab", "Q3", "gone", "2026-12-02") // a chain with no session
	visibleSame(t, home, "Q2", "Q3", "Q1")
	// A chat whose scope set lacks AB sees only the common file.
	visibleChat(t, home, "bare", "s9", visibleNow)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s9")
	if got := visibleListed(t); !slices.Equal(got, []string{"Q2"}) {
		t.Error("a chat without AB shows", got)
	}
	if got := visibleListed(t, "--project", "AB"); len(got) != 0 {
		t.Error("--project AB of a chat without AB shows", got)
	}
}
