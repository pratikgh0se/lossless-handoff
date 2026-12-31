package cli

import (
	"cmp"
	"database/sql"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/mdsync"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

const (
	nearCosine = 0.90 // near_duplicate (4.7)
	meaningTop = 5    // of each ranking
	rrfK       = 60
)

// execer is a write transaction.
type execer interface {
	Exec(string, ...any) (sql.Result, error)
	QueryRow(string, ...any) *sql.Row
}

// candidate is an entry that a save is compared with.
type candidate struct {
	path, id, kind, status, priority, text, why, created, changed string
	origin                                                        string
	hold                                                          int
	num                                                           int64
	tokens                                                        []string
	neg, unreviewed                                               bool
	vec                                                           []float32
}

// ruled reports a candidate of V6 (4.6).
func (c candidate) ruled() bool {
	return (c.kind == "rule" || c.kind == "decision") && (c.status == "active" || c.status == "proposed")
}

// newest orders candidates, the newest first.
func newest(x, y candidate) int {
	return cmp.Or(strings.Compare(y.created, x.created), cmp.Compare(y.num, x.num))
}

func candidates(db store.Querier, path, model string) (out []candidate, err error) {
	rows, err := db.Query(`SELECT e.id, e.kind, e.status, e.priority, e.text, e.why, e.created_at, e.changed_at, e.hold,
		e.num, e.tokens, e.neg, v.vec, e.origin, `+unreviewedCol+`
		FROM entries e LEFT JOIN entry_vecs v ON v.entry_id = e.id AND v.model = ?`, model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		c := candidate{path: path}
		var tokens string
		var vec []byte
		if err := rows.Scan(&c.id, &c.kind, &c.status, &c.priority, &c.text, &c.why, &c.created, &c.changed, &c.hold,
			&c.num, &tokens, &c.neg, &vec, &c.origin, &c.unreviewed); err != nil {
			return nil, err
		}
		c.tokens, c.vec = strings.Fields(tokens), decodeVec(vec)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (a *app) candidatesOf(path string) ([]candidate, error) {
	db, err := store.OpenRead(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return candidates(db, path, a.embedModel())
}

type ranked struct {
	candidate
	score, cosine float64
}

// nearest merges the best candidates by meaning and by words with RRF and gives
// the top one, or nil (4.7).
func nearest(cands []candidate, kind string, tokens []string, vec []float32) *ranked {
	if vec == nil {
		return nil
	}
	var all []ranked
	for _, c := range cands {
		if c.kind == kind && (c.status == "active" || c.status == "proposed") {
			all = append(all, ranked{candidate: c, cosine: cosine(vec, c.vec)})
		}
	}
	rankBy := func(value func(ranked) float64, has func(ranked) bool) {
		var order []int
		for i := range all {
			if has(all[i]) {
				order = append(order, i)
			}
		}
		slices.SortStableFunc(order, func(i, j int) int {
			return cmp.Or(cmp.Compare(value(all[j]), value(all[i])), newest(all[i].candidate, all[j].candidate))
		})
		for r, i := range order[:min(meaningTop, len(order))] {
			all[i].score += 1 / float64(rrfK+r+1)
		}
	}
	words := func(r ranked) float64 { return textrules.Jaccard(tokens, r.tokens) }
	rankBy(func(r ranked) float64 { return r.cosine }, func(r ranked) bool { return r.vec != nil })
	rankBy(words, func(r ranked) bool { return words(r) > 0 })
	if len(all) == 0 {
		return nil
	}
	best := slices.MaxFunc(all, func(x, y ranked) int {
		return cmp.Or(cmp.Compare(x.score, y.score), cmp.Compare(x.cosine, y.cosine))
	})
	return &best
}

// mdPath is the path of the md_files row of the project, "" with no row.
type projectInfo struct{ root, name, prefix, md, mdPath string }

func (a *app) projectInfo(id int64) (p projectInfo, err error) {
	db, err := store.OpenRead(store.Path(a.home, "common"))
	if err != nil {
		return p, err
	}
	defer db.Close()
	err = db.QueryRow("SELECT root, name, prefix, COALESCE(md_file, '') FROM projects WHERE id = ?", id).Scan(&p.root, &p.name, &p.prefix, &p.md)
	p.name = owner.Clean(p.name)
	if err != nil {
		return p, err
	}
	p.mdPath, _, err = mdRow(db, id)
	return p, err
}

// mdLine is an unmarked line of a Plot Armor section that matched.
type mdLine struct {
	flag, file, text string
	line             int
}

// unmarkedLines are the lines of the sections of data that have no marker of an
// entry, each with its line number and its text.
func unmarkedLines(data string) (out []mdLine) {
	inside := false
	for i, line := range strings.Split(data, "\n") {
		switch {
		case strings.Contains(line, "plot-armor:begin"):
			inside = true
			continue
		case strings.Contains(line, "plot-armor:end"):
			inside = false
		}
		text := strings.TrimLeft(strings.TrimSpace(line), "-*# ")
		if inside && text != "" && !strings.Contains(line, "<!-- pa:") {
			out = append(out, mdLine{line: i + 1, text: text})
		}
	}
	return out
}

// mdFiles are the files of the text check: the user file and, for a project
// target, its file of the md_files row, else the files it can have.
func mdFiles(home string, p projectInfo, common bool) []string {
	files := []string{filepath.Join(home, "CLAUDE.md")}
	switch {
	case common:
	case p.mdPath != "":
		files = append(files, p.mdPath)
	case p.md != "":
		files = append(files, filepath.Join(p.root, p.md))
	default:
		files = append(files, filepath.Join(p.root, "CLAUDE.md"), filepath.Join(p.root, "CLAUDE.local.md"))
	}
	return files
}

// readMD gives the bytes of an md file for a save or a start block. A file that
// is not usable is logged and has no lines (10.4).
func (a *app) readMD(path, project string) []byte {
	data, err := mdsync.ReadText(path)
	if err != nil {
		a.logEvent("md_not_read", map[string]any{"file": path, "project": project, "message": err.Error()})
	}
	return data
}

// mdLines is the text check of 4.7 on the unmarked lines of the user section
// and, for a project target, of its section. read gives the bytes of a file.
func (a *app) mdLines(in *stored, p projectInfo, common bool, read func(string) ([]byte, error)) (dup, against *mdLine, err error) {
	home, err := paths.ClaudeHome()
	if err != nil {
		return nil, nil, err
	}
	files := mdFiles(home, p, common)
	neg := textrules.Negative(in.args.text)
	ruled := in.args.kind == "rule" || in.args.kind == "decision"
	for _, f := range files {
		data, err := read(f)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		for _, u := range unmarkedLines(string(data)) {
			text, tokens := u.text, textrules.Tokens(u.text)
			m := mdLine{file: filepath.Base(f), line: u.line, text: owner.Clean(text)}
			switch {
			case textrules.Duplicate(in.args.text, in.tokens, text, tokens):
				if m.flag = "md_duplicate"; dup == nil {
					dup = &m
				}
			case ruled && textrules.Contradiction(in.tokens, neg, tokens, textrules.Negative(text)) != "":
				if m.flag = "md_conflict"; against == nil {
					against = &m
				}
			}
		}
	}
	return dup, against, nil
}
