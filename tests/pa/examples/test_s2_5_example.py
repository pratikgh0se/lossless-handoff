"""Example test of step 5 of s2-delivery (contract clauses D5-A, D5-B, D5-F; ruling T9).

A block that is over 9,899 bytes runs adaptive step 2: the normal entries become one count line.
"""
import hashlib
import json
import os
import sqlite3
import unittest

from pa_harness import PaCase

STAMP = "2026-12-02T09:00:00.000Z"


def content_hash(kind, text, why, priority, status, hold=0, rev=1):
    raw = "%s|%s|%s|%s|%s|%d|%d" % (kind, text, why, priority, status, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def normal_text(num):
    return "Normal note %d: keep the module boundaries of the service layer as they are today" % num


class S2Step5Example(PaCase):
    def live(self):
        """Ruling T1: the test writes config.json with mode live before the first pa run."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

    def seed_many(self, db, rows):
        """rows: (num, kind, text, priority). All active, hold 0, one change time."""
        con = sqlite3.connect(db)
        try:
            con.executemany(
                "INSERT INTO entries (id, project_id, num, kind, text, why, tokens, neg, priority, status, hold, "
                "trust, origin, created_at, changed_at, changed_chain, content_hash) "
                "VALUES (?,2,?,?,?,'seeded','seed',0,?,'active',0,'imported','migration',?,?,'migration',?)",
                [("LH-D%d" % num, num, kind, text, priority, STAMP, STAMP,
                  content_hash(kind, text, "seeded", priority, "active")) for num, kind, text, priority in rows])
            con.commit()
        finally:
            con.close()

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

    def test_d5_step_2_turns_normal_lines_into_a_count_line(self):
        self.live()
        root = self.git_root("lossless-handoff")
        db = self.seed_project(root, "LH", 2)
        important = [(1, "rule", "Run the linter before each commit", "important"),
                     (2, "decision", "Use port 9090 for the dev server", "important"),
                     (3, "dead_end", "The vendored parser cannot read nested tables", "important")]
        normal = [(num, "rule", normal_text(num), "normal") for num in range(101, 251)]
        self.seed_many(db, important + normal)
        # In full the 150 normal lines alone are over the limit.
        full = sum(len("- LH-D%d [rule] %s\n" % (num, normal_text(num))) for num in range(101, 251))
        self.assertGreater(full, 13000)

        block = self.session_start("sess-0001", root, "2026-12-02T10:05:00Z")
        common = self.common_db()
        r = self.rows(common, "SELECT * FROM receipts")[0]
        raw = block.encode("utf-8")
        self.assertLessEqual(len(raw), 9899)
        self.assertEqual(r["bytes"], len(raw))
        self.assertEqual(r["sha256"], hashlib.sha256(raw).hexdigest())
        self.assertEqual(r["step"], 2)

        sections = block.split("\n\n")
        self.assertEqual(len(sections), 3)
        self.assertEqual(sections[0], "[Plot Armor] lossless-handoff (LH) · 0 critical · 153 active "
                                      "· 0 proposed · " + r["marker"])
        self.assertEqual(len(sections[1].encode("utf-8")), 1701)
        # Equal scores: the higher num comes first. The count line stands in the place of group 2.
        self.assertEqual(sections[2], "\n".join([
            "Index (open one: pa show <id>):",
            "- LH-D3 [dead_end] The vendored parser cannot read nested tables",
            "- LH-D2 [decision] Use port 9090 for the dev server",
            "- LH-D1 [rule] Run the linter before each commit",
            "- 150 normal entries not listed (pa list --priority normal)",
        ]))
        # A count line is no item: 3 items, 3 delivery rows.
        self.assertEqual(json.loads(r["items"]), [["LH-D3", "line", "active", "important", 2],
                                                  ["LH-D2", "line", "active", "important", 2],
                                                  ["LH-D1", "line", "active", "important", 2]])
        self.assertEqual(self.rows(common, "SELECT item, form FROM deliveries ORDER BY item"),
                         [{"item": "LH-D%d" % n, "form": "line"} for n in (1, 2, 3)])


if __name__ == "__main__":
    unittest.main()
