package cli

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	s5Sid   = "sess-s5-0001"
	s5Owner = "from this point run the smoke test before each release, please"
	s5Quote = "run the smoke test before each release"
	s5Agent = "I will always deploy on Fridays"
	s5Now   = "2026-12-02T10:00:00.000Z"
)

// s5Stub is the model program: it saves what it got next to itself and prints the envelope file.
const s5Stub = `#!/bin/sh
d=$(dirname "$0")
printf '%s\n' "$@" > "$d/args"
printf '%s' "$PA_DISTILLER" > "$d/env"
pwd -P > "$d/cwd"
ls -A > "$d/files"
cat > "$d/stdin"
echo x >> "$d/calls"
cat "$d/envelope"
`

type s5Env struct {
	t                            *testing.T
	home, stub, root, transcript string
	project                      any // the primary project id of the chat
	db                           string
}

// s5Setup makes a temp PA_HOME in mode live with one interactive session in a git project.
// The transcript holds one typed owner record and more than 1,000 bytes of agent records.
func s5Setup(t *testing.T, config string) s5Env {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := s5Env{t: t, home: filepath.Join(dir, "pa"), stub: filepath.Join(dir, "stub"), root: filepath.Join(dir, "roots", "r")}
	e.transcript = filepath.Join(dir, "claude", "projects", "-r", s5Sid+".jsonl")
	for _, d := range []string{e.home, e.stub, e.root, filepath.Dir(e.transcript), filepath.Join(dir, "home")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range map[string]string{"PA_HOME": e.home, "PA_CLAUDE_HOME": filepath.Join(dir, "claude"),
		"HOME": filepath.Join(dir, "home"), "PA_CLAUDE_BIN": filepath.Join(e.stub, "model"), "PA_TZ": "UTC",
		"PA_NOW": s5Now, "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1", "PA_EMBED_URL": "http://127.0.0.1:9",
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "CLAUDE_CODE_ENTRYPOINT": "cli",
		"CLAUDE_CODE_SESSION_ID": "", "PA_DISTILLER": ""} {
		t.Setenv(k, v)
	}
	if out, err := exec.Command("git", "init", "-q", e.root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	e.write(filepath.Join(e.home, "config.json"), `{"mode":"live"`+config+`}`, 0o600)
	e.write(filepath.Join(e.stub, "model"), s5Stub, 0o700)
	e.answer()
	records := []any{map[string]any{"type": "user", "uuid": "u1", "sessionId": s5Sid, "timestamp": s5Now, "cwd": e.root,
		"promptId": "p1", "entrypoint": "cli", "promptSource": "typed", "origin": map[string]any{"kind": "human"},
		"message": map[string]any{"role": "user", "content": s5Owner}}}
	for i, text := range []string{s5Agent, "a", "b", "c", "d", "e"} {
		records = append(records, map[string]any{"type": "assistant", "uuid": "a" + string(rune('0'+i)), "parentUuid": "u1",
			"sessionId": s5Sid, "timestamp": s5Now, "cwd": e.root, "message": map[string]any{"role": "assistant",
				"content": []any{map[string]any{"type": "text", "text": text + " " + strings.Repeat("x", 200)}}}})
	}
	var lines strings.Builder
	for _, r := range records {
		lines.WriteString(s5JSON(r) + "\n")
	}
	e.write(e.transcript, lines.String(), 0o600)
	e.hook("prompt", "UserPromptSubmit")
	common := store.Path(e.home, "common")
	rows := f28Rows(t, common, `SELECT p.id, p.project_key FROM chat_projects c JOIN projects p ON p.id = c.project_id
		WHERE c.chain = '`+s5Sid+`' AND c.role = 'primary'`)
	if len(rows) != 1 {
		t.Fatalf("primary project rows: %v", rows)
	}
	e.project, e.db = rows[0]["id"], store.Path(e.home, rows[0]["project_key"].(string))
	return e
}

func s5JSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func (e s5Env) write(path, text string, mode os.FileMode) {
	e.t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		e.t.Fatal(err)
	}
}

// read gives a file, "" when it does not exist.
func (e s5Env) read(path ...string) string {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(path...))
	if err != nil && !os.IsNotExist(err) {
		e.t.Fatal(err)
	}
	return string(data)
}

// hook runs `pa hook event` with its J.2 stdin.
func (e s5Env) hook(event, name string) {
	e.t.Helper()
	path := filepath.Join(e.stub, "hook.json")
	e.write(path, s5JSON(map[string]any{"session_id": s5Sid, "transcript_path": e.transcript, "cwd": e.root,
		"hook_event_name": name, "prompt": s5Owner, "prompt_id": "p1"}), 0o600)
	in, err := os.Open(path)
	if err != nil {
		e.t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = old; in.Close() }()
	f28Pa("hook", event)
}

