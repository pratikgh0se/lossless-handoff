"""Step 8: the job embed_entries."""
import os
import sqlite3
import time

from s6b_helper import (KEEP, MODEL, REMOTE, SID, S6BCase, at, axis, blob, dot, job_id, made_up_key, reasons,
                        text_vec, unblob, when)

WHY = "seeded for the test"
SAVED = "Rotate the staging certificate each quarter"
OTHER = "Archive the billing exports after ninety days"


class Base(S6BCase):
    def setUp(self):
        super().setUp()
        self.root = self.session()
        self.pid = self.project_id()
        self.db = self.project_db(self.root)

    def store(self):
        # The project store file with one entry that has its vector; no job is left.
        self.embed = self.stub()
        return self.task(self.root, SAVED)["id"]

    def seed(self, num, text=OTHER, **cols):
        self.seed_entry(self.db, "LH-D%d" % num, self.pid, num, text, WHY, **cols)
        return "LH-D%d" % num

    def run_job(self, project=None, n=1, **env):
        self.seed_job(n, "embed_entries", self.pid if project is None else project)
        self.drain(**env)
        return self.job(n)

    def vec_ids(self, db=None):
        return sorted(r["entry_id"] for r in self.rows(db or self.db, "SELECT entry_id FROM entry_vecs"))


class WordIndex(Base):
    def prepare(self):
        self.saved = self.store()
        self.seed(11)
        self.set_entry(self.db, self.saved, text="Renew the production licence each spring")

    def check(self):
        self.assertEqual(self.fts_size(self.db), self.entry_count(self.db))
        self.assertEqual(self.fts_ids(self.db, "billing"), ["LH-D11"])
        self.assertEqual(self.fts_ids(self.db, "licence"), [self.saved])
        self.assertEqual(self.fts_ids(self.db, "certificate"), [])

    def test_S6B8_A_rebuild_with_service_on(self):
        self.prepare()
        self.assertEqual(self.run_job()["status"], "done")
        self.check()

    def test_S6B8_A_rebuild_with_service_off(self):
        self.prepare()
        self.embed.close()
        self.assertEqual(self.run_job()["status"], "failed")
        self.check()

    def test_S6B8_A_rebuild_with_meaning_search_false(self):
        self.config(meaning_search=False)
        self.prepare()
        self.assertEqual(self.run_job()["status"], "done")
        self.check()

    def test_S6B8_A_rebuild_with_nothing_to_embed(self):
        self.prepare()
        self.seed_vec(self.db, "LH-D11", axis(1))
        self.assertEqual(self.run_job()["status"], "done")
        self.check()

    def test_S6B8_A_missing_table_is_made(self):
        self.prepare()
        self.drop_fts(self.db)
        self.run_job()
        self.check()


class Vectors(Base):
    def test_S6B8_B_active_and_proposed_get_a_vector(self):
        saved = self.store()
        ids = [self.seed(11), self.seed(12, "Review the onboarding list", status="proposed"),
               self.seed(13, "Count the vault ledgers", status="proposed", hold=1)]
        job = self.run_job()
        self.assertEqual((job["status"], job["attempts"]), ("done", 1))
        self.assertEqual(self.vec_ids(), sorted(ids + [saved]))
        row = self.rows(self.db, "SELECT model, vec FROM entry_vecs WHERE entry_id = 'LH-D11'")[0]
        self.assertEqual((row["model"], len(row["vec"])), (MODEL, 4096))
        self.assertAlmostEqual(dot(unblob(row["vec"]), text_vec(OTHER + "\n" + WHY)) / 3.0, 1.0, delta=0.001)

    def test_S6B8_B_archived_and_rejected_get_none(self):
        saved = self.store()
        self.seed(11, status="archived")
        self.seed(12, "Review the onboarding list", status="rejected")
        self.assertEqual(self.run_job()["status"], "done")
        self.assertEqual(self.vec_ids(), [saved])

    def test_S6B8_B_row_of_another_model_stays(self):
        self.store()
        self.seed(11)
        self.seed_vec(self.db, "LH-D11", axis(1), model="old-model")
        self.run_job()
        self.assertEqual(self.rows(self.db, "SELECT model, vec FROM entry_vecs WHERE entry_id = 'LH-D11'"),
                         [{"model": "old-model", "vec": blob(axis(1))}])

    def test_S6B8_B_input_is_masked(self):
        self.store()
        key = made_up_key()
        self.seed(11, "the key is " + key)
        sent = len(self.embed.inputs())
        self.run_job()
        self.assertEqual(self.embed.inputs()[sent:], ["the key is [REDACTED:github]\n" + WHY])

    def test_S6B8_C_40_entries_in_num_order(self):
        self.store()
        for num in reversed(range(100, 140)):
            self.seed(num, "made-up entry %d" % num)
        sent = len(self.embed.requests)
        self.run_job()
        bodies = self.embed.bodies()[sent:]
        self.assertTrue(len(bodies) >= 2 and all(1 <= len(b["input"]) <= 32 for b in bodies))
        self.assertTrue(all((b["model"], b["keep_alive"]) == (MODEL, KEEP) for b in bodies))
        self.assertEqual([t for b in bodies for t in b["input"]],
                         ["made-up entry %d\n%s" % (n, WHY) for n in range(100, 140)])

    def test_S6B8_C_no_entry_no_request(self):
        self.store()
        sent = len(self.embed.requests)
        self.assertEqual((self.run_job()["status"], len(self.embed.requests)), ("done", sent))

    def test_S6B8_B_project_1_works_on_the_common_file(self):
        self.stub()
        self.seed_entry(self.common_db(), "ALL-D31", 1, 31, "Ask before a force push", WHY)
        self.assertEqual(self.run_job(project=1)["status"], "done")
        self.assertEqual(self.vec_ids(self.common_db()), ["ALL-D31"])

    def test_S6B8_B_job_with_null_project_is_not_claimed(self):
        self.stub()
        self.seed_job(1, "embed_entries", None)
        self.drain()
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"]), ("queued", 0))

    def test_S6B8_B_job_with_unknown_project_is_not_claimed(self):
        self.stub()
        job = self.run_job(project=999)
        self.assertEqual((job["status"], job["attempts"]), ("queued", 0))

    def test_S6B8_B_project_with_no_store_file(self):
        self.stub()
        self.assertFalse(os.path.exists(self.db))
        self.assertEqual(self.run_job()["status"], "done")
        self.assertFalse(os.path.exists(self.db))


