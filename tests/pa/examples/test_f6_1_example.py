"""Example test of step 1 of f6-run2-hardening (contract clauses H1-A, H1-B; ruling U2).

A stale claim of a "Use new" answer has its applied row in the common file. Claim recovery
retires the old entry LH-D1 only in the store file of the project LH. An entry with the same
id in the store file of another project stays as it is.
"""
import unittest

from pa_harness import NOW_MS, PaCase

CLAIM = "01JE0000000000000000000001"
ANSWERED_AT = "2026-12-02T09:59:00.000Z"   # 60 s before NOW: the claim is stale
CHAIN = "sess-0001"
SOURCE = "popup:toolu_1:0"


class F6Step1Example(PaCase):
    def boot(self):
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)
        self.lh = self.seed_project(self.git_root("lossless-handoff"), "LH", 2)
        self.xx = self.seed_project(self.git_root("other-project"), "XX", 3)
        return self.common_db()

    def entry(self, db, entry_id):
        return self.rows(db, "SELECT * FROM entries WHERE id = ?", (entry_id,))

    def stale_use_new_claim(self, db, new_id, old_id):
        """The rows that a `Use new` answer leaves when it stops after its first file step (LLD 2.1)."""
        self.execute(db, "INSERT INTO conflicts (id, new_id, old_id, type, score, reason, status, opened_at,"
                         " closed_at, close_source) VALUES ('C1', ?, ?, 'replace', 0.5, 'explicit', 'use_new', ?, ?, ?)",
                     (new_id, old_id, "2026-12-02T09:00:00.000Z", ANSWERED_AT, SOURCE))
        self.execute(db, "INSERT INTO applied (claim, ts) VALUES (?, ?)", (CLAIM, ANSWERED_AT))
        self.execute(self.common_db(), "INSERT INTO consumed (source_id, command, target, ts, state, claim)"
                                       " VALUES (?, 'answer', '*', ?, 'claimed', ?)", (SOURCE, ANSWERED_AT, CLAIM))

    def test_h1_recovery_retires_the_old_entry_only_in_its_prefix_file(self):
        common = self.boot()
        self.seed_entry(common, "ALL-D1", 1, 1, "Deploy only from the main branch", status="active",
                        changed_chain=CHAIN, changed_at=ANSWERED_AT, status_source=SOURCE)
        self.seed_entry(self.lh, "LH-D1", 2, 1, "Deploy from any branch")
        # The same id and the same project id in the store file of another project (a later import path can make one).
        self.seed_entry(self.xx, "LH-D1", 2, 1, "Keep the changelog short")
        self.stale_use_new_claim(common, "ALL-D1", "LH-D1")
        other_before = self.entry(self.xx, "LH-D1")

        code, out, err = self.pa("nightly", "--no-backup")
        self.assertEqual((code, out), (0, ""), err)

        # The claim is finished.
        self.assertEqual(self.rows(common, "SELECT state FROM consumed WHERE claim = ?", (CLAIM,)),
                         [{"state": "done"}])
        self.assertEqual(self.events("claim_released"), [])

        # H1-A: the old entry in the file of its prefix is archived, with the marks of the answer.
        old = self.entry(self.lh, "LH-D1")[0]
        self.assertEqual((old["status"], old["hold"], old["changed_chain"], old["status_source"], old["changed_at"]),
                         ("archived", 0, CHAIN, SOURCE, NOW_MS))

        # H1-B: the entry with the same id in the other store file is not changed at all.
        self.assertEqual(self.entry(self.xx, "LH-D1"), other_before)
        code, listed = self.pa_json("list", "--project", "XX", "--json")
        self.assertEqual(code, 0)
        self.assertEqual([e["id"] for e in listed], ["LH-D1"])

    def test_h1_recovery_in_one_file_still_retires_the_old_entry(self):
        common = self.boot()
        self.seed_entry(self.lh, "LH-D1", 2, 1, "Deploy from any branch")
        self.seed_entry(self.lh, "LH-D2", 2, 2, "Deploy only from the main branch", status="active",
                        changed_chain=CHAIN, changed_at=ANSWERED_AT, status_source=SOURCE)
        self.stale_use_new_claim(self.lh, "LH-D2", "LH-D1")

        code, out, err = self.pa("nightly", "--no-backup")
        self.assertEqual((code, out), (0, ""), err)
        self.assertEqual(self.rows(self.lh, "SELECT id, status FROM entries ORDER BY id"),
                         [{"id": "LH-D1", "status": "archived"}, {"id": "LH-D2", "status": "active"}])
        self.assertEqual(self.rows(common, "SELECT state FROM consumed"), [{"state": "done"}])


if __name__ == "__main__":
    unittest.main()
