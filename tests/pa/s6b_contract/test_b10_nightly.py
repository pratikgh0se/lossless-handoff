"""Step 10: the nightly catch-up."""
import os
import re

from s6b_helper import NIGHT, S6BCase, at, job_id, ms

SIDS = ("nightaaa-s6b-0001", "nightbbb-s6b-0002")
NAMES = ("lossless-handoff", "harbour-tools")
WORDS = ("please move the harbour crane to dock seven", "please count the vault ledgers before friday")
TYPES = ("index_words", "index_meaning", "embed_entries")


class Base(S6BCase):
    def fixture(self, live=False):
        if live:
            self.live()
        self.embed = self.stub()
        self.two, self.pids, self.stores = [], [], []
        for sid, name, words in zip(SIDS, NAMES, WORDS):
            root = self.session(sid, words, name)
            self.answers(sid, root, "I will do that today and report the result to you")
            self.task(root, "Write the report about %s" % name, sid=sid)
            pid = self.project_id(sid)
            self.seed_entry(self.project_db(root), "%s-D31" % self.prefix(pid), pid, 31, "Seeded note of %s" % name)
            self.two.append(root)
            self.pids.append(pid)
            self.stores.append(self.project_db(root))
        self.seed_entry(self.common_db(), "ALL-D31", 1, 31, "Ask before a force push")
        self.stores.append(self.common_db())
        for db in self.stores:
            self.execute(db, "DELETE FROM entry_vecs")
        self.execute(self.common_db(), "DELETE FROM jobs")

    def msgs(self, root):
        return self.rows(self.index_db(root),
                         "SELECT m.role, (SELECT COUNT(*) FROM chunks c WHERE c.msg_id = m.id) AS n "
                         "FROM msgs m WHERE m.role IN ('user', 'assistant') ORDER BY m.id")

    def index_jobs(self):
        return [(t, j) for t in TYPES for j in self.jobs(t)]

    def keys(self):
        return sorted([(t, p) for t in TYPES[:2] for p in self.pids]
                      + [("embed_entries", p) for p in [1] + self.pids])


class CatchUp(Base):
    def catch_up(self, live):
        self.fixture(live)
        self.nightly()
        for root in self.two:
            self.assertEqual(self.msgs(root), [{"role": "user", "n": 1}, {"role": "assistant", "n": 1}])
        for db in self.stores:
            self.assertEqual(self.rows(db, "SELECT id FROM entries WHERE status IN ('active', 'proposed') "
                                           "AND id NOT IN (SELECT entry_id FROM entry_vecs)"), [])
        self.assertEqual(sorted((t, j["project_id"]) for t, j in self.index_jobs()), self.keys())
        self.assertEqual({j["status"] for _, j in self.index_jobs()}, {"done"})

    def test_S6B10_A_mode_capture(self):
        self.catch_up(False)

    def test_S6B10_A_mode_live(self):
        self.catch_up(True)

    def left_alone(self, kind, **cols):
        self.fixture()
        self.seed_job(1, kind, self.pids[0], **cols)
        self.nightly()
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"]), ("queued", 0))

    def test_S6B10_B_scan_job_stays_queued(self):
        self.left_alone("scan", sid=SIDS[0], trigger='["pre_compact"]')

    def test_S6B10_B_guard_line_job_stays_queued(self):
        self.left_alone("guard_line", trigger='["guard_block"]')

    def test_S6B10_F_distill_job_stays_queued(self):
        self.left_alone("distill", sid=SIDS[0], trigger='["nightly"]')

    def test_S6B10_C_skipped_parts(self):
        self.fixture()
        self.nightly()
        parts = [e.get("part") for e in self.events("nightly_part_skipped")]
        self.assertGreaterEqual(len(parts), 6)
        self.assertNotIn("index_catch_up", parts)

    def test_S6B10_D_limit_and_claim_order(self):
        roots = [self.session(sid, words, name) for sid, name, words in zip(SIDS, NAMES, WORDS)]
        pids = [self.project_id(sid) for sid in SIDS]
        for n, (root, sid) in enumerate(zip(roots, SIDS)):
            db = self.make_index(root)
            self.index_file(db, self.paths[sid], sid, off=900, size=900, mtime=1)
            self.index_msg(db, 1, self.paths[sid], 1, "user", WORDS[n])
        self.execute(self.common_db(), "DELETE FROM jobs")
        self.seed_job(1, "index_meaning", pids[0], not_before="2026-12-02T09:00:00Z", created_at=ms(20))
        self.seed_job(2, "index_meaning", pids[1], created_at=ms(10))
        stub = self.stub(delay=1.2)
        self.nightly(PA_NIGHTLY_INDEX_LIMIT_S="1")
        self.assertEqual((self.job(1)["status"], self.job(2)["status"], self.job(2)["attempts"]),
                         ("done", "queued", 0))
        self.assertEqual(len(stub.requests), 1)
        self.assertEqual(sorted(j["id"] for _, j in self.index_jobs()), [job_id(1), job_id(2)])

    def test_S6B10_E_service_off_jobs(self):
        self.fixture()
        self.embed.close()
        self.nightly()
        for root in self.two:
            self.assertEqual([r["n"] for r in self.msgs(root)], [0, 0])
        got = sorted((t, j["status"], j["result"]) for t, j in self.index_jobs())
        want = sorted([("index_words", "done", None)] * 2 + [("index_meaning", "failed", "embed_unreachable")] * 2
                      + [("embed_entries", "failed", "embed_unreachable")] * 3)
        self.assertEqual([g[:2] for g in got], [w[:2] for w in want])
        self.assertEqual([g[2] for g in got if g[1] == "failed"], ["embed_unreachable"] * 5)

    def test_S6B10_E_service_off_word_index(self):
        self.fixture()
        self.embed.close()
        for db in self.stores:
            self.drop_fts(db)
        self.nightly()
        for db in self.stores:
            self.assertEqual(self.fts_size(db), self.entry_count(db))

    def test_S6B10_F_run_without_no_backup(self):
        # R-pa-139, R-pa-140: with no flag it runs its steps and makes one backup set
        code, out, _ = self.pa("nightly", now=NIGHT)
        self.assertEqual((code, out), (0, ""))
        self.assertEqual(os.listdir(os.path.join(self.home, "backups")),
                         [re.sub(r"[-:]|\.\d+", "", NIGHT)])

    def test_S6B10_F_one_job_line_for_each_job_and_no_drain_line(self):
        self.fixture()
        self.nightly()
        ids = sorted(j["id"] for _, j in self.index_jobs())
        self.assertEqual(len(ids), 7)
        self.assertEqual(sorted(e.get("job_id") for e in self.events("job") if e.get("job_id") in ids), ids)
        self.assertEqual(self.events("job_drain"), [])


