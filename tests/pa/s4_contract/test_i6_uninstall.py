import copy
import json
import os

from s4_helper import (Env, LABEL, UNINSTALL_REASON, ck, refused, canon, ordered, settings_025, with_pa,
                       pa_group, read_bytes, write_bytes, tree_dump, sha_bytes)

UNINSTALL_NOW = "2026-12-02T11:00:00Z"


def installed(env, content=None):
    """step 5 fixture, then Install; returns (settings bytes before, install output)"""
    before = env.settings_025_bytes() if content is None else env.write_settings(content)
    env.finished()
    r = env.run(["install", "--capture"])
    ck(r.rc == 0)
    return before, r.obj()


def uninstall(env, *flags, now=UNINSTALL_NOW):
    return env.run(["uninstall"] + list(flags), now=now)


def rec_path(env):
    return os.path.join(env.pa_home, "install.json")


def cmd_path(env):
    return os.path.join(env.claude, "commands", "pa.md")


def test_i6_c6a_plain():
    with Env() as env:
        before, inst = installed(env)
        r = uninstall(env)
        ck(r.rc == 0)
        o = r.obj()
        ck(o["status"] == "applied" and o["from_backup"] is False)
        ck(read_bytes(env.settings) == before)
        ck(o["removed"] == inst["added"] and len(o["removed"]) == 7 and o["missing"] == [])
        ck(not os.path.exists(cmd_path(env)) and not os.path.exists(rec_path(env)))
        ck(o["command_file"] == "removed")
        ck(o["launchd"]["label"] == LABEL and o["launchd"]["state"] == "skipped")
        _, d = env.doctor()
        ck(env.check(d, "hooks")["state"] == "not_installed")
        ul = [e for e in env.events() if e.get("ev") == "uninstall"]
        ck(len(ul) == 1 and ul[0]["status"] == "applied" and ul[0]["from_backup"] is False and ul[0]["removed"] == 7)
        env.no_stub_ran()
        ck(not os.path.exists(os.path.join(env.home, "Library")))


def test_i6_c6b_key_order_formats():
    with Env() as env:  # 4-space file, other root key order
        s = settings_025()
        s = {"statusLine": s["statusLine"], "note": s["note"], "model": s["model"], "hooks": s["hooks"],
             "permissions": s["permissions"]}
        text = json.dumps(s, indent=4) + "\n"
        installed(env, text)
        ck(uninstall(env).rc == 0)
        ck(ordered(read_bytes(env.settings).decode()) == ordered(text))
    with Env() as env:  # no settings.json before
        env.finished()
        ck(env.run(["install", "--capture"]).rc == 0)
        ck(uninstall(env).rc == 0)
        ck(os.path.exists(env.settings) and json.loads(read_bytes(env.settings).decode()) == {})
    with Env() as env:  # an empty event array stays
        text = canon({"hooks": {"PostToolUseFailure": []}})
        installed(env, text)
        ck(uninstall(env).rc == 0)
        ck(ordered(read_bytes(env.settings).decode()) == ordered(text))


def test_i6_c6c_store_stays():
    with Env() as env:
        installed(env)
        rows = env.row_dump()
        bk = tree_dump(env.backups)
        rj = read_bytes(os.path.join(env.pa_home, "migrate", "run.json"))
        ck(uninstall(env).rc == 0)
        ck(env.row_dump() == rows and tree_dump(env.backups) == bk)
        ck(read_bytes(os.path.join(env.pa_home, "migrate", "run.json")) == rj)
        r = env.run(["migrate", "status"])
        ck(r.rc == 0 and r.obj()["import_done"] is True)


