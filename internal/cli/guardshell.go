package cli

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// shellNest bounds the groups and substitutions inside one another that
// shellParser reads.
const shellNest = 100

// shellParser finds the simple commands of a Bash call: also those in a group,
// a loop, a substitution or a double-quoted text. It runs nothing and expands
// nothing. Text in quotes, in a comment or in a here-document is no command.
type shellParser struct {
	text     string
	at, nest int
	from     int // the first command of the open pipeline, by place in commands
	commands []shellCommand
	docs     []shellDoc // the here-documents and the words of redirects
	waiting  []hereDoc  // here-documents that start at the next line
	bad      bool       // the text is no whole command: a quote or a group has no end
}

type shellCommand struct {
	words []string // without their quotes
	from  int      // the first command of its pipeline, by place in commands
}

type shellDoc struct {
	text string
	of   int // the place of its command in commands, or of one just before it
}

type hereDoc struct {
	end          string
	tabs, quoted bool // <<-, and an end word in quotes
	of           int
}

// parseShell reads text; ok is false when it is no whole command.
func parseShell(text string) (p *shellParser, ok bool) {
	p = &shellParser{text: text}
	p.list("")
	return p, !p.bad && len(p.waiting) == 0
}

func (p *shellParser) more() bool { return p.at < len(p.text) && !p.bad }

func (p *shellParser) has(s string) bool {
	return p.at <= len(p.text) && strings.HasPrefix(p.text[p.at:], s)
}

// inner reads a list up to its end sign, which it takes.
func (p *shellParser) inner(end string) {
	if p.nest++; p.nest > shellNest {
		p.bad = true
		return
	}
	p.list(end)
	p.nest--
}

// list reads commands up to end, or to the end of the text for "".
func (p *shellParser) list(end string) {
	var words []string
	cases := 0 // the open case parts: in one, a ) ends a pattern
	// The pipeline that is open: the loops and groups in it, and if its last sign
	// was a pipe. A group after a pipe reads from it: all its commands belong to it.
	open, piped := 0, false
	if outer := p.from; outer < len(p.commands) {
		open = 1
	} else {
		defer func() { p.from = outer }()
	}
	flush := func() {
		if len(words) > 0 {
			p.commands = append(p.commands, shellCommand{words, p.from})
			piped = false
		}
		words = nil
	}
	endPipe := func() { // the end of a pipeline, but not in a loop or a group
		flush()
		if open == 0 && !piped {
			p.from = len(p.commands)
		}
	}
	for p.more() {
		switch c := p.text[p.at]; {
		case end != "" && p.has(end) && cases == 0:
			p.at++
			flush()
			return
		case c == '\n':
			p.at++
			endPipe()
			p.hereDocs()
		case c == ' ' || c == '\t' || c == '\r':
			p.at++
		case c == '\\' && p.has("\\\n"):
			p.at += 2
		case c == '#':
			for p.more() && p.text[p.at] != '\n' {
				p.at++
			}
		case c == '&' && p.has("&>"):
			p.at++
		case c == '<' || c == '>':
			p.redirect()
		case c == '|' && !p.has("||"):
			p.at++
			flush()
			piped = true
			if p.has("&") {
				p.at++
			}
		case c == ';' || c == '&' || c == '|' || c == ')':
			p.at++
			if c == '|' {
				p.at++
			}
			endPipe()
		case p.has("(("):
			p.at += 2
			p.arithmetic(false)
		case c == '(':
			p.at++
			flush()
			p.inner(")")
			piped = false
		default:
			word, _ := p.word()
			// The number of a stream belongs to the redirect after it.
			if (p.has("<") || p.has(">")) && strings.Trim(word, "0123456789") == "" {
				continue
			}
			if !slices.ContainsFunc(words, func(w string) bool { return !slices.Contains(keywords, w) }) {
				switch word { // as the first word of a command
				case "case":
					cases++
					open++
				case "esac":
					cases = max(0, cases-1)
					open = max(0, open-1)
				case "if", "for", "while", "until", "select", "{":
					open++
				case "fi", "done", "}":
					open = max(0, open-1)
				}
			}
			words = append(words, word)
		}
	}
	flush()
	if end != "" {
		p.bad = true
	}
}

// redirect reads a redirect and its word, which is no word of the command.
func (p *shellParser) redirect() {
	if p.has("<(") || p.has(">(") {
		p.at += 2
		p.inner(")")
		return
	}
	doc, tabs := p.has("<<") && !p.has("<<<"), p.has("<<-")
	p.at += len(redirectSign.FindString(p.text[p.at:]))
	for p.more() && (p.text[p.at] == ' ' || p.text[p.at] == '\t') {
		p.at++
	}
	if !p.more() || strings.IndexByte("\r\n;&|()<>", p.text[p.at]) >= 0 {
		return // such as 2>&-, or a sign that list reads
	}
	of := len(p.commands)
	word, quoted := p.word()
	if doc {
		p.waiting = append(p.waiting, hereDoc{word, tabs, quoted, of})
	} else {
		p.docs = append(p.docs, shellDoc{word, of}) // <<< gives a text; a file name does no harm
	}
}

