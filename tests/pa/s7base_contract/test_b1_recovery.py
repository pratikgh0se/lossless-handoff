"""Hidden tests of step 1 (S7-A): claim recovery."""
import fcntl
import os
import sys
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from s7base_helper import S7Case, claim_id, row_hash  # noqa: E402

TEXT, WHY = "keep the ledger append only", "audits need the history"
CHANGED = ("status", "hold", "moved_to", "changed_at", "content_hash", "changed_chain", "status_source")
TABLES = ("entries", "questions", "conflicts", "links", "applied")


class Recovery(S7Case):
    def setUp(self):
        super().setUp()
        self.tick(3600)
        self.root, self.p = self.project("pine-row", "PR", 2)
        _, self.q = self.project("quay-side", "QS", 3)
        self.common = self.common_db()

    # ---- seeds ----------------------------------------------------------------
    def old(self, db, entry_id, **cols):
        self.entry(db, entry_id, TEXT, why=WHY, **cols)

    def new(self, db, entry_id, claim, olds):
        """The first target of a move or merge: the new entry, applied(claim) and one move link each."""
        self.entry(db, entry_id, TEXT, why=WHY, origin="move", changed_chain="pane",
                   status_source="popup:owner-7")
        self.applied(db, claim)
        for old_id in olds:
            self.move_link(db, entry_id, old_id, claim)

    def move(self, new_db, new_id, old_db, old_id, n=1, age=31, **cols):
        claim = claim_id(n)
        self.old(old_db, old_id, **cols)
        self.claim(claim, age)
        self.new(new_db, new_id, claim, [old_id])
        return claim

    def into_common(self, **kw):
        return self.move(self.common, "ALL-D1", self.p, "PR-D1", **kw)

    def merge(self, case1, age=31):
        claim = claim_id(4)
        if case1:
            self.old(self.p, "PR-D1", status="archived", moved_to="ALL-D1")
            self.applied(self.p, claim)
        else:
            self.old(self.p, "PR-D1")
        self.old(self.q, "QS-D1")
        self.claim(claim, age)
        self.new(self.common, "ALL-D1", claim, ["PR-D1", "QS-D1"])
        return claim

    # ---- readers --------------------------------------------------------------
    def stores(self):
        folder = os.path.join(self.home, "stores")
        return [os.path.join(folder, n) for n in sorted(os.listdir(folder)) if n.endswith(".db")]

    def state(self):
        data = {(db, t): self.rows(db, "SELECT * FROM %s ORDER BY 1, 2" % t) for db in self.stores() for t in TABLES}
        data["consumed"] = self.rows(self.common, "SELECT * FROM consumed ORDER BY claim")
        return data

    def assert_archived(self, db, entry_id, before, new_db, new_id):
        row, new = self.entry_row(db, entry_id), self.entry_row(new_db, new_id)
        self.assertEqual((row["status"], row["hold"], row["moved_to"], row["changed_at"]),
                         ("archived", 0, new_id, self.ago(0)))
        self.assertEqual(row["content_hash"], row_hash(row))
        self.assertEqual((row["changed_chain"], row["status_source"]), (new["changed_chain"], new["status_source"]))
        self.assertEqual({k: v for k, v in row.items() if k not in CHANGED},
                         {k: v for k, v in before.items() if k not in CHANGED})

    def check_move(self, new_db, new_id, old_db, old_id):
        claim = self.move(new_db, new_id, old_db, old_id)
        qid = self.question(old_db, old_id, "1b2c3d4e")
        before, new_before = self.entry_row(old_db, old_id), self.entry_row(new_db, new_id)
        self.nightly()
        self.assert_archived(old_db, old_id, before, new_db, new_id)
        question = self.rows(old_db, "SELECT status, answered_at FROM questions WHERE id = ?", (qid,))[0]
        self.assertEqual((question["status"], question["answered_at"]), ("moot", self.ago(0)))
        self.assertTrue(self.has_applied(old_db, claim))
        self.assertEqual(self.consumed(claim), "done")
        self.assertEqual(self.entry_row(new_db, new_id), new_before)

    # ---- S7-A1 to A5 ------------------------------------------------------------
    def test_s7a1_half_done_move_into_common_is_finished(self):
        self.check_move(self.common, "ALL-D1", self.p, "PR-D1")

    def test_s7a2_half_done_move_out_of_common_is_finished(self):
        self.check_move(self.p, "PR-D1", self.common, "ALL-D1")

    def test_s7a3_half_done_move_between_two_projects_is_finished(self):
        self.check_move(self.q, "QS-D1", self.p, "PR-D1")

    def test_s7a4_merge_with_one_entry_left_is_finished(self):
        claim = self.merge(case1=True)
        done, left = self.entry_row(self.p, "PR-D1"), self.entry_row(self.q, "QS-D1")
        self.nightly()
        self.assert_archived(self.q, "QS-D1", left, self.common, "ALL-D1")
        self.assertTrue(self.has_applied(self.q, claim))
        self.assertEqual(self.entry_row(self.p, "PR-D1"), done)
        self.assertEqual(self.consumed(claim), "done")

    def test_s7a4_merge_with_both_entries_left_is_finished_in_one_run(self):
        self.merge(case1=False)
        one, two = self.entry_row(self.p, "PR-D1"), self.entry_row(self.q, "QS-D1")
        self.nightly()
        self.assert_archived(self.p, "PR-D1", one, self.common, "ALL-D1")
        self.assert_archived(self.q, "QS-D1", two, self.common, "ALL-D1")

    def check_proposed(self, hold):
        claim = self.into_common(status="proposed", hold=hold)
        self.nightly()
        row = self.entry_row(self.p, "PR-D1")
        self.assertEqual((row["status"], row["moved_to"]), ("archived", "ALL-D1"))
        self.assertEqual(self.consumed(claim), "done")

    def test_s7a5_proposed_old_entry_is_archived(self):
        self.check_proposed(0)

    def test_s7a5_held_proposed_old_entry_is_archived(self):
        self.check_proposed(1)

    def check_ended(self, status):
        claim = self.into_common(status=status)
        before = self.entry_row(self.p, "PR-D1")
        self.nightly()
        self.assertEqual(self.entry_row(self.p, "PR-D1"), before)
        self.assertEqual(self.consumed(claim), "done")

    def test_s7a5_archived_old_entry_keeps_each_column(self):
        self.check_ended("archived")

    def test_s7a5_rejected_old_entry_keeps_each_column(self):
        self.check_ended("rejected")

    # ---- S7-A6 to A8 ------------------------------------------------------------
    def test_s7a6_claim_of_29_seconds_stays(self):
        self.into_common(age=29)
        self.question(self.p, "PR-D1", "2c3d4e5f")
        before = self.state()
        self.nightly()
        self.assertEqual(self.state(), before)

    def lock(self, claim):
        folder = os.path.join(self.home, "tmp", "claims")
        os.makedirs(folder, mode=0o700, exist_ok=True)
        handle = os.fdopen(os.open(os.path.join(folder, claim + ".lock"), os.O_CREAT | os.O_RDWR, 0o600), "r+")
        self.addCleanup(handle.close)
        fcntl.flock(handle, fcntl.LOCK_EX)
        return handle

    def test_s7a6_claim_with_a_live_lock_stays(self):
        claim = self.into_common()
        self.lock(claim)
        before = self.state()
        self.nightly()
        self.assertEqual(self.state(), before)

    def test_s7a6_claim_is_finished_after_the_lock_is_free(self):
        claim = self.into_common()
        handle = self.lock(claim)
        before = self.entry_row(self.p, "PR-D1")
        self.nightly()
        fcntl.flock(handle, fcntl.LOCK_UN)
        self.tick()
        self.nightly()
        self.assert_archived(self.p, "PR-D1", before, self.common, "ALL-D1")
        self.assertEqual(self.consumed(claim), "done")

    def test_s7a7_claim_with_no_applied_row_is_released(self):
        claim = claim_id(7)
        self.old(self.p, "PR-D1")
        self.old(self.p, "PR-D2")
        self.question(self.p, "PR-D1", "3d4e5f6a")
        self.conflict(self.p, "C1", ("PR-D2", "PR-D1"))
        self.claim(claim, 31)
        before = self.state()
        self.nightly()
        after = self.state()
        self.assertIsNone(self.consumed(claim))
        self.assertEqual([e.get("claim") for e in self.events("claim_released")], [claim])
        for key in before:
            if key != "consumed" and key[1] in ("entries", "questions", "conflicts"):
                self.assertEqual(after[key], before[key])

    def test_s7a8_applied_claim_with_no_move_link_is_done(self):
        claim = claim_id(8)
        self.old(self.p, "PR-D1")
        self.claim(claim, 31)
        self.applied(self.p, claim)
        before = self.entry_row(self.p, "PR-D1")
        self.nightly()
        self.assertEqual(self.consumed(claim), "done")
        self.assertEqual(self.entry_row(self.p, "PR-D1"), before)

    def check_other_link(self, source):
        claim = self.into_common()
        self.old(self.p, "PR-D2")
        self.execute(self.common, "INSERT INTO links (from_id, to_id, type, created_at, source) "
                     "VALUES ('ALL-D1', 'PR-D2', 'replaces', ?, ?)", (self.ago(31), source))
        before = self.entry_row(self.p, "PR-D2")
        self.nightly()
        self.assertEqual(self.consumed(claim), "done")
        self.assertEqual(self.entry_row(self.p, "PR-D2"), before)

    def test_s7a8_replaces_row_of_an_owner_answer_is_left_alone(self):
        self.check_other_link("popup:answer-3")

    def test_s7a8_move_link_of_another_claim_is_left_alone(self):
        self.check_other_link("move:" + claim_id(99))

    # ---- S7-A9 to A12 -------------------------------------------------------------
    def test_s7a9_recovery_closes_no_conflict(self):
        _, third = self.project("elm-yard", "EY", 4)
        self.into_common()
        self.old(self.p, "PR-D2")
        self.old(third, "EY-D1")
        self.conflict(self.p, "C1", ("PR-D2", "PR-D1"))
        self.conflict(self.p, "C2", ("PR-D1", "PR-D2"), age_s=5)
        self.conflict(third, "C1", ("EY-D1", "PR-D1"))
        self.nightly()
        for db, cid in ((self.p, "C1"), (self.p, "C2"), (third, "C1")):
            row = self.rows(db, "SELECT status, closed_at FROM conflicts WHERE id = ?", (cid,))[0]
            self.assertEqual((row["status"], row["closed_at"]), ("open", None))
        self.assertEqual(self.entry_row(self.p, "PR-D1")["status"], "archived")

    def test_s7a10_save_finishes_the_move_too(self):
        chat = self.chat(self.root)
        self.say(chat, "carry on with the ledger")
        claim = self.into_common()
        qid = self.question(self.p, "PR-D1", "4e5f6a7b")
        before = self.entry_row(self.p, "PR-D1")
        code, _, _ = self.cmd(chat, "save", "--kind", "task", "--text", "draft the quarterly report outline")
        self.assertEqual(code, 0)
        self.assert_archived(self.p, "PR-D1", before, self.common, "ALL-D1")
        self.assertEqual(self.one(self.p, "SELECT status FROM questions WHERE id = ?", (qid,)), "moot")
        self.assertTrue(self.has_applied(self.p, claim))
        self.assertEqual(self.consumed(claim), "done")

    def check_later_runs(self):
        self.nightly()
        before, released = self.state(), len(self.events("claim_released"))
        for _ in range(2):
            self.tick(60)
            self.nightly()
            self.assertEqual(self.state(), before)
        self.assertEqual(len(self.events("claim_released")), released)

    def test_s7a11_later_runs_change_nothing_after_a_move(self):
        claim = self.into_common()
        self.check_later_runs()
        self.assertEqual(self.consumed(claim), "done")

    def test_s7a11_later_runs_change_nothing_after_a_merge(self):
        claim = self.merge(case1=True)
        self.check_later_runs()
        self.assertEqual(self.consumed(claim), "done")

    def test_s7a11_later_runs_change_nothing_after_a_release(self):
        self.old(self.p, "PR-D1")
        self.claim(claim_id(7), 31)
        self.check_later_runs()
        self.assertEqual(len(self.events("claim_released")), 1)

    def test_s7a11_two_stale_claims_get_their_own_results(self):
        moved = self.into_common()
        lost = claim_id(12)
        self.claim(lost, 45)
        self.nightly()
        self.assertEqual((self.consumed(moved), self.consumed(lost)), ("done", None))
        self.assertEqual(self.entry_row(self.p, "PR-D1")["status"], "archived")
        self.assertEqual([e.get("claim") for e in self.events("claim_released")], [lost])

    def check_i21(self):
        self.nightly()
        where = {}
        for db in self.stores():
            prefix = self.one(db, "SELECT v FROM meta WHERE k = 'prefix'") if db != self.common else "ALL"
            for row in self.rows(db, "SELECT id, moved_to FROM entries"):
                self.assertNotIn(row["id"], where)
                self.assertEqual(row["id"].rsplit("-D", 1)[0], prefix)
                where[row["id"]] = (db, row["moved_to"])
        for db, moved_to in where.values():
            if moved_to is not None:
                self.assertIn(moved_to, where)
                self.assertNotEqual(where[moved_to][0], db)
        stale = self.rows(self.common, "SELECT claim FROM consumed WHERE state = 'claimed' AND ts < ?", (self.ago(60),))
        self.assertEqual(stale, [])

    def test_s7a12_invariant_holds_after_a_move_into_common(self):
        self.into_common(age=90)
        self.check_i21()

    def test_s7a12_invariant_holds_after_a_move_out_of_common(self):
        self.move(self.p, "PR-D1", self.common, "ALL-D1", age=90)
        self.check_i21()

    def test_s7a12_invariant_holds_after_a_move_between_projects(self):
        self.move(self.q, "QS-D1", self.p, "PR-D1", age=90)
        self.check_i21()

    def test_s7a12_invariant_holds_after_a_merge(self):
        self.merge(case1=False, age=90)
        self.check_i21()


if __name__ == "__main__":
    unittest.main()
