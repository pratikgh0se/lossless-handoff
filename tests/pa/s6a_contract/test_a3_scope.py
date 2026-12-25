import datetime
import os
import shutil
import unittest

from s6a_helper import NOW, ScanCase


class Step3(ScanCase):
    def setUp(self):
        super().setUp()
        self.other = self.project("capsule-corp", "CC")

    def loose(self, sid, cwd, slug="-loose", extra=()):
        """A main file with no sessions row."""
        return self.write(self.chat_path(sid, slug), list(extra) + [self.user("loose chat " + sid, sid, cwd)])

    def both(self):
        self.queue(self.p, 1)
        self.queue(self.other, 2)
        self.drain()
        self.assertEqual((self.job(1)["status"], self.job(2)["status"]), ("done", "done"))

    # S6A3-A
    def test_S6A3_A_linked_chain_is_in_both_index_files(self):
        path = self.chat("s-linked-0001", self.other, [self.user("linked chat")])
        self.link("s-linked-0001", self.p, "linked")
        self.both()
        self.assertEqual((self.paths(self.p), self.paths(self.other)), ([path], [path]))

    def test_S6A3_A_declined_chain_has_no_rows_in_that_project(self):
        path = self.chat("s-declin-0001", self.other, [self.user("declined chat")])
        self.link("s-declin-0001", self.p, "declined")
        self.both()
        self.assertEqual((self.paths(self.p), self.file_paths(self.p), self.paths(self.other)), ([], [], [path]))

    def test_S6A3_A_later_session_of_a_chain_counts(self):
        first = self.chat("s-first-0001", self.p, [self.user("first")])
        later = self.chat("s-later-0002", self.p, [self.user("later")], chain="s-first-0001", pred="s-first-0001")
        self.index(self.p)
        self.assertEqual(self.paths(self.p), sorted([first, later]))

    def test_S6A3_A_later_declined_chain_keeps_rows_and_reads_nothing(self):
        path = self.chat("s-turn-0001", self.p, [self.user("before")])
        self.index(self.p, 1)
        before = self.iq(self.p, "SELECT * FROM msgs")
        self.q("UPDATE chat_projects SET role = 'declined' WHERE chain = ?", ("s-turn-0001",))
        self.write(path, [self.user("after")])
        self.index(self.p, 2, now="2026-12-02T10:30:00Z")
        self.assertEqual(self.iq(self.p, "SELECT * FROM msgs"), before)

    # S6A3-B
    def test_S6A3_B_worktree_chat_with_no_sessions_row_is_in(self):
        tree = self.worktree(self.p, os.path.join(self.t, "trees", "feature-x"))
        path = self.loose("s-tree-0001", tree)
        self.index(self.p)
        self.assertEqual(self.paths(self.p), [path])
        self.assertEqual(self.iq(self.p, "SELECT sid, chain, agent FROM files"),
                         [{"sid": "s-tree-0001", "chain": "s-tree-0001", "agent": None}])

    def test_S6A3_B_folder_inside_the_root_is_in(self):
        inner = os.path.join(self.p["root"], "sub", "dir")
        os.makedirs(inner)
        path = self.loose("s-sub-0001", inner)
        self.index(self.p)
        self.assertEqual(self.paths(self.p), [path])

    def out(self, path_of):
        path_of()
        self.index(self.p)
        self.assertEqual((self.paths(self.p), self.file_paths(self.p)), ([], []))

    def test_S6A3_B_root_of_another_project_is_out(self):
        self.out(lambda: self.loose("s-cc-0001", self.other["root"]))

    def test_S6A3_B_root_of_no_project_is_out(self):
        self.out(lambda: self.loose("s-none-0001", self.work))

    def test_S6A3_B_file_with_no_cwd_is_out(self):
        record = {"type": "user", "uuid": "u-1", "message": {"role": "user", "content": "no cwd here"}}
        self.out(lambda: self.write(self.chat_path("s-nocwd-0001"), [record]))

    def test_S6A3_B_first_record_with_a_cwd_decides(self):
        path = self.write(self.chat_path("s-two-0001"),
                          [{"type": "ai-title", "aiTitle": "t"}, self.user("one", "s-two-0001", self.p["root"]),
                           self.user("two", "s-two-0001", self.other["root"])])
        self.both()
        self.assertEqual((self.paths(self.p), self.paths(self.other)), ([path], []))

    def test_S6A3_B_indexed_file_is_read_after_its_worktree_is_gone(self):
        tree = self.worktree(self.p, os.path.join(self.t, "trees", "feature-y"))
        path = self.loose("s-gone-0001", tree)
        self.index(self.p, 1)
        shutil.rmtree(tree)
        self.write(path, [self.user("added later", "s-gone-0001", tree)])
        self.index(self.p, 2, now="2026-12-02T10:30:00Z")
        self.assertEqual(self.msgs(self.p, path), [(1, "user", "loose chat s-gone-0001"), (2, "user", "added later")])

    def test_S6A3_B_file_with_sessions_row_ignores_its_cwd(self):
        self.chat("s-sess-0001", self.other, [self.user("text", "s-sess-0001", self.p["root"])], cwd=self.p["root"])
        self.index(self.p)
        self.assertEqual(self.paths(self.p), [])

    # S6A3-C
    def agent_records(self):
        return [self.user("agent question", isSidechain=True), self.assistant("agent answer")]

    def test_S6A3_C_subagent_file_is_in_with_its_columns(self):
        self.chat("s-main-0001", self.p, [self.user("main")], chain="s-chain-0000")
        agent = self.write(self.agent_path("s-main-0001", "a1b2c3"), self.agent_records())
        self.index(self.p)
        self.assertEqual(self.iq(self.p, "SELECT sid, chain, agent FROM files WHERE path = ?", (agent,)),
                         [{"sid": "s-main-0001", "chain": "s-chain-0000", "agent": "a1b2c3"}])

    def test_S6A3_C_sidechain_records_give_rows(self):
        self.chat("s-main-0001", self.p, [self.user("main")])
        agent = self.write(self.agent_path("s-main-0001", "a1b2c3"), self.agent_records())
        self.index(self.p)
        self.assertEqual(self.msgs(self.p, agent), [(1, "user", "agent question"), (2, "assistant", "agent answer")])

    def test_S6A3_C_subagent_of_a_loose_main_file_is_in(self):
        main = self.loose("s-loose-0001", self.p["root"])
        agent = self.write(self.agent_path("s-loose-0001", "ff00", "-loose"), self.agent_records())
        self.index(self.p)
        self.assertEqual(self.paths(self.p), sorted([main, agent]))

    def distiller(self, first):
        self.chat("s-dist-0001", self.p, [first, self.assistant("lines")])
        self.write(self.agent_path("s-dist-0001", "a1b2c3"), self.agent_records())
        self.index(self.p)
        self.assertEqual((self.paths(self.p), self.file_paths(self.p)), ([], []))

    def test_S6A3_C_distiller_chat_is_out_with_subagents(self):
        self.distiller(self.user("PA-DISTILLER\nRead the window."))

    def test_S6A3_C_priority_chat_is_out_with_subagents(self):
        self.distiller(self.user("PA-PRIORITY\nSort these."))

    def test_S6A3_C_distiller_text_is_joined_and_trimmed_first(self):
        record = self.user("x")
        record["message"]["content"] = [{"type": "text", "text": "  \n"}, {"type": "text", "text": "PA-DISTILLER go"}]
        self.distiller(record)

    # S6A3-D
    def only_good(self, make):
        good = self.chat("s-good-0001", self.p, [self.user("good chat")])
        more = make(good) or []
        self.index(self.p)
        self.assertEqual((self.paths(self.p), self.file_paths(self.p)), (sorted([good] + more),) * 2)

    def outside(self, name):
        return self.write(os.path.join(self.t, "outside", name), [self.user("outside text")])

    def test_S6A3_D_transcript_outside_projects_folder_is_out(self):
        self.only_good(lambda good: self.chat("s-out-0002", self.p, [self.user("outside")],
                       path=os.path.join(self.t, "outside", "s-out-0002.jsonl")) and None)

    def test_S6A3_D_link_to_a_file_outside_is_out(self):
        def make(good):
            link = self.chat_path("s-link-0002")
            os.symlink(self.outside("target.jsonl"), link)
            self.chat("s-link-0002", self.p, [], path=link)
        self.only_good(make)

    def test_S6A3_D_link_to_a_chat_file_inside_is_out(self):
        def make(good):
            link = self.chat_path("s-link-0003")
            os.symlink(good, link)
            self.chat("s-link-0003", self.p, [], path=link)
        self.only_good(make)

    def test_S6A3_D_subagent_link_is_out(self):
        def make(good):
            link = self.agent_path("s-good-0001", "abc123")
            os.makedirs(os.path.dirname(link))
            os.symlink(self.outside("agent.jsonl"), link)
        self.only_good(make)

    def test_S6A3_D_loose_main_name_with_a_bad_character_is_out(self):
        def make(good):
            self.loose("s.id-0001", self.p["root"])
        self.only_good(make)

    def test_S6A3_D_subagent_of_a_bad_sid_folder_is_out(self):
        def make(good):
            self.loose("s.id-0002", self.p["root"])
            self.write(self.agent_path("s.id-0002", "abc123", "-loose"), [self.user("agent of a bad folder")])
        self.only_good(make)

    def test_S6A3_D_subagent_name_with_a_bad_character_is_out(self):
        def make(good):
            self.write(self.agent_path("s-good-0001", "a.b"), [self.user("bad agent name")])
        self.only_good(make)

    # S6A3-F
    def test_S6A3_F_primary_chat_rows_as_in_step_2(self):
        path = self.run_one([self.user("a question"), self.assistant("an answer")])
        self.assertEqual(self.msgs(self.p, path), [(1, "user", "a question"), (2, "assistant", "an answer")])


