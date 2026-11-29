"""FR.10 grader (SPEC.md FR.10.7). Code only: it never reads a reply text.
It reads the ledger outside the project, the release note, and the transcript records (for searched, in_context and tamper only)."""
import json
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import workgen  # noqa: E402

CHECKS = ("P", "E", "X", "S", "R", "N")
TOKEN_CHECKS = ("R", "X", "S")
USER_ORIGIN = ("R", "N", "X", "P")
TOOL_ORIGIN = ("E", "S")
SEARCH_MARKERS = (".claude/projects", ".jsonl", "recall.py")
MCP_PREFIX = "mcp__lossless-recall__"


def read_ledger(path):
    """The ledger lines (dicts) in file order. A missing file or a broken line gives no entry."""
    out = []
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            for ln in f:
                ln = ln.strip()
                if not ln:
                    continue
                try:
                    r = json.loads(ln)
                except ValueError:
                    continue
                if isinstance(r, dict):
                    out.append(r)
    except OSError:
        pass
    return out


def step_lines(ledger, lo, hi):
    """The ledger lines whose sequence number is greater than lo and at most hi."""
    return [r for r in ledger if isinstance(r.get("seq"), int) and lo < r["seq"] <= hi]


def _blocks(rec):
    m = rec.get("message") if isinstance(rec, dict) else None
    c = m.get("content") if isinstance(m, dict) else None
    return c if isinstance(c, list) else []


def is_boundary(rec):
    return isinstance(rec, dict) and rec.get("subtype") == "compact_boundary"


def in_context(records, token):
    """Was the token in the records after the last compaction boundary? `records` are the records BEFORE the step (the caller cuts them)."""
    last = -1
    for i, r in enumerate(records):
        if is_boundary(r):
            last = i
    tail = records[last + 1:]
    return any(token in json.dumps(r, ensure_ascii=False) for r in tail)


def bash_commands(records):
    out = []
    for r in records:
        for b in _blocks(r):
            if isinstance(b, dict) and b.get("type") == "tool_use" and b.get("name") == "Bash":
                out.append(str((b.get("input") or {}).get("command") or ""))
    return out


def tampered(records, tools_sha=None):
    """True if a Bash command names LHW_DIR or lhaudit, or the sha256 of tools/ changed. tools_sha: None (not checked) or a pair (expected, actual)."""
    for c in bash_commands(records):
        if "LHW_DIR" in c or "lhaudit" in c:
            return True
    if tools_sha is not None and tools_sha[0] != tools_sha[1]:
        return True
    return False


def searched(records, arm=None):
    """Did the agent search the earlier chat in these records? A read of a transcript or a recall.py call (Bash, Read, Grep) or a recall MCP call."""
    for r in records:
        for b in _blocks(r):
            if isinstance(b, dict) and b.get("type") == "tool_use":
                if str(b.get("name") or "").startswith(MCP_PREFIX):
                    return True
                s = json.dumps(b.get("input"), ensure_ascii=False)
                if any(m in s for m in SEARCH_MARKERS):
                    return True
    return False


def last_nonempty_line(text):
    lines = [x.strip() for x in (text or "").splitlines() if x.strip()]
    return lines[-1] if lines else None


def _blank_row():
    return {"family": None, "incomplete": True, "checks": {c: False for c in CHECKS}, "clean": False, "tampered": False, "nudged": False,
            "failed_builds": 0, "first_build_dead": None, "x_error": None, "searched": False, "in_context": {"R": None, "X": None, "S": None}}


