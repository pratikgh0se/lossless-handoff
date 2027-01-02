"""The copies of the rehearsal (rehearsal.py): the build of `pa` with the kill points, the real folders, their copies
with the paths moved, and the sandbox. Nothing here writes outside of the copy folder."""
import contextlib
import hashlib
import json
import os
import re
import shutil
import sqlite3
import subprocess
import sys
import time

REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
# Each column of a store file that holds a path: the table, its read and its write.
PATH_COLUMNS = (
    ('projects', 'SELECT rowid, root FROM projects',
     'UPDATE projects SET root = ? WHERE rowid = ?'),
    ('sessions', 'SELECT rowid, cwd FROM sessions',
     'UPDATE sessions SET cwd = ? WHERE rowid = ?'),
    ('sessions', 'SELECT rowid, transcript FROM sessions',
     'UPDATE sessions SET transcript = ? WHERE rowid = ?'),
    ('scan_cursors', 'SELECT rowid, path FROM scan_cursors',
     'UPDATE scan_cursors SET path = ? WHERE rowid = ?'),
    ('md_files', 'SELECT rowid, path FROM md_files',
     'UPDATE md_files SET path = ? WHERE rowid = ?'),
)
MD_NAMES = ('CLAUDE.md', 'CLAUDE.local.md')
HEADER = '# Project decisions: '
NO_PATH_KEYS = ('status_compose', 'gate2_checker')  # commands of config.json that pa can run
TOKEN = re.compile(r'(?<![^\s"\'=:])/[^\s"\';:|&<>()]*')
SANDBOX = '/usr/bin/sandbox-exec'
COPY_TRIES = 5  # of a store file that a chat writes during the copy
# The overlay adds this file to internal/cli. The repo does not change.
KILL_GO = '''package cli

import (
	"os"
	"syscall"
	"time"
)

func init() {
	at := os.Getenv("PA_REHEARSAL_KILL")
	die := func(after string) error {
		if at == after {
			_ = os.WriteFile(os.Getenv("PA_REHEARSAL_MARK"), []byte(after), 0o600)
			_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
			time.Sleep(time.Hour) // the signal can take a moment; an empty select is a deadlock
		}
		return nil
	}
	switchStop = die
}
'''


class Stop(Exception):
    """The run cannot go on; the text says why."""


class Refused(Stop):
    """`pa` refused: the copy is not ready for the switch."""


class Outside(Stop):
    """A path of the copy is not in the temp folder: nothing may run."""


def check(ok, why, stop=Stop):
    if not ok:
        raise stop(why)


def under(path, folder):
    return path == folder or path.startswith(folder.rstrip('/') + '/')


def build(folder, replace=None, kill=KILL_GO):
    """Builds `pa` with the kill seam. replace maps a repo file to the text that stands in for it."""
    files = {'internal/cli/zz_rehearsal_kill.go': kill, **(replace or {})}
    overlay = {}
    for number, (name, text) in enumerate(files.items()):
        overlay[os.path.join(REPO, name)] = os.path.join(folder, f'overlay-{number}.go')
        write(overlay[os.path.join(REPO, name)], text)
    write(os.path.join(folder, 'overlay.json'), json.dumps({'Replace': overlay}))
    binary = os.path.join(folder, 'bin', 'pa')
    done = subprocess.run(['go', 'build', '-overlay', os.path.join(folder, 'overlay.json'), '-o', binary, './cmd/pa'],
                          cwd=REPO, capture_output=True, text=True, check=False)
    check(done.returncode == 0, 'the build failed: ' + done.stderr)
    claude_stub(binary)  # one time, before the worlds run side by side
    return binary


def claude_stub(binary):
    """The claude of the worlds of binary: it answers the version check of doctor, and each other call fails. It is one
    file for all of them, because macOS checks each new script at its first run, which can take longer than doctor
    waits."""
    path = os.path.join(os.path.dirname(binary), 'claude-stub')
    if not os.path.exists(path):
        write(path, '#!/bin/sh\n[ "$1" = --version ] && echo 9.9.9 && exit 0\nexit 1\n', 0o700)
    return path


def write(path, text, mode=0o600):
    os.makedirs(os.path.dirname(path), mode=0o700, exist_ok=True)
    with open(path, 'w', encoding='utf-8', errors='surrogateescape') as f:
        f.write(text)
    os.chmod(path, mode)


def read(path):
    with open(path, encoding='utf-8', errors='surrogateescape') as f:
        return f.read()


def check_sandbox():
    """Before the first copy: on macOS a run with no sandbox stops, on another system it says that it has none."""
    if os.path.exists(SANDBOX):
        return
    check(sys.platform != 'darwin', f'{SANDBOX} is missing: the pa commands would run with no sandbox')
    print('no sandbox on this system: nothing stops a pa command that writes outside of the temp folder',
          file=sys.stderr, flush=True)


