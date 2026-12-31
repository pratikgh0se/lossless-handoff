package cli

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

func TestR_pa_93_UsageNamesEachCommand(t *testing.T) {
	t.Setenv("PA_HOME", filepath.Join(t.TempDir(), "pa"))
	names := slices.Sorted(maps.Keys((&app{}).commands()))
	want := "pa: usage: pa " + strings.Join(names, "|") + "\n"
	for _, args := range [][]string{nil, {}, {"frobnicate"}, {""}, {"--json"}} {
		var out, errs strings.Builder
		if code := Run(args, &out, &errs); code != exitUsage || errs.String() != want || out.Len() != 0 {
			t.Errorf("pa %q: exit %d, out %q, err %q", args, code, out.String(), errs.String())
		}
	}
}

// A store that every command refuses does not change the answer.
func TestR_pa_93_BadStoreStillExit2(t *testing.T) {
	home, _ := mdFixture(t)
	mdExec(t, home, "PRAGMA user_version = 999")
	if code := Run([]string{"list", "--project", "ALL"}, io.Discard, io.Discard); code != exitStore {
		t.Fatalf("the fixture is not bad: exit %d", code)
	}
	var errs strings.Builder
	if code := Run([]string{"frobnicate"}, io.Discard, &errs); code != exitUsage || !strings.Contains(errs.String(), "usage: pa ") {
		t.Fatalf("exit %d %q", code, errs.String())
	}
}

func TestR_pa_93_UnreadableHomeStillExit2(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PA_HOME", store.Path(file, "below")) // no folder can be made here
	if code := Run(nil, io.Discard, io.Discard); code != exitUsage {
		t.Fatalf("exit %d", code)
	}
}
