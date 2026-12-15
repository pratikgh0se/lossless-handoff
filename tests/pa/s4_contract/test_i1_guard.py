import json
import os
import re
import tarfile

from s4_helper import (Env, Guard, SAMPLE, TS, HASH0, ck, refused, sha_file, mode_of, snap_files,
                       read_bytes, write_bytes, dump_db)

AL = SAMPLE
BE = SAMPLE


def two_ledgers(env):
    env.other_files()
    env.ledger("a-key", AL, "/Users/o/alpha")
    env.ledger("b-key", BE, "/Users/o/beta")


def test_i1_c1a_plan_hash():
    with Env() as env:
        two_ledgers(env)
        r = env.run(["migrate", "plan"])
        ck(r.rc == 0)
        lines = r.out.splitlines()
        ck(len(lines) == 2 and lines[0].endswith(": 2 ledgers"))
        ck(len([l for l in lines if re.fullmatch(r"sha256 [0-9a-f]{64}", l)]) == 1)
        plan_path = os.path.join(env.pa_home, "migrate", "plan.json")
        ck(lines[1].split()[1] == sha_file(plan_path))
        _, again = env.plan()
        ck(again == lines[1].split()[1])
        with open(os.path.join(env.projects, "a-key", "decisions.md"), "a") as f:
            f.write("- D6 [2026-11-09] [task] one more line\n")
        _, third = env.plan()
        ck(third != again)


def test_i1_c1b_no_plan():
    for with_state in (False, True):
        with Env() as env:
            if with_state:
                two_ledgers(env)
            env.bootstrap()
            g = Guard(env, [env.state])
            r = env.mrun(HASH0)
            refused(r, "no_plan")
            g.check()
            r2 = env.run(["migrate", "run"])
            ck(r2.rc == 2 and r2.out.strip() == "")


def test_i1_c1c_plan_stale():
    with Env() as env:
        two_ledgers(env)
        env.bootstrap()
        _, sha = env.plan()
        g = Guard(env, [env.state])
        refused(env.mrun("0" * 64), "plan_stale")
        g.check()
        # (2) one line appended after the plan
        with open(os.path.join(env.projects, "a-key", "decisions.md"), "a") as f:
            f.write("- D6 [2026-11-09] [task] appended\n")
        g = Guard(env, [env.state])
        refused(env.mrun(sha), "plan_stale")
        g.check()
        # (3) b-key ledger deleted after the plan
        _, sha = env.plan()
        os.remove(os.path.join(env.projects, "b-key", "decisions.md"))
        g = Guard(env, [env.state])
        refused(env.mrun(sha), "plan_stale")
        g.check()
        # (4) the hash of an older plan
        env.ledger("b-key", BE, "/Users/o/beta")
        _, old = env.plan()
        with open(os.path.join(env.projects, "a-key", "decisions.md"), "a") as f:
            f.write("- D7 [2026-11-09] [task] before second plan\n")
        _, new = env.plan()
        ck(old != new)
        g = Guard(env, [env.state])
        refused(env.mrun(old), "plan_stale")
        g.check()
        # (5) right hash, other --from folder with the same ledgers
        other = os.path.join(env.t, "other", "projects")
        for k in ("a-key", "b-key"):
            write_bytes(os.path.join(other, k, "decisions.md"),
                        read_bytes(os.path.join(env.projects, k, "decisions.md")))
        g = Guard(env, [env.state, other])
        refused(env.mrun(new, "--from", other), "plan_stale")
        g.check()


def test_i1_c1d_already_imported():
    with Env() as env:
        two_ledgers(env)
        env.seed_project("/Users/o/alpha", "AL", entry=True)
        _, sha = env.plan()
        pl = env.plan_json()
        ck([l["prefix"] for l in pl["ledgers"] if l["key"] == "a-key"] == ["AL"])
        g = Guard(env, [env.state])
        o = refused(env.mrun(sha), "already_imported", extra=("prefixes",))
        ck(o["prefixes"] == ["AL"])
        g.check()
    with Env() as env:
        two_ledgers(env)
        env.seed_project("/Users/o/alpha", "AL", entry=False)
        _, sha = env.plan()
        r = env.mrun(sha)
        o = r.obj()
        ck(o.get("status") == "applied" and o.get("plan") == sha and "backup" in o)


