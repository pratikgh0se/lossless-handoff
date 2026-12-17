"""Step 2 (G2-A to G2-F): a normal line over the cap is printed in a short form and drains."""
import json

from f10_helper import (CAP, F10Case, HEAD, REMINDER, content_hash, count_line, normal_line, size,
                        stamp)

SID = "sess-g2-0001"
NORMAL = 300


def largest_m(prefix, ids, suffix):
    fits = [m for m in range(1, len(ids)) if size(prefix + normal_line(ids[:m]) + suffix) <= CAP]
    return max(fits) if fits else None


class G2(F10Case):
    def test_g2_a_b_c_f_short_form_receipt_drain_and_changes(self):
        # One entry that the start block shows to this chat and that another chat archives later.
        self.chat(SID, 60, lambda db: self.add_entries(
            db, [(1, "old rule", "important", stamp(10) + ".000Z", "seeded", "active")]))
        sid = SID
        self.add_normals(self.db, range(2, 2 + NORMAL), lambda n: stamp(120) + ".000Z")
        self.execute(self.db, "UPDATE entries SET status = 'archived', changed_at = ?, content_hash = ? "
                              "WHERE id = 'LH-D1'",
                     (stamp(180) + ".000Z", content_hash(("rule", "old rule", "seeded", "important", "archived"))))
        ids = sorted("LH-D%d" % n for n in range(2, 2 + NORMAL))
        notice = "- LH-D1 archived"

        first = self.p(1, 240)
        marker = self.marker_of(first)
        prefix = HEAD + marker + "\n\n"
        m = largest_m(prefix, ids, "\n" + count_line(2))
        self.assertIsNotNone(m)
        self.assertEqual(first, prefix + normal_line(ids[:m]) + "\n" + count_line(2))
        self.assertLessEqual(size(first), CAP)

        receipt = self.receipt_of(first)
        self.assertEqual(receipt["bytes"], size(first))
        items = json.loads(receipt["items"])
        self.assertEqual(sorted(i[0] for i in items), sorted(ids[:m]))
        self.assertEqual({i[1] for i in items}, {"line"})
        rows = self.rows(self.common_db(), "SELECT item, form, hook, cycle FROM deliveries WHERE receipt = ?",
                         (receipt["id"],))
        self.assertEqual(sorted(r["item"] for r in rows), sorted(ids[:m]))
        self.assertEqual({(r["form"], r["hook"], r["cycle"]) for r in rows}, {("line", "prompt", 1)})

        # G2-F (e): pa changes prints the normal line in full, and writes no delivery row.
        n_before = len(self.rows(self.common_db(), "SELECT item FROM deliveries"))
        code, out, _ = self.pa("changes", cwd=self.root, now=stamp(250) + "Z", CLAUDE_CODE_SESSION_ID=sid)
        self.assertEqual(code, 0)
        self.assertIn(normal_line(ids), out)
        self.assertEqual(len(self.rows(self.common_db(), "SELECT item FROM deliveries")), n_before)

        second = self.p(2, 300)
        self.assertEqual(second, HEAD + self.marker_of(second) + "\n\n" + normal_line(ids[m:]) + "\n" + notice)
        self.assertEqual(self.p(3, 360), "")
        rows = self.rows(self.common_db(), "SELECT item FROM deliveries WHERE hook = 'prompt'")
        self.assertEqual(sorted(r["item"] for r in rows), sorted(ids + ["LH-D1"]))

    def test_g2_a_c_no_lines_after_and_repeated_short_form(self):
        self.chat("sess-g2-0002", 60)
        total = 450
        # Two change times: the ids of the older time come first, each group in byte order.
        self.add_normals(self.db, range(2, 2 + total),
                         lambda n: stamp(120 if n % 2 else 121) + ".000Z")
        nums = list(range(2, 2 + total))
        ids = sorted("LH-D%d" % n for n in nums if n % 2) + sorted("LH-D%d" % n for n in nums if not n % 2)
        rest, blocks = list(ids), []
        for n in range(1, 9):
            block = self.p(n, 200 + 10 * n)
            if block == "":
                break
            self.assertLessEqual(size(block), CAP)
            prefix = HEAD + self.marker_of(block) + "\n\n"
            if size(prefix + normal_line(rest)) <= CAP:
                self.assertEqual(block, prefix + normal_line(rest))
                used = len(rest)
            else:
                used = largest_m(prefix, rest, "\n" + count_line(1))
                self.assertEqual(block, prefix + normal_line(rest[:used]) + "\n" + count_line(1))
            rest = rest[used:]
            blocks.append(block)
        self.assertGreaterEqual(len(blocks), 3)
        self.assertEqual(rest, [])
        rows = self.rows(self.common_db(), "SELECT item FROM deliveries WHERE hook = 'prompt'")
        self.assertEqual(sorted(r["item"] for r in rows), sorted(ids))

    def test_g2_d_lines_before_stay(self):
        self.chat("sess-g2-0003", 60)
        line1 = self.add_important(self.db, 1, "pin the base image digest", stamp(100) + ".000Z")
        line2 = self.add_important(self.db, 2, "review the alert rules monthly", stamp(110) + ".000Z")
        self.add_normals(self.db, range(3, 3 + NORMAL), lambda n: stamp(120) + ".000Z")
        ids = sorted("LH-D%d" % n for n in range(3, 3 + NORMAL))
        block = self.p(1, 240)
        prefix = HEAD + self.marker_of(block) + "\n\n" + line1 + "\n" + line2 + "\n"
        m = largest_m(prefix, ids, "\n" + count_line(1))
        self.assertIsNotNone(m)
        self.assertEqual(block, prefix + normal_line(ids[:m]) + "\n" + count_line(1))
        items = json.loads(self.receipt_of(block)["items"])
        self.assertEqual(sorted((i[0], i[1]) for i in items),
                         sorted([("LH-D1", "full"), ("LH-D2", "full")] + [(i, "line") for i in ids[:m]]))

    def test_g2_e_sections_in_front_count(self):
        self.chat("sess-g2-0004", 60)
        self.add_normals(self.db, range(2, 2 + NORMAL), lambda n: stamp(120) + ".000Z")
        ids = sorted("LH-D%d" % n for n in range(2, 2 + NORMAL))
        block = self.p(1, 240, text="do handoff")
        prefix = HEAD + self.marker_of(block) + "\n\n" + REMINDER + "\n\n"
        m = largest_m(prefix, ids, "\n" + count_line(1))
        self.assertIsNotNone(m)
        self.assertEqual(block, prefix + normal_line(ids[:m]) + "\n" + count_line(1))
        self.assertLessEqual(size(block), CAP)

    def test_g2_f_a_short_normal_line_in_full(self):
        self.chat("sess-g2-0005", 60)
        self.add_normals(self.db, range(2, 5), lambda n: stamp(120) + ".000Z")
        block = self.p(1, 240)
        self.assertEqual(block, HEAD + self.marker_of(block) + "\n\n" +
                         "- 3 normal entries added by other chats: LH-D2, LH-D3, LH-D4 (pa show <id>)")
