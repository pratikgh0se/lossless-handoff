"""Step 1: the claim lock of the cross-file write (T12). Capture mode."""
import fcntl
import json
import os
import sqlite3
import stat
import subprocess
import time
import unittest
import uuid

from s2_helper import T0, at, rfc, stamp, ulid, Case

TEXTS = [("Deploy releases through the staging server first", "violet umbrella lantern"),
         ("Archive the finance invoices in the yearly folder", "copper walrus teapot")]


class ClaimCase(Case):
    def fixture(self, count=1, popup=True):
        """An interactive chat with `count` flag questions and one pop-up answer for the first."""
        self.root = self.git_repo("proj-claim")
        self.sess = self.session(self.root)
        self.questions = []
        now = 0
        for text, words in TEXTS[:count]:
            self.silent(self.prompt(self.sess, at(now), words))
            proc = self.pa(["save", "--kind", "decision", "--priority", "normal", "--text", text,
                            "--why", "keeps things tidy", "--quote", words], at(now + 5),
                           sid=self.sess.sid, cwd=self.root)
            self.assertEqual(proc.returncode, 0)
            out = json.loads(proc.stdout)
            self.assertIsNotNone(out.get("ask"))
            q = out["ask"]
            q["entry_id"] = out["id"]
            self.questions.append(q)
            now += 10
        row = self.sql(self.common, "SELECT project_key FROM projects WHERE root=?", (self.root,))
        self.assertEqual(len(row), 1)
        self.store = os.path.join(self.home, "stores", row[0]["project_key"] + ".db")
        if popup:
            self.popup(self.questions[0], now)
        self.answer_at = now + 10

    def popup(self, q, now):
        ask = self.pa(["ask", q["question_id"]], at(now), sid=self.sess.sid, cwd=self.root)
        self.assertEqual(ask.returncode, 0)
        tool_input = json.loads(ask.stdout)
        text = tool_input["questions"][0]["question"]
        answers = {text: "Save"}
        base = {"sessionId": self.sess.sid, "cwd": self.root, "entrypoint": "cli"}
        self.record(self.sess, dict(base, type="assistant", uuid=str(uuid.uuid4()), parentUuid=None,
                                    timestamp=stamp(at(now + 1)), message={"role": "assistant", "content": [
                                        {"type": "tool_use", "id": "toolu_pop", "name": "AskUserQuestion",
                                         "input": tool_input}]}))
        response = {"questions": tool_input["questions"], "answers": answers}
        self.record(self.sess, dict(base, type="user", uuid=str(uuid.uuid4()), parentUuid=None,
                                    timestamp=stamp(at(now + 2)), message={"role": "user", "content": [
                                        {"type": "tool_result", "tool_use_id": "toolu_pop", "is_error": False,
                                         "content": "answered"}]},
                                    toolUseResult=dict(response, annotations={})))
        stdin = self.hook_input(self.sess, "PostToolUse", tool_name="AskUserQuestion", tool_use_id="toolu_pop",
                                tool_input=tool_input, tool_response=response)
        self.silent(self.pa(["hook", "post-tool"], at(now + 2), stdin=stdin, cwd=self.root, entry="cli"))

    def answer_args(self, q):
        return ["answer", q["tag"], "--choice", "Save", "--quote", "Save"]

    def answer(self, q, now):
        return self.pa(self.answer_args(q), at(now), sid=self.sess.sid, cwd=self.root)

    def claimed(self):
        return self.sql(self.common, "SELECT * FROM consumed WHERE state='claimed'")

    def claims_dir(self):
        return os.path.join(self.home, "tmp", "claims")

    def claim_files(self):
        return sorted(os.listdir(self.claims_dir())) if os.path.isdir(self.claims_dir()) else []

    def stall(self):
        """Start an answer that claims and then waits for the locked project file."""
        self.lock = self.lock_store(self.store)
        self.started = time.monotonic()
        self.child = self.spawn(self.answer_args(self.questions[0]), at(self.answer_at), sid=self.sess.sid,
                                cwd=self.root)
        while time.monotonic() - self.started < 5:
            rows = self.claimed()
            if rows:
                return rows[0]
            self.assertIsNone(self.child.poll(), "the answer ended before its claim")
            time.sleep(0.02)
        self.fail("no claimed row")

    def left(self):
        return max(0.5, self.started + 7.5 - time.monotonic())

    def finish(self):
        self.lock.execute("ROLLBACK")
        out, _ = self.child.communicate(timeout=30)
        return self.child.returncode, out

    def entry_status(self, q):
        return self.sql(self.store, "SELECT status FROM entries WHERE id=?", (q["entry_id"],))[0]["status"]

    def question_status(self, q):
        return self.sql(self.store, "SELECT status FROM questions WHERE id=?", (q["question_id"],))[0]["status"]


