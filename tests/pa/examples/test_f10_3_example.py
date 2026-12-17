"""Example test of step 3 of f10-delivery-gaps (contract clauses G3-A to G3-D; rulings F10-4, F10-5).

Note F1504: an entry that another chat saves while the start hook of this chat runs was in no block.
- The per-message rule takes an entry whose `changed_at` is after the start receipt time minus 1 s
  (tests a and b; these use the fixed clock of PA_NOW).
- An item that the start block delivered is not printed again (test a).
- `pa save` reads the clock for `changed_at` after it holds the write lock (test c; real clock, no PA_NOW).
"""
import datetime
import hashlib
import json
import os
import sqlite3
import subprocess
import time
import unittest

from pa_harness import PaCase

SID = "sess-f10-0003"
OTHER = "sess-f10-other"
HEAD = "[Plot Armor] changes from other chats · "
SAID = "always rotate nginx access logs weekly"
TEXT = "rotate nginx access logs weekly"
START = "2026-12-02T10:05:01Z"          # PA_NOW of the start hook; its receipt time is 10:05:01.000
INSIDE = "2026-12-02T10:05:00.500Z"     # 0.5 s before the start receipt time: inside the margin
EDGE = "2026-12-02T10:05:00.000Z"       # exactly 1 s before: not inside
LAST = "2026-12-02T10:05:00.001Z"       # the oldest time that is inside


