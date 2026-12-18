import json
import os
import sqlite3
import time

from s4_helper import (Env, SAMPLE, NOW, TS, ck, refused, sha_bytes, sha_file, read_bytes, mode_of,
                       project_key, chash, words, quote_of)

ROOT = "/Users/o/r"


def setup(env, lines, root=ROOT, key="r-key"):
    env.other_files()
    env.ledger(key, lines, root)
    _, sha = env.plan()
    return sha


def do_run(env, lines, root=ROOT):
    sha = setup(env, lines, root)
    r = env.mrun(sha)
    ck(r.rc == 0)
    o = r.obj()
    ck(o["status"] == "applied")
    return sha, o


def entries(env, root=ROOT):
    return {e["num"]: e for e in env.q(env.pdb(root), "select * from entries order by num")}


def lg(o, key="r-key"):
    return [l for l in o["ledgers"] if l["key"] == key][0]


def test_i2_c2a_mapping_sample():
    with Env() as env:
        env.settings_025_bytes()
        sha, o = do_run(env, SAMPLE)
        pr = env.q(env.common(), "select * from projects where root=?", (ROOT,))
        ck(len(pr) == 1 and len(env.q(env.common(), "select * from projects")) == 2)
        p = pr[0]
        ck(p["prefix"] == "RX" and p["name"] == "r" and p["project_key"] == project_key(ROOT))
        ck(mode_of(env.pdb(ROOT)) == 0o600)
        es = entries(env)
        ck(sorted(es) == [1, 2, 3, 4, 5])
        exp = {
            1: ("rule", "No Claude traces in git", "owner rule", "proposed", "important", None,
                "2026-11-01", "2026-11-01"),
            2: ("decision", "use port 8080", "", "archived", "important", "import:superseded",
                "2026-11-02", "2026-11-05"),
            3: ("decision", "use port 9090", "8080 is taken", "proposed", "important", None,
                "2026-11-05", "2026-11-05"),
            4: ("decision", "fix the build", "", "archived", "important", "import:resolved:fixed in PR 12",
                "2026-11-06", "2026-11-07"),
            5: ("task", "write the README", "", "active", "normal", None, "2026-11-08", "2026-11-08"),
        }
        for n, (kind, text, why, status, prio, ss, c, ch) in exp.items():
            e = es[n]
            ck(e["id"] == "RX-D%d" % n and e["kind"] == kind and e["text"] == text and e["why"] == why)
            ck(e["status"] == status and e["priority"] == prio and e["status_source"] == ss)
            ck(e["created_at"] == c + "T00:00:00.000Z" and e["changed_at"] == ch + "T00:00:00.000Z")
            ck(e["trust"] == "imported" and e["origin"] == "migration" and e["imported_unverified"] == 1)
            ck(e["hold"] == 0 and e["rev"] == 1 and e["changed_chain"] == "migration" and e["labels"] == "")
            ck(e["project_id"] == p["id"] and e["num"] == n)
            ck(e["created_sid"] is None and e["created_chain"] is None and e["moved_to"] is None)
            ck(e["content_hash"] == chash(kind, text, why, prio, status, 0, 1))
        links = env.q(env.pdb(ROOT), "select * from links")
        ck(len(links) == 1)
        l = links[0]
        ck((l["from_id"], l["to_id"], l["type"], l["source"], l["created_at"]) ==
           ("RX-D3", "RX-D2", "replaces", "migration", "2026-11-05T00:00:00.000Z"))
        # the full-text index holds the entries
        c = sqlite3.connect(env.pdb(ROOT))
        try:
            try:
                hit = [r[0] for r in c.execute("select rowid from entries_fts where entries_fts match 'readme'")]
                rid = c.execute("select rowid from entries where id='RX-D5'").fetchone()[0]
                ck(hit == [rid])
            except sqlite3.OperationalError as ex:
                ck("fts5" in str(ex))
        finally:
            c.close()
        r = env.run(["show", "RX-D1"])
        ck(r.rc == 0)
        # no entry text or quote in the log
        raw = open(os.path.join(env.pa_home, "logs", "events.jsonl"), encoding="utf-8").read()
        ck("No Claude traces" not in raw and "never put Claude" not in raw and "<a&b>" not in raw)


