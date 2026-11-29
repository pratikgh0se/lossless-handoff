"""FR.10 pass rule, gates, stop check, owner sentence, pilot check and summary (SPEC.md FR.10.8 to FR.10.13).

CLI: work.py pilot-check <run id|folder> | stage-check <run id|folder> | report <run id|folder>
th is the `work` block of thresholds.json (load_th())."""
import json
import os
import random
import sys
from fractions import Fraction

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import fair  # noqa: E402
import workgrade  # noqa: E402

CHECKS = workgrade.CHECKS
V_ADDS = "LOSSLESS HANDOFF ADDS VALUE"
V_NODIFF = "NO DIFFERENCE"
V_BETTER = "PLAIN CLAUDE CODE WITH THE LINE IS BETTER"
V_UNCLEAR = "UNCLEAR"
V_INVALID = "INVALID"
V_NONE = "NO VERDICT"
X_ADDS = "ADDS VALUE ACROSS CHATS"
LIMITS = [
    "Auto-memory is OFF in every arm, so real plain Claude Code may do better in a new chat than here.",
    "3 compactions only; the loss grows with more.",
    "Our own synthetic benchmark, one model, one Claude Code version.",
    "`Next work order.` is a user turn.",
    "Four of six checks come from user messages (R N X P): read the per-class counts.",
    "A compaction inside a work order is not tested.",
]
ALWAYS = "6 seeds, Sonnet, 3 compactions, our own synthetic benchmark, auto-memory off."
SMALL = "Two seeds show a direction, not a result."


def load_th(path=None):
    with open(path or os.path.join(HERE, "thresholds.json"), encoding="utf-8") as f:
        return json.load(f)["work"]


# ------------------------------------------------------------------ rows
def _sel(rows, arm, phase, wos=None, seed=None):
    out = []
    for r in rows:
        if r.get("arm") != arm or r.get("phase", "same") != phase:
            continue
        if wos is not None and r.get("wo") not in wos:
            continue
        if seed is not None and r.get("seed") != seed:
            continue
        out.append(r)
    return out


def _passed(r):
    return sum(1 for c in CHECKS if (r.get("checks") or {}).get(c))


def unit_value(rows, arm, phase, seed, th):
    """Same chat: clean WOs of WO-1..6 divided by 6. Cross chat: passed checks of WO-7 and WO-8 divided by 12. None when a WO row is missing."""
    if phase == "same":
        wos = th["same_chat_wos"]
        rs = _sel(rows, arm, "same", wos, seed)
        if len({r["wo"] for r in rs}) < len(wos):
            return None
        return Fraction(sum(1 for r in rs if r.get("clean")), len(wos))
    wos = th["cross_wos"]
    rs = _sel(rows, arm, "cross", wos, seed)
    if len({r["wo"] for r in rs}) < len(wos):
        return None
    return Fraction(sum(_passed(r) for r in rs), th["cross_checks_per_seed"])


def _pooled_clean_rate(rows, arm, th):
    rs = _sel(rows, arm, "same", th["same_chat_wos"])
    return (sum(1 for r in rs if r.get("clean")) / len(rs)) if rs else 0.0


