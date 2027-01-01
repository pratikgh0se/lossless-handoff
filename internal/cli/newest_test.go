package cli

import (
	"os"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
	"github.com/pratikgh0se/lossless-handoff/internal/textrules"
)

// typedSays appends a message of the owner to the transcript.
func (w *seamWorld) typedSays(id, second, words string) {
	w.record(map[string]any{"type": "user", "uuid": id, "promptId": id, "entrypoint": "cli",
		"timestamp": "2026-12-02T10:00:" + second + ".000Z", "origin": map[string]any{"kind": "human"},
		"message": map[string]any{"role": "user", "content": words}})
}

// endByWords is what a command with no --quote does: the lookup, then the change
// and its source in one transaction.
func (w *seamWorld) endByWords(a *app) string {
	w.t.Helper()
	in, reason, _, err := a.typedOrder("c1", textrules.Command{Action: textrules.End, Prefix: "ALL", Number: 3})
	if err != nil {
		w.t.Fatal(err)
	}
	if reason != "" {
		return reason
	}
	db, err := store.OpenWrite(w.common)
	if err != nil {
		w.t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		w.t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := writeEdge(tx, ownerEdge{id: "ALL-D3", status: "archived", priority: "important", chain: "c1",
		source: in.SourceID, at: a.now}); err != nil {
		return "not written"
	}
	if err := tx.Commit(); err != nil {
		return "not written"
	}
	return ""
}

func TestR_pa_19_TheChangeHasTheNewestTypedMessage(t *testing.T) {
	w := newSeamWorld(t)
	a := &app{home: os.Getenv("PA_HOME"), now: time.Date(2026, 12, 2, 10, 1, 0, 0, time.UTC)}
	w.typedSays("p1", "00", "end ALL-D3")
	w.typedSays("p2", "20", "thanks")
	// The newest message does not name the entry; the older one does not count.
	if got := w.endByWords(a); got != "quote_not_owner_command" {
		t.Fatal(got)
	}
	w.typedSays("p3", "40", "end ALL-D3")
	w.kill(w.common, "UPDATE ON entries")
	if got, state := w.endByWords(a), w.statusOf(w.common, "ALL-D3"); got != "not written" || state != "proposed important -" {
		t.Fatal(got, state)
	}
	w.exec(w.common, "DROP TRIGGER kill")
	if got, state := w.endByWords(a), w.statusOf(w.common, "ALL-D3"); got != "" || state != "archived important prompt:p3" {
		t.Fatal(got, state)
	}
}
