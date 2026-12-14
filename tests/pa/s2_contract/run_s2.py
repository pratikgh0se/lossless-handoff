"""Run the hidden S2 tests of steps 1..n and print one PASS/FAIL line per test."""
import glob
import importlib
import io
import os
import signal
import sys
import unittest

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)


class _Timeout(BaseException):
    pass


def _alarm(signum, frame):
    raise _Timeout()


class Result(unittest.TestResult):
    def __init__(self):
        super().__init__()
        self.bad = set()

    def addError(self, test, err):
        self.bad.add(test.id())

    def addFailure(self, test, err):
        self.bad.add(test.id())

    def addSkip(self, test, reason):
        self.bad.add(test.id())

    def addSubTest(self, test, subtest, err):
        if err is not None:
            self.bad.add(test.id())

    def addExpectedFailure(self, test, err):
        self.bad.add(test.id())

    def addUnexpectedSuccess(self, test):
        self.bad.add(test.id())


def flatten(suite):
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            yield from flatten(item)
        else:
            yield item


def main():
    try:
        last = int(sys.argv[1])
    except (IndexError, ValueError):
        print("usage: run_s2.py <step 1..7>")
        return 2
    out = sys.stdout
    loader = unittest.TestLoader()
    ran_last, failed = 0, 0
    signal.signal(signal.SIGALRM, _alarm)
    for step in range(1, last + 1):
        for path in sorted(glob.glob(os.path.join(HERE, "test_d%d_*.py" % step))):
            name = os.path.basename(path)[:-3]
            try:
                module = importlib.import_module(name)
                tests = list(flatten(loader.loadTestsFromModule(module)))
            except BaseException:
                print("FAIL: %s_import" % name, file=out, flush=True)
                failed += 1
                continue
            for test in tests:
                short = test.id().rsplit(".", 1)[-1]
                result = Result()
                sink = io.StringIO()
                sys.stdout, sys.stderr = sink, sink
                timed_out = False
                try:
                    signal.alarm(60)
                    test.run(result)
                except _Timeout:
                    timed_out = True
                except BaseException:
                    timed_out = True
                finally:
                    signal.alarm(0)
                    sys.stdout, sys.stderr = out, sys.__stderr__
                if timed_out:
                    test.doCleanups()
                ok = not timed_out and not result.bad and result.testsRun == 1
                print("%s: %s" % ("PASS" if ok else "FAIL", short), file=out, flush=True)
                failed += 0 if ok else 1
                if step == last:
                    ran_last += 1
    return 0 if ran_last and not failed else 1


if __name__ == "__main__":
    sys.exit(main())
