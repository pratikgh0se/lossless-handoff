package textrules

import (
	"strings"
	"testing"
)

type quoteCase struct {
	words  string
	cmd    Command
	reason string // "" passes
}

func entry(a Action, prefix string, n int64) Command {
	return Command{Action: a, Prefix: prefix, Number: n}
}

func shared(a Action, prefix string, n int64) Command {
	return Command{Action: a, Prefix: prefix, Number: n, Shared: true}
}

var app = []string{"example-app", "EA"}

func checkQuotes(t *testing.T, cases []quoteCase) {
	t.Helper()
	for _, c := range cases {
		reason, say := Quote(c.words, c.cmd)
		if reason != c.reason {
			t.Errorf("Quote(%q, %s) = %q, want %q", c.words, c.cmd.Action, reason, c.reason)
		}
		typed := c.reason == "owner_question" || c.reason == "owner_words_too_long"
		if typed != (say == "type the command first, for example `end D17`") || !typed && say != "" {
			t.Errorf("Quote(%q, %s) says %q", c.words, c.cmd.Action, say)
		}
	}
}

// The "Required test cases" of 11.1, with the words of the design.
func TestR_pa_17_RequiredCases(t *testing.T) {
	link := Command{Action: Link, Named: app}
	decline := Command{Action: LinkDecline, Named: app}
	checkQuotes(t, []quoteCase{
		{"do not end D17", entry(End, "LH", 17), ambiguous},
		{"no link example-app", link, notCommand},
		{"no link example-app", decline, ""},
		{"don't save D31", entry(Confirm, "LH", 31), notCommand},
		{"don't save D31", entry(Reject, "LH", 31), ""},
		{"end CC-D17", entry(End, "LH", 17), notCommand},
		{"D42 is not critical", entry(SetCritical, "LH", 42), ambiguous},
		{"make D42 normal instead of critical", entry(SetNormal, "LH", 42), notCommand},
		{"make D42 normal instead of critical", entry(SetCritical, "LH", 42), notCommand},
		{"ok, end D17", entry(End, "LH", 17), ""},
		{"check the token", entry(Confirm, "LH", 17), notCommand},
		{"keep ALL-D42 for this project only", entry(SetScopeProject, "ALL", 42), ""},
		{"make D42 critical", entry(SetCritical, "LH", 42), ""},
		{"end D17", shared(End, "LH", 17), ambiguous},
		{"end D17", shared(End, "ALL", 17), ambiguous},
	})
	if found, _ := matchActions("check the token"); len(found) != 0 {
		t.Errorf("check the token matches %v", found)
	}
}

func TestR_pa_17_NoOrderFromQuestionOrLateWords(t *testing.T) {
	cmd := entry(End, "LH", 17)
	checkQuotes(t, []quoteCase{
		{"can you end D17?", cmd, "owner_question"},
		{"end D17 " + strings.Repeat("x ", 39), cmd, tooLong},
		{"a b c d e f g end D17", cmd, tooLong},
		{"a b c d e f g h end it D17", cmd, tooLong},
	})
}

func TestR_pa_90_ActionMustBeTheCommands(t *testing.T) {
	checkQuotes(t, []quoteCase{
		{"archive D17", entry(End, "LH", 17), ""},
		{"Drop D17.", entry(End, "LH", 17), ""},
		{"bring back D17", entry(Restore, "LH", 17), ""},
		{"restore D17", entry(End, "LH", 17), notCommand},
		{"D17 please", entry(End, "LH", 17), notCommand},
		{"ending D17", entry(End, "LH", 17), notCommand},
		{"everywhere D17", entry(SetScopeAll, "LH", 17), ""},
		{"D17 is important", entry(SetImportant, "LH", 17), ""},
		{"D17 is done", entry(HandoffDone, "LH", 17), ""},
		{"move D17 to example-app", Command{Action: SetProject, Prefix: "LH", Number: 17, Named: app}, ""},
		{"move D17 to EA", Command{Action: SetProject, Prefix: "LH", Number: 17, Named: app}, ""},
		{"move D17", Command{Action: SetProject, Prefix: "LH", Number: 17, Named: app}, notCommand},
		{"link other-app", Command{Action: Link, Named: app}, notCommand},
		{"link EA", Command{Action: Link, Named: app}, ""},
		{"don’t link example-app", Command{Action: LinkDecline, Named: app}, ""},
		{"unlink example-app", Command{Action: LinkDecline, Named: app}, ""},
		{"do not save D31", entry(Reject, "LH", 31), ""},
	})
}

