// Package textrules holds the text rules of LLD Appendix A.
package textrules

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
)

func set(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

var stopWords = set(`a an the and or but if then else of to in on at by for with from into onto as is are was were
	be been being it its this that these those there here we you i me my our your he she they them their his her us
	so too very just also only all any each every some more most other such than can could should would will shall
	may might have has had having do does did done doing get got put make made let please ok okay yes go ahead now
	when what which who how why where about up down out over under again one thing things way like want need`)

// negations is list N.
var negations = set(`never not no dont doesnt didnt isnt arent wont cannot cant without stop avoid forbid forbidden
	none nothing nobody nowhere neither nor`)

var hardWords = []string{"never", "always", "must", "hard rule", "no exception", "do not", "don't", "every time"}

// words is A.1 up to the split, without the 1-char tokens that are not digits.
func words(s string) []string {
	r := []rune(owner.Norm(s))
	kept := make([]rune, 0, len(r))
	for i, c := range r {
		if c == '\'' && i > 0 && i+1 < len(r) && unicode.IsLetter(r[i-1]) && unicode.IsLetter(r[i+1]) {
			continue
		}
		kept = append(kept, c)
	}
	split := strings.FieldsFunc(string(kept), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) })
	return slices.DeleteFunc(split, func(w string) bool {
		c, size := utf8.DecodeRuneInString(w)
		return size == len(w) && !unicode.IsDigit(c)
	})
}

// stem is A.4.
func stem(w string) string {
	long := func(s string) bool { return utf8.RuneCountInString(s) >= 3 }
	if s, ok := strings.CutSuffix(w, "ies"); ok {
		w = s + "y"
	} else if long(w) && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
		w = w[:len(w)-1]
	}
	if s, ok := strings.CutSuffix(w, "ing"); ok && long(s) {
		w = s
	} else if s, ok := strings.CutSuffix(w, "ed"); ok && long(s) {
		w = s
	}
	if s, ok := strings.CutSuffix(w, "e"); ok && long(s) {
		w = s
	}
	return w
}

// Tokens are the content tokens of s (A.1), sorted and without repeats.
func Tokens(s string) []string {
	out := []string{}
	for _, w := range words(s) {
		if stopWords[w] {
			continue
		}
		if w = stem(w); !negations[w] {
			out = append(out, w)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Negative is polarity(s) (A.3).
func Negative(s string) bool {
	return slices.ContainsFunc(words(s), func(w string) bool { return negations[w] })
}

// wordAt is where has_word of the Terms table finds item in s, or -1. Both are
// normalised already.
func wordAt(s, item string) int {
	inWord := func(b byte) bool { return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' }
	for from := 0; ; {
		i := strings.Index(s[from:], item)
		if i < 0 {
			return -1
		}
		start := from + i
		end := start + len(item)
		if (start == 0 || !inWord(s[start-1])) && (end == len(s) || !inWord(s[end])) {
			return start
		}
		from = start + 1
	}
}

// HasWord is has_word of the Terms table.
func HasWord(s, item string) bool { return wordAt(owner.Norm(s), owner.Norm(item)) >= 0 }

// Hard reports a hard word (A.2) in s.
func Hard(s string) bool {
	return slices.ContainsFunc(hardWords, func(w string) bool { return HasWord(s, w) })
}

// Jaccard is A.5 for two sets of content tokens.
func Jaccard(a, b []string) float64 {
	union := map[string]bool{}
	for _, t := range a {
		union[t] = true
	}
	shared := 0
	for _, t := range b {
		if union[t] {
			shared++
		}
		union[t] = true
	}
	if len(union) == 0 {
		return 0
	}
	return float64(shared) / float64(len(union))
}

// plain is the form of V5: norm(s) with only letters, digits and spaces.
func plain(s string) string {
	s = strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) || unicode.IsDigit(c) || c == ' ' {
			return c
		}
		return -1
	}, owner.Norm(s))
	return strings.Join(strings.Fields(s), " ")
}

// Duplicate is the test of V5 (4.7) for two texts and their content tokens.
func Duplicate(a string, aTokens []string, b string, bTokens []string) bool {
	p := plain(a)
	return p != "" && p == plain(b) || Jaccard(aTokens, bTokens) >= 0.80
}

// split parts tokens into number tokens and the rest.
func split(tokens []string) (numbers, rest []string) {
	for _, t := range tokens {
		if strings.IndexFunc(t, func(c rune) bool { return !unicode.IsDigit(c) }) < 0 {
			numbers = append(numbers, t)
		} else {
			rest = append(rest, t)
		}
	}
	return numbers, rest
}

// Contradiction is the detected test of V6 (4.6): the reason "polarity" or
// "numbers", or "". Both token lists are sorted.
func Contradiction(a []string, aNeg bool, b []string, bNeg bool) string {
	if Jaccard(a, b) < 0.30 {
		return ""
	}
	if aNeg != bNeg {
		return "polarity"
	}
	an, ar := split(a)
	bn, br := split(b)
	if len(an) > 0 && len(bn) > 0 && !slices.Equal(an, bn) && Jaccard(ar, br) >= 0.50 {
		return "numbers"
	}
	return ""
}
