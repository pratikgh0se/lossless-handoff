package recall

import (
	"bufio"
	"database/sql"
	"errors"
	"io"
	"os"
	"syscall"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
)

// Index stores the messages of the whole lines of a chat file that are past its
// cursor, and moves the cursor, in one transaction. A file that is shorter than
// its cursor is read again from byte 0. fence is called before the commit. An
// error of the chat file itself is a *fs.PathError.
func Index(db *sql.DB, path, sid, chain string, fence func() error) error {
	// A link or a FIFO that took the place of the file is not followed or waited for.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var off int64
	if err := tx.QueryRow("SELECT off FROM files WHERE path = ?", path).Scan(&off); err != nil &&
		!errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if info.Size() < off {
		off = 0
		for _, drop := range []string{
			"INSERT INTO msgs_fts (msgs_fts, rowid, text) SELECT 'delete', id, text FROM msgs WHERE path = ?",
			"DELETE FROM chunks WHERE msg_id IN (SELECT id FROM msgs WHERE path = ?)",
			"DELETE FROM msgs WHERE path = ?",
			"UPDATE files SET meaning_off = 0 WHERE path = ?",
		} {
			if _, err := tx.Exec(drop, path); err != nil {
				return err
			}
		}
	}

	// The lines before the cursor are read too: they give the line number.
	lines := bufio.NewReader(f)
	var end int64 // the byte after the last whole line
	for n := 1; ; n++ {
		line, err := lines.ReadBytes('\n')
		if err == io.EOF {
			break // a line with no end is still being written
		}
		if err != nil {
			return err
		}
		if end += int64(len(line)); end <= off {
			continue
		}
		for _, m := range owner.Messages(line) {
			// A file that was rewritten and grew can give a line that is stored: that row stays.
			res, err := tx.Exec(`INSERT OR IGNORE INTO msgs (path, line, uuid, ts, role, text)
				VALUES (?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?)`, path, n, m.UUID, m.TS, m.Role, m.Text)
			if err != nil {
				return err
			}
			if added, err := res.RowsAffected(); err != nil {
				return err
			} else if added == 0 {
				continue
			}
			if _, err := tx.Exec("INSERT INTO msgs_fts (rowid, text) VALUES (last_insert_rowid(), ?)", m.Text); err != nil {
				return err
			}
		}
	}

	if _, err := tx.Exec(`INSERT INTO files (path, sid, chain, off, size, mtime) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (path) DO UPDATE SET sid = excluded.sid, chain = excluded.chain, off = excluded.off,
		size = excluded.size, mtime = excluded.mtime`,
		path, sid, chain, end, max(info.Size(), end), info.ModTime().Unix()); err != nil {
		return err
	}
	if err := fence(); err != nil {
		return err
	}
	return tx.Commit()
}
