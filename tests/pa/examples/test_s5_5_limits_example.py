"""Regression tests of the s5-distiller step 5 check (findings F79 and F80).

F79: a quote that the `sources` table cannot hold (over 300 bytes, or 1 byte on a task) refuses its line
only. The other lines are stored, the job ends `done` and `distill_off` moves. Before the fix the job
failed and each later job read the same window again.
F80: at most 10 distiller questions are pending per project file (LLD 4.8). A further held line is stored
with hold 1 and no question.
"""
import json
import os
import unittest

import test_s5_5_example as base

WORDS = ["alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel", "india", "juliet", "kilo"]
LONG = "never ship the billing service without the smoke test. " + "Details of the release follow here. " * 12


def task(text, quote="", priority="normal"):
    return {"kind": "task", "text": text, "why": "", "quote": quote, "seg": "", "priority": priority,
            "scope": "project"}


class S5Step5Limits(base.S5Case):
    def say(self, owner):
        old = base.OWNER
        base.OWNER = owner
        self.addCleanup(setattr, base, "OWNER", old)
        self.live()
        self.session()
        self.add(base.notes())

    def answers(self, *calls):
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump([{"result": "\n".join(json.dumps(line) for line in lines)} for lines in calls], f)

    def bad_quote(self, owner, bad):
        self.say(owner)
        self.answers([bad, task("Write the release runbook")])
        self.seed_job(1)
        self.drain()
        self.assertEqual(self.job(1)["status"], "done")
        self.assertGreater(self.session_row()["distill_off"], 0)
        texts = [r["text"] for r in self.rows(self.project_db(self.root), "SELECT text FROM entries")]
        self.assertEqual(texts, ["Write the release runbook"])

    def test_f79_a_quote_over_300_bytes_refuses_its_line_only(self):
        quote = LONG.strip()
        self.assertGreater(len(quote.encode()), 300)
        self.bad_quote(LONG, {"kind": "rule", "text": "Never ship billing without the smoke test", "why": "outage",
                              "quote": quote, "seg": "S1", "priority": "critical", "scope": "project"})

    def test_f79_a_one_byte_task_quote_refuses_its_line_only(self):
        self.bad_quote("please run the smoke test", task("Clean the build folder", quote="z"))

    def test_f80_the_11th_held_line_gets_no_question(self):
        self.say("please look at the release checks")
        lines = [task("Write the %s runbook" % w, priority="critical") for w in WORDS]
        self.answers(lines[:10], lines[10:])
        self.seed_job(1)
        self.drain()
        self.add(base.notes())
        self.seed_job(2)
        self.drain(now=base.at(60))
        db = self.project_db(self.root)
        held = self.rows(db, "SELECT id, text FROM entries WHERE status = 'proposed' AND hold = 1")
        self.assertEqual(len(held), 11)
        asked = {r["entry_id"] for r in self.rows(db, "SELECT entry_id FROM questions WHERE status = 'pending'")}
        self.assertEqual(len(asked), 10)
        self.assertEqual([r["text"] for r in held if r["id"] not in asked], ["Write the kilo runbook"])


if __name__ == "__main__":
    unittest.main()
