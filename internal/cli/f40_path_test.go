package cli

import (
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// f40: the Mac starts the nightly job with a short PATH that does not hold the
// model program. The job text must give the job a PATH that finds it.

const f40System = "/usr/bin:/bin:/usr/sbin:/sbin"

// f40Pair is one key of a plist dict with its value.
type f40Pair struct {
	key   string
	value any // string (string, integer), []any (array) or []f40Pair (dict)
}

// f40Value reads the plist value that starts with the element start.
func f40Value(t *testing.T, d *xml.Decoder, start xml.StartElement) any {
	t.Helper()
	var text strings.Builder
	var items []any
	var pairs []f40Pair
	key, hasKey := "", false
	for {
		tok, err := d.Token()
		if err != nil {
			t.Fatalf("the job text is not XML: %v", err)
		}
		switch el := tok.(type) {
		case xml.CharData:
			text.Write(el)
		case xml.StartElement:
			v := f40Value(t, d, el)
			switch {
			case start.Name.Local == "array":
				items = append(items, v)
			case start.Name.Local != "dict":
				t.Fatalf("<%s> inside <%s>", el.Name.Local, start.Name.Local)
			case el.Name.Local == "key" && !hasKey:
				key, hasKey = v.(string), true
			case el.Name.Local != "key" && hasKey:
				pairs, hasKey = append(pairs, f40Pair{key, v}), false
			default:
				t.Fatalf("a dict with <%s> out of place", el.Name.Local)
			}
		case xml.EndElement:
			switch start.Name.Local {
			case "dict":
				if hasKey {
					t.Fatalf("the key %q has no value", key)
				}
				if pairs == nil {
					pairs = []f40Pair{}
				}
				return pairs
			case "array":
				return items
			case "key", "string", "integer":
				return text.String()
			}
			t.Fatalf("unknown plist element <%s>", start.Name.Local)
		}
	}
}

// f40Job reads the job text as launchd does: the top dict of the plist.
func f40Job(t *testing.T, plist string) map[string]any {
	t.Helper()
	if !strings.HasPrefix(plist, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE plist PUBLIC ") {
		t.Fatalf("the job text has no plist head: %q", plist)
	}
	d := xml.NewDecoder(strings.NewReader(plist))
	job := map[string]any{}
	tops := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("the job text is not XML: %v\n%s", err, plist)
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if el.Name.Local == "plist" {
			continue
		}
		pairs, ok := f40Value(t, d, el).([]f40Pair)
		if tops++; !ok || tops > 1 {
			t.Fatalf("the plist must hold one dict: %s", plist)
		}
		for _, p := range pairs {
			if _, twice := job[p.key]; twice {
				t.Fatalf("the key %q is in the job two times", p.key)
			}
			job[p.key] = p.value
		}
	}
	return job
}

// f40Path gives the PATH that launchd gives to the job. It also checks that the
// rest of the job is the released one and that each folder of the PATH is absolute.
func f40Path(t *testing.T, pa string) string {
	t.Helper()
	job := f40Job(t, plistText(pa))
	env, ok := job["EnvironmentVariables"].([]f40Pair)
	if !ok || len(env) != 1 || env[0].key != "PATH" {
		t.Fatalf("EnvironmentVariables must be a dict with the one key PATH: %v", job["EnvironmentVariables"])
	}
	path, ok := env[0].value.(string)
	if !ok {
		t.Fatalf("PATH is not a string: %v", env[0].value)
	}
	delete(job, "EnvironmentVariables")
	want := map[string]any{"Label": launchdLabel, "ProgramArguments": []any{pa, "nightly"},
		"StartCalendarInterval": []f40Pair{{"Hour", "3"}, {"Minute", "30"}}}
	if !reflect.DeepEqual(job, want) {
		t.Fatalf("the rest of the job changed:\n got  %v\n want %v", job, want)
	}
	if path != f40System && !strings.HasPrefix(path, f40System+":") {
		t.Fatalf("PATH %q does not start with the 4 system folders", path)
	}
	for _, dir := range strings.Split(path, ":") {
		if !filepath.IsAbs(dir) {
			t.Fatalf("PATH %q holds the folder %q, which is not absolute", path, dir)
		}
	}
	return path
}

// f40Program writes a program with the name claude into dir. It calls the stub model.
func f40Program(t *testing.T, dir, model string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\nexec '"+model+"' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

// The nightly drain finds the model program with only the PATH of the job. The
// folder name has a space, an ampersand and angle brackets.
func TestF40NightlyFindsModel(t *testing.T) {
	e := s5Setup(t, "")
	dir := filepath.Join(e.stub, "a & <b>")
	f40Program(t, dir, filepath.Join(e.stub, "model"))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	path := f40Path(t, "/x/pa")
	if want := f40System + ":" + dir; path != want {
		t.Fatalf("PATH %q, want %q", path, want)
	}
	// The job of the Mac has no PA_CLAUDE_BIN and only this PATH.
	t.Setenv("PA_CLAUDE_BIN", "")
	t.Setenv("PATH", path)
	e.run()
	if got := e.read(e.stub, "calls"); got != "x\n" {
		t.Fatalf("model calls: %q, want 1", got)
	}
}

// With no model program at install the job gets the system folders only.
func TestF40NoModelAtInstall(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if path := f40Path(t, "/x/pa"); path != f40System {
		t.Fatalf("PATH %q, want %q", path, f40System)
	}
	t.Setenv("PATH", "")
	if path := f40Path(t, "/x/pa"); path != f40System {
		t.Fatalf("with an empty PATH: PATH %q, want %q", path, f40System)
	}
}

// A model program that is found through a relative folder of the PATH does not
// put that folder into the job: the job runs in another folder.
func TestF40RelativeFolder(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f40Program(t, dir, "/usr/bin/true")
	f40Program(t, filepath.Join(dir, "rel"), "/usr/bin/true")
	// The first hit decides: an absolute folder with the program after a relative one is not used.
	abs := filepath.Join(dir, "abs")
	f40Program(t, abs, "/usr/bin/true")
	t.Chdir(dir)
	for _, install := range []string{"rel", "./rel", ".", ":" + filepath.Join(dir, "none"), filepath.Join(dir, "none") + ":",
		"rel:" + filepath.Join(dir, "none"), "rel:" + abs, ":" + abs, filepath.Join(dir, "none") + ":rel:" + abs} {
		t.Setenv("PATH", install)
		if path := f40Path(t, "/x/pa"); path != f40System {
			t.Errorf("install PATH %q: PATH of the job %q, want %q", install, path, f40System)
		}
	}
	// An absolute folder in front of the relative one is the first hit.
	t.Setenv("PATH", abs+":rel")
	if path, want := f40Path(t, "/x/pa"), f40System+":"+abs; path != want {
		t.Errorf("install PATH %q: PATH of the job %q, want %q", abs+":rel", path, want)
	}
}

// The job gets the folder of the PATH where the program was found, not the
// folder that a link points to. Here the link points into a folder whose name
// holds a colon, which a PATH cannot hold.
func TestF40ColonFolder(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real, bin := filepath.Join(dir, "v:1"), filepath.Join(dir, "bin")
	f40Program(t, real, "/usr/bin/true")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(real, "claude"), filepath.Join(bin, "claude")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("PA_CLAUDE_BIN", filepath.Join(real, "claude"))
	if path, want := f40Path(t, "/x/pa"), f40System+":"+bin; path != want {
		t.Fatalf("PATH %q, want %q", path, want)
	}
}
