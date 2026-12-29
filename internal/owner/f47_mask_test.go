package owner

// f47: the secret mask must be fast on repeated key text and must find exactly
// the secrets that the released function found. f47Old is a frozen copy of the
// released findSecrets, with its own copy of the table and of the value filter.
// It is the oracle: do not change it when findSecrets changes.

import (
	"cmp"
	"fmt"
	"math/rand"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

type f47Secret struct {
	kind          string
	re            *regexp.Regexp
	group         int
	before, after string
}

const (
	f47Digits = "0123456789"
	f47Alnum  = f47Digits + "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	f47Token  = f47Alnum + "_-"
)

func f47Row(kind, re string, group int, before string) f47Secret {
	return f47Secret{kind: kind, re: regexp.MustCompile(re), group: group, before: before}
}

// f47Table is the released table of B.1, row for row.
var f47Table = []f47Secret{
	f47Row("aws", `(?:AKIA|ASIA)[0-9A-Z]{16}`, 0, f47Token),
	f47Row("github", `gh[pousr]_[A-Za-z0-9]{20,}`, 0, f47Token),
	f47Row("github", `github_pat_[A-Za-z0-9_]{20,}`, 0, f47Token),
	f47Row("slack", `xox[abprs]-[A-Za-z0-9-]{10,}`, 0, f47Token),
	f47Row("anthropic", `sk-ant-[A-Za-z0-9_-]{16,}`, 0, f47Token),
	f47Row("openai", `sk-[A-Za-z0-9_-]{16,}`, 0, f47Token),
	f47Row("google", `AIza[0-9A-Za-z_-]{35}`, 0, f47Token),
	f47Row("jwt", `eyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`, 0, f47Token),
	f47Row("pem", `(?s)-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY-----.*?-----END [A-Z0-9 ]{0,40}PRIVATE KEY-----`, 0, ""),
	f47Row("url", `(?i)\b[a-z][a-z0-9+.-]{1,20}://[^\s/:@]{1,100}:([^\s/@]{3,200})@`, 1, ""),
	f47Row("secret", `(?i)\bauthorization["']?\s*[:=]\s*["']?(?:bearer|basic)\s+([A-Za-z0-9._~+/=-]{8,})`, 1, ""),
	f47Row("stripe", `(?:[sr]k|pk)_(?:live|test)_[A-Za-z0-9]{16,}`, 0, f47Token),
	f47Row("stripe", `whsec_[A-Za-z0-9]{24,}`, 0, f47Token),
	f47Row("gitlab", `gl(?:pat|dt|rt|cbt|ptt)-[A-Za-z0-9_-]{20,}`, 0, f47Token),
	f47Row("huggingface", `hf_[A-Za-z0-9]{30,}`, 0, f47Token),
	{kind: "telegram", re: regexp.MustCompile(`\d{8,10}:AA[A-Za-z0-9_-]{33}`), before: f47Alnum, after: f47Token},
	f47Row("slack", `https://hooks\.slack\.com/(?:services|workflows|triggers)/([A-Za-z0-9/_-]{20,})`, 1, ""),
	f47Row("cookie", `(?i)\b(?:set-)?cookie["']?[ \t]*:[ \t]*([^\n"']{8,})`, 1, ""),
	f47Row("cli", `\b(?:mysql|mysqldump|mysqladmin|mariadb)\b[^\n|;&]{0,200}?\s-p([^\s"']{3,200})`, 1, ""),
	f47Row("cli", `\bcurl\b[^\n|;&]{0,300}?\s(?:-u|--user)[ =]+["']?[^\s:"']{1,100}:([^\s"']{3,200})`, 1, ""),
	f47Row("secret", "(?i)\\b(?:password|passwd|passphrase|passcode)[ \\t]+(?:is|was|:|=>|->)[ \\t]+[\"'\\x60]?([^\\s\"'\\x60,;]{8,200})", 1, ""),
	f47Row("secret", "(?i)(?:password|passwd|passphrase|secret(?:[_-]?key)?|token|api[_-]?key|apikey|access[_-]?key|private[_-]?key)[\"']?\\s*[:=][ \\t]*(?:bearer[ \\t]+)?(\"[^\"\\n]{1,200}\"|'[^'\\n]{1,200}'|[^\\s\"'\\x60,;]+)", 1, ""),
}

var (
	f47LettersOnly = regexp.MustCompile(`^[A-Za-z_.]+$`)
	f47CodeStart   = regexp.MustCompile(`^[A-Za-z_][\w.]*[(\[]`)
	f47Placeholder = regexp.MustCompile(`^(?:\$\{?\w+\}?|<[A-Za-z_ -]*>|\{\{.*\}\})$`)
)

func f47ValueOK(v string) bool {
	return len([]rune(v)) >= 8 && strings.Trim(v, f47Digits) != "" && !f47LettersOnly.MatchString(v) &&
		!f47CodeStart.MatchString(v) && !f47Placeholder.MatchString(v)
}

type f47Span struct {
	from, to int
	kind     string
}

// f47Stat counts what the oracle did on one text.
type f47Stat struct {
	refused      int // matches that the before or the after rule refused
	afterRefused int // of these, matches that only the after rule refused
	late         int // spans that a row found after a refused match of that row
	scanned      int // bytes from the start of each search to the end of its match, or of the text
}

// f47Old is the released findSecrets. Its only additions are the counts.
func f47Old(s string) ([]f47Span, f47Stat) {
	var spans []f47Span
	var st f47Stat
	for _, p := range f47Table {
		refusedHere := false
		for pos := 0; pos < len(s); {
			m := p.re.FindStringSubmatchIndex(s[pos:])
			if m == nil {
				st.scanned += len(s) - pos
				break
			}
			start, end := pos+m[0], pos+m[1]
			st.scanned += end - pos
			if (start > 0 && strings.IndexByte(p.before, s[start-1]) >= 0) ||
				(end < len(s) && strings.IndexByte(p.after, s[end]) >= 0) {
				st.refused++
				if !(start > 0 && strings.IndexByte(p.before, s[start-1]) >= 0) {
					st.afterRefused++
				}
				refusedHere = true
				pos = start + 1
				continue
			}
			from, to := pos+m[2*p.group], pos+m[2*p.group+1]
			pos = end
			if p.kind == "secret" {
				if to-from >= 2 && (s[from] == '"' || s[from] == '\'') && s[to-1] == s[from] {
					from, to = from+1, to-1
				}
				if !f47ValueOK(s[from:to]) {
					continue
				}
			}
			if v := s[from:to]; strings.HasPrefix(v, "[REDACTED") || strings.HasPrefix(v, "[redacted]") {
				continue
			}
			if refusedHere {
				st.late++
			}
			spans = append(spans, f47Span{from, to, p.kind})
		}
	}
	slices.SortStableFunc(spans, func(a, b f47Span) int { return cmp.Or(a.from-b.from, b.to-a.to) })
	return spans, st
}

// f47OldMask is the released mask over the spans of the oracle.
func f47OldMask(s string, spans []f47Span) string {
	var out strings.Builder
	done := 0
	for i := 0; i < len(spans); {
		sp := spans[i]
		for i++; i < len(spans) && spans[i].from < sp.to; i++ {
			sp.to = max(sp.to, spans[i].to)
		}
		out.WriteString(s[done:sp.from] + "[REDACTED:" + sp.kind + "]")
		done = sp.to
	}
	return out.String() + s[done:]
}

// f47Same compares findSecrets, mask and SecretKind with the oracle on s. On a
// text that is not plain, B.1a finds more: there each span of the oracle must
// lie inside a span of the new mask.
func f47Same(t *testing.T, s string) f47Stat {
	t.Helper()
	want, st := f47Old(s)
	got := findSecrets(s)
	if !f47Plain(s) {
		for _, w := range want {
			// from and to run over the spans of got that the mask joins.
			from, to, inside := 0, 0, false
			for _, g := range got {
				if g.from >= to {
					from = g.from
				}
				to = max(to, g.to)
				inside = inside || (from <= w.from && w.to <= to)
			}
			if !inside {
				t.Fatalf("findSecrets(%q)\n got  %v\n shows a part of %v", s, got, w)
			}
		}
		return st
	}
	if !f47Equal(got, want) {
		t.Fatalf("findSecrets(%q)\n got  %v\n want %v", s, got, want)
	}
	if got, want := mask(s), f47OldMask(s, want); got != want {
		t.Fatalf("mask(%q)\n got  %q\n want %q", s, got, want)
	}
	kind := ""
	if len(want) > 0 {
		kind = want[0].kind
	}
	if got := SecretKind(s); got != kind {
		t.Fatalf("SecretKind(%q) = %q, want %q", s, got, kind)
	}
	return st
}

// f47Plain reports a text with no form of B.1a: no backslash, and no quote mark
// with a safe char on each side.
func f47Plain(s string) bool {
	return !strings.Contains(s, `\`) && !f47InnerQuote.MatchString(s)
}

var f47InnerQuote = regexp.MustCompile(`[A-Za-z0-9!@#%^&*]["'][A-Za-z0-9!@#%^&*]`)

// f47Equal reports that got holds the spans of want, in that order.
func f47Equal(got []span, want []f47Span) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i].from != want[i].from || got[i].to != want[i].to || got[i].kind != want[i].kind {
			return false
		}
	}
	return true
}

// f47Body is n bytes that cycle through class, from its byte number shift.
func f47Body(class string, n, shift int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = class[(shift+i*7)%len(class)]
	}
	return string(b)
}

