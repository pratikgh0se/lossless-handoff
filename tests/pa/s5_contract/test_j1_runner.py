"""Step 1: job runner core (S5-1A to S5-1G, S5-1K, S5-1L). Empty jobs and seeded rows only."""
import datetime
import json
import unittest

from s5_helper import DEAD, NOW_MS, SID, S5Case, at, job_id, ms, stamp


class Step1(S5Case):
    def empty(self, *sids):
        """A live home with sessions that have no open byte."""
        self.live()
        for sid in sids or (SID,):
            self.session(sid)
            self.set_session(sid, distill_off=self.size(sid))

    def block_slots(self):
        """Two running rows with a live lease of other sessions: no distill slot is free."""
        self.seed_running(91, "block-1")
        self.seed_running(92, "block-2")

    def free_slots(self):
        self.rows("DELETE FROM jobs WHERE id IN (?, ?)", (job_id(91), job_id(92)))

    # ---- S5-1A ----------------------------------------------------------------
    def test_S5_1A_drain_with_nothing_queued_logs_empty_drain(self):
        self.live()
        self.seed_job(1, sid="old", status="done", attempts=1)
        before = self.rows("SELECT * FROM jobs")
        pid = self.drain()
        self.assertEqual(self.rows("SELECT * FROM jobs"), before)
        self.assertEqual(self.events("job"), [])
        self.assertEqual(self.drains(), [(0, "empty")])
        self.assertEqual(self.events("job_drain")[0].get("pid"), pid)

    def test_S5_1A_job_with_unknown_subcommand_is_usage_error(self):
        self.live()
        code, _ = self.pa("job", "frobnicate")
        self.assertEqual(code, 2)

    # ---- S5-1B ----------------------------------------------------------------
    def test_S5_1B_queued_empty_job_is_claimed_and_done(self):
        self.empty()
        self.seed_job(1)
        pid = self.drain()
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"], job["pid"]), ("done", 1, 0, pid))
        started = stamp(job["started_at"])
        self.assertTrue(stamp(ms(30)) <= started <= stamp(ms(30)) + datetime.timedelta(seconds=300))
        self.assertEqual(stamp(job["lease_until"]) - started, datetime.timedelta(seconds=90))
        self.assertIsNotNone(job["ended_at"])

    def test_S5_1B_claim_writes_one_job_line_and_stub_not_called(self):
        self.empty()
        self.seed_job(1)
        self.drain()
        self.assertEqual(self.calls(), [])
        lines = self.job_lines(1)
        self.assertEqual(len(lines), 1)
        self.assertEqual([lines[0].get(k) for k in ("type", "status", "attempts", "calls", "trigger")],
                         ["distill", "done", 1, 0, ["pre_compact"]])
        self.assertIn("ms", lines[0])

    def test_S5_1B_second_drain_changes_nothing(self):
        self.empty()
        self.seed_job(1)
        self.drain()
        job = self.job(1)
        self.drain(now=at(90))
        self.assertEqual(self.job(1), job)
        self.assertEqual(len(self.events("job")), 1)

    # ---- S5-1C ----------------------------------------------------------------
    def test_S5_1C_not_before_first_oldest_then_created_at_oldest(self):
        sids = ["s-%d" % i for i in range(1, 5)]
        self.empty(*sids)
        self.seed_job(1, sid="s-1", created_at=ms(1, 9))
        self.seed_job(2, sid="s-2", created_at=ms(2, 8))
        self.seed_job(3, sid="s-3", created_at=ms(3, 7), not_before=ms(0, 9))
        self.seed_job(4, sid="s-4", created_at=ms(4, 9), not_before=ms(0, 8))
        self.drain()
        self.assertEqual([e.get("job_id") for e in self.events("job")], [job_id(n) for n in (4, 3, 2, 1)])

    def test_S5_1C_future_not_before_is_not_claimed(self):
        self.empty()
        self.seed_job(1, not_before=ms(0, 11))
        self.drain()
        self.assertEqual(self.state(1), ("queued", 0))

    def test_S5_1C_later_drain_claims_after_not_before(self):
        self.empty()
        self.seed_job(1, not_before=ms(0, 11))
        self.drain()
        self.drain(now=at(600, 11))
        self.assertEqual(self.state(1), ("done", 1))

    # ---- S5-1D ----------------------------------------------------------------
    def test_S5_1D_two_live_running_rows_block_every_claim(self):
        self.empty("s-x")
        self.block_slots()
        self.seed_job(3, sid="s-x")
        self.drain()
        self.assertEqual(self.state(3), ("queued", 0))

    def test_S5_1D_running_row_of_same_session_blocks_its_queued_job(self):
        self.empty("s-x", "s-y")
        self.seed_running(4, "s-x")
        self.seed_job(5, sid="s-x")
        self.drain()
        self.assertEqual(self.state(5), ("queued", 0))

    def test_S5_1D_running_row_of_one_session_leaves_other_session_free(self):
        self.empty("s-x", "s-y")
        self.seed_running(4, "s-x")
        self.seed_job(6, sid="s-y")
        self.drain()
        self.assertEqual(self.state(6), ("done", 1))

    # ---- S5-1E ----------------------------------------------------------------
    def test_S5_1E_expired_lease_below_3_attempts_goes_back_to_queued(self):
        self.empty("s-a")
        self.block_slots()
        self.seed_running(3, "s-a", lease=DEAD)
        self.drain()
        self.assertEqual(self.state(3), ("queued", 1))

    def test_S5_1E_expired_lease_at_3_attempts_fails_with_ended_at(self):
        self.empty("s-b")
        self.block_slots()
        self.seed_running(4, "s-b", lease=DEAD, attempts=3)
        self.drain()
        self.assertEqual(self.state(4), ("failed", 3))
        self.assertIsNotNone(self.job(4)["ended_at"])

    def test_S5_1E_returning_job_with_queued_twin_is_dropped_as_merged(self):
        self.empty("s-c")
        self.block_slots()
        self.seed_running(5, "s-c", lease=DEAD)
        self.seed_job(6, sid="s-c", trigger='["session_end"]')
        self.drain()
        self.assertEqual((self.job(5)["status"], self.job(5)["result"]), ("dropped", "merged:" + job_id(6)))

    def test_S5_1E_merge_appends_triggers_to_queued_twin_in_order(self):
        self.empty("s-c")
        self.block_slots()
        self.seed_running(5, "s-c", lease=DEAD)
        self.seed_job(6, sid="s-c", trigger='["session_end"]')
        self.drain()
        self.assertEqual(json.loads(self.job(6)["trigger"]), ["session_end", "pre_compact"])
        self.assertEqual(self.state(6), ("queued", 0))

    def test_S5_1E_returned_job_is_claimable_in_the_same_drain(self):
        self.empty()
        self.seed_running(1, SID, lease=DEAD)
        self.drain()
        self.assertEqual(self.state(1), ("done", 2))

    # ---- S5-1F ----------------------------------------------------------------
    def test_S5_1F_queued_index_words_row_is_unchanged(self):
        self.empty("s-x")
        self.seed_job(1, sid=None, type="index_words", project_id=None, trigger='["nightly"]')
        before = self.rows("SELECT * FROM jobs WHERE type = 'index_words'")
        self.seed_job(4, sid="s-x")
        self.drain()
        self.assertEqual(self.rows("SELECT * FROM jobs WHERE type = 'index_words'"), before)

    def test_S5_1F_queued_export_row_is_unchanged(self):
        self.empty("s-x")
        self.seed_job(3, sid=None, type="export", trigger='["nightly"]')
        before = self.rows("SELECT * FROM jobs WHERE type = 'export'")
        self.seed_job(4, sid="s-x")
        self.drain()
        self.assertEqual(self.rows("SELECT * FROM jobs WHERE type = 'export'"), before)

    def test_S5_1F_expired_index_words_row_goes_back_and_is_not_claimed(self):
        self.empty("s-x")
        self.seed_job(3, sid=None, type="index_words", project_id=None, status="running", attempts=1, pid=1,
                      trigger='["nightly"]', started_at=DEAD, lease_until=DEAD)
        self.seed_job(4, sid="s-x")
        self.drain()
        self.assertEqual(self.state(3), ("queued", 1))
        self.assertEqual(self.job_lines(3), [])

    # ---- S5-1K ----------------------------------------------------------------
    def test_S5_1K_running_chain_repair_does_not_block_a_distill_claim(self):
        self.empty("s-x")
        self.seed_job(2, sid="other-2", type="chain_repair", status="running", attempts=1, trigger='["nightly"]')
        before = self.rows("SELECT * FROM jobs WHERE type = 'chain_repair'")
        self.seed_job(4, sid="s-x")
        self.drain()
        self.assertEqual(self.state(4), ("done", 1))
        self.assertEqual(self.rows("SELECT * FROM jobs WHERE type = 'chain_repair'"), before)

    def test_S5_1K_chain_repair_takes_no_distill_slot(self):
        self.empty("s-y")
        self.seed_job(2, sid="other-2", type="chain_repair", status="running", attempts=1, trigger='["nightly"]')
        self.seed_running(5, "other-5")
        self.seed_job(6, sid="s-y", created_at=NOW_MS)
        self.drain()
        self.assertEqual(self.state(6), ("done", 1))

    # ---- S5-1G ----------------------------------------------------------------
    def test_S5_1G_two_drains_claim_each_of_20_jobs_once(self):
        sids = ["s-%02d" % i for i in range(20)]
        self.empty(*sids)
        for n, sid in enumerate(sids, 1):
            self.seed_job(n, sid=sid)
        drains = [self.start_drain(), self.start_drain()]
        for p in drains:
            self.end_drain(p)
        for n in range(1, 21):
            self.assertEqual(self.state(n), ("done", 1))
            self.assertEqual(len(self.job_lines(n)), 1)

    # ---- S5-1L ----------------------------------------------------------------
    def test_S5_1L_job_drain_is_last_line_with_claimed_count(self):
        self.empty("s-a", "s-b")
        self.seed_job(1, sid="s-a")
        self.seed_job(2, sid="s-b")
        pid = self.drain()
        self.assertEqual(self.drains(), [(2, "empty")])
        self.assertEqual(self.events()[-1]["ev"], "job_drain")
        self.assertEqual(self.events("job_drain")[0].get("pid"), pid)

    def test_S5_1L_each_drain_logs_exactly_one_job_drain_line(self):
        self.empty()
        self.seed_job(1)
        self.drain()
        self.drain(now=at(90))
        self.assertEqual(self.drains(), [(1, "empty"), (0, "empty")])


if __name__ == "__main__":
    unittest.main()
