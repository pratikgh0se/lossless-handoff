#!/usr/bin/env python3
"""run_s3.py <step> [<step> ...]: run the hidden tests of the listed steps."""
import glob
import importlib
import os
import sys
import unittest
import warnings

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)


class Result(unittest.TestResult):
    def __init__(self):
        super().__init__()
        self.bad = False
        self.ran = []

    def startTest(self, test):
        super().startTest(test)
        self.bad = False

    def addError(self, test, err):
        self.bad = True

    def addFailure(self, test, err):
        self.bad = True

    def addSkip(self, test, reason):
        self.bad = True

    def addExpectedFailure(self, test, err):
        self.bad = True

    def addUnexpectedSuccess(self, test):
        self.bad = True

    def addSubTest(self, test, subtest, err):
        if err is not None:
            self.bad = True

    def stopTest(self, test):
        super().stopTest(test)
        name = test._testMethodName
        self.ran.append((name, not self.bad))
        print(("FAIL: " if self.bad else "PASS: ") + name, flush=True)


def main(steps):
    warnings.simplefilter("ignore")
    if not steps:
        return 1
    result = Result()
    loader = unittest.TestLoader()
    for step in steps:
        for path in sorted(glob.glob(os.path.join(HERE, "test_c%s_*.py" % step))):
            name = os.path.basename(path)[:-3]
            try:
                suite = loader.loadTestsFromModule(importlib.import_module(name))
            except Exception:
                result.ran.append((name, False))
                print("FAIL: " + name, flush=True)
                continue
            suite.run(result)
    under = [n for n, _ in result.ran if n.startswith("test_c%s_" % steps[-1])]
    return 0 if under and all(ok for _, ok in result.ran) else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