class ClaimRace(ClaimCase):
    def test_d1_a_lock_file_held_while_answer_waits(self):
        self.fixture()
        row = self.stall()
        path = os.path.join(self.claims_dir(), row["claim"] + ".lock")
        self.assertTrue(os.path.isfile(path))
        self.assertEqual(stat.S_IMODE(os.stat(path).st_mode), 0o600)
        self.assertEqual(stat.S_IMODE(os.stat(self.claims_dir()).st_mode), 0o700)
        with open(path, "rb") as f:
            with self.assertRaises(BlockingIOError):
                fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        code, _ = self.finish()
        self.assertEqual(code, 0)

    def test_d1_b_nightly_does_not_release_a_held_claim(self):
        self.fixture()
        row = self.stall()
        nightly = self.pa(["nightly", "--no-backup"], at(self.answer_at + 60), timeout=self.left())
        now_rows = self.sql(self.common, "SELECT state, claim FROM consumed")
        released = self.logs("claim_released")
        code, out = self.finish()
        self.assertEqual(nightly.returncode, 0)
        self.assertEqual(now_rows, [{"state": "claimed", "claim": row["claim"]}])
        self.assertEqual(released, [])
        self.assertEqual(code, 0)
        self.assertEqual(json.loads(out)["status"], "applied")
        self.assertEqual(self.sql(self.common, "SELECT state FROM consumed"), [{"state": "done"}])
        self.assertEqual(self.entry_status(self.questions[0]), "active")
        self.assertEqual(self.claim_files(), [])
        self.assertEqual(self.logs("claim_released"), [])
        self.assertEqual(self.logs("claim_lost"), [])

    def test_d1_c_quote_is_not_reused_while_the_claim_waits(self):
        self.fixture(count=2)
        first, second = self.questions
        row = self.stall()
        proc = self.pa(self.answer_args(second), at(self.answer_at + 60), sid=self.sess.sid, cwd=self.root,
                       timeout=self.left())
        claims = [r["claim"] for r in self.claimed()]
        files = self.claim_files()
        code, _ = self.finish()
        self.assertEqual(proc.returncode, 1)
        self.assertEqual(json.loads(proc.stdout).get("reason"), "quote_used")
        self.assertEqual(claims, [row["claim"]])
        self.assertEqual(files, [row["claim"] + ".lock"])
        self.assertEqual(code, 0)
        self.assertEqual(self.question_status(second), "pending")
        again = self.answer(second, self.answer_at + 90)
        self.assertEqual(again.returncode, 1)
        self.assertEqual(json.loads(again.stdout).get("reason"), "quote_used")
        self.assertEqual(self.question_status(second), "pending")
        self.assertEqual(self.claim_files(), [])

    def test_d1_d_parallel_answers_apply_once(self):
        self.fixture()
        q = self.questions[0]
        children = [self.spawn(self.answer_args(q), at(self.answer_at), sid=self.sess.sid, cwd=self.root)
                    for _ in range(4)]
        results = []
        for child in children:
            out, _ = child.communicate(timeout=30)
            results.append((child.returncode, json.loads(out)["status"]))
        self.assertEqual(sorted(results), [(0, "applied")] + [(1, "refused")] * 3)
        self.assertEqual(self.sql(self.common, "SELECT state FROM consumed"), [{"state": "done"}])
        self.assertEqual(self.question_status(q), "answered")
        self.assertEqual(self.claim_files(), [])

    def test_d1_g_lost_claim_is_reported(self):
        self.fixture()
        row = self.stall()
        self.sql(self.common, "DELETE FROM consumed WHERE claim=?", (row["claim"],))
        code, out = self.finish()
        self.assertEqual(code, 4)
        lost = self.logs("claim_lost")
        self.assertEqual([r.get("claim") for r in lost], [row["claim"]])
        self.assertNotIn(b'"applied"', out)
        self.assertEqual(self.claim_files(), [])


