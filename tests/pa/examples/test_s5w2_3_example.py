"""Example test of step 3 of s5-scan-guard (contract clauses W2-3A, W2-3B, W2-3D to W2-3F, W2-3H, W2-3N).

A scan job reads the main transcript of a session once from its cursor and writes key moments and guard
blocks, also when no hook fired.

1. A commit, a failed build and a blocked call in the transcript give their `key_moments` rows; the blocked
   call gives one `guard_blocks` row with the 8.1 fields and a `guard_line` job of the project. A plain
   call gives nothing. In mode capture no distill job is queued.
2. A tool use that the hook already stored is not counted twice, and its rows do not change.
3. A tool use before the cursor whose result comes after the cursor is still found (ruling W6).
4. A secret in a command is masked in every stored column and is not in the log.
5. In mode live a scan-made key moment queues a distill job with the trigger `key_moment` (ruling A17).

No test of this file reads the column `alternative` (step 5), makes a subagent folder (step 4) or reads an
entry of origin guard (step 6), so the tests hold on every later binary (contract ruling A9).
The binary before this work leaves a scan job queued.
"""
import glob
import json
import os
import unittest

from test_s5w2_1_example import SID, W2Case, at, ms, pair, said, tool_result, tool_use

BLOCKED = "deploy --prod /srv/app/build 123 'to prod' deadbeef1234"
SHAPE = 'deploy --prod /…/build N "…" H'
ERROR = "PreToolUse:Bash hook error: BLOCKED by dcg deploy\nreason: a deploy to prod needs the owner\nmore text"
REASON = "a deploy to prod needs the owner"
TOKEN = "ghp_" + "A1b2C3d4E5" * 3


