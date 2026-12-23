"""Step 5: clauses W2-5A to W2-5H. Mode capture."""
import unittest

from s5w2_helper import (BLOCKED, Case, ELL, GOOD, GOOD_SHAPE, MASK, OWNER2, SHAPE, SID, SID2, TOKEN, at, blocked,
                         empty, good, pair, reads, tool_result, tool_use, use_block)


class Step5(Case):
    def scanned(self, records):
        self.session()
        self.add(records)
        self.scan(1)
        return self.one_gb("toolu_g")

    def alt(self, tool_id="toolu_g"):
        return self.one_gb(tool_id)["alternative"]

    def test_W2_5A_next_good_bash_call_gives_the_normalised_command(self):
        row = self.scanned(blocked("toolu_g", "rm -rf build") + good("toolu_ok", BLOCKED))
        self.assertEqual(row["alternative"], SHAPE)

    # ---- W2-5B ----
    def test_W2_5B_fifth_tool_use_is_used(self):
        row = self.scanned(blocked("toolu_g") + reads("toolu_r", 4) + good("toolu_ok"))
        self.assertEqual(row["alternative"], GOOD_SHAPE)

    def test_W2_5B_sixth_tool_use_is_not_used(self):
        row = self.scanned(blocked("toolu_g") + reads("toolu_r", 5) + good("toolu_ok"))
        self.assertTrue(empty(row["alternative"]))

    def test_W2_5B_read_call_is_never_the_alternative(self):
        row = self.scanned(blocked("toolu_g") + reads("toolu_r", 2))
        self.assertTrue(empty(row["alternative"]))

    def test_W2_5B_failed_bash_call_is_skipped(self):
        row = self.scanned(blocked("toolu_g") + pair("toolu_f", "make deploy-x", "exit status 1", True)
                           + good("toolu_ok"))
        self.assertEqual(row["alternative"], GOOD_SHAPE)

    def test_W2_5B_first_good_call_wins(self):
        row = self.scanned(blocked("toolu_g") + good("toolu_ok") + good("toolu_ok2", "echo second"))
        self.assertEqual(row["alternative"], GOOD_SHAPE)

    def test_W2_5B_block_order_inside_a_record_counts(self):
        use = tool_use("toolu_ok", GOOD)
        use["message"]["content"].append(use_block("toolu_ok2", "echo second"))
        row = self.scanned(blocked("toolu_g") + [use, tool_result("toolu_ok2", "x"), tool_result("toolu_ok", "x")])
        self.assertEqual(row["alternative"], GOOD_SHAPE)

    # ---- W2-5C ----
    def test_W2_5C_main_file_call_is_not_used_for_a_subagent_block(self):
        self.session()
        self.sub("agent-a.jsonl", blocked("toolu_g"))
        self.add(good("toolu_ok"))
        self.scan(1)
        self.assertTrue(empty(self.alt()))

    def test_W2_5C_subagent_call_is_not_used_for_a_main_block(self):
        self.session()
        self.add(blocked("toolu_g"))
        self.sub("agent-a.jsonl", good("toolu_ok"))
        self.scan(1)
        self.assertTrue(empty(self.alt()))

    def test_W2_5C_call_of_another_session_is_not_used(self):
        self.session()
        self.session(SID2, OWNER2)
        self.add(blocked("toolu_g"))
        self.add(good("toolu_ok", sid=SID2), SID2)
        self.scan(1)
        self.scan(2, SID2, now=at(150))
        self.scan(3, now=at(180))
        self.assertTrue(empty(self.alt()))

    # ---- W2-5D ----
    def test_W2_5D_later_scan_fills_and_changes_no_other_column(self):
        first = self.scanned(blocked("toolu_g"))
        self.assertTrue(empty(first["alternative"]))
        self.add(reads("toolu_r", 1) + good("toolu_ok"))
        self.scan(2, now=at(180))
        second = self.one_gb("toolu_g")
        self.assertEqual(second["alternative"], GOOD_SHAPE)
        self.assertEqual(dict(second, alternative=None), dict(first, alternative=None))

    def test_W2_5D_result_of_the_fifth_call_arrives_later(self):
        row = self.scanned(blocked("toolu_g") + reads("toolu_r", 4) + [tool_use("toolu_ok", GOOD)])
        self.assertTrue(empty(row["alternative"]))
        self.add([tool_result("toolu_ok", "done")])
        self.scan(2, now=at(180))
        self.assertEqual(self.alt(), GOOD_SHAPE)

    # ---- W2-5E ----
    def test_W2_5E_complete_window_stays_empty(self):
        self.scanned(blocked("toolu_g") + reads("toolu_r", 5))
        self.add(good("toolu_ok"))
        self.scan(2, now=at(180))
        self.assertTrue(empty(self.alt()))

    # ---- W2-5F ----
    def hook_row(self):
        self.session()
        self.fail_hook("toolu_g")
        first = self.one_gb("toolu_g")
        self.assertTrue(empty(first["alternative"]))
        self.add(blocked("toolu_g") + good("toolu_ok"))
        return first

    def test_W2_5F_scan_job_fills_a_hook_row(self):
        first = self.hook_row()
        self.scan(1)
        row = self.one_gb("toolu_g")
        self.assertEqual(row["alternative"], GOOD_SHAPE)
        self.assertEqual(dict(row, alternative=None), dict(first, alternative=None))

    def inline_on_hook_row(self):
        self.hook_row()
        self.add_unseen()
        self.assertEqual(self.save()[0], 0)
        self.assertEqual(self.cursor(), self.size())

    def test_W2_5F_inline_scan_does_not_fill_a_hook_row(self):
        self.inline_on_hook_row()
        self.assertTrue(empty(self.alt()))

    def test_W2_5F_scan_job_fills_after_the_inline_scan(self):
        self.inline_on_hook_row()
        self.scan(1)
        self.assertEqual(self.alt(), GOOD_SHAPE)

    def test_W2_5F_inline_scan_sets_the_alternative_of_a_new_row(self):
        self.session()
        self.add(blocked("toolu_g") + good("toolu_ok"))
        self.add_unseen()
        self.assertEqual(self.save()[0], 0)
        self.assertEqual(self.alt(), GOOD_SHAPE)

    # ---- W2-5G ----
    def test_W2_5G_long_alternative_is_cut(self):
        command = "run " + "z" * 150
        row = self.scanned(blocked("toolu_g") + good("toolu_ok", command))
        self.assertEqual(row["alternative"], command[:117] + ELL)

    def test_W2_5G_secret_in_the_alternative_is_masked(self):
        row = self.scanned(blocked("toolu_g") + good("toolu_ok", "push --with " + TOKEN + " now"))
        self.assertIn(MASK, row["alternative"])
        self.assert_not_stored_or_logged(TOKEN)

    # ---- W2-5H ----
    def has_alternative(self):
        return [e.get("has_alternative") for e in self.events("guard_block")]

    def test_W2_5H_log_line_has_alternative_true(self):
        self.scanned(blocked("toolu_g") + good("toolu_ok"))
        self.assertEqual(self.has_alternative(), [True])

    def test_W2_5H_log_line_has_alternative_false(self):
        self.scanned(blocked("toolu_g"))
        self.assertEqual(self.has_alternative(), [False])

    def test_W2_5H_fill_queues_a_guard_line_job(self):
        self.scanned(blocked("toolu_g"))
        self.assertEqual(len(self.guard_jobs()), 1)
        self.add(good("toolu_ok"))
        self.scan(2, now=at(180))
        self.assertEqual(self.alt(), GOOD_SHAPE)
        self.assertEqual([j["status"] for j in self.guard_jobs()], ["done", "done"])


if __name__ == "__main__":
    unittest.main()
