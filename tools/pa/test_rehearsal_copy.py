"""Tests of tools/pa/rehearsal_copy.py (R-pa-179). Each folder here is made up, in a temp folder. No test builds pa."""
import contextlib
import json
import os
import shutil
import sqlite3
import sys
import tempfile
import types

sys.dont_write_bytecode = True
import rehearsal_copy  # noqa: E402 - it is next to this file
from rehearsal_copy import read, write  # noqa: E402


def check(ok, what):
    if not ok:
        raise AssertionError(what)


def tree(folder):
    """Each name under folder with its bytes; a link with its target."""
    out = {}
    for base, dirs, files in os.walk(folder):
        for name in dirs + files:
            path = os.path.join(base, name)
            if os.path.islink(path):
                out[path] = os.readlink(path)
            elif os.path.isfile(path):
                with open(path, 'rb') as f:
                    out[path] = f.read()
            else:
                out[path] = 'dir'
    return out


@contextlib.contextmanager
def made_up():
    """A temp folder with the three folders of a source, a project and an empty copy of it."""
    with tempfile.TemporaryDirectory(prefix='parehearsal-copy-') as folder:
        folder = os.path.realpath(folder)
        names = {n: os.path.join(folder, n) for n in ('store', 'claude', 'state', 'root')}
        for path in names.values():
            os.makedirs(path)
        yield types.SimpleNamespace(folder=folder, **names)


def copy_of(made, claude=None):
    source = rehearsal_copy.Source(made.store, claude or made.claude, made.state)
    copy = rehearsal_copy.Copy(source, os.path.join(made.folder, 'copy'))
    copy.binary = os.path.join(copy.folder, 'pa')
    return copy


def wal_store(folder):
    """A store with a -wal file and no -shm file, as a killed writer leaves it."""
    live = os.path.join(folder, 'live.db')
    target = os.path.join(folder, 'real', 'common.db')
    os.makedirs(os.path.dirname(target))
    with contextlib.closing(sqlite3.connect(live)) as db:
        db.execute('PRAGMA journal_mode=WAL')
        db.execute('CREATE TABLE t (x)')
        db.execute("INSERT INTO t VALUES ('in the wal')")
        db.commit()
        shutil.copyfile(live, target)
        shutil.copyfile(live + '-wal', target + '-wal')
    return target


def TestR_pa_179_AStoreWithAWalFileIsNotOpened():
    with made_up() as made:
        real = wal_store(made.folder)
        before = tree(os.path.dirname(real))
        to = os.path.join(made.folder, 'to.db')
        rehearsal_copy.copy_database(real, to)
        check(tree(os.path.dirname(real)) == before, f'the store changed: {sorted(tree(os.path.dirname(real)))}')
        with contextlib.closing(sqlite3.connect(to)) as db:
            check(db.execute('SELECT x FROM t').fetchall() == [('in the wal',)], 'the wal is lost')
        check(not [n for n in os.listdir(made.folder) if '.raw' in n], 'the bytes of the store stay')


def TestR_pa_179_AStoreThatChangesDuringEachCopyStops():
    with made_up() as made:
        real = wal_store(made.folder)
        copyfile, tries = shutil.copyfile, rehearsal_copy.COPY_TRIES

        def and_write(source, to):
            copyfile(source, to)
            with open(real, 'ab') as f:
                f.write(b'x')

        shutil.copyfile, rehearsal_copy.COPY_TRIES = and_write, 2
        try:
            rehearsal_copy.copy_database(real, os.path.join(made.folder, 'to.db'))
        except rehearsal_copy.Stop as e:
            check('changed during each of 2 copies' in str(e), str(e))
        else:
            raise AssertionError('a torn copy passed')
        finally:
            shutil.copyfile, rehearsal_copy.COPY_TRIES = copyfile, tries