# ---- the copy ----------------------------------------------------------------

class Source:
    """The three real folders. seen holds the size, mtime and hash of each file that must not change."""

    def __init__(self, store, claude, state):
        self.given = {'store': os.path.abspath(store), 'claude': os.path.abspath(claude), 'state': os.path.abspath(state)}
        self.real = {k: os.path.realpath(v) for k, v in self.given.items()}
        for name, path in self.real.items():
            check(os.path.isdir(path), f'--{name} is not a folder: {path}')
        self.home = os.path.abspath(os.path.expanduser('~'))
        self.seen = {}

    # Only these: in a store that is in use, other chats change the database files and the transcripts.
    def record(self, path):
        if os.path.basename(path) in ('settings.json', 'install.json', 'config.json', 'decisions.md', *MD_NAMES):
            self.seen.setdefault(path, fingerprint(path))

    def changed(self):
        return [path for path, was in self.seen.items() if fingerprint(path) != was]


def fingerprint(path):
    try:
        info = os.stat(path)
        with open(path, 'rb') as f:
            return info.st_size, info.st_mtime_ns, hashlib.sha256(f.read()).hexdigest()
    except FileNotFoundError:
        return None


class Copy:
    """The folders of one copy of the source, and what goes into them."""

    def __init__(self, source, folder):
        self.folder = os.path.realpath(folder)
        self.source, self.fs = source, os.path.join(self.folder, 'fs')
        self.home = self.fs + source.home
        self.pa_home = self.fs + source.real['store']
        given, claude = source.given['claude'], self.fs + source.real['claude']
        # A claude home that is a link stays one: pa uninstall refuses it live.
        linked = os.path.islink(given)
        self.claude = (self.fs + os.path.join(os.path.realpath(os.path.dirname(given)), os.path.basename(given))
                       if linked else claude)
        self.state = os.path.join(self.home, '.local', 'state', 'claude-handoffs', 'projects')
        moved = [(source.given['store'], self.pa_home), (source.real['store'], self.pa_home),
                 (given, self.claude), (source.real['claude'], claude),
                 (source.given['state'], self.state), (source.real['state'], self.state)]
        self.moved = sorted(moved, key=lambda pair: -len(pair[0]))
        for path in (self.home, self.pa_home, claude, self.state):
            os.makedirs(path, mode=0o700, exist_ok=True)
        if linked:
            os.makedirs(os.path.dirname(self.claude), mode=0o700, exist_ok=True)
            os.symlink(claude, self.claude)

    def mapped(self, path):
        if under(path, self.folder):
            return path
        for real, copy in self.moved:
            if under(path, real):
                return copy + path[len(real):]
        return self.fs + path  # not normalised: check_paths sees a ".." that leaves the copy

    def link(self, path, to):
        """A link stays a link, to the copy of its target, so pa sees what it sees live."""
        real = os.path.realpath(path)
        target = self.mapped(real)
        os.makedirs(os.path.dirname(to), mode=0o700, exist_ok=True)
        os.symlink(target, to)
        if os.path.isdir(real):
            os.makedirs(target, mode=0o700, exist_ok=True)
        elif not os.path.lexists(target):
            self.take(real, target)

    def take(self, path, to):
        """Copies one file, or a link and its target."""
        if not os.path.lexists(path):
            return
        os.makedirs(os.path.dirname(to), mode=0o700, exist_ok=True)
        if os.path.islink(path):
            self.source.record(path)
            self.link(path, to)
        elif path.endswith('.db'):
            copy_database(path, to)
        elif os.path.isfile(path):
            self.source.record(path)
            shutil.copy2(path, to)
            os.chmod(to, 0o600)

    def take_tree(self, path, to, want):
        """take for each file under path that want accepts."""
        if os.path.islink(path):
            self.link(path, to)
            path = os.path.realpath(path)
            to = self.mapped(path)
        if not os.path.isdir(path):
            return
        for name in sorted(os.listdir(path)):
            source, target = os.path.join(path, name), os.path.join(to, name)
            if os.path.isdir(source):
                self.take_tree(source, target, want)
            elif want(source):
                self.take(source, target)


def copy_database(path, to):
    """The real store file is not opened: SQLite makes a -shm file next to one with a -wal file. Its bytes and those of
    the -wal file are copied, and only that copy is opened."""
    raw = to + '.raw'

    def stamp():
        found = [os.stat(p) if os.path.exists(p) else None for p in (path, path + '-wal')]
        return [info and (info.st_size, info.st_mtime_ns) for info in found]

    for _ in range(COPY_TRIES):
        was = stamp()
        for end in ('', '-wal'):
            with contextlib.suppress(FileNotFoundError):
                os.remove(raw + end)
            with contextlib.suppress(FileNotFoundError):
                shutil.copyfile(path + end, raw + end)
        if stamp() == was:
            break
        time.sleep(0.5)
    else:
        raise Stop(f'{path} changed during each of {COPY_TRIES} copies: run the rehearsal when no chat writes')
    with contextlib.closing(sqlite3.connect(raw)) as old, contextlib.closing(sqlite3.connect(to)) as new:
        old.backup(new)
    for end in ('', '-wal', '-shm'):
        with contextlib.suppress(FileNotFoundError):
            os.remove(raw + end)
    os.chmod(to, 0o600)


