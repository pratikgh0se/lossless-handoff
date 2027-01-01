package owner

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/project"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	tailBytes = 64 << 10 // 4.3 rule (b)
	headBytes = 4 << 20  // where the first user record is looked for
	pasteSize = 2000
	pasteRows = 30
)

// HandoffLine is the fixed start of a handoff prompt (6.3); an input that holds
// it at any place is pasted text.
const HandoffLine = "Continue the work from Plot Armor handoff "

// wrappers start a user text that the owner did not type (B.3).
var wrappers = []string{"<task-notification", "[SYSTEM NOTIFICATION", "<command-name", "<local-command",
	"<command-message", "<command-args", "Caveat:", "<artifact-content-authored-by-others", "<bash-input>",
	"<bash-stdout>", "<bash-stderr>", "This session is being continued", "[Request interrupted"}

var (
	reminder    = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	fenced      = regexp.MustCompile("(?s)```.*?(?:```|$)") // an open fence runs to the end
	quoted      = regexp.MustCompile(`(?m)^[ \t]*>.*$`)
	commandArgs = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
)

// typed gives the owner words of a typed message; words "" means that the
// message is not owner input.
func typed(message string) (words string, paste bool) {
	text := strings.TrimSpace(reminder.ReplaceAllString(message, ""))
	if strings.Contains(text[:min(200, len(text))], "<command-name>/pa</command-name>") {
		m := commandArgs.FindStringSubmatch(text)
		if m == nil {
			return "", false
		}
		text = strings.TrimSpace(m[1])
	} else if slices.ContainsFunc(wrappers, func(w string) bool { return strings.HasPrefix(text, w) }) {
		return "", false
	} else if f := strings.Fields(text); len(f) > 0 && f[0] == "/pa" {
		text = strings.TrimSpace(strings.TrimPrefix(text, "/pa"))
	}
	paste = pasted(text)
	return clean(quoted.ReplaceAllString(fenced.ReplaceAllString(text, " "), "")), paste
}

// pasted reports pasted text, best effort (4.3). It reads the input before
// cleaning.
func pasted(text string) bool {
	return len(text) > pasteSize || strings.Count(text, "\n") >= pasteRows || HoldsHandoffLine(text)
}

var whiteRun = regexp.MustCompile(`[\t\n\v\f\r \x{85}\p{Z}]+`) // the runs of unicode.IsSpace

// HoldsHandoffLine reports HandoffLine at any place of text, in any letter case,
// with each run of white space as one space.
func HoldsHandoffLine(text string) bool {
	spaced := func(s string) string { return strings.ToLower(whiteRun.ReplaceAllString(s, " ")) }
	return strings.Contains(spaced(text), spaced(HandoffLine))
}

func input(source, sid, chain, kind, words string, ts time.Time) store.Record {
	return store.Record{Type: "owner_input", Payload: map[string]any{
		"source_id": source, "sid": sid, "chain": chain, "kind": kind, "words": words,
		"question": "", "labels": "", "paste_suspect": 0, "text_sha": textSHA(words),
		"ts": ts.Format(logx.TimeFormat), "confirmed": 0,
	}}
}

// Typed is the unconfirmed row of a prompt hook. ok is false when the prompt is
// not owner input or has no id; the scan writes a message without one.
func Typed(sid, chain, promptID, prompt string, now time.Time) (r store.Record, ok bool) {
	words, paste := typed(prompt)
	if words == "" || promptID == "" {
		return r, false
	}
	r = input("prompt:"+promptID, sid, chain, "typed", words, now)
	if paste {
		r.Payload["paste_suspect"] = 1
	}
	return r, true
}

// Asked is the AskUserQuestion shape of J.1 and J.2.
type Asked struct {
	Questions []struct {
		Question string `json:"question"`
		Options  []struct {
			Label string `json:"label"`
		} `json:"options"`
		MultiSelect bool `json:"multiSelect"`
	} `json:"questions"`
	Answers map[string]string `json:"answers"`
}

// Popup gives one unconfirmed row per answered question of an AskUserQuestion
// call.
func Popup(sid, chain, toolUseID string, asked Asked, now time.Time) []store.Record {
	var out []store.Record
	for i, q := range asked.Questions {
		answer := asked.Answers[q.Question]
		words := clean(answer)
		if words == "" || toolUseID == "" {
			continue
		}
		// One line each: the question, then its option labels.
		question := []string{mask(Flatten(q.Question))}
		var options []string
		for _, o := range q.Options {
			question = append(question, mask(Flatten(o.Label)))
			options = append(options, o.Label)
		}
		chosen := []string{answer}
		if q.MultiSelect && !slices.Contains(options, answer) {
			chosen = strings.Split(answer, ", ")
		}
		labels := []string{} // free text has no label
		for _, c := range chosen {
			if slices.Contains(options, c) {
				labels = append(labels, clean(c))
			}
		}
		encoded, _ := json.Marshal(labels) // strings always encode
		r := input(fmt.Sprintf("popup:%s:%d", toolUseID, i), sid, chain, "popup", words, now)
		r.Payload["question"], r.Payload["labels"] = strings.Join(question, "\n"), string(encoded)
		// Free text has a part that is no label; a label is never pasted text.
		if len(labels) < len(chosen) && pasted(answer) {
			r.Payload["paste_suspect"] = 1
		}
		out = append(out, r)
	}
	return out
}

