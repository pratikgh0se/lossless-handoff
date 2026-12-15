"""run_f6.py <n> [<n> ...]: run the hidden tests of the listed steps, one PASS/FAIL line per test."""
import glob
import io
import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))


class Result(unittest.TestResult):
    def __init__(self):
        super().__init__()
        self.bad = set()
        self.total = 0
        self.failed = 0

    def startTest(self, test):
        super().startTest(test)
        self.bad.discard(test.id())

    def addError(self, test, err):
        super().addError(test, err)
        self._mark(test)

    def addFailure(self, test, err):
        super().addFailure(test, err)
        self._mark(test)

    def addSkip(self, test, reason):
        super().addSkip(test, reason)
        self._mark(test)

    def addSubTest(self, test, subtest, err):
        super().addSubTest(test, subtest, err)
        if err is not None:
            self.bad.add(test.id())

    def addUnexpectedSuccess(self, test):
        self._mark(test)

    def _mark(self, test):
        if isinstance(test, unittest.TestCase):
            self.bad.add(test.id())
        else:  # a class or module setup error: no test line follows
            self._line(False, str(test))

    def stopTest(self, test):
        super().stopTest(test)
        self._line(test.id() not in self.bad, test.id().split(".")[-1])

    def _line(self, ok, name):
        self.total += 1
        self.failed += 0 if ok else 1
        sys.__stdout__.write("%s: %s\n" % ("PASS" if ok else "FAIL", re.sub(r"[^A-Za-z0-9_]", "_", name)))
        sys.__stdout__.flush()


def main(steps):
    sys.path.insert(0, HERE)
    sys.dont_write_bytecode = True
    loader = unittest.TestLoader()
    suite = unittest.TestSuite()
    for n in steps:
        for path in sorted(glob.glob(os.path.join(HERE, "test_h%d_*.py" % int(n)))):
            suite.addTests(loader.loadTestsFromName(os.path.basename(path)[:-3]))
    result = Result()
    real_out, real_err = sys.stdout, sys.stderr
    sys.stdout, sys.stderr = io.StringIO(), io.StringIO()
    try:
        suite.run(result)
    finally:
        sys.stdout, sys.stderr = real_out, real_err
    return 0 if result.total and not result.failed else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
