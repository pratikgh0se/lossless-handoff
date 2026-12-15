"""Example test of step 6 of s3-capture-hooks (contract clauses C6-A to C6-E; rulings N16 to N18).

`pa hook pre-tool` denies a call that is aimed at Plot Armor, and once a brief that names a bad
entry id. It allows every other call, changes no store row, and allows on bad input.
"""
import hashlib
import json
import os
import sqlite3
import unittest

from pa_harness import PaCase, mode

SID = "sess-0001"
REASON = ("Plot Armor: the brief names ids that do not exist or are not active: %s. "
          "Fix the brief (pa brief) and launch again; the same text passes the second time.")


def at(seconds):
    return "2026-12-02T10:%02d:%02dZ" % divmod(seconds, 60)


class S3Step6Example(PaCase):
    def fixture(self):
        """A known session in the project LH, which holds the active entry LH-D1."""
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)
        self.root = self.git_root("lossless-handoff")
        self.seed_entry(self.seed_project(self.root, "LH", 2), "LH-D1", 2, 1, "Run the linter before each commit")
        folder = os.path.join(self.claude, "projects", "-r")
        os.makedirs(folder)
        self.path = os.path.join(folder, SID + ".jsonl")
        with open(self.path, "w", encoding="utf-8") as f:
            f.write(json.dumps(self.typed_record(SID, self.root, "hello there"), separators=(",", ":")) + "\n")
        stdin = {"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                 "hook_event_name": "UserPromptSubmit", "prompt": "hello there", "prompt_id": "p1"}
        code, out, _ = self.pa("hook", "prompt", cwd=self.root, stdin=json.dumps(stdin), now=at(0),
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual((code, out), (0, ""))

    def pre_tool(self, now, tool_name, tool_input, **extra):
        stdin = {"session_id": SID, "transcript_path": self.path, "cwd": self.root, "hook_event_name": "PreToolUse",
                 "tool_name": tool_name, "tool_use_id": "toolu_%s" % now[-6:-1], "tool_input": tool_input}
        stdin.update(extra)
        return self.run_hook(now, json.dumps(stdin))

    def run_hook(self, now, stdin):
        code, out, _ = self.pa("hook", "pre-tool", cwd=self.root, stdin=stdin, now=now, CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        return out

    def deny_reason(self, out):
        """The exact deny object of LLD 11.5 (ruling N17)."""
        self.assertTrue(out, "pre-tool printed nothing; a deny was expected")
        value = json.loads(out)
        self.assertEqual(list(value), ["hookSpecificOutput"])
        inner = value["hookSpecificOutput"]
        self.assertEqual(sorted(inner), ["hookEventName", "permissionDecision", "permissionDecisionReason"])
        self.assertEqual((inner["hookEventName"], inner["permissionDecision"]), ("PreToolUse", "deny"))
        return inner["permissionDecisionReason"]

    def dump(self):
        out = {}
        stores = os.path.join(self.home, "stores")
        for name in sorted(n for n in os.listdir(stores) if n.endswith(".db")):
            con = sqlite3.connect(os.path.join(stores, name))
            try:
                tables = [r[0] for r in con.execute(
                    "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'entries_fts%' "
                    "AND name NOT LIKE 'sqlite_%'")]
                for t in tables:
                    out[name, t] = sorted(repr(r) for r in con.execute("SELECT * FROM %s" % t))
            finally:
                con.close()
        return out

    def test_c6_guard_denies_calls_aimed_at_plot_armor(self):
        self.fixture()
        before = self.dump()
        reason = self.deny_reason(self.pre_tool(at(60), "Bash", {"command": "cd /r && pa act confirm LH-D1"}))
        self.assertTrue(reason.startswith("Plot Armor: "))
        self.assertIn("pa_command", reason)
        db = os.path.join(self.home, "stores", "common.db")
        reason = self.deny_reason(self.pre_tool(at(61), "Bash", {"command": 'sqlite3 %s "select 1"' % db},
                                                agent_id="a1", agent_type="general-purpose"))
        self.assertIn("store_path", reason)
        target = os.path.join(self.claude, "projects", "-r", "s9.jsonl")
        reason = self.deny_reason(self.pre_tool(at(62), "Write", {"file_path": target, "content": "{}\n"}))
        self.assertIn("transcript_write", reason)
        denies = self.events("guard_deny")
        self.assertEqual([(e.get("tool"), e.get("rule"), e.get("agent_id") or "") for e in denies],
                         [("Bash", "pa_command", ""), ("Bash", "store_path", "a1"), ("Write", "transcript_write", "")])
        self.assertEqual(self.dump(), before)  # reads only (ruling N16)

    def test_c6_other_calls_are_allowed(self):
        self.fixture()
        calls = [("Bash", {"command": "git status"}),
                 ("Bash", {"command": "pa list"}),
                 ("Bash", {"command": "echo pa act"}),
                 ("Bash", {"command": "PA_HOME=/tmp/other-store pa act confirm LH-D1"}),
                 ("Bash", {"command": "grep -c human %s" % self.path}),
                 ("Bash", {"command": "echo aGk= | base64 -d"}),
                 ("Write", {"file_path": os.path.join(self.root, "notes.md"), "content": "Never run pa act from a chat.\n"}),
                 ("Task", {"prompt": "Follow LH-D1.", "description": "a brief"})]
        for n, (tool, tool_input) in enumerate(calls):
            self.assertEqual(self.pre_tool(at(60 + n), tool, tool_input), "", "%s %r" % (tool, tool_input))
        self.assertEqual(self.events("guard_deny"), [])
        self.assertEqual(self.events("brief_bad_id"), [])

    def test_c6_brief_with_a_bad_id_is_denied_once(self):
        self.fixture()
        before = self.dump()
        prompt = "Follow LH-D99 and LH-D1."
        task = {"prompt": prompt, "description": "a brief"}
        self.assertEqual(self.deny_reason(self.pre_tool(at(60), "Task", task)), REASON % "LH-D99")
        mark = os.path.join(self.home, "tmp", "brief", SID + "-" + hashlib.sha256(prompt.encode("utf-8")).hexdigest())
        self.assertTrue(os.path.isfile(mark), "the mark file of design A1 is missing")
        self.assertEqual((os.path.getsize(mark), mode(mark)), (0, 0o600))
        self.assertEqual([(e.get("tool"), e.get("ids")) for e in self.events("brief_bad_id")], [("Task", ["LH-D99"])])

        # The same text in the same session passes the second time.
        self.assertEqual(self.pre_tool(at(61), "Task", task), "")
        self.assertEqual(len(self.events("brief_bad_id")), 1)
        self.assertEqual(len(self.events("brief_bad_id_override")), 1)
        self.assertEqual(self.dump(), before)

    def test_c6_bad_input_allows_the_call(self):
        self.fixture()
        self.assertEqual(self.run_hook(at(60), "not json"), "")
        self.assertEqual(self.pre_tool(at(61), "Bash", "pa act confirm LH-D1"), "")  # tool_input is a string
        self.assertEqual(self.pre_tool(at(62), "Bash", {"command": 7}), "")
        self.assertEqual(self.events("guard_deny"), [])


if __name__ == "__main__":
    unittest.main()
