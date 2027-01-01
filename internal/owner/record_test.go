package owner

import (
	"encoding/json"
	"fmt"
	"strings"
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

func TestR_pa_182_PastedTextInATypedInputAndAPopup(t *testing.T) {
	other := "CONTINUE the  work\nfrom plot\tarmor\u00a0handoff AB-D2"
	if _, paste := typed("read this: " + other); !paste {
		t.Error("typed: another case and white space")
	}
	long := strings.Repeat("x", pasteSize+1)
	for name, c := range map[string]struct {
		answer, labels string
		multi          bool
		want           int
	}{
		"over 2,000 bytes":      {answer: long, labels: "A", want: 1},
		"2,000 bytes":           {answer: long[1:], labels: "A"},
		"over 30 lines":         {answer: "a" + strings.Repeat("\nb", pasteRows), labels: "A", want: 1},
		"30 lines":              {answer: "a" + strings.Repeat("\nb", pasteRows-1), labels: "A"},
		"the handoff line":      {answer: other, labels: "A", want: 1},
		"a long label":          {answer: long, labels: long},
		"a label with a line":   {answer: other, labels: other},
		"a label and free text": {answer: long + ", zzz", labels: long, multi: true, want: 1},
		"labels only":           {answer: "B, " + long, labels: long, multi: true},
		"labels not known":      {answer: long, want: 1},
	} {
		options := []map[string]string{{"label": "B"}}
		if c.labels != "" {
			options = append(options, map[string]string{"label": c.labels})
		} else {
			options = nil
		}
		data, err := json.Marshal(map[string]any{"questions": []any{map[string]any{"question": "Which?",
			"options": options, "multiSelect": c.multi}}, "answers": map[string]string{"Which?": c.answer}})
		if err != nil {
			t.Fatal(err)
		}
		var asked Asked
		if err := json.Unmarshal(data, &asked); err != nil {
			t.Fatal(err)
		}
		rows := Popup("s1", "c1", "t1", asked, time.Unix(0, 0))
		if len(rows) != 1 || rows[0].Payload["paste_suspect"] != c.want {
			t.Errorf("%s: %v", name, rows)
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
