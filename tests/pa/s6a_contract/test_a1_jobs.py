import json
import os
import unittest

from s6a_helper import INDEX_TABLES, NOW, HiddenCase, at, job_id, mode, stamp

LIVE = "2026-12-02T11:00:00.000Z"
DEAD = "2026-12-02T09:00:00.000Z"
COLUMNS = {"files": ["path", "sid", "chain", "agent", "off", "size", "mtime", "meaning_off"],
           "msgs": ["id", "path", "line", "uuid", "ts", "role", "text"],
           "chunks": ["msg_id", "chunk", "vec"], "meta": ["k", "v"]}


class Step1(HiddenCase):
    def setUp(self):
        super().setUp()
        self.p = self.project("lossless-handoff", "LH")

    def state(self, n):
        job = self.job(n)
        return job["status"], job["attempts"]

    def in_window(self, text):
        self.assertIsNotNone(text)
        self.assertTrue(0 <= (stamp(text) - stamp(NOW)).total_seconds() <= 300)

    def done_one(self):
        self.queue(self.p, 1)
        self.drain()

    # S6A1-A
    def test_S6A1_A_queued_job_ends_done_with_its_fields(self):
        self.done_one()
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["result"]), ("done", 1, None))
        self.assertIsNotNone(job["pid"])
        self.in_window(job["started_at"])
        self.in_window(job["ended_at"])

    def test_S6A1_A_one_job_log_line(self):
        self.done_one()
        lines = [e for e in self.events("job") if e.get("job_id") == job_id(1)]
        self.assertEqual([(e.get("type"), e.get("status")) for e in lines], [("index_words", "done")])

    def test_S6A1_A_one_job_drain_line(self):
        self.done_one()
        self.assertEqual(len(self.events("job_drain")), 1)

    def test_S6A1_A_later_not_before_is_not_claimed(self):
        self.queue(self.p, 1, not_before=LIVE)
        self.drain()
        self.assertEqual(self.state(1), ("queued", 0))

    # S6A1-B
    def test_S6A1_B_running_job_blocks_its_own_project(self):
        self.queue(self.p, 1, status="running", attempts=1, pid=1, started_at=at(0), lease_until=LIVE)
        self.queue(self.p, 2)
        before = self.job(1)
        self.drain()
        self.assertEqual(self.state(2), ("queued", 0))
        self.assertEqual(self.job(1), before)

    def test_S6A1_B_running_job_does_not_block_another_project(self):
        other = self.project("capsule-corp", "CC")
        self.queue(self.p, 1, status="running", attempts=1, pid=1, started_at=at(0), lease_until=LIVE)
        self.queue(other, 3)
        self.drain()
        self.assertEqual(self.state(3), ("done", 1))

    # S6A1-C
    def never(self, project_id):
        self.queue(None, 1, project_id=project_id)
        self.queue(self.p, 2)
        before = self.job(1)
        self.drain()
        self.assertEqual(self.job(2)["status"], "done")
        self.assertEqual(self.job(1), before)

    def test_S6A1_C_null_project_is_never_claimed(self):
        self.never(None)

    def test_S6A1_C_project_one_is_never_claimed(self):
        self.never(1)

    def test_S6A1_C_unknown_project_is_never_claimed(self):
        self.never(987)

    def test_S6A1_C_expired_row_goes_back_and_is_not_claimed(self):
        self.queue(None, 1, status="running", attempts=1, pid=1, started_at=DEAD, lease_until=DEAD)
        self.drain()
        self.assertEqual(self.state(1), ("queued", 1))

    # S6A1-D
    def held(self):
        self.queue(self.p, 1)
        with self.held_lock(self.p):
            self.drain()

    def test_S6A1_D_held_lock_sends_the_job_back_uncounted(self):
        self.held()
        self.assertEqual(self.state(1), ("queued", 0))
        wait = (stamp(self.job(1)["not_before"]) - stamp(NOW)).total_seconds()
        self.assertTrue(30 <= wait <= 330)

    def test_S6A1_D_held_lock_logs_no_job_line(self):
        self.held()
        self.assertEqual([e for e in self.events("job") if e.get("job_id") == job_id(1)], [])

    def test_S6A1_D_held_lock_makes_no_index_file(self):
        self.held()
        self.assertFalse(os.path.exists(self.index_db(self.p)))

    def test_S6A1_D_held_lock_leaves_other_project_to_run(self):
        other = self.project("capsule-corp", "CC")
        self.queue(other, 2)
        self.held()
        self.assertEqual(self.job(2)["status"], "done")

    def test_S6A1_D_job_runs_after_lock_is_free(self):
        self.held()
        self.drain(now="2026-12-02T10:06:00Z")
        self.assertEqual(self.state(1), ("done", 1))

    def test_S6A1_D_missing_lock_file_is_made_0600_and_kept(self):
        self.done_one()
        self.assertTrue(os.path.isfile(self.lock_path(self.p)))
        self.assertEqual(mode(self.lock_path(self.p)), 0o600)

    # S6A1-E
    def expired(self, n, attempts=1, trigger='["pre_compact"]'):
        self.queue(self.p, n, status="running", attempts=attempts, pid=1, started_at=DEAD, lease_until=DEAD,
                   trigger=trigger)

    def test_S6A1_E_expired_row_merges_into_waiting_job(self):
        self.expired(1)
        self.queue(self.p, 2)
        self.drain()
        old = self.job(1)
        self.assertEqual((old["status"], old["result"]), ("dropped", "merged:" + job_id(2)))
        self.assertIsNotNone(old["ended_at"])

    def test_S6A1_E_waiting_job_takes_new_trigger_names_and_runs(self):
        self.expired(1, trigger='["nightly","pre_compact"]')
        self.queue(self.p, 2, trigger='["session_end","nightly"]')
        self.drain()
        self.assertEqual(self.state(2), ("done", 1))
        self.assertEqual(json.loads(self.job(2)["trigger"]), ["session_end", "nightly", "pre_compact"])

    def test_S6A1_E_expired_row_alone_runs_again(self):
        self.expired(1)
        self.drain()
        self.assertEqual(self.state(1), ("done", 2))

    def test_S6A1_E_third_attempt_ends_failed(self):
        self.expired(1, attempts=3)
        self.drain()
        self.assertEqual(self.job(1)["status"], "failed")

    def test_S6A1_E_queued_job_of_other_project_is_no_merge_target(self):
        other = self.project("capsule-corp", "CC")
        self.expired(1)
        self.queue(other, 2)
        self.drain()
        self.assertEqual(self.state(1), ("done", 2))

    # S6A1-F
    def test_S6A1_F_folder_and_file_modes(self):
        self.done_one()
        self.assertTrue(os.path.isfile(self.index_db(self.p)))
        self.assertEqual(mode(self.recall_dir()), 0o700)
        names = os.listdir(self.recall_dir())
        self.assertIn(self.p["key"] + ".lock", names)
        for name in names:
            self.assertEqual(mode(os.path.join(self.recall_dir(), name)), 0o600)

    def test_S6A1_F_tables_and_columns(self):
        self.done_one()
        for table in INDEX_TABLES:
            self.assertTrue(self.iq(self.p, "SELECT name FROM sqlite_master WHERE name = ?", (table,)))
        for table, names in COLUMNS.items():
            self.assertEqual([r["name"] for r in self.iq(self.p, "PRAGMA table_info(%s)" % table)], names)

    def test_S6A1_F_fts5_content_and_tokenizer(self):
        self.done_one()
        sql = self.iq(self.p, "SELECT sql FROM sqlite_master WHERE name = 'msgs_fts'")[0]["sql"]
        for part in ("fts5", "content='msgs'", "unicode61 remove_diacritics 2"):
            self.assertIn(part, sql)

    def test_S6A1_F_schema_version_row(self):
        self.done_one()
        self.assertEqual(self.iq(self.p, "SELECT v FROM meta WHERE k = 'schema_version'"), [{"v": "1"}])

    def test_S6A1_F_journal_mode_wal(self):
        self.done_one()
        self.assertEqual(self.iq(self.p, "PRAGMA journal_mode"), [{"journal_mode": "wal"}])

    def test_S6A1_F_second_job_keeps_the_file(self):
        self.done_one()
        def shape():
            return (self.iq(self.p, "SELECT * FROM meta ORDER BY k"),
                    self.iq(self.p, "SELECT name, sql FROM sqlite_master ORDER BY name"))
        before = shape()
        self.queue(self.p, 2)
        self.drain(now="2026-12-02T10:30:00Z")
        self.assertEqual(self.job(2)["status"], "done")
        self.assertEqual(shape(), before)

    # S6A1-G
    def test_S6A1_G_export_job_is_not_claimed(self):
        self.queue(self.p, 1, type="export")
        self.drain()
        self.assertEqual(self.state(1), ("queued", 0))


if __name__ == "__main__":
    unittest.main()
