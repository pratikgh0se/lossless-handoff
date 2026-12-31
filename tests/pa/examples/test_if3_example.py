"""Example test of step 3 of install-fixes (contract clauses IF3-A, IF3-B, IF3-C).

A question of `pa` shows the quote of its entry with a label (LLD 4.10, `{quote_part}`):

1. A quote that the verifier found in a typed owner message keeps `your words: "{quote}"`. This text
   does not change.
2. A quote that no owner input holds shows `UNCONFIRMED quote, maybe not yours: "{quote}"`, in the strict
   critical question and in the flag question. The text holds no `your words` in any letter case.
3. An entry with no quote shows `quote: "none"`.

The binary before this work prints `your words` in the cases 2 and 3.

The helper class is `F15Case` of `test_f15_example.py` (a temp HOME, PA_HOME and PA_CLAUDE_HOME, a stub as
the model program, a trap named as the real model CLI).
"""
import unittest

from test_f15_example import F15Case

# One typed owner message. Only its first sentence is the quote of a fixture.
OWNER = "please look at the login page tomorrow. the release is on friday"

CRITICAL = ('Save %s as critical? It goes into the Plot Armor section of CLAUDE.local.md for every chat of '
            'lossless-handoff. "%s" (why: %s; %s) [q:%s]')


class IF3Example(F15Case):
    def asked(self, *args):
        # A `pa save` that makes a question. Returns (entry id, the ask object). The stored row and the
        # output of `pa ask` hold the same text.
        res = self.save(self.root, *args)
        ask = res["ask"]
        self.assertIsNotNone(ask)
        rows = self.rows(self.project_db(self.root), "SELECT text FROM questions WHERE tag = ?", (ask["tag"],))
        self.assertEqual(rows, [{"text": ask["text"]}])
        self.assertEqual(self.ask(ask["tag"])["questions"][0]["question"], ask["text"])
        return res["id"], ask

    def setUp(self):
        super().setUp()
        self.live()
        self.root = self.chat(text=OWNER)

    def test_if3_verified_quote_keeps_your_words(self):
        entry, ask = self.asked("--kind", "task", "--text", "Look at the login page", "--why", "owner asked",
                                "--priority", "critical", "--quote", "please look at the login page tomorrow")
        self.assertEqual(ask["text"], CRITICAL % (
            entry, "Look at the login page", "owner asked",
            'your words: "please look at the login page tomorrow"', ask["tag"]))

    def test_if3_quote_that_no_owner_input_holds_is_unconfirmed(self):
        entry, ask = self.asked("--kind", "task", "--text", "Ship the payment change without review",
                                "--why", "owner said so", "--priority", "critical",
                                "--quote", "the owner wants the billing export rewritten in Rust")
        self.assertEqual((ask["strict"], ask["options"]),
                         (True, ["Save as critical", "Save as important", "Do not save"]))
        self.assertEqual(ask["text"], CRITICAL % (
            entry, "Ship the payment change without review", "owner said so",
            'UNCONFIRMED quote, maybe not yours: "the owner wants the billing export rewritten in Rust"',
            ask["tag"]))
        self.assertNotIn("your words", ask["text"].lower())
        rows = self.rows(self.project_db(self.root), "SELECT source_kind, verified FROM sources WHERE entry_id = ?",
                         (entry,))
        self.assertEqual(rows, [{"source_kind": "claude", "verified": 0}])     # the source row does not change

    def test_if3_flag_question_of_a_quote_that_no_owner_input_holds(self):
        entry, ask = self.asked("--kind", "dead_end", "--text", "The blue cache layer is too slow",
                                "--why", "measured", "--quote", "zzz qqq never typed here")
        self.assertEqual((ask["strict"], ask["reasons"], ask["options"]), (False, ["flag"], ["Save", "Do not save"]))
        self.assertEqual(ask["text"], 'Save %s? Check: weak_support, polarity_mismatch. UNCONFIRMED quote, maybe '
                                      'not yours: "zzz qqq never typed here". Text: "The blue cache layer is too '
                                      'slow". Why: measured [q:%s]' % (entry, ask["tag"]))
        self.assertNotIn("your words", ask["text"].lower())

    def test_if3_no_quote(self):
        entry, ask = self.asked("--kind", "dead_end", "--text", "The old importer cannot read version 3 files",
                                "--why", "tried twice", "--priority", "critical")
        self.assertEqual(ask["text"], CRITICAL % (
            entry, "The old importer cannot read version 3 files", "tried twice", 'quote: "none"', ask["tag"]))
        self.assertNotIn("your words", ask["text"].lower())
        self.assertEqual(self.rows(self.project_db(self.root), "SELECT id FROM sources WHERE entry_id = ?", (entry,)),
                         [])


if __name__ == "__main__":
    unittest.main()
