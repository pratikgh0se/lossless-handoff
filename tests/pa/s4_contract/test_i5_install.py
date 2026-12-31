import json
import os
import plistlib
import re
import shutil

from s4_helper import (Env, SAMPLE, LABEL, TS, NOW, EVENTS, INSTALL_REASON, ck, refused, canon, ordered, settings_025,
                       with_pa, added_entries, pa_md_text, pa_path, read_bytes, write_bytes, mode_of, sha_bytes,
                       tree_dump, pa_group, typed)


def prep(env, settings=None):
    """finished migrate run + settings fixture; returns the settings bytes"""
    b = env.settings_025_bytes() if settings is None else env.write_settings(settings)
    env.finished()
    return b


def install(env, *extra, binary=None, now=None):
    return env.run(["install", "--capture"] + list(extra), now=now, binary=binary)


def same_p(env, x):
    return os.path.realpath(x) == env.pa


def state_snap(env):
    return (read_bytes(env.settings) if os.path.lexists(env.settings) else None,
            tree_dump(env.claude), tree_dump(env.backups), os.path.exists(os.path.join(env.pa_home, "install.json")),
            env.row_dump(), os.path.exists(os.path.join(env.home, "Library")))


def test_i5_c5a_refusals():
    with Env() as env:
        settings = env.settings_025_bytes()
        env.other_files()
        env.ledger("r-key", SAMPLE, "/Users/o/r")
        env.bootstrap()
        usage = env.run(["install"])
        ck(usage.rc == 2 and usage.out.strip() == "")
        sw = env.run(["install", "--capture", "--switch"])
        ck(sw.rc == 1 and sw.obj() == {"status": "refused", "reason": "not_built"})
        # (1) wrong_stage: no plan, then a plan alone
        before = state_snap(env)
        for flags in ([], ["--dry-run"]):
            refused(install(env, *flags), "wrong_stage", extra=("doctor",))
        ck(state_snap(env) == before)
        _, sha = env.plan()
        before = state_snap(env)
        for flags in ([], ["--dry-run"]):
            refused(install(env, *flags), "wrong_stage", extra=("doctor",))
        ck(state_snap(env) == before)
        ck(env.mrun(sha).rc == 0)
        bad_dir = os.path.join(env.t, "my bin")
        os.makedirs(bad_dir)
        bad = os.path.join(bad_dir, "pa")
        shutil.copy2(env.pa, bad)
        os.chmod(bad, 0o755)
        cmd = os.path.join(env.claude, "commands", "pa.md")
        for flags in ([], ["--dry-run"]):
            # (2) bad_path
            before = state_snap(env)
            refused(install(env, *flags, binary=bad), "bad_path", extra=("doctor",))
            ck(state_snap(env) == before)
            # (3) command_exists
            write_bytes(cmd, b"mine\n")
            before = state_snap(env)
            refused(install(env, *flags), "command_exists", extra=("doctor",))
            ck(state_snap(env) == before and read_bytes(cmd) == b"mine\n")
            os.remove(cmd)
            os.rmdir(os.path.dirname(cmd))
            # (4) doctor_failed: old claude
            env.set_claude("2.1.0")
            before = state_snap(env)
            o = refused(install(env, *flags), "doctor_failed", extra=("doctor",))
            ck(o["doctor"]["ok"] is False)
            ck(state_snap(env) == before)
            env.set_claude("2.1.326")
            # (5) doctor_failed: 6 of 7 entries
            env.write_settings(with_pa(settings_025(), env.pa, skip=("pre-tool",)))
            before = state_snap(env)
            o = refused(install(env, *flags), "doctor_failed", extra=("doctor",))
            ck(o["doctor"]["ok"] is False)
            ck(state_snap(env) == before)
            env.write_settings(settings)
        ck(not os.path.exists(os.path.join(env.pa_home, "install.json")))


