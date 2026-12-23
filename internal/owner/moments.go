package owner

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"strings"
	"time"
)

// ToolCall is a tool use and its result in one transcript file.
type ToolCall struct {
	ID, Name string
	Input    json.RawMessage
	Failed   bool
	Result   string    // the text of the result
	TS       time.Time // of the record of the result
	// Alternative is the command that worked after a blocked call, "" for none.
	Alternative string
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

// The alternative of a blocked call (8.1, ruling W7).

const windowUses = 5 // tool uses after a blocked one

// alternatives reads the complete lines from from to to of a transcript. For
// each blocked tool use of ids it gives the command of the first Bash tool use,
// among the 5 tool uses after it, that has a result without an error (A13).
func alternatives(path string, from, to int64, ids map[string]bool) (map[string]string, error) {
	after, good := map[string][]block{}, map[string]bool{}
	open := map[string]bool{} // the blocked calls whose window is not full
	has := func(line []byte) bool { return bytes.Contains(line, []byte("tool_use")) }
	err := between(path, from, to, has, func(r transcriptRecord) {
		if r.Message == nil {
			return
		}
		for _, b := range blocks(r.Message.Content) {
			if r.Type == "user" && b.Type == "tool_result" && !b.IsError {
				good[b.ToolUseID] = true
			}
			if r.Type != "assistant" || b.Type != "tool_use" {
				continue
			}
			for id := range open {
				if after[id] = append(after[id], b); len(after[id]) == windowUses {
					delete(open, id)
				}
			}
			if _, again := after[b.ID]; ids[b.ID] && !again {
				after[b.ID], open[b.ID] = []block{}, true
			}
		}
	})
	out := map[string]string{}
	for id, list := range after {
		for _, b := range list {
			var input struct {
				Command string `json:"command"`
			}
			if b.Name == "Bash" && good[b.ID] && json.Unmarshal(b.Input, &input) == nil && input.Command != "" {
				out[id] = input.Command
				break
			}
		}
	}
	return out, err
}

// setAlternatives gives each blocked call of a read the alternative that the
// file holds up to the end of the read, for the row that it may insert.
func setAlternatives(path string, got found, calls []ToolCall) error {
	ids := map[string]bool{}
	for _, c := range calls {
		if c.Failed && strings.HasPrefix(c.Result, "PreToolUse:") {
			ids[c.ID] = true
		}
	}
	if len(ids) == 0 {
		return nil
	}
	here := map[string]bool{} // the blocked tool uses that are in this read
	for _, r := range got.records {
		if r.Type != "assistant" || r.Message == nil {
			continue
		}
		for _, b := range blocks(r.Message.Content) {
			if b.Type == "tool_use" && ids[b.ID] {
				here[b.ID] = true
			}
		}
	}
	from := got.from
	if len(here) < len(ids) {
		from = 0 // a tool use before the cursor (ruling W6)
	}
	commands, err := alternatives(path, from, got.off, ids)
	for i := range calls {
		calls[i].Alternative = commands[calls[i].ID]
	}
	return err
}

// fill finds in the whole file the alternatives of the older rows of a scan job
// that have none, and gives them to s.Fill. The 5 tool uses of a row do not
// change once they are in the file, so a complete window stays empty.
func (s Scanner) fill(db *sql.DB, r *reading) error {
	if !s.Whole || s.Fill == nil || r.path == "" || r.distiller {
		return nil
	}
	ids, err := noAlternative(db, r)
	if err != nil || len(ids) == 0 {
		return err
	}
	commands, err := alternatives(r.path, 0, math.MaxInt64, ids)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || len(commands) == 0 {
		return err
	}
	put := s.Fill(r.sid, commands) // the text work is done before the lock
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.Fence != nil {
		if err := s.Fence(tx); err != nil {
			return err
		}
	}
	logFill, err := put(tx)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	logFill()
	return nil
}

// noAlternative gives the tool use ids of the rows of a file with no alternative.
func noAlternative(db *sql.DB, r *reading) (ids map[string]bool, err error) {
	var agent any // NULL for a main transcript
	if r.agent != "" {
		agent = r.agent
	}
	rows, err := db.Query(`SELECT tool_use_id FROM guard_blocks
		WHERE sid = ? AND agent_id IS ? AND COALESCE(alternative, '') = ''`, r.sid, agent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids = map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}
