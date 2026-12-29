"""Example test of step 3 of the work s7-base (contract clauses S7-H1, S7-H8 and S7-H12 of
.zenkai/s7-base/contract.md).

`pa handoff write` stores one open handoff note for each project and author chain (LLD 6.2) and prints
the paste-ready prompt of LLD 6.3. Another chat of the project gets the note at its next message.

The binary before this work has no `handoff` command: it exits 2.
"""
import os
import sys
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from s7base_helper import S7Case, content_hash  # noqa: E402

TITLE, DONE, NEXT, VERIFY = "Finish the parser", "The lexer is done.", "Write the parser tests", "go test ./parser"
PROMPT = "\n".join([
    "Continue the work from Plot Armor handoff AB-D1 (project alpha-beta).",
    "Goal: " + TITLE,
    "Done so far: " + DONE,
    "Next step: " + NEXT,
    "Check with: " + VERIFY,
    "First run: pa show AB-D1",
    "When you finish the next step, run: pa handoff done AB-D1",
])


class HandoffExample(S7Case):
    def written(self):
        """Chat A of project AB writes one note. Chat B started before that."""
        root, db = self.project("alpha-beta", "AB")
        a, b = self.chat(root), self.chat(root)
        self.say(a, "work on the parser")
        self.start(b)
        code, got = self.cmd_json(a, "handoff", "write", "--title", TITLE, "--done", DONE, "--next", NEXT,
                                  "--verify", VERIFY)
        return db, a, b, code, got

    def test_s7h1_write_stores_one_open_note_and_prints_the_prompt(self):
        db, a, _, code, got = self.written()
        self.assertEqual((code, got["status"], got["id"], got["rev"]), (0, "created", "AB-D1", 1))
        entry = self.entry_row(db, "AB-D1")
        text = TITLE + ": " + NEXT
        self.assertEqual([entry[k] for k in ("kind", "priority", "status", "trust", "origin", "text", "rev")],
                         ["handoff", "important", "active", "claude", "handoff", text, 1])
        self.assertEqual(entry["content_hash"], content_hash("handoff", text, "", "important", "active"))
        note = self.rows(db, "SELECT * FROM handoff_notes")
        self.assertEqual([(n["entry_id"], n["title"], n["done_so_far"], n["next_step"], n["verify"], n["refs"],
                           n["state"], n["author_chain"]) for n in note],
                         [("AB-D1", TITLE, DONE, NEXT, VERIFY, "", "open", self.chain(a))])
        self.assertEqual(got["prompt"], PROMPT)
        self.assertEqual(self.pa("handoff", "prompt", "AB-D1")[:2], (0, PROMPT + "\n"))

    def test_s7h12_another_chat_of_the_project_gets_the_note_once(self):
        _, a, b, code, _ = self.written()
        self.assertEqual(code, 0)
        block = self.say(b, "go on")
        line = ("- AB-D1 [handoff by Claude, not owner-confirmed] from chat %s (0m): %s. Next: %s. Check: %s. "
                "When done: pa handoff done AB-D1" % (self.chain(a)[:8], TITLE, NEXT, VERIFY))
        self.assertEqual(block.split("\n")[2:], [line])
        self.assertEqual(self.say(b, "go on with it"), "")
        self.assertEqual(self.say(a, "and now"), "")


if __name__ == "__main__":
    unittest.main()