def test_i5_c5c_entries_and_files():
    with Env() as env:
        old_b = prep(env)
        old = json.loads(old_b)
        os.chmod(env.settings, 0o644)
        cfg = read_bytes(os.path.join(env.pa_home, "config.json"))
        r = install(env)
        ck(r.rc == 0)
        o = r.obj()
        ck(o["status"] == "applied" and o["mode"] == "capture" and o["dry_run"] is False)
        Pp = o["pa"]
        ck(same_p(env, Pp))
        new_b = read_bytes(env.settings)
        new_t = new_b.decode("utf-8")
        ck(ordered(new_t) == ordered(canon(with_pa(old, Pp))))
        ck(new_t == canon(json.loads(new_t)))
        new = json.loads(new_t)
        for ev, m, sub in EVENTS:
            ck(new["hooks"][ev][-1] == pa_group(Pp, m, sub))
            ck(list(new["hooks"][ev][-1]) == (["matcher", "hooks"] if m else ["hooks"]))
            ck(list(new["hooks"][ev][-1]["hooks"][0]) == ["type", "command", "timeout"])
        ck(o["added"] == added_entries(Pp))
        ck(list(new["hooks"])[-3:] == ["UserPromptSubmit", "PostToolUse", "PostToolUseFailure"])
        # C5-D: nothing else changes
        handlers = lambda s: [h["command"] for ev in s["hooks"].values() for g in ev for h in g["hooks"]]
        for c in handlers(old):
            ck(c in handlers(new))
        ck(not [c for c in handlers(new) if "nudge" in c])
        ck(new["statusLine"] == old["statusLine"] and new["permissions"] == old["permissions"]
           and new["model"] == old["model"] and new["note"] == old["note"])
        # C5-E: backup and record
        bk = os.path.join(env.backups, "settings-%s.json" % TS)
        ck(o["backup"] == bk and mode_of(bk) == 0o600 and read_bytes(bk) == old_b)
        ck(mode_of(env.settings) == 0o644)
        rec_p = os.path.join(env.pa_home, "install.json")
        ck(mode_of(rec_p) == 0o600)
        rec = json.load(open(rec_p))
        ck(rec["version"] == 1 and rec["mode"] == "capture" and same_p(env, rec["pa"]))
        ck(rec["installed_at"] == "2026-12-02T10:00:00.000Z" and rec["backup"] == bk)
        ck(os.path.realpath(rec["settings"]) == os.path.realpath(env.settings) and rec["settings_existed"] is True)
        ck(rec["settings_sha256_before"] == sha_bytes(old_b) and rec["settings_sha256_after"] == sha_bytes(new_b))
        ck(rec["added"] == o["added"] and rec["launchd"] == "skipped")
        ck(rec["created"] == {"hooks_key": False, "events": ["UserPromptSubmit", "PostToolUse", "PostToolUseFailure"]})
        cmd = os.path.join(env.claude, "commands", "pa.md")
        ck(os.path.realpath(rec["command_file"]) == os.path.realpath(cmd) and rec["command_sha256"] == sha_bytes(read_bytes(cmd)))
        ck(read_bytes(os.path.join(env.pa_home, "config.json")) == cfg)
        # C5-F: command file, doctor, log
        ck(read_bytes(cmd) == pa_md_text(Pp).encode() and mode_of(cmd) == 0o644)
        ck(os.path.realpath(o["command_file"]) == os.path.realpath(cmd))
        ck(o["doctor"]["ok"] is True and env.check(o["doctor"], "hooks")["state"] == "installed")
        _, d = env.doctor()
        ck(d["ok"] is True and env.check(d, "hooks")["state"] == "installed")
        il = [e for e in env.events() if e.get("ev") == "install"]
        ck(len(il) == 1 and il[0]["status"] == "applied" and il[0]["mode"] == "capture"
           and il[0]["dry_run"] is False and il[0]["added"] == 7)
        raw = open(os.path.join(env.pa_home, "logs", "events.jsonl"), encoding="utf-8").read()
        ck("<a&b>" not in raw and "postcompact-inject" not in raw)
        # C5-J: launchd
        l = o["launchd"]
        ck(l["label"] == LABEL and l["state"] == "skipped")
        ck(os.path.realpath(l["plist"]) == os.path.join(env.home, "Library", "LaunchAgents", LABEL + ".plist"))
        pl = plistlib.loads(l["plist_text"].encode("utf-8"))
        ck(pl["Label"] == LABEL and pl["ProgramArguments"] == [Pp, "nightly"])
        ck(pl["StartCalendarInterval"] == {"Hour": 3, "Minute": 30})
        ck(not os.path.exists(os.path.join(env.home, "Library")))
        env.no_stub_ran()


def test_i5_c5d_variants():
    # no statusLine key
    with Env() as env:
        s = settings_025()
        del s["statusLine"]
        prep(env, s)
        r = install(env)
        ck(r.rc == 0)
        ck("statusLine" not in json.load(open(env.settings)))
    # a nudge handler of 0.25 stays, once
    with Env() as env:
        s = settings_025()
        s["hooks"]["UserPromptSubmit"] = [{"hooks": [{"type": "command", "command": "python3 /h/handoff-nudge.py",
                                                       "timeout": 5}]}]
        prep(env, s)
        r = install(env)
        ck(r.rc == 0)
        new = json.load(open(env.settings))
        cmds = [h["command"] for ev in new["hooks"].values() for g in ev for h in g["hooks"]]
        ck(len([c for c in cmds if "handoff-nudge" in c]) == 1)
        ck(ordered(open(env.settings, encoding="utf-8").read()) == ordered(canon(with_pa(s, r.obj()["pa"]))))


