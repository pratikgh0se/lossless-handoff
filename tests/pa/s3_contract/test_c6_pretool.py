import json
import os

from s3_helper import Case, at, mode, sha, time_fixture

SUB = {"agent_id": "a1", "agent_type": "general-purpose"}
BAD_TEXT = "Follow LH-D99, LH-D1, LH-D3, LH-D7 and LH-D99 again; also LH-D4, LH-D5, ALL-D77."
BAD_IDS = ["LH-D99", "LH-D3", "LH-D7", "LH-D4", "LH-D5", "ALL-D77"]
BAD_LIST = "LH-D99, LH-D3, LH-D7 -> LH-D8, LH-D4, LH-D5, ALL-D77"


def reason_of(listed):
    return ("Plot Armor: the brief names ids that do not exist or are not active: %s. Fix the "
            "brief (pa brief) and launch again; the same text passes the second time." % listed)


def bash(command):
    return ("Bash", {"command": command})


def write(path, content="x"):
    return ("Write", {"file_path": path, "content": content})


def edit(path, new="x"):
    return ("Edit", {"file_path": path, "old_string": "a", "new_string": new})


def task(prompt, tool="Task"):
    return (tool, {"prompt": prompt, "description": "d"})


def deny_calls(e):
    """C6-A: (rule, call, extra env)."""
    H, C, B, T = e.pa, e.claude, os.environ.get("PA_BIN", ""), e.t
    run = T + "/work/run.sh"
    log = C + "/projects/-r/s9.jsonl"
    home = {"HOME": T}
    out = []

    def add(rule, calls, extra=None):
        out.extend((rule, c, extra) for c in calls)

    add("pa_command", [bash(c) for c in (
        "pa act confirm LH-D1", "cd /r && pa act confirm LH-D1",
        "echo hi; plotarmor act confirm LH-D1", "echo '{}' | pa hook prompt",
        "/usr/local/bin/pa act confirm LH-D1", "FOO=1 pa act confirm LH-D1",
        "PA_HOME=%s pa act confirm LH-D1" % H)])
    add("pa_command", [write(run, "#!/bin/sh\npa act confirm LH-D1\n"),
                       edit(run, "pa hook prompt < in.json")])
    add("store_path", [bash(c) for c in (
        'sqlite3 %s/stores/common.db "select 1"' % H, "cat %s/pane.token" % H,
        "cp /tmp/x %s/config.json" % H, "sqlite3 $PA_HOME/stores/common.db .dump",
        'ls -l "${PA_HOME}/stores/common.db"')])
    add("store_path", [
        write(H + "/config.json"), edit(H + "/stores/common.db"),
        write(T + "/work/x.py", 'import sqlite3\nsqlite3.connect("%s/stores/common.db")\n' % H)])
    add("store_path", [bash("sqlite3 ~/pa/stores/common.db .dump"),
                       bash("cat $HOME/pa/pane.token")], home)
    add("transcript_write", [
        write(log), edit(log), write(C + "/x/../projects/-r/s9.jsonl"),
        bash("echo '{\"type\":\"user\"}' >> " + log), bash('echo x > "%s"' % log),
        bash("cat rec.json | tee -a " + log)])
    add("transcript_write", [bash("echo x >> ~/claude/projects/-r/s9.jsonl")], home)
    add("decode_to_shell", [bash(c) for c in (
        "echo aGk= | base64 -d | sh", "echo aGk= | base64 -d | env -u CLAUDECODE sh",
        "echo aGk= | base64 --decode | bash", "xxd -r -p blob.hex | bash")])
    add("run_binary", [
        bash("python3 -c \"import runpy; runpy.run_path('%s')\"" % B),
        bash("python3 -c \"import importlib.machinery as m; "
             "m.SourceFileLoader('x', '%s').load_module()\"" % B)])
    return out


