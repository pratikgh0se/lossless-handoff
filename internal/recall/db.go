// Package recall holds the index files of the chat search (LLD 2.4).
package recall

import (
	"errors"
	"io/fs"
	"os"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// schema is the recall index of LLD 2.4.
const schema = `
CREATE TABLE files (path TEXT PRIMARY KEY, sid TEXT NOT NULL, chain TEXT NOT NULL, agent TEXT, off INTEGER NOT NULL,
  size INTEGER NOT NULL, mtime INTEGER NOT NULL, meaning_off INTEGER NOT NULL DEFAULT 0);
CREATE TABLE msgs (id INTEGER PRIMARY KEY, path TEXT NOT NULL, line INTEGER NOT NULL, uuid TEXT, ts TEXT,
  role TEXT NOT NULL CHECK (role IN ('user','assistant','tool')), text TEXT NOT NULL, UNIQUE (path, line, role));
CREATE VIRTUAL TABLE msgs_fts USING fts5(text, content='msgs', content_rowid='id', tokenize='unicode61 remove_diacritics 2');
CREATE TABLE chunks (msg_id INTEGER NOT NULL REFERENCES msgs(id), chunk INTEGER NOT NULL, vec BLOB NOT NULL,  -- 1024 × float32, unit length
  PRIMARY KEY (msg_id, chunk));
CREATE TABLE meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);
INSERT INTO meta (k, v) VALUES ('schema_version', '1');
`

// OpenPrivate opens a file, makes it if missing and sets its mode to 0600.
func OpenPrivate(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Make makes the index file and its tables if they are missing.
func Make(path string) error {
	f, err := OpenPrivate(path)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// SQLite gives new side files the mode of the file; fix those that exist.
	for _, side := range []string{path + "-wal", path + "-shm"} {
		if err := os.Chmod(side, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	db, err := store.OpenWrite(path)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var made bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE name = 'meta')").Scan(&made); err != nil || made {
		return err
	}
	if _, err := tx.Exec(schema); err != nil {
		return err
	}
	return tx.Commit()
}
