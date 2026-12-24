"""F41-B (the job waits), F41-C (steps), F41-D (next try), F41-E (pieces), F41-I (log)."""
import os
import unittest

from f41_helper import (LATER, NA, OK, P, SID, T1, F41Case, job_id, line)


class TheJobWaits(F41Case):
    def test_F41_B_job_row_after_no_answer(self):
        self.ready()
        self.plan(NA)
        self.seed_job(1, attempts=1, calls=2)
        self.drain()
        self.assert_waits(1, 1, attempts=1, calls=3)

    def test_F41_B_session_with_no_failure_unchanged(self):
        self.one_call(NA)
        self.assertEqual(self.offsets(), (0, None, 0))

    def test_F41_B_session_with_one_failure_unchanged(self):
        self.ready()
        self.set_session(distill_fails=1, distill_fail_off=0)
        self.plan(NA)
        self.seed_job(1)
        self.drain()
        self.assertEqual(self.offsets(), (0, 0, 1))

    def test_F41_B_no_entry_no_source_no_job_folder(self):
        self.one_call({"exit": 3, "result": line(), "usage": {"output_tokens": 0}})
        self.assertEqual(len(self.calls()), 1)
        self.assertEqual((self.every_row("entries"), self.every_row("sources")), ([], []))
        self.assertFalse(os.path.lexists(self.job_folder(1)))

    def test_F41_B_call_counts_in_the_cap_day(self):
        self.ready()
        self.insert("cap_days", {"day": "2026-12-02", "calls": 5, "tokens": 0})
        self.plan(NA)
        self.seed_job(1)
        self.drain()
        self.assertEqual(self.cap_days()["2026-12-02"][0], 6)


class TheSteps(F41Case):
    def step(self, before, now=P, t1=T1, not_before=None, **env):
        self.ready()
        self.plan(NA)
        self.waiting(1, before, t1=t1)
        self.drain(now=now, **env)
        self.assert_waits(1, before + 1, now=now, t1=t1, calls=before + 1, not_before=not_before)

    def test_F41_C_count_1_to_2_one_hour(self):
        self.step(1)

    def test_F41_C_count_2_to_3_four_hours(self):
        self.step(2)

    def test_F41_C_count_3_to_4_midnight_utc(self):
        self.step(3, now="2026-12-02T15:00:00Z", not_before="2026-12-03T00:00:00.000Z")

    def test_F41_C_count_4_to_5_drain_at_midnight(self):
        self.step(4, now="2026-12-03T00:00:00Z", not_before="2026-12-04T00:00:00.000Z")

    def test_F41_C_count_3_to_4_midnight_kolkata(self):
        self.step(3, now="2026-12-02T19:00:00Z", not_before="2026-12-03T18:30:00.000Z", PA_TZ="Asia/Kolkata")

    def test_F41_C_count_9_to_10_within_7_days(self):
        self.step(9, now="2026-12-05T12:00:00Z", t1="2026-12-04T12:00:00.000Z",
                  not_before="2026-12-06T00:00:00.000Z")

    def test_F41_C_counts_1_to_4_by_four_drains(self):
        self.ready()
        self.plan(NA, NA, NA, NA)
        self.seed_job(1)
        self.drain()
        self.assert_waits(1, 1)
        first = self.job(1)["result"].split(":", 2)[2]
        self.drain(now=LATER)
        self.assert_waits(1, 2, now=LATER, t1=first)
        self.drain(now="2026-12-02T12:00:00Z")
        self.assert_waits(1, 3, now="2026-12-02T12:00:00Z", t1=first)
        self.drain(now="2026-12-02T17:00:00Z")
        self.assert_waits(1, 4, t1=first, not_before="2026-12-03T00:00:00.000Z")


