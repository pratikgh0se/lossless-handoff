"""Step 3: input window and owner scan (S5-3A to S5-3C). The stub keeps its default answer."""
import unittest

from s5_helper import MASK, OWNER, SID, TOKEN, S5Case


class Step3(S5Case):
    def scanned(self):
        """A session with a hook-seen record, a record no hook saw (with a secret), and a record with no origin."""
        self.live()
        self.session()
        second = "we deploy only\nfrom   the main branch with " + TOKEN
        self.add([self.typed(second, "p2"), self.typed("this one has no origin", "p3", origin=False)])
        self.notes()
        self.seed_job(1)

    def owner_rows(self):
        return self.rows("SELECT source_id, sid, kind, words, confirmed FROM owner_inputs ORDER BY source_id")

    def test_S5_3A_queued_row_that_no_process_claimed_has_null_window(self):
        self.live()
        self.session()
        self.notes()
        self.session_end()
        self.assertEqual([(j["status"], j["window_from"], j["window_to"]) for j in self.jobs()], [("queued", None, None)])

    def test_S5_3A_claim_sets_window_from_distill_off_and_window_to_size(self):
        self.scanned()
        self.drain()
        job = self.job(1)
        self.assertEqual((job["window_from"], job["window_to"]), (0, self.size()))
        self.assertIn(job["status"], ("done", "failed"))

    def test_S5_3B_hook_seen_typed_record_row_is_confirmed(self):
        self.scanned()
        self.drain()
        self.assertEqual([r for r in self.owner_rows() if r["source_id"] == "prompt:p1"], [
            {"source_id": "prompt:p1", "sid": SID, "kind": "typed", "words": OWNER, "confirmed": 1}])

    def test_S5_3B_typed_record_no_hook_saw_gets_confirmed_cleaned_masked_row(self):
        self.scanned()
        self.drain()
        self.assertEqual([r for r in self.owner_rows() if r["source_id"] == "prompt:p2"], [
            {"source_id": "prompt:p2", "sid": SID, "kind": "typed",
             "words": "we deploy only from the main branch with " + MASK, "confirmed": 1}])

    def test_S5_3B_typed_record_with_no_origin_gets_no_row(self):
        self.scanned()
        self.drain()
        self.assertEqual([r["source_id"] for r in self.owner_rows()], ["prompt:p1", "prompt:p2"])

    def test_S5_3C_window_with_no_segment_record_makes_no_call_and_moves_offset(self):
        self.live()
        self.session()
        start = self.size()
        self.set_session(distill_off=start)
        self.meta()
        self.add([{"type": "system", "subtype": "info", "content": "note"},
                  self.typed("this one has no origin", "p3", origin=False)])
        self.seed_job(1)
        self.drain()
        job = self.job(1)
        self.assertEqual([job[k] for k in ("status", "calls", "window_from", "window_to")],
                         ["done", 0, start, self.size()])
        self.assertEqual(self.col("distill_off"), self.size())
        self.assertEqual(self.calls(), [])


if __name__ == "__main__":
    unittest.main()
