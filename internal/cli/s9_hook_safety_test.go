package cli

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

type s9Hooks struct {
	t                       *testing.T
	home, claude, cwd, path string
}

func s9HookSetup(t *testing.T) s9Hooks {
	t.Helper()
	home, claude := s9Env(t)
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	t.Setenv("PA_DISTILLER", "")
	s9Write(t, filepath.Join(home, "config.json"), `{"mode":"live"}`)
	e := s9Hooks{t: t, home: home, claude: claude, cwd: t.TempDir(),
		path: filepath.Join(claude, "projects", "slug", "one.jsonl")}
	if err := os.MkdirAll(filepath.Dir(e.path), 0o700); err != nil {
		t.Fatal(err)
	}
	s9Write(t, e.path, "")
	return e
}

// run runs one hook and gives its output. A hook must end well inside the 10 s
// of its settings timeout.
func (e s9Hooks) run(event, sid string, more map[string]any) string {
	e.t.Helper()
	in := map[string]any{"session_id": sid, "transcript_path": e.path, "cwd": e.cwd}
	for k, v := range more {
		in[k] = v
	}
	data, err := json.Marshal(in)
	if err != nil {
		e.t.Fatal(err)
	}
	file := filepath.Join(e.claude, "hook.json")
	s9Write(e.t, file, string(data))
	stdin, err := os.Open(file)
	if err != nil {
		e.t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = stdin
	defer func() { os.Stdin = old; stdin.Close() }()
	var out, errs bytes.Buffer
	began := time.Now()
	if code := Run([]string{"hook", event}, &out, &errs); code != exitOK || errs.Len() != 0 {
		e.t.Fatalf("hook %s: exit %d %s", event, code, &errs)
	}
	if took := time.Since(began); took > 3*time.Second {
		e.t.Fatalf("hook %s took %v", event, took)
	}
	return out.String()
}

func (e s9Hooks) prompt(sid, id, text string) string {
	e.t.Helper()
	return e.run("prompt", sid, map[string]any{"prompt_id": id, "prompt": text})
}

func (e s9Hooks) start(sid string) string {
	e.t.Helper()
	return e.run("session-start", sid, map[string]any{"source": "startup"})
}

// spool gives the record types of each spool file.
func (e s9Hooks) spool() (files []string) {
	e.t.Helper()
	paths, err := filepath.Glob(filepath.Join(e.home, "spool", "*.json"))
	if err != nil {
		e.t.Fatal(err)
	}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			e.t.Fatal(err)
		}
		var records []store.Record
		if err := json.Unmarshal(data, &records); err != nil {
			e.t.Fatal(err)
		}
		types := []string{}
		for _, r := range records {
			types = append(types, r.Type)
		}
		files = append(files, strings.Join(types, " "))
	}
	return files
}

func (e s9Hooks) log() string {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.home, "logs", "events.jsonl"))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(data)
}