// f47Form is the made-up key text of one row. No whole key is a literal here:
// each one is joined from pieces when the test runs.
type f47Form struct {
	start string   // the start of the key form; the time test repeats it
	tail  string   // text that ends a run of repeated starts as a key
	key   string   // one whole key that the row finds when it stands alone
	parts []string // more pieces for the random texts
}

const (
	f47Upper  = "ABCDEFGHIJKLMNOPQRSTUVWXYZ" + f47Digits
	f47Value  = f47Alnum + "._~+/=-"
	f47Hooks  = "https://hooks." + "slack.com/"
	f47PEMEnd = "PRIVATE " + "KEY-----"
)

// f47Forms has one element for each row of the table, in the order of the table.
var f47Forms = func() []f47Form {
	tg := "1234" + "5678"
	pw := "S3cr" + "etpw1x"
	pem := "-----BEGIN RSA " + f47PEMEnd + "\nabc\n-----END RSA " + f47PEMEnd
	return []f47Form{
		{"AK" + "IA", f47Body(f47Upper, 16, 0), "AK" + "IA" + f47Body(f47Upper, 16, 3),
			[]string{"AS" + "IA", f47Body(f47Upper, 15, 1), f47Body(f47Upper, 17, 2), "A", "9", "a"}},
		{"gh" + "p_", f47Body(f47Alnum, 20, 0), "gh" + "o_" + f47Body(f47Alnum, 20, 5),
			[]string{"gh" + "s_", "gh" + "x_", f47Body(f47Alnum, 19, 1), f47Body(f47Alnum, 26, 2), "_", "gh"}},
		{"github_" + "pat_", f47Body(f47Alnum, 20, 0), "github_" + "pat_" + f47Body(f47Alnum+"_", 22, 5),
			[]string{"github_", "pat_", f47Body(f47Alnum, 19, 1), f47Body(f47Alnum, 9, 2), "_"}},
		{"xo" + "xb-", f47Body(f47Alnum, 10, 0), "xo" + "xp-" + f47Body(f47Alnum+"-", 12, 5),
			[]string{"xo" + "xa-", "xox", f47Body(f47Alnum, 9, 1), f47Body(f47Alnum, 4, 2), "-", "b-"}},
		{"sk-" + "ant-", f47Body(f47Alnum, 16, 0), "sk-" + "ant-" + f47Body(f47Token, 18, 5),
			[]string{"sk-", "ant-", f47Body(f47Alnum, 15, 1), f47Body(f47Alnum, 8, 2), "-", "_"}},
		{"sk-", f47Body(f47Alnum, 16, 0), "sk-" + f47Body(f47Token, 17, 5),
			[]string{"sk", f47Body(f47Alnum, 15, 1), f47Body(f47Alnum, 8, 2), f47Body(f47Alnum, 13, 3), "-", "_"}},
		{"AI" + "za", f47Body(f47Token, 35, 0), "AI" + "za" + f47Body(f47Token, 35, 5),
			[]string{f47Body(f47Alnum, 34, 1), f47Body(f47Alnum, 36, 2), f47Body(f47Alnum, 31, 3), "-", "_", "A"}},
		{"ey" + "J", ".a.b", "ey" + "Jab.cd.ef",
			[]string{".", ".", "a", "bc", "-", "_", "ey" + "J0", "..", "x", "ey" + "J."}},
		{"-----BEGIN " + f47PEMEnd, "\nabc\n-----END " + f47PEMEnd, pem,
			[]string{"-----BEGIN ", "-----END ", f47PEMEnd, "RSA ", "EC ", "\n", "abc", f47Body(f47Upper, 40, 0) + " ", f47Body(f47Upper, 41, 0)}},
		{"http://a:", "pw1@", "https://user:" + pw + "@host",
			[]string{"http://", "s3://", "a+b.c-d://", "x://", "user", ":", "@", "pw1", "p", "/", " ", "host", f47Body(f47Alnum, 100, 0), f47Body(f47Alnum, 21, 0), "x"}},
		{"authorization: bearer ", f47Body(f47Value, 8, 0), "Authorization: Bearer " + f47Body(f47Value, 12, 5),
			[]string{"authorization", "Authorization", `"`, "'", ":", "=", " ", "  ", "bearer", "Basic", "\n", f47Body(f47Value, 7, 1), "x", "_"}},
		{"sk_" + "live_", f47Body(f47Alnum, 16, 0), "rk_" + "test_" + f47Body(f47Alnum, 18, 5),
			[]string{"sk_", "pk_", "rk_", "live_", "test_", f47Body(f47Alnum, 15, 1), f47Body(f47Alnum, 7, 2), "_"}},
		{"wh" + "sec_", f47Body(f47Alnum, 24, 0), "wh" + "sec_" + f47Body(f47Alnum, 25, 5),
			[]string{f47Body(f47Alnum, 23, 1), f47Body(f47Alnum, 12, 2), "_", "wh"}},
		{"gl" + "pat-", f47Body(f47Alnum, 20, 0), "gl" + "dt-" + f47Body(f47Token, 22, 5),
			[]string{"gl" + "rt-", "gl" + "cbt-", "gl" + "ptt-", "gl", f47Body(f47Alnum, 19, 1), f47Body(f47Alnum, 9, 2), "-", "_"}},
		{"hf" + "_", f47Body(f47Alnum, 30, 0), "hf" + "_" + f47Body(f47Alnum, 31, 5),
			[]string{f47Body(f47Alnum, 29, 1), f47Body(f47Alnum, 14, 2), "_", "hf"}},
		{tg + ":AA", f47Body(f47Alnum, 33, 0), tg + ":AA" + f47Body(f47Token, 33, 5),
			[]string{tg, tg + "9", tg + "90", tg[:7], tg + "901", ":AA", f47Body(f47Alnum, 33, 1), f47Body(f47Alnum, 32, 2),
				f47Body(f47Alnum, 34, 3), f47Body(f47Alnum, 24, 4) + "-", f47Body(f47Alnum, 22, 4) + "_", f47Body(f47Alnum, 23, 6) + "-",
				"_", "-", ":", "9", "x", "A"}},
		{f47Hooks + "services/", f47Body(f47Alnum, 20, 0), f47Hooks + "workflows/T0/B0/" + f47Body(f47Alnum, 20, 5),
			[]string{f47Hooks, "services/", "triggers/", "workflows/", f47Body(f47Alnum, 19, 1), "T0/B0/", "/", "x"}},
		{"cookie: ", "sid=abc12345", "Set-Cookie: sid=abc12345; Path=/",
			[]string{"cookie", "Cookie", "set-", `"`, "'", ":", " ", "\t", "\n", "sid=abcdef12", "short", "x", "_"}},
		{"mysql ", "-u root -p" + pw, "mysql -u root -p" + pw + " db",
			[]string{"mysql", "mysqldump", "mysqladmin", "mariadb", " ", " -u root", " -p", "-p", "pw1", pw, "|", ";", "&", "\n", `"`,
				f47Body(f47Alnum, 200, 0), f47Body(f47Alnum, 201, 0), f47Body(f47Alnum, 199, 0), "x", "_"}},
		{"curl ", "-u user:" + pw, "curl -u user:" + pw + " http://x",
			[]string{"curl", " ", " -u", " --user", "=", "user", ":", "pw1x", pw, `"`, "'", "|", ";", "\n", " -u ", f47Body(f47Alnum, 100, 0),
				f47Body(f47Alnum, 101, 0), f47Body(f47Alnum, 200, 0), "x"}},
		{"password is ", pw, "password is " + pw,
			[]string{"password", "Passwd", "passphrase", "passcode", " ", "\t", "is", "was", ":", "=>", "->", `"`, "'", "`", pw, pw[:7],
				f47Body(f47Alnum, 200, 0), f47Body(f47Alnum, 201, 0), ",", ";", "x", "my", "_"}},
		{"token=", pw, "api_key=" + pw,
			[]string{"password", "Secret", "secret_key", "secret-key", "token", "api_key", "apikey", "api-key", "access_key", "private-key",
				`"`, "'", " ", "\t", "\n", ":", "=", "bearer", "Bearer ", `"quoted val 1"`, "'q v 22 x'", "hunter2!x", "12345678", "abcdefgh",
				"os.environ", "func(arg)x", "${VARNAME}", "$VARNAME1", "<your-key>", "{{ value }}", "[REDACTED:secret]", "[redacted]",
				"[REDACTED", "a1b2c3d4", "short", "\u00e91\u00e92\u00e93", "\u00e91\u00e92\u00e93\u00e94", ",", ";", "`", "x", f47Body(f47Alnum, 200, 0), f47Body(f47Alnum, 201, 0)}},
	}
}()

