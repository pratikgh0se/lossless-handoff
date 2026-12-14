"""Mutation gate of zenkai work s2-test-harden (follow-up f11).

usage: python3 tests/pa/mutants/f11/run_mutants.py [--old-only] <mutant> [<mutant> ...]
       mutants: f1508 f1509a f1509b f1510 f1511

For each named mutant the runner:
  1. copies the files of the repo (tracked files and untracked files that git does
     not ignore, so no .git) to a temp dir;
  2. applies the planted defect there with `patch -p1`;
  3. builds `pa` there with CGO_ENABLED=0;
  4. runs the OLD test (the test file and s2_helper.py of commit OLD, read with
     `git show`) with PA_BIN = the mutant, and checks the outcome in the table;
  5. runs the test of the work tree copy (the hardened test) with PA_BIN = the
     mutant, and checks the outcome in the table.
The tests of one mutant are the test methods of its module whose name starts with
its prefix. "pass" = at least one such test ran and each passed. "fail" = at least
one such test ran and at least one failed. A module that does not import, or no
test with the prefix, is a runner error.

The runner changes no file of the work tree. Exit 0: every checked outcome is as
expected. Exit 1: an outcome differs. Exit 2: usage or runner error (copy, patch,
build, import).
`--old-only` skips step 5 (a check of the mutants before the hardened tests exist).

       python3 tests/pa/s2_contract/run_s2.py 7 | python3 tests/pa/mutants/f11/run_mutants.py --kept
`--kept` reads the output of the S2 runner on stdin and prints it again. Exit 0:
no line starts with `FAIL`, and each test name of commit OLD (each
`def test_d<n>_...` of its tests/pa/s2_contract/test_d*.py files) has a `PASS:`
line. So this work can add a test, and it cannot drop or rename one. Exit 1 otherwise.

       python3 tests/pa/mutants/f11/run_mutants.py --clauses
`--clauses` checks the contract copy tests/pa/s2_contract/contract.md. Exit 0: the
lines of the clauses D1-B, D4-A and D7-F equal, byte for byte, the lines of
.zenkai/s2-test-harden/contract.md that start with `- D1-B (`, `- D4-A (` and
`- D7-F (`, and each other line equals the copy of commit OLD. Exit 1 otherwise.
"""
import importlib
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(HERE))))
OLD = "3c16b68"  # the merge of S2: the tests before this work
S2 = "tests/pa/s2_contract"
RUN_TIMEOUT = 300  # seconds for one test run of one mutant

# name: (patch file, test module, test name prefix, old test outcome, hardened test outcome)
MUTANTS = {
    # hook prompt is 300 ms slower, but only when it prints a block
    "f1508": ("f1508_prompt_slow_when_printing.patch", "test_d7_busy", "test_d7_f_", "pass", "fail"),
    # the first 48 runs of hook prompt are 300 ms slower (a load that ends after 2 rounds)
    "f1509a": ("f1509a_prompt_slow_first_48_runs.patch", "test_d7_busy", "test_d7_f_", "fail", "pass"),
    # the first 110 runs of hook prompt are 300 ms slower (slow in all 5 rounds, fast in a 6th)
    "f1509b": ("f1509b_prompt_slow_first_110_runs.patch", "test_d7_busy", "test_d7_f_", None, "fail"),
    # pa nightly exits with an error when a claim lock is held
    "f1510": ("f1510_nightly_fails_on_held_claim.patch", "test_d1_claim_lock", "test_d1_b_", "pass", "fail"),
    # the strict waiting form has no " ({k-1} more after this one)"
    "f1511": ("f1511_strict_form_drops_more_suffix.patch", "test_d4_sections", "test_d4_a_", "pass", "fail"),
}


class RunnerError(Exception):
    pass