func (e s9Hooks) count(query string) (n int) {
	e.t.Helper()
	db, err := store.OpenRead(store.Path(e.home, "common"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow(query).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// s9Lock holds a lock on a store file for at most 8 s. read also stops readers.
func s9Lock(t *testing.T, path string, read bool) (unlock func()) {
	t.Helper()
	dsn := "file:" + path + "?_txlock=immediate&_pragma=busy_timeout(1000)"
	if read {
		dsn += "&_pragma=locking_mode(EXCLUSIVE)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS s9_lock (x)"); err != nil {
		t.Fatal(err)
	}
	release := func() { _ = tx.Rollback(); _ = db.Close() }
	timer := time.AfterFunc(8*time.Second, release)
	return func() {
		if timer.Stop() {
			release()
		}
	}
}

func TestR_pa_37_ReadLockedCommonKeepsTheWords(t *testing.T) {
	e := s9HookSetup(t)
	e.start("s1")
	unlock := s9Lock(t, store.Path(e.home, "common"), true)
	if out := e.prompt("s1", "p1", "words said under a lock"); out != "" {
		t.Fatalf("output %q", out)
	}
	for _, event := range []string{"session-start", "post-tool", "post-tool-failure", "pre-compact", "session-end"} {
		e.run(event, "s1", map[string]any{"tool_name": "Bash", "tool_use_id": "t-" + event, "source": "resume"})
	}
	files := e.spool()
	if len(files) != 6 || files[0] != "session owner_input" || strings.Contains(e.log(), `"ev":"error"`) {
		t.Fatalf("spool %q\n%s", files, e.log())
	}
	// pre-tool has no record to keep; it must only end in time.
	e.run("pre-tool", "s1", map[string]any{"tool_name": "Bash"})
	unlock()
}

// The common file is free, so the words go straight into it.
func TestR_pa_37_LockedProjectFileCostsNoLongWait(t *testing.T) {
	e := s9HookSetup(t)
	e.start("s1")
	path := store.Path(e.home, "other")
	s9Write(t, path, "")
	db, err := store.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	defer s9Lock(t, path, true)()
	e.prompt("s1", "p1", "words said under a lock")
	if n := e.count("SELECT COUNT(*) FROM owner_inputs"); n != 1 || len(e.spool()) != 0 {
		t.Fatalf("%d inputs, spool %q", n, e.spool())
	}
}

func TestR_pa_147_WriteLockSpoolsPrintsAndReplaysOnce(t *testing.T) {
	e := s9HookSetup(t)
	e.start("s1")
	unlock := s9Lock(t, store.Path(e.home, "common"), false)
	t.Setenv("PA_NOW", "2026-12-02T10:05:00Z") // a later heartbeat, so a row to write
	out := e.run("session-start", "s1", map[string]any{"source": "resume"})
	e.prompt("s1", "p1", "words said under a lock")
	unlock()
	if !strings.Contains(out, "[Plot Armor]") {
		t.Fatalf("no block: %q", out)
	}
	files := e.spool()
	if len(files) != 2 || files[0] != "session receipt" || files[1] != "session owner_input" ||
		!strings.Contains(e.log(), `"spool_write"`) {
		t.Fatalf("spool %q\n%s", files, e.log())
	}
	e.prompt("s1", "p2", "words after the lock")
	e.prompt("s1", "p3", "and more words")
	if n := e.count("SELECT COUNT(*) FROM owner_inputs"); n != 3 || len(e.spool()) != 0 {
		t.Fatalf("%d inputs, spool %q", n, e.spool())
	}
	if n := e.count("SELECT COUNT(*) FROM receipts WHERE hook = 'start'"); n != 2 {
		t.Fatalf("%d start receipts", n)
	}
}

func TestR_pa_147_UnknownSessionPrintsAtItsFirstPrompt(t *testing.T) {
	for name, read := range map[string]bool{"write lock": false, "read lock": true} {
		t.Run(name, func(t *testing.T) {
			e := s9HookSetup(t)
			e.start("s0")
			unlock := s9Lock(t, store.Path(e.home, "common"), read)
			out := e.start("s1")
			unlock()
			if out != "" || len(e.spool()) != 1 || !strings.Contains(e.log(), `"result":"deferred"`) {
				t.Fatalf("output %q, spool %q", out, e.spool())
			}
			if out := e.prompt("s1", "p1", "first words"); !strings.Contains(out, "How to use Plot Armor") {
				t.Fatalf("no start block: %q", out)
			}
		})
	}
}

// A lock that also stops the reads hides that the session is known: its next
// prompt prints the start block, one time.
func TestR_pa_147_KnownSessionUnderAReadLockPrintsAtItsNextPrompt(t *testing.T) {
	e := s9HookSetup(t)
	e.start("s1")
	e.prompt("s1", "p1", "words before the lock")
	unlock := s9Lock(t, store.Path(e.home, "common"), true)
	out := e.run("session-start", "s1", map[string]any{"source": "compact"})
	unlock()
	if out != "" || !strings.Contains(e.log(), `"result":"deferred"`) {
		t.Fatalf("output %q\n%s", out, e.log())
	}
	if out := e.prompt("s1", "p2", "words after the lock"); !strings.Contains(out, "How to use Plot Armor") {
		t.Fatalf("no start block: %q", out)
	}
	if out := e.prompt("s1", "p3", "more words"); strings.Contains(out, "How to use Plot Armor") {
		t.Fatalf("a second start block: %q", out)
	}
	if n := e.count("SELECT COUNT(*) FROM receipts WHERE hook = 'start'"); n != 2 || len(e.spool()) != 0 {
		t.Fatalf("%d start receipts, spool %q", n, e.spool())
	}
}

// breakCommon makes the common file unusable and returns the repair.
func (e s9Hooks) breakCommon(how string) (repair func()) {
	e.t.Helper()
	path := store.Path(e.home, "common")
	exec := func(q string) {
		db, err := store.OpenWrite(path)
		if err != nil {
			e.t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(q); err != nil {
			e.t.Fatal(err)
		}
	}
	switch how {
	case "newer schema":
		exec("PRAGMA user_version = 999")
		return func() { exec("PRAGMA user_version = 1") }
	case "no table": // the file opens; the write of a session fails
		exec("ALTER TABLE sessions RENAME TO sessions_away")
		return func() { exec("ALTER TABLE sessions_away RENAME TO sessions") }
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Rename(path+suffix, path+suffix+".away"); err != nil && !os.IsNotExist(err) {
			e.t.Fatal(err)
		}
	}
	s9Write(e.t, path, "not a database, and long enough to be read as a damaged header")
	return func() {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			if err := os.Rename(path+suffix+".away", path+suffix); err != nil && !os.IsNotExist(err) {
				e.t.Fatal(err)
			}
		}
	}
}

func TestR_pa_148_UnusableCommonSpoolsLogsAndPrintsNoBlock(t *testing.T) {
	for _, how := range []string{"not a database", "newer schema", "no table"} {
		t.Run(how, func(t *testing.T) {
			e := s9HookSetup(t)
			e.start("s0")
			repair := e.breakCommon(how)
			out := e.start("s1") + e.prompt("s1", "p1", "words for a broken store")
			deny := e.run("pre-tool", "s1", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "pa act x"}})
			if out != "" || !strings.Contains(deny, `"deny"`) {
				t.Fatalf("output %q, pre-tool %q", out, deny)
			}
			files := e.spool()
			if len(files) != 2 || files[1] != "session owner_input" || !strings.Contains(e.log(), "store: ") ||
				!strings.Contains(e.log(), `"spool_write"`) {
				t.Fatalf("spool %q\n%s", files, e.log())
			}
			repair()
			e.run("session-end", "s0", nil)
			n := e.count("SELECT COUNT(*) FROM owner_inputs WHERE source_id = 'prompt:p1' AND confirmed = 0")
			if n != 1 || len(e.spool()) != 0 {
				t.Fatalf("%d inputs, spool %q\n%s", n, e.spool(), e.log())
			}
		})
	}
}

// A session that 4.3 does not count gives no owner input, also through the spool.
func TestR_pa_148_NotInteractiveGivesNoOwnerInput(t *testing.T) {
	e := s9HookSetup(t)
	e.start("s0")
	repair := e.breakCommon("not a database")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "sdk-cli")
	e.prompt("s1", "p1", "words of an agent")
	repair()
	if files := e.spool(); len(files) != 1 || files[0] != "session" {
		t.Fatalf("spool %q", files)
	}
}

