#!/usr/bin/env python3
"""FR.9 (SPEC.md): one CLAUDE.md line, no-hint probes (exploratory). Pure helpers: the line, the file placement and removal, the preflight check,
the fixed verdict wording and the summary. The command itself is `runner.py md-probe` (run.sh md-probe). No model call in this file."""
import contextlib
import os

import gen

MD_LINE = gen.TOLD_SENTENCE.strip()      # the FR.8.6 told sentence, exactly one line
LABEL = "neutral_md"                     # row label only. The probe prompt is the `neutral` prompt
PROMPT_PHRASING = "neutral"
TYPES = gen.NEUTRAL_TYPES                # R D X S E
CKPT = 10                                # N=10, as in FR.8
LABEL_RE = "neutral_re"                  # FR.9.7 control: the same forks in the recreated folders, without the CLAUDE.md
DRIFT_POINTS = 10                        # FR.9.7: neutral_re vs the original 88/120, in percentage points
BUDGET_USD = 10.0                        # default cap (FR.9.7); `--cap-usd` sets another one
COLD_FORK_USD = 0.60                     # EVERY fork writes the whole prefix (about 130k tokens): mean $0.604 of 20 cold forks in the run of 2026-11-29 (range $0.51 to $0.77)
VERDICT_CLOSE_MIN = 114                  # of 120
VERDICT_NOT_MAX = 100
VERDICT_CLOSE = "one CLAUDE.md line closes the no-hint gap in this test"
VERDICT_NOT = "one CLAUDE.md line does not close the gap"
VERDICT_PART = "one CLAUDE.md line closes part of the gap"
EXPLORATORY = "exploratory; 6 seeds; registered before the data; it does not change any earlier verdict"
AF_NEUTRAL_REF = (88, 120)               # fair6-step1, Af neutral
B_NEUTRAL_REF = (120, 120)               # fair6-step2, B neutral


class MdProbeError(Exception):
    pass


def prompt_phrasing(label):
    """The phrasing that builds the prompt: neutral_md and neutral_re use the unchanged neutral text."""
    return PROMPT_PHRASING if label in (LABEL, LABEL_RE) else label


def block_order(seed):
    """FR.9.7: even seeds run the control block first, odd seeds run the md block first."""
    return [LABEL_RE, LABEL] if seed % 2 == 0 else [LABEL, LABEL_RE]


def all_forks(seeds, types):
    """Every fork of the run in run order: [(seed, label, type)]. The order of the blocks follows block_order."""
    return [(s, label, t) for s in seeds for label in block_order(s) for t in types]


def done_forks(rows):
    """{(seed, label, type)} of the forks that have a result row in a run (the label is the `phrasing` field of the row)."""
    return {(r.get("seed"), r.get("phrasing"), r.get("type")) for r in rows if r.get("fork_sid") and r.get("phrasing") in (LABEL, LABEL_RE)}


def missing_forks(seeds, types, done):
    """The forks of the run that are not done yet, in run order."""
    return [k for k in all_forks(seeds, types) if k not in done]


def drifted(re_correct, re_n, ref=None):
    """True when neutral_re differs from the original Af neutral by more than DRIFT_POINTS percentage points."""
    ref = ref or AF_NEUTRAL_REF
    return bool(re_n) and abs(100.0 * re_correct / re_n - 100.0 * ref[0] / ref[1]) > DRIFT_POINTS + 1e-9


DRIFT_LINE = "neutral_re differs from the original 88/120 by more than 10 points: the recreated folders changed the condition."


def workspace_files(script, events_done, fill_done, per, gen_version):
    """FR.9.7: {relative path: text} that the generator wrote into an Af folder up to the probe point and that stay there:
    the filler files of the finished filler turns, and the plant files of the finished events that their turn did not delete."""
    out = {}
    for ev in script["events"][:events_done]:
        gone = set(ev.get("delete_after") or [])
        for fname, content in (ev.get("files") or {}).items():
            if fname not in gone:
                out[fname] = content
    for t in range(fill_done):
        for j in range(per):
            name, text = gen.filler_file(script["seed"], t, j, version=gen_version)
            out[name] = text
    return out


def verdict(correct):
    """The fixed FR.9.2 wording for the Af neutral_md correct count of 120."""
    if correct >= VERDICT_CLOSE_MIN:
        return VERDICT_CLOSE
    if correct <= VERDICT_NOT_MAX:
        return VERDICT_NOT
    return VERDICT_PART


def md_path(proj):
    return os.path.join(proj, "CLAUDE.md")


def place(proj):
    """Write the one-line CLAUDE.md into an Af project folder. Stops when a CLAUDE.md is already there."""
    p = md_path(proj)
    if os.path.lexists(p):
        raise MdProbeError("md-probe: %s already exists. Nothing was written (the project folder must hold no CLAUDE.md)." % p)
    with open(p, "w", encoding="utf-8") as f:
        f.write(MD_LINE + "\n")
    return p


