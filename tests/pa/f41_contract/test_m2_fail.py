"""F41-F (bad answer), F41-G (give up after 7 days), F41-H (daily cap)."""
import json
import unittest

from f41_helper import (BAD, DAY7, LATER, NA, OK, SID, SID_B, T1_OLD, F41Case, job_id)


class BadAnswer(F41Case):
    def test_F41_F_first_bad_answer_of_a_plain_job(self):
        self.one_call(BAD)
        self.assert_bad_answer()
        self.assertEqual(self.drains(), [(1, "empty")])

    def test_F41_F_second_bad_answer_skips_the_window(self):
        self.one_call(BAD)
        self.plan(OK, BAD)
        self.seed_job(2)
        self.drain(now=LATER)
        self.assertEqual(self.offsets()[::2], (self.size(), 0))
        self.assertEqual([(e.get("sid"), e.get("why")) for e in self.skips()], [(SID, "bad_answer")])

    def test_F41_F_no_answer_between_two_bad_answers(self):
        self.ready()
        self.plan(BAD, NA, BAD)
        self.seed_job(1)
        self.drain()
        self.seed_job(2)
        self.drain(now="2026-12-02T10:01:00Z")
        self.assertEqual(self.offsets(), (0, 0, 1))
        self.drain(now=LATER)
        self.assertEqual(self.job(2)["status"], "failed")
        self.assertEqual(self.offsets()[::2], (self.size(), 0))
        self.assertEqual(len(self.skips()), 1)

    def test_F41_F_bad_answer_of_a_waiting_job(self):
        self.ready()
        self.plan(BAD)
        self.waiting(1, 2)
        self.drain()
        j = self.job(1)
        self.assertEqual(j["status"], "failed")
        self.assertIsNotNone(j["ended_at"])

    def test_F41_F_drain_goes_on_after_a_bad_answer(self):
        self.ready()
        self.other(SID_B)
        self.plan(BAD, OK)
        self.seed_job(1, created_at="2026-12-02T09:00:00.000Z")
        self.seed_job(2, sid=SID_B)
        self.drain()
        self.assertEqual(len(self.calls()), 2)
        self.assertEqual(self.job(2)["status"], "done")