def test_i2_c2b_no_link():
    with Env() as env:
        lines = ["- D7 [2026-11-02] SUPERSEDED by D99 [2026-11-05]: old | because: new",
                 "- D8 [2026-11-02] SUPERSEDED by D8 [2026-11-05]: same | because: itself"]
        sha, o = do_run(env, lines)
        ck(env.q(env.pdb(ROOT), "select * from links") == [])
        ck(lg(o)["no_link"] == 2)
        es = entries(env)
        ck(es[7]["status"] == "archived" and es[8]["status"] == "archived")


def test_i2_c2c_user_quotes():
    with Env() as env:
        lines = []
        qs = {1: quote_of(7), 2: quote_of(8), 3: quote_of(300), 4: quote_of(301)}
        for n, q in qs.items():
            lines.append('- D%d [2026-11-01] [rule] quote test %d | why: w | user: "%s"' % (n, n, q))
        sha, o = do_run(env, lines)
        es = entries(env)
        ck(sorted(es) == [1, 2, 3, 4])
        for e in es.values():
            ck("user:" not in e["text"] and "user:" not in e["why"])
        src = env.q(env.pdb(ROOT), "select * from sources order by entry_id")
        ck(sorted(s["entry_id"] for s in src) == ["RX-D2", "RX-D3"])
        for s in src:
            n = int(s["entry_id"].split("D")[1])
            ck(s["quote"] == qs[n] and s["source_id"] == "import:r-key:D%d" % n)
            ck(s["source_kind"] == "imported" and s["verified"] == 0)
            ck(s["created_at"] == es[n]["created_at"])
        ck(lg(o)["no_source"] == 2)


def test_i2_c2d_cut():
    with Env() as env:
        long_text = words(60)
        ck(len(long_text.encode()) == 359)
        why20 = "w" * 20
        exact300 = " ".join(["abcde"] * 49) + " abcdef"
        ck(len(exact300.encode()) == 300)
        long_why = words(60, seed=5)
        token = "ghp_" + "abcdefghijklmnopqrstuvwxyzabcd"
        sec_words = words(57, seed=9).split(" ")
        sec_text = " ".join([sec_words[0], token] + sec_words[1:])
        ck(len(sec_text.encode()) >= 359)
        lines = ["- D1 [2026-11-01] [rule] %s | why: %s" % (long_text, why20),
                 "- D2 [2026-11-01] [rule] %s | why: %s" % (exact300, why20),
                 "- D3 [2026-11-01] [rule] short text | why: %s" % long_why,
                 "- D4 [2026-11-01] [rule] %s | why: %s" % (sec_text, why20)]
        sha, o = do_run(env, lines)
        es = entries(env)
        t1 = es[1]["text"]
        ck(t1.endswith("…") and len(t1.encode()) <= 300 and len(t1.encode()) >= 290)
        body = t1[:-1]
        ck(long_text.startswith(body) and long_text[len(body)] == " ")
        ck(es[1]["why"] == why20)
        ck(es[2]["text"] == exact300)
        w3 = es[3]["why"]
        ck(w3.endswith("…") and len(w3.encode()) <= 300 and long_why.startswith(w3[:-1]))
        il = {r["line_no"]: r["raw"] for r in env.q(env.pdb(ROOT), "select * from import_lines")}
        ck(sorted(il) == [2, 4, 5])
        ck(il[2] == lines[0])
        ck(all(r["ledger"] == "r-key" for r in env.q(env.pdb(ROOT), "select * from import_lines")))
        ck(lg(o)["cut"] == 3)
        ck("[REDACTED:github]" in es[4]["text"] and token not in es[4]["text"])
        ck("[REDACTED:github]" in il[5] and token not in il[5])


