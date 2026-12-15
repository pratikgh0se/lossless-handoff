"""Example test of step 2 of f6-run2-hardening (contract clauses H2-A, H2-C, H2-D; rulings U3, U4).

`pa ask` refuses question_closed for a pending question whose own entry is archived or
rejected, as `pa answer` does. For a value that is the id of one question and the tag of
another, `pa ask` shows the question that `pa answer` picks: the pending one, and of two
pending ones the one with the highest id.
"""
import unittest

from pa_harness import PaCase

SID = "sess-0001"
# Two saves that each give a held flag question (no shared content token of quote and text).
SAVES = (("handle that housekeeping item", "rotate nginx access logs weekly"),
         ("sort out the other chore", "prune stale docker images monthly"))
CLOSED = {"status": "refused", "reason": "question_closed"}


def now(sec):
    return "2026-12-02T10:%02d:%02dZ" % (sec // 60, sec % 60)


class F6Step2Example(PaCase):
    def held_question(self, root, n):
        """A proposed entry with hold 1 and its pending question. Returns the ask object of G.2."""
        said, text = SAVES[n]
        self.typed_owner_input(SID, root, said, prompt_id="p%d" % n)
        code, res = self.pa_json("save", "--kind", "rule", "--text", text, "--why", "keeps things tidy",
                                 "--quote", said, cwd=root, now=now(10 + n), CLAUDE_CODE_SESSION_ID=SID)
        self.assertEqual((code, res["status"], res["hold"]), (0, "proposed", 1))
        return res["ask"]

    def shown(self, root, ref):
        """`pa ask <ref>`: the question text of the pop-up input, or the refusal object."""
        code, res = self.pa_json("ask", ref, cwd=root, now=now(30))
        if code == 0:
            self.assertEqual(len(res["questions"]), 1)
            return res["questions"][0]["question"]
        self.assertEqual(code, 1)
        return res

    def picked_by_answer(self, root, ref):
        """The question that `pa answer <ref>` works on: the question_id of its `answer` log line."""
        before = len(self.events("answer"))
        code, res = self.pa_json("answer", ref, "--choice", "Save", "--quote", "words nobody typed here",
                                 cwd=root, now=now(40), CLAUDE_CODE_SESSION_ID=SID)
        self.assertEqual((code, res["status"]), (1, "refused"))
        lines = self.events("answer")
        self.assertEqual(len(lines), before + 1)
        return lines[-1]["question_id"], res["reason"]

    def test_h2_ask_refuses_a_question_whose_entry_is_not_live(self):
        root = self.git_root("lossless-handoff")
        ask = self.held_question(root, 0)
        db = self.project_db(root)
        self.assertEqual(self.shown(root, ask["tag"]), ask["text"])   # proposed: the pop-up input

        for status in ("archived", "rejected"):
            self.execute(db, "UPDATE entries SET status = ?, hold = 0", (status,))
            self.assertEqual(self.rows(db, "SELECT status FROM questions"), [{"status": "pending"}])
            for ref in (ask["tag"], ask["question_id"]):
                self.assertEqual(self.shown(root, ref), CLOSED, "%s entry, ref %s" % (status, ref))
            self.assertEqual(self.picked_by_answer(root, ask["tag"]), (ask["question_id"], "question_closed"))

        # An active entry with a pending question is still asked.
        self.execute(db, "UPDATE entries SET status = 'active'")
        self.assertEqual(self.shown(root, ask["tag"]), ask["text"])
        # `pa ask` writes nothing.
        self.assertEqual(self.rows(db, "SELECT status FROM questions"), [{"status": "pending"}])

    def test_h2_ask_shows_the_question_that_answer_picks(self):
        root = self.git_root("lossless-handoff")
        one, two = self.held_question(root, 0), self.held_question(root, 1)
        db = self.project_db(root)
        self.assertLess(one["question_id"], two["question_id"])
        # The value `ref` is the id of question one and the tag of question two.
        ref = one["question_id"]
        self.execute(db, "UPDATE questions SET tag = ? WHERE id = ?", (ref, two["question_id"]))

        def set_status(question, status):
            self.execute(db, "UPDATE questions SET status = ? WHERE id = ?", (status, question["question_id"]))

        # Both pending: the highest id.
        self.assertEqual(self.picked_by_answer(root, ref), (two["question_id"], "quote_not_found"))
        self.assertEqual(self.shown(root, ref), two["text"])
        # Only question one is pending.
        set_status(two, "answered")
        self.assertEqual(self.picked_by_answer(root, ref), (one["question_id"], "quote_not_found"))
        self.assertEqual(self.shown(root, ref), one["text"])
        # Only question two is pending.
        set_status(one, "moot")
        set_status(two, "pending")
        self.assertEqual(self.picked_by_answer(root, ref), (two["question_id"], "quote_not_found"))
        self.assertEqual(self.shown(root, ref), two["text"])
        # None is pending.
        set_status(two, "answered")
        self.assertEqual(self.picked_by_answer(root, ref), (two["question_id"], "question_closed"))
        self.assertEqual(self.shown(root, ref), CLOSED)


if __name__ == "__main__":
    unittest.main()
