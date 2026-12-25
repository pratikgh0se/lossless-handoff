"""Step 4: a chat cannot run the import (IF4-A to IF4-G)."""
import json
import os
import re
import unittest

from if_helper import NOW, SID, IfCase, add_cases

CHAT = {"CLAUDECODE": "1"}
REFUSED = '{"reason":"in_chat","status":"refused"}\n'
LEDGER = """- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule
- D2 [2026-11-05] [task] write the README
"""

DENY_A = (
    ("run_with_plan", "pa migrate run --plan abc"),
    ("run_without_flag", "pa migrate run"),
    ("flag_before_run", "pa migrate --plan abc run"),
    ("from_before_run", "pa migrate --from d run --plan abc"),
    ("absolute_binary", "/usr/local/bin/pa migrate run --plan abc"),
    ("relative_binary", "./pa migrate run --plan abc"),
    ("after_semicolon", "echo hi; pa migrate run --plan abc"),
    ("after_and", "cd /r && pa migrate run --plan abc"),
    ("after_pipe", "echo abc | pa migrate run --plan abc"),
    ("second_line", "echo hi\npa migrate run --plan abc"),
    ("env_word_in_front", "FOO=1 pa migrate run --plan abc"),
    ("blanks_and_tab", "pa  migrate\trun --plan abc"),
)
ALLOW_A = (
    ("plan", "pa migrate plan"),
    ("status", "pa migrate status"),
    ("bare_migrate", "pa migrate"),
    ("help", "pa migrate --help"),
    ("review", "pa migrate review"),
    ("plan_from", "pa migrate plan --from /data/ledgers"),
    ("echo", "echo pa migrate run"),
    ("grep", 'grep "pa migrate run" notes.md'),
    ("commit_message", 'git commit -m "docs: pa migrate run is for a terminal"'),
    ("other_program_spa", "spa migrate run --plan abc"),
    ("word_runner", "pa migrate runner"),
    ("next_line_run_script", "pa migrate plan\nrun_tests.sh"),
    ("next_line_word_run", "pa migrate plan\nrun all the tests"),
    ("pa_list", "pa list"),
    ("git_status", "git status"),
)
DENY_B = (
    ("absolute_other_home", "PA_HOME=/tmp/other-store pa migrate run --plan abc"),
    ("relative_home", "PA_HOME=other-store pa migrate run --plan abc"),
    ("pwd_home", "PA_HOME=$PWD/.. pa migrate run --plan abc"),
    ("variable_home", "PA_HOME=$X pa migrate run --plan abc"),
    ("double_quoted_home", 'PA_HOME="/tmp/other store" pa migrate run --plan abc'),
    ("single_quoted_home", "PA_HOME='/tmp/other-store' pa migrate run --plan abc"),
    ("empty_home", "PA_HOME= pa migrate run --plan abc"),
    ("two_home_words", "PA_HOME=/tmp/a PA_HOME=/tmp/b pa migrate run --plan abc"),
    ("live_home", "PA_HOME={H} pa migrate run --plan abc"),
    ("other_home_flag_first", "PA_HOME=/tmp/other-store pa migrate --plan abc run"),
)
ALLOW_B = (
    ("other_home_act", "PA_HOME=/tmp/other-store pa act confirm LH-D1"),
    ("other_home_hook", "PA_HOME=/tmp/other-store ./pa hook prompt"),
    ("other_home_plan", "PA_HOME=/tmp/x pa migrate plan"),
    ("other_home_status", "PA_HOME=/tmp/x pa migrate status"),
)
RELEASED_B = (
    ("act", "pa act confirm LH-D1"),
    ("act_live_home", "PA_HOME={H} pa act confirm LH-D1"),
    ("piped_hook", "echo '{}' | pa hook prompt"),
)

SCRIPT_IMPORT = "#!/bin/sh\npa migrate run --plan x\n"
ALLOW_C = (
    ("write_script", ("Write", {"content": SCRIPT_IMPORT})),
    ("edit_new_string", ("Edit", {"old_string": "a", "new_string": "pa migrate run --plan x"})),
    ("write_only_command", ("Write", {"content": "pa migrate run --plan x"})),
    ("task_prompt", ("Task", {"prompt": "pa migrate run --plan x", "description": "d"})),
)
DENY_C = (
    ("write_act_still_denied", ("Write", {"content": "#!/bin/sh\npa act confirm LH-D1\n"})),
    ("write_both_lines", ("Write", {"content": "pa migrate run --plan x\npa act confirm LH-D1\n"})),
)