class S5W2Step3Example(W2Case):
    def moments(self, *ids):
        marks = ",".join("?" * len(ids))
        return {r["tool_use_id"]: r for r in self.rows(
            self.common_db(), "SELECT * FROM key_moments WHERE tool_use_id IN (%s)" % marks, ids)}

    def blocks(self, *ids):
        marks = ",".join("?" * len(ids))
        return {r["tool_use_id"]: r for r in self.rows(
            self.common_db(), "SELECT * FROM guard_blocks WHERE tool_use_id IN (%s)" % marks, ids)}

    def test_w3_scan_finds_key_moments_and_a_blocked_call_that_no_hook_saw(self):
        self.session()   # mode capture
        self.add([said("n%d" % i, "note %d " % i + "x" * 400) for i in range(12)])   # 4,000 open bytes or more
        self.add(pair("toolu_c1", "git commit -m 'first'", "[main abc1234] first", ts=ms(10))
                 + pair("toolu_b1", "go test ./...", "exit status 1", True, ts=ms(11))
                 + pair("toolu_g1", BLOCKED, ERROR, True, ts=ms(12))
                 + pair("toolu_n1", "ls -la", "total 0", ts=ms(13)))
        self.scan(1)
        self.assertEqual(self.cursor(), self.size())
        got = self.moments("toolu_c1", "toolu_b1", "toolu_g1", "toolu_n1")
        self.assertEqual({k: (v["sid"], v["type"], v["ts"]) for k, v in got.items()},
                         {"toolu_c1": (SID, "commit", ms(10)), "toolu_b1": (SID, "build_fail", ms(11)),
                          "toolu_g1": (SID, "guard", ms(12))})
        self.assertEqual(got["toolu_b1"]["detail"], "go test ./...")
        block = self.blocks("toolu_g1", "toolu_b1")
        self.assertEqual(list(block), ["toolu_g1"])
        row = block["toolu_g1"]
        self.assertEqual([row[k] for k in ("project_id", "tool", "guard", "reason", "shape", "sid", "agent_id", "ts")],
                         [self.project_id, "Bash", "dcg", REASON, SHAPE, SID, None, ms(12)])
        lines = [e for e in self.events("guard_block") if e.get("sid") == SID]
        self.assertEqual([e.get("guard") for e in lines], ["dcg"])
        # The new row queued the guard_line job of the project, and the same drain ran it.
        jobs = self.rows(self.common_db(), "SELECT status FROM jobs WHERE type = 'guard_line' AND project_id = ?",
                         (self.project_id,))
        self.assertEqual(jobs, [{"status": "done"}])
        # Mode capture: a key moment queues no distill job (LLD 7.2).
        self.assertEqual(self.jobs("distill"), [])
        self.assertIsNone(self.rows(self.common_db(), "SELECT last_key_moment_distill AS v FROM sessions WHERE sid = ?",
                                    (SID,))[0]["v"])

    def test_w3_scan_made_key_moment_queues_a_distill_job_in_mode_live(self):
        self.live()
        self.session()
        self.add([said("n%d" % i, "note %d " % i + "x" * 400) for i in range(12)])   # 4,000 open bytes or more
        self.add(pair("toolu_c1", "git commit -m 'first'", "[main abc1234] first", ts=ms(10)))
        # Two running distill jobs with a live lease hold both slots: the new distill job stays queued.
        for n in (8, 9):
            self.seed_running(n, "distill", "other-%d" % n)
        self.scan(1)
        self.assertEqual(self.moments("toolu_c1")["toolu_c1"]["type"], "commit")
        jobs = self.jobs("distill")
        self.assertEqual([(j["status"], json.loads(j["trigger"])) for j in jobs], [("queued", ["key_moment"])])
        last = self.rows(self.common_db(), "SELECT last_key_moment_distill AS v FROM sessions WHERE sid = ?", (SID,))[0]["v"]
        self.assertIsNotNone(last)
        self.assertGreaterEqual(last, ms(120))

    def test_w3_hook_and_scan_count_one_tool_use_once(self):
        self.session()
        code, _, _ = self.hook("post-tool-failure", "PostToolUseFailure", now=at(30), tool_name="Bash",
                               tool_use_id="toolu_g1", tool_input={"command": BLOCKED}, error=ERROR, is_interrupt=False)
        self.assertEqual(code, 0)
        self.add(pair("toolu_g1", BLOCKED, ERROR, True, ts=ms(28)))
        before = (self.moments("toolu_g1"), self.blocks("toolu_g1"))
        self.assertEqual((len(before[0]), len(before[1])), (1, 1))
        self.scan(1)
        self.assertEqual(self.cursor(), self.size())
        after = (self.moments("toolu_g1"), self.blocks("toolu_g1"))
        for rows in before + after:
            rows["toolu_g1"].pop("alternative", None)   # step 5 may fill it
        self.assertEqual(after, before)
        self.assertEqual(len([e for e in self.events("guard_block") if e.get("sid") == SID]), 1)

    def test_w3_tool_use_before_the_cursor_and_result_after_it(self):
        self.session()
        self.add([tool_use("toolu_g2", BLOCKED, ts=ms(10))])
        self.scan(1)
        self.assertEqual(self.cursor(), self.size())
        self.assertEqual(self.blocks("toolu_g2"), {})
        self.add([tool_result("toolu_g2", ERROR, True, ts=ms(40))])
        self.scan(2, now=at(180))
        row = self.blocks("toolu_g2").get("toolu_g2")
        self.assertIsNotNone(row)
        self.assertEqual((row["guard"], row["shape"]), ("dcg", SHAPE))
        self.assertEqual(self.moments("toolu_g2")["toolu_g2"]["detail"], BLOCKED)

    def test_w3_secret_in_a_command_is_masked(self):
        self.session()
        command = "curl -H x-auth:" + " " + TOKEN + " https://example.test/deploy"
        self.add(pair("toolu_s1", command, ERROR, True, ts=ms(10)))
        self.scan(1)
        detail = self.moments("toolu_s1")["toolu_s1"]["detail"]
        self.assertIn("[REDACTED:github]", detail)
        self.assertIn("toolu_s1", self.blocks("toolu_s1"))
        for db in glob.glob(os.path.join(self.home, "stores", "*.db*")):
            with open(db, "rb") as f:
                self.assertNotIn(TOKEN.encode(), f.read(), os.path.basename(db))
        with open(os.path.join(self.home, "logs", "events.jsonl"), encoding="utf-8") as f:
            self.assertNotIn(TOKEN, f.read())


if __name__ == "__main__":
    unittest.main()
