// Package owner makes, confirms and finds owner-input records (LLD 4.2, 4.3).
package owner

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// Flatten is step 1 of cleaning (4.2).
func Flatten(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == 0x2028 || r == 0x2029 {
			return ' '
		}
		return r
	}, s)
	return strings.Trim(spaces.ReplaceAllString(s, " "), " ")
}

var spaces = regexp.MustCompile(` {2,}`)

// reserved holds the reserved strings of 4.2 step 2 without "[q:", which stays
// in owner words so that a typed tag is readable.
var reserved = regexp.MustCompile(`(?i)pa-r[0-9a-f]{8}|` + quoteAll("[plot armor]", "critical (always follow)",
	"all projects (common", "index (open one", "open handoff notes", "waiting for the owner", "how to use plot armor",
	"plot-armor:begin", "plot-armor:end", "<system-reminder", "</system-reminder", "<!--", "-->"))

func quoteAll(items ...string) string {
	for i, s := range items {
		items[i] = regexp.QuoteMeta(s)
	}
	return strings.Join(items, "|")
}

// delivery is the reserved strings of 4.2 step 2 with "[q:".
var delivery = regexp.MustCompile(reserved.String() + `|\[q:`)

// Deliver cleans a stored field before it goes into a block line (I18). It does
// not mask secrets: that is done at write time.
func Deliver(s string) string { return delivery.ReplaceAllString(Flatten(s), "[x]") }

// clean is the cleaning of owner words (4.2).
func clean(s string) string { return mask(reserved.ReplaceAllString(Flatten(s), "[x]")) }

// Clean makes text that code takes from a file safe to store (4.2).
func Clean(s string) string { return tagOpen.ReplaceAllString(clean(s), "[x]") }

// tagOpen is the start of a question tag, in any letter case.
var tagOpen = regexp.MustCompile(`(?i)\[q:`)

// Mask replaces each B.1 secret of s.
func Mask(s string) string { return mask(s) }

// secret is one row of B.1. before lists the chars that must not precede a
// match; after those that must not follow it.
type secret struct {
	kind   string
	re     *regexp.Regexp
	group  int
	before string
	after  string
	// The 2 fields below are set only in the search of B.1a.
	escaped bool // the letter of a written escape does not refuse a match
	quote   int  // the quote rules of this row
}

// The rows that take a password with a quote mark inside.
const (
	noQuote  = iota
	spoken   // "password is": rule 2
	assigned // the last row: rules 1 and 2
)

const (
	digits = "0123456789"
	alnum  = digits + "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	token  = alnum + "_-"
)

func row(kind, re string, group int, before string) secret {
	return secret{kind: kind, re: regexp.MustCompile(re), group: group, before: before}
}

