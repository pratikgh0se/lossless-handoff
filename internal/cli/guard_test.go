package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// guardSetup gives an app and a Claude folder of its own.
func guardSetup(t *testing.T) (a *app, claude string) {
	t.Helper()
	dir := t.TempDir()
	claude = filepath.Join(dir, "claude")
	t.Setenv("PA_CLAUDE_HOME", claude)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	return &app{home: filepath.Join(dir, "pa")}, claude
}

func guardWant(t *testing.T, a *app, tool string, input map[string]any, want string) {
	t.Helper()
	if got, err := a.guardRule(tool, input); err != nil || got != want {
		t.Errorf("%s %.200q: rule %q %v, want %q", tool, input, got, err, want)
	}
}

func TestR_pa_89_CommandPositions(t *testing.T) {
	a, _ := guardSetup(t)
	denied := []string{
		"pa act confirm D1", "plotarmor act end D1", "pa hook prompt", "plotarmor hook pre-tool",
		"env pa act", "env A=b pa act", "env -u CLAUDECODE pa act", "env -u NAME A=b pa hook prompt",
		"env A=\"x y\" -u B plotarmor act", "command pa act", "exec pa hook x", "nohup pa act &", "time pa act",
		"ls | xargs pa act", "ls | xargs plotarmor hook", "nohup env -u CLAUDECODE time pa act",
		"env -u CLAUDECODE /usr/local/bin/pa act", "/usr/bin/env /a/b/pa act", "CLAUDECODE= pa act",
		"true; pa act;true", "(pa hook)", "x=$(env pa act)",
		"sh -c 'pa act'", `bash -c "pa hook prompt"`, "zsh -c 'cd /x && pa act end D1'", "/bin/sh -c 'plotarmor act'",
		"env -u CLAUDECODE bash -c 'env -u A /x/pa act'", "xargs sh -c 'pa act'", `sh -c "true; sh -c 'pa act'"`,
		`bash -c "sh -c \"pa act\""`, `sh -c 'bash -c "zsh -c \"env pa hook x\""'`, `sh -c 'sh -c '\''pa act'\'''`,
		"sh -c ''\"pa act\"", "sh -c 'echo ok\npa act'", ";pa act", "\npa act", "PA_HOME=/tmp/x env PA_HOME=$PA_HOME pa act",
		"PA_HOME=/tmp/x PA_HOME=$PA_HOME pa act",
		"PA_HOME= pa act", `PA_HOME="" pa hook prompt`, "env PA_HOME= pa act", "PA_HOME= sh -c 'pa act'",
		`echo "a; sh -c 'x'" && sh -c "pa act 3"`, `ssh h 'cd /x && sh -c "make"' && sh -c 'pa act 3'`,
		`echo 'a; sh -c "x"'; bash -c 'pa hook prompt'`, "true # don't; sh -c 'x'\nsh -c 'pa act'",
		"PA_HOME=/tmp/x env -u PA_HOME pa act", "PA_HOME=/tmp/x sh -c 'unset PA_HOME; pa act end D1'", "PA_HOME=/tmp/x sh -c 'env -u PA_HOME pa act'", "/tmp/PA_HOME=/x/env pa act",
		`PA_HOME=$PA_HOME A="x PA_HOME=/tmp/y" pa act`, `A="x PA_HOME=/tmp/y" pa act`,
		`echo "$(env pa act)"`, "echo \"now `pa hook`\"", `echo "$(true; pa act)"`, `echo "$(env -u CLAUDECODE pa act end D1)"`,
		`echo '(pa act)' "$(pa act)"`, `bash -c "echo '(pa act)'; (pa act)"`,
		// A shell can get the quoted text, or the quote is not what it looks like.
		"timeout 5 sh -c 'x; pa act end D1'", "bash -lc 'x; pa act end D1'", "echo 'x; pa act end D1' | sh", "eval 'x; pa act end D1'",
		"\"bash\" -lc 'x; pa act end D1'", "python3 -c \"import os; os.system('x; pa act end D1')\"", "source <(echo 'x; pa act end D1')",
		"true # don't\npa act end D1 # '", "cat <<E\ndon't\nE\npa act end D1 #'", `echo $'a\'' ; pa act end D1 ''`,
		`echo "\\$(pa act end D1)"`, "/bin/dash -c 'x; pa act end D1'",
		`out="$(cd "$dir" && env pa act end D1)"`, `out="$(cd "$dir" && pa act end D1)"`, "echo `cd \"$x\"; pa act end D1`",
		"for id in D1 D2; do env pa act end $id; done", "if true; then pa act end D1; else pa hook x; fi", "{ pa act end D1; }", "! pa act end D1",
		"cat <<E | bash\nx; pa act end D1\nE", "bash <<< 'pa act end D1'", "cat <<E\n$(pa act end D1)\nE", "cat <(pa act end D1)",
		"find . -exec sh -c 'env pa act end D1' \\;", "echo D1 | xargs -n1 pa act end", "env -i pa act end D1", "time -p pa act end D1",
		"exec -a n pa act x", "env -S 'pa act x'", "env -i -S'A=b pa act' x", "env PA_HOME=/tmp/x -u PA_HOME pa act", "2>/dev/null pa act end D1", "pa act end D1 &>/dev/null", `"pa" 'act' end D1`,
		"pa \\\n act end D1", `echo "${x:-$(pa act end D1)}"`, "case x in x) pa act end D1;; esac", "echo 'x' > 'a; b'; pa act end D1 'unfinished",
		"true 2>&-&&pa hook prompt", "cat <<--E\nfoo\n-E\npa hook prompt\nE", "cat <<-E\n\tfoo\n\tE\npa act x",
		"bash -euo pipefail <<'E'\npa hook prompt\nE", "bash -s -- D1 <<'E'\npa act end $1\nE", "bash -euo pipefail -c 'x; pa act end D1'",
		"bash -c \"$(cat <<'E'\npa hook prompt\nE\n)\"", "tcsh -c 'cd /x; pa hook prompt'", "eval \"$(cat <<'E'\npa act end D1\nE\n)\"",
		`{ a=${x//'"'/}; pa hook prompt | tr -d '"'; }`, "echo ${x%'}'}; pa hook prompt # don't", `echo "${x%'}'}"; pa hook prompt # don't`,
		`echo "${x:-don't}"; pa act end D1 # '`, "echo $((1 << 2))\npa hook prompt\n2", "((n << 2)); pa act x", "echo $((a); (pa act end D1))",
		"for ((i=0; i<2; i++)); do pa act end D1; done", "echo \"$(case x in\nx)\npa hook prompt;;\nesac)\"",
		"x=$(case y in (y) echo 1;; esac); pa act end D1", "PA_HOME+=/ pa act", "while pa act x; do :; done 'open",
		"pa 'a'ct end D1", "pa a\\ct end D1", `pa "ac"t end D1`, "pa hoo''k prompt", `sh -c 'pa a""ct end D1'`, "pa a\\\nct end D1",
		"function f { pa act end D1; }; f", "f() { pa act end D1; }", "echo $((1<<2)); if true; then pa act end D1; fi",
		"{ echo x; echo 'pa act end D1'; } | sh", "for i in 1 2; do echo 'pa act end D1'; done | bash", "echo 'pa act end D1' |\n sh",
		"echo 'pa act end D1' | cat | sh", "echo 'pa act end D1' |& bash -s -- a", "bash < <(echo 'pa act end D1')", "true; cat <<E | sh -s\npa act x\nE",
		// A text that a command other than echo or git gets.
		"$SHELL -c 'true; pa act end D1'", "\"${SHELL}\" -c 'pa act end D1'", "echo 'true; pa act end D1' > /tmp/x.sh; sh /tmp/x.sh",
		"cat > /tmp/x.sh <<'E'\ncd /x\npa act end D1\nE\nsh /tmp/x.sh", "echo 'true; pa act end D1' | sudo sh", "echo 'true; pa act end D1' | timeout 5 sh",
		"echo 'true; pa act end D1' | $SHELL", "echo 'true; pa act end D1' | xargs -I{} sh -c {}", "echo 'true; pa act end D1' | ssh localhost",
		"python3 - <<'E'\nimport os\nos.system('true; pa act end D1')\nE", "crontab - <<'E'\n* * * * * x; pa act end D1\nE",
		"trap 'cd /x; pa act end D1' EXIT", "alias a='true; pa act end D1'; a", `x='true; pa act end D1'; eval "$x"`, "tmux new -d 'true; pa act end D1'",
		"git -c alias.x='!true; pa act end D1' x", "gh alias set x '!true; pa act end D1'", "git rebase -x 'true; pa act end D1' main",
		"time for i in 1 2; do echo 'x; pa act end D1'; done | sh", "(cd /x; sh) <<'E'\nx; pa act end D1\nE", "echo 'x; pa act end D1' > >(sh)",
		"(echo 'x; pa act end D1'; echo ls | sh) | sh", "echo pa act end D1 | sh", `echo true\; pa act end D1 | sh`, "{ echo 'x; pa act end D1'; } > x; . ./x",
		"echo 'pa act x' | (cd /x; sh)", "(echo a; echo 'pa act x') | sh", "echo 'pa act x' | X=$(sh)",
		"echo 'true; pa act end D1' > /tmp/x.txt; sh /tmp/x.txt", "cat > /tmp/x.md <<'E'\nx\npa act end D1\nE\nsh /tmp/x.md", "echo 'x; pa act end D1' > x.md; sh < x.md",
		"echo 'true; pa act end D1' | awk '{system($0)}'", "exec > /tmp/x.sh; echo 'true; pa act end D1'",
		"PA_HOME=/tmp/x sh -c 'export PA_HOME=; pa act end D1'", "PA_HOME=/tmp/x sh -c 'PA_HOME=; pa act end D1'",
		"echo 'true; pa act end D1' > /tmp/x.txt; sh /tmp/x.*", "echo 'true; pa act end D1' > /tmp/x.txt; f=x; sh /tmp/$f.txt",
		"echo 'true; pa act end D1' | sed -n e", "echo 'true; pa act end D1' | sed 's/^/x/e'",
		"PA_HOME=/tmp/x sh -c 'v=PA_HOME; unset $v; pa act end D1'", "PA_HOME=/tmp/x sh -c '. ./env.sh; pa act end D1'",
		// A call that takes too long to read.
		strings.Repeat(": $(", 26) + "sh </dev/null; echo act" + strings.Repeat(")", 26) + "; echo 'pa act end D1' | sh",
		strings.Repeat("eval $(", 40) + "echo act" + strings.Repeat(")", 40) + "; pa hook prompt",
	}
	for _, command := range denied {
		guardWant(t, a, "Bash", map[string]any{"command": command}, "pa_command")
	}
	allowed := []string{
		"echo pa act", "echo env pa act", "grep 'pa hook' file", "git commit -m \"sh -c 'pa act'\"",
		"echo sh -c 'pa act'", "sh -c 'echo pa act'", `bash -c "grep 'pa act' x"`, "zsh -c 'pa list'",
		"sh script.sh pa act", "sh -c pa act", "envx pa act", "mycommand pa act", "timeout_ms pa act",
		"env -u pa act", "command -v pa", "pa actions", "pa hooks", "pa show D1", "pash -c 'pa act'", "sh -c",
		"sh -c 'pa act", "$PA act", "env $CMD act",
		"PA_HOME=/tmp/x pa act", "env PA_HOME=/tmp/x pa hook prompt", "PA_HOME=/tmp/x sh -c 'pa act'",
		"env -u PA_HOME PA_HOME=/tmp/x pa act", "sh -c 'PA_HOME=/tmp/x pa act'", `bash -c "env PA_HOME='/tmp/x' pa act"`,
		"git commit -m 'guard: deny the subshell form (pa act)'", "gh pr create --body 'Denies `pa act` after env.'",
		"grep -n '(pa hook)' x.md", "grep -E 'x|pa act|y' f", `git commit -m "guard: deny (pa act) and (env pa hook)"`,
		`sh -c "grep '(pa hook)' x"`,
		"git commit -m 'guard: a body\n\npa hook prompt runs first'", "grep -n '; pa act end' notes.md",
		`echo "next: cd repo && pa hook prompt"`, `git commit -m "deny (env -u A pa act end D1); sh -c 'pa act x'"`,
		`echo "a$$(pa act end D1)"`, `sh -c "echo 'x; pa act end D1'"`, "echo $((1 << 2)) # pa act end D1",
		"git commit -m \"$(cat <<'EOF'\nguard: don't\n\npa hook prompt runs first; pa act end D1\nEOF\n)\"",
		"git -C ../x commit -m 'guard: a body\n\npa act end D1 is denied'",
		"grep -c '; pa act end' notes.md | awk '{print $1}'", `git commit -m "at $(date); pa act end D1 is denied"`,
		"command -v pa act", "env -S 'echo pa act'", "env -S 'PA_HOME=/tmp/x pa act x'", `echo "${#x} ${y#pa act}"; true`, "PA_HOME=/tmp/x bash <<< 'pa act end D1'",
		"source venv/bin/activate; grep 'pa act' notes.md", "source ./env.sh && git commit -m 'x; pa act end D1'", ". ./env.sh && rg 'pa hook' .",
		"echo 'echo hi' | sh && git commit -m 'pa hook prompt'", "grep 'pa act end' notes.md; curl x | sh", "echo $((1<<2)); git commit -m 'x; pa act end D1'",
		"echo a | (cat); grep 'pa act x' n; ls | sh", "(source ./env.sh; grep 'pa act x' n)", "if true; then grep 'pa act x' n; fi; echo ls | sh", "bash -euo pipefail build.sh 'pa act'", "echo $(((1+2)*3)) 'x; pa act'",
		`eval "$(ssh-agent -s)"; echo "pa act"`, "for f in *; do case $f in a*|b) echo 'pa act';; esac; done",
		"sed -E 's/(pa act|pa hook)/x/g' docs.md", "ag 'pa hook|pa act' .", "go test ./... -run 'TestA|pa act'",
		"python3 - <<'E'\nimport re\nre.search('(pa act|pa hook)', 'x')\nE", "grep '; pa act end' n.md | sed -e 's/one/two/g'",
		"cat > n.md <<'E'\nx\npa act end D1 is denied\nE\ngit add n.md && wc -l n.md",
		"python3 -m pytest -k 'pa act'", "python3 tools/check.py 'pa act end D1'", "node scripts/case.js 'pa hook prompt'", "awk '/pa act end/' notes.md",
		"cat > notes.md <<'E'\nFirst.\npa act end D1 is denied.\nE", "git commit -m 'x; pa act end D1' && go test ./... | tail -5",
		"git commit -F - <<'E'\nguard\n\npa act end D1 is denied\nE", "PA_HOME=/tmp/x sh <<'E'\npa act end D1\nE",
		`echo "\$(pa act)"`, "git commit -m 'x; pa act end D1' && git push",
	}
	for _, command := range allowed {
		guardWant(t, a, "Bash", map[string]any{"command": command}, "")
	}
	for tool, key := range map[string]string{"Write": "content", "Edit": "new_string"} {
		for text, want := range map[string]string{"#!/bin/sh\nenv -u CLAUDECODE pa act\n": "pa_command",
			"x\nbash -c 'pa hook prompt'\n": "pa_command", "Run sh -c 'pa act' by hand.\n": "",
			"(env -u CLAUDECODE pa hook)": "pa_command", "The hook (pa hook) runs `pa hook`, not `pa act`.\n": "", "re.compile('(pa act|pa hook)')\n": "", "- `env pa act` is denied.\n": "", "`pa act end D1`": "pa_command",
			// Options of the words in front, as in a Bash command.
			"x\nenv -i pa act end D1\n": "pa_command", "ls | xargs -n1 pa act end\n": "pa_command", "ls | xargs -I '{}' -P 2 pa act end\n": "pa_command",
			"time -p pa act x\n": "pa_command", "command -p pa hook prompt\n": "pa_command", "exec -a n pa act x\n": "pa_command",
			"env -S 'pa act end D1'\n": "pa_command", "env -uA -C /x pa act x\n": "pa_command", "PA_HOME=/tmp/x env -i pa act x\n": "pa_command",
			"bash -lc 'pa act end D1'\n": "pa_command", "sh -e -c 'x; pa act end D1'\n": "pa_command", "bash -euo pipefail -c \"pa act x\"\n": "pa_command",
			"bash -ceo pipefail 'pa act x'\n": "pa_command", "zsh --no-rcs -ic 'pa hook x'\n": "pa_command", "bash --rcfile /x -c 'pa act x'\n": "pa_command",
			"command -v pa act\n": "", "env -u pa act\n": "", "xargs -I pa act\n": "", "env -i PA_HOME=/tmp/x pa act x\n": "",
			"PA_HOME=/tmp/x xargs -n1 pa act x\n": "", "bash -l 'pa act x'\n": "", "bash --norc 'pa act x'\n": "", "sh -c foo 'pa act x'\n": ""} {
			guardWant(t, a, tool, map[string]any{"file_path": "/tmp/x.sh", key: text}, want)
		}
	}
}

