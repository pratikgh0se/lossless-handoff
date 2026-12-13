"""Example test of step 7 of s2-delivery (contract clauses D7-A, D7-B; ruling T13).

With a locked common file the start hook still prints its block and spools its receipt.
`pa nightly` replays the receipt with its deliveries and the chain cycle.
"""
import hashlib
import json
import os
import sqlite3
import unittest

from pa_harness import PaCase, mode


def content_hash(kind, text, why, priority, status, hold=0, rev=1):
    raw = "%s|%s|%s|%s|%s|%d|%d" % (kind, text, why, priority, status, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


class S2Step7Example(PaCase):
    def live(self):
        """Ruling T1: the test writes config.json with mode live before the first pa run."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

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

    def test_d7_locked_store_prints_the_block_and_spools_the_receipt(self):
        self.live()
        root = self.git_root("lossless-handoff")
        db = self.seed_project(root, "LH", 2)
        common = self.common_db()
        spool = os.path.join(self.home, "spool")
        sid = "sess-0001"
        text, why = "Run the linter before each commit", "It keeps the diff clean"
        self.seed_entry(db, "LH-D1", 2, 1, text, why=why, content_hash=content_hash("rule", text, why, "important", "active"))

        first = self.session_start(sid, root, "2026-12-02T10:05:00Z")
        self.assertEqual(self.rows(common, "SELECT cycle FROM receipts"), [{"cycle": 1}])
        self.assertEqual(os.listdir(spool), [])

        # The test holds the write lock of the common file.
        blocker = sqlite3.connect(common, isolation_level=None, timeout=5)
        blocker.execute("BEGIN IMMEDIATE")
        try:
            block = self.session_start(sid, root, "2026-12-02T10:06:00Z", source="resume")
        finally:
            blocker.execute("ROLLBACK")
            blocker.close()

        # The block is the full start block, with a new marker.
        marker = block.split("\n", 1)[0].rsplit(" ", 1)[1]
        self.assertRegex(marker, r"^PA-R[0-9a-f]{8}$")
        old = self.rows(common, "SELECT marker FROM receipts")
        self.assertEqual(len(old), 1)
        self.assertEqual(block, first.replace(old[0]["marker"], marker))
        self.assertEqual(self.rows(common, "SELECT cycle FROM chains"), [{"cycle": 1}])

        # One spool file with the receipt of cycle 2.
        files = os.listdir(spool)
        self.assertEqual(len(files), 1)
        path = os.path.join(spool, files[0])
        self.assertEqual(mode(path), 0o600)
        with open(path, encoding="utf-8") as f:
            records = json.load(f)
        receipts = [x["payload"] for x in records if x["type"] == "receipt"]
        self.assertEqual(len(receipts), 1)
        raw = block.encode("utf-8")
        got = receipts[0]
        self.assertEqual((got["hook"], got["source"], got["chain"], got["cycle"], got["marker"], got["bytes"],
                          got["sha256"]),
                         ("start", "resume", sid, 2, marker, len(raw), hashlib.sha256(raw).hexdigest()))
        hooks = [e for e in self.events("hook") if e.get("event") == "session-start"]
        self.assertEqual([e.get("result") for e in hooks], ["printed", "spooled"])

        # Replay: the receipt, its delivery row and the chain cycle are in the store; the spool is empty.
        code, out, _ = self.pa("nightly", "--no-backup", now="2026-12-02T10:07:00Z")
        self.assertEqual((code, out), (0, ""))
        self.assertEqual(os.listdir(spool), [])
        self.assertEqual(self.rows(common, "SELECT id, cycle, source, marker FROM receipts WHERE cycle = 2"),
                         [{"id": got["id"], "cycle": 2, "source": "resume", "marker": marker}])
        self.assertEqual(self.rows(common, "SELECT item, form, hook, receipt FROM deliveries WHERE cycle = 2"),
                         [{"item": "LH-D1", "form": "line", "hook": "start", "receipt": got["id"]}])
        self.assertEqual(self.rows(common, "SELECT cycle FROM chains"), [{"cycle": 2}])


if __name__ == "__main__":
    unittest.main()
