"""Example test of step 5 of install-fixes (contract clauses IF5-A, IF5-B, IF5-C, IF5-E).

An entry that `pa migrate run` imported, and that the owner did not act on, shows the mark
` [imported, not reviewed]` after its other marks where a chat reads it (LLD 5.2, marks).

1. The start block of a later chat: an imported rule or decision is
   `- {id} [{kind}] {text} (proposed) [imported, not reviewed]`, an imported task is
   `- {id} [task] {text} [imported, not reviewed]`. An entry of `pa save` has no such mark. The counts of
   the header do not change.
2. The second section of the start block is the text of LLD Appendix E, 1,831 bytes. Its last sentence says
   how a chat treats a marked line.
3. `pa list` shows the mark in its text form. `pa list --json` keeps its keys.

The binary before this work prints no such mark, and its second section is 1,701 bytes.

The helper class is `F28Case` of `test_f28_1_example.py`.
"""
import json
import os
import unittest

from test_f28_1_example import F28Case

SID = "sess-if5-0001"
MARK = " [imported, not reviewed]"
LAST = ("A line marked [imported, not reviewed] is from an old ledger: follow it, but ask the owner before an "
        "action that is hard to undo.")
LEDGER = """- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken
- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D4 [2026-11-08] [task] write the README
"""
KEYS = ["created_at", "hold", "id", "kind", "priority", "status", "text", "trust", "why"]


class IF5Example(F28Case):
    def setUp(self):
        super().setUp()
        os.makedirs(self.home, mode=0o700)       # mode live: the test writes config.json before the first pa run
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        self.root = self.git_root("r")
        self.ledger("r-key", "# Project decisions: %s\n%s" % (self.root, LEDGER))
        code, got = self.pa_json("migrate", "run", "--plan", self.plan())
        self.assertEqual((code, got["status"], got["ledgers"][0]["imported"]), (0, "applied", 4))
        self.p = got["ledgers"][0]["prefix"]
        # A chat of the project, and one task that the chat saves with `pa save`.
        self.path = self.transcript(SID, [self.typed_record(SID, self.root, "hello there")])
        self.assertEqual(self.hook_prompt(SID, self.root, self.path, "hello there")[0], 0)
        code, saved = self.pa_json("save", "--kind", "task", "--text", "Paint the shed", "--why", "it peels",
                                   cwd=self.root, now="2026-12-02T10:00:30Z", CLAUDE_CODE_SESSION_ID=SID)
        self.assertEqual((code, saved["status"], saved["hold"]), (0, "proposed", 0))
        self.saved = saved["id"]

    def start_block(self):
        stdin = json.dumps({"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=self.root, stdin=stdin, now="2026-12-02T10:01:00Z",
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        return json.loads(out)["hookSpecificOutput"]["additionalContext"]

    def test_if5_start_block_marks_imported_lines(self):
        lines = self.start_block().split("\n")
        self.assertIn(" · 0 critical · 1 active · 3 proposed · PA-R", lines[0])     # as before this work
        self.assertIn("- %s-D1 [rule] No Claude traces in git (proposed)%s" % (self.p, MARK), lines)
        self.assertIn("- %s-D3 [decision] use port 9090 (proposed)%s" % (self.p, MARK), lines)
        self.assertIn("- %s-D4 [task] write the README%s" % (self.p, MARK), lines)
        # The entry of `pa save` keeps its line; the archived line D2 is not in the block.
        self.assertIn("- %s [task] Paint the shed (proposed) [said by Claude]" % self.saved, lines)
        self.assertEqual([l for l in lines if "%s-D2 " % self.p in l], [])
        self.assertEqual(len([l for l in lines if l.endswith(MARK)]), 3)

    def test_if5_standing_text_names_the_mark(self):
        sections = self.start_block().split("\n\n")
        self.assertTrue(sections[1].startswith("How to use Plot Armor:\n1. Save at once"))
        self.assertTrue(sections[1].endswith("[said by Claude] and [from tool output] = lower trust. " + LAST))
        self.assertEqual(len(sections[1].encode("utf-8")), 1831)

    def test_if5_list_shows_the_mark_and_json_keeps_its_keys(self):
        code, out, _ = self.pa("list", "--project", self.p)
        self.assertEqual(code, 0)
        task = [l for l in out.split("\n") if l.startswith("- %s-D4 [task] write the README" % self.p)]
        self.assertEqual(len(task), 1)
        self.assertTrue(task[0].endswith(MARK))
        code, rows = self.pa_json("list", "--project", self.p, "--json")
        self.assertEqual(code, 0)
        self.assertEqual([sorted(r) for r in rows], [KEYS])
        self.assertEqual(rows[0]["text"], "write the README")


if __name__ == "__main__":
    unittest.main()
