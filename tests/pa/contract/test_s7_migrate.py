import json
import math
import os
import unittest

from pa_helper import Case, mode_of, query, sha256

SAMPLE = """# Project decisions: /Users/o/r
- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken
- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D4 [2026-11-06] RESOLVED [2026-11-07]: fix the build | was: fixed in PR 12
- D5 [2026-11-08] [task] write the README
"""


class Plan(Case):
    def setUp(self):
        super().setUp()
        self.src = os.path.join(self.T, "ledgers")
        os.makedirs(self.src)

    def ledger(self, key, content, base=None):
        d = os.path.join(base or self.src, key)
        os.makedirs(d, exist_ok=True)
        path = os.path.join(d, "decisions.md")
        with open(path, "w", encoding="utf-8") as f:
            f.write(content)
        return path

    def plan_files(self):
        d = os.path.join(self.pa_home, "migrate")
        return os.path.join(d, "plan.json"), os.path.join(d, "plan.md")

    def plan(self):
        self.ok("migrate", "plan", "--from", self.src)
        with open(self.plan_files()[0]) as f:
            return json.load(f)

    def one(self, content, key="r-key"):
        self.ledger(key, content)
        ledgers = self.plan()["ledgers"]
        self.assertEqual(len(ledgers), 1)
        return ledgers[0]

    def test_s7m_sample_ledger_entry(self):
        path = self.ledger("r-key", SAMPLE)
        plan = self.plan()
        self.assertEqual(plan["version"], 1)
        self.assertEqual(os.path.realpath(plan["from"]), self.src)
        self.assertEqual(len(plan["ledgers"]), 1)
        got = plan["ledgers"][0]
        self.assertEqual(got["key"], "r-key")
        self.assertEqual(os.path.realpath(got["path"]), path)
        with open(path, "rb") as f:
            self.assertEqual(got["sha256"], sha256(f.read()))
        self.assertEqual(got["root"], "/Users/o/r")
        self.assertEqual(got["prefix"], "RX")
        self.assertIs(got["included"], True)
        self.assertIsNone(got["skip_reason"])

    def test_s7m_sample_counts(self):
        got = self.one(SAMPLE)
        self.assertEqual(got["counts"], {"form": {"act": 2, "nowhy": 1, "sup": 1, "res": 1},
                                         "kind": {"rule": 1, "decision": 3, "task": 1}})
        self.assertEqual(got["unparsed"], [])
        self.assertEqual(got["duplicate_ids"], [])
        self.assertEqual(got["stale_tasks"], ["D5"])

    def test_s7m_plan_summary_fields(self):
        self.ledger("r-key", SAMPLE)
        plan = self.plan()
        self.assertEqual(plan["duplicate_rules"], [])
        self.assertIsInstance(plan["active_projects"], list)
        fable = plan["fable_pass"]
        self.assertIsInstance(fable["entries"], int)
        self.assertEqual(fable["calls"], math.ceil(fable["entries"] / 100))
        self.assertAlmostEqual(fable["cost_bound_usd"], 0.5 * fable["calls"])

    def test_s7m_unparsed_lines(self):
        got = self.one("# Project decisions: /Users/o/r\n"
                       "\n"
                       "this is free prose\n"
                       "# a heading\n"
                       "<!-- a comment -->\n"
                       "- D1 [2026-11-30] a fine line | why: fine\n"
                       "- D0 [2026-11-30] zero is not an id\n"
                       "- D2 [2026-11-30] RESOLVED without the rest\n")
        self.assertEqual(got["unparsed"], [3, 7, 8])
        self.assertEqual(got["counts"]["form"], {"act": 1, "nowhy": 0, "sup": 0, "res": 0})

    def test_s7m_duplicate_numbers_first_wins(self):
        got = self.one("# Project decisions: /Users/o/r\n"
                       "- D1 [2026-11-30] first one | why: a\n"
                       "- D3 [2026-11-30] [rule] third kept | why: b\n"
                       "- D2 [2026-11-30] second one\n"
                       "- D3 [2026-11-30] [task] third again\n")
        self.assertEqual(got["duplicate_ids"], [{"id": "D3", "kept_line": 3, "other_lines": [5]}])
        self.assertEqual(got["counts"]["kind"], {"rule": 1, "decision": 2, "task": 0})
        self.assertEqual(got["counts"]["form"], {"act": 2, "nowhy": 1, "sup": 0, "res": 0})

    def test_s7m_only_old_active_tasks_are_stale(self):
        got = self.one("# Project decisions: /Users/o/r\n"
                       "- D1 [2026-11-27] [task] recent task\n"
                       "- D2 [2026-11-10] [task] old task\n"
                       "- D3 [2026-11-01] [rule] old rule\n")
        self.assertEqual(got["stale_tasks"], ["D2"])

    def test_s7m_skipped_key_prefixes(self):
        keys = ["agent-a1-x", "hook-probe-x", "lh-live-test-x", "p12-x", "real-x"]
        for i, k in enumerate(keys):
            self.ledger(k, "# Project decisions: /Users/o/name%d\n- D1 [2026-11-30] line\n" % i)
        got = self.plan()["ledgers"]
        self.assertEqual([g["key"] for g in got], keys)
        self.assertEqual([(g["included"], g["skip_reason"]) for g in got],
                         [(False, "key_prefix")] * 4 + [(True, None)])

    def test_s7m_prefixes_are_unique_in_key_order(self):
        self.ledger("b-second", "# Project decisions: /Users/b/lossless-handoff\n- D1 [2026-11-30] two\n")
        self.ledger("a-first", "# Project decisions: /Users/a/lossless-handoff\n- D1 [2026-11-30] one\n")
        got = self.plan()["ledgers"]
        self.assertEqual([(g["key"], g["prefix"]) for g in got],
                         [("a-first", "LH"), ("b-second", "LH2")])

    def test_s7m_no_header_gives_null_root(self):
        got = self.one("- D1 [2026-11-30] a line with no header\n")
        self.assertIsNone(got["root"])

    def test_s7m_duplicate_rules_across_ledgers(self):
        rule = "- D%d [2026-11-30] [rule] sign every release tag with gpg keys | why: safety\n"
        self.ledger("a-key", "# Project decisions: /Users/o/alpha-bravo\n" + rule % 1)
        self.ledger("c-key", "# Project decisions: /Users/o/charlie-delta\n" + rule % 4)
        self.ledger("p12-x", "# Project decisions: /Users/o/echo-foxtrot\n" + rule % 2)
        dup = self.plan()["duplicate_rules"]
        self.assertEqual([sorted(d["ids"]) for d in dup], [["AB-D1", "CD-D4"]])

    def secret(self):
        return "gh" + "p_" + "Q7wE9rT2yU4iO6pA8sD1fG3h"

    def test_s7m_files_named_and_private(self):
        a = self.ledger("a-key", "# Project decisions: /Users/o/alpha-bravo\n- D1 [2026-11-30] one\n")
        b = self.ledger("c-key", "# Project decisions: /Users/o/charlie-delta\n- D1 [2026-11-30] two\n")
        self.plan()
        for p in self.plan_files():
            self.assertEqual(mode_of(p), 0o600)
        with open(self.plan_files()[1], encoding="utf-8") as f:
            text = f.read()
        for want in (a, b, "AB", "CD"):
            self.assertIn(want, text)

    def test_s7m_secrets_are_masked(self):
        token = self.secret()
        line = "- D%d [2026-11-30] [rule] use token " + token + " for deploys | why: ci\n"
        self.ledger("a-key", "# Project decisions: /Users/o/alpha-bravo\n" + line % 1 +
                    "loose text " + token + "\n" + line % 1)
        self.ledger("c-key", "# Project decisions: /Users/o/charlie-delta\n" + line % 1)
        self.plan()
        for p in self.plan_files():
            with open(p, encoding="utf-8") as f:
                self.assertNotIn(token, f.read())
        self.assertNotIn(token.encode(), self.log_bytes())

    def test_s7m_default_source_folder(self):
        base = os.path.join(self.home, ".local", "state", "claude-handoffs", "projects")
        self.ledger("r-key", SAMPLE, base=base)
        self.ok("migrate", "plan")
        with open(self.plan_files()[0]) as f:
            self.assertEqual([g["key"] for g in json.load(f)["ledgers"]], ["r-key"])

    def test_s7n_plan_is_read_only(self):
        paths = [self.ledger("r-key", SAMPLE),
                 self.ledger("s-key", "# Project decisions: /Users/o/sierra\n- D1 [2026-11-30] x\n")]

        def state():
            out = []
            for p in paths:
                with open(p, "rb") as f:
                    out.append((f.read(), os.stat(p).st_mtime_ns))
            return out

        before = state()
        outside = self.listing(self.claude, self.home, self.work, self.src)
        self.plan()
        self.assertEqual(state(), before)
        self.assertEqual(self.listing(self.claude, self.home, self.work, self.src), outside)
        self.assertEqual([r["id"] for r in query(self.common, "SELECT id FROM projects")], [1])
        self.assertEqual([os.path.basename(p) for p in self.store_files()], ["common.db"])
        for table in ("entries", "import_map", "import_lines"):
            self.assertEqual(query(self.common, "SELECT * FROM %s" % table), [])


if __name__ == "__main__":
    unittest.main()
