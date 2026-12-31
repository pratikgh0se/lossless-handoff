package mdsync

import (
	"os"
	"strings"
	"testing"
)

// A write that would pass the size limit is not done; one of the limit is.
func TestR_pa_187_SyncWritesNoFileOverTheLimit(t *testing.T) {
	synced := func(size int) (File, string, Result) {
		data := strings.Repeat("x", size-1) + "\n"
		f := mdFile(t, data)
		f.Entries = entries[:1]
		return f, data, f.Sync()
	}
	f, data, r := synced(10)
	out, err := os.ReadFile(f.Path)
	if err != nil || r.State != OK {
		t.Fatalf("%+v %v", r, err)
	}
	added := len(out) - len(data)

	f, _, r = synced(maxSize - added)
	if info, err := os.Stat(f.Path); err != nil || r.State != OK || info.Size() != maxSize {
		t.Errorf("at the limit: %+v %v", r, err)
	}
	f, data, r = synced(maxSize - added + 1)
	if r.State != WriteFailed || r.Err == nil {
		t.Errorf("over the limit: %+v", r)
	}
	if c := f.Check(); c.State != WriteFailed {
		t.Errorf("check: %+v", c)
	}
	if got, err := os.ReadFile(f.Path); err != nil || string(got) != data || there(f.Backups) {
		t.Errorf("the file changed: %d bytes, %v", len(got), err)
	}
}
