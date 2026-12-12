package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"fmt"
	"sync"
	"time"
)

// NextEntryID gives the id and number of the next entry of a store file (2.2).
// tx must be the write transaction that inserts the entry.
func NextEntryID(tx *sql.Tx) (id string, num int64, err error) {
	var prefix string
	err = tx.QueryRow("SELECT (SELECT v FROM meta WHERE k = 'prefix'), COALESCE(MAX(num), 0) + 1 FROM entries").
		Scan(&prefix, &num)
	return fmt.Sprintf("%s-D%d", prefix, num), num, err
}

var last struct {
	sync.Mutex
	ms     uint64
	hi, lo uint64 // the 80 random bits: 16 and 64
}

// NewULID returns a ULID for now. Each one of a process sorts after the one
// before it, also when the clock does not move.
func NewULID(now time.Time) string {
	last.Lock()
	defer last.Unlock()
	if ms := uint64(now.UnixMilli()); ms > last.ms {
		var r [10]byte
		rand.Read(r[:]) // never fails
		last.ms = ms
		// The top random bit stays 0, so the increments cannot overflow.
		last.hi = uint64(binary.BigEndian.Uint16(r[:2]) & 0x7fff)
		last.lo = binary.BigEndian.Uint64(r[2:])
	} else if last.lo++; last.lo == 0 {
		last.hi++
	}

	const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	hi, lo := last.ms<<16|last.hi, last.lo
	var out [26]byte
	for i := len(out) - 1; i >= 0; i-- {
		out[i] = crockford[lo&31]
		lo = lo>>5 | hi<<59
		hi >>= 5
	}
	return string(out[:])
}
