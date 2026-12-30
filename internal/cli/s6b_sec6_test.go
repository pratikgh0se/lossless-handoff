package cli

// Step 6 of s6b-meaning-recall: pa recall answers by word when the meaning part
// is off (LLD 9.2, 9.4, J.4; contract S6B6).

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pratikgh0se/lossless-handoff/internal/recall"
)

// s6bPipe is a listener in memory: the embed stub needs no port.
type s6bPipe chan net.Conn

func (p s6bPipe) Accept() (net.Conn, error) {
	if c, ok := <-p; ok {
		return c, nil
	}
	return nil, net.ErrClosed
}
func (p s6bPipe) Close() error   { close(p); return nil }
func (p s6bPipe) Addr() net.Addr { return &net.TCPAddr{} }

// s6bService sends each embed connect to handler; with no handler the service is off.
func s6bService(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	connect := embedConnect
	t.Cleanup(func() {
		embedClient.Transport.(*http.Transport).CloseIdleConnections()
		embedConnect = connect
	})
	if handler == nil {
		embedConnect = func(context.Context, string, string) (net.Conn, error) { return nil, io.EOF }
		return
	}
	pipe := make(s6bPipe)
	server := &http.Server{Handler: handler}
	go server.Serve(pipe)
	t.Cleanup(func() { server.Close() })
	embedConnect = func(context.Context, string, string) (net.Conn, error) {
		near, far := net.Pipe()
		pipe <- far
		return near, nil
	}
}

// s6bRecall makes a project whose index has one message with a chunk and no meta
// row model, and gives the search of it and the log.
func s6bRecall(t *testing.T) (e *s6aEnv, index *sql.DB, search func(args ...string) string, log *string) {
	t.Helper()
	e = s6aSetup(t)
	log = captureEvents(e)
	for k, v := range map[string]string{"PA_EMBED_URL": "http://127.0.0.1:1", "PA_EMBED_MODEL": "",
		"PA_EMBED_TIMEOUT_S": "", "PA_TZ": "UTC"} {
		t.Setenv(k, v)
	}
	if err := os.MkdirAll(filepath.Dir(e.index), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := recall.Make(e.index); err != nil {
		t.Fatal(err)
	}
	index, err := sql.Open("sqlite", e.index)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { index.Close() })
	for _, query := range []string{
		"INSERT INTO files (path, sid, chain, off, size, mtime) VALUES ('f', 's1', 's1', 1, 1, 1)",
		"INSERT INTO msgs (id, path, line, uuid, ts, role, text) VALUES (1, 'f', 1, 'u1', '2026-12-02T10:00:00Z', 'user', 'the harbour crane is old')",
		"INSERT INTO msgs_fts (rowid, text) VALUES (1, 'the harbour crane is old')",
	} {
		if _, err := index.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := index.Exec("INSERT INTO chunks (msg_id, chunk, vec) VALUES (1, 0, ?)", encodeVec(s6bAxis(1, 0))); err != nil {
		t.Fatal(err)
	}
	search = func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		e.a.stdout = &out
		if err := e.a.recall(append([]string{"crane", "--project", "PP"}, args...)); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	return e, index, search, log
}

const s6bHit = "s1:1 2026-12-02 10:00 user [word]: "

// wordOnly fails when out is not the word-only line with reason and then the
// lines of the word search.
func wordOnly(t *testing.T, out, reason, word string) {
	t.Helper()
	_, lines, _ := strings.Cut(word, "\n")
	if want := "mode: word only (meaning off: " + reason + ")\n" + lines; out != want {
		t.Errorf("%s: out %q, want %q", reason, out, want)
	}
}

func TestSEC9_4_FailedCallWordOnly(t *testing.T) {
	for reason, handler := range map[string]http.HandlerFunc{
		"embed_unreachable": nil,
		"embed_bad_answer":  func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) },
		"embed_timeout": func(_ http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body) // the server sees the close only after the body
			<-r.Context().Done()
		},
	} {
		t.Run(reason, func(t *testing.T) {
			_, _, search, log := s6bRecall(t)
			calls := 0
			if handler != nil {
				s6bService(t, func(w http.ResponseWriter, r *http.Request) { calls++; handler(w, r) })
			} else {
				s6bService(t, nil)
			}
			if reason == "embed_timeout" {
				t.Setenv("PA_EMBED_TIMEOUT_S", "1")
			}
			word := search("--mode", "word")
			if !strings.Contains(word, s6bHit) {
				t.Fatalf("word %q", word)
			}
			for _, mode := range []string{"hybrid", "meaning"} {
				*log, calls = "", 0
				wordOnly(t, search("quay", "--mode", mode), reason, search("quay", "--mode", "word"))
				if *log != "embed_fail map[reason:"+reason+"]\n" || handler != nil && calls != 1 {
					t.Errorf("%s: log %q, calls %d", mode, *log, calls)
				}
			}
		})
	}
}

// The reasons with no call. An index with no meta row model is not a changed model.
func TestSEC9_2_ReasonWords(t *testing.T) {
	e, index, search, log := s6bRecall(t)
	s6bService(t, nil)
	word := search("--mode", "word")
	wordOnly(t, word, "mode_word", word)
	wordOnly(t, search(), "embed_unreachable", word) // no meta row: the call is made

	*log = ""
	t.Setenv("PA_EMBED_URL", "http://embed.example.test:11434")
	wordOnly(t, search(), "embed_remote_refused", word)
	if *log != "embed_fail map[reason:embed_remote_refused]\n" {
		t.Errorf("log %q", *log)
	}

	*log = ""
	if _, err := index.Exec("INSERT INTO meta (k, v) VALUES ('model', 'old-model')"); err != nil {
		t.Fatal(err)
	}
	wordOnly(t, search(), "model_changed", word)
	if _, err := index.Exec("DELETE FROM chunks"); err != nil {
		t.Fatal(err)
	}
	wordOnly(t, search(), "no_vectors", word)
	if err := os.WriteFile(filepath.Join(e.a.home, "config.json"), []byte(`{"meaning_search": false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	wordOnly(t, search(), "config_off", word)
	if *log != "" {
		t.Errorf("log %q", *log)
	}
}