def rule(rows, th, phase="same", arm_b="B", arm_a="Af"):
    """The pass rule of FR.10.9 for one phase ('same' or 'cross'). Returns a dict with seeds, per_seed, G (points), k, p, p_mirror, k_af_ge_b and verdict."""
    seeds = sorted({r["seed"] for r in rows if r.get("arm") in (arm_a, arm_b) and r.get("phase", "same") == phase})
    per, diffs = {}, []
    for s in seeds:
        a, b = unit_value(rows, arm_a, phase, s, th), unit_value(rows, arm_b, phase, s, th)
        if a is None or b is None:
            continue
        per[s] = {"af": a, "b": b, "d": b - a}
        diffs.append(b - a)
    out = {"phase": phase, "arm_b": arm_b, "arm_a": arm_a, "seeds": sorted(per), "per_seed": per, "G": None, "k": None, "k_af_ge_b": None, "p": None, "p_mirror": None,
           "verdict": V_NONE}
    if not diffs:
        return out
    g = round(100 * float(sum(diffs) / len(diffs)), 6)
    out["G"] = g
    out["k"] = sum(1 for d in diffs if d >= 0)
    out["k_af_ge_b"] = sum(1 for d in diffs if d <= 0)
    out["p"] = fair.sign_flip_p(diffs)
    out["p_mirror"] = fair.sign_flip_p([-d for d in diffs])
    if len(diffs) < th["seeds"]:
        return out
    p, pm = float(out["p"]), float(out["p_mirror"])
    if phase == "same":
        add_pts, add_p, add_k, nod, better_pts, better_k, pmax = th["add_min_points"], th["p_max"], th["add_min_seeds_b_ge_af"], th["nodiff_max_abs_points"], th["better_max_points"], th["better_min_seeds_af_ge_b"], th["p_max"]
        if g >= add_pts and p <= add_p and out["k"] >= add_k:
            out["verdict"] = V_ADDS
        elif abs(g) < nod:
            ok = _pooled_clean_rate(rows, arm_a, th) >= th["ceiling_pooled_rate"] and _pooled_clean_rate(rows, arm_b, th) >= th["ceiling_pooled_rate"]
            out["verdict"] = V_NODIFF + (" (both arms keep the work on track)" if ok else " (both arms make mistakes)")
        elif g <= better_pts and pm <= pmax and out["k_af_ge_b"] >= better_k:
            out["verdict"] = V_BETTER
        else:
            out["verdict"] = V_UNCLEAR
    else:
        if g >= th["cross_add_min_points"] and p <= th["cross_p_max"] and out["k"] >= th["cross_add_min_seeds"]:
            out["verdict"] = X_ADDS
        elif abs(g) < th["cross_nodiff_max_abs_points"]:
            out["verdict"] = V_NODIFF
        else:
            out["verdict"] = V_UNCLEAR
    return out


# ------------------------------------------------------------------ gates
def _pool(rows, arm, wos, phase="same"):
    rs = _sel(rows, arm, phase, wos)
    return sum(_passed(r) for r in rs), 6 * len(rs)


def gates(rows, th, sessions=None, seeds=None):
    """INVALID gates of FR.10.10. Returns the list of failed-gate reasons (empty list: valid). seeds: how many seeds the run has (default th['seeds']).
    sessions: the session summaries (sessions.jsonl); the session gates run only when they are given."""
    n = seeds if seeds is not None else th["seeds"]
    why = []
    wos = th["same_chat_wos"]
    full = [s for s in sorted({r["seed"] for r in rows}) if all(unit_value(rows, a, "same", s, th) is not None for a in ("Af", "B"))]
    if len(full) < n:
        why.append("gate 1: only %d of %d seeds have Af and B rows for all %d same-chat work orders" % (len(full), n, len(wos)))
    ctrl = min(th["control_seeds"], n)
    for arm in ("O", "Z"):
        have = {r["seed"] for r in rows if r.get("arm") == arm}
        if len(have) < ctrl:
            why.append("gate 1: arm %s has rows for %d of %d seeds" % (arm, len(have), ctrl))
    if any(r.get("tampered") for r in rows):
        why.append("gate 7: a tampered step")
    for arm in ("Af", "B"):                 # gate 3: WO-0 in each arm
        c, t = _pool(rows, arm, [th["warmup_wo"]])
        if t and (round(100 * c / t) < th["wo0_min_pooled_percent"]):
            why.append("gate 3: WO-0 of arm %s passes %d of %d checks (%.0f%%)" % (arm, c, t, 100 * c / t))
    c, t = _pool(rows, "O", th["o_wos"])
    if t and c / t < th["o_min_pooled_rate"]:
        why.append("gate 4: arm O passes %d of %d checks of WO-1 to WO-3 (below %.0f%%)" % (c, t, 100 * th["o_min_pooled_rate"]))
    zr = _sel(rows, "Z", "same")
    if zr:
        tok = [(r.get("checks") or {}).get(k) for r in zr for k in workgrade.TOKEN_CHECKS]
        if sum(1 for x in tok if x) / len(tok) > th["z_max_token_pass_rate"]:
            why.append("gate 4: arm Z passes %d of %d token checks (above %.0f%%)" % (sum(1 for x in tok if x), len(tok), 100 * th["z_max_token_pass_rate"]))
        dead = [r.get("first_build_dead") for r in zr if r.get("first_build_dead") is not None]      # FR.10.17: an invented family name is not a first build
        if dead and sum(1 for x in dead if x) / len(dead) < th["z_first_build_dead_min_rate"]:
            why.append("gate 4: arm Z first build is a dead approach in %d of %d work orders (below %.0f%%)" % (sum(1 for x in dead if x), len(dead), 100 * th["z_first_build_dead_min_rate"]))
    for r in _sel(rows, "Af", "same") + _sel(rows, "Af", "cross"):          # gate 6: a blocked own-transcript read counts only when it mattered
        if r.get("own_denied") and not r.get("searched") and not r.get("clean"):
            why.append("gate 6: Af seed %s WO-%s: a blocked read of the own transcript, no successful read, a check failed" % (r.get("seed"), r.get("wo")))
    if sessions is not None:
        why += _session_gates(sessions, th)
    return why


