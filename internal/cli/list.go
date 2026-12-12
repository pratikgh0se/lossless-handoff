package cli

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// projectKey finds the store file key of a registered prefix.
func (a *app) projectKey(prefix string) (string, error) {
	db, err := store.OpenRead(store.Path(a.home, "common"))
	if err != nil {
		return "", err
	}
	defer db.Close()
	var key string
	err = db.QueryRow("SELECT project_key FROM projects WHERE prefix = ?", prefix).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", usageError("no_project: " + prefix)
	}
	return key, err
}

func (a *app) list(args []string) error {
	flags := flag.NewFlagSet("list", flag.ContinueOnError)
	project := flags.String("project", "", "")
	kind := flags.String("kind", "", "")
	priority := flags.String("priority", "", "")
	status := flags.String("status", "active", "")
	labels := flags.String("labels", "", "")
	questions := flags.Bool("questions", false, "")
	limit := flags.Int("limit", 50, "")
	asJSON := flags.Bool("json", false, "")
	rest, err := parse(flags, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 || *limit < 1 {
		return usageError("usage: pa list --project P [filters] [--limit N] [--json]")
	}
	if *project == "" {
		return usageError("no_project: give --project")
	}
	key, err := a.projectKey(*project)
	if err != nil {
		return err
	}

	query := "SELECT id, kind, text, why, priority, status, hold, trust, created_at FROM entries WHERE status = ?"
	params := []any{*status}
	if *kind != "" {
		query, params = query+" AND kind = ?", append(params, *kind)
	}
	if *priority != "" {
		query, params = query+" AND priority = ?", append(params, *priority)
	}
	// An entry matches when it has every asked label.
	for _, l := range strings.FieldsFunc(*labels, func(r rune) bool { return r == ',' || r == ' ' }) {
		query += " AND instr(' ' || replace(labels, ',', ' ') || ' ', ' ' || ? || ' ') > 0"
		params = append(params, l)
	}
	query += " ORDER BY num LIMIT ?"
	if *questions {
		query, params = "SELECT id, tag, text FROM questions WHERE status = 'pending' ORDER BY id LIMIT ?", nil
	}
	params = append(params, *limit)

	// A project file is made at its first write; until then it lists nothing.
	rows := []map[string]any{}
	path := store.Path(a.home, key)
	if _, err := os.Stat(path); err == nil {
		db, err := store.OpenRead(path)
		if err != nil {
			return err
		}
		defer db.Close()
		if rows, err = store.Rows(db, query, params...); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if *asJSON {
		return a.printJSON(rows)
	}
	for _, r := range rows {
		if *questions {
			fmt.Fprintf(a.stdout, "%s %s %s\n", r["id"], r["tag"], oneLine(r["text"]))
		} else {
			fmt.Fprintf(a.stdout, "- %s [%s] %s\n", r["id"], r["kind"], cut(oneLine(r["text"]), 100))
		}
	}
	return nil
}

func oneLine(v any) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(fmt.Sprint(v))
}

// cut limits s to max bytes on a character boundary; the mark counts inside.
func cut(s string, max int) string {
	if len(s) <= max {
		return s
	}
	const mark = "…"
	n := max - len(mark)
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + mark
}
