"""Example test of f15-clean-output (contract clauses F15-A, F15-B, F15-C, F15-D, F15-E, F15-F, F15-K, F15-N, F15-O).

1. An entry, a why, a quote and a question that were written straight into the store with control
   characters and reserved strings of LLD 4.2 print as their D value (contract ruling R1) from `pa list`,
   `pa show` and `pa ask`, in the text form and with `--json`. `pa list --questions` keeps only the own
   tag of a question (ruling R2); `pa ask` keeps a last ` [q:<8 hex>]` (ruling R3); every other `[q:`
   becomes `[x]`. A number, a null, an id and a time stay as they are. No stored row changes.
2. A clean entry still accepts its answer: typed for the option `Save`, and by a pop-up that is the output
   of `pa ask` for the strict option `Save for all projects`. A strict question whose row was edited by
   hand to hold a reserved string is refused with `question_not_shown`, and its entry does not change.

The binary before this work prints the stored text as it is, and applies the strict answer of the edited
question.

This file also holds `F15Case`, the helper class of the tests of this work, and the reference functions
`D`, `Q`, `A` and `cut100` of the contract.
"""
import json
import os
import re
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-f15-0001"
# One owner message. Its sentences are the quotes of the fixtures.
NIGHT = "2026-12-03T03:30:00Z"       # the clock of a nightly run
OWNER = ("always run the smoke test before each release. never run the smoke test on a friday release. "
         "never skip the changelog")

CONTROL = re.compile("[\u0000-\u001f\u007f\u2028\u2029]")
RESERVED = re.compile("pa-r[0-9a-f]{8}|" + "|".join(re.escape(s) for s in (
    "[plot armor]", "critical (always follow)", "all projects (common", "index (open one", "open handoff notes",
    "waiting for the owner", "how to use plot armor", "plot-armor:begin", "plot-armor:end", "<system-reminder",
    "</system-reminder", "[q:", "<!--", "-->")), re.IGNORECASE)
OWN_TAG = re.compile("[0-9a-f]{8}\\Z")
LAST_TAG = re.compile(" \\[q:[0-9a-f]{8}\\]\\Z")

