package cli

import (
	"flag"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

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
	_, key, err := a.context(*project)
	if err != nil {
		return err
	}

	query := "SELECT id, kind, text, why, priority, status, hold, trust, created_at, " + unreviewedCol + " FROM entries WHERE status = ?"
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
	if slices.Contains(a.files, path) {
		db, err := store.OpenRead(path)
		if err != nil {
			return err
		}
		defer db.Close()
		if rows, err = store.Rows(db, query, params...); err != nil {
			return err
		}
	}

	return a.printList(rows, *questions, *asJSON)
}

// printList prints entries or questions. Stored text is cleaned before it is
// printed, and before it is cut.
func (a *app) printList(rows []map[string]any, questions, asJSON bool) error {
	var marked []bool // only the text form shows the mark
	for _, r := range rows {
		marked = append(marked, r["unreviewed"] == int64(1))
		delete(r, "unreviewed")
		text, tag := fmt.Sprint(r["text"]), fmt.Sprint(r["tag"])
		deliverRow(r)
		if questions { // its own tag stays
			r["text"] = questionText(text, tag)
		}
	}
	if asJSON {
		return a.printJSON(rows)
	}
	for i, r := range rows {
		if questions {
			fmt.Fprintf(a.stdout, "%s %s %s\n", r["id"], r["tag"], r["text"])
		} else {
			line := fmt.Sprintf("- %s [%s] %s", r["id"], r["kind"], cut(fmt.Sprint(r["text"]), 100))
			if marked[i] {
				line += importMark
			}
			fmt.Fprintln(a.stdout, line)
		}
	}
	return nil
}

func oneLine(v any) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(fmt.Sprint(v))
}

// deliverRow cleans each stored string of a row for print (I18): SQLite can hold
// text in a time or a number column too. A NULL or a number stays as it is.
func deliverRow(row map[string]any) {
	for c, v := range row {
		switch v := v.(type) {
		case string:
			row[c] = owner.Deliver(v)
		case []map[string]any:
			for _, r := range v {
				deliverRow(r)
			}
		}
	}
}

// echo is an argument as an unknown_id error shows it: cleaned, then cut.
func echo(arg string) string { return cut(owner.Clean(arg), 64) }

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
