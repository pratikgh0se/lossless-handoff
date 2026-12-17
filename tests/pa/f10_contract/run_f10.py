#!/usr/bin/env python3
"""Runner of the hidden tests: run_f10.py <n> [<n> ...]. Prints PASS/FAIL per test, no detail."""
import glob
import importlib
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)


def flatten(suite):
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            yield from flatten(item)
        else:
            yield item


def main(argv):
    steps = [int(a) for a in argv]
    ok = bool(steps)
    for n in steps:
        ran = 0
        for path in sorted(glob.glob(os.path.join(HERE, "test_g%d_*.py" % n))):
            name = os.path.splitext(os.path.basename(path))[0]
            try:
                module = importlib.import_module(name)
                tests = list(flatten(unittest.defaultTestLoader.loadTestsFromModule(module)))
            except Exception:
                print("FAIL: %s" % name)
                ok = False
                ran += 1
                continue
            for test in tests:
                tname = test._testMethodName
                result = unittest.TestResult()
                try:
                    test.run(result)
                    good = (result.wasSuccessful() and not result.skipped and not result.expectedFailures
                            and not result.unexpectedSuccesses)
                except Exception:
                    good = False
                print("%s: %s" % ("PASS" if good else "FAIL", tname))
                sys.stdout.flush()
                ran += 1
                ok = ok and good
        if ran == 0:
            ok = False
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
