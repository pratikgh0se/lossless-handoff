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
		want := ""
		switch {
		case c.reason == "owner_question" || c.reason == tooLong:
			want = "type the command first, for example `end D17`"
		case c.reason == ambiguous && !c.cmd.Shared: // not the number in two files
			want = "type the command alone, for example `end D17`"
		}
		if say != want {
			t.Errorf("Quote(%q, %s) says %q, want %q", c.words, c.cmd.Action, say, want)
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
	if found, _ := matchActions("check the token", nil); len(found) != 0 {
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
		{"D17 is important", entry(SetImportant, "LH", 17), ambiguous},
		{"D17 is done", entry(HandoffDone, "LH", 17), ambiguous},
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
		{"OK 17", cmd, ambiguous},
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
		{"reject D17, not needed", entry(Reject, "LH", 17), ambiguous},
		{"no link EA, never", Command{Action: LinkDecline, Named: app}, ambiguous},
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
		{"end D17" + strings.Repeat(" x", 38), cmd, ambiguous},
		{"end D17" + strings.Repeat(" x", 39), cmd, tooLong},
		{"a b c d e f end D17", cmd, ambiguous},
		{"a b c d e f g end D17", cmd, tooLong},
		{"D17 b c d e f g end", cmd, ambiguous},
		{"D17 b c d e f g h end", cmd, tooLong},
		{"end b c d e f g D17", cmd, ambiguous},
		{"end b c d e f g h D17", cmd, tooLong},
		{"a\u00a0b c d e f g end D17", cmd, tooLong},
		{"a b c d e f g h link EA", Command{Action: Link, Named: app}, tooLong},
	})
}

func project(a Action, named ...string) Command {
	return Command{Action: a, Prefix: "LH", Number: 17, Named: named}
}

// The required test cases of 11.1 for test 3b.
func TestR_pa_180_RequiredCases(t *testing.T) {
	end, reject := entry(End, "LH", 17), entry(Reject, "LH", 17)
	confirm := entry(Confirm, "LH", 17)
	checkQuotes(t, []quoteCase{
		{"please end D17 now", end, ""},
		{"Please end D17.", end, ""},
		{"LH-D17: end it", end, ""},
		{"end D17 D17", end, ""},
		{"no, don't save D31", entry(Reject, "LH", 31), ""},
		{"no, D17", reject, ambiguous},
		{"is D17 done", entry(HandoffDone, "LH", 17), ambiguous},
		{"yes, save D31", entry(Confirm, "LH", 31), ""},
		{"don't touch D17", reject, ambiguous},
		{"no, D17 is right", reject, ambiguous},
		{"no, keep D17", reject, ambiguous},
		{"don't reject D17", reject, ambiguous},
		{"end D18, keep D17", end, ambiguous},
		{"end D17 and D18", end, ambiguous},
		{"maybe end D17", end, ambiguous},
		{"we shouldn't end D17", end, ambiguous},
		{"end everything except D17", end, ambiguous},
		{"ok, 17 tests pass now", confirm, ambiguous},
		{"yes 17", confirm, ambiguous},
		{"drop 17 rows", end, ambiguous},
	})
}

// The table of ADR-0021 and the other forms that it names.
func TestR_pa_180_AdrCases(t *testing.T) {
	end := entry(End, "LH", 17)
	checkQuotes(t, []quoteCase{
		{"end D17, it duplicates D12", end, ambiguous},
		{"just end D17", end, ambiguous},
		{"end D17 - now", end, ambiguous},
		{"end D17 |", end, ambiguous},
		{"end D17th", end, ambiguous},
		{"end D17.5", end, ambiguous},
		{"end D17 17", end, ambiguous},
		{"D42 is critical", entry(SetCritical, "LH", 42), ambiguous},
		{"ok, D17", entry(Confirm, "LH", 17), ""},
		{"the end. now D17", end, ""},
	})
}

// Each command takes the words of each command and its own words, no others.
func TestR_pa_180_ShortList(t *testing.T) {
	const each = "yes ok okay please now thanks the entry rule decision task it"
	const setting = "set make mark to as"
	commands := []struct {
		order string
		cmd   Command
		more  string // the words of this command only
	}{
		{"end D17", entry(End, "LH", 17), ""},
		{"restore D17", entry(Restore, "LH", 17), ""},
		{"confirm D17", entry(Confirm, "LH", 17), ""},
		{"reject D17", entry(Reject, "LH", 17), ""},
		{"critical D17", entry(SetCritical, "LH", 17), setting},
		{"important D17", entry(SetImportant, "LH", 17), setting},
		{"normal D17", entry(SetNormal, "LH", 17), setting},
		{"everywhere D17", entry(SetScopeAll, "LH", 17), setting + " for"},
		{"project only D17", entry(SetScopeProject, "LH", 17), setting + " keep for"},
		{"move D17 to EA", project(SetProject, app...), setting + " into project"},
		{"link EA", project(Link, app...), "this chat to project"},
		{"unlink EA", project(LinkDecline, app...), "this chat to project from"},
		{"done D17", entry(HandoffDone, "LH", 17), "handoff note mark as"},
	}
	all := "set make mark to as for keep into project this chat from handoff note maybe 18"
	for _, c := range commands {
		for _, w := range strings.Fields(each + " " + c.more) {
			checkQuotes(t, []quoteCase{{c.order + " " + w, c.cmd, ""}})
		}
		for _, w := range strings.Fields(all) {
			if !strings.Contains(" "+c.more+" ", " "+w+" ") {
				checkQuotes(t, []quoteCase{{c.order + " " + w, c.cmd, ambiguous}})
			}
		}
	}
}