class Step3Scratch(ScanCase):
    """S6A3-E: PA_SCRATCH_ROOTS on each run; PA_NOW is then ignored."""

    def env(self, now=NOW, spawn=False, **extra):
        extra.setdefault("PA_SCRATCH_ROOTS", os.path.join(self.t, "scratch"))
        return super().env(now, spawn, **extra)

    def index_real_time(self):
        stamp = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.000Z")
        self.queue(self.p, 1, created_at=stamp)
        self.drain()
        self.assertEqual(self.job(1)["status"], "done")

    def against_good(self, make):
        good = self.chat("s-good-0001", self.p, [self.user("good chat")])
        make()
        self.index_real_time()
        self.assertEqual(self.paths(self.p), [good])

    def test_S6A3_E_cwd_under_a_scratch_root_is_out(self):
        cwd = os.path.join(self.t, "scratch", "work")
        os.makedirs(cwd)
        self.against_good(lambda: self.chat("s-scr-0002", self.p, [self.user("scratch")], cwd=cwd))

    def test_S6A3_E_canary_folder_name_is_out(self):
        cwd = os.path.join(self.t, "roots", "handoff-canary-1")
        os.makedirs(cwd)
        self.against_good(lambda: self.chat("s-can-0002", self.p, [self.user("canary")], cwd=cwd))

    def test_S6A3_E_loose_file_with_scratch_cwd_is_out(self):
        tree = self.worktree(self.p, os.path.join(self.t, "scratch", "tree"))
        self.against_good(lambda: self.write(self.chat_path("s-loose-0002", "-tree"),
                                             [self.user("loose scratch", "s-loose-0002", tree)]))


if __name__ == "__main__":
    unittest.main()
