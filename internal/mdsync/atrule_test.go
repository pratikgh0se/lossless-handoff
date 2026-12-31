package mdsync

import (
	"os"
	"testing"
)

func TestR_pa_79_OnlyThreeFormsOfAtAreSafe(t *testing.T) {
	for text, want := range map[string]bool{
		// after a letter or a digit
		"mail a@b.c": true, "v2@x": true, "é@x": true,
		// after a ( or " that follows white space
		"see (@x)": true, `see "@x"`: true,
		// between the 2 backticks of a closed pair
		"see `@x` now": true, "see `a @~/x b`": true, `a \ b <i> @y`: false,
		"@x": false, "see @x": false, "**@x**": false, "_@x_": false, "`a`@x": false,
		"a\ufeff@x": false, `x\(@y`: false, "[a](@x)": false, `<i a="@x">`: false, `a="@x"`: false,
		"keep `@x": false, "see ` @~/x ``": false, "\\` @x `": false, "<i a=\"`\"> @~/x ` z": false,
		"`@x` \\": false, "`@x` <b": false, "`@x` ``": false, "a ` b ` @x": false, "@@x": false, "a@@x": false,
	} {
		if _, ok := Line(Entry{ID: "AB-D1", Text: text}); ok != want {
			t.Errorf("Line(%q) ok = %v, want %v", text, ok, want)
		}
		if got := AtUnsafe(Entry{Text: text}); got == want && text != `a \ b <i> @y` {
			t.Errorf("AtUnsafe(%q) = %v", text, got)
		}
	}
	if !AtUnsafe(Entry{Text: "a", Why: "see @x"}) {
		t.Error("an @ in the why is not found")
	}
}

func TestR_pa_79_AnUnsafeEntryGetsNoLine(t *testing.T) {
	f := mdFile(t, "")
	f.Entries = []Entry{entries[0], {ID: "AB-D2", Text: "read **@~/x**"}}
	if r := f.Sync(); r.State != OK || r.Lines != 1 {
		t.Fatalf("Sync = %+v", r)
	}
	if data, err := os.ReadFile(f.Path); err != nil || string(data) != section(rule) {
		t.Errorf("file %q, %v", data, err)
	}
}

// Check refuses what a sync refuses, and writes nothing.
func TestR_pa_78_CheckOnlyReads(t *testing.T) {
	for data, want := range map[string]string{"notes\n": "", Begin + "\n": MarkersBad, "~~~\nx\n": MarkersBad} {
		f := mdFile(t, data)
		if r := f.Check(); r.State != want {
			t.Errorf("%q: %+v", data, r)
		}
		if got, err := os.ReadFile(f.Path); err != nil || string(got) != data || there(f.Backups) {
			t.Errorf("%q changed: %q %v", data, got, err)
		}
	}
	f := File{Path: t.TempDir()}
	if r := f.Check(); r.State != WriteFailed {
		t.Errorf("a folder: %+v", r)
	}
}
