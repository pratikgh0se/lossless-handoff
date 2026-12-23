"""Step 4: segments, pieces, context and the model call (S5-3D to S5-3J, S5-4A to S5-4G, S5-1H to S5-1J)."""
import datetime
import os
import shutil
import unittest

from s5_helper import (ARGV, MASK, OWNER, PROMPT, SID, TOKEN, S5Case, alive, at, job_id, kill, ms, result, said,
                       segments, stamp)


class Step4(S5Case):
    def ready(self, *sids):
        self.live()
        for sid in sids or (SID,):
            self.session(sid)

    def one_call(self, **extra):
        """Seed job 1, drain once and return the only call."""
        self.seed_job(1)
        self.drain(**extra)
        calls = self.calls()
        self.assertEqual(len(calls), 1)
        return calls[0]

    def tail(self, call):
        """The segment lines of the call after the first (the session's typed record, S1)."""
        got = segments(call["stdin"])
        self.assertEqual(got[0], "[S1] OWNER typed: " + OWNER)
        return got[1:]

    # ---- S5-4A ----------------------------------------------------------------
    def test_S5_4A_arguments_are_exactly_the_15(self):
        self.ready()
        self.notes()
        self.assertEqual(self.one_call()["argv"], ARGV)

    def test_S5_4A_program_is_run_with_no_shell(self):
        self.ready()
        self.notes()
        named = os.path.join(self.stub_dir, "model cli;$x")
        shutil.copy(self.stub, named)
        self.seed_job(1)
        self.drain(PA_CLAUDE_BIN=named)
        self.assertEqual(len(self.calls()), 1)

    # ---- S5-4B ----------------------------------------------------------------
    def test_S5_4B_environment_has_pa_distiller_and_the_drain_variables(self):
        self.ready()
        self.notes()
        call = self.one_call()
        for k, v in self.env(at(30), PA_DISTILLER="1").items():
            if k != "PATH":
                self.assertEqual(call["env"].get(k), v)

    def test_S5_4B_cwd_is_the_job_folder_and_empty_at_each_call(self):
        self.ready()
        self.bulk(3)
        self.seed_job(1)
        self.drain()
        calls = self.calls()
        self.assertEqual(len(calls), 3)
        for call in calls:
            self.assertEqual(os.path.realpath(call["cwd"]), os.path.realpath(self.job_folder(1)))
            self.assertEqual(call["files"], [])

    def test_S5_4B_job_folder_does_not_exist_after_the_job(self):
        self.ready()
        self.notes()
        self.one_call()
        self.assertFalse(os.path.lexists(self.job_folder(1)))

    def test_S5_4B_job_folder_does_not_exist_after_a_failed_call(self):
        self.ready()
        self.notes()
        self.plan(exit=3)
        self.one_call()
        self.assertFalse(os.path.lexists(self.job_folder(1)))

    def test_S5_4B_job_folder_does_not_exist_after_a_timeout(self):
        self.timed_out()
        self.assertFalse(os.path.lexists(self.job_folder(1)))

    # ---- S5-4C ----------------------------------------------------------------
    def test_S5_4C_stdin_starts_with_the_prompt_then_segments(self):
        self.ready()
        self.notes()
        stdin = self.one_call()["stdin"]
        self.assertTrue(stdin.startswith(PROMPT + "SEGMENTS\n[S1] OWNER typed: " + OWNER + "\n"))

    def test_S5_4C_known_entries_line_ends_stdin_when_there_is_no_context_line(self):
        self.ready()
        self.notes()
        self.assertTrue(self.one_call()["stdin"].endswith("\nKNOWN ENTRIES\n"))

    # ---- S5-3D, S5-3G ---------------------------------------------------------
    def mixed(self):
        self.ready()
        ask = {"questions": [{"question": q, "header": "h", "multiSelect": False,
                              "options": [{"label": a, "description": ""}, {"label": "No", "description": ""}]}
                             for q, a in (("Which color?", "Blue"), ("Which indent?", "Tabs"))],
               "answers": {"Which color?": "Blue", "Which indent?": "Tabs"}, "annotations": {}}
        question = {"type": "assistant", "timestamp": at(0), "message": {"role": "assistant", "content": [
            {"type": "tool_use", "id": "toolu_q", "name": "AskUserQuestion",
             "input": {"questions": ask["questions"]}}]}}
        self.add([
            self.typed("this one has no origin", "p3", origin=False),
            {"type": "assistant", "timestamp": at(0), "message": {"role": "assistant", "content": [
                {"type": "thinking", "thinking": "hidden thought"}]}},
            said("first", "second", tools=[("toolu_1", "ls -la"), ("toolu_2", "make\nbuild   all")]),
            result("toolu_1", "plain output"),
            result("toolu_2", "boom\nfailed", is_error=True),
            {"type": "system", "subtype": "info", "content": "system note"},
            {"type": "ai-title", "aiTitle": "title"},
            question,
            result("toolu_q", "answered", toolUseResult=ask),
            said("done now")])
        return self.one_call()

    def test_S5_3D_owner_claude_and_tool_lines_in_record_order_numbered_from_1(self):
        got = segments(self.mixed()["stdin"])
        self.assertEqual(len(got), 8)
        self.assertTrue(got[4].startswith("[S5] TOOL AskUserQuestion: "))
        del got[4]
        self.assertEqual([got[0], got[1], got[2], got[3], got[6]], [
            "[S1] OWNER typed: " + OWNER, "[S2] CLAUDE: first second", "[S3] TOOL Bash: ls -la",
            "[S4] TOOL Bash: make build all ERROR: boom failed", "[S8] CLAUDE: done now"])

    def test_S5_3D_popup_answers_give_one_owner_popup_line_each_in_order(self):
        got = segments(self.mixed()["stdin"])
        self.assertEqual(got[5:7], ["[S6] OWNER popup: Blue", "[S7] OWNER popup: Tabs"])

    def test_S5_3G_records_that_give_no_segment_are_absent_from_stdin(self):
        stdin = self.mixed()["stdin"].split("\nKNOWN ENTRIES\n")[0]
        for dropped in ("plain output", "system note", "title", "hidden thought", "this one has no origin"):
            self.assertNotIn(dropped, stdin.split("SEGMENTS\n", 1)[1])

    # ---- S5-3E ----------------------------------------------------------------
    def test_S5_3E_owner_typed_content_is_cut_to_2000_bytes_at_a_character_boundary(self):
        self.ready()
        self.add([self.typed("a" * 1999 + "é" * 20, "p2")])
        self.assertEqual(self.tail(self.one_call()), ["[S2] OWNER typed: " + "a" * 1999])

    def test_S5_3E_claude_text_is_cut_to_1500_bytes_at_a_character_boundary(self):
        self.ready()
        self.add([said("b" * 1499 + "€" * 5)])
        self.assertEqual(self.tail(self.one_call()), ["[S2] CLAUDE: " + "b" * 1499])

    def test_S5_3E_tool_input_is_cut_to_200_bytes_at_a_character_boundary(self):
        self.ready()
        self.add([said(tools=[("toolu_1", "c" * 198 + "€" * 3)])])
        self.assertEqual(self.tail(self.one_call()), ["[S2] TOOL Bash: " + "c" * 198])

    def test_S5_3E_error_text_is_cut_to_300_bytes_at_a_character_boundary(self):
        self.ready()
        self.add([said(tools=[("toolu_1", "ls")]), result("toolu_1", "d" * 299 + "é" * 5, is_error=True)])
        self.assertEqual(self.tail(self.one_call()), ["[S2] TOOL Bash: ls ERROR: " + "d" * 299])

    # ---- S5-3F ----------------------------------------------------------------
    def masked(self, record, expected):
        self.ready()
        self.add(record)
        call = self.one_call()
        self.assertEqual(self.tail(call), expected)
        for c in self.calls():
            self.assertNotIn(TOKEN, c["stdin"])

    def test_S5_3F_secret_in_assistant_text_is_masked_in_stdin(self):
        self.masked([said("key " + TOKEN)], ["[S2] CLAUDE: key " + MASK])

    def test_S5_3F_secret_in_a_command_is_masked_in_stdin(self):
        self.masked([said(tools=[("toolu_2", "echo " + TOKEN)])], ["[S2] TOOL Bash: echo " + MASK])

    def test_S5_3F_secret_in_an_error_text_is_masked_in_stdin(self):
        self.masked([said(tools=[("toolu_2", "ls")]), result("toolu_2", "bad " + TOKEN, is_error=True)],
                    ["[S2] TOOL Bash: ls ERROR: bad " + MASK])

    # ---- S5-3H, S5-3I ---------------------------------------------------------
    def test_S5_3H_pieces_are_at_most_30000_bytes_with_no_line_lost_or_repeated(self):
        self.ready()
        self.bulk(3)
        jobs = self.plan_of_jobs(self.segs[SID])
        self.seed_job(1)
        self.drain()
        calls = self.calls()
        self.assertEqual([segments(c["stdin"]) for c in calls], [lines for lines, _ in jobs[0]])
        for call in calls:
            self.assertLessEqual(sum(len(s.encode("utf-8")) + 1 for s in segments(call["stdin"])), 30000)

    def test_S5_3H_distill_off_is_the_end_offset_of_the_piece_before_each_call(self):
        self.ready()
        self.bulk(3)
        jobs = self.plan_of_jobs(self.segs[SID])
        self.seed_job(1)
        self.drain()
        offset = 0
        for call, (_, end) in zip(self.calls(), jobs[0]):
            self.assertEqual(call["off"][SID] or 0, offset)
            offset = end

    def test_S5_3I_window_of_7_pieces_ends_as_three_jobs_of_3_3_and_1_calls(self):
        self.ready()
        self.bulk(7)
        self.seed_job(1)
        self.drain()
        self.assertEqual(len(self.calls()), 7)
        self.assertEqual(sorted((j["status"], j["calls"]) for j in self.jobs()),
                         [("done", 1), ("done", 3), ("done", 3)])

    def test_S5_3I_continue_jobs_are_queued_and_claimed_by_the_same_drain(self):
        self.ready()
        self.bulk(7)
        self.seed_job(1)
        self.drain()
        self.assertEqual(sorted(self.triggers()), [["continue"], ["continue"], ["pre_compact"]])
        self.assertEqual(self.drains(), [(3, "empty")])

    def test_S5_3I_distill_off_is_the_size_after_the_last_job(self):
        self.ready()
        self.bulk(7)
        self.seed_job(1)
        self.drain()
        self.assertEqual((self.col("distill_off"), self.col("distill_fails")), (self.size(), 0))

    def test_S5_3I_job_stops_after_3_calls_at_the_end_offset_of_piece_3(self):
        self.ready()
        self.bulk(4)
        end = self.plan_of_jobs(self.segs[SID])[0][2][1]
        self.seed_job(1)
        self.drain()
        calls = self.calls()
        self.assertEqual(len(calls), 4)
        self.assertEqual((self.job(1)["status"], self.job(1)["calls"]), ("done", 3))
        self.assertEqual(calls[3]["off"][SID], end)

    # ---- S5-3J ----------------------------------------------------------------
    def context(self, put):
        """put(add) seeds entries; returns the text after KNOWN ENTRIES of the only call."""
        self.ready()
        self.make_primary_project_file()
        common, project = self.common_db(), self.project_db()
        found = self.rows("SELECT id FROM projects WHERE prefix = 'ALL'")
        all_id = found[0]["id"] if found else 1
        other = self.git_root("other-project")
        other_db = self.seed_project(other, "OT", 50)

        def add(second, where, entry_id, text, kind="rule", **cols):
            db, pid = {"project": (project, self.project_id), "common": (common, all_id),
                       "other": (other_db, 50)}[where]
            self.seed_entry(db, entry_id, pid, second, text, kind=kind, created_at=ms(second, 8), **cols)

        put(add)
        self.notes()
        return self.one_call()["stdin"].split("\nKNOWN ENTRIES\n")[1]

    def test_S5_3J_lines_have_the_form_of_r12_newest_first_across_both_files(self):
        def put(add):
            add(1, "project", "T-101", "oldest project rule")
            add(3, "common", "T-103", "newest common decision", kind="decision")
            add(2, "project", "T-102", "middle project rule")

        self.assertEqual(self.context(put), "- T-103 [decision] newest common decision\n"
                                            "- T-102 [rule] middle project rule\n"
                                            "- T-101 [rule] oldest project rule\n")

    def test_S5_3J_text_is_cut_to_100_bytes_at_a_character_boundary(self):
        def put(add):
            add(1, "project", "T-101", "z" * 99 + "é" * 10)

        self.assertEqual(self.context(put), "- T-101 [rule] " + "z" * 99 + "\n")

    def test_S5_3J_whole_lines_are_added_while_the_sum_stays_at_or_under_6000_bytes(self):
        def put(add):
            for i in range(1, 81):
                add(i, "project", "T-%d" % (100 + i), "old %03d " % i + "o" * 92)

        expected, used = [], 0
        for i in range(80, 0, -1):
            text = "- T-%d [rule] old %03d " % (100 + i, i) + "o" * 92
            used += len(text.encode("utf-8")) + 1
            if used > 6000:
                break
            expected.append(text)
        self.assertEqual(self.context(put), "".join(s + "\n" for s in expected))

    def test_S5_3J_proposed_archived_rejected_and_other_project_entries_are_absent(self):
        def put(add):
            add(1, "project", "T-101", "the active one")
            add(2, "project", "T-102", "proposed one", status="proposed")
            add(3, "project", "T-103", "archived one", status="archived")
            add(4, "common", "T-104", "rejected one", status="rejected")
            add(5, "other", "T-105", "other project one")

        self.assertEqual(self.context(put), "- T-101 [rule] the active one\n")

    # ---- S5-4D ----------------------------------------------------------------
    def three_calls(self):
        self.ready()
        self.bulk(3)
        self.plan({"cost": 0.001, "usage": {"input_tokens": 100, "output_tokens": 11}},
                  {"cost": 0.002, "usage": {"cache_read_input_tokens": 1000, "output_tokens": 22}},
                  {"cost": 0.003, "usage": {"cache_creation_input_tokens": 5, "output_tokens": 33}})
        self.seed_job(1)
        self.drain()
        self.assertEqual(len(self.calls()), 3)
        return (100 + 14195 + 649) + (2 + 14195 + 1000) + (2 + 5 + 649)

    def test_S5_4D_job_row_sums_calls_tokens_and_cost_of_its_calls(self):
        tokens_in = self.three_calls()
        first = self.job(1)
        self.assertEqual((first["calls"], first["tokens_in"], first["tokens_out"]), (3, tokens_in, 66))
        self.assertAlmostEqual(first["cost_usd"], 0.006, places=6)

    def test_S5_4D_job_line_has_the_same_sums(self):
        tokens_in = self.three_calls()
        entry = self.job_lines(1)[0]
        self.assertEqual([entry.get(k) for k in ("calls", "tokens_in", "tokens_out")], [3, tokens_in, 66])
        self.assertAlmostEqual(entry.get("cost_usd"), 0.006, places=6)

    def test_S5_4D_empty_result_for_every_piece_ends_done_with_offset_at_window_to(self):
        self.three_calls()
        job = self.job(1)
        self.assertEqual(job["status"], "done")
        self.assertEqual((self.col("distill_off"), self.col("distill_fails")), (job["window_to"], 0))

    # ---- S5-4E ----------------------------------------------------------------
    def run_job(self, n, step, second):
        self.plan(**step)
        self.seed_job(n, created_at=ms(second))
        self.drain(now=at(second))
        job = self.job(n)
        self.assertIsNotNone(job["ended_at"])
        self.assertEqual(job["calls"], 1)
        return job["status"], self.col("distill_off") or 0, self.col("distill_fail_off"), self.col("distill_fails")

    def failed_once(self, step):
        self.ready()
        self.notes()
        self.assertEqual(self.run_job(1, step, 30), ("failed", 0, 0, 1))

    def test_S5_4E_exit_code_3_fails_the_job_and_counts_the_first_failure(self):
        self.failed_once({"exit": 3})

    def test_S5_4E_is_error_true_fails_the_job_and_counts_the_first_failure(self):
        self.failed_once({"is_error": True})

    # f41-model-retry: a call with no envelope is "no answer" and no longer a counted failure (contract
    # F41-A rows 1 and 3 hold the new values). These two tests keep what holds before and after f41.
    def no_envelope(self, raw):
        self.ready()
        self.notes()
        self.plan(raw=raw)
        self.seed_job(1)
        self.drain()
        self.assertEqual(len(self.calls()), 1)
        self.assertEqual((self.job(1)["calls"], self.col("distill_off") or 0), (1, 0))
        self.assertEqual(self.events("distill_skip"), [])
        self.assertFalse(os.path.lexists(self.job_folder(1)))

    def test_S5_4E_stdout_not_json_counts_the_call_and_keeps_the_offset(self):
        self.no_envelope("not json")

    def test_S5_4E_empty_stdout_counts_the_call_and_keeps_the_offset(self):
        self.no_envelope("")

    def test_S5_4E_second_failure_at_the_same_offset_skips_the_window(self):
        self.failed_once({"exit": 3})
        status, off, _, fails = self.run_job(2, {"is_error": True}, 40)
        self.assertEqual((status, off, fails), ("failed", self.size(), 0))
        self.assertEqual([e.get("sid") for e in self.events("distill_skip")], [SID])

    def test_S5_4E_success_between_two_failures_starts_the_count_again(self):
        self.failed_once({"exit": 3})
        status, off, _, fails = self.run_job(2, {}, 40)
        self.assertEqual((status, off, fails), ("done", self.size(), 0))
        end = self.size()
        self.notes()
        self.assertEqual(self.run_job(3, {"exit": 3}, 50), ("failed", end, end, 1))
        self.assertEqual(self.events("distill_skip"), [])

    def test_S5_4E_failure_of_piece_2_keeps_offset_at_the_end_of_piece_1(self):
        self.ready()
        self.bulk(3)
        end = self.plan_of_jobs(self.segs[SID])[0][0][1]
        self.plan({}, {"exit": 3})
        self.seed_job(1)
        self.drain()
        self.assertEqual(len(self.calls()), 2)
        self.assertEqual((self.job(1)["status"], self.job(1)["calls"]), ("failed", 2))
        self.assertEqual([self.col(c) for c in ("distill_off", "distill_fail_off", "distill_fails")], [end, end, 1])
        self.assertEqual(len(self.jobs()), 1)

    # ---- S5-4F ----------------------------------------------------------------
    def timed_out(self):
        self.ready()
        self.notes()
        self.plan(child=True, wait=True)

        def cleanup():
            self.release()
            for call in self.calls():
                for pid in (call["pid"], call.get("child")):
                    if pid and alive(pid):
                        kill(pid)

        self.addCleanup(cleanup)
        self.seed_job(1)
        self.drain(PA_DISTILL_TIMEOUT_S="2")
        calls = self.calls()
        self.assertEqual(len(calls), 1)
        return calls[0]

    def test_S5_4F_timeout_kills_the_stub_and_its_child(self):
        call = self.timed_out()
        self.wait_for(lambda: not alive(call["pid"]) and not alive(call["child"]), 20)

    # f41-model-retry: a timeout with no envelope is "no answer" (contract F41-A row 11 holds the new
    # values). This test keeps what holds before and after f41.
    def test_S5_4F_timeout_counts_the_call_and_keeps_the_offset(self):
        self.timed_out()
        self.assertEqual((self.job(1)["calls"], self.col("distill_off") or 0), (1, 0))
        self.assertEqual(self.events("distill_skip"), [])

    # ---- S5-4G ----------------------------------------------------------------
    def guard(self, event, name, **fields):
        self.ready()
        self.notes()
        args, kw = self.hook_args(event, name, **fields)
        self.plan(hooks={"bin": self.bin, "runs": [[args, kw["stdin"]]]})
        call = self.one_call()
        self.assertEqual(call["hooks"], [[0, ""]])
        self.assertEqual(call["after"], call["before"])
        self.assertEqual(len(self.events("distiller_guard_hit")), 1)

    def test_S5_4G_prompt_hook_in_the_call_changes_nothing_prints_nothing_and_logs_guard_hit(self):
        self.guard("prompt", "UserPromptSubmit", prompt="new words", prompt_id="p9")

    def test_S5_4G_session_start_hook_in_the_call_changes_nothing_prints_nothing_and_logs_guard_hit(self):
        self.guard("session-start", "SessionStart", source="startup")

    # ---- S5-1H, S5-1I ---------------------------------------------------------
    def test_S5_1H_lease_is_renewed_while_a_call_runs(self):
        self.ready()
        self.notes()
        self.plan(wait=True)
        self.addCleanup(self.release)
        self.seed_job(1)
        drain = self.start_drain(PA_JOB_RENEW_S="1")
        self.wait_for(self.calls, 30)

        def renewed():
            job = self.job(1)
            claim = stamp(job["started_at"]) + datetime.timedelta(seconds=90)
            return job if stamp(job["lease_until"]) > claim else None

        job = self.wait_for(renewed, 30)
        self.assertEqual((job["status"], job["pid"]), ("running", drain.pid))
        self.release()
        self.end_drain(drain)

    def test_S5_1I_drain_limit_stops_claiming_after_the_first_job(self):
        sids = ("s-a", "s-b", "s-c")
        self.ready(*sids)
        for n, sid in enumerate(sids, 1):
            self.notes(sid)
            self.seed_job(n, sid=sid, created_at=ms(n))
        self.plan(sleep=9)
        self.drain(timeout=60, PA_DRAIN_LIMIT_S="3")
        self.assertEqual([self.state(n) for n in (1, 2, 3)], [("done", 1), ("queued", 0), ("queued", 0)])
        self.assertEqual(self.drains(), [(1, "limit")])

    # ---- S5-1J ----------------------------------------------------------------
    def fenced(self, variant):
        self.ready()
        self.bulk(2)
        self.set_session(distill_fails=1, distill_fail_off=0)
        self.plan(sql=[self.fence_variants(1)[variant]])
        self.seed_job(1)
        self.drain()
        calls = self.calls()
        self.assertEqual(len(calls), 1)
        self.assertEqual([self.job(1)], [j for j in calls[0]["jobs_after"] if j["id"] == job_id(1)])
        self.assertEqual([self.col(c) or 0 for c in ("distill_off", "distill_fails", "distill_fail_off")], [0, 1, 0])
        self.assertEqual([e.get("job_id") for e in self.events("lease_lost")], [job_id(1)])

    def test_S5_1J_attempts_changed_during_the_call_stops_the_job(self):
        self.fenced(0)

    def test_S5_1J_pid_changed_during_the_call_stops_the_job(self):
        self.fenced(1)

    def test_S5_1J_status_queued_during_the_call_stops_the_job(self):
        self.fenced(2)


if __name__ == "__main__":
    unittest.main()
