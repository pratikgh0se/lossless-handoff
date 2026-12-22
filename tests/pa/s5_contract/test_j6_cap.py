"""Step 6: daily cap (S5-6A to S5-6G, and the cap sentence of S5-3I)."""
import json
import unittest

from s5_helper import MIDNIGHT, NEXT_DAY, SID, S5Case, at, job_id, ms

TOKENS = 14846 + 4107


class Step6(S5Case):
    def ready(self, *sids, **config):
        self.live(**config)
        for sid in sids or (SID,):
            self.session(sid)

    def cap_days(self):
        return self.rows("SELECT day, calls, tokens FROM cap_days ORDER BY day")

    def used(self, calls, day="2026-12-02"):
        self.insert("cap_days", {"day": day, "calls": calls, "tokens": 0})

    def capped(self):
        return [e.get("job_id") for e in self.events("distill_capped")]

    def assert_back(self, n, attempts):
        job = self.job(n)
        self.assertEqual((job["status"], job["attempts"], job["not_before"]), ("queued", attempts, MIDNIGHT))

    def one_job(self, **kw):
        self.ready()
        self.notes()
        self.seed_job(1)
        self.drain(**kw)

    # ---- S5-6A, S5-6B ---------------------------------------------------------
    def test_S5_6A_call_is_counted_before_the_call_so_the_stub_sees_it(self):
        self.one_job()
        self.assertEqual([(r["day"], r["calls"]) for r in self.calls()[0]["cap_days"]], [("2026-12-02", 1)])

    def test_S5_6A_tokens_of_the_envelope_are_added_after_the_call(self):
        self.one_job()
        self.assertEqual(self.calls()[0]["cap_days"][0]["tokens"], 0)
        self.assertEqual(self.cap_days(), [{"day": "2026-12-02", "calls": 1, "tokens": TOKENS}])

    def test_S5_6A_failed_call_counts_one_call(self):
        self.ready()
        self.notes()
        self.plan(exit=3)
        self.seed_job(1)
        self.drain()
        self.assertEqual([(r["day"], r["calls"]) for r in self.cap_days()], [("2026-12-02", 1)])

    def test_S5_6A_second_call_of_the_day_makes_calls_2(self):
        self.ready("s-a", "s-b")
        for n, sid in enumerate(("s-a", "s-b"), 1):
            self.notes(sid)
            self.seed_job(n, sid=sid, created_at=ms(n))
        self.drain()
        self.assertEqual([[(r["day"], r["calls"]) for r in c["cap_days"]] for c in self.calls()],
                         [[("2026-12-02", 1)], [("2026-12-02", 2)]])

    def test_S5_6B_call_at_19_utc_with_kolkata_zone_counts_in_the_next_day(self):
        self.one_job(now="2026-12-02T19:00:00Z", PA_TZ="Asia/Kolkata")
        self.assertEqual([(r["day"], r["calls"]) for r in self.cap_days()], [("2026-12-03", 1)])

    # ---- S5-6C, S5-3I, S5-6E --------------------------------------------------
    def capped_at(self, cap, pieces):
        """One job of `pieces` pieces with the cap; returns the plan of pieces."""
        self.ready("s-a", "s-b", distill_daily_cap=cap)
        self.bulk(pieces, "s-a")
        self.notes("s-b")
        plan = self.plan_of_jobs(self.segs["s-a"], "s-a")
        self.seed_job(1, sid="s-a", created_at=ms(1))
        self.seed_job(2, sid="s-b", created_at=ms(2))
        self.other = self.job(2)
        self.drain()
        return plan

    def test_S5_6C_cap_reached_at_the_second_call_with_pieces_left_sends_the_job_back(self):
        self.capped_at(2, 5)
        self.assertEqual(len(self.calls()), 2)
        self.assert_back(1, 1)
        self.assertEqual((self.job(1)["calls"], self.job(1)["ended_at"]), (2, None))

    def test_S5_6C_capped_job_keeps_distill_off_at_the_end_of_its_last_finished_piece(self):
        plan = self.capped_at(2, 5)
        self.assertEqual(self.col("distill_off", "s-a"), plan[0][1][1])

    def test_S5_6C_capped_job_logs_distill_capped_and_the_drain_ends_with_capped(self):
        self.capped_at(2, 5)
        self.assertEqual(self.capped(), [job_id(1)])
        self.assertEqual(self.drains(), [(1, "capped")])

    def test_S5_6C_other_queued_jobs_are_untouched_when_the_drain_ends_capped(self):
        self.capped_at(2, 5)
        self.assertEqual(self.job(2), self.other)

    def test_S5_6C_cap_reached_at_the_first_call_with_pieces_left_sends_the_job_back(self):
        plan = self.capped_at(1, 2)
        self.assertEqual(len(self.calls()), 1)
        self.assert_back(1, 1)
        self.assertEqual(self.col("distill_off", "s-a"), plan[0][0][1])
        self.assertEqual(self.drains(), [(1, "capped")])

    def test_S5_6E_after_midnight_the_job_runs_and_its_calls_sum_over_the_claims(self):
        self.capped_at(2, 5)
        self.live(distill_daily_cap=100)
        self.drain(now=NEXT_DAY)
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"], self.job(1)["calls"]), ("done", 2, 5))
        self.assertEqual(self.col("distill_off", "s-a"), self.size("s-a"))
        self.assertEqual(len(self.jobs("s-a")), 1)

    def test_S5_6E_calls_after_midnight_count_in_the_new_cap_day(self):
        self.capped_at(2, 5)
        self.live(distill_daily_cap=100)
        self.drain(now=NEXT_DAY)
        self.assertEqual([(r["day"], r["calls"]) for r in self.cap_days()], [("2026-12-02", 2), ("2026-12-03", 4)])

    def test_S5_6C_last_piece_reaching_the_cap_ends_the_job_done(self):
        self.ready(distill_daily_cap=1)
        self.notes()
        self.seed_job(1)
        self.drain()
        self.assertEqual(self.state(1), ("done", 1))
        self.assertEqual(len(self.calls()), 1)

    def test_S5_3I_third_call_reaching_the_cap_ends_done_with_a_continue_job(self):
        self.ready(distill_daily_cap=3)
        self.bulk(4)
        end = self.plan_of_jobs(self.segs[SID])[0][2][1]
        self.seed_job(1)
        self.drain()
        self.assertEqual(len(self.calls()), 3)
        self.assertEqual((self.job(1)["status"], self.job(1)["calls"]), ("done", 3))
        rest = [j for j in self.jobs() if j["id"] != job_id(1)]
        self.assertEqual(len(rest), 1)
        self.assertEqual(json.loads(rest[0]["trigger"]), ["continue"])
        self.assertEqual(self.col("distill_off"), end)

    def test_S5_3I_continue_job_claimed_at_the_cap_goes_back_as_6d(self):
        self.ready(distill_daily_cap=3)
        self.bulk(4)
        self.seed_job(1)
        self.drain()
        rest = [j for j in self.jobs() if j["id"] != job_id(1)]
        self.assertEqual([rest[0][k] for k in ("status", "attempts", "not_before", "calls")],
                         ["queued", 0, MIDNIGHT, 0])
        self.assertEqual(self.capped(), [rest[0]["id"]])
        self.assertEqual(self.drains(), [(2, "capped")])

    # ---- S5-6D ----------------------------------------------------------------
    def at_cap(self, empty):
        self.ready("s-a", "s-b", distill_daily_cap=1)
        self.start_off = self.size("s-a")
        self.set_session("s-a", distill_off=self.start_off)
        if not empty:
            self.notes("s-a")
        self.used(1)
        self.seed_job(1, sid="s-a", created_at=ms(1))
        self.set_session("s-b", distill_off=self.size("s-b"))
        self.seed_job(2, sid="s-b", created_at=ms(2))
        self.other = self.job(2)
        self.drain()

    def test_S5_6D_job_claimed_at_the_cap_goes_back_with_no_call_and_attempts_undone(self):
        self.at_cap(False)
        self.assert_back(1, 0)
        self.assertEqual(self.job(1)["calls"], 0)
        self.assertEqual(self.calls(), [])
        self.assertEqual(self.col("distill_off", "s-a"), self.start_off)

    def test_S5_6D_empty_job_claimed_at_the_cap_goes_back_too(self):
        self.at_cap(True)
        self.assert_back(1, 0)
        self.assertEqual(self.job(1)["calls"], 0)
        self.assertEqual(self.col("distill_off", "s-a"), self.start_off)

    def test_S5_6D_drain_ends_capped_with_claimed_counting_the_returned_job(self):
        self.at_cap(False)
        self.assertEqual(self.capped(), [job_id(1)])
        self.assertEqual(self.drains(), [(1, "capped")])

    def test_S5_6D_other_queued_job_is_untouched_by_the_capped_drain(self):
        self.at_cap(False)
        self.assertEqual(self.job(2), self.other)

    def test_S5_6D_cap_row_is_not_incremented_by_the_returned_claim(self):
        self.at_cap(False)
        self.assertEqual(self.cap_days(), [{"day": "2026-12-02", "calls": 1, "tokens": 0}])

    def test_S5_6E_returned_job_runs_after_midnight_in_the_new_cap_day(self):
        self.at_cap(False)
        self.live(distill_daily_cap=100)
        self.drain(now=NEXT_DAY)
        self.assertEqual(self.state(1), ("done", 1))
        self.assertEqual(self.cap_days()[1], {"day": "2026-12-03", "calls": 1, "tokens": TOKENS})

    # ---- S5-6F ----------------------------------------------------------------
    def test_S5_6F_two_drains_make_exactly_cap_calls(self):
        sids = ["s-%d" % i for i in range(1, 7)]
        self.ready(*sids, distill_daily_cap=3)
        for n, sid in enumerate(sids, 1):
            self.notes(sid)
            self.seed_job(n, sid=sid, created_at=ms(n))
        self.plan(sleep=1)
        drains = [self.start_drain(), self.start_drain()]
        for p in drains:
            self.end_drain(p)
        self.assertEqual(len(self.calls()), 3)
        self.assertEqual([r["calls"] for r in self.cap_days()], [3])
        jobs = self.jobs()
        done = [j for j in jobs if j["status"] == "done"]
        queued = [j for j in jobs if j["status"] == "queued"]
        self.assertEqual([j["attempts"] for j in done], [1] * 3)
        self.assertEqual([j["attempts"] for j in queued], [0] * 3)
        returned = [j for j in queued if j["not_before"] is not None]
        self.assertEqual([j["not_before"] for j in returned], [MIDNIGHT] * len(returned))
        self.assertEqual(sorted(self.capped()), sorted(j["id"] for j in returned))
        self.assertEqual([why for _, why in self.drains()], ["capped", "capped"])
        self.assertEqual(sum(n for n, _ in self.drains()), 3 + len(returned))

    def test_S5_6F_next_increment_past_the_cap_after_one_finished_call_behaves_as_6c(self):
        self.ready(distill_daily_cap=3)
        self.bulk(3)
        end = self.plan_of_jobs(self.segs[SID])[0][0][1]
        self.plan({"sql": [["UPDATE cap_days SET calls = 3 WHERE day = ?", ["2026-12-02"]]]})
        self.seed_job(1)
        self.drain()
        self.assertEqual(len(self.calls()), 1)
        self.assert_back(1, 1)
        self.assertEqual(self.col("distill_off"), end)
        self.assertEqual([r["calls"] for r in self.cap_days()], [3])
        self.assertEqual(self.capped(), [job_id(1)])
        self.assertEqual(self.drains(), [(1, "capped")])

    # ---- S5-6G ----------------------------------------------------------------
    def test_S5_6G_default_cap_100_sends_a_claim_at_100_calls_back(self):
        self.ready()
        self.notes()
        self.used(100)
        self.seed_job(1)
        self.drain()
        self.assert_back(1, 0)
        self.assertEqual(self.calls(), [])

    def test_S5_6G_default_cap_allows_one_call_at_99_calls(self):
        self.ready()
        self.notes()
        self.used(99)
        self.seed_job(1)
        self.drain()
        self.assertEqual(len(self.calls()), 1)
        self.assertEqual(self.state(1), ("done", 1))


if __name__ == "__main__":
    unittest.main()
