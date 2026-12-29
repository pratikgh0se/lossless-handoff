package recall

// The search of an index file (LLD 9.3, 9.5, J.5; contract S6A5, S6B5).

import (
	"cmp"
	"database/sql"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
)

const (
	listTop   = 50  // messages of a word list, chunks of a meaning list
	rrfK      = 60  // of the merge of the lists (9.5)
	snippetAt = 300 // bytes of a snippet
	lead      = 100 // bytes of a snippet before its first match
	idChars   = 8   // of a session or agent in a hit id, when no other one shares them
)

// Query is the FTS5 form of one pattern.
type Query struct{ match, first string }

// tokensOf gives the words of a pattern, each one once.
func tokensOf(pattern string) []string {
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
	return tokens
}

// ParseQuery makes the query of a pattern: each token quoted, joined with AND,
// the last one as a prefix. ok is false for a pattern with no token. The split
// is that of the FTS tokenizer, so an apostrophe splits a word. A mark stays in
// its word: the tokenizer reads the quoted token by its own rule.
func ParseQuery(pattern string) (q Query, ok bool) {
	tokens := tokensOf(pattern)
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

// AnyToken is the FTS5 form of a pattern that matches a row with any of its
// tokens. ok is false for a pattern with no token.
func AnyToken(pattern string) (match string, ok bool) {
	tokens := tokensOf(pattern)
	return `"` + strings.Join(tokens, `" OR "`) + `"`, len(tokens) > 0
}

// Hit is one message that a search found. Snippet is printable.
type Hit struct {
	ID, TS, Role, Tag, Snippet string
}

// Meaning is the meaning part of a search: one unit vector for each query, or
// none when it is off. Only leaves the word lists out.
type Meaning struct {
	Vecs [][]float32
	Only bool
}

// Cover counts the user and assistant rows of the index (All), and those of them
// that have all their vectors or need none (Done).
type Cover struct{ Done, All int }

// Chats is what the common file knows about the chats of the index.
type Chats struct {
	Declined map[string]bool   // chains that the project declined: their rows are no hits
	Started  map[string]string // started_at of each session, by sid
	Chain    map[string]string // the present chain of each session, by sid
}

// declined reports a file of a declined chain. A merge can move a session into
// such a chain; its files are not read again, so their rows keep the old chain.
func (c Chats) declined(f indexed) bool {
	return c.Declined[f.chain] || c.Declined[c.Chain[f.sid]]
}

// indexed is one row of the files table.
type indexed struct{ sid, chain, agent string }

// message names one hit: the copies of a message in the main files of a chain
// share it (LLD 9.7 rule 8), each other row has its own.
type message struct {
	chain, uuid, role string
	rowid             int64
}

// found is one hit with the row that stands for it.
type found struct {
	Hit
	rowid int64
	file  indexed
	line  int
	at    time.Time // zero for a row with no time
	score float64

	word, meaning bool    // the kinds of list that hold it
	chunk         int     // the best chunk of the meaning lists
	dot           float64 // of that chunk
}

// msgRow is a row of msgs with its file.
type msgRow struct {
	id             int64
	line           int
	path           string
	uuid, role, ts string
	file           indexed
}

// key names the hit of the row.
func (r msgRow) key() message {
	if r.uuid != "" && r.file.agent == "" {
		return message{chain: r.file.chain, uuid: r.uuid, role: r.role}
	}
	return message{rowid: r.id}
}

// search is the state of one search.
type search struct {
	tx    *sql.Tx
	files map[string]indexed // by path
	chats Chats
	hits  map[message]*found
}

// shown finds the file of the row, and reports that its messages can be hits.
func (s *search) shown(r *msgRow) (ok bool) {
	r.file, ok = s.files[r.path]
	return ok && !s.chats.declined(r.file)
}

// hit gives the hit of the row. The row stands for it when it is the first one,
// or when its session started before that of the present one.
func (s *search) hit(r msgRow) *found {
	f := s.hits[r.key()]
	if f == nil {
		f = &found{}
		s.hits[r.key()] = f
	}
	if f.rowid == 0 || s.chats.before(r.file.sid, f.file.sid) {
		at, _ := time.Parse(time.RFC3339Nano, r.ts)
		f.rowid, f.file, f.line, f.at, f.TS, f.Role = r.id, r.file, r.line, at, r.ts, r.role
	}
	return f
}

// Search gives the best limit messages for the queries. Each query gives one
// list in bm25 order and, with its vector, one list by meaning; the lists are
// merged by reciprocal rank fusion. A newer message comes first among equal
// ones. The cover is counted only with vectors.
func Search(db *sql.DB, queries []Query, limit int, chats Chats, meaning Meaning) (out []Hit, cover Cover, err error) {
	// One snapshot for all reads: an index job may write meanwhile.
	tx, err := db.Begin()
	if err != nil {
		return nil, cover, err
	}
	defer tx.Rollback()
	files, sids, agents, err := names(tx)
	if err != nil {
		return nil, cover, err
	}
	s := &search{tx, files, chats, map[message]*found{}}
	if !meaning.Only {
		for _, q := range queries {
			if err := s.words(q); err != nil {
				return nil, cover, err
			}
		}
	}
	if len(meaning.Vecs) > 0 {
		if cover, err = s.meaning(meaning.Vecs); err != nil {
			return nil, cover, err
		}
	}
	for _, f := range s.best(limit) {
		if f.Snippet, err = snippet(tx, f, queries); err != nil {
			return nil, cover, err
		}
		f.Tag = f.tag()
		f.ID = prefix(f.file.sid, sids)
		if f.file.agent != "" {
			f.ID += "/" + prefix(f.file.agent, agents[f.file.sid])
		}
		f.ID += ":" + strconv.Itoa(f.line)
		out = append(out, f.Hit)
	}
	return out, cover, nil
}

// best gives the limit hits with the highest scores.
func (s *search) best(limit int) []*found {
	hits := slices.SortedFunc(maps.Values(s.hits), func(a, b *found) int {
		return cmp.Or(cmp.Compare(b.score, a.score), b.at.Compare(a.at), cmp.Compare(b.rowid, a.rowid))
	})
	return hits[:min(len(hits), limit)]
}

func (f *found) tag() string {
	switch {
	case f.word && f.meaning:
		return "both"
	case f.word:
		return "word"
	}
	return "meaning"
}

// ListSQL gives the rows of one query, the best first. It has no LIMIT: the
// list is cut after the copies of a message are joined.
const ListSQL = `SELECT m.id, m.path, m.line, COALESCE(m.uuid, ''), m.role, COALESCE(m.ts, '')
	FROM msgs_fts JOIN msgs m ON m.id = msgs_fts.rowid
	WHERE msgs_fts MATCH ? ORDER BY bm25(msgs_fts), unixepoch(m.ts, 'subsec') DESC, m.id DESC`

// words adds the messages of one query to the hits with their score in its
// list. The row of a message is the one of its first file.
func (s *search) words(q Query) error {
	rows, err := s.tx.Query(ListSQL, q.match)
	if err != nil {
		return err
	}
	defer rows.Close()
	ranked := map[message]bool{}
	for rows.Next() {
		var r msgRow
		if err := rows.Scan(&r.id, &r.path, &r.line, &r.uuid, &r.role, &r.ts); err != nil {
			return err
		}
		if !s.shown(&r) {
			continue
		}
		key := r.key()
		rank := !ranked[key] && len(ranked) < listTop
		if !rank && s.hits[key] == nil {
			continue
		}
		f := s.hit(r)
		if rank {
			f.word = true
			ranked[key] = true
			f.score += 1 / float64(rrfK+len(ranked))
		}
	}
	return rows.Err()
}

// before reports that session a started before session b. A session with no
// sessions row comes last.
func (c Chats) before(a, b string) bool {
	x, y := c.Started[a], c.Started[b]
	return x != "" && (y == "" || x < y)
}

// snippet gives the printable text of a hit, masked again, because an older mask
// can have made the row. The text is whole, or for a long one a part of at
// most snippetAt bytes: for a meaning hit the start of its best chunk, else the
// part that holds the first match of the first token. That token
// is of the first query that the row matches, also when the row is not in the
// list of that query.
func snippet(tx *sql.Tx, f *found, queries []Query) (string, error) {
	var text string
	if err := tx.QueryRow("SELECT text FROM msgs WHERE id = ?", f.rowid).Scan(&text); err != nil {
		return "", err
	}
	masked := owner.Mask(text)
	if !f.word {
		// The job cut the masked text into chunks.
		if chunks := Chunks(masked); f.chunk < len(chunks) {
			masked = chunks[f.chunk]
		}
		return window(owner.Printable(masked, false), 0), nil
	}
	flat := owner.Printable(masked, false)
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
	for match < len(text) && match < len(marked) && text[match] == marked[match] {
		match++
	}
	at := len(owner.Printable(owner.Mask(text[:match]), false))
	return window(flat, at-lead), nil
}

// window is the part of flat of at most snippetAt bytes at from, or as near to
// it as the length allows, cut at character boundaries.
func window(flat string, from int) string {
	from = max(0, min(from, len(flat)-snippetAt))
	for from < len(flat) && !utf8.RuneStart(flat[from]) {
		from++
	}
	to := min(len(flat), from+snippetAt)
	for to < len(flat) && !utf8.RuneStart(flat[to]) {
		to--
	}
	return flat[from:to]
}

// names gives the files of the index, the sessions and the agents of each one.
func names(tx *sql.Tx) (files map[string]indexed, sids []string, agents map[string][]string, err error) {
	rows, err := tx.Query("SELECT path, sid, chain, COALESCE(agent, '') FROM files")
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	files, agents = map[string]indexed{}, map[string][]string{}
	for rows.Next() {
		var path string
		var f indexed
		if err := rows.Scan(&path, &f.sid, &f.chain, &f.agent); err != nil {
			return nil, nil, nil, err
		}
		files[path] = f
		sids = append(sids, f.sid)
		if f.agent != "" {
			agents[f.sid] = append(agents[f.sid], f.agent)
		}
	}
	return files, sids, agents, rows.Err()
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