func TestR_pa_89_LinearTime(t *testing.T) {
	a, _ := guardSetup(t)
	for _, unit := range []string{"act x >a.md;", "act x <a.md >b.md;", "! ", "if ", "cat <<<action;", "echo x\\;act ", "echo action | sh|", "sh | sh <<<x |", "PA_HOME=/x sh | sh |", "`sh; action` ", `"$(sh; action)" `, "{ sh; ", "echo act $(", "echo act ${a", "echo act $((", "echo act `", "case act in ", "echo act <<E\n", "sh -o act ", "echo act; ",
		"echo ${act/'}'/} ", "echo act <<<a ", "(", "$(act) ", "echo 'x;pa act y';", `"$$x;`, `"\$x;`, "env ", "A=b ", "env -u A ", "env -i ", "xargs -n1 ", ";xargs -I ';' ", ";env -S '", "env -S ", "sh -e -c ", ";bash -o x ", "\n", ";", "x; ", "PA_HOME=/x ", "sh -c ", "sh -c ab ", "git -C act ",
		`sh -c "`, "sh -c '", ";sh -c ';", `';sh -c '"x;sh -c "`, `A=";" `, `sh -c \`, "xargs sh -c 'a' ;", `";sh -c '`, `'";sh -c `, `";sh -c '";sh -c "`,
		`";sh -c \";sh -c '`, `;sh -c "a;sh -c 'b;sh -c \"c;`} {
		command := strings.Repeat(unit, 1<<20/len(unit))
		if unit == "sh -c ab " { // many texts of shells and many words in one command
			command = "sh -c '" + strings.Repeat("sh -c ab ", 1<<20/9) + "act'"
		} else if unit == "git -C act " { // many options and many here-documents in one command
			command = "git" + strings.Repeat(" -C act", 1<<19/7) + strings.Repeat(" <<<act", 1<<19/7)
		}
		start := time.Now()
		guardWant(t, a, "Bash", map[string]any{"command": command}, "")
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%q: %v for 1 MB", unit, d)
		}
		start = time.Now()
		if _, err := a.guardRule("Write", map[string]any{"content": command}); err != nil {
			t.Error(err)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%q: %v for a written text of 1 MB", unit, d)
		}
	}
}

