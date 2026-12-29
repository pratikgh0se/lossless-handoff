"""Example test of step 1 of the work s7-base (contract clauses S7-A1, S7-A6 and S7-A7 of
.zenkai/s7-base/contract.md).

A move changes 2 or 3 store files, one after the other (LLD 2.1). When the program stops after the
first file, recovery must do the rest: it archives, with `moved_to`, each entry that a `links` row
with the source `move:<claim>` names. No command of this work makes a move, so the test seeds the
half-done state.

The binary before this work sets the claim to `done` and leaves the old entry `active`.
"""
import os
import sys
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from s7base_helper import S7Case, claim_id, content_hash  # noqa: E402

TEXT, WHY = "use postgres for the billing database", "the owner chose it"


class RecoveryExample(S7Case):
    def half_done_move(self, claim, age_s):
        """A move of AB-D1 into the common file that stopped after its first target file."""
        _, db = self.project("alpha-beta", "AB")
        self.entry(db, "AB-D1", TEXT, why=WHY)
        qid = self.question(db, "AB-D1", "0a1b2c3d")
        common = self.common_db()
        self.entry(common, "ALL-D1", TEXT, why=WHY, origin="move")
        self.claim(claim, age_s)
        self.applied(common, claim)
        self.move_link(common, "ALL-D1", "AB-D1", claim)
        return db, qid

    def test_s7a1_recovery_archives_the_old_entry_of_a_half_done_move(self):
        claim = claim_id(1)
        db, qid = self.half_done_move(claim, 31)
        self.nightly()
        old = self.entry_row(db, "AB-D1")
        self.assertEqual((old["status"], old["moved_to"], old["changed_at"]), ("archived", "ALL-D1", self.ago(0)))
        self.assertEqual(old["content_hash"], content_hash("rule", TEXT, WHY, "important", "archived"))
        self.assertEqual(self.one(db, "SELECT status FROM questions WHERE id = ?", (qid,)), "moot")
        self.assertTrue(self.has_applied(db, claim))
        self.assertEqual(self.consumed(claim), "done")
        self.assertEqual(self.entry_row(self.common_db(), "ALL-D1")["status"], "active")

    def test_s7a6_a_claim_of_29_seconds_stays(self):
        claim = claim_id(2)
        db, qid = self.half_done_move(claim, 29)
        self.nightly()
        self.assertEqual(self.consumed(claim), "claimed")
        self.assertEqual((self.entry_row(db, "AB-D1")["status"], self.has_applied(db, claim)), ("active", False))
        self.assertEqual(self.one(db, "SELECT status FROM questions WHERE id = ?", (qid,)), "pending")

    def test_s7a7_a_claim_that_no_file_applied_is_released(self):
        claim = claim_id(3)
        _, db = self.project("alpha-beta", "AB")
        self.entry(db, "AB-D1", TEXT, why=WHY)
        self.claim(claim, 31)
        self.nightly()
        self.assertIsNone(self.consumed(claim))
        self.assertEqual([e.get("claim") for e in self.events("claim_released")], [claim])
        self.assertEqual(self.entry_row(db, "AB-D1")["status"], "active")


if __name__ == "__main__":
    unittest.main()
