package cli

// The answers of a link question (LLD 4.11, 4.12, 10.2).

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const doNotLink = "Do not link"

func init() {
	plainAnswers["link"] = plainAnswer{words: linkWords, apply: (*app).linkRole}
}

// linkWords are the words of "Do not link" and of "Link {name}".
func linkWords(label string) []string {
	if label == doNotLink {
		return []string{"no", "don't", "don't link", "no link"}
	}
	return []string{"yes", "ok", "okay", "link"}
}

// linkRole gives the chain of the question its role for the project of the
// question. A role that the chain already has stays.
func (a *app) linkRole(q *asked, option string) (effect, error) {
	var project int64
	if len(q.reasons) != 2 {
		return effect{}, fmt.Errorf("question %s names no project", q.id)
	}
	if _, err := fmt.Sscanf(q.reasons[1], "project:%d", &project); err != nil {
		return effect{}, fmt.Errorf("question %s names no project: %w", q.id, err)
	}
	prefix, _, err := a.lookup("SELECT prefix, project_key FROM projects WHERE id = ?", project)
	if err != nil {
		return effect{}, err
	}
	var role, source string
	return effect{
		write: func(tx *sql.Tx, w write) error {
			source = w.in.SourceID
			err := tx.QueryRow(`INSERT OR IGNORE INTO chat_projects (chain, project_id, role, source, created_at)
				VALUES (?1, ?2, CASE WHEN ?3 THEN 'declined'
					WHEN EXISTS (SELECT 1 FROM chat_projects WHERE chain = ?1 AND role = 'primary') THEN 'linked'
					ELSE 'primary' END, ?4, ?5) RETURNING role`,
				q.chain, project, option == doNotLink, source, w.now).Scan(&role)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		},
		done: func(write) {
			if role == "primary" || role == "linked" {
				a.logEvent("link", map[string]any{"chain": q.chain, "project": prefix, "role": role, "source_id": source})
			}
		},
	}, nil
}

// namesOtherProject reports that w, the prepared words of an answer to the link
// or linked_full question q, hold the name or the prefix of another registered
// project, outside the name of the project of q and outside each matched phrase
// of an option (4.11 step 7e). left is w with each matched phrase as "|". It
// reports false for a question of another kind. A question or a file that cannot
// be read reports true, so nothing is applied.
func namesOtherProject(q *asked, w, left string) bool {
	if r := firstReason(q); r != "link" && r != "linked_full" {
		return false
	}
	var project int64
	if len(q.reasons) != 2 {
		return true
	}
	if _, err := fmt.Sscanf(q.reasons[1], "project:%d", &project); err != nil {
		return true
	}
	// The question is in the common file, which holds the projects. Its row 1 is
	// the common file itself.
	rows, err := query(q.path, "SELECT id, prefix, name FROM projects WHERE id <> 1")
	if err != nil {
		return true
	}
	var own [][2]int // the matches of the project of q
	var others []string
	for _, r := range rows {
		for _, column := range []string{"name", "prefix"} {
			name := shownName(r[column])
			switch item := plainNorm(name); {
			case r["id"] == project:
				for _, i := range textrules.Places(w, item) {
					own = append(own, [2]int{i, i + len(item)})
				}
			case textrules.NamesProject(name):
				others = append(others, item)
			}
		}
	}
	return slices.ContainsFunc(others, func(item string) bool {
		return slices.ContainsFunc(textrules.Places(w, item), func(i int) bool {
			end := i + len(item)
			return left[i:end] != strings.Repeat("|", len(item)) &&
				!slices.ContainsFunc(own, func(m [2]int) bool { return m[0] <= i && end <= m[1] })
		})
	})
}
