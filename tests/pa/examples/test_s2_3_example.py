"""Example test of step 3 of s2-delivery (contract clauses D3-A, D3-B, D3-C, D3-D; ruling T7).

The start block gets its index: groups 1 to 3 of the primary project, in score order, with marks.
"""
import hashlib
import json
import os
import unittest

from pa_harness import PaCase

LONG = ("Review every database migration with a second person before it runs on the shared staging "
        "cluster of the team, in every week")


def content_hash(kind, text, why, priority, status, hold=0, rev=1):
    raw = "%s|%s|%s|%s|%s|%d|%d" % (kind, text, why, priority, status, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def at(stamp):
    return {"created_at": stamp, "changed_at": stamp}


class S2Step3Example(PaCase):
    def live(self):
        """Ruling T1: the test writes config.json with mode live before the first pa run."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

    def entry(self, db, num, kind, text, priority, status="active", hold=0, why="seeded", **cols):
        self.seed_entry(db, "LH-D%d" % num, 2, num, text, kind=kind, status=status, priority=priority,
                        why=why, hold=hold, content_hash=content_hash(kind, text, why, priority, status, hold),
                        **cols)

    def session_start(self, sid, cwd, now, source="startup"):
        path = os.path.join(self.claude, "projects", "-r", sid + ".jsonl")
        if not os.path.exists(path):
            self.transcript(sid, [self.typed_record(sid, cwd, "hello there")])
        stdin = json.dumps({"session_id": sid, "transcript_path": path, "cwd": cwd,
                            "hook_event_name": "SessionStart", "source": source})
        code, out, _ = self.pa("hook", "session-start", cwd=cwd, stdin=stdin, now=now,
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        self.assertTrue(out, "hook session-start printed nothing in live mode")
        return json.loads(out)["hookSpecificOutput"]["additionalContext"]

    def test_d3_index_groups_score_order_and_marks(self):
        self.assertEqual(len(LONG.encode("utf-8")), 124)
        self.live()
        root = self.git_root("lossless-handoff")
        db = self.seed_project(root, "LH", 2)
        # Group 1 (important rule, decision, dead_end). No owner input, no link: score = (30 - age_days) / 10.
        self.entry(db, 1, "rule", "Run the linter before each commit", "important", **at("2026-11-30T09:00:00.000Z"))
        self.entry(db, 2, "decision", "Use port 9090 for the dev server", "important", **at("2026-12-02T09:00:00.000Z"))
        self.entry(db, 6, "rule", LONG, "important", **at("2026-11-20T09:00:00.000Z"))
        # Group 2 (normal).
        self.entry(db, 3, "dead_end", "The vendored parser cannot read nested tables", "normal", trust="tool",
                   **at("2026-12-01T09:00:00.000Z"))
        # Group 3 (tasks, newest first).
        self.entry(db, 4, "task", "Write the release notes", "normal", status="proposed", trust="claude",
                   **at("2026-12-02T09:00:00.000Z"))
        self.entry(db, 5, "task", "Update the changelog", "important", **at("2026-12-02T08:00:00.000Z"))
        # Never in the block.
        self.entry(db, 7, "rule", "Deploy only on Fridays", "important", status="archived")
        self.entry(db, 8, "rule", "Tag each release twice", "important", status="rejected")
        self.entry(db, 9, "rule", "Ask before each schema change", "important", status="proposed", hold=1)

        block = self.session_start("sess-0001", root, "2026-12-02T10:05:00Z")
        common = self.common_db()
        r = self.rows(common, "SELECT * FROM receipts")[0]
        sections = block.split("\n\n")
        self.assertEqual(len(sections), 3)
        self.assertEqual(sections[0], "[Plot Armor] lossless-handoff (LH) · 0 critical · 5 active "
                                      "· 2 proposed · " + r["marker"])
        self.assertTrue(sections[1].startswith("How to use Plot Armor:\n1. Save at once"))
        self.assertEqual(len(sections[1].encode("utf-8")), 1701)
        self.assertEqual(sections[2], "\n".join([
            "Index (open one: pa show <id>):",
            "- LH-D2 [decision] Use port 9090 for the dev server",
            "- LH-D1 [rule] Run the linter before each commit",
            "- LH-D6 [rule] " + LONG[:97] + "…",
            "- LH-D3 [dead_end] The vendored parser cannot read nested tables [from tool output]",
            "- LH-D4 [task] Write the release notes (proposed) [said by Claude]",
            "- LH-D5 [task] Update the changelog",
        ]))
        self.assertEqual(json.loads(r["items"]), [
            ["LH-D2", "line", "active", "important", 2],
            ["LH-D1", "line", "active", "important", 2],
            ["LH-D6", "line", "active", "important", 2],
            ["LH-D3", "line", "active", "normal", 2],
            ["LH-D4", "line", "proposed", "normal", 2],
            ["LH-D5", "line", "active", "important", 2],
        ])
        self.assertEqual(r["bytes"], len(block.encode("utf-8")))
        self.assertEqual(r["step"], 1)
        self.assertEqual(self.rows(common, "SELECT item, form, hook, cycle FROM deliveries ORDER BY item"),
                         [{"item": "LH-D%d" % n, "form": "line", "hook": "start", "cycle": 1}
                          for n in (1, 2, 3, 4, 5, 6)])


if __name__ == "__main__":
    unittest.main()