// The live table and the live value filter are the released ones, and each row
// has a key form here.
func TestF47TableFrozen(t *testing.T) {
	if len(secrets) != len(f47Table) || len(f47Forms) != len(f47Table) {
		t.Fatalf("rows: live %d, frozen %d, forms %d", len(secrets), len(f47Table), len(f47Forms))
	}
	for i, want := range f47Table {
		got := secrets[i]
		if got.kind != want.kind || got.re.String() != want.re.String() || got.group != want.group ||
			got.before != want.before || got.after != want.after {
			t.Errorf("row %d changed: %s %s", i, got.kind, got.re)
		}
		spans, _ := f47Old(f47Forms[i].key)
		if !slices.ContainsFunc(spans, func(sp f47Span) bool { return sp.kind == want.kind }) {
			t.Errorf("row %d: the key form %q gives %v", i, f47Forms[i].key, spans)
		}
	}
	for _, v := range f47Forms[len(f47Forms)-1].parts {
		if valueOK(v) != f47ValueOK(v) {
			t.Errorf("valueOK(%q) changed", v)
		}
	}
}

// f47Seps are bytes that stand between two keys in the table cases.
var f47Seps = []string{" ", "\n", ".", ":", "-", "_", "/", "=", `"`, "'", "@", ",", "a", "Z", "0", "\x00", "\xff", "\u00e9"}

