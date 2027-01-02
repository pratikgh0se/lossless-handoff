import os

from s4_helper import Env, SAMPLE, ck, tree_dump, read_bytes

A_LINES = ["- D1 [2026-11-01] [rule] rule one | why: r1",
           "- D2 [2026-11-01] [rule] rule two | why: r2",
           "- D3 [2026-11-02] SUPERSEDED by D2 [2026-11-03]: old thing | because: new thing",
           "- D4 [2026-11-03] [task] a task"]
B_LINES = ["- D1 [2026-11-01] [rule] only rule | why: r1",
           "- D2 [2026-11-01] [decision] a decision"]
D_LINES = ["- D1 [2026-11-01] [decision] only a decision | why: d1",
           "- D2 [2026-11-01] [task] only a task"]

P4_CASES = [["migrate", "review", "--proposals"], ["migrate", "fable-pass"],
            ["migrate", "fable-pass", "--confirm", "01JX"], ["migrate", "rollback"],
            ["migrate", "rollback", "--confirm", "01JX", "--purge"],
            ["uninstall", "--purge"], ["uninstall", "--remove-md"], ["uninstall", "--from-backup", "--purge"]]


def test_i3_c3a_status_before():
    with Env() as env:
        r = env.run(["migrate", "status"])
        ck(r.rc == 0)
        ck(r.obj() == {"import_done": False, "ledgers": [], "rules_total": 0, "rules_reviewed": 0,
                       "active_projects_unreviewed": [], "switch_ready": False})


def test_i3_c3b_status_after():
    with Env() as env:
        sha, o = env.finished([("a-key", A_LINES, "/Users/o/alpha"), ("b-key", B_LINES, "/Users/o/beta")])
        rows = env.row_dump()
        r = env.run(["migrate", "status"])
        ck(r.rc == 0)
        s = r.obj()
        ck(s["import_done"] is True and s["rules_total"] == 3 and s["rules_reviewed"] == 0)
        ck(s["active_projects_unreviewed"] == [] and s["switch_ready"] is False)
        ck(len(s["ledgers"]) == 2)
        for got, want in zip(s["ledgers"], o["ledgers"]):
            for k in ("key", "prefix", "status", "sha256", "lines", "imported", "unparsed", "duplicates"):
                ck(got[k] == want[k])
        ck(env.row_dump() == rows)


def _active_case(now_hook):
    env = Env()
    try:
        ra = env.make_repo(os.path.join(env.t, "repos", "alpha"))
        rb = env.make_repo(os.path.join(env.t, "repos", "beta"))
        sha, o = env.finished([("a-key", A_LINES, ra), ("b-key", D_LINES, rb)])
        prefix = {l["key"]: l["prefix"] for l in o["ledgers"]}
        for sid, root in (("s-a", ra), ("s-b", rb)):
            tp = env.transcript("-w", sid, [])
            env.hook_prompt(sid, root, tp, now=now_hook)
        r = env.run(["migrate", "status"])
        ck(r.rc == 0)
        return r.obj()["active_projects_unreviewed"], prefix
    finally:
        env.close()


def test_i3_c3c_active_project():
    lst, prefix = _active_case("2026-12-02T09:00:00Z")
    ck(lst == [prefix["a-key"]])
    lst, prefix = _active_case("2026-10-20T10:00:00Z")
    ck(lst == [])


def test_i3_c3d_not_built():
    with Env() as env:
        settings = env.settings_025_bytes()
        env.bootstrap()

        def sweep():
            rows = env.row_dump()
            b, m = tree_dump(env.backups), tree_dump(os.path.join(env.pa_home, "migrate"))
            for args in P4_CASES:
                r = env.run(args)
                ck(r.rc == 1)
                ck(r.obj() == {"status": "refused", "reason": "not_built"})
            for args in (["install", "--switch"], ["install", "--switch", "--confirm", "01JX"]):
                r = env.run(args)
                ck(r.rc == 1 and r.obj() == {"status": "refused", "reason": "wrong_stage"})
            r = env.run(["install", "--capture", "--switch"])
            ck(r.rc == 2 and r.out.strip() == "")
            ck(env.row_dump() == rows)
            ck(read_bytes(env.settings) == settings)
            ck(tree_dump(env.backups) == b and tree_dump(os.path.join(env.pa_home, "migrate")) == m)
            for db in os.listdir(env.stores):
                if db.endswith(".db"):
                    q = env.q(os.path.join(env.stores, db), "select name from sqlite_master where name='questions'")
                    if q:
                        ck(env.q(os.path.join(env.stores, db), "select * from questions") == [])

        sweep()
        env.finished()
        sweep()