class Expired(Base):
    def test_S6B8_G_expired_running_row_is_claimed_again(self):
        self.store()
        self.seed_job(1, "embed_entries", self.pid, status="running", attempts=1, pid=1,
                      lease_until=at(0, "2026-12-02T09"), started_at=at(0, "2026-12-02T09"))
        self.drain()
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"]), ("done", 2))


class Failed(Base):
    def prepare(self):
        self.saved = self.store()
        self.seed(11)

    def failed(self, reason, **env):
        job = self.run_job(**env)
        self.assertEqual((job["status"], job["result"], job["attempts"]), ("failed", reason, 1))
        self.assertEqual([(e.get("job_id"), e.get("reason")) for e in self.events("embed_fail")],
                         [(job_id(1), reason)])

    def test_S6B8_D_service_off(self):
        self.prepare()
        self.embed.close()
        self.failed("embed_unreachable")

    def test_S6B8_D_status_500(self):
        self.prepare()
        self.embed.status = 500
        self.failed("embed_bad_answer")

    def test_S6B8_D_timeout(self):
        self.prepare()
        self.embed.delay = 1.5
        self.failed("embed_timeout", PA_EMBED_TIMEOUT_S="1")

    def test_S6B8_D_bad_answer(self):
        self.prepare()
        self.embed.answer = lambda body: (200, b"this is not json")
        self.failed("embed_bad_answer")

    def test_S6B8_D_address_not_loopback(self):
        self.prepare()
        sent = len(self.embed.requests)
        self.failed("embed_remote_refused", PA_EMBED_URL=REMOTE, **self.proxy_env(self.embed))
        self.assertEqual(len(self.embed.requests), sent)

    def test_S6B8_D_committed_batch_stays(self):
        saved = self.store()
        for num in range(100, 140):
            self.seed(num, "made-up entry %d" % num)
        sent = len(self.embed.requests)
        self.embed.answer = lambda body: (500, b"{}") if len(self.embed.requests) >= sent + 2 else None
        self.assertEqual(self.run_job()["status"], "failed")
        first = self.embed.bodies()[sent]["input"]
        self.assertEqual(len(self.vec_ids()), 1 + len(first))

    def test_S6B8_D_nothing_to_embed_with_service_off(self):
        self.store()
        self.embed.close()
        self.assertEqual(self.run_job()["status"], "done")


