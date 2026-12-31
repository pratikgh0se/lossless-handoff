package cli

import (
	"strings"
	"testing"
	"time"
)

func TestR_pa_59_OpenChatShowsANoteOfAtMostSevenDays(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	for name, age := range map[string]time.Duration{
		"one second younger": noteFresh - time.Second,
		"exactly 7 days":     noteFresh,
	} {
		now := written.Add(age)
		lines := noteLines(t, home, now)
		// The start block holds the same line.
		if len(lines) != 1 || startNotes(t, home, now) != "Open handoff notes:\n"+lines[0].line {
			t.Errorf("%s: %v", name, lines)
		}
	}
	lines := noteLines(t, home, written.Add(noteFresh))
	if len(lines) != 1 || !strings.Contains(lines[0].line, "from chat c1 (7d): Finish the parser.") {
		t.Fatal(lines)
	}
}

func TestR_pa_59_OpenChatDoesNotShowAnOlderNote(t *testing.T) {
	home := noteFixture(t)
	noteWrite(t)
	if got := noteLines(t, home, written.Add(noteFresh+time.Second)); len(got) != 0 {
		t.Fatal(got)
	}
}
