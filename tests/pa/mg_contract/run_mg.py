#!/usr/bin/env python3
"""Hidden runner of the work mask-gaps. Usage: run_mg.py. It runs the files test_m1_*.py of its folder."""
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


def main():
    sys.dont_write_bytecode = True
    sys.path.insert(0, HERE)
    ran, ok = 0, True
    loader = unittest.TestLoader()
    for path in sorted(glob.glob(os.path.join(glob.escape(HERE), "test_m1_*.py"))):
        name = os.path.basename(path)[:-3]
        try:
            module = importlib.import_module(name)
        except Exception:
            print("FAIL: %s" % name, flush=True)
            ok = False
            continue
        for test in tests_of(loader.loadTestsFromModule(module)):
            result = unittest.TestResult()
            test.run(result)
            ran += 1
            passed = result.wasSuccessful() and not result.skipped
            ok = ok and passed
            print("%s: %s" % ("PASS" if passed else "FAIL", test.id().split(".")[-1]), flush=True)
    return 0 if ok and ran > 0 else 1      # a run with no test fails


if __name__ == "__main__":
    sys.exit(main())
