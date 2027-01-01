package cli

// The doctor checks of the live system (LLD G.1, 5.2, 7.6, 11.4, C16).

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
)

const probeTimeout = 15 * time.Second

// checkOllama says if the embed server answers. It only warns: without it the
// program works, with no meaning search.
func (a *app) checkOllama() check {
	url := strings.TrimRight(cmp.Or(os.Getenv("PA_EMBED_URL"), "http://localhost:11434"), "/")
	ctx, cancel := context.WithTimeout(context.Background(), a.seam("PA_EMBED_TIMEOUT_S", embedTimeout))
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/api/version", nil)
	if err != nil || !asciiHost(req.URL.Hostname()) {
		return newCheck("ollama", "warn", "no answer: embed_remote_refused")
	}
	// The transport of the embed calls: loopback only, no proxy, no redirect.
	resp, err := embedClient.Transport.RoundTrip(req)
	if err != nil {
		return newCheck("ollama", "warn", "no answer: "+embedReason(err))
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return newCheck("ollama", "warn", fmt.Sprintf("no answer: status %d", resp.StatusCode))
	}
	return newCheck("ollama", "ok", "answers")
}

// checkDistillerFlags is the `distiller_flags` check (C16). It also warns while
// the weekly limit of the usage alert (7.6) is not set.
func (a *app) checkDistillerFlags() check {
	status, details := "ok", []string{}
	loaded, gap, err := a.probeFlags()
	switch {
	case err != nil:
		status, details = "fail", append(details, "the flag probe did not run: "+err.Error())
	case loaded:
		status, details = "fail", append(details, "the distiller call loads the settings of the owner")
	case gap != "":
		status, details = "warn", append(details, "not proved: "+gap)
	}
	if !a.weeklyLimitSet() {
		if status == "ok" {
			status = "warn"
		}
		details = append(details, "weekly_limit_tokens is not set, so the usage alert is off")
	}
	return newCheck("distiller_flags", status, strings.Join(details, "; "))
}

func (a *app) weeklyLimitSet() bool {
	var c struct {
		Limit float64 `json:"weekly_limit_tokens"`
	}
	data, err := os.ReadFile(filepath.Join(a.home, "config.json"))
	return err == nil && json.Unmarshal(data, &c) == nil && c.Limit > 0
}

// flagProbe is a folder with a settings file that stands for the one of the
// owner: its hook makes the marker file when a program loads it.
type flagProbe struct{ dir, url string }

func (p flagProbe) marker() string { return filepath.Join(p.dir, "loaded") }

// probeFlags runs the model program two times with a planted settings file, and
// with an API address on this machine that refuses each request, so no run can
// cost money. loaded is true if the run with the flags of the design loaded the
// file. gap says why a run that did not load it proves nothing, or is "".
func (a *app) probeFlags() (loaded bool, gap string, err error) {
	dir, err := os.MkdirTemp(filepath.Join(a.home, "tmp"), "doctor-*")
	if err != nil {
		return false, "", err
	}
	defer os.RemoveAll(dir)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return false, "", err
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "pa doctor", http.StatusBadRequest)
	})}
	go server.Serve(listener)
	defer server.Close()
	p := flagProbe{dir: dir, url: "http://" + listener.Addr().String()}
	if err := p.plant(); err != nil {
		return false, "", err
	}

	i := slices.Index(modelArgs, "--setting-sources")
	without := slices.Concat(modelArgs[:i], modelArgs[i+2:])
	control, _, err := a.probeRun(p, without)
	if err != nil {
		return false, "", err
	}
	loaded, ended, err := a.probeRun(p, modelArgs)
	switch {
	case !control:
		gap = "the program ran no settings hook without --setting-sources"
	case !ended:
		gap = "the run with the flags did not start, or did not end by itself"
	}
	return loaded, gap, err
}

func (p flagProbe) plant() error {
	hook := map[string]any{"type": "command", "command": "touch '" + strings.ReplaceAll(p.marker(), "'", `'\''`) + "'"}
	data, err := json.Marshal(map[string]any{"hooks": map[string]any{
		"SessionStart": []any{map[string]any{"hooks": []any{hook}}}}})
	if err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(p.dir, "cfg"), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(p.dir, "cfg", "settings.json"), data, 0o600)
}

// probeRun runs the program once and says if it loaded the planted settings, and
// if it ended by itself and not by the time limit or a signal. The exit code does
// not count: the request is always refused. The environment is a new one, so no
// key, address or provider of the owner reaches the program.
func (a *app) probeRun(p flagProbe, args []string) (loaded, ended bool, err error) {
	if err := os.RemoveAll(p.marker()); err != nil {
		return false, false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), a.seam("PA_DOCTOR_TIMEOUT_S", probeTimeout))
	defer cancel()
	cmd := modelCommand(ctx, p.dir, "pa doctor\n", args)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + p.dir,
		"CLAUDE_CONFIG_DIR=" + filepath.Join(p.dir, "cfg"), "ANTHROPIC_BASE_URL=" + p.url,
		"ANTHROPIC_API_KEY=pa-doctor-no-key", "PA_DISTILLER=1"}
	_ = cmd.Run()
	_, err = os.Stat(p.marker())
	// With no state the program did not start: the `claude` check reports that.
	return err == nil, cmd.ProcessState != nil && cmd.ProcessState.Exited() && ctx.Err() == nil, nil
}

// oldCommands are the parts of the commands of the 0.25 entries (15.2 step 5 f).
var oldCommands = []string{"postcompact-inject.py", "precompact-handoff.py", "handoff-nudge.py",
	"auto-recall.py", "recall.py session-end"}

// hasOldEntry is true if settings.json holds a hook entry of 0.25.
func hasOldEntry() bool {
	root, _, _ := readHookSettings() // the hooks check reports an unreadable file
	hooks, _ := root["hooks"].(map[string]any)
	for _, v := range hooks {
		groups, _ := v.([]any)
		for _, g := range groups {
			group, _ := g.(map[string]any)
			list, _ := group["hooks"].([]any)
			for _, h := range list {
				handler, _ := h.(map[string]any)
				cmd, _ := handler["command"].(string)
				if slices.ContainsFunc(oldCommands, func(old string) bool { return strings.Contains(cmd, old) }) {
					return true
				}
			}
		}
	}
	return false
}

// switchFaults are the checks of the states of 5.2, only the ones that fail.
func (a *app) switchFaults() (faults []check) {
	var rec struct {
		State string `json:"state"`
	}
	data, err := os.ReadFile(filepath.Join(a.home, "install.json"))
	if err != nil || json.Unmarshal(data, &rec) != nil {
		return nil
	}
	fault := func(name, why, repair string) {
		faults = append(faults, newCheck(name, "fail", fmt.Sprintf("%s; run in a terminal: %s", why, repair)))
	}
	switch rec.State {
	case "switching":
		fault("switch_open", "the switch is not finished", "pa install --switch")
	case "live":
		if mode, err := config.Mode(a.home); err != nil || mode != "live" {
			fault("mode_mismatch", "the switch is done, but config.json is missing, damaged or in mode capture",
				"pa install --switch")
		}
		if hasOldEntry() {
			fault("old_entries", "two memory systems are active: settings.json holds a 0.25 entry",
				"pa uninstall, then pa install --capture, then pa install --switch")
		}
	}
	return faults
}
