import json
import os
import subprocess

from s3_helper import Case, at, mode, time_fixture

QUESTION = "Which one?"
ASKED = [{"question": QUESTION, "header": "H", "multiSelect": False,
          "options": [{"label": "Red", "description": ""}, {"label": "Blue", "description": ""}]}]
BLOCK = "PreToolUse:Bash hook error: BLOCKED by dcg\nReason: force push is not allowed\n" \
        "Tip: ask the owner"
TOKEN = "gh" + "p_" + "a1B2c3D4" * 4 + "e5F6"


class Capture(Case):
    def setup_env(self, entry="cli", sid="s1"):
        e = self.new_env()
        pr = e.project("LH")
        self.begin(e, pr, sid, entry)
        return e, pr

    def begin(self, e, pr, sid, entry="cli", cwd=None):
        e.hook("prompt", e.stdin(sid, cwd=cwd or pr["root"], prompt="hello " + sid,
                                 prompt_id="p-" + sid), entry=entry, now=at(9))

    def data(self, e, pr, command, sid="s1", tool="Bash", tid=None, **kw):
        d = e.stdin(sid, cwd=pr["root"], tool_name=tool, tool_use_id=tid or "toolu_" + e.uid(),
                    tool_input={"command": command})
        d.update(kw)
        return d

    def post(self, e, pr, command, **kw):
        now, entry = kw.pop("now", at(10)), kw.pop("entry", "cli")
        d = self.data(e, pr, command, **kw)
        d.setdefault("tool_response", {"stdout": "", "stderr": "", "interrupted": False})
        self.assertEqual(e.hook("post-tool", d, now=now, entry=entry), b"")
        return d["tool_use_id"]

    def fail_(self, e, pr, command, error="Exit code 1", **kw):
        now, entry = kw.pop("now", at(10)), kw.pop("entry", "cli")
        d = self.data(e, pr, command, error=error, is_interrupt=False, **kw)
        self.assertEqual(e.hook("post-tool-failure", d, now=now, entry=entry), b"")
        return d["tool_use_id"]

    def moments(self, e, tid):
        return e.q("SELECT * FROM key_moments WHERE tool_use_id=?", (tid,))

    def test_c5_a_commit_and_pr(self):
        e, pr = self.setup_env()
        yes = [("git commit -m x", "commit"), ("cd /r && git commit -m x", "commit"),
               ("git -C /r commit -m x", "commit"), ("(git commit -m x)", "commit"),
               ("gh pr create --fill", "pr"), ("gh pr merge 12", "pr"), ("glab mr create", "pr")]
        for command, kind in yes:
            since = e.mark()
            tid = self.post(e, pr, command)
            self.one_hook_line(e, since, "post-tool", ("empty", "not_interactive"))
            self.assertEqual(self.moments(e, tid), [{
                "sid": "s1", "tool_use_id": tid, "ts": at(10), "type": kind, "detail": command}])
        tid = self.post(e, pr, "git commit  -m\t'a\nb'  ")
        self.assertEqual(self.moments(e, tid)[0]["detail"], "git commit -m 'a b'")
        total = e.count("key_moments")
        for command in ("git status", "git log --grep commit", 'echo "git commit"', "gh pr view 12",
                        "gh issue create", "make"):
            self.post(e, pr, command)
        self.post(e, pr, "git commit -m x", tool="AskUserQuestion")
        self.post(e, pr, 5)
        self.post(e, pr, "git commit -m x", tool_use_id="")
        d = self.data(e, pr, "git commit -m x")
        del d["tool_use_id"]
        self.assertEqual(e.hook("post-tool", d), b"")
        self.assertEqual(e.count("key_moments"), total)

    def test_c5_b_build_fail_masks_repeats(self):
        e, pr = self.setup_env()
        for command in ("make", "go test ./...", "npm run build", "pnpm test", "cargo build",
                        "pytest -q", "python3 -m pytest", "tsc"):
            rows = self.moments(e, self.fail_(e, pr, command))
            self.assertEqual([(r["type"], r["detail"]) for r in rows], [("build_fail", command)])
        total = e.count("key_moments")
        for command in ("ls /nope", "go run .", "npm install", "git commit -m x"):
            self.fail_(e, pr, command)
        self.post(e, pr, "make")
        self.assertEqual(e.count("key_moments"), total)

        tid = self.post(e, pr, 'git commit -m "token=%s"' % TOKEN)
        detail = self.moments(e, tid)[0]["detail"]
        self.assertIn("[REDACTED:", detail)
        self.assertNotIn(TOKEN, detail)
        long_command = ("git commit -m " + " ".join("w%03d" % i for i in range(500)))[:2000]
        for command in (long_command, "git commit -m " + "é" * 600):
            tid = self.post(e, pr, command)
            detail = self.moments(e, tid)[0]["detail"].encode()
            self.assertLessEqual(len(detail), 300)
            self.assertEqual(detail[:200], command.encode()[:200])
            detail.decode()

        tid = self.post(e, pr, "git commit -m first")
        first = self.moments(e, tid)
        self.begin(e, pr, "s2")
        self.post(e, pr, "git commit -m second", sid="s2", tid=tid)
        self.assertEqual(self.moments(e, tid), first)
        self.assertEqual(e.count("jobs", "type='distill'"), 0)

    def test_c5_c_guard_block(self):
        e, pr = self.setup_env()
        since = e.mark()
        tid = self.fail_(e, pr, "git push --force origin main", BLOCK)
        row = e.one("guard_blocks", "tool_use_id=?", (tid,))
        self.assertIn(row.pop("alternative"), (None, ""))
        self.assertEqual(row, {
            "tool_use_id": tid, "project_id": pr["id"], "tool": "Bash", "guard": "dcg",
            "reason": "force push is not allowed", "shape": "git push --force origin main",
            "sid": "s1", "agent_id": None, "ts": at(10)})
        self.assertEqual([r["type"] for r in self.moments(e, tid)], ["guard"])
        self.assertEqual([x.get("guard") for x in e.log("guard_block", since)], ["dcg"])
        job = e.one("jobs", "type='guard_line'", ())
        self.assertEqual((job["project_id"], job["sid"], job["status"], job["attempts"],
                          job["created_at"]), (pr["id"], None, "queued", 0, at(10)))
        self.assertTrue(len(job["id"]) == 26 and json.loads(job["trigger"]))

        def block(error, command="git push"):
            t = self.fail_(e, pr, command, error)
            return e.one("guard_blocks", "tool_use_id=?", (t,))

        row = block("PreToolUse:Bash hook error: forbidden command\nsecond line here")
        self.assertEqual((row["guard"], row["reason"]), ("forbidden", "second line here"))
        row = block("PreToolUse:Bash hook error")
        self.assertEqual((row["guard"], row["reason"]), ("hook", ""))
        row = block("PreToolUse:Bash hook error: x\nReason: text <!-- note")
        self.assertIn("[x]", row["reason"])
        self.assertNotIn("<!--", row["reason"])
        long_reason = " ".join("r%03d" % i for i in range(100))[:300]
        reason = block("PreToolUse:Bash hook error: x\nReason: " + long_reason)["reason"]
        self.assertLessEqual(len(reason.encode()), 120)
        self.assertEqual(reason[:100], long_reason[:100])
        row = block("PreToolUse:Bash hook error: x\nReason: token=" + TOKEN)
        self.assertNotIn(TOKEN, row["reason"])
        shapes = [('rm -rf "/tmp/a b"', 'rm -rf "…"'), ("sleep 30", "sleep N"),
                  ("git reset --hard deadbeefcafe", "git reset --hard H"),
                  ("cat /Users/o/r/notes.txt", "cat /…/notes.txt"),
                  ("git   push    origin", "git push origin")]
        for command, shape in shapes:
            self.assertEqual(block(BLOCK, command)["shape"], shape)
        rows = self.moments(e, block(BLOCK, "make")["tool_use_id"])
        self.assertEqual([r["type"] for r in rows], ["guard"])
        self.assertEqual(e.count("jobs", "type='guard_line' AND status='queued' AND project_id=?",
                                 (pr["id"],)), 1)
        self.assertEqual(e.count("jobs", "type='guard_line'"), 1)

        total, since = e.count("guard_blocks"), e.mark()
        self.fail_(e, pr, "git push", BLOCK, tid=tid)
        self.assertEqual(e.log("guard_block", since), [])
        self.fail_(e, pr, "git push")
        self.assertEqual(e.count("guard_blocks"), total)
        self.assertEqual(e.count("jobs", "type='guard_line'"), 1)

    def test_c5_d_no_project(self):
        e = self.new_env()
        parent = os.path.join(e.t, "parent")
        for name in ("one", "two"):
            child = os.path.join(parent, name)
            os.makedirs(child)
            subprocess.run(["git", "init", "-q", child], check=True, env=e.env(),
                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        pr = {"root": parent}
        self.begin(e, pr, "s1")
        since = e.mark()
        self.fail_(e, pr, "git push --force origin main", BLOCK)
        self.assertEqual(e.count("guard_blocks"), 0)
        self.assertEqual(e.count("jobs", "type='guard_line'"), 0)
        lines = e.log("guard_block", since)
        self.assertEqual(len(lines), 1)
        self.assertIn(lines[0].get("project"), (None, ""))

    def test_c5_e_subagent_goes_to_spool(self):
        e, pr = self.setup_env()
        start = e.dump()
        sub = {"agent_id": "a1", "agent_type": "general-purpose"}

        def spooled(call):
            old, since = e.spooled(), e.mark()
            tid = call()
            line = self.one_hook_line(e, since, line_event[0], "subagent")
            self.assertEqual(line.get("agent_id"), "a1")
            return tid, [f for f in e.spooled() if f not in old]

        line_event = ["post-tool"]
        commit, files = spooled(lambda: self.post(e, pr, "git commit -m x", **sub))
        self.assertEqual(len(files), 1)
        self.assertEqual(mode(os.path.join(e.spool_dir(), files[0])), 0o600)
        records = e.records(files[0])
        self.assertEqual([r["type"] for r in records], ["key_moment"])
        p = records[0]["payload"]
        self.assertEqual((p["sid"], p["tool_use_id"], p["type"]), ("s1", commit, "commit"))

        line_event = ["post-tool-failure"]
        guard, files = spooled(lambda: self.fail_(e, pr, "git push -f", BLOCK, **sub))
        self.assertEqual(len(files), 1)
        records = {r["type"]: r["payload"] for r in e.records(files[0])}
        self.assertEqual(sorted(records), ["guard_block", "key_moment"])
        self.assertEqual(records["key_moment"]["type"], "guard")
        self.assertEqual((records["guard_block"]["agent_id"], records["guard_block"]["project_id"]),
                         ("a1", pr["id"]))

        since = e.mark()
        orphan, files = spooled(lambda: self.fail_(e, pr, "git push -f", BLOCK, sid="nobody", **sub))
        self.assertEqual(len(files), 1)
        self.assertEqual([r["type"] for r in e.records(files[0])], ["key_moment"])
        self.assertEqual([x.get("project") or None for x in e.log("guard_block", since)], [None])

        line_event = ["post-tool"]
        self.assertEqual(spooled(lambda: self.post(e, pr, "git status", **sub))[1], [])
        ask = dict(sub, tool_input={"questions": ASKED},
                   tool_response={"questions": ASKED, "answers": {QUESTION: "Red"}})
        self.assertEqual(
            spooled(lambda: self.post(e, pr, "", tool="AskUserQuestion", **ask))[1], [])
        self.assertEqual(e.dump(), start)

        e.nightly()
        self.assertEqual([r["type"] for r in self.moments(e, commit)], ["commit"])
        self.assertEqual([r["type"] for r in self.moments(e, guard)], ["guard"])
        self.assertEqual(e.one("guard_blocks", "tool_use_id=?", (guard,))["agent_id"], "a1")
        self.assertEqual(len(self.moments(e, orphan)), 1)
        self.assertEqual(e.count("guard_blocks"), 1)
        self.assertEqual(e.count("jobs", "type='guard_line' AND status='queued' AND project_id=?",
                                 (pr["id"],)), 1)
        self.assertEqual(e.count("owner_inputs", "source_id LIKE 'popup:%'"), 0)
        self.assertEqual(e.spooled(), [])

    def test_c5_f_owner_input_and_heartbeat(self):
        e = self.new_env()
        pr = e.project("LH")
        answer = {"tool_input": {"questions": ASKED},
                  "tool_response": {"questions": ASKED, "answers": {QUESTION: "Red"}}}
        for sid, entry in (("sdk", "sdk-cli"), ("desk", "claude-desktop"), ("cli", "cli")):
            self.begin(e, pr, sid, entry)
            tid = self.post(e, pr, "", sid=sid, entry=entry, tool="AskUserQuestion", **answer)
        self.assertEqual(e.count("owner_inputs", "kind='popup' AND sid<>'cli'"), 0)
        row = e.one("owner_inputs", "kind='popup'", ())
        self.assertEqual((row["source_id"], row["sid"], row["words"]),
                         ("popup:%s:0" % tid, "cli", "Red"))

        last = lambda sid: e.one("sessions", "sid=?", (sid,))["last_hook_at"]
        for sid, call in (("h1", self.fail_), ("h2", self.post)):
            self.begin(e, pr, sid)
            call(e, pr, "ls", sid=sid, now=at(9, 30))
            self.assertEqual(last(sid), at(9))
            call(e, pr, "ls", sid=sid, now=at(10, 1))
            self.assertEqual(last(sid), at(10, 1))

        self.fail_(e, pr, "ls", sid="unknown", now=at(10))
        s = e.one("sessions", "sid='unknown'", ())
        self.assertEqual((s["chain"], s["started_at"], s["last_hook_at"], s["cwd"]),
                         ("unknown", at(10), at(10), pr["root"]))
        self.assertEqual(e.one("chains", "chain='unknown'", ())["provisional"], 1)
        self.assertEqual(e.roles("unknown"), {pr["id"]: "primary"})

    def test_c5_g_silent_busy_fail_open(self):
        e, pr = self.setup_env()
        events = (("post-tool", self.data(e, pr, "git commit -m x")),
                  ("post-tool-failure", self.data(e, pr, "make", error="Exit code 1")))
        start = e.dump()
        for event, data in events:
            since = e.mark()
            self.assertEqual(e.hook(event, data, extra={"PA_DISTILLER": "1"}), b"")
            self.assertTrue(e.log("distiller_guard_hit", since))
            since = e.mark()
            self.assertEqual(e.hook(event, b"not json"), b"")
            self.one_hook_line(e, since, event, "error")
        self.assertEqual(e.dump(), start)
        self.assertEqual(e.spooled(), [])

        since = e.mark()
        lock = e.lock()
        try:
            tid = self.post(e, pr, "git commit -m busy")
        finally:
            lock.close()
        self.one_hook_line(e, since, "post-tool", "spooled")
        files = e.spooled()
        self.assertEqual(len(files), 1)
        self.assertIn("key_moment", [r["type"] for r in e.records(files[0])])
        e.nightly()
        self.assertEqual(len(self.moments(e, tid)), 1)

        e.break_common()
        for event, data in events:
            since = e.mark()
            self.assertEqual(e.hook(event, data), b"")
            self.assertTrue(e.log("error", since))

    def test_c5_h_time(self):
        e = self.new_env()
        pr, sid = time_fixture(e)
        turns = self.time_check(e, "post-tool", lambda n: e.stdin(
            sid, cwd=pr["root"], tool_name="Bash", tool_use_id="toolu_t%d" % n,
            tool_input={"command": 'git commit -m "turn %d"' % n},
            tool_response={"stdout": "", "stderr": "", "interrupted": False}))
        self.assertEqual(e.count("key_moments"), turns)