func TestR_pa_180_RejectPhrases(t *testing.T) {
	cmd := entry(Reject, "LH", 17)
	checkQuotes(t, []quoteCase{
		{"reject D17", cmd, ""},
		{"discard D17", cmd, ""},
		{"do not save D17", cmd, ""},
		{"don’t save D17", cmd, ""},
		{"no no, reject D17, no", cmd, ""},
		{"no D17", cmd, ambiguous},
		{"don't D17", cmd, ambiguous},
		{"reject D17 don't", cmd, ambiguous},
		{"don't, don't save D17", cmd, ambiguous},
		{"reject reject D17", cmd, ambiguous},
		{"reject D17, discard it", cmd, ambiguous},
	})
}

func TestR_pa_180_DeclineOnePhrase(t *testing.T) {
	cmd := project(LinkDecline, app...)
	checkQuotes(t, []quoteCase{
		{"do not link this chat to example-app", cmd, ""},
		{"don't link EA", cmd, ""},
		{"unlink from example-app, please", cmd, ""},
		{"no link EA, unlink", cmd, ambiguous},
		{"unlink unlink EA", cmd, ambiguous},
	})
}

func TestR_pa_180_BareNumberWithYes(t *testing.T) {
	cmd := entry(Confirm, "LH", 17)
	checkQuotes(t, []quoteCase{
		{"ok 17", cmd, ambiguous},
		{"okay, 17", cmd, ambiguous},
		{"yes D17, ok 17", cmd, ambiguous},
		{"yes LH-D17", cmd, ""},
		{"confirm 17", cmd, ""},
		{"yes, save 17", cmd, ""},
	})
}

func TestR_pa_180_ProjectNames(t *testing.T) {
	long := []string{"My  Big App", "MBA"}
	marked := []string{"c++ (tools).", "CT"}
	move := []string{"move fast", "MF"}
	box := []string{"unlink box", "UB"}
	checkQuotes(t, []quoteCase{
		{"link my big app", project(Link, long...), ""},
		{"move D17 to the My Big App project", project(SetProject, long...), ""},
		{"link MBA, my big app", project(Link, long...), ""},
		{"link my big app too", project(Link, long...), ambiguous},
		{"link big my big app", project(Link, long...), notCommand}, // "big" is before the name
		{"link c++ (tools)", project(Link, marked...), ""},
		{"move D17 to move fast", project(SetProject, move...), ""},
		{"move fast D17", project(SetProject, move...), notCommand},
		{"unlink unlink box", project(LinkDecline, box...), notCommand}, // a name with "unlink" is none
		{"unlink UB", project(LinkDecline, box...), ""},
		{"end D17 EA", Command{Action: End, Prefix: "LH", Number: 17, Named: app}, ambiguous},
	})
}

// A name or a prefix that norm leaves empty names nothing and stops nothing.
func TestR_pa_180_EmptyName(t *testing.T) {
	checkQuotes(t, []quoteCase{
		{"link", project(Link, "...", " "), notCommand},
		{"link EA", project(Link, "?!", "EA"), ""},
		{"move D17 to EA", project(SetProject, "", "EA"), ""},
		{"unlink EA now", project(LinkDecline, ".", "EA"), ""},
	})
}

// A match inside a longer match of another project is no name (11.1, ADR-0025).
func TestR_pa_195_TheLongestNameWins(t *testing.T) {
	of := func(a Action, own, other string) Command {
		c := Command{Action: a, Project: own, Named: []string{own}, Others: []string{other}}
		if a == SetProject {
			c.Prefix, c.Number = "ALL", 17
		}
		return c
	}
	checkQuotes(t, []quoteCase{
		{"link scrap.it", of(Link, "scrap", "scrap.it"), notCommand},
		{"link scrap.it", of(Link, "scrap.it", "scrap"), ""},
		{"link scrap", of(Link, "scrap", "scrap.it"), ""},
		{"don't link scrap.it", of(LinkDecline, "scrap", "scrap.it"), notCommand},
		{"move D17 to scrap.it", of(SetProject, "scrap", "scrap.it"), notCommand},
		{"link the app", of(Link, "app", "the app"), notCommand},
		{"link the app", of(Link, "the app", "app"), ""},
		{"link app", of(Link, "app", "the app"), ""},
		{"link app", of(Link, "the app", "app"), notCommand},
		// The dropped match counts in full for the rest test.
		{"link scrap scrap.it", of(Link, "scrap", "scrap.it"), ambiguous},
	})
}
