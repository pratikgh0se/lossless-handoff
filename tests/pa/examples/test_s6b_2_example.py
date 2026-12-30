"""Example test of step 2 of s6b-meaning-recall (contract clauses S6B2-A to S6B2-H).

An `index_meaning` job gives each user and assistant message of the index file its chunk vectors:

1. The chunks of LLD B.6 (`chunk_text` of the helper), one stored unit vector for each chunk, none for a
   `tool` row and none for a text under 20 chars. Each request is a batch call with at most 32 inputs,
   the model `bge-m3` and `keep_alive` `30m`. `files.meaning_off` then equals `files.off`.
2. The file with the newer `mtime` comes first. An input holds no raw key.
3. With another model name in `meta`, the job builds each vector again and changes no `msgs` row.

The test writes the index file (LLD 2.4) and seeds the job. The binary before this work leaves an
`index_meaning` job queued. This file needs the merged work s6a-word-recall.
"""
import unittest

from s6b_helper import KEEP, MODEL, SID, S6BCase, axis, chunk_text, dot, length, made_up_key, text_vec, unblob

SHORT = "Move the harbour crane to dock seven before the storm"
LONG = "\n\n".join(("paragraph %d " % n + "word " * 137).strip() for n in (1, 2, 3))     # 3 x about 700 chars
OTHER = "sess-b2-other-0002"


class S6B2Example(S6BCase):
    def setUp(self):
        super().setUp()
        self.root = self.session()
        self.pid = self.project_id()
        self.db = self.make_index(self.root)
        self.path = self.paths[SID]
        self.index_file(self.db, self.path, SID, off=900, size=900, mtime=2000)

    def test_s6b2_chunks_vectors_and_requests(self):
        self.index_msg(self.db, 1, self.path, 1, "user", SHORT)
        self.index_msg(self.db, 2, self.path, 2, "assistant", LONG)
        self.index_msg(self.db, 3, self.path, 2, "tool", "Bash output that nobody embeds, long enough to count")
        self.index_msg(self.db, 4, self.path, 3, "user", "too short")
        before = self.rows(self.db, "SELECT * FROM msgs ORDER BY id")
        stub = self.stub()
        job = self.index_meaning(1, self.pid)
        self.assertEqual((job["status"], job["attempts"]), ("done", 1))
        want = [(1, 0, c) for c in chunk_text(SHORT)] + [(2, k, c) for k, c in enumerate(chunk_text(LONG))]
        self.assertEqual(len(want), 3)                          # 1 chunk, then 2 chunks
        rows = self.chunks(self.db)
        self.assertEqual([(r["msg_id"], r["chunk"]) for r in rows], [(m, k) for m, k, _ in want])
        for r, (_, _, text) in zip(rows, want):
            vec = unblob(r["vec"])
            self.assertEqual(len(r["vec"]), 4096)
            self.assertAlmostEqual(length(vec), 1.0, delta=0.001)
            self.assertAlmostEqual(dot(vec, text_vec(text)) / 3.0, 1.0, delta=0.001)     # the vector of its chunk
        for body in stub.bodies():
            self.assertEqual(sorted(body), ["input", "keep_alive", "model"])
            self.assertEqual((body["model"], body["keep_alive"]), (MODEL, KEEP))
            self.assertTrue(1 <= len(body["input"]) <= 32)
        self.assertEqual(stub.inputs(), [text for _, _, text in want])
        files = self.rows(self.db, "SELECT off, meaning_off FROM files")
        self.assertEqual(files, [{"off": 900, "meaning_off": 900}])
        self.assertEqual(self.rows(self.db, "SELECT v FROM meta WHERE k = 'model'"), [{"v": MODEL}])
        self.assertEqual(self.rows(self.db, "SELECT * FROM msgs ORDER BY id"), before)

    def test_s6b2_newest_file_first_and_masked_inputs(self):
        key = made_up_key()
        older = self.chat_file(OTHER)
        self.index_file(self.db, older, OTHER, off=500, size=500, mtime=1000)
        self.index_msg(self.db, 1, older, 1, "user", "an older note about the vault ledger, key %s here" % key)
        self.index_msg(self.db, 2, self.path, 1, "user", "a newer note about the turbine valve of the plant")
        stub = self.stub()
        self.assertEqual(self.index_meaning(1, self.pid)["status"], "done")
        inputs = stub.inputs()
        self.assertEqual(len(inputs), 2)
        self.assertIn("turbine", inputs[0])                     # the file with mtime 2000
        self.assertIn("vault", inputs[1])
        self.assertIn("[REDACTED:github]", inputs[1])
        self.assertNotIn(key, repr(stub.bodies()))
        self.assertIn(key, self.rows(self.db, "SELECT text FROM msgs WHERE id = 1")[0]["text"])   # the row stays

    def test_s6b2_a_new_model_name_builds_the_vectors_again(self):
        self.index_msg(self.db, 1, self.path, 1, "user", SHORT, vecs=[axis(5)])     # a vector of the old model
        self.execute(self.db, "UPDATE meta SET v = 'old-model' WHERE k = 'model'")
        self.execute(self.db, "UPDATE files SET meaning_off = off")
        before = self.rows(self.db, "SELECT * FROM msgs ORDER BY id")
        stub = self.stub()
        self.assertEqual(self.index_meaning(1, self.pid)["status"], "done")
        self.assertEqual(stub.inputs(), [SHORT])
        rows = self.chunks(self.db)
        self.assertEqual(len(rows), 1)
        self.assertAlmostEqual(dot(unblob(rows[0]["vec"]), text_vec(SHORT)) / 3.0, 1.0, delta=0.001)
        self.assertEqual(self.rows(self.db, "SELECT v FROM meta WHERE k = 'model'"), [{"v": MODEL}])
        self.assertEqual(self.rows(self.db, "SELECT * FROM msgs ORDER BY id"), before)


if __name__ == "__main__":
    unittest.main()
