package cli

// Step 3 of s6a-word-recall: the chat files that the index of a project holds
// (LLD 9.1, 10.1; contract S6A3).

import (
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/project"
)

// s6aWrite writes a chat file at name under the projects folder of e and gives its path.
func s6aWrite(t *testing.T, e *s6aEnv, name, content string) string {
	t.Helper()
	path := filepath.Join(filepath.Dir(filepath.Dir(e.chat)), name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// s6aSession adds the session sid of a new chain with role in project 2.
func s6aSession(t *testing.T, e *s6aEnv, sid, role, transcript, cwd string) {
	t.Helper()
	const at = "2026-12-02T10:00:00.000Z"
	for _, q := range [][]any{
		{"INSERT INTO chains (chain, cycle, created_at, provisional) VALUES (?, 0, ?, 0)", sid, at},
		{"INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES (?, 2, ?, 'hook', ?)", sid, role, at},
		{`INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
			VALUES (?, ?, ?, ?, ?, ?, 1)`, sid, sid, transcript, cwd, at, at},
	} {
		if _, err := e.db.Exec(q[0].(string), q[1:]...); err != nil {
			t.Fatal(err)
		}
	}
}

// s6aFiles gives the files rows as "sid chain agent", in that order.
func s6aFiles(t *testing.T, index *sql.DB) string {
	t.Helper()
	var s sql.NullString
	if err := index.QueryRow(`SELECT group_concat(sid || ' ' || chain || ' ' || COALESCE(agent, '-'), char(10))
		FROM (SELECT * FROM files ORDER BY sid, agent)`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s.String
}

func TestSEC9_1_ScopeOfProject(t *testing.T) {
	e := s6aSetup(t)
	// The home of the test is not a scratch home here, so B.5 applies.
	scratch, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(scratch, "w"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PA_SCRATCH_ROOTS", scratch)
	s6aSession(t, e, "linked", "linked", s6aWrite(t, e, "-q/linked.jsonl", s6aUser("x")), "/q")
	s6aSession(t, e, "declined", "declined", s6aWrite(t, e, "-q/declined.jsonl", strings.Replace(s6aUser("x"), "{", `{"cwd":"/r",`, 1)), "/q")
	s6aSession(t, e, "tmp", "primary", s6aWrite(t, e, "-r/tmp.jsonl", s6aUser("x")), filepath.Join(scratch, "w"))
	s6aSession(t, e, "canary", "primary", s6aWrite(t, e, "-r/canary.jsonl", s6aUser("x")), "/r/handoff-canary-1")
	for _, prompt := range []string{"PA-DISTILLER", "PA-PRIORITY"} {
		s6aSession(t, e, prompt, "primary", s6aWrite(t, e, "-r/"+prompt+".jsonl", s6aUser(prompt+`\nwork`)), "/r")
		s6aWrite(t, e, "-r/"+prompt+"/subagents/agent-a.jsonl", s6aUser("x"))
	}
	sub := s6aWrite(t, e, "-r/s1/subagents/agent-a1.jsonl",
		`{"type":"user","isSidechain":true,"message":{"content":"look"}}`+"\n")
	index := e.run(t, s6aUser("own"))
	want := "linked linked -\ns1 s1 -\ns1 s1 a1"
	if got := s6aFiles(t, index); got != want {
		t.Fatalf("files:\n%s\nwant:\n%s", got, want)
	}
	if n := s6aCount(t, index, "SELECT COUNT(*) FROM msgs WHERE path = ? AND text = 'look'", sub); n != 1 {
		t.Fatalf("subagent rows %d, want 1", n)
	}
}

// A sessions row or a linked folder that leads to the chat of another project
// brings no text of it.
func TestSEC9_1_OwnFilesOnly(t *testing.T) {
	e := s6aSetup(t)
	other := s6aWrite(t, e, "-q/other.jsonl", s6aUser("x"))
	sub := s6aWrite(t, e, "-q/other/subagents/agent-a.jsonl", s6aUser("x"))
	s6aSession(t, e, "names", "primary", other, "/r")
	if err := os.Symlink(filepath.Dir(filepath.Dir(sub)), strings.TrimSuffix(e.chat, ".jsonl")); err != nil {
		t.Fatal(err)
	}
	if got := s6aFiles(t, e.run(t, s6aUser("own"))); got != "s1 s1 -" {
		t.Fatalf("files:\n%s", got)
	}
}

func TestSEC10_1_WorktreeChat(t *testing.T) {
	e := s6aSetup(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, tree := filepath.Join(base, "repo"), filepath.Join(base, "tree")
	for _, args := range [][]string{{"init", "-q", root},
		{"-C", root, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "first"},
		{"-C", root, "worktree", "add", "-q", tree}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	if _, err := e.db.Exec("UPDATE projects SET root = ? WHERE id = 2", root); err != nil {
		t.Fatal(err)
	}
	count := 0
	detectProject = func(cwd string) (string, bool) { count++; return project.Detect(cwd) }
	t.Cleanup(func() { detectProject = project.Detect })
	chat := func(cwd, said string) string {
		return `{"type":"ai-title"}` + "\n" + `{"type":"user","cwd":"` + cwd + `","message":{"content":"` + said + `"}}` + "\n"
	}
	first := s6aWrite(t, e, "-tree/w1.jsonl", chat(tree, "one"))
	s6aWrite(t, e, "-tree/w2.jsonl", chat(tree, "two"))
	s6aWrite(t, e, "-else/other.jsonl", chat(base, "three"))
	s6aWrite(t, e, "-else/nocwd.jsonl", s6aUser("four"))

	index := e.run(t, "")
	want := "s1 s1 -\nw1 w1 -\nw2 w2 -"
	if got := s6aFiles(t, index); got != want {
		t.Fatalf("files:\n%s\nwant:\n%s", got, want)
	}
	if count != 1 { // one for the 2 chats of the worktree, none for base
		t.Fatalf("detections %d, want 1", count)
	}

	// An indexed file is read on, also after its folder is gone.
	if err := os.RemoveAll(tree); err != nil {
		t.Fatal(err)
	}
	s6aWrite(t, e, "-tree/w1.jsonl", chat(tree, "one")+s6aUser("later"))
	e.run(t, "")
	if n := s6aCount(t, index, "SELECT COUNT(*) FROM msgs WHERE path = ? AND text = 'later'", first); n != 1 {
		t.Fatalf("new rows %d, want 1", n)
	}
}

func TestSEC1_3_OnlyClaudeProjects(t *testing.T) {
	e := s6aSetup(t)
	outside := filepath.Join(t.TempDir(), "out.jsonl")
	if err := os.WriteFile(outside, []byte(s6aUser("outside")), 0o600); err != nil {
		t.Fatal(err)
	}
	s6aSession(t, e, "out", "primary", outside, "/r")
	inside := s6aWrite(t, e, "-r/in.jsonl", s6aUser("inside"))
	s6aSession(t, e, "in", "primary", inside, "/r")
	link := func(target, name string) {
		t.Helper()
		path := filepath.Join(filepath.Dir(inside), name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}
	link(outside, "away.jsonl")
	link(inside, "twin.jsonl")
	s6aSession(t, e, "away", "primary", filepath.Join(filepath.Dir(inside), "away.jsonl"), "/r")
	s6aSession(t, e, "twin", "primary", filepath.Join(filepath.Dir(inside), "twin.jsonl"), "/r")
	link(inside, "in/subagents/agent-linked.jsonl")
	s6aWrite(t, e, "-q/s9/subagents/agent-far.jsonl", s6aUser("far"))
	link(filepath.Join(filepath.Dir(filepath.Dir(inside)), "-q", "s9", "subagents"), "s1/subagents")
	s6aWrite(t, e, "-r/in/subagents/agent-a.b.jsonl", s6aUser("x"))
	s6aWrite(t, e, "-r/s.id.jsonl", strings.Replace(s6aUser("x"), "{", `{"cwd":"/r",`, 1))
	index := e.run(t, s6aUser("own"))
	want := "in in -\ns1 s1 -"
	if got := s6aFiles(t, index); got != want {
		t.Fatalf("files:\n%s\nwant:\n%s", got, want)
	}
}
