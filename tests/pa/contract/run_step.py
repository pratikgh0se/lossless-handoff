"""Run the hidden tests of one step: python3 run_step.py <n>."""
import glob
import importlib
import os
import re
import sys
import unittest

sys.dont_write_bytecode = True


class Result(unittest.TestResult):
    def __init__(self):
        super().__init__()
        self.ran = 0
        self.bad = 0

    def _line(self, test, ok):
        name = getattr(test, "_testMethodName", None) or str(test)
        name = re.sub(r"[^A-Za-z0-9_]", "_", name)
        self.ran += 1
        if not ok:
            self.bad += 1
        sys.__stdout__.write("%s: %s\n" % ("PASS" if ok else "FAIL", name))
        sys.__stdout__.flush()

    def addSuccess(self, test):
        self._line(test, True)

    def addFailure(self, test, err):
        self._line(test, False)

    def addError(self, test, err):
        self._line(test, False)

    def addSkip(self, test, reason):
        self._line(test, False)

    def addExpectedFailure(self, test, err):
        self._line(test, True)

    def addUnexpectedSuccess(self, test):
        self._line(test, False)


def main():
    if len(sys.argv) != 2 or not sys.argv[1].isdigit():
        return 1
    here = os.path.dirname(os.path.abspath(__file__))
    sys.path.insert(0, here)
    result = Result()
    pattern = os.path.join(here, "test_s%s_*.py" % sys.argv[1])
    loader = unittest.TestLoader()
    for path in sorted(glob.glob(pattern)):
        name = os.path.basename(path)[:-3]
        try:
            module = importlib.import_module(name)
        except Exception:
            sys.__stdout__.write("FAIL: %s\n" % name)
            result.ran += 1
            result.bad += 1
            continue
        loader.loadTestsFromModule(module).run(result)
    return 0 if result.ran and not result.bad else 1


if __name__ == "__main__":
    sys.exit(main())