// transcriptRecord is the part of a J.1 line that owner input needs.
type transcriptRecord struct {
	Type             string `json:"type"`
	UUID             string `json:"uuid"`
	Timestamp        string `json:"timestamp"`
	PromptID         string `json:"promptId"`
	Entrypoint       string `json:"entrypoint"`
	IsMeta           bool   `json:"isMeta"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	IsSidechain      bool   `json:"isSidechain"`
	Origin           *struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Message *struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	ToolUseResult json.RawMessage `json:"toolUseResult"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

// blocks reads content that is a string or a list of blocks.
func blocks(content json.RawMessage) []block {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return []block{{Type: "text", Text: s}}
	}
	var out []block
	_ = json.Unmarshal(content, &out) // another shape holds no text
	return out
}

func text(list []block) string {
	var parts []string
	for _, b := range list {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// userText is the text of a user record that can be a typed message (4.3).
func (r transcriptRecord) userText() (string, bool) {
	if r.Type != "user" || r.Message == nil || r.IsMeta || r.IsCompactSummary || r.IsSidechain {
		return "", false
	}
	list := blocks(r.Message.Content)
	if slices.ContainsFunc(list, func(b block) bool { return b.Type == "tool_result" }) {
		return "", false
	}
	return text(list), true
}

func (r transcriptRecord) human() bool { return r.Origin != nil && r.Origin.Kind == "human" }

func parse(line []byte) (r transcriptRecord, ok bool) {
	return r, json.Unmarshal(line, &r) == nil
}

// firstUser is the first user record of a transcript.
func firstUser(path string) (transcriptRecord, bool) {
	f, err := os.Open(path)
	if err != nil {
		return transcriptRecord{}, false // not written yet
	}
	defer f.Close()
	lines := bufio.NewReader(io.LimitReader(f, headBytes))
	for {
		line, err := lines.ReadBytes('\n')
		if r, ok := parse(line); ok && r.Type == "user" && !r.IsSidechain {
			return r, true
		}
		if err != nil {
			return transcriptRecord{}, false
		}
	}
}

// humanTail reports a typed record of the owner in the last 64 KB.
func humanTail(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return false
	} else if info.Size() > tailBytes {
		if _, err := f.Seek(-tailBytes, io.SeekEnd); err != nil {
			return false
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, tailBytes))
	if err != nil {
		return false
	}
	for _, line := range bytes.Split(data, []byte("\n")) {
		if r, ok := parse(line); ok && r.human() {
			if s, ok := r.userText(); ok {
				if words, _ := typed(s); words != "" {
					return true
				}
			}
		}
	}
	return false
}

// Rules holds what decides sessions.interactive (4.3).
type Rules struct {
	home        string
	entrypoints []string
}

// LoadRules reads the rules of config.json.
func LoadRules(home string) (Rules, error) {
	list, err := config.InteractiveEntrypoints(home)
	return Rules{home, list}, err
}

// DefaultRules is LoadRules for a config.json that cannot be read.
func DefaultRules(home string) Rules { return Rules{home, config.DefaultEntrypoints()} }

// TerminalRules are the rules while config.json cannot be read: only a chat in a
// terminal can be interactive. They decide what a hook prints, never a stored row.
func TerminalRules(home string) Rules { return Rules{home, []string{"cli"}} }

var scratchName = regexp.MustCompile(`^(lhbench|lhoo)-[0-9]{8}T[0-9]{6}-|^handoff-canary-`)

// scratch reports a scratch session (B.5). A scratch PA_HOME skips nothing.
func (u Rules) scratch(cwd string) bool {
	if paths.Scratch(u.home) {
		return false
	}
	root, ok := project.Detect(cwd)
	if !ok {
		root = cwd
	}
	return slices.ContainsFunc([]string{cwd, root}, func(p string) bool {
		return paths.Scratch(p) || scratchName.MatchString(filepath.Base(p))
	})
}

// final is rule (a): why the session never has owner input, or "". An unknown
// entrypoint ("") decides nothing.
func (u Rules) final(entrypoint, cwd, transcript string) string {
	if entrypoint != "" && !slices.Contains(u.entrypoints, entrypoint) {
		return "not_interactive"
	}
	if u.scratch(cwd) {
		return "scratch"
	}
	if distillerChat(transcript) {
		return "not_interactive"
	}
	return ""
}

// distillerChat reports a transcript whose first user record starts with PA-DISTILLER.
func distillerChat(transcript string) bool {
	first, ok := firstUser(transcript)
	return ok && first.Message != nil &&
		strings.HasPrefix(strings.TrimSpace(text(blocks(first.Message.Content))), "PA-DISTILLER")
}

// Hook is what a hook event makes of an unknown sessions.interactive: 0 by rule
// (a), 1 by (c) or (b), else nil. why is set unless the value is 1.
func (u Rules) Hook(entrypoint, cwd, transcript string) (value any, why string) {
	if why := u.final(entrypoint, cwd, transcript); why != "" {
		return 0, why
	}
	if entrypoint == "cli" || humanTail(transcript) {
		return 1, ""
	}
	return nil, "missing"
}