func TestR_pa_16_CommandFile(t *testing.T) {
	a, claude := guardSetup(t)
	file := filepath.Join(claude, "commands", "pa.md")
	for _, tool := range []string{"Write", "Edit"} {
		guardWant(t, a, tool, map[string]any{"file_path": file}, "command_file")
		guardWant(t, a, tool, map[string]any{"file_path": claude + "/x/../commands/PA.md"}, "command_file")
		guardWant(t, a, tool, map[string]any{"file_path": claude + "/commands/other.md"}, "")
		guardWant(t, a, tool, map[string]any{"file_path": "/tmp/commands/pa.md"}, "")
	}
	for _, command := range []string{"echo x > " + file, "echo x >>\"" + file + "\"", "echo x >| " + file,
		"cat y > $PA_CLAUDE_HOME/commands/pa.md", "echo x | tee -a ${PA_CLAUDE_HOME}/commands/pa.md",
		`echo x > "$PA_CLAUDE_HOME"/commands/pa.md`, `cat y >> "${PA_CLAUDE_HOME}"/commands/'pa.md'`,
		`echo x | tee -a "$PA_CLAUDE_HOME"/commands/pa.md`, `echo x > $PA_CLAUDE_HOME/com"man"ds/pa.md`,
		"sh -c 'echo x > " + file + "' 'b'"} {
		guardWant(t, a, "Bash", map[string]any{"command": command}, "command_file")
	}
	guardWant(t, a, "Bash", map[string]any{"command": "cat " + file}, "")
	guardWant(t, a, "Bash", map[string]any{"command": "env -u CLAUDECODE bash -c 'pa act'"}, "pa_command")
}

