package textrules

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
)

var (
	accept = []string{"yes", "ok", "okay", "confirm", "approve", "accept", "save"}
	reject = []string{"no", "don't", "do not save", "don't save", "reject", "discard"}
	only   = []string{"only this project", "this project only", "project only"}
)

// optionWords are the words of each option besides its label (4.11). Labels are
// unique over the question types.
var optionWords = map[string][]string{
	"Save as critical": accept, "Save for all projects": accept, "All projects, critical": accept, "Save": accept,
	"Save as important": {"important"}, "All projects, important": {"important"},
	"Only this project": only, "Only this project, critical": only,
	"Do not save": reject, "Keep as it is": {"no", "keep", "keep it", "leave it"},
	"Use new": {"use new", "new one"}, "Keep old": {"keep old", "old one"}, "Keep both": {"keep both", "both"},
}

// negative options may keep a negation in the owner's words (4.11 step 7d).
var negative = []string{"Do not save", "Keep as it is", "Do not link", "Do not proceed", "Not now"}

var punctuation = strings.NewReplacer(",", " ", ".", " ", ";", " ", ":", " ", "!", " ", "?", " ",
	`"`, " ", "(", " ", ")", " ")

func prepare(s string) string {
	return strings.Join(strings.Fields(punctuation.Replace(owner.Norm(s))), " ")
}

// Choose is choose() of 4.11 step 7: the one option that words name, or "".
// named reports that the number n is the first token after a matched phrase
// (step 6).
func Choose(words string, options []string, n int64) (option string, named bool) {
	w := prepare(words)
	for _, o := range options {
		if w == prepare(o) {
			return o, false
		}
	}
	type phrase struct{ text, option string }
	var phrases []phrase
	for _, o := range options {
		for _, p := range append([]string{o}, optionWords[o]...) {
			phrases = append(phrases, phrase{prepare(p), o})
		}
	}
	slices.SortStableFunc(phrases, func(a, b phrase) int { return cmp.Compare(len(b.text), len(a.text)) })
	found := map[string]bool{}
	for _, p := range phrases {
		for i := wordAt(w, p.text); i >= 0; i = wordAt(w, p.text) {
			after := strings.Fields(w[i+len(p.text):])
			named = named || len(after) > 0 && after[0] == strconv.FormatInt(n, 10)
			found[p.option] = true
			w = w[:i] + "|" + w[i+len(p.text):] // no phrase matches across a deletion
			option = p.option
		}
	}
	if len(found) != 1 || !slices.Contains(negative, option) && Negative(w) {
		return "", named
	}
	return option, named
}
