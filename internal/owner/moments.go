package owner

import (
	"bytes"
	"encoding/json"
	"time"
)

// ToolCall is a tool use and its result in one transcript file.
type ToolCall struct {
	ID, Name string
	Input    json.RawMessage
	Failed   bool
	Result   string    // the text of the result
	TS       time.Time // of the record of the result
}

// pairs gives a call for each tool result of a read. A tool use that is not in
// uses is looked for before the read (ruling W6). uses keeps the tool uses that
// have no result yet.
func pairs(uses map[string]block, path string, got found, now time.Time) ([]ToolCall, error) {
	note := func(r transcriptRecord, want func(id string) bool) {
		if r.Type != "assistant" || r.Message == nil {
			return
		}
		for _, b := range blocks(r.Message.Content) {
			if b.Type == "tool_use" && want(b.ID) {
				uses[b.ID] = b
			}
		}
	}
	var results []ToolCall
	for _, r := range got.records {
		note(r, func(string) bool { return true })
		if r.Type != "user" || r.Message == nil {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, r.Timestamp)
		if err != nil {
			ts = now
		}
		for _, b := range blocks(r.Message.Content) {
			if b.Type == "tool_result" && b.ToolUseID != "" {
				results = append(results, ToolCall{ID: b.ToolUseID, Failed: b.IsError,
					Result: text(blocks(b.Content)), TS: ts.UTC()})
			}
		}
	}
	missing := map[string]bool{}
	for _, c := range results {
		if _, ok := uses[c.ID]; !ok {
			missing[c.ID] = true
		}
	}
	if len(missing) > 0 && got.from > 0 {
		has := func(line []byte) bool {
			for id := range missing {
				if bytes.Contains(line, []byte(id)) {
					return true
				}
			}
			return false
		}
		add := func(r transcriptRecord) { note(r, func(id string) bool { return missing[id] }) }
		if err := earlier(path, got.from, has, add); err != nil {
			return nil, err
		}
	}
	var out []ToolCall
	for _, c := range results {
		if use, ok := uses[c.ID]; ok {
			c.Name, c.Input = use.Name, use.Input
			out = append(out, c)
			delete(uses, c.ID)
		}
	}
	return out, nil
}
