"""Example test of step 1 of f19-spool-trust (contract clauses K1-A, K1-B, K1-D, K1-E, K1-G; rulings F19-1 to F19-4, F19-8).

A hook counts a spooled receipt only when the spool replay would accept its file (LLD I11, 2.1; N5, N6).
The common file is write-locked, so the prompt hook cannot replay the spool and must read it.

1. A planted spool file whose receipt has a delivery row of another receipt is refused by the replay.
   The prompt hook does not count it: it prints the entry that the receipt names. It moves and deletes
   nothing. After the lock is free, the next hook moves the file to spool/bad/.
2. A planted start receipt with a cycle of 2 above the stored cycle is refused by the replay.
   The prompt hook keeps the cycle and the start time of the store.
3. A planted valid file still counts, also when a session record of the file makes a new chain and a
   receipt of that chain follows it: the prompt hook prints nothing, and the replay accepts the file.
4. A start hook under the lock whose block has no item spools a receipt with "deliveries": []. The
   prompt hook counts it, and the replay accepts its file.

The write lock: a second connection to stores/common.db that runs BEGIN IMMEDIATE and holds it.
Readers go on (WAL), so every pa process starts and reads. No sleep is needed.
"""
import hashlib
import json
import os
import sqlite3
import unittest

from pa_harness import PaCase, mode

SID = "sess-f19-0001"
HEAD = "[Plot Armor] changes from other chats · "