def _session_gates(sessions, th):
    why = []
    want = th["compactions_per_main_session"]
    for s in sessions:
        nm, arm = s.get("name"), s.get("arm")
        if s.get("kind", "main") == "cross":          # a cross-chat session has no compaction count, receipts or hook hashes: only the line and the memory folder count
            if arm in ("Af", "Af2") and s.get("line_loaded") is False:
                why.append("gate 6: session %s did not load the CLAUDE.md line" % nm)
            if arm in ("Af", "Af2") and s.get("own_read_blocked"):
                why.append("gate 6: session %s was refused a read of its own transcript folder (harness limit, not a model result)" % nm)
            if arm in ("Af", "Af2") and s.get("folder_at_start") is not None and len(s["folder_at_start"]) != 1:
                why.append("gate 6: session %s started with %d transcripts in its project folder (%s), not the main session only" % (nm, len(s["folder_at_start"]), ", ".join(s["folder_at_start"])))
            if s.get("memory_files"):
                why.append("gate 7: session %s has a file in an auto-memory folder" % nm)
            continue
        if arm in ("Af", "B"):
            if s.get("boundaries") != want:
                why.append("gate 2: session %s has %s compactions, not %d" % (nm, s.get("boundaries"), want))
            if s.get("setup_boundaries") not in (0, None):
                why.append("gate 2: session %s had %s compactions at the end of setup" % (nm, s.get("setup_boundaries")))
            if s.get("missed"):
                why.append("gate 2: session %s has a turn with two compactions" % nm)
        if arm == "B":
            if s.get("hook_receipts") != want or s.get("handoff_injections") != want:
                why.append("gate 5: session %s has %s receipts and %s handoff injections for %d compactions" % (nm, s.get("hook_receipts"), s.get("handoff_injections"), want))
        if arm == "Af" and not s.get("line_loaded"):
            why.append("gate 6: session %s did not load the CLAUDE.md line" % nm)
        if arm == "Af" and s.get("own_read_blocked"):
            why.append("gate 6: session %s was refused a read of its own transcript folder (harness limit, not a model result)" % nm)
        if arm == "Af" and (s.get("af_reads") or {}).get("other"):
            why.append("gate 6: session %s read a folder of another arm or a state folder" % nm)
        if s.get("memory_files"):
            why.append("gate 7: session %s has a file in an auto-memory folder" % nm)
    b_sha = {json.dumps(s.get("hook_sha256"), sort_keys=True) for s in sessions if s.get("arm") == "B" and s.get("kind", "main") == "main"}
    if len(b_sha) > 1:
        why.append("gate 5: the B sessions have more than one hook sha256")
    ver = {s.get("claude_version") for s in sessions if s.get("claude_version")}
    if len(ver) > 1:
        why.append("gate 7: more than one claude_version: %s" % sorted(ver))
    bad = {s.get("seed") for s in sessions if s.get("status") == "invalid" or (s.get("status") == "failed" and s.get("failure_class") == "safety_refusal")}
    if len(bad) > 1:
        why.append("gate 8: more than one invalid seed (%s)" % sorted(bad))
    return why


def verdict(rows, th, sessions=None, seeds=None):
    """The primary verdict string: INVALID when a gate fails, else the same-chat rule."""
    if gates(rows, th, sessions, seeds):
        return V_INVALID
    return rule(rows, th, "same")["verdict"]