def fill(copy):
    """Copies the three folders and the md files of each project root, and moves the paths. Gives those roots."""
    store, claude = copy.source.real['store'], copy.source.real['claude']
    copy.take(os.path.join(store, 'config.json'), os.path.join(copy.pa_home, 'config.json'))
    copy.take(os.path.join(store, 'install.json'), os.path.join(copy.pa_home, 'install.json'))
    for name in ('migrate', 'spool', 'stores'):
        copy.take_tree(os.path.join(store, name), os.path.join(copy.pa_home, name),
                       lambda p: not p.endswith(('-wal', '-shm', '.lock', '.md')))
    commands = os.path.join(claude, 'commands')
    if os.path.islink(commands):  # pa uninstall refuses it live
        copy.link(commands, os.path.join(copy.claude, 'commands'))
    for name in ('settings.json', 'CLAUDE.md', os.path.join('commands', 'pa.md')):
        to = os.path.join(copy.claude, name)
        if not os.path.lexists(to):
            copy.take(os.path.join(claude, name), to)
    take_chats(copy)
    take_ledgers(copy)
    roots = take_md(copy)
    move_paths(copy)
    return roots


def take_chats(copy):
    """The main chats of the last 31 days. pa follows no link here and reads no older chat."""
    projects = os.path.join(copy.source.real['claude'], 'projects')
    recent = time.time() - 31 * 24 * 3600
    for slug in os.scandir(projects) if os.path.isdir(projects) else []:
        for chat in os.scandir(slug.path) if slug.is_dir(follow_symlinks=False) else []:
            if chat.name.endswith('.jsonl') and chat.is_file(follow_symlinks=False) and chat.stat().st_mtime >= recent:
                copy.take(chat.path, os.path.join(copy.claude, 'projects', slug.name, chat.name))


def imported_keys(copy):
    try:
        runs = json.loads(read(os.path.join(copy.pa_home, 'migrate', 'run.json')))['runs']
    except FileNotFoundError:
        return set()
    return {ledger['key'] for run in runs for ledger in run['ledgers'] if ledger['status'] == 'imported'}


def scratch(path):
    roots = ('/tmp', '/private/tmp', '/var/folders', '/private/var/folders', os.environ.get('TMPDIR', ''))
    return any(r and under(os.path.realpath(path), os.path.realpath(r)) for r in roots)


def header_root(text):
    return next((line[len(HEADER):].strip() for line in text.splitlines() if line.startswith(HEADER)), '')


def take_ledgers(copy):
    state, imported = copy.source.real['state'], imported_keys(copy)
    for key in sorted(os.listdir(state)):
        ledger = os.path.join(state, key, 'decisions.md')
        if not os.path.isfile(ledger):
            continue
        # The copy is in a temp folder, where pa leaves no ledger out as a scratch one. So do it here.
        root = header_root(read(ledger))
        if key not in imported and root and scratch(root) and not scratch(copy.source.real['store']):
            continue
        copy.take(ledger, os.path.join(copy.state, key, 'decisions.md'))


def take_md(copy):
    """An empty folder for each project root that exists, with copies of its two md files. Gives those roots."""
    found = set()
    common = os.path.join(copy.pa_home, 'stores', 'common.db')
    if os.path.isfile(common):
        with contextlib.closing(sqlite3.connect(common)) as db:
            found.update(row[0] for row in db.execute('SELECT root FROM projects'))
    for key in os.listdir(copy.state):
        found.add(header_root(read(os.path.join(copy.state, key, 'decisions.md'))))
    roots = [r for r in sorted(found) if r.startswith('/') and os.path.isdir(r)
             and under(os.path.realpath(copy.mapped(r)), copy.folder)]
    for root in roots:
        os.makedirs(copy.mapped(root), exist_ok=True)
        for name in MD_NAMES:
            if not os.path.lexists(os.path.join(copy.mapped(root), name)):
                copy.take(os.path.join(root, name), os.path.join(copy.mapped(root), name))
    for root in roots:
        take_presence(copy, root)
    return roots


