package cli

// The index_meaning job (LLD 9.6, 2.4, B.6; contract S6B2). It reads the index
// file of its project only, never a chat file, and gives each user and assistant
// message the vectors of its chunks. A failed call fails the job, and at its time
// limit the job stops: a later job embeds the chunks that have no vector.

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/recall"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	meaningBatch   = 32                // chunks of one call
	meaningTimeout = 60 * time.Second  // of one call
	meaningLimit   = 600 * time.Second // of the work of one job; tested before a call
)

// meaningChunk is a chunk that has no vector yet.
type meaningChunk struct {
	msg  int64
	n    int
	text string // masked
}

// meaningFile is a chat file whose cursor moves to off when the chunks before
// end have their vectors.
type meaningFile struct {
	path string
	off  int64
	end  int
}

// indexMeaning does the work of an index_meaning job.
func (a *app) indexMeaning(db *sql.DB, j *job) error {
	deadline := time.Now().Add(a.seam("PA_INDEX_MEANING_LIMIT_S", meaningLimit))
	path, err := a.lockIndex(db, j)
	if err != nil {
		return err
	}
	index, err := a.openMeaning(path)
	if index == nil || err != nil {
		return err
	}
	defer index.Close()
	fence := func() error { return j.fence(db) }
	if err := useModel(index, a.embedModel(), fence); err != nil {
		return err
	}
	chunks, files, err := pendingChunks(index)
	if err != nil {
		return err
	}
	err = a.embedChunks(index, chunks, files, fence, deadline)
	if errors.Is(err, errCallFailed) {
		reason := embedReason(err)
		a.logEvent("embed_fail", map[string]any{"job_id": j.id, "reason": reason})
		// Fenced: a job that lost its row changes nothing, and runJob logs lease_lost.
		if _, dbErr := db.Exec("UPDATE jobs SET result = ? WHERE id = ? AND status = 'running' AND pid = ? AND attempts = ?",
			reason, j.id, j.pid, j.attempts); dbErr != nil {
			return dbErr
		}
	}
	return err
}

// openMeaning opens the index file at path, or gives nil when the job has
// nothing to do: meaning search is off, or the project has no index file.
func (a *app) openMeaning(path string) (*sql.DB, error) {
	if on, err := config.MeaningSearch(a.home); err != nil || !on { // no text is sent
		return nil, err
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if err := recall.Make(path); err != nil {
		return nil, err
	}
	return store.OpenWrite(path)
}

// embedChunks gives each chunk its vector, batch by batch, and moves the cursor
// of each file whose chunks all have one. Past the deadline it makes no call.
func (a *app) embedChunks(index *sql.DB, chunks []meaningChunk, files []meaningFile, fence func() error, deadline time.Time) error {
	for done := 0; ; {
		for len(files) > 0 && files[0].end <= done {
			if err := fence(); err != nil {
				return err
			}
			if _, err := index.Exec("UPDATE files SET meaning_off = ? WHERE path = ?", files[0].off, files[0].path); err != nil {
				return err
			}
			files = files[1:]
		}
		if done == len(chunks) || !time.Now().Before(deadline) {
			return nil
		}
		batch := chunks[done:min(done+meaningBatch, len(chunks))]
		if err := a.embedBatch(index, batch, fence); err != nil {
			return err
		}
		done += len(batch)
	}
}

// useModel drops the vectors of another model, so that they are built again.
func useModel(index *sql.DB, model string, fence func() error) error {
	tx, err := index.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var stored string
	err = tx.QueryRow("SELECT v FROM meta WHERE k = 'model'").Scan(&stored)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if stored == model {
		return nil
	}
	for _, query := range []string{"DELETE FROM chunks", "UPDATE files SET meaning_off = 0"} {
		if _, err := tx.Exec(query); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("INSERT OR REPLACE INTO meta (k, v) VALUES ('model', ?)", model); err != nil {
		return err
	}
	if err := fence(); err != nil {
		return err
	}
	return tx.Commit()
}

// pendingChunks gives the chunks with no vector of the main files past their
// cursor, the newest file first, and those files. A subagent file has word
// search only (LLD 9.1).
func pendingChunks(index *sql.DB) (chunks []meaningChunk, files []meaningFile, err error) {
	rows, err := index.Query("SELECT path, off FROM files WHERE meaning_off < off AND agent IS NULL ORDER BY mtime DESC, path")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f meaningFile
		if err := rows.Scan(&f.path, &f.off); err != nil {
			return nil, nil, err
		}
		files = append(files, f)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for i := range files {
		if chunks, err = fileChunks(index, files[i].path, chunks); err != nil {
			return nil, nil, err
		}
		files[i].end = len(chunks)
	}
	return chunks, files, nil
}

// fileChunks appends the chunks with no vector of one file, in the order of the
// lines. The text is masked before it is cut, so no cut leaves a part of a key.
func fileChunks(index *sql.DB, path string, out []meaningChunk) ([]meaningChunk, error) {
	type key struct {
		msg int64
		n   int
	}
	stored := map[key]bool{}
	var last int64 // the last message with a vector
	rows, err := index.Query("SELECT c.msg_id, c.chunk FROM chunks c JOIN msgs m ON m.id = c.msg_id WHERE m.path = ? ORDER BY m.line, m.id", path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k key
		if err := rows.Scan(&k.msg, &k.n); err != nil {
			return nil, err
		}
		stored[k] = true
		last = k.msg
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	msgs, err := index.Query("SELECT id, text FROM msgs WHERE path = ? AND role IN ('user', 'assistant') ORDER BY line, id", path)
	if err != nil {
		return nil, err
	}
	defer msgs.Close()
	for msgs.Next() {
		var id int64
		var text string
		if err := msgs.Scan(&id, &text); err != nil {
			return nil, err
		}
		// The mask is slow: a message that has all its vectors needs none. The
		// vectors come in the order of the messages, so only the last one with a
		// vector can lack a chunk that the mask adds.
		complete := id != last
		for n := range recall.Chunks(text) {
			complete = complete && stored[key{id, n}]
		}
		if complete {
			continue
		}
		for n, chunk := range recall.Chunks(owner.Mask(text)) {
			if !stored[key{id, n}] {
				out = append(out, meaningChunk{id, n, chunk})
			}
		}
	}
	return out, msgs.Err()
}

// embedBatch makes one call and commits its vectors. No transaction is open
// during the call, so a reader never waits for it.
func (a *app) embedBatch(index *sql.DB, batch []meaningChunk, fence func() error) error {
	texts := make([]string, len(batch))
	for i, c := range batch {
		texts[i] = c.text
	}
	if err := fence(); err != nil {
		return err
	}
	vecs, err := a.requestVecs(texts, meaningTimeout)
	if err != nil {
		return fmt.Errorf("%w: %w", errCallFailed, err)
	}
	tx, err := index.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, c := range batch {
		if _, err := tx.Exec("INSERT INTO chunks (msg_id, chunk, vec) VALUES (?, ?, ?)", c.msg, c.n, encodeVec(vecs[i])); err != nil {
			return err
		}
	}
	if err := fence(); err != nil {
		return err
	}
	return tx.Commit()
}