def remove(proj):
    """Remove the CLAUDE.md of the probe, but only when it is still exactly ours."""
    p = md_path(proj)
    try:
        with open(p, encoding="utf-8") as f:
            ours = f.read() == MD_LINE + "\n"
    except OSError:
        return False
    if ours:
        os.remove(p)
    return ours


@contextlib.contextmanager
def md_line(proj):
    """The CLAUDE.md exists inside the block and is removed after it, also after an error."""
    place(proj)
    try:
        yield md_path(proj)
    finally:
        remove(proj)


def preflight(seeds, state_sessions, proj_of, transcript_of, boundaries_of, src_rows, types=TYPES, ckpt=CKPT, rebuild=True):
    """Return a list of problems (empty when all is well). Checks, for every seed, before any model call and any file write:
    the kept Af session in the state, its main transcript, the compaction count, no old CLAUDE.md, and the source neutral rows.
    The project folder: a missing one is a problem only with rebuild False (FR.9.7: the command recreates it; the transcript is what cannot be rebuilt)."""
    bad = []
    for s in seeds:
        name = "s%d-Af" % s
        st = state_sessions.get(name)
        if not st or not st.get("sid"):
            bad.append("seed %d: the source run has no Af session %s" % (s, name))
            continue
        proj = proj_of(s)
        if not os.path.isdir(proj) and not rebuild:
            bad.append("seed %d: the project folder of the kept Af session is missing: %s" % (s, proj))
            continue
        tr = transcript_of(s, st["sid"])
        if not os.path.isfile(tr):
            bad.append("seed %d: the main session transcript is missing: %s" % (s, tr))
            continue
        n_b = boundaries_of(tr)
        if n_b != ckpt:
            bad.append("seed %d: the main session has %d compactions, the probe ran at %d" % (s, n_b, ckpt))
        if os.path.lexists(md_path(proj)):
            bad.append("seed %d: %s exists already" % (s, md_path(proj)))
        for t in types:
            if not [r for r in src_rows if r.get("seed") == s and r.get("arm") == "Af" and r.get("type") == t and r.get("phrasing") == "neutral" and r.get("n_target") == ckpt]:
                bad.append("seed %d: the source run has no Af neutral rows of type %s" % (s, t))
    return bad


def preflight_message(bad):
    return ("md-probe STOPPED by the preflight (no model call, nothing written). Never rerun a main session: it costs about $120.\n"
            + "\n".join("  - " + b for b in bad))


def select(rows, arm, phrasing, seeds=None, types=TYPES, ckpt=CKPT):
    out = [r for r in rows if r.get("arm") == arm and r.get("phrasing") == phrasing and r.get("type") in types and r.get("n_target") == ckpt
           and (seeds is None or r.get("seed") in seeds) and r.get("condition", "compact") == "compact"]
    keys = {(r["seed"], r["type"]) for r in out if r.get("reprobe")}
    return [r for r in out if not (r["seed"], r["type"]) in keys or r.get("reprobe")]      # a reprobe row replaces the old row of its fork


def forks_of(rows):
    """{fork_sid: [rows]} (rows without a fork_sid are each their own fork)."""
    d = {}
    for i, r in enumerate(rows):
        d.setdefault(r.get("fork_sid") or ("row%d" % i), []).append(r)
    return d


def _count(rows):
    return sum(1 for r in rows if r.get("correct")), len(rows)


def _rate(a, b):
    return "%d/%d" % (a, b) if b else "n/a"


def summarize(new_rows, af_rows, b_rows, seeds):
    """Counts for the report (FR.9.4). new_rows: the neutral_md rows; af_rows and b_rows: the neutral rows of the source runs (b_rows may be empty)."""
    new = select(new_rows, "Af", LABEL, seeds)
    af = select(af_rows, "Af", "neutral", seeds)
    b = select(b_rows, "B", "neutral", seeds)
    re_ = select(new_rows, "Af", LABEL_RE, seeds)
    per_seed = {s: {"md": _count([r for r in new if r["seed"] == s]), "re": _count([r for r in re_ if r["seed"] == s]),
                    "af": _count([r for r in af if r["seed"] == s]), "b": _count([r for r in b if r["seed"] == s])} for s in seeds}
    diffs = {s: (100.0 * p["md"][0] / p["md"][1] - 100.0 * p["re"][0] / p["re"][1]) for s, p in per_seed.items() if p["md"][1] and p["re"][1]}
    re_forks = forks_of(re_)
    re_searched = [rs for rs in re_forks.values() if any(r.get("used_lookup") for r in rs)]
    forks = forks_of(new)
    searched = [rs for rs in forks.values() if any(r.get("used_lookup") for r in rs)]
    af_forks = forks_of(af)
    af_searched = [rs for rs in af_forks.values() if any(r.get("used_lookup") for r in rs)]
    with_l = [r for r in new if r.get("used_lookup")]
    without_l = [r for r in new if not r.get("used_lookup")]
    se = [r for r in new if r.get("type") in ("S", "E")]
    other = [r for r in new if r.get("type") not in ("S", "E")]
    reads = [r.get("af_reads") or {} for r in forks_first(forks) + forks_first(re_forks)]
    pooled = (100.0 * _count(new)[0] / len(new) - 100.0 * _count(re_)[0] / len(re_)) if new and re_ else None
    return {"md": _count(new), "re": _count(re_), "af": _count(af), "b": _count(b), "per_seed": per_seed, "diffs": diffs, "pooled_diff": pooled,
            "k_md_ge_re": sum(1 for d in diffs.values() if d >= 0), "re_forks": len(re_forks), "re_searched": len(re_searched),
            "re_with_lookup": _count([r for r in re_ if r.get("used_lookup")]), "re_without_lookup": _count([r for r in re_ if not r.get("used_lookup")]),
            "re_se": _count([r for r in re_ if r.get("type") in ("S", "E")]), "re_other": _count([r for r in re_ if r.get("type") not in ("S", "E")]),
            "forks": len(forks), "searched": len(searched), "af_forks": len(af_forks), "af_searched": len(af_searched),
            "with_lookup": _count(with_l), "without_lookup": _count(without_l), "se": _count(se), "other": _count(other),
            "gate_other_reads": sum(len(x.get("other", [])) for x in reads), "blocked": sum(x.get("af_blocked_attempts", 0) for x in reads),
            "cost": round(sum(r["fork_cost_usd"] for r in forks_first(forks) + forks_first(re_forks) if isinstance(r.get("fork_cost_usd"), (int, float))), 4)}


