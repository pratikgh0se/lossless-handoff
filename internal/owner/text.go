// Package owner makes, confirms and finds owner-input records (LLD 4.2, 4.3).
package owner

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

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
}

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
	return (start > 0 && strings.IndexByte(p.before, s[start-1]) >= 0) ||
		(end < len(s) && strings.IndexByte(p.after, s[end]) >= 0)
}

// nextStart is the next start after a refused match that the before rule
// permits: each start that is left out has a refused byte in front of it.
func (p secret) nextStart(s string, start int) int {
	pos := start + 1
	for pos < len(s) && strings.IndexByte(p.before, s[pos-1]) >= 0 {
		pos++
	}
	return pos
}

// findSecrets gives the B.1 secrets of s by start, longest first.
func findSecrets(s string) []span {
	var spans []span
	for _, p := range secrets {
		for pos := 0; pos < len(s); {
			m := p.re.FindStringSubmatchIndex(s[pos:])
			if m == nil {
				break
			}
			start, end := pos+m[0], pos+m[1]
			if p.refuses(s, start, end) {
				pos = p.nextStart(s, start)
				continue
			}
			from, to := pos+m[2*p.group], pos+m[2*p.group+1]
			pos = end
			if p.kind == "secret" {
				if to-from >= 2 && (s[from] == '"' || s[from] == '\'') && s[to-1] == s[from] {
					from, to = from+1, to-1
				}
				if !valueOK(s[from:to]) {
					continue
				}
			}
			if v := s[from:to]; strings.HasPrefix(v, "[REDACTED") || strings.HasPrefix(v, "[redacted]") {
				continue
			}
			spans = append(spans, span{from, to, p.kind})
		}
	}
	// Stable: at an equal start and length the first table row wins.
	slices.SortStableFunc(spans, func(a, b span) int { return cmp.Or(a.from-b.from, b.to-a.to) })
	return spans
}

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