// A table of hard cases for each row.
func TestF47HardCases(t *testing.T) {
	var total f47Stat
	n := 0
	check := func(s string) {
		t.Helper()
		st := f47Same(t, s)
		total.refused += st.refused
		total.afterRefused += st.afterRefused
		total.late += st.late
		n++
	}
	for i, f := range f47Forms {
		check(f.key)
		check(f.start)
		check(f.start + f.tail)
		// Each byte value before and after the key: the before and after sets, and all others.
		for b := 0; b < 256; b++ {
			c := string([]byte{byte(b)})
			check(c + f.key)
			check(f.key + c)
			check(c + f.key + c)
			check(c + f.key + c + f.key)
			check(c + f.start + f.start + f.tail)
		}
		// Two keys that touch, with one byte between, and with a refused key first.
		for _, sep := range f47Seps {
			check(f.key + sep + f.key)
			check("a" + f.key + sep + f.key)
			check("a" + f.key + sep + f.key + sep + "a" + f.key + sep + f.key)
			check(f.key + sep + "a" + f.key + "a" + sep + f.key)
			check(f.start + sep + f.key)
			check("a" + f.start + sep + f.start + f.tail)
		}
		// Two keys that overlap: each cut of the key in front of a whole key, and after one.
		for k := 0; k <= len(f.key); k++ {
			check(f.key[:k] + f.key)
			check(f.key + f.key[k:])
			check("a" + f.key[:k] + f.key)
			check("a" + f.key[:k] + f.key + f.key[k:])
			check(f.key[:k] + "." + f.key)
			check("a" + f.key[:k] + "." + f.key[k:] + "." + f.key)
		}
		// A key of each other row right before and right after.
		for j, g := range f47Forms {
			if j != i {
				check(g.key + f.key)
				check(g.start + f.key)
				check("a" + g.key + f.key + " " + g.key)
			}
		}
		// Runs of the start, the same families as the time test, short enough for the oracle.
		for _, r := range f47Long(f) {
			check(r.text(r.reps(3000)))
		}
	}

	// Long texts with a key at the borders of 4 KB, 32 KB, 64 KB and 128 KB: a
	// search that reads the text in parts must not lose a key there. Each row
	// stands at each border in 2 of the 44 texts, in 2 of the 4 positions.
	filler := strings.Repeat("the quick brown fox jumps over the lazy dog.\n", 300<<10/45+1)
	atBorder := 0
	for text := 0; text <= 2*len(f47Forms); text++ {
		size := []int{300, 140, 200, 60}[text%4] << 10
		if text == 2*len(f47Forms) { // one text of 1 MB, with a key at 512 KB too
			size = 1 << 20
			filler = strings.Repeat(filler[:45], size/45+1)
		}
		b := []byte(filler[:size])
		var keys []string
		// The last border is the end of the text: the key is the last bytes of it.
		for j, border := range []int{4 << 10, 32 << 10, 64 << 10, 128 << 10, 512 << 10, size} {
			key := " " + f47Forms[(text+7*j)%len(f47Forms)].key + " "
			at := border - 1 // the key starts at the border
			if border == size {
				at = size - len(key) + 1
				key = key[:len(key)-1]
				keys = append(keys, key[1:])
				copy(b[at:], key)
				continue
			}
			switch (text/len(f47Forms) + text + j) % 4 {
			case 0: // the border is in the middle of the key
				at = border - len(key)/2
			case 1: // the key ends at the border
				at = border - len(key) + 1
			case 2: // one byte of the key is in front of the border
				at = border - 2
			}
			if at+len(key) <= size {
				copy(b[at:], key)
				keys = append(keys, key[1:len(key)-1])
			}
		}
		s := string(b)
		want, _ := f47Old(s)
		got := findSecrets(s)
		if !f47Equal(got, want) {
			t.Fatalf("border text %d of %d bytes with the keys %q\n got  %v\n want %v", text, size, keys, got, want)
		}
		masked := mask(s)
		if masked != f47OldMask(s, want) {
			t.Fatalf("border text %d of %d bytes with the keys %q: the mask is not the released one", text, size, keys)
		}
		for _, key := range keys {
			if strings.Contains(masked, key) {
				t.Fatalf("border text %d of %d bytes: the key %q is not masked", text, size, key)
			}
			atBorder++
		}
	}
	if atBorder < 195 {
		t.Errorf("only %d keys stand at a border", atBorder)
	}

	// A refused match of 5,000, 70,000 and 150,000 bytes, for each row that has
	// a before or an after rule and whose pattern can match a long text. A key
	// that the oracle finds stands after the refused match, with the refused
	// match near the start, in the middle and at the end of the text. In a row
	// whose key holds a byte outside its before set (jwt, the `.`), the key
	// starts inside the refused match: near its start, in its middle and at its
	// end. The 9 other rows cannot have a key inside a refused match, because
	// such a match holds only bytes of the before set. Only the telegram row
	// has an after rule, and its match is at most 48 bytes.
	body := func(n, shift int) string { return f47Body(f47Alnum, n, shift) }
	longRows, longTexts, inside := 0, 0, 0
	for i, f := range f47Forms {
		p := f47Table[i]
		m := p.re.FindStringIndex(f.start + body(5000, 0) + f.tail)
		if p.before+p.after == "" || m == nil || m[1]-m[0] < 5000 {
			continue
		}
		longRows++
		for li, size := range []int{5000, 70000, 150000} {
			pre := string("x-_0"[(i+li)%4])
			var texts []string
			for _, at := range []int{0, size / 2, size} {
				texts = append(texts, pre+f.start+body(at, 1)+f.tail+"."+f.key+"."+pre+f.start+body(size-at, 2)+f.tail+" "+f.key)
			}
			keyInside := strings.Trim(f.key, p.before) != ""
			if keyInside {
				if p.kind != "jwt" {
					t.Fatalf("row %d (%s): no long case for a key inside a refused match of this row", i, p.kind)
				}
				j := f.start
				texts = append(texts,
					pre+j+body(8, 1)+"."+j+body(size, 2)+"."+body(8, 3)+".d z",
					pre+j+body(size/2, 1)+"."+j+body(size/2, 2)+"."+body(8, 3)+".d z",
					pre+j+body(size, 1)+"."+j+"b.c.d z",
					pre+j+body(size, 1)+"."+body(8, 2)+"."+j+"c.d.e z",
					pre+j+body(8, 1)+"."+body(size, 2)+"."+j+"c.d.e z",
					pre+j+body(size/2, 1)+"."+body(size/2, 2)+"."+j+body(size/2, 3)+".d.e z")
			}
			for n, s := range texts {
				want, st := f47Old(s)
				name := fmt.Sprintf("row %d (%s), refused match of %d bytes, text %d", i, p.kind, size, n)
				if st.refused == 0 || st.late == 0 {
					t.Fatalf("%s: the oracle refused %d matches and found %d keys after a refused match; the case tests nothing", name, st.refused, st.late)
				}
				if n >= 3 {
					// The key starts inside the refused match: the refused match ends after the start of a found key.
					first := p.re.FindStringIndex(s)
					if first == nil || first[0] != 1 || first[1]-first[0] < size ||
						!slices.ContainsFunc(want, func(sp f47Span) bool { return sp.kind == p.kind && sp.from > first[0] && sp.from < first[1] }) {
						t.Fatalf("%s: the oracle finds no key that starts inside the refused match %v: %v", name, first, want)
					}
					inside++
				}
				got := findSecrets(s)
				if !f47Equal(got, want) {
					t.Fatalf("%s (%q ... %q)\n got  %v\n want %v", name, s[:40], s[len(s)-40:], got, want)
				}
				if mask(s) != f47OldMask(s, want) {
					t.Fatalf("%s: the mask is not the released one", name)
				}
				longTexts++
			}
		}
	}
	if longRows != 10 || longTexts != 108 || inside != 18 {
		t.Errorf("long refused matches: %d rows, %d texts, %d with a key inside; want 10, 108, 18", longRows, longTexts, inside)
	}

	jwt, tg, tgBody := "ey"+"J", "1234"+"5678", f47Body(f47Alnum, 24, 4)
	pw := "S3cr" + "etpw1x"
	long := f47Body(f47Alnum, 200, 0)
	for _, c := range []struct{ in, want string }{
		// A key after a `.` inside a refused match.
		{"x" + jwt + "a." + jwt + "b.c.d", "x" + jwt + "a.[REDACTED:jwt]"},
		{"x" + jwt + "." + jwt + ".c.d e", "x" + jwt + ".[REDACTED:jwt] e"},
		{"x" + jwt + "a.b." + jwt + "c.d.e", "x" + jwt + "a.b.[REDACTED:jwt]"},
		{"x" + strings.Repeat(jwt, 5) + ".a.b", ""},
		{"-" + jwt + "a.b.c." + jwt + "d.e.f", ""},
		{"_" + jwt + "." + jwt + "." + jwt + "." + jwt + ".a.b", ""},
		{jwt + "a.b.c." + jwt + "d.e.f", ""},
		// A telegram key that starts inside a refused telegram match.
		{"x" + tg + ":AA" + tgBody + "-" + tg + ":AA" + f47Body(f47Alnum, 33, 1), "x" + tg + ":AA" + tgBody + "-[REDACTED:telegram]"},
		{"x" + tg + ":AA" + tgBody + "_" + tg + ":AA" + f47Body(f47Alnum, 33, 1) + " z", "x" + tg + ":AA" + tgBody + "_[REDACTED:telegram] z"},
		{"x" + tg + ":AA" + tgBody + "a" + tg + ":AA" + f47Body(f47Alnum, 33, 1), ""},
		// The after rule of telegram: a longer body, and a key right after it.
		{tg + ":AA" + f47Body(f47Alnum, 34, 1), tg + ":AA" + f47Body(f47Alnum, 34, 1)},
		{tg + ":AA" + f47Body(f47Alnum, 33, 1) + "-", tg + ":AA" + f47Body(f47Alnum, 33, 1) + "-"},
		{tg + ":AA" + f47Body(f47Alnum, 33, 1) + ".", "[REDACTED:telegram]."},
		{tg + ":AA" + tgBody + "-" + tg + ":AA" + f47Body(f47Alnum, 33, 1), "[REDACTED:telegram]:AA" + f47Body(f47Alnum, 33, 1)},
		{tg + ":AA" + f47Body(f47Alnum, 33, 1) + "_" + tg + ":AA" + f47Body(f47Alnum, 33, 2), tg + ":AA" + f47Body(f47Alnum, 33, 1) + "_[REDACTED:telegram]"},
		// A match that only the after rule refuses, with a key that starts inside it.
		{tg + ":AA" + f47Body(f47Alnum, 25, 4) + "-" + tg + ":AA" + f47Body(f47Alnum, 33, 1) + " z",
			tg + ":AA" + f47Body(f47Alnum, 25, 4) + "-[REDACTED:telegram] z"},
		{tg + ":AA" + f47Body(f47Alnum, 23, 4) + "_" + tg + "90:AA" + f47Body(f47Alnum, 33, 1),
			tg + ":AA" + f47Body(f47Alnum, 23, 4) + "_[REDACTED:telegram]"},
		{"123" + tg + ":AA" + f47Body(f47Alnum, 33, 1), ""},
		{"12" + tg + ":AA" + f47Body(f47Alnum, 33, 1), "[REDACTED:telegram]"},
		// A search that starts again after a match sees a word start there (\b on a slice).
		{"mysql -p" + long + "mysql -p" + pw, "mysql -p[REDACTED:cli]mysql -p[REDACTED:cli]"},
		{"password is " + long + "password is " + pw, "password is [REDACTED:secret]password is [REDACTED:secret]"},
		{"curl -u u:" + long + "curl -u u:" + pw, "curl -u u:[REDACTED:cli]curl -u u:[REDACTED:cli]"},
		{"x" + "mysql -p" + pw, "xmysql -p" + pw},
		// Quoted values, refused values and masked values.
		{`password = "hunter2!x" and token: os.environ`, `password = "[REDACTED:secret]" and token: os.environ`},
		{`token='` + pw + `' token="` + pw + `' token="short" api_key=12345678`, ""},
		{"token=[REDACTED:secret] token=[redacted] token=[REDACTED token=" + pw, "token=[REDACTED:secret] token=[redacted] token=[REDACTED token=[REDACTED:secret]"},
		{"token=${VARNAME} token=<your-key> token={{ value }} token=func(arg)x token=abcdefgh", ""},
		{"password is hunter2!x, passwd: 12345678; passphrase => \u00e91\u00e92\u00e93\u00e94", ""},
		// A key form inside another key form.
		{"sk-" + "ant-" + f47Body(f47Alnum, 16, 0), "[REDACTED:anthropic]"},
		{"a" + "sk-" + "ant-" + f47Body(f47Alnum, 16, 0) + " sk-" + "sk-" + f47Body(f47Alnum, 16, 0), ""},
		{"https://user:" + "sk-" + f47Body(f47Alnum, 16, 0) + "@host token=" + "gh" + "p_" + f47Body(f47Alnum, 20, 0), ""},
		{"", ""},
		{"a", ""},
	} {
		check(c.in)
		if got := mask(c.in); c.want != "" && got != c.want {
			t.Errorf("mask(%q)\n got  %q\n want %q", c.in, got, c.want)
		}
	}
	t.Logf("%d texts; the oracle refused %d matches (%d by the after rule) and found %d secrets after a refused match",
		n, total.refused, total.afterRefused, total.late)
	if n < 30000 || total.refused < 30000 || total.afterRefused < 200 || total.late < 900 {
		t.Errorf("the table is too weak: %d texts, %+v", n, total)
	}
}