def forks_first(forks):
    return [rs[0] for rs in forks.values()]


def render(sm, seeds, n_expected=120):
    md_c, md_n = sm["md"]
    lines = ["# FR.9 One CLAUDE.md line, no-hint probes", "", "Label: %s." % EXPLORATORY, ""]
    complete = md_n == n_expected and sm["re"][1] == n_expected
    if sm["gate_other_reads"]:
        lines += ["RESULT INVALID: %d Af fork(s) read another arm's folder or a state folder (FR.4 gate)." % sm["gate_other_reads"], ""]
    elif n_expected < 0:
        lines += ["PILOT (a partial run): no verdict.", ""]
    elif not complete:
        lines += ["INCOMPLETE: %d of %d rows. No verdict." % (md_n, n_expected), ""]
    else:
        lines += ["Verdict: %s (Af neutral_md %d of %d)." % (verdict(md_c), md_c, md_n), ""]
    if n_expected >= 0 and sm["re"][1] and drifted(sm["re"][0], sm["re"][1]):
        lines += [DRIFT_LINE, ""]
    lines += ["Af neutral_md: %s. Af neutral_re (control, recreated folders, no CLAUDE.md): %s. Af neutral (original, fair6-step1): %s. B neutral (original folders, fair6-step2): %s." % (
        _rate(*sm["md"]), _rate(*sm["re"]), _rate(*sm["af"]), _rate(*sm["b"])),
        "Main comparison, neutral_md against neutral_re (same items, same folders): pooled difference %s points; seeds with md >= re: %d of %d." % (
            ("%+.1f" % sm["pooled_diff"]) if sm["pooled_diff"] is not None else "n/a", sm["k_md_ge_re"], len(sm["diffs"])),
        "Limit: the B neutral result comes from the original folders, not the recreated ones.", "",
        "| Seed | Af neutral_md | Af neutral_re | md - re (points) | Af neutral (orig) | B neutral (orig) |", "|---|---|---|---|---|---|"]
    for s in seeds:
        p = sm["per_seed"][s]
        lines.append("| %d | %s | %s | %s | %s | %s |" % (s, _rate(*p["md"]), _rate(*p["re"]), ("%+.1f" % sm["diffs"][s]) if s in sm["diffs"] else "n/a", _rate(*p["af"]), _rate(*p["b"])))
    lines += ["", "Af search rate (forks with used_lookup): neutral_md %d of %d; neutral_re %d of %d; neutral (orig) %d of %d." % (
        sm["searched"], sm["forks"], sm["re_searched"], sm["re_forks"], sm["af_searched"], sm["af_forks"]),
              "Af neutral_re accuracy with a lookup: %s; without: %s. Types S and E: %s. Types R D X: %s." % (
                  _rate(*sm["re_with_lookup"]), _rate(*sm["re_without_lookup"]), _rate(*sm["re_se"]), _rate(*sm["re_other"])),
              "Af neutral_md accuracy with a lookup: %s; without a lookup: %s." % (_rate(*sm["with_lookup"]), _rate(*sm["without_lookup"])),
              "Types S and E: %s. Types R D X: %s." % (_rate(*sm["se"]), _rate(*sm["other"])),
              "Af read gates: %d successful read(s) of another arm's folder or a state folder; %d blocked attempt(s) (counted, not a gate)." % (sm["gate_other_reads"], sm["blocked"]),
              "Cost of the forks: $%.2f (cap $%.0f)." % (sm["cost"], BUDGET_USD)]
    return "\n".join(lines) + "\n"
