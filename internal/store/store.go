// Package store holds the SQLite store files (LLD 2.1, 2.3).
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
)

// Version is the PRAGMA user_version that this binary writes.
const Version = 1

// ImportSeenIfMissing makes import_seen; the import does it, with no new schema
// version (2.3, 12.5).
const ImportSeenIfMissing = `CREATE TABLE IF NOT EXISTS import_seen (ledger_key TEXT NOT NULL, old_id TEXT NOT NULL,
	line_sha TEXT NOT NULL, appended TEXT NOT NULL DEFAULT '' CHECK (appended IN ('','planned','done')),
	PRIMARY KEY (ledger_key, old_id))`

// ErrNewer means a store file has a schema that this binary does not know.
var ErrNewer = errors.New("schema_newer: a store file has a newer schema version")

// Path is the store file of a project key.
func Path(home, key string) string { return filepath.Join(home, "stores", key+".db") }

// Busy reports a store that stayed locked past busy_timeout.
func Busy(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && (e.Code()&0xff == 5 || e.Code()&0xff == 6) // BUSY, LOCKED
}

// Wait is how long a CLI process waits for a lock (2.1).
const Wait = 10 * time.Second

func open(path string, wait time.Duration, params string) (*sql.DB, error) {
	u := url.URL{Scheme: "file", Path: path}
	return sql.Open("sqlite", fmt.Sprintf("%s?_pragma=busy_timeout(%d)&%s", u.String(), wait.Milliseconds(), params))
}

// OpenRead opens an existing store file read-only.
func OpenRead(path string) (*sql.DB, error) { return OpenReadWait(path, Wait) }

// OpenReadWait is OpenRead for a caller that cannot wait long for the lock.
func OpenReadWait(path string, wait time.Duration) (*sql.DB, error) {
	return open(path, wait, "mode=ro")
}

// CheckVersion refuses a store file with a schema that this binary does not
// know. It changes nothing, as Files does.
func CheckVersion(path string, wait time.Duration) error {
	db, err := OpenReadWait(path, wait)
	if err != nil {
		return err
	}
	defer db.Close()
	if v, err := userVersion(db); err != nil || v <= Version {
		return err
	}
	return ErrNewer
}

func userVersion(q interface{ QueryRow(string, ...any) *sql.Row }) (v int, err error) {
	err = q.QueryRow("PRAGMA user_version").Scan(&v)
	return v, err
}

// Files fixes the mode of every store file, checks its schema version and
// returns the paths of the files that hold a schema.
func Files(home string, logEvent func(string, map[string]any)) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(home, "stores"))
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".db" {
			continue
		}
		path := filepath.Join(home, "stores", e.Name())
		if err := fixModes(path, logEvent); err != nil {
			return nil, err
		}
		v, err := fileVersion(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		if v > Version {
			return nil, ErrNewer
		}
		if v > 0 {
			files = append(files, path)
		}
	}
	return files, nil
}

func fileVersion(path string) (int, error) {
	db, err := OpenRead(path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	return userVersion(db)
}

func fixModes(path string, logEvent func(string, map[string]any)) error {
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		info, err := os.Stat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if old := info.Mode().Perm(); old != 0o600 {
			if err := os.Chmod(p, 0o600); err != nil {
				return err
			}
			logEvent("mode_fixed", map[string]any{"file": filepath.Base(p), "old_mode": fmt.Sprintf("%04o", old)})
		}
	}
	return nil
}

// OpenWrite opens an existing store file for writing; each transaction is
// BEGIN IMMEDIATE (2.1).
func OpenWrite(path string) (*sql.DB, error) { return OpenWriteWait(path, Wait) }

// OpenWriteWait is OpenWrite for a caller that cannot wait long for the lock.
func OpenWriteWait(path string, wait time.Duration) (*sql.DB, error) {
	return open(path, wait, "_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_txlock=immediate")
}

// EnsureCommon creates stores/common.db with its tables and rows if missing.
func EnsureCommon(home string, now time.Time) error {
	common := Project{ID: 1, Prefix: "ALL", Name: "all projects", Key: "common"}
	return create(home, common, func(tx *sql.Tx) error {
		if _, err := tx.Exec(partB); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES (?, '', ?, ?, ?, ?)",
			common.ID, common.Prefix, common.Name, common.Key, now.Format(logx.TimeFormat))
		return err
	})
}

// create makes the store file of p with the part A tables, unless it has a
// schema already. more adds to the same transaction.
func create(home string, p Project, more func(*sql.Tx) error) error {
	unlock, err := paths.Lock(filepath.Join(home, "stores")) // one creator at a time
	if err != nil {
		return err
	}
	defer unlock()
	path := Path(home, p.Key)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := errors.Join(f.Chmod(0o600), f.Close()); err != nil {
		return err
	}
	if v, err := fileVersion(path); err != nil || v > 0 {
		return err // the caller of Files has refused a newer version
	}
	db, err := OpenWrite(path)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(partA); err != nil {
		return err
	}
	// made_at is the real time, never PA_NOW: the night backup tells by it that a
	// file was made again (2.1).
	if _, err := tx.Exec("INSERT INTO meta (k, v) VALUES ('project_id', ?), ('prefix', ?), ('project_key', ?), ('made_at', ?)",
		fmt.Sprint(p.ID), p.Prefix, p.Key, time.Now().UTC().Format(logx.TimeFormat)); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", Version)); err != nil {
		return err
	}
	if more != nil {
		if err := more(tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Querier is a store file or a transaction on one.
type Querier interface {
	Query(string, ...any) (*sql.Rows, error)
}

// Rows runs a query and returns each row keyed by its column names.
func Rows(db Querier, query string, args ...any) ([]map[string]any, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(cols))
		for i, c := range cols {
			row[c] = values[i]
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
