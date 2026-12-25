package cli

// pa open: the stored masked text of hits (LLD 9.2; contract S6A7).

import (
	"flag"
	"fmt"
	"regexp"
	"strings"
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

// heading is the form of a heading line. A text line of this form gets a prefix,
// so that no stored text can pose as a heading.
var heading = regexp.MustCompile(`(?m)^[A-Za-z0-9_-]+(/[A-Za-z0-9_-]+)?:[0-9]+ [0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2} (user|assistant|tool)$`)

func (a *app) open(args []string) error {
	flags := flag.NewFlagSet("open", flag.ContinueOnError)
	projectFlag := flags.String("project", "", "")
	ids, err := parse(flags, args)
	if err != nil || len(ids) == 0 || len(ids) > openMax {
		return openUsage
	}
	refs := make([]recall.Ref, len(ids))
	for i, id := range ids {
		var ok bool
		if refs[i], ok = recall.ParseRef(id); !ok {
			return openUsage
		}
	}
	common, project, db, err := a.searched(*projectFlag)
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
		if r.Role == "" {
			fmt.Fprintf(&out, "%s %s\n", r.ID, r.Text)
			continue
		}
		text, mark := r.Text, ""
		if len(text) > openTextCap {
			text = charStart(text, openTextCap)
			mark = fmt.Sprintf("\n[bytes 0-%d of %d]", len(text), len(r.Text))
		}
		text = heading.ReplaceAllString(owner.Printable(text, true), "| $0")
		fmt.Fprintf(&out, "%s %s %s\n%s%s\n\n", r.ID, stamp(r.TS, loc), r.Role, text, mark)
	}
	all := out.String()
	if len(all) > openCap {
		all = charStart(all, openCap-len(openCut)) + openCut
	}
	_, err = fmt.Fprint(a.stdout, all)
	return err
}

// charStart gives the longest start of s of at most max bytes that ends at a
// character boundary. s is longer than max.
func charStart(s string, max int) string {
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}
