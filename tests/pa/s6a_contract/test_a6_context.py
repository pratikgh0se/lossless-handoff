import os
import random
import time
import unittest

from s6a_helper import NOW_MS, WORD_ONLY, HiddenCase

S1 = "11111111-aaaa-4000-8000-000000000001"
S2 = "22222222-bbbb-4000-8000-000000000002"
LATE = "ffffffff-aaaa-4000-8000-000000000001"
NOTE = "note: the index of this project is still being built\n"


class Base(HiddenCase):
    def setUp(self):
        super().setUp()
        self.p = self.project("lossless-handoff", "LH")

    def one_file(self, project, sid, text="the heron is here"):
        path = self.chat_path(sid)
        self.make_index(project, [{"path": path, "sid": sid}],
                        [{"path": path, "line": 1, "role": "user", "text": text}])

    def ids(self, **kw):
        code, _, hits, _ = self.recall("heron", **kw)
        self.assertEqual(code, 0)
        return sorted(h["id"] for h in hits)


class Step6Project(Base):
    def setUp(self):
        super().setUp()
        self.other = self.project("capsule-corp", "CC")
        self.one_file(self.p, S1)
        self.one_file(self.other, S2)
        self.chat("s-of-cc-0001", self.other, [])

    def no_project(self, *args, **kw):
        code, out, err = self.pa("recall", "heron", *args, **kw)
        self.assertEqual((code, out), (2, ""))
        self.assertTrue(err.startswith("pa: no_project"))

    # S6A6-A
    def test_S6A6_A_flag_wins_over_session_and_cwd(self):
        self.assertEqual(self.ids(project=self.p, cwd=self.other["root"], CLAUDE_CODE_SESSION_ID="s-of-cc-0001"),
                         ["11111111:1"])

    def test_S6A6_A_session_wins_over_cwd(self):
        self.assertEqual(self.ids(cwd=self.p["root"], CLAUDE_CODE_SESSION_ID="s-of-cc-0001"), ["22222222:1"])

    def test_S6A6_A_cwd_inside_a_root(self):
        inner = os.path.join(self.p["root"], "deep")
        os.makedirs(inner)
        self.assertEqual(self.ids(cwd=inner), ["11111111:1"])

    def test_S6A6_A_unknown_session_uses_cwd(self):
        self.assertEqual(self.ids(cwd=self.p["root"], CLAUDE_CODE_SESSION_ID="s-unknown-0001"), ["11111111:1"])

    def test_S6A6_A_session_with_no_primary_uses_cwd(self):
        self.chat("s-bare-0001", None, [])
        self.link("s-bare-0001", self.other, "linked")
        self.assertEqual(self.ids(cwd=self.p["root"], CLAUDE_CODE_SESSION_ID="s-bare-0001"), ["11111111:1"])

    def test_S6A6_A_no_context_is_no_project(self):
        self.no_project(cwd=self.work)

    def test_S6A6_A_unknown_prefix_is_no_project(self):
        self.no_project("--project", "ZZ", cwd=self.p["root"])


