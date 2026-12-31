package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"time"
)

// NextEntryID gives the id and number of the next entry of a store file (2.2).
// The number is above each number of the file and above its num_floor. tx must be
// the write transaction that inserts the entry.
func NextEntryID(tx interface{ QueryRow(string, ...any) *sql.Row }) (id string, num int64, err error) {
	var prefix string
	err = tx.QueryRow(`SELECT (SELECT v FROM meta WHERE k = 'prefix'), MAX(COALESCE(MAX(num), 0),
		COALESCE((SELECT CAST(v AS INTEGER) FROM meta WHERE k = 'num_floor'), 0)) + 1 FROM entries`).
		Scan(&prefix, &num)
	return fmt.Sprintf("%s-D%d", prefix, num), num, err
}

// RaiseFloor sets the num_floor of a store file, never lower than before (2.2).
func RaiseFloor(db *sql.DB, floor int) error {
	_, err := db.Exec(`INSERT INTO meta (k, v) VALUES ('num_floor', ?) ON CONFLICT (k)
		DO UPDATE SET v = MAX(CAST(v AS INTEGER), CAST(excluded.v AS INTEGER))`, fmt.Sprint(floor))
	return err
}

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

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

	hi, lo := last.ms<<16|last.hi, last.lo
	var out [26]byte
	for i := len(out) - 1; i >= 0; i-- {
		out[i] = crockford[lo&31]
		lo = lo>>5 | hi<<59
		hi >>= 5
	}
	return string(out[:])
}

// ULIDAfter is a ULID for now that also sorts after prev, the newest one of an
// earlier process, when both have the same millisecond (2.2).
func ULIDAfter(now time.Time, prev string) string {
	id := NewULID(now)
	if len(prev) != len(id) || prev[:10] != id[:10] || id > prev {
		return id
	}
	out := []byte(prev)
	for i := len(out) - 1; i >= 10; i-- {
		if n := strings.IndexByte(crockford, out[i]); n >= 0 && n < 31 {
			out[i] = crockford[n+1]
			break
		}
		out[i] = '0'
	}
	return string(out)
}
