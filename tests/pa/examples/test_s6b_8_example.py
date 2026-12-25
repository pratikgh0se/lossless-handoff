"""Example test of step 8 of s6b-meaning-recall (contract clauses S6B8-A to S6B8-E).

The job `embed_entries` (LLD 9.6 row 3, 4.4):

1. It gives each active or proposed entry of the store file that has no `entry_vecs` row its vector of
   text + newline + why, in the order of `num`, with batch calls. An archived entry gets none, and a row
   that exists does not change.
2. A `pa save` whose embed call failed leaves one queued `embed_entries` job of the project with the trigger
   `save`. A second such save adds none. A save with the stub on leaves none.
3. The job builds `entries_fts` again before its embed calls, also when the stub is off and the job ends
   `failed` with the result `embed_unreachable`.

The binary before this work leaves an `embed_entries` job queued and queues none at a save. This file needs
the merged work s6a-word-recall and the steps 1, 2 and 7.
"""
import os
import time
import unittest

from s6b_helper import KEEP, MODEL, S6BCase, at, dot, job_id, length, ms, text_vec, unblob

WHY = "seeded for the test"


class S6B8Example(S6BCase):
    def setUp(self):
        super().setUp()
        self.root = self.session()
        self.pid = self.project_id()
        self.db = self.project_db(self.root)

    def queued(self):
        return self.jobs("embed_entries")

    def test_s6b8_a_vector_for_each_entry_that_has_none(self):
        stub = self.stub()
        saved = self.task(self.root, "Rotate the staging certificate each quarter")["id"]     # has its vector
        kept = self.rows(self.db, "SELECT * FROM entry_vecs")
        self.assertEqual([r["entry_id"] for r in kept], [saved])
        self.assertEqual(self.queued(), [])
        self.seed_entry(self.db, "LH-D11", self.pid, 11, "Archive the billing exports after ninety days", WHY)
        self.seed_entry(self.db, "LH-D12", self.pid, 12, "Review the onboarding checklist", WHY, status="proposed")
        self.seed_entry(self.db, "LH-D13", self.pid, 13, "Sell the old harbour crane", WHY, status="archived")
        first = len(stub.requests)
        self.seed_job(1, "embed_entries", self.pid)
        self.drain()
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"]), ("done", 1))
        want = ["Archive the billing exports after ninety days\n" + WHY, "Review the onboarding checklist\n" + WHY]
        bodies = stub.bodies()[first:]
        self.assertEqual([t for b in bodies for t in b["input"]], want)
        for b in bodies:
            self.assertEqual((b["model"], b["keep_alive"], len(b["input"]) <= 32), (MODEL, KEEP, True))
        rows = {r["entry_id"]: r for r in self.rows(self.db, "SELECT * FROM entry_vecs")}
        self.assertEqual(sorted(rows), sorted([saved, "LH-D11", "LH-D12"]))
        self.assertEqual(rows[saved], kept[0])                         # a row that exists does not change
        for entry, text in zip(("LH-D11", "LH-D12"), want):
            vec = unblob(rows[entry]["vec"])
            self.assertEqual((rows[entry]["model"], len(rows[entry]["vec"])), (MODEL, 4096))
            self.assertAlmostEqual(length(vec), 1.0, delta=0.001)
            self.assertAlmostEqual(dot(vec, text_vec(text)) / 3.0, 1.0, delta=0.001)
        self.assertEqual(self.fts_ids(self.db, "billing"), ["LH-D11"])   # the word index was built again

    def test_s6b8_a_save_with_no_vector_queues_one_job(self):
        res = self.task(self.root, "Rotate the staging certificate each quarter")       # a dead port
        self.assertEqual(res["verifier"]["meaning"], "off")
        jobs = self.queued()
        self.assertEqual(len(jobs), 1)
        self.assertEqual((jobs[0]["sid"], jobs[0]["project_id"], jobs[0]["trigger"], jobs[0]["status"],
                          jobs[0]["attempts"]), (None, self.pid, '["save"]', "queued", 0))
        self.task(self.root, "Archive the billing exports after ninety days", now=at(30))
        self.assertEqual(self.queued(), jobs)

    def test_s6b8_a_save_with_a_vector_queues_no_job(self):
        self.stub()
        res = self.task(self.root, "Rotate the staging certificate each quarter")
        self.assertEqual(res["verifier"]["meaning"], "on")
        self.assertEqual(self.queued(), [])

    def test_s6b8_the_word_index_is_built_again_with_the_service_off(self):
        saved = self.task(self.root, "Rotate the staging certificate each quarter")["id"]
        self.execute(self.common_db(), "DELETE FROM jobs WHERE type = 'embed_entries'")   # the job of the save
        self.seed_entry(self.db, "LH-D11", self.pid, 11, "Archive the billing exports after ninety days", WHY)
        self.set_entry(self.db, saved, text="Renew the production licence each spring")
        self.seed_job(1, "embed_entries", self.pid)
        self.drain()
        job = self.job(1)
        self.assertEqual((job["status"], job["result"], job["attempts"]), ("failed", "embed_unreachable", 1))
        self.assertEqual(self.fts_size(self.db), self.entry_count(self.db))
        self.assertEqual(self.fts_ids(self.db, "billing"), ["LH-D11"])
        self.assertEqual(self.fts_ids(self.db, "licence"), [saved])
        self.assertEqual(self.fts_ids(self.db, "certificate"), [])


    def test_s6b8_i_a_busy_store_file_puts_the_job_back(self):
        stub = self.stub()
        self.task(self.root, "Rotate the staging certificate each quarter")              # makes the store file
        self.seed_entry(self.db, "LH-D11", self.pid, 11, "Archive the billing exports after ninety days", WHY)
        self.seed_job(1, "embed_entries", self.pid)
        sent = len(stub.requests)
        lock = self.busy(self.db)
        try:
            start = time.monotonic()
            self.drain()                                                                  # the clock is at(120)
            took = time.monotonic() - start
        finally:
            lock.execute("ROLLBACK")
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"]), ("queued", 0))                 # the claim does not count
        self.assertIsNotNone(job["not_before"])
        self.assertTrue(ms(150) <= job["not_before"] <= ms(450), job["not_before"])
        self.assertLess(took, 5.0)
        self.assertEqual(len(stub.requests), sent)
        self.assertEqual([e for e in self.events("job") if e.get("job_id") == job_id(1)], [])
        self.drain(now=at(720))
        self.assertEqual(self.job(1)["status"], "done")
        self.assertEqual(len(self.rows(self.db, "SELECT 1 FROM entry_vecs WHERE entry_id = 'LH-D11'")), 1)

    def test_s6b8_i_an_empty_store_file_is_left_alone(self):
        self.assertFalse(os.path.exists(self.db))               # no save was made: the project has no store file
        with open(self.db, "wb"):
            pass
        self.seed_job(1, "embed_entries", self.pid)
        self.drain()
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"]), ("done", 1))
        self.assertEqual(os.path.getsize(self.db), 0)
        self.assertEqual([s for s in ("-wal", "-shm") if os.path.exists(self.db + s)], [])

if __name__ == "__main__":
    unittest.main()
