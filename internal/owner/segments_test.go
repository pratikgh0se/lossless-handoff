package owner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSegmentsTornLastLine is the regression test of F68: a window that ends
// inside a line that is still being written leaves that line for the next window.
func TestSegmentsTornLastLine(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.jsonl")
	full := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"one"}]}}` + "\n"
	torn := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"tw`
	if err := os.WriteFile(p, []byte(full+torn), 0o600); err != nil {
		t.Fatal(err)
	}
	recs, end, err := Segments(p, 0, int64(len(full+torn)), nil)
	if err != nil || len(recs) != 1 || end != int64(len(full)) {
		t.Fatalf("recs %d end %d err %v, want 1 record and end %d", len(recs), end, err, len(full))
	}
	recs, end, err = Segments(p, 0, int64(len(full)), nil)
	if err != nil || len(recs) != 1 || end != int64(len(full)) {
		t.Fatalf("whole lines: recs %d end %d err %v", len(recs), end, err)
	}
}

// TestSegmentsMaskEscapedToolInput checks that a secret inside a JSON string of a
// tool input is masked, also when a JSON escape stands before it or in it.
func TestSegmentsMaskEscapedToolInput(t *testing.T) {
	key, value := "ghp_"+strings.Repeat("a1B2c3", 6), "Dummy-Value-"+"123"
	for name, content := range map[string]string{
		"newline before": "x\n" + key,
		"tab before":     "x\t" + key,
		"quoted value":   `password = "` + value + `"`,
		"plain":          key,
	} {
		t.Run(name, func(t *testing.T) {
			input, err := json.Marshal(map[string]any{"file_path": "/a <b>", "content": content, "n": 12345678901234567})
			if err != nil {
				t.Fatal(err)
			}
			line := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Write","input":` +
				string(input) + "}]}}\n"
			p := filepath.Join(t.TempDir(), "t.jsonl")
			if err := os.WriteFile(p, []byte(line), 0o600); err != nil {
				t.Fatal(err)
			}
			recs, _, err := Segments(p, 0, int64(len(line)), nil)
			if err != nil || len(recs) != 1 || len(recs[0].Lines) != 1 {
				t.Fatalf("recs %v err %v", recs, err)
			}
			got := recs[0].Lines[0]
			if strings.Contains(got, key) || strings.Contains(got, value) || !strings.Contains(got, "[REDACTED:") {
				t.Fatalf("not masked: %s", got)
			}
			if !strings.Contains(got, `"n":12345678901234567`) {
				t.Fatalf("the rest of the input changed: %s", got)
			}
		})
	}
}
