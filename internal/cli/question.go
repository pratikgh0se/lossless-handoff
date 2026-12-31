package cli

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/mdsync"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	partCut   = 120 // why, quote, old text and flag details (4.10)
	nameCut   = 40
	plainMax  = 700
	strictMax = 1300
	ellipsis  = "…"
)

// question is the ask object of G.2.
type question struct {
	ID      string   `json:"question_id"`
	Tag     string   `json:"tag"`
	Text    string   `json:"text"`
	Options []string `json:"options"`
	Reasons []string `json:"reasons"`
	Strict  bool     `json:"strict"`
	chain   any      // of a question with no entry; nil: any chat of the scope
	op      any      // of an operation question (15.3)
}

// questionParts is what the templates of 4.10 show of a new entry.
type questionParts struct {
	id, name, md, text, why, quote string // no quote: no source
	verified                       bool   // of the source of the quote
	conflict                       *conflict
	flags, also                    []string
}

// mdName is the md file name of a project: that of its md_files row, else
// projects.md_file, else the local file (LLD 10.4).
func (p projectInfo) mdName() string {
	if p.mdPath != "" {
		return filepath.Base(p.mdPath)
	}
	return cmp.Or(p.md, localMD)
}

// mdSafe runs the test of the md line builder on an entry (LLD 3.2).
func mdSafe(text, why string) bool {
	_, ok := mdsync.Line(mdsync.Entry{Text: text, Why: why})
	return ok
}

// noCritical is the critical question of an md-unsafe entry: it has no critical
// option and says why.
func (p questionParts) noCritical(all bool, quote string) (body string, options []string) {
	save, what := "Save as important", "Save "+p.id
	if all {
		save, what = "All projects, important", what+" for all your projects"
	}
	return fmt.Sprintf(`%s? It cannot be critical, because its text is not safe for the md file (an @ there can import a file). "%s" (why: %s; %s)`,
		what, p.text, p.why, quote), []string{save, "Do not save"}
}

// quotePart is the {quote_part} of 4.10: only a verified quote is the owner's words.
func (p questionParts) quotePart() string {
	switch {
	case p.quote == "":
		return `quote: "none"`
	case p.verified:
		return `your words: "` + p.quote + `"`
	}
	return `UNCONFIRMED quote, maybe not yours: "` + p.quote + `"`
}

// ownerLabel is the label of a verified quote, as another text can copy it.
var ownerLabel = regexp.MustCompile(`(?i)your[\s\p{Z}\p{Cf}]+words([\s\p{Z}\p{Cf}]*[:：="'“”‘’])`)

// unlabel takes that label out of a text, so that a question with a quote that
// is not verified never shows it (4.10).
func unlabel(s string) string { return ownerLabel.ReplaceAllString(s, "[x]$1") }

// build gives the text, options and strict mark of the question for the open
// reasons of a proposed entry. The first reason picks the template.
func (p questionParts) build(reasons []string, tag string) (text string, options []string, strict bool) {
	strict = reasons[0] == "critical" || reasons[0] == "all"
	old := *cmp.Or(p.conflict, &conflict{})
	flags := strings.Join(p.flags, ", ")
	safe := mdSafe(p.text, p.why) // of the stored text, as the md file gets it
	if !p.verified {
		for _, s := range []*string{&flags, &p.name, &p.text, &p.why, &p.quote, &old.OldText, &old.OldWhy} {
			*s = unlabel(*s)
		}
	}
	render := func() string {
		quote := p.quotePart()
		var body string
		switch {
		case reasons[0] == "conflict":
			options = []string{"Use new", "Keep old", "Keep both"}
			if old.Type == "replace" {
				options = options[:2]
			}
			body = fmt.Sprintf(`%s conflicts with %s. Old: "%s" (why: %s). New: "%s" (why: %s; %s). Which stays?`,
				p.id, old.With, old.OldText, old.OldWhy, p.text, p.why, quote)
		case reasons[0] == "critical" && !safe: // strict: never cut
			body, options = p.noCritical(slices.Contains(reasons, "all"), quote)
		case reasons[0] == "critical" && slices.Contains(reasons, "all"):
			options = []string{"All projects, critical", "All projects, important", "Only this project, critical", "Do not save"}
			body = fmt.Sprintf(`Save %s as a critical rule for all your projects? It goes into ~/.claude/CLAUDE.md and reaches every Claude Code run, also subagents and headless runs. "%s" (why: %s; %s)`,
				p.id, p.text, p.why, quote)
		case reasons[0] == "critical":
			options = []string{"Save as critical", "Save as important", "Do not save"}
			body = fmt.Sprintf(`Save %s as critical? It goes into the Plot Armor section of %s for every chat of %s. "%s" (why: %s; %s)`,
				p.id, p.md, p.name, p.text, p.why, quote)
		case reasons[0] == "all":
			options = []string{"Save for all projects", "Only this project", "Do not save"}
			body = fmt.Sprintf(`Save %s for all your projects? It goes into the start block of every chat. "%s" (why: %s; %s)`,
				p.id, p.text, p.why, quote)
		default:
			options = []string{"Save", "Do not save"}
			body = fmt.Sprintf(`Save %s? Check: %s. %s. Text: "%s". Why: %s`,
				p.id, flags, strings.ToUpper(quote[:1])+quote[1:], p.text, p.why)
		}
		if len(p.also) > 0 {
			body += " Also replaces: " + cut(strings.Join(p.also, ", "), partCut)
		}
		return body + " [q:" + tag + "]"
	}
	// A strict question shows text, why and quote in full.
	if strict {
		if text = render(); len(text) > strictMax {
			p.name = cut(p.name, nameCut)
			text = render()
		}
		return text, options, strict
	}
	p.name = cut(p.name, nameCut)
	for _, s := range []*string{&p.why, &p.quote, &old.OldText, &old.OldWhy} {
		*s = cut(*s, partCut)
	}
	text = render()
	for _, s := range []*string{&old.OldWhy, &p.why, &p.quote, &old.OldText, &flags} {
		if over := len(text) - plainMax; over > 0 {
			*s = cut(*s, max(len(*s)-over, len(ellipsis)))
			text = render()
		}
	}
	return text, options, strict
}

