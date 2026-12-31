package cli

// The answers of a link question (LLD 4.11, 4.12, 10.2).

import (
	"database/sql"
	"errors"
	"fmt"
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
