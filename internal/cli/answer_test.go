package cli

import "testing"

func TestChoiceMatchesOnlyStoredOptions(t *testing.T) {
	flag := []string{"Save", "Do not save"}
	for _, c := range []struct {
		option, choice string
		want           bool
	}{
		{"Save", "Save", true},
		{"save", "Save", true},
		{"Keep both", "Keep both", false},
		{"Use new", "Use new", false},
		{"Save", "Do not save", false},
	} {
		if got := choiceMatches(c.option, c.choice, flag); got != c.want {
			t.Errorf("choiceMatches(%q, %q) = %v, want %v", c.option, c.choice, got, c.want)
		}
	}
}
