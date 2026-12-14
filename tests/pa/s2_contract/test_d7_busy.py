"""Step 7: the locked common file, spooled receipts, parallel chats and time budgets."""
import json
import os
import sqlite3
import stat
import statistics
import subprocess
import sys
import time
import unittest
import uuid

from s2_helper import CHANGES_HEAD, DAY, PROMPT_MAX, START_MAX, T0, Case, at, change_line, sha, size, stamp

OTHER = "0ther000-1111-2222-3333-444455556666"


class Busy(Case):
    def fixture(self):
        self.live()
        self.p = self.project("PA")
        self.crit = self.entry(self.p, 1, "Critical rule", priority="critical", why="w")
        self.sess = self.session(self.p.root)
        self.first = self.open_chain(self.sess)

    def add(self, num, when, text):
        return self.entry(self.p, num, text, changed=when, chain=OTHER)

    def records(self, path):
        with open(path, encoding="utf-8") as f:
            data = json.load(f)
        self.assertIsInstance(data, list)
        return data

    def spooled_receipts(self):
        return [r["payload"] for path in self.spool() for r in self.records(path) if r["type"] == "receipt"]

    def spooled_as(self, block, hook, cycle, new_files):
        self.assertEqual(len(new_files), 1)
        path = new_files[0]
        self.assertRegex(os.path.basename(path), r"^[0-9A-HJKMNP-TV-Z]{26}\.json$")
        self.assertEqual(stat.S_IMODE(os.stat(path).st_mode), 0o600)
        found = [r["payload"] for r in self.records(path) if r["type"] == "receipt"]
        self.assertEqual(len(found), 1)
        p = found[0]
        self.assertEqual((p["hook"], p["cycle"], p["marker"], p["bytes"], p["sha256"], p["chain"]),
                         (hook, cycle, self.marker_of(block), size(block), sha(block), self.sess.sid))
        items = p["items"] if isinstance(p["items"], list) else json.loads(p["items"])
        self.assertEqual(sorted(d["item"] for d in p["deliveries"]), sorted(i[0] for i in items))
        for d in p["deliveries"]:
            for key in ("chain", "cycle", "content_hash", "form", "hook", "receipt", "ts"):
                self.assertIn(key, d)
        return p

    def no_repeats(self):
        seen = set()
        for r in self.receipts():
            for item in json.loads(r["items"]):
                key = (r["chain"], r["cycle"], item[0])
                self.assertNotIn(key, seen)
                seen.add(key)


