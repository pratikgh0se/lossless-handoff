"""Example test of step 6 (contract clauses S6-A, S6-C, S6-D)."""
import json
import re
import unittest

from pa_harness import PaCase

TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
OWNER = "always run the smoke test before each release"


class S6Example(PaCase):
    def setUp(self):
        super().setUp()
        self.root = self.git_root("lossless-handoff")
        self.sid = "sess-0001"
        self.typed_owner_input(self.sid, self.root, OWNER)

    def save(self, kind):
        return self.pa_json("save", "--kind", kind, "--text", TEXT, "--why", WHY, "--quote", OWNER,
                            "--priority", "important" if kind == "decision" else "critical",
                            cwd=self.root, CLAUDE_CODE_SESSION_ID=self.sid)

    def test_s6_second_save_of_the_same_text_is_a_duplicate(self):
        code, first = self.save("decision")
        self.assertEqual((code, first["status"], first["id"]), (0, "proposed", "LH-D1"))
        code, second = self.save("decision")
        self.assertEqual(code, 0)
        self.assertEqual(second["status"], "duplicate")
        self.assertEqual(second["id"], "LH-D1")
        self.assertEqual(self.rows(self.project_db(self.root), "SELECT id FROM entries"), [{"id": "LH-D1"}])

    def test_s6_critical_save_is_held_with_the_strict_question(self):
        code, res = self.save("rule")
        self.assertEqual(code, 0)
        self.assertEqual(res["status"], "proposed")
        self.assertEqual(res["priority"], "critical")
        self.assertEqual(res["hold"], 1)
        self.assertEqual(res["delivered"], "after_answer")
        ask = res["ask"]
        self.assertRegex(ask["tag"], r"^[0-9a-f]{8}$")
        self.assertEqual(ask["reasons"], ["critical"])
        self.assertIs(ask["strict"], True)
        self.assertEqual(ask["options"], ["Save as critical", "Save as important", "Do not save"])
        self.assertEqual(
            ask["text"],
            'Save LH-D1 as critical? It goes into the Plot Armor section of CLAUDE.local.md for every chat of '
            'lossless-handoff. "%s" (why: %s; your words: "%s") [q:%s]' % (TEXT, WHY, OWNER, ask["tag"]))

        entry = self.rows(self.project_db(self.root), "SELECT status, hold FROM entries WHERE id = 'LH-D1'")
        self.assertEqual(entry, [{"status": "proposed", "hold": 1}])

        code, shown = self.pa_json("ask", ask["tag"], cwd=self.root)
        self.assertEqual(code, 0)
        self.assertEqual(shown, {"questions": [{
            "question": ask["text"], "header": "Plot Armor", "multiSelect": False,
            "options": [{"label": label, "description": ""} for label in ask["options"]]}]})


if __name__ == "__main__":
    unittest.main()
