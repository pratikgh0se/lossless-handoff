"""Regression test of the s5-distiller step 6 check (finding F87).

The call that reaches the daily cap can end after local midnight. The job then waits for the end of the
cap day that its call counted in, not for the end of the new day, which still has all its calls. Before
the fix the job waited one day too long.
"""
import unittest

import test_s5_6_example as base


class S5Step6Midnight(base.S5Case):
    def test_f87_a_capping_call_over_midnight_waits_for_the_end_of_its_own_day(self):
        self.live(distill_daily_cap=1)
        self.session()
        # More than one piece of 30,000 bytes, so that pieces are left after the first call.
        self.add([base.said("a%d" % i, "note %d " % i + "x" * 1500) for i in range(40)])
        self.seed_job(1)
        with open(self.stub, encoding="utf-8") as f:
            stub = f.read()
        with open(self.stub, "w", encoding="utf-8") as f:
            f.write(stub.replace("import sys\n", "import sys\nimport time\ntime.sleep(7)\n", 1))
        self.drain(now="2026-12-02T23:59:55Z")
        self.assertEqual(len(self.calls()), 1)
        self.assertEqual(self.rows(self.common_db(), "SELECT day, calls FROM cap_days"),
                         [{"day": "2026-12-02", "calls": 1}])
        job = self.job(1)
        self.assertEqual((job["status"], job["calls"], job["not_before"]),
                         ("queued", 1, "2026-12-03T00:00:00.000Z"))


if __name__ == "__main__":
    unittest.main()
