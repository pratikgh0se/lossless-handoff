package cli

import (
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
)

func TestR_pa_4_PastedHandoffPromptPrintsNoReminder(t *testing.T) {
	a := app{home: noteFixture(t)}
	pasted := owner.HandoffLine + "AB-D2 (project ab).\nGoal: Finish the parser"
	for input, reminded := range map[string]bool{
		pasted:                        false,
		"read this\n" + pasted:        false,
		"do handoff " + pasted:        false,
		pasted + "\ndo handoff":       false,
		"/pa handoff " + pasted:       false,
		"plot armor handoff":          true,
		"what is plot armor handoff?": true,
	} {
		head, err := a.promptHead(&startBlock{}, input, "c1", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(head) == 1 && head[0].text == handoffReminder; got != reminded || len(head) > 1 {
			t.Errorf("%q: %v", input, head)
		}
	}
}

func TestR_pa_182_TheHandoffLineInAnyCaseBringsNoReminder(t *testing.T) {
	a := app{home: noteFixture(t)}
	input := "do handoff CONTINUE the  work\nfrom plot armor\u00a0Handoff AB-D2"
	head, err := a.promptHead(&startBlock{}, input, "c1", nil, nil)
	if err != nil || len(head) != 0 {
		t.Fatal(head, err)
	}
}

func TestR_pa_4_AHandoffPromptStartsWithTheLineOfThePasteTest(t *testing.T) {
	if got := (note{title: "Finish the parser"}).prompt("AB-D2", "ab"); !strings.HasPrefix(got, owner.HandoffLine) {
		t.Error(got)
	}
}
