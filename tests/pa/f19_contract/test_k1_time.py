"""K1-F: the verdicts of 5 spool files add at most 0.050 s to one locked prompt hook."""
import os
import statistics

from f19_helper import F19Case, ms

PAIRS = 20
ATTEMPTS = 5


class VerdictTime(F19Case):
    def run_once(self, second):
        block = self.prompt(second)
        self.assertIn("LH-D2", block)
        elapsed = self.last_elapsed
        for name in self.spool_names():
            os.remove(os.path.join(self.spool_dir(), name))
        return elapsed

    def five_files(self):
        names = []
        for k in range(5):
            sid = "sess-f19-t%d" % k
            records = [self.session(sid, sid), self.receipt(hook="start", chain=sid, sid=sid), self.key_moment(200)]
            names.append(self.plant(records)[0])
        return names

    def test_k1_f_verdicts_keep_the_time_of_the_prompt_hook(self):
        self.fixture()
        self.entry(2, ms(120))
        self.lock()
        second = 180
        met = False
        for _ in range(ATTEMPTS):
            plain, loaded = [], []
            for _ in range(PAIRS):
                plain.append(self.run_once(second))
                second += 1
                self.five_files()
                loaded.append(self.run_once(second))
                second += 1
            if statistics.median(loaded) - statistics.median(plain) <= 0.050:
                met = True
                break
        self.assertTrue(met)
