package cli

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/project"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// lookup reads prefix and project_key of one project from the common file.
// Both are "" when no row matches.
func (a *app) lookup(q string, args ...any) (prefix, key string, err error) {
	db, err := store.OpenRead(store.Path(a.home, "common"))
	if err != nil {
		return "", "", err
	}
	defer db.Close()
	err = db.QueryRow(q, args...).Scan(&prefix, &key)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return prefix, key, err
}

// projectKey is the store file key of a registered prefix, or "".
func (a *app) projectKey(prefix string) (string, error) {
	_, key, err := a.lookup("SELECT prefix, project_key FROM projects WHERE prefix = ?", prefix)
	return key, err
}

// context is the project of a command that has no full id (G.1): --project,
// else the session's primary project, else the registered project of the cwd.
func (a *app) context(flagged string) (prefix, key string, err error) {
	if flagged != "" {
		key, err = a.projectKey(flagged)
		if err == nil && key == "" {
			err = usageError("no_project: " + flagged)
		}
		return flagged, key, err
	}
	if sid := os.Getenv("CLAUDE_CODE_SESSION_ID"); sid != "" {
		prefix, key, err = a.lookup(`SELECT p.prefix, p.project_key FROM sessions s
			JOIN chat_projects c ON c.chain = s.chain AND c.role = 'primary'
			JOIN projects p ON p.id = c.project_id WHERE s.sid = ?`, sid)
		if err != nil || key != "" {
			return prefix, key, err
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	if root, ok := project.Detect(cwd); ok {
		// Row 1 is the common file, which has no root.
		prefix, key, err = a.lookup("SELECT prefix, project_key FROM projects WHERE root = ? AND id <> 1", root)
		if err != nil || key != "" {
			return prefix, key, err
		}
	}
	return "", "", usageError("no_project: give --project or run in a registered project")
}

// unknownShort is the error for a number that the context file lacks. It names
// the full ids with that number in the common and linked files (2.2).
func (a *app) unknownShort(id string, num int64, contextKey string) error {
	keys := []string{"common"}
	linked, err := query(store.Path(a.home, "common"), `SELECT p.project_key FROM sessions s
		JOIN chat_projects c ON c.chain = s.chain AND c.role = 'linked'
		JOIN projects p ON p.id = c.project_id WHERE s.sid = ? ORDER BY p.id`, os.Getenv("CLAUDE_CODE_SESSION_ID"))
	if err != nil {
		return err
	}
	for _, r := range linked {
		keys = append(keys, fmt.Sprint(r["project_key"]))
	}
	var others []string
	for _, key := range keys {
		if key == contextKey {
			continue
		}
		entry, err := a.entry(key, "num", num)
		if err != nil {
			return err
		}
		if entry != nil {
			others = append(others, fmt.Sprint(entry["id"]))
		}
	}
	msg := "unknown_id: " + echo(id)
	if len(others) > 0 {
		msg += " (that number is " + strings.Join(others, ", ") + ")"
	}
	return usageError(msg)
}
