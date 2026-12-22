package owner

import (
	"os"
	"path/filepath"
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
