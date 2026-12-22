package owner

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// historyLimit bounds the read of the whole transcripts of a chain.
const historyLimit = 10 * time.Second

// Input is one confirmed owner_inputs row.
type Input struct {
	SourceID, Kind, Words, Labels, TextSHA, TS string
}

// Call is one AskUserQuestion tool use.
type Call struct {
	ID    string
	Asked Asked
}

// Said is one assistant record.
type Said struct {
	At    time.Time
	Text  string
	Calls []Call
}

// History gives the assistant records of a chain, oldest first, and the time of
// an owner input: that of its transcript record when it is earlier than the row,
// which a hook stamps later.
func History(home, chain string, in Input) (said []Said, at time.Time, err error) {
	at, err = time.Parse(time.RFC3339Nano, in.TS)
	if err != nil {
		return nil, at, err
	}
	db, err := store.OpenRead(store.Path(home, "common"))
	if err != nil {
		return nil, at, err
	}
	defer db.Close()
	sessions, err := chainSessions(db, chain)
	if err != nil {
		return nil, at, err
	}
	deadline, row := time.Now().Add(historyLimit), at
	for _, s := range sessions {
		if filepath.Base(s.transcript) != s.sid+".jsonl" || !paths.InClaudeProjects(s.transcript) {
			continue
		}
		got, err := read(s.transcript, 0, func() bool { return !time.Now().Before(deadline) }, 0)
		if err != nil {
			return nil, at, err
		}
		for _, r := range got.records {
			ts, err := time.Parse(time.RFC3339Nano, r.Timestamp)
			if err != nil || r.IsSidechain || r.Message == nil {
				continue
			}
			if r.Type == "assistant" {
				list := blocks(r.Message.Content)
				out := Said{At: ts, Text: text(list)}
				for _, b := range list {
					call := Call{ID: b.ID}
					if b.Type == "tool_use" && b.Name == popupAskTool && json.Unmarshal(b.Input, &call.Asked) == nil {
						out.Calls = append(out.Calls, call)
					}
				}
				said = append(said, out)
				continue
			}
			if message, ok := r.userText(); ok && in.Kind == "typed" && ts.Before(at) {
				words, _ := typed(message)
				same := in.SourceID == "prompt:"+r.PromptID || in.SourceID == "tx:"+r.UUID ||
					textSHA(words) == in.TextSHA && row.Sub(ts) <= dedupWindow
				if same {
					at = ts
				}
			}
		}
	}
	slices.SortStableFunc(said, func(a, b Said) int { return a.At.Compare(b.At) })
	return said, at, nil
}