func TestR_pa_90_YesAndOkCountOnlyAlone(t *testing.T) {
	cmd := entry(Confirm, "LH", 17)
	checkQuotes(t, []quoteCase{
		{"yes D17", cmd, ""},
		{"OK 17", cmd, ""},
		{"okay, D17", cmd, ""},
		{"ok, confirm D17", cmd, ""},
		{"yes, end D17", cmd, notCommand},
		{"ok, restore D17", entry(Restore, "LH", 17), ""},
		{"ok, don't save D17", entry(Reject, "LH", 17), ""},
	})
}

func TestR_pa_90_ListNWordLeft(t *testing.T) {
	checkQuotes(t, []quoteCase{
		{"confirm D17 without tests", entry(Confirm, "LH", 17), ambiguous},
		{"never end D17", entry(End, "LH", 17), ambiguous},
		{"don't move D17 to EA", Command{Action: SetProject, Prefix: "LH", Number: 17, Named: app}, notCommand},
		{"never link EA", Command{Action: Link, Named: app}, ambiguous},
		{"reject D17, not needed", entry(Reject, "LH", 17), ""},
		{"no link EA, never", Command{Action: LinkDecline, Named: app}, ""},
	})
}

func TestR_pa_91_PrefixAndBareNumber(t *testing.T) {
	cmd := entry(End, "LH", 17)
	checkQuotes(t, []quoteCase{
		{"end LH-D17", cmd, ""},
		{"LH-D17: end it", cmd, ""},
		{"D17: end it", cmd, ""},
		{"end CC-D17 and LH-D17", cmd, notCommand},
		{"end 17", cmd, ""},
		{"end: 17, thanks", cmd, ""},
		{"17 end", cmd, notCommand},
		{"end entry 17", cmd, notCommand},
		{"end #17", cmd, notCommand},
		{"end 17th", cmd, notCommand},
		{"end 17.5", cmd, notCommand},
		{"end 17:30", cmd, notCommand},
		{"end 17,000 rows", cmd, notCommand},
		{"end 17.", cmd, ""},
		{"end (17), thanks", cmd, ""},
		{"end D170", cmd, notCommand},
		{"end D117", cmd, notCommand},
		{"end it", cmd, notCommand},
		{"ok 17", cmd, notCommand},
	})
}

func TestR_pa_91_NumberInTwoFiles(t *testing.T) {
	cmd := shared(End, "LH", 17)
	checkQuotes(t, []quoteCase{
		{"end LH-D17", cmd, ""},
		{"end 17", cmd, ambiguous},
		{"end D17 in LH", cmd, ambiguous},
		{"end ALL-D17", cmd, notCommand},
		{"end it", cmd, notCommand},
	})
}

func TestR_pa_92_Question(t *testing.T) {
	cmd := entry(End, "LH", 17)
	checkQuotes(t, []quoteCase{
		{"end D17?", cmd, "owner_question"},
		{"end D17？", cmd, "owner_question"},
		{"why? end D17", cmd, "owner_question"},
	})
}

func TestR_pa_92_Length(t *testing.T) {
	cmd := entry(End, "LH", 17)
	checkQuotes(t, []quoteCase{
		{"end D17" + strings.Repeat(" x", 38), cmd, ""},
		{"end D17" + strings.Repeat(" x", 39), cmd, tooLong},
		{"a b c d e f end D17", cmd, ""},
		{"a b c d e f g end D17", cmd, tooLong},
		{"D17 b c d e f g end", cmd, ""},
		{"D17 b c d e f g h end", cmd, tooLong},
		{"end b c d e f g D17", cmd, ""},
		{"end b c d e f g h D17", cmd, tooLong},
		{"a\u00a0b c d e f g end D17", cmd, tooLong},
		{"a b c d e f g h link EA", Command{Action: Link, Named: app}, tooLong},
	})
}
