package owner

import (
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// The hook path and the spool check hash owner words the same way.
func TestTextSHAMatchesStore(t *testing.T) {
	for _, w := range []string{"yes", "Yes, do it!", "It’s  fine."} {
		r := input("src", "s", "s", "typed", w, time.Time{})
		if got := r.Payload["text_sha"]; got != store.TextSHA(w) || got != textSHA(w) {
			t.Errorf("%q: hook path %v, store %s", w, got, store.TextSHA(w))
		}
	}
}
