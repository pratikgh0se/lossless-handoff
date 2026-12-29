"""Example test of step 10 of s6b-meaning-recall (contract clauses S6B10-A to S6B10-E).

`pa nightly --no-backup` queues the 3 index jobs for every registered project and runs them in its own
process (LLD 9.6 row 4, G.1):

1. With the stub on, in mode capture and in mode live: each project has its `msgs` rows and a `chunks` row
   for each message that can have one; each active or proposed entry of each store file has its
   `entry_vecs` row. A queued `scan` job stays `queued` with `attempts` 0. At least 8
   `nightly_part_skipped` lines are logged, none with the part `index_catch_up`.
2. With the stub off the run exits 0, the `msgs` rows are there, and each `index_meaning` and
   `embed_entries` job with work ends `failed` with the result `embed_unreachable`.

The binary before this work logs the part `index_catch_up` as skipped and builds no index. This file needs
the merged work s6a-word-recall and the steps 1, 2, 4, 7 and 8.
"""
import os
import unittest

from s6b_helper import S6BCase

SIDS = ("nightaaa-s6b-0001", "nightbbb-s6b-0002")
NAMES = ("lossless-handoff", "harbour-tools")
WORDS = ("please move the harbour crane to dock seven", "please count the vault ledgers before friday")


class S6B10Example(S6BCase):
    def fixture(self, live):
        if live:
            self.live()
        stub = self.stub()
        self.roots_of, self.pids = [], []
        for sid, name, words in zip(SIDS, NAMES, WORDS):
            root = self.session(sid, words, name)
            self.answers(sid, root, "I will do that today and report the result to you")
            self.task(root, "Write the report about %s" % name, sid=sid)        # makes the store file
            self.roots_of.append(root)
            self.pids.append(self.project_id(sid))
        self.seed_entry(self.common_db(), "ALL-D31", 1, 31, "Ask before a force push", "history was lost once")
        self.stores = [self.project_db(r) for r in self.roots_of] + [self.common_db()]
        for db in self.stores:
            self.execute(db, "DELETE FROM entry_vecs")                          # no entry has a vector
        self.execute(self.common_db(), "DELETE FROM jobs")
        self.seed_job(1, "scan", self.pids[0], sid=SIDS[0], trigger='["pre_compact"]')
        return stub

    def msgs(self, root):
        db = self.index_db(root)
        self.assertTrue(os.path.isfile(db))
        return self.rows(db, "SELECT m.id, m.role, (SELECT COUNT(*) FROM chunks c WHERE c.msg_id = m.id) AS vecs "
                             "FROM msgs m WHERE m.role IN ('user', 'assistant') ORDER BY m.id")

    def run_night(self, live):
        self.fixture(live)
        self.nightly()
        for root in self.roots_of:
            rows = self.msgs(root)
            self.assertEqual([r["role"] for r in rows], ["user", "assistant"])
            self.assertTrue(all(r["vecs"] == 1 for r in rows))
        for db in self.stores:
            missing = self.rows(db, "SELECT id FROM entries WHERE status IN ('active', 'proposed') "
                                    "AND id NOT IN (SELECT entry_id FROM entry_vecs)")
            self.assertEqual(missing, [])
            self.assertGreater(self.entry_count(db), 0)
        scan = self.job(1)
        self.assertEqual((scan["status"], scan["attempts"]), ("queued", 0))
        for kind in ("index_words", "index_meaning", "embed_entries"):
            states = {j["status"] for j in self.jobs(kind)}
            self.assertEqual(states, {"done"}, kind)
        parts = [e.get("part") for e in self.events("nightly_part_skipped")]
        self.assertGreaterEqual(len(parts), 6)
        self.assertNotIn("index_catch_up", parts)

    def test_s6b10_nightly_catch_up_in_mode_capture(self):
        self.run_night(live=False)

    def test_s6b10_nightly_catch_up_in_mode_live(self):
        self.run_night(live=True)

    def test_s6b10_nightly_with_the_service_off(self):
        stub = self.fixture(live=False)
        stub.close()                                                            # the port is dead from here on
        self.nightly()
        for root in self.roots_of:
            self.assertEqual([r["vecs"] for r in self.msgs(root)], [0, 0])
        self.assertEqual({j["status"] for j in self.jobs("index_words")}, {"done"})
        for kind, n in (("index_meaning", 2), ("embed_entries", 3)):
            jobs = self.jobs(kind)
            self.assertEqual(len(jobs), n, kind)
            self.assertEqual({(j["status"], j["result"]) for j in jobs}, {("failed", "embed_unreachable")}, kind)


    def test_s6b10_g_no_job_of_the_run_is_ever_queued(self):
        stub = self.fixture(live=False)
        stub.delay = 0.3                                                        # the run takes more than 1 s
        with self.watch_queued() as watch:
            self.nightly()
        self.assertGreater(watch.reads, 10)
        self.assertEqual(watch.seen, set())                                     # no index job was ever `queued`
        for kind, n in (("index_words", 2), ("index_meaning", 2), ("embed_entries", 3)):
            got = [(j["status"], j["attempts"], j["trigger"]) for j in self.jobs(kind)]
            self.assertEqual(got, [("done", 1, '["nightly"]')] * n, kind)

if __name__ == "__main__":
    unittest.main()
