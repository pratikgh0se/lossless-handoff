package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// apRecord is a typed record of the owner at cwd, with the fields of change.
func apRecord(t *testing.T, cwd string, change map[string]any) string {
	t.Helper()
	r := map[string]any{"type": "user", "cwd": cwd, "entrypoint": "cli",
		"origin": map[string]any{"kind": "human"}, "message": map[string]any{"content": "please go on"}}
	for k, v := range change {
		r[k] = v
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(data) + "\n"
}

// apChat writes data to the file name under the projects folder, changed age
// before the clock of f28Setup.
func apChat(t *testing.T, path, data string, age time.Duration) {
	t.Helper()
	now, err := time.Parse(time.RFC3339, os.Getenv("PA_NOW"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
		t.Fatal(err)
	}
}

func apFile(e f28Env, name string) string {
	return filepath.Join(e.claude, "projects", "slug", name)
}

// apActive runs `pa migrate plan` and gives the active projects of plan.json,
// after the check that plan.md lists the same.
func apActive(t *testing.T, e f28Env) []string {
	t.Helper()
	f28Plan(t)
	data, err := os.ReadFile(filepath.Join(e.home, "migrate", "plan.json"))
	var p plan
	if err != nil || json.Unmarshal(data, &p) != nil {
		t.Fatalf("plan %s %v", data, err)
	}
	want := "## Active projects\n\n"
	for _, root := range p.Active {
		want += "- " + root + "\n"
	}
	if md, err := os.ReadFile(filepath.Join(e.home, "migrate", "plan.md")); !strings.Contains(string(md), want+"\n") {
		t.Fatalf("plan.md %s %v", md, err)
	}
	return p.Active
}

func apWant(t *testing.T, e f28Env, want ...string) {
	t.Helper()
	if got := apActive(t, e); !slices.Equal(got, want) {
		t.Fatalf("active %q, want %q", got, want)
	}
}

func TestR_pa_153_AChatFromBeforeTheInstallMakesItsProjectActive(t *testing.T) {
	e := f28Setup(t)
	apWant(t, e)
	sub := filepath.Join(e.root, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	// A line over the bound and a line that is no record are passed over.
	long := apRecord(t, e.root, map[string]any{"message": map[string]any{"content": strings.Repeat("x", chatLineMax)}})
	apChat(t, apFile(e, "a.jsonl"), long+`not "human" JSON`+"\n"+
		apRecord(t, sub, map[string]any{"entrypoint": "claude-desktop"}), 29*24*time.Hour)
	apWant(t, e, e.root)
}

func TestR_pa_153_AChatInTwoProjectsMakesBothActive(t *testing.T) {
	e := f28Setup(t)
	other := nRoot(t, e, "other")
	s9Ledger(t, "o-key", other, s9Line(1, "one"))
	apChat(t, apFile(e, "a.jsonl"), apRecord(t, e.root, nil)+apRecord(t, e.root, nil)+apRecord(t, other, nil), time.Hour)
	want := []string{e.root, other}
	slices.Sort(want)
	apWant(t, e, want...)
}

func TestR_pa_153_AChatThatDoesNotCount(t *testing.T) {
	result := []any{map[string]any{"type": "tool_result", "content": "ok"}}
	for name, change := range map[string]map[string]any{
		"not typed":   {"origin": map[string]any{"kind": "task-notification"}},
		"no origin":   {"origin": nil},
		"sdk":         {"entrypoint": "sdk-cli"},
		"sidechain":   {"isSidechain": true},
		"meta":        {"isMeta": true},
		"tool result": {"message": map[string]any{"content": result}},
		"assistant":   {"type": "assistant"},
		"other cwd":   {"cwd": "/nowhere/else"},
		"relative":    {"cwd": "."},
	} {
		t.Run(name, func(t *testing.T) {
			e := f28Setup(t)
			apChat(t, apFile(e, "a.jsonl"), apRecord(t, e.root, change), time.Hour)
			apWant(t, e)
		})
	}
}

func TestR_pa_153_AFileThatDoesNotCount(t *testing.T) {
	e := f28Setup(t)
	typed := apRecord(t, e.root, nil)
	apChat(t, apFile(e, "old.jsonl"), typed, 31*24*time.Hour)
	apChat(t, apFile(e, "torn.jsonl"), strings.TrimSuffix(typed, "\n"), time.Hour)
	apChat(t, apFile(e, "sid/subagents/agent-a.jsonl"), typed, time.Hour)
	apChat(t, apFile(e, "notes.txt"), typed, time.Hour)
	// Links that lead out of the projects folder, to a file and to a folder.
	out := filepath.Join(filepath.Dir(e.claude), "outside")
	apChat(t, filepath.Join(out, "a.jsonl"), typed, time.Hour)
	if err := os.Symlink(filepath.Join(out, "a.jsonl"), apFile(e, "link.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(e.claude, "projects", "linked")); err != nil {
		t.Fatal(err)
	}
	// A file that cannot be read does not stop the plan.
	apChat(t, apFile(e, "closed.jsonl"), typed, time.Hour)
	if err := os.Chmod(apFile(e, "closed.jsonl"), 0); err != nil {
		t.Fatal(err)
	}
	apWant(t, e)
}

func TestR_pa_153_ASessionRowMakesItsProjectActive(t *testing.T) {
	e := f28Setup(t)
	a := &app{home: e.home}
	f28Plan(t)
	now := "2026-12-02T10:00:00.000Z"
	for _, c := range []struct {
		name, last  string
		interactive any
	}{{"live", now, 1}, {"old", "2026-11-01T10:00:00.000Z", 1}, {"headless", now, 0}, {"unknown", now, nil}} {
		p, err := a.registerProject(nRoot(t, e, c.name), strings.ToUpper(c.name[:3]))
		if err != nil {
			t.Fatal(err)
		}
		db, err := store.OpenWrite(store.Path(e.home, "common"))
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{"INSERT INTO chains (chain, created_at) VALUES (?, ?)", []any{c.name, now}},
			{`INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
				VALUES (?1, ?1, '', '', ?2, ?3, ?4)`, []any{c.name, now, c.last, c.interactive}},
			{"INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES (?, ?, 'primary', 'cwd', ?)",
				[]any{c.name, p.ID, now}},
		} {
			if _, err := db.Exec(q.sql, q.args...); err != nil {
				t.Fatal(err)
			}
		}
		db.Close()
	}
	apWant(t, e, filepath.Join(filepath.Dir(e.root), "live"))
	if err := os.RemoveAll(filepath.Join(filepath.Dir(e.root), "live")); err != nil {
		t.Fatal(err)
	}
	apWant(t, e)
}

func TestR_pa_153_AProjectWhoseRootIsGoneIsNotActive(t *testing.T) {
	e := f28Setup(t)
	gone := nRoot(t, e, "gone")
	s9Ledger(t, "g-key", gone, s9Line(1, "one"))
	apChat(t, apFile(e, "a.jsonl"), apRecord(t, gone, nil), time.Hour)
	apWant(t, e, gone)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	apWant(t, e)
}