def test_i1_c1f_backups():
    with Env() as env:
        two_ledgers(env)
        settings = env.settings_025_bytes()
        env.seed_project("/Users/o/other", "OT", entry=False)
        _, sha = env.plan()
        rows_before = env.row_dump()
        stores_before = sorted(f for f in os.listdir(env.stores) if f.endswith(".db"))
        s_before = snap_files(env.state)
        r = env.mrun(sha)
        ck(r.rc == 0)
        o = r.obj()
        ck(o["status"] == "applied" and o["plan"] == sha)
        b = o["backup"]
        tar = os.path.join(env.backups, "lh025-%s.tar" % TS)
        ck(b["tar"] == tar and mode_of(tar) == 0o600)
        ck(mode_of(env.backups) == 0o700)
        names = {}
        with tarfile.open(tar, "r:") as tf:
            for m in tf.getmembers():
                ck(not m.name.startswith("/") and ".." not in m.name.split("/"))
                if m.isreg():
                    names[m.name] = tf.extractfile(m).read()
        expect = {}
        for dp, _, fns in os.walk(env.state):
            for n in fns:
                p = os.path.join(dp, n)
                expect["claude-handoffs/" + os.path.relpath(p, env.state)] = read_bytes(p)
        ck(names == expect)
        # settings copy
        sc = os.path.join(env.backups, "lh025-%s.settings.json" % TS)
        ck(b["settings"] == sc and mode_of(sc) == 0o600 and read_bytes(sc) == settings)
        # store copies
        sd = os.path.join(env.backups, "pre-import-%s" % TS)
        ck(b["stores"] == sd and mode_of(sd) == 0o700)
        ck(sorted(os.listdir(sd)) == stores_before)
        for fn in stores_before:
            p = os.path.join(sd, fn)
            ck(mode_of(p) == 0o600)
            copy = dump_db(p)
            for t, rows in copy.items():
                ck(rows_before.get((fn, t)) == rows)
            ck({t for (f, t) in rows_before if f == fn} == set(copy))
        # sources stay
        ck(snap_files(env.state) == s_before)
        ck(read_bytes(env.settings) == settings)


def test_i1_c1g_no_settings():
    with Env() as env:
        two_ledgers(env)
        _, sha = env.plan()
        r = env.mrun(sha)
        ck(r.rc == 0)
        o = r.obj()
        ck(o["status"] == "applied" and o["backup"]["settings"] is None)
        ck(not [f for f in os.listdir(env.backups) if f.endswith(".settings.json")])


def test_i1_c1j_bad_from():
    with Env() as env:
        env.bootstrap()
        # (1) tar root is HOME; (2) tar root holds PA_HOME; (3) inside PA_HOME; (4) link to HOME
        cases = [os.path.join(env.home, "x"),
                 os.path.join(env.t, "ledgers"),
                 os.path.join(env.pa_home, "migrate", "l", "projects"),
                 os.path.join(env.t, "link", "projects")]
        for base in cases[:3]:
            for k in ("a-key",):
                env.ledger(k, AL, "/Users/o/alpha", base=base)
        env.ledger("a-key", AL, "/Users/o/alpha", base=os.path.join(env.home, "projects"))
        os.symlink(env.home, os.path.join(env.t, "link"))
        for frm in cases:
            r, sha = env.plan("--from", frm)
            folders = [os.path.realpath(frm)]
            g = Guard(env, folders)
            refused(env.mrun(sha, "--from", frm), "bad_from")
            g.check()
        other = os.path.join(env.t, "other", "projects")
        env.ledger("a-key", AL, "/Users/o/alpha", base=other)
        _, sha = env.plan("--from", other)
        r = env.mrun(sha, "--from", other)
        ck(r.rc == 0 and r.obj().get("status") == "applied")


def test_i1_c1k_resolved_from():
    with Env() as env:
        two_ledgers(env)
        r, sha = env.plan("--from", "../home/.local/state/claude-handoffs/projects")
        ck(env.plan_json()["from"] == env.projects)
        r = env.mrun(sha)
        ck(r.rc == 0 and r.obj().get("status") == "applied")
    with Env() as env:
        two_ledgers(env)
        os.symlink(env.state, os.path.join(env.t, "alias"))
        _, sha = env.plan()
        r = env.mrun(sha, "--from", os.path.join(env.t, "alias", "projects"))
        ck(r.rc == 0 and r.obj().get("status") == "applied")
