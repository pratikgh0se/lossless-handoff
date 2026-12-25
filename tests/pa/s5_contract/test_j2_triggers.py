"""Step 2: distill triggers and drain spawn (S5-2A to S5-2H)."""
import json
import re
import time
import unittest

from s5_helper import DEAD, NOW_MS, SID, S5Case, alive, at, job_id, kill, ms, within

OLD = "2026-12-01T09:00:00.000Z"
RECENT = "2026-12-01T11:00:00.000Z"
SPAWN = {"PA_NO_SPAWN": None, "PA_DRAIN_LIMIT_S": "3"}


class Step2(S5Case):
    def ready(self, *sids, **config):
        self.live(**config)
        for sid in sids or (SID,):
            self.session(sid)
            self.notes(sid, 20)

    def open_bytes(self, count, sid=SID):
        self.set_session(sid, distill_off=self.size(sid) - count)

    # ---- S5-2A ----------------------------------------------------------------
    def due_rule(self, run, count, queued):
        self.ready()
        self.open_bytes(count)
        run(now=at(60))
        self.assertEqual(len(self.jobs()), 1 if queued else 0)

    def test_S5_2A_pre_compact_with_999_open_bytes_queues_nothing(self):
        self.due_rule(self.compact, 999, False)

    def test_S5_2A_pre_compact_with_1000_open_bytes_queues_a_job(self):
        self.due_rule(self.compact, 1000, True)

    def test_S5_2A_session_end_with_999_open_bytes_queues_nothing(self):
        self.due_rule(self.session_end, 999, False)

    def test_S5_2A_session_end_with_1000_open_bytes_queues_a_job(self):
        self.due_rule(self.session_end, 1000, True)

    def row_case(self, run, name):
        self.ready()
        self.open_bytes(1000)
        run(now=at(61))
        job = self.jobs()[0]
        self.assertTrue(re.fullmatch(r"[0-9A-HJKMNP-TV-Z]{26}", job["id"]))
        self.assertEqual([job[k] for k in ("type", "project_id", "status", "attempts", "calls", "created_at")],
                         ["distill", self.project_id, "queued", 0, 0, ms(61)])
        self.assertEqual(json.loads(job["trigger"]), [name])
        for col in ("window_from", "window_to", "lease_until", "pid", "not_before", "started_at", "ended_at"):
            self.assertIsNone(job[col])

    def test_S5_2A_pre_compact_row_has_the_r6_columns_and_trigger(self):
        self.row_case(self.compact, "pre_compact")

    def test_S5_2A_session_end_row_has_the_r6_columns_and_trigger(self):
        self.row_case(self.session_end, "session_end")

    def test_S5_2A_session_end_still_sets_ended_at(self):
        self.ready()
        self.open_bytes(1000)
        self.session_end(now=at(61))
        self.assertIsNotNone(self.col("ended_at"))

    # ---- S5-2B ----------------------------------------------------------------
    def key_moment(self, command, error=None):
        self.ready()
        self.tool(command, error=error, now=at(60))
        self.assertEqual(self.triggers(), [["key_moment"]])
        self.assertTrue(within(self.col("last_key_moment_distill"), 60))

    def test_S5_2B_commit_queues_key_moment_and_sets_column(self):
        self.key_moment("git commit -m x")

    def test_S5_2B_pr_create_queues_key_moment_and_sets_column(self):
        self.key_moment("gh pr create --fill")

    def test_S5_2B_build_fail_queues_key_moment_and_sets_column(self):
        self.key_moment("go test ./...", "exit status 1")

    def test_S5_2B_guard_block_queues_key_moment_and_sets_column(self):
        self.key_moment("rm -rf build", "PreToolUse:Bash hook error: BLOCKED by dcg rm")

    def test_S5_2B_tool_event_that_is_no_key_moment_queues_nothing(self):
        self.ready()
        self.tool("ls -la", now=at(60))
        self.assertEqual(self.jobs(), [])

    def test_S5_2B_3999_open_bytes_queues_nothing_and_column_stays(self):
        self.ready()
        self.open_bytes(3999)
        self.tool("git commit -m x", now=at(61))
        self.assertEqual(self.jobs(), [])
        self.assertIsNone(self.col("last_key_moment_distill"))

    def test_S5_2B_4000_open_bytes_queues_a_job(self):
        self.ready()
        self.open_bytes(4000)
        self.tool("git commit -m x", now=at(62))
        self.assertEqual(len(self.jobs()), 1)

    def test_S5_2B_14_minutes_after_the_last_one_queues_nothing_and_column_stays(self):
        self.ready()
        self.open_bytes(4000)
        self.set_session(last_key_moment_distill=ms(62))
        self.tool("git commit -m x", now=at(62 + 14 * 60))
        self.assertEqual(self.jobs(), [])
        self.assertEqual(self.col("last_key_moment_distill"), ms(62))

    def test_S5_2B_16_minutes_after_the_last_one_queues_and_sets_column(self):
        self.ready()
        self.open_bytes(4000)
        self.set_session(last_key_moment_distill=ms(62))
        self.tool("git commit -m x", now=at(62 + 16 * 60))
        self.assertEqual(self.triggers(), [["key_moment"]])
        self.assertTrue(within(self.col("last_key_moment_distill"), 62 + 16 * 60))

    # ---- S5-2C ----------------------------------------------------------------
    def test_S5_2C_due_trigger_merges_into_queued_job_of_same_session(self):
        self.ready()
        self.compact(now=at(60))
        first = self.jobs()[0]["id"]
        self.session_end(now=at(61))
        self.compact(now=at(62))
        self.assertEqual([j["id"] for j in self.jobs()], [first])
        self.assertEqual(self.triggers(), [["pre_compact", "session_end"]])

    def test_S5_2C_running_row_does_not_block_a_second_insert(self):
        self.ready()
        self.compact(now=at(60))
        first = self.jobs()[0]["id"]
        self.rows("UPDATE jobs SET status = 'running', attempts = 1, pid = 1, started_at = ?, lease_until = ? "
                  "WHERE id = ?", (NOW_MS, ms(0, 11), first))
        self.compact(now=at(63))
        self.assertEqual([(j["status"], json.loads(j["trigger"])) for j in self.jobs()],
                         [("running", ["pre_compact"]), ("queued", ["pre_compact"])])

    # ---- S5-2D ----------------------------------------------------------------
    def all_triggers(self, sid):
        self.compact(sid, now=at(60))
        self.tool("git commit -m x", sid, now=at(61))
        self.session_end(sid, now=at(62))

    def test_S5_2D_capture_mode_queues_nothing(self):
        self.session()
        self.notes(count=20)
        self.all_triggers(SID)
        self.assertEqual(self.jobs(), [])

    def test_S5_2D_sdk_cli_session_queues_nothing(self):
        self.live()
        self.session("s-sdk", entrypoint="sdk-cli")
        self.notes("s-sdk", 20)
        for event, name in (("pre-compact", "PreCompact"), ("session-end", "SessionEnd")):
            self.hook(event, name, sid="s-sdk", entrypoint="sdk-cli")
        self.tool("git commit -m x", "s-sdk", entrypoint="sdk-cli")
        self.assertEqual(self.jobs(), [])

    def test_S5_2D_interactive_zero_session_queues_nothing(self):
        self.live()
        self.session("s-zero")
        self.notes("s-zero", 20)
        self.set_session("s-zero", interactive=0)
        self.all_triggers("s-zero")
        self.assertEqual(self.jobs(), [])

    def test_S5_2D_pa_distiller_env_queues_nothing(self):
        self.live()
        self.session()
        self.notes(count=20)
        guard = {"extra_env": {"PA_DISTILLER": "1"}}
        self.compact(**guard)
        self.tool("git commit -m x", **guard)
        self.session_end(**guard)
        self.assertEqual(self.jobs(), [])

    # ---- S5-2E ----------------------------------------------------------------
    def test_S5_2E_nightly_queues_job_with_nightly_trigger_for_a_due_session(self):
        self.ready()
        self.set_session(last_hook_at=OLD, distill_off=self.size() - 1000)
        self.assertEqual(self.pa("nightly", "--no-backup")[0], 0)
        self.assertEqual(self.triggers(), [["nightly"]])
        self.assertEqual(self.jobs()[0]["created_at"], NOW_MS)

    def test_S5_2E_nightly_queues_for_distill_fails_below_2(self):
        self.ready()
        self.set_session(last_hook_at=OLD, distill_fails=1)
        self.assertEqual(self.pa("nightly", "--no-backup")[0], 0)
        self.assertEqual(self.triggers(), [["nightly"]])

    def test_S5_2E_nightly_merges_into_a_queued_job(self):
        self.ready()
        self.set_session(last_hook_at=OLD)
        self.seed_job(1)
        self.assertEqual(self.pa("nightly", "--no-backup")[0], 0)
        self.assertEqual(self.triggers(), [["pre_compact", "nightly"]])

    def test_S5_2E_nightly_skips_a_session_with_a_hook_in_the_last_23_hours(self):
        self.ready()
        self.set_session(last_hook_at=RECENT)
        self.assertEqual(self.pa("nightly", "--no-backup")[0], 0)
        self.assertEqual(self.jobs(), [])

    def test_S5_2E_nightly_skips_a_session_with_999_open_bytes(self):
        self.ready()
        self.set_session(last_hook_at=OLD, distill_off=self.size() - 999)
        self.assertEqual(self.pa("nightly", "--no-backup")[0], 0)
        self.assertEqual(self.jobs(), [])

    def test_S5_2E_nightly_skips_a_session_with_distill_fails_2(self):
        self.ready()
        self.set_session(last_hook_at=OLD, distill_fails=2)
        self.assertEqual(self.pa("nightly", "--no-backup")[0], 0)
        self.assertEqual(self.jobs(), [])

    def test_S5_2E_nightly_skips_a_session_that_is_not_interactive(self):
        self.live()
        self.session("s-sdk", entrypoint="sdk-cli")
        self.notes("s-sdk", 20)
        self.set_session("s-sdk", last_hook_at=OLD)
        self.assertEqual(self.pa("nightly", "--no-backup")[0], 0)
        self.assertEqual(self.jobs(), [])

    def test_S5_2E_nightly_in_capture_mode_queues_nothing(self):
        self.session()
        self.notes(count=20)
        self.set_session(last_hook_at=OLD)
        self.assertEqual(self.pa("nightly", "--no-backup")[0], 0)
        self.assertEqual(self.jobs(), [])

    # ---- S5-2F ----------------------------------------------------------------
    def fill(self, count, special):
        for n in range(1, count + 1):
            self.seed_job(n, sid="fill-%d" % n, created_at=ms(n, 8), trigger=special.get(n, '["session_end"]'))

    def scans(self, sid=SID):
        return self.rows("SELECT * FROM jobs WHERE type = 'scan' AND sid = ? ORDER BY created_at, id", (sid,))

    def queued(self):
        return len(self.rows("SELECT id FROM jobs WHERE status = 'queued'"))

    def test_S5_2F_full_queue_drops_oldest_key_moment_only_job(self):
        self.ready("s-a")
        self.fill(200, {1: '["pre_compact"]', 2: '["key_moment","pre_compact"]', 3: '["key_moment"]',
                        4: '["key_moment"]'})
        self.compact("s-a", now=at(60))
        for n in (3, 4):
            self.assertEqual(self.job(n)["status"], "dropped")
            self.assertIsNotNone(self.job(n)["ended_at"])
        self.assertEqual([self.job(n)["status"] for n in (1, 2)], ["queued"] * 2)

    def test_S5_2F_full_queue_inserts_the_new_job_and_logs_job_drop_of_the_dropped(self):
        self.ready("s-a")
        self.fill(200, {3: '["key_moment"]', 4: '["key_moment"]'})
        self.compact("s-a", now=at(60))
        self.assertEqual(len(self.jobs("s-a")), 1)
        self.assertEqual(len(self.scans("s-a")), 1)
        self.assertEqual([e.get("job_id") for e in self.events("job_drop")], [job_id(3), job_id(4), None])
        self.assertEqual(self.queued(), 200)

    def test_S5_2F_full_queue_without_key_moment_job_inserts_nothing_and_logs_job_drop(self):
        self.ready("s-b")
        self.fill(200, {})
        self.compact("s-b", now=at(61))
        self.assertEqual(self.jobs("s-b"), [])
        self.assertEqual(self.scans("s-b"), [])
        self.assertEqual(len(self.events("job_drop")), 3)
        self.assertEqual(self.queued(), 200)

    def near_full(self, count):
        self.ready("s-c")
        self.fill(count, {3: '["key_moment"]'})
        self.compact("s-c", now=at(62))
        self.assertEqual(len(self.jobs("s-c")), 1)
        self.assertEqual(len(self.scans("s-c")), 1)
        self.assertEqual(self.queued(), 200)

    def test_S5_2F_queue_of_198_inserts_and_drops_nothing(self):
        self.near_full(198)
        self.assertEqual([e.get("job_id") for e in self.events("job_drop")], [None])
        self.assertEqual(self.job(3)["status"], "queued")

    def test_S5_2F_queue_of_199_inserts_both_jobs_and_drops_one(self):
        self.near_full(199)
        self.assertEqual([e.get("job_id") for e in self.events("job_drop")], [job_id(3), None])
        self.assertEqual(self.job(3)["status"], "dropped")

    # ---- spawn (ruling R17): every window here has no segment record ------------
    def quiet_session(self, sid=SID):
        self.session(sid)
        self.set_session(sid, distill_off=self.size(sid))
        self.meta(sid)

    def kill_drains(self):
        for e in self.events("job_drain"):
            if isinstance(e.get("pid"), int) and e["pid"] > 1 and alive(e["pid"]):
                kill(e["pid"])

    def one_drain(self, spawner_pid, claims=1, drained=None):
        def done():
            jobs = self.jobs() + self.scans()
            return len(jobs) == claims and all(j["status"] == "done" for j in jobs) and self.events("job_drain")

        pid = None
        try:
            self.wait_for(done, 30)
        finally:
            jobs = self.jobs()
            pid = jobs[0]["pid"] if jobs else None
            if pid and pid > 1:
                self.addCleanup(lambda: alive(pid) and kill(pid))
        self.assertNotEqual(pid, spawner_pid)
        self.wait_for(lambda: not alive(pid), 20)
        self.assertEqual(self.drains(), [(drained or claims, "empty")])

    def test_S5_2G_hook_that_queued_a_claimable_job_starts_one_drain(self):
        self.live()
        self.addCleanup(self.kill_drains)
        self.quiet_session()
        args, kw = self.hook_args("pre-compact", "PreCompact", trigger="auto", custom_instructions="",
                                  extra_env=SPAWN)
        p = self.start(args, **kw)
        self.assertEqual(self.finish(p), (0, ""))
        self.one_drain(p.pid, claims=2, drained=3)

    def test_S5_2G_nightly_with_a_claimable_job_starts_one_drain(self):
        self.live()
        self.addCleanup(self.kill_drains)
        self.quiet_session()
        self.set_session(last_hook_at=OLD)
        p = self.start(["nightly", "--no-backup"], **SPAWN)
        self.finish(p)
        self.one_drain(p.pid)

    def test_S5_2G_no_spawn_env_leaves_the_job_queued_and_logs_no_job_drain(self):
        self.live()
        self.addCleanup(self.kill_drains)
        self.quiet_session()
        self.compact()
        time.sleep(5)
        self.assertEqual(self.events("job_drain"), [])
        self.assertEqual([(j["status"], j["attempts"]) for j in self.jobs()], [("queued", 0)])

    # ---- S5-2H ----------------------------------------------------------------
    def test_S5_2H_hook_that_queued_nothing_starts_no_drain(self):
        self.live()
        self.addCleanup(self.kill_drains)
        self.quiet_session()
        self.assertLess(self.size(), 65536)
        self.assertEqual(self.hook("prompt", "UserPromptSubmit", prompt="go on", prompt_id="p2",
                                   extra_env=SPAWN)[0], 0)
        time.sleep(5)
        self.assertEqual(self.jobs(), [])
        self.assertEqual(self.scans(), [])
        self.assertEqual(self.events("job_drain"), [])

    def test_S5_2H_hook_that_inserted_a_job_with_no_free_slot_starts_no_drain(self):
        self.live()
        self.addCleanup(self.kill_drains)
        self.quiet_session()
        self.seed_running(1, "other-1")
        self.seed_running(2, "other-2")
        self.seed_running(3, SID, type="scan")
        self.seed_running(4, None, type="index_words")
        self.compact(extra_env=SPAWN)
        time.sleep(5)
        self.assertEqual(self.events("job_drain"), [])
        self.assertEqual([(j["status"], j["attempts"]) for j in self.jobs(SID)], [("queued", 0)])
        self.assertEqual([(j["status"], j["attempts"]) for j in self.scans() if j["id"] != job_id(3)],
                         [("queued", 0)])

    def test_S5_2H_nightly_with_no_claimable_job_starts_no_drain(self):
        self.live()
        self.addCleanup(self.kill_drains)
        self.quiet_session()
        self.seed_running(1, "other-1")
        self.seed_running(2, "other-2")
        self.set_session(last_hook_at=OLD)
        self.assertEqual(self.pa("nightly", "--no-backup", **SPAWN)[0], 0)
        time.sleep(5)
        self.assertEqual(self.events("job_drain"), [])
        self.assertEqual([(j["status"], j["attempts"]) for j in self.jobs(SID)], [("queued", 0)])


if __name__ == "__main__":
    unittest.main()