class SaveQueues(Base):
    def queued(self):
        return self.jobs("embed_entries")

    def one_job(self, project):
        self.assertEqual([(j["sid"], j["project_id"], j["trigger"], j["status"], j["attempts"])
                          for j in self.queued()], [(None, project, '["save"]', "queued", 0)])

    def queues(self, **env):
        res = self.task(self.root, SAVED, **env)
        self.assertEqual(res["verifier"]["meaning"], "off")
        self.one_job(self.pid)

    def test_S6B8_E_save_with_service_off(self):
        self.queues()

    def test_S6B8_E_save_with_address_not_loopback(self):
        stub = self.stub()
        self.queues(PA_EMBED_URL=REMOTE, **self.proxy_env(stub))

    def test_S6B8_E_save_with_status_500(self):
        self.stub(status=500)
        self.queues()

    def test_S6B8_E_save_with_timeout(self):
        self.stub(delay=1.5)
        self.queues(PA_EMBED_TIMEOUT_S="1")

    def test_S6B8_E_scope_all_save(self):
        words = "always ask before a force push to the main branch"
        self.say(SID, self.root, words, now=at(10))
        self.save(self.root, "--scope", "all", "--kind", "rule", "--text", words.capitalize(), "--why", "asked",
                  "--quote", words, now=at(20))
        self.one_job(1)

    def test_S6B8_E_second_save_adds_no_job(self):
        self.task(self.root, SAVED)
        first = self.queued()
        self.assertEqual(len(first), 1)
        self.task(self.root, OTHER, now=at(30))
        self.assertEqual(self.queued(), first)

    def test_S6B8_E_save_with_service_on(self):
        self.stub()
        self.task(self.root, SAVED)
        self.assertEqual(self.queued(), [])

    def test_S6B8_E_save_with_meaning_search_false(self):
        self.config(meaning_search=False)
        self.task(self.root, SAVED)
        self.assertEqual(self.queued(), [])

    def test_S6B8_E_save_that_stores_nothing(self):
        stub = self.stub()
        self.task(self.root, SAVED)
        stub.close()
        self.task(self.root, SAVED, now=at(30))
        self.assertEqual((self.entry_count(self.db), self.queued()), (1, []))

    def test_S6B8_E_save_starts_no_drain(self):
        self.task(self.root, SAVED, PA_NO_SPAWN=None)
        time.sleep(1.0)
        self.assertEqual([j["status"] for j in self.queued()], ["queued"])
        self.assertEqual(self.events("job_drain"), [])

    def test_S6B8_E_later_drain_gives_the_vector(self):
        saved = self.task(self.root, SAVED)["id"]
        self.stub()
        self.drain()
        self.assertEqual(self.vec_ids(), [saved])


class OtherFiles(Base):
    def test_S6B8_F_other_files_do_not_change(self):
        self.store()
        other = self.session("sess-other-0002", "please count the vault ledgers", "harbour-tools")
        self.task(other, "Count the vault ledgers", sid="sess-other-0002")
        other_db = self.project_db(other)
        self.seed(11)
        self.seed_entry(other_db, "XX-D11", self.project_id("sess-other-0002"), 11, OTHER, WHY)
        self.seed_entry(self.common_db(), "ALL-D31", 1, 31, "Ask before a force push", WHY)
        self.seed_job(1, "embed_entries", self.pid)

        def snapshot():
            common = self.dump(self.common_db())
            common["jobs"] = [r for r in common["jobs"] if r["id"] != job_id(1)]
            return common, self.dump(other_db)

        before = snapshot()
        self.drain()
        self.assertEqual(self.job(1)["status"], "done")
        self.assertEqual(snapshot(), before)


class Busy(Base):
    def blocked(self):
        self.store()
        self.seed(11)
        self.seed_job(1, "embed_entries", self.pid)
        self.sent = len(self.embed.requests)
        lock = self.busy(self.db)
        try:
            start = time.monotonic()
            self.drain()
            return time.monotonic() - start
        finally:
            lock.execute("ROLLBACK")

    def test_S6B8_I_busy_store_file_puts_the_job_back(self):
        took = self.blocked()
        job = self.job(1)
        self.assertLess(took, 5.0)
        self.assertEqual((job["status"], job["attempts"]), ("queued", 0))
        self.assertTrue(30 <= (when(job["not_before"]) - when(at(120))).total_seconds() <= 330)
        self.assertEqual(len(self.embed.requests), self.sent)
        self.assertEqual([e for e in self.events("job") + self.events("embed_fail") if e.get("job_id") == job_id(1)],
                         [])

    def test_S6B8_I_job_runs_after_the_lock_is_free(self):
        self.blocked()
        self.drain(now=at(720))
        self.assertEqual(self.job(1)["status"], "done")
        self.assertIn("LH-D11", self.vec_ids())

    def untouched(self):
        with open(self.db, "rb") as f:
            before = f.read()
        stub = self.stub()
        job = self.run_job()
        self.assertEqual((job["status"], job["attempts"], stub.requests), ("done", 1, []))
        with open(self.db, "rb") as f:
            self.assertEqual(f.read(), before)
        self.assertEqual([s for s in ("-wal", "-shm") if os.path.exists(self.db + s)], [])

    def test_S6B8_I_store_file_of_0_bytes(self):
        os.makedirs(os.path.dirname(self.db), exist_ok=True)
        with open(self.db, "xb"):
            pass
        self.untouched()

    def test_S6B8_I_store_file_with_no_entries_table(self):
        os.makedirs(os.path.dirname(self.db), exist_ok=True)
        con = sqlite3.connect(self.db)
        con.execute("CREATE TABLE other (x)")
        con.commit()
        con.close()
        self.untouched()
