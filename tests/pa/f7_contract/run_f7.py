"""Runner of the hidden f7 tests: run_f7.py 1"""
import glob
import os
import signal
import sys
import unittest

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))


class Timeout(Exception):
    pass


def _alarm(signum, frame):
    raise Timeout()


class Result(unittest.TestResult):
    def __init__(self):
        super().__init__()
        self.bad = set()
        self.ran = []

    def startTest(self, test):
        super().startTest(test)
        self.ran.append(test)
        signal.alarm(60)

    def stopTest(self, test):
        signal.alarm(0)
        name = test.id().rsplit(".", 1)[-1]
        print("%s: %s" % ("FAIL" if test.id() in self.bad else "PASS", name), flush=True)
        super().stopTest(test)

    def _mark(self, test):
        self.bad.add(getattr(test, "test_case", test).id())

    def addError(self, test, err):
        self._mark(test)

    def addFailure(self, test, err):
        self._mark(test)

    def addSkip(self, test, reason):
        self._mark(test)

    def addSubTest(self, test, subtest, err):
        if err is not None:
            self._mark(test)


def main():
    if sys.argv[1:] != ["1"]:
        return 1
    sys.path.insert(0, HERE)
    signal.signal(signal.SIGALRM, _alarm)
    loader = unittest.TestLoader()
    suite = unittest.TestSuite()
    broken = False
    for path in sorted(glob.glob(os.path.join(HERE, "test_e1_*.py"))):
        name = os.path.basename(path)[:-3]
        try:
            suite.addTests(loader.loadTestsFromModule(__import__(name)))
        except Exception:
            print("FAIL: %s" % name)
            broken = True
    result = Result()
    suite.run(result)
    return 0 if result.ran and not result.bad and not result.errors and not broken else 1


if __name__ == "__main__":
    sys.exit(main())
