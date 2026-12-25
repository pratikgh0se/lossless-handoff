package cli

// pa open: the stored masked text of hits (LLD 9.2; contract S6A7).

import (
	"flag"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/recall"
)

const (
	openMax     = 10     // hit ids
	openTextCap = 15_000 // bytes of one text
	openCap     = 45_000 // bytes of the output
	openCut     = "\n[output cut at 45,000 bytes]\n"

	openUsage = usageError(`usage: pa open <hit id> [<hit id> …] (1 to 10 ids) [--project P]`)
)

// heading is the form of a heading line.
var heading = regexp.MustCompile(`^[A-Za-z0-9_-]+(/[A-Za-z0-9_-]+)?:[0-9]+ [0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2} (user|assistant|tool)$`)

// poses reports a text line that a reader can take for a heading: blanks and
// characters that do not show make no difference.
func poses(line string) bool {
	seen := strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.C, unicode.M) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, line)
	return heading.MatchString(strings.Join(strings.Fields(seen), " "))
}

// markPosing gives each text line that poses as a heading a prefix.
func markPosing(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if poses(line) {
			lines[i] = "| " + line
		}
	}
	return strings.Join(lines, "\n")
}

func parseOpen(args []string) (refs []recall.Ref, project string, err error) {
	flags := flag.NewFlagSet("open", flag.ContinueOnError)
	flags.StringVar(&project, "project", "", "")
	ids, err := parse(flags, args)
	if err != nil || len(ids) == 0 || len(ids) > openMax {
		return nil, "", openUsage
	}
	for _, id := range ids {
		ref, ok := recall.ParseRef(id)
		if !ok {
			return nil, "", openUsage
		}
		refs = append(refs, ref)
	}
	return refs, project, nil
}

func (a *app) open(args []string) error {
	refs, flagged, err := parseOpen(args)
	if err != nil {
		return err
	}
	common, project, db, err := a.searched(flagged)
	if err != nil {
		return err
	}
	defer common.Close()
	defer db.Close()
	chats, err := projectChats(common, project)
	if err != nil {
		return err
	}
	rows, err := recall.Hits(db, refs, chats)
	if err != nil {
		return err
	}
	loc, err := zone()
	if err != nil {
		return err
	}
	var out strings.Builder
	for _, r := range rows {
		out.WriteString(openedText(r, loc))
	}
	_, err = fmt.Fprint(a.stdout, capOpen(out.String()))
	return err
}

// capOpen cuts the output at openCap bytes. A cut in a stored line can leave a
// start of it that poses as a heading: then the role word goes short.
func capOpen(all string) string {
	if len(all) <= openCap {
		return all
	}
	start := charStart(all, openCap-len(openCut))
	if all[len(start)] != '\n' {
		for poses(start[strings.LastIndexByte(start, '\n')+1:]) {
			start = charStart(start, len(start)-1)
		}
	}
	return start + openCut
}

// openedText is the output of one row: a heading line and the text, or one line
// with the problem of the hit id.
func openedText(r recall.Row, loc *time.Location) string {
	if r.Role == "" {
		return fmt.Sprintf("%s %s\n", r.ID, r.Text)
	}
	text, mark := r.Text, ""
	if len(text) > openTextCap {
		text = charStart(text, openTextCap)
		mark = fmt.Sprintf("\n[bytes 0-%d of %d]", len(text), len(r.Text))
	}
	text = markPosing(owner.Printable(text, true))
	return fmt.Sprintf("%s %s %s\n%s%s\n\n", r.ID, stamp(r.TS, loc), r.Role, text, mark)
}

// charStart gives the longest start of s of at most max bytes that ends at a
// character boundary. s is longer than max.
func charStart(s string, max int) string {
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}
