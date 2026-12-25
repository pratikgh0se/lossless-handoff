package cli

import (
	"strings"
	"testing"
)

// Only a verified quote is shown as the owner's words, also when the quote is cut.
func TestSEC4_10_QuoteLabel(t *testing.T) {
	const own, not, none = `your words: "`, `UNCONFIRMED quote, maybe not yours: "`, `quote: "none"`
	long := strings.Repeat("smoke ", 80)
	for _, c := range []struct {
		quote    string
		verified bool
		label    string
		flagForm string
	}{
		{"run it", true, own + `run it"`, `Your words: "run it"`},
		{"run it", false, not + `run it"`, not + `run it"`},
		{"", false, none, `Quote: "none"`},
		{long, true, own, `Your words: "`},
		{long, false, not, not},
	} {
		p := questionParts{id: "R-D1", name: "r", text: strings.Repeat("release ", 70), why: "why",
			quote: c.quote, verified: c.verified, conflict: &conflict{With: "R-D2", OldText: "old", OldWhy: "was"}}
		for reason, want := range map[string]string{"conflict": c.label, "flag": c.flagForm} {
			text, _, _ := p.build([]string{reason}, "tag")
			if !strings.Contains(text, want) {
				t.Errorf("%s verified=%v: no %q in %s", reason, c.verified, want, text)
			}
			if !c.verified && strings.Contains(strings.ToLower(text), "your words") {
				t.Errorf("%s: an unverified quote as the owner's words: %s", reason, text)
			}
			if c.quote == long && (strings.Contains(text, long) || !strings.Contains(text, `…"`)) {
				t.Errorf("%s: the long quote is not cut inside its marks: %s", reason, text)
			}
		}
	}
}
