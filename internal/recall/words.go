package recall

import (
	"bufio"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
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

const partLines = 2000 // of one part

// Index stores the messages of the whole lines of a chat file that are past its
// cursor, in parts of at most partLines lines. Each part is one transaction: its
// rows and the new cursor. A file that is shorter than its cursor is read again
// from byte 0, and its old rows go in the commit of the first part. fence is
// called before each commit. more is asked after each committed part that read a
// line; when it says no, no other part is read. An error of the chat file itself
// is a *fs.PathError.
func Index(db *sql.DB, c File, fence func() error, more func() bool) error {
	f, info, err := openRegular(c.Path)
	if f == nil {
		return err
	}
	defer f.Close()
	// One reader for all parts: the lines before the cursor are read once.
	r := &reading{c: c, info: info, lines: bufio.NewReader(f)}
	for {
		read, last, err := r.part(db, fence)
		if err != nil {
			return err
		}
		if read > 0 && !more() || last {
			return nil
		}
	}
}

// Pending reports that the chat file has a whole line that is not indexed.
func Pending(db *sql.DB, path string) (bool, error) {
	f, info, err := openRegular(path)
	if f == nil {
		return false, err
	}
	defer f.Close()
	var off int64
	err = db.QueryRow("SELECT off FROM files WHERE path = ?", path).Scan(&off)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if info.Size() < off {
		off = 0
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return false, err
	}
	if _, err := bufio.NewReader(f).ReadBytes('\n'); err != io.EOF {
		return err == nil, err
	}
	return false, nil
}

// openRegular gives no file for one that is not a regular file.
func openRegular(path string) (*os.File, fs.FileInfo, error) {
	f, err := Open(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

// reading is the place of one run in a chat file.
type reading struct {
	c        File
	info     fs.FileInfo
	lines    *bufio.Reader
	n        int   // lines read
	off, end int64 // the cursor at the start, and the byte after line n
}

// part reads and commits the next part. read counts its lines past the cursor;
// last is true when the file has no other whole line.
func (r *reading) part(db *sql.DB, fence func() error) (read int, last bool, err error) {
	tx, err := db.Begin()
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	if r.n == 0 {
		if r.off, err = cursor(tx, r.c.Path, r.info.Size()); err != nil {
			return 0, false, err
		}
	}
	if r.n == 0 && r.off > 0 && r.off == r.info.Size() {
		r.end, last = r.off, true // nothing new: a large file is not read again at each job
	} else if read, last, err = r.add(tx); err != nil {
		return 0, false, err
	}
	if _, err := tx.Exec(`INSERT INTO files (path, sid, chain, agent, off, size, mtime) VALUES (?, ?, ?, NULLIF(?, ''), ?, ?, ?)
		ON CONFLICT (path) DO UPDATE SET sid = excluded.sid, chain = excluded.chain, off = excluded.off,
		size = excluded.size, mtime = excluded.mtime`,
		r.c.Path, r.c.SID, r.c.Chain, r.c.Agent, r.end, max(r.info.Size(), r.end), r.info.ModTime().Unix()); err != nil {
		return 0, false, err
	}
	if err := fence(); err != nil {
		return 0, false, err
	}
	return read, last, tx.Commit()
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

// add stores the messages of at most partLines whole lines past the cursor. The
// lines before the cursor are read too: they give the line number.
func (r *reading) add(tx *sql.Tx) (read int, last bool, err error) {
	for read < partLines {
		line, err := r.lines.ReadBytes('\n')
		if err == io.EOF {
			return read, true, nil // a line with no end is still being written
		}
		if err != nil {
			return 0, false, err
		}
		r.n++
		if r.end += int64(len(line)); r.end <= r.off {
			continue
		}
		read++
		for _, m := range owner.Messages(line) {
			if err := addMessage(tx, r.c.Path, r.n, m); err != nil {
				return 0, false, err
			}
		}
	}
	return read, false, nil
}

// addMessage stores one row and its words. A file that was rewritten and grew
// can give a line that is stored: that row stays.
func addMessage(tx *sql.Tx, path string, line int, m owner.Message) error {
	m.Text = strings.ReplaceAll(m.Text, "\x00", " ") // the FTS functions stop at a NUL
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