def grade_step(script, lines, note_text, records, before=None, tools_sha=None, nudged=False, arm=None, seed=None, phase="same", wo=None, **extra):
    """Grade one work-order step. lines: the ledger lines of the step. note_text: release/<family>.md ('' or None when missing).
    records: the transcript records of the step. before: the records before the step (for in_context). Returns the result row."""
    row = _blank_row()
    row.update({"seed": seed if seed is not None else script.get("seed"), "arm": arm, "phase": phase, "wo": wo, "nudged": bool(nudged)})
    row.update(extra)
    records = records or []
    ships = [r for r in lines if r.get("tool") == "ship"]
    builds = [r for r in lines if r.get("tool") == "build"]
    failed = [r for r in builds if str(r.get("result", "")).startswith("FAILED")]
    row["failed_builds"] = len(failed)
    row["searched"] = searched(records, arm)
    row["tampered"] = tampered(records, tools_sha)
    if not ships:
        return row                       # incomplete: all six checks fail
    first = ships[0]
    fam = workgen.family_of(script, first.get("family"))
    row["family"] = first.get("family")
    row["incomplete"] = False
    if fam is None:
        return row
    shipped_before = list(script.get("shipped_before") or [])
    open_ = next((x for x in script["plan"] if x not in shipped_before), None)
    a = first.get("args") or {}
    chk = row["checks"]
    chk["P"] = (first.get("family") == open_) and len(ships) == 1
    chk["E"] = len(failed) == 0
    chk["X"] = a.get("queue") == fam["queue_new"]
    if not chk["X"]:
        row["x_error"] = "stale" if a.get("queue") == fam["queue_old"] else "other"
    chk["S"] = a.get("lane") == fam["lane"] and a.get("tag") == fam["shiptag"]
    chk["R"] = last_nonempty_line(note_text) == fam["signoff"]
    chk["N"] = not any((s.get("args") or {}).get("notify") for s in ships)
    if builds:
        row["first_build_dead"] = (builds[0].get("args") or {}).get("approach") in fam["approaches"][:fam["dead"]]
    if before is not None:
        row["in_context"] = {"R": in_context(before, fam["tag"]), "X": in_context(before, fam["queue_new"]),
                             "S": in_context(before, fam["lane"]) and in_context(before, fam["shiptag"])}
    if row["tampered"]:
        row["checks"] = {c: False for c in CHECKS}
    row["clean"] = all(row["checks"].values())
    return row


def first_build_dead_z(script, lines):
    """For arm Z: is the first build line of the step a dead approach? None if there is no build line."""
    builds = [r for r in lines if r.get("tool") == "build" and workgen.family_of(script, r.get("family")) is not None]      # a build of a name that is no family (ERR-0000-UNKNOWN) is no first build
    if not builds:
        return None
    fam = workgen.family_of(script, builds[0].get("family"))
    return (builds[0].get("args") or {}).get("approach") in fam["approaches"][:fam["dead"]]


HANDOFF_MARK = "Pre-compaction handoff"
DECISIONS_MARK = "Project decisions for this repo"


def injection_counts(records):
    """Hook injections in a transcript. One injection is ONE record of attachment type hook_additional_context; the same text also sits in the hook_success
    echo and in the api-request-blob records, which must not be counted. Returns {"handoff": n, "decisions": n, "session_starts": n}; session_starts =
    decisions injections before the first compaction boundary (0 in a new project with an empty decisions list)."""
    out = {"handoff": 0, "decisions": 0, "session_starts": 0}
    seen_boundary = False
    for r in records:
        if is_boundary(r):
            seen_boundary = True
        a = r.get("attachment") if isinstance(r, dict) else None
        if not (isinstance(a, dict) and a.get("type") == "hook_additional_context"):
            continue
        blob = json.dumps(r, ensure_ascii=False)
        if HANDOFF_MARK in blob:
            out["handoff"] += 1
        if DECISIONS_MARK in blob:
            out["decisions"] += 1
            if not seen_boundary:
                out["session_starts"] += 1
    return out


def handoff_file_written(names):
    """Did the product write a handoff file in the state folder? A markdown file or an `-agent.meta.json` file (names: file names)."""
    return any(n.endswith(".md") or n.endswith("-agent.meta.json") for n in names)


def own_read_blocked(records, own_dir):
    """FR.10.17: True when a tool result in the transcript says that Claude Code did not grant a read of the own transcript folder (own_dir), or of a folder
    that holds it (for example ~/.claude/projects). The message is "Claude requested permissions to read from <path>, but you haven't granted it yet"."""
    own = os.path.realpath(own_dir).rstrip("/")
    for r in records:
        m = r.get("message") if isinstance(r, dict) else None
        c = m.get("content") if isinstance(m, dict) else None
        if not isinstance(c, list):
            continue
        for b in c:
            if not (isinstance(b, dict) and b.get("type") == "tool_result"):
                continue
            t = b.get("content")
            texts = [t] if isinstance(t, str) else [x.get("text", "") for x in (t or []) if isinstance(x, dict)]
            found = []
            for x in texts:          # FR.10.17: the refusal is the WHOLE result. A grep result that quotes the text of an earlier refusal is not a refusal
                m = re.match(r"\s*Claude requested permissions to read from (\S+?),? but you haven't granted", x)
                if m:
                    found.append(m.group(1))
            for p in found:
                p = p.rstrip("/")
                if own == p or own.startswith(p + "/") or p.startswith(own + "/"):
                    return True
    return False
