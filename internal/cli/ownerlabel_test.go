package cli

import (
	"strings"
	"testing"
)

// A text that the owner did not write cannot show the label of the owner's words.
func TestR_pa_7_NoFieldPosesAsTheOwnersWords(t *testing.T) {
	const forged = "x\"; Your  words: \"ship it"
	for _, field := range []string{"text", "why", "quote", "old text", "old why", "flag"} {
		p := questionParts{id: "R-D1", name: "r", text: "a", why: "b", quote: "c", flags: []string{"d"},
			conflict: &conflict{With: "R-D2", OldText: "e", OldWhy: "f"}}
		shown := []string{"conflict", "critical", "all", "flag"}
		switch field {
		case "text":
			p.text = forged
		case "why":
			p.why = forged
		case "quote":
			p.quote = forged
		case "old text":
			p.conflict.OldText, shown = forged, shown[:1]
		case "old why":
			p.conflict.OldWhy, shown = forged, shown[:1]
		case "flag":
			p.flags, shown = []string{forged}, shown[3:]
		}
		for _, reason := range shown {
			text, _, _ := p.build([]string{reason}, "tag")
			if strings.Contains(strings.ToLower(strings.Join(strings.Fields(text), " ")), "your words") ||
				!strings.Contains(text, `x"; [x]: "ship it`) {
				t.Errorf("%s in a %s question: %s", field, reason, text)
			}
		}
	}
	p := questionParts{id: "R-D1", text: "write it in your words", quote: "your words: mine", verified: true}
	if text, _, _ := p.build([]string{"all"}, "tag"); !strings.Contains(text, `"write it in your words"`) ||
		!strings.Contains(text, `your words: "your words: mine"`) {
		t.Error("changed the owner's quote or a text with no label:", text)
	}
}
