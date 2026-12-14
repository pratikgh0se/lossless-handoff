"""Runs the test_f4_*.py files of this folder; prints one PASS or FAIL line per test."""
import contextlib
import io
import os
import sys
import unittest

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.realpath(__file__))


def flatten(suite):
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            yield from flatten(item)
        else:
            yield item


def main():
    sys.path.insert(0, HERE)
    sink = io.StringIO()
    with contextlib.redirect_stdout(sink), contextlib.redirect_stderr(sink):
        tests = list(flatten(unittest.defaultTestLoader.discover(
            HERE, pattern="test_f4_*.py", top_level_dir=HERE)))
    ran = 0
    failed = 0
    for test in tests:
        result = unittest.TestResult()
        with contextlib.redirect_stdout(sink), contextlib.redirect_stderr(sink):
            test.run(result)
        ok = result.wasSuccessful() and not result.skipped
        ran += 1
        failed += 0 if ok else 1
        name = test.id().rsplit(".", 1)[-1]
        print("%s: %s" % ("PASS" if ok else "FAIL", name), flush=True)
    return 0 if ran and not failed else 1


if __name__ == "__main__":
    sys.exit(main())
