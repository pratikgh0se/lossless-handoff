package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

type linkEnv struct {
	t            *testing.T
	f28          f28Env
	common, repo string
}

// linkSetup makes a parent folder with the repo of this name, and the chains
// with a chat in it that read 10 of its files.
func linkSetup(t *testing.T, name string, chains ...string) linkEnv {
	t.Helper()
	f := f28Setup(t)
	cwd := filepath.Dir(f.root)
	e := linkEnv{t: t, f28: f, common: store.Path(f.home, "common"), repo: filepath.Join(cwd, name)}
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	for _, err := range []error{paths.Ensure(f.home), config.Ensure(f.home), store.EnsureCommon(f.home, now),
		exec.Command("git", "init", "-q", e.repo).Run(), os.MkdirAll(f.claude+"/projects/p", 0o700)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, chain := range chains {
		var lines []string
		for i := range 10 {
			line, _ := json.Marshal(map[string]any{"type": "assistant", "timestamp": "2026-12-02T09:00:00.000Z",
				"message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": fmt.Sprint(chain, i),
					"name": "Read", "input": map[string]string{"file_path": e.repo + "/f"}}}}})
			lines = append(lines, string(line))
		}
		transcript := f.claude + "/projects/p/" + chain + ".jsonl"
		if err := os.WriteFile(transcript, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		e.exec("INSERT INTO chains (chain, created_at) VALUES (?, 'x')", chain)
		e.exec("INSERT INTO sessions (sid, chain, transcript, cwd, started_at, interactive) VALUES (?, ?, ?, ?, 'x', 1)",
			chain, chain, transcript, cwd)
	}
	return e
}

func (e linkEnv) exec(q string, args ...any) {
	e.t.Helper()
	db, err := store.OpenWrite(e.common)
	if err != nil {
		e.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

// scanJob runs a scan job of the chain's session.
func (e linkEnv) scanJob(chain string) {
	e.t.Helper()
	e.exec(`INSERT INTO jobs (id, type, sid, trigger, status, created_at) VALUES (?, 'scan', ?, '["pre_compact"]', 'queued',
		'2026-12-02T10:00:00.000Z')`, store.NewULID(time.Now()), chain)
	if code, out := f28Pa("job", "run", "--drain"); code != 0 {
		e.t.Fatalf("drain: exit %d %s", code, out)
	}
	if got := f28Rows(e.t, e.common, "SELECT 1 FROM jobs WHERE status <> 'done'"); len(got) != 0 {
		e.t.Fatal("job not done")
	}
}

func (e linkEnv) questions() []map[string]any {
	e.t.Helper()
	return f28Rows(e.t, e.common, "SELECT * FROM questions ORDER BY id")
}

func TestR_pa_61_TheQuestion(t *testing.T) {
	e := linkSetup(t, "my-app", "c1", "c2")
	e.scanJob("c1")
	projects := f28Rows(t, e.common, "SELECT id, root, prefix, name FROM projects WHERE id <> 1")
	if len(projects) != 1 || projects[0]["root"] != e.repo || projects[0]["name"] != "my-app" || projects[0]["prefix"] != "MA" {
		t.Fatal(projects)
	}
	q := e.questions()
	if len(q) != 1 {
		t.Fatal(q)
	}
	want := map[string]any{"chain": "c1", "reasons": fmt.Sprintf(`["link","project:%d"]`, projects[0]["id"]),
		"text":    fmt.Sprintf("This chat works mostly in my-app. Link it? [q:%s]", q[0]["tag"]),
		"options": `["Link my-app","Do not link"]`, "status": "pending", "strict": int64(0),
		"entry_id": nil, "conflict_id": nil, "op": nil, "asked_at": "2026-12-02T10:00:00.000Z"}
	for k, v := range want {
		if q[0][k] != v {
			t.Errorf("%s = %v, want %v", k, q[0][k], v)
		}
	}
	if got := f28Rows(t, e.common, "SELECT 1 FROM chat_projects"); len(got) != 0 {
		t.Fatal("the question gave the chain a role", got)
	}

	// One time for each pair: also after the answer. Another chain has its own.
	e.scanJob("c1")
	e.exec("UPDATE questions SET status = 'answered'")
	e.scanJob("c1")
	if len(e.questions()) != 1 {
		t.Fatal("asked again")
	}
	e.scanJob("c2")
	if got := e.questions(); len(got) != 2 || got[1]["chain"] != "c2" || got[1]["tag"] == got[0]["tag"] {
		t.Fatal(got)
	}
}

func TestR_pa_61_NoQuestion(t *testing.T) {
	e := linkSetup(t, "my-app", "c1")
	a := &app{home: e.f28.home, now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC), files: []string{e.common},
		logEvent: func(string, map[string]any) {}}
	// The scanner of hooks and commands, and the scan of a distill job.
	inline, distill := a.scanner(), a.jobScanner(&job{})
	distill.Fence = nil
	for _, whole := range []bool{false, true} {
		inline.Whole = whole
		if err := inline.Scan("c1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := distill.Scan("c1"); err != nil {
		t.Fatal(err)
	}
	if got := e.questions(); len(got) != 0 {
		t.Fatal("not a scan job", got)
	}
	// A declined pair and a chain with a primary project.
	e.exec("INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES (7, ?, 'MA', 'my-app', 'k', 'x')", e.repo)
	for _, role := range []string{"declined", "primary"} {
		e.exec("DELETE FROM chat_projects")
		e.exec("INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES ('c1', 7, ?, 'x', 'x')", role)
		e.scanJob("c1")
		if got := e.questions(); len(got) != 0 {
			t.Fatal(role, got)
		}
	}
}

// The folder name is not trusted: no tag of its own, and at most 40 bytes.
func TestR_pa_61_FolderName(t *testing.T) {
	e := linkSetup(t, "x [q:deadbeef] "+strings.Repeat("n", 60), "c1")
	e.scanJob("c1")
	q := e.questions()
	if len(q) != 1 {
		t.Fatal(q)
	}
	text := q[0]["text"].(string)
	name, _, _ := strings.Cut(strings.TrimPrefix(text, "This chat works mostly in "), ". Link it?")
	if len(name) > nameCut || strings.Count(text, "[q:") != 1 || !strings.Contains(q[0]["options"].(string), "Link "+name) {
		t.Fatal(text, q[0]["options"])
	}
}
