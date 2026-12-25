"""Example test of step 1 of s6a-word-recall (contract clauses S6A1-A to S6A1-F).

The job runner claims an `index_words` job. Such a job has no session: `sid` is NULL and its key is
(type, project). The job takes the lock file of its project and makes the index file of LLD 2.4.

1. A drain ends a queued `index_words` job of a registered project `done` and makes
   `recall/<project_key>.db` with 5 tables. The folder has mode 0700, each file in it mode 0600.
2. One `index_words` job runs for each project at a time.
3. While another process holds the lock file, the job goes back to `queued` for 30 s and its claim does
   not count.
4. A job whose lease expired merges into the waiting job of its project, or goes back to the queue.

The binary before this work claims no `index_words` job: each job row of these tests stays as it is.
"""
import json
import os
import unittest

from s6a_helper import INDEX_TABLES, NOW, S6Case, at, job_id, mode, stamp

LIVE = "2026-12-02T11:00:00.000Z"   # a lease that holds at PA_NOW
DEAD = "2026-12-02T09:00:00.000Z"   # a lease that expired before PA_NOW


class S6A1Example(S6Case):
    def test_s6a1_a_drain_makes_the_index_file(self):
        p = self.project("lossless-handoff", "LH")
        self.queue(p, 1)
        self.drain()
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["result"]), ("done", 1, None))
        self.assertIsNotNone(job["ended_at"])
        # The modes first: a read with SQL can make side files of its own.
        self.assertTrue(os.path.isfile(self.index_db(p)), "no index file of the project")
        self.assertEqual(mode(self.recall_dir()), 0o700)
        names = sorted(os.listdir(self.recall_dir()))
        self.assertIn(p["key"] + ".db", names)
        self.assertIn(p["key"] + ".lock", names)
        for name in names:
            self.assertEqual(mode(os.path.join(self.recall_dir(), name)), 0o600, name)
        tables = self.iq(p, "SELECT name FROM sqlite_master WHERE name IN (%s)" % ",".join("?" * 5), INDEX_TABLES)
        self.assertEqual(sorted(r["name"] for r in tables), sorted(INDEX_TABLES))
        self.assertEqual(self.iq(p, "SELECT v FROM meta WHERE k = 'schema_version'"), [{"v": "1"}])
        self.assertEqual(self.iq(p, "PRAGMA journal_mode"), [{"journal_mode": "wal"}])
        lines = [e for e in self.events("job") if e.get("job_id") == job_id(1)]
        self.assertEqual([(e.get("type"), e.get("status")) for e in lines], [("index_words", "done")])

    def test_s6a1_b_one_running_job_for_each_project(self):
        p = self.project("lossless-handoff", "LH")
        other = self.project("capsule-corp", "CC")
        self.queue(p, 1, status="running", attempts=1, pid=1, started_at=at(0), lease_until=LIVE)
        self.queue(p, 2)
        self.queue(other, 3)
        self.drain()
        self.assertEqual((self.job(2)["status"], self.job(2)["attempts"]), ("queued", 0))
        self.assertEqual((self.job(3)["status"], self.job(3)["attempts"]), ("done", 1))
        self.assertEqual(self.job(1)["status"], "running")

    def test_s6a1_d_held_lock_sends_the_job_back(self):
        p = self.project("lossless-handoff", "LH")
        self.queue(p, 1)
        with self.held_lock(p):
            self.drain()
            job = self.job(1)
            self.assertEqual((job["status"], job["attempts"]), ("queued", 0))
            self.assertIsNotNone(job["not_before"])
            wait = (stamp(job["not_before"]) - stamp(NOW)).total_seconds()
            self.assertTrue(30 <= wait <= 330, "not_before is %s s after PA_NOW" % wait)
            self.assertFalse(os.path.exists(self.index_db(p)), "the job made the index file without the lock")
            self.assertEqual([e for e in self.events("job") if e.get("job_id") == job_id(1)], [])
        # The lock is free and the 30 s are over: the same job runs.
        self.drain(now="2026-12-02T10:06:00Z")
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"]), ("done", 1))
        self.assertTrue(os.path.isfile(self.index_db(p)))

    def test_s6a1_e_expired_job_merges_into_the_waiting_job(self):
        p = self.project("lossless-handoff", "LH")
        self.queue(p, 1, status="running", attempts=1, pid=1, started_at=DEAD, lease_until=DEAD,
                   trigger='["pre_compact"]')
        self.queue(p, 2, trigger='["nightly"]')
        self.drain()
        old, waiting = self.job(1), self.job(2)
        self.assertEqual((old["status"], old["result"]), ("dropped", "merged:" + job_id(2)))
        self.assertEqual((waiting["status"], waiting["attempts"]), ("done", 1))
        self.assertEqual(json.loads(waiting["trigger"]), ["nightly", "pre_compact"])

    def test_s6a1_e_expired_job_alone_runs_again(self):
        p = self.project("lossless-handoff", "LH")
        self.queue(p, 1, status="running", attempts=1, pid=1, started_at=DEAD, lease_until=DEAD)
        self.drain()
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"]), ("done", 2))


if __name__ == "__main__":
    unittest.main()