class Step6Missing(Base):
    def setUp(self):
        super().setUp()
        self.chat(S1, self.p, [self.user("the pelican is in the chat file")])

    def search(self, wait="1", **kw):
        if wait:
            kw["PA_RECALL_WAIT_S"] = wait
        return self.pa("recall", "pelican", "--project", "LH", **kw)

    def state(self):
        return [(j["status"], j["sid"], j["trigger"], j["attempts"], j["not_before"])
                for j in self.index_jobs(self.p)]

    def exit3(self):
        began = time.time()
        code, out, err = self.search()
        took = time.time() - began
        self.assertEqual((code, out), (3, ""))
        self.assertIn("index_not_built", err)
        self.assertEqual(len(err.splitlines()), 1)
        self.assertTrue(0.9 <= took <= 15)
        self.assertEqual(self.state(), [("queued", None, ["recall"], 0, None)])

    # S6A6-B
    def test_S6A6_B_capture_mode_exits_3_and_queues(self):
        self.exit3()

    def test_S6A6_B_live_mode_exits_3_and_queues(self):
        self.live()
        self.exit3()

    def test_S6A6_B_second_run_joins_the_job(self):
        self.assertEqual(self.search()[0], 3)
        first = [j["id"] for j in self.index_jobs(self.p)]
        self.assertEqual(self.search()[0], 3)
        self.assertEqual([(j["id"], j["trigger"]) for j in self.index_jobs(self.p)], [(first[0], ["recall"])])

    def test_S6A6_B_full_queue_inserts_nothing(self):
        self.seed_queued(200)
        self.assertEqual(self.search()[0], 3)
        self.assertEqual(self.index_jobs(self.p), [])
        self.assertEqual(len(self.events("job_drop")), 1)

    def test_S6A6_B_default_wait_is_30_seconds(self):
        began = time.time()
        code = self.search(wait=None)[0]
        took = time.time() - began
        self.assertEqual(code, 3)
        self.assertTrue(29 <= took <= 45)

    # S6A6-C
    def built(self):
        began = time.time()
        code, out, _ = self.search(wait="20", spawn=True)
        took = time.time() - began
        drained = self.wait_for(lambda: self.events("job_drain"))
        self.assertTrue(drained)
        self.assertEqual(code, 0)
        self.assertEqual(out, WORD_ONLY % "no_vectors" +
                         "\n11111111:1 2026-12-02 10:00 user [word]: the pelican is in the chat file\n")
        self.assertEqual([j["status"] for j in self.index_jobs(self.p)], ["done"])
        self.assertLess(took, 20)

    def test_S6A6_C_capture_mode_builds_and_searches(self):
        self.built()

    def test_S6A6_C_live_mode_builds_and_searches(self):
        self.live()
        self.built()


