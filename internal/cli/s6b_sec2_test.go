package cli

import (
	"database/sql"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/recall"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// meaningStub answers one vector of length 3 for each input, or what answer
// gives, and keeps the body of each request.
func meaningStub(t *testing.T, answer func(inputs []any) any) *[]map[string]any {
	t.Helper()
	bodies := new([]map[string]any)
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		data, err := io.ReadAll(r.Body)
		if err != nil || json.Unmarshal(data, &body) != nil || r.Method != "POST" || r.URL.Path != "/api/embed" {
			t.Errorf("request: %s %s %v", r.Method, r.URL.Path, err)
		}
		*bodies = append(*bodies, body)
		inputs, _ := body["input"].([]any)
		var vecs [][]float32
		for range inputs {
			vec := make([]float32, vecDims)
			vec[1] = 3
			vecs = append(vecs, vec)
		}
		var out any = map[string]any{"embeddings": vecs}
		if answer != nil {
			out = answer(inputs)
		}
		json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(stub.Close)
	t.Setenv("PA_EMBED_URL", stub.URL)
	t.Setenv("PA_EMBED_MODEL", "")
	return bodies
}

// meaningEnv is a project with an index file of one chat file with n messages
// of one chunk each.
func meaningEnv(t *testing.T, n int) (*s6aEnv, *sql.DB) {
	t.Helper()
	e := s6aSetup(t)
	if err := os.WriteFile(filepath.Join(e.a.home, "config.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(e.index), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := recall.Make(e.index); err != nil {
		t.Fatal(err)
	}
	index, err := store.OpenWrite(e.index)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { index.Close() })
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := index.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO files (path, sid, chain, off, size, mtime) VALUES ('f', 's1', 's1', 900, 900, 2)")
	for i := 1; i <= n; i++ {
		exec("INSERT INTO msgs (path, line, role, text) VALUES ('f', ?, 'user', ?)", i, "a message that is long enough to embed")
	}
	return e, index
}

// runMeaning queues one job, claims it and runs it.
func runMeaning(t *testing.T, e *s6aEnv, id string) (status string) {
	t.Helper()
	if _, err := e.db.Exec(`INSERT INTO jobs (id, type, project_id, trigger, status, created_at)
		VALUES (?, 'index_meaning', 2, '["test"]', 'queued', '2026-12-02T10:00:00.000Z')`, id); err != nil {
		t.Fatal(err)
	}
	j, err := e.a.claim(e.db, e.a.now, distillMax)
	if err != nil || j == nil || j.id != id {
		t.Fatalf("claim: %v, %v", j, err)
	}
	clock := func() time.Time { return e.a.now }
	j.clock = clock
	if err := e.a.runJob(e.db, j, e.a.work, lease{clock: clock, every: time.Hour}); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow("SELECT status FROM jobs WHERE id = ?", id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status
}

func TestSEC9_6_MeaningBatches(t *testing.T) {
	e, index := meaningEnv(t, 70)
	bodies := meaningStub(t, nil)
	if got := runMeaning(t, e, "J1"); got != "done" {
		t.Fatal(got)
	}
	var sizes []int
	for _, body := range *bodies {
		sizes = append(sizes, len(body["input"].([]any)))
	}
	if !slices.Equal(sizes, []int{32, 32, 6}) {
		t.Fatalf("batches %v", sizes)
	}
	var rows, cursor int
	if err := index.QueryRow("SELECT (SELECT COUNT(*) FROM chunks), (SELECT meaning_off FROM files)").Scan(&rows, &cursor); err != nil {
		t.Fatal(err)
	}
	if rows != 70 || cursor != 900 {
		t.Fatalf("%d chunks, meaning_off %d", rows, cursor)
	}
	if got := runMeaning(t, e, "J2"); got != "done" || len(*bodies) != 3 {
		t.Fatalf("second job: %s, %d requests", got, len(*bodies))
	}
}

// The chunks of B.6 and the stored vectors of 2.4.
func TestSEC2_4_UnitVectors(t *testing.T) {
	a100, b := strings.Repeat("a", 99)+".", strings.Repeat("é", 1501)
	for text, want := range map[string][]string{
		"   \u00a0 ":                  nil,
		strings.Repeat("x", 19):       nil,
		" " + strings.Repeat("x", 20): {strings.Repeat("x", 20)},
		b:                             {b[:3000]},
		a100 + " \n \n\u3000\n" + strings.Repeat("c", 1398): {a100 + "\n\n" + strings.Repeat("c", 1398)},
		strings.Repeat(a100+" ", 20): {strings.TrimSuffix(strings.Repeat(a100+"\n\n", 14), "\n\n"),
			strings.TrimSuffix(strings.Repeat(a100+"\n\n", 6), "\n\n")},
	} {
		if got := recall.Chunks(text); !reflect.DeepEqual(got, want) {
			t.Errorf("chunks of %.20q: %d, want %d", text, len(got), len(want))
		}
	}

	e, index := meaningEnv(t, 1)
	meaningStub(t, nil)
	runMeaning(t, e, "J1")
	var blob []byte
	if err := index.QueryRow("SELECT vec FROM chunks").Scan(&blob); err != nil {
		t.Fatal(err)
	}
	if vec := decodeVec(blob); vec == nil || math.Abs(dot(vec, vec)-1) > 0.001 || vec[1] != 1 {
		t.Fatalf("stored vector of %d bytes", len(blob))
	}
}

func TestSEC9_4_BatchCall(t *testing.T) {
	e, index := meaningEnv(t, 2)
	bodies := meaningStub(t, func([]any) any { // one vector for two inputs
		return map[string]any{"embeddings": [][]float32{make([]float32, vecDims)}}
	})
	if got := runMeaning(t, e, "J1"); got != "failed" {
		t.Fatal(got)
	}
	text := "a message that is long enough to embed"
	want := []map[string]any{{"model": "bge-m3", "input": []any{text, text}, "keep_alive": "30m"}}
	if !reflect.DeepEqual(*bodies, want) {
		t.Fatalf("bodies: %v", *bodies)
	}
	var rows int
	if err := index.QueryRow("SELECT COUNT(*) FROM chunks").Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("%d chunks, %v", rows, err)
	}
}

// A subagent file has word search only. A message that has all its vectors is
// not sent again when a new one makes its file due.
func TestSEC9_1_MeaningOfMainFiles(t *testing.T) {
	e, index := meaningEnv(t, 1)
	bodies := meaningStub(t, nil)
	exec := func(query string) {
		t.Helper()
		if _, err := index.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO files (path, sid, chain, agent, off, size, mtime) VALUES ('sub', 's1', 's1', 'a1', 900, 900, 3)")
	exec("INSERT INTO msgs (path, line, role, text) VALUES ('sub', 1, 'user', 'a message of a subagent that is long enough')")
	runMeaning(t, e, "J1")
	exec("INSERT INTO msgs (path, line, role, text) VALUES ('f', 2, 'user', 'a new message that is long enough')")
	exec("UPDATE files SET off = 950 WHERE path = 'f'")
	runMeaning(t, e, "J2")
	var inputs []any
	for _, body := range *bodies {
		inputs = append(inputs, body["input"].([]any)...)
	}
	if want := []any{"a message that is long enough to embed", "a new message that is long enough"}; !reflect.DeepEqual(inputs, want) {
		t.Fatalf("inputs %q, want %q", inputs, want)
	}
}
