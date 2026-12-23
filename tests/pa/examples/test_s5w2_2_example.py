"""Example test of step 2 of s5-scan-guard (contract clauses W2-2A to W2-2E).

The hooks queue `scan` jobs.

1. `pa hook prompt` queues one scan job when the main transcript has 65,536 or more unread bytes past
   its cursor, and none with 65,535.
2. `pa hook pre-compact` and `pa hook session-end` queue a scan job always; the second trigger joins the
   queued job of the session and inserts no second row.
3. A session with `interactive` 0 gets its scan job too; with `PA_DISTILLER=1` no job is queued.

Every test sets `PA_NO_SPAWN=1` and runs no drain (contract ruling A9). The mode is capture.
The binary before this work queues no scan job.
"""
import json
import re
import unittest

from test_s5w2_1_example import SID, SID2, W2Case, at, ms, said

LIMIT = 65536


class S5W2Step2Example(W2Case):
    def scans(self, sid=SID):
        return self.jobs("scan", sid)

    def pad_to(self, size, sid=SID):
        # Add one assistant record so that the transcript has exactly `size` bytes.
        base = len(json.dumps(said("pad", "", sid)).encode()) + 1
        fill = size - self.size(sid) - base
        self.assertGreater(fill, 0)
        self.add([said("pad", "x" * fill, sid)], sid)
        self.assertEqual(self.size(sid), size)

    def prompt(self, sid, prompt_id, now):
        code, _, _ = self.hook("prompt", "UserPromptSubmit", sid, now=now, prompt="go on with the work please",
                               prompt_id=prompt_id)
        self.assertEqual(code, 0)

    def test_w2_prompt_queues_a_scan_job_at_65536_unread_bytes_and_not_at_65535(self):
        self.session()
        self.pad_to(LIMIT - 1)
        self.prompt(SID, "p2", at(60))
        self.assertEqual(self.scans(), [])                      # 65,535 unread bytes: no job
        self.session(SID2, "the second chat talks about the changelog only")
        self.pad_to(LIMIT, SID2)
        self.prompt(SID2, "p3", at(61))
        self.assertEqual(self.scans(), [])
        jobs = self.scans(SID2)                                 # 65,536 unread bytes: one job
        self.assertEqual(len(jobs), 1)
        job = jobs[0]
        self.assertTrue(re.fullmatch(r"[0-9A-HJKMNP-TV-Z]{26}", job["id"]))
        self.assertEqual([job[k] for k in ("type", "project_id", "status", "attempts", "calls", "created_at")],
                         ["scan", self.project_id, "queued", 0, 0, ms(61)])
        self.assertEqual(json.loads(job["trigger"]), ["prompt"])
        for col in ("window_from", "window_to", "lease_until", "pid", "not_before", "started_at", "ended_at"):
            self.assertIsNone(job[col])

    def test_w2_pre_compact_and_session_end_queue_one_scan_job_of_the_session(self):
        self.session()
        code, out, _ = self.hook("pre-compact", "PreCompact", now=at(60), trigger="auto", custom_instructions="")
        self.assertEqual((code, out), (0, ""))
        jobs = self.scans()
        self.assertEqual([(j["status"], json.loads(j["trigger"]), j["created_at"]) for j in jobs],
                         [("queued", ["pre_compact"], ms(60))])
        code, out, _ = self.hook("session-end", "SessionEnd", now=at(61), reason="other")
        self.assertEqual((code, out), (0, ""))
        again = self.scans()
        self.assertEqual([(j["id"], json.loads(j["trigger"])) for j in again],
                         [(jobs[0]["id"], ["pre_compact", "session_end"])])
        ended = self.rows(self.common_db(), "SELECT ended_at FROM sessions WHERE sid = ?", (SID,))[0]["ended_at"]
        self.assertIsNotNone(ended)

    def test_w2_headless_session_gets_a_scan_job_and_the_distiller_guard_gets_none(self):
        self.session()   # makes the project
        sid = "sess-s5w2-sdk1"
        record = self.typed_record(sid, self.root, "run the nightly report job now", "p1-" + sid, "u1-" + sid)
        record["entrypoint"] = "sdk-cli"
        del record["origin"]
        self.paths[sid] = self.transcript(sid, [record])
        code, _, _ = self.hook("prompt", "UserPromptSubmit", sid, entrypoint="sdk-cli",
                               prompt="run the nightly report job now", prompt_id="p1-" + sid)
        self.assertEqual(code, 0)
        code, out, _ = self.hook("session-end", "SessionEnd", sid, now=at(60), entrypoint="sdk-cli", reason="other")
        self.assertEqual((code, out), (0, ""))
        self.assertEqual(self.rows(self.common_db(), "SELECT interactive FROM sessions WHERE sid = ?", (sid,)),
                         [{"interactive": 0}])
        self.assertEqual([json.loads(j["trigger"]) for j in self.scans(sid)], [["session_end"]])
        # LLD 1.2 rule 1: with PA_DISTILLER=1 a hook writes nothing.
        code, out, _ = self.hook("pre-compact", "PreCompact", now=at(62), env={"PA_DISTILLER": "1"}, trigger="auto",
                                 custom_instructions="")
        self.assertEqual((code, out), (0, ""))
        self.assertEqual(self.scans(SID), [])


if __name__ == "__main__":
    unittest.main()