def test_i2_c2ef_duplicates_unparsed():
    with Env() as env:
        lines = ["- D1 [2026-11-01] [rule] first good | why: w1",
                 "- D3 [2026-11-01] [decision] first text",
                 "- D3 [2026-11-02] [decision] second text",
                 "- D3 [2026-11-03] [decision] third text",
                 "- D0 [2026-11-01] zero id",
                 "- D9 2026-11-01 no brackets",
                 "- D10 [2026-11-01] TODO: later",
                 "some text"]
        sha, o = do_run(env, lines)
        l = lg(o)
        ck(l["duplicates"] == 2 and l["unparsed"] == 4 and l["imported"] == 2 and l["parsed"] == 8)
        es = entries(env)
        ck(sorted(es) == [1, 3] and es[3]["text"] == "first text")
        m = env.q(env.pdb(ROOT), "select * from import_map order by old_id")
        ck([(x["ledger_key"], x["old_id"], x["new_id"]) for x in m] ==
           [("r-key", "D1", "RX-D1"), ("r-key", "D3", "RX-D3")])


def test_i2_c2g_counts_three_places():
    with Env() as env:
        lines = ["- D%d [2026-11-0%d] [rule] good %d | why: w" % (i, i, i) for i in range(1, 7)]
        lines += ["- D1 [2026-11-09] [rule] dup one | why: w", "- D2 [2026-11-09] [rule] dup two | why: w"]
        lines += ["- D0 [2026-11-01] zero", "- D20 2026-11-01 nobr", "- D21 [2026-11-01] TODO: x"]
        lines += ["", "   ", "<!-- x -->"]
        sha, o = do_run(env, lines)
        path = os.path.join(env.projects, "r-key", "decisions.md")
        data = read_bytes(path)
        nlines = len(data.split(b"\n")) - 1
        ck(nlines == 15)
        exp = {"parsed": 11, "imported": 6, "unparsed": 3, "duplicates": 2, "lines": nlines,
               "sha256": sha_bytes(data), "prefix": "RX", "status": "imported"}
        l = lg(o)
        for k, v in exp.items():
            ck(l[k] == v)
        rj = os.path.join(env.pa_home, "migrate", "run.json")
        ck(mode_of(rj) == 0o600)
        run = json.load(open(rj))
        ck(run["version"] == 1)
        last = run["runs"][-1]
        ck(last["plan"] == sha and last["finished_at"] == "2026-12-02T10:00:00.000Z")
        ck(last["from"] == env.plan_json()["from"] and last["backup"] == o["backup"])
        l2 = lg(last)
        for k, v in exp.items():
            ck(l2[k] == v)
        ml = [e for e in env.events() if e.get("ev") == "migrate"]
        ck(len(ml) == 1 and ml[0]["ledger"] == "r-key")
        for k, v in exp.items():
            ck(ml[0][k] == v)
        ck(l["imported"] + l["unparsed"] + l["duplicates"] == l["parsed"])
        ck(env.q(env.pdb(ROOT), "select count(*) c from entries")[0]["c"] == 6)
        m = env.q(env.pdb(ROOT), "select * from import_map")
        ck(sorted((x["ledger_key"], x["old_id"], x["new_id"]) for x in m) ==
           sorted(("r-key", "D%d" % i, "RX-D%d" % i) for i in range(1, 7)))
        ck(read_bytes(path) == data)


def test_i2_c2h_commits_of_50():
    with Env() as env:
        n = 10000
        lines = ["- D%d [2026-11-01] [decision] decision number %d | why: because %d" % (i, i, i)
                 for i in range(1, n + 1)]
        sha = setup(env, lines)
        db = env.pdb(ROOT)
        p = env.popen(["migrate", "run", "--plan", sha])
        counts = []
        start = time.time()
        while p.poll() is None:
            if time.time() - start > 60:
                p.kill()
                raise AssertionError("too slow")
            try:
                c = sqlite3.connect("file:%s?mode=ro" % db, uri=True, timeout=5)
                try:
                    counts.append(c.execute("SELECT count(*) FROM entries").fetchone()[0])
                finally:
                    c.close()
            except sqlite3.Error:
                pass
        p.communicate()
        ck(p.returncode == 0)
        final = env.q(db, "select count(*) c from entries")[0]["c"]
        ck(final == n)
        ck(all(c % 50 == 0 for c in counts))
        ck(any(0 < c < n for c in counts))


