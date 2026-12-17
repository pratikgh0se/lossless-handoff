"""R1-D (single hook), R1-F (revised entry) and R1-H (later prompts are not blocked)."""
from f9_helper import (Ctx, HEAD, HOOKS, SID, ok, eq, plain, stamp)


def test_r1_single_hook_prints_as_before():
    with Ctx() as c:
        root, db, path = c.fixture()
        line = c.entry(db, 2, "Squash commits before merging", stamp(90) + ".000Z")
        blocks = c.blocks([c.hook(SID, root, path, "p-a", 120)])
        eq(len(blocks), 1)
        receipts = c.receipts_of("LH-D2")
        eq(len(receipts), 1)
        eq(blocks[0], HEAD + receipts[0]["marker"] + "\n\n" + line)
        eq(plain(c.deliveries_of("LH-D2")), [{"chain": SID, "cycle": 1, "form": "full", "hook": "prompt"}])
        code, out = c.hook(SID, root, path, "p-b", 180)
        eq((code, out), (0, ""))
        eq(len(c.receipts_of("LH-D2")), 1)
        eq(c.events("prompt_skipped"), [])
        eq([e.get("result") for e in c.prompt_hook_lines()], ["printed", "empty"])


def test_r1_revised_entry_is_shown_again_once():
    with Ctx() as c:
        root, db, path = c.fixture()
        c.entry(db, 2, "Squash commits before merging", stamp(90) + ".000Z")
        eq(len(c.blocks([c.hook(SID, root, path, "p-a", 120)])), 1)

        # (a) one hook after the revision prints the new text
        line = c.revise(db, 2, "Squash commits before every merge", stamp(150) + ".000Z")
        blocks = c.blocks([c.hook(SID, root, path, "p-b", 180)])
        eq(len(blocks), 1)
        eq(blocks[0].split("\n")[1:], ["", line])
        rows = c.deliveries_of("LH-D2")
        eq(len(rows), 2)
        eq([r["cycle"] for r in rows], [1, 1])
        eq(len(set(r["content_hash"] for r in rows)), 2)

        # (b) a race round after another revision
        judged = 0
        for attempt in range(3):
            second = 240 + 60 * attempt
            line = c.revise(db, 2, "Squash commits at revision %d" % attempt, stamp(second - 30) + ".000Z")
            receipts_before = len(c.receipts_of("LH-D2"))
            spooled_before = c.receipt_spool_writes()
            done = c.race(root, [(SID, path, "r-%d-%d" % (attempt, k)) for k in range(HOOKS)], second)
            blocks = c.blocks(done)
            if c.receipt_spool_writes() > spooled_before:
                continue
            judged += 1
            eq(len([b for b in blocks if line in b.split("\n")]), 1)
            eq(len(c.receipts_of("LH-D2")) - receipts_before, 1)
            break
        ok(judged >= 1)


def test_r1_later_prompts_are_not_blocked():
    with Ctx() as c:
        root, db, path = c.fixture()
        c.entry(db, 2, "Rule of the race round", stamp(90) + ".000Z")
        c.blocks(c.race(root, [(SID, path, "r-%d" % k) for k in range(HOOKS)], 120))
        line = c.entry(db, 3, "Rule that comes after the race", stamp(150) + ".000Z")
        blocks = c.blocks([c.hook(SID, root, path, "p-after", 180)])
        eq(len(blocks), 1)
        eq(blocks[0].split("\n")[1:], ["", line])
        eq(len(c.receipts_of("LH-D3")), 1)