var secrets = []secret{
	row("aws", `(?:AKIA|ASIA)[0-9A-Z]{16}`, 0, token),
	row("github", `gh[pousr]_[A-Za-z0-9]{20,}`, 0, token),
	row("github", `github_pat_[A-Za-z0-9_]{20,}`, 0, token),
	row("slack", `xox[abprs]-[A-Za-z0-9-]{10,}`, 0, token),
	row("anthropic", `sk-ant-[A-Za-z0-9_-]{16,}`, 0, token),
	row("openai", `sk-[A-Za-z0-9_-]{16,}`, 0, token),
	row("google", `AIza[0-9A-Za-z_-]{35}`, 0, token),
	row("jwt", `eyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`, 0, token),
	row("pem", `(?s)-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY-----.*?-----END [A-Z0-9 ]{0,40}PRIVATE KEY-----`, 0, ""),
	row("url", `(?i)\b[a-z][a-z0-9+.-]{1,20}://[^\s/:@]{1,100}:([^\s/@]{3,200})@`, 1, ""),
	row("secret", `(?i)\bauthorization["']?\s*[:=]\s*["']?(?:bearer|basic)\s+([A-Za-z0-9._~+/=-]{8,})`, 1, ""),
	row("stripe", `(?:[sr]k|pk)_(?:live|test)_[A-Za-z0-9]{16,}`, 0, token),
	row("stripe", `whsec_[A-Za-z0-9]{24,}`, 0, token),
	row("gitlab", `gl(?:pat|dt|rt|cbt|ptt)-[A-Za-z0-9_-]{20,}`, 0, token),
	row("huggingface", `hf_[A-Za-z0-9]{30,}`, 0, token),
	{kind: "telegram", re: regexp.MustCompile(`\d{8,10}:AA[A-Za-z0-9_-]{33}`), before: alnum, after: token},
	row("slack", `https://hooks\.slack\.com/(?:services|workflows|triggers)/([A-Za-z0-9/_-]{20,})`, 1, ""),
	// RE2 stops at 1000 repeats, so the 2000 of B.1 has no upper bound here.
	row("cookie", `(?i)\b(?:set-)?cookie["']?[ \t]*:[ \t]*([^\n"']{8,})`, 1, ""),
	row("cli", `\b(?:mysql|mysqldump|mysqladmin|mariadb)\b[^\n|;&]{0,200}?\s-p([^\s"']{3,200})`, 1, ""),
	row("cli", `\bcurl\b[^\n|;&]{0,300}?\s(?:-u|--user)[ =]+["']?[^\s:"']{1,100}:([^\s"']{3,200})`, 1, ""),
	row("secret", "(?i)\\b(?:password|passwd|passphrase|passcode)[ \\t]+(?:is|was|:|=>|->)[ \\t]+[\"'\\x60]?([^\\s\"'\\x60,;]{8,200})", 1, ""),
	row("secret", "(?i)(?:password|passwd|passphrase|secret(?:[_-]?key)?|token|api[_-]?key|apikey|access[_-]?key|private[_-]?key)[\"']?\\s*[:=][ \\t]*(?:bearer[ \\t]+)?(\"[^\"\\n]{1,200}\"|'[^'\\n]{1,200}'|[^\\s\"'\\x60,;]+)", 1, ""),
}

// additions is the second search of B.1a, row by row of secrets. A row with no
// re finds nothing more than in the 0.25 search.
var additions = func() []secret {
	const (
		escape = `\\(?-i:[nrtfb])` // a written escape
		value  = "[^\\s\"'\\x60,;]"
	)
	out := make([]secret, len(secrets))
	for i, p := range secrets {
		re := p.re.String()
		switch {
		case p.before != "": // (a)
			p.escaped = true
			out[i] = p
			continue
		case p.kind == "cookie": // (b), and the value ends before a backslash
			re = strings.Replace(re, `\b`, escape, 1)
			re = strings.Replace(re, `[^\n"']`, `[^\n"'\\]`, 1)
		case strings.Contains(re, `\b`): // (b)
			re = strings.Replace(re, `\b`, `(?:\b|`+escape+`)`, 1)
			if p.kind == "secret" && strings.HasSuffix(re, value+"{8,200})") {
				p.quote = spoken
				re = strings.TrimSuffix(re, "{8,200})") + "{3,200})"
			}
		case i == len(secrets)-1:
			p.quote = assigned
			// A quote mark alone gives the place of a value that only rule 1 reads.
			re = strings.TrimSuffix(re, ")") + `|["'])`
		default:
			continue
		}
		p.re = regexp.MustCompile(re)
		out[i] = p
	}
	return out
}()

// assignedAt is the last row of 0.25 at one place.
var assignedAt = regexp.MustCompile("^(?:" + secrets[len(secrets)-1].re.String() + ")")

var (
	lettersOnly = regexp.MustCompile(`^[A-Za-z_.]+$`)
	codeStart   = regexp.MustCompile(`^[A-Za-z_][\w.]*[(\[]`)
	placeholder = regexp.MustCompile(`^(?:\$\{?\w+\}?|<[A-Za-z_ -]*>|\{\{.*\}\})$`)
)

// valueOK is the value filter of B.2.
func valueOK(v string) bool {
	return len([]rune(v)) >= 8 && strings.Trim(v, digits) != "" && !lettersOnly.MatchString(v) &&
		!codeStart.MatchString(v) && !placeholder.MatchString(v)
}

