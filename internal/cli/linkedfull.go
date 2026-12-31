package cli

// The linked_full question of a start block that cut a linked project (4.10,
// 5.2) and its answers (4.12).

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const unlink = "Unlink "

// linkedFullDue holds when a chain gets a new linked_full question of a
// project. Its arguments are the chain, the reasons and the oldest time that
// still counts as recent. No question expires, so a pending one counts too.
const linkedFullDue = `NOT EXISTS (SELECT 1 FROM questions WHERE chain = ? AND reasons = ?
	AND (status = 'pending' OR asked_at > ?))`

func init() {
	plainAnswers["linked_full"] = plainAnswer{words: unlinkWords, apply: (*app).linkedFullAnswer}
}

// askLinkedFull makes the question of each linked project whose lines the start
// block of the chain cut, as the events of the block say. A failure is logged
// only: the block is still printed.
func (a *app) askLinkedFull(chain string, projects []scoped, parts startParts, events []event) {
	counted := map[string]int{} // entries shown only as a count, by prefix
	for _, e := range events {
		var cut []projectEntries
		switch e.name {
		case "linked_critical_cut":
			cut = parts.critical
		case "linked_index_cut":
			cut = parts.linked
		}
		for _, p := range cut {
			if p.prefix == e.fields["project"] {
				counted[p.prefix] += len(p.entries)
			}
		}
	}
	var full []linkedFull
	for _, p := range projects {
		if k := counted[p.prefix]; k > 0 {
			full = append(full, linkedFull{p, k, fmt.Sprintf(`["linked_full","project:%d"]`, p.id)})
		}
	}
	if err := a.makeLinkedFull(chain, full); err != nil {
		a.logEvent("error", map[string]any{"message": "linked_full question: " + err.Error()})
	}
}

// linkedFull is a linked project with count entries shown only as a count, and
// the stored reasons of its question.
type linkedFull struct {
	project scoped
	count   int
	reasons string
}

// makeLinkedFull puts the question of the chain for each project that is due
// into the common file. The start hook has little time: each store file is read
// one time for all projects.
func (a *app) makeLinkedFull(chain string, full []linkedFull) error {
	path := store.Path(a.home, "common")
	recent := a.now.Add(-demoteAgain).Format(logx.TimeFormat)
	// Read first, so that most starts take no write lock.
	var due []linkedFull
	for _, f := range full {
		rows, err := a.readQuery(path, "SELECT 1 WHERE "+linkedFullDue, chain, f.reasons, recent)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			due = append(due, f)
		}
	}
	if len(due) == 0 {
		return nil
	}
	taken, err := a.askedBefore("")
	if err != nil {
		return err
	}
	db, err := store.OpenWriteWait(path, a.lockWait)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var made []map[string]any
	for _, f := range due {
		id, tag := store.ULIDAfter(a.now, taken.newest), newTag(taken.tags)
		// The name is a folder name: it is cleaned as other text that code takes.
		name := cut(owner.Clean(owner.Printable(f.project.name, false)), nameCut)
		text := fmt.Sprintf("The Plot Armor index of linked project %s does not fit in this chat "+
			"(%d entries shown only as a count). Show the list now? [q:%s]", name, f.count, tag)
		options, _ := json.Marshal([]string{"Show me the list", unlink + name, "Not now"}) // strings always encode
		// The test runs again: another hook can have asked since the read.
		res, err := tx.Exec(`INSERT INTO questions (id, tag, chain, reasons, strict, text, options, status, asked_at)
			SELECT ?, ?, ?, ?, 0, ?, ?, 'pending', ? WHERE `+linkedFullDue, id, tag, chain, f.reasons, text,
			string(options), a.now.Format(logx.TimeFormat), chain, f.reasons, recent)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			continue
		}
		taken.add([]map[string]any{{"id": id, "tag": tag}})
		made = append(made, map[string]any{"chain": chain, "project": f.project.prefix, "question_id": id,
			"entry_id": "", "reasons": json.RawMessage(f.reasons)})
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, fields := range made {
		a.logEvent("question", fields)
	}
	return nil
}

// unlinkWords are the words of "Unlink {name}".
func unlinkWords(label string) []string {
	if strings.HasPrefix(label, unlink) {
		return []string{"unlink"}
	}
	return nil
}

// linkedFullAnswer is the answer of a linked_full question: the list of the
// project, the role declined for the chain of the question, or nothing.
func (a *app) linkedFullAnswer(q *asked, option string) (effect, error) {
	var project int64
	if len(q.reasons) != 2 {
		return effect{}, fmt.Errorf("question %s names no project", q.id)
	}
	if _, err := fmt.Sscanf(q.reasons[1], "project:%d", &project); err != nil {
		return effect{}, fmt.Errorf("question %s names no project: %w", q.id, err)
	}
	switch {
	case option == "Show me the list":
		return a.linkedList(q, project, option)
	case strings.HasPrefix(option, unlink):
		return effect{write: func(tx *sql.Tx, w write) error {
			_, err := tx.Exec(`INSERT INTO chat_projects (chain, project_id, role, source, created_at)
				VALUES (?, ?, 'declined', ?, ?)
				ON CONFLICT (chain, project_id) DO UPDATE SET role = 'declined', source = excluded.source`,
				q.chain, project, w.in.SourceID, w.now)
			return err
		}}, nil
	}
	return effect{}, nil
}

// linkedList gives the entries of the linked project and its open tasks that
// did not change for 14 days, both oldest first. It changes no entry.
func (a *app) linkedList(q *asked, project int64, option string) (effect, error) {
	_, key, err := a.lookup("SELECT prefix, project_key FROM projects WHERE id = ?", project)
	if err != nil {
		return effect{}, err
	}
	of := *q // the question is in the common file, the entries are not
	of.path = store.Path(a.home, key)
	// levelList reads the tasks. This text names no level, so its list is empty.
	e, err := a.levelList(&of, option)
	if err != nil {
		return effect{}, err
	}
	list, err := query(of.path, `SELECT id, kind, text FROM entries
		WHERE kind <> 'handoff' AND (status = 'active' OR status = 'proposed' AND hold = 0)
		ORDER BY created_at, num`)
	if err != nil {
		return effect{}, err
	}
	for _, r := range list {
		deliverRow(r)
	}
	e.out["list"] = list
	return e, nil
}