def test_i5_c5g_start_states():
    with Env() as env:  # (1) no settings.json
        env.finished()
        r = install(env)
        ck(r.rc == 0)
        o = r.obj()
        ck(o["backup"] is None)
        want = canon(with_pa({}, o["pa"]))
        ck(read_bytes(env.settings).decode() == want)
        ck(list(json.load(open(env.settings))) == ["hooks"] and mode_of(env.settings) == 0o600)
        rec = json.load(open(os.path.join(env.pa_home, "install.json")))
        ck(rec["settings_existed"] is False and rec["created"]["hooks_key"] is True and rec["backup"] is None)
    with Env() as env:  # (2) {}
        env.finished()
        env.write_settings("{}\n")
        r = install(env)
        ck(r.rc == 0)
        o = r.obj()
        ck(read_bytes(env.settings).decode() == canon(with_pa({}, o["pa"])))
        ck(read_bytes(o["backup"]) == b"{}\n")
    with Env() as env:  # (3) link
        env.finished()
        target = os.path.join(env.t, "dot", "settings.json")
        write_bytes(target, canon(settings_025()).encode())
        os.symlink(target, env.settings)
        r = install(env)
        ck(r.rc == 0)
        ck(os.path.islink(env.settings))
        ck(ordered(open(target, encoding="utf-8").read()) == ordered(canon(with_pa(settings_025(), r.obj()["pa"]))))
    with Env() as env:  # (4) twice
        prep(env)
        ck(install(env).rc == 0)
        sb = read_bytes(env.settings)
        rec = read_bytes(os.path.join(env.pa_home, "install.json"))
        bk = tree_dump(env.backups)
        r = install(env)
        ck(r.rc == 0)
        o = r.obj()
        ck(o["added"] == [] and o["diff"] == "")
        ck(read_bytes(env.settings) == sb and read_bytes(os.path.join(env.pa_home, "install.json")) == rec
           and tree_dump(env.backups) == bk)


def test_i5_c5h_dry_run():
    with Env() as env:
        prep(env)
        before = state_snap(env)
        r = install(env, "--dry-run")
        ck(r.rc == 0)
        d = r.obj()
        ck(d["status"] == "dry_run" and d["dry_run"] is True and d["backup"] is None)
        ck(state_snap(env) == before)
        env.no_stub_ran()
        ck(not os.path.exists(os.path.join(env.home, "Library")))
        o = install(env).obj()
        ck(d["added"] == o["added"] and d["diff"] == o["diff"] and d["added"] != [])
        ck(d["launchd"]["state"] == "skipped" and d["launchd"]["plist_text"] == o["launchd"]["plist_text"])


def test_i5_c5i_diff():
    with Env() as env:
        prep(env)
        o = install(env).obj()
        lines = o["diff"].split("\n")
        ck(lines[0] == "--- settings.json" and lines[1] == "+++ settings.json (after)")
        body = lines[2:]
        plus = [l[1:] for l in body if l.startswith("+")]
        minus = [l[1:] for l in body if l.startswith("-")]
        for ev, m, sub in EVENTS:
            ck(any(("%s hook %s" % (o["pa"], sub)) in l for l in plus))
        ck(plus and all((m + ",") in plus for m in minus))
        ck(not [l for l in body if (l.startswith("+") or l.startswith("-")) and "statusLine" in l])


def test_i5_c5k_restart_list():
    with Env() as env:
        prep(env)
        proj = env.restart_fixture()
        # R-pa-138: the list holds interactive main chats only, so each main chat file gets typed words
        for slug, sid in (("-a", "s1"), ("-a", "s4"), ("-b", "s2"), ("-b", "s3")):
            p = os.path.join(proj, slug, sid + ".jsonl")
            mtime = os.stat(p).st_mtime
            write_bytes(p, (json.dumps(typed(sid, "restart me " + sid)) + "\n").encode())
            os.utime(p, (mtime, mtime))

        def check(o):
            for key, exp in (("restart_list", [("-a", "s4", 0), ("-a", "s1", 5), ("-b", "s2", 1380)]),
                             ("may still be open", [("-b", "s3", 1500)])):
                got = [dict(x, transcript=os.path.realpath(x["transcript"])) for x in o[key]]
                ck(got == [{"sid": sid, "transcript": os.path.join(proj, slug, sid + ".jsonl"), "project": "r",
                            "title": "restart me " + sid, "idle_minutes": idle, "reason": INSTALL_REASON}
                           for slug, sid, idle in exp])

        check(install(env, "--dry-run").obj())
        check(install(env).obj())
        env.no_stub_ran()
    with Env() as env:
        prep(env)
        ck(install(env, "--dry-run").obj()["restart_list"] == [])
        ck(install(env).obj()["restart_list"] == [])
