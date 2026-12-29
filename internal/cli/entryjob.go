package cli

// The embed_entries job (LLD 9.6, 4.4; contract S6B8). It builds entries_fts of
// the store file of its project again, then gives each active or proposed entry
// with no vector its vector. It takes no lock file.

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	entriesBusyWait = time.Second       // for the lock of the store file
	entriesLimit    = 120 * time.Second // of the work of one job; tested before a call
)

type bareEntry struct{ id, text, why string }

// embedEntries does the work of an embed_entries job. A job that found its store
// file busy is queued again (errLocked).
func (a *app) embedEntries(db *sql.DB, j *job) error {
	err := a.repairEntries(db, j)
	if store.Busy(err) {
		return requeueLocked(db, j)
	}
	return err
}

func (a *app) repairEntries(db *sql.DB, j *job) error {
	deadline := time.Now().Add(entriesLimit)
	var key string
	if err := db.QueryRow("SELECT p.project_key FROM jobs j JOIN projects p ON p.id = j.project_id WHERE j.id = ?",
		j.id).Scan(&key); err != nil {
		return err
	}
	path := store.Path(a.home, key)
	if ok, err := hasEntries(path); !ok || err != nil {
		return err
	}
	file, err := store.OpenWriteWait(path, entriesBusyWait)
	if err != nil {
		return err
	}
	defer file.Close()
	fence := func() error { return j.fence(db) }
	tx, err := file.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := errors.Join(rebuildFTS(tx), fence()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if on, err := config.MeaningSearch(a.home); err != nil || !on { // no text is sent
		return err
	}
	entries, err := bareEntries(file)
	if err != nil {
		return err
	}
	for len(entries) > 0 && time.Now().Before(deadline) {
		n := min(meaningBatch, len(entries))
		if err := a.embedEntryBatch(file, entries[:n], fence); err != nil {
			return a.callFailed(db, j, err)
		}
		entries = entries[n:]
	}
	return nil
}

// hasEntries is false for a store file that is missing, empty or has no entries
// table. It writes nothing to such a file and leaves no -wal or -shm behind.
func hasEntries(path string) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && info.Size() == 0 {
		return false, nil
	} else if err != nil {
		return false, err
	}
	db, err := openAsIs(path)
	if err != nil {
		return false, err
	}
	defer db.Close()
	var tables int
	err = db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'entries'").Scan(&tables)
	return tables > 0, err
}

// openAsIs opens an existing file and keeps its journal mode, so that a read
// changes nothing. Closing the only connection removes the -wal and -shm that it
// made, which a read-only open cannot do.
func openAsIs(path string) (*sql.DB, error) {
	u := url.URL{Scheme: "file", Path: path}
	return sql.Open("sqlite", fmt.Sprintf("%s?mode=rw&_pragma=busy_timeout(%d)", u.String(), entriesBusyWait.Milliseconds()))
}

// callFailed records the reason of a failed batch call in the log and in the row
// of j. It gives err back, or the error of the record.
func (a *app) callFailed(db *sql.DB, j *job, err error) error {
	if !errors.Is(err, errCallFailed) {
		return err
	}
	reason := embedReason(err)
	a.logEvent("embed_fail", map[string]any{"job_id": j.id, "reason": reason})
	// Fenced: a job that lost its row changes nothing, and runJob logs lease_lost.
	if _, dbErr := db.Exec("UPDATE jobs SET result = ? WHERE id = ? AND status = 'running' AND pid = ? AND attempts = ?",
		reason, j.id, j.pid, j.attempts); dbErr != nil {
		return dbErr
	}
	return err
}

func bareEntries(file *sql.DB) (out []bareEntry, err error) {
	rows, err := file.Query(`SELECT e.id, e.text, e.why FROM entries e LEFT JOIN entry_vecs v ON v.entry_id = e.id
		WHERE v.entry_id IS NULL AND e.status IN ('active', 'proposed') ORDER BY e.num`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e bareEntry
		if err := rows.Scan(&e.id, &e.text, &e.why); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// embedEntryBatch makes one call and commits its vectors. No transaction is open
// during the call.
func (a *app) embedEntryBatch(file *sql.DB, batch []bareEntry, fence func() error) error {
	texts := make([]string, len(batch))
	for i, e := range batch {
		texts[i] = owner.Mask(e.text + "\n" + e.why)
	}
	if err := fence(); err != nil {
		return err
	}
	vecs, err := a.requestVecs(texts, meaningTimeout)
	if err != nil {
		return fmt.Errorf("%w: %w", errCallFailed, err)
	}
	tx, err := file.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, e := range batch {
		// A row that another process made meanwhile stays. An entry that changed
		// meanwhile gets none: the vector is not of its present text.
		if _, err := tx.Exec(`INSERT OR IGNORE INTO entry_vecs (entry_id, model, vec) SELECT id, ?, ? FROM entries
			WHERE id = ? AND text = ? AND why = ? AND status IN ('active', 'proposed')`,
			a.embedModel(), encodeVec(vecs[i]), e.id, e.text, e.why); err != nil {
			return err
		}
	}
	if err := fence(); err != nil {
		return err
	}
	return tx.Commit()
}

// queueEmbed queues the embed_entries job of a save that got no vector. The
// entry is committed already, so an error is logged and does not fail the save.
func (a *app) queueEmbed(project int64, chain string) {
	if on, err := config.MeaningSearch(a.home); err != nil || !on { // no call was made
		return
	}
	drops, err := func() ([]map[string]any, error) {
		db, err := store.OpenWrite(store.Path(a.home, "common"))
		if err != nil {
			return nil, err
		}
		defer db.Close()
		tx, err := db.Begin()
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		_, drops, err := queueIndexJob(tx, "embed_entries", project, "save", a.clock())
		if err != nil {
			return nil, err
		}
		return drops, tx.Commit()
	}()
	if err != nil {
		a.logEvent("error", map[string]any{"chain": chain, "message": "embed_entries queue: " + err.Error()})
		return
	}
	a.logDrops("", drops)
}