class TheNextTry(F41Case):
    def test_F41_D_before_not_before_not_claimed(self):
        self.ready()
        self.waiting(1, 1, not_before="2026-12-02T11:00:00.000Z")
        row = self.job(1)
        self.drain()
        self.assertEqual(self.job(1), row)
        self.assertEqual(self.calls(), [])

    def test_F41_D_at_not_before_claimed(self):
        self.ready()
        self.plan({"sql": [["SELECT 1", []]]})
        self.waiting(1, 1, not_before="2026-12-02T10:30:00.000Z")
        self.drain(now=LATER)
        self.assertEqual(len(self.calls()), 1)
        during = [j for j in self.calls()[0]["jobs_after"] if j["id"] == job_id(1)]
        self.assertEqual([(j["status"], j["attempts"]) for j in during], [("running", 1)])

    def test_F41_D_next_try_sends_the_same_stdin(self):
        self.ready()
        self.plan(NA, OK)
        self.seed_job(1)
        self.drain()
        self.drain(now=LATER)
        calls = self.calls()
        self.assertEqual(len(calls), 2)
        self.assertEqual(calls[1]["stdin"], calls[0]["stdin"])

    def test_F41_D_success_after_waiting_ends_done(self):
        self.ready()
        self.plan(NA, {"result": line()})
        self.seed_job(1)
        self.drain()
        self.drain(now=LATER)
        j = self.job(1)
        self.assertEqual((j["status"], j["result"], j["calls"]), ("done", None, 2))
        self.assertIsNotNone(j["ended_at"])
        self.assertEqual([e.get("status") for e in self.job_lines(1)], ["done"])
        self.assertEqual(self.offsets()[::2], (self.size(), 0))
        self.assertEqual(len([e for e in self.every_row("entries") if e["origin"] == "distiller"]), 1)
        self.assertEqual(len(self.retries()), 1)


class Pieces(F41Case):
    def three(self):
        self.live()
        self.session()
        self.bulk(3)

    def test_F41_E_no_answer_at_call_2_keeps_piece_1(self):
        self.three()
        self.set_session(distill_fails=1, distill_fail_off=0)
        self.plan(OK, NA)
        self.seed_job(1)
        self.drain()
        self.assert_waits(1, 1, calls=2)
        self.assertEqual(self.offsets()[::2], (self.piece_end(), 0))

    def test_F41_E_good_piece_starts_the_count_again(self):
        self.three()
        self.plan(OK, NA)
        self.waiting(1, 3, t1="2026-11-20T10:00:00.000Z")
        self.drain()
        self.assert_waits(1, 1, calls=5)

    def test_F41_E_no_answer_at_call_1_keeps_the_count(self):
        self.three()
        self.plan(NA)
        self.waiting(1, 3)
        self.drain()
        self.assert_waits(1, 4, t1=T1, not_before="2026-12-03T00:00:00.000Z")

    def test_F41_E_next_claim_starts_at_piece_2(self):
        self.three()
        self.plan(OK, NA)
        self.seed_job(1)
        self.drain()
        end1 = self.piece_end()
        self.drain(now=LATER)
        j = self.job(1)
        self.assertEqual((j["status"], j["window_from"]), ("done", end1))
        self.assertEqual(self.offsets()[0], self.size())


class TheLog(F41Case):
    def test_F41_I_one_retry_line_with_its_fields(self):
        self.ready()
        self.plan(NA)
        self.waiting(1, 1)
        self.drain()
        got = self.retries()
        self.assertEqual(len(got), 1)
        self.assertEqual((got[0].get("job_id"), got[0].get("sid")), (job_id(1), SID))
        self.assertIs(type(got[0].get("n")), int)
        self.assertEqual((got[0]["n"], got[0].get("not_before")), (2, self.job(1)["not_before"]))

    def test_F41_I_stdout_not_in_the_log(self):
        self.one_call({"raw": "zq41-mark not json"})
        self.assertEqual(len(self.retries()), 1)
        self.assertNotIn("zq41-mark", self.log_text())


if __name__ == "__main__":
    unittest.main()
