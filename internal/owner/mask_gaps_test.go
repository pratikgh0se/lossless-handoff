package owner

// mask-gaps: the two gaps of the secret mask that B.1a closes. Each secret is
// joined from pieces.

import (
	"strings"
	"testing"
	"time"
)

func TestMaskGaps(t *testing.T) {
	aws := "AK" + "IA" + "ABCDEFGHIJKLMNOP"
	pw := "S3cr" + "etpw1x"
	long := strings.Repeat("a1", 99)
	for _, c := range []struct{ in, want string }{
		// A key or a word row after a written escape.
		{`x\n` + aws + ` z`, `x\n[REDACTED:aws] z`},
		{`x\\t` + aws, `x\\t[REDACTED:aws]`},
		{`a` + aws + `\n` + aws, `a` + aws + `\n[REDACTED:aws]`},
		{`x\N` + aws, `x\N` + aws},
		{`x\ncurl -u bob:` + pw, `x\ncurl -u bob:[REDACTED:cli]`},
		{`x\nmysql -p` + pw, `x\nmysql -p[REDACTED:cli]`},
		{`x\nauthorization: bearer ` + pw, `x\nauthorization: bearer [REDACTED:secret]`},
		{`x\fpassword is ` + pw, `x\fpassword is [REDACTED:secret]`},
		{`x\ncookie: sid=abc12345\nnext words`, `x\ncookie: [REDACTED:cookie]\nnext words`},
		{`x\nset-cookie: sid=abc12345\nnext`, `x\nset-cookie: [REDACTED:cookie]`},
		// Rule 1.
		{`password = "hun\"ter2!x" z`, `password = "[REDACTED:secret]" z`},
		{`token='hun\'ter2!x' z`, `token='[REDACTED:secret]' z`},
		{`token="{{abcdef\"}}"`, `token="[REDACTED:secret]"}}"`},
		{`token="abc\"de" z`, `token="abc\"de" z`},
		// Rules 2 and 3.
		{`password=hun'ter2!x"y z`, `password=[REDACTED:secret] z`},
		{`password=abc'defg1 z`, `password=[REDACTED:secret] z`},
		{`password=hu'nter2!x z`, `password=hu'nter2!x z`},
		{`password is hun'ter2xyz z`, `password is [REDACTED:secret] z`},
		{`password is ` + long + `'x z`, `password is [REDACTED:secret] z`},
		{`password is ` + long + `'xyz z`, `password is [REDACTED:secret]'xyz z`},
		{`token=func(a'b12345) z`, `token=func(a'b12345) z`},
		{`token=abc'def(x) z`, `token=abc'def(x) z`},
		{`token={{abc'defg1"h}} z`, `token={{abc'defg1"h}} z`},
		{`token=notes.md's token=` + pw, `token=notes.md's token=[REDACTED:secret]`},
		{`password: shouldn't`, `password: shouldn't`},
	} {
		if got := Mask(c.in); got != c.want {
			t.Errorf("Mask(%q)\n got  %q\n want %q", c.in, got, c.want)
		}
	}
}

// Each case fails with one wrong change of the second search.
func TestMaskGapsEdges(t *testing.T) {
	pw := "S3cr" + "etpw1x"
	// A scheme of 21 chars: with the letter of the escape it is too long for \b.
	url := strings.Repeat("h", 21) + "://bob:"
	// 3 units, then 197: the limit of rule 1.
	full := `ab1\"` + strings.Repeat("c", 197)
	for _, c := range []struct{ in, want string }{
		{`x\n` + url + pw + `@host`, `x\n` + url + `[REDACTED:url]@host`},
		{`token="abcdef1!\"` + strings.Repeat("c", 191) + `" z`, `token="[REDACTED:secret]" z`},
		{`token="abcdefg1!\"` + full + `" z`, `token="[REDACTED:secret]"` + full + `" z`},
		{"token=\"abcdef1!\\\"\nnext\" z", "token=\"[REDACTED:secret]\"\nnext\" z"},
		{`password=abcdef1.'x z`, `password=[REDACTED:secret]'x z`},
		{`password=abcdef12'.x z`, `password=[REDACTED:secret]'.x z`},
		{`password is passwd is hun'ter2xyz z`, `password is passwd is [REDACTED:secret] z`},
	} {
		if got := Mask(c.in); got != c.want {
			t.Errorf("Mask(%q)\n got  %q\n want %q", c.in, got, c.want)
		}
	}
}

