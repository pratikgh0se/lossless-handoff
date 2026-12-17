"""Example test of step 2 of f10-delivery-gaps (contract clauses G2-A to G2-D; ruling F10-3).

300 normal entries of another chat make a line that alone is over the 2,000-byte cap (note F1505).
Prompt 1 prints the short form of the line: the first m ids, where m is the largest count that fits,
and one count line. Its receipt holds only the m ids. Prompt 2 prints the other ids and the
`archived` notice that stood after the line. Prompt 3 prints nothing.
"""
import hashlib
import json
import os
import unittest

from pa_harness import PaCase

SID = "sess-f10-0002"
HEAD = "[Plot Armor] changes from other chats · "
CAP = 2000       # bytes of the whole per-message block (LLD 5.1)
NORMAL = 300     # normal entries of the other chat


def content_hash(fields, hold=0, rev=1):
    """fields is (kind, text, why, priority, status)."""
    raw = "%s|%s|%s|%s|%s|%d|%d" % (*fields, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def stamp(second):
    """A time of the fixed day: 10:00:00 plus `second` seconds."""
    return "2026-12-02T10:%02d:%02d" % (second // 60, second % 60)


def size(text):
    return len(text.encode("utf-8"))


def normal_line(ids):
    return "- %d normal entries added by other chats: %s (pa show <id>)" % (len(ids), ", ".join(ids))


def count_line(k):
    return "- %d more changes (pa changes)" % k


class F10Step2Example(PaCase):
    def live(self):
        """The test writes config.json with mode live before the first pa run (S2 ruling T1)."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

    def prompt(self, n, second):
        """One prompt hook of the chat. Returns its block, "" when it prints nothing."""
        text = "go on %d" % n
        self.transcript(SID, [self.typed_record(SID, self.root, text, "q%d" % n, "uq%d" % n)])
        code, out, _ = self.hook_prompt(SID, self.root, self.path, text, "q%d" % n, now=stamp(second) + "Z")
        self.assertEqual(code, 0)
        if out == "":
            return ""
        got = json.loads(out)["hookSpecificOutput"]
        self.assertEqual(got["hookEventName"], "UserPromptSubmit")
        return got["additionalContext"]

    def receipt_of(self, block):
        marker = block.split("\n")[0][len(HEAD):]
        rows = self.rows(self.common_db(), "SELECT id, bytes, items FROM receipts WHERE hook = 'prompt' "
                                           "AND marker = ?", (marker,))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def test_f10_2_a_over_cap_normal_line_drains(self):
        self.live()
        self.root = self.git_root("lossless-handoff")
        db = self.seed_project(self.root, "LH", 2)
        self.path = self.transcript(SID, [self.typed_record(SID, self.root, "hello there", "p0", "u0")])
        # One entry that the start block shows to this chat, and that another chat archives later.
        self.seed_entry(db, "LH-D1", 2, 1, "old rule", changed_chain="other-chain",
                        content_hash=content_hash(("rule", "old rule", "seeded", "important", "active")))
        stdin = json.dumps({"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=self.root, stdin=stdin, now=stamp(60) + "Z",
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        self.assertIn("LH-D1", json.loads(out)["hookSpecificOutput"]["additionalContext"])

        # Another chat adds 300 normal entries at one time, then archives LH-D1.
        for num in range(2, 2 + NORMAL):
            text = "normal entry %d" % num
            self.seed_entry(db, "LH-D%d" % num, 2, num, text, priority="normal", changed_chain="other-chain",
                            created_at=stamp(120) + ".000Z", changed_at=stamp(120) + ".000Z",
                            content_hash=content_hash(("rule", text, "seeded", "normal", "active")))
        self.execute(db, "UPDATE entries SET status = 'archived', changed_at = ?, content_hash = ? WHERE id = 'LH-D1'",
                     (stamp(180) + ".000Z", content_hash(("rule", "old rule", "seeded", "important", "archived"))))
        # The ids of the line: oldest change first, then the id in byte order. All have one change time.
        ids = sorted("LH-D%d" % num for num in range(2, 2 + NORMAL))
        notice = "- LH-D1 archived"

        # Prompt 1 (G2-A): the short form with the largest m that fits, and the count line.
        # The count is 2: the rest of the normal line is one cut line, the notice is the other.
        first = self.prompt(1, 240)
        marker = first.split("\n")[0][len(HEAD):]
        fits = [m for m in range(1, NORMAL)
                if size(HEAD + marker + "\n\n" + normal_line(ids[:m]) + "\n" + count_line(2)) <= CAP]
        self.assertTrue(fits)
        m = max(fits)
        self.assertEqual(first, HEAD + marker + "\n\n" + normal_line(ids[:m]) + "\n" + count_line(2))
        self.assertLessEqual(size(first), CAP)

        # G2-B: the receipt and the delivery rows hold only the ids that the block shows.
        receipt = self.receipt_of(first)
        self.assertEqual(receipt["bytes"], size(first))
        self.assertEqual(sorted(i[0] for i in json.loads(receipt["items"])), sorted(ids[:m]))
        self.assertEqual({i[1] for i in json.loads(receipt["items"])}, {"line"})
        rows = self.rows(self.common_db(), "SELECT item, form, hook, cycle FROM deliveries WHERE receipt = ?",
                         (receipt["id"],))
        self.assertEqual(sorted(r["item"] for r in rows), sorted(ids[:m]))
        self.assertEqual({(r["form"], r["hook"], r["cycle"]) for r in rows}, {("line", "prompt", 1)})

        # Prompt 2 (G2-C): the other ids and the notice that stood after the line. No count line.
        second = self.prompt(2, 300)
        marker = second.split("\n")[0][len(HEAD):]
        self.assertEqual(second, HEAD + marker + "\n\n" + normal_line(ids[m:]) + "\n" + notice)
        receipt = self.receipt_of(second)
        self.assertEqual(sorted(i[0] for i in json.loads(receipt["items"])), sorted(ids[m:] + ["LH-D1"]))

        # Prompt 3 (G2-C): nothing is left.
        self.assertEqual(self.prompt(3, 360), "")
        rows = self.rows(self.common_db(), "SELECT item FROM deliveries WHERE hook = 'prompt'")
        self.assertEqual(sorted(r["item"] for r in rows), sorted(ids + ["LH-D1"]))


if __name__ == "__main__":
    unittest.main()