func (e s5Env) exec(q string, args ...any) {
	e.t.Helper()
	db, err := store.OpenWrite(store.Path(e.home, "common"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

// answer sets the result lines of the stub envelope.
func (e s5Env) answer(lines ...string) {
	e.write(filepath.Join(e.stub, "envelope"), s5JSON(map[string]any{"type": "result", "is_error": false,
		"result": strings.Join(lines, "\n"), "total_cost_usd": 0.0049,
		"usage": map[string]any{"input_tokens": 2, "output_tokens": 7}}), 0o600)
}

// s5Line is one result line of 7.5 that names segment S1.
func s5Line(kind, text, quote string) string {
	return s5JSON(map[string]any{"kind": kind, "text": text, "why": "The owner said so", "quote": quote,
		"seg": "S1", "priority": "important", "scope": "project"})
}

// job seeds one distill job row.
func (e s5Env) job(status string, attempts int, lease any) {
	e.t.Helper()
	e.exec(`INSERT INTO jobs (id, type, project_id, sid, trigger, status, created_at, attempts, lease_until)
		VALUES ('01000000000000000000000001', 'distill', ?, ?, '["pre_compact"]', ?, ?, ?, ?)`,
		e.project, s5Sid, status, s5Now, attempts, lease)
}

func (e s5Env) drain() {
	e.t.Helper()
	if code, out := f28Pa("job", "run", "--drain"); code != 0 || out != "" {
		e.t.Fatalf("drain: exit %d %q", code, out)
	}
}

// run seeds a queued job, sets the answer and drains.
func (e s5Env) run(lines ...string) {
	e.t.Helper()
	e.answer(lines...)
	e.job("queued", 0, nil)
	e.drain()
	if got := e.rows("SELECT status FROM jobs"); len(got) != 1 || got[0]["status"] != "done" {
		e.t.Fatalf("job rows: %v", got)
	}
}

func (e s5Env) rows(q string) []map[string]any {
	e.t.Helper()
	return f28Rows(e.t, store.Path(e.home, "common"), q)
}

// SEC7_2: session-end queues one distill job at 1,000 open bytes, none below.
func TestSEC7_2(t *testing.T) {
	e := s5Setup(t, "")
	info, err := os.Stat(e.transcript)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		open int64
		jobs int
	}{{999, 0}, {1000, 1}} {
		e.exec("UPDATE sessions SET distill_off = ?", info.Size()-c.open)
		e.hook("session-end", "SessionEnd")
		if got := e.rows("SELECT id FROM jobs WHERE type = 'distill' AND status = 'queued'"); len(got) != c.jobs {
			t.Fatalf("%d open bytes: jobs %v, want %d", c.open, got, c.jobs)
		}
	}
}

// SEC7_3: the call reads the numbered segments of the window, and distill_off moves to its end.
func TestSEC7_3(t *testing.T) {
	e := s5Setup(t, "")
	e.run()
	stdin := e.read(e.stub, "stdin")
	for _, want := range []string{"\n[S1] OWNER typed: " + s5Owner + "\n", "\n[S2] CLAUDE: " + s5Agent} {
		if !strings.Contains(stdin, want) {
			t.Fatalf("stdin has no %q:\n%s", want, stdin)
		}
	}
	info, err := os.Stat(e.transcript)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.rows("SELECT distill_off FROM sessions"); got[0]["distill_off"] != info.Size() {
		t.Fatalf("distill_off %v, want %d", got, info.Size())
	}
}

// SEC7_4: the exact arguments, PA_DISTILLER=1 and an empty cwd under PA_HOME/tmp that goes away.
func TestSEC7_4(t *testing.T) {
	e := s5Setup(t, "")
	e.run()
	want := []string{"-p", "--model", "haiku", "--output-format", "json", "--max-budget-usd", "0.05", "--strict-mcp-config",
		"--mcp-config", `{"mcpServers":{}}`, "--tools", "", "--setting-sources", "", "--no-session-persistence"}
	if got := strings.Split(strings.TrimSuffix(e.read(e.stub, "args"), "\n"), "\n"); !reflect.DeepEqual(got, want) {
		t.Fatalf("args %q", got)
	}
	cwd := strings.TrimSpace(e.read(e.stub, "cwd"))
	if e.read(e.stub, "env") != "1" || e.read(e.stub, "files") != "" || !strings.HasPrefix(cwd, filepath.Join(e.home, "tmp")+"/") {
		t.Fatalf("env %q files %q cwd %q", e.read(e.stub, "env"), e.read(e.stub, "files"), cwd)
	}
	if _, err := os.Stat(cwd); !os.IsNotExist(err) {
		t.Fatalf("cwd stays: %v", err)
	}
}

// SEC7_5: a valid line becomes one proposed entry; a broken line and an 11th line are invalid.
func TestSEC7_5(t *testing.T) {
	e := s5Setup(t, "")
	lines := []string{s5Line("decision", "Run the smoke test before each release", s5Quote)}
	for len(lines) < 10 {
		lines = append(lines, `{"kind":`)
	}
	e.run(append(lines, s5Line("task", "Write the release notes", ""))...)
	got := f28Rows(t, e.db, "SELECT kind, status, origin, trust, changed_chain FROM entries")
	want := []map[string]any{{"kind": "decision", "status": "proposed", "origin": "distiller", "trust": "owner", "changed_chain": "distiller"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entries %v", got)
	}
	log := e.read(e.home, "logs", "events.jsonl")
	for _, l := range strings.Split(log, "\n") {
		var ev map[string]any
		if json.Unmarshal([]byte(l), &ev) == nil && ev["ev"] == "job" {
			if ev["lines_valid"] != 1.0 || ev["lines_invalid"] != 10.0 {
				t.Fatalf("job line: %s", l)
			}
			return
		}
	}
	t.Fatalf("no job line: %s", log)
}

// SEC7_6: a claim at the daily cap goes back to the queue until the next midnight in PA_TZ.
func TestSEC7_6(t *testing.T) {
	e := s5Setup(t, `,"distill_daily_cap":1`)
	t.Setenv("PA_TZ", "Asia/Tokyo") // 10:00Z is 19:00 there: midnight is 15:00Z
	e.exec("INSERT INTO cap_days (day, calls, tokens) VALUES ('2026-12-02', 1, 0)")
	e.job("queued", 0, nil)
	e.drain()
	got := e.rows("SELECT status, not_before FROM jobs")
	want := []map[string]any{{"status": "queued", "not_before": "2026-12-02T15:00:00.000Z"}}
	if calls := e.read(e.stub, "calls"); !reflect.DeepEqual(got, want) || calls != "" {
		t.Fatalf("job %v, calls %q", got, calls)
	}
}

// SEC7_7: an expired running row is claimed again below 3 attempts, and fails at 3.
func TestSEC7_7(t *testing.T) {
	for _, c := range []struct {
		attempts      int
		status, calls string
	}{{2, "done", "x\n"}, {3, "failed", ""}} {
		t.Run(c.status, func(t *testing.T) {
			e := s5Setup(t, "")
			e.job("running", c.attempts, "2026-12-02T09:00:00.000Z")
			e.drain()
			got := e.rows("SELECT status FROM jobs")
			if calls := e.read(e.stub, "calls"); got[0]["status"] != c.status || calls != c.calls {
				t.Fatalf("attempts %d: job %v, calls %q", c.attempts, got, calls)
			}
		})
	}
}

// SEC4_4: a rule is stored only when the owner words hold its quote, with a verified source.
func TestSEC4_4(t *testing.T) {
	e := s5Setup(t, "")
	e.run(s5Line("rule", "Deploy only on Fridays", "the owner approved a deploy on Friday"),
		s5Line("rule", "Run the smoke test before each release", s5Quote))
	got := f28Rows(t, e.db, "SELECT e.text, s.quote, s.verified FROM entries e LEFT JOIN sources s ON s.entry_id = e.id")
	want := []map[string]any{{"text": "Run the smoke test before each release", "quote": s5Quote, "verified": int64(1)}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entries %v", got)
	}
}

// I6: a secret in a result line is masked before any file of PA_HOME gets it.
func TestI6(t *testing.T) {
	e := s5Setup(t, "")
	token := "ghp_" + strings.Repeat("a1B2c3", 6)
	e.run(s5Line("decision", "Use the key "+token+" for releases", s5Quote))
	got := f28Rows(t, e.db, "SELECT text FROM entries")
	if len(got) != 1 || got[0]["text"] != "Use the key [REDACTED:github] for releases" {
		t.Fatalf("entries %v", got)
	}
	err := filepath.WalkDir(e.home, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && bytes.Contains([]byte(e.read(path)), []byte(token)) {
			t.Errorf("the token is in %s", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// I10: a rule or decision of the distiller has trust owner: a CLAUDE quote or no quote stores none.
func TestI10(t *testing.T) {
	e := s5Setup(t, "")
	claude := strings.Replace(s5Line("rule", "Always deploy on Fridays", s5Agent), `"seg":"S1"`, `"seg":"S2"`, 1)
	e.run(s5Line("decision", "Run the smoke test before each release", s5Quote), claude,
		s5Line("decision", "Tag each build with its date", ""))
	got := f28Rows(t, e.db, "SELECT text, trust FROM entries WHERE origin = 'distiller' AND kind IN ('rule','decision')")
	want := []map[string]any{{"text": "Run the smoke test before each release", "trust": "owner"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rules and decisions %v", got)
	}
}
