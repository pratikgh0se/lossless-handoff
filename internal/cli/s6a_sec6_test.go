package cli

// Step 6 of s6a-word-recall: the project of a search, a missing index, a chain
// as one chat and the query plan (LLD G.1, J.5, 9.7 rule 8, 9.3; contract S6A6).

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/project"
	"github.com/pratikgh0se/lossless-handoff/internal/recall"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

func TestSEC9_3_SpeedQueryPlan(t *testing.T) {
	_, index, _ := s6aIndex(t, s6aMsg{"s1", "2026-12-02T09:00:00.000Z", "alpha"})
	rows, err := index.Query("EXPLAIN QUERY PLAN "+recall.ListSQL, `"alpha"*`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	got := strings.Join(plan, "; ")
	// The word index drives the search; msgs is read by its rowid only.
	if !strings.Contains(got, "SCAN msgs_fts VIRTUAL TABLE INDEX") || !strings.Contains(got, "SEARCH m USING INTEGER PRIMARY KEY") {
		t.Fatalf("plan: %s", got)
	}
}

func TestSEC9_7_CopiedMessageOnce(t *testing.T) {
	ts := "2026-12-02T09:00:00.000Z"
	a, index, out := s6aIndex(t, s6aMsg{"p2", ts, "osprey copied"}, s6aMsg{"p1", ts, "osprey copied"},
		s6aMsg{"p3", ts, "osprey copied"}, s6aMsg{"p2", ts, "osprey own"})
	// p2 continues p1; p3 is of another chain. Line 4 has no uuid.
	for _, q := range []string{"UPDATE files SET chain = 'p1' WHERE sid = 'p2'", "UPDATE msgs SET uuid = 'u' WHERE id < 4"} {
		if _, err := index.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s6aSessions(t, a, "p1", "2026-12-02T08:00:00.000Z", "p2", "2026-12-02T09:00:00.000Z")
	got := s6aRecall(t, a, out, "osprey")
	if strings.Count(got, "\n") != 4 || !strings.Contains(got, "\np1:2 ") || strings.Contains(got, "\np2:1 ") ||
		!strings.Contains(got, "\np3:3 ") || !strings.Contains(got, "\np2:4 ") {
		t.Fatalf("hits: %q", got)
	}
}

// A merge can move a session into a chain that the project declined. The rows
// keep the old chain, and they are no hits.
func TestSEC9_7_MergedIntoDeclinedChain(t *testing.T) {
	ts := "2026-12-02T09:00:00.000Z"
	a, _, out := s6aIndex(t, s6aMsg{"s1", ts, "walrus one"}, s6aMsg{"s2", ts, "walrus two"})
	s6aSessions(t, a, "s2", ts, "gone", ts)
	s6aExec(t, a, "INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES ('gone', 2, 'declined', 'user', ?)", ts)
	s6aExec(t, a, "UPDATE sessions SET chain = 'gone' WHERE sid = 's2'")
	if got := s6aRecall(t, a, out, "walrus"); !strings.Contains(got, "walrus one") || strings.Contains(got, "walrus two") {
		t.Fatalf("hits: %q", got)
	}
	out.Reset()
	if err := a.open([]string{"s2:2", "--project", "PP"}); err != nil || out.String() != "s2:2 not found\n" {
		t.Fatalf("open: %v %q", err, out.String())
	}
}

// s6aSessions adds a sessions row for each pair of a sid and its start.
func s6aSessions(t *testing.T, a *app, pairs ...string) {
	t.Helper()
	for i := 0; i < len(pairs); i += 2 {
		s6aExec(t, a, "INSERT INTO chains (chain, cycle, created_at, provisional) VALUES (?, 0, ?, 0)", pairs[i], pairs[i+1])
		s6aExec(t, a, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
			VALUES (?1, ?1, ?1, '/r', ?2, ?2, 1)`, pairs[i], pairs[i+1])
	}
}

func TestSEC9_1_ProjectContext(t *testing.T) {
	a, _, out := s6aIndex(t, s6aMsg{"s1", "2026-12-02T09:00:00.000Z", "heron"})
	errOut := &bytes.Buffer{}
	stderr := recallNotes
	recallNotes = errOut
	t.Cleanup(func() { recallNotes = stderr })
	for _, prefix := range []string{"ZZ", "ALL"} {
		var usage usageError
		if err := a.recall([]string{"heron", "--project", prefix}); !errors.As(err, &usage) || !strings.HasPrefix(string(usage), "no_project") {
			t.Fatalf("%s: %v", prefix, err)
		}
	}
	// The session of the context has its own project, which has no index yet.
	t.Setenv("PA_NO_SPAWN", "1")
	t.Setenv("PA_RECALL_WAIT_S", "1")
	s6aExec(t, a, "INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES (3, '/q', 'QQ', 'q', 'other', '2026-12-02T10:00:00.000Z')")
	s6aExec(t, a, "INSERT INTO chains (chain, cycle, created_at, provisional) VALUES ('c', 0, '2026-12-02T10:00:00.000Z', 0)")
	s6aExec(t, a, "INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES ('c', 3, 'primary', 'hook', '2026-12-02T10:00:00.000Z')")
	s6aExec(t, a, "INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive) VALUES ('c', 'c', 'c', '/q', 'x', 'x', 1)")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "c")
	if err := a.recall([]string{"heron"}); !errors.Is(err, errNotBuilt) {
		t.Fatal(err)
	}
	s6aExec(t, a, "UPDATE jobs SET trigger = '[\"recall\",\"continue\"]' WHERE project_id = 3 AND type = 'index_words'")
	// --project wins over the session. The job of the other project gives no note.
	if got := s6aRecall(t, a, out, "heron"); !strings.Contains(got, "\ns1:1 ") || errOut.Len() != 0 {
		t.Fatalf("%q, stderr %q", got, errOut)
	}
	// A waiting continue job gives the note; a declined chain has no hit.
	s6aExec(t, a, "UPDATE jobs SET project_id = 2")
	if got := s6aRecall(t, a, out, "heron"); got == "0 hits\n" || errOut.String() != "note: the index of this project is still being built\n" {
		t.Fatalf("%q, stderr %q", got, errOut)
	}
	s6aExec(t, a, "UPDATE chat_projects SET role = 'declined' WHERE chain = 's1'")
	if got := s6aRecall(t, a, out, "heron"); got != "0 hits\n" {
		t.Fatalf("declined: %q", got)
	}
}

// The quick folder test must never leave out a folder that git gives to the
// project (S6A3-B).
func TestSEC9_7_FolderTestAgreesWithGit(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "Proj")
	apart, tree, other := filepath.Join(base, "apart"), filepath.Join(base, "tree"), filepath.Join(base, "Proj2")
	for _, dir := range []string{filepath.Join(root, "sub"), other} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		args = append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", root)
	git("-C", root, "commit", "-q", "--allow-empty", "-m", "x")
	git("-C", root, "worktree", "add", "-q", tree)
	git("init", "-q", "--separate-git-dir", filepath.Join(root, ".git"), apart)
	git("init", "-q", other)

	for _, cwd := range []string{root, filepath.Join(root, "sub"), tree, apart, filepath.Join(base, "proj", "sub")} {
		if _, err := os.Stat(cwd); err != nil {
			continue // this disk does not ignore case
		}
		if got, ok := project.Detect(cwd); !ok || got != root {
			t.Fatalf("git gives %s to %s", cwd, got)
		}
		if !mayBelong(cwd, root) {
			t.Errorf("%s is left out", cwd)
		}
	}
	for _, cwd := range []string{other, base} {
		if mayBelong(cwd, root) {
			t.Errorf("%s starts git", cwd)
		}
	}
}

func s6aExec(t *testing.T, a *app, q string, args ...any) {
	t.Helper()
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}
