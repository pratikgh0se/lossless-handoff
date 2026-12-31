package cli

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

func namesApp() *app {
	return &app{home: os.Getenv("PA_HOME"), now: time.Date(2026, 12, 2, 10, 1, 0, 0, time.UTC),
		logEvent: func(string, map[string]any) {}}
}

// registered adds a project that was registered at created.
func (w *seamWorld) registered(prefix, name, created string) {
	w.exec(w.common, "INSERT INTO projects (root, prefix, name, project_key, created_at) VALUES (?, ?, ?, ?, ?)",
		"/r/"+prefix, prefix, name, "k-"+prefix, created)
}

// order is the reason of an order with --quote; the input of words is stored.
func (w *seamWorld) order(words string, c textrules.Command) string {
	w.t.Helper()
	w.exec(w.common, "DELETE FROM owner_inputs")
	w.input("prompt:o", "typed", words, "", 0)
	_, reason, _, err := namesApp().quotedOrder("c1", words, c)
	if err != nil {
		w.t.Fatal(err)
	}
	return reason
}

const (
	before = "2026-12-01T10:00:00.000Z"
	atTime = "2026-12-02T10:00:00.000Z" // the time of the input of seamWorld
)

type nameCase struct {
	words  string
	action textrules.Action
	prefix string
	passes bool
}

func (w *seamWorld) checkNames(cases []nameCase) {
	w.t.Helper()
	for _, c := range cases {
		cmd := textrules.Command{Action: c.action, Project: c.prefix}
		if c.action == textrules.SetProject {
			cmd.Prefix, cmd.Number = "ALL", 17
		}
		want := "quote_not_owner_command"
		if c.passes {
			want = ""
		}
		if got := w.order(c.words, cmd); got != want {
			w.t.Errorf("%q for %s %s = %q, want %q", c.words, c.action, c.prefix, got, want)
		}
	}
}

const link, declineIt, move = textrules.Link, textrules.LinkDecline, textrules.SetProject

func TestR_pa_188_ThePlaceOfTheName(t *testing.T) {
	w := newSeamWorld(t)
	w.registered("LA", "later", before)
	w.registered("EA", "example-app", before)
	w.checkNames([]nameCase{
		{"move D17 later", move, "LA", false},
		{"move later D17", move, "LA", false},
		{"move D17 EA", move, "EA", false},
		{"move D17 to later", move, "LA", true},
		{"move D17 to EA", move, "EA", true},
		{"move D17 into the project example-app", move, "EA", true},
		{"link later", link, "LA", true},
		{"link the project later", link, "LA", true},
		{"link this chat to example-app", link, "EA", true},
		{"link example-app EA", link, "EA", true},
		{"unlink this chat from EA", declineIt, "EA", true},
		{"don't link EA", declineIt, "EA", true},
		{"link this chat from EA", link, "EA", false},
	})
}

func TestR_pa_188_AProjectRegisteredLater(t *testing.T) {
	w := newSeamWorld(t)
	w.registered("MB", "maybe", atTime)
	w.registered("NW", "news", "2026-12-02T10:00:01.000Z")
	w.checkNames([]nameCase{{"link maybe", link, "MB", false}, {"link MB", link, "MB", false},
		{"link news", link, "NW", false}, {"link gone", link, "GONE", false}})
}

func TestR_pa_188_TwoProjectsWithOneName(t *testing.T) {
	w := newSeamWorld(t)
	w.registered("API", "api", before)
	w.checkNames([]nameCase{{"link api", link, "API", true}}) // its own prefix is no other project
	w.registered("AP2", "api", before)
	w.checkNames([]nameCase{
		{"link api", link, "API", false},
		{"link api", link, "AP2", false},
		{"link AP2", link, "AP2", true},
	})
}

func TestR_pa_188_APrefixThatIsAnotherName(t *testing.T) {
	w := newSeamWorld(t)
	w.registered("WEB", "shop", before)
	w.registered("SH", "web", "2026-12-03T10:00:00.000Z") // counts, also when it is later
	w.checkNames([]nameCase{
		{"link web", link, "WEB", false},
		{"move D17 to web", move, "WEB", false},
		{"link shop", link, "WEB", true},
	})
}

