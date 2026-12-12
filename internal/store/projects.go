package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/project"
)

// Project is one row of projects.
type Project struct {
	ID                      int64
	Root, Prefix, Name, Key string
}

// Register returns the project of root, adding its row when it is new. tx must
// be a write transaction on the common file.
func Register(tx *sql.Tx, root string, now time.Time) (Project, error) {
	p := Project{Root: root, Name: filepath.Base(root), Key: project.Key(root)}
	err := tx.QueryRow("SELECT id, prefix, name, project_key FROM projects WHERE root = ?", root).
		Scan(&p.ID, &p.Prefix, &p.Name, &p.Key)
	if !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	taken := map[string]bool{}
	rows, err := tx.Query("SELECT prefix FROM projects")
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var prefix string
		if err := rows.Scan(&prefix); err != nil {
			return p, err
		}
		taken[prefix] = true
	}
	if err := rows.Err(); err != nil {
		return p, err
	}
	if p.Prefix, err = project.Prefix(p.Name, func(s string) bool { return taken[s] }); err != nil {
		return p, err
	}
	res, err := tx.Exec("INSERT INTO projects (root, prefix, name, project_key, created_at) VALUES (?, ?, ?, ?, ?)",
		p.Root, p.Prefix, p.Name, p.Key, now.Format(logx.TimeFormat))
	if err != nil {
		return p, err
	}
	p.ID, err = res.LastInsertId()
	return p, err
}

// OpenProject opens the store file of p for writing. The first write creates it.
func OpenProject(home string, p Project) (*sql.DB, error) {
	if err := create(home, p, nil); err != nil {
		return nil, err
	}
	return OpenWrite(Path(home, p.Key))
}
