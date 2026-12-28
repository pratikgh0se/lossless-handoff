package recall

// The meaning lists of a search (LLD 9.4; contract S6B5): a dot product of each
// query vector with each chunk vector of the index.

import (
	"cmp"
	"database/sql"
	"encoding/binary"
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
	dot float64
}

// scan reads each chunk one time. It gives for each query vector all chunks,
// and the chunks that have a vector.
func scan(tx *sql.Tx, vecs [][]float32) (lists [][]near, stored map[chunkOf]bool, err error) {
	rows, err := tx.Query("SELECT msg_id, chunk, vec FROM chunks")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	lists, stored = make([][]near, len(vecs)), map[chunkOf]bool{}
	for rows.Next() {
		var c chunkOf
		var data sql.RawBytes // no copy: the next row ends its use
		if err := rows.Scan(&c.msg, &c.n, &data); err != nil {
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
			lists[i] = append(lists[i], near{c, dot})
		}
		stored[c] = true
	}
	return lists, stored, rows.Err()
}

// count gives the cover of the index: a message is done when each chunk of its
// text is stored.
func count(tx *sql.Tx, stored map[chunkOf]bool) (cover Cover, err error) {
	rows, err := tx.Query("SELECT id, text FROM msgs WHERE role IN ('user', 'assistant')")
	if err != nil {
		return cover, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var text string
		if err := rows.Scan(&id, &text); err != nil {
			return cover, err
		}
		done := true
		for n := range Chunks(text) {
			done = done && stored[chunkOf{id, n}]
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
	return count(s.tx, stored)
}

// nearest adds the messages of the listTop best chunks to the hits with their
// score in this list; a message has the place of its best chunk. The copies of
// a chunk count as one.
func (s *search) nearest(chunks []near) error {
	slices.SortFunc(chunks, func(a, b near) int {
		return cmp.Or(cmp.Compare(b.dot, a.dot), cmp.Compare(b.msg, a.msg), cmp.Compare(a.n, b.n))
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
	var last float64 // of the last chunk taken
	for _, c := range chunks {
		full := len(taken) == listTop
		if full && c.dot < last {
			break // the copies of a chunk have its dot product
		}
		r := msgRow{id: c.msg}
		err := stmt.QueryRow(c.msg).Scan(&r.path, &r.line, &r.uuid, &r.role, &r.ts)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err != nil || !s.shown(&r) || full && !ranked[r.key()] {
			continue
		}
		f := s.hit(r)
		if full {
			continue
		}
		key := r.key()
		taken[copied{key, c.n}], last = true, c.dot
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
