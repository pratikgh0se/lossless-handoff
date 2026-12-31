package owner

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

const pastedPrompt = HandoffLine + "AB-D2 (project ab).\nGoal: Finish the parser\nNext step: Write the parser tests"

func TestR_pa_4_PastedHandoffPromptIsPastedText(t *testing.T) {
	for name, input := range map[string]string{
		"at the start":            pastedPrompt,
		"in the middle":           "please read this\n" + pastedPrompt + "\nand then stop",
		"after other words":       "do handoff " + pastedPrompt,
		"in a fence":              "look:\n```\n" + pastedPrompt + "\n```",
		"as the args of /pa":      "/pa " + pastedPrompt,
		"do handoff comes behind": pastedPrompt + "\n\ndo handoff",
	} {
		r, ok := Typed("s1", "c1", "p1", input, time.Unix(0, 0))
		if !ok || r.Payload["paste_suspect"] != 1 {
			t.Errorf("%s: %v %v", name, ok, r.Payload)
		}
	}
}

func TestR_pa_4_MentionOfAHandoffIsNotPastedText(t *testing.T) {
	for _, input := range []string{"plot armor handoff", "continue the work from the Plot Armor handoff note"} {
		if _, paste := typed(input); paste {
			t.Errorf("%q is paste", input)
		}
	}
}

func TestR_pa_4_PastedHandoffPromptInAPopupIsPastedText(t *testing.T) {
	const ask = `{"questions":[{"question":"Which?","options":[{"label":"A"},{"label":"B"}]}],"answers":{"Which?":%q}}`
	for answer, want := range map[string]int{pastedPrompt: 1, "see this:\n" + pastedPrompt: 1, "A": 0, "neither, stop": 0} {
		var asked Asked
		if err := json.Unmarshal(fmt.Appendf(nil, ask, answer), &asked); err != nil {
			t.Fatal(err)
		}
		rows := Popup("s1", "c1", "tool1", asked, time.Unix(0, 0))
		if len(rows) != 1 || rows[0].Payload["paste_suspect"] != want {
			t.Errorf("%q: %v", answer, rows)
		}
	}
}