def content_hash(fields, hold=0, rev=1):
    """fields is (kind, text, why, priority, status)."""
    raw = "%s|%s|%s|%s|%s|%d|%d" % (*fields, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def stamp(second):
    """A time of the fixed day: 10:00:00 plus `second` seconds."""
    return "2026-12-02T10:%02d:%02d" % (second // 60, second % 60)


def ms(second):
    """The same time in the store format."""
    return stamp(second) + ".000Z"


class F19Step1Example(PaCase):
    serial = 0

    # ---- the chat -------------------------------------------------------------
    def live(self):
        """The test writes config.json with mode live before the first pa run (S2 ruling T1)."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

    def entry(self, num, text, changed):
        """An important rule that another chat saved at the time `changed`. Returns (its line, its hash)."""
        why = "reason %d" % num
        digest = content_hash(("rule", text, why, "important", "active"))
        self.seed_entry(self.db, "LH-D%d" % num, 2, num, text, kind="rule", priority="important", why=why,
                        created_at=changed, changed_at=changed, changed_chain="other-chain", content_hash=digest)
        return "- LH-D%d [rule, important] %s | why: %s" % (num, text, why), digest

    def fixture(self, entries=True):
        """A live chat of the project LH: its start block of 10:01:00 delivered LH-D1; chain = SID, cycle 1.

        With entries=False the project has no entry, so each start block has no item.
        """
        self.live()
        self.root = self.git_root("lossless-handoff")
        self.db = self.seed_project(self.root, "LH", 2)
        if entries:
            self.entry(1, "run the linter before each commit", "2026-12-02T09:00:00.000Z")
        self.path = self.transcript(SID, [self.typed_record(SID, self.root, "hello there", "p0", "u0")])
        block = self.start(60, "startup")
        self.assertEqual("LH-D1" in block, entries)

    def start(self, second, source):
        """A session-start hook of the chat at 10:00:00 + second. Returns the printed start block."""
        stdin = json.dumps({"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                            "hook_event_name": "SessionStart", "source": source})
        code, out, _ = self.pa("hook", "session-start", cwd=self.root, stdin=stdin, now=stamp(second) + "Z",
                               CLAUDE_CODE_ENTRYPOINT="cli", PA_NO_LAUNCHD="1")
        self.assertEqual(code, 0)
        obj = json.loads(out)["hookSpecificOutput"]
        self.assertEqual(obj["hookEventName"], "SessionStart")
        return obj["additionalContext"]

    def prompt(self, n, second):
        """Prompt n of the chat at 10:00:00 + second. Returns the printed block, "" for 0 bytes."""
        text = "go on %d" % n
        self.transcript(SID, [self.typed_record(SID, self.root, text, "q%d" % n, "uq%d" % n, ts=ms(second))])
        stdin = json.dumps({"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                            "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": "q%d" % n})
        code, out, _ = self.pa("hook", "prompt", cwd=self.root, stdin=stdin, now=stamp(second) + "Z",
                               CLAUDE_CODE_ENTRYPOINT="cli", PA_NO_LAUNCHD="1")
        self.assertEqual(code, 0)
        if out == "":
            return ""
        obj = json.loads(out)["hookSpecificOutput"]
        self.assertEqual(obj["hookEventName"], "UserPromptSubmit")
        return obj["additionalContext"]

    # ---- the write lock ---------------------------------------------------------
    def write_lock(self):
        """Hold the write lock of the common file. Returns the connection; write_unlock ends it."""
        con = sqlite3.connect(self.common_db(), timeout=10, isolation_level=None)
        con.execute("BEGIN IMMEDIATE")
        self.addCleanup(con.close)
        return con

    def write_unlock(self, con):
        con.execute("ROLLBACK")
        con.close()

    # ---- the spool ---------------------------------------------------------------
    def uid(self):
        """A 26-char ULID that sorts before every ULID of the fixed day."""
        F19Step1Example.serial += 1
        return "01%024d" % F19Step1Example.serial

    def spool_dir(self, bad=False):
        folder = os.path.join(self.home, "spool")
        return os.path.join(folder, "bad") if bad else folder

    def plant(self, records):
        """Write one spool file (mode 0600) with a ULID name. Returns (name, bytes)."""
        name = self.uid() + ".json"
        data = json.dumps(records).encode("utf-8")
        os.makedirs(self.spool_dir(), mode=0o700, exist_ok=True)
        path = os.path.join(self.spool_dir(), name)
        with open(path, "wb") as f:
            f.write(data)
        os.chmod(path, 0o600)
        return name, data

    def spool(self, bad=False):
        folder = self.spool_dir(bad)
        return sorted(n for n in os.listdir(folder) if n.endswith(".json")) if os.path.isdir(folder) else []

    def written(self, planted):
        """The receipt payloads of the spool files that the hooks wrote (not the planted files)."""
        found = []
        for name in self.spool():
            if name in planted:
                continue
            with open(os.path.join(self.spool_dir(), name), encoding="utf-8") as f:
                found += [r["payload"] for r in json.load(f) if r["type"] == "receipt"]
        return found

    def receipt(self, hook="prompt", cycle=1, **opts):
        """A valid receipt record (N5 rule 6) with one delivery row per (item, hash); `delivery` changes each row.

        opts: chain and sid (default SID), second (default 100), items (default none), delivery (default none).
        """
        chain, sid = opts.get("chain", SID), opts.get("sid", SID)
        items, delivery = opts.get("items", ()), opts.get("delivery")
        rid, at = self.uid(), ms(opts.get("second", 100))
        rows = []
        for item, digest in items:
            row = {"chain": chain, "cycle": cycle, "item": item, "content_hash": digest, "form": "full",
                   "hook": hook, "receipt": rid, "ts": at}
            row.update(delivery or {})
            rows.append(row)
        payload = {"id": rid, "ts": at, "hook": hook, "sid": sid, "chain": chain, "cycle": cycle, "project_id": 2,
                   "bytes": 10, "items": json.dumps([[i, "full", "active", "important", 2] for i, _ in items]),
                   "scope": "[2]", "md": "[]", "sha256": "a" * 64, "marker": "PA-R%08x" % F19Step1Example.serial,
                   "deliveries": rows}
        if hook == "start":
            payload.update(source="resume", step=0)
        return {"type": "receipt", "payload": payload}

    def session(self, sid, chain):
        """A session record. With chain = sid for an unknown sid it is valid and makes the chain (N5 rule 4)."""
        return {"type": "session", "payload": {"sid": sid, "chain": chain, "transcript": self.path, "cwd": self.root,
                                               "started_at": ms(100)}}

    def unlock_and_replay(self, lock):
        """Free the lock; the next hook replays every spool file, prints nothing and moves none to spool/bad/."""
        self.write_unlock(lock)
        self.assertEqual(self.prompt(2, 240), "")
        self.assertEqual((self.spool(), self.spool(bad=True)), ([], []))
        self.assertEqual(self.events("spool_bad"), [])

    def cycle(self):
        return self.rows(self.common_db(), "SELECT cycle FROM chains WHERE chain = ?", (SID,))[0]["cycle"]

    # ---- the tests ------------------------------------------------------------------
    def test_f19_1_a_refused_receipt_gives_nothing_and_stays(self):
        self.fixture()
        line, digest = self.entry(2, "rotate the access logs weekly", ms(120))
        lock = self.write_lock()
        # The delivery row names another receipt: the replay refuses the file with why receipt_chain (N6).
        name, data = self.plant([self.receipt(items=[("LH-D2", digest)], delivery={"receipt": "01" + "9" * 24})])
        # K1-A: the receipt does not count, so the hook prints the entry in this cycle.
        block = self.prompt(1, 180)
        self.assertEqual(block.split("\n")[1:], ["", line], "a refused spool file hid the entry")
        self.assertTrue(block.startswith(HEAD))
        own = self.written({name})
        self.assertEqual([(r["hook"], r["cycle"], [i[0] for i in json.loads(r["items"])]) for r in own],
                         [("prompt", 1, ["LH-D2"])])
        # K1-E: the reader moved and deleted nothing, and logged no bad file.
        path = os.path.join(self.spool_dir(), name)
        with open(path, "rb") as f:
            self.assertEqual(f.read(), data)
        self.assertEqual(mode(path), 0o600)
        self.assertEqual(self.spool(bad=True), [])
        self.assertEqual(self.events("spool_bad"), [])
        self.assertEqual(self.rows(self.common_db(), "SELECT item FROM deliveries WHERE item = 'LH-D2'"), [])
        # The hook's own spooled receipt is valid and counts: the entry is not printed again.
        self.assertEqual(self.prompt(2, 190), "")
        self.write_unlock(lock)
        # K1-E: with the lock free, the next hook replays: the planted file moves to spool/bad/, as before.
        self.assertEqual(self.prompt(3, 240), "")
        self.assertEqual(self.spool(), [])
        self.assertEqual(self.spool(bad=True), [name])
        self.assertEqual([(e.get("file"), e.get("why")) for e in self.events("spool_bad")], [(name, "receipt_chain")])
        self.assertEqual(self.rows(self.common_db(), "SELECT hook, cycle, form FROM deliveries WHERE item = 'LH-D2'"),
                         [{"hook": "prompt", "cycle": 1, "form": "full"}])
        self.assertEqual(self.cycle(), 1)

    def test_f19_1_b_refused_start_receipt_moves_no_cycle_and_no_start_time(self):
        self.fixture()
        line, _ = self.entry(2, "rotate the access logs weekly", ms(120))
        lock = self.write_lock()
        # Cycle 3 with a stored cycle of 1: the replay refuses the file with why receipt_cycle (N6).
        name, _ = self.plant([self.receipt(hook="start", cycle=3, second=1800)])
        # K1-B: the start time stays 10:01:00, so the entry of 10:02:00 is a change; the cycle stays 1.
        block = self.prompt(1, 180)
        self.assertEqual(block.split("\n")[1:], ["", line], "a refused start receipt moved the start time")
        self.assertEqual([(r["hook"], r["cycle"]) for r in self.written({name})], [("prompt", 1)])
        self.write_unlock(lock)
        self.assertEqual(self.prompt(2, 240), "")
        self.assertEqual(self.spool(bad=True), [name])
        self.assertEqual([e.get("why") for e in self.events("spool_bad")], ["receipt_cycle"])
        self.assertEqual(self.cycle(), 1)

    def test_f19_1_c_valid_file_counts_also_with_a_chain_that_the_file_makes(self):
        self.fixture()
        _, digest = self.entry(2, "rotate the access logs weekly", ms(120))
        lock = self.write_lock()
        # F19-2: the session record makes the chain sess-f19-0002, so its receipt is valid; the file is valid.
        other = "sess-f19-0002"
        name, _ = self.plant([self.session(other, other), self.receipt(hook="start", chain=other, sid=other),
                              self.receipt(items=[("LH-D2", digest)])])
        # K1-D: the valid receipt of this chain counts: the entry is not printed again in the cycle.
        self.assertEqual(self.prompt(1, 180), "")
        self.assertEqual(self.written({name}), [])
        self.assertEqual(self.spool(bad=True), [])
        # The replay accepts the file: it is deleted, its rows are in the store, nothing is in spool/bad/.
        self.unlock_and_replay(lock)
        self.assertEqual(self.rows(self.common_db(), "SELECT hook, cycle FROM deliveries WHERE item = 'LH-D2'"),
                         [{"hook": "prompt", "cycle": 1}])
        self.assertEqual(self.rows(self.common_db(), "SELECT cycle, provisional FROM chains WHERE chain = ?", (other,)),
                         [{"cycle": 1, "provisional": 1}])

    def test_f19_1_d_start_receipt_of_a_block_with_no_item_is_replayed(self):
        self.fixture(entries=False)
        lock = self.write_lock()
        # F19-8: the start block has no item; its spooled receipt has "deliveries": [] and is valid.
        self.assertTrue(self.start(120, "resume").startswith("[Plot Armor]"))
        own = self.written(set())
        self.assertEqual([(r["hook"], r["cycle"], r["items"], r["deliveries"]) for r in own], [("start", 2, "[]", [])],
                         "the receipt of a block with no item must carry an empty deliveries array")
        # K1-G: the prompt hook counts that receipt: cycle 2, and an entry after its time is a change.
        line, _ = self.entry(2, "rotate the access logs weekly", ms(150))
        self.assertEqual(self.prompt(1, 180).split("\n")[1:], ["", line])
        self.assertEqual([(r["hook"], r["cycle"]) for r in self.written(set())], [("start", 2), ("prompt", 2)])
        # K1-G: the replay accepts both files: the start receipt is in the store, nothing is in spool/bad/.
        self.unlock_and_replay(lock)
        self.assertEqual(self.rows(self.common_db(), "SELECT hook, cycle FROM receipts ORDER BY id"),
                         [{"hook": "start", "cycle": 1}, {"hook": "start", "cycle": 2}, {"hook": "prompt", "cycle": 2}])
        self.assertEqual(self.cycle(), 2)


if __name__ == "__main__":
    unittest.main()