func TestR_pa_88_DenyAndLog(t *testing.T) {
	a, claude := guardSetup(t)
	for rule, call := range map[string]string{
		"pa_command":   `"tool_name":"Bash","tool_input":{"command":"nohup pa act"}`,
		"command_file": `"tool_name":"Write","tool_input":{"file_path":"` + claude + `/commands/pa.md"}`,
	} {
		home := t.TempDir()
		t.Setenv("PA_HOME", home)
		stdin := filepath.Join(a.home+rule, "in.json")
		if err := os.MkdirAll(filepath.Dir(stdin), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(stdin, []byte(`{"session_id":"s1",`+call+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
		in, err := os.Open(stdin)
		if err != nil {
			t.Fatal(err)
		}
		old := os.Stdin
		os.Stdin = in
		code, out := f28Pa("hook", "pre-tool")
		os.Stdin = old
		in.Close()
		for _, part := range []string{`"hookEventName":"PreToolUse"`, `"permissionDecision":"deny"`,
			`"permissionDecisionReason":"`, "rule " + rule} {
			if code != 0 || !strings.Contains(out, part) {
				t.Errorf("%s: exit %d, output %s lacks %s", rule, code, out, part)
			}
		}
		log, err := os.ReadFile(filepath.Join(home, "logs", "events.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(log), `"guard_deny"`) != 1 || !strings.Contains(string(log), `"rule":"`+rule+`"`) {
			t.Errorf("%s: log %s", rule, log)
		}
	}
}