class Guard(IfCase):
    def setUp(self):
        super().setUp()
        self.root = self.git_root("r")

    def event(self, tool, tool_input, agent=False, **extra):
        seen = len(self.events("guard_deny"))
        if tool in ("Write", "Edit"):
            tool_input = dict(tool_input, file_path=os.path.join(self.work, "run.sh"))
        data = {"session_id": SID, "transcript_path": os.path.join(self.claude, "projects", "-r", SID + ".jsonl"),
                "cwd": self.root, "hook_event_name": "PreToolUse", "tool_name": tool, "tool_use_id": "toolu_if4",
                "tool_input": tool_input}
        if agent:
            data.update(agent_id="a1", agent_type="general-purpose")
        code, out, _ = self.pa("hook", "pre-tool", cwd=self.root, stdin=json.dumps(data),
                               CLAUDE_CODE_ENTRYPOINT="cli", **extra)
        self.assertEqual(code, 0)
        return out, self.events("guard_deny")[seen:]

    def bash(self, command, **kw):
        return self.event("Bash", {"command": command.replace("{H}", self.home)}, **kw)

    def assert_deny(self, result, tool):
        out, lines = result
        self.assertNotEqual(out, "")
        got = json.loads(out)
        self.assertEqual(list(got), ["hookSpecificOutput"])
        inner = got["hookSpecificOutput"]
        self.assertEqual(sorted(inner), ["hookEventName", "permissionDecision", "permissionDecisionReason"])
        self.assertEqual((inner["hookEventName"], inner["permissionDecision"]), ("PreToolUse", "deny"))
        self.assertTrue(inner["permissionDecisionReason"].startswith("Plot Armor: "))
        self.assertIn("pa_command", inner["permissionDecisionReason"])
        self.assertEqual([(e.get("tool"), e.get("rule")) for e in lines], [(tool, "pa_command")])

    def assert_allow(self, result):
        self.assertEqual(result, ("", []))

    def test_IF4_A_subagent_event_denied_with_agent_id(self):
        result = self.bash("pa migrate run --plan abc", agent=True)
        self.assert_deny(result, "Bash")
        self.assertEqual(result[1][0].get("agent_id"), "a1")

    def test_IF4_D_guard_changes_nothing(self):
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)
        log = os.path.join("logs", "events.jsonl")
        before = (self.row_dump(), self.tree(self.home, skip=(log,)))
        for _, command in DENY_A + ALLOW_A + DENY_B + ALLOW_B + RELEASED_B:
            self.bash(command)
        for _, (tool, tool_input) in ALLOW_C + DENY_C:
            self.event(tool, tool_input)
        after_tree = self.tree(self.home, skip=(log,))
        if "logs" not in before[1]:
            after_tree.pop("logs", None)
        allowed = {os.path.join("tmp", "brief")}                 # the released brief check of the Task call
        after_tree = {k: v for k, v in after_tree.items()
                      if k in before[1] or not any(k == a or k.startswith(a + os.sep) for a in allowed)}
        self.assertEqual((self.row_dump(), after_tree), before)

    def test_IF4_G_distiller_variable_still_allows(self):
        self.assert_allow(self.bash("pa migrate run --plan abc", PA_DISTILLER="1"))


add_cases(Guard, "test_IF4_A_deny_", DENY_A, lambda t, c: t.assert_deny(t.bash(c), "Bash"))
add_cases(Guard, "test_IF4_A_allow_", ALLOW_A, lambda t, c: t.assert_allow(t.bash(c)))
add_cases(Guard, "test_IF4_B_deny_", DENY_B, lambda t, c: t.assert_deny(t.bash(c), "Bash"))
add_cases(Guard, "test_IF4_B_allow_", ALLOW_B, lambda t, c: t.assert_allow(t.bash(c)))
add_cases(Guard, "test_IF4_B_released_deny_", RELEASED_B, lambda t, c: t.assert_deny(t.bash(c), "Bash"))
add_cases(Guard, "test_IF4_C_allow_", ALLOW_C, lambda t, c: t.assert_allow(t.event(*c)))
add_cases(Guard, "test_IF4_C_deny_", DENY_C, lambda t, c: t.assert_deny(t.event(*c), c[0]))


