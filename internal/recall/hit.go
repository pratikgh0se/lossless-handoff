package recall

// The text of hits (LLD 9.2; contract S6A7).

import (
	"database/sql"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var hitID = regexp.MustCompile(`^([A-Za-z0-9_-]+)(?:/([A-Za-z0-9_-]+))?:(\d+)$`)

// Ref is a hit id as the caller gave it, with its parts.
type Ref struct {
	ID, sid, agent string
	line           int
}

// ParseRef parses a hit id.
func ParseRef(id string) (Ref, bool) {
	m := hitID.FindStringSubmatch(id)
	if m == nil {
		return Ref{}, false
	}
	line, err := strconv.Atoi(m[3])
	if err != nil {
		line = -1 // too large for any file: no row
	}
	return Ref{id, m[1], m[2], line}, true
}

// Row is one stored message of a hit. A hit id that gives no message has one
// row with no role, and Text says why.
type Row struct {
	ID, TS, Role, Text string
}

// Hits gives the rows of the refs in their order, a tool row after the other
// rows of its line.
func Hits(db *sql.DB, refs []Ref, chats Chats) ([]Row, error) {
	// One snapshot for all reads: an index job may write meanwhile.
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	files, sids, agents, err := names(tx)
	if err != nil {
		return nil, err
	}
	var out []Row
	for _, ref := range refs {
		sid, agent, problem := ref.file(sids, agents)
		if problem != "" {
			out = append(out, Row{ID: ref.ID, Text: problem})
			continue
		}
		var paths []string
		for path, f := range files {
			if f.sid == sid && f.agent == agent && !chats.Declined[f.chain] {
				paths = append(paths, path)
			}
		}
		slices.Sort(paths)
		rows, err := lineRows(tx, ref, paths)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

const notFound = "not found"

// file gives the whole sid and agent that the ref names, or the problem.
func (ref Ref) file(sids []string, agents map[string][]string) (sid, agent, problem string) {
	found := fits(ref.sid, sids)
	if len(found) > 1 {
		return "", "", "ambiguous: " + strings.Join(found, " ")
	}
	if len(found) == 0 {
		return "", "", notFound
	}
	sid = found[0]
	if ref.agent == "" {
		return sid, "", ""
	}
	of := fits(ref.agent, agents[sid])
	if len(of) > 1 {
		return "", "", "ambiguous: " + sid + "/" + strings.Join(of, " "+sid+"/")
	}
	if len(of) == 0 {
		return "", "", notFound
	}
	return sid, of[0], ""
}

// lineRows reads the rows of the line of ref in the files at paths.
func lineRows(tx *sql.Tx, ref Ref, paths []string) ([]Row, error) {
	var out []Row
	for _, path := range paths {
		rows, err := tx.Query(`SELECT COALESCE(ts, ''), role, text FROM msgs WHERE path = ? AND line = ?
			ORDER BY role = 'tool', id`, path, ref.line)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			r := Row{ID: ref.ID}
			if err := rows.Scan(&r.TS, &r.Role, &r.Text); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return []Row{{ID: ref.ID, Text: notFound}}, nil
	}
	return out, nil
}

// fits gives the names that start with p, in rising order. A p that is a whole
// name fits that name only.
func fits(p string, names []string) []string {
	if slices.Contains(names, p) {
		return []string{p}
	}
	var out []string
	for _, name := range names {
		if strings.HasPrefix(name, p) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