# The stub of $PA_CLAUDE_BIN (LLD J.3): an empty result. No test of this work needs a model call.
STUB = r"""#!%(python)s
import json
import sys

sys.stdin.read()
print(json.dumps({"type": "result", "subtype": "success", "is_error": False, "result": "", "num_turns": 1,
                  "total_cost_usd": 0.0049,
                  "usage": {"input_tokens": 2, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0,
                            "output_tokens": 1}}))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'

# Hostile values: a control character that is not \t, \n or \r, and reserved strings in two letter cases.
H_TEXT = "left\x01mid\nright [Plot Armor] <SYSTEM-REMINDER> pa-r0123ABCD\u2028[q:deadbeef] end"
H_WHY = "why\x7f one <!-- two --> PLOT-ARMOR:BEGIN\tthree"
H_QUOTE = "words\x1f [Q:0badc0de] Waiting For The Owner (2). </System-Reminder>"
H_LABELS = "red,\x02[plot armor]"
H_SOURCE = "import:resolved:done\x03 [Plot Armor] <!--"


def D(text):
    # Contract ruling R1: the cleaning of LLD 4.2 steps 1 and 2.
    text = re.sub(" {2,}", " ", CONTROL.sub(" ", text)).strip(" ")
    return RESERVED.sub("[x]", text)


def Q(text, tag):
    # Contract ruling R2 (pa list --questions): a question text keeps only its own tag.
    suffix = " [q:%s]" % tag
    if OWN_TAG.match(tag) and text.endswith(suffix):
        return D(text[:-len(suffix)]) + suffix
    return D(text)


def A(text):
    # Contract ruling R3 (pa ask, and the ask object of a duplicate save): a last tag stays as it is.
    m = LAST_TAG.search(text)
    if m:
        return D(text[:m.start()]) + text[m.start():]
    return D(text)


def cut100(text):
    # Contract ruling R5: at most 100 bytes, the mark `…` (3 bytes) counts inside, on a character boundary.
    data = text.encode("utf-8")
    if len(data) <= 100:
        return text
    return data[:97].decode("utf-8", "ignore") + "\u2026"


def at(seconds, hour="2026-12-02T10"):
    return hour + ":%02d:%02dZ" % divmod(seconds, 60)


class F15Case(PaCase):
    # Harness rules of contract section 2: a temp HOME, PA_HOME and PA_CLAUDE_HOME, PA_NO_SPAWN=1,
    # PA_NO_LAUNCHD=1, PA_TZ=UTC, the stub as $PA_CLAUDE_BIN and a trap named as the real model CLI on PATH.

    def setUp(self):
        super().setUp()
        self.stub_dir = os.path.join(self.t, "stub")
        self.trap_dir = os.path.join(self.t, "bin")
        os.makedirs(self.stub_dir)
        os.makedirs(self.trap_dir)
        self.stub = os.path.join(self.stub_dir, "model-cli")
        for path, text in ((self.stub, STUB % {"python": sys.executable}),
                           (os.path.join(self.trap_dir, "claude"), TRAP)):
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)
            os.chmod(path, 0o755)
        self.paths = {}
        self.uid = 0
        self.clock = 0
        self.hour = "2026-12-02T10"
        self.addCleanup(self.no_trap_call)

    def no_trap_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))

    def env(self, now=NOW, **extra):
        e = super().env(now)
        e.update({"PA_NO_LAUNCHD": "1", "PA_TZ": "UTC", "PA_CLAUDE_BIN": self.stub,
                  "PATH": self.trap_dir + os.pathsep + e["PATH"]})
        e.update(extra)
        return e

    def tick(self, seconds=10):
        # The next clock value of the chat, as RFC 3339.
        self.clock += seconds
        return at(self.clock, self.hour)

    def later(self, hour="2026-12-03T04"):
        # Move the chat clock after a nightly run (NIGHT), so that the chat can answer its questions.
        self.hour, self.clock = hour, 0

    # ---- chats ------------------------------------------------------------------
    def live(self):
        # Mode live: the test writes config.json before the first pa run.
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            json.dump({"mode": "live"}, f)
        os.chmod(path, 0o600)
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)

    def chat(self, sid=SID, text=OWNER, name="lossless-handoff"):
        # An interactive session in a git project: one typed owner record and its prompt hook.
        root = os.path.join(self.t, "roots", name)
        if not os.path.isdir(root):
            root = self.git_root(name)
        self.say(sid, root, text, now=NOW)
        return root

    def say(self, sid, root, text, now):
        # The owner types `text` at the clock `now`: the transcript record and its prompt hook.
        self.uid += 1
        prompt_id = "p%d-%s" % (self.uid, sid)
        record = self.typed_record(sid, root, text, prompt_id, uuid="u%d" % self.uid, ts=now[:-1] + ".000Z")
        self.paths[sid] = self.transcript(sid, [record])
        self.assertEqual(self.hook_prompt(sid, root, self.paths[sid], text, prompt_id, now=now)[0], 0)

    def shows(self, sid, root, text, now):
        # The model writes `text` (a question with its tag) into the chat.
        self.uid += 1
        self.transcript(sid, [{"type": "assistant", "uuid": "a%d" % self.uid, "parentUuid": None,
                               "sessionId": sid, "timestamp": now[:-1] + ".000Z", "cwd": root,
                               "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}])

    def project_id(self, sid=SID):
        rows = self.rows(self.common_db(),
                         "SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (sid,))
        self.assertEqual(len(rows), 1)
        return rows[0]["project_id"]

    # ---- rows ---------------------------------------------------------------------
    def save(self, root, *args, sid=SID, now=NOW):
        code, res = self.pa_json("save", *args, cwd=root, now=now, CLAUDE_CODE_SESSION_ID=sid)
        self.assertEqual(code, 0)
        return res

    def insert(self, db, table, **row):
        keys = list(row)
        self.execute(db, "INSERT INTO %s (%s) VALUES (%s)" % (table, ",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])

    def seed_question(self, db, ids, text, options):
        # A pending flag question that no chat owns, written straight into the store. ids = (question id, tag,
        # entry id).
        self.insert(db, "questions", id=ids[0], tag=ids[1], entry_id=ids[2], conflict_id=None, chain=None,
                    reasons='["flag"]', strict=0, text=text, options=json.dumps(options),
                    status="pending", asked_at=NOW_MS)

    def waiting(self, db, entry_id, **cols):
        # Make a `pa save` entry a waiting entry (f39): a held distiller entry with no question, then `cols`.
        cols = dict({"origin": "distiller", "changed_chain": "distiller", "hold": 1}, **cols)
        self.execute(db, "UPDATE entries SET %s WHERE id = ?" % ", ".join(k + " = ?" for k in cols),
                     list(cols.values()) + [entry_id])
        self.execute(db, "DELETE FROM questions WHERE entry_id = ?", (entry_id,))

    def nightly(self, now=NIGHT):
        code, out, _ = self.pa("nightly", "--no-backup", now=now)
        self.assertEqual((code, out), (0, ""))

    def pending(self, db, entry_id):
        return self.rows(db, "SELECT * FROM questions WHERE entry_id = ? AND status = 'pending' ORDER BY id",
                         (entry_id,))

    def snapshot(self, db, tables=("entries", "sources", "questions")):
        return {t: self.rows(db, "SELECT * FROM %s ORDER BY 1" % t) for t in tables}

    # ---- the three commands ---------------------------------------------------------
    def out(self, *args, **kw):
        # A read command: exit 0. Returns stdout.
        code, out, _ = self.pa(*args, **kw)
        self.assertEqual(code, 0)
        return out

    def out_json(self, *args, **kw):
        out = self.out(*args, **kw)
        self.assertTrue(out.endswith("\n") and out.count("\n") == 1)        # one line
        return json.loads(out)

    def ask(self, ref):
        return self.out_json("ask", ref)

    # ---- answers --------------------------------------------------------------------
    def typed_answer(self, chat, ref, words, choice):
        # The chat (session id, root) shows the question text that `pa ask` prints, the owner types `words`,
        # the chat runs `pa answer`. Returns (exit code, result object).
        sid, root = chat
        shown = self.ask(ref)["questions"][0]["question"]
        self.shows(sid, root, shown, self.tick())
        self.say(sid, root, words, self.tick())
        return self.pa_json("answer", ref, "--choice", choice, "--quote", words, cwd=root, now=self.tick(),
                            CLAUDE_CODE_SESSION_ID=sid)

    def popup_answer(self, chat, ref, label):
        # The chat (session id, root) passes the output of `pa ask` unchanged to AskUserQuestion, the owner
        # picks `label`, the chat runs `pa answer`. Returns (exit code, result object, the pop-up input).
        sid, root = chat
        tool_input = self.ask(ref)
        question = tool_input["questions"][0]["question"]
        self.uid += 1
        tool_id = "toolu_f15_%d" % self.uid
        before, after = self.tick(), self.tick()
        self.transcript(sid, [{"type": "assistant", "uuid": "a%d" % self.uid, "parentUuid": None,
                               "sessionId": sid, "timestamp": before[:-1] + ".000Z", "cwd": root,
                               "message": {"role": "assistant", "content": [
                                   {"type": "tool_use", "id": tool_id, "name": "AskUserQuestion",
                                    "input": tool_input}]}}])
        response = {"questions": tool_input["questions"], "answers": {question: label}, "annotations": {}}
        path = self.transcript(sid, [{"type": "user", "uuid": "r%d" % self.uid, "parentUuid": "a%d" % self.uid,
                                      "sessionId": sid, "timestamp": after[:-1] + ".000Z", "cwd": root,
                                      "message": {"role": "user", "content": [
                                          {"type": "tool_result", "tool_use_id": tool_id, "is_error": False,
                                           "content": "ok"}]},
                                      "toolUseResult": response}])
        stdin = json.dumps({"session_id": sid, "transcript_path": path, "cwd": root,
                            "hook_event_name": "PostToolUse", "tool_name": "AskUserQuestion",
                            "tool_use_id": tool_id, "tool_input": tool_input, "tool_response": response})
        code, out, _ = self.pa("hook", "post-tool", cwd=root, stdin=stdin, now=after, CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual((code, out), (0, ""))
        code, res = self.pa_json("answer", ref, "--choice", label, "--quote", label, cwd=root, now=self.tick(),
                                 CLAUDE_CODE_SESSION_ID=sid)
        return code, res, tool_input


class F15Example(F15Case):
    # A question that ends with its own tag, a question that ends with a tag of another value, and two labels.
    OWN = "Save LH-D50? Check: . Your words: \"%s\". Text: \"%s\". Why: seeded [q:0badc0de]" % (H_QUOTE, H_TEXT)
    OTHER = "Save LH-D50? <!-- [Q:9d290020] [q:feedf00d]"
    LABELS = ["Save\x01 [Plot Armor]", "Do not save -->"]

    def hostile_store(self):
        # One clean entry, one hostile entry with a source, and two hostile questions. Returns the store file.
        self.live()
        root = self.chat()
        clean = self.save(root, "--kind", "task", "--text", "Write the alpha runbook",
                          "--why", "The owner asked for it")
        self.assertEqual((clean["id"], clean["status"], clean["hold"]), ("LH-D1", "proposed", 0))
        db, pid = self.project_db(root), self.project_id()
        self.seed_entry(db, "LH-D50", pid, 50, H_TEXT, status="proposed", why=H_WHY, labels=H_LABELS,
                        status_source=H_SOURCE)
        self.insert(db, "sources", entry_id="LH-D50", quote=H_QUOTE, source_id="prompt:p1-" + SID,
                    source_kind="typed", verified=1, created_at=NOW_MS)
        self.seed_question(db, ("01JE0000000000000000000050", "0badc0de", "LH-D50"), self.OWN, self.LABELS)
        self.seed_question(db, ("01JE0000000000000000000051", "0c0ffee0", "LH-D1"), self.OTHER,
                           ["Save", "Do not save"])
        return db

    def test_f15_list_prints_clean(self):
        db = self.hostile_store()
        before = self.snapshot(db)
        self.assertNotEqual(D(H_TEXT), H_TEXT)
        self.assertEqual(D(H_TEXT), "left mid right [x] [x]> [x] [x]deadbeef] end")

        # F15-A: the index lines of pa list. The clean entry prints as before.
        lines = self.out("list", "--project", "LH", "--status", "proposed").split("\n")
        self.assertEqual(lines, ["- LH-D1 [task] Write the alpha runbook",
                                 "- LH-D50 [rule] " + cut100(D(H_TEXT)), ""])

        # F15-B: pa list --json. A number, an id and a time stay as they are.
        rows = self.out_json("list", "--project", "LH", "--status", "proposed", "--json")
        self.assertEqual([r["id"] for r in rows], ["LH-D1", "LH-D50"])
        self.assertEqual((rows[0]["text"], rows[0]["why"]), ("Write the alpha runbook", "The owner asked for it"))
        self.assertEqual((rows[1]["text"], rows[1]["why"]), (D(H_TEXT), D(H_WHY)))
        self.assertEqual((rows[1]["hold"], rows[1]["kind"], rows[1]["created_at"]), (0, "rule", NOW_MS))
        self.assertIs(type(rows[1]["hold"]), int)

        # F15-C: pa list --questions. The own tag stays; a tag of another value does not.
        want = [("01JE0000000000000000000050", "0badc0de", Q(self.OWN, "0badc0de")),
                ("01JE0000000000000000000051", "0c0ffee0", Q(self.OTHER, "0c0ffee0"))]
        self.assertEqual(want[0][2].count("[q:"), 1)
        self.assertNotIn("[q:", want[1][2].lower())
        lines = self.out("list", "--project", "LH", "--questions").split("\n")
        self.assertEqual(lines, ["%s %s %s" % w for w in want] + [""])
        rows = self.out_json("list", "--project", "LH", "--questions", "--json")
        self.assertEqual([(r["id"], r["tag"], r["text"]) for r in rows], want)
        self.assertEqual(self.snapshot(db), before)               # F15-K: no stored row changes

    def test_f15_show_and_ask_print_clean(self):
        db = self.hostile_store()
        before = self.snapshot(db)

        # F15-D: pa show --json, also the nested quote. Numbers and nulls stay.
        got = self.out_json("show", "LH-D50", "--json")
        self.assertEqual((got["text"], got["why"], got["labels"]), (D(H_TEXT), D(H_WHY), D(H_LABELS)))
        self.assertEqual(got["status_source"], "import:resolved:done [x] [x]")
        self.assertEqual(got["sources"], [{"quote": D(H_QUOTE), "source_id": "prompt:p1-" + SID,
                                           "source_kind": "typed", "verified": 1}])
        self.assertEqual((got["id"], got["file"], got["num"], got["hold"], got["moved_to"], got["resolved_to"],
                          got["created_at"], got["links"], got["conflicts"]),
                         ("LH-D50", "LH", 50, 0, None, None, NOW_MS, [], []))

        # F15-E: the text form of pa show: one line for each key.
        text = self.out("show", "LH-D50")
        shown = dict(line.split(": ", 1) for line in text.split("\n") if line)
        self.assertEqual(len(shown), len(got))                    # a stored line break starts no new line
        self.assertEqual((shown["text"], shown["why"], shown["labels"]), (D(H_TEXT), D(H_WHY), D(H_LABELS)))
        self.assertEqual(shown["status_source"], D(H_SOURCE))
        self.assertEqual(shown["sources"], "map[quote:%s source_id:prompt:p1-%s source_kind:typed verified:1]"
                         % (D(H_QUOTE), SID))

        # F15-F: pa ask. A last tag stays, also the tag of another value.
        self.assertEqual(self.ask("0badc0de"), {"questions": [{
            "question": A(self.OWN), "header": "Plot Armor", "multiSelect": False,
            "options": [{"label": D(l), "description": ""} for l in self.LABELS]}]})
        self.assertEqual(A(self.OWN), Q(self.OWN, "0badc0de"))
        self.assertEqual(A(self.OTHER), "Save LH-D50? [x] [x]9d290020] [q:feedf00d]")
        self.assertEqual(self.ask("01JE0000000000000000000051")["questions"][0]["question"], A(self.OTHER))

        # F15-K: no stored row changes.
        self.assertEqual(self.snapshot(db), before)

    def test_f15_clean_entry_accepts_its_answer(self):
        self.live()
        root = self.chat()
        # A flag question: the option Save is not strict, so a typed answer applies it.
        flag = self.save(root, "--kind", "task", "--text", "Skip the changelog", "--why", "The owner said so",
                         "--quote", "never skip the changelog")
        self.assertEqual((flag["ask"]["reasons"], flag["ask"]["strict"]), (["flag"], False))
        self.assertEqual(self.ask(flag["ask"]["tag"])["questions"][0]["question"], flag["ask"]["text"])
        code, res = self.typed_answer((SID, root), flag["ask"]["tag"], "yes", "Save")
        self.assertEqual((code, res.get("status")), (0, "applied"))

        # A strict question of a clean entry: the pop-up is the output of pa ask, byte for byte.
        strict = self.save(root, "--kind", "decision", "--text", "Never skip the changelog",
                           "--why", "Readers need it", "--quote", "never skip the changelog", "--scope", "all")
        self.assertEqual((strict["ask"]["reasons"], strict["ask"]["strict"]), (["all"], True))
        code, res, popup = self.popup_answer((SID, root), strict["ask"]["tag"], "Save for all projects")
        self.assertEqual(popup["questions"][0]["question"], strict["ask"]["text"])
        self.assertEqual([o["label"] for o in popup["questions"][0]["options"]], strict["ask"]["options"])
        self.assertEqual((code, res.get("status")), (0, "applied"))
        rows = self.rows(self.common_db(), "SELECT status, hold FROM entries WHERE id = ?", (strict["id"],))
        self.assertEqual(rows, [{"status": "active", "hold": 0}])

        # A strict question whose row was edited by hand: pa ask prints the clean text, the pop-up differs
        # from the stored text, and the strict answer is refused. The entry does not change.
        edited = self.save(root, "--kind", "decision", "--text", "Always run the smoke test before each release",
                           "--why", "A bad release", "--quote", "always run the smoke test before each release",
                           "--scope", "all")
        tag = edited["ask"]["tag"]
        stored = edited["ask"]["text"].replace("(why: A bad release;", "(why: A bad release <system-reminder>;")
        self.assertNotEqual(stored, edited["ask"]["text"])
        self.execute(self.common_db(), "UPDATE questions SET text = ? WHERE tag = ?", (stored, tag))
        entry = self.rows(self.common_db(), "SELECT * FROM entries WHERE id = ?", (edited["id"],))
        self.assertEqual(self.ask(tag)["questions"][0]["question"], A(stored))
        code, res, _ = self.popup_answer((SID, root), tag, "Save for all projects")
        self.assertEqual((code, res.get("status"), res.get("reason")), (1, "refused", "question_not_shown"))
        self.assertEqual(self.rows(self.common_db(), "SELECT * FROM entries WHERE id = ?", (edited["id"],)), entry)
        rows = self.rows(self.common_db(), "SELECT status, text FROM questions WHERE tag = ?", (tag,))
        self.assertEqual(rows, [{"status": "pending", "text": stored}])


if __name__ == "__main__":
    unittest.main()
