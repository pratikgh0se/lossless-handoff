package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// rbExec runs one statement on a store file.
func rbExec(t *testing.T, path, q string, args ...any) {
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

// rbEntry adds an entry that was made under 1.0.
func rbEntry(t *testing.T, path, id string, num int, kind, status, text string) {
	t.Helper()
	rbExec(t, path, `INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
		trust, origin, labels, imported_unverified, created_at, changed_at, changed_chain, rev, content_hash)
		VALUES (?, COALESCE((SELECT v FROM meta WHERE k = 'project_id'), 1), ?, ?, ?, '', '', 0, 'normal', ?, 0,
		'owner', 'pa_save', '', 0, '2026-12-01T00:00:00.000Z', '2026-12-01T00:00:00.000Z', 'c', 1, 'h')`,
		id, num, kind, text, status)
}

// rbActive makes the project of root active by a typed message of the owner.
func rbActive(t *testing.T, e f28Env, root string) {
	t.Helper()
	dir := filepath.Join(e.claude, "projects", filepath.Base(root))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	line, _ := json.Marshal(map[string]any{"type": "user", "cwd": root, "entrypoint": "cli",
		"origin": map[string]any{"kind": "human"}, "message": map[string]any{"role": "user", "content": "go on"}})
	if err := os.WriteFile(filepath.Join(dir, "s.jsonl"), append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

// rbApp is an app over the store files of the test.
func rbApp(t *testing.T) *app {
	t.Helper()
	home := os.Getenv("PA_HOME")
	logEvent := func(string, map[string]any) {}
	now, _ := paths.Now(home)
	files, err := store.Files(home, logEvent)
	if err != nil {
		t.Fatal(err)
	}
	return &app{home: home, now: now, files: files, logEvent: logEvent}
}
