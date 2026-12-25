package cli

// The index_words job (LLD 2.4, 7.7 index locks; contract S6A1). It takes the
// lock file of its project, makes the index file and reads the chat files of the
// project into it.

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/recall"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const lockedWait = 30 * time.Second // before a job that found the lock held runs again

// errLocked means the job went back to the queue: another process holds the lock.
var errLocked = errors.New("index_locked")

var g2Name = regexp.MustCompile(`^[A-Za-z0-9_-]+$`) // of a session in a hit id (B.4)

// indexWords does the work of an index_words job. The lock stays held until
// runJob has ended the row.
func (a *app) indexWords(db *sql.DB, j *job) error {
	var key string
	if err := db.QueryRow("SELECT p.project_key FROM jobs j JOIN projects p ON p.id = j.project_id WHERE j.id = ?",
		j.id).Scan(&key); err != nil {
		return err
	}
	dir := filepath.Join(a.home, "recall")
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.Chmod(dir, 0o700)); err != nil {
		return err
	}
	lock, err := recall.OpenPrivate(filepath.Join(dir, key+".lock"))
	if err != nil {
		return err
	}
	j.unlock = func() { lock.Close() }
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); errors.Is(err, syscall.EWOULDBLOCK) {
		return requeueLocked(db, j)
	} else if err != nil {
		return err
	}
	path := filepath.Join(dir, key+".db")
	if err := recall.Make(path); err != nil {
		return err
	}
	return a.indexChats(db, j, path)
}

type chatFile struct{ path, sid, chain string }

// indexChats reads the chat file of each session of the primary chains of the
// project of j into the index file at path.
func (a *app) indexChats(db *sql.DB, j *job, path string) error {
	chats, err := primaryChats(db, j)
	if err != nil {
		return err
	}
	index, err := store.OpenWrite(path)
	if err != nil {
		return err
	}
	defer index.Close()
	for _, c := range chats {
		// Only a regular file, not a link, inside the projects folder (contract R14).
		info, err := os.Lstat(c.path)
		if err != nil || !info.Mode().IsRegular() || !paths.InClaudeProjects(c.path) || !g2Name.MatchString(c.sid) {
			continue
		}
		err = recall.Index(index, c.path, c.sid, c.chain, func() error { return j.fence(db) })
		if errors.As(err, new(*fs.PathError)) { // the next index job tries this file again
			a.logEvent("error", map[string]any{"message": "chat file: " + err.Error()})
		} else if err != nil {
			return err
		}
	}
	return nil
}

func primaryChats(db *sql.DB, j *job) (out []chatFile, err error) {
	rows, err := db.Query(`SELECT s.transcript, s.sid, s.chain FROM jobs j
		JOIN chat_projects c ON c.project_id = j.project_id AND c.role = 'primary'
		JOIN sessions s ON s.chain = c.chain WHERE j.id = ? ORDER BY s.transcript`, j.id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c chatFile
		if err := rows.Scan(&c.path, &c.sid, &c.chain); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// requeueLocked puts j back for later and undoes the count of its claim.
func requeueLocked(db *sql.DB, j *job) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := j.fence(tx); err != nil {
		return err
	}
	// Rounded up to the next millisecond of the stored form, so the wait is never short.
	until := j.clock().Add(lockedWait + time.Millisecond).Format(logx.TimeFormat)
	if err := errors.Join(requeueCapped(tx, j, until, true), tx.Commit()); err != nil {
		return err
	}
	return errLocked
}
