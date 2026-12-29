#!/usr/bin/env python3
"""Hidden runner of the work s7-base. Usage: run_s7base.py <step> [<step> ...].

The test files of step N are test_b<N>_*.py in the folder of this file. The runner prints one line
`PASS: <name>` or `FAIL: <name>` for each test and no assertion text. A step fails when it has no
test, when a test fails or is skipped, and when a clause of the step has no test: the name of a test
starts with test_s7<clause>_ (test_s7a1_, test_s7m16a_, test_s7h14_)."""
import glob
import importlib
import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))

# The clauses of each step (contract Part 1, sections 4 to 6). Each one needs a test.
CLAUSES = {
    "1": ["a%d" % n for n in range(1, 13)],
    "2": ["m%d" % n for n in range(1, 24)] + ["m16a"],
    "3": ["h%d" % n for n in range(1, 15)],
}
NAME = re.compile(r"^test_s7([amh][0-9]+a?)_")


def tests_of(suite):
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            for test in tests_of(item):
                yield test
        else:
            yield item


def run_file(path, seen):
    """Runs the tests of one file. Returns (number of tests run, all passed)."""
    name = os.path.basename(path)[:-3]
    try:
        module = importlib.import_module(name)
    except Exception:
        print("FAIL: %s" % name, flush=True)
        return 0, False
    ran, ok = 0, True
    for test in tests_of(unittest.TestLoader().loadTestsFromModule(module)):
        result = unittest.TestResult()
        test.run(result)
        ran += 1
        passed = result.wasSuccessful() and not result.skipped
        ok = ok and passed
        short = test.id().split(".")[-1]
        seen.update(NAME.findall(short))
        print("%s: %s" % ("PASS" if passed else "FAIL", short), flush=True)
    return ran, ok


def run_step(step):
    """Returns (number of tests run, all passed and each clause of the step has a test)."""
    ran, ok, seen = 0, True, set()
    for path in sorted(glob.glob(os.path.join(glob.escape(HERE), "test_b%s_*.py" % step))):
        n, passed = run_file(path, seen)
        ran, ok = ran + n, ok and passed
    for clause in CLAUSES.get(step, []):
        if clause not in seen:
            print("FAIL: no_test_of_S7-%s%s" % (clause[0].upper(), clause[1:]), flush=True)
            ok = False
    return ran, ok


def main(argv):
    sys.dont_write_bytecode = True
    sys.path.insert(0, HERE)
    all_ok = True
    for step in argv or ["1", "2", "3"]:
        ran, ok = run_step(step)
        all_ok = all_ok and ok and ran > 0       # a step with no test fails
    return 0 if all_ok else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