def content_hash(fields, hold=0, rev=1):
    """fields is (kind, text, why, priority, status)."""
    raw = "%s|%s|%s|%s|%s|%d|%d" % (*fields, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def clock():
    """The real UTC time in the format of the store, cut to the millisecond."""
    t = datetime.datetime.now(datetime.timezone.utc)
    return t.strftime("%Y-%m-%dT%H:%M:%S.") + "%03dZ" % (t.microsecond // 1000)


class F10Step3Example(PaCase):
    def live(self):
        """The test writes config.json with mode live before the first pa run (S2 ruling T1)."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)

    def entry(self, db, num, text, changed):
        """An important rule that another chat saved at the time `changed`. Returns its line of the block."""
        why = "reason %d" % num
        self.seed_entry(db, "LH-D%d" % num, 2, num, text, kind="rule", priority="important", why=why,
                        created_at=changed, changed_at=changed, changed_chain="other-chain",
                        content_hash=content_hash(("rule", text, why, "important", "active")))
        return "- LH-D%d [rule, important] %s | why: %s" % (num, text, why)

    def start(self, root, now):
        """The start hook of the chat. Returns its block and the transcript path."""
        path = self.transcript(SID, [self.typed_record(SID, root, "hello there", "p0", "u0")])
        stdin = json.dumps({"session_id": SID, "transcript_path": path, "cwd": root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=root, stdin=stdin, now=now,
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        return json.loads(out)["hookSpecificOutput"]["additionalContext"], path

    def prompt(self, root, path, n, now):
        """One prompt hook of the chat. Returns its block, "" when it prints nothing."""
        text = "go on %d" % n
        self.transcript(SID, [self.typed_record(SID, root, text, "q%d" % n, "uq%d" % n)])
        code, out, _ = self.hook_prompt(SID, root, path, text, "q%d" % n, now=now)
        self.assertEqual(code, 0)
        return json.loads(out)["hookSpecificOutput"]["additionalContext"] if out else ""

    def test_f10_3_a_margin_of_one_second(self):
        self.live()
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)
        root = self.git_root("lossless-handoff")
        db = self.seed_project(root, "LH", 2)
        # In the file before the start hook reads it: the start block delivers it.
        self.entry(db, 1, "keep the changelog current", INSIDE)
        block, path = self.start(root, START)
        self.assertIn("LH-D1", block)
        ts = self.rows(self.common_db(), "SELECT ts FROM receipts WHERE hook = 'start'")
        self.assertEqual(ts, [{"ts": "2026-12-02T10:05:01.000Z"}])
        # Committed after the start hook read the file, with change times before the start receipt time.
        inside = self.entry(db, 2, "rotate the access logs weekly", INSIDE)
        last = self.entry(db, 3, "pin the base image digest", LAST)
        self.entry(db, 4, "review the alert rules monthly", EDGE)

        # G3-A: the two entries inside the margin show, oldest first. The entry at the edge does not.
        # G3-B: the entry that the start block delivered is not printed again.
        first = self.prompt(root, path, 1, "2026-12-02T10:06:00Z")
        marker = first.split("\n")[0][len(HEAD):]
        self.assertEqual(first, HEAD + marker + "\n\n" + last + "\n" + inside)
        # G3-B: once in the cycle.
        self.assertEqual(self.prompt(root, path, 2, "2026-12-02T10:07:00Z"), "")
        rows = self.rows(self.common_db(), "SELECT item, hook FROM deliveries WHERE chain = ? ORDER BY item", (SID,))
        self.assertEqual([(r["item"], r["hook"]) for r in rows],
                         [("LH-D1", "start"), ("LH-D2", "prompt"), ("LH-D3", "prompt")])

    def test_f10_3_b_save_that_races_the_start_block(self):
        self.live()
        root = self.git_root("lossless-handoff")
        # The other chat: its owner input, and a first save so that the project file exists.
        other = self.transcript(OTHER, [self.typed_record(OTHER, root, SAID)])
        self.assertEqual(self.hook_prompt(OTHER, root, other, SAID)[0], 0)
        code, _ = self.pa_json("save", "--kind", "rule", "--text", "keep the changelog current", "--why", "w",
                               "--quote", SAID, "--priority", "important", cwd=root,
                               now="2026-12-02T10:01:00Z", CLAUDE_CODE_SESSION_ID=OTHER)
        self.assertEqual(code, 0)
        db = self.project_db(root)
        # The project file is write-locked. The save of the other chat starts 0.5 s before the start hook and waits.
        blocker = sqlite3.connect(db, isolation_level=None, timeout=5)
        blocker.execute("BEGIN IMMEDIATE")
        proc = subprocess.Popen([self.bin, "save", "--kind", "rule", "--text", TEXT, "--why", "tidy",
                                 "--quote", SAID, "--priority", "important"], cwd=root,
                                env=self.env(INSIDE, CLAUDE_CODE_SESSION_ID=OTHER),
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        try:
            time.sleep(1.0)
            self.assertIsNone(proc.poll(), "the save did not wait for the lock")
            block, path = self.start(root, START)
            self.assertNotIn(TEXT, block)
        finally:
            blocker.execute("ROLLBACK")
            blocker.close()
        out, _ = proc.communicate(timeout=30)
        saved = json.loads(out)
        self.assertEqual((proc.returncode, saved["status"], saved["hold"]), (0, "proposed", 0))
        row = self.rows(db, "SELECT changed_at, changed_chain FROM entries WHERE id = ?", (saved["id"],))
        self.assertEqual(row, [{"changed_at": INSIDE, "changed_chain": OTHER}])

        # G3-C: the entry shows in a per-message block of the cycle, once.
        line = "- %s [rule, important] %s (proposed)" % (saved["id"], TEXT)
        blocks = [self.prompt(root, path, n, "2026-12-02T10:%02d:00Z" % (5 + n)) for n in (1, 2)]
        self.assertNotEqual(blocks[0], "", "the entry of the other chat is in no block of the cycle")
        marker = blocks[0].split("\n")[0][len(HEAD):]
        self.assertEqual(blocks, [HEAD + marker + "\n\n" + line, ""])

    def test_f10_3_c_save_stamps_after_the_lock(self):
        """Real clock: no run of this test has PA_NOW."""
        self.live()
        root = self.git_root("lossless-handoff")
        env = self.env(CLAUDE_CODE_SESSION_ID=OTHER, CLAUDE_CODE_ENTRYPOINT="cli")
        del env["PA_NOW"]

        def run(*args, stdin=""):
            return subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                                  cwd=root, env=env, timeout=30)

        # The typed record has the real time: the hook row and its record match inside 5 s (LLD 4.3).
        other = self.transcript(OTHER, [self.typed_record(OTHER, root, SAID, ts=clock())])
        hook = json.dumps({"session_id": OTHER, "transcript_path": other, "cwd": root,
                           "hook_event_name": "UserPromptSubmit", "prompt": SAID, "prompt_id": "p1"})
        self.assertEqual(run("hook", "prompt", stdin=hook).returncode, 0)
        first = run("save", "--kind", "rule", "--text", "keep the changelog current", "--why", "w",
                    "--quote", SAID, "--priority", "important")
        self.assertEqual(first.returncode, 0, first.stdout + first.stderr)
        db = self.project_db(root)
        blocker = sqlite3.connect(db, isolation_level=None, timeout=5)
        blocker.execute("BEGIN IMMEDIATE")
        proc = subprocess.Popen([self.bin, "save", "--kind", "rule", "--text", TEXT, "--why", "tidy",
                                 "--quote", SAID, "--priority", "important"], cwd=root, env=env,
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        try:
            time.sleep(1.5)
            self.assertIsNone(proc.poll(), "the save did not wait for the lock")
            # The clock of the test at the moment before the lock ends, cut to the millisecond.
            freed = clock()
        finally:
            blocker.execute("ROLLBACK")
            blocker.close()
        out, _ = proc.communicate(timeout=30)
        self.assertEqual(proc.returncode, 0)
        saved = json.loads(out)
        row = self.rows(db, "SELECT changed_at FROM entries WHERE id = ?", (saved["id"],))[0]
        # G3-D: the save got the lock after `freed`, so a clock read after the lock is not before it.
        self.assertGreaterEqual(row["changed_at"], freed)


if __name__ == "__main__":
    unittest.main()
