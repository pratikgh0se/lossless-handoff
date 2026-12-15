"""Step 1: claim recovery retires the old entry only in the file of its prefix (U2, H1-A to H1-H)."""
import hashlib
import os
import unittest

import f6_helper as h

CLAIM = "01ARZ3NDEKTSV4RRFFQ69G5FA1"
SOURCE = "popup:toolu_90:0"
QID = "01ARZ3NDEKTSV4RRFFQ69G5FQ1"


class Retire(h.PaCase):
    def setUp(self):
        super().setUp()
        self.lh = self.make_project()
        self.xx = self.seed_project(self.git_root("other"), "XX", 3)

    def plant(self, f, new_id, old_id, status="use_new", ts=h.CLAIM_TS, applied=True, new_num=50):
        self.seed_entry(f, new_id, 1 if f == self.common_db() else 2, new_num, changed_chain="chain-of-new")
        self.seed_conflict(f, "C1", new_id, old_id, status=status, source=SOURCE)
        if ts != h.CLAIM_TS:
            self.execute(f, "UPDATE conflicts SET closed_at=? WHERE id='C1'", (ts,))
        if applied:
            self.insert(f, "applied", claim=CLAIM, ts=ts)
        self.insert(self.common_db(), "consumed", source_id=SOURCE, command="answer", target="*", ts=ts,
                    state="claimed", claim=CLAIM)

    def claims(self):
        return [r["state"] for r in self.rows(self.common_db(), "SELECT state FROM consumed WHERE claim=?", (CLAIM,))]

    def nightly(self):
        code, out, _ = self.pa("nightly", "--no-backup")
        self.assertEqual((code, out), (0, ""))

    def assert_retired(self, db, before, status, now=h.NOW_MS):
        after = self.entry(db, before["id"])
        digest = "|".join(str(x) for x in (after["kind"], after["text"], after["why"], after["priority"],
                                           status, 0, after["rev"]))
        self.assertEqual(
            (after["status"], after["hold"], after["changed_at"], after["changed_chain"], after["status_source"],
             after["content_hash"]),
            (status, 0, now, "chain-of-new", SOURCE, hashlib.sha256(digest.encode("utf-8")).hexdigest()))

    def assert_done(self):
        self.assertEqual(self.claims(), ["done"])
        self.assertEqual(self.events("claim_released"), [])

    # H1-A, H1-B
    def test_h1_a_b_prefix_file_retired_other_project_file_kept(self):
        self.seed_entry(self.lh, "LH-D1", 2, 1, hold=1)
        self.seed_entry(self.xx, "LH-D1", 2, 1)
        self.plant(self.common_db(), "ALL-D1", "LH-D1")
        before, other = self.entry(self.lh, "LH-D1"), self.dump(self.xx)
        self.nightly()
        self.assert_done()
        self.assert_retired(self.lh, before, "archived")
        self.assertEqual(self.dump(self.xx), other)

    def test_h1_b_same_id_in_common_file_kept(self):
        self.seed_entry(self.lh, "LH-D1", 2, 1)
        self.seed_entry(self.common_db(), "LH-D1", 2, 2)
        self.plant(self.common_db(), "ALL-D1", "LH-D1")
        before, other = self.entry(self.lh, "LH-D1"), self.entry(self.common_db(), "LH-D1")
        self.nightly()
        self.assert_done()
        self.assert_retired(self.lh, before, "archived")
        self.assertEqual(self.entry(self.common_db(), "LH-D1"), other)

    def test_h1_b_prefix_file_without_the_id_other_file_kept(self):
        self.seed_entry(self.xx, "LH-D1", 2, 1)
        self.plant(self.common_db(), "ALL-D1", "LH-D1")
        lh, other = self.dump(self.lh), self.dump(self.xx)
        self.nightly()
        self.assert_done()
        self.assertEqual((self.dump(self.lh), self.dump(self.xx)), (lh, other))

    def test_h1_b_proposed_entry_of_other_file_kept(self):
        self.seed_entry(self.lh, "LH-D1", 2, 1)
        self.seed_entry(self.xx, "LH-D1", 2, 1, status="proposed", hold=1)
        self.plant(self.common_db(), "ALL-D1", "LH-D1")
        before, other = self.entry(self.lh, "LH-D1"), self.dump(self.xx)
        self.nightly()
        self.assert_done()
        self.assert_retired(self.lh, before, "archived")
        self.assertEqual(self.dump(self.xx), other)

    # H1-C
    def test_h1_c_questions_and_conflicts_of_prefix_file_closed_others_kept(self):
        for db in (self.lh, self.xx):
            self.seed_entry(db, "LH-D1", 2, 1)
            self.seed_entry(db, "LH-D2", 2, 2, status="proposed", hold=1)
            self.seed_question(db, QID, "0badc0de", "LH-D1")
            self.seed_conflict(db, "C5", "LH-D2", "LH-D1")
        self.plant(self.common_db(), "ALL-D1", "LH-D1")
        other = self.dump(self.xx)
        self.nightly()
        self.assert_done()
        q = self.one(self.lh, "SELECT * FROM questions WHERE id=?", (QID,))
        self.assertEqual((q["status"], q["answered_at"], q["answer_source"]), ("moot", h.NOW_MS, SOURCE))
        c = self.one(self.lh, "SELECT * FROM conflicts WHERE id='C5'")
        self.assertEqual((c["status"], c["closed_at"], c["close_source"]), ("moot", h.NOW_MS, SOURCE))
        self.assertEqual(self.dump(self.xx), other)

    def test_h1_c_rejected_new_side_of_a_conflict_closes_keep_old(self):
        self.seed_entry(self.lh, "LH-D1", 2, 1, status="proposed", hold=1)
        self.seed_entry(self.lh, "LH-D2", 2, 2)
        self.seed_conflict(self.lh, "C5", "LH-D1", "LH-D2")
        self.plant(self.common_db(), "ALL-D1", "LH-D1")
        before = self.entry(self.lh, "LH-D1")
        self.nightly()
        self.assert_done()
        self.assert_retired(self.lh, before, "rejected")
        c = self.one(self.lh, "SELECT * FROM conflicts WHERE id='C5'")
        self.assertEqual((c["status"], c["closed_at"], c["close_source"]), ("keep_old", h.NOW_MS, SOURCE))

    # H1-D
    def one_file(self, status, result):
        self.seed_entry(self.lh, "LH-D1", 2, 1, status=status)
        self.seed_entry(self.xx, "LH-D1", 2, 1, status=status)
        self.plant(self.lh, "LH-D2", "LH-D1", new_num=2)
        before, new, other = self.entry(self.lh, "LH-D1"), self.entry(self.lh, "LH-D2"), self.dump(self.xx)
        self.nightly()
        self.assert_done()
        self.assert_retired(self.lh, before, result)
        self.assertEqual(self.entry(self.lh, "LH-D2"), new)
        self.assertEqual(self.dump(self.xx), other)

    def test_h1_d_one_file_active_old_entry_archived(self):
        self.one_file("active", "archived")

    def test_h1_d_one_file_proposed_old_entry_rejected(self):
        self.one_file("proposed", "rejected")

    # U2: another status changes nothing; the file of ALL is the common file
    def test_h1_u2_closed_old_entry_stays_as_it_is(self):
        self.seed_entry(self.lh, "LH-D1", 2, 1, status="archived")
        self.seed_entry(self.lh, "LH-D2", 2, 2, status="rejected")
        self.plant(self.common_db(), "ALL-D1", "LH-D1")
        before = self.dump(self.lh)
        self.nightly()
        self.assert_done()
        self.assertEqual(self.dump(self.lh), before)

    def test_h1_u2_all_prefix_retired_in_common_file_only(self):
        self.seed_entry(self.common_db(), "ALL-D2", 1, 2)
        self.seed_entry(self.lh, "ALL-D2", 2, 2)
        self.plant(self.common_db(), "ALL-D1", "ALL-D2")
        before, other = self.entry(self.common_db(), "ALL-D2"), self.dump(self.lh)
        self.nightly()
        self.assert_done()
        self.assert_retired(self.common_db(), before, "archived")
        self.assertEqual(self.dump(self.lh), other)

    # H1-E
    def test_h1_e_recovery_by_save(self):
        self.seed_entry(self.lh, "LH-D1", 2, 1)
        self.seed_entry(self.xx, "LH-D1", 2, 1)
        self.plant(self.common_db(), "ALL-D1", "LH-D1")
        self.say(h.HELD_QUOTE)
        before, other = self.entry(self.lh, "LH-D1"), self.dump(self.xx)
        code, _, _ = self.save(h.HELD_TEXT, h.HELD_WHY, h.HELD_QUOTE)
        self.assertEqual(code, 0)
        self.assert_done()
        self.assert_retired(self.lh, before, "archived")
        self.assertEqual(self.dump(self.xx), other)

    def test_h1_e_recovery_by_answer(self):
        tag = self.held()["ask"]["tag"]
        self.seed_entry(self.lh, "LH-D9", 2, 9)
        self.seed_entry(self.xx, "LH-D9", 2, 9)
        self.plant(self.common_db(), "ALL-D1", "LH-D9")
        before, other = self.entry(self.lh, "LH-D9"), self.dump(self.xx)
        code, res = self.popup_answer(tag, "Save")
        self.assertEqual((code, res["status"]), (0, "applied"))
        self.assertEqual(self.claims(), ["done"])
        self.assertEqual(self.events("claim_released"), [])
        self.assert_retired(self.lh, before, "archived", now="2026-12-02T10:00:02.000Z")
        self.assertEqual(self.dump(self.xx), other)

    # H1-F
    def test_h1_f_prefix_without_project_row_changes_nothing(self):
        for db in (self.lh, self.xx):
            self.seed_entry(db, "ZZ-D1", 2, 1)
        self.plant(self.common_db(), "ALL-D1", "ZZ-D1")
        lh, other = self.dump(self.lh), self.dump(self.xx)
        self.nightly()
        self.assert_done()
        self.assertEqual((self.dump(self.lh), self.dump(self.xx)), (lh, other))

    # H1-F2
    def no_store_file(self, empty):
        root = os.path.join(self.t, "roots", "yy")
        self.register(root, "YY", 4)
        path = self.project_db(root)
        if empty:
            open(path, "wb").close()
            os.chmod(path, 0o600)
        stores = os.path.dirname(path)
        key = h.project_key(root)
        listed = lambda: sorted(n for n in os.listdir(stores) if n.startswith(key))
        before = listed()
        self.plant(self.common_db(), "ALL-D1", "YY-D1")
        self.nightly()
        self.assert_done()
        self.assertEqual(listed(), before)
        if empty:
            self.assertEqual(os.path.getsize(path), 0)
        self.say(h.HELD_QUOTE)
        code, _, _ = self.save(h.HELD_TEXT, h.HELD_WHY, h.HELD_QUOTE)
        self.assertEqual(code, 0)

    def test_h1_f2_missing_store_file(self):
        self.no_store_file(False)

    def test_h1_f2_zero_byte_store_file(self):
        self.no_store_file(True)

    # H1-G
    def seed_both(self):
        for db in (self.lh, self.xx):
            self.seed_entry(db, "LH-D1", 2, 1)

    def assert_nothing_retired(self, **plant):
        self.seed_both()
        self.plant(self.common_db(), "ALL-D1", "LH-D1", **plant)
        lh, other = self.dump(self.lh), self.dump(self.xx)
        self.nightly()
        self.assertEqual((self.dump(self.lh), self.dump(self.xx)), (lh, other))

    def test_h1_g_keep_both_retires_nothing(self):
        self.assert_nothing_retired(status="keep_both")
        self.assert_done()

    def test_h1_g_keep_old_retires_nothing(self):
        self.assert_nothing_retired(status="keep_old")
        self.assert_done()

    def test_h1_g_stale_claim_without_applied_row_released(self):
        self.assert_nothing_retired(applied=False)
        self.assertEqual(self.claims(), [])
        self.assertEqual(len(self.events("claim_released")), 1)

    def test_h1_g_young_claim_stays(self):
        self.assert_nothing_retired(ts=h.YOUNG_TS)
        self.assertEqual(self.claims(), ["claimed"])

    # H1-H
    def test_h1_h_real_use_new_answer(self):
        self.seed_both()
        other = self.dump(self.xx)
        res = self.held(h.HELD_TEXT, h.HELD_WHY, h.HELD_QUOTE, "--replaces", "LH-D1")
        code, ans = self.popup_answer(res["ask"]["tag"], "Use new")
        self.assertEqual((code, ans["status"]), (0, "applied"))
        self.assertEqual(self.entry(self.lh, "LH-D1")["status"], "archived")
        self.assertEqual(self.dump(self.xx), other)
        code, out, _ = self.pa("nightly", "--no-backup", now="2026-12-02T10:05:00Z")
        self.assertEqual((code, out), (0, ""))
        self.assertEqual(self.dump(self.xx), other)



if __name__ == "__main__":
    unittest.main()
