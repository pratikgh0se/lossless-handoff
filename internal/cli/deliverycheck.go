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
	lateNight     = time.Hour        // a night can start this much later than the one before
)

// checkedReceipts is the key of the receipts that have their line, as JSON.
const checkedReceipts = "delivery_checked"

// delivered is one attachment record of hook context (J.1).
type delivered struct {
	at      time.Time
	content string
}

// deliveryCheck logs for each receipt of the last 24 hours whether its marker is
// in a hook context record of the chat (5.6). Each receipt gets one line, also when
// the job runs again: a receipt that still has time for its record waits for the
// next run. A transcript that cannot be read counts as holding no record; its
// error is returned after the last line.
func (a *app) deliveryCheck() error {
	common := store.Path(a.home, "common")
	receipts, err := query(common, "SELECT id, ts, sid, chain, marker FROM receipts WHERE ts >= ? AND ts <= ? ORDER BY ts, id",
		a.now.Add(-checkedSpan-lateNight).Format(logx.TimeFormat), a.now.Add(-deliveryLimit).Format(logx.TimeFormat))
	if err != nil {
		return err
	}
	before, err := a.checkedBefore()
	if err != nil {
		return err
	}
	checked := []string{}            // of the receipts that the next run can still see
	read := map[string][]delivered{} // by transcript path, so that each is read once
	var failed []error
	for _, r := range receipts {
		id := rowText(r)("id")
		if checked = append(checked, id); slices.Contains(before, id) {
			continue
		}
		// A merge moves the sessions of a chat to another chain and leaves its receipts.
		sessions, err := query(common, `SELECT sid, transcript FROM sessions
			WHERE chain = ?1 OR chain = (SELECT chain FROM sessions WHERE sid = ?2)`, r["chain"], r["sid"])
		if err != nil {
			return err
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
		a.logEvent("delivery_check", map[string]any{"receipt": id, "delivered": found,
			"sid": r["sid"], "chain": r["chain"]})
	}
	return errors.Join(append(failed, a.keepChecked(checked))...)
}

// checkedBefore is the receipts that the last run checked.
func (a *app) checkedBefore() (ids []string, err error) {
	rows, err := query(store.Path(a.home, "common"), "SELECT v FROM meta WHERE k = ?", checkedReceipts)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return ids, json.Unmarshal([]byte(rowText(rows[0])("v")), &ids)
}

func (a *app) keepChecked(ids []string) error {
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	db, err := store.OpenWrite(store.Path(a.home, "common"))
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec("INSERT OR REPLACE INTO meta (k, v) VALUES (?, ?)", checkedReceipts, string(data))
	return err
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