// askedQuestions holds the tags of all questions and the newest question id.
type askedQuestions struct {
	tags   map[string]bool
	newest string
}

func (q *askedQuestions) add(rows []map[string]any) {
	for _, r := range rows {
		q.tags[fmt.Sprint(r["tag"])] = true
		q.newest = max(q.newest, fmt.Sprint(r["id"]))
	}
}

func questionsOf(db store.Querier) ([]map[string]any, error) {
	return store.Rows(db, "SELECT id, tag FROM questions")
}

// askedBefore reads the questions of every file but skip.
func (a *app) askedBefore(skip string) (q askedQuestions, err error) {
	q.tags = map[string]bool{}
	for _, f := range a.files {
		if f == skip {
			continue
		}
		rows, err := query(f, "SELECT id, tag FROM questions")
		if err != nil {
			return q, err
		}
		q.add(rows)
	}
	return q, nil
}

// newTag draws a tag that no question has (2.2).
func newTag(taken map[string]bool) string {
	for {
		var b [4]byte
		rand.Read(b[:]) // never fails
		if tag := hex.EncodeToString(b[:]); !taken[tag] {
			return tag
		}
	}
}

// pendingQuestion is the pending question of an entry, or nil.
func pendingQuestion(db store.Querier, entryID string) (*question, error) {
	rows, err := store.Rows(db, `SELECT id, tag, text, options, reasons, strict FROM questions
		WHERE entry_id = ? AND status = 'pending'`, entryID)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	r := rows[0]
	q := &question{ID: fmt.Sprint(r["id"]), Tag: fmt.Sprint(r["tag"]), Text: fmt.Sprint(r["text"]), Strict: r["strict"] == int64(1)}
	if err := json.Unmarshal([]byte(fmt.Sprint(r["options"])), &q.Options); err != nil {
		return nil, err
	}
	return q, json.Unmarshal([]byte(fmt.Sprint(r["reasons"])), &q.Reasons)
}

var lastTag = regexp.MustCompile(` \[q:[0-9a-f]{8}\]$`)

// popupText cleans a stored question text for the pop-up. A last tag stays, also
// when it is not the row's own tag.
func popupText(text string) string {
	suffix := lastTag.FindString(text)
	return owner.Deliver(strings.TrimSuffix(text, suffix)) + suffix
}

// forPopup cleans the text and the options of a stored question for the pop-up.
func forPopup(text string, options []string) (string, []string) {
	labels := make([]string, len(options))
	for i, l := range options {
		labels[i] = owner.Deliver(l)
	}
	return popupText(text), labels
}

type askOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

type askQuestion struct {
	Question    string      `json:"question"`
	Header      string      `json:"header"`
	MultiSelect bool        `json:"multiSelect"`
	Options     []askOption `json:"options"`
}

// isOpen reports a question that is still pending. oldID is the old entry of
// its conflict, which can be in another file and closes the question before its
// own file says so (4.10 Moot). A moved old entry counts as its copy.
func (a *app) isOpen(status, oldID any) (bool, error) {
	if status != "pending" || oldID == nil {
		return status == "pending", nil
	}
	id, err := store.FollowMoved(fmt.Sprint(oldID), a.queryAll)
	if err != nil {
		return false, err
	}
	old, err := a.queryAll("SELECT status FROM entries WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	return len(old) == 0 || old[0]["status"] == "active" || old[0]["status"] == "proposed", nil
}

// ask prints the AskUserQuestion input of a pending question (G.1).
func (a *app) ask(args []string) error {
	rest, err := parse(flag.NewFlagSet("ask", flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return usageError("usage: pa ask <question_id|tag>")
	}
	q, err := a.firstQuestion(a.files, byIDOrTag, rest[0])
	if err != nil {
		return err
	}
	if q == nil {
		return usageError("unknown_id: " + echo(rest[0]))
	}
	closed, err := a.closed(q)
	if err != nil {
		return err
	}
	if closed {
		if err := a.printJSON(map[string]string{"status": "refused", "reason": "question_closed"}); err != nil {
			return err
		}
		return errRefused
	}
	text, labels := forPopup(q.text, q.options)
	input := askQuestion{Question: text, Header: "Plot Armor"}
	for _, l := range labels {
		input.Options = append(input.Options, askOption{Label: l})
	}
	return a.printJSON(map[string]any{"questions": []askQuestion{input}})
}
