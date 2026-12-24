"""F41-J (trigger joins), F41-K (drain stops), F41-L (order), F41-M (lease, fence), F41-P (one queued row),
rulings B7 and B9."""
import json
import unittest

from f41_helper import (DEAD, NA, NOW_MS, OK, P, SID, SID_B, SID_C, T1, F41Case, between, job_id)

LATE = "2026-12-02T11:00:00.000Z"
KEPT = ("status", "not_before", "result", "attempts", "calls")
FOUR_HOURS = 3


class ATriggerJoins(F41Case):
    def joins(self, held, expect, act, count=6):
        self.live()
        self.session()
        self.notes(count=count)
        self.waiting(1, 1, not_before=LATE, trigger=json.dumps(held))
        row = self.job(1)
        act()
        rows = self.jobs(SID)
        self.assertEqual([j["id"] for j in rows], [job_id(1)])
        self.assertEqual(json.loads(rows[0]["trigger"]), expect)
        self.assertEqual([rows[0][k] for k in KEPT], [row[k] for k in KEPT])
        self.assertEqual(self.calls(), [])

    def test_F41_J_pre_compact_hook_appends(self):
        self.joins(["session_end"], ["session_end", "pre_compact"], self.compact)

    def test_F41_J_held_name_not_appended(self):
        self.joins(["pre_compact"], ["pre_compact"], self.compact)

    def test_F41_J_session_end_hook_appends(self):
        self.joins(["pre_compact"], ["pre_compact", "session_end"], self.session_end)

    def test_F41_J_key_moment_appends(self):
        self.joins(["pre_compact"], ["pre_compact", "key_moment"], lambda: self.tool("git commit -m x"), count=20)

    def test_F41_J_nightly_appends(self):
        def nightly():
            self.set_session(last_hook_at="2026-12-01T09:00:00.000Z")
            self.assertEqual(self.pa("nightly", "--no-backup")[0], 0)
        self.joins(["pre_compact"], ["pre_compact", "nightly"], nightly)

    def test_F41_J_job_line_has_the_full_list(self):
        self.ready()
        self.waiting(1, 1, not_before=LATE)
        self.session_end()
        self.drain(now="2026-12-02T11:00:30Z")
        self.assertEqual([e.get("trigger") for e in self.job_lines(1)], [["pre_compact", "session_end"]])


class TheDrainStops(F41Case):
    def two_chats(self):
        self.ready()
        self.other(SID_B)
        self.plan(NA, NA)
        self.seed_job(1, created_at="2026-12-02T09:00:00.000Z")
        self.seed_job(2, sid=SID_B, created_at="2026-12-02T09:10:00.000Z")
        self.seed_job(3, sid=SID_B, type="scan", created_at="2026-12-02T09:20:00.000Z")
        self.drain()

    def test_F41_K_first_drain_leaves_the_other_distill_job(self):
        self.two_chats()
        self.assertEqual(len(self.calls()), 1)
        self.assert_waits(1, 1, calls=1)
        j = self.job(2)
        self.assertEqual((j["status"], j["attempts"], j["calls"], j["not_before"]), ("queued", 0, 0, None))
        self.assertEqual(self.job(3)["status"], "done")
        last = self.events()[-1]
        self.assertEqual((last.get("ev"), last.get("claimed"), last.get("why")), ("job_drain", 2, "no_answer"))

    def test_F41_K_second_drain_claims_the_other_job(self):
        self.two_chats()
        self.drain(now="2026-12-02T10:01:30Z")
        self.assertEqual(len(self.calls()), 2)
        self.assertEqual(self.job(2)["calls"], 1)

    def test_B7_why_limit_before_no_answer(self):
        self.one_call({"raw": "", "sleep": 2}, PA_DRAIN_LIMIT_S="1")
        self.assert_no_answer()
        self.assertEqual([why for _, why in self.drains()], ["limit"])


class TheOrder(F41Case):
    def two(self):
        self.ready()
        self.other(SID_B)
        self.waiting(1, 1, not_before="2026-12-02T09:00:00.000Z", created_at="2026-12-02T08:00:00.000Z")
        self.seed_job(2, sid=SID_B, created_at="2026-12-02T09:00:00.000Z")

    def test_F41_L_waiting_job_after_all_plain_jobs(self):
        self.two()
        self.other(SID_C)
        self.seed_job(3, sid=SID_C, created_at="2026-12-02T09:30:00.000Z", not_before="2026-12-02T09:30:00.000Z")
        self.drain()
        self.assertEqual([e.get("job_id") for e in self.events("job")], [job_id(3), job_id(2), job_id(1)])

    def test_F41_L_no_answer_does_not_take_the_other_call(self):
        self.two()
        self.plan(OK, NA)
        self.drain()
        self.assertEqual(self.job(2)["status"], "done")
        self.assert_waits(1, 2, t1=T1)

    def test_B9_waiting_jobs_oldest_not_before_first(self):
        self.ready()
        self.other(SID_B)
        self.waiting(1, 1, not_before="2026-12-02T09:30:00.000Z", created_at="2026-12-02T08:00:00.000Z")
        self.waiting(2, 1, sid=SID_B, not_before="2026-12-02T09:00:00.000Z", created_at="2026-12-02T09:00:00.000Z")
        self.drain()
        self.assertEqual([e.get("job_id") for e in self.events("job")], [job_id(2), job_id(1)])


