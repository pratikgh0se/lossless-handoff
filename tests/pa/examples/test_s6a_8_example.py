"""Example test of step 8 of s6a-word-recall (contract clauses S6A8-A to S6A8-G).

The hooks queue the `index_words` job of the primary project of the chain (LLD 1.2, 9.6), in mode `capture`
and in mode `live`:

1. PreCompact, SessionEnd and SessionStart with source `compact` each queue it. A second trigger adds only
   its name to the waiting job. A prompt and a SessionStart with source `startup` queue nothing.
2. In a full queue (200 queued jobs) a new index job is dropped itself, with one `job_drop` line. It pushes
   out no distill job.
3. In a full queue a trigger still joins the waiting index job of its project.

The binary before this work queues no `index_words` job.
"""
import json
import unittest

from s6a_helper import NOW_MS, S6Case, job_id

SID = "5f0c2a9e-1111-4222-8333-444455556666"


class S6A8Example(S6Case):
    def setUp(self):
        super().setUp()
        self.root = self.git_root("lossless-handoff")
        self.path = self.session(SID, self.root)
        rows = self.q("SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (SID,))
        self.assertEqual(len(rows), 1)
        self.pid = rows[0]["project_id"]

    def pre_compact(self, now="2026-12-02T10:01:00Z"):
        return self.hook("pre-compact", "PreCompact", SID, self.root, self.path, now=now, trigger="auto",
                         custom_instructions="")

    def session_end(self, now="2026-12-02T10:02:00Z"):
        return self.hook("session-end", "SessionEnd", SID, self.root, self.path, now=now, reason="other")

    def session_start(self, source, now="2026-12-02T10:03:00Z"):
        return self.hook("session-start", "SessionStart", SID, self.root, self.path, now=now, source=source)

    def seed_queued(self, count, first=100):
        for n in range(first, first + count):
            self.insert("jobs", {"id": job_id(n), "type": "scan", "project_id": None, "sid": "seed-%d" % n,
                                 "trigger": '["prompt"]', "status": "queued", "created_at": NOW_MS})

    def waiting_scan(self):
        """The queued scan job of the chat: the scan trigger of a PreCompact hook joins it and needs no place."""
        self.insert("jobs", {"id": job_id(2), "type": "scan", "project_id": self.pid, "sid": SID,
                             "trigger": '["prompt"]', "status": "queued", "created_at": NOW_MS})

    def others(self):
        """Each job row but the scan job of the chat and the index job with the id 1 of test f."""
        return self.q("SELECT * FROM jobs WHERE id <> ? AND type <> 'index_words' ORDER BY id", (job_id(2),))

    def state(self):
        return [(j["status"], j["sid"], j["project_id"], j["trigger"]) for j in self.index_jobs()]

    def test_s6a8_a_hooks_queue_one_job_and_join_it(self):
        self.assertEqual(self.pre_compact()[0], 0)
        self.assertEqual(self.state(), [("queued", None, self.pid, ["pre_compact"])])
        first = self.index_jobs()[0]
        self.assertEqual(self.session_end()[0], 0)
        self.assertEqual(self.state(), [("queued", None, self.pid, ["pre_compact", "session_end"])])
        self.assertEqual(self.session_start("compact")[0], 0)
        self.assertEqual(self.state(), [("queued", None, self.pid, ["pre_compact", "session_end", "compact"])])
        # Events that queue no index job and add no name.
        self.assertEqual(self.session_start("startup", now="2026-12-02T10:04:00Z")[0], 0)
        self.assertEqual(self.hook("prompt", "UserPromptSubmit", SID, self.root, self.path, now="2026-12-02T10:05:00Z",
                                   prompt="go on with the work please", prompt_id="p2")[0], 0)
        self.assertEqual(self.pre_compact(now="2026-12-02T10:06:00Z")[0], 0)       # a name that the list has
        after = self.index_jobs()
        self.assertEqual(len(after), 1)
        self.assertEqual(after[0], dict(first, trigger=["pre_compact", "session_end", "compact"]))

    def test_s6a8_e_full_queue_drops_the_new_index_job(self):
        self.seed_queued(198)
        self.insert("jobs", {"id": job_id(1), "type": "distill", "project_id": self.pid, "sid": "seed-distill",
                             "trigger": '["key_moment"]', "status": "queued", "created_at": "2026-12-02T09:00:00.000Z"})
        self.waiting_scan()
        self.assertEqual(self.q("SELECT count(*) AS n FROM jobs WHERE status = 'queued'"), [{"n": 200}])
        before = self.others()
        self.assertEqual(self.pre_compact()[0], 0)
        self.assertEqual(self.others(), before)                 # no job row changes: none is pushed out
        self.assertEqual(self.state(), [])
        self.assertEqual(json.loads(self.job(2)["trigger"]), ["prompt", "pre_compact"])
        self.assertEqual(len(self.events("job_drop")), 1)
        # With 199 queued jobs the same hook queues the job.
        self.q("DELETE FROM jobs WHERE id = ?", (job_id(100),))
        self.assertEqual(self.pre_compact(now="2026-12-02T10:04:00Z")[0], 0)
        self.assertEqual(self.state(), [("queued", None, self.pid, ["pre_compact"])])
        self.assertEqual(len(self.events("job_drop")), 1)

    def test_s6a8_f_full_queue_still_joins_the_waiting_job(self):
        self.seed_queued(198)
        self.queue({"id": self.pid}, 1, trigger='["session_end"]')
        self.waiting_scan()
        self.assertEqual(self.q("SELECT count(*) AS n FROM jobs WHERE status = 'queued'"), [{"n": 200}])
        before = self.others()
        self.assertEqual(self.pre_compact()[0], 0)
        self.assertEqual(self.state(), [("queued", None, self.pid, ["session_end", "pre_compact"])])
        self.assertEqual(self.others(), before)
        self.assertEqual(self.events("job_drop"), [])


if __name__ == "__main__":
    unittest.main()