// hereDocs reads the here-documents that the last line named. In one whose end
// word has no quotes the shell runs the substitutions.
func (p *shellParser) hereDocs() {
	waiting := p.waiting
	p.waiting = nil
	for _, doc := range waiting {
		from, to := p.at, -1
		for p.at < len(p.text) && to < 0 {
			line, _, _ := strings.Cut(p.text[p.at:], "\n")
			start := p.at
			p.at = min(p.at+len(line)+1, len(p.text))
			if doc.tabs {
				line = strings.TrimLeft(line, "\t")
			}
			if line == doc.end {
				to = start
			}
		}
		if to < 0 {
			p.bad = true
			return
		}
		body := p.text[from:to]
		p.docs = append(p.docs, shellDoc{body, doc.of})
		if !doc.quoted {
			p.sub(body, func(q *shellParser) { q.double("") })
		}
	}
}

// sub reads another text into the commands of p.
func (p *shellParser) sub(text string, read func(*shellParser)) {
	if p.nest >= shellNest {
		p.bad = true
		return
	}
	q := &shellParser{text: text, nest: p.nest + 1, from: p.from, commands: p.commands, docs: p.docs}
	read(q)
	p.commands, p.docs = q.commands, q.docs
	p.bad = p.bad || q.bad || len(q.waiting) > 0
}

// word reads one word and gives it without its quotes. quoted says that a part
// of it had quotes.
func (p *shellParser) word() (word string, quoted bool) {
	var out strings.Builder
	for p.more() {
		c := p.text[p.at]
		switch {
		case strings.IndexByte(" \t\r\n;&|<>()", c) >= 0:
			return out.String(), quoted
		case c == '\'':
			quoted = true
			body, _, ok := strings.Cut(p.text[p.at+1:], "'")
			p.bad = p.bad || !ok
			out.WriteString(body)
			p.at += len(body) + 2
		case p.has("$'"):
			quoted = true
			p.at += 2
			out.WriteString(p.ansi())
		case c == '"' || p.has(`$"`):
			quoted = true
			p.at += strings.IndexByte(p.text[p.at:], '"') + 1
			out.WriteString(p.double(`"`))
		case c == '\\' && p.at+1 < len(p.text):
			quoted = true
			if p.text[p.at+1] != '\n' {
				out.WriteByte(p.text[p.at+1])
			}
			p.at += 2
		default:
			out.WriteString(p.plain(false))
		}
	}
	return out.String(), quoted
}

// plain takes one sign that is no quote, or a whole expansion. inDouble says that
// it is in double quotes.
func (p *shellParser) plain(inDouble bool) string {
	from := p.at
	switch {
	case p.has("$(("):
		p.at += 3
		p.arithmetic(inDouble)
	case p.has("$("):
		p.at += 2
		p.inner(")")
	case p.has("${"):
		p.at += 2
		p.brace(inDouble)
	case p.has("$$"):
		p.at += 2
	case p.text[p.at] == '`':
		p.backtick()
	default:
		p.at++
	}
	return p.text[from:min(p.at, len(p.text))]
}

// backtick reads a `...` part.
func (p *shellParser) backtick() {
	var body strings.Builder
	for p.at++; p.at < len(p.text) && p.text[p.at] != '`'; p.at++ {
		if p.text[p.at] == '\\' && p.at+1 < len(p.text) {
			p.at++
			if strings.IndexByte("$`\\", p.text[p.at]) < 0 {
				body.WriteByte('\\')
			}
		}
		body.WriteByte(p.text[p.at])
	}
	p.bad = p.bad || p.at >= len(p.text)
	p.at++
	p.sub(body.String(), func(q *shellParser) { q.list("") })
}

// arithmetic reads up to the )) that ends it. A text such as $((a); b), which is
// a substitution, counts as bad: to read it a second time could cost too much.
func (p *shellParser) arithmetic(inDouble bool) {
	if p.nest++; p.nest > shellNest {
		p.bad = true
	}
	for open := 0; p.more(); {
		switch p.text[p.at] {
		case '(':
			open++
			p.at++
		case ')':
			if open == 0 {
				p.bad = !p.has("))")
				p.at += 2
				p.nest--
				return
			}
			open--
			p.at++
		default:
			p.plain(inDouble)
		}
	}
	p.bad = true
}

