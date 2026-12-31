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

// span is where a match lies in the words.
type span struct{ start, end int }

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
	typeAlone  = "type the command alone, for example `end D17`"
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

// orderWords are the words that an order may hold beside its phrases, its number
// and its project (test 3b of 11.1). The entry under "" is for each command.
var orderWords = func() map[Action]map[string]bool {
	const setting = "set make mark to as "
	const linking = "this chat to project "
	m := map[Action]map[string]bool{"": set("yes ok okay please now thanks the entry rule decision task it")}
	for a, words := range map[Action]string{
		SetCritical: setting, SetImportant: setting, SetNormal: setting,
		SetScopeAll: setting + "for", SetScopeProject: setting + "keep for", SetProject: setting + "into project",
		Link: linking, LinkDecline: linking + "from", HandoffDone: "handoff note mark as",
	} {
		m[a] = set(words)
	}
	return m
}()

// Quote is tests 2, 3 and 3b of the command-quote rule (11.1) on the full words of
// one owner input. reason is "" when the words order c. say is set when the
// owner must type the command first, or alone.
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
	ids, reason := target(s, c, own)
	end := 0
	if len(ids) > 0 {
		end = ids[0].end
	}
	switch {
	case reason != "":
		return reason, ""
	case len(own) == 0 || len(found) > 1:
		return notCommand, ""
	case c.Action != Reject && c.Action != LinkDecline && Negative(rest):
		return ambiguous, typeAlone
	case len(strings.Fields(s[:max(end, slices.MinFunc(own, byEnd).end)])) > 8:
		return tooLong, typeFirst
	case !alone(s, rest, c, own, ids):
		return ambiguous, typeAlone
	}
	return "", ""
}

func byEnd(a, b span) int { return cmp.Compare(a.end, b.end) }

// alone is test 3b: the words hold the command and nothing else. rest is s with
// each phrase blanked, own are the phrases of the command, ids the accepted
// forms of the target number.
func alone(s, rest string, c Command, own, ids []span) bool {
	left := []byte(s)
	blank := func(m span) { copy(left[m.start:m.end], strings.Repeat(" ", m.end-m.start)) }
	for i := range left {
		if rest[i] != s[i] {
			left[i] = ' '
		}
	}
	inName := make([]bool, len(s))
	for _, m := range projectMatches(s, c) {
		blank(m)
		for i := m.start; i < m.end; i++ {
			inName[i] = true
		}
	}
	var said []string // the phrases of the command outside the project name
	for _, p := range own {
		if slices.Contains(inName[p.start:p.end], false) {
			said = append(said, s[p.start:p.end])
		}
	}
	soft := !slices.ContainsFunc(said, func(p string) bool { return !softYes(p) })
	for _, id := range ids {
		// Only a bare number starts with a digit: a prefix starts with a letter.
		if !soft || s[id.start] > '9' {
			blank(id)
		}
	}
	stray := func(w string) bool {
		w = strings.Trim(w, marks)
		return w != "" && !orderWords[""][w] && !orderWords[c.Action][w]
	}
	return !slices.ContainsFunc(strings.Fields(string(left)), stray) && onePhrase(c.Action, said)
}

// onePhrase is the count of the phrases that test 3b asks for.
func onePhrase(a Action, said []string) bool {
	switch a {
	case Reject:
		said = slices.DeleteFunc(said, func(p string) bool { return p == "no" })
		return len(said) == 1 && said[0] != "don't"
	case LinkDecline:
		return len(said) == 1
	}
	return len(said) > 0
}

// projectMatches are the has_word matches of the project name and prefix, for
// the commands that name a project.
func projectMatches(s string, c Command) (found []span) {
	if c.Action != Link && c.Action != LinkDecline && c.Action != SetProject {
		return nil
	}
	for _, n := range c.Named {
		item := owner.Norm(n)
		// A name of marks only is empty here, and no words can name it.
		for from := 0; item != ""; {
			i := strings.Index(s[from:], item)
			if i < 0 {
				break
			}
			start, end := from+i, from+i+len(item)
			lo := max(start-1, 0)
			if wordAt(s[lo:min(end+1, len(s))], item) == start-lo {
				found = append(found, span{start, end})
			}
			from = start + 1
		}
	}
	return found
}

func softYes(p string) bool { return p == "yes" || p == "ok" || p == "okay" }

// matchActions finds the phrases of all rows, longest first. found holds, for
// each row that matches, where its phrases lie in s. rest is s with each matched
// span blanked, so the offsets stay.
func matchActions(s string) (found map[Action][]span, rest string) {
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
	found, rest = map[Action][]span{}, s
	var soft []span // yes, ok, okay
	for _, p := range phrases {
		for i := wordAt(rest, p.text); i >= 0; i = wordAt(rest, p.text) {
			end := i + len(p.text)
			rest = rest[:i] + strings.Repeat("|", len(p.text)) + rest[end:]
			if softYes(p.text) {
				soft = append(soft, span{i, end})
			} else {
				found[p.action] = append(found[p.action], span{i, end})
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

// target is test 2. ids are the forms of the entry number that count, none for a
// command with no number. own are the phrases of the command.
func target(s string, c Command, own []span) (ids []span, reason string) {
	named := func(n string) bool { return owner.Norm(n) != "" && HasWord(s, n) }
	switch {
	case c.Action != Link && c.Action != LinkDecline && c.Action != SetProject:
		return number(s, c, own)
	case !slices.ContainsFunc(c.Named, named):
		return nil, notCommand
	case c.Action == SetProject:
		return number(s, c, own)
	}
	return nil, ""
}

// number is the entry number test of target.
func number(s string, c Command, own []span) (ids []span, reason string) {
	want := strconv.FormatInt(c.Number, 10)
	held, prefixed := false, false
	for _, at := range digits.FindAllStringIndex(s, -1) {
		i, j := at[0], at[1]
		if s[i:j] != want {
			continue
		}
		held = true
		start := i // of the number with its "d" or "PREFIX-d"
		form := idForm.FindStringSubmatchIndex(s[:i])
		switch {
		case form == nil && !bare(s, i, j, own):
			continue
		case form == nil: // a bare number
		case form[2] < 0: // D<n>
			start = i - 1
		case s[form[2]:form[3]] != strings.ToLower(c.Prefix):
			return nil, notCommand
		default:
			start, prefixed = form[2], true
		}
		ids = append(ids, span{start, j})
	}
	switch {
	case held && c.Shared && !prefixed:
		return nil, ambiguous
	case len(ids) == 0:
		return nil, notCommand
	}
	return ids, ""
}

// bare reports that s[i:j] is the first token after one of the phrases that end
// at own. A token ends at white space, so the 17 of "17.5" or "17:30" is none.
func bare(s string, i, j int, own []span) bool {
	if after := strings.TrimLeft(s[j:], strings.TrimSpace(marks)); after != "" && after[0] != ' ' {
		return false
	}
	return slices.ContainsFunc(own, func(p span) bool { return p.end <= i && strings.Trim(s[p.end:i], marks) == "" })
}