class Step6Existing(Base):
    # S6A6-D
    def test_S6A6_D_existing_index_is_searched_as_it_is(self):
        self.one_file(self.p, S1)
        self.chat(S1, self.p, [self.user("the heron is here"), self.user("a newer pelican line")])
        code, out, _ = self.pa("recall", "pelican", "--project", "LH", spawn=True)
        self.assertEqual((code, out), (0, "0 hits\n"))
        self.assertEqual(self.index_jobs(self.p), [])
        self.assertEqual(self.events("job_drain"), [])

    # S6A6-E
    def chain(self, first_row, second_row, same_chain=True):
        """Two files; the first session has the sid that sorts last."""
        fa, fb = self.chat_path(LATE), self.chat_path(S2)
        self.chat(LATE, self.p, [], chain=LATE, started="2026-12-02T08:00:00.000Z")
        self.chat(S2, self.p, [], chain=LATE if same_chain else S2, started="2026-12-02T09:00:00.000Z",
                  pred=LATE if same_chain else None)
        files = [{"path": fb, "sid": S2, "chain": LATE if same_chain else S2}, {"path": fa, "sid": LATE}]
        base = {"line": 1, "role": "user", "text": "the heron is here", "uuid": "u-copy"}
        self.make_index(self.p, files, [dict(base, path=fb, **second_row), dict(base, path=fa, **first_row)])
        return self.ids(project=self.p)

    def test_S6A6_E_copied_message_has_the_id_of_the_first_file(self):
        self.assertEqual(self.chain({}, {}), ["ffffffff:1"])

    def test_S6A6_E_other_role_stays_a_hit(self):
        self.assertEqual(self.chain({}, {"role": "assistant"}), ["22222222:1", "ffffffff:1"])

    def test_S6A6_E_other_chain_stays_a_hit(self):
        self.assertEqual(self.chain({}, {}, same_chain=False), ["22222222:1", "ffffffff:1"])

    def test_S6A6_E_null_uuid_is_never_joined(self):
        self.assertEqual(self.chain({"uuid": None}, {"uuid": None}), ["22222222:1", "ffffffff:1"])

    # S6A6-G
    def test_S6A6_G_declined_chain_is_no_hit_and_stays(self):
        self.one_file(self.p, S1)
        self.chat(S1, self.p, [], role="declined")
        self.assertEqual(self.pa("recall", "heron", "--project", "LH")[:2], (0, "0 hits\n"))
        self.assertEqual(len(self.iq(self.p, "SELECT id FROM msgs")), 1)

    def test_S6A6_G_linked_chain_is_a_hit(self):
        self.one_file(self.p, S1)
        self.chat(S1, self.p, [], role="linked")
        self.assertEqual(self.ids(project=self.p), ["11111111:1"])

    def test_S6A6_G_chain_declined_for_another_project_is_a_hit(self):
        other = self.project("capsule-corp", "CC")
        self.one_file(self.p, S1)
        self.chat(S1, other, [], role="declined")
        self.assertEqual(self.ids(project=self.p), ["11111111:1"])

    # S6A6-H
    def noted(self, want, **cols):
        self.one_file(self.p, S1)
        plain = self.pa("recall", "heron", "--project", "LH")
        self.assertEqual(plain[0], 0)
        self.assertNotIn("still being built", plain[2])
        self.queue(self.p, 1, **cols)
        code, out, err = self.pa("recall", "heron", "--project", "LH")
        self.assertEqual((code, out), plain[:2])
        if want:
            self.assertEqual(err, NOTE)
        else:
            self.assertNotIn("still being built", err)

    def test_S6A6_H_queued_continue_job_prints_the_note(self):
        self.noted(True, trigger='["session_end","continue"]')

    def test_S6A6_H_running_continue_job_prints_the_note(self):
        self.noted(True, trigger='["continue"]', status="running", attempts=1, pid=1,
                   started_at=NOW_MS, lease_until="2026-12-02T11:00:00.000Z")

    def test_S6A6_H_job_without_continue_prints_no_note(self):
        self.noted(False, trigger='["session_end"]')

    def test_S6A6_H_done_job_prints_no_note(self):
        self.noted(False, trigger='["continue"]', status="done")

    def test_S6A6_H_failed_job_prints_no_note(self):
        self.noted(False, trigger='["continue"]', status="failed")

    def test_S6A6_H_dropped_job_prints_no_note(self):
        self.noted(False, trigger='["continue"]', status="dropped")


class Step6Speed(Base):
    # S6A6-F
    def test_S6A6_F_p95_at_42000_rows(self):
        rnd = random.Random(20261202)
        words = set()
        while len(words) < 2000:
            words.add("".join(rnd.choice("bdfgklmnprstv") + rnd.choice("aeiou") for _ in range(3)))
        words = sorted(words)
        pair = ("quokka", "bandicoot")
        chosen = set(rnd.sample(range(42000), 45))
        files, msgs = [], []
        for f in range(40):
            sid = "%08d-aaaa-4000-8000-000000000000" % f
            path = self.chat_path(sid)
            files.append({"path": path, "sid": sid})
            for line in range(1, 1051):
                n = len(msgs)
                size = rnd.randint(310, 560)
                parts = list(pair) if n in chosen else []
                while len(" ".join(parts)) < size:
                    parts.append(rnd.choice(words))
                msgs.append({"path": path, "line": line, "role": ("user", "assistant", "tool")[n % 3],
                             "text": " ".join(parts)})
        self.make_index(self.p, files, msgs)

        def run():
            began = time.time()
            code, _, hits, _ = self.recall(" ".join(pair), "--mode", "word", project=self.p)
            took = time.time() - began
            self.assertEqual(code, 0)
            self.assertTrue(hits)
            return took

        run()
        for _ in range(3):
            if sorted(run() for _ in range(20))[18] <= 1.0:
                return
        self.fail("p95 over the target")


if __name__ == "__main__":
    unittest.main()
