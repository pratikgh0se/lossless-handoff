import copy
import json
import os
import shutil
import sqlite3

from s4_helper import (Env, CHECK_NAMES, SAMPLE, ck, with_pa, settings_025, pa_path, tree_dump, read_bytes,
                       write_bytes, mode_of, typed, pa_group)


def fresh():
    env = Env()
    env.bootstrap()
    return env


def statuses(d):
    return [(c["name"], c["status"]) for c in d["checks"]]


def test_i4_c4a_shape():
    with Env() as env:
        env.bootstrap()
        r, d = env.doctor()
        ck(r.rc == 0 and d["ok"] is True)
        ck([c["name"] for c in d["checks"]] == CHECK_NAMES)
        for c in d["checks"]:
            ck(isinstance(c["detail"], str))
            # R-pa-143: no embed server answers, and the stub runs no settings hook
            ck(c["status"] == {"ollama": "warn", "pane": "not available", "distiller_flags": "warn"}.get(c["name"], "ok"))
        ck(env.check(d, "binary")["detail"] != "")
        ck(env.check(d, "hooks")["state"] == "not_installed")
        r2 = env.run(["doctor"])
        ck(r2.rc == 0)
        lines = r2.out.splitlines()
        ck(len(lines) == 13 and lines[-1] == "doctor: ok")
        for line, c in zip(lines, d["checks"]):
            ck(line.startswith("%s: %s" % (c["name"], c["status"])))
        dl = [e for e in env.events() if e.get("ev") == "doctor"]
        ck(len(dl) == 2 and all(e["ok"] is True and e["failed"] == [] for e in dl))


def test_i4_c4b_claude():
    with Env() as env:
        env.bootstrap()
        _, base = env.doctor()
        for v in ("2.1.326", "2.1.327", "2.2.0", "2.10.0", "3.0.0", "10.0.0"):
            env.set_claude(v)
            r, d = env.doctor()
            c = env.check(d, "claude")
            ck(r.rc == 0 and d["ok"] is True and c["status"] == "ok" and c["version"] == v)
        for v in ("2.1.325", "2.0.999", "1.9.999"):
            env.set_claude(v)
            r, d = env.doctor()
            c = env.check(d, "claude")
            ck(r.rc == 1 and d["ok"] is False and c["status"] == "fail" and c["detail"] == "too_old")
            ck(c["version"] is None)
        env.set_claude("2.1.325")
        r = env.run(["doctor"])
        ck(r.rc == 1 and r.out.splitlines()[-1] == "doctor: fail")
        bad = {"not_found": None,
               "unreadable": ['echo "2.1.326 (Claude Code)"\nexit 3\n', 'echo hello\n', 'exec sleep 20\n']}
        env.set_claude("2.1.326")
        r, d = env.doctor(extra={"PA_CLAUDE_BIN": os.path.join(env.t, "none", "claude")})
        c = env.check(d, "claude")
        ck(r.rc == 1 and c["status"] == "fail" and c["detail"] == "not_found" and c["version"] is None)
        others = [x for x in statuses(d) if x[0] != "claude"]
        ck(others == [x for x in statuses(base) if x[0] != "claude"])
        for body in bad["unreadable"]:
            env.set_claude(body=body)
            # a hung program also holds the 2 flag probes of R-pa-143, 15 s each
            r, d = env.doctor(extra={"PA_DOCTOR_TIMEOUT_S": "1"})
            c = env.check(d, "claude")
            ck(r.rc == 1 and c["status"] == "fail" and c["detail"] == "unreadable" and c["version"] is None)
            ck([x for x in statuses(d) if x[0] != "claude"] == others)


