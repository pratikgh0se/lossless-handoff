package cli

// Step 2 of s6a-word-recall: the rows, the cursor and the mask of an index_words
// job (LLD 2.4, 9.6 row 1; contract S6A2).

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

type s6aEnv struct {
	a     *app
	db    *sql.DB // the common file
	chat  string
	index string
}

// s6aSetup makes one registered project with one session and no chat file yet.
func s6aSetup(t *testing.T) *s6aEnv {
	t.Helper()
	a, db := s6aCommon(t)
	claude, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PA_CLAUDE_HOME", claude)
	e := &s6aEnv{a: a, db: db, chat: filepath.Join(claude, "projects", "-r", "s1.jsonl"),
		index: filepath.Join(a.home, "recall", "key.db")}
	if err := os.MkdirAll(filepath.Dir(e.chat), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES (2, '/r', 'PP', 'p', 'key', '2026-12-02T10:00:00.000Z')",
		"INSERT INTO chains (chain, cycle, created_at, provisional) VALUES ('s1', 0, '2026-12-02T10:00:00.000Z', 0)",
		"INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES ('s1', 2, 'primary', 'hook', '2026-12-02T10:00:00.000Z')",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)
		VALUES ('s1', 's1', ?, '/r', '2026-12-02T10:00:00.000Z', '2026-12-02T10:00:00.000Z', 1)`, e.chat); err != nil {
		t.Fatal(err)
	}
	return e
}

func s6aCommon(t *testing.T) (*app, *sql.DB) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "pa")
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := os.MkdirAll(filepath.Join(home, "stores"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureCommon(home, now); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenWrite(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &app{home: home, now: now, logEvent: func(string, map[string]any) {}}, db
}

// run does the work of one index job on the chat file after content is written to it.
func (e *s6aEnv) run(t *testing.T, content string) *sql.DB {
	t.Helper()
	if err := os.WriteFile(e.chat, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	j := &job{id: "J1", pid: os.Getpid(), attempts: 1}
	if _, err := e.db.Exec(`INSERT OR REPLACE INTO jobs (id, type, project_id, trigger, status, pid, attempts, created_at)
		VALUES (?, 'index_words', 2, '["nightly"]', 'running', ?, 1, '2026-12-02T10:00:00.000Z')`, j.id, j.pid); err != nil {
		t.Fatal(err)
	}
	if err := e.a.indexWords(e.db, j); err != nil {
		t.Fatal(err)
	}
	j.unlock()
	index, err := store.OpenWrite(e.index)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { index.Close() })
	return index
}

// s6aRows gives each msgs row as "line role text".
func s6aRows(t *testing.T, index *sql.DB) string {
	t.Helper()
	var s sql.NullString
	if err := index.QueryRow(`SELECT group_concat(line || ' ' || role || ' ' || text, char(10))
		FROM (SELECT * FROM msgs ORDER BY line, role)`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s.String
}

func s6aCount(t *testing.T, index *sql.DB, query string, args ...any) (n int) {
	t.Helper()
	if err := index.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func s6aUser(text string) string {
	return `{"type":"user","uuid":"u","message":{"content":"` + text + `"}}` + "\n"
}

func TestSEC2_4_MsgsRowsAndCursor(t *testing.T) {
	e := s6aSetup(t)
	content := s6aUser(`ask<system-reminder>\nhidden</system-reminder>`) +
		`{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"answer"},{"type":"tool_use","name":"Bash","input":{ "command" : "ls" }}]}}` + "\n" +
		`{"type":"user","message":{"content":[{"type":"tool_result","content":[{"type":"text","text":"out"}]},{"type":"tool_result","content":"two"}]}}` + "\n" +
		s6aUser("<command-name>/clear</command-name>") + s6aUser("[Request interrupted by user]") + "not json\n"
	index := e.run(t, content+`{"type":"us`)
	want := "1 user ask\n2 assistant answer\n2 tool Bash {\"command\":\"ls\"}\n3 tool out\ntwo\n5 user [Request interrupted by user]"
	if got := s6aRows(t, index); got != want {
		t.Fatalf("rows:\n%s\nwant:\n%s", got, want)
	}
	if off := s6aCount(t, index, "SELECT off FROM files WHERE path = ? AND sid = 's1' AND chain = 's1' AND agent IS NULL", e.chat); off != len(content) {
		t.Fatalf("off %d, want %d", off, len(content))
	}
	e.run(t, content+s6aUser(`nul\u0000byte`))
	if n := s6aCount(t, index, "SELECT COUNT(*) FROM msgs WHERE text = 'nul byte'"); n != 1 {
		t.Fatalf("rows with a blank for the NUL: %d, want 1", n)
	}
	if n := s6aCount(t, index, "SELECT COUNT(*) FROM msgs_fts WHERE msgs_fts MATCH 'answer'"); n != 1 {
		t.Fatalf("fts rows %d, want 1", n)
	}
}