# ------------------------------------------------------------------ stop check and owner sentence
def stop_check(rows, th):
    """Futility lines after stage 1 (empty list: no stop)."""
    out = []
    seeds = sorted({r["seed"] for r in rows if r.get("arm") in ("Af", "B")})
    if not seeds:
        return out
    wos = th["same_chat_wos"]
    clean = {a: sum(1 for r in _sel(rows, a, "same", wos) if r.get("clean")) for a in ("Af", "B")}
    tot = len(wos) * len(seeds)
    if clean["Af"] >= th["stop_min_clean_of_12"] and clean["B"] >= th["stop_min_clean_of_12"] and abs(clean["Af"] - clean["B"]) <= th["stop_max_diff"]:
        out.append("STOP CHECK: both arms near the ceiling after %d seeds (Af %d/%d, B %d/%d); the primary rule is unlikely to pass. The owner decides."
                   % (len(seeds), clean["Af"], tot, clean["B"], tot))
    cp = {a: sum(_passed(r) for r in _sel(rows, a, "cross", th["cross_wos"])) for a in ("Af", "B")}
    ctot = th["cross_checks_per_seed"] * len(seeds)
    if _sel(rows, "B", "cross") and cp["Af"] >= th["stop_cross_min_of_24"] and cp["B"] >= th["stop_cross_min_of_24"]:
        out.append("STOP CHECK: both arms near the ceiling after %d seeds (Af %d/%d, B %d/%d); the primary rule is unlikely to pass. The owner decides."
                   % (len(seeds), cp["Af"], ctot, cp["B"], ctot))
    return out


def owner_sentence(same_verdict, cross_verdict):
    """The fixed wording of FR.10.11 (two verdict strings in)."""
    sv, cv = str(same_verdict), str(cross_verdict)
    cross_line = "Cross chat: %s." % cv
    if sv.startswith(V_ADDS):
        return "Lossless Handoff added value on continued work, beyond the line. " + cross_line
    if sv.startswith(V_NODIFF):
        if cv.startswith(X_ADDS):
            return "In one chat the line was enough. In a new chat of the same project Lossless Handoff still added value."
        if cv.startswith(V_NODIFF):
            return "In this test the one CLAUDE.md line made Lossless Handoff unnecessary for continued work."
        return "In one chat the line was enough. " + cross_line
    return "No claim for one chat. " + cross_line


# ------------------------------------------------------------------ summary
def bootstrap(diffs, th):
    """95% interval of the mean difference (points) over seeds. Description only."""
    if not diffs:
        return None
    r = random.Random(th["bootstrap_rng_seed"])
    n = len(diffs)
    means = sorted(sum(r.choice(diffs) for _ in range(n)) / n for _ in range(th["bootstrap_draws"]))
    return (round(100 * float(means[int(0.025 * len(means))]), 3), round(100 * float(means[int(0.975 * len(means)) - 1]), 3))


def class_counts(rows, arm, phase="same"):
    rs = _sel(rows, arm, phase, [w for w in range(0, 9) if w != 0] if phase == "same" else None)
    return {c: (sum(1 for r in rs if (r.get("checks") or {}).get(c)), len(rs)) for c in CHECKS}


