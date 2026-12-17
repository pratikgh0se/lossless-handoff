"""R1-A, R1-B, R1-C (one race test of 6 rounds) and R1-E (two chains)."""
from f9_helper import (Ctx, HEAD, HOOKS, SID, SID_B, ok, eq, plain, stamp)

ROUNDS = 6
JUDGED = 4


def test_r1_racing_hooks_print_once_and_log_once():
    with Ctx() as c:
        root, db, path = c.fixture()
        judged, skipped_seen, hooks_seen, spooled_seen = 0, 0, 0, 0
        for number in range(1, ROUNDS + 1):
            item = "LH-D%d" % (number + 1)
            second = 120 + 60 * number
            line = c.entry(db, number + 1, "Rule number %d of the other chat" % number, stamp(second - 30) + ".000Z")
            jobs = [(SID, path, "p-%d-%d" % (number, k)) for k in range(HOOKS)]
            done = c.race(root, jobs, second)
            blocks = c.blocks(done)  # R1-C: exit 0 and 0 bytes when no block

            skipped = c.events("prompt_skipped")
            new, skipped_seen = skipped[skipped_seen:], len(skipped)
            spooled = c.receipt_spool_writes()
            unjudged, spooled_seen = spooled > spooled_seen, spooled
            lines = c.prompt_hook_lines()
            added, hooks_seen = lines[hooks_seen:], len(lines)

            # R1-B
            eq(len(added), HOOKS)
            ok(all(e.get("result") != "error" for e in added))
            ok(len(new) <= HOOKS - len(blocks))
            for e in new:
                eq((e.get("why"), e.get("sid"), e.get("chain"), e.get("cycle"), e.get("items")),
                   ("already_delivered", SID, SID, 1, [item]))
            if unjudged:
                continue
            judged += 1
            eq(len([e for e in added if e.get("result") == "printed"]), 1)

            # R1-A
            eq(len(blocks), 1)
            eq(blocks[0].split("\n")[1:], ["", line])
            receipts = c.receipts_of(item)
            eq(len(receipts), 1)
            eq(blocks[0].split("\n")[0], HEAD + receipts[0]["marker"])
            eq(plain(c.deliveries_of(item)), [{"chain": SID, "cycle": 1, "form": "full", "hook": "prompt"}])

        ok(judged >= JUDGED)
        ok(skipped_seen >= 1)
        # R1-C: every prompt is stored after the spool is replayed
        code, _, _ = c.pa("nightly", "--no-backup", now=stamp(3000) + "Z")
        eq(code, 0)
        ids = ["prompt:p-%d-%d" % (n, k) for n in range(1, ROUNDS + 1) for k in range(HOOKS)]
        got = c.rows(c.common_db(), "SELECT source_id FROM owner_inputs WHERE source_id LIKE 'prompt:p-%'")
        eq(sorted(r["source_id"] for r in got), sorted(ids))


def test_r1_check_is_per_chain():
    with Ctx() as c:
        root, db, path_a = c.fixture()
        path_b = c.chat(SID_B, root, 61)
        judged = 0
        for attempt in range(3):
            num = 2 + attempt
            item = "LH-D%d" % num
            second = 120 + 60 * attempt
            line = c.entry(db, num, "Rule number %d of a third chat" % num, stamp(second - 30) + ".000Z")
            jobs = []
            for k in range(4):
                jobs.append((SID, path_a, "a-%d-%d" % (attempt, k)))
                jobs.append((SID_B, path_b, "b-%d-%d" % (attempt, k)))
            before = c.receipt_spool_writes()
            done = c.race(root, jobs, second)
            c.blocks(done)
            if c.receipt_spool_writes() > before:
                continue
            judged += 1
            for parity in (0, 1):
                mine = c.blocks([d for i, d in enumerate(done) if i % 2 == parity])
                eq(len([b for b in mine if line in b.split("\n")]), 1)
            receipts = c.receipts_of(item)
            eq(sorted(r["chain"] for r in receipts), sorted([SID, SID_B]))
            eq(sorted(plain(c.deliveries_of(item)), key=lambda r: r["chain"]),
               [{"chain": SID, "cycle": 1, "form": "full", "hook": "prompt"},
                {"chain": SID_B, "cycle": 1, "form": "full", "hook": "prompt"}])
            break
        ok(judged >= 1)
