package cli

// The 3 answers that make an entry critical (4.12).

import (
	"database/sql"
	"regexp"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

func init() {
	levelEffects["Save as critical"] = (*app).critical
	levelEffects["All projects, critical"] = (*app).critical
	levelEffects["Only this project, critical"] = (*app).critical
}

// namedMD reads the md file that the text of a critical question names (4.10).
var namedMD = regexp.MustCompile(
	`^Save \S+ as critical\? It goes into the Plot Armor section of (.+?) for every chat of `)

// critical makes the entry of q active and critical at the level of option. A
// question made before the @ rule can offer it for md-unsafe text (3.2).
func (a *app) critical(q *asked, option string) (effect, bool, error) {
	if !mdSafe(q.body, q.why) {
		return effect{}, false, refusal("md_unsafe_text")
	}
	inCommon := q.path == store.Path(a.home, "common")
	q.priority = "critical" // of the copy of a move too
	switch option {
	case "Save as critical":
		info, err := a.projectInfo(q.projectID)
		if err != nil {
			return effect{}, false, err
		}
		if m := namedMD.FindStringSubmatch(q.text); m != nil && m[1] != info.mdName() {
			return a.askAgain(q)
		}
	case "All projects, critical":
		if !inCommon || alsoReplaces.MatchString(q.text) { // a move or a merge (10.3)
			return a.forAllProjects(q, option)
		}
	case "Only this project, critical":
		if inCommon {
			return a.onlyThisProject(q, option)
		}
	}
	return effect{status: "active", priority: q.priority}, true, nil
}

// askAgain does not apply the answer to a question that names another md file
// (10.4): the question becomes moot and a new one names the file of now.
func (a *app) askAgain(q *asked) (effect, bool, error) {
	next, err := a.reask(q, q.reasons, "")
	if err != nil {
		return effect{}, false, err
	}
	return a.askInstead(q, next), true, nil
}

// askInstead is the effect that applies no option: the question of q becomes
// moot and next takes its place.
func (a *app) askInstead(q *asked, next *question) effect {
	return effect{status: q.state, next: next, out: map[string]any{"status": "asked"},
		write: func(tx *sql.Tx, w write) error {
			if _, err := tx.Exec("UPDATE questions SET status = 'moot', answer = NULL WHERE id = ?", q.id); err != nil {
				return err
			}
			return insertQuestion(tx, next, q.entryID, nil, q.chain, w.now)
		}}
}
