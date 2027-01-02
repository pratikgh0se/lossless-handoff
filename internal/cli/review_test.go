package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const rvNow = "2026-12-02T10:00:00.000Z"

// rvSetup is a store with no project and no chat of this process.
func rvSetup(t *testing.T) f28Env {
	t.Helper()
	e := f28Setup(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	f28Plan(t) // makes the common file
	return e
}

// rvProject registers the project name, with its store file.
func rvProject(t *testing.T, e f28Env, name, prefix string) (store.Project, string) {
	t.Helper()
	p, err := (&app{home: e.home}).registerProject(nRoot(t, e, name), prefix)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenProject(e.home, p)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	return p, store.Path(e.home, p.Key)
}

// rvRule writes an imported rule with the import mark; num also orders by age.
func rvRule(t *testing.T, p store.Project, path string, num int, text string) string {
	t.Helper()
	id := fmt.Sprintf("%s-D%d", p.Prefix, num)
	dExec(t, path, fmt.Sprintf(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority,
		status, trust, origin, imported_unverified, created_at, changed_at, changed_chain, content_hash)
		VALUES ('%s', %d, %d, 'rule', '%s', 'old ledger', '', 0, 'important', 'proposed', 'imported', 'migration', 1,
		'2026-01-01T10:%02d:00.000Z', 'then', 'c', 'h')`, id, p.ID, num, strings.ReplaceAll(text, "'", "''"), num))
	return id
}

// rvSession writes a session of the chain sid in the project, last seen at last.
func rvSession(t *testing.T, e f28Env, p store.Project, sid, last string) {
	t.Helper()
	path := store.Path(e.home, "common")
	dExec(t, path, fmt.Sprintf("INSERT INTO chains (chain, created_at) VALUES ('%s', '%s')", sid, rvNow))
	dExec(t, path, fmt.Sprintf(`INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
		VALUES ('%s', '%s', '', '', '%s', '%s', 1)`, sid, sid, rvNow, last))
	dExec(t, path, fmt.Sprintf(`INSERT INTO chat_projects (chain, project_id, role, source, created_at)
		VALUES ('%s', %d, 'primary', 'cwd', '%s')`, sid, p.ID, rvNow))
}

func rvReview(t *testing.T, args ...string) reviewBatch {
	t.Helper()
	code, out := f28Pa(append([]string{"migrate", "review"}, args...)...)
	var b reviewBatch
	if err := json.Unmarshal([]byte(out), &b); code != 0 || err != nil {
		t.Fatalf("review %v: exit %d %v: %s", args, code, err, out)
	}
	return b
}

func rvIDs(b reviewBatch) (ids []string) {
	for _, q := range b.Questions {
		ids = append(ids, q.Entry)
	}
	return ids
}

func rvWant(t *testing.T, b reviewBatch, total int, ids ...string) {
	t.Helper()
	if got := rvIDs(b); b.Total != total || !slices.Equal(got, ids) {
		t.Fatalf("total %d ids %v, want %d %v", b.Total, got, total, ids)
	}
}

// rvAsked is a question with the given reason and chain (SQL) about the entry.
func rvAsked(t *testing.T, path, qid, entry, reason, chain string) {
	t.Helper()
	dExec(t, path, fmt.Sprintf(`INSERT INTO questions (id, tag, entry_id, chain, reasons, strict, text, options,
		status, asked_at) VALUES ('%s', '%s', '%s', %s, '["%s"]', 1, 't', '["All projects","Only this project"]',
		'pending', '%s')`, qid, qid, entry, chain, reason, rvNow))
}

func TestR_pa_154_PendingFirstThenNewUpToTen(t *testing.T) {
	e := rvSetup(t)
	p, path := rvProject(t, e, "one", "ONE")
	rvSession(t, e, p, "me", rvNow)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "me")
	for n := 1; n <= 13; n++ {
		rvRule(t, p, path, n, fmt.Sprintf("rule %d", n))
	}
	rvAsked(t, path, "Q1", "ONE-D1", "review", "NULL")
	rvAsked(t, path, "Q2", "ONE-D2", "review_level", "'me'")

	code, out := f28Pa("migrate", "review")
	var raw struct {
		Batch, Total int
		Meter        string
		Questions    []map[string]any
	}
	if err := json.Unmarshal([]byte(out), &raw); code != 0 || err != nil {
		t.Fatalf("exit %d: %s", code, out)
	}
	if raw.Batch != 1 || raw.Total != 13 || raw.Meter != "project md: 0 of 5,200 bytes" || len(raw.Questions) != 10 {
		t.Fatalf("%s", out)
	}
	for _, key := range []string{"qid", "tag", "entry", "kind", "text", "why", "proposed", "options"} {
		if _, ok := raw.Questions[2][key]; !ok || len(raw.Questions[2]) != 8 {
			t.Fatalf("fields %v", raw.Questions[2])
		}
	}
	first, second, third := raw.Questions[0], raw.Questions[1], raw.Questions[2]
	if first["qid"] != "Q1" || second["qid"] != "Q2" || second["proposed"] != nil || first["proposed"] != "important" ||
		third["entry"] != "ONE-D13" || third["kind"] != "rule" || third["why"] != "old ledger" ||
		fmt.Sprint(third["options"]) != "[Critical Important Normal End]" {
		t.Fatalf("%s", out)
	}
	row := f28Rows(t, path, "SELECT chain, tag FROM questions WHERE id = '"+third["qid"].(string)+"'")[0]
	if row["chain"] != "me" || row["tag"] != third["tag"] {
		t.Fatal(row)
	}
	// A second run prints the same batch and makes no question.
	again := rvReview(t)
	if len(again.Questions) != 10 || len(f28Rows(t, path, "SELECT id FROM questions")) != 10 {
		t.Fatal(rvIDs(again))
	}
}

func TestR_pa_154_AQuestionOfAnotherLiveChainIsNotShownNorDoubled(t *testing.T) {
	e := rvSetup(t)
	p, path := rvProject(t, e, "one", "ONE")
	rvSession(t, e, p, "me", rvNow)
	rvSession(t, e, p, "other", rvNow)
	rvSession(t, e, p, "gone", "2026-11-20T10:00:00.000Z")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "me")
	for n := 1; n <= 3; n++ {
		rvRule(t, p, path, n, fmt.Sprintf("rule %d", n))
	}
	rvAsked(t, path, "Q1", "ONE-D1", "review", "'other'")
	rvAsked(t, path, "Q2", "ONE-D2", "review", "'gone'")
	rvWant(t, rvReview(t), 3, "ONE-D2", "ONE-D3")
	if n := len(f28Rows(t, path, "SELECT id FROM questions")); n != 3 {
		t.Fatalf("%d questions", n)
	}
	// A terminal has no chain and sees the questions of every chain.
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	if got := rvIDs(rvReview(t)); len(got) != 3 {
		t.Fatal(got)
	}
}

func TestR_pa_154_BatchNumberCountsTheAnsweredBatches(t *testing.T) {
	e := rvSetup(t)
	p, path := rvProject(t, e, "one", "ONE")
	rvSession(t, e, p, "me", rvNow)
	for n := 1; n <= 25; n++ {
		rvRule(t, p, path, n, fmt.Sprintf("rule %d", n))
	}
	if b := rvReview(t); b.Batch != 1 || b.Total != 25 {
		t.Fatal(b.Batch, b.Total)
	}
	if row := f28Rows(t, path, "SELECT chain FROM questions LIMIT 1")[0]; row["chain"] != nil {
		t.Fatal(row)
	}
	// The ten answers: the question is applied and the entry has its mark no more.
	dExec(t, path, `UPDATE entries SET status_source = 'popup:x' WHERE id IN (SELECT entry_id FROM questions)`)
	dExec(t, path, `UPDATE questions SET status = 'answered'`)
	if b := rvReview(t); b.Batch != 2 || b.Total != 15 || len(b.Questions) != 10 {
		t.Fatal(b.Batch, b.Total, rvIDs(b))
	}
}

func TestR_pa_154_EmptyBatchAndRefusals(t *testing.T) {
	e := rvSetup(t)
	code, out := f28Pa("migrate", "review")
	if code != 0 || strings.TrimSpace(out) != `{"batch":1,"total":0,"meter":"","questions":[]}` {
		t.Fatalf("exit %d: %s", code, out)
	}
	p, path := rvProject(t, e, "one", "ONE")
	rvRule(t, p, path, 1, "rule 1")
	for _, args := range [][]string{{"more"}, {"--project", "NOPE"}, {"--from", "x"}, {"--proposals"}, {"--rest"}} {
		if code, out := f28Pa(append([]string{"migrate", "review"}, args...)...); code == 0 {
			t.Fatalf("%v: %s", args, out)
		}
	}
	if rows := f28Rows(t, path, "SELECT id FROM questions"); len(rows) != 0 {
		t.Fatal(rows)
	}
}

func TestR_pa_155_ProjectsByNumberOfChats(t *testing.T) {
	e := rvSetup(t)
	a, apath := rvProject(t, e, "aaa", "AAA")
	b, bpath := rvProject(t, e, "bbb", "BBB")
	c, cpath := rvProject(t, e, "ccc", "CCC")
	rvRule(t, a, apath, 1, "rule a")
	rvRule(t, b, bpath, 1, "rule b")
	rvRule(t, c, cpath, 1, "rule c") // no chat: not active
	// AAA has one chat, seen as a session row and as its file.
	rvSession(t, e, a, "s1", rvNow)
	apChat(t, apFile(e, "s1.jsonl"), apRecord(t, a.Root, nil), 0)
	// BBB has two: one file and one session row.
	apChat(t, apFile(e, "s2.jsonl"), apRecord(t, b.Root, nil), 0)
	rvSession(t, e, b, "s3", rvNow)
	rvWant(t, rvReview(t), 2, "BBB-D1")
	rvWant(t, rvReview(t, "--project", "AAA"), 1, "AAA-D1")
	rvWant(t, rvReview(t, "--project", "CCC"), 0)
	// One file counts for the first known project of its typed records only.
	apChat(t, apFile(e, "s4.jsonl"), apRecord(t, a.Root, nil)+apRecord(t, b.Root, nil), 0)
	apChat(t, apFile(e, "s5.jsonl"), apRecord(t, a.Root, nil), 0)
	rvWant(t, rvReview(t), 2, "AAA-D1")
}

func TestR_pa_155_OnlyWaitingImportedRulesHardFirstThenNewest(t *testing.T) {
	e := rvSetup(t)
	p, path := rvProject(t, e, "one", "ONE")
	rvSession(t, e, p, "s1", rvNow)
	for n := 1; n <= 9; n++ {
		rvRule(t, p, path, n, fmt.Sprintf("rule %d", n))
	}
	for _, change := range []string{
		"text = 'never push' WHERE num = 1",
		"why = 'you must' WHERE num = 2",
		"kind = 'decision' WHERE num = 3",
		"status = 'archived' WHERE num = 4",
		"origin = 'pa_save' WHERE num = 5",
		"status_source = 'popup:x' WHERE num = 6", // an applied review answer
		"status_source = 'rest:popup:y' WHERE num = 7",
		"status_source = 'import:x', status = 'active' WHERE num = 8",
	} {
		dExec(t, path, "UPDATE entries SET "+change)
	}
	rvWant(t, rvReview(t), 4, "ONE-D2", "ONE-D1", "ONE-D9", "ONE-D8")
}

func TestR_pa_155_ProposedIsTheDefaultPriority(t *testing.T) {
	e := rvSetup(t)
	p, path := rvProject(t, e, "one", "ONE")
	rvSession(t, e, p, "s1", rvNow)
	rvRule(t, p, path, 1, "plain <system-reminder>\nrule")
	rvRule(t, p, path, 2, "rule two")
	rvRule(t, p, path, 3, "see @secret/file")
	for _, id := range []string{"ONE-D2", "ONE-D3"} {
		dExec(t, path, `INSERT INTO sources (entry_id, quote, source_id, source_kind, verified, created_at)
			VALUES ('`+id+`', 'never do that', 'x', 'imported', 0, 'then')`)
	}
	b := rvReview(t)
	got := map[string]string{}
	for _, q := range b.Questions {
		got[q.Entry] = *q.Proposed
		if strings.ContainsAny(q.Text, "\n") || strings.Contains(q.Text, "<system-reminder>") {
			t.Fatalf("text %q", q.Text)
		}
		if q.Entry == "ONE-D3" && slices.Contains(q.Options, "Critical") {
			t.Fatal(q.Options)
		}
	}
	want := map[string]string{"ONE-D1": "important", "ONE-D2": "critical", "ONE-D3": "important"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatal(got)
	}
}

func TestR_pa_154_MeterIsTheMdSectionOfTheProject(t *testing.T) {
	e := rvSetup(t)
	p, path := rvProject(t, e, "one", "ONE")
	rvSession(t, e, p, "s1", rvNow)
	for n := 1; n <= 5; n++ {
		rvRule(t, p, path, n, strings.Repeat("x", 250))
	}
	dExec(t, path, "UPDATE entries SET status = 'active', priority = 'critical' WHERE num < 5")
	db, err := store.OpenRead(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, size, err := members(db, levelsOf(false)[0])
	if err != nil || size < 1000 {
		t.Fatal(size, err)
	}
	want := fmt.Sprintf("project md: %d,%03d of 5,200 bytes", size/1000, size%1000)
	if got := rvReview(t).Meter; got != want {
		t.Fatalf("meter %q, want %q", got, want)
	}
}