def test_i4_c4c_stores():
    with Env() as env:
        env.bootstrap()
        pid, path = env.seed_project("/Users/o/alpha", "AL")
        r, d = env.doctor()
        c = env.check(d, "stores")
        ck(r.rc == 0 and c["status"] == "ok" and c["files"] == 2)
        uv = env.q(env.common(), "pragma user_version")[0]["user_version"]
        con = sqlite3.connect(path)
        con.execute("PRAGMA user_version=%d" % (uv + 1))
        con.commit()
        con.close()
        r, d = env.doctor()
        c = env.check(d, "stores")
        ck(r.rc == 1 and c["status"] == "fail" and c["detail"] == "schema_version")
        con = sqlite3.connect(path)
        con.execute("PRAGMA user_version=%d" % uv)
        con.commit()
        con.close()
        os.chmod(path, 0o644)
        r, d = env.doctor()
        ck(r.rc == 0 and env.check(d, "stores")["status"] == "ok")
        ck(mode_of(path) == 0o600)


def _hooks(env, settings, rc, state, detail=None):
    if isinstance(settings, (str, bytes)):
        env.write_settings(settings)
    else:
        env.write_settings(settings)
    r, d = env.doctor()
    c = env.check(d, "hooks")
    ck(r.rc == rc)
    ck(c["state"] == state and c["status"] == ("ok" if rc == 0 else "fail"))
    if detail:
        ck(c["detail"] == detail)
    ck(d["ok"] is (rc == 0))


def test_i4_c4d_hooks():
    with Env() as env:
        env.bootstrap()
        P = pa_path()
        base = settings_025()
        _hooks(env, base, 0, "not_installed")
        _hooks(env, with_pa(base, P), 0, "installed")
        _hooks(env, with_pa({}, P), 0, "installed")
        # (1) PreToolUse pa group left out
        _hooks(env, with_pa(base, P, skip=("pre-tool",)), 1, "mismatch")
        # (2) one timeout 5
        s = with_pa(base, P)
        s["hooks"]["SessionStart"][-1]["hooks"][0]["timeout"] = 5
        _hooks(env, s, 1, "mismatch")
        # (3) PostToolUse matcher Bash
        s = with_pa(base, P)
        s["hooks"]["PostToolUse"][-1]["matcher"] = "Bash"
        _hooks(env, s, 1, "mismatch")
        # (4) SessionEnd pa group twice
        s = with_pa(base, P)
        s["hooks"]["SessionEnd"].append(copy.deepcopy(s["hooks"]["SessionEnd"][-1]))
        _hooks(env, s, 1, "mismatch")
        # (5) the prompt handler inside the 0.25 SessionStart group
        s = with_pa(base, P)
        h = s["hooks"].pop("UserPromptSubmit")[0]["hooks"][0]
        s["hooks"]["SessionStart"][0]["hooks"].append(h)
        _hooks(env, s, 1, "mismatch")
        # (6) P does not exist
        _hooks(env, with_pa(base, os.path.join(env.t, "nowhere", "pa")), 1, "mismatch")
        # (7) one more group with an unknown event word
        s = with_pa(base, P)
        s["hooks"]["Stop"] = [pa_group(P, None, "stop")]
        _hooks(env, s, 1, "mismatch")
        # (8) one entry with a copy of the binary
        copy_dir = os.path.join(env.t, "bin2")
        os.makedirs(copy_dir)
        P2 = os.path.join(copy_dir, "pa")
        shutil.copy2(P, P2)
        os.chmod(P2, 0o755)
        s = with_pa(base, P)
        s["hooks"]["PreToolUse"][-1]["hooks"][0]["command"] = "%s hook pre-tool" % P2
        _hooks(env, s, 1, "mismatch")
        # (9) (10) not a JSON object
        _hooks(env, b"[1,2]", 1, "mismatch", "settings_unreadable")
        _hooks(env, b"not json", 1, "mismatch", "settings_unreadable")


def _spool(env, n):
    sp = os.path.join(env.pa_home, "spool")
    for i in range(n):
        write_bytes(os.path.join(sp, "01JX%022d.json" % i), b"[]", 0o600)
    return sp