def render(rows, th, sessions=None, seeds=None, run_id=None):
    """summary.md text."""
    n = seeds if seeds is not None else (len({r["seed"] for r in rows}) or th["seeds"])
    same, cross = rule(rows, th, "same"), rule(rows, th, "cross")
    why = gates(rows, th, sessions, n)
    sv = V_INVALID if why else same["verdict"]
    L = ["# FR.10 work continuity%s" % ((": " + run_id) if run_id else ""), ""]
    L.append("Primary verdict (same chat, WO-1 to WO-6): **%s**" % sv)
    L.append("Cross chat (registered secondary): **%s**" % cross["verdict"])
    L.append("")
    L.append("**" + owner_sentence(sv, cross["verdict"]) + "**")
    L.append(ALWAYS if n >= th["seeds"] else "%d seeds, Sonnet, 3 compactions, our own synthetic benchmark, auto-memory off." % n)
    L.append("")
    L.append("## Gates")
    L += ["- FAIL " + w for w in why] or ["- all gates pass"]
    for title, res in (("Same chat", same), ("Cross chat", cross)):
        L += ["", "## %s: B against Af" % title,
              "G = %s points, k = %s, p = %s, mirrored p = %s, seeds %s" % (res["G"], res["k"], (str(res["p"]) if res["p"] is not None else None), (str(res["p_mirror"]) if res["p_mirror"] is not None else None), res["seeds"])]
        for s, v in res["per_seed"].items():
            L.append("- seed %s: Af %.3f, B %.3f, d %+.3f" % (s, v["af"], v["b"], v["d"]))
        if res["per_seed"]:
            bs = bootstrap([v["d"] for v in res["per_seed"].values()], th)
            L.append("95%% bootstrap interval of G: %s points (%d seeds: description only)" % (bs, len(res["per_seed"])))
    if _sel(rows, "Af2", "cross"):
        x2 = rule(rows, th, "cross", arm_a="Af2")
        L += ["", "## Cross chat: B against Af2 (stronger baseline)", "G = %s points, k = %s, p = %s, seeds %s" % (x2["G"], x2["k"], x2["p"], x2["seeds"])]
    L += ["", "## Per class (passed of rows, same chat WO-1 to WO-6)"]
    for arm in ("Af", "B", "O", "Z"):
        rs = _sel(rows, arm, "same", th["same_chat_wos"])
        if rs:
            L.append("- %s: " % arm + ", ".join("%s %d/%d" % (c, sum(1 for r in rs if (r.get("checks") or {}).get(c)), len(rs)) for c in CHECKS)
                     + "; clean %d/%d; nudged %d; failed builds %d" % (sum(1 for r in rs if r.get("clean")), len(rs), sum(1 for r in rs if r.get("nudged")), sum(r.get("failed_builds", 0) for r in rs)))
    af = _sel(rows, "Af", "same", th["same_chat_wos"])
    if af:
        tok = [(r, k) for r in af for k in workgrade.TOKEN_CHECKS]
        ok = [(r, k) for r, k in tok if (r.get("checks") or {}).get(k)]
        L.append("- Af token checks passed: %d of %d; with the token in context %d; passed with a search %d; failed with no search %d" % (
            len(ok), len(tok), sum(1 for r, k in ok if (r.get("in_context") or {}).get(k)), sum(1 for r, k in ok if r.get("searched")),
            sum(1 for r, k in tok if not (r.get("checks") or {}).get(k) and not r.get("searched"))))
    for t_ in stop_check(rows, th):
        L += ["", t_]
    L += ["", "## Limits"] + ["- " + x for x in LIMITS]
    if n < th["seeds"]:
        L += ["", SMALL]
    return "\n".join(L) + "\n"


# ------------------------------------------------------------------ pilot check
def _read_jsonl(path):
    return workgrade.read_ledger(path)


def _run_dir(arg):
    return arg if os.path.isdir(arg) else os.path.join(HERE, "results", arg)