// The stored 0 of a session is final (4.3), also when the hook that could not
// read it takes the session for a chat of the owner.
func TestR_pa_148_AStoredNotInteractiveStaysAtTheReplay(t *testing.T) {
	e := s9HookSetup(t)
	e.start("s0")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "sdk-cli")
	e.start("n0")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	for _, stop := range []func() func(){
		func() func() { return e.breakCommon("not a database") },
		func() func() { return s9Lock(t, store.Path(e.home, "common"), true) },
	} {
		repair := stop()
		e.prompt("n0", "p1", "words of an agent")
		repair()
		if files := e.spool(); len(files) != 1 {
			t.Fatalf("spool %q", files)
		}
		e.run("session-end", "s0", nil)
		if n := e.count("SELECT COUNT(*) FROM owner_inputs WHERE sid = 'n0'"); n != 0 || len(e.spool()) != 0 {
			t.Fatalf("%d owner inputs of an agent, spool %q", n, e.spool())
		}
	}
	if n := e.count("SELECT COUNT(*) FROM sessions WHERE sid = 'n0' AND interactive = 0"); n != 1 {
		t.Fatal("the session became interactive")
	}
}

// A session of another chain has no chain of its own name. Its words must reach
// the chain of the session, also when the hook could not read which one that is.
func TestR_pa_147_WordsOfAJoinedSessionReachItsChain(t *testing.T) {
	e := s9HookSetup(t)
	e.start("s0")
	e.start("s1")
	db, err := store.OpenWrite(store.Path(e.home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"UPDATE sessions SET chain = 's0', pred_sid = 's0' WHERE sid = 's1'",
		"UPDATE receipts SET chain = 's0' WHERE chain = 's1'", "DELETE FROM chains WHERE chain = 's1'"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	unlock := s9Lock(t, store.Path(e.home, "common"), true)
	e.prompt("s1", "p1", "words said under a lock")
	unlock()
	e.run("session-end", "s0", nil)
	if n := e.count("SELECT COUNT(*) FROM owner_inputs WHERE source_id = 'prompt:p1' AND chain = 's0'"); n != 1 {
		t.Fatalf("%d inputs, spool %q\n%s", n, e.spool(), e.log())
	}
	if n := e.count("SELECT COUNT(*) FROM sessions WHERE sid = 's1' AND chain = 's0'"); n != 1 {
		t.Fatal("the session left its chain")
	}
}

// A damaged file is not left out in silence when another file is locked: the
// hook would run without the rules of that project.
func TestR_pa_148_DamagedProjectFileBesideALockedOneFailsTheHook(t *testing.T) {
	e := s9HookSetup(t)
	e.start("s0")
	locked := store.Path(e.home, "locked")
	s9Write(t, locked, "")
	db, err := store.OpenWrite(locked)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s9Write(t, store.Path(e.home, "damaged"), "not a database, and long enough to be read as a damaged header")
	defer s9Lock(t, locked, true)()
	if out := e.start("s1"); out != "" {
		t.Fatalf("output %q", out)
	}
	n := e.count("SELECT COUNT(*) FROM receipts WHERE chain = 's1'")
	if files := e.spool(); n != 0 || len(files) != 1 || files[0] != "session" || !strings.Contains(e.log(), "store: damaged.db") {
		t.Fatalf("%d receipts, spool %q\n%s", n, files, e.log())
	}
}
