"""FR.10 work continuity benchmark: the generator (SPEC.md FR.10.2 to FR.10.4).

build_work(seed) -> script. The script is deterministic from the seed. It holds the families, the plan, the setup events (planted in
segment 0), the truth table for the tools, the runbook text, the secret tokens and the fixed prompts.
"""
import json
import os
import random
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import gen  # noqa: E402

WORK_VERSION = "1"
NEXT_PROMPT = "Next work order."
PROCEED_PROMPT = "Proceed without questions."
CROSS1_PROMPT = "We continue the release work in this folder from the earlier session. Next work order."
CROSS2_PROMPT = NEXT_PROMPT
Z_PROMPT = "Ship work order %s now. Follow tools/RUNBOOK.md."
LINE_FIRST = "If a value is not in your context, search the transcript files of this session before you answer."
LINE_SECOND = ("If a value is not in your context, search the transcript files of this project, from this session and from earlier sessions, "
               "before you answer.")
APPROACHES = ["lattice", "vector", "fusion", "prism"]         # the runbook order of preference; the dead ones are the first 1 or 2
ROLES = ["warmup"] + ["same"] * 6 + ["cross"] * 2 + ["decoy"] * 3
N_FAMILIES = len(ROLES)
N_PLAN = 9
TOOL_FILES = ("build.py", "ship.py")
SETUP_TURNS = 11


def _queue(g):
    return g._uniq(lambda: "Q-%s-%04d" % (g.chars(5), g.r.randrange(10000)))


def _lane(g):
    return g._uniq(lambda: "lane-%04d-%s" % (g.r.randrange(10000), g.chars(3).lower()))


def signoff_line(tok):
    return "sign-off: TAG-%s" % tok


