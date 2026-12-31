package cli

import (
	"math"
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
	commands [][]string // the words of each command, without their quotes
	docs     []shellDoc // the here-documents, also those of <<<
	owner    *int       // the place of the open command in commands, -1 until it ends
	pipe     int        // the first command that can read from another one, or -1
	write    int        // the last command that can write a script file, or -1
	prose    []string   // the .md, .txt and .log files that a redirect writes
	input    []string   // the files that a redirect reads
	waiting  []hereDoc  // here-documents that start at the next line
	bad      bool       // the text is no whole command: a quote or a group has no end
}

type shellDoc struct {
	text  string
	owner *int // the place of its command; -1 for the document of a group
}

type hereDoc struct {
	end          string
	tabs, quoted bool // <<-, and an end word in quotes
	owner        *int
}

// parseShell reads text; ok is false when it is no whole command.
func parseShell(text string) (p *shellParser, ok bool) {
	p = &shellParser{text: text, pipe: -1, write: -1}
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
	cases := 0       // the open case parts: in one, a ) ends a pattern
	started := false // the open command has a word that is no keyword
	outer, none := p.owner, -1
	defer func() { p.owner = outer }()
	p.owner = &none
	flush := func() {
		if len(words) > 0 {
			*p.owner = len(p.commands)
			if len(words) == 1 && words[0] == "exec" && p.write == len(p.commands) {
				p.write = math.MaxInt // exec > file: also each command after it writes there
			}
			p.commands = append(p.commands, words)
		}
		words, started = nil, false
		place := -1
		p.owner = &place
	}
	for p.more() {
		switch c := p.text[p.at]; {
		case end != "" && p.has(end) && cases == 0:
			p.at++
			flush()
			return
		case c == '\n':
			p.at++
			flush()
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
			if p.pipe < 0 {
				p.pipe = len(p.commands)
			}
			if p.has("&") {
				p.at++
			}
		case c == ';' || c == '&' || c == '|' || c == ')':
			p.at++
			if c == '|' {
				p.at++
			}
			flush()
		case p.has("(("):
			p.at += 2
			p.arithmetic(false)
		case c == '(':
			p.at++
			flush()
			p.inner(")")
		default:
			word, _ := p.word()
			// The number of a stream belongs to the redirect after it.
			if (p.has("<") || p.has(">")) && strings.Trim(word, "0123456789") == "" {
				continue
			}
			if !started && word == "case" {
				cases++
			} else if !started && word == "esac" {
				cases = max(0, cases-1)
			}
			started = started || !slices.Contains(keywords, word)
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
		p.pipe = 0 // also a command before it can read or write it
		p.inner(")")
		return
	}
	doc, tabs := p.has("<<") && !p.has("<<<"), p.has("<<-")
	sign := redirectSign.FindString(p.text[p.at:])
	p.at += len(sign)
	for p.more() && (p.text[p.at] == ' ' || p.text[p.at] == '\t') {
		p.at++
	}
	if !p.more() || strings.IndexByte("\r\n;&|()<>", p.text[p.at]) >= 0 {
		return // such as 2>&-, or a sign that list reads
	}
	word, quoted := p.word()
	switch {
	case doc:
		p.waiting = append(p.waiting, hereDoc{word, tabs, quoted, p.owner})
	case sign == "<<<":
		p.docs = append(p.docs, shellDoc{word, p.owner})
	case sign == "<":
		p.input = append(p.input, word)
	case proseFile.MatchString(word) && len(p.prose) < 20: // namesProse looks for each one in each word
		p.prose = append(p.prose, filepath.Base(word))
	case strings.Contains(sign, ">") && !stream.MatchString(word):
		p.write = max(p.write, len(p.commands))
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
		p.docs = append(p.docs, shellDoc{body, doc.owner})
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
	q := &shellParser{text: text, nest: p.nest + 1, commands: p.commands, docs: p.docs, pipe: p.pipe, write: p.write,
		prose: p.prose, input: p.input}
	read(q)
	p.commands, p.docs, p.pipe, p.write, p.prose, p.input = q.commands, q.docs, q.pipe, q.write, q.prose, q.input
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
	// The target of a redirect that is no script: a stream, or a file of prose
	// that no command of the call can run.
	stream    = regexp.MustCompile(`^(?:\d+|-|/dev/(?:null|stdout|stderr))$`)
	proseFile = regexp.MustCompile(`(?s)\.(?:md|txt|log)$`)

	keywords = []string{"if", "then", "elif", "else", "while", "until", "do", "!", "{", "coproc"}
	shells   = []string{"sh", "bash", "zsh", "dash", "ksh", "csh", "tcsh", "fish", "$SHELL", "${SHELL}"}
	// These print, search or store their words and their input and run none. Of git
	// and gh it is so for the named commands only.
	talkers = map[string][]string{"echo": nil, "printf": nil, "cat": nil, "grep": nil, "egrep": nil, "fgrep": nil, "rg": nil,
		"git": {"add", "branch", "commit", "diff", "grep", "log", "notes", "push", "show", "stash", "status", "tag"},
		"gh":  {"api", "issue", "pr", "release", "repo", "run", "search"}}
	// These can change PA_HOME for the commands after them.
	setsVariables = []string{"unset", "export", "declare", "typeset", "readonly", "local", "eval", "source", "."}
	// The command e of sed and the flag e of its command s run a text.
	sedRuns = regexp.MustCompile(`(?:^|[^A-Za-z-])[gpimIM0-9]*e(?:[;\s}]|$)`)
	// These do not run what they read from a pipe, but see filtersOnly.
	filters = []string{"awk", "gawk", "sed", "sort", "uniq", "head", "tail", "wc", "tr", "cut", "jq", "column", "less", "ls", "cd", "pwd",
		"test", "[", "[[", "true", "false", ":", "date", "sleep", "mkdir", "read", "exit", "for", "case", "esac", "done", "fi", "}"}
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
	bodies, away := make([][]string, len(p.commands)), make([]bool, len(p.commands))
	reader := false  // a shell on the live store that reads its commands
	lastRunner := -1 // the last command that can run a text that it reads
	for i, words := range p.commands {
		bodies[i], away[i] = g.front(words, elsewhere)
		body := bodies[i]
		if len(body) == 0 {
			elsewhere = elsewhere && away[i] // PA_HOME=... alone also holds for the commands after it
			continue
		}
		if slices.Contains(setsVariables, body[0]) {
			elsewhere = false // the commands after it can be on the live store
		}
		if g.commandRunsPA(body, away[i], depth) {
			return true
		}
		reader = reader || !away[i] && readsCommands(body)
		if !talks(body) && !filtersOnly(body) {
			lastRunner = i
			if p.namesProse(words) {
				p.write = len(p.commands)
			}
		}
	}

	// The other texts of the call: runsPA reads each one as a script. Those of a
	// command that only prints or stores them are none, if no command that could
	// run them gets them.
	if p.namesProse(p.input) {
		p.write = len(p.commands)
	}
	piped := p.pipe >= 0 && lastRunner >= p.pipe
	stored := func(i int) bool { return !piped && p.write < i && talks(bodies[i]) }
	for i, words := range p.commands {
		body := bodies[i]
		if reader && len(body) > 0 && (body[0] == "echo" || body[0] == "printf") &&
			g.textRunsPA(strings.Join(body[1:], " "), true, elsewhere, depth) {
			return true
		}
		if stored(i) {
			words = words[:len(words)-len(body)] // the words in front, such as NAME=value
		}
		read := map[string]bool{} // commandRunsPA did read these
		for _, script := range shellTexts(body) {
			read[script] = true
		}
		for _, word := range words {
			if !read[word] && g.textRunsPA(word, false, away[i], depth) {
				return true
			}
		}
	}
	return slices.ContainsFunc(p.docs, func(doc shellDoc) bool {
		i := *doc.owner
		return (i < 0 || !stored(i)) && g.textRunsPA(doc.text, true, elsewhere || i >= 0 && away[i], depth)
	})
}

// textRunsPA reads a text in a command as a script. Its start is a command
// position only when whole is set.
func (g guardPaths) textRunsPA(text string, whole, away bool, depth int) bool {
	if !strings.Contains(text, "act") && !strings.Contains(text, "hook") {
		return false
	}
	*g.budget -= len(text)
	g.inWord = !whole
	return *g.budget < 0 || g.runsPA(text, away, depth+1)
}

// talks is true for a command that only prints, searches or stores its words and
// its input.
func talks(words []string) bool {
	if len(words) == 0 {
		return false
	}
	commands, ok := talkers[words[0]]
	rest := words[1:]
	if words[0] == "git" && len(rest) > 2 && rest[0] == "-C" { // git -C <folder> commit
		rest = rest[2:]
	}
	return ok && (commands == nil || len(rest) > 0 && slices.Contains(commands, rest[0]))
}

// filtersOnly is true for a command that does not run what it reads from a pipe.
func filtersOnly(words []string) bool {
	name := filepath.Base(words[0])
	return slices.Contains(filters, name) && !slices.ContainsFunc(words[1:], func(w string) bool {
		return strings.HasSuffix(name, "awk") && (strings.Contains(w, "system") || strings.Contains(w, "|")) ||
			name == "sed" && sedRuns.MatchString(w)
	})
}

// namesProse is true when a word names a file of prose that the call writes, or
// can name one with a pattern or a variable.
func (p *shellParser) namesProse(words []string) bool {
	return slices.ContainsFunc(p.prose, func(file string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(w, file) || strings.ContainsAny(w, "*?[$") })
	})
}

// shellTexts gives the texts after -c of the shells in a command. A shell can
// stand behind another program: timeout 5 sh -c.
func shellTexts(words []string) (texts []string) {
	for i, word := range words {
		if slices.Contains(shells, filepath.Base(word)) {
			if text, _ := shellText(words[i+1:]); text != "" {
				texts = append(texts, text)
			}
		}
	}
	return texts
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
	if talks(words) {
		return false
	}
	texts := shellTexts(words)
	if name == "eval" {
		texts = append(texts, strings.Join(words[1:], " "))
	}
	return slices.ContainsFunc(texts, func(text string) bool { return g.shellRunsPA(text, away, depth+1) })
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
			if text, ok := strings.CutPrefix(word, "-S"); ok && wrapper == "env" { // env runs the words of the value
				if text == "" && len(words) > 0 {
					text, words = words[0], words[1:]
				}
				words = append(strings.Fields(text), words...)
				continue
			}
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
