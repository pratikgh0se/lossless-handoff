"""Example test of step 1 of s2-delivery (contract clauses D1-A, D1-B).

A `pa answer` waits in its apply step because the test holds the write lock of the
project file. Recovery that runs 60 s later must not release the claim of the live
process, and the owner quote must stay used.
"""
import fcntl
import glob
import json
import os
import sqlite3
import subprocess
import time
import unittest

from pa_harness import PaCase, mode

SAID = "handle that housekeeping item"      # no shared content token with TEXT: flag weak_support
TEXT = "rotate nginx access logs weekly"
WHY = "keeps things tidy"


def ts(sec):
    return "2026-12-02T10:%02d:%02d.000Z" % (sec // 60, sec % 60)


def now(sec):
    return "2026-12-02T10:%02d:%02dZ" % (sec // 60, sec % 60)


class S2Step1Example(PaCase):
    def flag_question_with_popup_answer(self, sid, root):
        """A held flag entry, its question shown as a pop-up and answered `Save`. Returns the tag."""
        self.typed_owner_input(sid, root, SAID)
        code, res = self.pa_json("save", "--kind", "rule", "--text", TEXT, "--why", WHY, "--quote", SAID,
                                 cwd=root, now=now(10), CLAUDE_CODE_SESSION_ID=sid)
        self.assertEqual((code, res["hold"], res["ask"]["strict"]), (0, 1, False))
        tag = res["ask"]["tag"]
        code, popup = self.pa_json("ask", tag, cwd=root, now=now(20))
        self.assertEqual(code, 0)
        answers = {popup["questions"][0]["question"]: "Save"}
        path = self.transcript(sid, [
            {"type": "assistant", "uuid": "a-1", "parentUuid": None, "sessionId": sid, "timestamp": ts(30),
             "cwd": root, "message": {"role": "assistant", "content": [
                 {"type": "tool_use", "id": "toolu_1", "name": "AskUserQuestion", "input": popup}]}},
            {"type": "user", "uuid": "u-2", "parentUuid": "a-1", "sessionId": sid, "timestamp": ts(40),
             "cwd": root, "message": {"role": "user", "content": [
                 {"type": "tool_result", "tool_use_id": "toolu_1", "is_error": False, "content": "answered"}]},
             "toolUseResult": {"questions": popup["questions"], "answers": answers, "annotations": {}}},
        ])
        stdin = json.dumps({"session_id": sid, "transcript_path": path, "cwd": root,
                            "hook_event_name": "PostToolUse", "tool_name": "AskUserQuestion",
                            "tool_use_id": "toolu_1", "tool_input": popup,
                            "tool_response": {"questions": popup["questions"], "answers": answers}})
        code, out, _ = self.pa("hook", "post-tool", cwd=root, stdin=stdin, now=now(40),
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual((code, out), (0, ""))
        return tag

    def test_d1_recovery_keeps_the_claim_of_a_live_answer(self):
        root = self.git_root("lossless-handoff")
        sid = "sess-0001"
        tag = self.flag_question_with_popup_answer(sid, root)
        db = self.project_db(root)
        common = self.common_db()

        # The test takes the write lock of the project file, so the answer stalls after its claim.
        blocker = sqlite3.connect(db, isolation_level=None, timeout=5)
        blocker.execute("BEGIN IMMEDIATE")
        proc = subprocess.Popen([self.bin, "answer", tag, "--choice", "Save", "--quote", "Save"],
                                cwd=root, env=self.env(now(50), CLAUDE_CODE_SESSION_ID=sid),
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                text=True)
        try:
            claimed = []
            deadline = time.time() + 5
            while time.time() < deadline and not claimed:
                claimed = self.rows(common, "SELECT claim, state, source_id FROM consumed")
                time.sleep(0.05)
            self.assertEqual([(r["state"], r["source_id"]) for r in claimed], [("claimed", "popup:toolu_1:0")])
            self.assertIsNone(proc.poll(), "the answer must still wait for the project file")
            claim = claimed[0]["claim"]

            # D1-A: the live claimer holds an exclusive flock on tmp/claims/<claim>.lock (0600).
            lock = os.path.join(self.home, "tmp", "claims", claim + ".lock")
            self.assertTrue(os.path.isfile(lock))
            self.assertEqual(mode(lock), 0o600)
            fd = os.open(lock, os.O_RDWR)
            try:
                with self.assertRaises(BlockingIOError):
                    fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            finally:
                os.close(fd)

            # D1-B: recovery 60 s later (the claim is older than 30 s) keeps the claim of the live process.
            code, out, _ = self.pa("nightly", "--no-backup", now=now(110))
            self.assertEqual((code, out), (0, ""))
            self.assertEqual(self.rows(common, "SELECT claim, state FROM consumed"),
                             [{"claim": claim, "state": "claimed"}])
            self.assertEqual(self.events("claim_released"), [])
        finally:
            blocker.execute("ROLLBACK")
            blocker.close()
            try:
                out, _ = proc.communicate(timeout=30)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.communicate()
                raise

        # The answer finishes: applied, one done row, the lock file is gone.
        self.assertEqual(proc.returncode, 0)
        self.assertEqual(json.loads(out)["status"], "applied")
        self.assertEqual(self.rows(common, "SELECT claim, state FROM consumed"), [{"claim": claim, "state": "done"}])
        self.assertEqual(self.rows(db, "SELECT status, hold FROM entries"), [{"status": "active", "hold": 0}])
        self.assertEqual(glob.glob(os.path.join(self.home, "tmp", "claims", "*.lock")), [])
        self.assertEqual(self.events("claim_released"), [])
        self.assertEqual(self.events("claim_lost"), [])


if __name__ == "__main__":
    unittest.main()