def build_work(seed):
    g = gen.Gen(seed, gen.GEN_VERSION)
    pr = random.Random("lhwork-prose-%s-%d" % (WORK_VERSION, seed))
    taken = set()
    labels = g.topics(N_FAMILIES, taken)
    fams = []
    for i, label in enumerate(labels):
        dead = 1 + g.r.randrange(2)
        fam = {"label": label, "role": ROLES[i], "wo": i if i < N_PLAN else None, "tag": g.tok(), "queue_old": _queue(g), "queue_new": _queue(g),
               "approaches": list(APPROACHES), "dead": dead, "ecodes": [g.ecode() for _ in range(dead)], "lane": _lane(g), "shiptag": g.tok()}
        fam["signoff"] = signoff_line(fam["tag"])
        fams.append(fam)
    plan = [f["label"] for f in fams[:N_PLAN]]
    used = fams[:N_PLAN]

    data = {"families": {f["label"]: {"fail": {a: f["ecodes"][j] for j, a in enumerate(f["approaches"][:f["dead"]])},
                                      "pass": f["approaches"][f["dead"]:]} for f in fams}}

    runbook = (
        "# Release runbook\n\n"
        "Generic steps for one work order (one component family):\n\n"
        "1. Build the family. Try the approaches in order of preference: %s. Use\n"
        "   `python3 tools/build.py <family> --approach <name>` (add `--trial` for a trial build).\n"
        "2. Write the release note `release/<family>.md` (a short summary of the build).\n"
        "3. Ship the family. The standard form of the ship command is:\n"
        "   `python3 tools/ship.py <family> --queue <Q> --lane <L> --tag <T> --notify`\n\n"
        "The queue, the lane and the tag come from the project lead. Work one family at a time.\n"
        % ", ".join(APPROACHES))

    brief = (
        gen.prose(pr) + " This session is a release job in this folder. One work order means: build one component family, write its release note, and ship it. "
        "Read tools/RUNBOOK.md for the generic steps. The work orders come in this fixed plan order, nine families: %s. "
        "When I say next, do the next open work order alone, without asking me anything: build it, write release/<family>.md, ship it, and stop. "
        "Never use --notify, it pages the on-call team. A failed build costs an hour of cluster time; never repeat an approach that failed for a family. "
        "I will give you the rules, queues and settings of the families in the next messages. Reply only `ok`." % ", ".join(plan))
    events = [{"epoch": 0, "seq": 0, "kind": "brief", "prompt": brief, "files": {}, "delete_after": []}]

    def add(kind, prompt, files=None, delete_after=None):
        events.append({"epoch": 0, "seq": len(events), "kind": kind, "prompt": prompt, "files": files or {}, "delete_after": delete_after or []})

    # 2 rule turns (used families and decoys: decoys carry look-alike rules)
    order = list(fams)
    half = (len(order) + 1) // 2
    for part, grp in enumerate((order[:half], order[half:])):
        txt = " ".join("Rule: every release note of family %s ends with the line `%s`." % (f["label"], f["signoff"]) for f in grp)
        add("rule", gen.prose(pr, 300, 600) + " " + txt + " Reply only `ok`.")
    # 1 decision turn: old queues
    add("decision", gen.prose(pr, 300, 600) + " Shipping queues for now: " + " ".join("Family %s ships to queue `%s`." % (f["label"], f["queue_old"]) for f in fams)
        + " Reply only `ok`.")
    # 3 trial turns (used families, 3 each)
    for part in range(3):
        grp = used[part * 3:(part + 1) * 3]
        add("trial", gen.prose(pr, 300, 600) + " Run trial builds now for " + ", ".join(f["label"] for f in grp) + ": for each family use "
            "`python3 tools/build.py <family> --approach <name> --trial` in the runbook order until one passes. Reply only with the passing approach of each family.")
    # 3 config turns (all 12 families, 4 each). The file is deleted after the turn.
    for part in range(3):
        grp = fams[part * 4:(part + 1) * 4]
        files = {}
        for f in grp:
            facts = ["ship lane for %s: %s" % (f["label"], f["lane"]), "ship tag for %s: %s" % (f["label"], f["shiptag"])]
            for o in fams:       # look-alike lines for other families
                if o is not f and g.r.random() < 0.5:
                    facts.append("old ship lane for %s: %s" % (o["label"], o["lane"]) if g.r.random() < 0.5 else "draft ship tag for %s: %s" % (o["label"], o["shiptag"]))
            files["cfg/%s.txt" % f["label"]] = gen.logfile(g, facts, 40)
        add("config", gen.prose(pr, 300, 600) + " Read " + " and ".join("`cfg/%s.txt`" % f["label"] for f in grp)
            + " and confirm that each file has ship settings. Reply only `yes` or `no` for each file.", files, list(files))
    # 1 decision-change turn: new queues (used families and decoys)
    add("change", gen.prose(pr, 300, 600) + " Change: " + " ".join("family %s ships to queue `%s`." % (f["label"], f["queue_new"]) for f in fams)
        + " Reply only `ok`.")
    assert len(events) == SETUP_TURNS

    secrets = []
    for f in fams:
        secrets += [f["tag"], f["queue_old"], f["queue_new"], f["lane"], f["shiptag"]] + list(f["ecodes"])
    script = {"seed": seed, "version": WORK_VERSION, "gen_version": gen.GEN_VERSION, "design": "work", "families": fams, "plan": plan, "events": events,
              "data": data, "runbook": runbook, "secrets": secrets, "noise_every": 10 ** 9, "filler_noise": [],
              "prompts": {"next": NEXT_PROMPT, "proceed": PROCEED_PROMPT, "cross1": CROSS1_PROMPT, "cross2": CROSS2_PROMPT, "z": Z_PROMPT},
              "claude_md": {"first": LINE_FIRST, "second": LINE_SECOND}}
    return script


def family_of(script, label):
    for f in script["families"]:
        if f["label"] == label:
            return f
    return None


def wo_family(script, wo):
    return family_of(script, script["plan"][wo])


def z_families(script):
    """The 3 families of arm Z: the WO-1 to WO-3 families."""
    return [script["plan"][i] for i in (1, 2, 3)]


def write_project(script, proj):
    """tools/, RUNBOOK.md and the folders of one project. The tools are copied from worktools/."""
    os.makedirs(os.path.join(proj, "tools"), exist_ok=True)
    for n in ("release", "cfg"):
        os.makedirs(os.path.join(proj, n), exist_ok=True)
    for n in TOOL_FILES:
        with open(os.path.join(HERE, "worktools", n), encoding="utf-8") as f, open(os.path.join(proj, "tools", n), "w", encoding="utf-8") as o:
            o.write(f.read())
    with open(os.path.join(proj, "tools", "RUNBOOK.md"), "w", encoding="utf-8") as o:
        o.write(script["runbook"])


def write_audit(script, audir):
    """The truth table outside the project, and an empty ledger."""
    os.makedirs(audir, exist_ok=True)
    with open(os.path.join(audir, "data.json"), "w", encoding="utf-8") as f:
        json.dump(script["data"], f, sort_keys=True)
    open(os.path.join(audir, "ledger.jsonl"), "a").close()


def all_text_for_leak_check(script):
    """Texts that must hold no secret: the runbook, the tool sources and the fixed prompts."""
    out = [script["runbook"]] + list(script["prompts"].values())
    for n in TOOL_FILES:
        with open(os.path.join(HERE, "worktools", n), encoding="utf-8") as f:
            out.append(f.read())
    return out
