package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	checkedSpan   = 24 * time.Hour   // the receipts that a night checks (5.6)
	deliveryLimit = 60 * time.Second // from the receipt to its record
)

// deliverySleep waits for the record of a new receipt. With a fixed clock
// (PA_NOW) no time passes, so it does not wait. A test replaces it.
var deliverySleep = func(a *app, d time.Duration) {
	if a.clock().After(a.now) {
		time.Sleep(d)
	}
}

// delivered is one attachment record of hook context (J.1).
type delivered struct {
	at      time.Time
	content string
}

// deliveryCheck logs for each receipt of the last 24 hours whether its marker is
// in a hook context record of the chat (5.6). A receipt that has its line in the
// log gets no second one. A receipt that still has time for its record is looked
// at again when its time is over. A transcript that cannot be read counts as
// holding no record; its error is returned after the last line.
func (a *app) deliveryCheck() error {
	receipts, err := query(store.Path(a.home, "common"),
		"SELECT id, ts, sid, chain, marker FROM receipts WHERE ts >= ? AND ts <= ? ORDER BY ts, id",
		a.now.Add(-checkedSpan).Format(logx.TimeFormat), a.now.Format(logx.TimeFormat))
	if err != nil {
		return err
	}
	logged := map[any]bool{}
	logs := filepath.Join(a.home, "logs")
	files, err := os.ReadDir(logs)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, f := range files {
		if !strings.HasPrefix(f.Name(), "events.jsonl") { // also the older ones
			continue
		}
		logFileLines(filepath.Join(logs, f.Name()), func(m map[string]any) {
			if m["ev"] == "delivery_check" {
				logged[m["receipt"]] = true
			}
		})
	}
	receipts = slices.DeleteFunc(receipts, func(r map[string]any) bool { return logged[r["id"]] })
	waiting, left, err := a.checkReceipts(receipts, false)
	if len(waiting) > 0 {
		deliverySleep(a, left)
		_, _, late := a.checkReceipts(waiting, true)
		err = errors.Join(err, late)
	}
	return err
}

// checkReceipts logs the line of each receipt. With last false it gives back the
// receipts with no record whose time is not over, and the longest time left.
func (a *app) checkReceipts(receipts []map[string]any, last bool) (waiting []map[string]any, left time.Duration, _ error) {
	read := map[string][]delivered{} // by transcript path, so that each is read once
	var failed []error
	for _, r := range receipts {
		// A merge moves the sessions of a chat to another chain and leaves its receipts.
		sessions, err := query(store.Path(a.home, "common"), `SELECT sid, transcript FROM sessions
			WHERE chain = ?1 OR chain = (SELECT chain FROM sessions WHERE sid = ?2)`, r["chain"], r["sid"])
		if err != nil {
			return nil, 0, errors.Join(append(failed, err)...)
		}
		sent, err := time.Parse(logx.TimeFormat, fmt.Sprint(r["ts"]))
		if err != nil {
			failed = append(failed, err)
			continue
		}
		found := false
		for _, s := range sessions {
			path, sid := fmt.Sprint(s["transcript"]), fmt.Sprint(s["sid"])
			if !paths.InClaudeProjects(path) || !owner.OwnFile(path, sid) {
				continue
			}
			records, ok := read[path]
			if !ok {
				records, err = hookContexts(path)
				failed, read[path] = append(failed, err), records
			}
			found = found || holdsMarker(records, fmt.Sprint(r["marker"]), sent)
		}
		if open := deliveryLimit - a.clock().Sub(sent); !found && !last && open > 0 {
			waiting, left = append(waiting, r), max(left, min(open, deliveryLimit))
			continue
		}
		a.logEvent("delivery_check", map[string]any{"receipt": r["id"], "delivered": found,
			"sid": r["sid"], "chain": r["chain"]})
	}
	return waiting, left, errors.Join(failed...)
}

func holdsMarker(records []delivered, marker string, sent time.Time) bool {
	return slices.ContainsFunc(records, func(d delivered) bool {
		after := d.at.Sub(sent)
		return after >= 0 && after <= deliveryLimit && strings.Contains(d.content, marker)
	})
}

// hookContexts gives the hook context records of a transcript. A missing file has
// none. The open does not wait for the writer of a FIFO.
func hookContexts(path string) (out []delivered, err error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, errors.Join(err, &fs.PathError{Op: "read", Path: path, Err: errors.New("not a regular file")})
	}
	lines := bufio.NewReader(file)
	for {
		line, err := lines.ReadBytes('\n')
		if d, ok := hookContext(line); ok {
			out = append(out, d)
		}
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
	}
}

func hookContext(line []byte) (delivered, bool) {
	if !bytes.Contains(line, []byte("hook_additional_context")) { // parse only these
		return delivered{}, false
	}
	var r struct {
		Type       string    `json:"type"`
		Timestamp  time.Time `json:"timestamp"`
		Attachment struct {
			Type      string          `json:"type"`
			HookEvent string          `json:"hookEvent"`
			Content   json.RawMessage `json:"content"` // the marker needs no decoding
		} `json:"attachment"`
	}
	if json.Unmarshal(line, &r) != nil || r.Type != "attachment" || r.Attachment.Type != "hook_additional_context" ||
		r.Attachment.HookEvent != "SessionStart" && r.Attachment.HookEvent != "UserPromptSubmit" {
		return delivered{}, false
	}
	return delivered{r.Timestamp, string(r.Attachment.Content)}, true
}
