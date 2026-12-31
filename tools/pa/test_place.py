"""Tests of tools/pa/place.sh (R-pa-29). Each run of the script has its own temp HOME."""
import os
import pwd
import shutil
import subprocess
import sys
import tempfile

SCRIPT = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'place.sh')
REAL_HOME = os.path.realpath(pwd.getpwuid(os.getuid()).pw_dir)
GO = {k: subprocess.check_output(['go', 'env', k], text=True).strip() for k in ('GOPATH', 'GOMODCACHE', 'GOCACHE')}


def environment(home, stub=None):
    env = {k: v for k, v in os.environ.items() if not k.startswith(('PA_', 'CLAUDE'))}
    env.update(GO, HOME=home, PA_HOME=home + '/pa-home', PA_CLAUDE_HOME=home + '/claude-home', PA_NO_LAUNCHD='1', PA_NO_SPAWN='1')
    if stub:
        env['PATH'] = stub + os.pathsep + env['PATH']
    return env


def place(home, stub=None):
    if os.path.realpath(home) == REAL_HOME:
        raise SystemExit('FAIL: refused to run place.sh with the real HOME')
    return subprocess.run(['bash', SCRIPT], cwd=home, env=environment(home, stub), capture_output=True, text=True, timeout=600,
                          check=False)


def target(home, name='pa'):
    return os.path.join(home, '.local', 'bin', name)


def write(path, data, mode=0o755):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, 'wb') as f:
        f.write(data)
    os.chmod(path, mode)


def state(path):
    with open(path, 'rb') as f:
        return f.read(), os.stat(path).st_mode & 0o777


def go_stub(home, body):
    write(os.path.join(home, 'stub', 'go'), ('#!/bin/sh\n' + body + '\n').encode())
    return os.path.join(home, 'stub')


def check(ok, what):
    if not ok:
        raise AssertionError(what)


def check_refused(home, p, old):
    check(p.returncode == 1, f'exit {p.returncode}: {p.stdout}{p.stderr}')
    check(len(p.stderr.splitlines()) == 1, f'stderr is not one line: {p.stderr!r}')
    check(sorted(os.listdir(target(home, ''))) == sorted(old), f'files: {os.listdir(target(home, ""))}')
    for name, was in old.items():
        check(state(target(home, name)) == was, f'{name} changed')


def test_R_pa_29_place_on_empty_home(home):
    p = place(home)
    check(p.returncode == 0, p.stderr)
    mode = state(target(home))[1]
    check(mode == 0o755, f'mode {mode:o}')
    check(target(home) in p.stdout, p.stdout)
    check('version before: none' in p.stdout, p.stdout)
    check(os.listdir(target(home, '')) == ['pa'], 'more than pa in the folder')
    check(not any(os.path.exists(os.path.join(home, n)) for n in ('pa-home', 'claude-home', '.claude', '.local/state')),
          'the check wrote outside its temp home')
    run = subprocess.run([target(home), 'migrate', 'status'], cwd=home, env=environment(home), capture_output=True,
                         text=True, check=False)
    check(run.returncode == 0 and '"ledgers"' in run.stdout, f'the placed program does not run: {run.stderr}')


def test_R_pa_29_keeps_the_version_before(home):
    write(target(home), b'older', 0o700)
    write(target(home, 'pa.before'), b'oldest')
    p = place(home)
    check(p.returncode == 0, p.stderr)
    check(state(target(home, 'pa.before')) == (b'older', 0o700), 'pa.before is not the older file')
    data, mode = state(target(home))
    check(data != b'older' and mode == 0o755, f'pa is not the new file, mode {mode:o}')
    check(sorted(os.listdir(target(home, ''))) == ['pa', 'pa.before'], 'a temp file stays')
    check('version before: ' + target(home, 'pa.before') in p.stdout, p.stdout)


def refused_by_stub(home, body):
    write(target(home), b'older', 0o700)
    write(target(home, 'pa.before'), b'oldest')
    old = {n: state(target(home, n)) for n in ('pa', 'pa.before')}
    check_refused(home, place(home, go_stub(home, body)), old)


def test_R_pa_29_build_failure_changes_nothing(home):
    refused_by_stub(home, 'echo "# pkg" >&2; echo "broken" >&2; exit 1')


def test_R_pa_29_check_failure_changes_nothing(home):
    # The stub "builds" a program that ends with exit code 1; $3 is the -o path.
    refused_by_stub(home, 'printf "#!/bin/sh\\nexit 1\\n" > "$3"; chmod 755 "$3"')


def test_R_pa_29_program_that_does_not_start_is_refused(home):
    refused_by_stub(home, 'printf "no program" > "$3"; chmod 755 "$3"')


def test_R_pa_29_second_run_keeps_the_way_back(home):
    write(target(home), b'older')
    first = place(home)
    check(first.returncode == 0, first.stderr)
    old = {n: state(target(home, n)) for n in ('pa', 'pa.before')}
    p = place(home)
    check(p.returncode == 0 and 'in place already' in p.stdout, p.stdout + p.stderr)
    check({n: state(target(home, n)) for n in old} == old, 'a file changed')
    check(sorted(os.listdir(target(home, ''))) == ['pa', 'pa.before'], 'a temp file stays')


def test_R_pa_29_folder_or_link_to_a_folder_is_refused(home):
    real = os.path.join(home, 'real')
    os.makedirs(target(home, ''))
    os.mkdir(real)
    for name in ('pa', 'pa.before'):
        for make, remove in ((os.mkdir, os.rmdir), (lambda path: os.symlink(real, path), os.remove)):
            make(target(home, name))
            p = place(home)
            check(p.returncode == 1 and len(p.stderr.splitlines()) == 1, p.stdout + p.stderr)
            check(os.listdir(target(home, '')) == [name] and not os.listdir(target(home, name)), 'a file was made')
            remove(target(home, name))


def test_R_pa_29_link_to_a_file_is_replaced(home):
    real = os.path.join(home, 'real')
    write(real, b'linked')
    os.makedirs(target(home, ''))
    os.symlink(real, target(home))
    p = place(home)
    check(p.returncode == 0, p.stderr)
    check(not os.path.islink(target(home)) and state(target(home, 'pa.before'))[0] == b'linked', 'pa or pa.before is wrong')
    check(state(real)[0] == b'linked', 'the file behind the link changed')


def main():
    bad = 0
    for name, test in sorted(globals().items()):
        if not name.startswith('test_'):
            continue
        home = tempfile.mkdtemp(prefix='paplace')
        try:
            test(home)
            print('ok', name)
        except Exception as e:  # noqa: BLE001 - each test reports and the next one runs
            bad += 1
            print(f'FAIL: {name}: {e}')
        finally:
            shutil.rmtree(home, ignore_errors=True)
    return 1 if bad else 0


if __name__ == '__main__':
    sys.exit(main())
