package cli

import (
	"flag"
	"fmt"
	"os"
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
	if *questions {
		return a.listQuestions(*project, *limit, *asJSON)
	}
	_, key, err := a.context(*project)
	if err != nil {
		return err
	}

	query := "SELECT id, kind, text, why, priority, status, hold, trust, created_at, " + unreviewedCol + ", " + keptCol + " FROM entries WHERE status = ?"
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

	return a.printList(rows, false, *asJSON)
}

// listQuestions prints the pending questions. A chat gets the set of its start
// block, and --project narrows it to the file of that project. A caller that is
// no chat gets the questions of one project file.
func (a *app) listQuestions(flagged string, limit int, asJSON bool) error {
	a.readWait = store.Wait // a command waits longer than a hook
	sid := os.Getenv("CLAUDE_CODE_SESSION_ID")
	key := ""
	if sid == "" || flagged != "" {
		var err error
		if _, key, err = a.context(flagged); err != nil {
			return err
		}
	}
	chain, projects := "", []scoped{{key: key}}
	if sid != "" {
		rows, err := a.readQuery(store.Path(a.home, "common"), "SELECT chain FROM sessions WHERE sid = ?", sid)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			chain = fmt.Sprint(rows[0]["chain"])
		}
		if projects, err = a.scopeOf(chain); err != nil {
			return err
		}
		if flagged != "" {
			projects = slices.DeleteFunc(projects, func(p scoped) bool { return p.key != key })
		}
	}
	visible, err := a.visibleQuestions(chain, sid != "", projects)
	if err != nil {
		return err
	}
	rows := []map[string]any{}
	for _, q := range visible[:min(limit, len(visible))] {
		rows = append(rows, map[string]any{"id": q["id"], "tag": q["tag"], "text": q["text"]})
	}
	return a.printList(rows, true, asJSON)
}

// printList prints entries or questions. Stored text is cleaned before it is
// printed, and before it is cut.
func (a *app) printList(rows []map[string]any, questions, asJSON bool) error {
	var marks []string // only the text form shows the mark
	for _, r := range rows {
		mark := ""
		switch {
		case r["unreviewed"] == int64(1):
			mark = importMark
		case r["kept"] == int64(1):
			mark = keptMark
		}
		marks = append(marks, mark)
		delete(r, "unreviewed")
		delete(r, "kept")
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
			fmt.Fprintln(a.stdout, line+marks[i])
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
