"""Runner of the hidden tests of s5-distiller: run_s5.py <n> [<n> ...].

Prints `PASS: <name>` or `FAIL: <name>` per test and no assertion text. Exit 0 only when every test passed
and at least one test of the last number ran.
"""
import glob
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))


class Result(unittest.TestResult):
    def __init__(self):
        super().__init__()
        self.bad = []

    def startTest(self, test):
        super().startTest(test)
        self.ok = True

    def stopTest(self, test):
        name = test.id().split(".")[-1]
        print("%s: %s" % ("PASS" if self.ok else "FAIL", name), flush=True)
        if not self.ok:
            self.bad.append(name)
        super().stopTest(test)

    def addError(self, test, err):
        if not isinstance(test, unittest.TestCase):
            print("FAIL: %s" % test.id(), flush=True)
            self.bad.append(test.id())
        self.ok = False

    def addFailure(self, test, err):
        self.ok = False

    def addSkip(self, test, reason):
        self.ok = False

    def addSubTest(self, test, subtest, err):
        if err is not None:
            self.ok = False


def main(steps):
    if not steps:
        print("usage: run_s5.py <n> [<n> ...]", file=sys.stderr)
        return 2
    sys.path.insert(0, HERE)
    sys.dont_write_bytecode = True
    result, ran_last = Result(), 0
    for step in steps:
        names = [os.path.basename(p)[:-3] for p in sorted(glob.glob(os.path.join(HERE, "test_j%s_*.py" % step)))]
        suite = unittest.defaultTestLoader.loadTestsFromNames(names)
        before = result.testsRun
        suite.run(result)
        ran_last = result.testsRun - before
    return 0 if not result.bad and ran_last else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
