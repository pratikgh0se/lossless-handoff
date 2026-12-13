"""Run the hidden tests of one step: run_fix.py <n>."""
import glob
import os
import sys
import unittest

HERE = os.path.dirname(os.path.realpath(__file__))


def flatten(suite):
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            yield from flatten(item)
        else:
            yield item


def main(argv):
    if len(argv) != 2 or argv[1] not in ("1", "2", "3"):
        sys.stderr.write("usage: run_fix.py <1|2|3>\n")
        return 1
    sys.dont_write_bytecode = True
    sys.path.insert(0, HERE)
    files = sorted(glob.glob(os.path.join(glob.escape(HERE), "test_f%s_*.py" % argv[1])))
    ran = 0
    failed = 0
    loader = unittest.TestLoader()
    for path in files:
        module = os.path.splitext(os.path.basename(path))[0]
        try:
            tests = list(flatten(loader.loadTestsFromName(module)))
        except Exception:
            print("FAIL: %s" % module, flush=True)
            ran += 1
            failed += 1
            continue
        for test in tests:
            name = test.id().split(".")[-1]
            result = unittest.TestResult()
            try:
                unittest.TestSuite([test]).run(result)
                ok = result.wasSuccessful() and result.testsRun > 0 and not result.skipped
            except Exception:
                ok = False
            ran += 1
            failed += 0 if ok else 1
            print("%s: %s" % ("PASS" if ok else "FAIL", name), flush=True)
    return 0 if ran and not failed else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))
