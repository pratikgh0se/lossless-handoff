package mdsync

import (
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func rmFile(t *testing.T, text string) File {
	t.Helper()
	dir := t.TempDir()
	f := File{Path: filepath.Join(dir, "CLAUDE.md"), Backups: filepath.Join(dir, "backups"), Key: "k",
		Entries: []Entry{{ID: "AB-D1", Text: "one", Why: "w"}}, Now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err := os.WriteFile(f.Path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

func rmRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func rmSync(t *testing.T, f File) {
	t.Helper()
	if r := f.Sync(); r.State != OK {
		t.Fatalf("sync: %+v", r)
	}
}

func rmRemove(t *testing.T, f File, want string) {
	t.Helper()
	found, err := f.Remove()
	if got := rmRead(t, f.Path); !found || err != nil || got != want {
		t.Fatalf("found %v, err %v\ngot  %q\nwant %q", found, err, got, want)
	}
}

// Property: for made-up texts, sync and then remove gives the old bytes back,
// also after a later sync with other entries.
func TestR_pa_170_SyncThenRemoveGivesTheOldBytes(t *testing.T) {
	pieces := []string{"", "a", "## Head", "- rule", "\r", "  ", "```\ncode\n```", "émoji é", "<!-- note -->", "=======",
		"## Plot Armor critical rules (always follow)", "- x <!-- pa:AB-D9 -->"}
	rng := rand.New(rand.NewSource(1))
	for i := range 300 {
		var lines []string
		for range rng.Intn(6) {
			lines = append(lines, pieces[rng.Intn(len(pieces))])
		}
		text := strings.Join(lines, "\n") + strings.Repeat("\n", rng.Intn(4))
		f := rmFile(t, text)
		rmSync(t, f)
		if i%2 == 0 {
			f.Entries = []Entry{{ID: "AB-D2", Text: "two " + strconv.Itoa(i)}}
			rmSync(t, f)
		}
		rmRemove(t, f, text)
	}
}

func TestR_pa_170_OwnerLinesStayInTheirOrder(t *testing.T) {
	section := Begin + "\nfirst of the owner\n" + heading + "\n- one <!-- pa:AB-D1 -->\n\n  second \r\n- two <!-- pa:ALL-D22 -->\n" + End + "\n"
	for name, c := range map[string]struct{ in, want string }{
		"between":            {"a\n\n" + section + "\nb", "a\n\nfirst of the owner\n\n  second \r\n\nb"},
		"no newline at end":  {"a\n" + strings.TrimSuffix(section, "\n"), "a\nfirst of the owner\n\n  second \r\n"},
		"only the section":   {Begin + "\n" + heading + "\n" + End + "\n", ""},
		"blank of the owner": {"a\n\n" + Begin + "\n" + heading + "\n" + End + "\n", "a\n\n"}, // no backup proves it
	} {
		t.Run(name, func(t *testing.T) { rmRemove(t, rmFile(t, c.in), c.want) })
	}
}

func TestR_pa_170_ThePadStaysWhenALineWouldJoin(t *testing.T) {
	f := rmFile(t, "a")
	rmSync(t, f)
	out, err := os.OpenFile(f.Path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := out.WriteString("after\n"); err != nil || out.Close() != nil {
		t.Fatal(err)
	}
	rmRemove(t, f, "a\n\nafter\n")
}

func TestR_pa_170_ABackupIsKeptAndTheModeStays(t *testing.T) {
	text := Begin + "\n" + heading + "\n- one <!-- pa:AB-D1 -->\n" + End + "\n"
	f := rmFile(t, text)
	if err := os.Chmod(f.Path, 0o640); err != nil {
		t.Fatal(err)
	}
	rmRemove(t, f, "")
	info, err := os.Stat(f.Path)
	names, listErr := backupsOf(f.Backups, "claude-md-k-CLAUDE.md-")
	if err != nil || listErr != nil || info.Mode().Perm() != 0o640 || len(names) != 1 ||
		rmRead(t, filepath.Join(f.Backups, names[0].name)) != text {
		t.Fatalf("mode %v, backups %v, %v %v", info.Mode(), names, err, listErr)
	}
}

func TestR_pa_170_AnUnsafeFileIsNotChanged(t *testing.T) {
	section := Begin + "\n" + heading + "\n- one <!-- pa:AB-D1 -->\n" + End + "\n"
	for name, text := range map[string]string{
		"two begin markers": Begin + "\n" + section,
		"no end marker":     Begin + "\n" + heading + "\n",
		"in a code block":   "```\n" + section + "```\n",
		"changed marker":    strings.Replace(section, End, End+" x", 1),
		"over 1 MB":         section + strings.Repeat("x", maxSize),
	} {
		t.Run(name, func(t *testing.T) {
			f := rmFile(t, text)
			if found, err := f.Remove(); found || err == nil || f.HasSection() || rmRead(t, f.Path) != text {
				t.Fatalf("found %v, err %v", found, err)
			}
		})
	}
	for name, make := range map[string]func(from, to string) error{"link": os.Symlink, "hard link": os.Link,
		"a folder": func(_, to string) error { return os.Mkdir(to, 0o700) }} {
		t.Run(name, func(t *testing.T) {
			f := rmFile(t, section)
			other := f.Path + ".other"
			if err := make(f.Path, other); err != nil {
				t.Fatal(err)
			}
			real := f.Path
			f.Path = other
			if found, err := f.Remove(); found || err == nil || rmRead(t, real) != section {
				t.Fatalf("found %v, err %v", found, err)
			}
		})
	}
}

func TestR_pa_170_AFileWithNoSectionIsLeft(t *testing.T) {
	f := rmFile(t, "text\n")
	if found, err := f.Remove(); found || err != nil || rmRead(t, f.Path) != "text\n" {
		t.Fatal(found, err)
	}
	f.Path += ".absent"
	if found, err := f.Remove(); found || err != nil {
		t.Fatal(found, err)
	}
	if _, err := os.Stat(f.Path); !os.IsNotExist(err) {
		t.Fatal("made a file", err)
	}
}
