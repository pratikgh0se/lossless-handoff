package textrules

import (
	"strings"
	"testing"
	"time"
)

func TestR_pa_184_InsideTheNameDoesNotCount(t *testing.T) {
	app17, drop := []string{"17 app", "A17"}, []string{"drop box", "DB"}
	save, move := []string{"save app", "SA"}, []string{"move fast", "MF"}
	checkQuotes(t, []quoteCase{
		{"move 17 app", project(SetProject, app17...), notCommand},
		{"move D17 to 17 app", project(SetProject, app17...), ""},
		{"move 17 to 17 app", project(SetProject, app17...), ""},       // the first "17" is outside the name
		{"move 17, 17 app", project(SetProject, app17...), notCommand}, // no "to" before the name
		{"link drop box", project(Link, drop...), ""},
		{"link save app", project(Link, save...), ""},
		{"move fast D17", project(SetProject, move...), notCommand},
		{"move D17 to move fast", project(SetProject, move...), ""},
		// A part of the match outside the name counts in full.
		{"link projects all", project(Link, "projects all", "PA"), ""},
		{"link all projects app", project(Link, "projects app", "PA"), notCommand},
	})
}

func TestR_pa_184_NameThatDoesNotCount(t *testing.T) {
	checkQuotes(t, []quoteCase{
		{"not unlink", project(LinkDecline, "not", "NOT"), notCommand},
		{"do not link", project(Link, "do not", "DN"), notCommand},
		{"i never link", project(Link, "i never", "never"), notCommand},
		{"link no-more-bugs", project(Link, "no-more-bugs", "NMB"), notCommand},
		{"link NMB", project(Link, "no-more-bugs", "NMB"), ""},
		{"link discard pile", project(Link, "discard pile"), notCommand},
		{"link reject box", project(Link, "reject box"), notCommand},
		{"link end", project(Link, "end", "END"), notCommand},
		{"link drop", project(Link, "drop"), notCommand},
		{"link 17", project(Link, "17"), notCommand},
		{"link D17 LH-D2", project(Link, "D17 LH-D2"), notCommand},
		{"link all projects", project(Link, "all projects"), notCommand},
		{"link the task", project(Link, "the task"), notCommand},
		{"link handoff note", project(Link, "handoff note"), notCommand},
		{"move D17 to drop", project(SetProject, "drop", "DROP"), notCommand},
		{"link-checker", project(Link, "link-checker"), notCommand}, // no second "link"
		{"link link-checker", project(Link, "link-checker"), ""},
		{"link drop-box", project(Link, "drop-box"), ""},
		{"link 17 app", project(Link, "17 app"), ""},
	})
}

func TestR_pa_184_TooManyBytes(t *testing.T) {
	cmd := entry(End, "LH", 17)
	checkQuotes(t, []quoteCase{
		{"end D17" + strings.Repeat(" ", maxBytes-7), cmd, ""},
		{"end D17" + strings.Repeat(" ", maxBytes-6), cmd, tooLong},
		{"end D17?" + strings.Repeat(" ", maxBytes), cmd, tooLong},
	})
}

// Hostile text of 2,000 bytes in few words: many matches of names and phrases.
func TestR_pa_184_HostileWordsAreFast(t *testing.T) {
	start := time.Now()
	for _, unit := range []string{"a.", "end,", "17 app.", "|", "d17-"} {
		words := "link " + strings.Repeat(unit, (maxBytes-5)/len(unit))
		Quote(words, project(Link, "a", "a.a.a.a.a", "17 app"))
		Quote(words, project(SetProject, strings.Repeat("a.", 200), "end"))
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatal(d)
	}
}