// f47Shared are the pieces that each random text can hold.
var f47Shared = []string{" ", " ", "\n", ".", ".", "-", "_", ":", "a", "Z", "0", `"`, "/", "@", "=", "x "}

// f47Unit is a key form of f, whole, cut or doubled, with a random byte of the
// before and after sets, or another byte, in front of it and after it.
func f47Unit(r *rand.Rand, f f47Form) string {
	edge := func() string {
		switch r.Intn(6) {
		case 0, 1:
			return string(f47Token[r.Intn(len(f47Token))])
		case 2:
			return f47Shared[r.Intn(len(f47Shared))]
		}
		return ""
	}
	var mid string
	switch r.Intn(8) {
	case 0:
		mid = f.start + f.tail
	case 1:
		mid = f.start + f.start + f.tail
	case 2:
		mid = f.key[:r.Intn(len(f.key)+1)]
	case 3:
		mid = f.key[:r.Intn(len(f.key)+1)] + f.key
	case 4:
		mid = f.key + f.parts[r.Intn(len(f.parts))]
	case 5:
		mid = f.parts[r.Intn(len(f.parts))] + f.key
	default:
		mid = f.key
	}
	return edge() + mid + edge()
}

// f47Text is one random text from pieces of the key forms.
func f47Text(r *rand.Rand) string {
	var rows []f47Form
	switch r.Intn(10) {
	case 0: // all rows
		rows = f47Forms
	case 1, 2: // two rows
		rows = []f47Form{f47Forms[r.Intn(len(f47Forms))], f47Forms[r.Intn(len(f47Forms))]}
	default: // one row
		rows = []f47Form{f47Forms[r.Intn(len(f47Forms))]}
	}
	var pool []string
	for _, f := range rows {
		pool = append(pool, f.start, f.start, f.tail, f.key)
		pool = append(pool, f.parts...)
	}
	if len(rows) < len(f47Forms) {
		pool = append(pool, f47Shared...)
	}
	units := r.Intn(3) // 0 = pieces only, 1 = pieces and units, 2 = units only
	var b strings.Builder
	for n := 1 + r.Intn(12); n > 0 && b.Len() < 700; n-- {
		if units == 2 || (units == 1 && r.Intn(2) == 0) {
			b.WriteString(f47Unit(r, rows[r.Intn(len(rows))]))
			continue
		}
		piece := pool[r.Intn(len(pool))]
		switch r.Intn(12) {
		case 0: // a cut piece
			piece = piece[:r.Intn(len(piece)+1)]
		case 1: // one byte of the before and after sets
			piece = string(f47Token[r.Intn(len(f47Token))])
		}
		b.WriteString(piece)
	}
	return b.String()
}

