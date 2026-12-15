"""Example test of step 1 of s3-capture-hooks (contract clauses C1-B, C1-C; rulings N5, N6).

A spooled receipt whose delivery names another chain writes nothing and moves to spool/bad/.
A file that is not JSON moves there once; a good file beside it is still replayed.
"""
import json
import os
import unittest

from pa_harness import NOW_MS, PaCase, mode

SID_X, SID_Y = "sess-x-0001", "sess-y-0001"


def ulid(n):
    """A 26-char ULID for a fixture file or row (Crockford base 32, fixed time part)."""
    return "01JE000000" + "%016d" % n


class S3Step1Example(PaCase):
    def boot(self):
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)
        common = self.common_db()
        for sid, cycle in ((SID_X, 3), (SID_Y, 0)):
            self.execute(common, "INSERT INTO chains (chain, cycle, created_at, provisional) VALUES (?,?,?,0)",
                         (sid, cycle, NOW_MS))
            self.execute(common, "INSERT INTO sessions (sid, chain, transcript, cwd, started_at, last_hook_at, interactive)"
                                 " VALUES (?,?,?,?,?,?,1)", (sid, sid, "", self.work, NOW_MS, NOW_MS))
        return common

    def spool_file(self, n, content):
        path = os.path.join(self.home, "spool", ulid(n) + ".json")
        with open(path, "wb") as f:
            f.write(content if isinstance(content, bytes) else json.dumps(content).encode("utf-8"))
        os.chmod(path, 0o600)
        return path

    def receipt(self, n, chain, cycle, delivery_chain):
        rid = ulid(1000 + n)
        delivery = {"chain": delivery_chain, "cycle": cycle, "item": "ALL-D1", "content_hash": "a" * 64,
                    "form": "full", "hook": "start", "receipt": rid, "ts": NOW_MS}
        return {"type": "receipt", "payload": {
            "id": rid, "ts": NOW_MS, "hook": "start", "source": "resume", "sid": chain, "chain": chain,
            "cycle": cycle, "project_id": None, "bytes": 10, "step": 1,
            "items": json.dumps([["ALL-D1", "full", "active", "critical", 1]]), "scope": "[1]", "md": "[]",
            "sha256": "b" * 64, "marker": "PA-R0000000%d" % n, "deliveries": [delivery]}}

    def nightly(self, now="2026-12-02T10:05:00Z"):
        code, _, err = self.pa("nightly", "--no-backup", now=now)
        self.assertEqual(code, 0, err)

    def test_c1_receipt_for_another_chain_is_refused(self):
        common = self.boot()
        path = self.spool_file(1, [self.receipt(1, SID_X, 4, SID_Y)])
        self.nightly()

        # Nothing of the file is in the store (notes F1501).
        self.assertEqual(self.rows(common, "SELECT id FROM receipts"), [])
        self.assertEqual(self.rows(common, "SELECT item FROM deliveries"), [])
        self.assertEqual(self.rows(common, "SELECT chain, cycle FROM chains ORDER BY chain"),
                         [{"chain": SID_X, "cycle": 3}, {"chain": SID_Y, "cycle": 0}])

        # The file moved to spool/bad/ once, with one spool_bad line.
        bad = os.path.join(self.home, "spool", "bad", os.path.basename(path))
        self.assertFalse(os.path.exists(path), "the refused file is still in spool/")
        self.assertTrue(os.path.isfile(bad), "the refused file is not in spool/bad/")
        self.assertEqual(mode(bad), 0o600)
        self.assertEqual(mode(os.path.dirname(bad)), 0o700)
        lines = self.events("spool_bad")
        self.assertEqual(len(lines), 1)
        self.assertEqual(lines[0].get("why"), "receipt_chain")
        self.assertEqual(lines[0].get("file"), os.path.basename(path))

    def test_c1_receipt_one_cycle_up_is_replayed(self):
        common = self.boot()
        path = self.spool_file(2, [self.receipt(2, SID_X, 4, SID_X)])
        self.nightly()
        self.assertEqual(self.rows(common, "SELECT chain, cycle FROM receipts"), [{"chain": SID_X, "cycle": 4}])
        self.assertEqual(self.rows(common, "SELECT chain, cycle FROM deliveries"), [{"chain": SID_X, "cycle": 4}])
        self.assertEqual(self.rows(common, "SELECT cycle FROM chains WHERE chain = ?", (SID_X,)), [{"cycle": 4}])
        self.assertFalse(os.path.exists(path))
        self.assertEqual(self.events("spool_bad"), [])

    def test_c1_cycle_far_above_the_stored_cycle_is_refused(self):
        common = self.boot()
        self.spool_file(3, [self.receipt(3, SID_X, 999999, SID_X)])
        self.nightly()
        self.assertEqual(self.rows(common, "SELECT id FROM receipts"), [])
        self.assertEqual(self.rows(common, "SELECT cycle FROM chains WHERE chain = ?", (SID_X,)), [{"cycle": 3}])
        self.assertEqual([e.get("why") for e in self.events("spool_bad")], ["receipt_cycle"])

    def test_c1_file_that_is_not_json_moves_once(self):
        common = self.boot()
        torn = self.spool_file(4, b"not json")
        good = self.spool_file(5, [{"type": "owner_input", "payload": {
            "source_id": "prompt:one", "sid": SID_X, "chain": SID_X, "kind": "typed", "words": "hello there",
            "question": "", "labels": "", "paste_suspect": 0, "text_sha": "c" * 64, "ts": NOW_MS, "confirmed": 0}}])
        self.nightly()
        self.assertEqual(self.rows(common, "SELECT source_id FROM owner_inputs"), [{"source_id": "prompt:one"}])
        self.assertFalse(os.path.exists(good))
        self.assertFalse(os.path.exists(torn))
        bad = os.path.join(self.home, "spool", "bad", os.path.basename(torn))
        self.assertTrue(os.path.isfile(bad))
        self.assertEqual([e.get("why") for e in self.events("spool_bad")], ["not_json"])

        # Later runs say nothing more about it (notes F1502).
        errors = len(self.events("error"))
        self.nightly("2026-12-02T10:06:00Z")
        self.nightly("2026-12-02T10:07:00Z")
        self.assertEqual(len(self.events("spool_bad")), 1)
        self.assertEqual(len(self.events("error")), errors)
        with open(bad, "rb") as f:
            self.assertEqual(f.read(), b"not json")


if __name__ == "__main__":
    unittest.main()