// brace reads the rest of a ${...}. In double quotes a single quote is a plain
// sign, but not in a pattern.
func (p *shellParser) brace(inDouble bool) {
	if p.nest++; p.nest > shellNest {
		p.bad = true
	}
	quotes := !inDouble || bracePattern.MatchString(p.text[p.at:])
	for p.more() {
		switch c := p.text[p.at]; {
		case c == '}':
			p.at++
			p.nest--
			return
		case c == '\\':
			p.at += 2
		case c == '\'' && quotes:
			body, _, ok := strings.Cut(p.text[p.at+1:], "'")
			p.bad = p.bad || !ok
			p.at += len(body) + 2
		case c == '"':
			p.at++
			p.double(`"`)
		default:
			p.plain(inDouble)
		}
	}
	p.bad = true
}

// double reads a text with the rules of double quotes up to end, which it takes.
func (p *shellParser) double(end string) string {
	var out strings.Builder
	for p.more() {
		switch {
		case end != "" && p.has(end):
			p.at++
			return out.String()
		case p.text[p.at] == '\\' && p.at+1 < len(p.text):
			next := p.text[p.at+1]
			if strings.IndexByte("$`\"\\\n", next) < 0 {
				out.WriteByte('\\')
			}
			if next != '\n' {
				out.WriteByte(next)
			}
			p.at += 2
		default:
			out.WriteString(p.plain(true))
		}
	}
	p.bad = p.bad || end != ""
	return out.String()
}

// ansi reads the rest of a $'...' text.
func (p *shellParser) ansi() string {
	var out strings.Builder
	for ; p.at < len(p.text); p.at++ {
		c := p.text[p.at]
		if c == '\'' {
			p.at++
			return out.String()
		}
		if c == '\\' && p.at+1 < len(p.text) {
			p.at++
			switch c = p.text[p.at]; c {
			case 'n', 'r':
				c = '\n'
			case 't':
				c = '\t'
			}
		}
		out.WriteByte(c)
	}
	p.bad = true
	return out.String()
}

