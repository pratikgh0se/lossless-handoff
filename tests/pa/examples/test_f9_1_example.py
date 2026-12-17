"""Example test of step 1 of f9-spool-reader (contract clauses R1-A to R1-D; rulings F9-1 to F9-5).

8 prompt hooks of one chain start at the same time, after another chat added one entry.
The entry is printed in exactly 1 block in total, with 1 prompt receipt and 1 delivery row (LLD I11).
A hook that prints nothing exits 0, and a hook that lost the race logs one `prompt_skipped` line.
A single prompt hook prints and records as before, and logs no `prompt_skipped` line.
"""
import hashlib
import json
import os
import subprocess
import time
import unittest

from pa_harness import PaCase

HOOKS = 8    # prompt hooks of one round
ROUNDS = 6   # rounds of one test; each round has one new entry
JUDGED = 4   # rounds that must be judged (ruling F9-5)
SID = "sess-f9-0001"
HEAD = "[Plot Armor] changes from other chats · "

# The child reads the gate pipe until the test closes it, so all hooks of a round start together.
GATED = 'cat "/dev/fd/$1" > /dev/null; exec "$2" hook prompt < "$3"'


def content_hash(fields, hold=0, rev=1):
    """fields is (kind, text, why, priority, status)."""
    raw = "%s|%s|%s|%s|%s|%d|%d" % (*fields, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def stamp(second):
    """A time of the fixed day: 10:00:00 plus `second` seconds."""
    return "2026-12-02T10:%02d:%02d" % (second // 60, second % 60)


class F9Step1Example(PaCase):
    def live(self):
        """The test writes config.json with mode live before the first pa run (S2 ruling T1)."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

    def entry(self, db, num, text, changed):
        """An important rule that another chat saved at the time `changed`. Returns its line of the block."""
        why = "reason %d" % num
        self.seed_entry(db, "LH-D%d" % num, 2, num, text, kind="rule", priority="important", why=why,
                        created_at=changed, changed_at=changed, changed_chain="other-chain",
                        content_hash=content_hash(("rule", text, why, "important", "active")))
        return "- LH-D%d [rule, important] %s | why: %s" % (num, text, why)

    def fixture(self):
        """A live chat of the project LH whose session got its start block at 10:01:00."""
        self.live()
        root = self.git_root("lossless-handoff")
        db = self.seed_project(root, "LH", 2)
        self.entry(db, 1, "Run the linter before each commit", "2026-12-02T09:00:00.000Z")
        path = self.transcript(SID, [self.typed_record(SID, root, "hello there")])
        stdin = json.dumps({"session_id": SID, "transcript_path": path, "cwd": root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=root, stdin=stdin, now=stamp(60) + "Z",
                               CLAUDE_CODE_ENTRYPOINT="cli", PA_NO_LAUNCHD="1")
        self.assertEqual(code, 0)
        self.assertTrue(out, "hook session-start printed nothing in live mode")
        return root, db, path

    def stdin_of(self, root, path, prompt_id, second):
        """Write the transcript record of an owner message. Returns the stdin of its prompt hook."""
        text = "carry on with %s" % prompt_id
        self.transcript(SID, [self.typed_record(SID, root, text, prompt_id=prompt_id, uuid="u-" + prompt_id,
                                                ts=stamp(second) + ".000Z")])
        return json.dumps({"session_id": SID, "transcript_path": path, "cwd": root,
                           "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": prompt_id})

    def race(self, root, path, number, second):
        """Start HOOKS prompt hooks of the session at the same time. Returns [(exit code, stdout)]."""
        gate, release = os.pipe()
        env = self.env(stamp(second) + "Z", CLAUDE_CODE_ENTRYPOINT="cli", PA_NO_LAUNCHD="1")
        children = []
        for k in range(HOOKS):
            feed = os.path.join(self.t, "stdin-%d-%d.json" % (number, k))
            with open(feed, "w", encoding="utf-8") as f:
                f.write(self.stdin_of(root, path, "p-%d-%d" % (number, k), second))
            # pass_fds gives the child the read end only; the write end stays in the test.
            child = subprocess.Popen(["/bin/sh", "-c", GATED, "sh", str(gate), self.bin, feed], cwd=root, env=env,
                                     stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                     pass_fds=(gate,))
            self.addCleanup(self.reap, child)
            children.append(child)
        os.close(gate)
        time.sleep(0.2)    # every child now waits in its read of the gate
        os.close(release)  # end of file for all of them at once
        done = []
        for child in children:
            out, _ = child.communicate(timeout=30)
            done.append((child.returncode, out.decode("utf-8")))
        return done

    def reap(self, child):
        if child.poll() is None:
            child.kill()
        child.communicate()

    def blocks(self, done):
        """The printed blocks of a list of (exit code, stdout). Every hook exits 0 (R1-C)."""
        found = []
        for code, out in done:
            self.assertEqual(code, 0)
            if out == "":
                continue
            obj = json.loads(out)
            self.assertEqual(obj["hookSpecificOutput"]["hookEventName"], "UserPromptSubmit")
            found.append(obj["hookSpecificOutput"]["additionalContext"])
        return found

    def spooled_receipts(self):
        """The receipts that wait in the spool (they count for I11)."""
        folder = os.path.join(self.home, "spool")
        found = []
        for name in sorted(os.listdir(folder)) if os.path.isdir(folder) else []:
            if not name.endswith(".json"):
                continue
            with open(os.path.join(folder, name), encoding="utf-8") as f:
                found += [r["payload"] for r in json.load(f) if r["type"] == "receipt"]
        return found

    def receipts_of(self, item):
        """The prompt receipts, in the store or in the spool, whose items hold the entry."""
        common = self.common_db()
        rows = self.rows(common, "SELECT marker, chain, cycle, items FROM receipts WHERE hook = 'prompt'")
        rows += [p for p in self.spooled_receipts() if p["hook"] == "prompt"]
        return [r for r in rows if item in [i[0] for i in json.loads(r["items"])]]

    def deliveries_of(self, item):
        """The delivery rows of the entry, in the store or in a receipt that waits in the spool."""
        rows = self.rows(self.common_db(), "SELECT chain, cycle, form, hook FROM deliveries WHERE item = ?", (item,))
        return rows + [{"chain": d["chain"], "cycle": d["cycle"], "form": d["form"], "hook": d["hook"]}
                       for p in self.spooled_receipts() for d in p["deliveries"] if d["item"] == item]

    def test_r1_racing_prompt_hooks_print_a_new_entry_once(self):
        root, db, path = self.fixture()
        judged, skipped_before, spooled_before = 0, 0, 0
        for number in range(1, ROUNDS + 1):
            item = "LH-D%d" % (number + 1)
            second = 120 + 60 * number
            line = self.entry(db, number + 1, "Rule number %d of the other chat" % number,
                              stamp(second - 30) + ".000Z")
            done = self.race(root, path, number, second)
            blocks = self.blocks(done)  # R1-C: every hook exits 0, also a hook that prints nothing

            skipped = self.events("prompt_skipped")
            new, skipped_before = skipped[skipped_before:], len(skipped)
            spooled = [e for e in self.events("spool_write") if e.get("type") == "receipt"]
            unjudged, spooled_before = len(spooled) > spooled_before, len(spooled)
            # Every hook logs its one hook line, as before.
            self.assertEqual(len([e for e in self.events("hook") if e.get("event") == "prompt"]), HOOKS * number)
            # R1-B, ruling F9-2: only a hook that printed nothing logs a prompt_skipped line, and it has these fields.
            self.assertLessEqual(len(new), HOOKS - len(blocks), "round %d: prompt_skipped lines" % number)
            for e in new:
                self.assertEqual((e.get("why"), e.get("sid"), e.get("chain"), e.get("cycle"), e.get("items")),
                                 ("already_delivered", SID, SID, 1, [item]))
            if unjudged:
                continue  # ruling F9-5: a receipt went to the spool in this round (the known limit of F9-4)
            judged += 1

            # R1-A: exactly 1 block in total, and it holds the line of the new entry.
            self.assertEqual(len(blocks), 1, "round %d: %d of %d hooks printed a block" % (number, len(blocks), HOOKS))
            self.assertEqual(blocks[0].split("\n")[1:], ["", line])
            # R1-A: 1 prompt receipt holds the entry, and it is the receipt of that block.
            receipts = self.receipts_of(item)
            self.assertEqual(len(receipts), 1, "round %d: prompt receipts of %s" % (number, item))
            self.assertEqual(blocks[0].split("\n")[0], HEAD + receipts[0]["marker"])
            # R1-A: 1 delivery row of the entry.
            self.assertEqual(self.deliveries_of(item), [{"chain": SID, "cycle": 1, "form": "full", "hook": "prompt"}],
                             "round %d: delivery rows of %s" % (number, item))

        self.assertGreaterEqual(judged, JUDGED, "too many rounds with a spooled receipt")
        # R1-B: in the rounds at least one hook lost the race inside its write transaction and logged it.
        self.assertGreaterEqual(skipped_before, 1, "no prompt_skipped line in %d rounds" % ROUNDS)
        # The owner message of every hook is stored: the fix changes only what is printed.
        self.pa("nightly", "--no-backup", now=stamp(3000) + "Z")  # replays what waits in the spool
        self.assertEqual(self.rows(self.common_db(),
                                   "SELECT count(*) AS n FROM owner_inputs WHERE source_id LIKE 'prompt:p-%'"),
                         [{"n": HOOKS * ROUNDS}])

    def test_r1_single_prompt_hook_prints_as_before(self):
        root, db, path = self.fixture()
        line = self.entry(db, 2, "Squash commits before merging", stamp(90) + ".000Z")
        code, out, _ = self.pa("hook", "prompt", cwd=root, stdin=self.stdin_of(root, path, "p-a", 120),
                               now=stamp(120) + "Z", CLAUDE_CODE_ENTRYPOINT="cli", PA_NO_LAUNCHD="1")
        blocks = self.blocks([(code, out)])
        self.assertEqual(len(blocks), 1)
        receipts = self.receipts_of("LH-D2")
        self.assertEqual(len(receipts), 1)
        self.assertEqual(blocks[0], HEAD + receipts[0]["marker"] + "\n\n" + line)
        self.assertEqual(self.deliveries_of("LH-D2"), [{"chain": SID, "cycle": 1, "form": "full", "hook": "prompt"}])

        # The next message with no new change: nothing printed, no new receipt. That is not a lost race.
        code, out, _ = self.pa("hook", "prompt", cwd=root, stdin=self.stdin_of(root, path, "p-b", 180),
                               now=stamp(180) + "Z", CLAUDE_CODE_ENTRYPOINT="cli", PA_NO_LAUNCHD="1")
        self.assertEqual((code, out), (0, ""))
        self.assertEqual(len(self.receipts_of("LH-D2")), 1)
        self.assertEqual(self.events("prompt_skipped"), [])
        self.assertEqual([e.get("result") for e in self.events("hook") if e.get("event") == "prompt"],
                         ["printed", "empty"])


if __name__ == "__main__":
    unittest.main()
