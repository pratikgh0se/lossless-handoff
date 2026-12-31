package cli

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// listing is snapshot without the size and time of a folder: they change when
// SQLite makes a -wal or -shm file in it, and those files do not count (11.3).
func listing(t *testing.T, dir string) map[string]string {
	t.Helper()
	seen := snapshot(t, dir)
	for path, v := range seen {
		if strings.HasPrefix(v, "d") {
			seen[path] = "folder " + strings.Fields(v)[0]
		}
	}
	return seen
}

// statusRun runs pa statusline with stdin, checks that it exits 0 and leaves
// every file as it was, and gives what it printed.
func statusRun(t *testing.T, stdin string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(file, []byte(stdin), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = old; in.Close() }()
	home := os.Getenv("PA_HOME")
	before := listing(t, home)
	var out, errs strings.Builder
	if code := Run([]string{"statusline"}, &out, &errs); code != 0 || errs.Len() > 0 {
		t.Errorf("exit %d, stderr %q", code, errs.String())
	}
	if after := listing(t, home); !maps.Equal(before, after) {
		t.Errorf("home changed:\nbefore %v\nafter  %v", before, after)
	}
	return out.String()
}

func statusInput(sid, cwd string) string {
	return fmt.Sprintf(`{"session_id":%q,"transcript_path":"x","cwd":%q,"model":{}}`, sid, cwd)
}

// statusEntry adds an entry to the file of a project key.
func statusEntry(t *testing.T, home, key, id, priority, status string) {
	t.Helper()
	statusExec(t, home, key, `INSERT INTO entries (id, project_id, num, kind, text, tokens, neg, priority, status,
		trust, origin, created_at, changed_at, changed_chain, content_hash) VALUES (?1, 2,
		(SELECT COALESCE(MAX(num), 0) + 1 FROM entries), 'rule', ?1, 't', 0, ?2, ?3, 'owner', 'pa_save',
		'then', 'then', 'c', ?1)`, id, priority, status)
}

