package mdsync

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

// mdFile is a File over a new CLAUDE.md with data.
func mdFile(t *testing.T, data string) File {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "CLAUDE.md")
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return File{Path: path, Entries: entries, Backups: filepath.Join(dir, "backups"), Key: "k", Now: now}
}

// temp makes a file next to the md file with the given age.
func temp(t *testing.T, f File, name string, age time.Duration) string {
	t.Helper()
	path := filepath.Join(filepath.Dir(f.Path), name)
	err := errors.Join(os.WriteFile(path, []byte("rules"), 0o600), os.Chtimes(path, now.Add(-age), now.Add(-age)))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestR_pa_74_TheLimitIsOneMillionBytes(t *testing.T) {
	// The section adds nothing to a file that holds it already.
	full := section(rule)
	full += strings.Repeat("x", 1_000_000-len(full))
	if r := mdFile(t, full).Sync(); r.State != OK || r.Wrote {
		t.Errorf("1,000,000 bytes: %+v", r)
	}
	if r := mdFile(t, full+"x").Sync(); r.State != WriteFailed {
		t.Errorf("1,000,001 bytes: %+v", r)
	}
}

// A file with no read bit shows that the refusal is for the size, before a read.
func TestR_pa_74_ALargeFileIsNotReadAndNotWritten(t *testing.T) {
	big := strings.Repeat("x", 1_000_001)
	f := mdFile(t, big)
	if err := os.Chmod(f.Path, 0o200); err != nil {
		t.Fatal(err)
	}
	if r := f.Sync(); r.State != WriteFailed || r.Err == nil || r.Err.Error() != "over 1 MB" {
		t.Errorf("result %+v", r)
	}
	if err := os.Chmod(f.Path, 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(f.Path); err != nil || string(data) != big || there(f.Backups) {
		t.Errorf("the file or its backups changed: %v", err)
	}
	// Idle would call this file, with no marker, idle if it read it.
	f.Entries = nil
	if f.Idle() {
		t.Error("a file over the limit counts as nothing to manage")
	}
}

func TestR_pa_75_CountsTheLinesOfTheOwner(t *testing.T) {
	for name, c := range map[string]struct {
		data string
		want int
	}{
		"new section":  {"notes\n", 0},
		"written":      {section("mine", "", "- old <!-- pa:AB-D9 -->"), 2},
		"only checked": {section(rule, "mine", "also mine"), 2},
		"outside":      {"a\n" + section(rule) + "b\n", 0},
	} {
		if r := mdFile(t, c.data).Sync(); r.State != OK || r.Unmarked != c.want {
			t.Errorf("%s: %+v, want %d", name, r, c.want)
		}
	}
}

func TestR_pa_76_RemovesOnlyAnOldRegularTempFile(t *testing.T) {
	for name, data := range map[string]string{"before a write": "notes\n", "with nothing to write": section(rule)} {
		f := mdFile(t, data)
		old := temp(t, f, ".pa-md-123", time.Hour+time.Minute)
		young := temp(t, f, ".pa-md-456", time.Hour-time.Minute)
		keep := []string{young}
		for _, similar := range []string{".pa-md", ".pa-md123", "pa-md-1", "x.pa-md-1", ".PA-MD-1", ".pa-mdx-1"} {
			keep = append(keep, temp(t, f, similar, 48*time.Hour))
		}
		dir := filepath.Join(filepath.Dir(f.Path), ".pa-md-dir")
		link := filepath.Join(filepath.Dir(f.Path), ".pa-md-link")
		target := temp(t, f, "target", 48*time.Hour)
		if err := errors.Join(os.Mkdir(dir, 0o700), os.Symlink(target, link), os.Chtimes(dir, now.Add(-48*time.Hour), now.Add(-48*time.Hour))); err != nil {
			t.Fatal(err)
		}
		f.Now = now
		if r := f.Sync(); r.State != OK {
			t.Fatalf("%s: %+v", name, r)
		}
		if there(old) {
			t.Errorf("%s: the old temp file is there", name)
		}
		if gone := slices.DeleteFunc(append(keep, dir, link, target), there); len(gone) > 0 {
			t.Errorf("%s: removed %v", name, gone)
		}
	}
}

// The link itself is new here, so its own time is after now: move now on.
func TestR_pa_76_KeepsALinkThatIsOld(t *testing.T) {
	f := mdFile(t, "notes\n")
	target := temp(t, f, "target", 48*time.Hour)
	link := filepath.Join(filepath.Dir(f.Path), ".pa-md-link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	f.Now = time.Now().Add(48 * time.Hour)
	f.Sweep()
	if !there(link) || !there(target) {
		t.Error("the link or its target is gone")
	}
}

func TestR_pa_76_ARefusalRemovesNothing(t *testing.T) {
	for name, data := range map[string]string{
		"damaged markers": Begin + "\n",
		"over the limit":  strings.Repeat("x", 1_000_001),
	} {
		f := mdFile(t, data)
		old := temp(t, f, ".pa-md-123", 2*time.Hour)
		if r := f.Sync(); r.State == OK || !there(old) {
			t.Errorf("%s: %+v, temp there %v", name, r, there(old))
		}
	}
}
