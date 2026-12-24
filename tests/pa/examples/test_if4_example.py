"""Example test of step 4 of install-fixes (contract clauses IF4-A, IF4-B, IF4-E, IF4-F, IF4-H).

A chat cannot run the import of the old ledgers (LLD 11.5 layers 3 and 4).

1. `pa hook pre-tool` denies a Bash command that runs `pa migrate` with the argument `run`: rule
   `pa_command`, one `guard_deny` log line. A `PA_HOME=<value>` word in front of the command is no
   exception. `pa migrate plan` and `pa migrate status` stay allowed.
2. With `CLAUDECODE=1` in its environment, `pa migrate run --plan <sha>` exits 1 and prints
   `{"reason":"in_chat","status":"refused"}`, before every other check, and imports nothing. Without the
   variable the same command imports. `pa migrate plan` still works with the variable.

The binary before this work allows the command in the guard, and answers `no_plan` or imports.

Each `pa` run gets a full, explicit environment (`PaCase.env`), so this test gives the same result when
its own caller has `CLAUDECODE=1` and when it has not. The helper class is `F28Case` of
`test_f28_1_example.py`.
"""
import json
import os
import unittest

from test_f28_1_example import F28Case

SID = "sess-if4-0001"
REFUSED = '{"reason":"in_chat","status":"refused"}\n'
LEDGER = """- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule
- D2 [2026-11-05] [task] write the README
"""


class IF4Example(F28Case):
    def setUp(self):
        super().setUp()
        self.root = self.git_root("r")

    def pre_tool(self, command):
        # One PreToolUse event of a Bash call. Returns (stdout, the new guard_deny log lines).
        seen = len(self.events("guard_deny"))
        stdin = json.dumps({"session_id": SID, "transcript_path": os.path.join(self.claude, "projects", "-r",
                                                                                SID + ".jsonl"),
                            "cwd": self.root, "hook_event_name": "PreToolUse", "tool_name": "Bash",
                            "tool_use_id": "toolu_if4", "tool_input": {"command": command}})
        code, out, _ = self.pa("hook", "pre-tool", cwd=self.root, stdin=stdin, CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        return out, self.events("guard_deny")[seen:]

    def test_if4_guard_denies_the_import_command(self):
        for command in ("pa migrate run --plan abc",
                        "PA_HOME=/tmp/other-store pa migrate run --plan abc"):
            out, lines = self.pre_tool(command)
            self.assertNotEqual(out, "", command)       # the binary before this work prints nothing
            inner = json.loads(out)["hookSpecificOutput"]
            self.assertEqual((inner["hookEventName"], inner["permissionDecision"]), ("PreToolUse", "deny"), command)
            self.assertTrue(inner["permissionDecisionReason"].startswith("Plot Armor: "), command)
            self.assertIn("pa_command", inner["permissionDecisionReason"], command)
            self.assertEqual([(e.get("tool"), e.get("rule")) for e in lines], [("Bash", "pa_command")], command)
        for command in ("pa migrate plan", "pa migrate status", "echo pa migrate run"):
            out, lines = self.pre_tool(command)
            self.assertEqual((out, lines), ("", []), command)

    def test_if4_binary_refuses_the_import_in_a_chat(self):
        chat = {"CLAUDECODE": "1"}
        # No plan file: the refusal comes before `no_plan`.
        code, out, _ = self.pa("migrate", "run", "--plan", "0" * 64, **chat)
        self.assertEqual((code, out), (1, REFUSED))

        # A valid plan: the refusal imports nothing.
        self.ledger("r-key", "# Project decisions: %s\n%s" % (self.root, LEDGER))
        code, out, _ = self.pa("migrate", "plan", **chat)           # the plan still works in a chat
        self.assertEqual(code, 0)
        sha = self.plan()
        before = (self.tree(self.state), self.row_dump())
        code, out, _ = self.pa("migrate", "run", "--plan", sha, **chat)
        self.assertEqual((code, out), (1, REFUSED))
        self.assertEqual((self.tree(self.state), self.row_dump()), before)
        self.assertFalse(os.path.exists(os.path.join(self.home, "migrate", "run.json")))
        self.assertFalse(os.path.exists(self.backups))
        self.assertEqual(self.events("migrate"), [])

        # Outside a chat the same command imports.
        code, got = self.pa_json("migrate", "run", "--plan", sha)
        self.assertEqual((code, got["status"], got["ledgers"][0]["imported"]), (0, "applied", 2))
        self.assert_no_stub_ran()


if __name__ == "__main__":
    unittest.main()
