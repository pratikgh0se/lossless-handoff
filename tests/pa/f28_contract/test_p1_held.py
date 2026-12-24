"""Step 1 of f28-guard-pins: imported rules and decisions are held as proposed (P1-A to P1-D)."""
import os
import re
import unittest

from f28_helper import Case, LEDGER_LINES, content_hash, ledger_text, NOW, read


class Step1(Case):
    def fixture(self, live=False):
        if live:
            self.make_live()
        self.root = self.git_root("r")
        self.ledger("r-key", "# Project decisions: %s\n%s" % (self.root, LEDGER_LINES))
        got = self.run_ok("--plan", self.plan())
        self.out = got["ledgers"][0]
        self.prefix = self.out["prefix"]
        self.db = self.project_db(self.root)
        return got

    def test_p1_rows_are_held(self):
        self.fixture()
        want = {  # num: (kind, text, why, status, priority, status_source)
            1: ("rule", "No Claude traces in git", "owner rule", "proposed", "important", None),
            2: ("decision", "use port 8080", "", "archived", "important", "import:superseded"),
            3: ("decision", "use port 9090", "8080 is taken", "proposed", "important", None),
            4: ("decision", "fix the build", "", "archived", "important", "import:resolved:fixed in PR 12"),
            5: ("task", "write the README", "", "active", "normal", None),
            6: ("decision", "keep the changelog short", "", "proposed", "important", None),
        }
        rows = {r["num"]: r for r in self.rows(self.db, "SELECT * FROM entries")}
        self.assertEqual(sorted(rows), sorted(want))
        for num, (kind, text, why, status, priority, source) in want.items():
            r = rows[num]
            self.assertEqual((r["id"], r["kind"], r["text"], r["why"], r["status"], r["priority"], r["status_source"]),
                             ("%s-D%d" % (self.prefix, num), kind, text, why, status, priority, source), num)
            self.assertEqual((r["hold"], r["trust"], r["origin"], r["imported_unverified"], r["rev"], r["changed_chain"]),
                             (0, "imported", "migration", 1, 1, "migration"), num)
            self.assertEqual(r["content_hash"], content_hash(kind, text, why, priority, status), num)

    def test_p1_other_rows_and_counts(self):
        got = self.fixture()
        p = self.prefix
        self.assertEqual(self.rows(self.db, "SELECT entry_id, quote, source_kind, verified FROM sources"),
                         [{"entry_id": p + "-D1", "quote": "never put Claude traces in git",
                           "source_kind": "imported", "verified": 0}])
        self.assertEqual(self.rows(self.db, "SELECT from_id, to_id, type, source FROM links"),
                         [{"from_id": p + "-D3", "to_id": p + "-D2", "type": "replaces", "source": "migration"}])
        self.assertEqual(sorted((r["old_id"], r["new_id"]) for r in self.rows(self.db, "SELECT * FROM import_map")),
                         [("D%d" % n, "%s-D%d" % (p, n)) for n in range(1, 7)])
        self.assertEqual(self.rows(self.db, "SELECT * FROM import_lines"), [])
        self.assertEqual(self.rows(self.db, "SELECT id FROM questions"), [])
        self.assertEqual(self.rows(self.common_db(), "SELECT id FROM questions"), [])
        o = self.out
        self.assertEqual((o["status"], o["lines"], o["parsed"], o["imported"], o["unparsed"], o["duplicates"],
                          o["cut"], o["no_link"], o["no_source"]), ("imported", 7, 6, 6, 0, 0, 0, 0, 0))

    def test_p1_status_counts_held_rules(self):
        a = self.git_root("a")
        b = self.git_root("b")
        self.ledger("a-key", ledger_text(
            a, "- D1 [2026-11-01] [rule] keep tests fast | why: speed",
            "- D2 [2026-11-01] [rule] never skip the lint | why: quality",
            "- D3 [2026-11-02] [decision] use sqlite | why: simple",
            "- D4 [2026-11-03] [task] write docs | why: onboarding"))
        self.ledger("b-key", ledger_text(
            b, "- D1 [2026-11-01] [decision] use json | why: simple",
            "- D2 [2026-11-02] [task] clean up | why: tidy"))
        got = self.run_ok("--plan", self.plan())
        prefix = {l["key"]: l["prefix"] for l in got["ledgers"]}
        code, st = self.pj("migrate", "status")
        self.assertEqual((code, st["import_done"], st["rules_total"], st["rules_reviewed"], st["switch_ready"],
                          st["active_projects_unreviewed"]), (0, True, 2, 0, False, []))
        self.assertEqual(self.hook_prompt("sess-f28-a", a)[0], 0)
        self.assertEqual(self.pj("migrate", "status")[1]["active_projects_unreviewed"], [prefix["a-key"]])
        self.assertEqual(self.hook_prompt("sess-f28-b", b)[0], 0)
        self.assertEqual(self.pj("migrate", "status")[1]["active_projects_unreviewed"], [prefix["a-key"]])

    def test_p1_start_block_marks_held_rows(self):
        self.fixture(live=True)
        code, out, _ = self.session_start("sess-f28-0003", self.root)
        self.assertEqual(code, 0)
        import json
        block = json.loads(out)["hookSpecificOutput"]["additionalContext"]
        lines = block.split("\n")
        self.assertIn(" · 0 critical · 1 active · 3 proposed · ", lines[0])
        self.assertTrue(re.search(r"PA-R[0-9a-f]{8}", lines[0]))
        p = self.prefix
        self.assertIn("- %s-D1 [rule] No Claude traces in git (proposed) [imported, not reviewed]" % p, lines)
        self.assertIn("- %s-D3 [decision] use port 9090 (proposed) [imported, not reviewed]" % p, lines)
        self.assertIn("- %s-D6 [decision] keep the changelog short (proposed) [imported, not reviewed]" % p, lines)
        task = [l for l in lines if l.startswith("- %s-D5 " % p)]
        self.assertEqual(len(task), 1)
        self.assertNotIn("(proposed)", task[0])
        for n in (2, 4):
            self.assertEqual([l for l in lines if "%s-D%d " % (p, n) in l], [])


if __name__ == "__main__":
    unittest.main()