class LeaseAndFence(F41Case):
    def fenced(self, variant):
        self.ready()
        self.seed_job(1)
        self.plan({"raw": "", "sql": [list(self.fence_variants(1)[variant])]})
        self.drain()
        after = [j for j in self.calls()[0]["jobs_after"] if j["id"] == job_id(1)]
        self.assertEqual(self.job(1), after[0])
        self.assertEqual(self.offsets(), (0, None, 0))
        self.assertEqual([e.get("job_id") for e in self.events("lease_lost")], [job_id(1)])
        self.assertEqual(self.retries(), [])

    def test_F41_M_attempts_changed_during_the_call(self):
        self.fenced(0)

    def test_F41_M_pid_changed_during_the_call(self):
        self.fenced(1)

    def test_F41_M_status_queued_during_the_call(self):
        self.fenced(2)

    def test_F41_M_expired_lease_with_a_count_attempts_2(self):
        self.ready()
        self.plan(NA)
        self.expired(1, attempts=2)
        self.drain()
        self.assert_waits(1, FOUR_HOURS, t1=T1, attempts=2, calls=3)

    def test_F41_M_expired_lease_with_a_count_attempts_3(self):
        self.ready()
        self.expired(1, attempts=3)
        self.drain()
        j = self.job(1)
        self.assertEqual(j["status"], "failed")
        self.assertIsNotNone(j["ended_at"])
        self.assertEqual(self.calls(), [])
        self.assertEqual(self.offsets()[0], 0)
        self.assertEqual(self.skips(), [])


class OneQueuedRow(F41Case):
    def insert_k(self, trigger, not_before=None):
        """The stub step that inserts row K (job 2) during the call of J."""
        return ["INSERT INTO jobs (id, type, project_id, sid, trigger, status, not_before, created_at) "
                "VALUES (?, 'distill', ?, ?, ?, 'queued', ?, ?)",
                [job_id(2), self.project_id, SID, json.dumps(trigger), not_before, NOW_MS]]

    def way_back(self, trigger, not_before=None):
        self.ready()
        self.plan({"raw": "", "sql": [self.insert_k(trigger, not_before)]})
        self.seed_job(1)
        self.drain()

    def assert_dropped(self, n, into):
        j = self.job(n)
        self.assertEqual((j["status"], j["result"]), ("dropped", "merged:" + job_id(into)))
        self.assertTrue(between(j["ended_at"], P))

    def test_F41_P_way_back_merges_the_new_trigger(self):
        self.way_back(["session_end"])
        self.assert_waits(1, 1, calls=1)
        self.assertEqual(json.loads(self.job(1)["trigger"]), ["pre_compact", "session_end"])
        self.assert_dropped(2, into=1)
        self.assertEqual([j["id"] for j in self.queued()], [job_id(1)])
        self.drain(now="2026-12-02T10:01:30Z")
        self.assertEqual(len(self.calls()), 1)
        self.assertEqual(len(self.retries()), 1)

    def test_F41_P_way_back_held_trigger_not_appended(self):
        self.way_back(["pre_compact"])
        self.assertEqual(json.loads(self.job(1)["trigger"]), ["pre_compact"])
        self.assert_dropped(2, into=1)

    def test_F41_P_way_back_takes_the_later_time(self):
        later = "2026-12-03T00:00:00.000Z"
        self.way_back(["session_end"], later)
        self.assert_waits(1, 1, not_before=later)
        self.assertEqual([e.get("not_before") for e in self.retries()], [later])

    def test_F41_P_way_back_keeps_its_step_over_an_earlier_time(self):
        self.way_back(["session_end"], "2026-12-02T10:05:00.000Z")
        self.assert_waits(1, 1)

    def returned(self, step):
        self.ready()
        self.plan(step)
        self.expired(1, attempts=2, not_before=DEAD)
        self.seed_job(2, trigger='["session_end"]')
        self.drain()
        self.assert_dropped(2, into=1)
        self.assertEqual(len(self.calls()), 1)

    def test_F41_P_expired_lease_then_success(self):
        self.returned(OK)
        j = self.job(1)
        self.assertEqual((j["status"], j["attempts"], j["result"]), ("done", 3, None))
        self.assertEqual([e.get("trigger") for e in self.job_lines(1)], [["pre_compact", "session_end"]])

    def test_F41_P_expired_lease_then_no_answer(self):
        self.returned(NA)
        self.assert_waits(1, FOUR_HOURS, t1=T1, attempts=2)

    def test_F41_P_expired_lease_count_0_is_dropped(self):
        self.ready()
        self.seed_running(1, SID, lease=DEAD)
        self.seed_job(2, trigger='["session_end"]')
        self.drain()
        j = self.job(1)
        self.assertEqual((j["status"], j["result"]), ("dropped", "merged:" + job_id(2)))


if __name__ == "__main__":
    unittest.main()
