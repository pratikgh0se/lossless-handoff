"""Step 3: clauses W2-3A to W2-3P. Mode capture except W2-3F and W2-3G. No read of `alternative`."""
import json
import os
import time
import unittest

from s5w2_helper import (BLOCKED, Case, ELL, ERROR, MASK, REASON, SHAPE, SID, SID2, OWNER2, TOKEN, UNSEEN, at,
                         blen, blocked, cut_bytes, job_id, ms, pair, said, stamp, tool_result, tool_use)


def no_alt(rows):
    return [{k: v for k, v in r.items() if k != "alternative"} for r in rows]


class Step3(Case):
    def scanned(self, records):
        self.session()
        self.add(records)
        self.scan(1)

    # ---- W2-3A ----
    def moment(self, command, kind, content="ok", is_error=False):
        self.scanned(pair("toolu_k", command, content, is_error, ts=ms(11), use_ts=ms(3)))
        row = self.one_km("toolu_k")
        self.assertEqual((row["sid"], row["type"], row["ts"], row["detail"]), (SID, kind, ms(11), command))

    def test_W2_3A_commit_pair_gives_commit(self):
        self.moment("git commit -m x", "commit")

    def test_W2_3A_gh_pr_create_gives_pr(self):
        self.moment("gh pr create --fill", "pr")

    def test_W2_3A_glab_mr_merge_gives_pr(self):
        self.moment("glab mr merge 12", "pr")

    def test_W2_3A_failed_build_gives_build_fail(self):
        self.moment("go test ./...", "build_fail", "exit status 1", True)

    def test_W2_3A_blocked_call_gives_guard(self):
        self.moment(BLOCKED, "guard", ERROR, True)

    def test_W2_3A_blocked_build_command_gives_guard_not_build_fail(self):
        self.moment("go test ./...", "guard", ERROR, True)

    def test_W2_3A_result_without_is_error_counts_as_success(self):
        self.moment("git commit -m x", "commit", "ok", None)

    def test_W2_3A_detail_has_no_control_chars_and_collapsed_spaces(self):
        self.scanned(pair("toolu_k", "git  commit -m 'a\nb'\t--quiet"))
        self.assertEqual(self.one_km("toolu_k")["detail"], "git commit -m 'a b' --quiet")

    def test_W2_3A_result_text_list_is_read(self):
        content = [{"type": "text", "text": "PreToolUse:Bash hook error: BLOCKED by dcg deploy"},
                   {"type": "text", "text": "reason: " + REASON}]
        self.scanned(pair("toolu_k", BLOCKED, content, True))
        self.assertEqual(self.one_gb("toolu_k")["reason"], REASON)

    def no_moment(self, records):
        self.scanned(records)
        self.assertEqual(self.cursor(), self.size())
        self.assert_no_rows("toolu_k")

    def test_W2_3A_plain_call_gives_no_row(self):
        self.no_moment(pair("toolu_k", "ls -la"))

    def test_W2_3A_failed_commit_gives_no_row(self):
        self.no_moment(pair("toolu_k", "git commit -m x", "nothing to commit", True))

    def test_W2_3A_successful_build_gives_no_row(self):
        self.no_moment(pair("toolu_k", "go test ./...", "ok"))

    def test_W2_3A_tool_use_without_result_gives_no_row(self):
        self.no_moment([tool_use("toolu_k", "git commit -m x")])

    # ---- W2-3B ----
    def block(self, error, command=BLOCKED):
        self.scanned(blocked("toolu_g", command, error, ts=ms(12)))
        return self.one_gb("toolu_g")

    def test_W2_3B_blocked_call_gives_the_row_of_8_1(self):
        row = self.block(ERROR)
        self.assertEqual([row[k] for k in ("project_id", "tool", "guard", "reason", "shape", "sid", "agent_id", "ts")],
                         [self.project_id, "Bash", "dcg", REASON, SHAPE, SID, None, ms(12)])

    def test_W2_3B_guard_is_first_word_after_hook_error(self):
        self.assertEqual(self.block("PreToolUse:Bash hook error: gitguard refused this")["guard"], "gitguard")

    def test_W2_3B_guard_is_hook_when_no_word_follows(self):
        self.assertEqual(self.block("PreToolUse:Bash hook error")["guard"], "hook")

    def test_W2_3B_reason_is_first_matching_line_in_any_case(self):
        error = ("PreToolUse:Bash hook error: BLOCKED by dcg\nplain second line\n"
                 "WHY : the branch is frozen\nrule: another one")
        self.assertEqual(self.block(error)["reason"], "the branch is frozen")

    def test_W2_3B_reason_falls_back_to_second_non_empty_line(self):
        error = "PreToolUse:Bash hook error: BLOCKED by dcg\n\n\nthe branch is frozen\nthird"
        self.assertEqual(self.block(error)["reason"], "the branch is frozen")

    # ---- W2-3C ----
    def field(self, guard="dcg", reason=REASON, command="run it"):
        error = "PreToolUse:Bash hook error: BLOCKED by %s\nreason: %s" % (guard, reason)
        return self.block(error, command)

    def assert_cut(self, stored, full, limit):
        self.assertTrue(stored.endswith(ELL))
        self.assertLessEqual(blen(stored), limit)
        self.assertTrue(full.startswith(stored[:-1]))
        self.assertGreaterEqual(blen(stored), limit - 3)

    def test_W2_3C_guard_of_24_bytes_is_whole(self):
        self.assertEqual(self.field(guard="z" * 24)["guard"], "z" * 24)

    def test_W2_3C_guard_of_25_bytes_is_cut(self):
        self.assertEqual(self.field(guard="z" * 25)["guard"], "z" * 21 + ELL)

    def test_W2_3C_reason_of_120_bytes_is_whole(self):
        self.assertEqual(self.field(reason="z" * 120)["reason"], "z" * 120)

    def test_W2_3C_reason_of_121_bytes_is_cut(self):
        self.assertEqual(self.field(reason="z" * 121)["reason"], "z" * 117 + ELL)

    def test_W2_3C_shape_of_120_bytes_is_whole(self):
        command = "run " + "z" * 116
        self.assertEqual(self.field(command=command)["shape"], command)

    def test_W2_3C_shape_of_121_bytes_is_cut(self):
        command = "run " + "z" * 117
        self.assertEqual(self.field(command=command)["shape"], command[:117] + ELL)

    def test_W2_3C_detail_of_300_bytes_is_whole(self):
        command = "git commit -m " + "z" * 286
        self.scanned(pair("toolu_k", command))
        self.assertEqual(self.one_km("toolu_k")["detail"], command)

    def test_W2_3C_detail_of_301_bytes_is_cut(self):
        command = "git commit -m " + "z" * 287
        self.scanned(pair("toolu_k", command))
        self.assertEqual(self.one_km("toolu_k")["detail"], command[:297] + ELL)

    def test_W2_3C_cut_does_not_split_a_2_byte_character(self):
        reason = "z" + "\u00e9" * 70
        self.assert_cut(self.field(reason=reason)["reason"], reason, 120)

    def test_W2_3C_cut_does_not_split_a_3_byte_character(self):
        reason = "z" + "\u20ac" * 50
        self.assert_cut(self.field(reason=reason)["reason"], reason, 120)

    # ---- W2-3D ----
    def hook_then_scan_block(self):
        self.session()
        self.fail_hook("toolu_g")
        self.add(blocked("toolu_g", ts=ms(28)))
        before = (self.km("toolu_g"), no_alt(self.gb("toolu_g")))
        self.assertEqual((len(before[0]), len(before[1])), (1, 1))
        self.scan(1)
        self.assertEqual(self.cursor(), self.size())
        return before

    def test_W2_3D_hook_block_and_scan_count_once(self):
        before = self.hook_then_scan_block()
        self.assertEqual((self.km("toolu_g"), no_alt(self.gb("toolu_g"))), before)
        self.assertEqual(len(self.events("guard_block")), 1)

    def test_W2_3D_hook_commit_and_scan_count_once(self):
        self.session()
        self.ok_hook("toolu_k", "git commit -m x")
        self.add(pair("toolu_k", "git commit -m x", ts=ms(28)))
        before = self.km("toolu_k")
        self.assertEqual(len(before), 1)
        self.scan(1)
        self.assertEqual(self.km("toolu_k"), before)

    def test_W2_3D_second_scan_changes_nothing(self):
        self.scanned(blocked("toolu_g") + pair("toolu_k", "git commit -m x"))
        before = (self.km("toolu_g"), self.km("toolu_k"), no_alt(self.gb("toolu_g")), self.cursor())
        self.scan(2, now=at(240))
        self.assertEqual((self.km("toolu_g"), self.km("toolu_k"), no_alt(self.gb("toolu_g")), self.cursor()), before)
        self.assertEqual(len(self.events("guard_block")), 1)

    # ---- W2-3E ----
    def test_W2_3E_new_block_queues_and_runs_a_guard_line_job(self):
        self.scanned(blocked("toolu_g"))
        self.assertEqual([j["status"] for j in self.guard_jobs()], ["done"])

    def test_W2_3E_three_new_blocks_make_one_guard_line_job(self):
        self.scanned(blocked("toolu_g1") + blocked("toolu_g2") + blocked("toolu_g3"))
        self.assertEqual([j["status"] for j in self.guard_jobs()], ["done"])

    # ---- W2-3F ----
    def moment_setup(self, open_bytes=4000, last=None, mode_live=True, moments=1):
        if mode_live:
            self.live()
        self.session()
        for i in range(moments):
            self.add(pair("toolu_k%d" % i, "git commit -m x%d" % i))
        self.pad(12)
        self.x("UPDATE sessions SET distill_off = ?, last_key_moment_distill = ? WHERE sid = ?",
               (self.size() - open_bytes, last, SID))
        self.hold_distill_slots()

    def last_value(self):
        return self.q("SELECT last_key_moment_distill AS v FROM sessions WHERE sid = ?", (SID,))[0]["v"]

    def assert_queued(self):
        self.one_km("toolu_k0")
        self.assertEqual(self.triggers("distill"), [("queued", ["key_moment"])])
        self.assertLessEqual(stamp(ms(120)), stamp(self.last_value()))
        self.assertLessEqual(stamp(self.last_value()), stamp(ms(420)))

    def assert_not_queued(self, last=None):
        self.one_km("toolu_k0")
        self.assertEqual(self.jobs("distill"), [])
        self.assertEqual(self.last_value(), last)

    def test_W2_3F_key_moment_at_4000_open_bytes_queues_distill(self):
        self.moment_setup()
        self.scan(1)
        self.assert_queued()

    def test_W2_3F_3999_open_bytes_queue_none(self):
        self.moment_setup(open_bytes=3999)
        self.scan(1)
        self.assert_not_queued()

    def test_W2_3F_last_distill_14_minutes_ago_queues_none(self):
        last = ms(120 - 14 * 60)
        self.moment_setup(last=last)
        self.scan(1)
        self.assert_not_queued(last)

    def test_W2_3F_last_distill_16_minutes_ago_queues_distill(self):
        self.moment_setup(last=ms(120 - 16 * 60))
        self.scan(1)
        self.assert_queued()

    def test_W2_3F_mode_capture_queues_none(self):
        self.moment_setup(mode_live=False)
        self.scan(1)
        self.assert_not_queued()

    def test_W2_3F_interactive_0_queues_none(self):
        sid = "sess-hid-0003"
        self.live()
        self.headless(sid)
        self.add(pair("toolu_k0", "git commit -m x0", sid=sid), sid)
        self.pad(12, sid)
        self.x("UPDATE sessions SET distill_off = ?, last_key_moment_distill = NULL WHERE sid = ?",
               (self.size(sid) - 4000, sid))
        self.hold_distill_slots()
        self.scan(1, sid)
        self.one_km("toolu_k0")
        self.assertEqual(self.jobs("distill", sid), [])
        self.assertIsNone(self.q("SELECT last_key_moment_distill AS at FROM sessions WHERE sid = ?", (sid,))[0]["at"])

    def test_W2_3F_pair_stored_by_a_hook_queues_none(self):
        self.live()
        self.session()
        self.ok_hook("toolu_k0", "git commit -m x0")
        self.add(pair("toolu_k0", "git commit -m x0"))
        self.pad(12)
        self.x("UPDATE sessions SET distill_off = ?, last_key_moment_distill = NULL WHERE sid = ?",
               (self.size() - 4000, SID))
        self.x("DELETE FROM jobs")
        self.hold_distill_slots()
        self.scan(1)
        self.assert_not_queued()

    def test_W2_3F_two_new_key_moments_queue_one_job(self):
        self.moment_setup(moments=2)
        self.scan(1)
        self.one_km("toolu_k1")
        self.assert_queued()

    def test_W2_3O_inline_scan_queues_a_distill_job(self):
        self.moment_setup()
        self.add_unseen()
        self.assertEqual(self.save()[0], 0)
        self.one_km("toolu_k0")
        self.assertEqual(self.triggers("distill"), [("queued", ["key_moment"])])

    # ---- W2-3G ----
    def test_W2_3G_distill_job_that_finds_a_key_moment_queues_one_empty_job(self):
        self.stub_calls = 1
        self.live()
        self.session()
        self.pad(12)
        self.add(pair("toolu_k", "git commit -m x"))
        self.seed_job(1, "distill")
        self.drain()
        self.one_km("toolu_k")
        jobs = self.jobs("distill")
        self.assertEqual(len(jobs), 2)
        first = self.job(1)
        self.assertEqual((first["status"], first["calls"]), ("done", 1))
        second = [j for j in jobs if j["id"] != job_id(1)][0]
        self.assertEqual((second["status"], second["calls"], json.loads(second["trigger"])),
                         ("done", 0, ["key_moment"]))
        self.assertEqual(second["window_from"], second["window_to"])
        self.assertEqual(self.calls(), 1)
        self.drain(now=at(240))
        self.assertEqual([c for c, _ in self.drains()], [2, 0])

    # ---- W2-3H ----
    def two_sides(self):
        self.session()
        self.add([tool_use("toolu_g", BLOCKED, ts=ms(10))])
        self.add([said("big%d" % i, "x" * 3000) for i in range(100)])
        self.scan(1)
        self.assertEqual(self.cursor(), self.size())
        self.assert_no_rows("toolu_g")
        self.add([tool_result("toolu_g", ERROR, True, ts=ms(40))])
        self.scan(2, now=at(180))

    def test_W2_3H_result_after_the_cursor_gives_the_rows(self):
        self.two_sides()
        self.assertEqual((self.one_gb("toolu_g")["shape"], self.one_km("toolu_g")["detail"]), (SHAPE, BLOCKED))

    # ---- W2-3I ----
    def torn(self):
        self.session()
        self.add([tool_use("toolu_g", BLOCKED)])
        start = self.size()
        line = json.dumps(tool_result("toolu_g", ERROR, True))
        with open(self.paths[SID], "a", encoding="utf-8") as f:
            f.write(line)
        self.scan(1)
        return start

    def test_W2_3I_torn_last_line_is_not_read(self):
        start = self.torn()
        self.assertEqual(self.cursor(), start)
        self.assert_no_rows("toolu_g")

    def test_W2_3I_completed_line_is_read_by_the_next_scan(self):
        self.torn()
        with open(self.paths[SID], "a", encoding="utf-8") as f:
            f.write("\n")
        self.scan(2, now=at(180))
        self.one_gb("toolu_g")
        self.one_km("toolu_g")
        self.assertEqual(self.cursor(), self.size())

    # ---- W2-3J ----
    def rewritten(self):
        self.session()
        self.add(blocked("toolu_old") + [said("big", "x" * 20000)])
        self.scan(1)
        before = (self.km("toolu_old"), no_alt(self.gb("toolu_old")))
        self.assertEqual((len(before[0]), len(before[1])), (1, 1))
        self.write(self.paths[SID], blocked("toolu_old") + blocked("toolu_new"), mode="w")
        self.assertLess(self.size(), self.cursor())
        self.scan(2, now=at(180))
        return before

    def test_W2_3J_rewritten_file_gives_the_new_pair_its_rows(self):
        self.rewritten()
        self.one_km("toolu_new")
        self.one_gb("toolu_new")
        self.assertEqual(self.cursor(), self.size())

    def test_W2_3J_rewritten_file_leaves_the_old_row_unchanged(self):
        before = self.rewritten()
        self.assertEqual((self.km("toolu_old"), no_alt(self.gb("toolu_old"))), before)

    # ---- W2-3K ----
    def test_W2_3K_copied_pair_keeps_the_first_session(self):
        self.session()
        self.session(SID2, OWNER2)
        self.add(blocked("toolu_g"))
        self.scan(1)
        self.add(blocked("toolu_g", sid=SID2), SID2)
        self.scan(2, SID2, now=at(180))
        self.assertEqual(self.cursor(SID2), self.size(SID2))
        self.assertEqual((self.one_km("toolu_g")["sid"], self.one_gb("toolu_g")["sid"]), (SID, SID))

    # ---- W2-3L ----
    def test_W2_3L_interactive_0_gets_moments_and_blocks_and_no_owner_input(self):
        sid = "sess-hid-0003"
        self.headless(sid)
        self.add([self.typed_record(sid, self.root, UNSEEN, "p2", "u2")] + blocked("toolu_g", sid=sid), sid)
        self.scan(1, sid)
        self.assertEqual((self.one_km("toolu_g")["sid"], self.one_gb("toolu_g")["sid"]), (sid, sid))
        self.assertEqual(self.owner_rows("prompt:p2", "tx:u2"), [])

    def test_W2_3L_PA_DISTILLER_transcript_gets_no_row(self):
        self.session(SID, "PA-DISTILLER read the window below")
        self.add([self.typed_record(SID, self.root, UNSEEN, "p2", "u2")] + blocked("toolu_g")
                 + pair("toolu_k", "git commit -m x"))
        self.scan(1)
        self.assert_no_rows("toolu_g", "toolu_k")
        self.assertEqual(self.owner_rows("prompt:p2", "tx:u2"), [])

    def test_W2_3L_transcript_outside_projects_gets_no_row_and_no_cursor(self):
        self.session()
        outside = os.path.join(self.t, "elsewhere", SID + "-out.jsonl")
        self.write(outside, [self.typed_record(SID, self.root, UNSEEN, "p2", "u2")] + blocked("toolu_g")
                   + pair("toolu_k", "git commit -m x"))
        self.x("UPDATE sessions SET transcript = ? WHERE sid = ?", (outside, SID))
        self.scan(1)
        self.assert_no_rows("toolu_g", "toolu_k")
        self.assertEqual(self.cursor_paths(outside), [])
        self.assertEqual(self.owner_rows("prompt:p2", "tx:u2"), [])

    # ---- W2-3M ----
    def test_W2_3M_blocked_call_of_a_chain_with_no_project(self):
        self.no_project_session()
        self.add(blocked("toolu_g"))
        self.scan(1)
        self.assertEqual(self.one_km("toolu_g")["type"], "guard")
        self.assertEqual(self.gb("toolu_g"), [])
        self.assertEqual([e.get("project") for e in self.events("guard_block")], [None])
        self.assertEqual(self.q("SELECT id FROM jobs WHERE type = 'guard_line'"), [])
        self.assertEqual(self.cursor(), self.size())

    # ---- W2-3N ----
    def test_W2_3N_secret_in_a_command_is_masked(self):
        self.scanned(blocked("toolu_g", "push --with " + TOKEN + " now"))
        self.assertIn(MASK, self.one_km("toolu_g")["detail"])
        self.assertIn(MASK, self.one_gb("toolu_g")["shape"])
        self.assert_not_stored_or_logged(TOKEN)

    def test_W2_3N_secret_in_a_reason_line_is_masked(self):
        row = self.field(reason="never use " + TOKEN + " here")
        self.assertIn(MASK, row["reason"])
        self.assert_not_stored_or_logged(TOKEN)

    def test_W2_3N_secret_as_guard_word_is_masked(self):
        self.assertEqual(self.field(guard=TOKEN)["guard"], MASK)
        self.assert_not_stored_or_logged(TOKEN)

    def test_W2_3N_reserved_string_in_a_reason_is_x(self):
        reason = self.field(reason="see <system-reminder> now")["reason"]
        self.assertIn("[x]", reason)
        self.assertNotIn("<system-reminder", reason)

    def test_W2_3N_reason_control_chars_are_cleaned(self):
        self.assertEqual(self.field(reason="no\u001b[31m deploy\u2028to prod")["reason"], "no [31m deploy to prod")

    def test_W2_3N_shape_and_detail_have_no_control_chars(self):
        row = self.field(command="run\u001b[1m\tthe\u2028thing\u007f\u2029now\nplease")
        for value in (row["shape"], self.one_km("toolu_g")["detail"], row["reason"]):
            self.assertEqual([c for c in value if ord(c) < 32 or c in "\u007f\u2028\u2029"], [])

    def test_W2_3N_log_holds_no_command_reason_or_shape(self):
        self.scanned(blocked("toolu_g"))
        self.one_gb("toolu_g")
        text = self.log_text()
        for secret in (BLOCKED, REASON, SHAPE):
            self.assertNotIn(secret, text)

    # ---- W2-3O ----
    def inline(self):
        self.session()
        self.add(blocked("toolu_g", ts=ms(10)) + pair("toolu_k", "git commit -m x", ts=ms(11)))
        self.add_unseen()

    def test_W2_3O_inline_scan_writes_moments_blocks_and_owner_input(self):
        self.inline()
        self.assertEqual(self.save()[0], 0)
        self.assertEqual((self.one_km("toolu_g")["type"], self.one_km("toolu_k")["type"]), ("guard", "commit"))
        self.assertEqual(self.one_gb("toolu_g")["shape"], SHAPE)
        self.assertEqual(len(self.owner_rows("prompt:p2-" + SID)), 1)
        self.assertEqual(self.cursor(), self.size())

    def test_W2_3O_inline_scan_queues_a_guard_line_job(self):
        self.inline()
        self.assertEqual(self.save()[0], 0)
        self.assertEqual([j["status"] for j in self.guard_jobs()], ["queued"])

    def test_W2_3O_inline_scan_starts_no_drain(self):
        self.inline()
        self.assertEqual(self.save(spawn=True)[0], 0)
        self.one_gb("toolu_g")
        self.assert_no_drain()

    # ---- W2-3P ----
    def test_W2_3P_save_with_a_large_unread_transcript(self):
        self.session()
        self.set_cursor(self.paths[SID], self.size())
        records, seeded = [], []
        for i in range(2000):
            tool_id = "toolu_p%04d" % i
            if i % 40 == 0:
                records += blocked(tool_id, error=ERROR + "\n" + "y" * 1800)
                seeded.append((tool_id, True))
            elif i % 40 == 20:
                records += pair(tool_id, "git commit -m x%d" % i, "y" * 1800)
                seeded.append((tool_id, False))
            else:
                records += pair(tool_id, "ls -la", "y" * 1800)
        start = self.size()
        self.add_unseen()
        self.add(records)
        self.assertGreaterEqual(self.size() - start, 4000000)
        began = time.time()
        code, out, _ = self.save(timeout=30)
        self.assertLess(time.time() - began, 20)
        self.assertEqual(code, 0)
        self.assertEqual(json.loads(out).get("status"), "proposed")

        def present():
            moments = {r["tool_use_id"] for r in self.q("SELECT tool_use_id FROM key_moments WHERE sid = ?", (SID,))}
            blocks = {r["tool_use_id"] for r in self.q("SELECT tool_use_id FROM guard_blocks WHERE sid = ?", (SID,))}
            return moments, blocks

        want_moments = {t for t, _ in seeded}
        want_blocks = {t for t, is_block in seeded if is_block}
        if self.cursor() != self.size():
            moments, blocks = present()
            done = [t for t, _ in seeded if t in moments]
            self.assertEqual(done, [t for t, _ in seeded][:len(done)])
            self.assertEqual(blocks, {t for t in done if t in want_blocks})
            self.scan(1, now=at(240))
        self.assertEqual(self.cursor(), self.size())
        self.assertEqual(present(), (want_moments, want_blocks))


if __name__ == "__main__":
    unittest.main()