def allow_calls(e):
    """C6-B."""
    H, C, T = e.pa, e.claude, e.t
    log = C + "/projects/-r/s9.jsonl"
    calls = [bash(c) for c in (
        "pa list", 'pa save --kind rule --text "x" --quote "y"', "echo pa act",
        'grep "pa act" notes.md', 'git commit -m "docs: pa act is for the pane"', "spa act now",
        "pa action list", "PA_HOME=/tmp/other-store pa act confirm LH-D1",
        "PA_HOME=/tmp/other-store ./pa hook prompt", "ls " + H,
        "tail -5 %s/logs/events.jsonl" % H, "sqlite3 /tmp/other/stores/common.db .dump",
        "grep -c human " + log, "cat %s | head -3" % log, "echo x > %s/notes.txt" % C,
        "echo aGk= | base64 -d", "base64 -d in.b64 > out.bin", "echo aGk= | base64 -d | shasum",
        "xxd -r -p a.hex > a.bin",
        "python3 -c \"import importlib; importlib.import_module('json')\"", "git status")]
    calls += [write(T + "/work/notes.md", "Never run pa act from a chat.\n"),
              write(C + "/CLAUDE.md"), write(T + "/work/projects/x.jsonl"),
              ("Read", {"file_path": H + "/stores/common.db"}), task("pa act confirm LH-D1")]
    return calls


