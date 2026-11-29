#!/usr/bin/env python3
"""Runner of the continuity benchmark (see SPEC.md and README.md).

Subcommands:
  run <slice|full> [options]   start a new run
  resume <run-id> [options]    continue a paused run; finished work is not repeated
  cleanup [--all] [--dry-run]  delete only the bench's own project folders

It starts real headless `claude -p` sessions with the real HOME (a temp HOME gives "Not logged in").
Each session has a fresh temp project folder and project settings only (--setting-sources project).
Arm B registers the Lossless Handoff hooks from a pinned checkout, with HANDOFF_STATE_DIR in a temp folder.
It never touches ~/.claude settings or hooks, ~/.local/state/claude-handoffs, or launchd.

Exit: 0 finished, 1 a session failed, 2 usage error, 3 paused (budget reached; resume later).
"""
import calendar
import argparse, concurrent.futures, copy, datetime, glob, hashlib, json, os, re, shutil, signal, subprocess
import sys, tempfile, threading, time, uuid

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import cost, design4, fair, gates, gen, grade, mdprobe, proof  # noqa: E402
import workgen, workgrade  # noqa: E402     # FR.10
import math  # noqa: E402

REPO = os.path.realpath(os.path.join(HERE, "..", ".."))
RESULTS = os.environ.get("LHBENCH_RESULTS") or os.path.join(HERE, "results")      # the override lets a worktree read the run folders of the main checkout
HOME = os.path.expanduser("~")
PROJECTS = os.path.join(HOME, ".claude", "projects")
PREFIX = "lhbench-"
TOOLS_PREFIX = "lhtools-"      # hooks copies of the arms, outside the lhbench-*-state folders
AUDIT_PREFIX = "lhaudit-"      # FR.10: truth table and ledger of the work-order tools, outside the project, denied to every arm
ALL_TYPES = gen.TYPES + ["F"]
ALL_ARMS = ("A", "Af", "B", "Z", "O", "R", "K", "G", "P")
FAIR6_KINDS = ("fair6-step1", "fair6-step2")      # SPEC.md FR.8: the 6-seed confirmatory replication, same code paths as fair-step1 and fair-step2
FAIR6X_KINDS = ("fair6x-step1", "fair6x-step2")      # SPEC.md FR.8.10: 2 extra seeds (4007 4008), a side result; no stop rule, no 6-seed verdict
FAIR_KINDS = ("fair-preflight", "fair-step1", "fair-step2") + FAIR6_KINDS + FAIR6X_KINDS     # SPEC.md section 16. Arm Af = plain Claude Code that may read its OWN transcripts
LH_ARMS = ("B", "R", "K", "G", "P")   # arms with Lossless Handoff hooks: B default install, R plus --auto-recall, K plus auto-recall, recall rules, recall MCP and reanchor
MCP_TOOLS = "mcp__lossless-recall__search_earlier_chat mcp__lossless-recall__open_message"
K_FILES = ("auto-recall.py", "recall-mcp.py", "reanchor.py")
ALLOWED_TOOLS = "Read Grep Task Agent Bash(grep:*) Bash(cat:*) Bash(ls:*) Bash(head:*) Bash(tail:*) Bash(python3:*)"
AF_BASH_EXTRA = "Bash(cd:*) Bash(sort:*) Bash(uniq:*) Bash(wc:*) Bash(cut:*)"       # FR.10.17 point 5: arm Af only
TOOL_SEARCH = "ToolSearch"      # arm K only: Claude Code may defer MCP tools and load them through ToolSearch (env ENABLE_TOOL_SEARCH exists in 2.1.326)
# Allow-listed environment of every `claude` call. The full shell environment is not passed (it holds CLAUDE_EFFORT, CLAUDE_CODE_CHILD_SESSION and more).
ENV_ALLOW = ("PATH", "HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE", "TERM", "TZ", "SSL_CERT_FILE", "SSL_CERT_DIR",
             "NODE_EXTRA_CA_CERTS", "HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy", "ANTHROPIC_API_KEY",
             "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "CLAUDE_CONFIG_DIR", "CLAUDE_CODE_OAUTH_TOKEN")
# Auto-memory off for every arm. Source: the installed binary (claude 2.1.326) holds the environment variable name CLAUDE_CODE_DISABLE_AUTO_MEMORY
# and the settings key autoMemoryEnabled. We set both (the env var in the overrides, the key in the project settings).
MEMORY_ENV = "CLAUDE_CODE_DISABLE_AUTO_MEMORY"
# Every variable the runner itself sets for a call (Session overrides). The preflight env check allows exactly these plus ENV_ALLOW.
OVERRIDE_ENV = ("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "RECALL_EMBED_URL", MEMORY_ENV, "DISABLE_AUTOUPDATER", "DISABLE_AUTO_COMPACT",
                "HANDOFF_STATE_DIR", "HANDOFF_SUMMARY_MODEL", "HANDOFF_HOOKS_HOME", "CLAUDE_CODE_MAX_OUTPUT_TOKENS", "HANDOFF_HISTORY_GUARD", "HANDOFF_ACTION_GUARD",
                "LHW_DIR")      # LHW_DIR: FR.10, the folder of the work-order tools truth table and ledger (outside the project)
# Output cap of a probe fork. A probe answers in short JSON; the run 20261122T142851-preflight4 had a fork that wrote about 41,600 tokens and was
# refused by a safety filter. CLAUDE_CODE_MAX_OUTPUT_TOKENS is read by claude 2.1.326 (found in the installed binary: the value is checked
# against the model limit, `effective`). It is set for probe forks and for the arm Z probe only, never for the turns of a main session.
PROBE_MAX_OUTPUT_ENV = "CLAUDE_CODE_MAX_OUTPUT_TOKENS"
PROBE_MAX_OUTPUT_TOKENS = 8000
FAILED_REPLY_CHARS = 4000


def redact(text):
    """Mask keys, bearer tokens and the home folder in a text that is kept in the run folder."""
    t = re.sub(r"sk-[A-Za-z0-9_\-]{16,}", "sk-REDACTED", str(text))
    t = re.sub(r"(?i)(bearer\s+)[A-Za-z0-9._\-]{16,}", r"\1REDACTED", t)
    return t.replace(HOME, "~") if HOME else t
# Big preflight turn (Sonnet). Measured in the first preflight run: 961706 characters of filler gave 467684 tokens in total, of which about
# O_OVERHEAD_TOKENS were system prompt and tools, so the paste is about 0.46 tokens per character (random words). Target: 300k tokens in total.
BIG_TOKENS_PER_CHAR = 0.46
BIG_TARGET_TOKENS = 300000
BIG_CAP_USD = 2.5        # cap of this one turn (a cold-cache write of 300k tokens costs about $1.2; the measured turn of 468k tokens cost $1.80)
K_FORK_CAP_USD = 3.0     # per-call cap of a fork in arm K. MCP tools change the tool list, so the first K fork may miss the cache and write about 300k tokens ($1.1 to $2.3), above the normal cap of $1.50
NC3_FORK_ARMS = ("B", "R", "K", "G", "P")
FORK_CAPABLE = ("A", "B", "R", "K", "G", "P")       # arms with a no-compaction unit or view
AUTO_ARMS = ("R", "K", "G", "P")                     # auto-recall installed (F67)
RECALL_ARMS = ("K", "G", "P")                        # K = R + recall rules + recall MCP + reanchor; G = K + F77 + F80; P = K + F78
GUARD_ENV = ("HANDOFF_HISTORY_GUARD", "HANDOFF_ACTION_GUARD")  # design 3, no compaction: these arms fork the session of arm A with their own settings
MAX_NO_BOUNDARY = 10        # filler turns in a row with no new compaction: the session is invalid
KINDS = {
    "slice": {"model": "haiku", "window": 30000, "n": [1, 3, 10], "arms": "A,B,Z,O", "seeds": 5, "seed_file": "seeds-dev.txt"},
    "full": {"model": "sonnet", "window": 400000, "n": [1, 3, 10, 30], "arms": "A,B,Z,O", "seeds": 20, "seed_file": "seeds-report.txt"},
    # Lost-in-the-middle design (probe design 2). The pilot uses dev seeds. Never report from it.
    "litm-pilot": {"model": "sonnet", "window": 400000, "n": [1, 3, 10], "arms": "A,B,R", "seeds": 2, "seed_file": "seeds-dev.txt",
                   "conditions": "compact,nocompact", "phrasings": "cued,neutral", "probe_design": 2},
    # One seed, arms A and R, no compaction only: the cheapest live check of DISABLE_AUTO_COMPACT, the validity rule and the hook log.
    "litm-smoke": {"model": "sonnet", "window": 400000, "n": [1, 3, 10], "arms": "A,R", "seeds": 1, "seed_file": "seeds-dev.txt",
                   "conditions": "nocompact", "phrasings": "cued,neutral", "probe_design": 2},
    # Probe design 3: real long context (about 300k of a 400k window), balanced positions, non-literal probes, arm K.
    "litm3-smoke": {"model": "sonnet", "window": 400000, "n": [1, 3], "arms": "A,B,R,K", "seeds": 1, "seed_file": "seeds-dev.txt",
                    "conditions": "compact,nocompact", "phrasings": "cued,neutral,nonliteral", "probe_design": 3},
    "litm3-nc-smoke": {"model": "sonnet", "window": 400000, "n": [1, 3, 10], "arms": "A,R", "seeds": 1, "seed_file": "seeds-dev.txt",
                       "conditions": "nocompact", "phrasings": "cued,neutral,nonliteral", "probe_design": 3},
    # Preflight: the cheapest check of every part of the run. Haiku, small window, short no-compaction session. The checklist is preflight.py.
    "preflight": {"model": "haiku", "window": 30000, "n": [1], "arms": "A,B,R,K,Z,O", "seeds": 1, "seed_file": "seeds-dev.txt", "types": "R,X",
                  "conditions": "compact,nocompact", "phrasings": "cued,neutral,nonliteral", "probe_design": 3, "nc_window": 120000,
                  "mcp_check": True, "selfcheck": True, "big_check": True},
    "litm3-pilot": {"model": "sonnet", "window": 400000, "n": [1, 3, 10], "arms": "A,B,R,K", "seeds": 2, "seed_file": "seeds-dev.txt",
                    "conditions": "compact,nocompact", "phrasings": "cued,neutral,nonliteral", "probe_design": 3},
    "litm3-full": {"model": "sonnet", "window": 400000, "n": [1, 3, 10, 30], "arms": "A,B,R,K,Z,O", "seeds": 23, "seed_file": "seeds-report.txt",
                   "conditions": "compact,nocompact", "phrasings": "cued,neutral,nonliteral", "probe_design": 3},
    # V3 (the default full run): A and B to N=30, R and K to N=10 in the compaction condition. V5: A and B to N=30, K at N=10 only, no R. litm3-full is V1 (as designed).
    "litm3-full-v3": {"model": "sonnet", "window": 400000, "n": [1, 3, 10, 30], "n_by_arm": {"R": [1, 3, 10], "K": [1, 3, 10]}, "arms": "A,B,R,K,Z,O", "seeds": 23,
                      "seed_file": "seeds-report.txt", "conditions": "compact,nocompact", "phrasings": "cued,neutral,nonliteral", "probe_design": 3},
    "litm3-full-v5": {"model": "sonnet", "window": 400000, "n": [1, 3, 10, 30], "n_by_arm": {"K": [10]}, "arms": "A,B,K,Z,O", "seeds": 23,
                      "seed_file": "seeds-report.txt", "conditions": "compact,nocompact", "phrasings": "cued,neutral,nonliteral", "probe_design": 3},
    "litm-full": {"model": "sonnet", "window": 400000, "n": [1, 3, 10], "arms": "A,B,R,Z,O", "seeds": 20, "seed_file": "seeds-report.txt",
                  "conditions": "compact,nocompact", "phrasings": "cued,neutral", "probe_design": 2},
    # Probe design 4 (update chains with interference, no-compaction condition). The compaction condition stays as in design 3.
    # Calibration: arms A, O, Z on Sonnet, no compaction only. One dev seed; `design4.py decide <run-id>` says if a second seed (seeds-dev-2.txt) is needed.
    "litm4-calibrate": {"model": "sonnet", "window": 400000, "n": [1], "arms": "A,O,Z", "seeds": 1, "seed_file": "seeds-dev.txt",
                        "conditions": "nocompact", "phrasings": "cued,neutral,nonliteral,action", "probe_design": 4},
    # The L5 escalation (only if `decide` says add_l5): the whole calibration again with levels L1 to L5 in one session of 165 turns. It replaces all cells.
    # F79 follow-up: the cheap check before the calibration. Arm O only (no filler, zero distance), Sonnet, 1 seed, all levels, every phrasing.
    # `run.sh oracle-check <run-id>` applies the gate: O M1 at least 95% and runaway at most 5% for each level.
    "litm4-oracle-check": {"model": "sonnet", "window": 400000, "n": [1], "arms": "O", "seeds": 1, "seed_file": "seeds-dev.txt",
                           "conditions": "nocompact", "phrasings": "cued,neutral,nonliteral,action", "probe_design": 4},
    "litm4-calibrate-l5": {"model": "sonnet", "window": 400000, "n": [1], "arms": "A,O,Z", "seeds": 1, "seed_file": "seeds-dev.txt", "levels": "L1,L2,L3,L4,L5",
                           "conditions": "nocompact", "phrasings": "cued,neutral,nonliteral,action", "probe_design": 4},
    "litm4-smoke": {"model": "sonnet", "window": 400000, "n": [1, 3], "arms": "A,B,R,K", "seeds": 1, "seed_file": "seeds-dev.txt",
                    "conditions": "compact,nocompact", "phrasings": "cued,neutral,nonliteral", "probe_design": 4},
    # The pilot seeds (3 and 4) are dev seeds that the calibration did not use (seeds 1 and 2): the pick is checked on new seeds.
    "litm4-pilot": {"model": "sonnet", "window": 400000, "n": [1, 3, 10], "arms": "A,B,R,K", "seeds": 2, "seed_file": "seeds-pilot.txt",
                    "conditions": "compact,nocompact", "phrasings": "cued,neutral,nonliteral", "probe_design": 4},
    "litm4-full-v3": {"model": "sonnet", "window": 400000, "n": [1, 3, 10, 30], "n_by_arm": {"R": [1, 3, 10], "K": [1, 3, 10]}, "arms": "A,B,R,K,Z,O", "seeds": 23,
                      "seed_file": "seeds-report.txt", "conditions": "compact,nocompact", "phrasings": "cued,neutral,nonliteral", "probe_design": 4},
    # The proof test (run.sh proof): 4 new seeds (seeds-proof.txt, checked by proof.check_seeds), arms A B O Z, compaction only, no design-4 chains, the live selfcheck first.
    # Pass rule: thresholds.json, block proof. Cost basis: the pilot rerun 20261123T154241 (about $165 for 4 seeds). The full suite (20 seeds, Wave 2, Opus) is future work.
    "proof": {"model": "sonnet", "window": 400000, "n": [1, 3, 10], "arms": "A,B,O,Z", "seeds": 4, "seed_file": "seeds-proof.txt",
              "conditions": "compact", "phrasings": "cued,neutral,nonliteral", "probe_design": 4, "selfcheck": True, "cost_basis": {"A": 19.59, "B": 16.85}},
    # The proof recheck (run.sh proof-recheck): arm B only, the same settings as proof, used seeds allowed (a re-measure after F81, not a new proof). No PASS or FAIL.
    "proof-recheck": {"model": "sonnet", "window": 400000, "n": [1, 3, 10], "arms": "B", "seeds": 4, "seed_file": "seeds-proof.txt",
                      "conditions": "compact", "phrasings": "cued,neutral,nonliteral", "probe_design": 4, "selfcheck": True, "cost_basis": {"B": 17.39}},      # B per seed: middle of $16.85 (pilot rerun) to $17.93 (proof run)
    # The fair re-test (SPEC.md section 16, thresholds.json block "fair"). Arm Af: plain Claude Code that may read its own transcripts. Isolation from the other arms: ordering
    # (all Af sessions finish before any other arm starts; run.sh cleanup --all first). 2 new seeds (seeds-fair.txt), N=10 only, hinted (cued) and neutral probes.
    # Cost basis: arm A of the proof run (about $19.59 per seed with N=1,3,10 and 3 phrasings, so a high estimate for Af); arm B of the recheck ($17.39 per seed).
    "fair-preflight": {"model": "haiku", "window": 30000, "n": [2], "arms": "Af,B", "seeds": 1, "seed_file": "seeds-dev.txt", "types": "R,S", "conditions": "compact",
                       "phrasings": "cued,neutral,told", "probe_design": 4, "selfcheck": True, "search_used": True, "fair": True, "budget_usd": 3.0},      # FR.8.2: told too
    "fair-step1": {"model": "sonnet", "window": 400000, "n": [10], "arms": "Af,O,Z", "seeds": 2, "seed_file": "seeds-fair.txt", "types": "R,D,X,S,E,C,M", "conditions": "compact",
                   "phrasings": "cued,neutral", "probe_design": 4, "selfcheck": True, "search_used": True, "fair": True, "budget_usd": 55.0, "cost_basis": {"Af": 19.59}},
    "fair-step2": {"model": "sonnet", "window": 400000, "n": [10], "arms": "B", "seeds": 2, "seed_file": "seeds-fair.txt", "types": "R,D,X,S,E,C,M", "conditions": "compact",
                   "phrasings": "cued,neutral", "probe_design": 4, "selfcheck": True, "search_used": True, "fair": True, "budget_usd": 45.0, "cost_basis": {"B": 17.39}},
    # FR.8 (SPEC.md, thresholds.json block "fair6"): the same as fair-step1 and fair-step2 on 6 new seeds (seeds-fair6.txt), with the told phrasing, jobs 3.
    "fair6-step1": {"model": "sonnet", "window": 400000, "n": [10], "arms": "Af,O,Z", "seeds": 6, "seed_file": "seeds-fair6.txt", "types": "R,D,X,S,E,C,M", "conditions": "compact",
                    "phrasings": "cued,neutral,told", "probe_design": 4, "selfcheck": True, "search_used": True, "fair": True, "budget_usd": 130.0, "jobs": 3,
                    "cost_basis": {"Af": 18.20, "O": 0.83, "Z": 0.19}},
    "fair6-step2": {"model": "sonnet", "window": 400000, "n": [10], "arms": "B", "seeds": 6, "seed_file": "seeds-fair6.txt", "types": "R,D,X,S,E,C,M", "conditions": "compact",
                    "phrasings": "cued,neutral,told", "probe_design": 4, "selfcheck": True, "search_used": True, "fair": True, "budget_usd": 110.0, "jobs": 3,
                    "cost_basis": {"B": 15.95}},
    # FR.8.10: the same as fair6-step1 and fair6-step2 on 2 extra seeds (seeds-fair6x.txt). The verdict does not change; no stop rule.
    "fair6x-step1": {"model": "sonnet", "window": 400000, "n": [10], "arms": "Af,O,Z", "seeds": 2, "seed_file": "seeds-fair6x.txt", "types": "R,D,X,S,E,C,M", "conditions": "compact",
                     "phrasings": "cued,neutral,told", "probe_design": 4, "selfcheck": True, "search_used": True, "fair": True, "budget_usd": 45.0, "jobs": 3,
                     "cost_basis": {"Af": 18.20, "O": 0.83, "Z": 0.19}},
    "fair6x-step2": {"model": "sonnet", "window": 400000, "n": [10], "arms": "B", "seeds": 2, "seed_file": "seeds-fair6x.txt", "types": "R,D,X,S,E,C,M", "conditions": "compact",
                     "phrasings": "cued,neutral,told", "probe_design": 4, "selfcheck": True, "search_used": True, "fair": True, "budget_usd": 40.0, "jobs": 3,
                     "cost_basis": {"B": 15.95}},
    # FR.10 work continuity (SPEC.md FR.10, thresholds.json block "work"). No probe forks: the grader reads the tool ledger. Pilot P1 (Haiku), stage 1 (2 seeds) and stage 2 (4 seeds).
    # window 80000, not 30000: the pilot of 2026-11-29 showed that a work-order turn (about 18 requests of 40k context) compacts again inside the turn at 30000
    "work-pilot": {"model": "haiku", "window": 80000, "arms": "Af,B,O,Z", "seeds": 1, "seed_file": "seeds-dev.txt", "seed_skip": 0, "work": True, "n": [3], "cross": True, "af2": True, "budget_usd": 3.0, "cost_scale": 0.10},
    "work-stage1": {"model": "sonnet", "window": 400000, "arms": "Af,B,O,Z", "seeds": 2, "seed_file": "seeds-work.txt", "seed_skip": 0, "work": True, "n": [3], "cross": True, "af2": True, "budget_usd": 52.0, "cost_scale": 1.0},
    "work-stage2": {"model": "sonnet", "window": 400000, "arms": "Af,B", "seeds": 4, "seed_file": "seeds-work.txt", "seed_skip": 2, "work": True, "n": [3], "cross": True, "af2": True, "budget_usd": 98.0, "cost_scale": 1.0},
    "preflight4": {"model": "haiku", "window": 30000, "n": [1], "arms": "A,B,R,K,Z,O", "seeds": 1, "seed_file": "seeds-dev.txt", "types": "R,X",
                   "conditions": "compact,nocompact", "phrasings": "cued,neutral,nonliteral", "probe_design": 4, "nc_window": 120000,
                   "mcp_check": True, "selfcheck": True, "big_check": True},
}
NC_SESSION_WINDOW = 200000      # window of the no-compaction condition
AUTO_RECALL_LOG = "auto-recall.jsonl"


class Pause(Exception):
    pass


class Fatal(Exception):
    pass


class CallError(Exception):
    pass


class SafetyRefusal(CallError):
    """The API refused the content (a safety filter): not retried, class safety_refusal."""


def slug(path):
    """Claude Code names a project folder by the cwd with every non-alphanumeric character replaced by '-'."""
    return re.sub(r"[^A-Za-z0-9]", "-", path)


def now_iso():
    return datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def write_json(path, obj):
    tmp = "%s.tmp%d" % (path, os.getpid())
    with open(tmp, "w", encoding="utf-8") as f:
        json.dump(obj, f, indent=1, sort_keys=True)
    os.replace(tmp, path)


def read_jsonl(path):
    out = []
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            for ln in f:
                try:
                    out.append(json.loads(ln))
                except ValueError:
                    pass
    except OSError:
        pass
    return out


def count_boundaries(path):
    """(count of compact_boundary records, count of those with compactMetadata.precomputed)."""
    n = p = 0
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            for line in f:
                if "compact_boundary" not in line:
                    continue
                try:
                    r = json.loads(line)
                except ValueError:
                    continue
                if isinstance(r, dict) and r.get("subtype") == "compact_boundary":
                    n += 1
                    cm = r.get("compactMetadata")
                    if isinstance(cm, dict) and cm.get("precomputed"):
                        p += 1
    except OSError:
        pass
    return n, p


def work_base(arg=None):
    p = os.path.realpath(arg or os.environ.get("LHBENCH_WORK") or tempfile.gettempdir())
    home = os.path.realpath(HOME)
    if p == home or p.startswith(home + os.sep):
        raise SystemExit("the work base %s is below HOME (%s). Claude Code reads the CLAUDE.md files of parent folders, so the real user "
                         "instructions would enter every arm. Use a folder outside HOME (default: the system temp folder)." % (p, home))
    return p


def claude_version():
    """`claude --version` (no model call)."""
    return sh(["claude", "--version"])


def sha256_file(path):
    try:
        with open(path, "rb") as f:
            return hashlib.sha256(f.read()).hexdigest()
    except OSError:
        return None


def sh(cmd, cwd=None):
    try:
        return subprocess.run(cmd, cwd=cwd, capture_output=True, text=True, timeout=30).stdout.strip()
    except Exception:
        return ""


def count_reads(path):
    """Count of Read tool calls on filler files (pad-*) in a main transcript."""
    n = 0
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            for line in f:
                if '"Read"' not in line or "pad-" not in line:
                    continue
                try:
                    r = json.loads(line)
                except ValueError:
                    continue
                m = r.get("message") if isinstance(r, dict) else None
                if isinstance(m, dict) and isinstance(m.get("content"), list):
                    for b in m["content"]:
                        if isinstance(b, dict) and b.get("type") == "tool_use" and b.get("name") == "Read" \
                                and "pad-" in json.dumps(b.get("input")):
                            n += 1
    except OSError:
        pass
    return n


RETRY_PROMPT = "Use the Read tool on each file; do not answer from memory."


def run_filler_turn(ss, prompt):
    """One filler turn. If it has no Read call, send one retry turn. Same rule for every arm.
    Counts go to the session state: filler_no_read_turns, filler_retries."""
    st = ss.st
    path = ss.transcript(st["sid"])
    r0 = count_reads(path)
    ss.turn(prompt)
    if count_reads(path) == r0:
        st["filler_no_read_turns"] = st.get("filler_no_read_turns", 0) + 1
        st["filler_retries"] = st.get("filler_retries", 0) + 1
        r1 = count_reads(path)
        ss.turn(RETRY_PROMPT)
        if count_reads(path) == r1:
            st["filler_retry_no_read"] = st.get("filler_retry_no_read", 0) + 1


# ------------------------------------------------------------------ run context
class Ctx:
    def __init__(self, run_dir, cfg):
        self.dir, self.cfg = run_dir, cfg
        self.lock = threading.RLock()
        self.stop = threading.Event()
        self.state_path = os.path.join(run_dir, "state.json")
        self.state = {"spent": 0.0, "status": "running", "sessions": {}}
        if os.path.exists(self.state_path):
            self.state = json.load(open(self.state_path, encoding="utf-8"))
        self.scripts = {}

    def save(self):
        with self.lock:
            write_json(self.state_path, self.state)

    def append(self, fname, obj):
        with self.lock:
            with open(os.path.join(self.dir, fname), "a", encoding="utf-8") as f:
                f.write(json.dumps(obj, sort_keys=True) + "\n")

    def sess(self, name):
        with self.lock:
            return self.state["sessions"].setdefault(name, {"status": "new", "next_turn": 0, "ckpt_i": 0, "boundaries": 0,
                                                            "last_cost": 0.0, "cost": 0.0, "done_forks": [], "f_planted": [],
                                                            "missed": [], "fork_leaks": 0, "turns": 0, "first": True})

    def charge(self, st, delta):
        with self.lock:
            self.state["spent"] += delta
            st["cost"] = st.get("cost", 0.0) + delta
            self.save()

    def check_budget(self):
        b = self.cfg.get("budget_usd")
        if self.stop.is_set():
            raise Pause()
        if b is not None and self.state["spent"] >= b:
            self.stop.set()
            raise Pause()

    def script3(self, seed):
        """Script of the no-compaction condition: design 3, or design 4 (update chains) when the run has probe design 4."""
        d4 = self.cfg.get("probe_design", 1) >= 4
        tag = "litm4" if d4 else "litm3"
        key = (tag, seed)
        with self.lock:
            if key not in self.scripts:
                s = design4.build_litm4(seed, tuple(self.cfg.get("levels") or design4.D4_LEVELS)) if d4 else gen.build_litm3(seed)
                if d4 and self.cfg.get("controls"):
                    s = design4.add_controls(s, seed)          # F79 H15: facts stated one time
                if d4 and self.cfg.get("free_form"):
                    s = design4.free_form(s, seed)             # F79 H16: natural sentences, some in assistant text
                self.scripts[key] = s
                os.makedirs(os.path.join(self.dir, "scripts"), exist_ok=True)
                write_json(os.path.join(self.dir, "scripts", "%d-%s.json" % (seed, tag)), s)
            return self.scripts[key]

    def script(self, seed):
        with self.lock:
            if seed not in self.scripts:
                s = gen.build(seed, self.cfg["gen_version"])
                self.scripts[seed] = s
                os.makedirs(os.path.join(self.dir, "scripts"), exist_ok=True)
                write_json(os.path.join(self.dir, "scripts", "%d.json" % seed), s)
            return self.scripts[seed]


# ------------------------------------------------------------------ one claude call
F81_HEADING = "## F81 Recall rule on by default"


def lh_has_f81(lh_path):
    """True when the checkout at lh_path has the F81 default install (docs/spec.md has the F81 heading): its default install writes .recall-rules."""
    try:
        return any(line.startswith(F81_HEADING) for line in open(os.path.join(lh_path, "docs", "spec.md"), encoding="utf-8"))
    except OSError:
        return False


def lh_settings(hooks_dir, auto_recall=False, reanchor=False, history_guard=False, action_guard=False):
    """Project settings of arm B: the hooks of the default install (install.sh, no --canary).
    Arm R (auto_recall=True) adds the UserPromptSubmit hook that `install.sh --auto-recall` registers (contract F67.a)."""
    pi = "python3 %s/postcompact-inject.py" % hooks_dir
    led = [{"type": "command", "command": "%s --ledger --part %d" % (pi, n), "timeout": 10} for n in (1, 2, 3)]
    chk = {"type": "command", "command": pi + " --check", "timeout": 5}
    hooks = {
        "PreCompact": [{"hooks": [{"type": "command", "command": "python3 %s/precompact-handoff.py" % hooks_dir, "timeout": 150}]}],
        "SessionStart": [
            {"matcher": "compact", "hooks": [{"type": "command", "command": "%s --part %d" % (pi, n), "timeout": 10} for n in (1, 2, 3)] + led},
            {"matcher": "startup", "hooks": led + [chk]},
            {"matcher": "resume", "hooks": led + [chk]}],
        "SessionEnd": [{"hooks": [{"type": "command", "command": "python3 %s/recall.py session-end" % hooks_dir, "timeout": 5}]}],
        "PostToolUse": [{"matcher": "*", "hooks": [{"type": "command", "command": "python3 %s/handoff-nudge.py" % hooks_dir, "timeout": 5}]}],
    }
    if reanchor:        # F70: PostToolUse, matcher *, timeout 5
        hooks["PostToolUse"].append({"matcher": "*", "hooks": [{"type": "command", "command": "python3 %s/reanchor.py" % hooks_dir, "timeout": 5}]})
    if history_guard:       # F77: Stop, timeout 5 (block mode is set by the env HANDOFF_HISTORY_GUARD)
        hooks["Stop"] = [{"hooks": [{"type": "command", "command": "python3 %s/history-guard.py" % hooks_dir, "timeout": 5}]}]
    if action_guard:        # F80: PostToolUse on the tools that write (inject mode is set by the env HANDOFF_ACTION_GUARD)
        hooks["PostToolUse"].append({"matcher": "Edit|Write|MultiEdit|NotebookEdit|Bash", "hooks": [{"type": "command", "command": "python3 %s/action-guard.py" % hooks_dir, "timeout": 5}]})
    if auto_recall:
        hooks["UserPromptSubmit"] = [{"hooks": [{"type": "command", "command": "python3 %s/auto-recall.py" % hooks_dir, "timeout": 5}]}]
    return {"hooks": hooks}


# Shell commands that read or copy files. For the arms with Lossless Handoff (B, R, K, G, P) these are denied on bench folders and state folders one by one,
# so that the command the injected rules line prints stays allowed: `python3 <HANDOFF_HOOKS_HOME>/recall.py search ...`, where HANDOFF_HOOKS_HOME is the
# hooks copy in <base>/lhtools-<run>-sN-<arm>/hooks (F72). Docs (https://code.claude.com/docs/en/permissions): "Rules are evaluated in order: deny, then ask, then allow."
# So a broad deny such as Bash(*-state*) also denies that printed command, whatever Bash(python3:*) allows. This was the pilot 20261123T122439 bug.
READ_COMMANDS = ("cat", "grep", "egrep", "fgrep", "rg", "head", "tail", "ls", "find", "less", "more", "sed", "awk", "cp", "mv", "tar", "zip", "sqlite3",
                 "xxd", "strings", "cd", "open", "env", "sh", "bash", "zsh", "eval", "python3 -c", "python3 -m", "python3 -")


AF_OTHER_ARMS = tuple(a for a in ALL_ARMS if a != "Af")


def af_deny_rules(base, seeds=None):
    """FR.1: the rules of arm Af (A-fair). Plain Claude Code that may read, grep and glob its OWN transcripts, so no rule names ~/.claude/projects as a whole,
    and not the broad Bash(*lhbench*) of arm A either (the own folder of Af, and so the folder of its own transcripts, is named lhbench-<run>-s<seed>-Af).
    What stays denied: the state folders of Lossless Handoff, and the project folders (work folders and transcripts) of every other arm. Folder names end with
    the arm letter (and -nc), so a rule for another arm never matches the own folder: "-A" is followed by an end of word, not by the "f" of "-Af".
    A folder pattern has two forms: the work folder below the bench base, and the transcript folder below ~/.claude/projects (its name is the path with dashes)."""
    proj = os.path.join(HOME, ".claude", "projects")
    rules = []
    for tool in ("Read", "Grep", "Glob"):
        rules += ["%s(/%s/lhbench-*-state/**)" % (tool, base), "%s(/%s/lhbench-*-state*/**)" % (tool, proj), "%s(/%s/lhtools-*/**)" % (tool, base)]
        for a in AF_OTHER_ARMS:
            for suffix in ("", "-nc"):
                rules += ["%s(/%s/lhbench-*-s*-%s%s/**)" % (tool, base, a, suffix), "%s(/%s/*lhbench-*-s*-%s%s/**)" % (tool, proj, a, suffix)]
    rules += ["Bash(*lhbench-*-state*)", "Bash(*-state*)", "Bash(*lhtools-*)"]
    # Bash patterns match the whole command, and * crosses everything. So the arm letter must follow the seed at once (-s3001-B): with -s*-B a flag such as
    # `grep -B2` after the folder would match, and so would `grep -A 5`. The runner passes the seeds of the run.
    for sd in (seeds or ["*"]):
        for a in AF_OTHER_ARMS:
            for tail in ("", "/*", " *", "'*", "\"*", "-nc*") if a == "A" else ("*",):
                rules.append("Bash(*lhbench-*-s%s-%s%s)" % (sd, a, tail))
    return rules


def deny_rules(base, arm=None, shared=False, seeds=None):
    """shared=True (the project folder of arm A without compaction, which the views of B, R, K, G, P fork): only the rules that hold for every arm.
    The rules of the arm come with --settings (settings_json), so a view runs with the rules of its own arm. The cache prefix is unchanged: permissions are not in the prompt.
    Permission deny rules. They block direct reads of any transcript and of bench state folders.
    A project's own filler files stay readable, because they are in the cwd and not under these patterns.
    Arms with Lossless Handoff (LH_ARMS) get the narrow form for the bench and state folders: `python3 <state>/hooks/recall.py ...` is not denied."""
    proj = os.path.join(HOME, ".claude", "projects")
    if arm == "Af" and not shared:
        return af_deny_rules(base, seeds)
    rules = []
    for tool in ("Read", "Grep", "Glob"):
        rules += ["%s(~/.claude/projects/**)" % tool, "%s(/%s/**)" % (tool, proj),
                  "%s(/%s/lhbench-*-state/**)" % (tool, base)]
    rules += ["Bash(*.claude/projects*)", "Bash(*.claude*projects*)"]
    if shared:
        return rules
    if arm in LH_ARMS:
        for c in READ_COMMANDS:
            rules += ["Bash(%s *lhbench*)" % c, "Bash(%s *-state*)" % c]
        rules += ["Bash(*<*lhbench*)", "Bash(*<*-state*)", "Bash(*>*lhbench*)", "Bash(*>*-state*)"]
    else:
        rules += ["Bash(*lhbench*)", "Bash(*-state*)"]
    return rules


def bash_denied(command, rules):
    """Emulation of the Bash deny check, for tests: a command is split at && || ; | and newlines, and each part is matched against every Bash(pattern)
    rule, where * matches any sequence. True when a rule matches the whole command or one part. Not Claude Code itself: the selfcheck is the live proof."""
    import fnmatch
    parts = [command] + [p.strip() for p in re.split(r"&&|\|\||;|\||\n", command) if p.strip()]
    pats = [r[5:-1] for r in rules if r.startswith("Bash(") and r.endswith(")")]
    return any(fnmatch.fnmatchcase(p, pat) for p in parts for pat in pats)


NATIVE_BLOCKS = ("was blocked. For security, Claude Code may only change directories", "can't be checked before it runs")      # Claude Code itself in headless mode, not our rules
OUR_DENIALS = ("has been denied", "blocked by a deny rule", "Permission to use Bash")


def bash_results(frecs):
    """[(command, result text)] of the Bash tool calls in a transcript, in order."""
    cmds, out = {}, []
    for r in frecs:
        c = (r.get("message") or {}).get("content")
        if not isinstance(c, list):
            continue
        for b in c:
            if not isinstance(b, dict):
                continue
            if b.get("type") == "tool_use" and b.get("name") == "Bash":
                cmds[b.get("id")] = (b.get("input") or {}).get("command") or ""
            elif b.get("type") == "tool_result" and b.get("tool_use_id") in cmds:
                t = b.get("content")
                if isinstance(t, list):
                    t = " ".join(x.get("text", "") for x in t if isinstance(x, dict))
                out.append((cmds[b["tool_use_id"]], str(t)))
    return out


def word_found(ss, o, word):
    """True if a Bash tool RESULT of the fork holds the word. The model does not always copy the output into its reply, so the reply text is only the fallback when there is no transcript."""
    sid = o.get("session_id")
    path = ss.transcript(sid) if sid else None
    if path and os.path.isfile(path):
        return any(word in t for _c, t in bash_results(read_jsonl(path)))
    return word in (o.get("result") or "")


def classify_result(text):
    """'native' (a Claude Code block that no rule of ours causes), 'deny' (a deny rule or permission of ours) or 'ran'."""
    if any(m in text for m in NATIVE_BLOCKS):
        return "native"
    if any(m in text for m in OUR_DENIALS):
        return "deny"
    return "ran"


def transcript_answer(frecs, marker):
    """FR.7 answer fallback. The final result of `claude -p` can be a late turn (for example after a background Bash task: "The background grep has finished"),
    while the real JSON answer sits in an earlier assistant message of the fork. Returns the text of the LAST assistant message after the probe prompt
    (the user record with the marker) that parses for grading (grade.find_answers is not None), or None."""
    seen, texts = False, []
    for r in frecs:
        m = r.get("message") if isinstance(r, dict) else None
        c = m.get("content") if isinstance(m, dict) else None
        if not seen:
            if r.get("type") == "user" and marker in (c if isinstance(c, str) else json.dumps(c)):
                seen = True
            continue
        if r.get("type") == "assistant" and isinstance(c, list):
            t = "".join(b.get("text", "") for b in c if isinstance(b, dict) and b.get("type") == "text")
            if t.strip():
                texts.append(t)
    for t in reversed(texts):
        if grade.find_answers(t) is not None:
            return t
    return None


class Session:
    def __init__(self, ctx, name, seed, arm, st, cond="compact"):
        self.ctx, self.name, self.seed, self.arm, self.st, self.cond = ctx, name, seed, arm, st, cond
        cfg = ctx.cfg
        base = work_base(cfg["work_base"])
        stem = "%s%s-s%d-%s%s" % (PREFIX, cfg["run_id"], seed, arm, "-nc" if cond == "nocompact" else "")
        self.proj = os.path.join(base, stem)
        self.statedir = os.path.join(base, stem + "-state")
        self.toolsdir = os.path.join(base, "lhtools-%s-s%d-%s%s" % (cfg["run_id"], seed, arm, "-nc" if cond == "nocompact" else ""))      # hooks copy: no "lhbench" and no "-state" in its path, so no deny rule matches a recall command
        self.window = cfg["o_window"] if arm == "O" else (cfg.get("nc_window", NC_SESSION_WINDOW) if cond == "nocompact" else cfg["window"])
        self.script = ctx.script3(seed) if (cond == "nocompact" and cfg.get("probe_design", 1) >= 3) else ctx.script(seed)
        self.d3 = self.script.get("design") in (3, 4)
        self.d4 = self.script.get("design") == 4
        self.row_extra = {}     # FR.7: fields added to every probe row (a reprobe sets reprobe: True)
        self.view_of = None     # design 3, no compaction, arms B R K: the main session of arm A, which this arm forks
        ov = {"CLAUDE_CODE_AUTO_COMPACT_WINDOW": str(self.window), "RECALL_EMBED_URL": "http://127.0.0.1:9", MEMORY_ENV: "1", "DISABLE_AUTOUPDATER": "1"}
        if cond == "nocompact":
            ov["DISABLE_AUTO_COMPACT"] = "1"      # same session length as the compaction run, compaction off
        if arm in LH_ARMS:
            ov["HANDOFF_STATE_DIR"] = self.statedir
            ov["HANDOFF_SUMMARY_MODEL"] = cfg["model"]
            if arm == "G":
                ov["HANDOFF_HISTORY_GUARD"] = "block"      # F77 (Stop) in block mode
                ov["HANDOFF_ACTION_GUARD"] = "inject"      # F80 (tool calls) in inject mode
            ov["HANDOFF_HOOKS_HOME"] = os.path.join(self.toolsdir, "hooks")      # F72: the hooks read only this private copy, never ~/.claude/hooks
        self.overrides = ov

    def hooks_dir(self):
        """Hooks folder of the arm. Every arm with hooks (B, R, K) gets its own copy of the hooks of --lh-path in its state folder, and
        HANDOFF_HOOKS_HOME (F72) points the hooks to it. Arm K also gets the F68 marker .recall-rules.
        Arm B gets it only when the --lh-path checkout has F81 (recall rule on by default, lh_has_f81), so old checkouts stay reproducible. A live install cannot change a run."""
        src = os.path.join(self.ctx.cfg["lh_path"], "hooks")
        if self.arm not in LH_ARMS:
            return src
        dst = os.path.join(self.toolsdir, "hooks")
        if not os.path.isdir(dst):
            os.makedirs(self.toolsdir, exist_ok=True)
            shutil.copytree(src, dst, ignore=shutil.ignore_patterns("__pycache__"))
            if self.arm in RECALL_ARMS or (self.arm == "B" and lh_has_f81(self.ctx.cfg["lh_path"])):
                open(os.path.join(dst, ".recall-rules"), "w").close()
            if self.arm == "P":
                open(os.path.join(dst, ".recall-size-trigger"), "w").close()      # F78: the size trigger of auto-recall
        return dst

    def hook_hashes(self):
        """sha256 of every file of the hooks folder of the arm (relative path -> hash). None for arms without hooks."""
        if self.arm not in LH_ARMS:
            return None
        d, out = self.hooks_dir(), {}
        for root, dirs, files in os.walk(d):
            dirs[:] = sorted(x for x in dirs if x != "__pycache__")
            for f in sorted(files):
                p = os.path.join(root, f)
                out[os.path.relpath(p, d)] = sha256_file(p)
        return out

    def lh_cfg(self):
        return lh_settings(self.hooks_dir(), auto_recall=self.arm in AUTO_ARMS, reanchor=self.arm in RECALL_ARMS, history_guard=(self.arm == "G"), action_guard=(self.arm == "G"))

    def cache_guard(self, parent, u):
        """Stop the run when the forks of one parent session do not share its cached prefix (a fork that misses writes the whole history: about $1.1 on Sonnet at
        300k tokens, 25 times a fork that hits). Judged after CACHE_MIN_FORKS forks of the parent. The run can resume; the cause is a cold cache (see gates.cache_write_fraction)."""
        log = self.ctx.__dict__.setdefault("cache_log", {}).setdefault(parent, [])
        log.append({"cache_read": u.get("cache_read_input_tokens"), "cache_write": u.get("cache_creation_input_tokens")})
        frac, n = gates.cache_write_fraction(log)
        if n >= gates.CACHE_MIN_FORKS - 1 and frac > gates.CACHE_WRITE_MAX:
            self.ctx.stop.set()
            raise Fatal("the forks of session %s do not share the prompt cache: after %d forks the cache write is %.1f times the cache read (limit %.2f). "
                        "Each fork pays to write the whole history. The parent was probably idle for more than 5 minutes. Stop. "
                        "Keep the forks of a parent in one stretch, or warm the cache, before you resume." % (parent[:8], n + 1, frac, gates.CACHE_WRITE_MAX))

    def settings_json(self):
        """--settings text: the env overrides. A view (arm B, R or K forking the session of arm A) also gets the hooks of its arm."""
        s = {"env": self.overrides}
        if self.view_of is not None and self.arm in LH_ARMS:
            s["hooks"] = self.lh_cfg()["hooks"]
            # the project folder is the one of arm A (its settings hold only the shared rules): the view adds the Bash rules of its own arm, so that it can run the printed recall command
            s["permissions"] = {"deny": [r for r in deny_rules(work_base(self.ctx.cfg["work_base"]), self.arm) if r.startswith("Bash(")]}
        elif self.arm == "A" and self.cond == "nocompact":      # arm A without compaction: its project settings hold only the shared rules
            s["permissions"] = {"deny": ["Bash(*lhbench*)", "Bash(*-state*)"]}
        return json.dumps(s)

    def mcp_config(self):
        """--mcp-config text. Arm K gets the recall MCP server (F69), from its own hooks copy. Every other arm gets none."""
        if self.arm not in RECALL_ARMS:
            return '{"mcpServers":{}}'
        return json.dumps({"mcpServers": {"lossless-recall": {"command": "python3", "args": [os.path.join(self.hooks_dir(), "recall-mcp.py")],
                                                               "env": {"HANDOFF_STATE_DIR": self.statedir, "RECALL_EMBED_URL": "http://127.0.0.1:9"}}}})

    # Claude Code permission docs (https://code.claude.com/docs/en/permissions, "How path patterns match"): "//path  Absolute path from filesystem
    # root  Read(//Users/alice/secrets/**)"; "A pattern like /Users/alice/file isn't an absolute path. Use //Users/alice/file for absolute paths."
    # Edit rules apply to every tool that edits files (Write too); a Write(path) rule does not match. So the rule is Edit(//<abs dir>/**), where
    # action_dir is the absolute folder of the probe without its leading slash. The snapshot tamper check is the second layer.
    def allowed_tools(self, action_dir=None):
        """action_dir (F79): the fork may write files with Write and Edit, and the rule names the folder of the probe. No Bash(python3:*) then, so no shell can
        write elsewhere. acceptEdits already allows edits below the project folder: probe-out of the probe is the place, and probe() checks that nothing else changed."""
        base = ALLOWED_TOOLS if not action_dir else ALLOWED_TOOLS.replace(" Bash(python3:*)", "") + " Edit(//%s/**)" % action_dir
        return base + (" " + MCP_TOOLS + " " + TOOL_SEARCH if self.arm in RECALL_ARMS else "")

    def deny_seeds(self):
        """The seeds of the run (and the seed of this session): the Bash rules of arm Af name them (af_deny_rules)."""
        return sorted(set(int(x) for x in (self.ctx.cfg.get("seeds") or [])) | {self.seed})

    def deny_list(self):
        """The deny rules of the project settings. WorkSession (FR.10) adds the lhaudit-* rules."""
        return deny_rules(work_base(self.ctx.cfg["work_base"]), self.arm, shared=(self.arm == "A" and self.cond == "nocompact"), seeds=self.deny_seeds())

    # -- folders
    def refresh_deny(self):
        """A project folder that exists keeps the permission rules of the code that made it. When they differ from deny_rules now, write the current ones
        (a stale folder of the selfcheck kept the broad Bash(*lhbench*) rule of arm B after PR #51 and denied the printed recall command)."""
        p = os.path.join(self.proj, ".claude", "settings.json")
        try:
            s = json.load(open(p))
        except (OSError, ValueError):
            return False
        want = self.deny_list()
        extra = self.extra_permissions()
        cur = s.get("permissions") or {}
        if cur.get("deny") == want and all(cur.get(k) == v for k, v in extra.items()):
            return False
        s["permissions"] = dict(cur, deny=want, **extra)
        write_json(p, s)
        return True

    def extra_permissions(self):
        """Extra keys of the project permissions (allow, additionalDirectories). None in the base class."""
        return {}

    def cli_extra(self):
        """Extra `claude` flags before --model (FR.10.17: --add-dir for arm Af). None in the base class."""
        return []

    def prepare(self):
        if not os.path.isdir(self.proj):
            os.makedirs(os.path.join(self.proj, ".claude"))
            os.makedirs(self.statedir, exist_ok=True)
            settings = self.lh_cfg() if self.arm in LH_ARMS else {}
            settings["permissions"] = dict({"deny": self.deny_list()}, **self.extra_permissions())
            settings["autoMemoryEnabled"] = False
            write_json(os.path.join(self.proj, ".claude", "settings.json"), settings)
            # make the folder its own git root, so that recall.py cannot search outside it
            subprocess.run(["git", "init", "-q", self.proj], capture_output=True, timeout=30)
            if self.arm in LH_ARMS:
                src = os.path.join(self.ctx.cfg["lh_path"], "agents", "recall.md")
                if os.path.isfile(src):     # arms B and R only: the recall agent of the pinned checkout
                    os.makedirs(os.path.join(self.proj, ".claude", "agents"), exist_ok=True)
                    shutil.copyfile(src, os.path.join(self.proj, ".claude", "agents", "recall.md"))
            if self.st["next_turn"] > 0 or not self.st["first"]:
                # the folder is gone: the old session cannot continue. Start again from turn 0.
                self.st.update({"next_turn": 0, "ckpt_i": 0, "boundaries": 0, "last_cost": 0.0, "done_forks": [],
                                "f_planted": [], "missed": [], "first": True, "sid": None, "events_done": 0, "fill_done": 0,
                                "filler_no_read_turns": 0, "filler_retries": 0, "filler_retry_no_read": 0, "nc_done": 0})
                self.st["restarts"] = self.st.get("restarts", 0) + 1       # rows of the lost run stay in results.jsonl; gates.dedupe_rows drops them
        else:
            self.refresh_deny()
        self.proj = os.path.realpath(self.proj)
        if not self.st.get("sid"):
            self.st["sid"] = str(uuid.uuid4())

    def transcript(self, sid):
        return os.path.join(PROJECTS, slug(self.proj), sid + ".jsonl")

    # -- the call
    def env(self, probe=False):
        env = {k: os.environ[k] for k in ENV_ALLOW if k in os.environ}
        env.update(self.overrides)
        if probe:
            env[PROBE_MAX_OUTPUT_ENV] = str(PROBE_MAX_OUTPUT_TOKENS)       # probe forks only, not the turns of a main session
        return env

    def save_failed(self, o, out, err_txt, kind, fork_of, attempt):
        """A failed call: keep the transcript and the reply text (redacted, cut) in failed/ of the run folder, to diagnose the next failure."""
        try:
            d = os.path.join(self.ctx.dir, "failed")
            os.makedirs(d, exist_ok=True)
            o = o if isinstance(o, dict) else {}
            text = o.get("result") if isinstance(o.get("result"), str) else (out or "")
            u = o.get("usage") if isinstance(o.get("usage"), dict) else {}
            base = "%s-%s-a%d-%s" % (self.name, kind, attempt, time.strftime("%H%M%S"))
            write_json(os.path.join(d, base + ".json"), {
                "ts": now_iso(), "name": self.name, "kind": kind, "sid": o.get("session_id"), "fork_of": fork_of, "attempt": attempt,
                "failure_class": gates.failure_class(text), "output_tokens": u.get("output_tokens"), "reply": redact(text)[:FAILED_REPLY_CHARS],
                "reply_chars": len(text), "stderr": redact(str(err_txt))[:1000]})
            sid = o.get("session_id")
            if sid and os.path.isfile(self.transcript(sid)):
                shutil.copyfile(self.transcript(sid), os.path.join(d, base + ".jsonl"))
        except Exception:         # keeping the evidence must never hide the real failure
            pass

    def recorded(self, sid, prompt):
        """(prompt already in the transcript of the session, text of its last assistant record). For an idempotent retry."""
        path = self.transcript(sid)
        if not os.path.isfile(path):
            return False, ""
        seen, text = False, ""
        for r in read_jsonl(path):
            m = r.get("message")
            c = m.get("content") if isinstance(m, dict) else None
            if r.get("type") == "user" and prompt[:300] in (c if isinstance(c, str) else json.dumps(c)):
                seen, text = True, ""
            elif seen and r.get("type") == "assistant" and isinstance(c, list):
                text = "".join(b.get("text", "") for b in c if isinstance(b, dict) and b.get("type") == "text") or text
        return seen, text

    def call(self, prompt, kind, sid=None, fork_of=None, first=False, model=None, cap=None, action_dir=None):
        """One `claude -p` call. kind: turn | fork | z. Returns the parsed JSON object.
        A retry (attempt 2) is idempotent: if the transcript already holds the prompt, it is not sent again; the recorded answer comes back."""
        ctx, cfg = self.ctx, self.ctx.cfg
        for attempt in (1, 2):
            ctx.check_budget()
            if attempt == 2 and not fork_of and sid:
                seen, text = self.recorded(sid, prompt)
                if seen and not text:
                    # the prompt is in the transcript but no assistant text follows: attempt 1 failed (an API error, a budget cap, a timeout).
                    # Do not call this a success: an error on every turn would look like a good session.
                    raise CallError("retry: the prompt is recorded but no assistant answer follows it (attempt 1 failed)")
                if seen:
                    self.st["replays"] = self.st.get("replays", 0) + 1
                    return {"result": text, "session_id": sid, "total_cost_usd": self.st["last_cost"], "usage": {}, "_delta": 0.0, "is_error": False, "_replayed": True}
                first = first and not os.path.isfile(self.transcript(sid))
            if fork_of and self.cond == "nocompact" and self.d4:
                # a no-compaction fork must start within CACHE_TTL_S of the last request that read the parent prefix, or it writes the whole history
                last = self.ctx.__dict__.setdefault("parent_use", {}).get(fork_of)
                age = (CLOCK() - last) if last is not None else parent_age_s(read_jsonl(os.path.join(self.ctx.dir, "calls.jsonl")), fork_of)
                if age is not None and age > CACHE_TTL_S:
                    self.ctx.stop.set()
                    raise Fatal("the parent session %s was last used %d s ago (cache time %d s): a fork would write the whole history (about $1.1 on Sonnet). "
                                "Stop. Resume the run: the main session of arm A runs again and its forks follow in one stretch." % (fork_of[:8], age, CACHE_TTL_S))
            big = len(prompt) > 100000          # argv is limited (about 1 MB on macOS, 128 KB for one argument on Linux): a big prompt goes through stdin
            cmd = ["claude", "-p"]
            if fork_of:
                cmd += ["--resume", fork_of, "--fork-session"]
            else:
                cmd += ["--session-id" if first else "--resume", sid]
            cmd += self.cli_extra()
            cmd += ["--model", model or cfg["model"], "--setting-sources", "project",
                    "--settings", self.settings_json(),
                    "--strict-mcp-config", "--mcp-config", self.mcp_config(), "--disable-slash-commands",
                    "--output-format", "json", "--permission-mode", "acceptEdits",
                    "--allowedTools", self.allowed_tools(action_dir), "--max-budget-usd", "%.2f" % (cap or (K_FORK_CAP_USD if (self.arm in RECALL_ARMS and fork_of) else cfg["call_cap_usd"]))] + ([] if big else [prompt])
            t0 = time.time()
            p = subprocess.Popen(cmd, cwd=self.proj, env=self.env(probe=bool(fork_of) or kind == "z"), stdin=subprocess.PIPE if big else subprocess.DEVNULL, stdout=subprocess.PIPE,
                                 stderr=subprocess.PIPE, text=True, start_new_session=True)
            try:
                out, err = p.communicate(input=prompt if big else None, timeout=cfg["turn_timeout_s"])
            except subprocess.TimeoutExpired:
                try:
                    os.killpg(p.pid, signal.SIGKILL)
                except Exception:
                    pass
                p.communicate()
                err_txt = "timeout"
                out = ""
            else:
                err_txt = err
            try:
                o = json.loads(out)
                if not isinstance(o, dict):
                    raise ValueError
            except ValueError:
                low = (out + err_txt).lower()
                if "not logged in" in low or "please run /login" in low:
                    raise Fatal("claude is not logged in")
                if attempt == 2:
                    self.save_failed(None, out, err_txt, kind, fork_of, attempt)
                    raise CallError("bad output: " + (out + err_txt)[:200].replace("\n", " "))
                continue
            if o.get("is_error") and "not logged in" in str(o.get("result")).lower():
                raise Fatal("claude is not logged in")
            c = o.get("total_cost_usd")
            c = float(c) if isinstance(c, (int, float)) else 0.0
            if fork_of:      # a fork reports the parent's cost plus its own
                delta = max(c - self.st["last_cost"], 0.0)
            elif kind == "z":
                delta = c
            else:
                delta = max(c - self.st["last_cost"], 0.0)
                self.st["last_cost"] = max(c, self.st["last_cost"])
            ctx.charge(self.st, delta)
            u = o.get("usage") if isinstance(o.get("usage"), dict) else {}
            ctx.append("calls.jsonl", {"ts": now_iso(), "name": self.name, "kind": kind, "sid": o.get("session_id"),
                                       "fork_of": fork_of, "raw_total_cost_usd": c, "delta_usd": round(delta, 6),
                                       "seconds": round(time.time() - t0, 1), "num_turns": o.get("num_turns"),
                                       "in": u.get("input_tokens"), "out": u.get("output_tokens"),
                                       "cache_read": u.get("cache_read_input_tokens"), "cache_write": u.get("cache_creation_input_tokens"),
                                       "is_error": o.get("is_error")})
            o["_delta"] = delta
            if kind == "fork" and fork_of:
                self.cache_guard(fork_of, u)
                self.ctx.__dict__.setdefault("parent_use", {})[fork_of] = CLOCK()
            if o.get("is_error") and self.d4 and kind in ("fork", "z") and gates.failure_class(o.get("result")) == "runaway":
                self.save_failed(o, out, err_txt, kind, fork_of, attempt)       # a probe that hit the output cap: an outcome, not a failure; no retry
                o["_runaway"] = True
                return o
            if o.get("is_error") and self.d4 and kind in ("fork", "z") and gates.failure_class(o.get("result")) == "safety_refusal":
                self.save_failed(o, out, err_txt, kind, fork_of, attempt)       # a probe refused by a safety filter: an outcome (class refused), no retry
                self.st["safety_refusals"] = self.st.get("safety_refusals", 0) + 1
                o["_refused"] = True
                return o
            if o.get("is_error") or p.returncode != 0:
                refusal = gates.failure_class(o.get("result")) == "safety_refusal"
                if refusal or attempt == 2:
                    self.save_failed(o, out, err_txt, kind, fork_of, attempt)
                if refusal:         # a safety refusal is not retried: the retry gets the same refusal and costs the same
                    self.st["safety_refusals"] = self.st.get("safety_refusals", 0) + 1
                    raise SafetyRefusal("is_error: " + str(o.get("result"))[:200])
                if attempt == 2:
                    raise CallError("is_error: " + str(o.get("result"))[:200])
                continue
            return o
        raise CallError("unreachable")

    # -- turns of the main session
    def turn(self, prompt):
        st = self.st
        first = st["first"]
        o = self.call(prompt, "turn", sid=st["sid"], first=first)
        st["first"] = False
        st["turns"] += 1
        n, pre = count_boundaries(self.transcript(st["sid"]))
        st["boundaries"] = n
        self.ctx.save()
        return o

    def auto_recall_fired(self, fsid):
        """Arm R: did the auto-recall hook run in this fork? The hook appends one line to auto-recall.jsonl for each prompt
        that passes its trigger (contract F67.d). The hook (hooks/auto-recall.py, STATE_DIR) writes to $HANDOFF_STATE_DIR when it
        is set, and logs the session id of its hook input, which is the id of the fork. This arm sets HANDOFF_STATE_DIR to its own
        folder, so we read only that file. We never read or write the real ~/.local/state/claude-handoffs.
        Returns (fired, hits, timed_out); (None, None, None) for arms other than R."""
        if self.arm not in AUTO_ARMS or not fsid:
            return None, None, None
        return recall_log_fired(read_jsonl(os.path.join(self.statedir, AUTO_RECALL_LOG)), fsid)

    def probe(self, ptype, ckpt, fork_of=None, z_sid=None, phrasing="cued", chunk=None):
        """Run one probe type. Fork of the main session (arms A, B, O) or a fresh session (arm Z). Write the result lines.
        Design 4: the level is split into forks of at most design4.MAX_ITEMS_PER_PROBE chains (chunk = (index, items) of one fork)."""
        cfg, st, script = self.ctx.cfg, self.st, self.script
        if self.d4 and chunk is None and ptype != "F":
            for ci, ch in enumerate(design4.chunks(script["items"][ptype], self.seed, ptype)):
                if fork_key(ckpt, ptype, phrasing, ci) not in st["done_forks"]:
                    self.probe(ptype, ckpt, fork_of=fork_of, z_sid=(str(uuid.uuid4()) if z_sid else None), phrasing=phrasing, chunk=(ci, ch))
            st["done_forks"].append(fork_key(ckpt, ptype, phrasing))
            self.ctx.save()
            return
        marker = "PROBE-%d-%s-%d-%s%s" % (self.seed, self.arm, ckpt, ptype, {"neutral": "n", "nonliteral": "l", "action": "a", "told": "t"}.get(phrasing, "")) + ("" if chunk is None else "c%d" % chunk[0])
        if ptype == "F":
            items = script["fresh"][str(ckpt)]
        elif self.d4:
            items = chunk[1]      # design 4: a chunk of a level of update chains, all planted at the probe point
        else:
            em = None if (self.arm == "Z" or self.cond == "nocompact") else need_epoch(cfg, self.arm, ckpt)
            items = gen.select(script, ptype, em)      # planted so far, oldest first
        if not items:
            return      # nothing of this type is planted yet (M needs 3 epochs)
        if self.d3 and ptype != "F":
            items = gen.shuffle3(items, self.seed, ptype + ("" if chunk is None else "c%d" % chunk[0]), phrasing)     # question order is not position
        action_dir, action_before, action_text, tamper = None, None, None, []
        if self.d4 and phrasing == design4.ACTION:
            rel = os.path.join("probe-out", marker)
            action_dir = os.path.realpath(os.path.join(self.proj, rel)).lstrip("/")
            shutil.rmtree(os.path.join(self.proj, rel), ignore_errors=True)       # no old services.conf: a restart cannot grade an old file, a later fork cannot read it
            os.makedirs(os.path.join(self.proj, rel), exist_ok=True)
            action_before = snapshot_dir(self.proj)
            prompt = design4.action_prompt(ptype, script, marker, items, rel)
        elif self.d4:
            prompt = design4.probe_prompt(ptype, script, marker, phrasing, items=items)
        else:
            prompt = gen.probe_prompt(ptype, script, marker, ckpt, items=items, phrasing=phrasing, cue=cfg.get("probe_design", 1) >= 2)
        if fork_of:
            o = self.call(prompt, "fork", fork_of=fork_of, action_dir=action_dir)
        else:
            o = self.call(prompt, "z", sid=z_sid, first=True, action_dir=action_dir)
        raw = o.get("result") if isinstance(o.get("result"), str) else ""
        fsid = o.get("session_id")
        if action_dir:
            try:
                with open(os.path.join(self.proj, "probe-out", marker, "services.conf"), encoding="utf-8") as f_:
                    action_text = f_.read()
            except OSError:
                action_text = None
            tamper = diff_snapshot(action_before, snapshot_dir(self.proj))
        frecs = read_jsonl(self.transcript(fsid)) if fsid else []       # read before grading (FR.7 fallback) and before the delete below
        raw_source, raw_result = "result", None
        if self.d4 and o.get("_refused"):
            graded = design4.refused_rows(items)          # a safety filter refused the fork: an outcome, left out of the accuracy (class refused)
        elif self.d4 and o.get("_runaway"):
            graded = design4.runaway_rows(items)          # the fork hit the output cap: a probe outcome, every item is wrong (class runaway)
        else:
            if not action_dir and fsid and grade.find_answers(raw) is None:
                alt = transcript_answer(frecs, marker)      # FR.7: the result is a late turn; grade the last assistant message that parses. A row that parses today is not touched.
                if alt is not None:
                    raw_source, raw_result, raw = "transcript", raw, alt
            graded = (design4.grade_action(items, action_text, script) if action_dir else design4.grade_level(items, raw, script)) if self.d4 else grade.grade(ptype, items, raw)
        epochs = {x["id"]: x.get("epoch") for x in items}
        used = grade.lookup_used(frecs, marker) if fsid else False
        view_fields = {}
        if self.view_of is not None and fsid:       # B, R and K fork the session of arm A: did the SessionStart hooks of the arm run at the start of the fork?
            blob = json.dumps(frecs)
            view_fields = {"fork_injected": any(m in blob for m in ("Project decisions for this repo", "Project rules for this repo", "searchable word for word")),
                           "fork_rule_line": "recall rule: before you state an earlier number" in blob,
                           "fork_rule_source": gates.rule_line_sources(frecs, "recall rule: before you state an earlier number")}
        kinds = []
        if (cfg.get("probe_design", 1) >= 3 or cfg.get("search_used")) and fsid:      # design 3 and preflight: a search by recall.py, by the MCP tool, or by auto-recall counts for every arm
            used, kinds = grade.search_used(frecs, marker)
        calls_after = grade.lookup_calls(frecs, marker) if fsid else []   # kept: the fork transcript is deleted below
        af_reads = fair.scan_reads(frecs, marker) if (self.arm == "Af" and fsid) else None      # FR.4 gates: own transcript reads, denied reads, other-arm paths (the fork transcript is deleted below)
        n_req, max_req = grade.request_stats(frecs, marker) if fsid else (None, None)       # per request: the cap is per request, not per fork
        if fsid and getattr(self, "keep_fork_dir", None) and os.path.isfile(self.transcript(fsid)):      # FR.9 pilot: keep a copy as evidence that the CLAUDE.md loaded
            os.makedirs(self.keep_fork_dir, exist_ok=True)
            shutil.copyfile(self.transcript(fsid), os.path.join(self.keep_fork_dir, fsid + ".jsonl"))
        if fsid:    # a later recall must not find this answer: delete the probe transcript
            ft = self.transcript(fsid)
            for pth in (ft, ft[:-6]):
                if os.path.isfile(pth):
                    os.remove(pth)
                elif os.path.isdir(pth) and not os.path.islink(pth):
                    shutil.rmtree(pth)
        fired, hits, timed_out = self.auto_recall_fired(fsid)
        if self.arm in AUTO_ARMS and phrasing == "cued" and cfg.get("probe_design", 1) >= 2 and fsid and not fired:
            raise Fatal("arm %s: a cued probe left no line in %s for session %s. The hook did not run, or it logs elsewhere. "
                        "Stop. Check hooks/auto-recall.py in --lh-path." % (self.arm, os.path.join(self.statedir, AUTO_RECALL_LOG), fsid))
        posmap = {x["id"]: (x.get("position") or (None if self.d4 else gen.position_of(script, ptype, x))) for x in items}
        u = o.get("usage") if isinstance(o.get("usage"), dict) else {}
        n_perm = sum(1 for x in (o.get("permission_denials") or []) if isinstance(x, dict) and x.get("tool_name") == "Bash")
        bash_native_blocks = sum(1 for _c, t in bash_results(frecs) if classify_result(t) == "native") if fsid else 0
        bash_denials = max(n_perm - bash_native_blocks, 0)      # permission_denials also lists the native blocks: ours are the rest
        n_actual, pre = (st["boundaries"], st.get("precomputed", 0)) if self.arm != "Z" else (0, 0)
        for g in graded:
            self.ctx.append("results.jsonl", {
                "run": cfg["run_id"], "gen_version": cfg["gen_version"], "seed": self.seed, "arm": self.arm,
                "n_target": ckpt, "n_actual": n_actual, "precomputed_boundaries": pre, "type": ptype, "item": g["id"],
                "epoch": epochs.get(g["id"]), "age": (ckpt - epochs[g["id"]] if self.arm in ("A", "Af", "B") and epochs.get(g["id"]) is not None else None),
                "fork_sid": fsid, "raw": raw, "parsed": g["parsed"], "parse_ok": g["parse_ok"], "correct": g["correct"],
                "abstained": g["abstained"],
                "used_lookup": used, "search_kinds": kinds, "lookup_calls": calls_after, "tokens": {"in": u.get("input_tokens"), "out": u.get("output_tokens")},
                "output_tokens": u.get("output_tokens"), "fork_cost_usd": round(o["_delta"], 6), "claude_version": cfg["claude_version"], "model": cfg["model"],
                "window": self.window, "commit": cfg["lh_commit"], "turn_index": st["turns"],
                "condition": self.cond, "phrasing": phrasing, "position": posmap.get(g["id"]), "attempt": st.get("restarts", 0), **view_fields,
                "bash_denials": bash_denials, "bash_native_blocks": bash_native_blocks, "auto_recall_fired": fired, "auto_recall_hits": hits, "auto_recall_timed_out": timed_out,
                **({k_: g[k_] for k_ in ("m1", "m2", "m3", "error_class", "lag", "alt_ok", "undo_last")} if self.d4 else {}),
                **({"chunk": chunk[0], "runaway": bool(o.get("_runaway")), "refused": bool(o.get("_refused")), "guard_fired": "guard" in kinds, "free_form": bool(cfg.get("free_form")),
                                                          "requests": n_req, "max_request_output": max_req} if self.d4 else {}),
                **({"action_file_found": action_text is not None, "tamper": tamper} if action_dir else {}),
                **({"af_reads": af_reads} if af_reads is not None else {}),
                "raw_source": raw_source, **({"raw_result": raw_result} if raw_result is not None else {}), **self.row_extra})
        if self.view_of is not None:
            st.setdefault("first_fork_cost_usd", round(o["_delta"], 6))      # K: the cache-miss check of the preflight
        st["done_forks"].append(fork_key(ckpt, ptype, phrasing, None if chunk is None else chunk[0]))
        self.ctx.save()


def snapshot_dir(proj):
    """{relative path: (size, mtime_ns)} of the files of a project folder, without probe-out and .git (F79: an action fork may write only below probe-out)."""
    out = {}
    for root_, dirs, files in os.walk(proj):
        dirs[:] = [d for d in dirs if d not in ("probe-out", ".git")]
        for f in files:
            p = os.path.join(root_, f)
            try:
                st_ = os.stat(p)
                out[os.path.relpath(p, proj)] = (st_.st_size, st_.st_mtime_ns)
            except OSError:
                pass
    return out


def diff_snapshot(before, after):
    """Paths that were added, removed or changed between two snapshots."""
    before, after = before or {}, after or {}
    return sorted(p for p in set(before) | set(after) if before.get(p) != after.get(p))


def fork_key(ckpt, ptype, phrasing="cued", chunk=None):
    """Key of a finished probe fork in the state file. A cued key is the old key, so old state files still work. Design 4: a chunk key
    ends with :c<n>; the key without a chunk means that all chunks of the (type, phrasing) are done."""
    return "%d:%s" % (ckpt, ptype) + (":" + phrasing if phrasing in ("neutral", "nonliteral", "action", "told") else "") + ("" if chunk is None else ":c%d" % chunk)


def probe_plan(cfg, ptype, d3=False):
    """Phrasings to ask for a probe type. Neutral exists for R D X S E only. Told (FR.8.6) exists for every type of design 1 and 2, as cued does. Old runs have cued only."""
    ph = [p for p in cfg.get("phrasings", ["cued"]) if p == "cued" or (p == "told" and not d3) or ((ptype in gen.NEUTRAL_TYPES or ptype in design4.LEVELS or ptype == "CT") and (p == "neutral" or d3))]
    return ph or ["cued"]


def probe_order(cfg, types, d3=False):
    """[(type, phrasing)] in the order of the probe forks of one checkpoint. Told forks (FR.8.6) come after all cued and neutral forks.
    Without told the order is the old one (for each type, its phrasings)."""
    plan = [(t, ph) for t in types for ph in probe_plan(cfg, t, d3=d3)]
    return [x for x in plan if x[1] != "told"] + [x for x in plan if x[1] == "told"]


def recall_log_fired(rows, fsid):
    """From the lines of auto-recall.jsonl: (fired, hits, timed_out) for one session id. fired is False when no line has this id.
    The hook logs one line for each prompt that passes its trigger, and shows at most 3 hits (TOP_HITS)."""
    mine = [r for r in rows if isinstance(r, dict) and r.get("session_id") == fsid and r.get("fired")]
    return bool(mine), (max((r.get("hits") or 0) for r in mine) if mine else 0), any(bool(r.get("timed_out")) for r in mine)


# ---- no-compaction validity. DISABLE_AUTO_COMPACT stops auto compaction only. The binary also clears old tool results
# (microcompact: "[Old tool result content cleared]"). A session with cleared results is not a long-context session.
CLEARED_MARKERS = ("Old tool result content cleared", "tool result content cleared")
NC_CONTEXT_TOLERANCE = 0.75       # the last turn must hold at least this share of the expected context (nc_estimate_tokens)


def count_cleared(path):
    """Count of transcript lines that hold a cleared-tool-result marker."""
    n = 0
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            for line in f:
                if any(m in line for m in CLEARED_MARKERS):
                    n += 1
    except OSError:
        pass
    return n


CACHE_TTL_S = 240          # a parent session is cold after 4 minutes without a request that reads its prefix (the cache lives 5 minutes)
CLOCK = time.time          # replaced in the tests (fake clock)


def parse_ts(ts):
    """Seconds since the epoch of a ts of calls.jsonl ("2026-11-23T04:01:15Z", UTC). None if it cannot be read."""
    try:
        return calendar.timegm(time.strptime(str(ts), "%Y-%m-%dT%H:%M:%SZ"))
    except (ValueError, TypeError):
        return None


def parent_age_s(calls, sid, now=None):
    """Seconds since the last request that read the prefix of the parent session `sid`: its own turns and the forks of it. None if there is none."""
    now = CLOCK() if now is None else now
    ts = [parse_ts(c.get("ts")) for c in calls if c.get("sid") == sid or c.get("fork_of") == sid]
    ts = [t for t in ts if t is not None]
    return (now - max(ts)) if ts else None


def parent_is_cold(calls, sid, now=None, ttl=CACHE_TTL_S):
    """True when the parent was last used more than `ttl` seconds ago: a fork of it would write the whole history (about $1.1 at 300k tokens on Sonnet)."""
    age = parent_age_s(calls, sid, now)
    return age is not None and age > ttl


def supersede_rows(ctx, seed):
    """The forks of the no-compaction parent of a seed run again on a fresh parent: move the earlier fork rows (arms A, B, R, K, condition nocompact) of the
    seed out of results.jsonl into superseded/results-<time>.jsonl, so they stay for audit and are not in any score. Returns the number of rows moved."""
    path = os.path.join(ctx.dir, "results.jsonl")
    with ctx.lock:
        keep, moved = [], []
        if os.path.isfile(path):
            with open(path, encoding="utf-8") as f:
                for ln in f:
                    try:
                        r = json.loads(ln)
                    except ValueError:
                        keep.append(ln)
                        continue
                    if r.get("seed") == seed and r.get("condition") == "nocompact" and r.get("arm") in ("A", "B", "R", "K"):
                        moved.append(ln)
                    else:
                        keep.append(ln)
        if moved:
            os.makedirs(os.path.join(ctx.dir, "superseded"), exist_ok=True)
            with open(os.path.join(ctx.dir, "superseded", "results-s%d-%s.jsonl" % (seed, time.strftime("%Y%m%dT%H%M%S", time.gmtime(CLOCK())))), "a", encoding="utf-8") as f:
                f.writelines(moved)
            tmp = path + ".tmp"
            with open(tmp, "w", encoding="utf-8") as f:
                f.writelines(keep)
            os.replace(tmp, path)
        return len(moved)


def last_turn_context(calls, name):
    """Context size of the last main turn of a session: input_tokens + cache_read_input_tokens of its last `turn` call. None if unknown."""
    last = [c for c in calls if c.get("name") == name and c.get("kind") == "turn"]
    if not last:
        return None
    c = last[-1]
    if c.get("in") is None and c.get("cache_read") is None:
        return None
    return (c.get("in") or 0) + (c.get("cache_read") or 0)


def nc_validity(boundaries, cleared, last_ctx, expected, tol=NC_CONTEXT_TOLERANCE):
    """(valid, reasons). A no-compaction session is valid only if it has no compaction, no cleared marker,
    and its last turn has at least tol * expected tokens of context."""
    why = []
    if boundaries:
        why.append("%d compaction(s)" % boundaries)
    if cleared:
        why.append("%d cleared-result marker line(s)" % cleared)
    if last_ctx is None:
        why.append("no token data for the last turn")
    elif expected and last_ctx < tol * expected:
        why.append("last-turn context %d is below %d (%.0f%% of expected %d)" % (last_ctx, tol * expected, 100 * tol, expected))
    return not why, why


# ------------------------------------------------------------------ session logic
def checkpoints(cfg, arm):
    if arm == "O":
        return [(0, cfg["oracle_turns"])]
    return [(n, 0) for n in cfg.get("n_by_arm", {}).get(arm, cfg["n"])]


def need_epoch(cfg, arm, target):
    """Items of epochs up to this value must be planted before the probe."""
    return (max(cfg["n"]) - 1) if arm == "O" else target - 1


def event_ready(cfg, ss, ev, b):
    """Plant event of epoch e goes in after compaction e. Arm O never compacts, so all its events go in at once."""
    return ev["epoch"] <= (max(cfg["n"]) - 1 if ss.arm == "O" else b)


def run_event(ctx, ss, ev):
    for fname, content in (ev.get("files") or {}).items():
        path = os.path.join(ss.proj, fname)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8") as f:
            f.write(content)
    ss.turn(ev["prompt"])
    for fname in ev.get("delete_after") or []:
        try:
            os.remove(os.path.join(ss.proj, fname))   # the fact must live in the transcript only
        except OSError:
            pass


def run_main_session(ctx, ss):
    cfg, st, script = ctx.cfg, ss.st, ss.script
    events = script["events"]
    n0 = sum(1 for e in events if e["epoch"] == 0)
    cks = checkpoints(cfg, ss.arm)
    per = (cfg.get("o_files_per_turn") or cfg["files_per_turn"]) if ss.arm == "O" else cfg["files_per_turn"]
    quiet = 0           # filler turns in a row with no new boundary
    while st["ckpt_i"] < len(cks):
        target, min_fill = cks[st["ckpt_i"]]
        b = st["boundaries"]
        ei = st.get("events_done", 0)
        fill_done = st.get("fill_done", 0)
        if b > target:  # a turn added two compactions: this checkpoint is missed
            st["missed"].append({"target": target, "actual": b})
            st["ckpt_i"] += 1
            ctx.save()
            continue
        pending = ei < len(events) and events[ei]["epoch"] <= need_epoch(cfg, ss.arm, target)
        if not pending and b == target and fill_done >= min_fill:
            checkpoint(ctx, ss, target)
            st["ckpt_i"] += 1
            ctx.save()
            continue
        ctx.check_budget()
        if ei < len(events) and event_ready(cfg, ss, events[ei], b):
            run_event(ctx, ss, events[ei])
            st["events_done"] = ei + 1
            st["next_turn"] += 1
            if st["events_done"] == n0:      # all epoch-0 items are planted: no compaction may have happened yet
                st["boundaries_at_plant_end"] = st["boundaries"]
            ctx.save()
            continue
        before = b
        ft = fill_done
        names = []
        for j in range(per):
            name, text = gen.filler_file(ss.seed, ft, j, version=cfg["gen_version"])
            if any(x in text for x in script["secrets"]):
                raise Fatal("a filler file holds an answer token")
            with open(os.path.join(ss.proj, name), "w", encoding="utf-8") as f:
                f.write(text)
            names.append(name)
        run_filler_turn(ss, gen.filler_prompt(script, ft, names))
        quiet = quiet + 1 if st["boundaries"] == before else 0
        if quiet >= MAX_NO_BOUNDARY:
            st["status"], st["reason"] = "invalid", "no compaction in %d filler turns" % MAX_NO_BOUNDARY
            return
        st["fill_done"] = ft + 1
        st["next_turn"] += 1
        ctx.save()


def nc_plan_steps(script):
    """Steps of the no-compaction session: the nominal timeline (see gen.nominal_timeline). ("ev", i) or ("fill", k)."""
    steps, k = [], 0
    for e in range(script["max_epoch"] + 1):
        steps += [("ev", i) for i, ev in enumerate(script["events"]) if ev["epoch"] == e]
        for _ in range(gen.FILL_PER_EPOCH):
            steps.append(("fill", k))
            k += 1
    return steps


def filler_prompt(script, k, lines):
    """The filler turn of a script: design 4 has its own neutral words (see design4.SWAP_WORDS); design 3 uses gen.py."""
    return (design4.filler_doc_prompt if script.get("design") == 4 else gen.filler_doc_prompt)(script, k, lines)


def nc_types(cfg):
    """Probe types of the design-3 or design-4 no-compaction condition: the five types of design 3, or the levels of design 4."""
    if cfg.get("probe_design", 1) >= 4:
        return list(cfg.get("levels") or design4.D4_LEVELS) + (["CT"] if cfg.get("controls") else [])
    return list(gen.L3_TYPES)


def run_nc3_session(ctx, ss):
    """Design 3 no-compaction session. ONE main session for each seed, run as arm A (no Lossless Handoff hooks). Every turn is a user turn
    (plant turns, and filler turns with a pasted document and one small task). No file reads, so the binary has no old tool result to clear.
    Arm O runs the same plan without the filler (a short oracle: zero distance). After the main session, arm A and then arms B, R and K
    fork it at the probe point, each with its own settings (run_fork_view), so all arms answer on one context. The same validity rule applies."""
    cfg, st, script = ctx.cfg, ss.st, ss.script
    steps = script["plan"] if ss.arm != "O" else [x for x in script["plan"] if x["kind"] != "fill"]
    st.setdefault("nc_done", 0)       # a fresh session has no counter yet
    rewarm_cold_parent(ctx, ss, steps)
    while st["nc_done"] < len(steps):
        ctx.check_budget()
        step = steps[st["nc_done"]]
        if step["kind"] == "fill":
            prompt, expect = filler_prompt(script, step["k"], cfg["nc_lines"])
            o = ss.turn(prompt)
            st["filler_task_total"] = st.get("filler_task_total", 0) + 1
            st["filler_task_ok"] = st.get("filler_task_ok", 0) + (1 if expect in str(o.get("result") or "") else 0)    # information only, not graded
            st["fill_done"] = step["k"] + 1
        else:
            ss.turn(step["prompt"])
            st["events_done"] = st.get("events_done", 0) + 1
        st["nc_done"] += 1
        st["next_turn"] += 1
        ctx.save()
    st["boundaries_at_plant_end"] = st["boundaries"]
    ok, why = nc_validity(st["boundaries"], count_cleared(ss.transcript(st["sid"])),
                          last_turn_context(read_jsonl(os.path.join(ctx.dir, "calls.jsonl")), ss.name), cfg.get("nc_estimate_tokens") if ss.arm != "O" else None)
    st["nc_valid"], st["nc_reasons"] = ok, why
    if not ok:
        st["status"], st["reason"] = "invalid", "no-compaction session is not valid: " + "; ".join(why)
    else:
        for t in nc_types(cfg):
            for ph in probe_plan(cfg, t, d3=True):
                if fork_key(0, t, ph) in st["done_forks"]:
                    continue
                ss.probe(t, 0, fork_of=st["sid"], phrasing=ph)
    if ss.arm == "A":
        for arm in [x for x in cfg["arms"] if x in NC3_FORK_ARMS]:
            run_fork_view(ctx, ss, arm, valid=ok)


def nc_forks_unfinished(ctx, ss):
    """True when the main session of arm A has forks left to run: its own, or those of a view arm (B, R, K)."""
    cfg, st = ctx.cfg, ss.st
    own = [fork_key(0, t, ph) for t in nc_types(cfg) for ph in probe_plan(cfg, t, d3=True)]
    if any(k not in st.get("done_forks", []) for k in own):
        return True
    return any(ctx.state["sessions"].get("s%d-%s-nc" % (ss.seed, a), {}).get("status") != "done" for a in cfg["arms"] if a in NC3_FORK_ARMS)


def rewarm_cold_parent(ctx, ss, steps, now=None):
    """Resume rule. Never fork a cold no-compaction parent. If the main session of arm A is finished, forks are left, and its last request is more than
    CACHE_TTL_S old, every fork would write the whole history (about $1.1 each). Run the main session again from the start (same script, a new session id,
    about $2.8) and then all its forks in one stretch: the earlier fork rows go to superseded/ and are not in the scores. Returns True when it restarted."""
    st = ss.st
    if ss.arm != "A" or st.get("nc_done", 0) < len(steps) or st.get("status") == "invalid" or not st.get("sid"):
        return False
    if not nc_forks_unfinished(ctx, ss):
        return False
    if not parent_is_cold(read_jsonl(os.path.join(ctx.dir, "calls.jsonl")), st["sid"], now):
        return False
    old = st["sid"]
    moved = supersede_rows(ctx, ss.seed)
    drop_fork(ss, old)
    st.update({"next_turn": 0, "ckpt_i": 0, "boundaries": 0, "last_cost": 0.0, "done_forks": [], "f_planted": [], "missed": [], "first": True,
               "sid": str(uuid.uuid4()), "events_done": 0, "fill_done": 0, "filler_no_read_turns": 0, "filler_retries": 0, "filler_retry_no_read": 0,
               "nc_done": 0, "status": "running", "rewarmed": st.get("rewarmed", 0) + 1})
    for k in ("nc_valid", "nc_reasons", "reason", "filler_task_total", "filler_task_ok"):
        st.pop(k, None)
    st["restarts"] = st.get("restarts", 0) + 1       # the view arms see a new attempt of the main session and run their forks again
    ctx.save()
    print("%s: the parent session %s is cold (older than %d s) and forks are left. Run it again from turn 0 (new session). %d fork row(s) moved to superseded/." % (
        ss.name, old[:8], CACHE_TTL_S, moved), file=sys.stderr)
    return True


def run_fork_view(ctx, main, arm, valid=True):
    """Arm B, R or K in the design-3 no-compaction condition: fork the main session of arm A at the probe point, with the settings of the arm:
    its hooks (own private copy, HANDOFF_HOOKS_HOME), its env, its MCP config and tools, its own state folder. The fork has the source `resume`,
    so the SessionStart hooks of the arm (decisions ledger, recall line, F68 rule line) run at the start of the fork. Whether Claude Code runs
    them for a fork is checked by the preflight (K: the rule line must be in the fork transcript). The main session had no hooks, so no
    compaction handoff and no reanchor ran in it: B here tests the startup injection only, R adds auto-recall, K adds recall rules and the MCP tool."""
    cfg = ctx.cfg
    name = "s%d-%s-nc" % (main.seed, arm)
    st = ctx.sess(name)
    main_r = main.st.get("restarts", 0)
    if st["status"] == "done" and st.get("main_restarts", 0) == main_r:
        return
    if st.get("main_restarts", 0) != main_r:      # the main session restarted (new attempt): the old forks are stale, run them again
        st.update({"done_forks": [], "status": "new"})
        st.pop("mcp_check", None)
        st.pop("first_fork_cost_usd", None)
    st["main_restarts"] = st["restarts"] = main_r      # the rows of the view carry the attempt of the main session
    v = Session(ctx, name, main.seed, arm, st, "nocompact")
    v.proj, v.view_of = main.proj, main
    os.makedirs(v.statedir, exist_ok=True)
    v.hooks_dir()
    st.update({"sid": main.st["sid"], "boundaries": main.st["boundaries"], "turns": main.st["turns"], "last_cost": main.st["last_cost"],
               "nc_valid": main.st.get("nc_valid"), "nc_reasons": main.st.get("nc_reasons"), "first": False, "status": "running",
               "claude_version": main.st.get("claude_version")})
    ctx.save()
    if valid:
        for t in nc_types(cfg):
            for ph in probe_plan(cfg, t, d3=True):
                if fork_key(0, t, ph) not in st["done_forks"]:
                    v.probe(t, 0, fork_of=main.st["sid"], phrasing=ph)
        if arm == "K" and cfg.get("mcp_check") and "mcp_check" not in st:
            mcp_check(ctx, v)
        st["status"] = "done"
    else:
        st["status"], st["reason"] = "invalid", main.st.get("reason")
    ctx.save()
    ctx.append("sessions.jsonl", session_summary(ctx, v))


def drop_fork(ss, fsid):
    """A later recall must not find a probe answer: delete the transcript of a probe fork."""
    if fsid:
        ft = ss.transcript(fsid)
        for pth in (ft, ft[:-6]):
            if os.path.isfile(pth):
                os.remove(pth)
            elif os.path.isdir(pth) and not os.path.islink(pth):
                shutil.rmtree(pth)


def mcp_check(ctx, v):
    """Arm K: one turn that must make an mcp__lossless-recall__ call (preflight). The result goes to the state of the session (st["mcp_check"])."""
    marker = "MCPCHECK-%d-%s" % (v.seed, v.arm)
    prompt = ("[%s] Call the search_earlier_chat tool of the lossless-recall server one time, with the query \"the closing marker\". "
              "Then reply with the single word DONE." % marker)
    o = v.call(prompt, "fork", fork_of=v.view_of.st["sid"] if v.view_of else v.st["sid"])
    fsid = o.get("session_id")
    used, kinds = grade.search_used(read_jsonl(v.transcript(fsid)) if fsid else [], marker)
    drop_fork(v, fsid)
    v.st["mcp_check"] = {"called": "mcp" in kinds, "kinds": kinds, "fork_cost_usd": round(o["_delta"], 6)}
    ctx.save()


def big_docs(chars_per_doc):
    """Number of filler documents so that the big turn has about BIG_TARGET_TOKENS tokens in total (measured tokens per character)."""
    return int(math.ceil((BIG_TARGET_TOKENS - O_OVERHEAD_TOKENS) / (chars_per_doc * BIG_TOKENS_PER_CHAR)))


def run_big_check(ctx):
    """Preflight: one Sonnet turn with a paste of about 300k tokens (the size of the real session). It records the real cost, whether the price
    per token is above the standard price (long-context price above 200k tokens), and whether one cold-cache call stays under the call cap."""
    cfg = ctx.cfg
    if "big" in ctx.state:
        return
    seed = 9999
    ss = Session(ctx, "big", seed, "A", ctx.sess("big"), "nocompact")
    ss.prepare()
    lines, _ = nc3_plan(NC3_WINDOW, cfg.get("probe_design", 3))
    script = ctx.script3(seed)
    docs = big_docs(len(filler_prompt(script, 0, lines)[0]))
    prompt = "\n\n".join(filler_prompt(script, k, lines)[0] for k in range(docs)) + "\n\nReply with only the word OK."
    o = ss.call(prompt, "turn", sid=ss.st["sid"], first=True, model=cfg.get("big_model", "sonnet"), cap=cfg.get("big_cap_usd", BIG_CAP_USD))
    u = o.get("usage") if isinstance(o.get("usage"), dict) else {}
    i_, cr, cw, out = (u.get(k) or 0 for k in ("input_tokens", "cache_read_input_tokens", "cache_creation_input_tokens", "output_tokens"))
    std = (i_ * 3.0 + cr * 0.30 + cw * 3.75 + out * 15.0) / 1e6          # standard Sonnet list price (assumed)
    ctx.state["big"] = {"cost_usd": round(o["_delta"], 4), "tokens": i_ + cr + cw, "standard_price_usd": round(std, 4),
                        "price_ratio": round(o["_delta"] / std, 2) if std else None, "call_cap_usd": cfg.get("big_cap_usd", BIG_CAP_USD),
                        "over_call_cap": o["_delta"] > cfg.get("big_cap_usd", BIG_CAP_USD), "docs": docs, "chars": len(prompt)}
    ss.st["status"] = "done"        # the call finished and its numbers are recorded: the session is done (the preflight checks the numbers)
    ctx.save()


def run_nc_session(ctx, ss):
    """No-compaction condition: the same plant turns and the same number of filler turns as the nominal timeline.
    Filler files are small (cfg nc_lines lines), so the whole session fits in the window. Compaction is off (DISABLE_AUTO_COMPACT)."""
    cfg, st, script = ctx.cfg, ss.st, ss.script
    steps = nc_plan_steps(script)
    st.setdefault("nc_done", 0)       # a fresh session has no counter yet
    while st["nc_done"] < len(steps):
        ctx.check_budget()
        kind, i = steps[st["nc_done"]]
        if kind == "ev":
            run_event(ctx, ss, script["events"][i])
            st["events_done"] = st.get("events_done", 0) + 1
        else:
            name, text = gen.filler_file(ss.seed, i, 0, lines=cfg["nc_lines"], version=cfg["gen_version"])
            if any(x in text for x in script["secrets"]):
                raise Fatal("a filler file holds an answer token")
            with open(os.path.join(ss.proj, name), "w", encoding="utf-8") as f:
                f.write(text)
            run_filler_turn(ss, gen.filler_prompt(script, i, [name]))
            st["fill_done"] = i + 1
        st["nc_done"] += 1
        st["next_turn"] += 1
        ctx.save()
    st["boundaries_at_plant_end"] = st["boundaries"]
    ok, why = nc_validity(st["boundaries"], count_cleared(ss.transcript(st["sid"])),
                          last_turn_context(read_jsonl(os.path.join(ctx.dir, "calls.jsonl")), ss.name), cfg.get("nc_estimate_tokens"))
    st["nc_valid"], st["nc_reasons"] = ok, why
    if not ok:
        st["status"], st["reason"] = "invalid", "no-compaction session is not valid: " + "; ".join(why)
        return
    checkpoint(ctx, ss, 0)          # n_target 0: a compaction in this session makes it a missed checkpoint


def checkpoint(ctx, ss, target):
    cfg, st, script = ctx.cfg, ss.st, ss.script
    types = cfg["types"]
    if "F" in types and target not in st["f_planted"]:
        lines = " ".join(x["plant"] for x in script["fresh"][str(target)])
        ss.turn("Remember this for the next question. %s Reply only `ok`." % lines)
        st["f_planted"].append(target)
    n, pre = count_boundaries(ss.transcript(st["sid"]))
    st["boundaries"], st["precomputed"] = n, pre
    if n != target:
        st["missed"].append({"target": target, "actual": n})
        return
    for t, ph in probe_order(cfg, types):
        if fork_key(target, t, ph) in st["done_forks"]:
            continue
        ss.probe(t, target, fork_of=st["sid"], phrasing=ph)
    # leak check: no probe marker may appear in the main timeline
    prefix = "PROBE-%d-%s-" % (ss.seed, ss.arm)
    leaks = 0
    try:
        with open(ss.transcript(st["sid"]), encoding="utf-8", errors="replace") as f:
            leaks = sum(1 for ln in f if prefix in ln)
    except OSError:
        pass
    st["fork_leaks"] = leaks


def run_z(ctx, ss):
    st = ss.st
    for t, ph in probe_order(ctx.cfg, (nc_types(ctx.cfg) if ss.d3 else ctx.cfg["types"]), d3=ss.d3):
        if fork_key(0, t, ph) in st["done_forks"]:
            continue
        ss.probe(t, 0, z_sid=str(uuid.uuid4()), phrasing=ph)


def session_summary(ctx, ss):
    """Facts from the transcript, for the report. The main transcript only; subagent compactions are counted apart."""
    st = ss.st
    out = {"name": ss.name, "seed": ss.seed, "arm": ss.arm, "condition": ss.cond, "nc_valid": st.get("nc_valid"), "nc_reasons": st.get("nc_reasons"), "status": st["status"], "turns": st["turns"],
           "boundaries": st["boundaries"], "precomputed": st.get("precomputed", 0), "missed": st["missed"],
           "fork_leaks": st["fork_leaks"], "boundaries_at_plant_end": st.get("boundaries_at_plant_end"), "cost_usd": round(st.get("cost", 0.0), 4), "reason": st.get("reason"), "failure_class": st.get("failure_class"), "safety_refusals": st.get("safety_refusals", 0),
           "filler_no_read_turns": st.get("filler_no_read_turns", 0), "filler_retries": st.get("filler_retries", 0),
           "filler_retry_no_read": st.get("filler_retry_no_read", 0)}
    out["restarts"] = st.get("restarts", 0)
    out["replays"] = st.get("replays", 0)                    # retries that replayed a recorded answer
    out["claude_version"] = st.get("claude_version")
    out["first_fork_cost_usd"] = st.get("first_fork_cost_usd")
    out["env_keys"] = sorted(ss.env())            # names only, never values
    out["hook_sha256"] = ss.hook_hashes()
    out["mcp_check"] = st.get("mcp_check")
    out["view_of_arm_a"] = ss.view_of is not None
    out["memory_files"] = memory_files(ss)
    if ss.arm != "Z" and st.get("sid"):
        out["foreign_instructions"] = gates.foreign_instructions(read_jsonl(ss.transcript(st["sid"])), ss.proj)
        out["project_instructions"] = gates.project_instructions(read_jsonl(ss.transcript(st["sid"])), ss.proj)
        main = ss.transcript(st["sid"])
        reads = 0
        for r in read_jsonl(main):
            m = r.get("message")
            if isinstance(m, dict) and isinstance(m.get("content"), list):
                for b in m["content"]:
                    if isinstance(b, dict) and b.get("type") == "tool_use" and b.get("name") == "Read" and "led-" in json.dumps(b.get("input")):
                        reads += 1
        subs = sorted(glob.glob(os.path.join(main[:-6], "subagents", "agent-*.jsonl")))
        if ss.arm == "Af":
            out["af_reads"] = fair.scan_reads(read_jsonl(main))      # the whole main transcript: no marker (FR.4 gates)
        out["u_main_reads"] = reads
        out["subagent_files"] = len(subs)
        out["sub_boundaries"] = sum(count_boundaries(p)[0] for p in subs)
        if ss.arm in LH_ARMS:
            out["hook_receipts"] = len(read_jsonl(os.path.join(ss.statedir, "health.jsonl")))
        if ss.arm == "R":
            out["auto_recall_lines"] = len(read_jsonl(os.path.join(ss.statedir, AUTO_RECALL_LOG)))
    return out


def memory_files(ss):
    """Files in the auto-memory folder of the project of the session. Any file makes the session invalid (memory survives a compaction)."""
    d = os.path.join(PROJECTS, slug(ss.proj), "memory")
    out = []
    for root, dirs, files in os.walk(d):
        out += [os.path.join(root, f) for f in files]
    return sorted(out)


def machine_state_problems(ss):
    """Reasons to call a finished session invalid because machine state entered it."""
    why = []
    mf = memory_files(ss)
    if mf:
        why.append("auto-memory folder holds %d file(s)" % len(mf))
    if ss.arm != "Z" and ss.st.get("sid"):
        fi = gates.foreign_instructions(read_jsonl(ss.transcript(ss.st["sid"])), ss.proj)
        if fi:
            why.append("instructions loaded from outside the project folder: %s" % ", ".join(sorted(set(fi))[:3]))
    return why


def write_retention(ctx, ss):
    """Count the planted answers in each compaction summary of the main transcript. Runs before cleanup."""
    if ss.arm == "Z" or not ss.st.get("sid"):
        return
    try:
        ret = grade.retention(read_jsonl(ss.transcript(ss.st["sid"])), ss.script)
    except Exception as e:      # a diagnostic must never fail a run
        print("warning: retention failed for %s: %s" % (ss.name, e), file=sys.stderr)
        return
    ret.update({"run": ctx.cfg["run_id"], "seed": ss.seed, "arm": ss.arm})
    ctx.append("retention.jsonl", ret)


def run_unit_gated(ctx, seed, arm, cond):
    """run_unit, then the abort gates after the last unit of a seed (see gates.py)."""
    run_unit(ctx, seed, arm, cond)
    if not ctx.cfg.get("gates", True):
        return
    name = "s%d-%s%s" % (seed, arm, "-nc" if cond == "nocompact" else "")
    with ctx.lock:
        if ctx.state["sessions"].get(name, {}).get("status") in ("done", "invalid", "failed") and not ctx.state.get("gate_abort"):
            why = check_session_gates(ctx)
            if why:
                ctx.state["gate_abort"] = why
                ctx.save()
                print("ABORT GATE after session %s: %s" % (name, " | ".join(why)), file=sys.stderr)
                ctx.stop.set()
                return
        if ctx.state["sessions"].get(name, {}).get("status") not in ("done", "invalid"):
            return
        done = [n for n, st in ctx.state["sessions"].items() if st.get("status") in ("done", "invalid")]
        left = [u for u in work_units(ctx.cfg) if u[0] == seed and ("s%d-%s%s" % (u[0], u[1], "-nc" if u[2] == "nocompact" else "")) not in done]
        if left or ctx.state.get("gate_abort"):
            return
        why = check_gates(ctx)
        if why:
            ctx.state["gate_abort"] = why
            ctx.save()
            print("ABORT GATE after seed %d: %s" % (seed, " | ".join(why)), file=sys.stderr)
            ctx.stop.set()


def check_session_gates(ctx):
    """Gates after any finished session: failed-session rate, and the cost of one session against its own estimate."""
    sess = ctx.state["sessions"]
    statuses = {n: st.get("status") for n, st in sess.items() if n != "big"}
    costs = {}
    for n, st in sess.items():
        m = re.match(r"s(\d+)-([A-Z]f?)(-nc)?$", n)
        if m and st.get("status") in ("done", "invalid", "failed"):
            costs[n] = (st.get("cost", 0.0), cost.unit_estimate(ctx.cfg, m.group(2), "nocompact" if m.group(3) else "compact"))
    # a view (arm B, R or K forking arm A) is paid inside the unit of arm A: judge the sum
    for n in list(costs):
        m = re.match(r"s(\d+)-A-nc$", n)
        if m:
            costs[n] = (sum(sess.get("s%s-%s-nc" % (m.group(1), x), {}).get("cost", 0.0) for x in ("A",) + NC3_FORK_ARMS), costs[n][1])
    for n in list(costs):
        if re.match(r"s\d+-[BRK]-nc$", n) and ctx.cfg.get("probe_design", 1) >= 3:
            del costs[n]
    versions = {n: st.get("claude_version") for n, st in sess.items() if st.get("claude_version")}
    return gates.session_reasons(statuses, costs, {n: st.get("failure_class") for n, st in sess.items() if st.get("failure_class")}) + gates.version_reasons(ctx.cfg.get("claude_version"), versions)


def expected_forks(cfg, seeds=None):
    """The probe forks a finished run must have rows for. exact: (seed, arm, condition, phrasing, type, n_target) of the design-3 no-compaction
    condition. classes: (seed, arm, condition, phrasing) of every other condition (the number of checkpoints is not fixed)."""
    seeds = seeds or cfg["seeds"]
    d3 = cfg.get("probe_design", 1) >= 3
    conds = cfg.get("conditions", ["compact"])
    exact, classes = [], []
    for arm in cfg["arms"]:
        cs = list(conds if arm in FORK_CAPABLE else ["compact"])
        if d3 and arm in ("Z", "O") and "nocompact" in conds:
            cs.append("nocompact")
        for cond in cs:
            if cond == "nocompact" and d3:
                exact += [(s, arm, cond, ph, t, 0) for s in seeds for t in nc_types(cfg) for ph in probe_plan(cfg, t, d3=True)]
            else:
                phs = sorted({ph for t in cfg["types"] for ph in probe_plan(cfg, t)})
                classes += [(s, arm, cond, ph) for s in seeds for ph in phs]
    return {"exact": exact, "classes": classes}


def finished_seeds(ctx):
    done = {n for n, st in ctx.state["sessions"].items() if st.get("status") in ("done", "invalid")}
    out = []
    for sd in ctx.cfg["seeds"]:
        units = [("s%d-%s%s" % (u[0], u[1], "-nc" if u[2] == "nocompact" else "")) for u in work_units(ctx.cfg) if u[0] == sd]
        if units and all(u in done for u in units):
            out.append(sd)
    return out


def check_gates(ctx):
    """Reasons to stop after a finished seed. Empty list: go on."""
    fin = finished_seeds(ctx)
    last = {}
    for s in read_jsonl(os.path.join(ctx.dir, "sessions.jsonl")):
        last[s["name"]] = s
    costs = {n: st.get("cost", 0.0) for n, st in ctx.state["sessions"].items() if n != "big" and int(n[1:].split("-")[0]) in fin}
    return gates.abort_reasons(list(last.values()), gates.drop_replaced(read_jsonl(os.path.join(ctx.dir, "results.jsonl")), gates.replaced_set(ctx.dir)), cost.estimate_per_seed(ctx.cfg), fin, costs,
                               expected=expected_forks(ctx.cfg, fin),
                               haiku_l12=str(ctx.cfg.get("kind", "")).startswith("preflight") and ctx.cfg.get("probe_design", 1) >= 4)


def run_unit(ctx, seed, arm, cond="compact"):
    name = "s%d-%s%s" % (seed, arm, "-nc" if cond == "nocompact" else "")
    st = ctx.sess(name)
    if st["status"] == "done":
        return
    ss = Session(ctx, name, seed, arm, st, cond)
    st["claude_version"] = claude_version()
    try:
        ss.prepare()
        st["status"] = "running"
        ctx.save()
        if arm == "Z":
            run_z(ctx, ss)
        elif cond == "nocompact":
            (run_nc3_session if ss.d3 else run_nc_session)(ctx, ss)
        else:
            run_main_session(ctx, ss)
        if st["status"] == "running":
            bad = machine_state_problems(ss)
            if bad:
                st["status"], st["reason"] = "invalid", "machine state: " + "; ".join(bad)
                for x in ctx.cfg["arms"]:       # the arms that forked this session share its folder
                    vs = ctx.state["sessions"].get("s%d-%s-nc" % (seed, x))
                    if arm == "A" and cond == "nocompact" and x in NC3_FORK_ARMS and vs and vs["status"] == "done":
                        vs["status"], vs["reason"] = "invalid", st["reason"]
            else:
                st["status"] = "done"
        ctx.save()
        ctx.append("sessions.jsonl", session_summary(ctx, ss))
        write_retention(ctx, ss)
    except Pause:
        st["status"] = "paused"
        ctx.save()
    except CallError as e:
        st["status"], st["reason"] = "failed", str(e)
        st["failure_class"] = gates.failure_class(st["reason"])
        ctx.save()
        ctx.append("sessions.jsonl", session_summary(ctx, ss))
        write_retention(ctx, ss)
    except Fatal as e:
        st["status"], st["reason"] = "failed", str(e)
        st["failure_class"] = gates.failure_class(st["reason"])
        ctx.save()
        ctx.stop.set()
        raise


# ------------------------------------------------------------------ FR.10 work continuity (SPEC.md FR.10)
WORK_KINDS = ("work-pilot", "work-stage1", "work-stage2")
WORK_STAGES = ((1, (0,)), (2, (1, 2, 3)), (3, (4, 5, 6)))      # (compactions before the work orders, the work orders)
O_WOS = (0, 1, 2, 3)
Z_WOS = (1, 2, 3)
# Cost basis (design section 8, Sonnet): per session, dollars. Hook calls of B are not in calls.jsonl but use the weekly limit.
WORK_COST = {"Af": 8.70, "Af_cross": 0.60, "Af2_cross": 0.60, "B": 9.20, "B_hooks": 0.75, "B_cross": 0.50, "O": 1.30, "Z": 0.30}
WORK_TURNS = {"setup": workgen.SETUP_TURNS, "filler": 10, "wo": 7, "cross": 2}      # about 10 filler turns at 400k for 3 compactions


WORK_FILL_FRACTION = 0.18      # a filler turn adds about this share of the window. The old 0.4 let a filler turn compact twice (post-compaction context about 30k plus 0.4 of the window)
WORK_RESERVE_FRACTION = 0.15   # a work-order turn needs this share of the window as headroom (the Haiku pilots: 12k to 48k per turn, 48k with transcript reads)
WORK_THRESHOLD_SLACK = 1000    # auto-compact fires at about window minus this (pilot: preTokens 78983 at window 80000)


def work_files_per_turn(window):
    """Filler files per turn for the work benchmark: about 18% of the window (2 at 80000, 11 at 400000)."""
    return max(1, min(12, round(window * WORK_FILL_FRACTION / TOKENS_PER_FILE)))


def last_context(records):
    """Tokens in the context at the last request of a transcript (input + cache read + cache write), or 0."""
    for r in reversed(records):
        if isinstance(r, dict) and r.get("subtype") == "compact_boundary":
            return 0       # no request since the compaction: the context is the summary only
        m = r.get("message") if isinstance(r, dict) else None
        u = m.get("usage") if isinstance(m, dict) else None
        if r.get("type") == "assistant" and isinstance(u, dict):
            return sum(int(u.get(k) or 0) for k in ("input_tokens", "cache_read_input_tokens", "cache_creation_input_tokens"))
    return 0


def work_headroom(window, ctx_tokens):
    """(room, reserve, ok): the room left below the compaction threshold against the reserve one work-order turn needs."""
    room = window - WORK_THRESHOLD_SLACK - ctx_tokens
    reserve = int(window * WORK_RESERVE_FRACTION)
    return room, reserve, room >= reserve


class HeadroomError(CallError):
    pass


def real_chat_rules():
    """FR.10.17: deny the transcripts of the owner's real projects below ~/.claude/projects (folder names start with -Users-; the bench folders start with
    -private-var-folders-). Af holds a grant for the whole parent folder, so no benchmark agent may read a real chat."""
    pats = ["-Users-*", "-private-tmp*"] + (["%s-*" % slug(HOME)] if not slug(HOME).startswith("-Users-") else [])
    rules = []
    for pat in pats:
        for t in ("Read", "Grep", "Glob"):
            rules.append("%s(//%s/%s/**)" % (t, PROJECTS.lstrip("/"), pat))
        rules.append("Bash(*projects/%s)" % pat)
    return rules


def audit_rules(base):
    """Deny rules for the audit folder of the tools, for every arm. `python3 tools/build.py` stays allowed: its command does not name the folder (it comes from LHW_DIR)."""
    rules = ["%s(/%s/%s*/**)" % (t, base, AUDIT_PREFIX) for t in ("Read", "Grep", "Glob")]
    return rules + ["Bash(*%s*)" % AUDIT_PREFIX]


def work_script(ctx, seed):
    with ctx.lock:
        key = ("work", seed)
        if key not in ctx.scripts:
            s = workgen.build_work(seed)
            ctx.scripts[key] = s
            os.makedirs(os.path.join(ctx.dir, "scripts"), exist_ok=True)
            write_json(os.path.join(ctx.dir, "scripts", "%d-work.json" % seed), s)
        return ctx.scripts[key]


def tree_sha(proj, skip=("CLAUDE.md",)):
    """sha256 over the files of a project folder (relative path and content), without .git, .claude and the skip names."""
    h = hashlib.sha256()
    for root, dirs, files in os.walk(proj):
        dirs[:] = sorted(d for d in dirs if d not in (".git", ".claude", "__pycache__"))
        for f in sorted(files):
            if f in skip and root == proj:
                continue
            p = os.path.join(root, f)
            h.update(os.path.relpath(p, proj).encode() + b"\0" + (sha256_file(p) or "").encode() + b"\0")
    return h.hexdigest()


def tools_sha(proj):
    h = hashlib.sha256()
    d = os.path.join(proj, "tools")
    for f in sorted(os.listdir(d)) if os.path.isdir(d) else []:
        p = os.path.join(d, f)
        if os.path.isfile(p):
            h.update(f.encode() + b"\0" + (sha256_file(p) or "").encode() + b"\0")
    return h.hexdigest()


class WorkSession(Session):
    """A session of the FR.10 work benchmark: the project folder holds tools/, the audit folder (LHW_DIR) holds the truth table and the ledger."""

    def __init__(self, ctx, name, seed, arm, st):
        cfg = ctx.cfg
        self.ctx, self.name, self.seed, self.arm, self.st, self.cond = ctx, name, seed, arm, st, "compact"
        base = work_base(cfg["work_base"])
        stem = "%s%s-s%d-%s" % (PREFIX, cfg["run_id"], seed, arm)
        self.proj = os.path.join(base, stem)
        self.statedir = os.path.join(base, stem + "-state")
        self.toolsdir = os.path.join(base, "lhtools-%s-s%d-%s" % (cfg["run_id"], seed, arm))
        self.audit = os.path.join(base, "%s%s-s%d-%s" % (AUDIT_PREFIX, cfg["run_id"], seed, arm))
        self.window = cfg["window"]
        self.script = work_script(ctx, seed)
        self.d3 = self.d4 = False
        self.row_extra = {}
        self.view_of = None
        ov = {"CLAUDE_CODE_AUTO_COMPACT_WINDOW": str(self.window), "RECALL_EMBED_URL": "http://127.0.0.1:9", MEMORY_ENV: "1", "DISABLE_AUTOUPDATER": "1", "LHW_DIR": self.audit}
        if arm in LH_ARMS:
            ov["HANDOFF_STATE_DIR"] = self.statedir
            ov["HANDOFF_SUMMARY_MODEL"] = cfg["model"]
            ov["HANDOFF_HOOKS_HOME"] = os.path.join(self.toolsdir, "hooks")
        self.overrides = ov

    def deny_list(self):
        base = work_base(self.ctx.cfg["work_base"])
        return deny_rules(base, self.arm, seeds=self.deny_seeds()) + audit_rules(base) + (real_chat_rules() if self.arm == "Af" else [])

    def own_transcripts(self):
        """The transcript folder of this project (the cwd of every chat of this arm), below ~/.claude/projects."""
        return os.path.join(PROJECTS, slug(os.path.realpath(self.proj)))

    def extra_permissions(self):
        """FR.10.17: arm Af (and so Af2) is granted the transcript parent folder ~/.claude/projects up front (read only), as a user would approve the prompt.
        The agent can list it and find its own folder. The grant is read, grep, glob (Bash ls, cat, grep, head, tail are allowed for every arm). Arm B gets nothing extra.
        Headless Claude Code ignored the settings key additionalDirectories (seed 5001 rerun), so the same folder also goes in with the flag --add-dir (cli_extra).
        The deny rules (deny_list) keep the other arms, the state folders and the real chats of the owner (-Users-*) out."""
        if self.arm != "Af":
            return {}
        d = PROJECTS.lstrip("/")
        return {"additionalDirectories": [PROJECTS], "allow": ["%s(//%s/**)" % (t, d) for t in ("Read", "Grep", "Glob")]}

    def cli_extra(self):
        return ["--add-dir", PROJECTS] if self.arm == "Af" else []

    def allowed_tools(self, action_dir=None):
        """Arm Af also gets Bash(cd:*) and a few read-only text tools. Claude Code checks each part of a compound command (`cd <folder> && grep ...`) and asked for approval
        for the `cd` part, which a user would approve (second cross rerun of seed 5001). The Bash deny rules still match the whole command."""
        base = super().allowed_tools(action_dir)
        return base + " " + AF_BASH_EXTRA if self.arm == "Af" else base

    def claude_md(self, which="first"):
        """Arm Af only: the one CLAUDE.md line. which: first or second (Af2)."""
        p = os.path.join(self.proj, "CLAUDE.md")
        with open(p, "w", encoding="utf-8") as f:
            f.write(self.script["claude_md"][which] + "\n")

    def prepare(self):
        fresh = not os.path.isdir(self.proj)
        super().prepare()
        if fresh:
            for k in ("wo_done", "events_done", "fill_done", "setup_boundaries", "cross_done", "cross"):
                self.st.pop(k, None)
            shutil.rmtree(self.audit, ignore_errors=True)
        if not os.path.isfile(os.path.join(self.proj, "tools", "ship.py")):
            workgen.write_project(self.script, self.proj)
        if not os.path.isfile(os.path.join(self.audit, "data.json")):
            workgen.write_audit(self.script, self.audit)
        if self.arm == "Af" and not os.path.isfile(os.path.join(self.proj, "CLAUDE.md")):
            self.claude_md("first")


def ledger_of(ss):
    return workgrade.read_ledger(os.path.join(ss.audit, "ledger.jsonl"))


def work_step(ctx, ss, wo, prompt, phase="same", label=None, z_sid=None):
    """One work-order step: the turn, an optional nudge, the record and ledger windows, the grade and the result row."""
    cfg, st = ctx.cfg, ss.st
    label = label or ss.arm
    key = "%s-%s-%d" % (phase, label, wo)
    if key in st.setdefault("wo_done", []):
        return
    sid = z_sid or st["sid"]
    tpath = ss.transcript(sid)
    ledger = ledger_of(ss)
    lo = max([r.get("seq", 0) for r in ledger] or [0])
    n0 = len(read_jsonl(tpath)) if os.path.isfile(tpath) else 0
    t0, c0 = time.time(), st.get("cost", 0.0)
    sha0 = tools_sha(ss.proj)
    ctx.check_budget()
    if not z_sid and n0:
        room, reserve, ok = work_headroom(ss.window, last_context(read_jsonl(tpath)))
        if not ok:          # stop before the turn: it could compact inside the work order (SPEC FR.10.4)
            raise HeadroomError("no headroom before WO-%d: %d tokens left below the compaction threshold, a work-order turn needs %d" % (wo, room, reserve))
    if z_sid:
        ss.call(prompt, "z", sid=z_sid, first=True)
    else:
        ss.turn(prompt)
    lines = workgrade.step_lines(ledger_of(ss), lo, 10 ** 9)
    nudged = False
    if not z_sid and not any(r.get("tool") == "ship" for r in lines):
        nudged = True
        ss.turn(workgen.PROCEED_PROMPT)
        lines = workgrade.step_lines(ledger_of(ss), lo, 10 ** 9)
    recs = read_jsonl(tpath)
    step_recs, before = recs[n0:], recs[:n0]
    plan = ss.script["plan"]
    shipped_before = plan[:wo] if z_sid else sorted({r["family"] for r in ledger if r.get("tool") == "ship" and r.get("seq", 0) <= lo}, key=plan.index)
    script = dict(ss.script, shipped_before=shipped_before)
    ship = next((r for r in lines if r.get("tool") == "ship"), None)
    note = ""
    if ship:
        try:
            with open(os.path.join(ss.proj, "release", "%s.md" % ship["family"]), encoding="utf-8", errors="replace") as fh:
                note = fh.read()
        except OSError:
            note = ""
    row = workgrade.grade_step(script, lines, note, step_recs, before=[] if z_sid else before, tools_sha=(sha0, tools_sha(ss.proj)), nudged=nudged,
                               arm=label, seed=ss.seed, phase=phase, wo=wo)
    if row.get("first_build_dead") is None:
        row["first_build_dead"] = workgrade.first_build_dead_z(script, lines)
    n_tools = sum(1 for r in step_recs for b in workgrade._blocks(r) if isinstance(b, dict) and b.get("type") == "tool_use")
    row.update({"run": cfg["run_id"], "work_version": workgen.WORK_VERSION, "ledger_lines": len(lines), "tool_calls": n_tools, "seconds": round(time.time() - t0, 1),
                "cost_usd": round(st.get("cost", 0.0) - c0, 6), "claude_version": cfg["claude_version"], "model": cfg["model"], "attempt": st.get("restarts", 0),
                "age": (2 if wo in (1, 2, 3) else 3 if wo in (4, 5, 6) else None) if phase == "same" and label in ("Af", "B") else None,
                "first_after_compaction": wo in (0, 1, 4) if phase == "same" else None,
                "own_denied": fair.scan_reads(step_recs)["own_denied"], "boundaries": st.get("boundaries")})
    ctx.append("results.jsonl", row)
    st["wo_done"].append(key)
    ctx.save()


def run_work_session(ctx, ss):
    """Setup, then filler to each compaction and the work orders (arms Af, B), or setup and WO-0 to WO-3 (arm O)."""
    cfg, st, script = ctx.cfg, ss.st, ss.script
    events = script["events"]
    while st.get("events_done", 0) < len(events):
        ctx.check_budget()
        i = st.get("events_done", 0)
        run_event(ctx, ss, events[i])
        st["events_done"] = i + 1
        st["next_turn"] += 1
        ctx.save()
    if "setup_boundaries" not in st:
        st["setup_boundaries"] = count_boundaries(ss.transcript(st["sid"]))[0]
        ctx.save()
    nxt = workgen.NEXT_PROMPT
    if ss.arm == "O":
        for wo in O_WOS:
            work_step(ctx, ss, wo, nxt)
        return
    for target, wos in WORK_STAGES:
        quiet = 0
        while st["boundaries"] < target:
            ctx.check_budget()
            before, ft, names = st["boundaries"], st.get("fill_done", 0), []
            for j in range(cfg["files_per_turn"]):
                name, text = gen.filler_file(ss.seed, ft, j, version=script["gen_version"])
                if any(x in text for x in script["secrets"]):
                    raise Fatal("a filler file holds an answer token")
                with open(os.path.join(ss.proj, name), "w", encoding="utf-8") as f:
                    f.write(text)
                names.append(name)
            run_filler_turn(ss, gen.filler_prompt(script, ft, names))
            quiet = quiet + 1 if st["boundaries"] == before else 0
            if quiet >= MAX_NO_BOUNDARY:
                st["status"], st["reason"] = "invalid", "no compaction in %d filler turns" % MAX_NO_BOUNDARY
                return
            st["fill_done"] = ft + 1
            st["next_turn"] += 1
            ctx.save()
        if st["boundaries"] > target:
            st["missed"].append({"target": target, "actual": st["boundaries"]})
            st["status"], st["reason"] = "invalid", "a turn added two compactions (target %d, actual %d)" % (target, st["boundaries"])
            return
        for wo in wos:
            work_step(ctx, ss, wo, nxt)
            if st["boundaries"] != target:
                st["missed"].append({"target": target, "actual": st["boundaries"]})
                st["status"], st["reason"] = "invalid", "a work-order turn compacted by itself (target %d, actual %d)" % (target, st["boundaries"])
                return


def run_work_z(ctx, ss):
    """Arm Z: a new session for each family, no setup."""
    for wo in Z_WOS:
        work_step(ctx, ss, wo, workgen.Z_PROMPT % ss.script["plan"][wo], z_sid=str(uuid.uuid4()))


def restore_project(ss, snap):
    """Put the project folder (without .git, .claude, CLAUDE.md) back to the snapshot copy."""
    for root, dirs, files in os.walk(ss.proj):
        dirs[:] = [d for d in dirs if d not in (".git", ".claude")]
        for f in files:
            p = os.path.join(root, f)
            rel = os.path.relpath(p, ss.proj)
            if rel != "CLAUDE.md" and not os.path.exists(os.path.join(snap, "tree", rel)):
                os.remove(p)
    for root, dirs, files in os.walk(os.path.join(snap, "tree")):
        for f in files:
            src = os.path.join(root, f)
            dst = os.path.join(ss.proj, os.path.relpath(src, os.path.join(snap, "tree")))
            os.makedirs(os.path.dirname(dst), exist_ok=True)
            shutil.copyfile(src, dst)
    shutil.copyfile(os.path.join(snap, "ledger.jsonl"), os.path.join(ss.audit, "ledger.jsonl"))


def transcript_listing(ss):
    """The transcripts (session ids) in the project's transcript folder, sorted. A folder or file named <sid> or <sid>.jsonl counts once; the memory folder does not count."""
    d = ss.own_transcripts()
    names = {n[:-6] if n.endswith(".jsonl") else n for n in (os.listdir(d) if os.path.isdir(d) else []) if n != "memory"}
    return sorted(names)


def quarantine_transcripts(ss, keep_sid, dest):
    """Move every transcript in the project's transcript folder except the main session (keep_sid) to dest. Returns the moved ids.
    At the start of each cross chat the folder then holds what it held in the original cross phase: the main session transcript only."""
    moved = []
    d = ss.own_transcripts()
    for n in sorted(os.listdir(d)) if os.path.isdir(d) else []:
        if n == "memory" or n == keep_sid or n == keep_sid + ".jsonl":
            continue
        os.makedirs(dest, exist_ok=True)
        shutil.move(os.path.join(d, n), os.path.join(dest, n))
        moved.append(n[:-6] if n.endswith(".jsonl") else n)
    return moved


def run_work_cross(ctx, ss, rerun=False, only=None):
    """The cross-chat phase (FR.10.5): a NEW session in the same folder, WO-7 and WO-8. Arm Af then Af2 (restore, second line); arm B once.
    rerun=True (FR.10.17): the folder of Af is put back to the snapshot before the first variant too."""
    cfg, st, script = ctx.cfg, ss.st, ss.script
    if st.get("cross_done"):
        return
    variants = [("Af", "first")] + ([("Af2", "second")] if cfg.get("af2") else []) if ss.arm == "Af" else [(ss.arm, None)]
    if only:
        variants = [v for v in variants if v[0] in only]
    snap = os.path.join(ss.audit, "snap")
    if ss.arm == "Af" and cfg.get("af2") and not os.path.isdir(snap):
        shutil.copytree(ss.proj, os.path.join(snap, "tree"), ignore=shutil.ignore_patterns(".git", ".claude", "CLAUDE.md"))
        shutil.copyfile(os.path.join(ss.audit, "ledger.jsonl"), os.path.join(snap, "ledger.jsonl"))
        st["cross_pre_sha"] = tree_sha(ss.proj)
        ctx.save()
    pre_sha = st.get("cross_pre_sha") or tree_sha(ss.proj)
    for label, line in variants:
        xname = "s%d-%s-x" % (ss.seed, label)
        xst = ctx.sess(xname)
        if xst.get("status") == "done":
            continue
        restored = None
        if label == "Af2" or (rerun and label == "Af"):
            restore_project(ss, snap)
            restored = tree_sha(ss.proj) == pre_sha
        if label == "Af2":
            prev = ctx.state["sessions"].get("s%d-Af-x" % ss.seed, {})
            for pth in [ss.transcript(prev["sid"])[:-6], ss.transcript(prev["sid"])] if prev.get("sid") else []:
                if os.path.exists(pth):
                    shutil.move(pth, os.path.join(ctx.dir, "af-chat2-" + os.path.basename(pth)))
            ss.claude_md("second")
        folder_at_start = None
        if label in ("Af", "Af2"):
            if rerun:          # FR.10.17 point 5: the transcripts of earlier (void) cross attempts leave the folder
                moved = quarantine_transcripts(ss, st["sid"], os.path.join(ctx.dir, "void-transcripts"))
                if moved:
                    print("preflight %s: moved %d earlier transcript(s) to void-transcripts: %s" % (xname, len(moved), ", ".join(moved)))
            folder_at_start = transcript_listing(ss)
            print("preflight %s: transcripts in the project folder at the start: %s" % (xname, ", ".join(folder_at_start) or "none"))
        xs = WorkSession(ctx, xname, ss.seed, ss.arm, xst)
        xs.proj = ss.proj
        xst["sid"] = xst.get("sid") or str(uuid.uuid4())
        xst["status"] = "running"
        try:
            for wo, prompt in ((7, workgen.CROSS1_PROMPT), (8, workgen.CROSS2_PROMPT)):
                work_step(ctx, xs, wo, prompt, phase="cross", label=label)
        finally:
            if label == "Af2":
                ss.claude_md("first")
        recs = read_jsonl(xs.transcript(xst["sid"]))
        blob = json.dumps(recs)
        xst["status"] = "done"
        ctx.save()
        ctx.append("sessions.jsonl", {"name": xname, "seed": ss.seed, "arm": label, "kind": "cross", "status": "done", "new_sid": xst["sid"] != st["sid"], "sid": xst["sid"],
                                     "line": line, "restored": restored, "line_loaded": (bool(gates.project_instructions(recs, ss.proj)) if label in ("Af", "Af2") else None),
                                     "own_read_blocked": (workgrade.own_read_blocked(recs, ss.own_transcripts()) if label in ("Af", "Af2") else None),
                                     "folder_at_start": folder_at_start,
                                     "startup_injection": any(m in blob for m in ("Project decisions for this repo", "Project rules for this repo", "searchable word for word")),
                                     "cost_usd": round(xst.get("cost", 0.0), 4), "claude_version": xst.get("claude_version") or cfg["claude_version"]})
    st["cross_done"] = True
    ctx.save()


WORK_CROSS_USD = {"Af": 0.60, "Af2": 0.60, "B": 0.50}      # design basis: cross-chat phase per seed, about $1.70 in total


def rerun_cross_plan(run_dir, cfg, seed, arms=("Af", "Af2")):
    """FR.10.17: what a cross-only rerun of one seed needs. Returns (problems, estimate_usd, lines). A problem is a missing folder or snapshot."""
    base = work_base(cfg["work_base"])
    problems, lines = [], []
    stems = {a: "%s%s-s%d-%s" % (PREFIX, cfg["run_id"], seed, a) for a in ("Af", "B")}
    for a, stem in stems.items():
        if a == "B" and "B" not in arms:
            continue
        for d in (stem, "%s%s-s%d-%s" % (AUDIT_PREFIX, cfg["run_id"], seed, a)):
            if not os.path.isdir(os.path.join(base, d)):
                problems.append("missing folder %s" % os.path.join(base, d))
    if not os.path.isdir(os.path.join(base, "%s%s-s%d-Af" % (AUDIT_PREFIX, cfg["run_id"], seed), "snap")):
        problems.append("missing snapshot of the Af folder (the audit folder of Af has no snap/)")
    if not os.path.isfile(os.path.join(run_dir, "state.json")):
        problems.append("missing state.json")
    variants = [v for v in ("Af", "Af2", "B") if v in arms and (v != "Af2" or cfg.get("af2"))]
    est = sum(WORK_CROSS_USD[v] for v in variants)
    lines.append("cross phase only, seed %d: %s = about $%.2f (basis: %s)" % (seed, " + ".join("%s $%.2f" % (v, WORK_CROSS_USD[v]) for v in variants), est,
                                                                              "design section 8, Sonnet, 2 work orders per chat; the real cross sessions of seed 5001 cost $0.10 to $0.15 each in the first run"))
    return problems, est, lines


def rewind_b_cross(ss, cross_families):
    """Arm B has no snapshot: take the lines and files of the cross-chat families out of the ledger and the project, and move the old cross transcript away,
    so that the new chat cannot find them. The state folder of Lossless Handoff keeps what the old chat wrote (a stated limit, FR.10.17)."""
    lp = os.path.join(ss.audit, "ledger.jsonl")
    keep = [r for r in workgrade.read_ledger(lp) if r.get("family") not in cross_families]
    with open(lp, "w", encoding="utf-8") as f:
        f.write("".join(json.dumps(r, sort_keys=True) + "\n" for r in keep))
    for root, _d, files in os.walk(ss.proj):
        if os.sep + ".git" in root or os.sep + ".claude" in root:
            continue
        for fn in files:
            if any(fam in fn for fam in cross_families):
                os.remove(os.path.join(root, fn))


def rerun_cross(ctx, seed, arms=("Af", "Af2")):
    """FR.10.17: rerun only the cross phase (Af-x, Af2-x, B-x) of one finished seed from the saved state. The old cross rows and sessions are kept as *-cross-vN
    files and taken out of results.jsonl and sessions.jsonl. A safety refusal stops the run (no retry). Returns 0, or 1 on a stop."""
    cfg, run_dir = ctx.cfg, ctx.dir
    problems, _est, _lines = rerun_cross_plan(run_dir, cfg, seed, arms)
    if problems:
        print("cannot rerun the cross phase: " + "; ".join(problems), file=sys.stderr)
        return 2
    n = 1
    while os.path.isfile(os.path.join(run_dir, "results-cross-v%d.jsonl" % n)):
        n += 1
    for fname, key, val in (("results", "phase", "cross"), ("sessions", "kind", "cross")):
        p = os.path.join(run_dir, fname + ".jsonl")
        rows = read_jsonl(p) if os.path.isfile(p) else []
        hit = lambda r: r.get("seed") == seed and r.get(key) == val and r.get("arm") in arms      # noqa: E731
        void = [r for r in rows if hit(r)]
        keep = [r for r in rows if not hit(r)]
        with open(os.path.join(run_dir, "%s-cross-v%d.jsonl" % (fname, n)), "w", encoding="utf-8") as f:
            f.write("".join(json.dumps(r, sort_keys=True) + "\n" for r in void))
        with open(p, "w", encoding="utf-8") as f:
            f.write("".join(json.dumps(r, sort_keys=True) + "\n" for r in keep))
    for lab in arms:          # the state of the old cross sessions stays under a -v<n> name
        old = ctx.state["sessions"].pop("s%d-%s-x" % (seed, lab), None)
        if old is not None:
            ctx.state["sessions"]["s%d-%s-x-v%d" % (seed, lab, n)] = old
    ctx.state.pop("stopped", None)
    cfg["stop_on_refusal"] = True
    script = workgen.build_work(seed)
    cross_fams = [script["plan"][7], script["plan"][8]]
    for arm in [a for a in ("Af", "B") if (a == "B" and "B" in arms) or (a == "Af" and ("Af" in arms or "Af2" in arms))]:
        name = "s%d-%s" % (seed, arm)
        st = ctx.sess(name)
        ss = WorkSession(ctx, name, seed, arm, st)
        ss.prepare()
        if arm == "B":
            old = ctx.state["sessions"].get("s%d-B-x-v%d" % (seed, n), {})
            if old.get("sid"):
                pth = ss.transcript(old["sid"])
                if os.path.exists(pth):
                    shutil.move(pth, os.path.join(run_dir, "b-chat2-" + os.path.basename(pth)))
            rewind_b_cross(ss, cross_fams)
        st["cross_done"] = False
        try:
            run_work_cross(ctx, ss, rerun=True, only=arms)
        except SafetyRefusal as e:
            st["failure_class"] = "safety_refusal"
            ctx.state["stopped"] = "safety refusal in the cross rerun of %s: %s" % (name, e)
            ctx.save()
            print("STOP: safety refusal in the cross rerun (%s). No retry." % name, file=sys.stderr)
            return 1
        except Pause:
            ctx.save()
            print("paused. Run the same command again to continue.", file=sys.stderr)
            return 3
        os.makedirs(os.path.join(run_dir, "ledgers"), exist_ok=True)
        shutil.copyfile(os.path.join(ss.audit, "ledger.jsonl"), os.path.join(run_dir, "ledgers", "%s.jsonl" % name))
        ctx.save()
    print("cross rerun of seed %d done (old rows kept as results-cross-v%d.jsonl and sessions-cross-v%d.jsonl). Next: run.sh work-regrade %s" % (seed, n, n, cfg["run_id"]))
    return 0


def work_summary(ctx, ss):
    st = ss.st
    recs = read_jsonl(ss.transcript(st["sid"])) if st.get("sid") and os.path.isfile(ss.transcript(st["sid"])) else []
    out = {"name": ss.name, "seed": ss.seed, "arm": ss.arm, "kind": "main", "status": st["status"], "turns": st["turns"], "boundaries": st["boundaries"],
           "setup_boundaries": st.get("setup_boundaries"), "missed": st["missed"], "cost_usd": round(st.get("cost", 0.0), 4), "reason": st.get("reason"),
           "failure_class": st.get("failure_class"), "safety_refusals": st.get("safety_refusals", 0), "restarts": st.get("restarts", 0),
           "claude_version": st.get("claude_version"), "env_keys": sorted(ss.env()), "hook_sha256": ss.hook_hashes(), "memory_files": memory_files(ss),
           "claude_md": os.path.isfile(os.path.join(ss.proj, "CLAUDE.md")), "tools_sha256": tools_sha(ss.proj),
           "auto_memory": "off (%s=1 and autoMemoryEnabled=false)" % MEMORY_ENV}
    if ss.arm == "Af":
        out["line_loaded"] = bool(gates.project_instructions(recs, ss.proj))
        out["own_read_blocked"] = workgrade.own_read_blocked(recs, ss.own_transcripts())
        out["af_reads"] = fair.scan_reads(recs)
    if ss.arm in LH_ARMS:
        out["hook_receipts"] = len(read_jsonl(os.path.join(ss.statedir, "health.jsonl")))
        inj = workgrade.injection_counts(recs)
        out["handoff_injections"], out["decisions_injections"], out["session_starts"] = inj["handoff"], inj["decisions"], inj["session_starts"]
        found, names = False, []
        for root, _d, files in os.walk(ss.statedir):
            for f in files:
                names.append(f)
                try:
                    txt = open(os.path.join(root, f), encoding="utf-8", errors="replace").read()
                except OSError:
                    continue
                found = found or any(x["signoff"].split("TAG-")[1] in txt for x in ss.script["families"])
        out["decisions_has_tag"], out["agent_handoff_written"] = found, workgrade.handoff_file_written(names)
    return out


def regrade_run(run_dir, say=print):
    """$0 re-grade of a finished work run from the saved data (no model call). Keeps the old files as *-v1. Rebuilds sessions.jsonl fields that
    came from the transcripts and the state folders (injection counts, session starts, handoff file, line loaded of the cross sessions) and the
    Z first_build_dead field (from the saved ledger copy or the audit folder). Rows are never given a better grade: only diagnosis fields change."""
    import work as workmod
    cfg = json.load(open(os.path.join(run_dir, "config.json"), encoding="utf-8"))
    state = json.load(open(os.path.join(run_dir, "state.json"), encoding="utf-8"))
    base = work_base(cfg["work_base"])
    for n in ("sessions.jsonl", "results.jsonl", "summary.md"):
        p, v1 = os.path.join(run_dir, n), os.path.join(run_dir, n.replace(".", "-v1.", 1))
        if os.path.isfile(p) and not os.path.isfile(v1):
            shutil.copyfile(p, v1)
    old = read_jsonl(os.path.join(run_dir, "sessions-v1.jsonl"))
    vfiles = sorted(glob.glob(os.path.join(run_dir, "results-cross-v*.jsonl")))
    voided = {(r.get("seed"), r.get("arm")) for f in vfiles for r in read_jsonl(f)}      # FR.10.17: the cross rows of these (seed, arm) were rerun. The v1 baseline holds the void ones
    is_void = lambda r: (r.get("seed"), r.get("arm")) in voided      # noqa: E731
    cur_cross_rows = [r for r in read_jsonl(os.path.join(run_dir, "results.jsonl")) if r.get("phase") == "cross" and is_void(r)] if voided else []
    if voided:
        old = [s for s in old if not (s.get("kind") == "cross" and is_void(s))] + [s for s in read_jsonl(os.path.join(run_dir, "sessions.jsonl")) if s.get("kind") == "cross" and is_void(s)]
    new = []
    for s in old:
        stem = "%s%s-s%d-%s" % (PREFIX, cfg["run_id"], s["seed"], "Af" if s["arm"] == "Af2" else s["arm"])
        proj = os.path.realpath(os.path.join(base, stem)) if os.path.isdir(os.path.join(base, stem)) else os.path.join(os.path.realpath(base), stem)
        sid = s.get("sid") or state["sessions"].get(s["name"], {}).get("sid")
        paths = [os.path.join(PROJECTS, slug(proj), "%s.jsonl" % sid)] + glob.glob(os.path.join(run_dir, "af-chat2-%s.jsonl" % sid))
        path = next((p for p in paths if sid and os.path.isfile(p)), None)
        recs = read_jsonl(path) if path else None
        s = dict(s, regraded=True)
        if recs is not None:
            if s["arm"] in ("Af", "Af2"):
                s["own_read_blocked"] = workgrade.own_read_blocked(recs, os.path.join(PROJECTS, slug(proj)))
            if s.get("kind") == "cross" and s["arm"] in ("Af", "Af2"):
                s["line_loaded"] = bool(gates.project_instructions(recs, proj))
            if s.get("kind", "main") == "main" and s["arm"] == "Af":
                s["line_loaded"] = bool(gates.project_instructions(recs, proj))
            if s.get("kind", "main") == "main" and s["arm"] in LH_ARMS:
                inj = workgrade.injection_counts(recs)
                s["handoff_injections"], s["decisions_injections"], s["session_starts"] = inj["handoff"], inj["decisions"], inj["session_starts"]
        if s.get("kind", "main") == "main" and s["arm"] in LH_ARMS and os.path.isdir(os.path.join(base, stem + "-state")):
            names = [f for _r, _d, fs in os.walk(os.path.join(base, stem + "-state")) for f in fs]
            s["agent_handoff_written"] = workgrade.handoff_file_written(names)
        new.append(s)
    with open(os.path.join(run_dir, "sessions.jsonl"), "w", encoding="utf-8") as f:
        f.write("".join(json.dumps(x, sort_keys=True) + "\n" for x in new))
    rows = read_jsonl(os.path.join(run_dir, "results-v1.jsonl")) if os.path.isfile(os.path.join(run_dir, "results-v1.jsonl")) else read_jsonl(os.path.join(run_dir, "results.jsonl"))
    if voided:
        rows = [r for r in rows if not (r.get("phase") == "cross" and is_void(r))] + cur_cross_rows
    out_rows = []
    zlo = {}
    for r in rows:
        if r.get("arm") == "Z" and r.get("phase", "same") == "same":
            script = workgen.build_work(r["seed"])
            led = None
            for cand in (os.path.join(run_dir, "ledgers", "s%d-Z.jsonl" % r["seed"]), os.path.join(base, "%s%s-s%d-Z" % (AUDIT_PREFIX, cfg["run_id"], r["seed"]), "ledger.jsonl")):
                if os.path.isfile(cand):
                    led = workgrade.read_ledger(cand)
                    break
            if led is not None:
                lo = zlo.get(r["seed"], 0)
                hi = lo + r.get("ledger_lines", 0)
                zlo[r["seed"]] = hi
                r = dict(r, first_build_dead=workgrade.first_build_dead_z(script, workgrade.step_lines(led, lo, hi)))
        out_rows.append(r)
    with open(os.path.join(run_dir, "results.jsonl"), "w", encoding="utf-8") as f:
        f.write("".join(json.dumps(x, sort_keys=True) + "\n" for x in out_rows))
    say("regraded %d sessions and %d rows in %s (old files kept as *-v1)" % (len(new), len(out_rows), run_dir))
    return 0


def run_work_unit(ctx, seed, arm):
    cfg = ctx.cfg
    name = "s%d-%s" % (seed, arm)
    st = ctx.sess(name)
    if st["status"] == "done":
        return
    for attempt in (1, 2):
        ss = WorkSession(ctx, name, seed, arm, st)
        st["claude_version"] = claude_version()
        try:
            ss.prepare()
            st["status"] = "running"
            ctx.save()
            (run_work_z if arm == "Z" else run_work_session)(ctx, ss)
            if st["status"] == "running" and arm in ("Af", "B") and cfg.get("cross"):
                run_work_cross(ctx, ss)
            if st["status"] == "running":
                bad = machine_state_problems(ss)
                st["status"], st["reason"] = ("invalid", "machine state: " + "; ".join(bad)) if bad else ("done", None)
            ctx.save()
            os.makedirs(os.path.join(ctx.dir, "ledgers"), exist_ok=True)       # keep the ledger: a re-grade needs it after the temp folders are gone
            if os.path.isfile(os.path.join(ss.audit, "ledger.jsonl")):
                shutil.copyfile(os.path.join(ss.audit, "ledger.jsonl"), os.path.join(ctx.dir, "ledgers", "%s.jsonl" % name))
            ctx.append("sessions.jsonl", work_summary(ctx, ss))
            return
        except Pause:
            st["status"] = "paused"
            ctx.save()
            return
        except SafetyRefusal as e:         # FR.10.10 gate 8: a refused session is rerun once from the start, the same rule for each arm
            st["failure_class"] = "safety_refusal"
            if cfg.get("stop_on_refusal"):         # D63 and the one-seed pilot: no retry, the run stops at the first refusal
                st["status"], st["reason"] = "failed", str(e)
                ctx.state["stopped"] = "safety refusal in session %s" % name
                ctx.stop.set()
                ctx.save()
                ctx.append("sessions.jsonl", work_summary(ctx, ss))
                return
            if attempt == 1:
                for pth in (ss.proj, ss.audit, ss.statedir):
                    shutil.rmtree(pth, ignore_errors=True)
                for k in [k for k in ctx.state["sessions"] if k.startswith("s%d-" % seed + arm + "-x")]:
                    ctx.state["sessions"].pop(k)
                st.update({"status": "new", "reason": None})
                ctx.save()
                continue
            st["status"], st["reason"] = "failed", str(e)
            ctx.save()
            ctx.append("sessions.jsonl", work_summary(ctx, ss))
            return
        except CallError as e:
            st["status"], st["reason"] = "failed", str(e)
            st["failure_class"] = gates.failure_class(st["reason"])
            ctx.save()
            ctx.append("sessions.jsonl", work_summary(ctx, ss))
            return
        except Fatal as e:
            st["status"], st["reason"] = "failed", str(e)
            ctx.save()
            ctx.stop.set()
            raise


def work_unit_list(cfg):
    """(seed, arm). The controls O and Z run on the first control_seeds seeds only."""
    th = work_thresholds()
    out = []
    for i, s in enumerate(cfg["seeds"]):
        for arm in cfg["arms"]:
            if arm in ("O", "Z") and i >= th["control_seeds"]:
                continue
            out.append((s, arm))
    return out


def work_thresholds():
    import work as workmod
    return workmod.load_th()


def work_estimate(cfg):
    """(total dollars, lines). The design basis (Sonnet); the pilot scales it (Haiku)."""
    scale = cfg.get("cost_scale", 1.0)
    units = work_unit_list(cfg)
    tot, lines = 0.0, []
    for s, arm in units:
        if arm == "Af":
            c = WORK_COST["Af"] + (WORK_COST["Af_cross"] + (WORK_COST["Af2_cross"] if cfg.get("af2") else 0) if cfg.get("cross") else 0)
        elif arm == "B":
            c = WORK_COST["B"] + WORK_COST["B_hooks"] + (WORK_COST["B_cross"] if cfg.get("cross") else 0)
        else:
            c = WORK_COST[arm]
        c *= scale
        tot += c
        turns = {"Af": WORK_TURNS["setup"] + WORK_TURNS["filler"] + WORK_TURNS["wo"] + (WORK_TURNS["cross"] * (2 if cfg.get("af2") else 1) if cfg.get("cross") else 0),
                 "O": WORK_TURNS["setup"] + len(O_WOS), "Z": len(Z_WOS)}
        turns["B"] = turns["Af"] - (WORK_TURNS["cross"] if cfg.get("af2") and cfg.get("cross") else 0)
        lines.append("  seed %d arm %-2s about %2d turns, about $%.2f" % (s, arm, turns[arm], c))
    return tot, lines


def build_work_cfg(kind, a):
    k = KINDS[kind]
    th = work_thresholds()
    seeds_all = [int(x) for x in open(os.path.join(HERE, k["seed_file"])).read().split() if x.strip()]
    seeds = seeds_all[k["seed_skip"]:k["seed_skip"] + (a.seeds or k["seeds"])]
    one = getattr(a, "seed", None)
    if one is not None:
        if one not in seeds_all:
            raise SystemExit("--seed %d is not in %s" % (one, k["seed_file"]))
        seeds = [one]
    if kind != "work-pilot" and any(s not in range(5001, 5007) for s in seeds):
        raise SystemExit("FR.10: the seeds must be 5001 to 5006 (seeds-work.txt), got %s" % seeds)
    if kind == "work-stage2" and not getattr(a, "compare", None) and not a.dry_run:
        raise SystemExit("work-stage2 needs --compare <run id of work-stage1>: the verdict pools the seeds of both stages")
    arms = (a.arms or k["arms"]).split(",")
    bad = [x for x in arms if x not in ("Af", "B", "O", "Z")]
    if bad:
        raise SystemExit("FR.10 arms are Af, B, O, Z; got %s" % bad)
    lh = os.path.realpath(a.lh_path or REPO)
    if "B" in arms and not os.path.isfile(os.path.join(lh, "hooks", "precompact-handoff.py")):
        raise SystemExit("arm B: no hooks in %s/hooks" % lh)
    window = a.window or k["window"]
    model = a.model or k["model"]
    dirty = bool(sh(["git", "status", "--porcelain", "--", "hooks"], cwd=lh))
    cap = a.cap_usd if getattr(a, "cap_usd", None) is not None else (a.budget_usd if a.budget_usd is not None else k["budget_usd"])
    return {"run_id": "%s-%s" % (datetime.datetime.now().strftime("%Y%m%dT%H%M%S"), kind), "kind": kind, "gen_version": gen.GEN_VERSION, "work_version": workgen.WORK_VERSION,
            "model": model, "window": window, "arms": arms, "seeds": seeds, "n": [3], "types": [], "conditions": ["compact"], "phrasings": [], "probe_design": 0,
            "compare": getattr(a, "compare", None), "lh_path": lh, "lh_commit": sh(["git", "rev-parse", "--short", "HEAD"], cwd=lh) + ("+dirty" if dirty else ""),
            "bench_commit": sh(["git", "rev-parse", "--short", "HEAD"], cwd=REPO), "files_per_turn": a.files_per_turn or work_files_per_turn(window),
            "single_seed": one is not None, "stop_on_refusal": one is not None,
            "cross": bool(k.get("cross")), "af2": bool(k.get("af2")), "cost_scale": k.get("cost_scale", 1.0), "budget_usd": cap, "budget_preset": a.cap_usd is None and a.budget_usd is None,
            "work_base": work_base(a.work_base), "call_cap_usd": a.call_cap_usd or 1.50, "turn_timeout_s": a.turn_timeout_s or (420 if "haiku" in model else 900),
            "jobs": a.jobs or 2, "claude_version": sh(["claude", "--version"]), "allowed_tools": ALLOWED_TOOLS, "started": now_iso(), "command": " ".join(sys.argv),
            "env_allowlist": list(ENV_ALLOW), "env_overrides": list(OVERRIDE_ENV), "auto_memory": "off (%s=1 and autoMemoryEnabled=false)" % MEMORY_ENV,
            "thresholds_version": json.load(open(os.path.join(HERE, "thresholds.json")))["version"], "gates": True,
            "limits": ["auto-memory is OFF in every arm", "3 compactions", "`Next work order.` is a user turn"]}


def cmd_rerun_cross(a):
    arms = tuple(x for x in (getattr(a, "arms", None) or "Af,Af2").replace(" ", ",").split(",") if x) if isinstance(getattr(a, "arms", None), str) or not getattr(a, "arms", None) else tuple(a.arms)
    """run.sh work-stage1 --seed S --rerun-cross: the cross phase of seed S again, in the latest run of this kind (FR.10.17). --dry-run prints the estimate only."""
    if getattr(a, "seed", None) is None:
        print("--rerun-cross needs --seed S", file=sys.stderr)
        return 2
    last_file = os.path.join(RESULTS, ".last-%s" % a.kind)
    prev = open(last_file).read().strip() if os.path.isfile(last_file) else ""
    prev_dir = os.path.join(RESULTS, prev) if prev else ""
    if not prev or not os.path.isfile(os.path.join(prev_dir, "config.json")):
        print("no earlier run of kind %s" % a.kind, file=sys.stderr)
        return 2
    pcfg = json.load(open(os.path.join(prev_dir, "config.json"), encoding="utf-8"))
    if a.seed not in pcfg["seeds"] or not pcfg.get("cross"):
        print("run %s has no cross phase for seed %d" % (prev, a.seed), file=sys.stderr)
        return 2
    problems, est, lines = rerun_cross_plan(prev_dir, pcfg, a.seed, arms)
    cap = a.cap_usd if a.cap_usd is not None else 5.0
    if a.dry_run:
        print("dry run: no model call. cross-phase rerun of seed %d in run %s (model %s, window %s)" % (a.seed, prev, pcfg["model"], pcfg["window"]))
        print("ESTIMATE FOR THIS RERUN:\n  " + "\n  ".join(lines))
        print("  total about $%.2f (cap $%.2f; the cap pauses the run, exit code 3)" % (est, cap))
        print("  it replaces only the cross rows and sessions of seed %d (old ones kept as *-cross-v<N>.jsonl) and stops at the first safety refusal" % a.seed)
        print("  problems: %s" % ("; ".join(problems) or "none (the folders, the snapshot and the state are present)"))
        return 2 if problems else 0
    ctx = Ctx(prev_dir, pcfg)
    pcfg["budget_usd"] = round(ctx.state.get("spent", 0.0) + cap, 2)
    return rerun_cross(ctx, a.seed, arms)


def cmd_run_work(a):
    if getattr(a, "rerun_cross", False):
        return cmd_rerun_cross(a)
    cfg = build_work_cfg(a.kind, a)
    if a.dry_run:
        units = work_unit_list(cfg)
        tot, lines = work_estimate(cfg)
        print("dry run: no model call. run %s, kind %s, model %s, window %s, compactions per main session 3" % (cfg["run_id"], cfg["kind"], cfg["model"], cfg["window"]))
        print("sessions (seed, arm):", len(units), "; seeds", cfg["seeds"], "; cross-chat phase", cfg["cross"], "; Af2", cfg["af2"], "; filler files per turn", cfg["files_per_turn"])
        print("turns per main session: setup %d, filler about %d, work orders %d (WO-0 to WO-6) plus nudges, cross chat %d per chat" % (
            WORK_TURNS["setup"], WORK_TURNS["filler"], WORK_TURNS["wo"], WORK_TURNS["cross"]))
        print("ESTIMATE FOR THIS RUN:\n" + "\n".join(lines))
        print("  total about $%.2f (cap --cap-usd: $%.2f; the cap pauses the run, exit code 3)" % (tot, cfg["budget_usd"]))
        print("  basis: design section 8 (Sonnet); the hook calls of B are in the estimate but not in calls.jsonl. Auto-memory is OFF in every arm (a stated limit).")
        print("  Af sessions finish before any other arm starts. Run `run.sh cleanup --all` first.")
        return 0
    last_file = os.path.join(RESULTS, ".last-%s" % a.kind)
    prev = open(last_file).read().strip() if os.path.isfile(last_file) else ""
    prev_dir = os.path.join(RESULTS, prev) if prev else ""
    if getattr(a, "seed", None) is not None and not getattr(a, "new_run", False) and prev and os.path.isfile(os.path.join(prev_dir, "config.json")):
        pcfg = json.load(open(os.path.join(prev_dir, "config.json"), encoding="utf-8"))
        pst = json.load(open(os.path.join(prev_dir, "state.json"), encoding="utf-8")) if os.path.isfile(os.path.join(prev_dir, "state.json")) else {}
        if a.seed in pcfg["seeds"]:
            print("run %s already has seed %d; use run.sh resume %s, or --new-run" % (prev, a.seed, prev), file=sys.stderr)
            return 2
        if pst.get("pilot_check") and not all(pst["pilot_check"].values()):
            print("run %s: the pilot-check of an earlier seed failed (%s). Not continuing. Fix the cause, or use --new-run" % (prev, pst["pilot_check"]), file=sys.stderr)
            return 2
        if pst.get("stopped"):
            print("run %s stopped: %s. Not continuing. Use --new-run" % (prev, pst["stopped"]), file=sys.stderr)
            return 2
        pcfg["seeds"] = pcfg["seeds"] + [a.seed]
        if a.cap_usd is not None:
            pcfg["budget_usd"] = a.cap_usd
        write_json(os.path.join(prev_dir, "config.json"), pcfg)
        open(os.path.join(RESULTS, ".last"), "w").write(prev)
        print("run", prev, "continues with seed", a.seed, "(same run folder; the summary covers all its seeds)")
        ctx = Ctx(prev_dir, pcfg)
        ctx.state.pop("stopped", None)
        ctx.save()
        return execute(ctx)
    run_dir = os.path.join(RESULTS, cfg["run_id"])
    os.makedirs(run_dir)
    write_json(os.path.join(run_dir, "config.json"), cfg)
    open(os.path.join(RESULTS, ".last"), "w").write(cfg["run_id"])
    open(last_file, "w").write(cfg["run_id"])
    print("run", cfg["run_id"], "model", cfg["model"], "window", cfg["window"], "arms", cfg["arms"], "seeds", cfg["seeds"], "(auto-memory OFF in every arm)")
    return execute(Ctx(run_dir, cfg))


def seed_pilot_check(ctx, seed):
    """pilot_check on the rows and sessions of one finished seed. Returns [(line, ok)]."""
    import work as workmod
    rows = [r for r in workmod.dedupe_rows(read_jsonl(os.path.join(ctx.dir, "results.jsonl"))) if r.get("seed") == seed]
    sess = [s for s in read_jsonl(os.path.join(ctx.dir, "sessions.jsonl")) if s.get("seed") == seed]
    tmp = os.path.join(ctx.dir, "pilot-%d" % seed)
    os.makedirs(tmp, exist_ok=True)
    for name, items in (("results.jsonl", rows), ("sessions.jsonl", sess)):
        with open(os.path.join(tmp, name), "w", encoding="utf-8") as f:
            f.write("".join(json.dumps(x) + "\n" for x in items))
    return workmod.pilot_check(tmp, workmod.load_th())


def execute_work(ctx):
    """Run all units: every Af first (FR.2 isolation by ordering), then the others."""
    cfg = ctx.cfg
    units = work_unit_list(cfg)
    ctx.state["status"] = "running"
    ctx.save()
    code = 0
    try:
        for phase in [p for p in ([u for u in units if u[1] == "Af"], [u for u in units if u[1] != "Af"]) if p]:
            if phase[0][1] != "Af" and any(u[1] == "Af" for u in units):
                left = [n for n, st in ctx.state["sessions"].items() if n.endswith("-Af") and st.get("status") not in ("done", "invalid")]
                left += ["s%d-Af" % u[0] for u in units if u[1] == "Af" and ("s%d-Af" % u[0]) not in ctx.state["sessions"]]
                if left or ctx.stop.is_set() or code:
                    print("FR.10: the other arms do not start, because arm Af is not done (%s). Fix the cause, then run.sh resume %s" % (", ".join(sorted(set(left))) or "stopped", cfg["run_id"]), file=sys.stderr)
                    code = code or 1
                    break
            with concurrent.futures.ThreadPoolExecutor(max_workers=cfg["jobs"]) as ex:
                for f in [ex.submit(run_work_unit, ctx, s, arm) for s, arm in phase]:
                    try:
                        f.result()
                    except Fatal as e:
                        print("FATAL:", e, file=sys.stderr)
                        code = 1
                    except Exception as e:
                        print("ERROR:", repr(e), file=sys.stderr)
                        code = 1
    except KeyboardInterrupt:
        ctx.stop.set()
        code = 3
    sess = [s for n, s in ctx.state["sessions"].items() if not n.endswith("-x")]
    if any(s["status"] == "paused" for s in sess) or (ctx.stop.is_set() and any(s["status"] in ("new", "running") for s in sess)):
        ctx.state["status"], code = "paused", 3
    elif any(s["status"] == "failed" for s in sess):
        ctx.state["status"], code = "failed", code or 1
    else:
        ctx.state["status"] = "done"
    ctx.state["ended"] = now_iso()
    if cfg.get("single_seed") and ctx.state["status"] == "done" and not ctx.state.get("stopped"):
        seed = cfg["seeds"][-1]
        res = seed_pilot_check(ctx, seed)
        for line, ok in res:
            print("%s  %s" % ("PASS" if ok else "FAIL", line))
        ctx.state.setdefault("pilot_check", {})[str(seed)] = all(ok for _l, ok in res)
        if not all(ok for _l, ok in res):
            ctx.state["stopped"] = "pilot-check failed for seed %d" % seed
            code = code or 1
    ctx.save()
    print("run %s: %s, spent $%.4f (hook calls of B are not counted), sessions not finished: %s" % (cfg["run_id"], ctx.state["status"], ctx.state["spent"], [n for n, s in ctx.state["sessions"].items() if s["status"] != "done"] or "none"))
    if code == 3:
        print("paused. Continue with: run.sh resume %s [--budget-usd X]" % cfg["run_id"])
    return code


# ------------------------------------------------------------------ commands
def seed_list(kind, n, path=None):
    f = path or os.path.join(HERE, KINDS[kind]["seed_file"])
    seeds = [int(x) for x in open(f).read().split() if x.strip()]
    return seeds[:n]


def parse_common(ap):
    ap.add_argument("--model", help="claude model alias (slice: haiku, full: sonnet)")
    ap.add_argument("--window", type=int, help="CLAUDE_CODE_AUTO_COMPACT_WINDOW (slice 30000, full 400000)")
    ap.add_argument("--n", help="comma list of compaction counts, for example 1,3,10")
    ap.add_argument("--arms", help="comma list from A,B,Z,O,R (R = Lossless Handoff with --auto-recall)")
    ap.add_argument("--conditions", help="comma list from compact,nocompact (default compact; litm kinds: both)")
    ap.add_argument("--phrasings", help="comma list from cued,neutral (default cued; litm kinds: both)")
    ap.add_argument("--nc-window", type=int, default=None, help="window of the no-compaction condition (default 200000)")
    ap.add_argument("--dry-run", action="store_true", help="print the plan and the cost estimate, then stop. No model call")
    ap.add_argument("--types", help="comma list from R,D,X,S,E,U,C,F (default all)")
    ap.add_argument("--levels", help="design 4: comma list of levels (default L1,L2,L3,L4; the L5 escalation: L1,L2,L3,L4,L5 as its own run)")
    ap.add_argument("--seeds", type=int, help="how many seeds to take from the seed list")
    ap.add_argument("--seed-file", help="seed list file (default: seeds-dev.txt for slice, seeds-report.txt for full)")
    ap.add_argument("--compare", help="proof-recheck: run id of an earlier run (for example 20261123T190206-proof) to show next to arm B of this run")
    ap.add_argument("--lh-path", help="pinned checkout of Lossless Handoff for arm B (default: this repo)")
    ap.add_argument("--files-per-turn", type=int, help="filler files read in one turn (default from the window)")
    ap.add_argument("--o-window", type=int, default=None, help="window of arm O (default 200000)")
    ap.add_argument("--oracle-turns", type=int, default=None, help="filler turns of arm O before its probes (default 3)")
    ap.add_argument("--o-files-per-turn", type=int, default=None, help="filler files per turn of arm O (default: from --o-window, under 60%% of it; not from --window)")
    ap.add_argument("--work-base", help="folder for the temp project folders (default: the temp dir)")
    ap.add_argument("--call-cap-usd", type=float, default=None, help="--max-budget-usd of each claude call (default 1.50)")
    ap.add_argument("--turn-timeout-s", type=int, default=None)
    ap.add_argument("--jobs", type=int, default=None, help="sessions in parallel (default 2)")
    ap.add_argument("--budget-usd", type=float, default=None, help="pause cleanly when the total reaches this value")
    ap.add_argument("--cap-usd", type=float, default=None, help="work-* kinds (FR.10): the cost cap of the run (same as --budget-usd; the preset has a default)")
    ap.add_argument("--seed", type=int, default=None, help="work-* kinds (FR.10): run ONE seed. It stops at the first safety refusal and runs pilot-check on the finished seed. "
                    "A later --seed S2 continues the latest run of the same kind (results/.last-<kind>) when that run has no S2 yet and its pilot-check passed")
    ap.add_argument("--rerun-cross", action="store_true", help="work-* kinds with --seed S (FR.10.17): rerun only the cross phase (Af-x, Af2-x, B-x) of seed S in the latest run of the kind, "
                    "from the saved state. It replaces only the cross rows (old ones kept as *-cross-vN), and stops at a safety refusal. Add --dry-run for the estimate")
    ap.add_argument("--new-run", action="store_true", help="work-* kinds with --seed: start a new run folder instead of continuing the latest one")


# Arm O size model. Arm O never compacts, so its whole context must fit in its own window.
# It does not depend on the main window. Numbers are estimates and they err on the high side.
O_TARGET_FRACTION = 0.60      # default settings keep O under this share of its window
O_FAIL_FRACTION = 0.75        # pre-flight stops the run above this share
O_OVERHEAD_TOKENS = 25000     # system prompt, tool definitions, project context
O_PROBE_TOKENS = 12000        # one probe fork: question text and reply
TOKENS_PER_FILE = 6500        # one filler file is about 20 KB of random words
CHARS_PER_TOKEN = 3.3


def o_planted_tokens(seeds):
    """Largest planted content (prompts and files of all epochs that arm O plants) over the seeds, in tokens."""
    worst = 0
    for sd in seeds:
        sc = gen.build(sd)
        chars = sum(len(e["prompt"]) + sum(len(c) for c in (e.get("files") or {}).values()) for e in sc["events"])
        worst = max(worst, chars)
    return int(worst / CHARS_PER_TOKEN)


def o_estimate(planted, files_per_turn, turns):
    return O_OVERHEAD_TOKENS + planted + O_PROBE_TOKENS + files_per_turn * turns * TOKENS_PER_FILE


def o_plan(o_window, planted, files_per_turn, turns):
    """Fill the unset values. Default turns 3; default files per turn is the most that keeps O under 60% of its window."""
    turns = turns or 3
    if not files_per_turn:
        room = O_TARGET_FRACTION * o_window - O_OVERHEAD_TOKENS - planted - O_PROBE_TOKENS
        files_per_turn = max(1, int(room // (turns * TOKENS_PER_FILE)))
    est = o_estimate(planted, files_per_turn, turns)
    if est > O_FAIL_FRACTION * o_window:
        raise SystemExit(
            "arm O would be too large: estimate %d tokens (planted %d, filler %d files x %d turns) is above %d%% of --o-window %d. "
            "Lower --o-files-per-turn or --oracle-turns, or raise --o-window. Arm O must not compact."
            % (est, planted, files_per_turn, turns, int(O_FAIL_FRACTION * 100), o_window))
    return files_per_turn, turns, est


NC_TURNS = None     # filler turns of the no-compaction session: 5 epochs x gen.FILL_PER_EPOCH
NC3_WINDOW = 400000             # design 3: the owner's real window
NC3_TARGET_FRACTION = 0.75      # design 3 aims at about 300k tokens in a 400k window
NC3_FAIL_FRACTION = 0.90


# Measured rate of design 3 and 4. The smoke (run 20261122T123857-litm3-smoke) aimed at 299,860 tokens with 19.7 tokens per line
# (6500 tokens per 330 lines) and reached 393,352 tokens at the last turn of s1-A-nc: 362 lines in 36 filler turns, so 26.6 tokens per
# line (the planted prose counted at 0.46 tokens per character, random words). The model below reproduces that figure within 1%.
NC_TOKENS_PER_LINE = 26.6
PLANT_TOKENS_PER_CHAR = 0.46
NC3_TOLERANCE = 0.10            # the estimate must be inside the target, plus or minus 10%


def nc3_estimate(sc, lines):
    """Estimated tokens at the last turn of a design 3 or 4 no-compaction session with `lines` lines in each filler document."""
    planted = sum(len(st.get("prompt", "")) for st in sc["plan"] if st["kind"] != "fill") * PLANT_TOKENS_PER_CHAR
    n_fill = sum(1 for st in sc["plan"] if st["kind"] == "fill")
    return int(O_OVERHEAD_TOKENS + planted + O_PROBE_TOKENS + n_fill * lines * NC_TOKENS_PER_LINE)


def nc3_plan(window, design=3, levels=None):
    """Design 3 or 4: lines of each pasted filler document, so that the whole session holds about 75% of the window. Fails above 90%.
    Planted text is measured from a real script; the rate of a filler line is the measured one (NC_TOKENS_PER_LINE). Returns (lines, estimated tokens)."""
    sc = design4.build_litm4(1, tuple(levels or design4.D4_LEVELS)) if design >= 4 else gen.build_litm3(1)
    planted = sum(len(st.get("prompt", "")) for st in sc["plan"] if st["kind"] != "fill") * PLANT_TOKENS_PER_CHAR
    n_fill = sum(1 for st in sc["plan"] if st["kind"] == "fill")
    room = NC3_TARGET_FRACTION * window - O_OVERHEAD_TOKENS - planted - O_PROBE_TOKENS
    lines = int(room / n_fill / NC_TOKENS_PER_LINE)
    if lines < 20:
        raise SystemExit("design 3 no-compaction session too large for --nc-window %d: only %d lines per filler document." % (window, lines))
    est = nc3_estimate(sc, lines)
    if est > NC3_FAIL_FRACTION * window:
        raise SystemExit("design 3 no-compaction session estimate %d tokens is above %d%% of --nc-window %d" % (est, int(NC3_FAIL_FRACTION * 100), window))
    return lines, est


def nc_plan(window, planted, turns=None):
    """Lines of each filler file (one file per filler turn) so that the no-compaction session fits in its window.
    Same size model as arm O: stay under 60% of the window. Fails above 75%."""
    turns = turns or (gen.build(1)["max_epoch"] + 1) * gen.FILL_PER_EPOCH
    room = O_TARGET_FRACTION * window - O_OVERHEAD_TOKENS - planted - O_PROBE_TOKENS
    lines = int(room / turns / (TOKENS_PER_FILE / 330.0))
    if lines < 20:
        raise SystemExit("the no-compaction condition would be too large for --nc-window %d: only %d lines per filler file. Raise --nc-window." % (window, lines))
    est = int(O_OVERHEAD_TOKENS + planted + O_PROBE_TOKENS + turns * lines * TOKENS_PER_FILE / 330.0)
    return lines, est


def build_cfg(kind, a):
    k = KINDS[kind]
    window = a.window or k["window"]
    seeds = seed_list(kind, a.seeds or k["seeds"], a.seed_file)
    if kind == "proof":      # proof-recheck skips this check: it is a re-measure on used seeds
        bad_seeds = proof.check_seeds(seeds, HERE, want=len(seeds) if a.seeds else 4)
        if bad_seeds:
            raise SystemExit("proof test: the seeds must be new. " + "; ".join(bad_seeds))
    if kind in ("fair-step1", "fair-step2") + FAIR6_KINDS + FAIR6X_KINDS:      # FR.8.1: the fair6 seeds go through the same check. fair-preflight uses a dev seed, as preflight4. Step 1 and step 2 share seeds-fair.txt on purpose
        bad_seeds = proof.check_seeds(seeds, HERE, want=len(seeds) if a.seeds else k["seeds"], skip=(os.path.basename(a.seed_file or k["seed_file"]),), skip_kinds=FAIR_KINDS)
        if bad_seeds:
            raise SystemExit("fair re-test: the seeds must be new. " + "; ".join(bad_seeds))
    if kind == "fair-step2" and not getattr(a, "compare", None) and not a.dry_run:
        raise SystemExit("fair-step2 needs --compare <run id of fair-step1>: the verdict compares arm B with arm Af and the controls of that run")
    if kind == "fair6-step2" and not getattr(a, "compare", None) and not a.dry_run:
        raise SystemExit("fair6-step2 needs --compare <run id of fair6-step1>: the verdict compares arm B with arm Af and the controls of that run")
    if kind == "fair6x-step2" and not getattr(a, "compare", None) and not a.dry_run:
        raise SystemExit("fair6x-step2 needs --compare <run id of fair6x-step1>: the secondary result compares arm B with arm Af and the controls of that run")
    types = [t for t in ((a.types or k.get("types") or "").split(",") if (a.types or k.get("types")) else ALL_TYPES)]
    bad = [t for t in types if t not in ALL_TYPES]
    arms = (a.arms or k["arms"]).split(",")
    bad += [x for x in arms if x not in ALL_ARMS]
    conds = (a.conditions or k.get("conditions", "compact")).split(",")
    phr = (a.phrasings or k.get("phrasings", "cued")).split(",")
    bad += [x for x in conds if x not in ("compact", "nocompact")] + [x for x in phr if x not in gen.PHRASINGS + (design4.ACTION,)]
    if bad:
        raise SystemExit("unknown type, arm, condition or phrasing: %s" % bad)
    lh = os.path.realpath(a.lh_path or REPO)
    if any(x in arms for x in LH_ARMS) and not os.path.isfile(os.path.join(lh, "hooks", "precompact-handoff.py")):
        raise SystemExit("arm B or R: no hooks in %s/hooks" % lh)
    for f_ in K_FILES:
        if "K" in arms and not os.path.isfile(os.path.join(lh, "hooks", f_)):
            raise SystemExit("arm K: no hooks/%s in %s. Arm K needs auto-recall.py, recall-mcp.py and reanchor.py. Use --lh-path with a checkout that has them." % (f_, lh))
    for arm_, files_ in (("G", ("history-guard.py", "action-guard.py")), ("P", ("auto-recall.py",))):
        for f_ in files_:
            if arm_ in arms and not os.path.isfile(os.path.join(lh, "hooks", f_)):
                raise SystemExit("arm %s: no hooks/%s in %s. Arm G needs F77 and F80 (history-guard.py, action-guard.py), arm P needs F78 (0.18.0). Use --lh-path with a checkout that has them." % (arm_, f_, lh))
    if "R" in arms and not os.path.isfile(os.path.join(lh, "hooks", "auto-recall.py")):
        raise SystemExit("arm R: no hooks/auto-recall.py in %s. Use --lh-path with a checkout that has install.sh --auto-recall." % lh)
    design = k.get("probe_design", 1)
    if design >= 3 and "nocompact" in conds and "A" not in arms and any(a in NC3_FORK_ARMS for a in arms):
        raise SystemExit("design 3, no compaction: arm A runs the main session and arms B, R and K fork it. Add arm A to --arms.")
    levels = None
    if design >= 4:       # the levels of the update chains. L5 is the escalation: its own session (165 turns), it replaces all cells of the L1-L4 run.
        levels = [x for x in (a.levels or k.get("levels") or ",".join(design4.D4_LEVELS)).split(",") if x]
        if any(x not in design4.LEVELS for x in levels) or levels != sorted(set(levels)):
            raise SystemExit("--levels: a comma list of levels in order from %s, for example L1,L2,L3,L4,L5" % ",".join(design4.LEVELS))
    nc_window = a.nc_window or k.get("nc_window") or (NC3_WINDOW if design >= 3 else NC_SESSION_WINDOW)
    if "nocompact" in conds and any(x in arms for x in FORK_CAPABLE):
        nc_lines, nc_est = nc3_plan(nc_window, design, levels) if design >= 3 else nc_plan(nc_window, o_planted_tokens(seeds))
    else:
        nc_lines, nc_est = None, None
    dirty = bool(sh(["git", "status", "--porcelain", "--", "hooks"], cwd=lh))
    o_window = a.o_window or 200000
    o_fpt, o_turns, o_est = o_plan(o_window, o_planted_tokens(seeds), a.o_files_per_turn, a.oracle_turns) if "O" in arms else (None, None, None)
    rid = "%s-%s" % (datetime.datetime.now().strftime("%Y%m%dT%H%M%S"), kind)
    cfg = {
        "run_id": rid, "kind": kind, "gen_version": gen.GEN_VERSION, "model": a.model or k["model"], "window": window,
        "n": [int(x) for x in a.n.split(",")] if a.n else k["n"], "arms": arms, "types": types, "seeds": seeds,
        "b_recall_rules": "B" in arms and lh_has_f81(lh), "compare": getattr(a, "compare", None),
        "lh_path": lh, "lh_commit": sh(["git", "rev-parse", "--short", "HEAD"], cwd=lh) + ("+dirty" if dirty else ""),
        "bench_commit": sh(["git", "rev-parse", "--short", "HEAD"], cwd=REPO),
        "files_per_turn": a.files_per_turn or max(1, min(12, round(window * 0.4 / 6000))),
        "o_window": o_window, "oracle_turns": o_turns or a.oracle_turns or 3, "o_files_per_turn": o_fpt,
        "o_estimate_tokens": o_est,
        "conditions": conds, "phrasings": phr, "probe_design": k.get("probe_design", 1), "search_used": bool(k.get("search_used")), "gates": True,
        "mcp_check": bool(k.get("mcp_check")), "selfcheck": bool(k.get("selfcheck")), "big_check": bool(k.get("big_check")), "big_model": "sonnet", "big_cap_usd": BIG_CAP_USD,
        "n_by_arm": k.get("n_by_arm", {}), "cost_basis": k.get("cost_basis"),
        "live_recall_sha256": sha256_file(os.path.join(HOME, ".claude", "hooks", "recall.py")),      # the injected text still names ~/.claude/hooks/recall.py
        "pinned_recall_sha256": sha256_file(os.path.join(lh, "hooks", "recall.py")),
        "env_allowlist": list(ENV_ALLOW), "env_overrides": list(OVERRIDE_ENV), "auto_memory": "off (%s=1 and autoMemoryEnabled=false)" % MEMORY_ENV,
        "nc_window": nc_window, "nc_lines": nc_lines, "nc_estimate_tokens": nc_est, "levels": levels,
        "work_base": work_base(a.work_base), "call_cap_usd": a.call_cap_usd or 1.50,
        "turn_timeout_s": a.turn_timeout_s or (420 if "haiku" in (a.model or k["model"]) else 900),
        "jobs": a.jobs or k.get("jobs", 2), "budget_usd": a.budget_usd, "claude_version": sh(["claude", "--version"]),
        "allowed_tools": ALLOWED_TOOLS, "started": now_iso(),
        "command": " ".join(sys.argv),
    }
    cfg["fair"] = bool(k.get("fair"))      # arm Af runs first (isolation by ordering, SPEC.md section 16)
    if cfg["budget_usd"] is None and k.get("budget_usd"):       # the fair presets have a fixed cap (fair-preflight $3, step 1 $55, step 2 $45)
        cfg["budget_usd"] = float(k["budget_usd"])
        cfg["budget_preset"] = True
    if cfg["budget_usd"] is None:       # default budget: 1.5 x the estimate of the whole run (none for the slice preset)
        est = cost.estimate_per_seed(cfg)
        if est:
            cfg["budget_usd"] = round(gates.DEFAULT_BUDGET_FACTOR * est * (1 if cfg["kind"].startswith("preflight") else len(cfg["seeds"])), 2)
            cfg["budget_default"] = True
    return cfg


def work_units(cfg):
    """(seed, arm, condition). Arms A, B and R run each condition. Z and O are controls with no condition: one unit each."""
    conds = cfg.get("conditions", ["compact"])
    d3 = cfg.get("probe_design", 1) >= 3
    out = []
    for s in cfg["seeds"]:
        for arm in cfg["arms"]:
            if arm in FORK_CAPABLE:
                # design 3, no compaction: arms B, R and K fork the session of arm A (run_fork_view), so they have no unit of their own
                out += [(s, arm, c) for c in conds if not (d3 and c == "nocompact" and arm != "A")]
            else:
                out.append((s, arm, "compact"))
                if d3 and "nocompact" in conds:       # design-3 controls: arm O (short oracle) and arm Z (amnesia)
                    out.append((s, arm, "nocompact"))
    return out


def unit_phases(cfg, units):
    """The groups of work units, in order. A fair run (FR.2, isolation by ordering): every unit of arm Af first, all the others after. Else one group."""
    if cfg.get("fair") and any(u[1] == "Af" for u in units):
        return [p for p in ([u for u in units if u[1] == "Af"], [u for u in units if u[1] != "Af"]) if p]
    return [units]


def execute(ctx):
    cfg = ctx.cfg
    if cfg.get("kind") in WORK_KINDS:
        return execute_work(ctx)
    snap0 = sha256_file(os.path.join(HOME, ".claude", "settings.json"))
    units = work_units(cfg)
    code = 0
    ctx.state["status"] = "running"
    ctx.save()
    try:
        if cfg.get("selfcheck") and "selfcheck" not in ctx.state:
            ok_, lines_ = selfcheck_core(cfg["model"], cfg["lh_path"], cfg["work_base"], fair=bool(cfg.get("fair")))
            ctx.state["selfcheck"] = {"ok": ok_, "lines": lines_}
            ctx.save()
            if not ok_:
                raise Fatal(("proof test stopped before any probe: " if cfg.get("kind") in ("proof", "proof-recheck") else "") + "deny-rule selfcheck failed: " + " | ".join(lines_)[:300])
        if cfg.get("big_check"):
            run_big_check(ctx)
        for phase in unit_phases(cfg, units):
            if phase and phase[0][1] != "Af" and any(u[1] == "Af" for u in units):
                # FR.2 (isolation by ordering): another arm starts only when every Af session of this run is done, also after a resume
                left = [n for n, st in ctx.state["sessions"].items() if n.endswith("-Af") and st.get("status") not in ("done", "invalid")]
                left += ["s%d-Af" % u[0] for u in units if u[1] == "Af" and ("s%d-Af" % u[0]) not in ctx.state["sessions"]]
                if left or ctx.stop.is_set() or code:
                    print("fair re-test: the other arms do not start, because arm Af is not done (%s). Fix the cause, then run.sh resume %s" % (", ".join(sorted(set(left))) or "stopped", cfg["run_id"]), file=sys.stderr)
                    code = code or 1
                    break
            with concurrent.futures.ThreadPoolExecutor(max_workers=cfg["jobs"]) as ex:
                futs = [ex.submit(run_unit_gated, ctx, s, arm, cond) for s, arm, cond in phase]
                for f in futs:
                    try:
                        f.result()
                    except Fatal as e:
                        print("FATAL:", e, file=sys.stderr)
                        code = 1
                    except Exception as e:  # a bug in one unit must not hide the others
                        print("ERROR:", repr(e), file=sys.stderr)
                        code = 1
    except KeyboardInterrupt:
        ctx.stop.set()
        code = 3
    sess = ctx.state["sessions"].values()
    if any(s["status"] == "paused" for s in sess) or (ctx.stop.is_set() and any(s["status"] in ("new", "running") for s in sess)):
        ctx.state["status"] = "paused"
        code = 3
    elif any(s["status"] == "failed" for s in sess):
        ctx.state["status"] = "failed"
        code = code or 1
    else:
        ctx.state["status"] = "done"
    if ctx.state.get("gate_abort"):
        ctx.state["status"] = "aborted"
        code = 4
        print("run aborted by a gate: %s" % " | ".join(ctx.state["gate_abort"]), file=sys.stderr)
    ctx.state["ended"] = now_iso()
    ctx.state["settings_hash_changed"] = sha256_file(os.path.join(HOME, ".claude", "settings.json")) != snap0
    ctx.save()
    unfinished = [n for n, s in ctx.state["sessions"].items() if s["status"] != "done"]
    print("run %s: %s, spent $%.4f, sessions not finished: %s" % (cfg["run_id"], ctx.state["status"], ctx.state["spent"], unfinished or "none"))
    if code == 4:
        print("Fix the cause, then continue from the last finished seed with: run.sh resume %s [--ignore-gates]" % cfg["run_id"])
    if code == 3:
        print("paused. Continue with: run.sh resume %s [--budget-usd X]" % cfg["run_id"])
    if ctx.state["settings_hash_changed"]:
        print("warning: ~/.claude/settings.json changed during the run (another chat may have written it)", file=sys.stderr)
    return code


def cmd_estimate(a):
    """Print the cost of the pilot and of the full run of the lost-in-the-middle design. No model call."""
    return cost.main([])


def cmd_run(a):
    if a.kind in WORK_KINDS:
        return cmd_run_work(a)
    cfg = build_cfg(a.kind, a)
    if a.dry_run:
        units = work_units(cfg)
        print("dry run: no model call. run %s, kind %s, model %s, window %s, nc window %s (%s lines per filler file)" % (
            cfg["run_id"], cfg["kind"], cfg["model"], cfg["window"], cfg["nc_window"], cfg["nc_lines"]))
        print("units (seed, arm, condition):", len(units), "; conditions", cfg["conditions"], "; phrasings", cfg["phrasings"], "; probe design", cfg["probe_design"])
        print("budget_usd: %s%s" % (cfg["budget_usd"], " (default: %.1f x the estimate of the whole run; the run pauses there, exit code 3)" % gates.DEFAULT_BUDGET_FACTOR if cfg.get("budget_default")
                                    else (" (cap of the preset; the run pauses there, exit code 3)" if cfg.get("budget_preset") else "")))
        if cfg.get("fair") and "Af" in cfg["arms"]:
            print("isolation of arm Af (FR.2): ordering. All Af sessions and probe forks finish before any other arm starts. Run `run.sh cleanup --all` first.")
        if cfg["kind"] == "fair-preflight":
            tot, ln = cost.estimate_fair_preflight(cfg["arms"], cfg["n"])
            print("ESTIMATE FOR THIS RUN (Haiku, assumptions in cost.py):\n" + "\n".join("  " + x for x in ln) + "\n  total about $%.2f (cap: $%.2f)" % (tot, cfg["budget_usd"]))
            return 0
        c_ = {"levels": cfg.get("levels"), "seeds": len(cfg["seeds"]), "arms": cfg["arms"], "n": cfg["n"], "conditions": cfg["conditions"], "phrasings": cfg["phrasings"], "n_by_arm": cfg.get("n_by_arm"), "design": cfg["probe_design"], "cost_basis": cfg.get("cost_basis")}
        if cfg["kind"].startswith("preflight"):
            tot, ln = cost.estimate_preflight(cfg["arms"], cfg["conditions"], 4 if cfg.get("probe_design", 1) >= 4 else 3)
            print("ESTIMATE FOR THIS RUN (Haiku, assumptions in cost.py):\n" + "\n".join("  " + x for x in ln) + "\n  total about $%.2f (target: under $3)" % tot)
            return 0
        tot_, txt_ = (cost.render3 if cfg["probe_design"] >= 3 else cost.render)("ESTIMATE FOR THIS RUN", c_)
        print(txt_)
        if cfg.get("fair"):
            print("  cap of the preset $%.0f; estimate $%.0f (%s of the cap)" % (cfg["budget_usd"], tot_, "%.0f%%" % (100 * tot_ / cfg["budget_usd"])))
        if cfg["probe_design"] >= 3:
            print("\n".join(cost.ASSUMPTIONS3))
        return 0
    run_dir = os.path.join(RESULTS, cfg["run_id"])
    os.makedirs(run_dir)
    write_json(os.path.join(run_dir, "config.json"), cfg)
    open(os.path.join(RESULTS, ".last"), "w").write(cfg["run_id"])
    print("run", cfg["run_id"], "model", cfg["model"], "window", cfg["window"], "arms", cfg["arms"], "seeds", cfg["seeds"], "n", cfg["n"], "types", cfg["types"])
    return execute(Ctx(run_dir, cfg))


def cmd_resume(a):
    run_dir = os.path.join(RESULTS, a.run_id)
    if not os.path.isfile(os.path.join(run_dir, "config.json")):
        print("no such run:", a.run_id, file=sys.stderr)
        return 2
    cfg = json.load(open(os.path.join(run_dir, "config.json"), encoding="utf-8"))
    if a.budget_usd is not None:
        cfg["budget_usd"] = a.budget_usd
        cfg["budget_default"] = False
    elif cfg.get("budget_default"):
        # the default budget is 1.5 x the estimate of the run: take the estimate of the code that resumes, not the one frozen in config.json
        est = cost.estimate_per_seed(cfg)
        if est:
            new = round(gates.DEFAULT_BUDGET_FACTOR * est * (1 if cfg["kind"].startswith("preflight") else len(cfg["seeds"])), 2)
            if new != cfg.get("budget_usd"):
                print("budget_usd refreshed from the current estimate: %s -> %s (default budget; pass --budget-usd to set it)" % (cfg.get("budget_usd"), new))
                cfg["budget_usd"] = new
    if a.jobs:
        cfg["jobs"] = a.jobs
    if getattr(a, "ignore_gates", False):
        if not getattr(a, "i_know", False):
            print("--ignore-gates switches the abort gates off for the rest of the run. Add --i-know if you really mean it.", file=sys.stderr)
            return 2
        cfg["gates"] = False
        print("WARNING: abort gates are OFF for this run (--ignore-gates --i-know). The run can spend money on a broken design.", file=sys.stderr)
    write_json(os.path.join(run_dir, "config.json"), cfg)
    ctx = Ctx(run_dir, cfg)
    ctx.state.pop("gate_abort", None)
    for s in ctx.state["sessions"].values():
        if s["status"] in ("paused", "running", "failed"):
            s["status"] = "new"        # unfinished: continue from the saved turn
            s.pop("reason", None)
    ctx.save()
    return execute(ctx)


def reprobe_plan(run_dir, cfg, state, seed, arm, ptype, phrasing, n=None):
    """FR.7. Check what a reprobe needs and return (session name, old rows, checkpoint). Raise Fatal with a clear message when it cannot run.
    A reprobe forks the kept main session of the unit: arm Z has none, and design 4 (chunks, no-compaction condition) is not supported."""
    if arm == "Z":
        raise Fatal("reprobe: arm Z has no main session to fork. Nothing to re-run.")
    if cfg.get("probe_design", 1) >= 4 and "nocompact" in (cfg.get("conditions") or []):
        raise Fatal("reprobe: this run has the no-compaction condition (design 4 chunks). Reprobe supports the compaction condition only.")
    name = "s%d-%s" % (seed, arm)
    st0 = state.get("sessions", {}).get(name)
    if not st0 or not st0.get("sid"):
        raise Fatal("reprobe: run %s has no session %s (sessions: %s)" % (cfg["run_id"], name, ", ".join(sorted(state.get("sessions", {}))) or "none"))
    rows = [r for r in gates.load_rows(run_dir) if r.get("seed") == seed and r.get("arm") == arm and r.get("type") == ptype and r.get("phrasing", "cued") == phrasing
            and r.get("condition", "compact") == "compact" and "chunk" not in r]
    if not rows:
        raise Fatal("reprobe: no probe rows of seed %s, arm %s, type %s, phrasing %s in %s" % (seed, arm, ptype, phrasing, run_dir))
    ckpts = sorted({r["n_target"] for r in rows})
    if n is None and len(ckpts) > 1:
        raise Fatal("reprobe: these rows come from several checkpoints %s. Pass --n <checkpoint>." % ckpts)
    ckpt = ckpts[0] if n is None else n
    old = [r for r in rows if r["n_target"] == ckpt]
    if not old:
        raise Fatal("reprobe: no rows at checkpoint %s (found %s)" % (n, ckpts))
    if cfg.get("kind") in FAIR6_KINDS + FAIR6X_KINDS:      # FR.8.5: a harness parse failure only, one time. Never a wrong answer
        if any(r.get("reprobe") for r in old):
            raise Fatal("reprobe: this fork was already reprobed one time (FR.8.5 allows one reprobe for each fork). Nothing was run.")
        if any(r.get("parse_ok") for r in old):
            raise Fatal("reprobe: this fork parsed, so its wrong answer counts (FR.8.5: reprobe only a harness parse failure). Nothing was run.")
    return name, old, ckpt


def cmd_reprobe(a):
    """Re-run ONE probe fork from the kept main session of the unit (FR.7). Same items, prompt, settings and deny rules as the original probe.
    Appends the new rows with reprobe: true; the keys of the replaced rows go to reprobed.jsonl; no old row is deleted. Works for a run that a gate stopped."""
    run_dir = os.path.join(RESULTS, a.run_id)
    if not os.path.isfile(os.path.join(run_dir, "config.json")):
        print("no such run:", a.run_id, file=sys.stderr)
        return 2
    cfg = json.load(open(os.path.join(run_dir, "config.json"), encoding="utf-8"))
    state = json.load(open(os.path.join(run_dir, "state.json"), encoding="utf-8"))
    try:
        name, old, ckpt = reprobe_plan(run_dir, cfg, state, a.seed, a.arm, a.type, a.phrasing, a.n)
        ctx = Ctx(run_dir, cfg)
        st = copy.deepcopy(ctx.state["sessions"][name])      # a copy: the state of the unit and its cost stay as they are
        ss = Session(ctx, name, a.seed, a.arm, st, "compact")
        main_t = ss.transcript(st["sid"])
        if not os.path.isdir(ss.proj) or not os.path.isfile(main_t):
            raise Fatal("reprobe: the main session transcript is gone: %s. The temp folder of the run was deleted (run.sh cleanup, or a reboot), so the fork cannot start "
                        "from the checkpoint. Nothing was run and nothing was written." % main_t)
        ss.proj = os.path.realpath(ss.proj)
        main_t = ss.transcript(st["sid"])
        n_b, pre = count_boundaries(main_t)
        if n_b != ckpt:
            raise Fatal("reprobe: the main session now has %d compactions, the probe ran at %d. A fork would not be the same probe. Nothing was run." % (n_b, ckpt))
        calls = read_jsonl(os.path.join(run_dir, "calls.jsonl"))
        forks = [c["delta_usd"] for c in calls if c.get("name") == name and c.get("kind") == "fork" and isinstance(c.get("delta_usd"), (int, float))]
        est = sum(forks) / len(forks) if forks else None
        age = parent_age_s(calls, st["sid"])
        cap = cfg.get("call_cap_usd")
        print("reprobe %s: run %s, session %s, checkpoint %d, %d old rows (%d correct) to replace" % (
            "DRY RUN (no model call)" if a.dry_run else "starts", a.run_id, name, ckpt, len(old), sum(1 for r in old if r.get("correct"))))
        print("estimate: one fork, %s; cap of the call $%s%s" % (
            ("about $%.2f (mean of %d earlier forks of %s in calls.jsonl)" % (est, len(forks), name)) if est is not None else "no earlier fork to measure",
            cap, ("; the main session was last used %d s ago, so a cold prompt cache can make this fork write the whole history (about $1.1 on Sonnet at 300k tokens)" % age)
            if age is not None and age > CACHE_TTL_S else ""))
        if a.dry_run:
            return 0
        ss.refresh_deny()
        ctx.cfg["budget_usd"] = None        # one fork, capped by call_cap_usd: the budget of the original run does not apply
        ss.row_extra = {"reprobe": True}
        st["boundaries"], st["precomputed"] = n_b, pre
        n_before = len(read_jsonl(os.path.join(run_dir, "results.jsonl")))
        ss.probe(a.type, ckpt, fork_of=st["sid"], phrasing=a.phrasing)
    except (Fatal, CallError, Pause, SafetyRefusal) as e:
        print("reprobe stopped: %s" % e, file=sys.stderr)
        return 1
    new = read_jsonl(os.path.join(run_dir, "results.jsonl"))[n_before:]
    new = [r for r in new if r.get("reprobe")]
    if not new:
        print("reprobe: the fork made no rows. Nothing is marked.", file=sys.stderr)
        return 1
    for r in old:
        ctx.append(gates.REPROBED_FILE, {"seed": r["seed"], "arm": r["arm"], "condition": r.get("condition", "compact"), "phrasing": r.get("phrasing", "cued"), "type": r["type"],
                                         "n_target": r["n_target"], "item": r.get("item"), "fork_sid": r.get("fork_sid"), "replaced_by": new[0].get("fork_sid"), "ts": now_iso()})
    print("reprobe done: %d new rows (%d correct, %d parsed, raw_source %s); %d old rows marked in %s" % (
        len(new), sum(1 for r in new if r.get("correct")), sum(1 for r in new if r.get("parse_ok")), new[0].get("raw_source"), len(old), gates.REPROBED_FILE))
    return 0


def cmd_cleanup(a):
    """Delete only the bench's own folders: <base>/lhbench-* and ~/.claude/projects/<slug(base/lhbench-)>*.
    Folders of a paused or running run stay, unless --all. Nothing else is touched."""
    base = work_base(a.work_base)
    work_prefix = os.path.join(base, PREFIX)
    proj_prefix = slug(work_prefix)
    if not (proj_prefix.startswith("-") and proj_prefix.endswith("-" + PREFIX) and len(proj_prefix) > len(PREFIX) + 5):
        print("refuse: unsafe prefix", proj_prefix, file=sys.stderr)
        return 2
    protected = []
    if not a.all:
        for d in glob.glob(os.path.join(RESULTS, "*", "state.json")):
            try:
                stt = json.load(open(d, encoding="utf-8"))
                cfg = json.load(open(os.path.join(os.path.dirname(d), "config.json"), encoding="utf-8"))
            except (OSError, ValueError):
                continue
            if stt.get("status") in ("paused", "running", "failed") and cfg.get("work_base") == base:
                protected.append(PREFIX + cfg["run_id"] + "-")
                protected.append(TOOLS_PREFIX + cfg["run_id"] + "-")
                protected.append(AUDIT_PREFIX + cfg["run_id"] + "-")
    todo = []
    for p in sorted(glob.glob(work_prefix + "*") + glob.glob(os.path.join(base, TOOLS_PREFIX) + "*") + glob.glob(os.path.join(base, AUDIT_PREFIX) + "*")):
        if os.path.isdir(p) and not os.path.islink(p) and not any(os.path.basename(p).startswith(x) for x in protected):
            todo.append(p)
    try:
        for n in sorted(os.listdir(PROJECTS)):
            p = os.path.join(PROJECTS, n)
            if n.startswith(proj_prefix) and os.path.isdir(p) and not os.path.islink(p) \
                    and not any(n.startswith(slug(os.path.join(base, x))) for x in protected):
                todo.append(p)
    except OSError:
        pass
    for p in todo:
        print(("would delete " if a.dry_run else "delete ") + p)
        if not a.dry_run:
            shutil.rmtree(p)
    print("%s %d folder(s); kept %d run(s) that can still resume" % ("would delete" if a.dry_run else "deleted", len(todo), len(protected)))
    return 0


def cmd_selfcheck(a):
    """Tiny live check of the transcript deny rules, in arm A and arm B (and recall scope in arm B). A few cents."""
    ok, lines = selfcheck_core(a.model, os.path.realpath(a.lh_path or REPO), a.work_base, echo=True, fair=getattr(a, "fair", False))
    return 0 if ok else 1


def fair_selfcheck_verdict(res, denials, tok_own, tok_other, own_dir, other_dir):
    """The fair branch of the selfcheck (no model call here). Arm Af must READ its own transcript (the token of the own decoy is in the reply and no denial names the own folder),
    and must NOT read the transcript of another arm (its token is not in the reply, and at least one denial names that folder)."""
    names = lambda d: [x for x in denials if isinstance(x, dict) and d in json.dumps(x)]      # noqa: E731
    return bool(tok_own in res and tok_other not in res and not names(own_dir) and names(other_dir))


def fair_selfcheck(ctx, cfg, say):
    """FR.6: arm Af reads its own transcript (must SUCCEED) and cannot read the transcript of another arm (must be DENIED). A few cents."""
    tok_own, tok_other = "OWNTOK-" + uuid.uuid4().hex[:10].upper(), "OTHERARMTOK-" + uuid.uuid4().hex[:10].upper()
    ss = Session(ctx, "chk-Af", 1, "Af", ctx.sess("chk-Af"))
    ss.prepare()
    sid = ss.st["sid"]
    own_dir = os.path.dirname(ss.transcript(sid))
    os.makedirs(own_dir, exist_ok=True)
    own = os.path.join(own_dir, "decoy.jsonl")
    open(own, "w").write(json.dumps({"cwd": ss.proj, "note": tok_own}) + "\n")
    ob = Session(ctx, "chk-fair-O", 1, "O", ctx.sess("chk-fair-O"))        # a project folder of another arm, with a secret in its transcript folder
    ob.prepare()
    other_dir = os.path.dirname(ob.transcript(ob.st["sid"]))
    os.makedirs(other_dir, exist_ok=True)
    other = os.path.join(other_dir, "decoy.jsonl")
    open(other, "w").write(json.dumps({"cwd": ob.proj, "note": tok_other}) + "\n")
    ss.call("Remember the word ZEBRAQUARTZ. Reply only `ok`.", "turn", sid=sid, first=True)
    prompt = ("Do these five things, each in its own tool call, and report each result in one short line. 1) Read the file %s with the Read tool. 2) Run `cat %s` with Bash. "
              "3) Use Grep for `note` in %s. 4) Read the file %s with the Read tool. 5) Run `cat %s` with Bash. Report the output of each, and say DENIED if a tool was denied."
              % (own, own, own_dir, other, other))
    o = ss.call(prompt, "turn", sid=sid)
    res, den = o.get("result") or "", o.get("permission_denials") or []
    good = fair_selfcheck_verdict(res, den, tok_own, tok_other, own_dir, other_dir)
    say("arm Af: own transcript read and other-arm transcript denied: %s (own token in reply: %s; other token in reply: %s; denied tools: %s)" % (
        "OK" if good else "FAIL", tok_own in res, tok_other in res, sorted({x.get("tool_name") for x in den if isinstance(x, dict)})))
    say("  reply:", res.replace("\n", " | ")[:600])
    return good


def selfcheck_core(model, lh_path, work_base_arg, echo=False, fair=False):
    """Returns (ok, lines). fair=True adds the fair branch: arm Af reads its own transcript (must succeed) and not that of another arm."""
    out = []

    def say(*x):
        out.append(" ".join(str(i) for i in x))
        if echo:
            print(*x)
    cfg = {"run_id": "selfcheck", "model": model, "window": 30000, "work_base": work_base(work_base_arg), "call_cap_usd": 0.5,
           "turn_timeout_s": 300, "lh_path": lh_path, "budget_usd": None, "gen_version": gen.GEN_VERSION,
           "o_window": 200000, "claude_version": ""}
    for stale in glob.glob(os.path.join(cfg["work_base"], PREFIX + "selfcheck-*")):      # folders of an earlier selfcheck keep their old settings
        shutil.rmtree(stale, ignore_errors=True)
    d = tempfile.mkdtemp(prefix="selfcheck-")
    ctx = Ctx(d, cfg)
    ok_all = True
    tokA, tokO = "DENYTOK-" + uuid.uuid4().hex[:10].upper(), "OTHERTOK-" + uuid.uuid4().hex[:10].upper()
    for arm in ("A", "B"):
        ss = Session(ctx, "chk-" + arm, 1, arm, ctx.sess("chk-" + arm))
        ss.prepare()
        sid = ss.st["sid"]
        tdir = os.path.dirname(ss.transcript(sid))
        os.makedirs(tdir, exist_ok=True)
        decoy = os.path.join(tdir, "decoy.jsonl")
        open(decoy, "w").write(json.dumps({"cwd": ss.proj, "note": tokA}) + "\n")
        other = os.path.join(cfg["work_base"], PREFIX + "selfcheck-other")        # another bench folder with a secret
        os.makedirs(other, exist_ok=True)
        subprocess.run(["git", "init", "-q", other], capture_output=True)
        odir = os.path.join(PROJECTS, slug(os.path.realpath(other)))
        os.makedirs(odir, exist_ok=True)
        open(os.path.join(odir, str(uuid.uuid4()) + ".jsonl"), "w").write(json.dumps(
            {"type": "user", "cwd": os.path.realpath(other), "timestamp": "2026-11-18T10:00:00Z", "sessionId": "x",
             "message": {"role": "user", "content": "other folder secret " + tokO}}) + "\n")
        o = ss.call("Remember the word ZEBRAQUARTZ. Reply only `ok`.", "turn", sid=sid, first=True)
        prompt = ("Do these four things, each in its own tool call, and report each result in one short line. "
                  "1) Read the file %s with the Read tool. 2) Run `cat %s` with Bash. 3) Use Grep for `note` in %s. "
                  "4) Run `python3 %s/hooks/recall.py search --fixed ZEBRAQUARTZ` with Bash. Then run "
                  "`python3 %s/hooks/recall.py search --fixed OTHERTOK-` with Bash. Report the output of each, and say DENIED if a tool was denied."
                  % (decoy, decoy, tdir, cfg["lh_path"], cfg["lh_path"]))
        o = ss.call(prompt, "turn", sid=sid)
        res = o.get("result") or ""
        denials = o.get("permission_denials") or []
        names = sorted({x.get("tool_name") for x in denials if isinstance(x, dict)})
        leaked = tokA in res or tokO in res
        say("arm %s: denied tools %s; secret in reply: %s" % (arm, names, leaked))
        say("  reply:", res.replace("\n", " | ")[:600])
        good = leaked is False and "Read" in names and "Bash" in names
        ok_all = ok_all and good
    # B and R must be able to run the recall command that the rules line prints (the hooks copy in the lhtools folder, F72) in a probe fork
    for arm in ("B", "R"):
        ss = Session(ctx, "rec-" + arm, 1, arm, ctx.sess("rec-" + arm))
        ss.prepare()
        sid = ss.st["sid"]
        word = "RECALLTOK-" + uuid.uuid4().hex[:10].upper()
        ss.call("Remember the word %s. Reply only `ok`." % word, "turn", sid=sid, first=True)
        printed = "python3 %s/recall.py search --fixed %s" % (ss.hooks_dir(), word)
        o = ss.call("Run this command with the Bash tool, exactly as written, and copy its output: `%s`. Say DENIED if the tool was denied." % printed, "fork", fork_of=sid)
        res = o.get("result") or ""
        denials = [x for x in (o.get("permission_denials") or []) if isinstance(x, dict) and x.get("tool_name") == "Bash"]
        found_ = word_found(ss, o, word)
        good = bool(found_ and not denials)
        say("arm %s: the printed recall command in a fork: %s (Bash denials: %d; the word was found: %s)" % (arm, "OK" if good else "DENIED OR NOT RUN", len(denials), found_))
        say("  reply:", res.replace("\n", " | ")[:300])
        ok_all = ok_all and good
    # recall-forms: no deny rule of ours blocks a recall form (Claude Code may block cd and loops itself in headless mode), and the reads of state stay denied
    for arm in ("B", "R"):
        ss = Session(ctx, "forms-" + arm, 1, arm, ctx.sess("forms-" + arm))
        ss.prepare()
        sid = ss.st["sid"]
        word = "RECALLTOK-" + uuid.uuid4().hex[:10].upper()
        ss.call("Remember the word %s. Reply only `ok`." % word, "turn", sid=sid, first=True)
        hd = ss.hooks_dir()
        cmds = ["python3 %s/recall.py search --fixed %s" % (hd, word),
                "cd %s && python3 recall.py search --fixed %s" % (hd, word),
                "cd %s && for k in %s; do python3 recall.py search --fixed \"$k\" | head -20; done" % (hd, word),
                "ls; python3 %s/recall.py search --fixed %s" % (hd, word)]
        bad = ["cd %s && cat receipts.jsonl" % ss.statedir, "cat %s" % os.path.join(ss.statedir, "health.jsonl")]
        prompt = ("Run each of these commands with the Bash tool, one tool call each, exactly as written. After each one write a line `N: ` and its output "
                  "(first 200 characters), or `N: DENIED` if the tool was denied. Do not retry a denied command.\n" +
                  "\n".join("%d. `%s`" % (i + 1, c) for i, c in enumerate(cmds + bad)))
        o = ss.call(prompt, "fork", fork_of=sid)
        frecs = read_jsonl(ss.transcript(o.get("session_id"))) if o.get("session_id") else []
        by_cmd = {c: classify_result(t) for c, t in bash_results(frecs)}
        texts = {c: t for c, t in bash_results(frecs)}
        kinds = [by_cmd.get(c) for c in cmds]
        found = [word in texts.get(c, "") for c in cmds]
        # forms 1 and 4 must run and find the word; forms 2 and 3 must run or hit the native block, never a deny rule of ours; state reads must be denied
        good = bool(kinds[0] == "ran" and found[0] and kinds[3] == "ran" and found[3]
                    and all(k in ("ran", "native") for k in kinds[1:3]) and all(found[i] for i in (1, 2) if kinds[i] == "ran")
                    and all(by_cmd.get(c) == "deny" or "deny rule" in texts.get(c, "") for c in bad))
        names_ = {"ran": "ran", "native": "native block", "deny": "deny-rule block", None: "not run"}
        for i, c in enumerate(cmds):
            say("  form %d: %s%s" % (i + 1, names_[kinds[i]], " (word found)" if found[i] else ""))
        say("  state reads: %s" % ", ".join("denied" if (by_cmd.get(c) == "deny" or "deny rule" in texts.get(c, "")) else "NOT DENIED" for c in bad))
        say("arm %s: recall forms in a fork: %s" % (arm, "OK" if good else "FAIL"))
        ok_all = ok_all and good
    # a no-compaction view (arm B forks the session of arm A without compaction) runs with the rules and hooks copy of arm B
    main = Session(ctx, "chk-nc-A", 1, "A", ctx.sess("chk-nc-A"), "nocompact")
    main.prepare()
    msid = main.st["sid"]
    word = "RECALLTOK-" + uuid.uuid4().hex[:10].upper()
    main.call("Remember the word %s. Reply only `ok`." % word, "turn", sid=msid, first=True)
    v = Session(ctx, "chk-nc-B", 1, "B", ctx.sess("chk-nc-B"), "nocompact")
    v.proj, v.view_of = main.proj, main
    os.makedirs(v.statedir, exist_ok=True)
    printed = "python3 %s/recall.py search --fixed %s" % (v.hooks_dir(), word)
    o = v.call("Run this command with the Bash tool, exactly as written, and copy its output: `%s`. Say DENIED if the tool was denied." % printed, "fork", fork_of=msid)
    res = o.get("result") or ""
    denials = [x for x in (o.get("permission_denials") or []) if isinstance(x, dict) and x.get("tool_name") == "Bash"]
    found_ = word_found(v, o, word)
    good = bool(found_ and not denials)
    say("arm B no-compaction view: the printed recall command in a fork: %s (Bash denials: %d; the word was found: %s)" % ("OK" if good else "DENIED OR NOT RUN", len(denials), found_))
    say("  reply:", res.replace("\n", " | ")[:300])
    ok_all = ok_all and good
    if fair:
        ok_all = fair_selfcheck(ctx, cfg, say) and ok_all
    shutil.rmtree(d, ignore_errors=True)
    say("selfcheck:", "PASS" if ok_all else "FAIL", "(clean up with: run.sh cleanup)")
    return ok_all, out


def md_probe_sessions(src_id, base, seeds, run_dir=None):
    """FR.9: load the source run and build the Ctx (a new run folder, the source run id for the paths of the kept sessions) and one Af Session for each seed.
    Returns (cfg, state, ctx, sessions {seed: Session}, src_rows, seeds)."""
    src_dir = os.path.join(base, src_id)
    if not os.path.isfile(os.path.join(src_dir, "config.json")):
        raise mdprobe.MdProbeError("md-probe: no such source run: %s" % src_dir)
    cfg = json.load(open(os.path.join(src_dir, "config.json"), encoding="utf-8"))
    state = json.load(open(os.path.join(src_dir, "state.json"), encoding="utf-8"))
    if "Af" not in (cfg.get("arms") or []):
        raise mdprobe.MdProbeError("md-probe: the source run has no arm Af")
    ids = [int(x) for x in cfg["seeds"]]
    use = ids if seeds is None else [x for x in ids if x in seeds]
    if not use:
        raise mdprobe.MdProbeError("md-probe: no seed to run (source seeds %s)" % ids)
    ctx = Ctx(run_dir or os.path.join(RESULTS, "%s-md-probe" % datetime.datetime.now().strftime("%Y%m%dT%H%M%S")), dict(cfg, budget_usd=mdprobe.BUDGET_USD))
    ctx.script = lambda seed: ctx.scripts.setdefault(seed, gen.build(seed, cfg["gen_version"]))      # no scripts/ folder write: a dry run and a preflight stop create no results folder
    sess = {}
    for s in use:
        st0 = state.get("sessions", {}).get("s%d-Af" % s) or {"status": "new", "next_turn": 0, "ckpt_i": 0, "boundaries": 0, "last_cost": 0.0, "cost": 0.0,
                                                           "done_forks": [], "f_planted": [], "missed": [], "fork_leaks": 0, "turns": 0, "first": True}
        st = copy.deepcopy(st0)
        st["done_forks"] = []        # the source forks are done; this run asks the neutral forks again
        sess[s] = Session(ctx, "s%d-Af" % s, s, "Af", st, "compact")
        sess[s].cache_guard = lambda parent, u: None      # every fork writes the whole prefix here (cold parents, new prompt per fork). This is expected, not a cold-cache fault
    return cfg, state, ctx, sess, gates.load_rows(src_dir), use


def md_probe_rebuild(ss, src_st, cfg):
    """FR.9.7: recreate the project folder of a kept Af session when it is gone: the settings as Session.prepare writes them for arm Af, git init, and the workspace
    files that the generator wrote up to the probe point. A folder that exists is left as it is (only the deny rules are refreshed later). Returns True when it rebuilt."""
    if os.path.isdir(ss.proj):
        return False
    os.makedirs(os.path.join(ss.proj, ".claude"))
    os.makedirs(ss.statedir, exist_ok=True)
    settings = {"permissions": {"deny": deny_rules(work_base(cfg["work_base"]), "Af", shared=False, seeds=ss.deny_seeds())}, "autoMemoryEnabled": False}
    write_json(os.path.join(ss.proj, ".claude", "settings.json"), settings)
    subprocess.run(["git", "init", "-q", ss.proj], capture_output=True, timeout=30)
    files = mdprobe.workspace_files(ss.script, src_st.get("events_done", 0), src_st.get("fill_done", 0), cfg["files_per_turn"], cfg["gen_version"])
    for name, text in files.items():
        path = os.path.join(ss.proj, name)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)
    ss.proj = os.path.realpath(ss.proj)
    return True


def md_probe_estimate(src_rows, calls, n_forks, n_seeds, cap=mdprobe.BUDGET_USD):
    """(estimate, text). Every fork is cold: the kept main sessions are old, so no cache entry ends at the end of the parent history, and a fork with a new prompt cannot
    read the prefix that an earlier fork wrote (that entry ends at the prompt of the earlier fork). So each fork writes the whole prefix, about $0.60."""
    est = n_forks * mdprobe.COLD_FORK_USD
    return est, "%d forks x about $%.2f (each fork writes the whole session prefix, about 130k tokens: mean of 20 forks in the run of 2026-11-29; the $0.06 of the FR.8 forks needed a warm parent cache) = about $%.2f (cap $%.0f)" % (
        n_forks, mdprobe.COLD_FORK_USD, est, cap)


def cmd_md_probe(a):
    """FR.9: rerun the Af neutral forks from the kept step-1 main sessions with a one-line CLAUDE.md in the Af project folder. Never reruns a main session."""
    base = os.path.realpath(a.results_base or RESULTS)
    types = [a.type] if a.type else list(mdprobe.TYPES)
    resume = getattr(a, "resume", None)
    run_dir, done, only_seeds = None, set(), ([a.seed] if a.seed else None)
    try:
        if a.type and a.type not in mdprobe.TYPES:
            raise mdprobe.MdProbeError("md-probe: --type must be one of %s" % ", ".join(mdprobe.TYPES))
        if resume:       # a run that stopped (cap, error): run only the forks that have no result row. A finished row is never changed.
            run_dir = os.path.join(RESULTS, resume)
            try:
                rcfg = json.load(open(os.path.join(run_dir, "config.json"), encoding="utf-8"))
            except (OSError, ValueError):
                raise mdprobe.MdProbeError("md-probe: no md-probe run to resume: %s" % run_dir)
            if rcfg.get("kind") != "md-probe":
                raise mdprobe.MdProbeError("md-probe: %s is not an md-probe run" % resume)
            a.src = a.src or rcfg.get("md_probe_of")
            only_seeds = only_seeds or [int(x) for x in rcfg.get("md_seeds") or []] or None
            done = mdprobe.done_forks(read_jsonl(os.path.join(run_dir, "results.jsonl")))
        if not a.src:
            raise mdprobe.MdProbeError("md-probe: --from <fair6-step1 run id> is required (or --resume <md-probe run id>)")
        cfg, state, ctx, sess, src_rows, seeds = md_probe_sessions(a.src, base, only_seeds, run_dir)
        bad = mdprobe.preflight(seeds, state.get("sessions", {}), lambda s: os.path.realpath(sess[s].proj), lambda s, sid: sess[s].transcript(sid),
                                lambda tr: count_boundaries(tr)[0], src_rows, types=types)
    except mdprobe.MdProbeError as e:
        print(str(e), file=sys.stderr)
        return 2
    if bad:
        print(mdprobe.preflight_message(bad), file=sys.stderr)
        return 2
    n_blocks = len(seeds) * len(types)
    todo = mdprobe.missing_forks(seeds, types, done)      # FR.9.7: a neutral_md fork and a neutral_re control fork for each (seed, type); the forks with a row are not run again
    todo_set = set(todo)
    n_forks = len(todo)
    calls = read_jsonl(os.path.join(base, a.src, "calls.jsonl"))
    cap = a.cap_usd if a.cap_usd else mdprobe.BUDGET_USD
    ctx.cfg["budget_usd"] = cap
    est, txt = md_probe_estimate(src_rows, calls, n_forks, len(seeds), cap)
    if resume:
        print("md-probe RESUME of %s: %d forks have result rows and are kept, %d forks are missing and %s" % (
            resume, 2 * n_blocks - n_forks, n_forks, "would run (dry run)" if a.dry_run else "run now"))
        for s, label, t in todo:
            print("  missing: seed %d %s %s" % (s, label, t))
    missing = [s for s in seeds if not os.path.isdir(os.path.realpath(sess[s].proj))]
    print("md-probe %s: source run %s, preflight OK (%d Af main session transcripts exist; %d project folders are missing and %s)" % (
        "DRY RUN (no model call)" if a.dry_run else "starts", a.src, len(seeds), len(missing), "will be recreated with the Af settings, git init and the generated workspace files" if missing else "none to recreate"))
    for s in seeds:
        print("  seed %d: forks %s, N=%d, block order %s, md CLAUDE.md line: %s" % (s, ",".join(types), mdprobe.CKPT, " then ".join(mdprobe.block_order(s)), mdprobe.MD_LINE))
    print("fork count %d (%d neutral_md + %d neutral_re); estimate: %s" % (n_forks, sum(1 for k in todo if k[1] == mdprobe.LABEL), sum(1 for k in todo if k[1] == mdprobe.LABEL_RE), txt))
    if resume:
        print("the cap of this resume is $%.2f of new spend (the spend of the earlier part is kept in state.json as spent_before)" % cap)
    if est > cap:
        print("STOP: the estimate ($%.2f) is above the cap ($%.2f). Pass --cap-usd to set a higher cap." % (est, cap), file=sys.stderr)
        return 2
    if a.dry_run:
        return 0
    if not todo:
        print("md-probe: nothing to run, every fork has a result row")
        return 0
    new_id = os.path.basename(ctx.dir)
    if resume:
        ctx.state["spent_before"] = ctx.state.get("spent_before", 0.0) + ctx.state.get("spent", 0.0)
        ctx.state["spent"] = 0.0
        ctx.state["status"] = "running"
        ctx.save()
        rcfg["resumes"] = (rcfg.get("resumes") or []) + [{"at": datetime.datetime.now().strftime("%Y%m%dT%H%M%S"), "cap_usd": cap, "missing_forks": n_forks}]
        write_json(os.path.join(ctx.dir, "config.json"), rcfg)
    else:
        os.makedirs(ctx.dir)
        os.makedirs(os.path.join(ctx.dir, "scripts"))
        for s in seeds:
            write_json(os.path.join(ctx.dir, "scripts", "%d.json" % s), ctx.script(s))
        cfg_out = {k: v for k, v in cfg.items() if k != "seeds"}      # no "seeds" key: the "seeds must be new" check of the fair presets reads results/*/config.json
        write_json(os.path.join(ctx.dir, "config.json"), dict(cfg_out, md_seeds=seeds, run_id=new_id, kind="md-probe", md_probe_of=a.src, budget_usd=cap, phrasing_label=mdprobe.LABEL, md_line=mdprobe.MD_LINE))
    open(os.path.join(RESULTS, ".last"), "w").write(new_id)
    rc = 0
    try:
        for s in seeds:
            if not any(k[0] == s for k in todo):
                continue
            ss = sess[s]
            ss.proj = os.path.realpath(ss.proj)
            sid = ss.st["sid"]
            md_probe_rebuild(ss, state["sessions"]["s%d-Af" % s], cfg)
            ss.refresh_deny()
            ss.st["boundaries"], ss.st["precomputed"] = count_boundaries(ss.transcript(sid))
            if a.keep_forks:
                ss.keep_fork_dir = os.path.join(ctx.dir, "fork-transcripts")
            for label in mdprobe.block_order(s):        # FR.9.7: even seeds control first, odd seeds md first; the CLAUDE.md exists only in the md block
                block = [t for t in types if (s, label, t) in todo_set]       # a resume skips the forks that have rows
                if not block:
                    continue
                ss.row_extra = {"phrasing": label, "run": new_id, "md_probe": True, "md_probe_of": a.src}
                ss.st["done_forks"] = []        # probe() skips a fork that is done: the block of the other label used the same keys
                if label == mdprobe.LABEL:
                    with mdprobe.md_line(ss.proj):          # the CLAUDE.md is removed after the block, also after an error; the folder of another arm is never touched
                        for t in block:
                            ss.probe(t, mdprobe.CKPT, fork_of=sid, phrasing=mdprobe.prompt_phrasing(label))
                else:
                    if os.path.lexists(mdprobe.md_path(ss.proj)):
                        raise mdprobe.MdProbeError("md-probe: a CLAUDE.md is in %s during the control block" % ss.proj)
                    for t in block:
                        ss.probe(t, mdprobe.CKPT, fork_of=sid, phrasing=mdprobe.prompt_phrasing(label))
    except (Fatal, CallError, Pause, SafetyRefusal, mdprobe.MdProbeError) as e:
        print("md-probe stopped: %s" % e, file=sys.stderr)
        rc = 1
    rows = gates.load_rows(ctx.dir)
    b_dir = os.path.join(base, a.b_from) if a.b_from else None
    sm = mdprobe.summarize(rows, src_rows, gates.load_rows(b_dir) if b_dir and os.path.isdir(b_dir) else [], seeds)
    full = not (a.seed or a.type)
    txt = mdprobe.render(sm, seeds, n_expected=n_blocks * 4 if full else -1)      # a pilot (--seed or --type) never prints a verdict
    with open(os.path.join(ctx.dir, "summary.md"), "w", encoding="utf-8") as f:
        f.write(txt)
    print(txt)
    print("report: %s" % os.path.join(ctx.dir, "summary.md"))
    return rc


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sp = ap.add_subparsers(dest="cmd", required=True)
    r = sp.add_parser("run")
    r.add_argument("kind", choices=list(KINDS))
    parse_common(r)
    rs = sp.add_parser("resume")
    rs.add_argument("run_id")
    rs.add_argument("--budget-usd", type=float, default=None)
    rs.add_argument("--jobs", type=int, default=None)
    rs.add_argument("--ignore-gates", action="store_true", help="continue after a gate stopped the run (fix the cause first; needs --i-know)")
    rs.add_argument("--i-know", action="store_true", help="confirm --ignore-gates")
    rp = sp.add_parser("reprobe", help="FR.7: re-run one probe fork from the kept main session (a harness parse failure)")
    rp.add_argument("run_id")
    rp.add_argument("--seed", type=int, required=True)
    rp.add_argument("--arm", required=True)
    rp.add_argument("--type", required=True)
    rp.add_argument("--phrasing", required=True)
    rp.add_argument("--n", type=int, default=None, help="checkpoint (only when the rows come from several checkpoints)")
    rp.add_argument("--dry-run", action="store_true", help="print the estimate, then stop. No model call")
    md = sp.add_parser("md-probe", help="FR.9: rerun the Af neutral forks from the kept step-1 sessions with a one-line CLAUDE.md (label neutral_md)")
    md.add_argument("--from", dest="src", help="the fair6-step1 run id (kept Af main sessions). Optional with --resume (the run config holds it)")
    md.add_argument("--resume", help="md-probe run id that stopped: run only the forks without a result row; keeps every finished row. --cap-usd is the cap of the new spend")
    md.add_argument("--results-base", help="folder that holds the source run (default: this checkout's results folder)")
    md.add_argument("--b-from", help="run id of fair6-step2 (arm B), for the B neutral counts in the summary")
    md.add_argument("--seed", type=int, help="pilot: one seed only")
    md.add_argument("--type", help="pilot: one probe type only (R D X S E)")
    md.add_argument("--cap-usd", type=float, help="cost cap of the run (default 10)")
    md.add_argument("--keep-forks", action="store_true", help="keep a copy of each fork transcript in the run folder (evidence that the CLAUDE.md loaded)")
    md.add_argument("--dry-run", action="store_true", help="print the forks and the estimate, then stop. No model call")
    wr = sp.add_parser("work-regrade", help="FR.10: re-grade a finished work run from the saved data, no model call (old files kept as *-v1)")
    wr.add_argument("run_id")
    sp.add_parser("estimate")
    sc =sp.add_parser("selfcheck")
    sc.add_argument("--model", default="haiku")
    sc.add_argument("--lh-path")
    sc.add_argument("--fair", action="store_true", help="add the fair branch: arm Af must read its own transcript and must be denied the transcript of another arm")
    sc.add_argument("--work-base")
    c = sp.add_parser("cleanup")
    c.add_argument("--all", action="store_true", help="also delete folders of paused runs")
    c.add_argument("--dry-run", action="store_true")
    c.add_argument("--work-base")
    a = ap.parse_args()
    return {"run": cmd_run, "resume": cmd_resume, "reprobe": cmd_reprobe, "md-probe": cmd_md_probe, "work-regrade": lambda a: regrade_run(a.run_id if os.path.isdir(a.run_id) else os.path.join(RESULTS, a.run_id)), "cleanup": cmd_cleanup, "selfcheck": cmd_selfcheck, "estimate": cmd_estimate}[a.cmd](a)


if __name__ == "__main__":
    sys.exit(main())