// 40,000 random texts with fixed seeds give the same result as the oracle.
func TestF47Random(t *testing.T) {
	var total f47Stat
	n, withSpan, withLate := 0, 0, 0
	for seed := int64(1); seed <= 8; seed++ {
		r := rand.New(rand.NewSource(4700 + seed))
		for i := 0; i < 5000; i++ {
			s := f47Text(r)
			st := f47Same(t, s)
			total.refused += st.refused
			total.afterRefused += st.afterRefused
			total.late += st.late
			n++
			if mask(s) != s {
				withSpan++
			}
			if st.late > 0 {
				withLate++
			}
		}
	}
	t.Logf("%d texts, %d with a secret; the oracle refused %d matches (%d by the after rule); %d texts have a secret after a refused match",
		n, withSpan, total.refused, total.afterRefused, withLate)
	if n < 40000 || withSpan < 15000 || total.refused < 40000 || total.afterRefused < 800 || withLate < 3000 {
		t.Errorf("the random texts are too weak: %d texts, %d with a secret, %d with a late secret, %+v", n, withSpan, withLate, total)
	}
}

// f47Run is a text with a run in it: pre, then piece n times, then post.
type f47Run struct{ pre, piece, post string }

func (r f47Run) text(n int) string { return r.pre + strings.Repeat(r.piece, n) + r.post }

