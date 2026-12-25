"""Example test of step 4 of s6b-meaning-recall (contract clauses S6B4-A to S6B4-C).

The hooks queue the job `index_meaning` (LLD 1.2, 9.6), in mode capture and in mode live:

1. A SessionStart hook with source `compact` leaves one queued `index_meaning` job with `sid` NULL of the
   primary project of the chain. Its trigger list equals that of the `index_words` job of the same hook.
2. A SessionEnd hook adds only its name to that job. The same hook again changes nothing.
3. A PreCompact hook and a SessionStart hook with source `startup` add nothing to that job.

The binary before this work queues no `index_meaning` job. This file needs the merged work
s6a-word-recall and step 2.
"""
import json
import unittest

from s6b_helper import SID, S6BCase, at


class S6B4Example(S6BCase):
    def meaning(self):
        return self.jobs("index_meaning")

    def run_hooks(self, live):
        if live:
            self.live()
        root = self.session()
        pid = self.project_id()
        self.assertEqual(self.meaning(), [])

        self.assertEqual(self.hook("session-start", "SessionStart", SID, root, now=at(60), source="compact")[0], 0)
        jobs = self.meaning()
        self.assertEqual(len(jobs), 1)
        first = jobs[0]
        self.assertEqual((first["sid"], first["project_id"], first["status"], first["attempts"]),
                         (None, pid, "queued", 0))
        self.assertEqual(json.loads(first["trigger"]), ["compact"])
        words = self.jobs("index_words")
        self.assertEqual([json.loads(j["trigger"]) for j in words], [["compact"]])      # the same name (S6a)

        self.assertEqual(self.hook("session-end", "SessionEnd", SID, root, now=at(120), reason="other")[0], 0)
        jobs = self.meaning()
        self.assertEqual(len(jobs), 1)
        second = jobs[0]
        self.assertEqual(json.loads(second["trigger"]), ["compact", "session_end"])
        self.assertEqual({k: v for k, v in second.items() if k != "trigger"},
                         {k: v for k, v in first.items() if k != "trigger"})

        for event, name, fields in (("session-end", "SessionEnd", {"reason": "other"}),
                                    ("pre-compact", "PreCompact", {"trigger": "manual", "custom_instructions": ""}),
                                    ("session-start", "SessionStart", {"source": "startup"})):
            self.assertEqual(self.hook(event, name, SID, root, now=at(180), **fields)[0], 0)
            self.assertEqual(self.meaning(), [second], name)
        self.assertIn("pre_compact", json.loads(self.jobs("index_words")[0]["trigger"]))

    def test_s6b4_hooks_queue_the_meaning_job_in_mode_capture(self):
        self.run_hooks(live=False)

    def test_s6b4_hooks_queue_the_meaning_job_in_mode_live(self):
        self.run_hooks(live=True)


if __name__ == "__main__":
    unittest.main()
