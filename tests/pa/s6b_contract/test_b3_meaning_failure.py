"""Step 3: index_meaning with a failed call, a time limit, a lost row."""
import sqlite3

from s6b_helper import NOTES, REMOTE, IndexCase, at, job_id, paras, reasons

TEXTS = NOTES[:40]


class Base(IndexCase):
    def forty(self):
        for n, text in enumerate(TEXTS, 1):
            self.msg(n, text)

    def fail_second(self, stub):
        stub.answer = lambda body: (500, b'{"error":"made-up"}') if len(stub.requests) >= 2 else None


class Failures(Base):
    def failed(self, reason, stub, requests, **env):
        job = self.index_meaning(1, self.pid, **env)
        self.assertEqual((job["status"], job["result"], job["attempts"]), ("failed", reason, 1))
        if stub:
            self.assertEqual(len(stub.requests), requests)
        self.assertEqual([(e.get("job_id"), e.get("reason")) for e in self.events("embed_fail")],
                         [(job_id(1), reason)])
        self.assertEqual((self.vec_count(), self.behind()), (0, True))
        lines = [e.get("status") for e in self.events("job") if e.get("job_id") == job_id(1)]
        self.assertEqual(lines, ["failed"])

    def test_S6B3_A_service_off(self):
        self.forty()
        self.failed("embed_unreachable", None, 0)

    def test_S6B3_A_status_500(self):
        self.forty()
        self.failed("embed_bad_answer", self.stub(status=500), 1)

    def test_S6B3_A_timeout(self):
        self.forty()
        self.failed("embed_timeout", self.stub(delay=1.5), 1, PA_EMBED_TIMEOUT_S="1")

    def test_S6B3_A_31_vectors_for_32_inputs(self):
        self.forty()
        stub = self.stub()
        one = "[%s]" % ",".join(["1"] * 1024)
        stub.answer = lambda body: (200, ('{"embeddings":[%s]}' % ",".join([one] * 31)).encode())
        self.failed("embed_bad_answer", stub, 1)

    def test_S6B3_A_address_not_loopback(self):
        self.forty()
        stub = self.stub()
        self.failed("embed_remote_refused", stub, 0, PA_EMBED_URL=REMOTE, **self.proxy_env(stub))

    def test_S6B3_B_failure_after_a_good_batch(self):
        self.forty()
        stub = self.stub()
        self.fail_second(stub)
        job = self.index_meaning(1, self.pid)
        self.assertEqual((job["status"], job["result"], len(stub.requests)), ("failed", "embed_bad_answer", 2))
        self.assertEqual((self.vec_count(), self.behind()), (32, True))

    def test_S6B3_C_later_job_sends_only_the_missing_texts(self):
        self.forty()
        stub = self.stub()
        self.fail_second(stub)
        self.index_meaning(1, self.pid)
        stored = {r["text"] for r in self.chunks(self.db)}
        sent = len(stub.inputs())
        stub.answer = None
        job = self.index_meaning(2, self.pid, now=at(300))
        self.assertEqual(job["status"], "done")
        self.assertEqual(sorted(stub.inputs()[sent:]), sorted(set(TEXTS) - stored))
        self.assertEqual(self.vec_count(), 40)

    def test_S6B3_C_later_job_after_service_off(self):
        self.forty()
        self.index_meaning(1, self.pid)
        stub = self.stub()
        job = self.index_meaning(2, self.pid, now=at(300))
        self.assertEqual((job["status"], sorted(stub.inputs())), ("done", sorted(TEXTS)))

    def test_S6B3_D_meaning_search_false(self):
        self.config(meaning_search=False)
        self.forty()
        stub = self.stub()
        job = self.index_meaning(1, self.pid)
        self.assertEqual((job["status"], stub.requests, self.vec_count(), self.events("embed_fail")),
                         ("done", [], 0, []))

    def test_S6B3_E_time_limit(self):
        self.forty()
        stub = self.stub(delay=1.2)
        job = self.index_meaning(1, self.pid, PA_INDEX_MEANING_LIMIT_S="1")
        self.assertEqual((job["status"], len(stub.requests), self.vec_count()), ("done", 1, 32))
        self.assertEqual([j["status"] for j in self.jobs("index_meaning")], ["done"])
        self.assertTrue(self.behind())

    def test_S6B3_F_lost_job_row(self):
        for n, text in enumerate(NOTES, 1):
            self.msg(n, text)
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
        self.assertEqual((job["status"], job["attempts"]), ("running", 2))
        self.assertEqual((len(stub.requests), self.vec_count()), (2, 32))
        self.assertEqual([e.get("job_id") for e in self.events("lease_lost")], [job_id(1)])
        self.assertEqual([e for e in self.events("job") if e.get("job_id") == job_id(1)], [])


class LostRow(Base):
    """R15: the two other parts of the row that the job checks."""

    def lose(self, change):
        for n, text in enumerate(NOTES, 1):
            self.msg(n, text)
        stub = self.stub()
        common = self.common_db()

        def take_the_row(number, body):
            if number == 2:
                con = sqlite3.connect(common, timeout=30)
                try:
                    con.execute("UPDATE jobs SET %s WHERE id = ?" % change, (job_id(1),))
                    con.commit()
                finally:
                    con.close()
        stub.hook = take_the_row
        self.index_meaning(1, self.pid)
        self.assertEqual((len(stub.requests), self.vec_count()), (2, 32))
        self.assertEqual([e.get("job_id") for e in self.events("lease_lost")], [job_id(1)])

    def test_R15_status_is_not_running(self):
        self.lose("status = 'dropped'")

    def test_R15_pid_of_another_process(self):
        self.lose("pid = pid + 1")


class Split(Base):
    """S6B3-G: 31 one-chunk messages, then one message of 3 chunks."""

    def first_job(self):
        self.parts = paras("alpha", "bravo", "delta")
        for n, text in enumerate(TEXTS[:31], 1):
            self.msg(n, text)
        self.msg(32, "\n\n".join(self.parts), role="assistant")
        self.embed = self.stub()
        self.fail_second(self.embed)
        return self.index_meaning(1, self.pid)

    def long_rows(self):
        return self.rows(self.db, "SELECT chunk, vec FROM chunks WHERE msg_id = 32 ORDER BY chunk")

    def test_S6B3_G_failure_leaves_a_part_of_the_message(self):
        job = self.first_job()
        self.assertEqual((job["status"], job["result"]), ("failed", "embed_bad_answer"))
        self.assertEqual((self.vec_count(), [r["chunk"] for r in self.long_rows()], self.behind()), (32, [0], True))

    def test_S6B3_G_later_job_embeds_the_missing_chunks(self):
        self.first_job()
        first = self.long_rows()
        sent = len(self.embed.inputs())
        self.embed.answer = None
        job = self.index_meaning(2, self.pid, now=at(300))
        self.assertEqual((job["status"], self.embed.inputs()[sent:]), ("done", self.parts[1:]))
        rows = self.long_rows()
        self.assertEqual(([r["chunk"] for r in rows], rows[0]["vec"]), ([0, 1, 2], first[0]["vec"]))
        self.assertFalse(self.behind())
