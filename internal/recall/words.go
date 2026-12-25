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

// Open opens a chat file for reading. A link or a FIFO that took the place of
// the file is not followed or waited for.
func Open(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

// File is a chat file of the index. Agent is "" for a main file.
type File struct{ Path, SID, Chain, Agent string }

// Index stores the messages of the whole lines of a chat file that are past its
// cursor, and moves the cursor, in one transaction. A file that is shorter than
// its cursor is read again from byte 0. fence is called before the commit. An
// error of the chat file itself is a *fs.PathError.
func Index(db *sql.DB, c File, fence func() error) error {
	f, err := Open(c.Path)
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

	off, err := cursor(tx, c.Path, info.Size())
	if err != nil {
		return err
	}
	end, err := addLines(tx, f, c.Path, off)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO files (path, sid, chain, agent, off, size, mtime) VALUES (?, ?, ?, NULLIF(?, ''), ?, ?, ?)
		ON CONFLICT (path) DO UPDATE SET sid = excluded.sid, chain = excluded.chain, off = excluded.off,
		size = excluded.size, mtime = excluded.mtime`,
		c.Path, c.SID, c.Chain, c.Agent, end, max(info.Size(), end), info.ModTime().Unix()); err != nil {
		return err
	}
	if err := fence(); err != nil {
		return err
	}
	return tx.Commit()
}

// cursor gives the byte that the next read of the chat file starts from. For a
// file that is shorter than its cursor it drops the stored rows and gives 0.
func cursor(tx *sql.Tx, path string, size int64) (off int64, err error) {
	err = tx.QueryRow("SELECT off FROM files WHERE path = ?", path).Scan(&off)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil || size >= off {
		return off, err
	}
	for _, drop := range []string{
		"INSERT INTO msgs_fts (msgs_fts, rowid, text) SELECT 'delete', id, text FROM msgs WHERE path = ?",
		"DELETE FROM chunks WHERE msg_id IN (SELECT id FROM msgs WHERE path = ?)",
		"DELETE FROM msgs WHERE path = ?",
		"UPDATE files SET meaning_off = 0 WHERE path = ?",
	} {
		if _, err := tx.Exec(drop, path); err != nil {
			return 0, err
		}
	}
	return 0, nil
}

// addLines stores the messages of the whole lines past off and gives the byte
// after the last whole line. The lines before off are read too: they give the
// line number.
func addLines(tx *sql.Tx, f io.Reader, path string, off int64) (end int64, err error) {
	lines := bufio.NewReader(f)
	for n := 1; ; n++ {
		line, err := lines.ReadBytes('\n')
		if err == io.EOF {
			return end, nil // a line with no end is still being written
		}
		if err != nil {
			return 0, err
		}
		if end += int64(len(line)); end <= off {
			continue
		}
		for _, m := range owner.Messages(line) {
			if err := addMessage(tx, path, n, m); err != nil {
				return 0, err
			}
		}
	}
}

// addMessage stores one row and its words. A file that was rewritten and grew
// can give a line that is stored: that row stays.
func addMessage(tx *sql.Tx, path string, line int, m owner.Message) error {
	res, err := tx.Exec(`INSERT OR IGNORE INTO msgs (path, line, uuid, ts, role, text)
		VALUES (?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?)`, path, line, m.UUID, m.TS, m.Role, m.Text)
	if err != nil {
		return err
	}
	if added, err := res.RowsAffected(); err != nil || added == 0 {
		return err
	}
	_, err = tx.Exec("INSERT INTO msgs_fts (rowid, text) VALUES (last_insert_rowid(), ?)", m.Text)
	return err
}