def test_i4_c4e_spool():
    with Env() as env:
        env.bootstrap()
        sp = _spool(env, 200)
        r, d = env.doctor()
        c = env.check(d, "spool")
        ck(r.rc == 0 and c["status"] == "ok" and c["count"] == 200)
        write_bytes(os.path.join(sp, "01JX%022d.json" % 200), b"[]", 0o600)
        before = {f: read_bytes(os.path.join(sp, f)) for f in os.listdir(sp) if f.endswith(".json")}
        r, d = env.doctor()
        c = env.check(d, "spool")
        ck(r.rc == 1 and c["status"] == "fail" and c["count"] == 201)
        after = {f: read_bytes(os.path.join(sp, f)) for f in os.listdir(sp) if f.endswith(".json")}
        ck(after == before and len(after) == 201)
    with Env() as env:
        env.bootstrap()
        for i in range(3):
            write_bytes(os.path.join(env.pa_home, "spool", "bad", "01JX%022d.json" % i), b"[]", 0o600)
        r, d = env.doctor()
        c = env.check(d, "spool")
        ck(r.rc == 0 and c["status"] == "ok" and c["count"] == 0 and c["bad"] == 3)


def test_i4_c4f_log_counts():
    with Env() as env:
        env.bootstrap()
        for ts, why in (("2026-12-01T10:00:00.000Z", "scratch"), ("2026-12-01T10:00:00.000Z", "scratch"),
                        ("2026-11-26T11:00:00.000Z", "no_origin"), ("2026-11-20T10:00:00.000Z", "missing")):
            env.append_log({"ts": ts, "v": 1, "ev": "owner_input_skipped", "entrypoint": "cli", "why": why})
        for i in range(3):
            env.append_log({"ts": "2026-12-02T09:00:00.000Z", "v": 1, "ev": "level_duplicate", "ids": ["A-D1"]})
        r, d = env.doctor()
        a, b = env.check(d, "owner_input_skipped"), env.check(d, "level_duplicate")
        ck(r.rc == 0 and a["status"] == "ok" and b["status"] == "ok")
        ck(a["counts"] == {"not_interactive": 0, "scratch": 2, "missing": 0, "no_origin": 1})
        ck(b["count"] == 3)


def _origin_case(recs, session=True):
    with Env() as env:
        env.bootstrap()
        if session:
            tp = env.transcript("-w", "s-1", recs)
            env.hook_prompt("s-1", env.work, tp, now="2026-12-02T09:00:00Z")
        r, d = env.doctor()
        return r.rc, env.check(d, "origin")


def test_i4_c4g_origin():
    rc, c = _origin_case([typed("s-1", "hello there", True, "p1")])
    ck(rc == 0 and c["status"] == "ok" and c["typed"] >= 1 and c["human"] >= 1)
    rc, c = _origin_case([typed("s-1", "hello there", False, "p1"), typed("s-1", "second one", False, "p2")])
    ck(rc == 1 and c["status"] == "fail" and c["detail"] == "no_origin" and c["human"] == 0)
    rc, c = _origin_case([typed("s-1", "hello there", True, "p1"), typed("s-1", "second one", False, "p2")])
    ck(rc == 0 and c["status"] == "ok")
    rc, c = _origin_case([], session=False)
    ck(rc == 0 and c["status"] == "ok" and c["typed"] == 0)


def test_i4_c4h_read_only():
    with Env() as env:
        env.bootstrap()
        P = pa_path()
        rows = env.row_dump()
        claude0 = tree_dump(env.claude)
        r, d = env.doctor()
        ck(r.rc == 0)
        ck(env.row_dump() == rows and tree_dump(env.claude) == claude0)
        s = with_pa(settings_025(), P)
        s["hooks"]["SessionStart"][-1]["hooks"][0]["timeout"] = 5
        sb = env.write_settings(s)
        claude1 = tree_dump(env.claude)
        r, d = env.doctor()
        ck(r.rc == 1)
        ck(read_bytes(env.settings) == sb and env.row_dump() == rows and tree_dump(env.claude) == claude1)
        os.remove(env.settings)
        sp = _spool(env, 201)
        files = tree_dump(sp)
        r, d = env.doctor()
        ck(r.rc == 1)
        ck(tree_dump(sp) == files and env.row_dump() == rows)
        ck(os.listdir(env.home) == [])
        env.no_stub_ran()
