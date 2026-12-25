package owner

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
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

// ChatHead reads the start of a chat file: the first cwd that a record has, and
// whether the first user record with a message is a model prompt of pa (LLD 9.1).
// It stops when it has both.
func ChatHead(chat io.Reader) (cwd string, distiller bool, err error) {
	lines := bufio.NewReader(chat)
	for user := false; cwd == "" || !user; {
		line, err := lines.ReadBytes('\n')
		if err == io.EOF {
			break // a line with no end is still being written
		}
		if err != nil {
			return "", false, err
		}
		var where struct{ Cwd string }
		if cwd == "" && json.Unmarshal(line, &where) == nil {
			cwd = where.Cwd
		}
		if r, ok := parse(line); !user && ok && r.Type == "user" && r.Message != nil {
			user = true
			said := strings.TrimSpace(text(blocks(r.Message.Content)))
			distiller = strings.HasPrefix(said, "PA-DISTILLER") || strings.HasPrefix(said, "PA-PRIORITY")
		}
	}
	return cwd, distiller, nil
}

// ScratchSession reports a scratch session (B.5) of the folder cwd in the
// project at root. A scratch PA_HOME skips nothing. It is the rule of
// Rules.scratch for a caller that has the root already.
func ScratchSession(home, cwd, root string) bool {
	return !paths.Scratch(home) && slices.ContainsFunc([]string{cwd, root}, func(p string) bool {
		return paths.Scratch(p) || scratchName.MatchString(filepath.Base(p))
	})
}
