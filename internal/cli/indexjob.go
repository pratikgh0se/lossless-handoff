package cli

// The index_words job (LLD 2.4, 7.7 index locks; contract S6A1). It takes the
// lock file of its project, makes the index file and reads the chat files of the
// project into it (indexscope.go). After indexLimit it queues a continue job, so
// the first index of a big project does not hold the queue and the lock for long.

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/recall"
)

const (
	lockedWait = 30 * time.Second // before a job that found the lock held runs again
	indexLimit = 30 * time.Second // of the work of one job; tested after a committed part
)

// errLocked means the job went back to the queue: another process holds the lock.
var errLocked = errors.New("index_locked")

// errAtLimit means the limit passed and a chat file has a line that is left.
var errAtLimit = errors.New("index_limit")

// indexWords does the work of an index_words job. The lock stays held until
// runJob has ended the row.
func (a *app) indexWords(db *sql.DB, j *job) error {
	path, err := a.lockIndex(db, j)
	if err != nil {
		return err
	}
	if err := recall.Make(path); err != nil {
		return err
	}
	return a.indexChats(db, j, path)
}

// lockIndex takes the lock of the project of an index job and gives the path of
// its index file. A job that found the lock held is queued again (errLocked).
func (a *app) lockIndex(db *sql.DB, j *job) (string, error) {
	var key string
	if err := db.QueryRow("SELECT p.project_key FROM jobs j JOIN projects p ON p.id = j.project_id WHERE j.id = ?",
		j.id).Scan(&key); err != nil {
		return "", err
	}
	dir := filepath.Join(a.home, "recall")
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.Chmod(dir, 0o700)); err != nil {
		return "", err
	}
	lock, err := recall.OpenPrivate(filepath.Join(dir, key+".lock"))
	if err != nil {
		return "", err
	}
	j.unlock = func() { lock.Close() }
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); errors.Is(err, syscall.EWOULDBLOCK) {
		return "", requeueLocked(db, j)
	} else if err != nil {
		return "", err
	}
	return filepath.Join(dir, key+".db"), nil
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
