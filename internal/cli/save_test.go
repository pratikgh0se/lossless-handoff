package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The embed stub of J.4 without a port: one vector for every text.
func TestSaveNearDuplicateByMeaning(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "lossless-handoff")
	transcript := filepath.Join(dir, "claude", "projects", "p", "s1.jsonl")
	for _, d := range []string{root, filepath.Dir(transcript)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range map[string]string{"PA_HOME": filepath.Join(dir, "pa"), "PA_CLAUDE_HOME": filepath.Join(dir, "claude"),
		"PA_EMBED_URL": "http://stub.invalid", "CLAUDE_CODE_ENTRYPOINT": "cli", "CLAUDE_CODE_SESSION_ID": "s1",
		"PA_NOW": "2026-12-02T10:00:00Z", "PA_DISTILLER": ""} {
		t.Setenv(k, v)
	}
	vector := make([]float32, vecDims)
	vector[0] = 2
	transport := embedClient.Transport
	t.Cleanup(func() { embedClient.Transport = transport })
	embedClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		body, err := json.Marshal(map[string]any{"embeddings": [][]float32{vector}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, err
	})

	const words = "always run the smoke test before each release"
	record, _ := json.Marshal(map[string]any{"type": "user", "uuid": "u1", "promptId": "p1", "entrypoint": "cli",
		"timestamp": "2026-12-02T10:00:00.000Z", "origin": map[string]string{"kind": "human"},
		"message": map[string]string{"role": "user", "content": words}})
	event, _ := json.Marshal(map[string]string{"session_id": "s1", "transcript_path": transcript, "cwd": root,
		"prompt": words, "prompt_id": "p1"})
	stdin := filepath.Join(dir, "stdin")
	for path, data := range map[string][]byte{transcript: append(record, '\n'), stdin: event} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := os.Stdin
	t.Cleanup(func() { os.Stdin = old })
	if os.Stdin, err = os.Open(stdin); err != nil {
		t.Fatal(err)
	}
	Run([]string{"hook", "prompt"}, io.Discard, io.Discard)

	save := func(text string) (out struct {
		ID, Delivered string
		Hold          int
		Verifier      struct {
			Meaning string
			Flags   []string
		}
		Ask *question
	}) {
		var stdout, stderr bytes.Buffer
		code := Run([]string{"save", "--kind", "decision", "--text", text, "--why", "asked for", "--quote", words},
			&stdout, &stderr)
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || code != 0 {
			t.Fatalf("exit %d: %s%s", code, &stdout, &stderr)
		}
		return out
	}
	first := save("Run the smoke test before each release")
	second := save("Smoke checks run on every release")
	if first.Verifier.Meaning != "on" || first.Hold != 0 {
		t.Fatalf("first: %+v", first)
	}
	flag := "near_duplicate:" + first.ID
	if !slices.Contains(second.Verifier.Flags, flag) || second.Hold != 1 || second.Ask == nil ||
		!strings.Contains(second.Ask.Text, "near_duplicate "+first.ID) {
		t.Fatalf("second: %+v", second)
	}
}

func TestR_pa_63_CriticalSaveOfUnsafeTextIsRefused(t *testing.T) {
	home, _ := afterFixture(t)
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	t.Cleanup(func() { os.Stderr = old })
	os.Stderr = write
	var out bytes.Buffer
	code := Run([]string{"save", "--kind", "task", "--project", "AB", "--priority", "critical",
		"--text", "ask @bob"}, &out, io.Discard)
	os.Stderr = old
	write.Close()
	hint, err := io.ReadAll(read)
	if err != nil {
		t.Fatal(err)
	}
	var res saveResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if code != exitRefused || res.Status != "refused" || res.Reason != "md_unsafe_text" || res.ID != nil {
		t.Errorf("exit %d: %s", code, &out)
	}
	if string(hint) != "pa: reword it, or put the path in backticks\n" {
		t.Errorf("hint %q", hint)
	}
	rows, err := query(store.Path(home, "ab"), "SELECT id FROM entries")
	if err != nil || len(rows) != 1 {
		t.Errorf("entries %v %v, want the seeded one", rows, err)
	}
}

// movedSave is seamWorld where ALL-D3 moved to AB-D7.
func movedSave(t *testing.T) *seamWorld {
	w := newSeamWorld(t)
	w.targetEntry(w.ab, 7, "active", "use tabs")
	w.movedOld(w.common, "ALL-D3", "AB-D7")
	return w
}

func TestR_pa_9_DependsOnAMovedEntryNamesTheCopy(t *testing.T) {
	w := movedSave(t)
	out, code := run("save", "--kind", "task", "--text", "write the parser tests", "--why", "they are missing",
		"--depends-on", "ALL-D3")
	if got := w.count(w.ab, "SELECT COALESCE(group_concat(to_id), '') AS v FROM links WHERE type = 'depends_on'"); got != "AB-D7" {
		t.Fatal(code, out, got)
	}
}

func TestR_pa_9_ReplacesOfAMovedEntryNamesTheCopy(t *testing.T) {
	w := movedSave(t)
	w.input("prompt:r", "typed", "use spaces in place of tabs", "", 0)
	out, code := run("save", "--kind", "rule", "--text", "use spaces in place of tabs", "--why", "the owner said so",
		"--quote", "use spaces in place of tabs", "--replaces", "ALL-D3")
	if got := w.count(w.ab, "SELECT COALESCE(group_concat(old_id), '') AS v FROM conflicts"); got != "AB-D7" {
		t.Fatal(code, out, got)
	}
}
