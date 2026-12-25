package owner

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

const recallToolCap = 4000 // bytes of one tool block in the recall index (LLD 2.4)

// Message is one row of the recall index that a transcript line gives. Text is
// masked.
type Message struct{ Role, UUID, TS, Text string }

// Messages gives the recall rows of a transcript line by the rules of B.3: the
// user or assistant text, then the tool blocks as one row. A sidechain record
// counts too: each record of a subagent file is one.
func Messages(line []byte) (out []Message) {
	r, ok := parse(line)
	user := r.Type == "user"
	if !ok || r.Message == nil || !user && r.Type != "assistant" || user && (r.IsMeta || r.IsCompactSummary) {
		return nil
	}
	list := blocks(r.Message.Content)
	if said := saidText(list, user); said != "" {
		out = append(out, Message{r.Type, r.UUID, r.Timestamp, mask(said)})
	}
	if tools := toolText(list, user); tools != "" {
		out = append(out, Message{"tool", r.UUID, r.Timestamp, tools})
	}
	return out
}

// saidText gives the text blocks, without reminders and "" for a wrapper text.
func saidText(list []block, user bool) string {
	said := text(list)
	if !user {
		return strings.TrimSpace(said)
	}
	said = strings.TrimSpace(reminder.ReplaceAllString(said, ""))
	// "[Request interrupted" is a wrapper of owner input, not one of B.3.
	if slices.ContainsFunc(wrappers, func(w string) bool {
		return w != "[Request interrupted" && strings.HasPrefix(said, w)
	}) {
		return ""
	}
	return said
}

// toolText gives the masked tool blocks as one text.
func toolText(list []block, user bool) string {
	var tools []string
	for _, b := range list {
		var s string
		switch {
		case !user && b.Type == "tool_use":
			var input bytes.Buffer
			_ = json.Compact(&input, b.Input) // a missing input stays empty
			s = b.Name + " " + maskStrings(input.String())
		case user && b.Type == "tool_result":
			s = text(blocks(b.Content))
		}
		if s = Cap(mask(s), recallToolCap); s != "" { // masked first, then cut
			tools = append(tools, s)
		}
	}
	return strings.Join(tools, "\n")
}