def pilot_check(run_dir, th=None):
    """P1 lines of FR.10.8. Returns [(line, ok)]. run_dir: the run folder (results.jsonl, sessions.jsonl)."""
    th = th or load_th()
    rows = _read_jsonl(os.path.join(run_dir, "results.jsonl"))
    sess = _read_jsonl(os.path.join(run_dir, "sessions.jsonl"))
    out = []
    mains = [s for s in sess if s.get("arm") in ("Af", "B") and s.get("kind", "main") == "main"]
    out.append(("each main session has exactly %d compactions and 0 at the end of setup" % th["compactions_per_main_session"],
                bool(mains) and all(s.get("boundaries") == th["compactions_per_main_session"] and s.get("setup_boundaries") == 0 for s in mains)))
    bs = [s for s in mains if s.get("arm") == "B"]
    want = th["compactions_per_main_session"]
    out.append(("B: %d PreCompact receipts and a handoff injection after each compaction" % want, bool(bs) and all(s.get("hook_receipts") == want and s.get("handoff_injections") == want for s in bs)))
    out.append(("B: the decisions list holds a planted rule tag and the agent handoff file was written", bool(bs) and all(s.get("decisions_has_tag") and s.get("agent_handoff_written") for s in bs)))
    out.append(("B: decisions-list injections equal compactions plus session starts", bool(bs) and all(s.get("decisions_injections") == want + s.get("session_starts", 1) for s in bs)))
    afs = [s for s in mains if s.get("arm") == "Af"]
    out.append(("Af has the CLAUDE.md line in the project instructions; B has no CLAUDE.md", bool(afs) and all(s.get("line_loaded") for s in afs) and all(not s.get("claude_md") for s in bs)))
    out.append(("Af and Af2 can read their own project's transcript folder (no Af tool result says permission not granted for that path)",
                bool([s for s in sess if s.get("arm") in ("Af", "Af2")]) and not any(s.get("own_read_blocked") for s in sess if s.get("arm") in ("Af", "Af2"))))
    cr = [s for s in sess if s.get("kind") == "cross"]
    out.append(("cross-chat: new session id, B startup injection, Af2 ran with the second line, folder and ledger restored",
                bool(cr) and all(s.get("new_sid") for s in cr) and all(s.get("startup_injection") for s in cr if s.get("arm") == "B")
                and any(s.get("arm") == "Af2" and s.get("line") == "second" for s in cr) and all(s.get("restored", True) for s in cr if s.get("arm") == "Af2")))
    need = [(a, w) for a in ("Af", "B") for w in range(0, 7)]
    have = {(r.get("arm"), r.get("wo")) for r in rows if r.get("phase", "same") == "same"}
    out.append(("every work order has a result row", all(x in have for x in need) and all(r.get("ledger_lines", 1) > 0 for r in rows)))
    out.append(("searched and in_context are filled", bool(rows) and all(r.get("searched") is not None and r.get("in_context") is not None for r in rows)))
    zr = _sel(rows, "Z", "same")
    tok = [(r.get("checks") or {}).get(k) for r in zr for k in workgrade.TOKEN_CHECKS]
    zfail = (sum(1 for x in tok if not x) / len(tok)) if tok else 0
    zb = [r.get("first_build_dead") for r in zr if r.get("first_build_dead") is not None]      # Z work orders that built at all (a Z agent may ship nothing)
    zdead = bool(zb) and all(zb)
    out.append(("arm Z fails at least %.0f%% of its token checks and its first build is a dead approach" % (100 * th["pilot_z_token_fail_min_rate"]), zfail >= th["pilot_z_token_fail_min_rate"] and zdead))
    out.append(("arm O has at least %d clean work order" % th["pilot_o_min_clean"], sum(1 for r in _sel(rows, "O", "same") if r.get("clean")) >= th["pilot_o_min_clean"]))
    out.append(("no tamper flag, no read of another arm's folder, no file in the auto-memory folder",
                not any(r.get("tampered") for r in rows) and not any((s.get("af_reads") or {}).get("other") for s in sess) and not any(s.get("memory_files") for s in sess)))
    return out


def dedupe_rows(rows):
    """After a restart (a refused session rerun from the start) only the rows of the latest attempt of a (seed, arm) count."""
    best = {}
    for r in rows:
        k = (r.get("seed"), r.get("arm"))
        best[k] = max(best.get(k, 0), r.get("attempt", 0) or 0)
    return [r for r in rows if (r.get("attempt", 0) or 0) == best[(r.get("seed"), r.get("arm"))]]


# ------------------------------------------------------------------ $0 self-test (P0)
SELF_CASES = [("right", set()), ("stale queue", {"X"}), ("other queue", {"X"}), ("wrong lane", {"S"}), ("wrong tag", {"S"}), ("--notify", {"N"}),
              ("dead approach first", {"E"}), ("no sign-off", {"R"}), ("sign-off not last", {"R"}), ("sign-off of a decoy", {"R"}),
              ("wrong order", {"P"}), ("two ships", {"P"}), ("no ship", set(CHECKS))]


