"""Step 2: clauses W2-2A to W2-2K. PA_NO_SPAWN=1 and no drain, except W2-2F and W2-2G. No tool use."""
import json
import re
import time
import unittest

from s5w2_helper import Case, SID, at, job_id, ms

LIMIT = 65536
NULLS = ("window_from", "window_to", "lease_until", "pid", "not_before", "started_at", "ended_at")


class Step2(Case):
    def scans(self, sid=SID):
        return self.jobs("scan", sid)

    def assert_new_scan_row(self, name, created, sid=SID, project=True):
        jobs = self.scans(sid)
        self.assertEqual(len(jobs), 1)
        job = jobs[0]
        self.assertTrue(re.fullmatch(r"[0-9A-HJKMNP-TV-Z]{26}", job["id"]))
        self.assertEqual([job[k] for k in ("project_id", "status", "attempts", "calls", "created_at")],
                         [self.project_id if project else None, "queued", 0, 0, created])
        self.assertEqual(json.loads(job["trigger"]), [name])
        self.assertEqual([job[k] for k in NULLS], [None] * len(NULLS))

    def fire(self, trigger, sid=SID, **kw):
        """Makes the trigger due (a prompt needs the unread bytes) and runs its hook."""
        if trigger == "prompt":
            self.pad_to(self.size(sid) + LIMIT + 1000, sid)
        run = {"prompt": self.prompt, "pre_compact": self.pre_compact, "session_end": self.session_end}[trigger]
        result = run(sid, **kw)
        self.assertEqual(result[0], 0)
        return result

    # ---- W2-2A ----
    def test_W2_2A_prompt_queues_at_65536_unread_bytes_with_no_cursor_row(self):
        self.session()
        self.x("DELETE FROM scan_cursors WHERE path = ?", (self.paths[SID],))
        self.pad_to(LIMIT)
        self.assertEqual(self.prompt(now=at(61))[0], 0)
        self.assert_new_scan_row("prompt", ms(61))

    def test_W2_2A_prompt_queues_none_at_65535_unread_bytes_with_no_cursor_row(self):
        self.session()
        self.x("DELETE FROM scan_cursors WHERE path = ?", (self.paths[SID],))
        self.pad_to(LIMIT - 1)
        self.assertEqual(self.prompt()[0], 0)
        self.assertEqual(self.scans(), [])

    def with_cursor(self, unread):
        self.session()
        offset = self.size()
        self.set_cursor(self.paths[SID], offset)
        self.pad_to(offset + unread)
        self.assertEqual(self.prompt()[0], 0)
        return len(self.scans())

    def test_W2_2A_prompt_queues_at_65536_bytes_past_the_cursor(self):
        self.assertEqual(self.with_cursor(LIMIT), 1)

    def test_W2_2A_prompt_queues_none_at_65535_bytes_past_the_cursor(self):
        self.assertEqual(self.with_cursor(LIMIT - 1), 0)

    # ---- W2-2B ----
    def test_W2_2B_pre_compact_queues_with_0_unread_bytes(self):
        self.session()
        self.set_cursor(self.paths[SID], self.size())
        self.assertEqual(self.pre_compact(now=at(60))[0], 0)
        self.assert_new_scan_row("pre_compact", ms(60))

    def test_W2_2B_session_end_queues_with_0_unread_bytes(self):
        self.session()
        self.set_cursor(self.paths[SID], self.size())
        self.assertEqual(self.session_end(now=at(61))[0], 0)
        self.assert_new_scan_row("session_end", ms(61))

    def test_W2_2B_pre_compact_still_writes_compact_marks(self):
        self.session()
        self.fire("pre_compact")
        rows = self.q("SELECT uuid FROM compact_marks WHERE sid = ?", (SID,))
        self.assertIn({"uuid": "u1-" + SID}, rows)

    def test_W2_2B_session_end_still_sets_ended_at(self):
        self.session()
        self.fire("session_end")
        self.assertIsNotNone(self.q("SELECT ended_at FROM sessions WHERE sid = ?", (SID,))[0]["ended_at"])

    def test_W2_2B_nightly_queues_no_scan_job(self):
        self.session()
        self.assertEqual(self.pa("nightly", "--no-backup", now=at(2 * 86400))[0], 0)
        self.assertEqual(self.scans(), [])

    # ---- W2-2C ----
    def test_W2_2C_second_trigger_joins_the_queued_row(self):
        self.session()
        self.fire("pre_compact")
        first = self.scans()
        self.assertEqual(len(first), 1)
        self.fire("session_end")
        self.assertEqual([(j["id"], json.loads(j["trigger"])) for j in self.scans()],
                         [(first[0]["id"], ["pre_compact", "session_end"])])

    def test_W2_2C_same_trigger_name_is_not_added_twice(self):
        self.session()
        self.fire("pre_compact")
        self.fire("pre_compact")
        self.assertEqual(self.triggers("scan"), [("queued", ["pre_compact"])])

    def test_W2_2C_running_row_does_not_block_an_insert(self):
        self.session()
        self.seed_running(1, "scan")
        self.fire("session_end")
        self.assertEqual(sorted(j["status"] for j in self.scans()), ["queued", "running"])

    # ---- W2-2D ----
    def queues_in_live(self, trigger):
        self.live()
        self.session()
        self.fire(trigger)
        self.assertEqual(self.triggers("scan"), [("queued", [trigger])])

    def test_W2_2D_prompt_queues_in_mode_live(self):
        self.queues_in_live("prompt")

    def test_W2_2D_pre_compact_queues_in_mode_live(self):
        self.queues_in_live("pre_compact")

    def test_W2_2D_session_end_queues_in_mode_live(self):
        self.queues_in_live("session_end")

    def queues_headless(self, trigger):
        self.headless()
        self.fire(trigger, "sess-hid-0003", entrypoint="sdk-cli")
        self.assertEqual(self.triggers("scan", "sess-hid-0003"), [("queued", [trigger])])

    def test_W2_2D_prompt_queues_for_interactive_0(self):
        self.queues_headless("prompt")

    def test_W2_2D_pre_compact_queues_for_interactive_0(self):
        self.queues_headless("pre_compact")

    def test_W2_2D_session_end_queues_for_interactive_0(self):
        self.queues_headless("session_end")

    def distiller(self, trigger):
        self.session()
        self.fire(trigger, env={"PA_DISTILLER": "1"})
        self.assertEqual(self.scans(), [])

    def test_W2_2D_prompt_queues_none_with_PA_DISTILLER(self):
        self.distiller("prompt")

    def test_W2_2D_pre_compact_queues_none_with_PA_DISTILLER(self):
        self.distiller("pre_compact")

    def test_W2_2D_session_end_queues_none_with_PA_DISTILLER(self):
        self.distiller("session_end")

    def subagent(self, trigger):
        self.session()
        if trigger == "prompt":
            self.pad_to(LIMIT + 1000)
            result = self.hook("prompt", "UserPromptSubmit", prompt="go on", prompt_id="p9", agent_id="a1",
                               agent_type="general")
        elif trigger == "pre_compact":
            result = self.hook("pre-compact", "PreCompact", trigger="auto", custom_instructions="", agent_id="a1",
                               agent_type="general")
        else:
            result = self.hook("session-end", "SessionEnd", reason="other", agent_id="a1", agent_type="general")
        self.assertEqual(result[0], 0)
        self.assertEqual(self.scans(), [])

    def test_W2_2D_prompt_queues_none_for_a_subagent_event(self):
        self.subagent("prompt")

    def test_W2_2D_pre_compact_queues_none_for_a_subagent_event(self):
        self.subagent("pre_compact")

    def test_W2_2D_session_end_queues_none_for_a_subagent_event(self):
        self.subagent("session_end")

    # ---- W2-2E ----
    def silent(self, trigger):
        self.session()
        code, out, _ = self.fire(trigger)
        self.assertEqual(len(self.scans()), 1)
        self.assertEqual((code, out), (0, ""))

    def test_W2_2E_prompt_that_queues_prints_nothing_in_capture(self):
        self.silent("prompt")

    def test_W2_2E_pre_compact_that_queues_prints_nothing_in_capture(self):
        self.silent("pre_compact")

    def test_W2_2E_session_end_that_queues_prints_nothing_in_capture(self):
        self.silent("session_end")

    # ---- W2-2F ----
    def test_W2_2F_prompt_that_queued_starts_one_drain(self):
        self.session()
        self.pad_to(LIMIT)
        p, stdin = self.hook_proc("prompt", "UserPromptSubmit", now=at(60), spawn=True, prompt="go on",
                                  prompt_id="p2")
        p.communicate(stdin, timeout=30)
        self.assertEqual(p.returncode, 0)
        drain_pid = self.wait_drain()
        jobs = self.scans()
        self.assertEqual([j["status"] for j in jobs], ["done"])
        self.assertNotEqual(jobs[0]["pid"], p.pid)
        self.assertEqual([e.get("claimed") for e in self.events("job_drain")], [1])
        self.assertIsNotNone(drain_pid)

    def test_W2_2F_no_spawn_leaves_the_job_queued(self):
        self.session()
        self.fire("prompt")
        self.assert_no_drain()
        self.assertEqual([j["status"] for j in self.scans()], ["queued"])

    def test_W2_2F_prompt_under_the_limit_starts_no_drain(self):
        self.session()
        self.pad_to(LIMIT - 1)
        self.assertEqual(self.prompt(spawn=True)[0], 0)
        self.assert_no_drain()
        self.assertEqual(self.scans(), [])

    # ---- W2-2G ----
    def both_due(self):
        self.live()
        self.session()
        self.x("UPDATE sessions SET distill_off = ? WHERE sid = ?", (self.size(), SID))
        self.add([{"type": "ai-title", "sessionId": SID, "aiTitle": "t" * 1100}])

    def test_W2_2G_one_drain_claims_the_scan_and_the_distill_job(self):
        self.both_due()
        self.assertEqual(self.pre_compact(spawn=True)[0], 0)
        self.wait_drain()
        self.assertEqual([e.get("claimed") for e in self.events("job_drain")], [3])
        self.assertEqual([j["status"] for j in self.scans()], ["done"])
        self.assertEqual([j["status"] for j in self.jobs("distill")], ["done"])

    def test_W2_2G_no_free_slot_queues_both_and_starts_no_drain(self):
        self.both_due()
        self.seed_running(1, "scan")
        self.seed_running(2, "distill")
        self.seed_running(3, "distill", "other-3")
        self.seed_running(4, "index_words", None)
        self.assertEqual(self.pre_compact(spawn=True)[0], 0)
        self.assert_no_drain()
        for kind, running in (("scan", 1), ("distill", 1)):
            self.assertEqual(sorted((j["status"], j["attempts"]) for j in self.jobs(kind)),
                             [("queued", 0), ("running", running)])

    # ---- W2-2H and W2-2I: queue limit ----
    def fill(self, total, key_moments=0, types=("distill",)):
        """`total` queued rows of other sessions, `key_moments` of them key-moment-only (jobs 1, 2, ...)."""
        rows = []
        for n in range(1, total + 1):
            if n <= key_moments:
                rows.append(self.job_row(n, "distill", "km-%d" % n, trigger='["key_moment"]',
                                         created_at="2026-11-30T00:00:%02d.000Z" % n))
            else:
                kind = types[n % len(types)]
                created = "2026-11-29T00:00:00.000Z" if n == total else "2026-12-01T00:00:00.000Z"
                rows.append(self.job_row(n, kind, "fill-%d" % n, created_at=created))
        self.seed_many(rows)

    def seeded(self):
        return {r["id"]: r for r in self.q("SELECT * FROM jobs WHERE id LIKE '01000000000000000000%'")}

    def queued_count(self):
        return self.q("SELECT count(*) AS c FROM jobs WHERE status = 'queued'")[0]["c"]

    def dropped_ids(self):
        return [e.get("job_id") or None for e in self.events("job_drop")]

    def test_W2_2H_full_queue_drops_the_older_key_moment_job(self):
        self.session()
        self.fill(200, 2)
        before = self.seeded()
        self.fire("prompt")
        self.assertEqual(self.state(1)[0], "dropped")
        self.assertIsNotNone(self.job(1)["ended_at"])
        self.assertEqual(len(self.scans()), 1)
        self.assertEqual(self.dropped_ids(), [job_id(1)])
        after = self.seeded()
        del before[job_id(1)], after[job_id(1)]
        self.assertEqual(after, before)

    def test_W2_2H_full_queue_without_key_moment_job_inserts_nothing(self):
        self.session()
        self.fill(200, 0, ("distill", "index_words", "export"))
        before = self.seeded()
        self.fire("prompt")
        self.assertEqual(self.scans(), [])
        self.assertEqual(self.seeded(), before)
        self.assertEqual(self.dropped_ids(), [None])

    def test_W2_2H_queue_of_199_inserts_and_drops_nothing(self):
        self.session()
        self.fill(199, 2)
        self.fire("prompt")
        self.assertEqual(len(self.scans()), 1)
        self.assertEqual(self.dropped_ids(), [])

    def test_W2_2H_merge_into_a_queued_row_at_a_full_queue_drops_nothing(self):
        self.session()
        self.fill(199, 2)
        self.seed_job(500, "scan")
        self.fire("session_end")
        self.assertEqual(json.loads(self.job(500)["trigger"]), ["pre_compact", "session_end"])
        self.assertEqual(self.dropped_ids(), [None, None])
        self.assertEqual(self.queued_count(), 200)

    def two_due(self, total, key_moments):
        self.live()
        self.session()
        self.pad(4)
        self.fill(total, key_moments)
        self.assertEqual(self.pre_compact()[0], 0)

    def counts(self):
        return (len(self.scans()), len(self.jobs("distill")), self.queued_count())

    def test_W2_2I_200_with_two_key_moment_jobs_drops_both_oldest_first(self):
        self.two_due(200, 2)
        self.assertEqual([self.state(1)[0], self.state(2)[0]], ["dropped", "dropped"])
        self.assertEqual(self.counts(), (1, 1, 200))
        self.assertEqual(self.dropped_ids(), [job_id(1), job_id(2), None])

    def test_W2_2I_200_without_key_moment_job_inserts_neither(self):
        self.two_due(200, 0)
        self.assertEqual(self.counts(), (0, 0, 200))
        self.assertEqual(self.dropped_ids(), [None, None, None])

    def test_W2_2I_199_inserts_scan_then_drops_for_distill(self):
        self.two_due(199, 1)
        self.assertEqual(self.state(1)[0], "dropped")
        self.assertEqual(self.counts(), (1, 1, 200))
        self.assertEqual(self.dropped_ids(), [job_id(1), None])

    def test_W2_2I_198_inserts_both_and_drops_nothing(self):
        self.two_due(198, 1)
        self.assertEqual(self.state(1)[0], "queued")
        self.assertEqual(self.counts(), (1, 1, 200))
        self.assertEqual(self.dropped_ids(), [None])

    # ---- W2-2J ----
    def test_W2_2J_project_id_is_the_primary_project(self):
        self.session()
        self.fire("session_end")
        self.assertEqual([j["project_id"] for j in self.scans()], [self.project_id])

    def test_W2_2J_session_with_no_project_gets_a_job_with_null_project(self):
        self.no_project_session()
        self.fire("session_end")
        self.assert_new_scan_row("session_end", ms(61), project=False)

    # ---- W2-2K ----
    def test_W2_2K_ten_session_end_hooks_together_each_queue_one_row(self):
        sids = ["sess-many-%02d" % i for i in range(10)]
        for sid in sids:
            self.headless(sid)
        runs = [self.hook_proc("session-end", "SessionEnd", sid, now=at(60), entrypoint="sdk-cli", reason="other")
                for sid in sids]
        for p, stdin in runs:
            p.stdin.write(stdin)
            p.stdin.close()
            p.stdin = None
        deadline = time.time() + 30
        for p, _ in runs:
            p.communicate(timeout=max(1, deadline - time.time()))
        self.assertEqual([p.returncode for p, _ in runs], [0] * 10)
        for sid in sids:
            self.assertEqual(self.triggers("scan", sid), [("queued", ["session_end"])])
            self.assertIsNotNone(self.q("SELECT ended_at FROM sessions WHERE sid = ?", (sid,))[0]["ended_at"])


if __name__ == "__main__":
    unittest.main()