class GiveUp(F41Case):
    def old(self, count=4, **cols):
        self.waiting(1, count, t1=T1_OLD, **cols)

    def test_F41_G_count_4_at_7_days_gives_up(self):
        self.ready()
        self.plan(NA)
        self.old()
        self.drain(now=DAY7)
        j = self.job(1)
        self.assertEqual((j["status"], j["attempts"], j["calls"], j["result"]), ("failed", 1, 5, None))
        self.assertIsNotNone(j["ended_at"])
        self.assertEqual(self.offsets()[::2], (self.size(), 0))
        self.assertEqual([(e.get("sid"), e.get("window"), e.get("why")) for e in self.skips()],
                         [(SID, "0-%d" % self.size(), "no_answer")])
        self.assertEqual([e.get("status") for e in self.job_lines(1)], ["failed"])
        self.assertEqual(self.retries(), [])
        self.assertEqual(self.queued(), [])

    def fewer_tries(self, count, not_before=None):
        # 8 days after the first no answer; the row has more calls than the count
        self.ready()
        self.plan(NA)
        self.old(count, calls=7)
        now = "2026-12-10T10:00:10Z"
        self.drain(now=now)
        self.assert_waits(1, count + 1, now=now, t1=T1_OLD, not_before=not_before)
        self.assertEqual(self.offsets()[0], 0)
        self.assertEqual(self.skips(), [])

    def test_F41_G_count_1_after_8_days_waits(self):
        self.fewer_tries(1)

    def test_F41_G_count_3_after_8_days_waits(self):
        self.fewer_tries(3, not_before="2026-12-11T00:00:00.000Z")

    def test_F41_G_one_piece_only_and_continue(self):
        self.live()
        self.session()
        self.bulk(3)
        end1 = self.piece_end()
        self.plan(NA)
        self.old()
        self.drain(now=DAY7)
        self.assertEqual(len(self.calls()), 1)
        self.assertEqual(self.job(1)["status"], "failed")
        self.assertEqual(self.offsets()[0], end1)
        self.assertEqual([e.get("window") for e in self.skips()], ["0-%d" % end1])
        rows = self.queued()
        self.assertEqual(len(rows), 1)
        new = rows[0]
        self.assertNotEqual(new["id"], job_id(1))
        self.assertEqual((json.loads(new["trigger"]), new["attempts"], new["calls"], new["result"], new["not_before"]),
                         (["continue"], 0, 0, None, None))
        self.drain(now="2026-12-09T10:30:00Z")
        done = [j for j in self.jobs(SID) if j["id"] == new["id"]][0]
        self.assertEqual((done["status"], done["window_from"]), ("done", end1))
        self.assertEqual(len(self.calls()), 3)
        later = "".join(c["stdin"] for c in self.calls()[1:])
        for start, contents in self.segs[SID]:
            if start >= end1:
                self.assertIn(contents[0].split(" ")[1] + " ", later)
        self.assertEqual(self.offsets()[0], self.size())

    def test_F41_G_chat_that_grew_during_the_wait(self):
        self.live()
        self.session()
        self.small()
        self.old()
        self.bulk(3)
        mark = self.segs[SID][-1][1][0].split(" ")[1] + " "
        end1 = self.piece_end()
        self.plan(NA)
        self.drain(now=DAY7)
        self.assertEqual(self.offsets()[0], end1)
        self.drain(now="2026-12-09T10:30:00Z")
        self.assertTrue(any(mark in c["stdin"] for c in self.calls()[1:]))

    def test_F41_G_give_up_stops_the_drain_for_distill(self):
        self.ready()
        self.other(SID_B)
        self.plan(NA)
        self.old(not_before="2026-12-02T10:00:00.000Z")
        self.waiting(2, 1, sid=SID_B, t1="2026-12-08T10:00:00.000Z", not_before="2026-12-09T09:00:00.000Z")
        self.seed_job(3, sid=SID_B, type="scan")
        row = self.job(2)
        self.drain(now=DAY7)
        self.assertEqual(len(self.calls()), 1)
        after = self.job(2)
        keys = ("status", "attempts", "calls", "result", "not_before")
        self.assertEqual([after[k] for k in keys], [row[k] for k in keys])
        self.assertEqual(self.job(3)["status"], "done")
        self.assertEqual([why for _, why in self.drains()], ["no_answer"])

    def test_F41_G_610_s_before_7_days_waits(self):
        self.ready()
        self.plan(NA)
        self.old(created_at="2026-11-25T10:00:00.000Z")
        now = "2026-12-09T09:50:00Z"
        self.drain(now=now)
        self.assert_waits(1, 5, now=now, t1=T1_OLD, not_before="2026-12-10T00:00:00.000Z")
        self.assertEqual(self.offsets()[0], 0)

    def test_F41_G_success_after_7_days_ends_done(self):
        self.ready()
        self.old()
        self.drain(now=DAY7)
        j = self.job(1)
        self.assertEqual((j["status"], j["result"]), ("done", None))
        self.assertIsNotNone(j["ended_at"])
        self.assertEqual(self.offsets()[::2], (self.size(), 0))

    def test_F41_G_trigger_after_give_up_starts_at_count_1(self):
        self.ready()
        self.plan(NA, NA)
        self.old()
        self.drain(now=DAY7)
        self.notes()
        self.compact(now="2026-12-09T10:20:00Z")
        rows = self.queued()
        self.assertEqual(len(rows), 1)
        now = "2026-12-09T10:30:00Z"
        self.drain(now=now)
        got = self.queued()
        self.assertEqual([j["id"] for j in got], [rows[0]["id"]])
        self.assertRegex(got[0]["result"] or "", r"\Ano_answer:1:")


class DailyCap(F41Case):
    def no_answer_at_cap_1(self):
        self.ready(distill_daily_cap=1)
        self.plan(NA)
        self.seed_job(1)
        self.drain()

    def capped_drain(self):
        self.no_answer_at_cap_1()
        row = self.job(1)
        self.drain(now="2026-12-02T10:25:00Z")
        return row

    def test_F41_H_no_answer_that_fills_the_cap(self):
        self.no_answer_at_cap_1()
        self.assert_waits(1, 1, calls=1)
        self.assertEqual(self.cap_days()["2026-12-02"][0], 1)
        self.assertEqual(self.events("distill_capped"), [])
        self.assertEqual(self.drains(), [(1, "no_answer")])

    def test_F41_H_next_claim_goes_back_for_the_cap(self):
        row = self.capped_drain()
        j = self.job(1)
        self.assertEqual((j["status"], j["not_before"], j["attempts"], j["calls"], j["result"]),
                         ("queued", "2026-12-03T00:00:00.000Z", 0, 1, row["result"]))
        self.assertEqual(len(self.calls()), 1)
        self.assertEqual([e.get("job_id") for e in self.events("distill_capped")], [job_id(1)])
        self.assertEqual(self.drains()[-1], (1, "capped"))
        self.assertEqual(len(self.retries()), 1)

    def test_F41_H_after_midnight_ends_done(self):
        self.capped_drain()
        self.plan(OK, OK)
        self.drain(now="2026-12-03T00:00:05Z")
        self.assertEqual(self.job(1)["status"], "done")
        self.assertEqual(self.cap_days()["2026-12-03"][0], 1)

    def test_F41_H_default_cap_counts_both_calls(self):
        self.ready()
        self.plan(NA, OK)
        self.seed_job(1)
        self.drain()
        self.drain(now=LATER)
        self.assertEqual(self.job(1)["status"], "done")
        self.assertEqual(self.cap_days()["2026-12-02"][0], 2)


if __name__ == "__main__":
    unittest.main()
