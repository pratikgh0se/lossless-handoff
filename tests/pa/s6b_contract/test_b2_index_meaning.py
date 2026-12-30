"""Step 2: the job index_meaning."""
import os

from s6b_helper import (KEEP, MODEL, NOTES, OWNER, SID, IndexCase, at, axis, chunk_text, dot, length, made_up_key,
                        text_vec, unblob, when)

SHORT = "Move the harbour crane to dock seven before the storm"


class Job(IndexCase):
    def run_job(self, n=1, **kw):
        stub = self.stub()
        job = self.index_meaning(n, self.pid, **kw)
        return stub, job

    def test_S6B2_A_job_ends_done(self):
        self.msg(1, SHORT)
        _, job = self.run_job()
        self.assertEqual((job["status"], job["attempts"], job["result"]), ("done", 1, None))
        lines = [(e.get("type"), e.get("status")) for e in self.events("job") if e.get("job_id") == job["id"]]
        self.assertEqual(lines, [("index_meaning", "done")])

    def test_S6B2_B_one_unit_vector_for_each_chunk(self):
        long = "\n\n".join(paragraph.strip() for paragraph in ("alpha " * 120, "bravo " * 120, "delta " * 120))
        self.msg(1, SHORT)
        self.msg(2, long, role="assistant")
        self.msg(3, "Bash output that nobody embeds, long enough to count", role="tool")
        self.msg(4, "   too short      ")
        tables = ("SELECT * FROM msgs ORDER BY id", "SELECT * FROM msgs_fts_data ORDER BY id",
                  "SELECT * FROM msgs_fts_docsize ORDER BY id")
        before = [self.rows(self.db, sql) for sql in tables]
        self.run_job()
        want = [(1, 0, SHORT)] + [(2, k, c) for k, c in enumerate(chunk_text(long))]
        rows = self.chunks(self.db)
        self.assertEqual([(r["msg_id"], r["chunk"]) for r in rows], [(m, k) for m, k, _ in want])
        for row, (_, _, text) in zip(rows, want):
            self.assertEqual(len(row["vec"]), 4096)
            expected = [x / 3.0 for x in text_vec(text)]
            self.assertLessEqual(max(abs(a - b) for a, b in zip(unblob(row["vec"]), expected)), 0.001)
        self.assertEqual([self.rows(self.db, sql) for sql in tables], before)

    def test_S6B2_C_70_chunks_in_batches_of_32(self):
        for n, text in enumerate(NOTES, 1):
            self.msg(n, text)
        stub, _ = self.run_job()
        self.assertEqual([len(b["input"]) for b in stub.bodies()], [32, 32, 6])
        self.assertEqual(stub.inputs(), NOTES)
        for request in stub.requests:
            self.assertEqual((request["method"], request["target"]), ("POST", "/api/embed"))
            self.assertEqual(sorted(request["body"]), ["input", "keep_alive", "model"])
            self.assertEqual((request["body"]["model"], request["body"]["keep_alive"]), (MODEL, KEEP))

    def test_S6B2_D_newest_file_first(self):
        older = self.chat_file("sess-old-0002")
        self.index_file(self.db, older, "sess-old-0002", off=500, size=500, mtime=1000)
        for n in (1, 2):
            self.msg(n, "older file note number %d about the vault" % n, path=older)
        for n in (3, 4):
            self.msg(n, "newer file note number %d about the valve" % n)
        stub, _ = self.run_job()
        self.assertEqual(["older" in t for t in stub.inputs()], [False, False, True, True])

    def test_R7_messages_of_a_deleted_chat_file(self):
        self.msg(1, SHORT)
        os.remove(self.path)
        stub, job = self.run_job()
        self.assertEqual((job["status"], stub.inputs()), ("done", [SHORT]))

    def test_S6B2_K_expired_running_row_is_claimed_again(self):
        self.msg(1, SHORT)
        self.stub()
        self.seed_job(1, "index_meaning", self.pid, status="running", attempts=1, pid=1,
                      lease_until=at(0, "2026-12-02T09"), started_at=at(0, "2026-12-02T09"))
        self.drain()
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"]), ("done", 2))

    def test_S6B2_F_key_is_masked_in_the_input(self):
        key = made_up_key()
        text = "a note about the vault ledger, key %s here" % key
        self.msg(1, text)
        stub, _ = self.run_job()
        self.assertEqual(stub.inputs(), [text.replace(key, "[REDACTED:github]")])
        self.assertEqual(self.rows(self.db, "SELECT text FROM msgs")[0]["text"], text)

    def test_S6B2_G_cursor_reaches_the_offset(self):
        self.msg(1, SHORT)
        self.run_job()
        self.assertEqual(self.rows(self.db, "SELECT off, meaning_off FROM files"),
                         [{"off": 9000, "meaning_off": 9000}])

    def test_S6B2_G_second_job_sends_nothing(self):
        self.msg(1, SHORT)
        stub, _ = self.run_job()
        sent = len(stub.requests)
        job = self.index_meaning(2, self.pid, now=at(300))
        self.assertEqual((job["status"], len(stub.requests)), ("done", sent))

    def test_S6B2_G_only_new_messages_are_sent(self):
        self.msg(1, SHORT)
        stub, _ = self.run_job()
        sent = len(stub.inputs())
        self.msg(2, "a new message about the turbine valve of the plant")
        self.execute(self.db, "UPDATE files SET off = 9500, size = 9500")
        self.index_meaning(2, self.pid, now=at(300))
        self.assertEqual(stub.inputs()[sent:], ["a new message about the turbine valve of the plant"])

    def test_S6B2_H_new_model_name_builds_vectors_again(self):
        self.msg(1, SHORT, vecs=[axis(5)])
        self.execute(self.db, "UPDATE meta SET v = 'old-model' WHERE k = 'model'")
        self.execute(self.db, "UPDATE files SET meaning_off = off")
        before = self.rows(self.db, "SELECT * FROM msgs")
        stub, job = self.run_job()
        self.assertEqual((job["status"], stub.inputs()), ("done", [SHORT]))
        rows = self.chunks(self.db)
        self.assertEqual(len(rows), 1)
        self.assertAlmostEqual(dot(unblob(rows[0]["vec"]), text_vec(SHORT)) / 3.0, 1.0, delta=0.001)
        self.assertEqual(self.rows(self.db, "SELECT v FROM meta WHERE k = 'model'"), [{"v": MODEL}])
        self.assertEqual(self.rows(self.db, "SELECT * FROM msgs"), before)

    def test_S6B2_J_held_lock_puts_the_job_back(self):
        self.msg(1, SHORT)
        lock = self.hold_lock(self.root)
        stub, job = self.run_job()
        self.assertEqual((job["status"], job["attempts"]), ("queued", 0))
        delay = (when(job["not_before"]) - when(at(120))).total_seconds()
        self.assertTrue(30 <= delay <= 330)
        self.assertEqual((stub.requests, self.vec_count()), ([], 0))
        self.assertEqual([e for e in self.events("job") if e.get("job_id") == job["id"]], [])
        lock.close()
        self.drain(now=at(600))
        self.assertEqual(self.job(1)["status"], "done")


