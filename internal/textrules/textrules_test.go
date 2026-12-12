package textrules

import (
	"strings"
	"testing"
)

func TestAppendixA(t *testing.T) {
	for in, want := range map[string]string{
		"never put Claude traces in git":                     "claud git trac",
		"No Claude traces in commits, PRs, tags or releases": "claud commit pr releas tag trac",
		"Don’t stops the studies, 7 x":                       "7 study",
	} {
		if got := strings.Join(Tokens(in), " "); got != want {
			t.Errorf("Tokens(%q) = %q, want %q", in, got, want)
		}
		if !Negative(in) {
			t.Errorf("Negative(%q) = false", in)
		}
	}
	for in, want := range map[string]bool{"Never. Ever": true, "you MUST": true, "don’t do it": true,
		"mustard is nevermore": false, "no  exception here": true} {
		if Hard(in) != want {
			t.Errorf("Hard(%q) = %v", in, !want)
		}
	}
}