class Spool(Busy):
    def test_d7_a_locked_start_hook_spools_and_prints(self):
        self.fixture()
        lock = self.lock_store(self.common)
        before, receipts = self.spool(), self.receipts()
        began = time.monotonic()
        block = self.start_block(self.sess, at(100), "resume")
        self.assertLess(time.monotonic() - began, 5)
        self.assertIn(self.crit["id"], block)
        self.spooled_as(block, "start", 2, sorted(set(self.spool()) - set(before)))
        self.assertEqual(self.hook_lines("session-start")[-1].get("result"), "spooled")
        self.assertEqual(self.receipts(), receipts)
        self.assertEqual(self.cycle(self.sess.sid), 1)
        lock.execute("ROLLBACK")

    def test_d7_a_locked_prompt_hook_spools_and_prints(self):
        self.fixture()
        new = self.add(2, at(60), "Important news")
        lock = self.lock_store(self.common)
        before, receipts = self.spool(), self.receipts()
        block = self.prompt_block(self.sess, at(100))
        self.assertIn(change_line(new), block.split("\n"))
        self.spooled_as(block, "prompt", 1, sorted(set(self.spool()) - set(before)))
        self.assertEqual(self.hook_lines("prompt")[-1].get("result"), "spooled")
        self.assertEqual(self.receipts(), receipts)
        self.assertEqual(self.cycle(self.sess.sid), 1)
        lock.execute("ROLLBACK")

    def test_d7_b_replay_is_complete_and_idempotent(self):
        self.fixture()
        lock = self.lock_store(self.common)
        started = self.start_block(self.sess, at(100), "resume")
        self.add(2, at(200), "Important news")
        prompted = self.prompt_block(self.sess, at(300))
        saved = {}
        for path in self.spool():
            with open(path, "rb") as f:
                saved[path] = f.read()
        lock.execute("ROLLBACK")
        self.nightly(at(400))
        for block in (started, prompted):
            r = self.receipt_of(block)
            self.assertEqual(r["cycle"], 2)
            self.assertEqual(sorted(d["item"] for d in self.deliveries(r["id"])),
                             sorted(i[0] for i in json.loads(r["items"])))
        self.assertEqual(self.cycle(self.sess.sid), 2)
        self.assertEqual(self.spool(), [])
        self.assertTrue(self.logs("spool_replay"))

        def rows():
            return {t: sorted(repr(r) for r in self.sql(self.common, "SELECT * FROM %s" % t))
                    for t in ("receipts", "deliveries", "chains")}

        before = rows()
        for path, data in saved.items():
            with open(path, "wb") as f:
                f.write(data)
            os.chmod(path, 0o600)
        self.nightly(at(500))
        self.assertEqual(rows(), before)
        self.assertEqual(self.spool(), [])

    def test_d7_c_spooled_receipts_are_not_repeated(self):
        self.fixture()
        q = self.question(self.p, 2, self.sess.sid, asked=at(50))
        lock = self.lock_store(self.common)
        started = self.start_block(self.sess, at(100), "resume")
        self.assertIn(q["id"], started)
        new = self.add(3, at(200), "Important news")
        block = self.prompt_block(self.sess, at(300))
        self.assertIn(change_line(new), block.split("\n"))
        self.assertNotIn(q["id"], block)
        prompts = [p for p in self.spooled_receipts() if p["hook"] == "prompt"]
        self.assertEqual([(p["cycle"], p["marker"]) for p in prompts], [(2, self.marker_of(block))])
        self.silent(self.prompt(self.sess, at(400)))
        lock.execute("ROLLBACK")
        self.nightly(at(500))
        self.receipt_of(started)
        self.receipt_of(block)
        self.no_repeats()

    def test_d7_a_second_spooled_start_takes_the_next_cycle(self):
        self.fixture()
        lock = self.lock_store(self.common)
        second = self.start_block(self.sess, at(100), "resume")
        third = self.start_block(self.sess, at(200), "resume")
        cycles = {p["marker"]: p["cycle"] for p in self.spooled_receipts()}
        self.assertEqual((cycles.get(self.marker_of(second)), cycles.get(self.marker_of(third))), (2, 3))
        lock.execute("ROLLBACK")
        self.nightly(at(300))
        self.assertEqual(self.cycle(self.sess.sid), 3)
        self.assertEqual((self.receipt_of(second)["cycle"], self.receipt_of(third)["cycle"]), (2, 3))

    def test_d7_e_locked_and_unknown_session_is_deferred(self):
        self.fixture()
        other = self.session(self.p.root)
        lock = self.lock_store(self.common)
        self.silent(self.start(other, at(100)))
        self.assertEqual(self.hook_lines("session-start")[-1].get("result"), "deferred")
        lock.execute("ROLLBACK")


class Parallel(Busy):
    def run_all(self, jobs, event):
        children = [self.spawn(args, now, stdin=stdin, cwd=self.p.root, entry="cli") for args, now, stdin in jobs]
        blocks = []
        for child in children:
            out, _ = child.communicate(timeout=30)
            proc = subprocess.CompletedProcess([], child.returncode, out, b"")
            blocks.append(self.decode(proc, event))
        return blocks

    def test_d7_d_parallel_chats(self):
        self.live()
        self.p = self.project("PA")
        self.entry(self.p, 1, "Critical rule", priority="critical")
        chats = [self.session(self.p.root) for _ in range(8)]
        for n, chat in enumerate(chats):
            self.start_block(chat, at(n))
        started = self.run_all([(["hook", "session-start"], at(100),
                                 self.hook_input(c, "SessionStart", source="resume")) for c in chats],
                               "SessionStart")
        new = self.add(2, at(200), "Important news")
        prompted = self.run_all([(["hook", "prompt"], at(300), self.prompt_input(c, at(300), "carry on"))
                                 for c in chats], "UserPromptSubmit")
        for block in prompted:
            self.assertIn(change_line(new), block.split("\n"))
        self.nightly(at(400))
        for block in started + prompted:
            self.receipt_of(block)
        self.assertEqual(self.spool(), [])
        self.assertEqual([self.cycle(c.sid) for c in chats], [2] * 8)
        self.no_repeats()


