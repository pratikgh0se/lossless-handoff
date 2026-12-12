import os
import unittest

from pa_helper import Case, NOW, execute, insert, ms, query


class Projects(Case):
    def setUp(self):
        super().setUp()
        self.root = None

    def prepare(self):
        self.root = self.repo("lossless-handoff")
        self.boot()
        self.make_project(self.root, "LH", pid=2)
        self.entry("LH", 1, "Project rule about logging")
        self.entry("LH", 2, "Project rule about testing")

    def listed(self, *args, **kw):
        r = self.ok("list", "--json", *args, **kw)
        return {x["id"] for x in r.json}

    def assert_lists_project(self, got):
        self.assertIn("LH-D1", got)
        self.assertIn("LH-D2", got)

    def test_s2a_list_from_root(self):
        self.prepare()
        self.assert_lists_project(self.listed(cwd=self.root))

    def test_s2a_list_from_subfolder(self):
        self.prepare()
        sub = self.folder("lossless-handoff", "a", "b")
        self.assert_lists_project(self.listed(cwd=sub))

    def test_s2a_list_from_worktree(self):
        self.prepare()
        self.git(self.root, "commit", "-q", "--allow-empty", "-m", "first")
        tree = os.path.join(self.work, "other-tree")
        self.git(self.root, "worktree", "add", "-q", tree)
        self.assert_lists_project(self.listed(cwd=tree))

    def test_s2a_list_with_project_flag(self):
        self.prepare()
        self.assert_lists_project(self.listed("--project", "LH", cwd=self.folder("elsewhere")))

    def test_s2a_list_plain_folder_project(self):
        root = self.folder("notes-app")
        self.boot()
        self.make_project(root, "NA", pid=3)
        self.entry("NA", 1, "Plain folder rule")
        self.assertIn("NA-D1", self.listed(cwd=root))

    def test_s2a_unknown_project(self):
        self.prepare()
        self.assertEqual(self.run_pa("list", "--project", "ZZ", cwd=self.root).rc, 2)

    def test_s2a_context_from_session_chain(self):
        self.prepare()
        elsewhere = self.folder("elsewhere")
        self.chain_session("sess-one", elsewhere)
        insert(self.common, "chat_projects", chain="sess-one", project_id=2, role="primary",
               source="seed", created_at=ms(NOW))
        self.assert_lists_project(self.listed(cwd=elsewhere, sid="sess-one"))

    def test_s2a_project_flag_beats_cwd(self):
        self.prepare()
        other = self.repo("capsule-corp")
        self.make_project(other, "CC", pid=3)
        self.entry("CC", 1, "Capsule rule")
        got = self.listed("--project", "CC", cwd=self.root)
        self.assertIn("CC-D1", got)
        self.assertNotIn("LH-D1", got)

    def test_s2b_short_id_with_letter(self):
        self.prepare()
        got = self.ok("show", "D2", "--json", cwd=self.root).json
        self.assertEqual(got["text"], "Project rule about testing")
        self.assertEqual(got["file"], "LH")

    def test_s2b_bare_number(self):
        self.prepare()
        got = self.ok("show", "1", "--json", cwd=self.root).json
        self.assertEqual(got["text"], "Project rule about logging")
        self.assertEqual(got["file"], "LH")

    def test_s2b_full_id_needs_no_context(self):
        self.prepare()
        got = self.ok("show", "LH-D1", "--json", cwd=self.folder("elsewhere")).json
        self.assertEqual(got["id"], "LH-D1")
        self.assertEqual(got["file"], "LH")

    def test_s2b_missing_short_id_names_common_id(self):
        self.prepare()
        self.entry("ALL", 7, "Common seventh rule")
        r = self.run_pa("show", "D7", cwd=self.root)
        self.assertEqual(r.rc, 2)
        self.assertIn("unknown_id", r.both)
        self.assertIn("ALL-D7", r.both)

    def test_s2b_missing_short_id_names_linked_id(self):
        self.prepare()
        other = self.repo("capsule-corp")
        self.make_project(other, "CC", pid=3)
        self.entry("CC", 9, "Capsule ninth rule")
        self.chain_session("sess-two", self.root)
        for pid, role in ((2, "primary"), (3, "linked")):
            insert(self.common, "chat_projects", chain="sess-two", project_id=pid, role=role,
                   source="seed", created_at=ms(NOW))
        r = self.run_pa("show", "D9", cwd=self.root, sid="sess-two")
        self.assertEqual(r.rc, 2)
        self.assertIn("unknown_id", r.both)
        self.assertIn("CC-D9", r.both)

    def link(self, prefix, new, old):
        insert(self.db(prefix), "links", from_id=new, to_id=old, type="replaces",
               created_at=ms(NOW), source="seed")

    def show(self, eid):
        return self.ok("show", eid, "--json", cwd=self.folder("elsewhere")).json

    def test_s2c_follows_replaces_link(self):
        self.prepare()
        self.entry("LH", 3, "Old way", status="archived")
        self.link("LH", "LH-D2", "LH-D3")
        got = self.show("LH-D3")
        self.assertEqual(got["id"], "LH-D3")
        self.assertEqual(got["resolved_to"], "LH-D2")

    def test_s2c_follows_moved_to_other_file(self):
        self.prepare()
        self.entry("ALL", 3, "Moved rule")
        self.entry("LH", 3, "Moved rule", status="archived", moved_to="ALL-D3")
        self.assertEqual(self.show("LH-D3")["resolved_to"], "ALL-D3")

    def test_s2c_follows_three_hops(self):
        self.prepare()
        for n in (3, 4, 5):
            self.entry("LH", n, "Version %d of the choice" % n, status="archived")
        self.entry("LH", 6, "Final version of the choice")
        self.link("LH", "LH-D4", "LH-D3")
        self.link("LH", "LH-D5", "LH-D4")
        self.link("LH", "LH-D6", "LH-D5")
        self.assertEqual(self.show("LH-D3")["resolved_to"], "LH-D6")

    def test_s2c_null_without_successor(self):
        self.prepare()
        self.entry("LH", 3, "Lonely archived", status="archived")
        self.assertIsNone(self.show("LH-D3")["resolved_to"])
        self.assertIsNone(self.show("LH-D1")["resolved_to"])

    def test_s2d_newer_project_file_blocks_every_command(self):
        self.prepare()
        self.entry("ALL", 1, "Common rule")
        path = self.db("LH")
        higher = self.version() + 2
        execute(path, "PRAGMA user_version=%d" % higher)
        before = (self.version(path), self.version(), len(self.all_rows("entries")))
        self.assertEqual(self.run_pa("list", "--project", "LH", cwd=self.root).rc, 3)
        self.assertEqual(self.run_pa("list", "--project", "ALL").rc, 3)
        self.assertEqual(self.run_pa("show", "ALL-D1").rc, 3)
        self.assertEqual(self.run_pa("show", "LH-D1").rc, 3)
        self.assertEqual((self.version(path), self.version(), len(self.all_rows("entries"))), before)


if __name__ == "__main__":
    unittest.main()
