// Package logx appends to logs/events.jsonl (LLD Appendix D, ruling R5).
package logx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
)

const (
	rotateAt = 10_000_000
	kept     = 5
	// TimeFormat is the form of every stored and logged time.
	TimeFormat = "2006-01-02T15:04:05.000Z"
)

// Write appends one event line. fields must hold no entry text, quote or prompt.
func Write(home string, now time.Time, ev string, fields map[string]any) error {
	line := map[string]any{"v": 1, "sid": os.Getenv("CLAUDE_CODE_SESSION_ID"), "chain": "", "project": ""}
	for k, v := range fields {
		line[k] = v
	}
	line["ts"], line["ev"] = now.Format(TimeFormat), ev
	data, err := json.Marshal(line)
	if err != nil {
		return err
	}

	dir := filepath.Join(home, "logs")
	unlock, err := paths.Lock(dir) // two processes must not rotate at once
	if err != nil {
		return err
	}
	defer unlock()
	path := filepath.Join(dir, "events.jsonl")
	if err := rotate(path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	err = f.Chmod(0o600)
	if err == nil {
		_, err = f.Write(append(data, '\n'))
	}
	return errors.Join(err, f.Close())
}

func rotate(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || info.Size() < rotateAt {
		return err
	}
	// Each rename replaces its target, so the old .5 is dropped.
	for i := kept - 1; i >= 0; i-- {
		from := path
		if i > 0 {
			from = fmt.Sprintf("%s.%d", path, i)
		}
		to := fmt.Sprintf("%s.%d", path, i+1)
		if err := os.Rename(from, to); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if err := os.Chmod(to, 0o600); err != nil {
			return err
		}
	}
	return nil
}
