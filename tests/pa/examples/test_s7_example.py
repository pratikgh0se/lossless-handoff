"""Example test of step 7 (contract clauses S7-B, S7-M, S7-N)."""
import hashlib
import json
import os
import unittest

from pa_harness import PaCase, mode

LEDGER = """# Project decisions: /Users/o/r
- D1 [2026-11-01] [rule] No Claude traces in git | why: owner rule | user: "never put Claude traces in git"
- D2 [2026-11-02] SUPERSEDED by D3 [2026-11-05]: use port 8080 | because: 8080 is taken
- D3 [2026-11-05] [decision] use port 9090 | why: 8080 is taken
- D4 [2026-11-06] RESOLVED [2026-11-07]: fix the build | was: fixed in PR 12
- D5 [2026-11-08] [task] write the README
"""

TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
OWNER = "always run the smoke test before each release"
YES = "yes, save it as critical"


class S7Example(PaCase):
    def test_s7_migrate_plan_reads_a_ledger_and_changes_nothing_else(self):
        src = os.path.join(self.t, "ledgers")
        os.makedirs(os.path.join(src, "r-1a2b3c4d"))
        ledger = os.path.join(src, "r-1a2b3c4d", "decisions.md")
        with open(ledger, "w", encoding="utf-8") as f:
            f.write(LEDGER)
        before = (hashlib.sha256(open(ledger, "rb").read()).hexdigest(), os.stat(ledger).st_mtime_ns)

        code, _, _ = self.pa("migrate", "plan", "--from", src)
        self.assertEqual(code, 0)

        plan_path = os.path.join(self.home, "migrate", "plan.json")
        self.assertEqual(mode(plan_path), 0o600)
        self.assertTrue(os.path.isfile(os.path.join(self.home, "migrate", "plan.md")))
        with open(plan_path, encoding="utf-8") as f:
            plan = json.load(f)
        self.assertEqual(len(plan["ledgers"]), 1)
        one = plan["ledgers"][0]
        self.assertEqual(one["key"], "r-1a2b3c4d")
        self.assertEqual(one["sha256"], before[0])
        self.assertEqual(one["root"], "/Users/o/r")
        self.assertEqual(one["prefix"], "RX")
        self.assertIs(one["included"], True)
        self.assertEqual(one["counts"]["form"], {"act": 2, "nowhy": 1, "sup": 1, "res": 1})
        self.assertEqual(one["counts"]["kind"], {"rule": 1, "decision": 3, "task": 1})
        self.assertEqual(one["unparsed"], [])
        self.assertEqual(one["stale_tasks"], ["D5"])

        after = (hashlib.sha256(open(ledger, "rb").read()).hexdigest(), os.stat(ledger).st_mtime_ns)
        self.assertEqual(before, after)
        self.assertEqual(os.listdir(os.path.join(src, "r-1a2b3c4d")), ["decisions.md"])
        self.assertEqual(self.rows(self.common_db(), "SELECT id FROM projects"), [{"id": 1}])
        self.assertEqual(self.rows(self.common_db(), "SELECT id FROM entries"), [])
        self.assertEqual(os.listdir(os.path.join(self.home, "stores")).count("common.db"), 1)
        self.assertEqual([n for n in os.listdir(os.path.join(self.home, "stores"))
                          if n.endswith(".db") and n != "common.db"], [])

    def test_s7_typed_yes_never_applies_a_strict_option(self):
        root = self.git_root("lossless-handoff")
        sid = "sess-0001"
        self.typed_owner_input(sid, root, OWNER)
        code, res = self.pa_json("save", "--kind", "rule", "--text", TEXT, "--why", WHY, "--quote", OWNER,
                                 cwd=root, CLAUDE_CODE_SESSION_ID=sid)
        self.assertEqual((code, res["priority"], res["hold"]), (0, "critical", 1))
        ask = res["ask"]

        # The model shows the question as chat text with its tag and full text; the owner types "yes".
        path = self.transcript(sid, [
            {"type": "assistant", "uuid": "a1", "parentUuid": "u1", "sessionId": sid,
             "timestamp": "2026-12-02T10:01:00.000Z", "cwd": root,
             "message": {"role": "assistant", "content": [{"type": "text", "text": ask["text"]}]}},
            self.typed_record(sid, root, YES, prompt_id="p2", uuid="u2", ts="2026-12-02T10:02:00.000Z"),
        ])
        code, out, _ = self.hook_prompt(sid, root, path, YES, prompt_id="p2", now="2026-12-02T10:02:00Z")
        self.assertEqual((code, out), (0, ""))

        code, ans = self.pa_json("answer", ask["tag"], "--choice", "Save as critical", "--quote", YES,
                                 cwd=root, now="2026-12-02T10:03:00Z", CLAUDE_CODE_SESSION_ID=sid)
        self.assertEqual(code, 1)
        self.assertEqual(ans["status"], "refused")
        self.assertEqual(ans["reason"], "question_not_shown")

        self.assertEqual(self.rows(self.project_db(root), "SELECT status, hold, priority FROM entries"),
                         [{"status": "proposed", "hold": 1, "priority": "critical"}])
        self.assertEqual(self.rows(self.project_db(root), "SELECT status FROM questions"), [{"status": "pending"}])
        self.assertEqual(self.rows(self.common_db(), "SELECT claim FROM consumed"), [])


if __name__ == "__main__":
    unittest.main()
