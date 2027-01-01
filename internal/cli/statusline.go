package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/project"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

const statusWait = 50 * time.Millisecond // busy_timeout of pa statusline (11.3)

// statusline prints the one status line (11.3). It writes nothing and never
// fails: an error is the text of the line.
func (a *app) statusline([]string) error {
	line, err := a.statusText()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		line = "PA · not set up"
	case err != nil:
		line = "PA · error"
	}
	_, err = fmt.Fprintln(a.stdout, line)
	return err
}

// statusText gives the line. fs.ErrNotExist means only that there is no common
// file, so no other missing file may pass it on.
func (a *app) statusText() (string, error) {
	common := store.Path(a.home, "common")
	if _, err := os.Stat(common); err != nil {
		return "", err
	}
	a.readWait, a.files = statusWait, []string{common}
	projects, err := a.statusProjects()
	if err != nil {
		return "", fmt.Errorf("status: %v", err)
	}
	line, err := a.statusCounts(projects)
	if err != nil {
		return "", fmt.Errorf("status: %v", err)
	}
	return line, nil
}

// statusProjects gives the chain of the stdin session_id its counted files: the
// common one, and that of the primary project, else of the project of the cwd.
func (a *app) statusProjects() (statusScope, error) {
	var in hookInput
	var out statusScope
	data, err := io.ReadAll(io.LimitReader(os.Stdin, inputMax+1))
	if err != nil {
		return out, err
	}
	if int64(len(data)) > inputMax {
		return out, errors.New("stdin is over the limit")
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return out, err
	}
	if out.chain, _, _, _, err = a.session(in.SessionID, statusWait); err != nil {
		return out, err
	}
	all, err := a.scopeOf(out.chain)
	if err != nil {
		return out, err
	}
	out.files = slices.DeleteFunc(all, func(p scoped) bool { return p.role == "linked" })
	if len(out.files) == 1 && in.Cwd != "" { // no primary project
		if out.files, err = a.addRegistered(out.files, in.Cwd); err != nil {
			return out, err
		}
	}
	for _, p := range out.files {
		if err := a.addStatusFile(p); err != nil {
			return out, err
		}
	}
	return out, nil
}

type statusScope struct {
	chain string
	files []scoped
}

// addRegistered adds the registered project whose root holds cwd (10.1).
func (a *app) addRegistered(files []scoped, cwd string) ([]scoped, error) {
	root, ok := project.Detect(cwd)
	if !ok {
		return files, nil
	}
	rows, err := a.readQuery(store.Path(a.home, "common"),
		"SELECT id, project_key FROM projects WHERE root = ? AND id <> 1", root)
	for _, r := range rows {
		id, _ := r["id"].(int64)
		files = append(files, scoped{id: id, key: fmt.Sprint(r["project_key"])})
	}
	return files, err
}

// addStatusFile lists the store file of p, when it has one, and refuses a newer
// schema. A project gets its file at its first write (2.1).
func (a *app) addStatusFile(p scoped) error {
	path := store.Path(a.home, p.key)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if !slices.Contains(a.files, path) {
		a.files = append(a.files, path)
	}
	return store.CheckVersion(path, statusWait)
}

// statusCounts builds the line of the counted files (11.3).
func (a *app) statusCounts(s statusScope) (string, error) {
	var critical, proposed, conflicts, questions int64
	for _, p := range s.files {
		rows, err := a.fileRows(p, `SELECT
			(SELECT COUNT(*) FROM entries WHERE status = 'active' AND priority = 'critical') AS nc,
			(SELECT COUNT(*) FROM entries WHERE status = 'proposed') AS p,
			(SELECT COUNT(*) FROM conflicts WHERE status = 'open') AS k`)
		if err != nil {
			return "", err
		}
		for _, r := range rows {
			nc, _ := r["nc"].(int64)
			np, _ := r["p"].(int64)
			k, _ := r["k"].(int64)
			critical, proposed, conflicts = critical+nc, proposed+np, conflicts+k
		}
	}
	visible, err := a.visibleQuestions(s.chain, true, s.files)
	if err != nil {
		return "", err
	}
	for _, q := range visible {
		if q["old_id"] == nil { // no conflict question
			questions++
		}
	}
	line := fmt.Sprintf("PA · %d critical", critical)
	for _, part := range []struct {
		n    int64
		name string
	}{{proposed, "proposed"}, {conflicts, "conflict waiting"}, {questions, "question"}} {
		if part.n > 0 {
			line += fmt.Sprintf(" · %d %s", part.n, part.name)
		}
	}
	return line, nil
}
