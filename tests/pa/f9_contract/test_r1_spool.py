"""R1-G: spooled receipts count while the common file is locked."""
import os
import sqlite3

from f9_helper import (Ctx, HEAD, SID, ok, eq, plain, stamp)


def test_r1_spooled_receipt_counts_as_delivered():
    with Ctx() as c:
        root, db, path = c.fixture()
        line = c.entry(db, 2, "Squash commits before merging", stamp(90) + ".000Z")
        lock = sqlite3.connect(c.common_db(), timeout=10, isolation_level=None)
        try:
            lock.execute("BEGIN IMMEDIATE")
            blocks = c.blocks([c.hook(SID, root, path, "p-1", 120)])
            eq(len(blocks), 1)
            eq(blocks[0].split("\n")[1:], ["", line])
            spooled = [r for r in c.spooled_receipts() if r["hook"] == "prompt"]
            eq(len(spooled), 1)
            eq(len(c.receipts_of("LH-D2")), 1)
            for k in (2, 3, 4):
                code, out = c.hook(SID, root, path, "p-%d" % k, 120 + 10 * k)
                eq((code, out), (0, ""))
                eq(len(c.spooled_receipts()), 1)
        finally:
            try:
                lock.execute("ROLLBACK")
            except sqlite3.Error:
                pass
            lock.close()
        code, _, _ = c.pa("nightly", "--no-backup", now=stamp(600) + "Z")
        eq(code, 0)
        eq(len(c.rows(c.common_db(), "SELECT id FROM receipts WHERE hook = 'prompt' AND items LIKE '%LH-D2%'")), 1)
        eq(len(c.receipts_of("LH-D2")), 1)
        eq(plain(c.deliveries_of("LH-D2")), [{"chain": SID, "cycle": 1, "form": "full", "hook": "prompt"}])
        eq(c.spool_files(), [])