func TestSEC9_6_NewBytesOnly(t *testing.T) {
	e := s6aSetup(t)
	first := s6aUser("alpha") + `{"type":"ai-title"}` + "\n"
	index := e.run(t, first)
	if _, err := index.Exec("UPDATE msgs SET uuid = 'kept'"); err != nil {
		t.Fatal(err)
	}
	e.run(t, first+s6aUser("beta"))
	if got := s6aRows(t, index); got != "1 user alpha\n3 user beta" {
		t.Fatalf("after an append: %q", got)
	}
	if n := s6aCount(t, index, "SELECT COUNT(*) FROM msgs WHERE uuid = 'kept'"); n != 1 {
		t.Fatal("an old row was written again")
	}
	e.run(t, s6aUser("gamma"))
	if got := s6aRows(t, index); got != "1 user gamma" {
		t.Fatalf("after a shorter file: %q", got)
	}
	if n := s6aCount(t, index, "SELECT COUNT(*) FROM msgs_fts_docsize"); n != 1 {
		t.Fatalf("fts documents %d, want 1", n)
	}
	if n := s6aCount(t, index, "SELECT COUNT(*) FROM msgs_fts WHERE msgs_fts MATCH 'alpha OR beta'"); n != 0 {
		t.Fatalf("fts still finds %d deleted rows", n)
	}
	if err := os.Remove(e.chat); err != nil {
		t.Fatal(err)
	}
	if err := e.a.indexChats(e.db, &job{id: "J1"}, e.index); err != nil || s6aRows(t, index) != "1 user gamma" {
		t.Fatalf("a deleted chat file changed the rows: %v", err)
	}

	// A job that lost its row stores nothing and moves no cursor.
	if err := os.WriteFile(e.chat, []byte(s6aUser("gamma")+s6aUser("delta")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.a.indexChats(e.db, &job{id: "J1", pid: os.Getpid(), attempts: 9}, e.index); !errors.Is(err, errLeaseLost) {
		t.Fatalf("lost row: %v, want %v", err, errLeaseLost)
	}
	if got := s6aRows(t, index); got != "1 user gamma" {
		t.Fatalf("a lost job stored rows: %q", got)
	}
}

func TestI6_NoRawKeyInIndex(t *testing.T) {
	e := s6aSetup(t)
	key := "ghp_" + strings.Repeat("a1B2c3", 6)
	index := e.run(t, s6aUser("use "+key)+
		`{"type":"assistant","message":{"content":[{"type":"text","text":"`+key+`"},{"type":"tool_use","name":"Bash","input":{"command":"echo\n`+key+`"}}]}}`+"\n"+
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"`+strings.Repeat("x", 3990)+" "+key+` end"}]}}`+"\n")
	if n := s6aCount(t, index, "SELECT COUNT(*) FROM msgs WHERE instr(text, 'ghp_') > 0"); n != 0 {
		t.Fatalf("%d rows hold the key", n)
	}
	if n := s6aCount(t, index, "SELECT COUNT(*) FROM msgs WHERE instr(text, '[REDACTED:github]') > 0 OR length(text) = 4000"); n != 4 {
		t.Fatalf("masked rows %d, want 4", n)
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(e.index), "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "ghp_") {
			t.Fatalf("%s holds the key", f)
		}
	}
}