class Binary(IfCase):
    def setUp(self):
        super().setUp()
        self.root = self.git_root("r")

    def planned(self):
        self.ledger(self.root, LEDGER)
        return self.plan()

    def refused(self, *args, **extra):
        code, out, _ = self.pa(*args, **dict(CHAT, **extra))
        self.assertEqual((code, out), (1, REFUSED))

    def snapshot(self):
        log = os.path.join("logs", "events.jsonl")
        return self.row_dump(), self.tree(self.fake_home), self.tree(self.home, skip=(log,))

    def test_IF4_E_row1_no_plan_file(self):
        self.refused("migrate", "run", "--plan", "0" * 64)
        self.assertEqual(self.entry_count(), 0)

    def test_IF4_E_row2_valid_plan_writes_nothing(self):
        sha = self.planned()
        before = self.snapshot()
        self.refused("migrate", "run", "--plan", sha)
        self.assertEqual(self.snapshot(), before)
        self.assertFalse(os.path.exists(os.path.join(self.home, "migrate", "run.json")))
        self.assertFalse(os.path.exists(os.path.join(self.home, "backups")))
        self.assertEqual(self.events("migrate"), [])

    def test_IF4_E_row3_import_works_after_refusal(self):
        sha = self.planned()
        self.refused("migrate", "run", "--plan", sha)
        got = self.run_import(sha)
        self.assertEqual(got["ledgers"][0]["imported"], 2)

    def test_IF4_E_row4_flag_before_run(self):
        sha = self.planned()
        self.refused("migrate", "--plan", sha, "run")
        self.assertEqual(self.entry_count(), 0)

    def test_IF4_E_row5_stale_hash(self):
        self.planned()
        self.refused("migrate", "run", "--plan", "1" * 64)
        self.assertEqual(self.entry_count(), 0)

    def test_IF4_E_row6_finished_import(self):
        sha = self.planned()
        self.run_import(sha)
        before = self.snapshot()
        self.refused("migrate", "run", "--plan", sha)
        self.assertEqual(self.snapshot(), before)

    def test_IF4_E_row7_new_pa_home_gets_only_base_files(self):
        sha = self.planned()
        new = os.path.join(self.t, "new")
        before = self.snapshot()
        self.refused("migrate", "run", "--plan", sha, PA_HOME=new)
        found = set()
        for base, dirs, files in os.walk(new):
            found.update(os.path.relpath(os.path.join(base, n), new) for n in dirs + files)
        common = os.path.join("stores", "common.db")
        found -= {common + "-shm", common + "-wal"}
        self.assertEqual(found, {"config.json", "logs", os.path.join("logs", "events.jsonl"), "migrate", "spool",
                                 "tmp", "stores", common})
        self.assertEqual(self.rows(os.path.join(new, common), "SELECT id FROM entries"), [])
        self.assertEqual(self.snapshot(), before)

    def test_IF4_E_row8_from_flag(self):
        sha = self.planned()
        self.refused("migrate", "run", "--plan", sha, "--from", os.path.join(self.state, "projects"))
        self.assertEqual(self.entry_count(), 0)

    def test_IF4_E_row9_empty_variable_imports(self):
        self.run_import(self.planned(), CLAUDECODE="")

    def test_IF4_E_row10_plan_works_in_chat(self):
        self.ledger(self.root, LEDGER)
        self.plan(**CHAT)

    def test_IF4_E_row11_status_works_in_chat(self):
        code, got = self.pa_json("migrate", "status", **CHAT)
        self.assertEqual(code, 0)
        self.assertIn("switch_ready", got)

    def test_IF4_E_row12_list_works_in_chat(self):
        self.assertEqual(self.pa("list", "--project", "ALL", **CHAT)[0], 0)

    def test_IF4_F_one_log_line_per_refusal(self):
        sha = self.planned()
        for count in (1, 2):
            seen = len(self.events())
            self.refused("migrate", "run", "--plan", sha)
            added = self.events()[seen:]
            self.assertEqual([e.get("rule") for e in added if e.get("ev") == "guard_deny"], ["migrate_in_chat"])
            self.assertEqual([e for e in added if e.get("ev") == "migrate"], [])
            self.assertEqual(len(added), 1)

    def test_IF4_F_log_line_in_pa_home_of_the_run(self):
        sha = self.planned()
        new = os.path.join(self.t, "new")
        self.refused("migrate", "run", "--plan", sha, PA_HOME=new)
        self.assertEqual([e.get("rule") for e in self.events("guard_deny", home=new)], ["migrate_in_chat"])
        self.assertEqual(self.events("guard_deny"), [])

    def refusal_reason(self, *args):
        code, got = self.pa_json(*args)
        self.assertEqual(code, 1)
        return got.get("reason")

    def test_IF4_G_no_plan_outside_chat(self):
        self.assertEqual(self.refusal_reason("migrate", "run", "--plan", "0" * 64), "no_plan")

    def test_IF4_G_plan_stale_outside_chat(self):
        self.planned()
        self.assertEqual(self.refusal_reason("migrate", "run", "--plan", "1" * 64), "plan_stale")


class ChatCommands(IfCase):
    def setUp(self):
        super().setUp()
        self.live()
        self.root = self.chat("never skip the changelog")

    def flagged(self, **extra):
        return self.save(self.root, "--kind", "task", "--text", "Skip the changelog", "--why", "The owner said so",
                         "--quote", "never skip the changelog", **extra)

    def test_IF4_G_save_works_in_chat_env(self):
        self.assertIn("id", self.flagged(**CHAT))

    def test_IF4_G_answer_works_in_chat_env(self):
        tag = self.flagged()["ask"]["tag"]
        self.answer_env = CHAT
        code, res = self.typed_answer((SID, self.root), tag, "yes", "Save")
        self.assertEqual((code, res.get("status")), (0, "applied"))


if __name__ == "__main__":
    unittest.main()
