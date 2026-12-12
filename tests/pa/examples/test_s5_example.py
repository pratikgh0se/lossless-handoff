"""Example test of step 5 (contract clauses S5-B, S5-D, S5-G)."""
import os
import unittest

from pa_harness import PaCase, mode

TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
OWNER = "from this point run the smoke test before each release, please"


class S5Example(PaCase):
    def setUp(self):
        super().setUp()
        self.root = self.git_root("lossless-handoff")
        self.sid = "sess-0001"
        self.typed_owner_input(self.sid, self.root, OWNER)

    def save(self, quote, text=TEXT):
        return self.pa_json("save", "--kind", "decision", "--text", text, "--why", WHY, "--quote", quote,
                            cwd=self.root, CLAUDE_CODE_SESSION_ID=self.sid)

    def test_s5_quote_in_owner_words_is_saved_as_proposed(self):
        code, res = self.save("run the smoke test before each release")
        self.assertEqual(code, 0)
        self.assertEqual(res["status"], "proposed")
        self.assertEqual(res["id"], "LH-D1")
        self.assertEqual(res["file"], "LH")
        self.assertEqual(res["priority"], "important")
        self.assertEqual(res["hold"], 0)
        self.assertEqual(res["delivered"], "now")
        self.assertIs(res["verifier"]["quote_found"], True)
        self.assertEqual(res["verifier"]["source_id"], "prompt:p1")
        self.assertEqual(res["verifier"]["flags"], [])

        db = self.project_db(self.root)
        self.assertEqual(mode(db), 0o600)
        rows = self.rows(db, "SELECT id, status, trust, origin, tokens, neg FROM entries")
        self.assertEqual(rows, [{"id": "LH-D1", "status": "proposed", "trust": "owner", "origin": "pa_save",
                                 "tokens": "befor releas run smok test", "neg": 0}])
        self.assertEqual(self.rows(db, "SELECT source_id, source_kind, verified FROM sources"),
                         [{"source_id": "prompt:p1", "source_kind": "typed", "verified": 1}])
        self.assertEqual(self.rows(self.common_db(), "SELECT confirmed FROM owner_inputs"), [{"confirmed": 1}])

        self.assertEqual(len(self.events("save")), 1)
        with open(os.path.join(self.home, "logs", "events.jsonl"), encoding="utf-8") as f:
            log = f.read()
        self.assertNotIn(TEXT, log)
        self.assertNotIn("smoke test", log)

    def test_s5_quote_that_the_owner_did_not_type_is_refused(self):
        code, res = self.save("the owner approved a deploy on Friday")
        self.assertEqual(code, 1)
        self.assertEqual(res["status"], "refused")
        self.assertEqual(res["reason"], "quote_not_found")
        self.assertIsNone(res["id"])
        self.assertEqual(res["delivered"], "never")
        db = self.project_db(self.root)
        if os.path.exists(db):
            self.assertEqual(self.rows(db, "SELECT id FROM entries"), [])


if __name__ == "__main__":
    unittest.main()
