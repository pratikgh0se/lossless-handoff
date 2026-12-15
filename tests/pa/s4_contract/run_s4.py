#!/usr/bin/env python3
"""run_s4.py <n> [<n> ...]: run the hidden tests of the listed steps (the last one is the step under test)."""
import glob
import importlib.util
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)


def load(path):
    name = os.path.splitext(os.path.basename(path))[0]
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def main(argv):
    try:
        steps = [int(a) for a in argv]
    except ValueError:
        return 2
    if not steps:
        return 2
    under = steps[-1]
    ran_under = 0
    failed = False
    for k in steps:
        prefix = "test_i%d" % k
        for path in sorted(glob.glob(os.path.join(HERE, "test_i%d_*.py" % k))):
            try:
                mod = load(path)
            except BaseException:
                print("FAIL: %s" % os.path.splitext(os.path.basename(path))[0], flush=True)
                failed = True
                continue
            for name in sorted(dir(mod)):
                fn = getattr(mod, name)
                if not (name.startswith(prefix) and callable(fn) and getattr(fn, "__module__", None) == mod.__name__):
                    continue
                if k == under:
                    ran_under += 1
                try:
                    fn()
                    print("PASS: %s" % name, flush=True)
                except BaseException:
                    print("FAIL: %s" % name, flush=True)
                    failed = True
    return 0 if (ran_under >= 1 and not failed) else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