// HasReserved reports a reserved string of 4.2 step 2 in a model-written field.
func HasReserved(s string) bool {
	return reserved.MatchString(s) || strings.Contains(strings.ToLower(s), "[q:")
}

// SecretKind is the kind of the first B.1 secret in s, or "".
func SecretKind(s string) string {
	if spans := findSecrets(s); len(spans) > 0 {
		return spans[0].kind
	}
	return ""
}

type span struct {
	from, to int
	kind     string
}

// refuses reports a match at s[start:end] with a refused byte beside it.
func (p secret) refuses(s string, start, end int) bool {
	return p.refusedAt(s, start) ||
		(end < len(s) && strings.IndexByte(p.after, s[end]) >= 0)
}

// refusedAt reports that the byte before start refuses a match there.
func (p secret) refusedAt(s string, start int) bool {
	if start == 0 || strings.IndexByte(p.before, s[start-1]) < 0 {
		return false
	}
	return !p.escaped || start < 2 || s[start-2] != '\\' || strings.IndexByte("nrtfb", s[start-1]) < 0
}

// nextStart is the next start after a refused match that the before rule
// permits: each start that is left out has a refused byte in front of it.
func (p secret) nextStart(s string, start int) int {
	pos := start + 1
	for pos < len(s) && p.refusedAt(s, pos) {
		pos++
	}
	return pos
}

// findSecrets gives the B.1 secrets of s by start, longest first: the spans of
// the 0.25 search and of the search with the rules of B.1a.
func findSecrets(s string) []span {
	var spans []span
	// Without a backslash or a quote mark, B.1a finds nothing more.
	more := strings.ContainsAny(s, `\"'`)
	for i, p := range secrets {
		spans = p.search(spans, s)
		if q := additions[i]; more && q.re != nil {
			spans = q.search(spans, s)
		}
	}
	// Stable: at an equal start and length the first table row wins.
	slices.SortStableFunc(spans, func(a, b span) int { return cmp.Or(a.from-b.from, b.to-a.to) })
	// A span that both searches of a row found stands twice, side by side.
	return slices.Compact(spans)
}

// search appends the spans of one row to spans.
func (p secret) search(spans []span, s string) []span {
	var chain quoteChain
	for pos := 0; pos < len(s); {
		m := p.re.FindStringSubmatchIndex(s[pos:])
		if m == nil {
			break
		}
		start := pos + m[0]
		if p.refuses(s, start, pos+m[1]) {
			pos = p.nextStart(s, start)
			continue
		}
		v := matched{from: pos + m[2*p.group], to: pos + m[2*p.group+1], next: pos + m[1]}
		v, ok := p.quotedForm(s, start, v)
		if ok {
			v, ok = p.joinQuotes(s, start, v, &chain)
		}
		pos = v.next
		if !ok {
			continue
		}
		if sp, ok := p.spanOf(s, v); ok {
			spans = append(spans, sp)
		}
	}
	return spans
}

// matched is the value of one match and the place where the search goes on.
type matched struct {
	from, to, next int
	quoted         bool // rule 1 gave the value
}

// quotedForm is rule 1: a quoted value that holds a written escape. It reports
// false when the last row has no value at this place.
func (p secret) quotedForm(s string, start int, v matched) (matched, bool) {
	if p.quote != assigned {
		return v, true
	}
	if q := quotedEnd(s, v.from); q > 0 && valueOK(s[v.from+1:q-1]) {
		return matched{from: v.from + 1, to: q - 1, next: q, quoted: true}, true
	}
	o := assignedAt.FindStringSubmatchIndex(s[start:])
	if o == nil {
		return matched{next: v.from + 1}, false
	}
	return matched{from: start + o[2], to: start + o[3], next: start + o[1]}, true
}

// joinQuotes is rules 2 and 3: quote marks inside an unquoted value. It reports
// false when the value of "password is" stays too short.
func (p secret) joinQuotes(s string, start int, v matched, chain *quoteChain) (matched, bool) {
	if p.quote == noQuote || v.quoted || s[v.from] == '"' || s[v.from] == '\'' {
		return v, true
	}
	if utf8.RuneCountInString(s[v.from:v.to]) >= 3 {
		if e := chain.end(s, v.to); e > v.to && p.longOK(s[v.from:e]) {
			v.to, v.next = e, e
		}
	}
	// The row of "password is" takes a shorter first part than 0.25.
	if p.quote == spoken && utf8.RuneCountInString(s[v.from:v.to]) < 8 {
		v.next = start + 1
		return v, false
	}
	return v, true
}

