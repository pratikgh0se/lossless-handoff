package cli

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/mdsync"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const (
	noteFresh = 7 * 24 * time.Hour // an older open note is only counted (5.2 section 6)
	noteShown = 3
)

// rowText gives the text of a column of the row r.
func rowText(r map[string]any) func(column string) string {
	return func(column string) string { return fmt.Sprint(r[column]) }
}

// fileRows runs a query on the file of one project. A project without a file
// yet has no rows.
func (a *app) fileRows(p scoped, q string, args ...any) ([]map[string]any, error) {
	db, err := a.openFile(p)
	if db == nil || err != nil {
		return nil, err
	}
	defer db.Close()
	return store.Rows(db, q, args...)
}

// waiting gives section 3 and its item: the oldest pending question that the
// chain sees (4.10), and how many it sees. The section is "" with no such question.
func (a *app) waiting(chain string, projects []scoped) (section string, item startEntry, count int, err error) {
	var visible []map[string]any
	for _, p := range projects {
		rows, err := a.fileRows(p, `SELECT q.id, q.chain, q.tag, q.text, q.options, q.strict, q.asked_at, c.old_id
			FROM questions q LEFT JOIN conflicts c ON c.id = q.conflict_id WHERE q.status = 'pending'`)
		if err != nil {
			return "", item, 0, err
		}
		for _, r := range rows {
			if r["chain"] != nil && r["chain"] != chain {
				dead, err := a.deadChain(r["chain"])
				if err != nil {
					return "", item, 0, err
				}
				if !dead {
					continue
				}
			}
			open, err := a.isOpen("pending", r["old_id"])
			if err != nil {
				return "", item, 0, err
			}
			if open {
				r["project"] = p.id
				visible = append(visible, r)
			}
		}
	}
	if len(visible) == 0 {
		return "", item, 0, nil
	}
	q := slices.MinFunc(visible, func(x, y map[string]any) int {
		return cmp.Or(strings.Compare(fmt.Sprint(x["asked_at"]), fmt.Sprint(y["asked_at"])),
			strings.Compare(fmt.Sprint(x["id"]), fmt.Sprint(y["id"])))
	})
	id, text := fmt.Sprint(q["id"]), fmt.Sprint(q["text"])
	answer := "pa answer " + id + ` --choice "<option>" --quote "<owner's answer>"`
	section = fmt.Sprintf("Waiting for the owner (%d). ", len(visible))
	if q["strict"] == int64(1) {
		section += "Run pa ask " + id + ", pass its output unchanged to AskUserQuestion, then run: " + answer
	} else {
		var options []string
		if err := json.Unmarshal([]byte(fmt.Sprint(q["options"])), &options); err != nil {
			return "", item, 0, err
		}
		for i, o := range options {
			options[i] = owner.Deliver(o)
		}
		section += `Ask now, as one question: "` + questionText(text, fmt.Sprint(q["tag"])) + `" Options: ` + strings.Join(options, " / ") + ". Then run: " + answer
	}
	if len(visible) > 1 {
		section += fmt.Sprintf(" (%d more after this one)", len(visible)-1)
	}
	item = startEntry{id: id, status: "pending", form: "question", project: q["project"].(int64),
		hash: fmt.Sprintf("%x", sha256.Sum256([]byte(text)))}
	return section, item, len(visible), nil
}

var ownTag = regexp.MustCompile(`^[0-9a-f]{8}$`)

// questionText cleans a stored question text. The suffix with the question's
// own tag is fixed text of the block.
func questionText(text, tag string) string {
	suffix := " [q:" + tag + "]"
	if body, ok := strings.CutSuffix(text, suffix); ok && ownTag.MatchString(tag) {
		return owner.Deliver(body) + suffix
	}
	return owner.Deliver(text)
}

