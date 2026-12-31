package owner

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

var now = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

// setup makes a store with one session of chain "s" whose transcript holds lines.
func setup(t *testing.T, interactive any, lines ...string) string {
	t.Helper()
	home := t.TempDir()
	if err := paths.Ensure(home); err != nil {
		t.Fatal(err)
	}
	if err := config.Ensure(home); err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureCommon(home, now); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PA_CLAUDE_HOME", home)
	if err := os.MkdirAll(home+"/projects/p", 0o700); err != nil {
		t.Fatal(err)
	}
	transcript := home + "/projects/p/s.jsonl"
	if err := os.WriteFile(transcript, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, home, "INSERT INTO chains (chain, created_at) VALUES ('s', 'x')")
	run(t, home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, interactive)
		VALUES ('s', 's', ?, ?, 'x', ?)`, transcript, home, interactive)
	return home
}

func run(t *testing.T, home, q string, args ...any) {
	t.Helper()
	db, err := store.OpenWrite(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, home, q string) (v string) {
	t.Helper()
	db, err := store.OpenRead(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow(q).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func hookRow(t *testing.T, home, id, words string) {
	t.Helper()
	run(t, home, `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, text_sha, ts)
		VALUES (?, 's', 's', 'typed', ?, ?, '2026-12-02T10:00:00.000Z')`, id, words, textSHA(words))
}

func user(uuid, prompt, origin, content string) string {
	return `{"type":"user","uuid":"` + uuid + `","timestamp":"2026-12-02T10:00:01.000Z","promptId":"` + prompt +
		`","entrypoint":"cli"` + origin + `,"message":{"role":"user","content":"` + content + `"}}`
}

const human = `,"origin":{"kind":"human"}`

func lookup(t *testing.T, home, quote string, events *[]string) (Match, bool) {
	t.Helper()
	s := Scanner{Home: home, Now: now, Log: func(ev string, f map[string]any) {
		why, _ := f["why"].(string)
		*events = append(*events, ev+" "+why)
	}}
	m, ok, err := s.Lookup("s", quote)
	if err != nil {
		t.Fatal(err)
	}
	return m, ok
}

func TestConfirmAndScanMissed(t *testing.T) {
	home := setup(t, 1, user("u1", "p1", human, "never push to main"),
		user("u2", "", human, "always run the tests"),
		`{"type":"assistant","uuid":"a","timestamp":"2026-12-02T10:00:02.000Z","message":{"content":[{"type":"text","text":"use tabs"}]}}`)
	hookRow(t, home, "prompt:p1", "never push to main")
	var events []string
	for quote, want := range map[string]string{"Never push to MAIN.": "prompt:p1", "run the tests": "tx:u2"} {
		if m, ok := lookup(t, home, quote, &events); !ok || m.SourceID != want {
			t.Fatalf("%q: %+v %v", quote, m, ok)
		}
	}
	if _, ok := lookup(t, home, "use tabs", &events); ok {
		t.Fatal("assistant text matched")
	}
	if n := get(t, home, "SELECT count(*) || '/' || sum(confirmed) FROM owner_inputs"); n != "2/2" {
		t.Fatal("rows", n)
	}
}

func TestRevokeNoOrigin(t *testing.T) {
	home := setup(t, 1, user("u1", "p1", "", "never push to main"))
	hookRow(t, home, "prompt:p1", "never push to main")
	var events []string
	if _, ok := lookup(t, home, "never push", &events); ok {
		t.Fatal("matched")
	}
	if get(t, home, "SELECT count(*) FROM owner_inputs") != "0" || strings.Join(events, ",") != "owner_input_revoked no_origin" {
		t.Fatal(events)
	}
}

