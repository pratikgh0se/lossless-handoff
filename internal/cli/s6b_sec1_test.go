package cli

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A temp home and an embed stub that keeps the body of each request.
func embedStub(t *testing.T) (*app, *httptest.Server, *[]map[string]any) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"HOME": dir, "PA_HOME": filepath.Join(dir, "pa"),
		"PA_CLAUDE_HOME": filepath.Join(dir, "claude"), "PA_NO_LAUNCHD": "1", "PA_NO_SPAWN": "1", "PA_EMBED_MODEL": ""} {
		t.Setenv(k, v)
	}
	// Without config.json no call is made.
	home := filepath.Join(dir, "pa")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	bodies := new([]map[string]any)
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != "POST" || r.URL.Path != "/api/embed" {
			t.Errorf("request: %s %s %v", r.Method, r.URL.Path, err)
		}
		*bodies = append(*bodies, body)
		vec := make([]float32, vecDims)
		vec[0] = 2
		json.NewEncoder(w).Encode(map[string]any{"embeddings": [][]float32{vec}})
	}))
	t.Cleanup(stub.Close)
	log := func(ev string, fields map[string]any) { t.Log(ev, fields) }
	return &app{home: home, logEvent: log}, stub, bodies
}

func TestSEC9_4_AddressRule(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": true, "LOCALHOST": true, "127.0.0.1": true, "127.0.0.2": true, "::1": true,
		"": false, "embed.example.test": false, "localhost.example.test": false, "192.0.2.7": false,
		"0.0.0.0": false, "2130706433": false, "::": false, "::ffff:127.0.0.1": false,
	} {
		if got := loopbackHost(host); got != want {
			t.Errorf("loopbackHost(%q) = %v", host, got)
		}
	}

	a, stub, bodies := embedStub(t)
	_, port, err := net.SplitHostPort(stub.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	reason := func(url string) string {
		t.Setenv("PA_EMBED_URL", url)
		if _, err := a.requestVec("text"); err != nil {
			return embedReason(err)
		}
		return ""
	}
	// Refused before a lookup and a connection: the connect is never reached.
	connect := embedConnect
	t.Cleanup(func() { embedConnect = connect })
	embedConnect = func(context.Context, string, string) (net.Conn, error) {
		t.Error("a connect for an address that is not loopback")
		return nil, io.EOF
	}
	for _, url := range []string{"http://embed.example.test:11434", "http://127.0.0.1:" + port + "@embed.example.test/",
		"http://0.0.0.0:" + port, "http://2130706433:" + port, "localhost:" + port, "http://", "http://[::1",
		"ftp://embed.example.test", "http://\uff4cocalhost:" + port, "http://127\u30020\u30020\u30021:" + port} {
		if got := reason(url); got != "embed_remote_refused" {
			t.Errorf("%s: %q", url, got)
		}
	}
	// A localhost that resolves to another machine gets no connection.
	embedConnect = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return connect(ctx, network, "192.0.2.7:"+port)
	}
	if got := reason("http://localhost:" + port); got != "embed_remote_refused" {
		t.Errorf("remote localhost: %q", got)
	}
	// The other loopback forms reach the connect; nothing needs to listen there.
	embedConnect = connect
	for _, url := range []string{"http://[::1]:1", "http://127.0.0.2:1"} {
		t.Setenv("PA_EMBED_TIMEOUT_S", "1")
		if got := reason(url); got == "embed_remote_refused" || got == "" {
			t.Errorf("%s: %q", url, got)
		}
	}
	if len(*bodies) != 0 {
		t.Errorf("requests: %v", *bodies)
	}
}

// A redirect answer is a bad answer, also with a target that is no URL.
func TestSEC9_4_NoRedirect(t *testing.T) {
	a, _, _ := embedStub(t)
	for _, target := range []string{"/other", "http://embed.example.test/", "http://[::1"} {
		requests := 0
		stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests++
			w.Header().Set("Location", target)
			w.WriteHeader(http.StatusFound)
		}))
		t.Setenv("PA_EMBED_URL", stub.URL)
		_, err := a.requestVec("text")
		stub.Close()
		if err == nil || embedReason(err) != "embed_bad_answer" || requests != 1 {
			t.Errorf("%s: %v, %d requests", target, err, requests)
		}
	}
}

func TestSEC4_4_SaveKeepAlive(t *testing.T) {
	a, stub, bodies := embedStub(t)
	t.Setenv("PA_EMBED_URL", stub.URL+"/")
	vec := a.embed("task\nwhy", "c1")
	if len(vec) != vecDims || vec[0] != 1 {
		t.Fatalf("vector of length %d", len(vec))
	}
	want := []map[string]any{{"model": "bge-m3", "input": []any{"task\nwhy"}, "keep_alive": "30m"}}
	if !reflect.DeepEqual(*bodies, want) {
		t.Fatalf("bodies: %v", *bodies)
	}
}

// SEC9_4: the text of a save is masked before the call, as the job does.
func TestSEC9_4_SaveMasked(t *testing.T) {
	a, stub, bodies := embedStub(t)
	t.Setenv("PA_EMBED_URL", stub.URL)
	a.embed("the key is\n"+"gh"+"p_"+strings.Repeat("A1b2C3d4E5", 3), "c1")
	if len(*bodies) != 1 || !reflect.DeepEqual((*bodies)[0]["input"], []any{"the key is\n[REDACTED:github]"}) {
		t.Fatalf("bodies: %v", *bodies)
	}
}
