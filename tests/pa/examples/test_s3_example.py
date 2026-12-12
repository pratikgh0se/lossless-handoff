"""Example test of step 3 (contract clauses S3-A, S3-E)."""
import unittest

from pa_harness import PaCase

CLAIM_OLD = "01JE0000000000000000000001"
CLAIM_NEW = "01JE0000000000000000000002"


class S3Example(PaCase):
    def test_s3_nightly_releases_a_stale_claim_that_no_file_applied(self):
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)  # bootstrap
        db = self.common_db()
        sql = "INSERT INTO consumed (source_id, command, target, ts, state, claim) VALUES (?,?,?,?,?,?)"
        # 60 s before PA_NOW: stale. 10 s before PA_NOW: not stale.
        self.execute(db, sql, ("prompt:p1", "answer", "*", "2026-12-02T09:59:00.000Z", "claimed", CLAIM_OLD))
        self.execute(db, sql, ("prompt:p2", "answer", "*", "2026-12-02T09:59:50.000Z", "claimed", CLAIM_NEW))

        code, out, _ = self.pa("nightly", "--no-backup")
        self.assertEqual(code, 0)
        self.assertEqual(out, "")

        left = self.rows(db, "SELECT claim, state FROM consumed ORDER BY claim")
        self.assertEqual(left, [{"claim": CLAIM_NEW, "state": "claimed"}])
        self.assertEqual(len(self.events("claim_released")), 1)
        self.assertGreaterEqual(len(self.events("nightly_part_skipped")), 1)


if __name__ == "__main__":
    unittest.main()
