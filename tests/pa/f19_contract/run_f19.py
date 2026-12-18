"""Runner of the hidden tests: run_f19.py <n> loads test_k<n>_*.py from this folder.

Prints one line per test: PASS: <name> or FAIL: <name>. No assertion text. Exit 0 when at least one
test ran and all passed.
"""
import glob
import importlib.util
import os
import sys
import unittest


def flatten(suite):
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            yield from flatten(item)
        else:
            yield item


def main():
    n = sys.argv[1] if len(sys.argv) > 1 else "1"
    here = os.path.realpath(os.environ.get("HIDDEN") or os.path.dirname(os.path.abspath(__file__)))
    sys.path.insert(0, here)
    ran = 0
    failed = 0
    for path in sorted(glob.glob(os.path.join(here, "test_k%s_*.py" % n))):
        stem = os.path.splitext(os.path.basename(path))[0]
        try:
            spec = importlib.util.spec_from_file_location(stem, path)
            mod = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(mod)
            tests = list(flatten(unittest.TestLoader().loadTestsFromModule(mod)))
        except BaseException:
            print("FAIL: " + stem, flush=True)
            ran += 1
            failed += 1
            continue
        for test in tests:
            name = getattr(test, "_testMethodName", stem)
            result = unittest.TestResult()
            try:
                test.run(result)
                ok = result.wasSuccessful() and result.testsRun == 1 and not result.skipped
            except BaseException:
                ok = False
            ran += 1
            if not ok:
                failed += 1
            print(("PASS: " if ok else "FAIL: ") + name, flush=True)
    sys.exit(0 if ran > 0 and failed == 0 else 1)


if __name__ == "__main__":
    main()
