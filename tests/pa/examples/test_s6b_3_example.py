"""Example test of step 3 of s6b-meaning-recall (contract clauses S6B3-A to S6B3-F).

An `index_meaning` job and an embed service that fails. The index has 40 messages of one chunk each: a
first batch of 32 and a second batch of 8.

1. Stub off: the job ends `failed` with the result `embed_unreachable`, one `embed_fail` line with its
   `job_id`, no `chunks` row, and `meaning_off` under `off`.
2. A failure at the second request: the 32 rows of the first batch stay. A later job with the stub on
   embeds the 8 other texts and sends no text again whose vector was stored.
3. A time limit of 1 s and a stub that waits 1.2 s: one request, the job ends `done` with 32 rows and
   queues no job.
4. A job row that another writer changes during the second request: no row of that batch, a
   `lease_lost` line, no third request.

The binary before this work leaves an `index_meaning` job queued. This file needs the merged work
s6a-word-recall and step 2.
"""
import sqlite3
import unittest

from s6b_helper import SID, S6BCase, at, chunk_text, job_id

TEXTS = ["made-up note %02d about the harbour crane and dock %02d" % (n, n) for n in range(1, 41)]


class S6B3Example(S6BCase):
    def setUp(self):
        super().setUp()
        self.root = self.session()
        self.pid = self.project_id()
        self.db = self.make_index(self.root)
        self.index_file(self.db, self.paths[SID], SID, off=4000, size=4000, mtime=1)
        for n, text in enumerate(TEXTS, 1):
            self.index_msg(self.db, n, self.paths[SID], n, "user", text)

    def count(self):
        return self.rows(self.db, "SELECT COUNT(*) AS n FROM chunks")[0]["n"]

    def behind(self):
        f = self.rows(self.db, "SELECT off, meaning_off FROM files")[0]
        return f["meaning_off"] < f["off"]

    def test_s6b3_the_service_is_off(self):
        job = self.index_meaning(1, self.pid)                    # the embed address is a dead port
        self.assertEqual((job["status"], job["result"], job["attempts"]), ("failed", "embed_unreachable", 1))
        fails = self.events("embed_fail")
        self.assertEqual([(e.get("job_id"), e.get("reason")) for e in fails], [(job_id(1), "embed_unreachable")])
        self.assertEqual(self.count(), 0)
        self.assertTrue(self.behind())

    def test_s6b3_a_failure_after_a_good_batch_and_a_later_job(self):
        stub = self.stub()
        stub.answer = lambda body: (500, b'{"error":"made-up"}') if len(stub.requests) >= 2 else None
        job = self.index_meaning(1, self.pid)
        self.assertEqual((job["status"], job["result"]), ("failed", "embed_bad_answer"))
        self.assertEqual(len(stub.requests), 2)
        self.assertEqual(self.count(), 32)
        self.assertTrue(self.behind())
        stored = {r["text"] for r in self.chunks(self.db)}
        first = len(stub.requests)
        stub.answer = None
        job = self.index_meaning(2, self.pid, now=at(300))
        self.assertEqual(job["status"], "done")
        later = [t for body in stub.bodies()[first:] for t in body["input"]]
        self.assertEqual(sorted(later), sorted(set(TEXTS) - stored))      # the 8 texts, each one time
        self.assertEqual(self.count(), 40)
        self.assertFalse(self.behind())

    def test_s6b3_the_time_limit(self):
        stub = self.stub(delay=1.2)
        job = self.index_meaning(1, self.pid, PA_INDEX_MEANING_LIMIT_S="1")
        self.assertEqual(job["status"], "done")
        self.assertEqual(len(stub.requests), 1)
        self.assertEqual(self.count(), 32)
        self.assertEqual([j["status"] for j in self.jobs("index_meaning")], ["done"])      # no continue job

    def test_s6b3_a_lost_job_row(self):
        stub = self.stub()
        common = self.common_db()

        def take_the_row(number, body):
            if number == 2:
                con = sqlite3.connect(common, timeout=30)
                try:
                    con.execute("UPDATE jobs SET attempts = attempts + 1 WHERE id = ?", (job_id(1),))
                    con.commit()
                finally:
                    con.close()
        stub.hook = take_the_row
        job = self.index_meaning(1, self.pid)
        self.assertEqual((job["status"], job["attempts"]), ("running", 2))      # the job did not touch its row
        self.assertEqual(len(stub.requests), 2)
        self.assertEqual(self.count(), 32)
        self.assertEqual([e.get("job_id") for e in self.events("lease_lost")], [job_id(1)])
        self.assertEqual([e for e in self.events("job") if e.get("job_id") == job_id(1)], [])


PARAS = [("dock %d crane " % n * 100)[:999] + "." for n in (1, 2, 3)]      # 3 paragraphs of 1,000 chars
LONG = "\n\n".join(PARAS)                                                  # 3 chunks


class S6B3SplitExample(S6BCase):
    """S6B3-G: 31 one-chunk messages and one message of 3 chunks. The first batch call holds the 31 texts and
    chunk 0 of the long message; the second holds its chunks 1 and 2 and fails."""

    def setUp(self):
        super().setUp()
        self.root = self.session()
        self.pid = self.project_id()
        self.db = self.make_index(self.root)
        self.index_file(self.db, self.paths[SID], SID, off=9000, size=9000, mtime=1)
        for n, text in enumerate(TEXTS[:31], 1):
            self.index_msg(self.db, n, self.paths[SID], n, "user", text)
        self.index_msg(self.db, 32, self.paths[SID], 32, "assistant", LONG)

    def rows_of_long(self):
        return self.rows(self.db, "SELECT chunk, vec FROM chunks WHERE msg_id = 32 ORDER BY chunk")

    def offsets(self):
        f = self.rows(self.db, "SELECT off, meaning_off FROM files")[0]
        return f["meaning_off"], f["off"]

    def test_s6b3_g_a_later_job_embeds_only_the_missing_chunks(self):
        self.assertEqual(chunk_text(LONG), PARAS)
        stub = self.stub()
        stub.answer = lambda body: (500, b'{"error":"made-up"}') if len(stub.requests) >= 2 else None
        job = self.index_meaning(1, self.pid)
        self.assertEqual((job["status"], job["result"]), ("failed", "embed_bad_answer"))
        first = self.rows_of_long()
        self.assertEqual([r["chunk"] for r in first], [0])               # the message is not complete
        self.assertLess(*self.offsets())
        sent = len(stub.requests)
        stub.answer = None
        job = self.index_meaning(2, self.pid, now=at(300))
        self.assertEqual(job["status"], "done")
        later = [t for body in stub.bodies()[sent:] for t in body["input"]]
        self.assertEqual(later, PARAS[1:])                               # only the missing chunks, in order
        rows = self.rows_of_long()
        self.assertEqual([r["chunk"] for r in rows], [0, 1, 2])
        self.assertEqual(rows[0]["vec"], first[0]["vec"])                # the row that existed did not change
        meaning_off, off = self.offsets()
        self.assertEqual(meaning_off, off)

if __name__ == "__main__":
    unittest.main()