class Recovery(Case):
    def seed_claim(self, age, now=T0):
        claim = ulid()
        self.insert(self.common, "consumed", {"source_id": "popup:toolu_%s:0" % claim, "command": "answer",
                                              "target": "*", "ts": stamp(at(-age)), "state": "claimed",
                                              "claim": claim})
        return claim

    def lock_file(self, claim):
        folder = os.path.join(self.home, "tmp", "claims")
        os.makedirs(folder, mode=0o700, exist_ok=True)
        path = os.path.join(folder, claim + ".lock")
        f = open(path, "w")
        os.chmod(path, 0o600)
        self.addCleanup(f.close)
        return f, path

    def states(self, claim):
        return [r["state"] for r in self.sql(self.common, "SELECT state FROM consumed WHERE claim=?", (claim,))]

    def released(self, claim):
        return [r for r in self.logs("claim_released") if r.get("claim") == claim]

    def test_d1_e_held_claim_stays_and_free_claim_is_released(self):
        self.bootstrap()
        claim = self.seed_claim(60)
        f, _ = self.lock_file(claim)
        fcntl.flock(f, fcntl.LOCK_EX)
        self.nightly(T0)
        self.assertEqual(self.states(claim), ["claimed"])
        self.assertEqual(self.released(claim), [])
        f.close()
        self.nightly(at(5))
        self.assertEqual(self.states(claim), [])
        self.assertEqual(len(self.released(claim)), 1)

    def test_d1_e_applied_claim_becomes_done_only_when_free(self):
        proj = self.project("RC")
        claim = self.seed_claim(60)
        self.insert(proj.path, "applied", {"claim": claim, "ts": stamp(at(-59))})
        f, _ = self.lock_file(claim)
        fcntl.flock(f, fcntl.LOCK_EX)
        self.nightly(T0)
        self.assertEqual(self.states(claim), ["claimed"])
        f.close()
        self.nightly(at(5))
        self.assertEqual(self.states(claim), ["done"])
        self.assertEqual(self.released(claim), [])

    def test_d1_e_missing_lock_file_counts_as_free(self):
        proj = self.project("RC")
        gone = self.seed_claim(60)
        done = self.seed_claim(60)
        self.insert(proj.path, "applied", {"claim": done, "ts": stamp(at(-59))})
        young = self.seed_claim(10)
        self.nightly(T0)
        self.assertEqual(self.states(gone), [])
        self.assertEqual(len(self.released(gone)), 1)
        self.assertEqual(self.states(done), ["done"])
        self.assertEqual(self.states(young), ["claimed"])
        self.assertEqual(self.released(young), [])

    def test_d1_e_young_claim_with_free_lock_file_stays(self):
        self.bootstrap()
        claim = self.seed_claim(10)
        f, _ = self.lock_file(claim)
        f.close()
        self.nightly(T0)
        self.assertEqual(self.states(claim), ["claimed"])

    def save(self, sess, now, pick):
        text, words = TEXTS[pick]
        self.silent(self.prompt(sess, at(now), words))
        proc = self.pa(["save", "--kind", "decision", "--priority", "normal", "--text", text,
                        "--why", "tidy", "--quote", words],
                       at(now + 2), sid=sess.sid, cwd=sess.cwd)
        self.assertEqual(proc.returncode, 0)

    def test_d1_e_save_recovery_respects_the_lock(self):
        self.bootstrap()
        sess = self.session(self.git_repo("proj-save"))
        claim = self.seed_claim(60)
        f, _ = self.lock_file(claim)
        fcntl.flock(f, fcntl.LOCK_EX)
        self.save(sess, 0, 0)
        self.assertEqual(self.states(claim), ["claimed"])
        self.assertEqual(self.released(claim), [])
        f.close()
        self.save(sess, 100, 1)
        self.assertEqual(self.states(claim), [])
        self.assertEqual(len(self.released(claim)), 1)

    def test_d1_f_stray_lock_files(self):
        self.bootstrap()
        free, free_path = self.lock_file(ulid())
        free.close()
        held, held_path = self.lock_file(ulid())
        fcntl.flock(held, fcntl.LOCK_EX)
        self.nightly(T0)
        self.assertFalse(os.path.exists(free_path))
        self.assertTrue(os.path.exists(held_path))


if __name__ == "__main__":
    unittest.main()
