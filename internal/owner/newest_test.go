package owner

import (
	"os"
	"testing"
)

const message = `"end D17"`

// said is a typed record at second of 10:00; content is JSON.
func said(uuid, second, content string) string {
	return `{"type":"user","uuid":"` + uuid + `","timestamp":"2026-12-02T10:00:` + second + `.000Z","promptId":"` +
		uuid + `","entrypoint":"cli","origin":{"kind":"human"},"message":{"role":"user","content":` + content + `}}`
}

func newest(t *testing.T, s Scanner) (Input, string) {
	t.Helper()
	s.Now, s.Log = now, func(string, map[string]any) {}
	in, refused, err := s.Newest("s")
	if err != nil {
		t.Fatal(err)
	}
	return in, refused
}

func TestR_pa_95_TheNewestTypedMessageAfterTheScan(t *testing.T) {
	home := setup(t, nil, said("p1", "00", `"end D9"`), said("p2", "20", message))
	in, refused := newest(t, Scanner{Home: home}) // the scan writes both rows
	if refused != "" || in.SourceID != "prompt:p2" || in.Words != "end D17" || in.Kind != "typed" {
		t.Fatal(in, refused)
	}
}

func TestR_pa_95_AHookRowThatTheScanConfirms(t *testing.T) {
	home := setup(t, 1, said("p1", "01", message))
	hookRow(t, home, "prompt:p1", "end D17")
	if in, refused := newest(t, Scanner{Home: home}); refused != "" || in.SourceID != "prompt:p1" {
		t.Fatal(in, refused)
	}
}

func TestR_pa_95_NotConfirmed(t *testing.T) {
	cases := map[string]func(t *testing.T) string{
		"no typed row": func(t *testing.T) string { return setup(t, 1) },
		"no record yet": func(t *testing.T) string {
			home := setup(t, 1, said("p1", "00", `"end D9"`))
			hookRow(t, home, "prompt:p9", "end D17")
			run(t, home, "UPDATE owner_inputs SET ts = '2026-12-02T10:00:30.000Z'")
			return home
		},
		// The scan revokes the newest row: the older one does not take its place.
		"revoked": func(t *testing.T) string {
			home := setup(t, 1, said("p1", "00", `"end D9"`), user("u2", "p2", "", "end D17"))
			hookRow(t, home, "prompt:p2", "end D17")
			run(t, home, "UPDATE owner_inputs SET ts = '2026-12-02T10:00:01.000Z'")
			return home
		},
	}
	for name, world := range cases {
		t.Run(name, func(t *testing.T) {
			if in, refused := newest(t, Scanner{Home: world(t)}); refused != notConfirmed || in.SourceID != "" {
				t.Fatal(in, refused)
			}
		})
	}
}

func TestR_pa_95_TheScanDidNotReachTheEnd(t *testing.T) {
	home := setup(t, 1, said("p1", "00", message))
	newest(t, Scanner{Home: home})
	transcript := home + "/projects/p/s.jsonl"
	f, err := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(`{"type":"assistant"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	late := Scanner{Home: home, Expired: func() bool { return true }} // the limit of the scan
	if _, refused := newest(t, late); refused != notConfirmed {
		t.Fatal(refused)
	}
	// A line that is still being written is not a miss.
	if _, err := f.WriteString(`{"type":`); err != nil {
		t.Fatal(err)
	}
	if _, refused := newest(t, Scanner{Home: home}); refused != "" {
		t.Fatal(refused)
	}
}

func TestR_pa_95_ALaterMessageWithNoRow(t *testing.T) {
	for name, content := range map[string]string{
		"only a fence": "\"```\\nend D9\\n```\"",
		"a picture":    `[{"type":"image","source":{}}]`,
	} {
		for _, second := range []string{"02", "40"} { // within the window of one message, and after it
			t.Run(name+" "+second, func(t *testing.T) {
				home := setup(t, 1, said("p1", "00", message), said("p2", second, content))
				if _, refused := newest(t, Scanner{Home: home}); refused != notConfirmed {
					t.Fatal(refused)
				}
			})
		}
		t.Run(name+" earlier", func(t *testing.T) {
			home := setup(t, 1, said("p0", "00", content), said("p1", "20", message))
			if in, refused := newest(t, Scanner{Home: home}); refused != "" || in.SourceID != "prompt:p1" {
				t.Fatal(in, refused)
			}
		})
	}
}

func TestR_pa_95_AQuestionRightAfterTheOrder(t *testing.T) {
	home := setup(t, 1, said("p1", "00", `"end D17"`), said("p2", "02", `"end D17?"`))
	if in, refused := newest(t, Scanner{Home: home}); refused == "" && in.Words != "end D17?" {
		t.Fatal(in, refused)
	}
}

func TestR_pa_95_AMessageOfAnotherSessionOfTheChat(t *testing.T) {
	home := setup(t, 1, said("p1", "00", message))
	other := home + "/projects/p/t.jsonl"
	if err := os.WriteFile(other, []byte(said("p2", "40", `[{"type":"image","source":{}}]`)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, home, `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, interactive)
		VALUES ('t', 's', ?, ?, 'y', 1)`, other, home)
	if _, refused := newest(t, Scanner{Home: home}); refused != notConfirmed {
		t.Fatal(refused)
	}
}

func TestR_pa_95_PastedMessage(t *testing.T) {
	home := setup(t, 1, said("p1", "00", `"end D9"`), said("p2", "20", `"end D17 `+HandoffLine+`x"`))
	if in, refused := newest(t, Scanner{Home: home}); refused != inPaste || in.SourceID != "" {
		t.Fatal(in, refused)
	}
}