class Chunks(IndexCase):
    """S6B2-E and R6: the inputs of one message are its chunks."""

    def inputs_of(self, text):
        self.msg(1, text)
        stub = self.stub()
        self.assertEqual(self.index_meaning(1, self.pid)["status"], "done")
        return stub.inputs()

    def test_S6B2_E_text_of_1500_chars(self):
        self.assertEqual(self.inputs_of("x" * 1500), ["x" * 1500])

    def test_S6B2_E_text_of_1501_chars(self):
        self.assertEqual(self.inputs_of("x" * 1501), ["x" * 1500])

    def test_S6B2_E_three_paragraphs_of_700_chars(self):
        a, b, c = ("a" * 700, "b" * 700, "c" * 700)
        self.assertEqual(self.inputs_of("\n\n".join((a, b, c))), [a + "\n\n" + b, c])

    def test_S6B2_E_paragraph_split_at_sentence_ends(self):
        text = " ".join(("sentence %02d " % n + "w" * 87 + ".") for n in range(20))
        got = self.inputs_of(text)
        self.assertEqual(got, chunk_text(text))
        self.assertTrue(len(got) > 1 and all(c.endswith(".") and len(c) <= 1500 for c in got))

    def test_S6B2_E_text_of_19_chars(self):
        self.assertEqual(self.inputs_of("y" * 19), [])

    def test_S6B2_E_text_of_20_chars(self):
        self.assertEqual(self.inputs_of("y" * 20), ["y" * 20])

    def test_S6B2_E_white_space_at_both_ends(self):
        self.assertEqual(self.inputs_of("  \n\t " + SHORT + "  \n\n "), [SHORT])

    def test_R6_long_sentence_is_cut_into_pieces(self):
        self.assertEqual(self.inputs_of("q" * 3100), ["q" * 1500, "q" * 1500, "q" * 100])

    def test_R6_char_is_one_code_point(self):
        self.assertEqual(self.inputs_of("\u00e9" * 1500), ["\u00e9" * 1500])


class PaIndex(IndexCase):
    """Index files that `pa` writes."""

    def setUp(self):
        super(IndexCase, self).setUp()
        self.root = self.session()
        self.pid = self.project_id()
        self.db = self.index_db(self.root)

    def test_S6B2_H_index_that_pa_made_gets_the_model_row(self):
        self.index_words(1, self.pid)
        self.stub()
        self.assertEqual(self.index_meaning(2, self.pid)["status"], "done")
        self.assertEqual(self.rows(self.db, "SELECT v FROM meta WHERE k = 'model'"), [{"v": MODEL}])

    def test_S6B2_G_shortened_chat_file_is_embedded_again(self):
        path = self.paths[SID]
        with open(path, "rb") as f:
            first = f.readline()
        self.answers(SID, self.root, "I will move the harbour crane to dock seven before noon")
        self.index_words(1, self.pid)
        stub = self.stub()
        self.index_meaning(2, self.pid)
        sent = len(stub.inputs())
        with open(path, "wb") as f:
            f.write(first)
        self.index_words(3, self.pid, now=at(240))
        self.index_meaning(4, self.pid, now=at(300))
        self.assertEqual(stub.inputs()[sent:], [OWNER])

    def test_S6B2_I_project_with_no_index_file(self):
        stub = self.stub()
        job = self.index_meaning(1, self.pid)
        self.assertEqual((job["status"], stub.requests), ("done", []))
