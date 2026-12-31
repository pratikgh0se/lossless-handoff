"""Step 1: clauses W2-1A to W2-1I. No transcript here holds a tool use (ruling A9)."""
import datetime
import json
import os
import unittest

from s5w2_helper import (Case, DEAD, OWNER2, SID, SID2, SID3, at, job_id, ms, said, stamp)

UNSEEN_WORDS = "keep the release notes short and plain"


class Step1(Case):
    def empty_window(self, sid=SID):
        self.x("UPDATE sessions SET distill_off = ? WHERE sid = ?", (self.size(sid), sid))

    def other_project(self):
        self.session(SID3, "the third chat is about another tool", root=self.git_root("capsule-corp"))
        return self.q("SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'",
                      (SID3,))[0]["project_id"]

    def claimed_case(self, kind):
        self.session()
        self.seed_job(1, kind)
        pid = self.drain()
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"], job["pid"]), ("done", 1, 0, pid))
        started = stamp(job["started_at"])
        self.assertLessEqual(stamp(ms(120)), started)
        self.assertLessEqual(started, stamp(ms(420)))
        self.assertEqual(stamp(job["lease_until"]) - started, datetime.timedelta(seconds=90))
        self.assertIsNotNone(job["ended_at"])
        self.assertEqual([(e.get("type"), e.get("status"), e.get("attempts"), e.get("calls"))
                          for e in self.job_lines(1)], [(kind, "done", 1, 0)])

    def test_W2_1A_queued_scan_job_is_claimed_and_done(self):
        self.claimed_case("scan")

    def test_W2_1A_queued_guard_line_job_is_claimed_and_done(self):
        self.claimed_case("guard_line")

    def test_W2_1A_second_drain_changes_neither_row(self):
        self.session()
        self.seed_job(1, "scan")
        self.seed_job(2, "guard_line")
        self.drain()
        before = (self.job(1), self.job(2))
        self.assertEqual((before[0]["status"], before[1]["status"]), ("done", "done"))
        self.drain(now=at(240))
        self.assertEqual((self.job(1), self.job(2)), before)

    def test_W2_1B_scan_job_confirms_unseen_typed_record_and_moves_cursor(self):
        self.session()
        self.add([self.typed_record(SID, self.root, UNSEEN_WORDS, "p2", "u2", ms(5))])
        self.scan(1)
        self.assertEqual(self.owner_rows("prompt:p2"),
                         [{"source_id": "prompt:p2", "kind": "typed", "confirmed": 1}])
        self.assertEqual(self.cursor(), self.size())

    def test_W2_1B_scan_job_reads_every_session_of_the_chain(self):
        self.session()
        self.add([said(u, "text of " + u) for u in ("uu-U", "uu-C1", "uu-C2")])
        self.assertEqual(self.pre_compact(now=at(60))[0], 0)
        self.start_successor(SID2, self.successor_records(SID2, ["uu-U", "uu-C1", "uu-C2"]), at(600))
        self.assertEqual(self.chain_of(SID2), self.chain_of(SID))
        self.x("DELETE FROM jobs")
        self.add([self.typed_record(SID, self.root, UNSEEN_WORDS, "p2", "u2", ms(5))])
        self.scan(1, SID2, now=at(700))
        self.assertEqual(len(self.owner_rows("prompt:p2")), 1)
        self.assertEqual(self.cursor(SID), self.size(SID))

    def test_W2_1C_live_scan_row_blocks_scan_of_same_session(self):
        self.session()
        self.seed_running(1, "scan")
        self.seed_job(2, "scan")
        self.drain()
        self.assertEqual(self.state(2), ("queued", 0))

    def test_W2_1C_live_scan_row_leaves_scan_of_other_session_claimable(self):
        self.session()
        self.session(SID2, OWNER2)
        self.seed_running(1, "scan", SID)
        self.seed_job(2, "scan", SID2)
        self.drain()
        self.assertEqual(self.state(2), ("done", 1))

    def test_W2_1C_live_guard_line_row_blocks_guard_line_of_same_project(self):
        self.session()
        self.seed_running(1, "guard_line")
        self.seed_job(2, "guard_line")
        self.drain()
        self.assertEqual(self.state(2), ("queued", 0))

    def test_W2_1C_live_guard_line_row_leaves_guard_line_of_other_project_claimable(self):
        self.session()
        other = self.other_project()
        self.seed_running(1, "guard_line")
        self.seed_job(2, "guard_line", project_id=other)
        self.drain()
        self.assertEqual(self.state(2), ("done", 1))

    def test_W2_1C_expired_running_row_takes_no_slot(self):
        self.session()
        self.seed_running(1, "scan", lease=DEAD, attempts=3)
        self.seed_job(2, "scan")
        self.drain()
        self.assertEqual(self.state(2), ("done", 1))

    def test_W2_1C_three_running_scans_of_other_sessions_do_not_block(self):
        self.session()
        for n in (1, 2, 3):
            self.seed_running(n, "scan", "other-%d" % n)
        self.seed_job(4, "scan")
        self.drain()
        self.assertEqual(self.state(4), ("done", 1))

    def test_W2_1C_running_distill_row_does_not_block_scan_of_same_session(self):
        self.session()
        self.seed_running(1, "distill")
        self.seed_job(2, "scan")
        self.drain()
        self.assertEqual(self.state(2), ("done", 1))

    def test_W2_1C_running_scan_row_does_not_block_distill_of_same_session(self):
        self.live()
        self.session()
        self.empty_window()
        self.seed_running(1, "scan")
        self.seed_job(2, "distill")
        self.drain()
        self.assertEqual(self.state(2), ("done", 1))

    # W2-1D: a live row of the same slot keeps the returned row queued, so its state can be read.
    def back_to_queued(self, kind):
        self.session()
        self.seed_running(1, kind)
        self.seed_running(2, kind, lease=DEAD, attempts=2)
        self.drain()
        self.assertEqual(self.state(2), ("queued", 2))

    def test_W2_1D_expired_scan_row_goes_back_to_queued(self):
        self.back_to_queued("scan")

    def test_W2_1D_expired_distill_row_goes_back_to_queued(self):
        self.live()
        self.back_to_queued("distill")

    def test_W2_1D_expired_guard_line_row_goes_back_to_queued(self):
        self.back_to_queued("guard_line")

    def fails_at_three(self, kind):
        self.session()
        self.seed_running(1, kind, lease=DEAD, attempts=3)
        self.drain()
        self.assertEqual(self.state(1), ("failed", 3))
        self.assertIsNotNone(self.job(1)["ended_at"])

    def test_W2_1D_expired_scan_row_at_attempts_3_fails(self):
        self.fails_at_three("scan")

    def test_W2_1D_expired_distill_row_at_attempts_3_fails(self):
        self.fails_at_three("distill")

    def test_W2_1D_expired_guard_line_row_at_attempts_3_fails(self):
        self.fails_at_three("guard_line")

    def merges(self, kind):
        self.session()
        self.empty_window()
        self.seed_job(1, kind, trigger='["pre_compact"]')
        self.seed_running(2, kind, lease=DEAD, trigger='["session_end"]')
        self.drain()
        self.assertEqual(self.state(2), ("dropped", 1))
        self.assertEqual(self.job(2)["result"], "merged:" + job_id(1))
        self.assertEqual(json.loads(self.job(1)["trigger"]), ["pre_compact", "session_end"])

    def test_W2_1D_expired_scan_row_merges_into_queued_twin(self):
        self.merges("scan")

    def test_W2_1D_expired_distill_row_merges_into_queued_twin(self):
        self.merges("distill")

    def test_W2_1D_expired_guard_line_row_merges_into_queued_twin(self):
        self.merges("guard_line")

    def test_W2_1D_returned_job_is_claimed_in_the_same_drain(self):
        self.session()
        self.seed_running(1, "scan", lease=DEAD, attempts=1)
        self.drain()
        self.assertEqual(self.state(1), ("done", 2))

    def queued_unbuilt(self, kind, **cols):
        self.session()
        self.seed_job(1, kind, sid=None, **cols)
        before = self.job(1)
        self.drain()
        self.assertEqual(self.job(1), before)

    def test_W2_1E_queued_index_words_row_is_unchanged(self):
        self.queued_unbuilt("index_words", project_id=None)

    def test_W2_1E_queued_export_row_is_unchanged(self):
        self.queued_unbuilt("export")

    def expired_unbuilt(self, kind, **cols):
        self.session()
        self.seed_running(1, kind, sid=None, lease=DEAD, **cols)
        self.drain()
        self.assertEqual(self.state(1), ("queued", 1))
        self.assertEqual(self.job_lines(1), [])

    def test_W2_1E_expired_index_words_row_goes_back_and_is_not_claimed(self):
        self.expired_unbuilt("index_words", project_id=None)

    def test_W2_1E_expired_export_row_goes_back_and_is_not_claimed(self):
        self.expired_unbuilt("export")

    def test_W2_1E_expired_index_meaning_row_goes_back_and_is_not_claimed(self):
        self.expired_unbuilt("index_meaning", project_id=None)

    def test_W2_1E_expired_embed_entries_row_goes_back_and_is_not_claimed(self):
        self.expired_unbuilt("embed_entries", project_id=None)

    def unbuilt_fails(self, kind):
        self.session()
        self.seed_running(1, kind, sid=None, lease=DEAD, attempts=3)
        self.drain()
        self.assertEqual(self.state(1), ("failed", 3))
        self.assertIsNotNone(self.job(1)["ended_at"])

    def test_W2_1E_expired_index_words_row_at_attempts_3_fails(self):
        self.unbuilt_fails("index_words")

    def test_W2_1E_expired_export_row_at_attempts_3_fails(self):
        self.unbuilt_fails("export")

    def test_W2_1E_running_chain_repair_row_without_lease_is_unchanged(self):
        self.session()
        self.seed_job(1, "chain_repair", status="running", attempts=1, pid=1, started_at=DEAD)
        before = self.job(1)
        self.drain()
        self.assertEqual(self.job(1), before)

    def test_W2_1F_no_model_program_stops_distill_claims_only(self):
        self.live()
        self.session()
        self.empty_window()
        self.seed_job(1, "distill")
        self.seed_job(2, "scan")
        self.seed_job(3, "guard_line")
        self.drain(PA_CLAUDE_BIN=os.path.join(self.t, "no-such-program"))
        self.assertEqual([self.state(n) for n in (1, 2, 3)], [("queued", 0), ("done", 1), ("done", 1)])
        self.assertEqual(self.drains(), [(2, "no_program")])

    def test_W2_1G_daily_cap_stops_distill_claims_only(self):
        self.live()
        self.session()
        self.session(SID2, OWNER2)
        self.empty_window(SID)
        self.empty_window(SID2)
        self.x("INSERT INTO cap_days (day, calls, tokens) VALUES ('2026-12-02', 100, 0)")
        self.seed_job(1, "distill")
        self.seed_job(2, "scan")
        self.seed_job(3, "guard_line")
        self.seed_job(4, "distill", SID2)
        self.drain()
        self.assertEqual([self.state(n) for n in (1, 2, 3, 4)],
                         [("queued", 0), ("done", 1), ("done", 1), ("queued", 0)])
        self.assertEqual(self.job(1)["not_before"], "2026-12-03T00:00:00.000Z")
        self.assertIsNone(self.job(4)["not_before"])
        self.assertEqual(self.drains(), [(3, "capped")])

    def order(self):
        ids = [e.get("job_id") for e in self.events("job")]
        return ids

    def test_W2_1H_jobs_with_not_before_come_first_oldest_not_before_first(self):
        self.session()
        self.session(SID2, OWNER2)
        self.seed_job(1, "scan", SID)
        self.seed_job(2, "guard_line", not_before=ms(20))
        self.seed_job(3, "scan", SID2, not_before=ms(10))
        self.drain()
        self.assertEqual(self.order(), [job_id(3), job_id(2), job_id(1)])

    def test_W2_1H_oldest_created_at_first_across_types(self):
        self.live()
        self.session()
        self.empty_window()
        self.seed_job(1, "scan", created_at=ms(30))
        self.seed_job(2, "guard_line", created_at=ms(20))
        self.seed_job(3, "distill", created_at=ms(10))
        self.drain()
        self.assertEqual(self.order(), [job_id(3), job_id(2), job_id(1)])

    def test_W2_1I_two_drains_claim_each_scan_job_once(self):
        sids = ["sess-par-%02d" % i for i in range(20)]
        for sid in sids:
            self.session(sid, "note for the chat named " + sid)
        for n, sid in enumerate(sids, 1):
            self.seed_job(n, "scan", sid)
        procs = [self.start(["job", "run", "--drain"], now=at(120)) for _ in range(2)]
        for p in procs:
            p.communicate("", timeout=30)
        self.assertEqual([p.returncode for p in procs], [0, 0])
        self.assertEqual([self.state(n) for n in range(1, 21)], [("done", 1)] * 20)
        self.assertEqual([len(self.job_lines(n)) for n in range(1, 21)], [1] * 20)


if __name__ == "__main__":
    unittest.main()
