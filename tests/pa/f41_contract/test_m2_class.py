"""F41-A (class of a call) and F41-Q (tokens of a failed call)."""
import unittest

from f41_helper import (BAD, COST, TOKENS_IN, F41Case, alive, envelope, job_id, task)

PROSE = "I looked at the chat and found nothing to keep."
TIMEOUT = {"PA_DISTILL_TIMEOUT_S": "2"}
ROW6 = {"is_error": True, "usage": {"output_tokens": 0}}
ROW9 = {"exit": 3, "usage": {"output_tokens": 0}}
ROW10 = {"exit": 3, "is_error": True, "usage": {"output_tokens": 0}}
ROW15 = BAD
ROW16 = {"is_error": True}
ROW17 = {"exit": 3, "is_error": True, "usage": {"output_tokens": 1}}
ROW19 = {"raw": envelope(out=9), "after": 60}


class ClassOfACall(F41Case):
    def na(self, step, **env):
        self.one_call(step, **env)
        self.assert_no_answer()

    def bad(self, step, **env):
        self.one_call(step, **env)
        self.assert_bad_answer()

    def test_F41_A_row01_exit_0_empty_stdout(self):
        self.na({"raw": ""})

    def test_F41_A_row02_exit_3_empty_stdout(self):
        self.na({"raw": "", "exit": 3})

    def test_F41_A_row03_stdout_not_json(self):
        self.na({"raw": "not json"})

    def test_F41_A_row04_stdout_json_array(self):
        self.na({"raw": "[]"})

    def test_F41_A_row05_two_envelopes(self):
        self.na({"raw": envelope() + "\n" + envelope() + "\n"})

    def test_F41_A_row06_is_error_out_0(self):
        self.na(ROW6)

    def test_F41_A_row07_is_error_no_output_tokens(self):
        self.na({"raw": envelope(out=None, is_error=True)})

    def test_F41_A_row08_is_error_no_usage(self):
        self.na({"raw": envelope(is_error=True, no_usage=True)})

    def test_F41_A_row09_exit_3_out_0(self):
        self.na(ROW9)

    def test_F41_A_row10_exit_3_is_error_out_0(self):
        self.na(ROW10)

    def test_F41_A_row11_prose_result_out_0(self):
        self.na({"result": PROSE, "usage": {"output_tokens": 0}})

    def test_F41_A_row12_timeout_no_stdout_group_killed(self):
        self.na({"raw": "", "child": True, "sleep": 60}, **TIMEOUT)
        call = self.calls()[0]
        self.wait_for(lambda: not alive(call["pid"]) and not alive(call["child"]), 20)

    def test_F41_A_row13_timeout_part_of_envelope(self):
        self.na({"raw": envelope()[:40], "after": 60}, **TIMEOUT)

    def test_F41_A_row14_program_does_not_start(self):
        self.ready()
        broken = self.stub + "-broken"
        self.write(broken, "#!/nonexistent/interpreter\n", 0o755)
        self.seed_job(1)
        self.drain(PA_CLAUDE_BIN=broken)
        self.assert_no_answer()

    def test_F41_A_path_with_no_file_claims_no_distill_job(self):
        self.ready()
        self.seed_job(1)
        self.drain(PA_CLAUDE_BIN=self.stub + "-missing")
        self.assertEqual((self.state(1), self.job(1)["calls"]), (("queued", 0), 0))
        self.assertEqual(self.drains(), [(0, "no_program")])

    def test_F41_A_row15_exit_3_with_output_tokens(self):
        self.bad(ROW15)

    def test_F41_A_row16_is_error_with_output_tokens(self):
        self.bad(ROW16)

    def test_F41_A_row17_exit_3_is_error_out_1(self):
        self.bad(ROW17)

    def test_F41_A_row18_prose_result_with_output_tokens(self):
        self.bad({"result": PROSE})

    def test_F41_A_row19_timeout_after_full_envelope(self):
        self.bad(ROW19, **TIMEOUT)

    def test_F41_A_row20_stdout_over_limit_not_json(self):
        self.bad({"raw": "x" * 2097152})

    def test_F41_A_row21_valid_envelope_over_limit(self):
        self.bad({"result": " " * 2097152, "usage": {"output_tokens": 7}})

    def test_F41_A_row22_empty_result_out_0_is_success(self):
        self.one_call({"usage": {"output_tokens": 0}})
        self.assert_ok()

    def test_F41_A_row23_task_line_out_0_is_success(self):
        text = "Write the release notes"
        self.one_call({"result": task(text), "usage": {"output_tokens": 0}})
        self.assert_ok()
        got = [(e["kind"], e["text"], e["trust"]) for e in self.every_row("entries") if e["origin"] == "distiller"]
        self.assertEqual(got, [("task", text, "claude")])
        self.assertEqual(self.every_row("sources"), [])


class TokensOfAFailedCall(F41Case):
    def check(self, step, out, **env):
        self.one_call(step, **env)
        j = self.job(1)
        self.assertEqual((j["tokens_in"], j["tokens_out"]), (TOKENS_IN, out))
        self.assertAlmostEqual(j["cost_usd"], COST)
        self.assertEqual(self.cap_days()["2026-12-02"][1], TOKENS_IN + out)

    def test_F41_Q_row06_tokens_counted(self):
        self.check(ROW6, 0)

    def test_F41_Q_row09_tokens_counted(self):
        self.check(ROW9, 0)

    def test_F41_Q_row10_tokens_counted(self):
        self.check(ROW10, 0)

    def test_F41_Q_row15_tokens_counted(self):
        self.check(ROW15, 4107)

    def test_F41_Q_row16_tokens_counted(self):
        self.check(ROW16, 4107)

    def test_F41_Q_row17_tokens_counted(self):
        self.check(ROW17, 1)

    def test_F41_Q_row19_tokens_counted(self):
        self.check(ROW19, 9, PA_DISTILL_TIMEOUT_S="2")

    def test_F41_Q_second_call_adds_its_values(self):
        self.ready()
        self.plan(ROW6, ROW15)
        self.seed_job(1)
        self.drain()
        self.drain(now="2026-12-02T10:30:00Z")
        j = self.job(1)
        self.assertEqual((j["tokens_in"], j["tokens_out"]), (2 * TOKENS_IN, 4107))
        self.assertAlmostEqual(j["cost_usd"], 2 * COST)


if __name__ == "__main__":
    unittest.main()