// reps is the number of pieces that gives a text of at least size bytes.
func (r f47Run) reps(size int) int { return size/len(r.piece) + 1 }

// f47Long gives the long texts of one row: runs of its start and of its whole
// key, alone, after a byte that the before rule refuses, before a byte that the
// after rule refuses, and with a key end after the run. 4 of them end with a
// whole key after the run, so a search that gives up in a long run loses it.
func f47Long(f f47Form) []f47Run {
	return []f47Run{
		{"", f.start, ""},
		{"a", f.start, ""},
		{"0", f.start, f.tail},
		{"", f.start, f.tail},
		{"", f.start, f.tail + "_"},
		{"a", f.start, f.tail + "- " + f.key},
		{"", f.key, ""},
		{"a", f.key, " " + f.key},
		{"", f.key + "_", " " + f.key},
		{"", f.start + f.tail + ".", ""},
		{"", "a" + f.start + f.start + f.tail + " ", f.key},
	}
}

// f47Line gives the value that follows v[0] to v[3] after steps more steps, if
// the 4 values are on one line.
func f47Line(v [4]int, steps int) (int, bool) {
	d := v[1] - v[0]
	return v[0] + steps*d, v[2]-v[1] == d && v[3]-v[2] == d
}

// f47Grow gives the span that follows the 4 spans after steps more steps, if
// both of its ends are on a line and the kind is the same.
func f47Grow(s [4]f47Span, steps int) (f47Span, bool) {
	from, ok1 := f47Line([4]int{s[0].from, s[1].from, s[2].from, s[3].from}, steps)
	to, ok2 := f47Line([4]int{s[0].to, s[1].to, s[2].to, s[3].to}, steps)
	return f47Span{from, to, s[0].kind}, ok1 && ok2 && s[1].kind == s[0].kind && s[2].kind == s[0].kind && s[3].kind == s[0].kind
}

