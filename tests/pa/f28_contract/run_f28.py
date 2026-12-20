"""Runner of the hidden tests of f28-guard-pins.

Usage: run_f28.py <n> [<n> ...]  (the last number is the step under test)
Prints one line per test: PASS: <name> or FAIL: <name>. No assertion text.
"""
import glob
import importlib
import os
import sys
import unittest


def flatten(suite):
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            for t in flatten(item):
                yield t
        else:
            yield item


def main(argv):
    steps = [a for a in argv if a.isdigit()]
    if not steps:
        return 2
    folder = os.environ.get("HIDDEN") or os.path.dirname(os.path.abspath(__file__))
    sys.path.insert(0, folder)
    ok = True
    ran_last = False
    for k in steps:
        for path in sorted(glob.glob(os.path.join(folder, "test_p%s_*.py" % k))):
            name = os.path.splitext(os.path.basename(path))[0]
            try:
                mod = importlib.import_module(name)
                tests = list(flatten(unittest.TestLoader().loadTestsFromModule(mod)))
            except Exception:
                print("FAIL: %s_import" % name.replace("-", "_"))
                ok = False
                if k == steps[-1]:
                    ran_last = True
                continue
            for t in tests:
                result = unittest.TestResult()
                try:
                    t.run(result)
                except Exception:
                    result.errors.append((t, "x"))
                good = result.wasSuccessful() and not result.skipped
                print(("PASS: " if good else "FAIL: ") + t._testMethodName)
                sys.stdout.flush()
                ok = ok and good
                if k == steps[-1]:
                    ran_last = True
    return 0 if (ok and ran_last) else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
