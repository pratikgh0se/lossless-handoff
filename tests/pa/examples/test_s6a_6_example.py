"""Example test of step 6 of s6a-word-recall (contract clauses S6A6-A to S6A6-F).

1. `pa recall` searches one project: `--project`, else the primary project of the session in
   `CLAUDE_CODE_SESSION_ID`, else the registered project of the cwd, else exit 2 with `no_project`.
2. With no index file, `pa recall` queues an `index_words` job with the trigger `recall`, starts a drain and
   waits (30 s; the seam `PA_RECALL_WAIT_S` sets the seconds). With `PA_NO_SPAWN=1` no drain starts, so the
   command exits 3 after the wait. Without it, the command prints the hits.
3. A message that the second file of a chain copies from the first (the same `uuid`) is listed one time,
   with the id of the first file.

The binary before this work has no `recall` command: each run exits 2 with a usage line.
"""
import time
import unittest

from s6a_helper import S6Case, WORD_ONLY

S1 = "11111111-aaaa-4000-8000-000000000001"
S2 = "22222222-bbbb-4000-8000-000000000002"


class S6A6Example(S6Case):
    def setUp(self):
        super().setUp()
        self.p = self.project("lossless-handoff", "LH")

    def one_file(self, project, sid, text):
        path = self.chat_path(sid)
        self.make_index(project, [{"path": path, "sid": sid}], [{"path": path, "line": 1, "role": "user", "text": text}])

    def test_s6a6_a_project_of_the_context(self):
        other = self.project("capsule-corp", "CC")
        self.one_file(self.p, S1, "the heron lives in the first project")
        self.one_file(other, S2, "the heron lives in the second project")
        self.chat("s-of-cc-0001", other, [])
        ids = lambda **kw: [h["id"] for h in self.recall("heron", **kw)[2]]
        self.assertEqual(ids(project=self.p), ["11111111:1"])
        self.assertEqual(ids(project=other), ["22222222:1"])
        self.assertEqual(ids(cwd=self.p["root"]), ["11111111:1"])                       # the project of the cwd
        self.assertEqual(ids(cwd=self.p["root"], CLAUDE_CODE_SESSION_ID="s-of-cc-0001"), ["22222222:1"])
        self.assertEqual(ids(project=self.p, CLAUDE_CODE_SESSION_ID="s-of-cc-0001"), ["11111111:1"])
        code, out, err = self.pa("recall", "heron", cwd=self.work)
        self.assertEqual((code, out), (2, ""))
        self.assertTrue(err.startswith("pa: no_project"), err)
        code, out, err = self.pa("recall", "heron", "--project", "ZZ")
        self.assertEqual((code, out), (2, ""))
        self.assertTrue(err.startswith("pa: no_project"), err)

    def test_s6a6_b_no_index_and_no_drain_exits_3(self):
        self.chat(S1, self.p, [self.user("the pelican is in the chat file")])
        began = time.time()
        code, out, err = self.pa("recall", "pelican", "--project", "LH", PA_RECALL_WAIT_S="1")
        took = time.time() - began
        self.assertEqual((code, out), (3, ""))
        self.assertIn("index_not_built", err)
        self.assertTrue(0.9 <= took < 15, "the command took %.1f s" % took)
        jobs = self.index_jobs(self.p)
        self.assertEqual([(j["status"], j["sid"], j["trigger"]) for j in jobs], [("queued", None, ["recall"])])
        # A second run joins the waiting job.
        self.assertEqual(self.pa("recall", "pelican", "--project", "LH", PA_RECALL_WAIT_S="1")[0], 3)
        self.assertEqual([(j["id"], j["trigger"]) for j in self.index_jobs(self.p)], [(jobs[0]["id"], ["recall"])])

    def test_s6a6_c_no_index_is_built_by_the_search(self):
        self.live()
        self.chat(S1, self.p, [self.user("the pelican is in the chat file")])
        code, out, err = self.pa("recall", "pelican", "--project", "LH", spawn=True, PA_RECALL_WAIT_S="20")
        # The drain is its own process: wait for its end before the temp folder goes.
        self.assertTrue(self.wait_for(lambda: self.events("job_drain") or not self.index_jobs(self.p)),
                        "no job_drain line of the started drain")
        self.assertEqual(code, 0)
        self.assertEqual(out, WORD_ONLY % "no_vectors" + "\n11111111:1 2026-12-02 10:00 user [word]: "
                                                         "the pelican is in the chat file\n")
        self.assertEqual([j["status"] for j in self.index_jobs(self.p)], ["done"])

    def test_s6a6_e_a_copied_message_is_listed_one_time(self):
        copied = self.user("the osprey note that the next file copies", S1, uuid="u-copied")
        self.chat(S1, self.p, [self.user("the osprey is in the first file only", S1, uuid="u-first"), copied],
                  chain=S1, started="2026-12-02T08:00:00.000Z")
        boundary = {"type": "system", "subtype": "compact_boundary", "uuid": "b-1", "parentUuid": None,
                    "logicalParentUuid": "u-copied", "sessionId": S2, "timestamp": "2026-12-02T09:00:00.000Z",
                    "compactMetadata": {"trigger": "auto"}}
        self.chat(S2, self.p, [boundary, copied, self.user("the osprey is in the second file only", S2, uuid="u-own")],
                  chain=S1, started="2026-12-02T09:00:00.000Z", pred=S1)
        self.index(self.p)
        self.assertEqual(len(self.iq(self.p, "SELECT id FROM msgs WHERE uuid = 'u-copied'")), 2)   # both files are indexed
        code, first, hits, _ = self.recall("osprey", project=self.p)
        self.assertEqual(code, 0)
        self.assertEqual(sorted(h["id"] for h in hits), ["11111111:1", "11111111:2", "22222222:3"])

    def test_s6a6_g_h_the_note_and_the_rows_of_a_declined_chain(self):
        self.one_file(self.p, S1, "the heron lives in the first project")
        code, out, err = self.pa("recall", "heron", "--project", "LH")
        self.assertEqual((code, out.splitlines()[1:]), (0, ["11111111:1 2026-12-02 10:00 user [word]: the heron lives in the first project"]))
        self.assertNotIn("still being built", err)
        # A waiting job with the trigger `continue`: the index is not complete. Stdout does not change.
        self.queue(self.p, 1, trigger='["session_end","continue"]')
        self.assertEqual(self.pa("recall", "heron", "--project", "LH"),
                         (0, out, "note: the index of this project is still being built\n"))
        # The chain is now declined for the project: its rows stay in the file and are not shown.
        self.chat(S1, self.p, [], role="declined")
        self.assertEqual(self.pa("recall", "heron", "--project", "LH")[:2], (0, "0 hits\n"))
        self.assertEqual(len(self.iq(self.p, "SELECT id FROM msgs")), 1)


if __name__ == "__main__":
    unittest.main()
