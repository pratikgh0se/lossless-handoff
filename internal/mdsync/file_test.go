package mdsync

import (
	"os"
	"path/filepath"
	"testing"
)

// Idle does not read a file over the size limit of a sync; the sync refuses it.
func TestR_pa_2_IdleReadsNoFileOverTheLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	if err := os.WriteFile(path, make([]byte, maxSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	f := File{Path: path}
	if f.Idle() {
		t.Error("a file over the limit counts as nothing to manage")
	}
	if r := f.Sync(); r.State != WriteFailed {
		t.Errorf("state %q", r.State)
	}
}

func TestR_pa_2_ResultCountsTheUnmarkedLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	if err := os.WriteFile(path, []byte(section("- my own line", "", rule)), 0o600); err != nil {
		t.Fatal(err)
	}
	r := File{Path: path, Entries: []Entry{{ID: "AB-D2", Text: "new"}}, Backups: filepath.Join(t.TempDir(), "b")}.Sync()
	if !r.Wrote || r.Lines != 1 || r.Unmarked != 2 {
		t.Errorf("result %+v", r)
	}
}