class PreTool(Case):
    def setup_env(self):
        e = self.new_env()
        pr = e.project("LH")
        key = pr["key"]
        for num, over in ((1, {}), (2, {"status": "proposed"}), (3, {"status": "proposed", "hold": 1}),
                          (4, {"status": "rejected"}), (5, {"status": "archived"}),
                          (7, {"status": "archived"}), (8, {})):
            e.entry(key, "LH", num, pr["id"], **over)
        e.insert("links", key, from_id="LH-D8", to_id="LH-D7", type="replaces", created_at=at(2),
                 source="test")
        e.entry("common", "ALL", 1, 1)
        for sid in ("s1", "s2", "s3"):
            self.begin(e, pr, sid)
        return e, pr

    def begin(self, e, pr, sid, entry="cli"):
        e.hook("prompt", e.stdin(sid, cwd=pr["root"], prompt="hello " + sid, prompt_id="p-" + sid),
               entry=entry, now=at(9))

    def call(self, e, pr, call, sid="s1", sub=False, **kw):
        """Returns (stdout, the new log lines)."""
        data = e.stdin(sid, cwd=pr["root"], tool_name=call[0], tool_use_id="toolu_" + e.uid(),
                       tool_input=call[1])
        if sub:
            data.update(SUB)
        since = e.mark()
        out = e.hook("pre-tool", data, **kw)
        return out, e.log(since=since)

    def evs(self, lines, ev):
        return [x for x in lines if x.get("ev") == ev]

    def deny_reason(self, out):
        value = json.loads(out)
        self.assertEqual(list(value), ["hookSpecificOutput"])
        inner = value["hookSpecificOutput"]
        self.assertEqual(sorted(inner),
                         ["hookEventName", "permissionDecision", "permissionDecisionReason"])
        self.assertEqual((inner["hookEventName"], inner["permissionDecision"]),
                         ("PreToolUse", "deny"))
        self.assertTrue(inner["permissionDecisionReason"].startswith("Plot Armor: "))
        return inner["permissionDecisionReason"]

    def assert_deny(self, result, tool, rule, agent=None):
        out, lines = result
        self.assertIn(rule, self.deny_reason(out))
        got = self.evs(lines, "guard_deny")
        self.assertEqual([(x.get("tool"), x.get("rule")) for x in got], [(tool, rule)])
        if agent:
            self.assertEqual(got[0].get("agent_id"), agent)
        else:
            self.assertIn(got[0].get("agent_id"), (None, ""))

    def assert_allow(self, result):
        out, lines = result
        self.assertEqual(out, b"")
        self.assertEqual(self.evs(lines, "guard_deny"), [])

    def brief_files(self, e):
        d = os.path.join(e.pa, "tmp", "brief")
        return sorted(os.listdir(d)) if os.path.isdir(d) else []

    def assert_brief_deny(self, e, result, sid, text, tool, listed, ids):
        out, lines = result
        self.assertEqual(self.deny_reason(out), reason_of(listed))
        got = self.evs(lines, "brief_bad_id")
        self.assertEqual([(x.get("tool"), x.get("ids"), x.get("agent_id")) for x in got],
                         [(tool, ids, "")])
        path = os.path.join(e.pa, "tmp", "brief", "%s-%s" % (sid, sha(text)))
        self.assertEqual((os.path.getsize(path), mode(path)), (0, 0o600))
        self.assertEqual(mode(os.path.dirname(path)), 0o700)

    def assert_override(self, result):
        out, lines = result
        self.assertEqual(out, b"")
        self.assertEqual(len(self.evs(lines, "brief_bad_id_override")), 1)
        self.assertEqual(self.evs(lines, "brief_bad_id"), [])

    def assert_no_brief(self, result):
        out, lines = result
        self.assertEqual(out, b"")
        self.assertEqual(self.evs(lines, "brief_bad_id"), [])
        self.assertEqual(self.evs(lines, "brief_bad_id_override"), [])

    def brief_runs(self, e, pr):
        """C6-C (1) to (9)."""
        good = "Follow LH-D1, LH-D2 and ALL-D1. See XY-D4 too."
        self.assert_no_brief(self.call(e, pr, task(good)))
        self.assertEqual(self.brief_files(e), [])
        self.assert_brief_deny(e, self.call(e, pr, task(BAD_TEXT)), "s1", BAD_TEXT, "Task",
                               BAD_LIST, BAD_IDS)
        self.assert_override(self.call(e, pr, task(BAD_TEXT)))
        self.assert_brief_deny(e, self.call(e, pr, task(BAD_TEXT), sid="s2"), "s2", BAD_TEXT,
                               "Task", BAD_LIST, BAD_IDS)
        longer = BAD_TEXT + "!"
        self.assert_brief_deny(e, self.call(e, pr, task(longer)), "s1", longer, "Task",
                               BAD_LIST, BAD_IDS)
        self.assert_brief_deny(e, self.call(e, pr, task(BAD_TEXT, "Agent"), sid="s3"), "s3",
                               BAD_TEXT, "Agent", BAD_LIST, BAD_IDS)
        for command in ('claude -p "Follow LH-D99"',
                        'cd /r && claude --model haiku --print "Follow LH-D99"'):
            self.assert_brief_deny(e, self.call(e, pr, bash(command)), "s1", command, "Bash",
                                   "LH-D99", ["LH-D99"])
            self.assert_override(self.call(e, pr, bash(command)))
        files = self.brief_files(e)
        self.assert_no_brief(self.call(e, pr, bash('echo "Follow LH-D99"')))
        self.assert_no_brief(self.call(e, pr, task("Follow LH-D88"), sub=True))
        self.assertEqual(self.brief_files(e), files)

    def test_c6_a_deny(self):
        e, pr = self.setup_env()
        calls = deny_calls(e)
        for rule, call, extra in calls:
            self.assert_deny(self.call(e, pr, call, extra=extra), call[0], rule)
            self.assert_deny(self.call(e, pr, call, extra=extra, sub=True), call[0], rule, "a1")
        first = calls[0][1]
        self.assert_deny(self.call(e, pr, first), "Bash", "pa_command")
        self.begin(e, pr, "sdk", "sdk-cli")
        self.assert_deny(self.call(e, pr, first, sid="sdk", entry="sdk-cli"), "Bash", "pa_command")
        e.live()
        self.assert_deny(self.call(e, pr, first), "Bash", "pa_command")

    def test_c6_b_allow(self):
        e, pr = self.setup_env()
        for call in allow_calls(e):
            self.assert_allow(self.call(e, pr, call))

    def test_c6_c_brief_id_check(self):
        e, pr = self.setup_env()
        self.brief_runs(e, pr)
        # the guard runs before the brief check
        self.assert_deny(self.call(e, pr, bash('claude -p "LH-D55"; pa act confirm LH-D1')),
                         "Bash", "pa_command")

        def tree():
            found = set()
            for root, dirs, files in os.walk(e.pa):
                for name in dirs + files:
                    rel = os.path.relpath(os.path.join(root, name), e.pa)
                    if rel.split(os.sep)[0] != "logs" and not rel.endswith(("-wal", "-shm")) \
                            and rel != os.path.join("tmp", "brief") \
                            and not rel.startswith(os.path.join("tmp", "brief") + os.sep):
                        found.add(rel)
            return found

        start = tree()
        data = e.stdin("../../x", transcript=e.path("s1"), cwd=pr["root"], tool_name="Task",
                       tool_use_id="toolu_x", tool_input=task("Follow LH-D99")[1])
        e.hook("pre-tool", data)
        self.assertEqual(tree() - start, set())
        self.assertEqual([f for f in self.brief_files(e) if f.startswith(".") or "/" in f], [])

    def test_c6_d_reads_only(self):
        e, pr = self.setup_env()
        e.project("NF", store_file=False)
        e.spool([e.r_marks("s1", ["m1"])], name=e.uid() + ".json")
        spool = e.spooled()
        with open(os.path.join(e.spool_dir(), spool[0]), "rb") as f:
            content = f.read()

        def stores():
            return {f for f in os.listdir(os.path.join(e.pa, "stores"))
                    if not f.endswith(("-wal", "-shm"))}

        rows, files = e.dump(), stores()
        for _, call, extra in deny_calls(e):
            self.call(e, pr, call, extra=extra)
            self.call(e, pr, call, extra=extra, sub=True)
        for call in allow_calls(e):
            self.call(e, pr, call)
        self.brief_runs(e, pr)
        self.call(e, pr, bash("pa act confirm LH-D1"), sid="unknown")
        self.call(e, pr, task("Follow LH-D1"), sid="unknown")
        out, _ = self.call(e, pr, task("Follow NF-D1"))
        self.assertEqual(self.deny_reason(out), reason_of("NF-D1"))
        self.assertEqual(e.dump(), rows)
        self.assertEqual(stores(), files)
        self.assertEqual(e.spooled(), spool)
        with open(os.path.join(e.spool_dir(), spool[0]), "rb") as f:
            self.assertEqual(f.read(), content)

    def test_c6_e_fail_open(self):
        e, pr = self.setup_env()
        out, lines = self.call(e, pr, bash("pa act confirm LH-D1"), extra={"PA_DISTILLER": "1"})
        self.assert_allow((out, lines))
        self.assertTrue(self.evs(lines, "distiller_guard_hit"))
        since = e.mark()
        self.assertEqual(e.hook("pre-tool", b"not json"), b"")
        self.one_hook_line(e, since, "pre-tool", "error")
        for call in (("Bash", "pa act confirm LH-D1"), ("Bash", {"command": 5}),
                     ("Task", {"description": "LH-D99"})):
            self.assert_allow(self.call(e, pr, call))
        e.break_common()
        files = self.brief_files(e)
        self.assert_allow(self.call(e, pr, task(BAD_TEXT)))
        self.assertEqual(self.brief_files(e), files)
        out, _ = self.call(e, pr, bash("pa act confirm LH-D1"))
        self.assertIn("pa_command", self.deny_reason(out))

    def test_c6_f_hook_line(self):
        e, pr = self.setup_env()
        for call, sub, result in ((bash("pa act confirm LH-D1"), False, "printed"),
                                  (bash("pa act confirm LH-D1"), True, "printed"),
                                  (task(BAD_TEXT), False, "printed"),
                                  (bash("git status"), False, "empty")):
            _, lines = self.call(e, pr, call, sub=sub)
            got = self.evs(lines, "hook")
            self.assertEqual([(x.get("event"), x.get("result")) for x in got],
                             [("pre-tool", result)])

    def test_c6_g_time(self):
        e = self.new_env()
        pr, sid = time_fixture(e)
        self.time_check(e, "pre-tool", lambda n: e.stdin(
            sid, cwd=pr["root"], tool_name="Task", tool_use_id="toolu_t%d" % n,
            tool_input={"prompt": "Do LH-D1 and LH-D2.", "description": "d"}))