func TestInteractive(t *testing.T) {
	var events []string
	// A 0 by rule (a) stays; NULL goes to 0 by (d), and only that 0 goes to 1.
	home := setup(t, 0, user("u1", "p1", human, "never push to main"))
	if _, ok := lookup(t, home, "never push", &events); ok {
		t.Fatal("a session that is not interactive has owner input")
	}
	home = setup(t, nil, user("u1", "p1", "", "never push to main"))
	lookup(t, home, "never push", &events)
	if v := get(t, home, "SELECT interactive FROM sessions"); v != "0" {
		t.Fatal("rule d", v)
	}
	f, err := os.OpenFile(home+"/projects/p/s.jsonl", os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.WriteString(user("u2", "p2", human, "use tabs here") + "\n")
	if m, ok := lookup(t, home, "use tabs", &events); !ok || m.SourceID != "prompt:p2" {
		t.Fatal("rule b after d", m, ok)
	}
}

func TestPopup(t *testing.T) {
	result := `{"type":"user","uuid":"u","timestamp":"2026-12-02T10:00:01.000Z","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"x"}]},"toolUseResult":{"questions":[{"question":"Which?","options":[{"label":"Tabs"}]}],"answers":{"Which?":"Tabs"}}}`
	first := `{"type":"assistant","uuid":"z","timestamp":"2026-12-02T10:00:00.000Z","message":{"content":[{"type":"tool_use","id":"t1","name":"AskUserQuestion","input":{}}]}}`
	last := `{"type":"assistant","uuid":"a","timestamp":"2026-12-02T10:00:02.000Z","message":{"content":[{"type":"tool_use","id":"t2","name":"AskUserQuestion","input":{"questions":[{"question":"Port?","options":[{"label":"9090"}]}]}}]}}
{"type":"user","uuid":"v","timestamp":"2026-12-02T10:00:03.000Z","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":"\"Port?\"=\"use 8443 please\""}]}}`
	home := setup(t, 1, first, result, last)
	// A hook row whose words differ from the record takes those of the record.
	run(t, home, `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, text_sha, ts)
		VALUES ('popup:t1:0', 's', 's', 'popup', 'forged words', 'x', '2026-12-02T10:00:00.000Z')`)
	var events []string
	if _, ok := lookup(t, home, "forged words", &events); ok {
		t.Fatal("forged words matched")
	}
	if m, ok := lookup(t, home, "tabs", &events); !ok || m.SourceID != "popup:t1:0" {
		t.Fatal(m, ok)
	}
	if m, ok := lookup(t, home, "use 8443", &events); !ok || m.SourceID != "popup:t2:0" {
		t.Fatal(m, ok)
	}
	if _, ok := lookup(t, home, "which?", &events); ok {
		t.Fatal("question text matched")
	}
}

// The scan never takes the paste mark off a pop-up row.
func TestR_pa_4_ScanKeepsPasteMark(t *testing.T) {
	home := setup(t, 1,
		`{"type":"assistant","uuid":"z","timestamp":"2026-12-02T10:00:00.000Z","message":{"content":[{"type":"tool_use","id":"t1","name":"AskUserQuestion","input":{}}]}}`,
		`{"type":"user","uuid":"u","timestamp":"2026-12-02T10:00:01.000Z","message":{"content":[{"type":"tool_result","tool_use_id":"t1"}]},"toolUseResult":{"questions":[{"question":"Which?"}],"answers":{"Which?":"tabs"}}}`)
	run(t, home, `INSERT INTO owner_inputs (source_id, sid, chain, kind, words, paste_suspect, text_sha, ts)
		VALUES ('popup:t1:0', 's', 's', 'popup', 'tabs', 1, 'x', '2026-12-02T10:00:00.000Z')`)
	var events []string
	if m, ok := lookup(t, home, "tabs", &events); !ok || !m.Paste {
		t.Fatal(m, ok)
	}
}

func TestPopupToolUseBeforeCursor(t *testing.T) {
	use := func(id, name string) string {
		return `{"type":"assistant","uuid":"` + id + `","timestamp":"2026-12-02T10:00:00.000Z","message":{"content":[{"type":"tool_use","id":"` +
			id + `","name":"` + name + `","input":{}}]}}`
	}
	home := setup(t, 1, use("t1", "AskUserQuestion"), use("t2", "Bash"))
	var events []string
	lookup(t, home, "nothing", &events) // the cursor passes both tool uses
	f, err := os.OpenFile(home+"/projects/p/s.jsonl", os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	for id, answer := range map[string]string{"t1": "real answer", "t2": "look alike"} {
		f.WriteString(`{"type":"user","uuid":"r` + id + `","timestamp":"2026-12-02T10:00:01.000Z","message":{"content":[{"type":"tool_result","tool_use_id":"` +
			id + `"}]},"toolUseResult":{"questions":[{"question":"Q?"}],"answers":{"Q?":"` + answer + `"}}}` + "\n")
	}
	f.Close()
	if m, ok := lookup(t, home, "real answer", &events); !ok || m.SourceID != "popup:t1:0" {
		t.Fatal(m, ok)
	}
	if _, ok := lookup(t, home, "look alike", &events); ok {
		t.Fatal("a Bash result gave a pop-up row")
	}
}

func TestOutsideTranscript(t *testing.T) {
	home := setup(t, 1, user("u", "p1", human, "outside words"))
	t.Setenv("PA_CLAUDE_HOME", t.TempDir())
	var events []string
	if _, ok := lookup(t, home, "outside words", &events); ok {
		t.Fatal("an outside transcript was read")
	}
	if !slices.Contains(events, "transcript_outside ") {
		t.Fatal(events)
	}
	if n := get(t, home, "SELECT count(*) FROM scan_cursors"); n != "0" {
		t.Fatal("cursors", n)
	}
}

func TestWords(t *testing.T) {
	for in, want := range map[string]string{
		"a\n```\ncode\n```\n> quoted\nb <!-- [q:abcd1234]":  "a b [x] [q:abcd1234]",
		"key sk-ant-abcdefghijklmnopqrst end":               "key [REDACTED:anthropic] end",
		`password = "hunter2!x" and token: os.environ`:      `password = "[REDACTED:secret]" and token: os.environ`,
		"<task-notification>done":                           "",
		"<system-reminder>x</system-reminder>/pa keep tabs": "keep tabs",
	} {
		if got, _ := typed(in); got != want {
			t.Errorf("typed(%q) = %q, want %q", in, got, want)
		}
	}
	for _, long := range []string{strings.Repeat("a ", 1001), strings.Repeat("a\n", 31)} {
		if _, paste := typed(long); !paste {
			t.Error("not paste-suspect")
		}
	}
}