// A replacement in additions that finds no text changes nothing and says nothing.
func TestMaskGapsAdditions(t *testing.T) {
	for i, p := range secrets {
		q, re := additions[i], p.re.String()
		none := p.kind == "pem" || strings.Contains(re, `hooks\.slack`)
		switch {
		case none != (q.re == nil):
			t.Errorf("row %d %s: has an addition: %v", i, p.kind, q.re != nil)
		case q.re != nil && !q.escaped && q.re.String() == re:
			t.Errorf("row %d %s: the addition is the row itself", i, p.kind)
		}
	}
}

// Each search stays in line with the length of the text.
func TestMaskGapsTime(t *testing.T) {
	var forms []string
	for _, p := range []string{`token=fn(a'`, `token=ab1'`, `token={{a'`, `token=f'n(ab'`, `password=abc'x `, `password is ab1'`,
		`password is ab1'cd `, `token="a\"`, `token='a\'`, `token="\`, `token="ab\" `, `token=abc'`, `password=a1"b2'`,
		`token=abc'x(`} {
		forms = append(forms, p, p+"|}} S3cr"+"etpw1x")
	}
	for _, f := range f47Forms {
		forms = append(forms, `\n`+f.start+"|"+f.tail, `\n`+f.key, f.start+`\t|`+f.tail)
	}
	for _, form := range forms {
		piece, post, _ := strings.Cut(form, "|")
		s := strings.Repeat(piece, (200<<10)/len(piece)+1) + post
		t0 := time.Now()
		findSecrets(s)
		if d := time.Since(t0); d > f47Limit {
			t.Errorf("%q: %v", form, d)
		}
	}
}

// The two new forms: a key after a written line break, a quote mark in a password.
var gapForms = []struct{ text, secret, kind string }{
	{`x\n` + "AK" + "IA" + "ABCDEFGHIJKLMNOP", "AK" + "IA" + "ABCDEFGHIJKLMNOP", "aws"},
	{`password = hun'` + "ter2xyz", `hun'` + "ter2xyz", "secret"},
}

// SEC4_2: cleaned text, as it is stored, holds the mark and not the secret,
// also when the text has a real line break before the secret.
func TestSEC4_2_CleanMasksTheGaps(t *testing.T) {
	for _, c := range gapForms {
		got := Clean("use this:\n" + c.text + "\nthanks")
		if !strings.Contains(got, "[REDACTED:"+c.kind+"]") || strings.Contains(got, c.secret) {
			t.Errorf("Clean of %q: %q", c.text, got)
		}
	}
}

// V4: the scan of pa save names the kind of each new form, so the save is refused.
func TestV4_SecretKindOfTheGaps(t *testing.T) {
	for _, c := range gapForms {
		if got := SecretKind("use " + c.text + " now"); got != c.kind {
			t.Errorf("SecretKind of %q: %q, want %q", c.text, got, c.kind)
		}
	}
	for _, plain := range []string{`token=notes.md's`, `password: shouldn't`, `a\nplain line`} {
		if got := SecretKind(plain); got != "" {
			t.Errorf("SecretKind of the plain text %q: %q", plain, got)
		}
	}
}

// I6: a scan of masked text finds nothing: a mark is not a secret.
func TestI6_MaskedGapsHoldNoSecret(t *testing.T) {
	for _, c := range gapForms {
		once := Mask(c.text)
		if once == c.text {
			t.Errorf("%q is not masked", c.text)
		}
		if got := SecretKind(once); got != "" || Mask(once) != once {
			t.Errorf("%q: the second scan finds %q", once, got)
		}
	}
}