def sh(args, cwd, env=None, stdin=None):
    proc = subprocess.run(args, check=False, cwd=cwd, env=env, stdin=stdin, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    if proc.returncode != 0:
        tail = proc.stdout.decode("utf-8", "replace")[-2000:]
        raise RunnerError(f"{' '.join(args[:3])}: exit {proc.returncode}\n{tail}")
    return proc.stdout


def copy_repo(dst):
    names = sh(["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"], REPO).split(b"\0")
    for raw in names:
        rel = raw.decode("utf-8", "surrogateescape")
        src = os.path.join(REPO, rel)
        if not rel or not os.path.isfile(src) or os.path.islink(src):
            continue
        target = os.path.join(dst, rel)
        os.makedirs(os.path.dirname(target), exist_ok=True)
        shutil.copy2(src, target)


def old_tests(dst, module):
    os.makedirs(dst)
    for name in (module + ".py", "s2_helper.py"):
        data = sh(["git", "show", f"{OLD}:{S2}/{name}"], REPO)
        with open(os.path.join(dst, name), "wb") as f:
            f.write(data)


def run_tests(folder, module, prefix, pa):
    """Return ("pass" | "fail", lines). Runs this file as the child test driver."""
    env = dict(os.environ, PA_BIN=pa, PYTHONDONTWRITEBYTECODE="1")
    try:
        proc = subprocess.run([sys.executable, os.path.abspath(__file__), "--drive", folder, module, prefix],
                              check=False, cwd=folder, env=env, stdout=subprocess.PIPE,
                              stderr=subprocess.DEVNULL, timeout=RUN_TIMEOUT)
    except subprocess.TimeoutExpired:
        return "fail", [f"TIMEOUT after {RUN_TIMEOUT} s"]
    lines = proc.stdout.decode("utf-8", "replace").splitlines()
    if proc.returncode == 0:
        return "pass", lines
    if proc.returncode == 1:
        return "fail", lines
    raise RunnerError(f"test driver for {module} {prefix}*: exit {proc.returncode} {lines[-3:]}")


def drive(folder, module, prefix):
    """Child mode: run the tests of `module` with the name prefix; exit 0 all pass, 1 a failure, 3 error."""
    sys.path.insert(0, folder)
    try:
        mod = importlib.import_module(module)
    except BaseException as exc:  # noqa: BLE001
        print(f"IMPORT ERROR: {exc!r}")
        return 3

    def flatten(suite):
        for item in suite:
            if isinstance(item, unittest.TestSuite):
                yield from flatten(item)
            else:
                yield item

    tests = [t for t in flatten(unittest.TestLoader().loadTestsFromModule(mod))
             if t.id().rsplit(".", 1)[-1].startswith(prefix)]
    if not tests:
        print(f"NO TEST with prefix {prefix}")
        return 3
    bad = 0
    for test in tests:
        result = unittest.TestResult()
        with open(os.devnull, "w") as sink:
            keep = sys.stdout, sys.stderr
            sys.stdout = sys.stderr = sink
            try:
                test.run(result)
            finally:
                sys.stdout, sys.stderr = keep
        ok = result.testsRun == 1 and result.wasSuccessful() and not result.skipped
        bad += 0 if ok else 1
        print("{}: {}".format("PASS" if ok else "FAIL", test.id().rsplit(".", 1)[-1]), flush=True)
    return 1 if bad else 0


def kept():
    listing = sh(["git", "ls-tree", "--name-only", OLD, S2 + "/"], REPO).decode().split()
    names = []
    for path in listing:
        if re.fullmatch(r".*/test_d\d+_\w+\.py", path):
            names += re.findall(r"^    def (test_d\d+_\w+)\(", sh(["git", "show", f"{OLD}:{path}"],
                                                                 REPO).decode("utf-8"), re.MULTILINE)
    lines = sys.stdin.read().splitlines()
    for line in lines:
        print(line)
    passed = {line[len("PASS: "):] for line in lines if line.startswith("PASS: ")}
    failed = [line for line in lines if line.startswith("FAIL")]
    missing = [n for n in names if n not in passed]
    for name in missing:
        print(f"NOT PASSED: {name}")
    good = bool(names) and not failed and not missing
    print(f"s2 released tests: {len(names)} of commit {OLD}, {len(passed)} passed now, {len(failed)} failed, "
          f"{len(missing)} not passed: {'ok' if good else 'WRONG'}")
    return 0 if good else 1


CLAUSES = ("- D1-B (", "- D4-A (", "- D7-F (")


def read_lines(path):
    with open(path, encoding="utf-8") as f:
        return f.read().split("\n")


def starting(lines, prefix):
    return [line for line in lines if line.startswith(prefix)]


def clause_same(prefix, new, now, old):
    """True when the clause line of the copy equals the v3 line; prints one result line."""
    want = starting(new, prefix)
    if len(want) != 1 or len(starting(old, prefix)) != 1:
        raise RunnerError(f"clause {prefix[2:6]}) is not exactly one line in the contract")
    same = starting(now, prefix) == want
    print("{}: clause {} of the copy {} the v3 text".format("OK" if same else "WRONG", prefix[2:6],
                                                       "equals" if same else "differs from"))
    return same


def other_changes(now, old):
    return sum(1 for a, b in zip(now, old) if a != b and not a.startswith(CLAUSES))


def clauses():
    new = read_lines(os.path.join(REPO, ".zenkai", "s2-test-harden", "contract.md"))
    now = read_lines(os.path.join(REPO, S2, "contract.md"))
    old = sh(["git", "show", f"{OLD}:{S2}/contract.md"], REPO).decode("utf-8").split("\n")
    good = len(now) == len(old)
    if not good:
        print(f"WRONG: the copy has {len(now)} lines, commit {OLD} has {len(old)}")
    for prefix in CLAUSES:
        good = clause_same(prefix, new, now, old) and good
    other = other_changes(now, old)
    if other:
        good = False
        print(f"WRONG: {other} other lines of the copy differ from commit {OLD}")
    print("contract copy: %s" % ("ok" if good else "WRONG"))
    return 0 if good else 1


def check(name, old_only):
    patch, module, prefix, want_old, want_new = MUTANTS[name]
    ok = True
    with tempfile.TemporaryDirectory(prefix=f"f11-{name}-") as tmp:
        tree = os.path.join(tmp, "tree")
        copy_repo(tree)
        with open(os.path.join(HERE, patch), "rb") as f:
            sh(["patch", "-p1", "--no-backup-if-mismatch"], tree, stdin=f)
        pa = os.path.join(tmp, "pa")
        sh(["go", "build", "-o", pa, "./cmd/pa"], tree, env=dict(os.environ, CGO_ENABLED="0"))
        runs = []
        if want_old:
            old = os.path.join(tmp, "old")
            old_tests(old, module)
            runs.append(("old", old, want_old))
        if not old_only:
            runs.append(("hardened", os.path.join(tree, S2), want_new))
        for label, folder, want in runs:
            got, lines = run_tests(folder, module, prefix, pa)
            good = got == want
            ok = ok and good
            print("{}: mutant {}, {} test {}.{}*: got {}, expected {}".format(
                "OK" if good else "WRONG", name, label, module, prefix, got, want), flush=True)
            for line in lines:
                print("    " + line, flush=True)
    return ok


def run_mode(mode):
    try:
        return kept() if mode == "--kept" else clauses()
    except RunnerError as exc:
        print(f"RUNNER ERROR: {exc}")
        return 2


def run_mutants(names, old_only):
    all_ok = True
    for name in names:
        try:
            all_ok = check(name, old_only) and all_ok
        except RunnerError as exc:
            print(f"RUNNER ERROR: mutant {name}: {exc}", flush=True)
            return 2
    print("mutants: %s" % ("ok" if all_ok else "WRONG OUTCOME"))
    return 0 if all_ok else 1


def main(argv):
    if len(argv) >= 4 and argv[0] == "--drive":
        return drive(argv[1], argv[2], argv[3])
    if argv in (["--kept"], ["--clauses"]):
        return run_mode(argv[0])
    names = [a for a in argv if a != "--old-only"]
    if not names or any(n not in MUTANTS for n in names):
        print("usage: run_mutants.py [--old-only] <mutant> ...   mutants: {}".format(" ".join(sorted(MUTANTS))))
        return 2
    return run_mutants(names, "--old-only" in argv)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