// handoffNotes gives section 6 and its items: the open notes of the primary
// project that another chain wrote, and how many such notes are open.
func (a *app) handoffNotes(chain string, p scoped) (section string, items []startEntry, open int, err error) {
	rows, err := a.fileRows(p, `SELECT e.id, e.priority, e.status, e.content_hash, e.changed_at,
			h.title, h.next_step, h.verify, h.refs, h.author_chain
		FROM handoff_notes h JOIN entries e ON e.id = h.entry_id
		WHERE h.state = 'open' AND h.author_chain <> ? AND e.status = 'active'
		ORDER BY e.changed_at DESC, e.num DESC`, chain)
	if err != nil || len(rows) == 0 {
		return "", nil, 0, err
	}
	section = "Open handoff notes:"
	for _, r := range rows {
		line, age := a.noteLine(r)
		if len(items) == noteShown || age > noteFresh {
			break // the rows are newest first
		}
		section += "\n" + line
		items = append(items, noteItem(r, p.id))
	}
	if more := len(rows) - len(items); more > 0 {
		section += fmt.Sprintf("\n- %d more handoff notes (pa handoff list)", more)
	}
	return section, items, len(rows), nil
}

// noteLine is the section 6 line of an open handoff note and the age of the note.
func (a *app) noteLine(r map[string]any) (string, time.Duration) {
	text := rowText(r)
	field := func(column string) string { return owner.Deliver(text(column)) }
	changed, _ := time.Parse(time.RFC3339, text("changed_at")) // a bad time counts as old
	age := a.now.Sub(changed)
	since := fmt.Sprintf("%dm", int(age/time.Minute))
	switch {
	case age >= 24*time.Hour:
		since = fmt.Sprintf("%dd", int(age/(24*time.Hour)))
	case age >= time.Hour:
		since = fmt.Sprintf("%dh", int(age/time.Hour))
	}
	author := text("author_chain")
	line := fmt.Sprintf("- %s [handoff by Claude, not owner-confirmed] from chat %s (%s): %s. Next: %s.",
		text("id"), author[:min(8, len(author))], since, cut(field("title"), 60), cut(field("next_step"), 140))
	if v := field("verify"); v != "" {
		line += " Check: " + cut(v, 50) + "."
	}
	if v := field("refs"); v != "" {
		line += " Refs: " + cut(v, 50) + "."
	}
	return line + " When done: pa handoff done " + text("id"), age
}

func noteItem(r map[string]any, project int64) startEntry {
	text := rowText(r)
	return startEntry{id: text("id"), priority: text("priority"), status: text("status"),
		hash: text("content_hash"), form: "full", project: project}
}

// mdFile is the CLAUDE.md file that the session loads for a project, with the
// lines of its Plot Armor section.
type mdFile struct {
	path  string
	lines []string
}

// holds reports the 10.4 line of e, with its current text, in the section.
func (f mdFile) holds(e startEntry) bool {
	line := "- " + e.text
	if e.why != "" {
		line += " | why: " + e.why
	}
	return slices.Contains(f.lines, line+" <!-- pa:"+e.id+" -->")
}

// mdLoaded reads the sections of the md-loaded projects of the scope (5.2).
func (a *app) mdLoaded(projects []scoped, cwd string) (map[int64]mdFile, error) {
	home, err := paths.ClaudeHome()
	if err != nil {
		return nil, err
	}
	db, err := store.OpenReadWait(store.Path(a.home, "common"), a.wait())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if r, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = r // as project.Detect stores the root
	}
	out := map[int64]mdFile{}
	for _, p := range projects {
		f := mdFile{path: filepath.Join(home, "CLAUDE.md")}
		var state string
		if p.id != 1 {
			rel, err := filepath.Rel(p.root, cwd)
			if err != nil || !filepath.IsLocal(rel) {
				continue
			}
			if f.path, state, err = mdRow(db, p.id); err != nil {
				return nil, err
			}
		} else {
			ok, err := store.Rows(db, "SELECT state FROM md_files WHERE path = ?", f.path)
			if err != nil {
				return nil, err
			}
			if len(ok) > 0 {
				state = rowText(ok[0])("state")
			}
		}
		if state != mdsync.OK {
			continue
		}
		f.lines = mdSection(f.path)
		out[p.id] = f
	}
	return out, nil
}

// mdSection gives the lines between the one begin and the one end marker line.
// A file that cannot be read or has no such pair gives none, so its entries go
// into the block in full.
func mdSection(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	begin, end, begins, ends := 0, 0, 0, 0
	for i, line := range lines {
		switch strings.TrimSpace(line) {
		case mdsync.Begin:
			begin, begins = i, begins+1
		case mdsync.End:
			end, ends = i, ends+1
		}
	}
	if begins != 1 || ends != 1 || end < begin {
		return nil
	}
	return lines[begin+1 : end]
}
