package cli

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/recall"
)

// meaningVecs is a good answer for n inputs.
func meaningVecs(n int) any {
	vecs := make([][]float32, n)
	for i := range vecs {
		vecs[i] = make([]float32, vecDims)
		vecs[i][1] = 3
	}
	return map[string]any{"embeddings": vecs}
}

// captureEvents gives one line for each event that is logged from now on.
func captureEvents(e *s6aEnv) *string {
	log := new(string)
	e.a.logEvent = func(ev string, fields map[string]any) { *log += fmt.Sprintln(ev, fields) }
	return log
}

// A failed call fails the job with its reason word; a later job embeds the rest,
// and a job at its time limit makes no further call.
func TestSEC9_6_MeaningFailure(t *testing.T) {
	e, index := meaningEnv(t, 40)
	calls := 0
	bodies := meaningStub(t, func(inputs []any) any {
		if calls++; calls == 2 {
			return map[string]any{} // no vectors
		}
		return meaningVecs(len(inputs))
	})
	rows := func() (n int) {
		t.Helper()
		if err := index.QueryRow("SELECT COUNT(*) FROM chunks").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	log := captureEvents(e)
	var result string
	var attempts int
	got := runMeaning(t, e, "J1")
	if err := e.db.QueryRow("SELECT result, attempts FROM jobs WHERE id = 'J1'").Scan(&result, &attempts); err != nil {
		t.Fatal(err)
	}
	if got != "failed" || result != "embed_bad_answer" || attempts != 1 || rows() != 32 {
		t.Fatalf("%s %s, attempts %d, %d chunks", got, result, attempts, rows())
	}
	if strings.Count(*log, "embed_fail") != 1 || !strings.Contains(*log, "embed_fail map[job_id:J1 reason:embed_bad_answer]") {
		t.Fatalf("log: %s", *log)
	}
	if got := runMeaning(t, e, "J2"); got != "done" || rows() != 40 || len((*bodies)[2]["input"].([]any)) != 8 {
		t.Fatalf("later job: %s, %d chunks", got, rows())
	}

	if _, err := index.Exec("DELETE FROM chunks; UPDATE files SET meaning_off = 0"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PA_INDEX_MEANING_LIMIT_S", "1")
	before := len(*bodies)
	slow := meaningStub(t, func(inputs []any) any {
		time.Sleep(1100 * time.Millisecond)
		return meaningVecs(len(inputs))
	})
	if got := runMeaning(t, e, "J3"); got != "done" || rows() != 32 || len(*slow) != 1 || len(*bodies) != before {
		t.Fatalf("at the limit: %s, %d chunks, %d calls", got, rows(), len(*slow))
	}
}

// A job that lost its row during a call writes nothing after it, also when the
// call failed.
func TestSEC7_7_MeaningFence(t *testing.T) {
	for name, fail := range map[string]bool{"good call": false, "failed call": true} {
		t.Run(name, func(t *testing.T) {
			e, index := meaningEnv(t, 70)
			calls := 0
			bodies := meaningStub(t, func(inputs []any) any {
				if calls++; calls == 2 {
					if _, err := e.db.Exec("UPDATE jobs SET attempts = attempts + 1 WHERE id = 'J1'"); err != nil {
						t.Error(err)
					}
					if fail {
						return map[string]any{}
					}
				}
				return meaningVecs(len(inputs))
			})
			log := captureEvents(e)
			got := runMeaning(t, e, "J1")
			var rows int
			var result string
			if err := index.QueryRow("SELECT COUNT(*) FROM chunks").Scan(&rows); err != nil {
				t.Fatal(err)
			}
			if err := e.db.QueryRow("SELECT COALESCE(result, '') FROM jobs WHERE id = 'J1'").Scan(&result); err != nil {
				t.Fatal(err)
			}
			if got != "running" || result != "" || rows != 32 || len(*bodies) != 2 ||
				strings.Count(*log, "lease_lost map[job_id:J1]") != 1 || strings.Contains(*log, "job map[") {
				t.Fatalf("%s %q, %d chunks, %d calls, log: %s", got, result, rows, len(*bodies), *log)
			}
		})
	}
}

// The mask can make a text longer, so that it has one chunk more. A message
// counts as complete only by the chunks of its masked text.
func TestSEC9_6_MeaningGrownByMask(t *testing.T) {
	e, index := meaningEnv(t, 31)
	text := strings.Repeat("w ", 700)[:1400] + "\n\n" + strings.Repeat("v ", 40) + "password" + "=" + "Ab3xY9z!"
	if _, err := index.Exec("INSERT INTO msgs (path, line, role, text) VALUES ('f', 32, 'user', ?)", text); err != nil {
		t.Fatal(err)
	}
	if plain, masked := len(recall.Chunks(text)), len(recall.Chunks(owner.Mask(text))); plain != 1 || masked != 2 {
		t.Fatalf("the fixture has %d plain and %d masked chunks", plain, masked)
	}
	calls := 0
	meaningStub(t, func(inputs []any) any {
		if calls++; calls == 2 {
			return map[string]any{}
		}
		return meaningVecs(len(inputs))
	})
	if first, later := runMeaning(t, e, "J1"), runMeaning(t, e, "J2"); first != "failed" || later != "done" {
		t.Fatal(first, later)
	}
	var rows int
	if err := index.QueryRow("SELECT COUNT(*) FROM chunks").Scan(&rows); err != nil || rows != 33 {
		t.Fatalf("%d chunks, want 33, %v", rows, err)
	}
}

// A null in a vector is not a number, so the answer is bad.
func TestSEC9_4_NullNumber(t *testing.T) {
	e, _ := meaningEnv(t, 1)
	meaningStub(t, func(inputs []any) any {
		vec := make([]any, vecDims)
		vec[0] = 1
		for i := 2; i < vecDims; i++ {
			vec[i] = 0
		}
		return map[string]any{"embeddings": []any{vec}}
	})
	log := captureEvents(e)
	if got := runMeaning(t, e, "J1"); got != "failed" || !strings.Contains(*log, "embed_bad_answer") {
		t.Fatal(got, *log)
	}
}