def test_i2_c2i_backup_blocked():
    with Env() as env:
        sha = setup(env, SAMPLE)
        open(env.backups, "w").close()
        r = env.mrun(sha)
        ck(r.rc != 0)
        ck(len(env.q(env.common(), "select * from projects")) == 1)
        ck(not os.path.exists(env.pdb(ROOT)))
        ck(not os.path.exists(os.path.join(env.pa_home, "migrate", "run.json")))


def test_i2_c2j_two_ledgers_no_root():
    with Env() as env:
        env.other_files()
        env.ledger("a-key", SAMPLE, "/Users/o/alpha")
        env.ledger("b-key", SAMPLE, "/Users/o/beta")
        env.ledger("n-key", ["- D1 [2026-11-01] [rule] no root one | why: w",
                             "- D2 [2026-11-01] [task] no root two"], None)
        env.ledger("p12-x", SAMPLE, "/Users/o/p12x")
        _, sha = env.plan()
        with open(os.path.join(env.projects, "p12-x", "decisions.md"), "a") as f:
            f.write("- D6 [2026-11-09] [task] changed after plan\n")
        r = env.mrun(sha)
        ck(r.rc == 0)
        o = r.obj()
        ck([l["key"] for l in o["ledgers"]] == ["a-key", "b-key", "n-key"])
        a, b, n = o["ledgers"]
        ck(a["status"] == "imported" and b["status"] == "imported")
        ck(n["status"] == "no_root")
        for k in ("parsed", "imported", "unparsed", "duplicates", "cut", "no_link", "no_source"):
            ck(n[k] == 0)
        roots = sorted(r["root"] for r in env.q(env.common(), "select root from projects"))
        ck(roots == ["", "/Users/o/alpha", "/Users/o/beta"])
        for root, l in (("/Users/o/alpha", a), ("/Users/o/beta", b)):
            ids = [e["id"] for e in env.q(env.pdb(root), "select id from entries")]
            ck(len(ids) == 5 and all(i.startswith(l["prefix"] + "-D") for i in ids))
        ck(a["prefix"] != b["prefix"])
        ck(not os.path.exists(env.pdb("/Users/o/p12x")))


def test_i2_c2k_second_run():
    with Env() as env:
        sha, o = do_run(env, SAMPLE)
        rows = env.row_dump()
        rj = os.path.join(env.pa_home, "migrate", "run.json")
        before = read_bytes(rj)
        r = env.mrun(sha)
        x = refused(r, "already_imported", extra=("prefixes",))
        ck(x["prefixes"] == ["RX"])
        ck(env.row_dump() == rows and read_bytes(rj) == before)


def test_i2_c2l_zero_ledgers():
    with Env() as env:
        env.other_files()
        env.settings_025_bytes()
        os.makedirs(env.projects)
        r = env.run(["migrate", "plan"])
        ck(r.rc == 0)
        lines = r.out.splitlines()
        ck(lines[0].endswith(": 0 ledgers") and len(lines) == 2 and lines[1].startswith("sha256 "))
        sha = lines[1].split()[1]
        r = env.mrun(sha)
        ck(r.rc == 0)
        o = r.obj()
        ck(o["status"] == "applied" and o["ledgers"] == [])
        ck(os.path.isfile(o["backup"]["tar"]) and os.path.isfile(o["backup"]["settings"])
           and os.path.isdir(o["backup"]["stores"]))
        run = json.load(open(os.path.join(env.pa_home, "migrate", "run.json")))
        ck(len(run["runs"]) == 1 and run["runs"][0]["ledgers"] == [])
        ck(len(env.q(env.common(), "select * from projects")) == 1)
