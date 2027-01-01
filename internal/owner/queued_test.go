package owner

import (
	"strings"
	"testing"
)

// during is the record of a message that was typed during a turn.
func during(second, mode, kind, prompt string) string {
	return `{"type":"attachment","uuid":"a` + second + `","timestamp":"2026-12-02T10:00:` + second +
		`.000Z","attachment":{"type":"queued_command","commandMode":"` + mode + `","prompt":` + prompt +
		`,"origin":{"kind":"` + kind + `"}}}`
}

func TestR_pa_95_AMessageTypedDuringATurnComesLater(t *testing.T) {
	cases := map[string]struct {
		lines []string
		want  string
	}{
		"later":        {[]string{said("p1", "00", message), during("30", "prompt", "human", `"wait, no"`)}, notConfirmed},
		"blocks":       {[]string{said("p1", "00", message), during("30", "prompt", "human", `[{"type":"text","text":"wait"}]`)}, notConfirmed},
		"earlier":      {[]string{during("00", "prompt", "human", `"wait, no"`), said("p1", "30", message)}, ""},
		"not typed":    {[]string{said("p1", "00", message), during("30", "task-notification", "human", `"done"`)}, ""},
		"not human":    {[]string{said("p1", "00", message), during("30", "prompt", "peer", `"human"`)}, ""},
		"same message": {[]string{said("p1", "30", message), during("29", "prompt", "human", `"end D17"`)}, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			home := setup(t, 1, c.lines...)
			in, refused := newest(t, Scanner{Home: home})
			if refused != c.want || (c.want == "") != strings.HasPrefix(in.SourceID, "prompt:") {
				t.Fatal(in, refused)
			}
		})
	}
}