class Loop(Base):
    def test_S6B10_G_new_jobs_are_never_queued(self):
        self.fixture()
        self.embed.delay = 0.3
        with self.watch_queued() as watch:
            self.nightly()
        self.assertGreater(watch.reads, 10)
        self.assertEqual(watch.seen, set())
        self.assertEqual([(j["status"], j["attempts"], j["trigger"], j["sid"]) for _, j in self.index_jobs()],
                         [("done", 1, '["nightly"]', None)] * 7)

    def test_S6B10_G_order_of_the_new_jobs(self):
        self.fixture()
        self.nightly()
        of = {j["id"]: (j["project_id"], t) for t, j in self.index_jobs()}
        got = [of[e["job_id"]] for e in self.events("job") if e.get("job_id") in of]
        want = [(1, "embed_entries")] + [(p, t) for p in sorted(self.pids) for t in TYPES]
        self.assertEqual(got, want)

    def test_S6B10_G_job_queued_during_the_loop_runs_next(self):
        self.fixture()
        later = sorted(self.pids)[1]
        # The stub counts from its start, and the saves of the fixture already sent requests.
        first = len(self.embed.requests) + 1

        def queue_one(number, body):
            if number == first:
                self.seed_job(1, "index_words", later)
        self.embed.hook = queue_one
        self.nightly()
        ids = {j["id"] for _, j in self.index_jobs()}
        got = [e["job_id"] for e in self.events("job") if e.get("job_id") in ids]
        self.assertEqual(got[1:2], [job_id(1)])

    def jobs_of_key(self, kind):
        return [j for j in self.jobs(kind, self.pids[0])]

    def test_S6B10_G_waiting_job_runs_and_keeps_its_trigger(self):
        self.fixture()
        self.seed_job(1, "index_words", self.pids[0])
        self.nightly()
        self.assertEqual((self.job(1)["status"], self.job(1)["trigger"]), ("done", '["test"]'))

    def test_S6B10_G_key_gets_a_new_job_after_a_waiting_one(self):
        self.fixture()
        self.seed_job(1, "index_words", self.pids[0])
        self.nightly()
        self.assertEqual(sorted(j["trigger"] for j in self.jobs_of_key("index_words")),
                         ['["nightly"]', '["test"]'])

    def test_S6B10_G_queued_job_not_claimable_blocks_a_new_job(self):
        self.fixture()
        self.seed_job(1, "embed_entries", self.pids[0], not_before="2026-12-10T00:00:00Z")
        self.nightly()
        self.assertEqual([(j["id"], j["status"]) for j in self.jobs_of_key("embed_entries")],
                         [(job_id(1), "queued")])

    def test_S6B10_G_running_job_with_live_lease_blocks_a_new_job(self):
        self.fixture()
        self.seed_job(1, "embed_entries", self.pids[0], status="running", attempts=1, pid=1,
                      lease_until="2026-12-03T06:00:00Z", started_at=at(0, "2026-12-03T03"))
        self.nightly()
        self.assertEqual([(j["id"], j["status"]) for j in self.jobs_of_key("embed_entries")],
                         [(job_id(1), "running")])