class Speed(Busy):
    def seed(self):
        self.live()
        self.p = self.project("PA")
        entries, kinds = [], ("rule", "decision", "task", "dead_end")
        for num in range(1, 5001):
            text = "stored item %04d about subject %d and topic %d" % (num, num % 97, num % 31)
            if num <= 10:
                kw = dict(priority="critical")
            elif num <= 2980:
                kw = dict(priority=("important", "normal")[num % 2], kind=kinds[num % 4],
                          status="proposed" if num % 9 == 0 else "active")
            elif num <= 3000:
                kw = dict(priority="important", kind="handoff", trust="claude", origin="handoff")
            else:
                kw = dict(priority="normal", status="archived")
            entries.append(self.make_entry(self.p, num, text, changed=at(-(1 + num % 40) * DAY), **kw))
        con = sqlite3.connect(self.p.path, timeout=10)
        con.executemany(self.ENTRY_SQL, [self._entry_row(e) for e in entries])
        con.executemany("INSERT INTO handoff_notes (entry_id,title,done_so_far,next_step,state,author_chain) "
                        "VALUES (?,?,?,?,?,?)",
                        [(e["id"], "note", "started", "continue", "open", OTHER) for e in entries[2980:3000]])
        con.commit()
        con.close()
        self.sess = self.session(self.p.root)
        rows = []
        for n in range(50000):
            chain = self.sess.sid if n % 250 == 0 else "chain-%d" % (n % 100)
            words = "please look at subject %d and topic %d" % (n % 97, n % 31)
            rows.append(("tx:%s" % uuid.uuid4(), chain, chain, "typed", words, sha(words),
                         stamp(at(-3600 - n)), 1))
        con = sqlite3.connect(self.common, timeout=10)
        con.executemany("INSERT INTO owner_inputs (source_id,sid,chain,kind,words,text_sha,ts,confirmed) "
                        "VALUES (?,?,?,?,?,?,?,?)", rows)
        con.commit()
        con.close()
        self.start_block(self.sess, T0)
        for e in entries[100:105]:
            self.change(e, at(60), chain=OTHER, priority="important")
        self.spare = [e for e in entries[10:2980] if e["priority"] == "normal" and e["status"] == "active"
                      and e not in entries[100:105]]
        self.turns = 0

    def timed(self, command, env, stdin=b""):
        began = time.perf_counter()
        proc = subprocess.run(command, input=stdin, cwd=self.p.root, env=env, stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE, timeout=30)
        return time.perf_counter() - began, proc

    def turn(self):
        n, self.turns = self.turns, self.turns + 1
        now = at(120 + 10 * n)
        env = self.env(now, entry="cli")
        pa = self.binary()
        ref, proc = self.timed([sys.executable, "-c", "pass"], env)
        self.assertEqual(proc.returncode, 0)
        noop, proc = self.timed([pa, "noop-baseline"], env)
        self.assertEqual(proc.returncode, 2)
        start, proc = self.timed([pa, "hook", "session-start"], env,
                                 self.hook_input(self.sess, "SessionStart", source="resume"))
        self.assertLessEqual(size(self.decode(proc, "SessionStart")), START_MAX)
        fresh = self.spare.pop(0)
        self.change(fresh, at(123 + 10 * n), chain=OTHER, priority="important")
        later = at(126 + 10 * n)
        stdin = self.prompt_input(self.sess, later, "carry on please")
        prompt, proc = self.timed([pa, "hook", "prompt"], self.env(later, entry="cli"), stdin)
        block = self.decode(proc, "UserPromptSubmit")
        self.assertEqual(block.split("\n")[1:], ["", change_line(fresh)])
        self.assertTrue(block.startswith(CHANGES_HEAD))
        self.assertLessEqual(size(block), PROMPT_MAX)
        return ref, noop, start, prompt

    def test_d7_f_time_budgets(self):
        self.seed()
        for _ in range(3):
            self.turn()
        met = False
        for _ in range(5):
            ref, noop, start, prompt = (statistics.median(x) for x in zip(*[self.turn() for _ in range(20)]))
            if noop <= 4 * ref and start - noop <= 0.6 and prompt - noop <= 0.1:
                met = True
                break
        self.assertTrue(met)


if __name__ == "__main__":
    unittest.main()
