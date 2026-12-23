package cli

// Gate test of step 1 of f41-model-retry (design ruling R10; contract clauses F41-O and F41-P).
//
// The stdout of one model call is kept up to maxCallOut bytes (1 MiB), and a program that writes more is
// a failed call. Before this work the limit never held: capBuffer embedded bytes.Buffer, so io.Copy of
// os/exec used the promoted ReadFrom and never called the Write that holds the limit.
//
// The test uses these names of internal/cli/distillcall.go, which the builder keeps: the constant
// maxCallOut; the type capBuffer with the fields max and over and the methods Write, Len and Bytes.
// It uses the helpers s5Setup, job, drain, rows and write of s5_cover_test.go.

import (
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// f41Run runs a real program that writes size bytes `x` on stdout into a capBuffer.
func f41Run(t *testing.T, size int) *capBuffer {
	t.Helper()
	c := &capBuffer{max: maxCallOut}
	cmd := exec.Command("/bin/sh", "-c", fmt.Sprintf("head -c %d /dev/zero | tr '\\0' x", size))
	cmd.Stdout = c
	if err := cmd.Run(); err != nil {
		t.Fatalf("the program of %d bytes failed: %v", size, err)
	}
	return c
}

func TestF41OutputLimit(t *testing.T) {
	t.Run("no way around the limit", func(t *testing.T) {
		if _, ok := any(&capBuffer{max: maxCallOut}).(io.ReaderFrom); ok {
			t.Fatal("capBuffer has a ReadFrom method: io.Copy uses it and goes around the limit of Write")
		}
	})
	t.Run("kept size", func(t *testing.T) {
		const size = 2*maxCallOut + 4321
		c := f41Run(t, size)
		if c.Len() != maxCallOut || !c.over {
			t.Fatalf("program wrote %d bytes: kept %d (want %d), over %v (want true)", size, c.Len(), maxCallOut, c.over)
		}
		if kept := c.Bytes(); !bytes.Equal(kept, bytes.Repeat([]byte("x"), maxCallOut)) {
			t.Fatal("the kept bytes are not the first bytes of the stdout")
		}
	})
	t.Run("one byte over", func(t *testing.T) {
		if c := f41Run(t, maxCallOut+1); c.Len() != maxCallOut || !c.over {
			t.Fatalf("kept %d (want %d), over %v (want true)", c.Len(), maxCallOut, c.over)
		}
	})
	t.Run("at the limit", func(t *testing.T) {
		if c := f41Run(t, maxCallOut); c.Len() != maxCallOut || c.over {
			t.Fatalf("kept %d (want %d), over %v (want false)", c.Len(), maxCallOut, c.over)
		}
	})
	t.Run("failed call", func(t *testing.T) {
		// A valid J.3 envelope of more than 2 MiB with exit 0: without the limit the call succeeds.
		e := s5Setup(t, "")
		e.write(filepath.Join(e.stub, "envelope"), s5JSON(map[string]any{"type": "result", "is_error": false,
			"result": strings.Repeat(" ", 2*maxCallOut), "total_cost_usd": 0.0049,
			"usage": map[string]any{"input_tokens": 2, "output_tokens": 7}}), 0o600)
		e.job("queued", 0, nil)
		e.drain()
		if got := e.read(e.stub, "calls"); got != "x\n" {
			t.Fatalf("calls of the program: %q (want one)", got)
		}
		jobs := e.rows("SELECT status, calls FROM jobs")
		if len(jobs) != 1 || fmt.Sprintf("%v/%v", jobs[0]["status"], jobs[0]["calls"]) != "failed/1" {
			t.Fatalf("job row: %v (want status failed, calls 1)", jobs)
		}
		s := e.rows("SELECT COALESCE(distill_off, 0) AS off, distill_fails AS fails FROM sessions WHERE sid = '" + s5Sid + "'")
		if len(s) != 1 || fmt.Sprintf("%v/%v", s[0]["off"], s[0]["fails"]) != "0/1" {
			t.Fatalf("session: %v (want distill_off 0, distill_fails 1)", s)
		}
	})
}
