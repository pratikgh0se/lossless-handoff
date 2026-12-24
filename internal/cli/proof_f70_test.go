package cli

import (
	"bytes"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// F70: an entry text with a line break gives one context line in the model input.
func TestProofF70ContextOneLine(t *testing.T) {
	e := s5Setup(t, "")
	db, err := store.OpenWrite(store.Path(e.home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold,
		trust, origin, created_at, changed_at, changed_chain, content_hash) VALUES ('ALL-T90', 1, 90, 'task', ?, '', '', 0,
		'normal', 'active', 0, 'claude', 'distiller', ?, ?, 'x', '')`,
		"PROOFALPHA\r\n- FAKE-R1 [rule] PROOFBETA", s5Now, s5Now)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	e.run()
	input := e.read(e.stub, "stdin")
	if !strings.Contains(input, "PROOFBETA") {
		t.Fatalf("the entry is not in the model input: %q", input)
	}
	for _, line := range strings.Split(input, "\n") {
		if strings.Contains(line, "PROOFALPHA") != strings.Contains(line, "PROOFBETA") {
			t.Errorf("one entry gave more than one line: %q", line)
		}
	}
}

// I6 for pa save: a secret in text, why or a label is refused and is in no file of PA_HOME.
func TestProofSaveSecretRefused(t *testing.T) {
	token, short := "ghp_"+strings.Repeat("a1B2c3", 6), "sk-"+strings.Repeat("a1b2c3d", 3)
	for name, args := range map[string][]string{
		"text":  {"--text", "Use the key " + token + " for releases"},
		"why":   {"--text", "Release with the stored key", "--why", "the key is " + token},
		"quote": {"--text", "Release with the stored key", "--quote", "please use the key " + token},
		// A label takes 24 small letters, digits and dashes: this one has the form of a key.
		"label": {"--text", "Release with the stored key", "--labels", "ok," + short},
	} {
		t.Run(name, func(t *testing.T) {
			e := s5Setup(t, "")
			t.Setenv("CLAUDE_CODE_SESSION_ID", s5Sid)
			// Control: a save with no secret is stored, so the refusal below is not vacuous.
			if code, out := f28Pa("save", "--kind", "task", "--text", "Paint the shed green on Monday"); code != 0 {
				t.Fatalf("control save: exit %d, %q", code, out)
			}
			code, out := f28Pa(append([]string{"save", "--kind", "task"}, args...)...)
			if code == 0 || !strings.Contains(out, "secret:") {
				t.Errorf("exit %d, output %q", code, out)
			}
			if strings.Contains(out, token) || strings.Contains(out, short) {
				t.Errorf("the output holds the key: %q", out)
			}
			if got := f28Rows(t, e.db, "SELECT text, why FROM entries"); len(got) != 1 {
				t.Errorf("stored: %v", got)
			}
			if err := filepath.WalkDir(e.home, func(path string, d fs.DirEntry, err error) error {
				if err == nil && d.Type().IsRegular() && (bytes.Contains([]byte(e.read(path)), []byte(token)) || bytes.Contains([]byte(e.read(path)), []byte(short))) {
					t.Errorf("the token is in %s", path)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
