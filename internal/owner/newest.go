package owner

// The words of a command of the command-quote rule with no --quote (11.1).

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	notConfirmed = "input_not_confirmed"
	inPaste      = "quote_in_paste"
)

// typedRow is the newest typed row of a chain; SourceID is "" when it has none.
type typedRow struct {
	Input
	paste, confirmed bool
}

// Newest runs the scan and gives the newest typed message of a chain. refused is
// "" when that message can order a command; no older message ever takes its place.
func (s Scanner) Newest(chain string) (in Input, refused string, err error) {
	db, err := store.OpenRead(store.Path(s.Home, "common"))
	if err != nil {
		return in, "", err
	}
	defer db.Close()
	// The sizes are read first: what is added during the scan is not a miss.
	files, err := mainFiles(db, chain)
	if err != nil {
		return in, "", err
	}
	before, err := newestTyped(db, chain)
	if err != nil {
		return in, "", err
	}
	if err := s.Scan(chain); err != nil {
		return in, "", err
	}
	row, err := newestTyped(db, chain)
	if err != nil {
		return in, "", err
	}
	// A row that is older than before tells that the scan revoked the newest one.
	if row.SourceID == "" || !row.confirmed || row.TS < before.TS {
		return in, notConfirmed, nil
	}
	all, err := scanned(db, files)
	if err != nil || !all {
		return in, notConfirmed, err
	}
	later, err := laterMessage(files, row)
	switch {
	case err != nil || later:
		return in, notConfirmed, err
	case row.paste:
		return in, inPaste, nil
	}
	return row.Input, "", nil
}

func newestTyped(db *sql.DB, chain string) (r typedRow, err error) {
	err = db.QueryRow(`SELECT source_id, kind, words, text_sha, ts, paste_suspect, confirmed FROM owner_inputs
		WHERE chain = ? AND kind = 'typed' ORDER BY ts DESC, rowid DESC LIMIT 1`, chain).
		Scan(&r.SourceID, &r.Kind, &r.Words, &r.TextSHA, &r.TS, &r.paste, &r.confirmed)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return r, err
}

// mainFiles gives the size of each main transcript of a chain that the scan
// reads and that is there.
func mainFiles(db *sql.DB, chain string) (map[string]int64, error) {
	sessions, err := chainSessions(db, chain)
	if err != nil {
		return nil, err
	}
	files := map[string]int64{}
	for _, one := range sessions {
		if !OwnFile(one.transcript, one.sid) || !paths.InClaudeProjects(one.transcript) {
			continue
		}
		info, err := os.Stat(one.transcript)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		files[one.transcript] = info.Size()
	}
	return files, nil
}

// scanned reports that no complete line of files is after its cursor.
func scanned(db *sql.DB, files map[string]int64) (bool, error) {
	for path, size := range files {
		var off int64
		err := db.QueryRow("SELECT off FROM scan_cursors WHERE path = ?", path).Scan(&off)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
		left := false
		see := func([]byte) bool { left = true; return false }
		if err := between(path, off, size, see, nil); err != nil || left {
			return false, err
		}
	}
	return true, nil
}

// laterMessage reports a message of the owner that is newer than row and is not
// the message of row, so it gave no row.
func laterMessage(files map[string]int64, row typedRow) (later bool, err error) {
	at, err := time.Parse(time.RFC3339Nano, row.TS)
	if err != nil {
		return false, err
	}
	var last time.Time
	var words string
	see := func(stamp, message string) {
		if ts, err := time.Parse(time.RFC3339Nano, stamp); err == nil && ts.After(last) {
			last = ts
			words, _ = typed(message)
		}
	}
	human := func(line []byte) bool {
		if !bytes.Contains(line, []byte(`"human"`)) {
			return false
		}
		stamp, message, ok := queued(line)
		if ok {
			see(stamp, message)
		}
		return !ok
	}
	keep := func(r transcriptRecord) {
		if message, ok := r.userText(); ok && r.human() {
			see(r.Timestamp, message)
		}
	}
	for path := range files {
		if err := between(path, 0, math.MaxInt64, human, keep); err != nil {
			return false, err
		}
	}
	// The words as typed: TextSHA is equal for "end D17" and "end D17?".
	same := words != "" && words == row.Words && at.Sub(last).Abs() <= dedupWindow
	return !same && last.After(at.Add(-dedupWindow)), nil
}

// queued reads a message that the owner typed during a turn (R-pa-95).
// transcriptRecord has no field for its form.
func queued(line []byte) (stamp, message string, ok bool) {
	var r struct {
		Type, Timestamp string
		IsSidechain     bool
		Attachment      struct {
			Type, CommandMode string
			Origin            struct{ Kind string }
			Prompt            json.RawMessage
		}
	}
	if json.Unmarshal(line, &r) != nil {
		return "", "", false
	}
	a := r.Attachment
	ok = r.Type == "attachment" && !r.IsSidechain && a.Type == "queued_command" &&
		a.CommandMode == "prompt" && a.Origin.Kind == "human"
	return r.Timestamp, text(blocks(a.Prompt)), ok
}
