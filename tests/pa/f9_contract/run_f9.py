"""Runner: run_f9.py <n> loads test_r<n>_*.py of its own folder and prints PASS/FAIL per test."""
import glob
import importlib.util
import os
import sys


def main():
    n = sys.argv[1] if len(sys.argv) > 1 else "1"
    folder = os.path.dirname(os.path.abspath(__file__))
    sys.path.insert(0, folder)
    ran = failed = 0
    for path in sorted(glob.glob(os.path.join(folder, "test_r%s_*.py" % n))):
        name = os.path.basename(path)[:-3]
        try:
            spec = importlib.util.spec_from_file_location(name, path)
            mod = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(mod)
        except BaseException:
            print("FAIL: %s" % name, flush=True)
            ran += 1
            failed += 1
            continue
        for test in sorted(t for t in dir(mod) if t.startswith("test_r%s" % n) and callable(getattr(mod, t))):
            ran += 1
            try:
                getattr(mod, test)()
                print("PASS: %s" % test, flush=True)
            except BaseException:
                failed += 1
                print("FAIL: %s" % test, flush=True)
    sys.exit(0 if ran and not failed else 1)


if __name__ == "__main__":
    main()