def TestR_pa_179_ALinkedFileStaysALinkToTheCopyOfItsTarget():
    with made_up() as made:
        agents = os.path.join(made.root, 'AGENTS.md')
        write(agents, 'the words\n')
        os.symlink(agents, os.path.join(made.claude, 'CLAUDE.md'))
        write(os.path.join(made.folder, 'dot', 'claude-settings'), json.dumps({'env': {'A': '/x/y'}}))
        os.symlink(os.path.join(made.folder, 'dot', 'claude-settings'), os.path.join(made.claude, 'settings.json'))
        before = tree(made.folder)
        copy = copy_of(made)
        for name in ('CLAUDE.md', 'settings.json'):
            copy.take(os.path.join(made.claude, name), os.path.join(copy.claude, name))
        rehearsal_copy.move_paths(copy)
        rehearsal_copy.check_paths(copy)
        for name in ('CLAUDE.md', 'settings.json'):
            path = os.path.join(copy.claude, name)
            check(os.path.islink(path) and os.path.realpath(path).startswith(copy.folder + '/'), f'{name} is not a link')
        check(read(os.path.join(copy.claude, 'CLAUDE.md')) == 'the words\n', 'the text of the target is lost')
        moved = json.loads(read(os.path.join(copy.claude, 'settings.json')))['env']['A']
        check(moved == copy.fs + '/x/y', f'the paths of a linked settings.json did not move: {moved}')
        check({k: v for k, v in tree(made.folder).items() if not k.startswith(copy.folder)} == before, 'source changed')
        check(os.path.join(made.claude, 'settings.json') in copy.source.seen, 'the linked file is not watched')


def TestR_pa_179_ALinkedClaudeHomeAndCommandsFolderStayLinks():
    with made_up() as made:
        write(os.path.join(made.folder, 'dot', 'commands', 'pa.md'), 'the command\n')
        os.symlink(os.path.join(made.folder, 'dot', 'commands'), os.path.join(made.claude, 'commands'))
        linked = os.path.join(made.folder, 'linked-claude')
        os.symlink(made.claude, linked)
        copy = copy_of(made, claude=linked)
        rehearsal_copy.fill(copy)
        rehearsal_copy.check_paths(copy)
        check(copy.claude == copy.fs + linked and os.path.islink(copy.claude), f'no link for the claude home: {copy.claude}')
        commands = os.path.join(copy.claude, 'commands')
        check(os.path.islink(commands), 'no link for the commands folder')
        check(read(os.path.join(commands, 'pa.md')) == 'the command\n', 'the command file is lost')
        check(copy.mapped(linked + '/settings.json') == copy.claude + '/settings.json', 'a recorded path moves wrongly')


def TestR_pa_179_AFileWhosePresenceStopsAnMdFileIsInTheCopy():
    with made_up() as made:
        parent = os.path.join(made.folder, 'work')
        root = os.path.join(parent, 'alpha')
        write(os.path.join(parent, 'AGENTS.md'), 'private words\n')
        write(os.path.join(root, '.claude', 'CLAUDE.md'), 'more private words\n')
        write(os.path.join(made.state, 'alpha-key', 'decisions.md'), f'# Project decisions: {root}\n')
        copy = copy_of(made)
        rehearsal_copy.fill(copy)
        for path in (parent + '/AGENTS.md', root + '/.claude/CLAUDE.md'):
            there = copy.mapped(path)
            check(os.path.exists(there) and read(there) == '# rehearsal\n', f'not a small file: {path}')
        check(not os.path.exists(copy.mapped(root + '/AGENTS.md')), 'a file that is not there')


def TestR_pa_179_AChatWithHalfAnEmojiIsCopied():
    with tempfile.TemporaryDirectory() as folder:
        path = os.path.join(folder, 'projects', 'chat.jsonl')
        rehearsal_copy.write(path, '{"cwd": "/old", "message": "cut \\ud83d"}\n')
        rehearsal_copy.visit_json(path, lambda p: '/new')
        line = json.loads(rehearsal_copy.read(path))
        check(line == {'cwd': '/new', 'message': 'cut \ud83d'}, str(line))


def TestR_pa_179_ALinkWithNoTargetStops():
    with made_up() as made:
        os.symlink(os.path.join(made.folder, 'nothing'), os.path.join(made.claude, 'CLAUDE.md'))
        copy = copy_of(made)
        copy.take(os.path.join(made.claude, 'CLAUDE.md'), os.path.join(copy.claude, 'CLAUDE.md'))
        try:
            rehearsal_copy.check_paths(copy)
        except rehearsal_copy.Outside as e:
            check('outside of the copy' in str(e), str(e))
        else:
            raise AssertionError('passed')


def main():
    bad = 0
    for name, test in list(globals().items()):
        if not name.startswith('TestR_'):
            continue
        try:
            test()
            print('ok', name, flush=True)
        except Exception as e:  # noqa: BLE001 - each test reports and the next one runs
            bad += 1
            print(f'FAIL: {name}: {e!r}', flush=True)
    return 1 if bad else 0


if __name__ == '__main__':
    sys.exit(main())
