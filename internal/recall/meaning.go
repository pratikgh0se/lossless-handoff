package recall

// The meaning lists of a search (LLD 9.4; contract S6B5): a dot product of each
// query vector with each chunk vector of the index.

import (
	"cmp"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"math"
	"slices"
)

// chunkOf names one chunk of a message.
type chunkOf struct {
	msg int64
	n   int
}

// near is a chunk and its dot product with one query vector.
type near struct {
	chunkOf
	at  float64 // the time of the message
	dot float64
}

// scan reads each chunk one time. It gives for each query vector all chunks,
// and the chunks that have a vector.
func scan(tx *sql.Tx, vecs [][]float32) (lists [][]near, stored map[chunkOf]bool, err error) {
	rows, err := tx.Query(`SELECT c.msg_id, c.chunk, c.vec, COALESCE(unixepoch(m.ts, 'subsec'), 0)
		FROM chunks c JOIN msgs m ON m.id = c.msg_id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	lists, stored = make([][]near, len(vecs)), map[chunkOf]bool{}
	for rows.Next() {
		var c chunkOf
		var at float64
		var data sql.RawBytes // no copy: the next row ends its use
		if err := rows.Scan(&c.msg, &c.n, &data, &at); err != nil {
			return nil, nil, err
		}
		for i, vec := range vecs {
			if len(data) != 4*len(vec) {
				continue // not a vector of this model
			}
			var dot float64
			for j, v := range vec {
				dot += float64(v) * float64(math.Float32frombits(binary.LittleEndian.Uint32(data[4*j:])))
			}
			lists[i] = append(lists[i], near{c, at, dot})
		}
		stored[c] = true
	}
	return lists, stored, rows.Err()
}

// count gives the cover of the index: a message is done when each chunk of its
// text is stored. One of a subagent file gets no chunk, so it is done.
func count(tx *sql.Tx, stored map[chunkOf]bool) (cover Cover, err error) {
	rows, err := tx.Query(`SELECT m.id, m.text, EXISTS (SELECT 1 FROM files f WHERE f.path = m.path AND f.agent IS NOT NULL)
		FROM msgs m WHERE m.role IN ('user', 'assistant')`)
	if err != nil {
		return cover, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var text string
		var agent bool
		if err := rows.Scan(&id, &text, &agent); err != nil {
			return cover, err
		}
		done := true
		for n := range Chunks(text) {
			done = done && (agent || stored[chunkOf{id, n}])
		}
		cover.All++
		if done {
			cover.Done++
		}
	}
	return cover, rows.Err()
}

// meaning adds one list for each query vector to the hits.
func (s *search) meaning(vecs [][]float32) (cover Cover, err error) {
	lists, stored, err := scan(s.tx, vecs)
	if err != nil {
		return cover, err
	}
	for _, list := range lists {
		if err := s.nearest(list); err != nil {
			return cover, err
		}
	}
	if err := s.firstCopies(); err != nil {
		return cover, err
	}
	return count(s.tx, stored)
}

// firstCopies gives each meaning hit the row of its first file: that copy of the
// message can have no vector yet. A word list holds all the copies.
func (s *search) firstCopies() error {
	uuids := []string{}
	for key, f := range s.hits {
		if key.uuid != "" && !f.word {
			uuids = append(uuids, key.uuid)
		}
	}
	list, err := json.Marshal(uuids)
	if err != nil {
		return err
	}
	rows, err := s.tx.Query(`SELECT id, path, line, uuid, role, COALESCE(ts, '') FROM msgs
		WHERE uuid IN (SELECT value FROM json_each(?))`, string(list))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r msgRow
		if err := rows.Scan(&r.id, &r.path, &r.line, &r.uuid, &r.role, &r.ts); err != nil {
			return err
		}
		if s.shown(&r) && s.hits[r.key()] != nil {
			s.hit(r)
		}
	}
	return rows.Err()
}

// nearest adds the messages of the listTop best chunks to the hits with their
// score in this list; a message has the place of its best chunk, and a newer one
// comes first among equal ones. The copies of a chunk count as one.
func (s *search) nearest(chunks []near) error {
	slices.SortFunc(chunks, func(a, b near) int {
		return cmp.Or(cmp.Compare(b.dot, a.dot), cmp.Compare(b.at, a.at), cmp.Compare(b.msg, a.msg), cmp.Compare(a.n, b.n))
	})
	stmt, err := s.tx.Prepare("SELECT path, line, COALESCE(uuid, ''), role, COALESCE(ts, '') FROM msgs WHERE id = ?")
	if err != nil {
		return err
	}
	defer stmt.Close()
	type copied struct {
		message
		n int
	}
	taken, ranked := map[copied]bool{}, map[message]bool{}
	for _, c := range chunks {
		if len(taken) == listTop {
			break
		}
		r := msgRow{id: c.msg}
		if err := stmt.QueryRow(c.msg).Scan(&r.path, &r.line, &r.uuid, &r.role, &r.ts); err != nil {
			return err
		}
		if !s.shown(&r) {
			continue
		}
		f, key := s.hit(r), r.key()
		taken[copied{key, c.n}] = true
		if !ranked[key] {
			ranked[key] = true
			f.near(c, len(ranked))
		}
	}
	return nil
}

// near adds the score of a place in a meaning list, and keeps the best chunk.
func (f *found) near(c near, rank int) {
	f.score += 1 / float64(rrfK+rank)
	if !f.meaning || c.dot > f.dot {
		f.meaning, f.chunk, f.dot = true, c.n, c.dot
	}
}
