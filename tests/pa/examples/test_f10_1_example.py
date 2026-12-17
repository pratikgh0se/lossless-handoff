"""Example test of step 1 of f10-delivery-gaps (contract clauses G1-A to G1-C; rulings F10-1, F10-2).

A read of the prompt hook that finds its project file locked waits 40 ms, not 200 ms (LLD 1.2, note F1506).
The hook then prints nothing for this prompt, exits 0, keeps the owner input and logs one
`prompt_skipped` line with why `read_busy`. It logs no `error` line. The next prompt delivers the item.

The lock: a lock that stops a read also stops the start-up of every pa process, so the test takes it
after the start-up of the hook. The hook reads its stdin after its start-up, so the test starts the
hook with an open stdin pipe, waits, takes the lock and then writes the stdin.
"""
import hashlib
import json
import os
import sqlite3
import subprocess
import time
import unittest

from pa_harness import PaCase

SID = "sess-f10-0001"
HEAD = "[Plot Armor] changes from other chats · "
ROUNDS = 5       # locked prompt hooks of the test
BOOT = 0.5       # seconds that the test gives the start-up of a hook before it takes the lock
LIMIT = 0.150    # seconds: the fastest locked hook, from the stdin write to the exit, is under this


def content_hash(fields, hold=0, rev=1):
    """fields is (kind, text, why, priority, status)."""
    raw = "%s|%s|%s|%s|%s|%d|%d" % (*fields, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def stamp(second):
    """A time of the fixed day: 10:00:00 plus `second` seconds."""
    return "2026-12-02T10:%02d:%02d" % (second // 60, second % 60)


def read_lock(path):
    """Lock a store file so that no other connection can read it. Returns the connection that holds the lock."""
    con = sqlite3.connect(path, timeout=10, isolation_level=None)
    if con.execute("PRAGMA journal_mode").fetchone()[0].lower() == "wal":
        con.execute("PRAGMA locking_mode=EXCLUSIVE")
        con.execute("BEGIN IMMEDIATE")
        con.execute("CREATE TABLE IF NOT EXISTS f10_lock (x)")
    else:
        con.execute("BEGIN EXCLUSIVE")
    probe = sqlite3.connect(path, timeout=0)
    try:
        probe.execute("SELECT count(*) FROM entries").fetchall()
    except sqlite3.OperationalError:
        return con
    finally:
        probe.close()
    con.close()
    raise AssertionError("the lock does not stop a read")


def read_unlock(con):
    con.execute("ROLLBACK")
    con.close()


class F10Step1Example(PaCase):
    def live(self):
        """The test writes config.json with mode live before the first pa run (S2 ruling T1)."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

    def fixture(self):
        """A live chat of the project LH whose session got its start block at 10:01:00."""
        self.live()
        self.root = self.git_root("lossless-handoff")
        self.db = self.seed_project(self.root, "LH", 2)
        self.path = self.transcript(SID, [self.typed_record(SID, self.root, "hello there", "p0", "u0")])
        stdin = json.dumps({"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=self.root, stdin=stdin, now=stamp(60) + "Z",
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        self.assertIn("[Plot Armor]", json.loads(out)["hookSpecificOutput"]["additionalContext"])

    def entry(self, num, text, changed):
        """An important rule that another chat saved at the time `changed`. Returns its line of the block."""
        why = "reason %d" % num
        self.seed_entry(self.db, "LH-D%d" % num, 2, num, text, kind="rule", priority="important", why=why,
                        created_at=changed, changed_at=changed, changed_chain="other-chain",
                        content_hash=content_hash(("rule", text, why, "important", "active")))
        return "- LH-D%d [rule, important] %s | why: %s" % (num, text, why)

    def stdin_of(self, n):
        """The typed record of prompt n and the stdin of its hook."""
        text = "go on %d" % n
        self.transcript(SID, [self.typed_record(SID, self.root, text, "q%d" % n, "uq%d" % n)])
        return json.dumps({"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                           "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": "q%d" % n})

    def locked_prompt(self, n, second):
        """One prompt hook whose project file is read-locked after its start-up.

        Returns (exit code, stdout, seconds from the stdin write to the exit).
        """
        proc = subprocess.Popen([self.bin, "hook", "prompt"], cwd=self.root,
                                env=self.env(stamp(second) + "Z", CLAUDE_CODE_ENTRYPOINT="cli"),
                                stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        data = self.stdin_of(n).encode("utf-8")
        time.sleep(BOOT)  # the start-up of the hook ends; the hook now waits for its stdin
        lock = read_lock(self.db)
        try:
            began = time.perf_counter()
            out, _ = proc.communicate(data, timeout=30)
            took = time.perf_counter() - began
        finally:
            read_unlock(lock)
        return proc.returncode, out.decode("utf-8"), took

    def check_skip_log(self, new):
        """G1-B: the skip is logged once per hook, and it is not an error."""
        hooks = [e for e in new if e.get("ev") == "hook" and e.get("event") == "prompt"]
        self.assertEqual([e.get("result") for e in hooks], ["empty"] * ROUNDS)
        self.assertEqual([e for e in new if e.get("ev") == "error"], [])
        skipped = [e for e in new if e.get("ev") == "prompt_skipped"]
        self.assertEqual(len(skipped), ROUNDS)
        for e in skipped:
            self.assertEqual((e.get("why"), e.get("sid"), e.get("chain"), e.get("cycle"), e.get("items")),
                             ("read_busy", SID, SID, 1, []))

    def check_no_receipt(self, common):
        """G1-B: no receipt and no delivery row; the owner inputs are stored."""
        self.assertEqual(self.rows(common, "SELECT id FROM receipts WHERE hook = 'prompt'"), [])
        self.assertEqual(self.rows(common, "SELECT item FROM deliveries WHERE hook = 'prompt'"), [])
        stored = self.rows(common, "SELECT source_id FROM owner_inputs WHERE source_id LIKE 'prompt:q%' "
                                   "ORDER BY source_id")
        self.assertEqual([r["source_id"] for r in stored], ["prompt:q%d" % n for n in range(ROUNDS)])

    def check_next_prompt(self, common, line):
        """G1-C: with the file free again, the next prompt delivers the entry."""
        code, out, _ = self.pa("hook", "prompt", cwd=self.root, stdin=self.stdin_of(9), now=stamp(300) + "Z",
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        block = json.loads(out)["hookSpecificOutput"]["additionalContext"]
        marker = block.split("\n")[0][len(HEAD):]
        self.assertEqual(block, HEAD + marker + "\n\n" + line)
        receipts = self.rows(common, "SELECT marker, items FROM receipts WHERE hook = 'prompt'")
        self.assertEqual([(r["marker"], [i[0] for i in json.loads(r["items"])]) for r in receipts],
                         [(marker, ["LH-D1"])])
        self.assertEqual(len([e for e in self.events() if e.get("ev") == "prompt_skipped"]), ROUNDS)

    def test_f10_1_a_locked_read_waits_40_ms_and_skips_the_prompt(self):
        self.fixture()
        line = self.entry(1, "rotate the access logs weekly", stamp(120) + ".000Z")
        before = len(self.events())
        times = []
        for n in range(ROUNDS):
            code, out, took = self.locked_prompt(n, 180 + 10 * n)
            self.assertEqual((code, out), (0, ""), "a locked read prints nothing and exits 0")
            times.append(took)
        self.check_skip_log(self.events()[before:])
        common = self.common_db()
        self.check_no_receipt(common)
        # G1-A: the wait is 40 ms. A wait of 200 ms gives at least 0.2 s in every round.
        self.assertLess(min(times), LIMIT, "the fastest locked hook took %.3f s" % min(times))
        self.check_next_prompt(common, line)


if __name__ == "__main__":
    unittest.main()