def test_i6_c6d_later_changes_stay():
    with Env() as env:
        before, inst = installed(env)
        P = inst["pa"]
        s = json.loads(read_bytes(env.settings).decode())
        s["later"] = {"x": 1}
        extra = {"hooks": [{"type": "command", "command": "/usr/bin/true", "timeout": 5}]}
        s["hooks"]["PreToolUse"].append(extra)
        s["hooks"]["SessionEnd"] = [g for g in s["hooks"]["SessionEnd"] if "pa hook" not in json.dumps(g)]
        env.write_settings(s)
        write_bytes(cmd_path(env), b"changed by the owner\n")
        o = uninstall(env).obj()
        want = settings_025()
        want["later"] = {"x": 1}
        want["hooks"]["PreToolUse"].append(extra)
        ck(json.loads(read_bytes(env.settings).decode()) == want)
        ck(o["missing"] == [e for e in inst["added"] if e["event"] == "SessionEnd"])
        ck(o["removed"] == [e for e in inst["added"] if e["event"] != "SessionEnd"])
        ck(o["command_file"] == "kept" and read_bytes(cmd_path(env)) == b"changed by the owner\n")
        ck(not os.path.exists(rec_path(env)))


def test_i6_c6e_from_backup():
    with Env() as env:  # (1) the 0.25 fixture
        before, _ = installed(env)
        r = uninstall(env, "--from-backup")
        ck(r.rc == 0 and r.obj()["from_backup"] is True)
        ck(read_bytes(env.settings) == before)
        ck(not os.path.exists(cmd_path(env)) and not os.path.exists(rec_path(env)))
    with Env() as env:  # (1) the 4-space fixture
        s = settings_025()
        text = (json.dumps(s, indent=4) + "\n").encode()
        installed(env, text)
        ck(uninstall(env, "--from-backup").rc == 0)
        ck(read_bytes(env.settings) == text)
    with Env() as env:  # (2) changed settings
        installed(env)
        s = json.loads(read_bytes(env.settings).decode())
        s["later"] = 1
        env.write_settings(s)
        sb, cb, rb = read_bytes(env.settings), read_bytes(cmd_path(env)), read_bytes(rec_path(env))
        r = uninstall(env, "--from-backup")
        o = refused(r, "settings_changed", extra=("diff",))
        ck(isinstance(o["diff"], str) and [l for l in o["diff"].split("\n") if l.startswith("+") and "later" in l])
        ck(read_bytes(env.settings) == sb and read_bytes(cmd_path(env)) == cb and read_bytes(rec_path(env)) == rb)
        ck(uninstall(env).rc == 0)
    with Env() as env:  # (3) no settings.json before the install
        env.finished()
        ck(env.run(["install", "--capture"]).rc == 0)
        refused(uninstall(env, "--from-backup"), "no_backup")
    with Env() as env:  # (4) backup file deleted
        _, inst = installed(env)
        os.remove(inst["backup"])
        refused(uninstall(env, "--from-backup"), "no_backup")


def test_i6_c6f_not_installed_round_trip():
    with Env() as env:
        sb = env.settings_025_bytes()
        env.bootstrap()
        for flags in ([], ["--from-backup"]):
            refused(uninstall(env, *flags), "not_installed")
        ck(read_bytes(env.settings) == sb)
    with Env() as env:
        before, inst = installed(env)
        ck(uninstall(env).rc == 0)
        refused(uninstall(env), "not_installed")
        first = inst["backup"]
        r = env.run(["install", "--capture"])
        ck(r.rc == 0)
        o = r.obj()
        ck(o["backup"] == os.path.join(env.backups, "settings-20261202T100000Z-2.json"))
        ck(read_bytes(first) == before)
        new = json.loads(read_bytes(env.settings).decode())
        for ev in new["hooks"]:
            ck(len([g for g in new["hooks"][ev] if "pa hook" in json.dumps(g)]) <= 1)
        ck(sum(1 for ev in new["hooks"] for g in new["hooks"][ev] if "pa hook" in json.dumps(g)) == 7)


def test_i6_c6g_restart_list():
    with Env() as env:
        installed(env)
        env.restart_fixture()
        o = uninstall(env, now="2026-12-02T10:30:00Z").obj()
        env.check_restart(o["restart_list"], [("-a", "s4", 20), ("-a", "s1", 35), ("-b", "s2", 1410)],
                          UNINSTALL_REASON)
        env.no_stub_ran()
        ck(not os.path.exists(os.path.join(env.home, "Library")))
