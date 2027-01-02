package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The delta as a value: it takes the new line in and prints nothing. A refusal prints.
func TestR_pa_127_RunDeltaPrintsOnlyARefusal(t *testing.T) {
	_, path, _ := dSetup(t, s9Line(1, "one"))
	dAppend(t, "r-key", s9Line(2, "two"))
	var stdout bytes.Buffer
	a := rbApp(t)
	a.stdout = &stdout
	out, err := a.runDelta("")
	if err != nil || out.Status != "applied" || len(out.Ledgers) != 1 || stdout.Len() != 0 {
		t.Fatalf("%+v %v, printed %q", out, err, stdout.String())
	}
	if rows := f28Rows(t, path, "SELECT 1 FROM entries WHERE text = 'two'"); len(rows) != 1 {
		t.Fatalf("the new line: %v", rows)
	}

	s9Common(t, f28Setup(t)) // a store with no import
	a = rbApp(t)
	a.stdout = &stdout
	if _, err := a.runDelta(""); err == nil || !bytes.Contains(stdout.Bytes(), []byte(`"reason":"wrong_stage"`)) {
		t.Fatalf("%v, printed %q", err, stdout.String())
	}
}

func TestBackupFileKeepsEachFile(t *testing.T) {
	e := f28Setup(t)
	s9Common(t, e)
	a := rbApp(t)
	ts := a.now.Format("20060102T150405Z")
	for _, c := range []struct{ name, text, file string }{
		{"settings", "1", "settings-" + ts + ".json"},
		{"settings", "2", "settings-" + ts + "-2.json"},
		{"config", "3", "config-" + ts + ".json"},
		{"settings", "4", "settings-" + ts + "-3.json"},
	} {
		path, err := a.backupFile(c.name, []byte(c.text))
		if err != nil || path != filepath.Join(e.home, "backups", c.file) {
			t.Fatalf("%s %v, want %s", path, err, c.file)
		}
		data, err := os.ReadFile(path)
		info, statErr := os.Stat(path)
		if err != nil || statErr != nil || string(data) != c.text || info.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %q %v %v", path, data, err, statErr)
		}
	}
	if first, err := os.ReadFile(filepath.Join(e.home, "backups", "settings-"+ts+".json")); err != nil || string(first) != "1" {
		t.Fatalf("the first copy: %q %v", first, err)
	}
}