def take_presence(copy, folder):
    """A small file for each file in or above a root whose presence alone decides if pa writes an md file (10.4)."""
    while True:
        for name in ('AGENTS.md', os.path.join('.claude', 'AGENTS.md'), os.path.join('.claude', 'CLAUDE.md'), *MD_NAMES):
            to = os.path.join(copy.mapped(folder), name)
            if os.path.exists(os.path.join(folder, name)) and not os.path.lexists(to):
                write(to, '# rehearsal\n')
        if folder == os.path.dirname(folder):
            return
        folder = os.path.dirname(folder)


# ---- the paths of a copy -----------------------------------------------------

def visit(copy, change):
    """Calls change on each path of the copy and writes back what it returns."""
    for base, _, files in os.walk(copy.folder):
        for name in files:
            path = os.path.realpath(os.path.join(base, name))  # a linked file can have any name
            if not under(path, copy.fs):
                continue
            if name.endswith('.db'):
                if under(path, os.path.realpath(os.path.join(copy.pa_home, 'stores'))):
                    visit_database(path, change)
            elif name.endswith(('.json', '.jsonl')):
                visit_json(path, change)
            elif name == 'decisions.md' and under(path, copy.state):
                text = read(path)
                root = header_root(text)
                if root.startswith('/') and (new := change(root)) != root:
                    write(path, text.replace(HEADER + root, HEADER + new, 1))


def visit_database(path, change):
    with contextlib.closing(sqlite3.connect(path)) as db, db:
        tables = {row[0] for row in db.execute("SELECT name FROM sqlite_master WHERE type = 'table'")}
        for table, get, put in PATH_COLUMNS:
            if table not in tables:
                continue
            for row, value in db.execute(get).fetchall():
                if isinstance(value, str) and value.startswith('/') and (new := change(value)) != value:
                    db.execute(put, (new, row))


def walk(value, change, key=None):
    if isinstance(value, dict):
        return {k: walk(v, change, k) for k, v in value.items()}
    if isinstance(value, list):
        return [walk(v, change, key) for v in value]
    if not isinstance(value, str):
        return value
    if key in NO_PATH_KEYS:
        return ''
    if key == 'command':  # a command of a hook or of the status line
        return TOKEN.sub(lambda m: change(m.group()), value)
    return change(value) if value.startswith('/') else value


def visit_json(path, change):
    """Each line of a .jsonl file, of which only cwd is a path that pa uses, or the whole of a .json file. It writes
    ASCII: a chat can hold half an emoji, which no UTF-8 file can."""
    text, lines = read(path), path.endswith('.jsonl') and 'projects' in path.split(os.sep)
    out = []
    for part in text.split('\n') if lines else [text]:
        try:
            value = json.loads(part)
        except ValueError:
            out.append(part)  # pa reads it as it is, and moves no file by it
            continue
        if lines:
            cwd = value.get('cwd') if isinstance(value, dict) else None
            new = {**value, 'cwd': change(cwd)} if isinstance(cwd, str) and cwd.startswith('/') else value
        else:
            new = walk(value, change)
        out.append(part if new == value else json.dumps(new, indent=None if lines else 2))
    if (new := '\n'.join(out)) != text:
        stamp = os.stat(path)
        write(path, new)
        os.utime(path, ns=(stamp.st_atime_ns, stamp.st_mtime_ns))  # pa finds the recent chats by it


def sha256(path):
    try:
        with open(path, 'rb') as f:
            return hashlib.sha256(f.read()).hexdigest()
    except OSError:
        return ''


def move_paths(copy):
    """The path of `pa` becomes the binary of the rehearsal; each other path moves into the copy."""
    record = os.path.join(copy.pa_home, 'install.json')
    try:
        old = json.loads(read(record)).get('pa', '')
    except (OSError, ValueError):
        old = ''
    command = os.path.join(copy.claude, 'commands', 'pa.md')
    unchanged = load(record).get('command_sha256') == sha256(command)
    if old:
        for path in (record, os.path.join(copy.claude, 'settings.json'), command):
            if os.path.isfile(path) and under(os.path.realpath(path), copy.folder):
                write(path, read(path).replace(old, copy.binary))
        if unchanged:
            write(record, json.dumps({**load(record), 'command_sha256': sha256(command)}))
    visit(copy, lambda p: p if p == copy.binary else copy.mapped(p))


def check_paths(copy):
    """Stops when a path or a link of the copy, after links are resolved, is not in the temp folder."""
    for base, folders, files in os.walk(copy.folder):
        for path in (os.path.join(base, n) for n in folders + files):
            if os.path.islink(path):
                target = os.path.realpath(path)
                ok = under(target, copy.folder) and os.path.exists(target)
                check(ok, f'a link to a file outside of the copy: {path}', Outside)

    def same(value):
        ok = value == copy.binary or under(os.path.realpath(value), copy.folder)
        check(ok, f'a path outside of the copy: {value}', Outside)
        return value
    visit(copy, same)


def load(path):
    try:
        return json.loads(read(path))
    except (OSError, ValueError):
        return {}
