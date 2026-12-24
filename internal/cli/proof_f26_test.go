package cli

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// replayingStore runs a real spool replay next to the first store read of recheck.
type replayingStore struct {
	db            *sql.DB
	before, after func()
}

func (r *replayingStore) Query(q string, args ...any) (*sql.Rows, error) {
	if f := r.before; f != nil {
		r.before = nil
		f()
	}
	rows, err := r.db.Query(q, args...) // the read snapshot is taken here (WAL)
	if f := r.after; f != nil {
		r.after = nil
		f()
	}
	return rows, err
}

// F26: an item that a replay moves from the spool to the store during recheck is seen.
func TestProofF26ReplayBetweenTheReads(t *testing.T) {
	for _, when := range []string{"before the store read", "after the store read"} {
		t.Run(when, func(t *testing.T) {
			e := s5Setup(t, "")
			a := e.scanApp(nil)
			entry := startEntry{id: "ZZ-T1", hash: "h1", status: "active", priority: "normal", form: "full"}
			j := &receiptJob{a: a, chain: s5Sid, hook: "prompt", items: []startEntry{entry}}
			j.buildRow(hookInput{SessionID: s5Sid}, startBlock{items: j.items, primaryID: e.project}, "text", "PA-R00000001")
			db, err := store.OpenRead(store.Path(e.home, "common"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := j.setCycle(db); err != nil {
				t.Fatal(err)
			}
			// The receipt of the other prompt hook waits in the spool.
			a.queued = []store.Record{{Type: "receipt", Payload: j.row}}
			if err := a.flush(s5Sid); err != nil {
				t.Fatal(err)
			}
			spool := func() []string {
				files, _ := filepath.Glob(filepath.Join(e.home, "spool", "*.json"))
				return files
			}
			if len(spool()) != 1 {
				t.Fatalf("spool files %v", spool())
			}
			replayed := false
			replay := func() {
				if err := store.ReplaySpool(e.home, 100, time.Second, func(string, map[string]any) {}); err != nil {
					t.Fatal(err)
				}
				got := e.rows("SELECT item FROM deliveries WHERE item = 'ZZ-T1'")
				if _, err := os.Stat(e.home); err != nil || len(spool()) != 0 || len(got) != 1 {
					t.Fatalf("the replay did not move the item: spool %v, store %v", spool(), got)
				}
				replayed = true
			}
			q := &replayingStore{db: db}
			if when == "before the store read" {
				q.before = replay
			} else {
				q.after = replay
			}
			err = j.recheck(q)
			if !replayed {
				t.Fatal("the replay did not run")
			}
			if !errors.Is(err, errLost) || !slices.Equal(j.lost, []string{"ZZ-T1"}) {
				t.Errorf("the item was not seen: error %v, lost %v", err, j.lost)
			}
		})
	}
}
