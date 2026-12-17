"""Step 3 (G3-A to G3-E): margin of 1 s for the per-message rule; writers stamp changed_at after the lock."""
import json
import sqlite3
import subprocess
import time

from f10_helper import F10Case, HEAD, clock

SID = "sess-g3-0001"
OTHER = "sess-g3-other"
SAID = "always rotate nginx access logs weekly"
TEXT = "rotate nginx access logs weekly"
START = "2026-12-02T10:05:01Z"          # PA_NOW of the start hook; receipt time 10:05:01.000
S_MINUS = {60000: "2026-12-02T10:04:01.000Z", 1000: "2026-12-02T10:05:00.000Z",
           999: "2026-12-02T10:05:00.001Z", 500: "2026-12-02T10:05:00.500Z"}
AFTER = "2026-12-02T10:05:31.000Z"


class G3(F10Case):
    def test_g3_a_b_margin_is_one_second_strict_and_one_print_per_cycle(self):
        self.live()
        self.root = self.git_root()
        self.db = self.seed_project(self.root, "LH", 2)
        # (B1) in the file before the start hook, inside the margin: the start block delivers it.
        self.add_important(self.db, 1, "keep the changelog current", S_MINUS[500])
        block, path = self.start(SID, self.root, START)
        self.assertIn("LH-D1", block)
        # Committed after the start hook read the file.
        l2 = self.add_important(self.db, 2, "rotate the access logs weekly", S_MINUS[500])
        l3 = self.add_important(self.db, 3, "pin the base image digest", S_MINUS[999])
        self.add_important(self.db, 4, "review the alert rules monthly", S_MINUS[1000])
        self.add_important(self.db, 5, "prune the stale branches", S_MINUS[60000])
        first = self.prompt(SID, self.root, path, 1, "2026-12-02T10:06:00Z")
        self.assertEqual(first, HEAD + self.marker_of(first) + "\n\n" + l3 + "\n" + l2)
        # (B2) once in the cycle.
        self.assertEqual(self.prompt(SID, self.root, path, 2, "2026-12-02T10:07:00Z"), "")
        # An entry changed after the start receipt time shows as before.
        l6 = self.add_important(self.db, 6, "tag the release builds", AFTER)
        third = self.prompt(SID, self.root, path, 3, "2026-12-02T10:08:00Z")
        self.assertEqual(third, HEAD + self.marker_of(third) + "\n\n" + l6)
        rows = self.rows(self.common_db(), "SELECT item, hook FROM deliveries WHERE chain = ? ORDER BY item",
                         (SID,))
        self.assertEqual([(r["item"], r["hook"]) for r in rows],
                         [("LH-D1", "start"), ("LH-D2", "prompt"), ("LH-D3", "prompt"), ("LH-D6", "prompt")])

    def other_chat_first_save(self, root, now_hook="2026-12-02T10:00:00Z", **extra):
        other = self.transcript(OTHER, [self.typed_record(OTHER, root, SAID)])
        code, out, _ = self.pa("hook", "prompt", cwd=root, now=now_hook, CLAUDE_CODE_ENTRYPOINT="cli",
                               stdin=self.prompt_stdin(OTHER, root, other, SAID, "p1"), **extra)
        # R4-2: the other chat may get a deferred start block; only the exit code matters here.
        self.assertEqual(code, 0)

    def test_g3_c_e_save_that_races_the_start_block(self):
        self.live(make_common=False)
        root = self.git_root()
        self.other_chat_first_save(root)
        code, _, _ = self.pa("save", "--kind", "rule", "--text", "keep the changelog current", "--why", "w",
                             "--quote", SAID, "--priority", "important", cwd=root,
                             now="2026-12-02T10:01:00Z", CLAUDE_CODE_SESSION_ID=OTHER)
        self.assertEqual(code, 0)
        db = self.project_db(root)
        blocker = sqlite3.connect(db, isolation_level=None, timeout=5)
        blocker.execute("BEGIN IMMEDIATE")
        proc = subprocess.Popen([self.bin, "save", "--kind", "rule", "--text", TEXT, "--why", "tidy",
                                 "--quote", SAID, "--priority", "important"], cwd=root,
                                env=self.env(S_MINUS[500], CLAUDE_CODE_SESSION_ID=OTHER),
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                text=True)
        try:
            time.sleep(1.0)
            self.assertIsNone(proc.poll())
            block, path = self.start(SID, root, START)
            self.assertNotIn(TEXT, block)
        finally:
            blocker.execute("ROLLBACK")
            blocker.close()
        out, _ = proc.communicate(timeout=30)
        saved = json.loads(out)
        self.assertEqual((proc.returncode, saved["status"], saved["hold"]), (0, "proposed", 0))
        row = self.rows(db, "SELECT changed_at FROM entries WHERE id = ?", (saved["id"],))
        self.assertEqual(row, [{"changed_at": S_MINUS[500]}])
        line = "- %s [rule, important] %s (proposed)" % (saved["id"], TEXT)
        first = self.prompt(SID, root, path, 1, "2026-12-02T10:06:00Z")
        self.assertEqual(first, HEAD + self.marker_of(first) + "\n\n" + line)
        self.assertEqual(self.prompt(SID, root, path, 2, "2026-12-02T10:07:00Z"), "")

    def test_g3_d_save_stamps_after_the_lock(self):
        self.live(make_common=False)
        root = self.git_root()
        extra = {"CLAUDE_CODE_SESSION_ID": OTHER, "CLAUDE_CODE_ENTRYPOINT": "cli"}
        env = self.env(None, **extra)
        self.assertNotIn("PA_NOW", env)

        def run(*args, stdin=""):
            return subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                                  cwd=root, env=env, timeout=30)

        other = self.transcript(OTHER, [self.typed_record(OTHER, root, SAID, ts=clock())])
        hook = self.prompt_stdin(OTHER, root, other, SAID, "p1")
        self.assertEqual(run("hook", "prompt", stdin=hook).returncode, 0)
        first = run("save", "--kind", "rule", "--text", "keep the changelog current", "--why", "w",
                    "--quote", SAID, "--priority", "important")
        self.assertEqual(first.returncode, 0)
        db = self.project_db(root)
        blocker = sqlite3.connect(db, isolation_level=None, timeout=5)
        blocker.execute("BEGIN IMMEDIATE")
        proc = subprocess.Popen([self.bin, "save", "--kind", "rule", "--text", TEXT, "--why", "tidy",
                                 "--quote", SAID, "--priority", "important"], cwd=root, env=env,
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                text=True)
        try:
            time.sleep(1.5)
            self.assertIsNone(proc.poll())
            freed = clock()
        finally:
            blocker.execute("ROLLBACK")
            blocker.close()
        out, _ = proc.communicate(timeout=30)
        self.assertEqual(proc.returncode, 0)
        saved = json.loads(out)
        row = self.rows(db, "SELECT changed_at FROM entries WHERE id = ?", (saved["id"],))[0]
        self.assertGreaterEqual(row["changed_at"], freed)
