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

// Each search stays in line with the length of the text.
func TestMaskGapsTime(t *testing.T) {
	var forms []string
	for _, p := range []string{`token=fn(a'`, `token=ab1'`, `token={{a'`, `token=f'n(ab'`, `password=abc'x `, `password is ab1'`,
		`password is ab1'cd `, `token="a\"`, `token='a\'`, `token="\`, `token="ab\" `, `token=abc'`, `password=a1"b2'`} {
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
