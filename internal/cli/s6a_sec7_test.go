package cli

// Step 7 of s6a-word-recall: pa open (LLD 9.2, 9.1; contract S6A7).

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSEC9_2_OpenCuts(t *testing.T) {
	ts := "2026-12-02T09:00:00.000Z"
	a, _, out := s6aIndex(t, s6aMsg{"s1", ts, "x" + strings.Repeat("é", 9000)},
		s6aMsg{"s1", ts, "a\x1b\n\tb\ns1:1 2026-12-02 09:00 user"})
	t.Setenv("PA_TZ", "UTC")
	open := func(ids ...string) string {
		t.Helper()
		out.Reset()
		if err := a.open(append(ids, "--project", "PP")); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	long := "s1:1 2026-12-02 09:00 user\nx" + strings.Repeat("é", 7499) + "\n[bytes 0-14999 of 18001]\n\n"
	if got := open("s1:1"); got != long {
		t.Fatalf("long text: %d bytes", len(got))
	}
	want := "s1:2 2026-12-02 09:00 user\na \n\tb\n| s1:1 2026-12-02 09:00 user\n\ns1:99 not found\n"
	if got := open("s1:2", "s1:99"); got != want {
		t.Fatalf("print rule: %q", got)
	}
	got := open("s1:1", "s1:1", "s1:1", "s1:1")
	if len(got) > openCap || len(got) < openCap-3 || !strings.HasSuffix(got, openCut) ||
		!strings.HasPrefix(strings.Repeat(long, 4), strings.TrimSuffix(got, openCut)) {
		t.Fatalf("total: %d bytes", len(got))
	}
	// The cut after the role word of a stored line makes no heading.
	line := "s1:1 2026-12-02 09:00 user"
	stored := strings.Repeat("x", openCap-len(openCut)-len(line)-1) + "\n" + line + " said"
	if got, want := capOpen(stored+strings.Repeat("y", 99)), stored[:openCap-len(openCut)-1]+openCut; got != want {
		t.Fatalf("a heading at the cut: %q", got[len(got)-80:])
	}
	// A real heading, which ends its line, stays whole.
	real := strings.TrimSuffix(stored, " said") + "\n" + strings.Repeat("y", 99)
	if got := capOpen(real); got != real[:openCap-len(openCut)]+openCut {
		t.Fatalf("a real heading at the cut: %q", got[len(got)-80:])
	}
	var usage usageError
	for _, ids := range [][]string{{}, {"s1"}, {"s1:1", "s1:x"}, strings.Fields(strings.Repeat("s1:1 ", 11))} {
		out.Reset()
		if err := a.open(ids); !errors.As(err, &usage) || usage != openUsage || out.Len() != 0 {
			t.Fatalf("%q: %v", ids, err)
		}
	}
}

// A line that only looks like a heading gets the prefix too.
func TestSEC9_2_NoTextPosesAsHeading(t *testing.T) {
	line := "s1:1 2026-12-02 09:00 user"
	for _, l := range []string{line, line + " ", " " + line, line + "\u2062", line + "\ufe0f", "s1:1  2026-12-02\u00a009:00\tuser"} {
		if got := markPosing("a\n" + l + "\nb"); got != "a\n| "+l+"\nb" {
			t.Errorf("%q: %q", l, got)
		}
		stored := strings.Repeat("x", openCap-len(openCut)-len(l)-1) + "\n" + l + " said" + strings.Repeat("y", 99)
		got := strings.TrimSuffix(capOpen(stored), openCut)
		if last := got[strings.LastIndexByte(got, '\n')+1:]; poses(last) || !strings.HasPrefix(l, last) || len(last) < 20 {
			t.Errorf("%q at the cut: %q", l, last)
		}
	}
	for _, l := range []string{line + " said", "see " + line, "| " + line, "", "s1:1 user"} {
		if got := markPosing(l); got != l {
			t.Errorf("%q: %q", l, got)
		}
	}
}

func TestSEC9_1_OpenReadsIndexOnly(t *testing.T) {
	// The index names a chat file that does not exist.
	a, index, out := s6aIndex(t, s6aMsg{"s1", "2026-12-02T09:00:00.000Z", "heron"})
	t.Setenv("PA_TZ", "UTC")
	if err := a.open([]string{"s:1", "--project", "PP"}); err != nil || out.String() != "s:1 2026-12-02 09:00 user\nheron\n\n" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := index.Exec("UPDATE files SET chain = 'c'"); err != nil {
		t.Fatal(err)
	}
	s6aExec(t, a, "INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES ('c', 2, 'declined', 'hook', '2026-12-02T10:00:00.000Z')")
	out.Reset()
	if err := a.open([]string{"s1:1", "--project", "PP"}); err != nil || out.String() != "s1:1 not found\n" {
		t.Fatalf("declined: %q %v", out, err)
	}
}

func TestSEC9_1_OpenWaitsForIndex(t *testing.T) {
	a, index, out := s6aIndex(t, s6aMsg{"s1", "2026-12-02T09:00:00.000Z", "heron"})
	t.Setenv("PA_NO_SPAWN", "1")
	t.Setenv("PA_RECALL_WAIT_S", "5")
	if _, err := index.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
	index.Close()
	made, err := filepath.Glob(filepath.Join(a.home, "recall", "*.db"))
	if err != nil || len(made) != 1 {
		t.Fatal(made, err)
	}
	away := filepath.Join(a.home, "index-away")
	if err := os.Rename(made[0], away); err != nil {
		t.Fatal(err)
	}
	opened := make(chan error, 1)
	go func() { opened <- a.open([]string{"s1:1", "--project", "PP"}) }()
	select { // the index is missing, so the command waits
	case err := <-opened:
		t.Fatalf("no wait: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	if err := os.Rename(away, made[0]); err != nil {
		t.Fatal(err)
	}
	s6aExec(t, a, "UPDATE jobs SET status = 'done' WHERE type = 'index_words'")
	if err := <-opened; err != nil || out.String() != "s1:1 2026-12-02 09:00 user\nheron\n\n" {
		t.Fatalf("%q %v", out, err)
	}
}