// spanOf is the span to mask for v: a secret value loses its quotes and must
// pass B.2, and a masked value is left out.
func (p secret) spanOf(s string, v matched) (span, bool) {
	from, to := v.from, v.to
	if p.kind == "secret" && !v.quoted {
		if to-from >= 2 && (s[from] == '"' || s[from] == '\'') && s[to-1] == s[from] {
			from, to = from+1, to-1
		}
		if !valueOK(s[from:to]) {
			return span{}, false
		}
	}
	if w := s[from:to]; strings.HasPrefix(w, "[REDACTED") || strings.HasPrefix(w, "[redacted]") {
		return span{}, false
	}
	return span{from, to, p.kind}, true
}

// quotedEnd is the end of the quoted form of rule 1 at s[at:], or 0. The form
// is "(?:[^"\\\n]|\\[^\n]){1,200}" or the same with '. It is read by hand:
// the regex of it is large and slow.
func quotedEnd(s string, at int) int {
	q := s[at]
	if q != '"' && q != '\'' {
		return 0
	}
	for i, n := at+1, 0; i < len(s) && n <= 200; n++ {
		switch s[i] {
		case q:
			if n == 0 {
				return 0
			}
			return i + 1
		case '\n':
			return 0
		case '\\':
			if i++; i == len(s) || s[i] == '\n' {
				return 0
			}
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	return 0
}

// quoteChain holds the last value of rule 2: each joining quote mark in
// [from, to) leads to the end to, so a long value is read only once.
type quoteChain struct{ from, to int }

// end is the end of the value that stops at i, with each joining quote mark
// and the value chars after it.
func (c *quoteChain) end(s string, i int) int {
	if !joins(s, i) {
		return i
	}
	if i >= c.from && i < c.to {
		return c.to
	}
	e := i
	for joins(s, e) {
		for e++; e < len(s) && strings.IndexByte("\t\n\f\r \"'`,;", s[e]) < 0; e++ {
		}
	}
	c.from, c.to = i, e
	return e
}

// joins reports a quote mark at s[i] with a safe char on each side.
func joins(s string, i int) bool {
	const safe = alnum + "!@#%^&*"
	return i > 0 && i+1 < len(s) && (s[i] == '"' || s[i] == '\'') &&
		strings.IndexByte(safe, s[i-1]) >= 0 && strings.IndexByte(safe, s[i+1]) >= 0
}

// longOK is rule 3: v passes B.2 as it is and with each quote mark taken out.
// The checks on the start and the end of v come first: they refuse a long
// value without a pass over all of it.
func (p secret) longOK(v string) bool {
	if p.quote == spoken && (len(v) > 200*utf8.UTFMax || utf8.RuneCountInString(v) > 200) {
		return false
	}
	// No quote mark of v stands beside a brace, so these are the same without them.
	if strings.HasPrefix(v, "{{") && strings.HasSuffix(v, "}}") {
		return false
	}
	// codeStart on v without its quote marks, read only as far as it can match.
	for i := 0; i < len(v); i++ {
		if c := v[i]; c == '(' || c == '[' {
			if i > 0 && strings.IndexByte(digits+".", v[0]) < 0 {
				return false
			}
			break
		} else if strings.IndexByte(alnum+"_.\"'", c) < 0 {
			break
		}
	}
	return valueOK(v) && valueOK(quoteMarks.Replace(v))
}

var quoteMarks = strings.NewReplacer(`"`, "", "'", "")

// mask replaces each B.1 secret with [REDACTED:<kind>].
func mask(s string) string {
	spans := findSecrets(s)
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

// Norm is norm(s) of the Terms table.
func Norm(s string) string { return store.Norm(s) }

func textSHA(words string) string { return store.TextSHA(words) }
