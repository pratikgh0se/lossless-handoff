package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestR_pa_185_OnlyTheExactStringIsLive(t *testing.T) {
	for text, want := range map[string]string{
		`{"mode":"live"}`: "live", `{"mode":"capture","mode":"live"}`: "live",
		`{"mode":"capture"}`: "capture", `{}`: "capture", `{"mode":null}`: "capture", `{"mode":1}`: "capture",
		`{"mode":"Live"}`: "capture", `{"mode":"live "}`: "capture", `{"Mode":"live"}`: "capture",
		`{"mode":["live"]}`: "capture", `{"mode":"live","mode":"capture"}`: "capture",
		`{"mode":"live","mode":2}`: "capture", `{"mode":"live"`: "capture", `"live"`: "capture", "": "capture",
	} {
		home := t.TempDir()
		if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := Mode(home); got != want || err != nil {
			t.Errorf("%q: %q %v, want %q", text, got, err, want)
		}
	}
	if got, err := Mode(t.TempDir()); got != "capture" || err != nil {
		t.Errorf("no file: %q %v", got, err)
	}
}