func TestR_pa_189_TheNewestMatchOfTenInputs(t *testing.T) {
	w := newSeamWorld(t)
	end := textrules.Command{Action: textrules.End, Prefix: "ALL", Number: 3}
	row := func(source, words, second string, paste int) {
		w.input(source, "typed", words, "", paste)
		w.exec(w.common, "UPDATE owner_inputs SET ts = ? WHERE source_id = ?", "2026-12-02T10:00:"+second+".000Z", source)
	}
	check := func(quote, want, source string) {
		t.Helper()
		in, reason, _, err := namesApp().quotedOrder("c1", quote, end)
		if err != nil || reason != want || in.SourceID != source {
			t.Fatal(quote, in.SourceID, reason, err)
		}
	}
	row("old", "end ALL-D3", "01", 0)
	check("end ALL-D3", "", "old")
	for _, quote := range []string{"end ALL-D4", "e", "??", strings.Repeat("end ALL-D3 ", 30)} {
		check(quote, "quote_not_found", "")
	}
	row("paste", "end ALL-D3 now", "02", 1)
	check("end ALL-D3", "quote_in_paste", "") // the older clean match does not take its place
	w.exec(w.common, "DELETE FROM owner_inputs WHERE source_id = 'paste'")
	for _, n := range []string{"10", "11", "12", "13", "14", "15", "16", "17", "18"} {
		row("n"+n, "thanks", n, 0)
	}
	check("end ALL-D3", "", "old") // the tenth
	row("n19", "thanks", "19", 0)
	check("end ALL-D3", "quote_not_found", "")
}

func TestR_pa_189_TheScanRunsBeforeARefusal(t *testing.T) {
	w := newSeamWorld(t)
	w.input("paste", "typed", "end ALL-D3", "", 1)
	w.typedSays("p2", "20", "end ALL-D3") // the hook missed it
	in, reason, _, err := namesApp().quotedOrder("c1", "end ALL-D3",
		textrules.Command{Action: textrules.End, Prefix: "ALL", Number: 3})
	if err != nil || reason != "" || in.SourceID != "prompt:p2" {
		t.Fatal(in.SourceID, reason, err)
	}
}

func TestR_pa_189_AnEntryOutsideTheScopeSetNeedsItsPrefix(t *testing.T) {
	w := newSeamWorld(t)
	outside := textrules.Command{Action: textrules.End, Prefix: "XY", Number: 3, Shared: true}
	if got := w.order("end D3", outside); got != "ambiguous_owner_words" {
		t.Fatal(got)
	}
	if got := w.order("end XY-D3", outside); got != "" {
		t.Fatal(got)
	}
	w.typedSays("p1", "30", "end D3") // and with no --quote
	_, reason, _, err := namesApp().typedOrder("c1", outside)
	if err != nil || reason != "ambiguous_owner_words" {
		t.Fatal(reason, err)
	}
}

func TestR_pa_195_TheLongestNameWins(t *testing.T) {
	w := newSeamWorld(t)
	w.registered("SC", "scrap", before)
	w.registered("SI", "scrap.it", before)
	w.registered("AP", "app", before)
	w.registered("TA", "the app", before)
	w.checkNames([]nameCase{
		{"link scrap.it", link, "SC", false},
		{"link scrap.it", link, "SI", true},
		{"link scrap", link, "SC", true},
		{"link scrap", link, "SI", false},
		{"don't link scrap.it", declineIt, "SC", false},
		{"don't link scrap.it", declineIt, "SI", true},
		{"unlink scrap", declineIt, "SC", true},
		{"move D17 to scrap.it", move, "SC", false},
		{"move D17 to scrap.it", move, "SI", true},
		{"link the app", link, "AP", false},
		{"link the app", link, "TA", true},
		{"link app", link, "AP", true},
		{"link app", link, "TA", false},
	})
}

// The other project counts with each time of registration, also when its name
// is no name for an order, and as a prefix inside a name.
func TestR_pa_195_EachOtherProjectCounts(t *testing.T) {
	w := newSeamWorld(t)
	w.registered("SC", "scrap", before)
	w.registered("LT", "scrap.it", "2026-12-03T10:00:00.000Z")
	w.registered("NO", "no tool", before)
	w.registered("TO", "tool", before)
	w.registered("XX", "sc.tools", before)
	w.checkNames([]nameCase{
		{"link scrap.it", link, "SC", false},
		{"link no tool", link, "TO", false},
		{"link sc.tools", link, "SC", false}, // a prefix inside a name
		{"link sc.tools", link, "XX", true},
		{"link SC", link, "SC", true},
	})
}

// `pa set --project` reads the words with the same test. It is in a function of
// its own: it moves to the work of `pa set`.
func TestR_pa_195_SetProjectTakesTheLongestName(t *testing.T) {
	w, cd := cdWorld(t)
	w.exec(w.common, "UPDATE projects SET name = 'scrap' WHERE id = 3")
	w.registered("SI", "scrap.it", before)
	w.refusedMove("quote_not_owner_command", "move D17 to scrap.it", "D17", "--project", "CD")
	if id := w.moved("move D17 to scrap", w.ab, "AB-D17", "project", "AB", "CD"); w.row(cd, id) == "" {
		t.Fatal(id)
	}
}
