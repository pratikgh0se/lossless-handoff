package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// lowInput sets a low stdin cap for one test.
func lowInput(t *testing.T) {
	t.Helper()
	old := inputMax
	inputMax = 100
	t.Cleanup(func() { inputMax = old })
}

// runStdin runs pa with text as its stdin.
func runStdin(t *testing.T, text string, args ...string) (int, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "in.json")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = old; in.Close() }()
	return f28Pa(args...)
}

// longInput is a hook stdin over the low cap.
func longInput(command string) string {
	return `{"session_id":"s1","tool_name":"Bash","tool_input":{"command":"` + command + `","pad":"` + strings.Repeat("x", 200) + `"}}`
}

func TestR_pa_148_HookStdinOverTheCapIsAnError(t *testing.T) {
	guardSetup(t)
	home := t.TempDir()
	t.Setenv("PA_HOME", home)
	lowInput(t)
	runStdin(t, longInput("ls"), "hook", "prompt")
	log, err := os.ReadFile(filepath.Join(home, "logs", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "hook stdin: over the limit") {
		t.Errorf("log %s", log)
	}
}

func TestR_pa_148_StatuslineStdinOverTheCapIsAnError(t *testing.T) {
	a, _ := guardSetup(t)
	t.Setenv("PA_HOME", a.home)
	if err := os.MkdirAll(filepath.Join(a.home, "stores"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureCommon(a.home, time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	lowInput(t)
	if _, out := runStdin(t, longInput("ls"), "statusline"); out != "PA · error\n" {
		t.Errorf("output %q", out)
	}
}

// The guard reads the whole input: a long one is still denied.
func TestR_pa_148_PreToolOverTheCapIsStillDenied(t *testing.T) {
	guardSetup(t)
	t.Setenv("PA_HOME", t.TempDir())
	lowInput(t)
	code, out := runStdin(t, longInput("nohup pa act"), "hook", "pre-tool")
	if code != 0 || !strings.Contains(out, `"permissionDecision":"deny"`) {
		t.Errorf("exit %d, output %q", code, out)
	}
}

// A record that the replay would refuse for its id is not made.
func TestR_pa_148_NoRecordForALongID(t *testing.T) {
	long := strings.Repeat("x", store.SpoolIDMax+1)
	for _, in := range []hookInput{{SessionID: long, ToolUseID: "u"}, {SessionID: "s", ToolUseID: long},
		{SessionID: "s", ToolUseID: "u", AgentID: long}} {
		in.ToolName, in.ToolInput = "Bash", []byte(`{"command":"git commit -m x"}`)
		if moment, block := classify("post-tool", in, ""); moment != nil || block != nil {
			t.Errorf("record for a long id: %v %v", moment, block)
		}
	}
}

func TestR_pa_147_ALeftOutRecordIsLogged(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{"tmp", "spool"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var lines []string
	a := &app{home: home, now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
		logEvent: func(name string, f map[string]any) {
			lines = append(lines, strings.TrimSpace(name+" "+f["type"].(string)))
		}}
	a.queued = []store.Record{{Type: "session", Payload: map[string]any{"sid": "s"}},
		{Type: "owner_input", Payload: map[string]any{"words": strings.Repeat("x", 11<<20/10)}}}
	if err := a.flush("s"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"spool_bad owner_input", "spool_write session"}; !slices.Equal(lines, want) {
		t.Errorf("log %v, want %v", lines, want)
	}
}

func TestRecordsReadPastALineOverTheCap(t *testing.T) {
	old := lineMax
	lineMax = 100
	t.Cleanup(func() { lineMax = old })
	// The long line is over the buffer of the reader too, so it comes in parts.
	first, long, last := `{"uuid":"a"}`+"\n", `{"uuid":"b","pad":"`+strings.Repeat("x", 10000)+`"}`+"\n", `{"uuid":"c"}`+"\n"
	var got []string
	var ends []int64
	err := records(strings.NewReader(first+long+last), func(r *transcriptHead, end int64) bool {
		uuid := "-"
		if r != nil {
			uuid = r.UUID
		}
		got, ends = append(got, uuid), append(ends, end)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"a", "-", "c"}) || ends[2] != int64(len(first+long+last)) {
		t.Errorf("records %v, ends %v", got, ends)
	}
}
