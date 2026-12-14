"""Example test of step 6 of s2-delivery (contract clauses D6-A, D6-C; rulings T3, T6, T10).

After the start block, `pa hook prompt` prints the changes that other chats made, once per cycle.
"""
import hashlib
import json
import os
import unittest

from pa_harness import PaCase


def content_hash(kind, text, why, priority, status, hold=0, rev=1):
    raw = "%s|%s|%s|%s|%s|%d|%d" % (kind, text, why, priority, status, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


class S2Step6Example(PaCase):
    def live(self):
        """Ruling T1: the test writes config.json with mode live before the first pa run."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

    def entry(self, db, num, kind, text, why, priority, stamp, chain):
        self.seed_entry(db, "LH-D%d" % num, 2, num, text, kind=kind, priority=priority, why=why,
                        created_at=stamp, changed_at=stamp, changed_chain=chain,
                        content_hash=content_hash(kind, text, why, priority, "active"))

    def session_start(self, sid, cwd, now, source="startup"):
        path = os.path.join(self.claude, "projects", "-r", sid + ".jsonl")
        if not os.path.exists(path):
            self.transcript(sid, [self.typed_record(sid, cwd, "hello there")])
        stdin = json.dumps({"session_id": sid, "transcript_path": path, "cwd": cwd,
                            "hook_event_name": "SessionStart", "source": source})
        code, out, _ = self.pa("hook", "session-start", cwd=cwd, stdin=stdin, now=now,
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        self.assertTrue(out, "hook session-start printed nothing in live mode")
        return json.loads(out)["hookSpecificOutput"]["additionalContext"]

    def prompt(self, sid, cwd, text, prompt_id, minute):
        """The owner types a message: the transcript record, then the prompt hook. Returns stdout."""
        stamp = "2026-12-02T10:%02d:00" % minute
        path = self.transcript(sid, [self.typed_record(sid, cwd, text, prompt_id=prompt_id,
                                                       uuid="u-" + prompt_id, ts=stamp + ".000Z")])
        code, out, _ = self.hook_prompt(sid, cwd, path, text, prompt_id=prompt_id, now=stamp + "Z")
        self.assertEqual(code, 0)
        return out

    def test_d6_changes_from_other_chats_once_per_cycle(self):
        self.live()
        root = self.git_root("lossless-handoff")
        db = self.seed_project(root, "LH", 2)
        common = self.common_db()
        sid = "sess-0001"
        self.entry(db, 1, "rule", "Run the linter before each commit", "It keeps the diff clean", "important",
                   "2026-12-02T09:00:00.000Z", "other-chain")
        start = self.session_start(sid, root, "2026-12-02T10:05:00Z")
        self.assertIn("- LH-D1 [rule] Run the linter before each commit", start)

        # Another chat adds two entries after the start block of this chat.
        self.entry(db, 2, "rule", "Squash commits before merging", "Reviewers asked for it", "important",
                   "2026-12-02T10:06:00.000Z", "other-chain")
        self.entry(db, 3, "decision", "Use tabs in Makefiles", "Make needs them", "normal",
                   "2026-12-02T10:07:00.000Z", "other-chain")

        out = self.prompt(sid, root, "what is next on the list", "p2", 10)
        self.assertTrue(out, "hook prompt printed nothing in live mode")
        obj = json.loads(out)
        self.assertEqual(list(obj), ["hookSpecificOutput"])
        self.assertEqual(sorted(obj["hookSpecificOutput"]), ["additionalContext", "hookEventName"])
        self.assertEqual(obj["hookSpecificOutput"]["hookEventName"], "UserPromptSubmit")
        block = obj["hookSpecificOutput"]["additionalContext"]

        rows = self.rows(common, "SELECT * FROM receipts WHERE hook = 'prompt'")
        self.assertEqual(len(rows), 1)
        r = rows[0]
        self.assertRegex(r["marker"], r"^PA-R[0-9a-f]{8}$")
        self.assertEqual(block, "[Plot Armor] changes from other chats · " + r["marker"] + "\n\n"
                                "- LH-D2 [rule, important] Squash commits before merging | why: Reviewers asked for it\n"
                                "- 1 normal entries added by other chats: LH-D3 (pa show <id>)")
        raw = block.encode("utf-8")
        self.assertLessEqual(len(raw), 2000)
        self.assertEqual((r["source"], r["step"], r["sid"], r["chain"], r["cycle"], r["project_id"]),
                         (None, None, sid, sid, 1, 2))
        self.assertEqual((r["bytes"], r["sha256"]), (len(raw), hashlib.sha256(raw).hexdigest()))
        self.assertEqual(json.loads(r["items"]), [["LH-D2", "full", "active", "important", 2],
                                                  ["LH-D3", "line", "active", "normal", 2]])
        self.assertEqual(self.rows(common, "SELECT item, form, cycle, receipt FROM deliveries WHERE hook = 'prompt' "
                                           "ORDER BY item"),
                         [{"item": "LH-D2", "form": "full", "cycle": 1, "receipt": r["id"]},
                          {"item": "LH-D3", "form": "line", "cycle": 1, "receipt": r["id"]}])
        self.assertEqual(self.rows(common, "SELECT cycle FROM chains WHERE chain = ?", (sid,)), [{"cycle": 1}])
        # The prompt is stored as owner input, as in S1.
        self.assertEqual(self.rows(common, "SELECT kind FROM owner_inputs WHERE source_id = 'prompt:p2'"),
                         [{"kind": "typed"}])

        # The next message with no new change: nothing printed, no new receipt.
        out = self.prompt(sid, root, "thanks, go on", "p3", 11)
        self.assertEqual(out, "")
        self.assertEqual(self.rows(common, "SELECT count(*) AS n FROM receipts"), [{"n": 2}])


if __name__ == "__main__":
    unittest.main()
