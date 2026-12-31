package textrules

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
)

// Action is a row of the action table of the command-quote rule (11.1).
type Action string

// The rows: set (--priority, --scope, --project), the entry commands, link,
// link --decline and handoff done.
const (
	SetCritical     Action = "critical"
	SetImportant    Action = "important"
	SetNormal       Action = "normal"
	SetScopeAll     Action = "scope all"
	SetScopeProject Action = "scope project"
	SetProject      Action = "move"
	End             Action = "end"
	Restore         Action = "restore"
	Confirm         Action = "confirm"
	Reject          Action = "reject"
	Link            Action = "link"
	LinkDecline     Action = "link --decline"
	HandoffDone     Action = "done"
)

var actionPhrases = map[Action][]string{
	SetCritical:     {"critical"},
	SetImportant:    {"important"},
	SetNormal:       {"normal"},
	SetScopeAll:     {"all projects", "every project", "everywhere", "personal"},
	SetScopeProject: only,
	SetProject:      {"move"},
	End:             {"end", "archive", "drop", "retire"},
	Restore:         {"restore", "bring back", "reactivate"},
	Confirm:         {"confirm", "yes", "save", "ok", "okay", "approve", "accept"},
	Reject:          {"reject", "no", "don't", "don't save", "do not save", "discard"},
	Link:            {"link"},
	LinkDecline:     {"no link", "don't link", "do not link", "unlink"},
	HandoffDone:     {"done"},
}

// Command is what the words of the owner must order.
type Command struct {
	Action Action
	Number int64    // entry number of the target; not read for link and link --decline
	Prefix string   // prefix of the file of the target
	Shared bool     // the number is in more than one file of the chain's scope set
	Named  []string // name and prefix of the project: link, link --decline, set --project
}

const (
	typeFirst  = "type the command first, for example `end D17`"
	notCommand = "quote_not_owner_command"
	ambiguous  = "ambiguous_owner_words"
	tooLong    = "owner_words_too_long"
	marks      = ` ,.;:!"()`
)

var (
	digits = regexp.MustCompile(`[0-9]+`)
	// idForm is the "d" or "PREFIX-d" right before an entry number.
	idForm = regexp.MustCompile(`(?:^|[^a-z0-9])(?:([a-z][a-z0-9]*)-)?d$`)
)

// Quote is tests 2 and 3 of the command-quote rule (11.1) on the full words of
// one owner input. reason is "" when the words order c. say is set when the
// owner must type the command first.
func Quote(words string, c Command) (reason, say string) {
	// norm strips a final "?", so this test reads the words as typed.
	if strings.ContainsAny(words, "?？") {
		return "owner_question", typeFirst
	}
	s := owner.Norm(words)
	if len(strings.Fields(s)) > 40 {
		return tooLong, typeFirst
	}
	found, rest := matchActions(s)
	own := found[c.Action]
	end, reason := target(s, c, own)
	switch {
	case reason != "":
		return reason, ""
	case len(own) == 0 || len(found) > 1:
		return notCommand, ""
	case c.Action != Reject && c.Action != LinkDecline && Negative(rest):
		return ambiguous, ""
	case len(strings.Fields(s[:max(end, slices.Min(own))])) > 8:
		return tooLong, typeFirst
	}
	return "", ""
}

// matchActions finds the phrases of all rows, longest first. found holds, for
// each row that matches, where its phrases end in s. rest is s with each matched
// span blanked, so the offsets stay.
func matchActions(s string) (found map[Action][]int, rest string) {
	type phrase struct {
		text   string
		action Action
	}
	var phrases []phrase
	for a, list := range actionPhrases {
		for _, p := range list {
			phrases = append(phrases, phrase{p, a})
		}
	}
	slices.SortFunc(phrases, func(a, b phrase) int {
		return cmp.Or(cmp.Compare(len(b.text), len(a.text)), cmp.Compare(a.text, b.text))
	})
	found, rest = map[Action][]int{}, s
	var soft []int // yes, ok, okay
	for _, p := range phrases {
		for i := wordAt(rest, p.text); i >= 0; i = wordAt(rest, p.text) {
			end := i + len(p.text)
			rest = rest[:i] + strings.Repeat("|", len(p.text)) + rest[end:]
			if p.text == "yes" || p.text == "ok" || p.text == "okay" {
				soft = append(soft, end)
			} else {
				found[p.action] = append(found[p.action], end)
			}
		}
	}
	// They count for confirm only when no other row matches.
	others := len(found)
	if _, ok := found[Confirm]; ok {
		others--
	}
	if others == 0 && len(soft) > 0 {
		found[Confirm] = append(found[Confirm], soft...)
	}
	return found, rest
}

// target is test 2. end is where the entry number that counts ends in s, or 0
// for a command with no number. own is where the phrases of the command end.
func target(s string, c Command, own []int) (end int, reason string) {
	named := func(n string) bool { return n != "" && HasWord(s, n) }
	switch {
	case c.Action != Link && c.Action != LinkDecline && c.Action != SetProject:
		return number(s, c, own)
	case !slices.ContainsFunc(c.Named, named):
		return 0, notCommand
	case c.Action == SetProject:
		return number(s, c, own)
	}
	return 0, ""
}

// number is the entry number test of target.
func number(s string, c Command, own []int) (end int, reason string) {
	want := strconv.FormatInt(c.Number, 10)
	held, prefixed := false, false
	for _, at := range digits.FindAllStringIndex(s, -1) {
		i, j := at[0], at[1]
		if s[i:j] != want {
			continue
		}
		held = true
		form := idForm.FindStringSubmatch(s[:i])
		switch {
		case form == nil && !bare(s, i, j, own):
			continue
		case form == nil || form[1] == "": // a bare number or D<n>
		case form[1] != strings.ToLower(c.Prefix):
			return 0, notCommand
		default:
			prefixed = true
		}
		if end == 0 {
			end = j
		}
	}
	switch {
	case held && c.Shared && !prefixed:
		return 0, ambiguous
	case end == 0:
		return 0, notCommand
	}
	return end, ""
}

// bare reports that s[i:j] is the first token after one of the phrases that end
// at own. A token ends at white space, so the 17 of "17.5" or "17:30" is none.
func bare(s string, i, j int, own []int) bool {
	if after := strings.TrimLeft(s[j:], strings.TrimSpace(marks)); after != "" && after[0] != ' ' {
		return false
	}
	return slices.ContainsFunc(own, func(p int) bool { return p <= i && strings.Trim(s[p:i], marks) == "" })
}
