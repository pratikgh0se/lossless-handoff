package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

var s9Now = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

// s9Env sets temp folders for one run and returns PA_HOME and PA_CLAUDE_HOME.
func s9Env(t *testing.T) (home, claude string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, claude = filepath.Join(dir, "pa"), filepath.Join(dir, "claude")
	stub := filepath.Join(dir, "claude-stub")
	for k, v := range map[string]string{"HOME": dir, "PA_HOME": home, "PA_CLAUDE_HOME": claude, "PA_CLAUDE_BIN": stub,
		"PA_NO_LAUNCHD": "1", "PA_NO_SPAWN": "1", "PA_EMBED_URL": "http://127.0.0.1:9",
		"PA_NOW": "2026-12-02T10:00:00Z", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1"} {
		t.Setenv(k, v)
	}
	for _, d := range []string{filepath.Join(home, "migrate"), claude} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s9Write(t, filepath.Join(home, "migrate", "run.json"), `{"runs":[{}]}`)
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho 2.1.400\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return home, claude
}

// s9Chat writes a chat file that changed `idle` before s9Now.
func s9Chat(t *testing.T, claude, name string, idle time.Duration, records ...map[string]any) string {
	t.Helper()
	path := filepath.Join(claude, "projects", "slug", name+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, r := range records {
		line, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		text.Write(append(line, '\n'))
	}
	s9Write(t, path, text.String())
	if err := os.Chtimes(path, s9Now.Add(-idle), s9Now.Add(-idle)); err != nil {
		t.Fatal(err)
	}
	return path
}

func s9Said(entrypoint, words string) map[string]any {
	return map[string]any{"type": "user", "entrypoint": entrypoint, "cwd": "/nowhere/shop",
		"origin": map[string]any{"kind": "human"}, "message": map[string]any{"content": words}}
}

func s9Titled(title string) map[string]any {
	return map[string]any{"type": "ai-title", "aiTitle": title}
}

// s9Lists runs the restart list in process and gives its 2 parts by sid.
func s9Lists(t *testing.T, home string) (recent, older map[string]map[string]any, order []string) {
	t.Helper()
	a := &app{home: home, now: s9Now}
	r, o, err := a.captureRestartList(installReason)
	if err != nil {
		t.Fatal(err)
	}
	recent, older = map[string]map[string]any{}, map[string]map[string]any{}
	for _, e := range r {
		recent[e["sid"].(string)] = e
		order = append(order, e["sid"].(string))
	}
	for _, e := range o {
		older[e["sid"].(string)] = e
	}
	return recent, older, order
}

// s9Store makes the common file and runs the statements on it.
func s9Store(t *testing.T, home string, statements ...string) {
	t.Helper()
	var out bytes.Buffer
	if code := Run([]string{"list", "--project", "ALL"}, &out, &out); code != exitOK {
		t.Fatalf("list: %d %s", code, &out)
	}
	db, err := store.OpenWrite(store.Path(home, "common"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range statements {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func TestR_pa_138_WhichChatsAndWhichPart(t *testing.T) {
	home, claude := s9Env(t)
	s9Store(t, home)
	day := 24 * time.Hour
	s9Chat(t, claude, "new", time.Minute, s9Said("cli", "hi"), s9Titled("Fix the cart"))
	s9Chat(t, claude, "day", day, s9Said("claude-desktop", "hi"))
	s9Chat(t, claude, "old", day+time.Second, s9Said("cli", "hi"))
	s9Chat(t, claude, "month", 30*day, s9Said("cli", "hi"))
	s9Chat(t, claude, "gone", 30*day+time.Second, s9Said("cli", "hi"))
	s9Chat(t, claude, "headless", time.Minute, map[string]any{"type": "user", "entrypoint": "sdk-cli",
		"message": map[string]any{"content": "do it"}})
	s9Chat(t, claude, "agentrun", time.Minute, map[string]any{"type": "user", "entrypoint": "claude-desktop",
		"message": map[string]any{"content": "do it"}})
	s9Chat(t, claude, "distiller", time.Minute, s9Said("cli", "PA-DISTILLER v1"))
	s9Chat(t, claude, "new/subagents/agent-x", time.Minute, s9Said("cli", "hi"))

	recent, older, order := s9Lists(t, home)
	if !slices.Equal(order, []string{"new", "day"}) || len(older) != 2 || older["old"] == nil || older["month"] == nil {
		t.Fatalf("recent %v, older %v", order, older)
	}
	got := recent["new"]
	if got["title"] != "Fix the cart" || got["project"] != "shop" || got["idle_minutes"] != 1 || got["reason"] != installReason {
		t.Fatalf("new: %v", got)
	}
}

func TestR_pa_138_TheStoreDecides(t *testing.T) {
	home, claude := s9Env(t)
	ended := s9Chat(t, claude, "ended", time.Minute, s9Said("cli", "hi"))
	off := s9Chat(t, claude, "off", time.Minute, s9Said("cli", "hi"))
	on := s9Chat(t, claude, "on", time.Minute)
	session := `INSERT INTO sessions (sid, chain, transcript, cwd, started_at, ended_at, interactive) VALUES `
	s9Store(t, home, `INSERT INTO chains (chain, created_at) VALUES ('c', 'now')`,
		`INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES (2, '/r', 'RR', 'Web shop', 'k', 'now')`,
		`INSERT INTO chat_projects (chain, project_id, role, source, created_at) VALUES ('c', 2, 'primary', 's', 'now')`,
		session+`('ended', 'c', '`+ended+`', '/x', 'now', 'now', 1)`,
		session+`('off', 'c', '`+off+`', '/x', 'now', NULL, 0)`,
		session+`('on', 'c', '`+on+`', '/x', 'now', NULL, 1)`)

	recent, older, order := s9Lists(t, home)
	if !slices.Equal(order, []string{"on"}) || len(older) != 0 || recent["on"]["project"] != "Web shop" {
		t.Fatalf("recent %v, older %v", recent, older)
	}
}

func TestR_pa_138_TextIsMaskedAndPrintable(t *testing.T) {
	home, claude := s9Env(t)
	s9Store(t, home)
	token := "ghp_" + strings.Repeat("a1B2", 9)
	words := s9Said("cli", "use "+token+" now\x1b[31m\u009b\u202e and then do a lot of other work in the shop")
	words["cwd"] = "/nowhere/sh\x07op"
	chat := s9Chat(t, claude, "words", time.Minute, words)
	s9Chat(t, claude, "title", time.Minute, s9Said("cli", "hi"), s9Titled("key "+token+"\n\x1b]0;x\u0085"))
	before, err := os.ReadFile(chat)
	if err != nil {
		t.Fatal(err)
	}

	recent, _, _ := s9Lists(t, home)
	for sid, e := range recent {
		for key, v := range e {
			s, ok := v.(string)
			if ok && (strings.Contains(s, "a1B2") || strings.IndexFunc(s, func(r rune) bool {
				return r < 0x20 || r >= 0x7f && r <= 0x9f || r == 0x202e
			}) >= 0) {
				t.Errorf("%s %s: %q", sid, key, s)
			}
		}
	}
	got := recent["words"]["title"].(string)
	if len(got) > 60 || !strings.HasPrefix(got, "use [REDACTED:") || recent["words"]["project"] != "sh op" {
		t.Fatalf("words: %q %v", got, recent["words"])
	}
	if after, err := os.ReadFile(chat); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("chat file changed: %v", err)
	}
}

// s9Binary builds pa: an install runs only from a binary of that name.
func s9Binary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "pa")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", bin, "../../cmd/pa").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	return bin
}

func s9Pa(t *testing.T, bin string, args ...string) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	var got map[string]any
	if err != nil || json.Unmarshal(out, &got) != nil {
		t.Fatalf("pa %v: %v %s", args, err, out)
	}
	return got
}

func TestR_pa_138_NoControlCharacterHidesASecret(t *testing.T) {
	for _, sign := range []string{"\u200b", "\u0085", "\ufeff"} {
		for _, text := range []string{"password" + sign + "is" + sign + "hunter2horse", "password is hunter2" + sign + "horse"} {
			if got := shownText(text); strings.Contains(got, "hunter2") {
				t.Errorf("%q: %q", text, got)
			}
		}
	}
}

func TestR_pa_34_InstallSetsTheModeAndUninstallWorks(t *testing.T) {
	bin := s9Binary(t) // before the fixture changes HOME, which the go command reads
	home, claude := s9Env(t)
	s9Chat(t, claude, "new", time.Minute, s9Said("cli", "hi"))
	s9Chat(t, claude, "old", 48*time.Hour, s9Said("cli", "hi"))
	config := filepath.Join(home, "config.json")
	s9Write(t, config, `{"mode":"live"}`)

	got := s9Pa(t, bin, "install", "--capture", "--dry-run")
	if s9Config(t, home)["mode"] != "live" {
		t.Fatalf("dry run wrote the mode: %v", got)
	}
	for _, run := range []string{"first", "with the hooks there"} {
		s9Write(t, config, `{"mode":"live"}`)
		got = s9Pa(t, bin, "install", "--capture")
		recent, _ := got["restart_list"].([]any)
		older, _ := got["may still be open"].([]any)
		if s9Config(t, home)["mode"] != "capture" || len(recent) != 1 || len(older) != 1 {
			t.Fatalf("%s: %v", run, got)
		}
	}

	s9Write(t, filepath.Join(home, "stores", "common.db"), "not a database, and long enough to be read as a damaged header")
	if got = s9Pa(t, bin, "uninstall"); got["status"] != "applied" {
		t.Fatalf("uninstall: %v", got)
	}
}

func TestR_pa_34_InstallOverADamagedConfig(t *testing.T) {
	bin := s9Binary(t)
	for name, text := range map[string]string{"cut short": `{"mode":"live"`, "empty": "", "a list": "[]"} {
		t.Run(name, func(t *testing.T) {
			home, claude := s9Env(t)
			s9Chat(t, claude, "new", time.Minute, s9Said("cli", "hi"))
			s9Write(t, filepath.Join(home, "config.json"), text)
			got := s9Pa(t, bin, "install", "--capture")
			if recent, _ := got["restart_list"].([]any); got["status"] != "applied" || len(recent) != 1 ||
				s9Config(t, home)["mode"] != "capture" {
				t.Fatalf("%v", got)
			}
		})
	}
}

func TestR_pa_137_RefusedWhenLive(t *testing.T) {
	for name, args := range map[string][]string{"live": nil, "switching": nil, "live dry": {"--dry-run"}} {
		t.Run(name, func(t *testing.T) {
			home, claude := s9Env(t)
			state, _, _ := strings.Cut(name, " ")
			record := `{"state":"` + state + `"}`
			s9Write(t, filepath.Join(home, "install.json"), record)
			s9Write(t, filepath.Join(home, "config.json"), `{"mode":"live"}`)
			var out, errOut bytes.Buffer
			code := Run(append([]string{"install", "--capture"}, args...), &out, &errOut)
			if code != exitRefused || !strings.Contains(out.String(), `"already_live"`) {
				t.Fatalf("exit %d: %s %s", code, &out, &errOut)
			}
			s9Unchanged(t, home, claude, record)
		})
	}
}

// A record that cannot be read may be a live one.
func TestR_pa_137_DamagedRecordChangesNothing(t *testing.T) {
	home, claude := s9Env(t)
	s9Write(t, filepath.Join(home, "install.json"), `{"state":"li`)
	s9Write(t, filepath.Join(home, "config.json"), `{"mode":"live"}`)
	var out bytes.Buffer
	if code := Run([]string{"install", "--capture"}, &out, &out); code != exitInternal {
		t.Fatalf("exit %d: %s", code, &out)
	}
	s9Unchanged(t, home, claude, `{"state":"li`)
}

func s9Unchanged(t *testing.T, home, claude, record string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "install.json"))
	if err != nil || string(data) != record || s9Config(t, home)["mode"] != "live" {
		t.Fatalf("record %q: %v", data, err)
	}
	if entries, err := os.ReadDir(claude); err != nil || len(entries) != 0 {
		t.Fatalf("claude folder: %v %v", entries, err)
	}
}