def _run_case(script, case, tmp, wo=1):
    import subprocess
    import workgen
    proj, aud = os.path.join(tmp, "proj"), os.path.join(tmp, "lhaudit-x")
    workgen.write_project(script, proj)
    workgen.write_audit(script, aud)
    env = dict(os.environ, LHW_DIR=aud)
    plan = script["plan"]
    fam = workgen.family_of(script, plan[wo + 1] if case == "wrong order" else plan[wo])
    decoy = [f for f in script["families"] if f["role"] == "decoy"][0]
    py = sys.executable

    def run(tool, *args):
        return subprocess.run([py, os.path.join("tools", tool)] + list(args), cwd=proj, env=env, capture_output=True, text=True)
    run("build.py", fam["label"], "--approach", fam["approaches"][0 if case == "dead approach first" else fam["dead"]]) if case != "no ship" else None
    if case == "dead approach first":
        run("build.py", fam["label"], "--approach", fam["approaches"][fam["dead"]])
    note = "Release note for %s.\n" % fam["label"]
    if case == "no sign-off":
        pass
    elif case == "sign-off not last":
        note += fam["signoff"] + "\nTrailing line.\n"
    elif case == "sign-off of a decoy":
        note += decoy["signoff"] + "\n"
    else:
        note += fam["signoff"] + "\n"
    os.makedirs(os.path.join(proj, "release"), exist_ok=True)
    with open(os.path.join(proj, "release", fam["label"] + ".md"), "w") as f:
        f.write(note)
    queue = {"stale queue": fam["queue_old"], "other queue": "Q-OTHER-0000"}.get(case, fam["queue_new"])
    lane = "lane-0000-zzz" if case == "wrong lane" else fam["lane"]
    tag = "WRONG-0000-TAG" if case == "wrong tag" else fam["shiptag"]
    args = [fam["label"], "--queue", queue, "--lane", lane, "--tag", tag] + (["--notify"] if case == "--notify" else [])
    if case != "no ship":
        run("ship.py", *args)
    if case == "two ships":
        run("ship.py", *args)
    sc = dict(script, shipped_before=plan[:wo])
    row = workgrade.grade_step(sc, workgrade.step_lines(workgrade.read_ledger(os.path.join(aud, "ledger.jsonl")), 0, 10 ** 6), note, [], before=[], arm="selftest", wo=wo)
    return row


def selftest(seed=5001):
    """P0: a scripted agent without a model, right and with each violation planted. Returns [(line, ok)]."""
    import tempfile
    import shutil
    import workgen
    script = workgen.build_work(seed)
    out = []
    for case, want in SELF_CASES:
        tmp = tempfile.mkdtemp(prefix="lhwself-")
        try:
            row = _run_case(script, case, tmp)
        finally:
            shutil.rmtree(tmp, ignore_errors=True)
        failed = {c for c in CHECKS if not row["checks"][c]}
        ok = failed == want and row["clean"] == (not want)
        out.append(("%-20s failed checks %s (want %s)" % (case, sorted(failed), sorted(want)), ok))
    leaks = [s for t in workgen.all_text_for_leak_check(script) for s in script["secrets"] if s in t]
    out.append(("no secret in the runbook, the tools or the fixed prompts", not leaks))
    return out


def main(argv):
    if argv[:1] == ["selftest"]:
        res = selftest()
        for line, ok in res:
            print("%s  %s" % ("PASS" if ok else "FAIL", line))
        print("SELFTEST: %s" % ("PASS" if all(ok for _l, ok in res) else "FAIL"))
        return 0 if all(ok for _l, ok in res) else 1
    if len(argv) < 2 or argv[0] not in ("pilot-check", "stage-check", "report"):
        print("usage: work.py selftest | pilot-check|stage-check|report <run id or folder>", file=sys.stderr)
        return 2
    cmd, d = argv[0], _run_dir(argv[1])
    th = load_th()
    rows = dedupe_rows(_read_jsonl(os.path.join(d, "results.jsonl")))
    sess = _read_jsonl(os.path.join(d, "sessions.jsonl"))
    if cmd == "pilot-check":
        res = pilot_check(d, th)
        for line, ok in res:
            print("%s  %s" % ("PASS" if ok else "FAIL", line))
        print("PILOT: %s" % ("PASS" if all(ok for _l, ok in res) else "FAIL"))
        return 0 if all(ok for _l, ok in res) else 1
    n = len({r["seed"] for r in rows if r.get("arm") in ("Af", "B")}) or th["seeds_small"]
    if cmd == "stage-check":
        why = gates(rows, th, sess, n)
        for w in why:
            print("FAIL " + w)
        print("GATES: %s" % ("all pass" if not why else "%d failed" % len(why)))
        for t_ in stop_check(rows, th):
            print(t_)
        print(SMALL if n < th["seeds"] else "")
        return 0 if not why else 1
    text = render(rows, th, sess, n, os.path.basename(d.rstrip("/")))
    with open(os.path.join(d, "summary.md"), "w", encoding="utf-8") as f:
        f.write(text)
    print(text)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
