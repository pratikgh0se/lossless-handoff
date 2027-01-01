package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestR_pa_88_OpenForms(t *testing.T) {
	a, claude := guardSetup(t)
	dir := claude + "/projects/p"
	log := dir + "/s.jsonl"
	command := claude + "/commands/pa.md"
	for rule, commands := range map[string][]string{
		"store_path": {
			`cat "$PA_HOME"/stores/common.db`, `cat "${PA_HOME}"/config.json`, "cat '" + a.home + "'/stores/x.db",
			`cat $PA_HOME/"stores"/common.db`, "sqlite3 --db=$PA_HOME/stores/common.db", "x -f=" + a.home + "/pane.token",
			"DB=$PA_HOME/stores/common.db", `x --db="$PA_HOME"/stores/common.db`, `wc -c < "$PA_HOME"/stores/common.db`,
			`echo x > "$PA_HOME"/stores/common.db`, `x="$(sqlite3 "$PA_HOME"/stores/common.db .dump)"`,
		},
		"transcript_write": {
			"echo x >&" + log, "echo x &>" + log, "echo x &>>" + log, `echo x >& "$PA_CLAUDE_HOME"/projects/p/s.jsonl`,
			`echo "make 2>&1" >> "$PA_CLAUDE_HOME"/projects/p/s.jsonl`, `echo "make 2>&1" >& "$PA_CLAUDE_HOME"/projects/p/s.jsonl`, `sh -c "make 2>&1" | tee -a "$PA_CLAUDE_HOME"/projects/p/s.jsonl`,
			"dd if=/tmp/x of=" + log, `dd of="$PA_CLAUDE_HOME"/projects/p/s.jsonl`,
			"cp /tmp/x " + log, `cp /tmp/x "$PA_CLAUDE_HOME/projects/p/"`, "cp /tmp/x $PA_CLAUDE_HOME/projects",
			"cp -t " + dir + " /tmp/x", "cp --target-directory=" + dir + " /tmp/x", "install -m 600 /tmp/x " + log,
			"mv /tmp/x " + log, "mv " + log + " /tmp/x", "mv -t /tmp " + log, "/bin/mv -f '" + log + "' /tmp/",
			"cd /x && cp a " + log + " 2>/dev/null", "if true; then cp a " + log + "; fi", "A=b env mv " + log + " /tmp/x # old",
			"cp a \\\n " + log, "env -u A xargs -n 1 cp a " + log, `x="$(cp a ` + log + `)"`,
			"sed -i s/a/b/ " + log, "sed -i '' -e s/a/b/ " + log, "sed -i.bak s/a/b/ " + log, "sed --in-place s/a/b/ " + log,
			"sed -Ei 's/a|b/c/' \"$PA_CLAUDE_HOME\"/projects/p/s.jsonl",
		},
		"command_file": {
			"echo x >&" + command, `echo x &>"$PA_CLAUDE_HOME"/commands/pa.md`, "echo x &>> " + command,
			`grep "2>&1" a.sh > "$PA_CLAUDE_HOME"/commands/pa.md`,
		},
	} {
		for _, c := range commands {
			guardWant(t, a, "Bash", map[string]any{"command": c}, rule)
		}
	}
	// ~ and $HOME name a Claude folder under HOME.
	t.Setenv("PA_CLAUDE_HOME", filepath.Join(a.home, "..", "home", ".claude"))
	for _, c := range []string{"cp x ~/.claude/projects/p/s.jsonl", `mv "$HOME"/.claude/projects/p/s.jsonl /tmp/`} {
		guardWant(t, a, "Bash", map[string]any{"command": c}, "transcript_write")
	}
}

func TestR_pa_88_AllowedForms(t *testing.T) {
	a, claude := guardSetup(t)
	log := claude + "/projects/p/s.jsonl"
	for _, c := range []string{
		"make 2>&1", "echo x >&2", "make &>/dev/null", "cat " + log + " 2>&1", "grep x " + log, "jq . " + log, "sed -n 1p " + log,
		"sed s/a/b/ " + log, "cp " + log + " /tmp/x", "cp " + log + " /tmp/x 2>/dev/null", "cp -r $PA_CLAUDE_HOME/projects/p /tmp/",
		"cp -t /tmp " + log, "cp " + log + " /tmp/x # keep", "dd if=" + log + " of=/tmp/x", "grep -r mv " + claude + "/projects/p",
		`git commit -m "do not cp or mv transcripts"`, `echo "cp x and mv y"`, `echo "cp a ` + log + `"`, `git commit -m "copy a.db"`,
		`cat "/tmp/other"/stores/common.db`, "sqlite3 --db=/tmp/other/stores/common.db", "DB=/tmp/other/config.json",
		"cp /tmp/x " + claude + "/commands/pa.md", "mv /tmp/x " + claude + "/commands/pa.md", "dd of=" + claude + "/commands/pa.md",
		"sed -i s/a/b/ " + claude + "/commands/pa.md",
	} {
		guardWant(t, a, "Bash", map[string]any{"command": c}, "")
	}
}

func TestR_pa_88_WordsLinearTime(t *testing.T) {
	a, claude := guardSetup(t)
	g := guardPaths{home: a.home, claude: claude}
	for _, unit := range []string{`cp "a b" 'c'\d x; `, "cp ", `"cp`, `'\'"`, `\"`, "# cp '\n", "> ", "mv a=b ", "env -S ", `"$(cp `, "xargs -n 1 "} {
		command := strings.Repeat(unit, 2<<20/len(unit))
		start := time.Now()
		if rule := g.wordRule(command, nil); rule != "" {
			t.Errorf("%q: rule %q", unit, rule)
		}
		if d := time.Since(start); d > 5*time.Second { // a slow machine; more than linear time takes minutes
			t.Errorf("%q: %v for 2 MB", unit, d)
		}
	}
}
