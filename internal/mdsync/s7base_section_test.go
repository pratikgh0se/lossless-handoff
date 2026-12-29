package mdsync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const rule = "- run the tests <!-- pa:AB-D1 -->"

var entries = []Entry{{ID: "AB-D1", Text: "run the tests"}}

func section(lines ...string) string {
	return strings.Join(append(append([]string{Begin, heading}, lines...), End), "\n") + "\n"
}

func TestSEC10_4_MdDamagedMarkersAreRefused(t *testing.T) {
	for name, data := range map[string]string{
		"two begins":   Begin + "\n" + section(),
		"no end":       Begin + "\n",
		"end first":    End + "\n" + Begin + "\n",
		"changed line": "<!-- plot-armor:begin edited -->\n" + End + "\n",
		"in a fence":   "```\n" + section() + "```\n",
		"open fence":   "~~~\nx\n",
		"git conflict": section("======="),
	} {
		if b, ok := rebuild([]byte(data), entries); ok {
			t.Errorf("%s: rebuilt as %q", name, b.data)
		}
	}
}

func TestSEC3_2_MdUnsafeWords(t *testing.T) {
	for text, want := range map[string]bool{
		"never use @types/node": false, "@": false, "` a ` b": true, "see `@types/node` first": true,
		"(@x) is fine": true, "mail a@b.c now": true, "keep `@x now": false, "a\nb": false,
		"a <!-- b": false, "PLOT-ARMOR:END": false,
	} {
		if _, ok := Line(Entry{ID: "AB-D1", Text: text}); ok != want {
			t.Errorf("Line(%q) ok = %v, want %v", text, ok, want)
		}
	}
	if _, ok := Line(Entry{ID: "AB-D1", Text: "a ` b", Why: "see @x"}); ok {
		t.Error("a word after a lone backtick is not protected")
	}
}

func TestI20_MdOneLineForEachEntry(t *testing.T) {
	old := "pre\r\n" + section("mine", "- stale <!-- pa:AB-D9 -->", "- edited <!-- pa:AB-D1 -->", rule, "") + "post"
	b, ok := rebuild([]byte(old), entries)
	if want := "pre\r\n" + section(rule, "mine", "") + "post"; !ok || string(b.data) != want {
		t.Fatalf("rebuild = %q, %v", b.data, ok)
	}
	if len(b.restored) != 1 || string(b.before) != "pre\r\npost" || string(b.after) != "pre\r\npost" {
		t.Errorf("restored %v, before %q, after %q", b.restored, b.before, b.after)
	}
}

func TestSEC15_2_MdKeepsOwnerBytesAndABackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "CLAUDE.local.md")
	if err := os.WriteFile(path, []byte("owner\x00"), 0o640); err != nil {
		t.Fatal(err)
	}
	f := File{Path: path, Entries: entries, Backups: filepath.Join(dir, "backups"), Key: "k",
		Now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	if r := f.Sync(); r.State != OK || !r.Wrote {
		t.Fatalf("Sync = %+v", r)
	}
	data, err := os.ReadFile(path)
	old, err2 := os.ReadFile(filepath.Join(f.Backups, "claude-md-k-CLAUDE.local.md-20261202T100000Z.md"))
	if err != nil || err2 != nil || string(data) != "owner\x00\n\n"+section(rule) || string(old) != "owner\x00" {
		t.Errorf("file %q, backup %q, %v %v", data, old, err, err2)
	}
}

// The clock is set back behind 30 later backups.
func TestSEC15_2_MdCleanUpKeepsTheNewBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "CLAUDE.local.md")
	f := File{Path: path, Entries: entries, Backups: filepath.Join(dir, "backups"), Key: "k",
		Now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	err := errors.Join(os.WriteFile(path, []byte("owner"), 0o600), os.Mkdir(f.Backups, 0o700))
	for i := range 30 {
		name := fmt.Sprintf("claude-md-k-CLAUDE.local.md-20270101T0000%02dZ.md", i)
		err = errors.Join(err, os.WriteFile(filepath.Join(f.Backups, name), nil, 0o600))
	}
	if err != nil {
		t.Fatal(err)
	}
	if r := f.Sync(); r.State != OK || !r.Wrote {
		t.Fatalf("Sync = %+v", r)
	}
	old, err := os.ReadFile(filepath.Join(f.Backups, "claude-md-k-CLAUDE.local.md-20261202T100000Z.md"))
	left, err2 := os.ReadDir(f.Backups)
	if err != nil || err2 != nil || string(old) != "owner" || len(left) != 30 {
		t.Errorf("backup %q, %d left, %v %v", old, len(left), err, err2)
	}
}
