"""Example test of step 3 of s6a-word-recall (contract clauses S6A3-A to S6A3-F).

The index of a project P holds (LLD 9.1):

1. the chat files of chains with a `chat_projects` row of role `primary` or `linked` for P;
2. a chat file with no `sessions` row whose first `cwd` is in a git worktree of the root of P;
3. the subagent files of these.

It holds no file of a declined chain, no distiller chat and no path outside `$PA_CLAUDE_HOME/projects/`.

The binary before this work makes no index file. A build of step 2 reads only the `primary` chats.
"""
import os
import subprocess
import unittest

from s6a_helper import S6Case


class S6A3Example(S6Case):
    def setUp(self):
        super().setUp()
        self.p = self.project("lossless-handoff", "LH")
        self.other = self.project("capsule-corp", "CC")

    def paths(self, project):
        return sorted(r["path"] for r in self.iq(project, "SELECT DISTINCT path FROM msgs"))

    def test_s6a3_a_linked_chain_is_in_both_index_files(self):
        linked = self.chat("s-linked-0001", self.other, [self.user("the linked chat talks about zebra crossings")])
        self.link("s-linked-0001", self.p, "linked")
        declined = self.chat("s-declin-0002", self.other, [self.user("the declined chat talks about zebra stripes")])
        self.link("s-declin-0002", self.p, "declined")
        own = self.chat("s-own-00003", self.p, [self.user("the own chat talks about zebra finches")])
        self.queue(self.p, 1)
        self.queue(self.other, 2)
        self.drain()
        self.assertEqual((self.job(1)["status"], self.job(2)["status"]), ("done", "done"))
        self.assertEqual(self.paths(self.p), sorted([linked, own]))
        self.assertEqual(self.paths(self.other), sorted([linked, declined]))

    def test_s6a3_b_chat_in_a_git_worktree_with_no_sessions_row(self):
        git = ["git", "-C", self.p["root"], "-c", "user.name=t", "-c", "user.email=t@example.invalid"]
        tree = os.path.join(self.t, "trees", "feature-x")
        os.makedirs(os.path.dirname(tree))
        for args in (["commit", "-q", "--allow-empty", "-m", "first"], ["worktree", "add", "-q", tree]):
            subprocess.run(git + args, check=True, capture_output=True, env=self.env(), timeout=30)
        inside = self.write(self.chat_path("s-tree-00001", "-trees-feature-x"),
                            [{"type": "ai-title", "sessionId": "s-tree-00001", "aiTitle": "t"},
                             self.user("a chat in the worktree about the parser", "s-tree-00001", tree)])
        self.write(self.chat_path("s-else-00002", "-capsule"),
                   [self.user("a chat of the other project about the parser", "s-else-00002", self.other["root"])])
        self.write(self.chat_path("s-none-00003", "-nowhere"),
                   [self.user("a chat of no project about the parser", "s-none-00003", self.work)])
        self.index(self.p)
        self.assertEqual(self.paths(self.p), [inside])
        self.assertEqual(self.iq(self.p, "SELECT sid, chain, agent FROM files"),
                         [{"sid": "s-tree-00001", "chain": "s-tree-00001", "agent": None}])

    def test_s6a3_c_subagent_file_in_and_distiller_chat_out(self):
        main = self.chat("s-main-00001", self.p, [self.user("please check the importer")])
        agent = self.write(self.agent_path("s-main-00001", "a1b2c3d4e5f6"),
                           [self.user("look at the importer module", "s-main-00001", self.p["root"], isSidechain=True),
                            self.assistant("the importer reads version 2 files", "s-main-00001")])
        self.chat("s-dist-00002", self.p, [self.user("PA-DISTILLER\nRead the window and print lines.")])
        self.chat("s-prio-00003", self.p, [self.user("PA-PRIORITY\nSort these entries.")])
        self.index(self.p)
        self.assertEqual(self.paths(self.p), sorted([main, agent]))
        files = {r["path"]: (r["sid"], r["agent"]) for r in self.iq(self.p, "SELECT path, sid, agent FROM files")}
        self.assertEqual(files, {main: ("s-main-00001", None), agent: ("s-main-00001", "a1b2c3d4e5f6")})
        self.assertEqual(self.msgs(self.p, agent), [(1, "user", "look at the importer module"),
                                                    (2, "assistant", "the importer reads version 2 files")])

    def test_s6a3_d_no_file_outside_the_claude_projects_folder(self):
        inside = self.chat("s-in-000001", self.p, [self.user("a chat inside the projects folder")])
        outside = os.path.join(self.t, "outside")
        self.chat("s-out-00002", self.p, [self.user("a transcript path outside the folder")],
                  path=os.path.join(outside, "s-out-00002.jsonl"))
        target = self.write(os.path.join(outside, "target.jsonl"), [self.user("the target of a link")])
        link = self.chat_path("s-link-0003")
        os.symlink(target, link)
        self.chat("s-link-0003", self.p, [], path=link)
        twin = self.chat_path("s-link-0004")                   # a link to a chat file inside the folder is out too
        os.symlink(inside, twin)
        self.chat("s-link-0004", self.p, [], path=twin)
        self.index(self.p)
        self.assertEqual(self.paths(self.p), [inside])
        self.assertEqual([r["path"] for r in self.iq(self.p, "SELECT path FROM files")], [inside])


if __name__ == "__main__":
    unittest.main()
