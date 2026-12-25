package recall

// The word search of an index file (LLD 9.3, 9.5, J.5; contract S6A5).

import (
	"cmp"
	"database/sql"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
)

const (
	listTop   = 50  // rows of the bm25 list of one pattern
	rrfK      = 60  // of the merge of the lists (9.5)
	snippetAt = 300 // bytes of a snippet
	lead      = 100 // bytes of a snippet before its first match
	idChars   = 8   // of a session or agent in a hit id, when no other one shares them
)

// Query is the FTS5 form of one pattern.
type Query struct{ match, first string }

// ParseQuery makes the query of a pattern: each token quoted, joined with AND,
// the last one as a prefix. ok is false for a pattern with no token. The split
// is that of the FTS tokenizer, so an apostrophe splits a word. A mark stays in
// its word: the tokenizer reads the quoted token by its own rule.
func ParseQuery(pattern string) (q Query, ok bool) {
	var tokens []string
	for _, t := range strings.FieldsFunc(owner.Norm(pattern), func(r rune) bool {
		return !unicode.In(r, unicode.L, unicode.N, unicode.M, unicode.Co)
	}) {
		first, size := utf8.DecodeRuneInString(t)
		word := strings.ContainsFunc(t, func(r rune) bool { return !unicode.Is(unicode.M, r) }) // marks alone are no word
		if word && (size < len(t) || unicode.IsNumber(first)) && !slices.Contains(tokens, t) {
			tokens = append(tokens, t)
		}
	}
	if len(tokens) == 0 {
		return Query{}, false
	}
	q.match = `"` + strings.Join(tokens, `" "`) + `"*`
	q.first = `"` + tokens[0] + `"`
	if len(tokens) == 1 {
		q.first += "*"
	}
	return q, true
}

// Hit is one message that a search found. Snippet is printable.
type Hit struct {
	ID, TS, Role, Snippet string
}

type found struct {
	Hit
	rowid int64
	at    time.Time // zero for a row with no time
	text  string
	score float64
}

// Search gives the best limit messages for the queries. Each query gives one
// list in bm25 order; the lists are merged by reciprocal rank fusion. A newer
// message comes first among equal ones.
func Search(db *sql.DB, queries []Query, limit int) ([]Hit, error) {
	// One snapshot for all reads: an index job may write meanwhile.
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	byRow := map[int64]*found{}
	for _, q := range queries {
		if err := list(tx, q, byRow); err != nil {
			return nil, err
		}
	}
	hits := make([]*found, 0, len(byRow))
	for _, f := range byRow {
		hits = append(hits, f)
	}
	slices.SortFunc(hits, func(a, b *found) int {
		return cmp.Or(cmp.Compare(b.score, a.score), b.at.Compare(a.at), cmp.Compare(b.rowid, a.rowid))
	})
	hits = hits[:min(len(hits), limit)]
	sids, agents, err := names(tx)
	if err != nil {
		return nil, err
	}
	out := make([]Hit, len(hits))
	for i, f := range hits {
		if f.Snippet, err = snippet(tx, f, queries); err != nil {
			return nil, err
		}
		// ID holds "sid/agent:line" in full until here.
		who, line, _ := strings.Cut(f.ID, ":")
		sid, agent, sub := strings.Cut(who, "/")
		f.ID = prefix(sid, sids)
		if sub {
			f.ID += "/" + prefix(agent, agents[sid])
		}
		f.ID += ":" + line
		out[i] = f.Hit
	}
	return out, nil
}

// list adds the rows of one query to byRow with their score in its list.
func list(tx *sql.Tx, q Query, byRow map[int64]*found) error {
	rows, err := tx.Query(`SELECT m.id, f.sid || COALESCE('/' || f.agent, '') || ':' || m.line, COALESCE(m.ts, ''), m.role, m.text
		FROM msgs_fts JOIN msgs m ON m.id = msgs_fts.rowid JOIN files f ON f.path = m.path
		WHERE msgs_fts MATCH ? ORDER BY bm25(msgs_fts), unixepoch(m.ts, 'subsec') DESC, m.id DESC LIMIT ?`, q.match, listTop)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rank := 1; rows.Next(); rank++ {
		f := &found{}
		if err := rows.Scan(&f.rowid, &f.ID, &f.TS, &f.Role, &f.text); err != nil {
			return err
		}
		if seen := byRow[f.rowid]; seen != nil {
			f = seen
		} else {
			f.at, _ = time.Parse(time.RFC3339Nano, f.TS)
			byRow[f.rowid] = f
		}
		f.score += 1 / float64(rrfK+rank)
	}
	return rows.Err()
}

// snippet gives the printable text of a hit, or for a long one the part of at
// most snippetAt bytes that holds the first match of the first token. That token
// is of the first query that the row matches, also when the row is not in the
// list of that query.
func snippet(tx *sql.Tx, f *found, queries []Query) (string, error) {
	flat := owner.Printable(f.text, false)
	if len(flat) <= snippetAt {
		return flat, nil
	}
	var first string
	for _, q := range queries {
		var matches bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM msgs_fts WHERE msgs_fts MATCH ? AND rowid = ?)",
			q.match, f.rowid).Scan(&matches); err != nil {
			return "", err
		}
		if matches {
			first = q.first
			break
		}
	}
	// highlight puts a mark before each match: the texts first differ there.
	var marked string
	if err := tx.QueryRow(`SELECT highlight(msgs_fts, 0, char(1), '') FROM msgs_fts WHERE msgs_fts MATCH ? AND rowid = ?`,
		first, f.rowid).Scan(&marked); err != nil {
		return "", err
	}
	match := 0
	for match < len(f.text) && match < len(marked) && f.text[match] == marked[match] {
		match++
	}
	at := len(owner.Printable(f.text[:match], false))
	from := max(0, min(at-lead, len(flat)-snippetAt))
	for from < len(flat) && !utf8.RuneStart(flat[from]) {
		from++
	}
	to := min(len(flat), from+snippetAt)
	for to < len(flat) && !utf8.RuneStart(flat[to]) {
		to--
	}
	return flat[from:to], nil
}

// names gives the sessions of the index and the agents of each one.
func names(tx *sql.Tx) (sids []string, agents map[string][]string, err error) {
	rows, err := tx.Query("SELECT sid, COALESCE(agent, '') FROM files")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	agents = map[string][]string{}
	for rows.Next() {
		var sid, agent string
		if err := rows.Scan(&sid, &agent); err != nil {
			return nil, nil, err
		}
		sids = append(sids, sid)
		if agent != "" {
			agents[sid] = append(agents[sid], agent)
		}
	}
	return sids, agents, rows.Err()
}

// prefix is the start of name that a hit id shows: idChars characters, or more
// while another name of all starts with them.
func prefix(name string, all []string) string {
	n := min(idChars, len(name))
	for _, other := range all {
		for other != name && n < len(name) && strings.HasPrefix(other, name[:n]) {
			n++
		}
	}
	return name[:n]
}