var (
	noQuotes     = strings.NewReplacer("\\\n", "", `\`, "", `'`, "", `"`, "")
	redirectSign = regexp.MustCompile(`^(?:<<<|<<-|<<|<>|<&|>>\||>>|>&|>\||<|>)`)
	// An expansion with a pattern: ${x%...}, ${x#...} or ${x/...}.
	bracePattern = regexp.MustCompile(`^!?(?:\w{1,99}|[@*])(?:\[[^\]]{0,99}\])?[%#/]`)
	assignment   = regexp.MustCompile(`(?s)^([A-Za-z_][A-Za-z0-9_]*)(\+?)=(.*)$`)
	// A program that can run a text of its own language or as a command.
	textRunner = regexp.MustCompile(`^(?:ssh|su|script|watch|parallel|osascript|tclsh|expect|g?awk|(?:python|perl|ruby|node|php|lua)[\d.]*)$`)

	keywords = []string{"if", "then", "elif", "else", "while", "until", "do", "!", "{", "coproc"}
	shells   = []string{"sh", "bash", "zsh", "dash", "ksh", "csh", "tcsh", "fish"}
	// These print, search or store their words and run none.
	talkers = []string{"echo", "printf", "grep", "egrep", "fgrep", "rg", "git", "gh"}
	// The wrapper words, each with its options that take the next word.
	wrappers = map[string][]string{"env": {"-u", "-P", "-C"}, "command": nil, "exec": {"-a"}, "nohup": nil,
		"time": {"-f", "-o"}, "xargs": {"-n", "-I", "-P", "-L", "-s", "-E", "-J", "-R", "-S", "-d", "-a"}}
)

// shellRunsPA is true when a Bash command runs pa act or pa hook on the live
// store. elsewhere says that a PA_HOME word aims it at another one. A text that
// is no whole command is read by runsPA, which trusts no quote. A call that costs
// too much counts as true: past its time limit the hook would allow it.
func (g guardPaths) shellRunsPA(text string, elsewhere bool, depth int) bool {
	bare := text
	if strings.ContainsAny(text, `'"\`) {
		bare = noQuotes.Replace(text) // the shell reads a'c't as act
	}
	if depth > shellDepth || !strings.Contains(bare, "act") && !strings.Contains(bare, "hook") {
		return false
	}
	if *g.budget -= len(text); *g.budget < 0 {
		return true
	}
	p, ok := parseShell(text)
	if !ok {
		return g.runsPA(text, elsewhere, depth)
	}
	docs := map[int][]string{}
	for _, doc := range p.docs {
		docs[doc.of] = append(docs[doc.of], doc.text)
	}
	// input reads the words and the here-documents of a pipeline as commands. next
	// is the first place that no shell before it has read.
	next := map[bool]int{}
	input := func(from, to int, away bool) bool {
		runs := func(part string) bool { return g.shellRunsPA(part, away, depth+1) }
		for i := max(from, next[away]); i <= to; i++ {
			if i < len(p.commands) && slices.ContainsFunc(p.commands[i].words, runs) || slices.ContainsFunc(docs[i], runs) {
				return true
			}
		}
		next[away] = max(next[away], to)
		return false
	}
	for i, c := range p.commands {
		words, away := g.front(c.words, elsewhere)
		if len(words) == 0 {
			continue
		}
		if g.commandRunsPA(words, away, depth) || readsCommands(words) && input(c.from, i, away) {
			return true
		}
	}
	// A command makes the whole text of a shell: bash -c "$(cat <<E ...)".
	made := depth > 0 && (strings.HasPrefix(text, "$(") || strings.HasPrefix(text, "`"))
	return made && input(0, len(p.commands), elsewhere)
}

// readsCommands is true for a shell or source that reads a pipe, a here-document
// or a process substitution, and no script file.
func readsCommands(words []string) bool {
	name := filepath.Base(words[0])
	if name == "source" || name == "." {
		return len(words) == 1 || strings.HasPrefix(words[1], "/dev/")
	}
	if !slices.Contains(shells, name) {
		return false
	}
	_, reads := shellText(words[1:])
	return reads
}

// shellText reads the words after a shell: the text of its option -c, or reads
// when it takes its commands from the standard input.
func shellText(words []string) (text string, reads bool) {
	given, stdin := false, false
	// At most 50 options: many shell words in one command could make this slow.
	for n := 0; n < 50 && len(words) > 0 && words[0] != "" && (words[0][0] == '-' || words[0][0] == '+'); n++ {
		option := words[0]
		words = words[1:]
		if option == "--" || option == "-" {
			break
		}
		long := strings.HasPrefix(option, "--")
		given = given || !long && strings.Contains(option, "c")
		stdin = stdin || !long && strings.Contains(option, "s")
		if len(words) > 0 && (!long && strings.ContainsAny(option, "oO") || option == "--rcfile" || option == "--init-file") {
			words = words[1:] // the value of the option
		}
	}
	if given {
		return strings.Join(words[:min(1, len(words))], ""), false
	}
	return "", stdin || len(words) == 0 || strings.HasPrefix(words[0], "/dev/")
}

// commandRunsPA reads one command that has nothing in front of it.
func (g guardPaths) commandRunsPA(words []string, away bool, depth int) bool {
	name := filepath.Base(words[0])
	if len(words) > 1 && (name == "pa" || name == "plotarmor") && (words[1] == "act" || words[1] == "hook") {
		return !away
	}
	if slices.Contains(talkers, name) {
		return false
	}
	for i, word := range words { // a shell can stand behind another program: timeout 5 sh -c
		if !slices.Contains(shells, filepath.Base(word)) {
			continue
		}
		if text, _ := shellText(words[i+1:]); g.shellRunsPA(text, away, depth+1) {
			return true
		}
	}
	if name == "eval" {
		return g.shellRunsPA(strings.Join(words[1:], " "), away, depth+1)
	}
	return textRunner.MatchString(name) &&
		slices.ContainsFunc(words[1:], func(w string) bool { return g.runsPA(w, away, depth+1) })
}

// front drops the words in front of a command: a keyword, NAME=value and a
// wrapper word with its options. away says that PA_HOME aims at another store;
// the last word counts.
func (g guardPaths) front(words []string, away bool) (rest []string, elsewhere bool) {
	wrapper := "" // the last one: its options can also follow a NAME=value
	for len(words) > 0 {
		word := words[0]
		if m := assignment.FindStringSubmatch(word); m != nil {
			if m[1] == "PA_HOME" {
				// pa reads an empty value as the default; += is no exception.
				away = m[2] == "" && m[3] != "" && g.full(m[3]) != g.home
			}
			words = words[1:]
			continue
		}
		if word == "function" { // function name { ...
			words = words[min(2, len(words)):]
			continue
		}
		if wrapper != "" && strings.HasPrefix(word, "-") {
			if wrapper == "command" && strings.ContainsAny(word, "vV") {
				return nil, away // it only shows where the command is
			}
			if wrapper == "env" && (word == "-" || word == "-i" || word == "-uPA_HOME") {
				away = false // env takes the variable away: pa uses the default store
			}
			words = words[1:]
			if slices.Contains(wrappers[wrapper], word) && len(words) > 0 {
				if wrapper == "env" && word == "-u" && words[0] == "PA_HOME" {
					away = false
				}
				words = words[1:]
			}
			continue
		}
		name := filepath.Base(word)
		if _, ok := wrappers[name]; ok {
			wrapper = name
		} else if !slices.Contains(keywords, word) {
			return words, away
		}
		words = words[1:]
	}
	return nil, away
}