func statusExec(t *testing.T, home, key, query string, args ...any) {
	t.Helper()
	db, err := store.OpenWrite(store.Path(home, key))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func statusQuestion(t *testing.T, home, key, id string, chain, conflict any) {
	t.Helper()
	statusExec(t, home, key, `INSERT INTO questions (id, tag, chain, conflict_id, reasons, strict, text, options,
		status, asked_at) VALUES (?1, ?1, ?2, ?3, '[]', 0, 'Keep it?', '["Yes","No"]', 'pending', 'then')`,
		id, chain, conflict)
}

func TestR_pa_23_OneLineAndNoWrite(t *testing.T) {
	home := waitingHome(t) // a waiting spool file, a half-done claim, a question
	root := filepath.Join(filepath.Dir(home), "repo")
	if err := os.Chmod(store.Path(home, "common"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := statusRun(t, statusInput("s", root))
	if got != "PA · 1 critical · 1 question\n" {
		t.Errorf("got %q", got)
	}
}

func TestR_pa_23_ReadsThePendingLogOfAnOpenWriter(t *testing.T) {
	home, root := mdFixture(t)
	db, err := store.OpenWrite(store.Path(home, "ab"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE entries SET status = 'proposed'`); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	stdin := filepath.Join(t.TempDir(), "in")
	if err := os.WriteFile(stdin, []byte(statusInput("s", root)), 0o600); err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	t.Cleanup(func() { os.Stdin = old })
	if os.Stdin, err = os.Open(stdin); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"statusline"}, &out, io.Discard); code != 0 || out.String() != "PA · 0 critical · 1 proposed\n" {
		t.Errorf("exit %d %q", code, out.String())
	}
}

func TestR_pa_104_PartsAboveZeroInOrder(t *testing.T) {
	home, root := mdFixture(t)
	if got := statusRun(t, statusInput("s", root)); got != "PA · 1 critical\n" {
		t.Errorf("one critical: %q", got)
	}
	statusEntry(t, home, "ab", "AB-D2", "normal", "proposed")
	statusEntry(t, home, "ab", "AB-D3", "critical", "proposed") // proposed is not critical
	statusEntry(t, home, "ab", "AB-D4", "critical", "archived")
	statusEntry(t, home, "common", "ALL-D1", "critical", "active")
	statusEntry(t, home, "common", "ALL-D2", "normal", "proposed")
	statusExec(t, home, "ab", `INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at)
		VALUES ('C1', 'AB-D2', 'AB-D1', 'replace', 1, 'explicit', 'open', 'then')`)
	statusQuestion(t, home, "ab", "aaaaaaa1", nil, "C1")    // a conflict question
	statusQuestion(t, home, "ab", "aaaaaaa2", nil, nil)     // of no chain
	statusQuestion(t, home, "common", "aaaaaaa3", "s", nil) // of this chain
	statusQuestion(t, home, "common", "aaaaaaa4", "other", nil)
	mdExec(t, home, `INSERT INTO chains (chain, created_at) VALUES ('other', 'then')`)
	mdExec(t, home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at)
		VALUES ('o', 'other', 't', 'c', 'then', '2026-12-02T09:59:00.000Z')`) // alive: not visible here
	want := "PA · 2 critical · 3 proposed · 1 conflict waiting · 2 question\n"
	if got := statusRun(t, statusInput("s", root)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestR_pa_104_PrimaryProjectThenCwdThenCommon(t *testing.T) {
	home, root := mdFixture(t)
	p := store.Project{ID: 3, Prefix: "CD", Name: "cd", Key: "cd"}
	db, err := store.OpenProject(home, p)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	mdExec(t, home, `INSERT INTO projects (id, root, prefix, name, project_key, created_at)
		VALUES (3, '/nowhere', 'CD', 'cd', 'cd', 'then'), (4, '/nofile', 'EF', 'ef', 'ef', 'then')`)
	statusEntry(t, home, "cd", "CD-D1", "critical", "active")
	statusEntry(t, home, "cd", "CD-D2", "critical", "active")
	mdExec(t, home, `INSERT INTO chains (chain, created_at) VALUES ('k', 'then'), ('n', 'then')`)
	mdExec(t, home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at)
		VALUES ('s', 'k', 't', 'c', 'then'), ('t', 'n', 't', 'c', 'then')`)
	mdExec(t, home, `INSERT INTO chat_projects (chain, project_id, role, source, created_at)
		VALUES ('k', 3, 'primary', 'cwd', 'then'), ('n', 4, 'primary', 'cwd', 'then'), ('s2', 3, 'linked', 'x', 'then')`)
	for name, c := range map[string]struct{ sid, cwd, want string }{
		"primary of the chain, not the cwd": {"s", root, "PA · 2 critical\n"},
		"primary with no file yet":          {"t", root, "PA · 0 critical\n"},
		"no primary: the cwd":               {"new", root, "PA · 1 critical\n"},
		"a linked project is not counted":   {"s2", t.TempDir(), "PA · 0 critical\n"},
		"no project":                        {"new", "", "PA · 0 critical\n"},
	} {
		if got := statusRun(t, statusInput(c.sid, c.cwd)); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestR_pa_105_NotSetUp(t *testing.T) {
	for name, home := range map[string]string{"no home": filepath.Join(t.TempDir(), "pa"), "no store": t.TempDir()} {
		t.Setenv("PA_HOME", home)
		if got := statusRun(t, "not JSON"); got != "PA · not set up\n" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestR_pa_105_Error(t *testing.T) {
	for name, breakIt := range map[string]func(*testing.T, string) string{
		"bad stdin": func(*testing.T, string) string { return "not JSON" },
		"bad store file": func(t *testing.T, home string) string {
			if err := os.WriteFile(store.Path(home, "common"), []byte("junk junk junk junk"), 0o600); err != nil {
				t.Fatal(err)
			}
			return "{}"
		},
		"newer schema": func(t *testing.T, home string) string {
			statusExec(t, home, "ab", "PRAGMA user_version = 2")
			return statusInput("s", filepath.Join(filepath.Dir(home), "repo"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			home, _ := mdFixture(t)
			stdin := breakIt(t, home)
			if got := statusRun(t, stdin); got != "PA · error\n" {
				t.Errorf("got %q", got)
			}
		})
	}
}

func TestR_pa_105_WaitsAtMost50msForALock(t *testing.T) {
	home, root := mdFixture(t)
	db, err := store.OpenWrite(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, q := range []string{"PRAGMA locking_mode = EXCLUSIVE", "UPDATE projects SET name = 'locked' WHERE id = 2"} {
		if _, err := conn.ExecContext(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	got := statusRun(t, statusInput("s", root))
	took := time.Since(start)
	// The default wait is 10 s; the bound has room for a busy machine.
	if got != "PA · error\n" || took < 50*time.Millisecond || took > 2*time.Second {
		t.Errorf("%q after %v", got, took)
	}
}
