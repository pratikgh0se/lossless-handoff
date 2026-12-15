package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func compactOf(t *testing.T, lines ...string) []any {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	writeLines(t, path, lines...)
	return (&app{logEvent: func(string, map[string]any) {}}).compactUUIDs(path)
}

func TestCompactUUIDsIgnoresNested(t *testing.T) {
	got := compactOf(t,
		`{"type":"assistant","uuid":"top1","message":{"content":[{"type":"tool_use","input":{"uuid":"nested1"}}]}}`,
		`{"type":"user","uuid":"top2","toolUseResult":{"uuid":"nested2"},"message":{"content":[{"type":"tool_result","content":{"uuid":"nested3"}}]}}`,
		`{"type":"user","uuid":"top3"}`)
	if want := []any{"top1", "top2", "top3"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestCompactUUIDsParentsGiveNoMark(t *testing.T) {
	got := compactOf(t, `{"type":"user","parentUuid":"par","logicalParentUuid":"lpar","uuid":"top"}`)
	if want := []any{"top"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestCompactUUIDsPartialFirstLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	long := `{"type":"user","uuid":"first","pad":"` + strings.Repeat("x", markBytes+1000) + `","t":{"uuid":"inpartial"}}`
	writeLines(t, path, long, `{"uuid":"u1"}`, `{"uuid":"u2"}`)
	got := (&app{logEvent: func(string, map[string]any) {}}).compactUUIDs(path)
	if want := []any{"u1", "u2"}; !slices.Equal(got, want) {
		t.Fatalf("got %d values %v, want %v", len(got), got, want)
	}
}

func TestCompactUUIDsLimit(t *testing.T) {
	var lines []string
	for i := 0; i < markLimit+3; i++ {
		lines = append(lines, fmt.Sprintf(`{"type":"user","uuid":"u%d"}`, i))
	}
	got := compactOf(t, lines...)
	if len(got) != markLimit || got[0] != "u3" || got[markLimit-1] != fmt.Sprintf("u%d", markLimit+2) {
		t.Fatalf("got %d values, want the last %d", len(got), markLimit)
	}
}