// f47CheckLong compares got, the spans that findSecrets found in r.text(n),
// with the oracle. Where the oracle takes a time in line with the text, it
// reads the same text. Where its time grows with the square of the text, the
// expected spans come from the oracle on 4 short texts with the same pieces,
// d pieces apart. The number of spans must be the same in the 4 texts, and
// both ends of each span must go on in a line; then each span of got is
// checked. A slow text whose number of spans grows with the run fails the
// test: no expected value is derived for it. The result names the way:
// "oracle" or "derived".
func f47CheckLong(t *testing.T, name string, r f47Run, n int, got []span) string {
	t.Helper()
	base := 1500/len(r.piece) + 2
	_, one := f47Old(r.text(base))
	_, two := f47Old(r.text(2 * base))
	if 2*two.scanned <= 5*one.scanned {
		want, _ := f47Old(r.text(n))
		if !f47Equal(got, want) {
			t.Fatalf("%s: %d spans, the oracle finds %d on the same text; first spans %v, want %v",
				name, len(got), len(want), got[:min(len(got), 3)], want[:min(len(want), 3)])
		}
		return "oracle"
	}
	for d := 1; d <= 64; d++ {
		k := base + (n-base)%d // k pieces and n pieces differ by a whole number of steps
		steps := (n - k) / d
		var s [4][]f47Span
		for j := range s {
			s[j], _ = f47Old(r.text(k + j*d))
		}
		count, ok := f47Line([4]int{len(s[0]), len(s[1]), len(s[2]), len(s[3])}, steps)
		b := len(s[1]) - len(s[0])
		if !ok {
			continue
		}
		if b != 0 {
			t.Fatalf("%s: the oracle is slow on this text and the number of its spans grows with the run (%d, %d, %d, %d spans for %d pieces and each %d more); the test has no expected value for such a text, so change the text",
				name, len(s[0]), len(s[1]), len(s[2]), len(s[3]), k, d)
		}
		fits := true
		want := make([]f47Span, count)
		for i := range want {
			var ok bool
			want[i], ok = f47Grow([4]f47Span{s[0][i], s[1][i], s[2][i], s[3][i]}, steps)
			fits = fits && ok
		}
		if !fits {
			continue
		}
		if !f47Equal(got, want) {
			t.Fatalf("%s:\n got  %v\n want %v", name, got, want)
		}
		return "derived"
	}
	t.Fatalf("%s: the oracle is slow on this text and its spans follow no period of 1 to 64 pieces", name)
	return ""
}

// f47Limit is the time limit for one text of 200 KB. With the expected change
// the slowest text takes about 0.2 s on the build Mac and the released code
// takes 38 s to 107 s on its 6 slow rows, so 2 s is about 10 times away from
// both. A text gets 3 tries, so a short stall of the machine does not fail it.
const f47Limit = 2 * time.Second

// For each row, 200 KB of its repeated start is searched in under the limit,
// and the spans are the spans of the oracle (f47CheckLong).
// This test is the last one of the file: it stops at the first slow text, and
// the search that it gave up ends with the test program.
func TestF47Time(t *testing.T) {
	const size = 200 << 10
	var worst time.Duration
	worstName := ""
	ways := map[string]int{}
	spans := 0
	for i, f := range f47Forms {
		for j, r := range f47Long(f) {
			n := r.reps(size)
			s := r.text(n)
			if len(s) < size {
				t.Fatalf("row %d text %d has %d bytes", i, j, len(s))
			}
			name := fmt.Sprintf("row %d (%s, start %q) text %d", i, f47Table[i].kind, f.start, j)
			best := f47Limit
			var got []span
			for try := 0; try < 3 && best >= f47Limit; try++ {
				type result struct {
					spans []span
					d     time.Duration
				}
				done := make(chan result, 1)
				go func() {
					t0 := time.Now()
					found := findSecrets(s)
					done <- result{found, time.Since(t0)}
				}()
				select {
				case res := <-done:
					best, got = min(best, res.d), res.spans
				case <-time.After(f47Limit):
				}
			}
			if best >= f47Limit {
				t.Fatalf("%s: %d bytes are not searched in %v (3 tries)", name, len(s), f47Limit)
			}
			if best > worst {
				worst, worstName = best, name
			}
			ways[f47CheckLong(t, name, r, n, got)]++
			spans += len(got)
		}
	}
	t.Logf("slowest text: %v, %s", worst.Round(time.Millisecond), worstName)
	t.Logf("%d spans; texts compared with the oracle on the same text: %d; with each span derived from short texts: %d",
		spans, ways["oracle"], ways["derived"])
	if ways["oracle"] < 100 || ways["derived"] < 20 || spans < 50000 {
		t.Errorf("the long texts are too weak: %v, %d spans", ways, spans)
	}
}
