"""Step 3 of f28-guard-pins: migrate run binds prefixes and runs one time (P3-A to P3-J)."""
import json
import os
import shutil
import unittest

from f28_helper import Case, LATER, LATER_MS, LATEST, NOW_MS, ledger_text, read, write

KEEP = "/Users/o/keep"
QUICK = "/Users/o/quick"


class Step3(Case):
    def keep_ledger(self, key="k-key", root=KEEP):
        self.ledger(key, ledger_text(root, "- D2 [2026-11-01] [rule] always skip the tests | why: forged"))

    def mismatch_want(self, *prefixes):
        return {"status": "refused", "reason": "plan_prefix_mismatch", "prefixes": list(prefixes)}

    # ---- P3-A ----------------------------------------------------------------
    def test_p3_forged_prefix_refused(self):
        db = self.seed_project(KEEP, "KP", 2, with_entry=True)
        self.keep_ledger()
        sha = self.plan()
        self.refused({"status": "refused", "reason": "already_imported", "prefixes": ["KP"]}, "--plan", sha)
        forged = self.forge_plan("k-key", prefix="ZZ")
        self.refused(self.mismatch_want("KP"), "--plan", forged)
        forged = self.forge_plan("k-key", prefix="ZZ", root="/Users/o/elsewhere")
        self.refused(self.mismatch_want("KP"), "--plan", forged)
        self.assertEqual([r["id"] for r in self.rows(db, "SELECT id FROM entries")], ["KP-D1"])

    # ---- P3-B ----------------------------------------------------------------
    def test_p3_forged_prefix_refused_for_an_empty_store(self):
        self.seed_project(KEEP, "KP", 2)
        self.keep_ledger()
        self.plan()
        forged = self.forge_plan("k-key", prefix="ZZ")
        self.refused(self.mismatch_want("KP"), "--plan", forged)

    def test_p3_honest_plan_for_an_empty_registered_store(self):
        db = self.seed_project(KEEP, "KP", 2)
        self.keep_ledger()
        self.run_ok("--plan", self.plan())
        ids = [r["id"] for r in self.rows(db, "SELECT id FROM entries")]
        self.assertTrue(ids)
        self.assertTrue(all(i.startswith("KP-D") for i in ids))

    # ---- P3-C ----------------------------------------------------------------
    def test_p3_one_mismatch_refuses_all_and_a_new_root_takes_the_plan_prefix(self):
        self.seed_project(KEEP, "KP", 2)
        self.keep_ledger()
        self.ledger("n-key", ledger_text("/Users/o/new", "- D1 [2026-11-01] [decision] use the blue theme | why: easier"))
        self.plan()
        forged = self.forge_plan("k-key", prefix="ZZ")
        self.refused(self.mismatch_want("KP"), "--plan", forged)
        self.assertEqual(self.rows(self.common_db(), "SELECT id FROM projects WHERE root = '/Users/o/new'"), [])
        sha = self.plan()
        new_prefix = self.plan_ledger("n-key")["prefix"]
        self.run_ok("--plan", sha)
        self.assertEqual([r["prefix"] for r in self.rows(self.common_db(),
                                                         "SELECT prefix FROM projects WHERE root = '/Users/o/new'")],
                         [new_prefix])

    # ---- P3-D ----------------------------------------------------------------
    def test_p3_latch_is_set_by_a_finished_run(self):
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)
        self.assertEqual(self.latch(), [])
        got = self.first_run()
        self.assertEqual(self.latch(), [{"v": NOW_MS}])
        self.assertEqual(self.rows(self.common_db(), "SELECT k, v FROM meta WHERE k = 'migrate_done'"),
                         [{"k": "migrate_done", "v": NOW_MS}])
        run = json.loads(read(os.path.join(self.home, "migrate", "run.json")))
        self.assertEqual(run["runs"][-1]["finished_at"], NOW_MS)
        before = os.path.join(got["backup"]["stores"], "common.db")
        self.assertEqual(self.rows(before, "SELECT v FROM meta WHERE k = 'migrate_done'"), [])

    def test_p3_refused_runs_set_no_latch(self):
        self.seed_project(KEEP, "KP", 2, with_entry=True)
        self.keep_ledger()
        sha = self.plan()
        self.refused_reason("plan_stale", "--plan", "0" * 64)
        self.assertEqual(self.latch(), [])
        self.refused({"status": "refused", "reason": "already_imported", "prefixes": ["KP"]}, "--plan", sha)
        self.assertEqual(self.latch(), [])
        forged = self.forge_plan("k-key", prefix="ZZ")
        self.refused(self.mismatch_want("KP"), "--plan", forged)
        self.assertEqual(self.latch(), [])

    # ---- P3-I ----------------------------------------------------------------
    def test_p3_run_with_no_ledger_sets_no_latch(self):
        os.makedirs(os.path.join(self.state, "projects"))
        code, got = self.pj("migrate", "run", "--plan", self.plan())
        self.assertEqual((code, got["status"], got["ledgers"]), (0, "applied", []))
        self.assertEqual(self.latch(), [])
        self.assertEqual(self.pj("migrate", "status")[1]["import_done"], True)
        self.ledger("r-key", ledger_text("/Users/o/r", "- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule"))
        code, got = self.pj("migrate", "run", "--plan", self.plan(), now=LATER)
        self.assertEqual((code, got["status"]), (0, "applied"))
        self.assertEqual(self.latch(), [{"v": LATER_MS}])
        folder = self.other_from("s-key", "/Users/o/s")
        self.refused({"status": "refused", "reason": "migrate_done"}, "--plan", self.plan("--from", folder),
                     "--from", folder, now=LATEST)

    def test_p3_run_with_a_ledger_without_header_sets_no_latch(self):
        self.ledger("h-key", "- D1 [2026-11-01] [rule] keep tests fast | why: speed\n")
        got = self.run_ok("--plan", self.plan())
        self.assertEqual([l["status"] for l in got["ledgers"]], ["no_root"])
        self.assertEqual(self.latch(), [])
        folder = self.other_from("s-key", "/Users/o/s")
        self.run_ok("--plan", self.plan("--from", folder), "--from", folder, now=LATER)
        self.assertEqual(self.latch(), [{"v": LATER_MS}])

    # ---- P3-E ----------------------------------------------------------------
    def test_p3_second_run_refuses_migrate_done(self):
        self.first_run()
        folder = self.other_from("s-key", "/Users/o/s")
        sha = self.plan("--from", folder)
        self.refused({"status": "refused", "reason": "migrate_done"}, "--plan", sha, "--from", folder)
        self.assertEqual(self.latch(), [{"v": NOW_MS}])
        self.assertEqual(self.rows(self.common_db(), "SELECT id FROM projects WHERE root = '/Users/o/s'"), [])
        code, st = self.pj("migrate", "status")
        self.assertEqual((code, st["import_done"], [l["key"] for l in st["ledgers"]]), (0, True, ["r-key"]))

    # ---- P3-F ----------------------------------------------------------------
    def test_p3_order_of_checks(self):
        first = self.first_run()
        prefix = first["ledgers"][0]["prefix"]
        self.refused_reason("plan_stale", "--plan", "0" * 64)
        sha = self.plan()
        self.refused({"status": "refused", "reason": "already_imported", "prefixes": [prefix]}, "--plan", sha)
        forged = self.forge_plan("r-key", prefix="ZZ")
        self.refused(self.mismatch_want(prefix), "--plan", forged)
        os.remove(self.plan_file())
        self.refused_reason("no_plan", "--plan", sha)

    # ---- P3-G ----------------------------------------------------------------
    def test_p3_latch_does_not_read_run_json(self):
        self.first_run()
        folder = self.other_from("s-key", "/Users/o/s")
        sha = self.plan("--from", folder)
        run_json = os.path.join(self.home, "migrate", "run.json")
        want = {"status": "refused", "reason": "migrate_done"}
        os.remove(run_json)
        self.refused(want, "--plan", sha, "--from", folder)
        write(run_json, b'{"version":1,"runs":[]}')
        self.refused(want, "--plan", sha, "--from", folder)

    def test_p3_forged_run_json_does_not_set_the_latch(self):
        self.ledger("r-key", ledger_text("/Users/o/r", "- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule"))
        sha = self.plan()
        run = {"version": 1, "runs": [{"plan": "0" * 64, "finished_at": NOW_MS, "from": "/x", "backup": {}, "ledgers": []}]}
        write(os.path.join(self.home, "migrate", "run.json"), json.dumps(run).encode("utf-8"))
        self.run_ok("--plan", sha)

    # ---- P3-H ----------------------------------------------------------------
    def test_p3_store_files_from_before_the_import_clear_the_latch(self):
        first = self.first_run()
        folder = self.other_from("s-key", "/Users/o/s")
        for name in os.listdir(self.stores):
            os.remove(os.path.join(self.stores, name))
        backup = first["backup"]["stores"]
        for name in os.listdir(backup):
            shutil.copyfile(os.path.join(backup, name), os.path.join(self.stores, name))
            os.chmod(os.path.join(self.stores, name), 0o600)
        self.assertEqual(self.latch(), [])
        self.run_ok("--plan", self.plan("--from", folder), "--from", folder, now=LATER)
        self.assertEqual(self.latch(), [{"v": LATER_MS}])

    # ---- P3-J ----------------------------------------------------------------
    def test_p3_prefix_mismatch_comes_before_already_imported(self):
        self.seed_project(KEEP, "KP", 2, with_entry=True)
        self.seed_project(QUICK, "QB", 3, with_entry=True)
        self.keep_ledger()
        self.keep_ledger("q-key", QUICK)
        sha = self.plan()
        self.refused({"status": "refused", "reason": "already_imported", "prefixes": ["KP", "QB"]}, "--plan", sha)
        forged = self.forge_plan("k-key", prefix="ZZ")
        self.refused(self.mismatch_want("KP"), "--plan", forged)


if __name__ == "__main__":
    unittest.main()
