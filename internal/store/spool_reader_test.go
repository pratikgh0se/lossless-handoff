package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var readerTime = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

// spoolHome gives a home with a common file that holds the chain c at cycle 1.
func spoolHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "pa")
	for _, d := range []string{filepath.Join(home, "stores"), filepath.Join(home, "spool")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := EnsureCommon(home, readerTime); err != nil {
		t.Fatal(err)
	}
	db, err := OpenWriteWait(Path(home, "common"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO chains (chain, created_at, cycle) VALUES ('c', '2026-12-02T10:00:00.000Z', 1)"); err != nil {
		t.Fatal(err)
	}
	return home
}

// spoolReceipt writes one spool file with a start receipt of chain c and cycle n.
func spoolReceipt(t *testing.T, home, name string, n int) {
	t.Helper()
	at := readerTime.Add(time.Duration(n) * time.Minute)
	payload := map[string]any{"id": NewULID(at), "ts": at.Format("2006-01-02T15:04:05.000Z"), "hook": "start", "sid": "c",
		"chain": "c", "cycle": n, "project_id": 1, "bytes": 10, "items": "[]", "scope": "[1]", "md": "[]",
		"sha256": fmt.Sprintf("%064d", n), "marker": fmt.Sprintf("PA-R%08d", n), "source": "resume", "step": 0,
		"deliveries": []any{}}
	data, err := json.Marshal([]Record{{Type: "receipt", Payload: payload}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "spool", name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func cycles(t *testing.T, home string) (out []float64) {
	t.Helper()
	got, err := SpooledReceipts(home, "c", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got {
		out = append(out, r["cycle"].(float64))
	}
	return out
}

// I11: a spooled receipt counts only when the replay would accept its file, held
// against the store as the accepted files before it leave it (f19, F19-1, F19-2).
func TestI11_SpooledReceiptCountsOnlyIfReplayAccepts(t *testing.T) {
	home := spoolHome(t)
	spoolReceipt(t, home, "01JA0000000000000000000001.json", 3) // 3 > stored 1 + 1: refused
	if got := cycles(t, home); len(got) != 0 {
		t.Fatalf("a receipt that the replay refuses counted: %v", got)
	}
	spoolReceipt(t, home, "01JA0000000000000000000000.json", 2) // older name: accepted, raises the cycle to 2
	if got := cycles(t, home); fmt.Sprint(got) != "[2 3]" {
		t.Fatalf("cycles = %v, want [2 3]: the file of cycle 3 is valid after the file of cycle 2", got)
	}
	if entries, _ := os.ReadDir(filepath.Join(home, "spool")); len(entries) != 2 {
		t.Fatalf("the reader moved or deleted a spool file: %d left", len(entries))
	}
}

// SEC2.1: the reader reads the common file at one snapshot, so a session that a
// writer commits with its chain while the reader copies never breaks the copy.
func TestSEC2_1_SpoolReaderReadsOneSnapshot(t *testing.T) {
	home := spoolHome(t)
	spoolReceipt(t, home, "01JA0000000000000000000000.json", 2)
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() {
		db, err := OpenWriteWait(Path(home, "common"), 5*time.Second)
		if err != nil {
			done <- err
			return
		}
		defer db.Close()
		for i := 0; i < 2000; i++ {
			select {
			case <-stop:
				done <- nil
				return
			default:
			}
			sid := fmt.Sprintf("s-%d", i)
			tx, err := db.Begin()
			if err == nil {
				_, err = tx.Exec("INSERT INTO chains (chain, created_at) VALUES (?, 'x')", sid)
			}
			if err == nil {
				_, err = tx.Exec("INSERT INTO sessions (sid, chain, transcript, cwd, started_at) VALUES (?, ?, 't', '/c', 'x')", sid, sid)
			}
			if err == nil {
				err = tx.Commit()
			}
			if err != nil {
				done <- err
				return
			}
			time.Sleep(200 * time.Microsecond)
		}
		done <- nil
	}()
	for n := 0; n < 100; n++ {
		if _, err := SpooledReceipts(home, "c", 5*time.Second); err != nil {
			close(stop)
			t.Fatalf("call %d: %v", n, err)
		}
	}
	close(stop)
	if err := <-done; err != nil {
		t.Fatal("writer:", err)
	}
}
