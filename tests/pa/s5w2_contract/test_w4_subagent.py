"""Step 4: clauses W2-4A to W2-4I. Mode capture except W2-4I."""
import os
import unittest

from s5w2_helper import Case, SID, UNSEEN, at, blocked, ms, pair


class Step4(Case):
    def sub_block(self, name="agent-a1b2.jsonl", tool_id="toolu_s", sid=SID):
        return self.sub(name, blocked(tool_id, ts=ms(10)), sid)

    # ---- W2-4A ----
    def test_W2_4A_blocked_call_has_parent_sid_and_agent_id(self):
        self.session()
        self.sub_block()
        self.scan(1)
        row = self.one_gb("toolu_s")
        self.assertEqual((row["sid"], row["agent_id"], row["project_id"]), (SID, "a1b2", self.project_id))

    def test_W2_4A_commit_pair_gives_a_moment_of_the_parent(self):
        self.session()
        self.sub("agent-a1b2.jsonl", pair("toolu_k", "git commit -m x"))
        self.scan(1)
        row = self.one_km("toolu_k")
        self.assertEqual((row["sid"], row["type"]), (SID, "commit"))

    def test_W2_4A_two_files_give_two_agent_ids(self):
        self.session()
        self.sub_block("agent-one.jsonl", "toolu_1")
        self.sub_block("agent-two.jsonl", "toolu_2")
        self.scan(1)
        self.assertEqual((self.one_gb("toolu_1")["agent_id"], self.one_gb("toolu_2")["agent_id"]), ("one", "two"))

    # ---- W2-4B ----
    def test_W2_4B_file_gets_a_cursor_row_with_parent_sid(self):
        self.session()
        path = self.sub_block()
        self.scan(1)
        self.assertEqual(self.cursor_rows(path), [(SID, os.path.getsize(path))])

    def test_W2_4B_second_job_with_no_new_bytes_changes_nothing(self):
        self.session()
        path = self.sub_block()
        self.scan(1)
        before = (self.gb("toolu_s"), self.km("toolu_s"), self.cursor_rows(path))
        self.scan(2, now=at(240))
        self.assertEqual((self.gb("toolu_s"), self.km("toolu_s"), self.cursor_rows(path)), before)

    def test_W2_4B_new_records_are_read_by_the_next_job(self):
        self.session()
        path = self.sub_block()
        self.scan(1)
        self.sub_block(tool_id="toolu_more")
        self.scan(2, now=at(240))
        self.one_gb("toolu_more")
        self.assertEqual(self.cursor_rows(path), [(SID, os.path.getsize(path))])

    def test_W2_4B_read_starts_at_the_cursor(self):
        self.session()
        path = self.sub_block(tool_id="toolu_behind")
        self.set_cursor(path, os.path.getsize(path))
        self.sub_block(tool_id="toolu_ahead")
        self.scan(1)
        self.one_gb("toolu_ahead")
        self.assert_no_rows("toolu_behind")

    # ---- W2-4C ----
    def typed_in_sub(self, sid=SID):
        self.sub("agent-a.jsonl", [self.typed_record(sid, self.root, UNSEEN, "p-sub", "u-sub")]
                 + blocked("toolu_s", sid=sid), sid)
        self.scan(1, sid)
        self.one_gb("toolu_s")

    def test_W2_4C_typed_record_in_subagent_file_gives_no_owner_input(self):
        self.session()
        self.typed_in_sub()
        self.assertEqual(self.owner_rows("prompt:p-sub", "tx:u-sub"), [])

    def test_W2_4C_parent_interactive_0_stays_0(self):
        sid = "sess-hid-0003"
        self.headless(sid)
        self.typed_in_sub(sid)
        self.assertEqual(self.interactive(sid), 0)

    def test_W2_4C_parent_interactive_1_stays_1(self):
        self.session()
        self.assertEqual(self.interactive(), 1)
        self.typed_in_sub()
        self.assertEqual(self.interactive(), 1)

    # ---- W2-4D ----
    def saved(self):
        self.session()
        path = self.sub_block()
        self.add(pair("toolu_main", "git commit -m x"))
        self.add_unseen()
        self.assertEqual(self.save()[0], 0)
        self.one_km("toolu_main")
        return path

    def test_W2_4D_inline_scan_reads_no_subagent_file(self):
        path = self.saved()
        self.assert_no_rows("toolu_s")
        self.assertEqual(self.cursor_rows(path), [])

    def test_W2_4D_next_scan_job_writes_the_subagent_rows(self):
        self.saved()
        self.scan(1)
        self.one_gb("toolu_s")
        self.one_km("toolu_s")

    # ---- W2-4E ----
    def ignored(self, relative):
        self.session()
        path = os.path.join(os.path.dirname(self.paths[SID]), SID, relative)
        self.write(path, blocked("toolu_no"))
        self.sub_block("agent-fine.jsonl")
        self.scan(1)
        self.one_gb("toolu_s")
        self.assert_no_rows("toolu_no")
        self.assertEqual(self.cursor_rows(path), [])

    def test_W2_4E_empty_id_is_ignored(self):
        self.ignored("subagents/agent-.jsonl")

    def test_W2_4E_name_without_agent_prefix_is_ignored(self):
        self.ignored("subagents/notes.jsonl")

    def test_W2_4E_txt_suffix_is_ignored(self):
        self.ignored("subagents/agent-x.txt")

    def test_W2_4E_bak_suffix_is_ignored(self):
        self.ignored("subagents/agent-x.jsonl.bak")

    def test_W2_4E_dot_in_id_is_ignored(self):
        self.ignored("subagents/agent-a.b.jsonl")

    def test_W2_4E_space_in_id_is_ignored(self):
        self.ignored("subagents/agent-a b.jsonl")

    def test_W2_4E_id_of_65_characters_is_ignored(self):
        self.ignored("subagents/agent-" + "a" * 65 + ".jsonl")

    def test_W2_4E_file_in_another_folder_is_ignored(self):
        self.ignored("other/agent-q.jsonl")

    def test_W2_4E_folder_with_a_file_name_is_ignored(self):
        self.ignored("subagents/agent-y.jsonl/agent-inner.jsonl")
        self.assertEqual(self.cursor_paths("agent-y.jsonl"), [])

    def test_W2_4E_id_of_64_characters_is_read(self):
        self.session()
        self.sub_block("agent-" + "a" * 64 + ".jsonl")
        self.scan(1)
        self.assertEqual(self.one_gb("toolu_s")["agent_id"], "a" * 64)

    def fifo(self):
        self.session()
        self.sub_block("agent-a.jsonl", "toolu_a")
        self.sub_block("agent-z.jsonl", "toolu_z")
        path = os.path.join(self.sub_folder(), "agent-p.jsonl")
        os.mkfifo(path)
        self.scan(1)
        return path

    def test_W2_4E_fifo_is_not_opened(self):
        path = self.fifo()
        self.assertEqual(self.cursor_rows(path), [])

    def test_W2_4E_other_files_next_to_a_fifo_are_read(self):
        self.fifo()
        self.one_gb("toolu_a")
        self.one_gb("toolu_z")

    # ---- W2-4F ----
    def no_folder(self, make):
        self.session()
        if make:
            os.makedirs(os.path.join(os.path.dirname(self.paths[SID]), SID))
        self.scan(1)
        self.assertEqual(self.events("error"), [])

    def test_W2_4F_no_sid_folder_ends_done(self):
        self.no_folder(False)

    def test_W2_4F_sid_folder_without_subagents_ends_done(self):
        self.no_folder(True)

    # ---- W2-4G ----
    def test_W2_4G_subagents_folder_linked_outside_is_not_read(self):
        self.session()
        outside = os.path.join(self.t, "outside")
        real = self.write(os.path.join(outside, "agent-out.jsonl"), blocked("toolu_no"))
        os.makedirs(os.path.dirname(self.sub_folder()))
        os.symlink(outside, self.sub_folder())
        self.scan(1)
        self.assert_no_rows("toolu_no")
        self.assertEqual(self.cursor_paths(real), [])

    def linked_file(self):
        self.session()
        real = self.write(os.path.join(self.t, "outside", "real.jsonl"), blocked("toolu_no"))
        self.sub_block("agent-fine.jsonl")
        link = os.path.join(self.sub_folder(), "agent-z.jsonl")
        os.symlink(real, link)
        self.scan(1)
        return real, link

    def test_W2_4G_file_linked_outside_is_not_read(self):
        real, link = self.linked_file()
        self.assert_no_rows("toolu_no")
        self.assertEqual(self.cursor_paths(real) + self.cursor_paths(link), [])

    def test_W2_4G_other_files_next_to_a_link_are_read(self):
        self.linked_file()
        self.one_gb("toolu_s")

    # ---- W2-4H ----
    def test_W2_4H_subagent_hook_and_scan_count_once(self):
        self.session()
        self.fail_hook("toolu_s", agent_id="a1b2", agent_type="general")
        self.sub_block("agent-a1b2.jsonl")
        self.scan(1)
        self.assertEqual(len(self.cursor_paths("agent-a1b2.jsonl")), 1)
        self.assertEqual([r["agent_id"] for r in self.gb("toolu_s")], ["a1b2"])

    # ---- W2-4I ----
    def parent_due(self, mode_live=True, words=None):
        if mode_live:
            self.live()
        if words:
            self.session(SID, words)
        else:
            self.session()
        self.pad(12)
        self.x("UPDATE sessions SET last_key_moment_distill = NULL WHERE sid = ?", (SID,))
        self.sub("agent-a.jsonl", pair("toolu_k", "git commit -m x"))
        self.hold_distill_slots()
        self.scan(1)

    def test_W2_4I_subagent_key_moment_queues_distill_for_the_parent(self):
        self.parent_due()
        self.one_km("toolu_k")
        self.assertEqual(self.triggers("distill"), [("queued", ["key_moment"])])

    def test_W2_4I_mode_capture_queues_none(self):
        self.parent_due(mode_live=False)
        self.one_km("toolu_k")
        self.assertEqual(self.jobs("distill"), [])

    def test_W2_4I_PA_DISTILLER_parent_gives_no_subagent_row(self):
        self.parent_due(mode_live=False, words="PA-DISTILLER read the window below")
        self.assert_no_rows("toolu_k")


if __name__ == "__main__":
    unittest.main()
