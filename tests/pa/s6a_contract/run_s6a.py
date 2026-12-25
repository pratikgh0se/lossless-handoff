#!/usr/bin/env python3
"""Hidden runner. Usage: run_s6a.py <step> [<step> ...]. The test files of step N are test_a<N>_*.py in the folder of this file."""
import glob
import importlib
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))


def tests_of(suite):
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            for test in tests_of(item):
                yield test
        else:
            yield item


def run_step(step):
    """Returns (number of tests run, all passed)."""
    ran, ok = 0, True
    loader = unittest.TestLoader()
    for path in sorted(glob.glob(os.path.join(HERE, "test_a%s_*.py" % step))):
        name = os.path.basename(path)[:-3]
        try:
            module = importlib.import_module(name)
        except Exception:
            print("FAIL: %s" % name, flush=True)
            ok = False
            continue
        for test in tests_of(loader.loadTestsFromModule(module)):
            result = unittest.TestResult()
            test_name = test.id().split(".")[-1]
            test.run(result)
            ran += 1
            passed = result.wasSuccessful() and not result.skipped
            ok = ok and passed
            print("%s: %s" % ("PASS" if passed else "FAIL", test_name), flush=True)
    return ran, ok


def main(argv):
    sys.dont_write_bytecode = True
    sys.path.insert(0, HERE)
    steps = argv or ["1", "2", "3", "5", "6", "7", "8"]
    all_ok = True
    for step in steps:
        ran, ok = run_step(step)
        all_ok = all_ok and ok and ran > 0       # a step with no test fails
    return 0 if all_ok else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
