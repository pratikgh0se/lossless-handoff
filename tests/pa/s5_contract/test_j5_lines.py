"""Step 5: output lines become entries (S5-5A to S5-5K)."""
import json
import unittest

from s5_helper import (MASK, QUOTE, SID, TEXT, TOKEN, WHY, S5Case, at, job_id, line, ms, said, task)

SHIP = "tag the deploy commit with its ticket number"
MIGRATE = "keep database migrations backward compatible"
ENGLISH = "write commit messages in plain english for all projects"
MESSAGE = "%s. also %s. also %s. also %s" % (QUOTE, SHIP, MIGRATE, ENGLISH)

ENTRY_COLS = "id, kind, text, why, priority, status, hold, trust, origin, changed_chain"
TEN = ["Rotate the signing certificate", "Upgrade the compiler", "Remove dead feature flags",
       "Document the release steps", "Benchmark the parser", "Archive the old logs", "Refactor billing module",
       "Translate onboarding guide", "Audit access tokens", "Migrate the cache layer"]


class Step5(S5Case):
    def ready(self, records=()):
        self.live()
        self.session(text=MESSAGE)
        self.add(list(records))
        self.notes()

    def run_job(self, n, text, second=30):
        self.plan(result=text)
        self.seed_job(n, created_at=ms(second))
        self.drain(now=at(second))

    def entries(self):
        out = []
        for db in self.stores():
            out += self.rows("SELECT %s FROM entries" % ENTRY_COLS, db=db)
        return out

    def counts(self, n):
        lines = self.job_lines(n)
        self.assertEqual(len(lines), 1)
        return lines[0].get("status"), lines[0].get("lines_valid"), lines[0].get("lines_invalid")

    def only(self, text):
        found = [e for e in self.entries() if e["text"] == text]
        self.assertEqual(len(found), 1)
        return found[0]

    def questions_of(self, entry_id):
        return [q for q in self.every_row("questions")
                if any(isinstance(v, str) and entry_id in v for v in q.values())]

    # ---- S5-5A ----------------------------------------------------------------
    def stored(self, kind, text, quote):
        self.ready()
        self.run_job(1, line(kind=kind, text=text, quote=quote, priority="normal"))
        entry = self.only(text)
        self.assertEqual({k: entry[k] for k in entry if k != "id"}, {
            "kind": kind, "text": text, "why": WHY, "priority": "normal", "status": "proposed", "hold": 0,
            "trust": "owner", "origin": "distiller", "changed_chain": "distiller"})
        self.assertEqual(self.rows("SELECT quote, source_id, source_kind, verified FROM sources WHERE entry_id = ?",
                                   (entry["id"],), self.project_db()),
                         [{"quote": quote, "source_id": "prompt:p1", "source_kind": "typed", "verified": 1}])
        self.assertEqual(self.questions_of(entry["id"]), [])

    def test_S5_5A_valid_decision_line_becomes_an_owner_entry_with_a_verified_source(self):
        self.stored("decision", TEXT, QUOTE)

    def test_S5_5A_valid_rule_line_becomes_an_owner_entry_with_a_verified_source(self):
        self.stored("rule", "Tag the deploy commit with its ticket number", SHIP)

    # ---- S5-5B ----------------------------------------------------------------
    def dropped(self, bad, records=()):
        self.ready(list(records))
        self.run_job(1, "\n".join([bad, task("Keep this task")]))
        self.assertEqual([e["text"] for e in self.entries()], ["Keep this task"])
        self.assertEqual(self.counts(1), ("done", 1, 1))

    def bad(self, **kw):
        return line(**dict({"text": "Deploy on Fridays"}, **kw))

    CLAUDE_AND_TOOL = [said("I will deploy on fridays only", tools=[("toolu_1", "echo ship it on friday night")])]

    def test_S5_5B_quote_not_in_the_named_owner_segment_is_dropped(self):
        self.dropped(self.bad(quote="the owner approved a friday deploy"))

    def test_S5_5B_seg_naming_a_claude_segment_is_dropped_even_with_the_quote_in_it(self):
        self.dropped(self.bad(quote="deploy on fridays only", seg="S2"), self.CLAUDE_AND_TOOL)

    def test_S5_5B_seg_naming_a_tool_segment_is_dropped_even_with_the_quote_in_it(self):
        self.dropped(self.bad(quote="ship it on friday night", seg="S3"), self.CLAUDE_AND_TOOL)

    def test_S5_5B_unknown_seg_is_dropped(self):
        self.dropped(self.bad(seg="S99"))

    def test_S5_5B_line_that_is_not_json_is_dropped_when_another_counted_line_is_json(self):
        self.dropped("this line is not json")

    def test_S5_5B_bad_kind_is_dropped(self):
        self.dropped(self.bad(kind="note"))

    def test_S5_5B_bad_priority_is_dropped(self):
        self.dropped(self.bad(priority="urgent"))

    def test_S5_5B_bad_scope_is_dropped(self):
        self.dropped(self.bad(scope="team"))

    def test_S5_5B_text_of_400_bytes_is_dropped(self):
        self.dropped(task("z" * 400))

    def test_S5_5B_scope_all_with_task_is_dropped(self):
        self.dropped(task("Task for every repository", scope="all"))

    def test_S5_5B_scope_all_with_dead_end_is_dropped(self):
        self.dropped(task("Dead end for every repository", kind="dead_end", scope="all"))

    def test_S5_5B_each_line_after_the_tenth_is_dropped_and_counted(self):
        self.ready()
        self.run_job(1, "\n".join([task(t) for t in TEN] + [task("Line after the tenth")]))
        self.assertEqual(sorted(e["text"] for e in self.entries()), sorted(TEN))
        self.assertEqual(self.counts(1), ("done", 10, 1))

    # ---- S5-5C ----------------------------------------------------------------
    def test_S5_5C_valid_task_line_with_empty_quote_is_a_claude_entry_without_source(self):
        self.ready()
        self.run_job(1, task("Write the upgrade guide"))
        entry = self.only("Write the upgrade guide")
        self.assertEqual((entry["kind"], entry["trust"], entry["origin"]), ("task", "claude", "distiller"))
        self.assertEqual(self.rows("SELECT * FROM sources WHERE entry_id = ?", (entry["id"],), self.project_db()), [])

    def test_S5_5C_valid_dead_end_line_with_empty_quote_is_a_claude_entry_without_source(self):
        self.ready()
        self.run_job(1, task("Polling the log file lost events", kind="dead_end", priority="normal"))
        entry = self.only("Polling the log file lost events")
        self.assertEqual((entry["kind"], entry["trust"], entry["origin"]), ("dead_end", "claude", "distiller"))
        self.assertEqual(self.rows("SELECT * FROM sources WHERE entry_id = ?", (entry["id"],), self.project_db()), [])

    def test_S5_5C_no_distiller_rule_or_decision_has_a_trust_other_than_owner(self):
        self.ready()
        self.run_job(1, "\n".join([line(), line(kind="rule", text="Tag the deploy commit with its ticket number",
                                                quote=SHIP), task("Write the upgrade guide")]))
        found = [e for e in self.entries() if e["origin"] == "distiller" and e["kind"] in ("rule", "decision")]
        self.assertEqual(len(found), 2)
        self.assertEqual([e["trust"] for e in found], ["owner"] * 2)

    # ---- S5-5D ----------------------------------------------------------------
    def test_S5_5D_job_line_counts_valid_and_invalid_lines_and_job_ends_done(self):
        self.ready()
        self.run_job(1, "\n".join([line(), task("Write the upgrade guide"), "not json at all"]))
        self.assertEqual(self.counts(1), ("done", 2, 1))
        self.assertEqual(self.job(1)["status"], "done")

    def test_S5_5D_distill_off_moves_to_the_window_end(self):
        self.ready()
        self.run_job(1, line())
        self.assertEqual(self.col("distill_off"), self.size())

    def test_S5_5D_events_log_holds_no_entry_text_quote_or_segment_text(self):
        self.ready()
        self.run_job(1, "\n".join([line(), task("Write the upgrade guide")]))
        log = self.log_text()
        for text in (TEXT, WHY, QUOTE, "smoke test", "Write the upgrade guide", MESSAGE, "note 0"):
            self.assertNotIn(text, log)

    # ---- S5-5E ----------------------------------------------------------------
    def test_S5_5E_critical_line_is_proposed_with_hold_1_and_one_pending_question(self):
        self.ready()
        self.run_job(1, line(kind="rule", text="Tag the deploy commit with its ticket number", quote=SHIP,
                             priority="critical"))
        entry = self.only("Tag the deploy commit with its ticket number")
        self.assertEqual((entry["status"], entry["hold"]), ("proposed", 1))
        found = self.questions_of(entry["id"])
        self.assertEqual(len(found), 1)
        self.assertEqual(found[0].get("status", "pending"), "pending")

    def test_S5_5E_scope_all_line_is_in_the_common_file_with_hold_1_and_one_pending_question(self):
        self.ready()
        self.run_job(1, line(text="Write commit messages in plain English for all projects", quote=ENGLISH,
                             scope="all"))
        entry = self.only("Write commit messages in plain English for all projects")
        self.assertEqual((entry["status"], entry["hold"]), ("proposed", 1))
        self.assertEqual([r["id"] for r in self.rows("SELECT id FROM entries", db=self.common_db())], [entry["id"]])
        found = self.questions_of(entry["id"])
        self.assertEqual(len(found), 1)
        self.assertEqual(found[0].get("status", "pending"), "pending")

    # ---- S5-5F ----------------------------------------------------------------
    SAVES = {"proposed": (TEXT, QUOTE),
             "active": ("Tag the deploy commit with its ticket number", SHIP),
             "rejected": ("Keep database migrations backward compatible", MIGRATE),
             "archived": ("Write commit messages in plain English for all projects", ENGLISH)}

    def duplicate_of(self, status):
        self.ready()
        text, quote = self.SAVES[status]
        code, out = self.pa("save", "--kind", "decision", "--text", text, "--why", WHY, "--quote", quote,
                            cwd=self.root, CLAUDE_CODE_SESSION_ID=SID)
        self.assertEqual(code, 0)
        entry_id = json.loads(out)["id"]
        self.rows("UPDATE entries SET status = ?, changed_at = ? WHERE id = ?",
                  (status, ms(1), entry_id), self.project_db())
        before = self.entries()
        self.run_job(1, line(text=text, quote=quote))
        self.assertEqual(self.entries(), before)
        self.assertEqual(self.job(1)["status"], "done")
        return entry_id

    def test_S5_5F_duplicate_of_a_proposed_pa_save_entry_makes_no_entry_and_logs_capture_both(self):
        entry_id = self.duplicate_of("proposed")
        self.assertEqual([e.get("entry_id") for e in self.events("capture_both")], [entry_id])

    def test_S5_5F_duplicate_of_an_active_pa_save_entry_makes_no_entry_and_logs_capture_both(self):
        entry_id = self.duplicate_of("active")
        self.assertEqual([e.get("entry_id") for e in self.events("capture_both")], [entry_id])

    def test_S5_5F_duplicate_of_a_rejected_entry_makes_no_entry_and_logs_distill_drop(self):
        self.duplicate_of("rejected")
        self.assertEqual(len(self.events("distill_drop")), 1)
        self.assertEqual(self.events("capture_both"), [])

    def test_S5_5F_duplicate_of_an_archived_entry_makes_no_entry_and_logs_distill_drop(self):
        self.duplicate_of("archived")
        self.assertEqual(len(self.events("distill_drop")), 1)
        self.assertEqual(self.events("capture_both"), [])

    # ---- S5-5G ----------------------------------------------------------------
    def test_S5_5G_result_of_only_prose_fails_the_job_and_counts_a_failure(self):
        self.ready()
        self.run_job(1, "I found nothing to keep.\nThat is all.")
        self.assertEqual((self.job(1)["status"], self.col("distill_fails")), ("failed", 1))
        self.assertIsNotNone(self.job(1)["ended_at"])
        self.assertEqual(self.col("distill_off") or 0, 0)

    def test_S5_5G_result_of_only_prose_stores_no_entry(self):
        self.ready()
        self.run_job(1, "I found nothing to keep.\nThat is all.")
        self.assertEqual(self.entries(), [])

    def test_S5_5G_blank_and_fence_lines_only_is_a_success_with_0_and_0(self):
        self.ready()
        self.run_job(1, "\n  \n```json\n\n```\n")
        self.assertEqual(self.counts(1), ("done", 0, 0))
        self.assertEqual((self.col("distill_off"), self.col("distill_fails")), (self.size(), 0))

    def test_S5_5G_empty_result_is_a_success_with_0_and_0(self):
        self.ready()
        self.run_job(1, "")
        self.assertEqual(self.counts(1), ("done", 0, 0))

    # ---- S5-5H ----------------------------------------------------------------
    def secrets(self):
        self.ready()
        self.run_job(1, "\n".join([
            line(text=TEXT + " with " + TOKEN, why="The key " + TOKEN + " leaked once"),
            task("Rotate the deploy key", quote="old key " + TOKEN)]))

    def test_S5_5H_secret_in_text_or_why_is_stored_masked(self):
        self.secrets()
        row = self.only(TEXT + " with " + MASK)
        self.assertEqual(row["why"], "The key " + MASK + " leaked once")

    def test_S5_5H_secret_in_a_task_quote_is_stored_masked(self):
        self.secrets()
        entry = self.only("Rotate the deploy key")
        self.assertEqual([r["quote"] for r in self.rows("SELECT quote FROM sources WHERE entry_id = ?",
                                                        (entry["id"],), self.project_db())],
                         ["old key " + MASK])

    def test_S5_5H_secret_is_in_no_store_column_and_not_in_the_log(self):
        self.secrets()
        for row in self.every_row():
            for value in row.values():
                if isinstance(value, bytes):
                    value = value.decode("utf-8", "replace")
                self.assertNotIn(TOKEN, str(value))
        self.assertNotIn(TOKEN, self.log_text())

    # ---- S5-5I ----------------------------------------------------------------
    def fenced(self, variant):
        self.ready()
        self.plan(sql=[self.fence_variants(1)[variant]], result=line() + "\n" + task("Write the upgrade guide"))
        self.seed_job(1)
        self.drain()
        self.assertEqual(len(self.calls()), 1)
        self.assertEqual(self.entries(), [])
        self.assertEqual(self.every_row("sources"), [])
        self.assertEqual([e.get("job_id") for e in self.events("lease_lost")], [job_id(1)])

    def test_S5_5I_attempts_changed_during_the_call_blocks_the_write(self):
        self.fenced(0)

    def test_S5_5I_pid_changed_during_the_call_blocks_the_write(self):
        self.fenced(1)

    def test_S5_5I_status_queued_during_the_call_blocks_the_write(self):
        self.fenced(2)

    # ---- S5-5J ----------------------------------------------------------------
    def test_S5_5J_lines_between_json_fence_lines_are_stored_and_fence_lines_not_counted(self):
        self.ready()
        self.run_job(1, "```json\n" + line() + "\n```")
        self.assertEqual(self.only(TEXT)["origin"], "distiller")
        self.assertEqual(self.counts(1), ("done", 1, 0))

    # ---- S5-5K ----------------------------------------------------------------
    def test_S5_5K_mixed_result_stores_the_valid_line_and_counts_1_valid_2_invalid(self):
        self.ready()
        self.run_job(1, "Here is what I found.\n" + line() + '\n{"kind":"task","text":')
        self.assertEqual([e["text"] for e in self.entries()], [TEXT])
        self.assertEqual(self.counts(1), ("done", 1, 2))
        self.assertEqual(self.job(1)["status"], "done")


if __name__ == "__main__":
    unittest.main()
