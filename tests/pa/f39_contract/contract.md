# Contract: questions for held distiller entries (`pa` binary, f39-late-questions)

Version of 2026-12-23. The code was read at commit fccc13a.

This contract is for two roles that cannot see the work of the other role: the test author and the builder. Part 1 fixes the scope, the harness, the rulings and the clauses. Part 2 is an extract, word for word, of the approved low-level design (LLD) that the clauses use. Part 3 is the text of the runner, of the shared helper and of the visible example test. The test author may copy them.

If Part 1 and Part 2 disagree, Part 1 wins, but only on the points that section 6 lists. On every other point the LLD wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line.

# Part 1. This work

## 1. Scope

`pa` is the binary after S5 work 2 (`CGO_ENABLED=0 go build ./cmd/pa`). The distiller stores a held line with no question when its store file already has 10 pending distiller questions (LLD 4.8). Before this work no code makes that question later, so the entry stays held for ever and no chat sees it. This work adds:

- a part of `pa nightly --no-backup` that makes the missing question of each such entry while its store file has a free slot (LLD 4.8 last paragraph, G.1);
- `questions.chain` NULL for a question that a distill job makes (LLD 4.10, chain table).

**Terms.**

- A **store file**: the common file `stores/common.db` or one project file `stores/<project_key>.db`.
- A **distiller entry**: an `entries` row with `origin` `distiller`.
- A **held entry**: a distiller entry with `status` `proposed` and `hold` 1.
- A **waiting entry**: a held entry with no `questions` row of status `pending`. Rows of status `answered` or `moot` do not count.
- A **distiller question**: a pending `questions` row whose entry is a distiller entry. `P(file)` is the number of distiller questions of one store file.
- The **run**: one call of `pa nightly --no-backup`.
- A value is **empty** when it is NULL, the empty string or absent. Tests accept each form.

**Not in this work.**

- Question normalisation (4.10 Moot, questions of dead chains). It stays a skipped part. The run does not change or close a question, a conflict or an entry.
- The quote text "your words" for an unconfirmed quote (f44) and the retry rule (f41).
- A release of a held entry to `hold` 0. Code never releases a waiting entry.
- A model call or an embed call in the new part. The meaning check uses the stored vector.
- A change of the `chain` of a question row that exists before this work.
- A new store column, a new table, a new command or a new environment variable.

## 2. Harness and clock

- Each test has its own temp folder T. Each `pa` run gets a full, explicit environment: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>`, `PA_TZ=UTC`, `PA_NO_SPAWN=1`, `PA_NO_LAUNCHD=1`, `PA_EMBED_URL=http://127.0.0.1:9`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `PA_CLAUDE_BIN=<the stub>`, and `PATH` = a folder of T that holds a trap program named as the real model CLI, then the caller's `PATH`. A call of the trap fails the test. Each hook run also has `CLAUDE_CODE_ENTRYPOINT=cli`. `F39Case` of Part 3 does all of this.
- No test calls a real model, the network, launchd, the real `~/.claude`, `~/.local` or `~/Library/LaunchAgents`. Every gate costs $0.
- Every subprocess call has a timeout. No test uses `pkill`, `killall` or a pattern.
- Python 3 standard library only. The binary is the file that `PA_BIN` names. No test builds it.
- The mode is `live` in every test (the test writes `config.json` before the first `pa` run).
- **Clock.** The clock of a process is a time C with `PA_NOW` ≤ C ≤ `PA_NOW` + 300 s. A test compares a stored time with that range, never with one instant.
- A setup call is checked for its exit code only. A test checks the exit code and the stdout of each run: exit 0, stdout empty.
- A test reads only rows that it made, by their key (entry id, question id). An exact count is a count of rows with such a key. A test never asserts that a whole table is empty.
- The hidden tests take 60 s or less of wall time in total at a normal load.

**Hidden runner.** `run_f39.py` of Part 3, unchanged. Usage: `run_f39.py 1`. The test files are `test_q1_*.py` in the folder of the runner. It prints `PASS: <name>` or `FAIL: <name>` per test and no assertion text. The shared helper is `f39_helper.py` in the same folder: the text of `pa_harness.py` and of `F39Case` with its constants and functions (Part 3), in one file.

## 3. Rulings

### 3.1 Rulings of the design (Q1 to Q7, final)

- **Q1. Entries.** Every store file, also the common file: origin `distiller`, status `proposed`, `hold` 1, no pending question. The oldest `created_at` goes first, then the lowest `num`.
- **Q2. Limit.** Per store file: 10 minus the pending questions of its distiller entries, the count that the save uses. Pending questions of other entries do not count.
- **Q3. Reasons** in the order of 4.10: `conflict` when the entry is the new entry of an open conflict and the old entry is active or proposed; `critical` from the priority; `all` in the common file; `flag` when the checks of 4.5 and 4.7 give a flag now. When none of them holds, the reason is `flag`: the owner decides, and code never releases the entry.
- **Q4. Row.** `chain` NULL, `conflict_id` when `conflict` is a reason, `status` `pending`, `asked_at` = the clock. One `question` log line with the fields of a save's line. The entry row does not change.
- **Q5. Race.** The limit, the entry state and "no pending question" are read again in the write transaction. A lost race adds no row and is no error.
- **Q6. Place.** After the missed distill jobs, as G.1 orders. The part `deferred_questions` is no longer logged as skipped.
- **Q7. Distiller questions.** `questions.chain` is NULL for a question of a distiller line. A question of `pa save` keeps the chain of the caller.

### 3.2 Added rulings (B1 to B6)

**B1. Rows and files that a test may write.** A test makes each entry with `pa save` (B3). After that it may:

- UPDATE the columns `origin`, `changed_chain`, `status`, `hold`, `priority` and `created_at` of an entry that `pa save` made;
- DELETE `questions` rows of such an entry, and UPDATE `status` (to `answered` or `moot`, with `answered_at` set) of a `questions` row;
- UPDATE a `conflicts` row to a closed status (`keep_both` with `closed_at` and `close_source` set);
- INSERT a queued `jobs` row of type `distill` with every NOT NULL column set (as `F39Case.distill` does);
- write the file `<root>/CLAUDE.md` of a project of the test.

No clause reads the `content_hash` of an entry that a test changed. Two entries of one test are never duplicates (4.7): task texts have the form `Write the <word> runbook` with a different word each.

**B2. What the new part reads.** It builds each question from the stored state of the night: the entry row, the `{quote}` of 4.10 from `sources`, the `conflicts` row whose `new_id` is the entry, the old entry of that conflict (found by its full id, in any store file: the old entry of a common entry can be in a project file), the stored vector and the md files. It does not read the log, the `save` line of the entry or a transcript.

**B3. Fixtures.** The owner message of a test chat is `always run the smoke test before each release. never run the smoke test on a friday release. never skip the changelog` (constant `OWNER`). Each row was run on the binary of commit fccc13a; the last column is what `pa save` returned.

| Name | `pa save` arguments (after `--kind`) | Result on a new project |
|---|---|---|
| T(word) | `task --text "Write the <word> runbook" --why "The owner asked for it"` | `proposed`, `hold` 0, no flag, no `sources` row |
| RA | `rule --text "Always run the smoke test before each release" --why "A bad release" --quote "always run the smoke test before each release" --priority important` | `proposed`, `hold` 0, no flag, one verified source |
| RB | `rule --text "Never run the smoke test on a friday release" --why "Nobody is there" --quote "never run the smoke test on a friday release" --priority important`, after RA | `conflict` with RA: conflict `C1`, type `contradiction`, no flag, `hold` 1, one conflict question |
| RR | `decision --text "Skip the smoke test before each release" --why "It is slow" --quote "always run the smoke test before each release" --replaces <id of RA>` | `conflict` with RA, type `replace`, no flag, `hold` 1 |
| DC | `decision --text "Never skip the changelog" --why "Readers need it" --quote "never skip the changelog" --scope all` | entry `ALL-D<n>` in the common file, priority `important`, `hold` 1, one `all` question |
| RC | `rule` with the text, why and quote of DC and `--scope all` (no `--priority`) | entry in the common file, priority `critical`, `hold` 1, one critical + all question |
| TF | `task --text "Skip the changelog" --why "The owner said so" --quote "never skip the changelog"` | `proposed`, `hold` 1, the one flag `polarity_mismatch`, one verified source, one flag question |
| MD | T(mike), and after the save the test writes `<root>/CLAUDE.md` with the 4 lines `# Notes`, `<!-- plot-armor:begin generated by Plot Armor; change entries with pa, not here -->`, `- Write the mike runbook`, `<!-- plot-armor:end -->` | at the run the check of 4.7 gives the flag `md_duplicate:CLAUDE.md:3` |

RA saved with `--scope all` is an entry of the common file with an `all` question; RB saved after it in a project is a `conflict` whose old entry is that common entry. RBA is RB saved with `--scope all` after RA in the project: an entry of the common file with a conflict whose old entry is the project entry RA; the save asks with the reasons `["conflict","all"]`.

**A line of a distill job (F39-M).** `F39Case.distill` runs the first job of the session, whose window holds the one owner message OWNER. The segment of that message has the name `S1`. A `rule` or `decision` line needs a quote of the segment that `seg` names; with an empty `seg` it stores nothing. The worked line for the common file is `line("rule", "Never skip the changelog", why="Readers need it", quote="never skip the changelog", seg="S1", priority="important", scope="all")`: it stores one held entry in the common file with an `all` question. A `task` line needs no quote and no `seg`. Each test runs at most one distill job per session.

A test makes a fixture a waiting entry in this way (`F39Case.as_distiller`, `held`): UPDATE `origin` and `changed_chain` to `distiller`, set `hold` 1 (and `priority`, `created_at` as the test needs), and DELETE the question that the save made. `F39Case.pending` makes a distiller entry that keeps its pending question: T(word) saved with `--priority critical`, then the same UPDATE with no DELETE. The first project of a test has the root name `lossless-handoff`, the prefix `LH` and no `md_file`; `pa save` makes its project file.

**B4. A flag question with no flag.** When no reason of Q3 holds, the reasons are `["flag"]`, the template is the flag template and `{flags}` is the empty string. The text is then `Save {id}? Check: . Your words: "{quote}". Text: "{text}". Why: {why} [q:{tag}]`.

**B5. The log line.** For each question that the run makes, the log has exactly one line `{"ev":"question"}` with `question_id`, `entry_id`, `reasons` (a JSON array, the same as the row) and `project` = the prefix of the store file of the entry (`ALL` for the common file). `sid` and `chain` are empty. The line holds no entry text, why or quote.

The `question` log line of a distill job keeps the `chain` of its session: Q7 changes the store column only.

**B6. The Go test of Q5.** A black-box test cannot hit the moment between the read and the write transaction. The builder writes one Go test `TestF39LostRace` in `internal/cli/f39_test.go`. The gate runs it by name and fails when it does not print `--- PASS: TestF39LostRace`. It has four cases on a temp store, and each case runs the new part with a change by another writer between its read before the lock and its write transaction (through a seam inside the package; the seam is the builder's choice and is not reachable from the command line or the environment):

| Case | Change by the other writer | After the part |
|---|---|---|
| a | none | exactly one pending question for the waiting entry |
| b | a pending question for the same entry is inserted | no second row for the entry, no error, no `question` log line of the part |
| c | the tenth distiller question of the file is inserted (for another entry) | no row for the entry, no error |
| d | the entry gets `hold` 0, and in a second sub-case the status `rejected` | no row for the entry, no error |

A reviewer who is not the builder reads this test before the step closes and checks it against this table.

## 4. Clauses

Each clause is a black-box behaviour of the `pa` binary, except F39-N. "The run" is `pa nightly --no-backup` in mode `live`. Every run of every clause exits 0 and prints nothing on stdout.

- **F39-A. The base case.** A store file has a waiting entry E and `P(file)` < 10. After the run, the file of E has exactly one pending `questions` row for E. The row has: `entry_id` = E; `status` `pending`; `chain` NULL; `asked_at` in the clock range of the run; `answered_at`, `answer`, `answer_source` and `op` NULL; an `id` of 26 characters; a `tag` of 8 lower-case hex characters that no other question of any store file has; a `text` that ends with ` [q:{tag}]`.
- **F39-B. Entries that get no question.** The run makes no `questions` row for an entry that fails one condition of Q1, each with `P(file)` < 10: a distiller entry with `status` `proposed` and `hold` 0; a distiller entry with `status` `active`, `rejected` or `archived` (with `hold` 0 or 1); an entry of origin `pa_save` or `migration` with `status` `proposed`, `hold` 1 and no question; a held entry that has a pending question (it keeps that one row, unchanged). A held entry whose only `questions` rows have the status `answered` or `moot` is a waiting entry and gets one new pending row; the old rows do not change.
- **F39-C. The limit.** In one store file with `P(file)` = p and w waiting entries, the run makes min(w, 10 − p) questions, and none when p ≥ 10. The test makes the p questions with `F39Case.pending`. A pending question of an entry of another origin (`pa_save`) does not count in p. Worked cases: p = 10, w = 2 → 0 new; p = 9, w = 2 → 1 new; p = 7 with 5 more pending questions of `pa_save` entries, w = 5 → 3 new; p = 0, w = 11 → 10 new.
- **F39-D. The order.** When the limit leaves k < w questions, the k entries that get one are the first k waiting entries of that file by `created_at` ascending, then by `num` ascending. The test sets `created_at` values that do not follow the `num` order, and two entries with one `created_at`.
- **F39-E. Each store file by itself.** The limit, the count p and the order are those of one store file. A full project file (p = 10) does not stop a question in the common file or in a second project file. A waiting entry of the common file gets its row in the common file; a waiting entry of a project file gets its row in that project file.
- **F39-F. A second run, and a freed slot.** A second run with no change in between makes no row and changes no `questions` row. With p = 10 and 2 waiting entries: the run makes none; then one of the 10 questions is answered; the next run makes the question of the older waiting entry only; the run after that makes none. The test frees the slot with a real answer (F39-L), or with an UPDATE of the question to `answered` together with an UPDATE of its entry to `status` `rejected` and `hold` 0. An UPDATE of the question alone would make its entry a waiting entry (F39-B), and no test of F39-C to F39-F does that.
- **F39-G. Reasons and `conflict_id`.** `reasons` is a JSON array, in the order conflict, critical, all, flag, of the reasons that hold at the run. `conflict_id` is the id of the conflict when `conflict` is a reason, else NULL.

  | # | Waiting entry (B3) | `reasons` | `conflict_id` |
  |---|---|---|---|
  | 1 | RB; RA is `proposed` or `active`, in the same file or in the common file; the conflict is `open` | `["conflict"]` | the id of the conflict |
  | 2 | as 1, and the priority of RB is `critical` | `["conflict","critical"]` | the id of the conflict |
  | 3 | RB; RA is `archived` or `rejected`; the conflict row is still `open` | `["flag"]` (B4) | NULL |
  | 4 | as 3, and the priority of RB is `critical` | `["critical"]` | NULL |
  | 5 | RB; RA is `active`; the conflict row is closed (`keep_both`) | `["flag"]` (B4) | NULL |
  | 6 | T(word) with priority `critical` in a project file | `["critical"]` | NULL |
  | 7 | DC | `["all"]` | NULL |
  | 8 | RC | `["critical","all"]` | NULL |
  | 9 | TF | `["flag"]` | NULL |
  | 10 | TF with priority `critical` | `["critical","flag"]` | NULL |
  | 11 | MD | `["flag"]` | NULL |
  | 12 | T(word) or RA with priority `important` or `normal` in a project file (no reason holds) | `["flag"]` (B4) | NULL |
  | 13 | RBA; RA is `proposed` or `active` in the project file; the conflict is `open` | `["conflict","all"]` | the id of the conflict |
  | 14 | as 13, but RA is `archived` or `rejected` | `["all"]` | NULL |

- **F39-H. Text, options and `strict`.** The text is the template of 4.10 for the first reason (critical and all together use the combined one), with `{quote}` = the newest verified source quote of the entry, else its newest source quote, else `none`; `{md}` = `CLAUDE.md` and `{name}` = `lossless-handoff` for the first project of a test. `options` is a JSON array of the labels of 4.10 for a proposed entry. `strict` is 1 when the first reason is `critical` or `all`, else 0. Tests use a `why`, a quote and an old text of at most 100 bytes each, so no cut of 4.10 applies; the texts below are compared byte for byte.

  | Rows of F39-G | `text` | `options` | `strict` |
  |---|---|---|---|
  | 1, 2, 13 (with the id of RBA) | `{RB id} conflicts with {RA id}. Old: "Always run the smoke test before each release" (why: A bad release). New: "Never run the smoke test on a friday release" (why: Nobody is there; your words: "never run the smoke test on a friday release"). Which stays? [q:{tag}]` | `Use new`, `Keep old`, `Keep both` | 0 |
  | 1 with RR in the place of RB | `{RR id} conflicts with {RA id}. Old: "Always run the smoke test before each release" (why: A bad release). New: "Skip the smoke test before each release" (why: It is slow; your words: "always run the smoke test before each release"). Which stays? [q:{tag}]` | `Use new`, `Keep old` | 0 |
  | 4, 6 | `Save {id} as critical? It goes into the Plot Armor section of CLAUDE.md for every chat of lossless-handoff. "{text}" (why: {why}; your words: "{quote}") [q:{tag}]` | `Save as critical`, `Save as important`, `Do not save` | 1 |
  | 7 | `Save {id} for all your projects? It goes into the start block of every chat. "Never skip the changelog" (why: Readers need it; your words: "never skip the changelog") [q:{tag}]` | `Save for all projects`, `Only this project`, `Do not save` | 1 |
  | 14 | the text of row 7 with the values of RB: `Save {RBA id} for all your projects? It goes into the start block of every chat. "Never run the smoke test on a friday release" (why: Nobody is there; your words: "never run the smoke test on a friday release") [q:{tag}]` | as row 7 | 1 |
  | 8 | `Save {id} as a critical rule for all your projects? It goes into ~/.claude/CLAUDE.md and reaches every Claude Code run, also subagents and headless runs. "Never skip the changelog" (why: Readers need it; your words: "never skip the changelog") [q:{tag}]` | `All projects, critical`, `All projects, important`, `Only this project, critical`, `Do not save` | 1 |
  | 9 | `Save {id}? Check: polarity_mismatch. Your words: "never skip the changelog". Text: "Skip the changelog". Why: The owner said so [q:{tag}]` | `Save`, `Do not save` | 0 |
  | 10 | the text of rows 4, 6 with the values of TF | as rows 4, 6 | 1 |
  | 11 | starts with `Save {id}? Check: md_duplicate` and holds `CLAUDE.md line 3` and `Text: "Write the mike runbook"` (the rest of `{flags}` is not compared) | `Save`, `Do not save` | 0 |
  | 3, 5, 12 | `Save {id}? Check: . Your words: "{quote}". Text: "{text}". Why: {why} [q:{tag}]` (B4) | `Save`, `Do not save` | 0 |

- **F39-I. Nothing else changes.** The run changes no column of an `entries` row: a waiting entry that gets a question keeps `status` `proposed`, `hold` 1, `changed_at`, `changed_chain` and `content_hash`. It changes no `sources` row and no `conflicts` row (the conflict of row 3 of F39-G stays `open`), and no `questions` row that existed before the run.
- **F39-J. The log.** B5 holds for each question that the run makes. A run that makes no question logs no `question` line.
- **F39-K. The skipped parts.** A run logs no `nightly_part_skipped` line with `part` `deferred_questions`, also when it makes no question. The same run still logs at least one `nightly_part_skipped` line for another part. No test names another part or counts the lines, because later works build those parts.
- **F39-L. An answer.** A chat of the project answers a question that the run made, also a chat whose chain is not the `created_chain` of the entry: the chat shows the question text, the owner types the words, and `pa answer <tag> --choice <label> --quote <words>` runs (`F39Case.typed_answer`). The result is exit 0 with `status` `applied`, and the row is `answered` with `answer` = the label. Tested options: for a `["critical"]` question of a project entry, `Save as important` (the entry is `active`, priority `important`, `hold` 0) and `Do not save` (`rejected`); for a `["flag"]` question, also the one of B4, `Save` (`active`, `hold` 0) and `Do not save` (`rejected`). A later run makes no new question for that entry.
- **F39-M. The chain of a question at creation.** A question that a distill job makes for a held line has `chain` NULL: a critical line in the project file, and a line with scope `all` in the common file (`F39Case.distill`). A question that `pa save` makes has the chain of the caller in `chain` (a critical task, and a save with `--scope all`).
- **F39-N. The lost race (Go).** `go test -v -run '^TestF39LostRace$' ./internal/cli/` prints `--- PASS: TestF39LostRace` (B6). The gate runs it by name together with the five Go tests of S5 work 2 (`TestS5W2InlineScanLimit`, `TestS5W2ScanJobNoLimit`, `TestS5W2ScanParts`, `TestS5W2ScanFence`, `TestS5W2GuardLineFence`) and fails when the number of distinct names that pass is not 6. After the hidden tests the gate runs every released suite (S1 to S4, notes, f4, f6, f7, f9, f10, f19, f28, S5 and S5 work 2); the builder does not edit a released test.

## 5. What is NOT tested

- A real model call, real hooks of a live chat, launchd, the real `~/.claude`.
- **The lost race of Q5** by a black-box test: the Go test `TestF39LostRace` of B6 covers it, and the gate runs it by name.
- **The place of the part in the order of G.1** (Q6, first sentence). The part and the missed distill jobs do not read what the other writes, so the order has no effect that a command can see. The reviewer reads `nightly.go`.
- The run in mode `capture`. The part runs in both modes, because it makes no model call (LLD 15.2 stops distill jobs only).
- The flag `near_duplicate` at the run: the harness has no embedding server and the LLD does not fix the byte form of a stored vector. The flags `short_quote`, `weak_support` and `md_conflict` at the run, and the order of several flag names in `{flags}`.
- A cut of 4.10 (a `why`, quote or old text over 120 bytes, a name over 40 bytes, a text over 700 bytes); `Also replaces` in a question of a common entry; an entry with two `sources` rows; a project with an `md_file`.
- A conflict whose old entry has no row; a waiting entry that is the new entry of two conflict rows; a waiting entry that is the OLD entry of a conflict.
- A pending question with no entry (`entry_id` NULL) in the count p; a pending question of a distiller entry that is `active` in the count p.
- A text that holds a reserved string (4.2) in the entry, the old entry or an md line.
- The `chain` field of the `question` log line of a distill job; the `chain` of the next question after a conflict answer (4.10: the same chain value, released code).
- A strict answer (`Save as critical`, `Save for all projects`) and an answer to a question of a common entry: they need a pop-up or a level move, which the released suites cover or which is not built.
- A full common file (10 distiller questions in the common file: it needs 10 owner quotes).
- A store file that is locked during the run; an order between store files; a run on a home with no store file (the released S3 tests cover its exit code).

## 6. Differences from the LLD, and gaps

- **D-1 (Q2).** LLD 4.8 says "at most 10 pending per project". Here the limit is per store file, and the common file has its own limit of 10, as the released save code counts.
- **D-2 (Q3, B4).** LLD 4.10 Moot gives a held entry with no remaining reason `hold` 0. That rule belongs to question normalisation, which is not built. Here a waiting entry with no reason gets a flag question with an empty `{flags}`.
- **D-3 (Q3).** The save does not store its flag names. The run finds the flags again against the store and the md files of that night, so a question of the run can name other flags than the save found.
- **D-4 (B5).** Appendix D gives the `question` line the fields `question_id`, `entry_id`, `reasons`. The released save also writes `project`; the line of the run does the same and has an empty `chain`.
- **Gap G-1.** A conflict whose old entry is archived or rejected stays `open` after the run (rows 3, 4 and 14 of F39-G). Question normalisation, which is not built, closes it.
- **Gap G-2.** A held entry with a pending conflict question whose old entry, in another file, is archived or rejected: readers treat that question as closed (4.10 Moot), but the row stays `pending`. The entry is then no waiting entry, and the row keeps one of the 10 places. Question normalisation writes the row. Not tested.

# Part 2. Extract of the LLD (word for word)

From `docs/design/lld.md` at commit fccc13a. `[…]` marks text that is left out.

### 2.2 Ids

- Entry id `<PREFIX>-D<n>`. PREFIX is the prefix of the entry's file: `ALL` for the common file (reserved), else the project's prefix (2 to 6 chars, `[A-Z][A-Z0-9]*`, unique). `n` is numbered per file, never reused; new = `max(n) + 1`. Imported entries keep their 0.25 number. Every stored or delivered reference to an entry uses the full id, so a reference to another file always carries its prefix.
- **An id never changes.** A move to another file (10.3) creates a new entry, with a new id, in the target file; the old row is archived with `moved_to` = the new id.
- Short form `D<n>` or `<n>` resolves in the file of the chain's primary project. If that file has no such number, exit 2 `unknown_id` with the full ids that have it in the common file and in the linked projects.
- Conflict id `C<n>` (numbered per file; a reference from another file is `<PREFIX>-C<n>`); job, receipt, pane action, question, claim, spool file: ULID, monotonic (within one millisecond the random part is incremented), so ULID order is creation order inside one process, also under a fixed `PA_NOW`.
- Question tag: 8 random lower-case hex chars, unique over all files (the creator checks every file and draws again on a collision). It binds answers to the question (4.11).
- Receipt marker: `PA-R` + 8 random lower-case hex chars, new for each receipt.
- An archived id with a `replaces` successor or a `moved_to` value resolves to the newest active successor in `show` and in delivered references (`LH-D120 -> LH-D131`), at most 10 hops; a loop is logged as an error.
- **Text never changes.** Entry `text` and `why` are fixed at save time. A change is a new entry with a `replaces` link (through `pa save --replaces`). Two exceptions, updated in place by their writer: guard lines (8.2) and handoff notes (6.2). `priority`, `status` and `hold` change only through section 3 edges.

### 2.3 DDL (the four tables that the clauses read)

```sql
CREATE TABLE entries (
  id TEXT PRIMARY KEY, project_id INTEGER NOT NULL, num INTEGER NOT NULL UNIQUE,   -- project_id = meta project_id
  kind TEXT NOT NULL CHECK (kind IN ('rule','decision','task','dead_end','handoff')),
  text TEXT NOT NULL CHECK (blen(text) BETWEEN 1 AND 300),           -- cleaned (4.2)
  why TEXT NOT NULL DEFAULT '' CHECK (blen(why) <= 300),
  tokens TEXT NOT NULL,                  -- content tokens of text (A.1), sorted, space-joined
  neg INTEGER NOT NULL CHECK (neg IN (0,1)),   -- 1 = polarity(text) negative (A.3)
  priority TEXT NOT NULL CHECK (priority IN ('critical','important','normal')),
  status TEXT NOT NULL CHECK (status IN ('proposed','active','archived','rejected')),
  hold INTEGER NOT NULL DEFAULT 0 CHECK (hold IN (0,1)),
  trust TEXT NOT NULL CHECK (trust IN ('owner','imported','claude','tool','code')),
  origin TEXT NOT NULL CHECK (origin IN ('pa_save','distiller','guard','migration','handoff','move')),
  labels TEXT NOT NULL DEFAULT '', imported_unverified INTEGER NOT NULL DEFAULT 0,
  moved_to TEXT,                         -- full id of the copy in another file (10.3)
  created_at TEXT NOT NULL, created_sid TEXT, created_chain TEXT,
  changed_at TEXT NOT NULL, changed_chain TEXT NOT NULL,   -- last create/edge/in-place text change: a chain id,
                                                           -- or 'pane', 'distiller', 'code', 'migration'
  status_source TEXT, rev INTEGER NOT NULL DEFAULT 1,      -- handoff revision or guard-line rebuild count
  content_hash TEXT NOT NULL);                             -- sha256(kind|text|why|priority|status|hold|rev)
[…]
CREATE TABLE sources (id INTEGER PRIMARY KEY, entry_id TEXT NOT NULL REFERENCES entries(id),
  quote TEXT NOT NULL CHECK (blen(quote) BETWEEN 2 AND 300), source_id TEXT NOT NULL,
  source_kind TEXT NOT NULL CHECK (source_kind IN ('typed','popup','pane','imported','claude','tool')),
  verified INTEGER NOT NULL, created_at TEXT NOT NULL);
[…]
CREATE TABLE conflicts (id TEXT PRIMARY KEY, new_id TEXT NOT NULL REFERENCES entries(id),
  old_id TEXT NOT NULL,                  -- this file or another file of the candidate set (4.7)
  type TEXT NOT NULL CHECK (type IN ('replace','contradiction')), score REAL NOT NULL,
  reason TEXT NOT NULL CHECK (reason IN ('explicit','polarity','numbers')),
  status TEXT NOT NULL CHECK (status IN ('open','use_new','keep_old','keep_both','moot')),   -- moot: 4.10
  opened_at TEXT NOT NULL, closed_at TEXT, close_source TEXT,
  CHECK ((status = 'open') = (close_source IS NULL)));

CREATE TABLE questions (id TEXT PRIMARY KEY, tag TEXT NOT NULL UNIQUE,
  entry_id TEXT REFERENCES entries(id), conflict_id TEXT REFERENCES conflicts(id),
  chain TEXT,                            -- 4.10 chain table; NULL = any chain of the scope
  reasons TEXT NOT NULL,                 -- JSON array of 4.10 reasons
  op TEXT,                               -- operation questions only (15.3; common file)
  strict INTEGER NOT NULL CHECK (strict IN (0,1)),   -- 1 = has a strict option, or is an operation question (4.11)
  text TEXT NOT NULL CHECK (blen(text) <= 700 OR (strict = 1 AND blen(text) <= 1300)),
  options TEXT NOT NULL,                 -- JSON array of labels (2 to 4)
  status TEXT NOT NULL CHECK (status IN ('pending','answered','moot')),
  asked_at TEXT NOT NULL, answered_at TEXT, answer TEXT, answer_source TEXT);
```

### 3.1 States and edges

States: `proposed`, `active`, `archived`, `rejected` (final). A proposed entry has `hold` 0 (delivered and followed, marked "(proposed)"; HLD Q3) or `hold` 1 (not delivered until the owner answers its question). A proposed hold-0 entry stays proposed until the owner confirms or rejects it (sentence, `/pa`, pane); earned autonomy (3.4) is not built in 1.0.

[…]

### 4.5 Text-follows-from-quote check (V3)

Code only, using Appendix A. `Q` = content tokens of the quote, `T` = content tokens of the text.

| Flag | Condition |
|---|---|
| `short_quote` | `|Q| < 2` |
| `weak_support` | `|T| = 0`, or `|Q ∩ T| / |Q| < 0.50` (when `|Q| > 0`), or `|T \ Q| / |T| > 0.70` |
| `polarity_mismatch` | `polarity(quote) ≠ polarity(text)` (A.3) |

A flagged entry gets hold 1 and the flag question. Flags never refuse. Example: quote "never put Claude traces in git", text "No Claude traces in commits, PRs, tags or releases": Q = {claud, trac, git}, T = {claud, trac, commit, pr, tag, releas}; 2/3 = 0.67 ≥ 0.50; 4/6 = 0.67 ≤ 0.70; both negative → no flag.

V3 is a word-overlap check, not a security control; the strict pop-up (3.2) and the "(proposed)" mark are the controls. Calibration: Stage 1 S1-e; only the 0.50 and 0.70 thresholds may change, by a signed-off LLD amendment.

### 4.6 Contradiction check (V6)

- V6 runs only when the new entry is a rule or a decision. Candidates: entries of kind rule or decision with status active or proposed, in the candidate set of the save (4.7).
- Explicit: `--replaces X` → conflict type `replace`, reason `explicit`. X must be a rule or decision, active or proposed, and in the candidate set (else exit 2). An explicit conflict wins over a detected one.
- Detected: content-token Jaccard J ≥ 0.30 and either polarity differs (reason `polarity`) or both have number tokens, the number sets differ, and the Jaccard of non-number tokens ≥ 0.50 (reason `numbers`).
- One conflict per save: highest J, ties newest.
- The new entry is stored proposed with hold 1 and a conflict question; the outcomes are in 4.12. Conflict records come only from a save.
- `restore` and a move run the detected test only, against the candidate set the entry would have after the change: a hit refuses the command with `conflicts_with:<id>` and nothing changes (the owner ends one of the two entries first).

### 4.7 Target file, candidate set and the duplicate check (V5)

- **Target file** of a save (the one rule; also used by `handoff write` without `--scope`): `--scope all` → the common file; else `--project <PREFIX>` → that project's file (any registered project, also one outside the chain's scope set: a decision about project B made in a chat of project A goes into B's file, and B's chats see it at their next message, 5.4); else the file of the chain's primary project; a chain with no primary project → exit 2 `no_project`. The priority then sets the level (10.3).
- **Candidate set** for V5 and V6. Project target T: T's file + the common file. Common target: V5 over the common file + every project file; V6 over the common file + the file of the chain's primary project. For the text check: the unmarked lines of the user Plot Armor section, and of T's section for a project target.
- **Duplicate (V5):** a candidate of the same kind whose `norm` text is equal after removing every char that is not a letter, digit or space, or whose token Jaccard ≥ 0.80. Compared with every status. If several match, precedence: active, then proposed, then rejected within 30 days, then archived; ties newest. A verified owner quote attached to an `imported_unverified` match is added as a source and clears the marker.
- **Across levels.** A project save that duplicates a common-file entry → `duplicate` of that entry (it already holds everywhere). A common save whose only duplicates are active entries of project files is not a duplicate: it continues to its `all` question (3.2), which lists those ids (`Also replaces:`); the strict answer archives them with `moved_to` = the new id (a merge, 10.3).
- **Meaning part** (owner decision on store meaning search). The 5 candidates (active or proposed, same kind) with the highest cosine against the save's vector are merged with the 5 best word candidates (Jaccard order) by RRF (9.5). The V5 rule above still decides `duplicate`. If the top merged candidate is not a V5 duplicate and its cosine is ≥ 0.90, the save gets the flag `near_duplicate:<id>`. Without a vector (Ollama down) only the word part runs. S1-e calibrates 0.90.
- **Unmarked md lines** (the weaker text check, owner decision Q1): a line inside a Plot Armor section with no valid `<!-- pa:{id} -->` marker (the owner wrote it) is compared as text. A V5 match gives the flag `md_duplicate:<file>:<line>`, a V6 hit the flag `md_conflict:<file>:<line>`. These flags hold the entry (flag question); they never refuse and never open a conflict record.
- **Level sweep** (nightly): pairs of active V5 duplicates in different files are logged `level_duplicate`; `pa doctor` reports the count. Nothing changes.

### 4.8 Save result table

| Case (first match wins) | status | hold | delivered | ask |
|---|---|---|---|---|
| V1 reserved text, V2, V4 | `refused` | – | `never` | null |
| distiller line that matches a rejected or archived entry | (line dropped, logged `distill_drop`) | – | – | – |
| duplicate of active, or proposed hold 0 | `duplicate` | – | as the existing entry | null |
| duplicate of proposed hold 1 | `duplicate` | 1 | `after_answer` | its pending question |
| duplicate of an entry rejected in the last 30 days, unless the save has a verified owner source newer than the rejection | `duplicate` | – | `never` | null |
| duplicate of archived (pa save), or of a rejected entry not caught above | new entry, continue below | | | |
| conflict | `conflict` | 1 | `after_answer` | conflict question |
| critical, or common file (3.2) | `proposed` | 1 | `after_answer` | critical / all / critical + all question |
| any flag | `proposed` | 1 | `after_answer` | flag question |
| else | `proposed` | 0 | `now` | null |

`delivered: now` = other chats whose scope set holds the target file see it at their next message (5.4); the saving chat sees it at its next start block. `pa save` never returns `active`. Distiller questions: at most 10 pending per project; a further line that needs a question is stored proposed with hold 1 and no question, and `pa nightly` creates its question when a slot is free.

### 4.10 Questions

An entry has at most one pending question (a command that would ask a second one returns the pending one, result `asked`). Its reasons are the entry's open reasons in this order: conflict, critical, all, flag; the template is that of the first reason (critical and all together use the combined one). An answer of a strict option also settles `flag`. Every question text ends with ` [q:{tag}]` (2.2). A question lives in the file of its entry; a question with no entry lives in the file of its project (`demote`, `level_full` of a project level, `md_target`) or in the common file (`link`, `linked_full`, `usage`, `operation`, `level_full` of a common level).

**Size.** A strict question (`strict = 1`: critical, all, critical + all, review, review_level, operation) is never cut: entry text, why and quote are shown in full (owner decision 3), and the longest is at most 1,300 bytes (fixed text with ids and `Also replaces` ≤ 340, + 3 × 300). In other questions the entry text, the ids and the tag are never cut; why, quote, old text, old why and each flag detail are cut to 120 bytes; `{name}` to 40; if the text is then over 700 bytes, `old_why`, `why`, `quote`, `old_text` are cut further, in that order, each down to `…` if needed (always possible: the rest is at most 460 bytes). Every question has 2 to 4 options (the AskUserQuestion limit). `{quote}` = the entry's newest verified source quote, else its newest source quote, else `none`. `{md}` = the project's md file (10.4). `Also replaces: {ids}` (cut to 120) is added before the tag only when 4.7 found project duplicates.

| Reasons | Text template | Options (proposed entry / active entry) |
|---|---|---|
| conflict | `{new} conflicts with {old}. Old: "{old_text}" (why: {old_why}). New: "{new_text}" (why: {why}; your words: "{quote}"). Which stays? [q:{tag}]` | `Use new`, `Keep old`, `Keep both` (contradiction only) |
| critical | `Save {id} as critical? It goes into the Plot Armor section of {md} for every chat of {name}. "{text}" (why: {why}; your words: "{quote}") [q:{tag}]` | `Save as critical`, `Save as important`, `Do not save` / `Save as critical`, `Keep as it is` |
| all | `Save {id} for all your projects? It goes into the start block of every chat. "{text}" (why: {why}; your words: "{quote}") [q:{tag}]` | `Save for all projects`, `Only this project`, `Do not save` / `Save for all projects`, `Keep as it is` |
| critical + all | `Save {id} as a critical rule for all your projects? It goes into ~/.claude/CLAUDE.md and reaches every Claude Code run, also subagents and headless runs. "{text}" (why: {why}; your words: "{quote}") [q:{tag}]` | `All projects, critical`, `All projects, important`, `Only this project, critical`, `Do not save` / `All projects, critical`, `Keep as it is` |
| flag | `Save {id}? Check: {flags}. Your words: "{quote}". Text: "{text}". Why: {why} [q:{tag}]` ({flags}: the flag names joined by `, `; `near_duplicate`, `md_duplicate` and `md_conflict` add the other id or `{file} line {n}` and its text) | `Save`, `Do not save` |
| […] | | |

**Chain of a question** (`questions.chain` at creation):

| Question | `chain` |
|---|---|
| conflict, critical, all, flag from `pa save` or `pa set`; review, review_level (from `pa migrate review`); md_target; operation | the caller's chain |
| link, linked_full | the chain it is about |
| any question made by the distiller or `pa nightly`; demote, level_full, usage | NULL |

**Visible questions.** A chain X sees a pending question when its file is in X's scope set (operation and usage questions: every chain) and its `chain` is X, NULL, or dead. Chain C is dead when it has a newer chain from `clear` (9.7 rule 7), or every session of C has `ended_at` set or `last_hook_at` older than 24 hours. `pa nightly` writes `chain` NULL for questions of dead chains, and `moot` for `link` and `linked_full` questions of dead chains. So a question survives `/clear` and a closed chat: it shows in the next chat of its project.

**No question expires.** A question stays `pending` until an answer is applied or it becomes `moot`. The waiting section (5.2 section 3) and the per-message block (5.4 item 2) show the oldest (by `asked_at`) visible pending question, so a held critical rule stays visible until the owner answers.

**Moot.** A pending question becomes `moot` (`answered_at` = now, `answer` NULL, `answer_source` = the source of the change) in the same transaction as any change, by a path other than its own answer, of: its entry (a status edge, a priority change or a move), either entry of its conflict (a status edge), or (link, linked_full) the chain's role for that project. **The conflict closes only when the change is a status edge of one of its two entries**: `keep_old` if the new entry was rejected, else `moot` (with `closed_at` and `close_source`). A priority change or a move leaves the conflict open. If the old entry of the conflict is in another file, readers treat the question as moot as soon as that entry is no longer active or proposed, and the next write transaction of the question's file (or `pa nightly`) writes it. If its entry is still proposed with hold 1, the remaining reasons are: conflict (if its conflict is still open), critical (priority critical), all (entry in the common file), flag (if the moot question had it). Remaining reasons → a new question (4.10 order, same chain value); none → hold 0 (3.1).

### 4.12 Option effects

Every applied answer: question `answered`, `answered_at`, `answer`, `answer_source`, a `consumed` row (2.1 claim), log `answer`, and `autonomy_stats` per 3.4. An accepted flagged entry also gets the answer as a verified source and trust `owner` (4.4). A result `status` is `applied`; `next_ask` names the next pending question of that entry, if any. A cap check (3.3) that fails leaves the question pending, consumes nothing, and returns `refused` `level_full` with a `level_full` question.

| Reason | Option | Entry | Other effects |
|---|---|---|---|
| critical | Save as important | active, important | – |
| […] | | | |
| any entry question except review, proposed entry | Do not save | rejected | – |
| flag | Save | active (priority and file as saved; never critical or common, whose question comes first, 4.10) | – |
| […] | | | |

### 10.4 CLAUDE.md sections

[…]

- **Section format** (exact; ` | why: {why}` is left out when why is empty; lines in `num` order):

```
<!-- plot-armor:begin generated by Plot Armor; change entries with pa, not here -->
## Plot Armor critical rules (always follow)
- {text} | why: {why} <!-- pa:{id} -->
<!-- plot-armor:end -->
```

## Appendix D. Log format (`events.jsonl`)

Each line: `{"ts","v","ev","sid","chain","project"}` + fields below. Entry text, quotes and prompts are never logged; only ids, lengths, kinds, reasons. Error traces are masked and cut to 20 lines.

| ev | Fields |
|---|---|
| `question`, `answer` | `question_id`, `entry_id`, `reasons`, `choice`, `answer_source`, `reason` (a refused answer) |

### G.1 Subcommands (the row of `nightly`)

| Command | Arguments | Output | Exit 1 |
|---|---|---|---|
| `nightly` | `--no-backup` | log only; steps in order: claim recovery (2.1), spool replay, `chain_repair` queue and drain (9.7 rule 4), question normalisation (4.10), missed SessionEnd distill jobs (7.2), index catch-up and missing entry vectors (`embed_entries`), deferred distiller questions (4.8), backup of every store file, delivery check (5.6), md sync of every file (10.4), level sweep (4.7), view refresh (12.6), purges (`owner_inputs.words` older than 30 days set to '', `compact_marks` older than 30 days), gate 2 checker if configured | – |

# Part 3. Runner, helper and example (the test author may copy them)

The example test fails on the binary before this work: its first test finds no question after the run, and its second test finds the chain of the session in the question of the distill job.

### `run_f39.py` (the hidden runner)

```python
#!/usr/bin/env python3
"""Hidden runner. Usage: run_f39.py 1. The test files are test_q1_*.py in the folder of this file."""
import glob
import importlib
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))


def tests_of(suite):
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            for test in tests_of(item):
                yield test
        else:
            yield item


def run_step(step):
    """Returns (number of tests run, all passed)."""
    ran, ok = 0, True
    loader = unittest.TestLoader()
    for path in sorted(glob.glob(os.path.join(HERE, "test_q%s_*.py" % step))):
        name = os.path.basename(path)[:-3]
        try:
            module = importlib.import_module(name)
        except Exception:
            print("FAIL: %s" % name, flush=True)
            ok = False
            continue
        for test in tests_of(loader.loadTestsFromModule(module)):
            result = unittest.TestResult()
            test_name = test.id().split(".")[-1]
            test.run(result)
            ran += 1
            passed = result.wasSuccessful() and not result.skipped
            ok = ok and passed
            print("%s: %s" % ("PASS" if passed else "FAIL", test_name), flush=True)
    return ran, ok


def main(argv):
    sys.dont_write_bytecode = True
    sys.path.insert(0, HERE)
    steps = argv or ["1"]
    all_ok, last = True, 0
    for step in steps:
        last, ok = run_step(step)
        all_ok = all_ok and ok
    return 0 if all_ok and last > 0 else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
```

### `tests/pa/examples/pa_harness.py`

```python
"""Shared helper of the visible example tests of the pa binary (Plot Armor S1).

Rules: .zenkai/plot-armor-core/contract.md section 3. Python 3 standard library only.
The binary under test is the file that env PA_BIN names. No test builds it.
"""
import hashlib
import json
import os
import re
import shutil
import sqlite3
import stat
import subprocess
import tempfile
import unittest

NOW = "2026-12-02T10:00:00Z"
NOW_MS = "2026-12-02T10:00:00.000Z"

PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals")


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def mode(path):
    return stat.S_IMODE(os.stat(path).st_mode)


class PaCase(unittest.TestCase):
    """One temp folder T per test: T/pa (PA_HOME), T/claude (PA_CLAUDE_HOME), T/home (HOME), T/work (cwd)."""

    def setUp(self):
        self.bin = os.environ.get("PA_BIN", "")
        if not (self.bin and os.path.isfile(self.bin)):
            self.fail("PA_BIN does not name the pa binary")
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-gate-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.fake_home = os.path.join(self.t, "home")
        self.work = os.path.join(self.t, "work")
        for d in (self.claude, self.fake_home, self.work):
            os.makedirs(d)

    # ---- running the binary -------------------------------------------------
    def env(self, now=NOW, **extra):
        e = {
            "PATH": os.environ.get("PATH", ""),
            "PA_HOME": self.home,
            "PA_CLAUDE_HOME": self.claude,
            "HOME": self.fake_home,
            "PA_NOW": now,
            "PA_NO_SPAWN": "1",
            "PA_EMBED_URL": "http://127.0.0.1:9",
            "GIT_CONFIG_GLOBAL": "/dev/null",
            "GIT_CONFIG_NOSYSTEM": "1",
        }
        e.update(extra)
        return e

    def pa(self, *args, cwd=None, stdin="", now=NOW, **extra):
        """Run pa. Returns (exit code, stdout, stderr)."""
        p = subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                           cwd=cwd or self.work, env=self.env(now, **extra), timeout=30)
        return p.returncode, p.stdout, p.stderr

    def pa_json(self, *args, **kw):
        code, out, err = self.pa(*args, **kw)
        try:
            return code, json.loads(out)
        except ValueError:
            self.fail("stdout is not one JSON value (exit %d)" % code)

    # ---- files ----------------------------------------------------------------
    def common_db(self):
        return os.path.join(self.home, "stores", "common.db")

    def project_db(self, root):
        return os.path.join(self.home, "stores", project_key(root) + ".db")

    def rows(self, db, sql, args=()):
        con = sqlite3.connect(db)
        try:
            con.row_factory = sqlite3.Row
            return [dict(r) for r in con.execute(sql, args).fetchall()]
        finally:
            con.close()

    def execute(self, db, sql, args=()):
        con = sqlite3.connect(db)
        try:
            con.execute(sql, args)
            con.commit()
        finally:
            con.close()

    def events(self, ev=None):
        path = os.path.join(self.home, "logs", "events.jsonl")
        if not os.path.exists(path):
            return []
        out = []
        with open(path, encoding="utf-8") as f:
            for line in f:
                if line.strip():
                    out.append(json.loads(line))
        return [e for e in out if ev is None or e.get("ev") == ev]

    # ---- fixtures -------------------------------------------------------------
    def git_root(self, name):
        root = os.path.join(self.t, "roots", name)
        os.makedirs(root)
        subprocess.run(["git", "init", "-q", root], check=True, capture_output=True,
                       env=self.env(), timeout=30)
        return root

    def seed_entry(self, db, entry_id, project_id, num, text, kind="rule", status="active",
                   priority="important", **cols):
        row = {
            "id": entry_id, "project_id": project_id, "num": num, "kind": kind, "text": text,
            "why": "seeded", "tokens": "seed", "neg": 0, "priority": priority, "status": status,
            "hold": 0, "trust": "imported", "origin": "migration", "created_at": NOW_MS,
            "changed_at": NOW_MS, "changed_chain": "migration", "content_hash": "0" * 64,
        }
        row.update(cols)
        keys = list(row)
        self.execute(db, "INSERT INTO entries (%s) VALUES (%s)" % (",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])

    def seed_project(self, root, prefix, project_id=2):
        """Register a project in the common file and make its store file (part A tables, no FTS table)."""
        common = self.common_db()
        key = project_key(root)
        self.execute(common, "INSERT INTO projects (id, root, prefix, name, project_key, created_at) VALUES (?,?,?,?,?,?)",
                     (project_id, root, prefix, os.path.basename(root), key, NOW_MS))
        src = sqlite3.connect(common)
        try:
            version = src.execute("PRAGMA user_version").fetchone()[0]
            ddl = [r[0] for r in src.execute(
                "SELECT sql FROM sqlite_master WHERE type='table' AND name IN (%s)" % ",".join("?" * len(PART_A)),
                PART_A).fetchall()]
        finally:
            src.close()
        db = self.project_db(root)
        con = sqlite3.connect(db)
        try:
            for sql in ddl:
                con.execute(sql)
            con.executemany("INSERT INTO meta (k, v) VALUES (?, ?)",
                            [("project_id", str(project_id)), ("prefix", prefix), ("project_key", key)])
            con.execute("PRAGMA user_version = %d" % version)
            con.commit()
        finally:
            con.close()
        os.chmod(db, 0o600)
        return db

    def transcript(self, sid, records, slug="-r"):
        folder = os.path.join(self.claude, "projects", slug)
        os.makedirs(folder, exist_ok=True)
        path = os.path.join(folder, sid + ".jsonl")
        with open(path, "a", encoding="utf-8") as f:
            for r in records:
                f.write(json.dumps(r) + "\n")
        return path

    def typed_record(self, sid, cwd, text, prompt_id="p1", uuid="u1", ts=NOW_MS):
        return {"type": "user", "uuid": uuid, "parentUuid": None, "sessionId": sid, "timestamp": ts,
                "cwd": cwd, "promptId": prompt_id, "entrypoint": "cli", "promptSource": "typed",
                "origin": {"kind": "human"}, "message": {"role": "user", "content": text}}

    def hook_prompt(self, sid, cwd, transcript_path, text, prompt_id="p1", now=NOW):
        stdin = json.dumps({"session_id": sid, "transcript_path": transcript_path, "cwd": cwd,
                            "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": prompt_id})
        return self.pa("hook", "prompt", cwd=cwd, stdin=stdin, now=now, CLAUDE_CODE_ENTRYPOINT="cli")

    def typed_owner_input(self, sid, root, text, prompt_id="p1"):
        """A typed owner message: the transcript record and its prompt hook."""
        path = self.transcript(sid, [self.typed_record(sid, root, text, prompt_id)])
        code, out, _ = self.hook_prompt(sid, root, path, text, prompt_id)
        self.assertEqual(code, 0)
        self.assertEqual(out, "")
        return path
```

### `tests/pa/examples/test_f39_example.py`

```python
"""Example test of f39-late-questions (contract clauses F39-A, F39-F, F39-G, F39-I, F39-J, F39-M, F39-N).

1. `pa nightly --no-backup` makes the question of a held distiller entry that has none: one pending
   `questions` row with `chain` NULL, the text and options of LLD 4.10, one `question` log line, and an
   unchanged entry row. A second run adds none. The run logs no `nightly_part_skipped` line for the part
   `deferred_questions`.
2. A question that a distill job makes has `chain` NULL. A question of `pa save` keeps the chain of the
   caller.

The binary before this work makes no question in `pa nightly` and writes the chain of the session into a
distiller question.

This file also holds `F39Case`, the helper class of the tests of this work.
"""
import datetime
import json
import os
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-f39-0001"
SID2 = "sess-f39-0002"
# One owner message. Its three sentences are the quotes of the fixtures of contract ruling B3.
OWNER = ("always run the smoke test before each release. never run the smoke test on a friday release. "
         "never skip the changelog")
NIGHT = "2026-12-03T03:30:00Z"       # the clock of a nightly run

# The stub of $PA_CLAUDE_BIN (LLD J.3). Call k answers with item k of plan.json next to the stub
# (default: an empty result) and adds one line to calls.jsonl.
STUB = r"""#!%(python)s
import json
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
sys.stdin.read()
log = os.path.join(here, "calls.jsonl")
n = 0
if os.path.exists(log):
    with open(log, encoding="utf-8") as f:
        n = len(f.read().splitlines())
with open(log, "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:]}) + "\n")
plan = []
if os.path.exists(os.path.join(here, "plan.json")):
    with open(os.path.join(here, "plan.json"), encoding="utf-8") as f:
        plan = json.load(f)
step = plan[n] if n < len(plan) else {}
print(json.dumps({"type": "result", "subtype": "success", "is_error": False, "result": step.get("result", ""),
                  "num_turns": 1, "total_cost_usd": 0.0049,
                  "usage": {"input_tokens": 2, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0,
                            "output_tokens": 1}}))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def at(seconds):
    base = datetime.datetime(2026, 12, 2, 10, 0, 0) + datetime.timedelta(seconds=seconds)
    return base.strftime("%Y-%m-%dT%H:%M:%SZ")


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def within(value, now):
    # A stored time (contract ruling B2): the PA_NOW of the run to PA_NOW + 300 s.
    start = datetime.datetime.strptime(now, "%Y-%m-%dT%H:%M:%SZ")
    return value is not None and start <= stamp(value) <= start + datetime.timedelta(seconds=300)


def line(kind, text, why="", quote="", seg="", priority="normal", scope="project"):
    # One result line of LLD 7.5.
    return json.dumps({"kind": kind, "text": text, "why": why, "quote": quote, "seg": seg, "priority": priority,
                       "scope": scope})


class F39Case(PaCase):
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
        self.addCleanup(self.no_trap_call)

    def no_trap_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))

    def env(self, now=NOW, **extra):
        e = super().env(now)
        e.update({"PA_NO_LAUNCHD": "1", "PA_TZ": "UTC", "PA_CLAUDE_BIN": self.stub,
                  "PATH": self.trap_dir + os.pathsep + e["PATH"]})
        e.update(extra)
        return e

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
        # Returns the root of the project. A setup hook call is checked for its exit code only.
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

    # ---- entries (contract ruling B3) ------------------------------------------
    def save(self, root, *args, sid=SID, now=NOW):
        code, res = self.pa_json("save", *args, cwd=root, now=now, CLAUDE_CODE_SESSION_ID=sid)
        self.assertEqual(code, 0)
        return res

    def db_of(self, entry_id, root):
        return self.common_db() if entry_id.startswith("ALL-") else self.project_db(root)

    def as_distiller(self, root, entry_id, drop_question=True, **cols):
        # Make a `pa save` entry a distiller entry: the columns that a distiller line gets, then `cols`.
        db = self.db_of(entry_id, root)
        cols = dict({"origin": "distiller", "changed_chain": "distiller"}, **cols)
        self.execute(db, "UPDATE entries SET %s WHERE id = ?" % ", ".join(k + " = ?" for k in cols),
                     list(cols.values()) + [entry_id])
        if drop_question:
            self.execute(db, "DELETE FROM questions WHERE entry_id = ?", (entry_id,))

    def held(self, root, text, created=NOW_MS, priority="normal", sid=SID, **cols):
        # A held distiller task with no quote and no question. Returns its id. `sid` is a chat of `root`.
        res = self.save(root, "--kind", "task", "--text", text, "--why", "The owner asked for it", sid=sid)
        self.assertEqual((res["status"], res["hold"]), ("proposed", 0))
        self.as_distiller(root, res["id"], hold=1, priority=priority, created_at=created, **cols)
        return res["id"]

    def pending(self, root, text, created=NOW_MS, sid=SID):
        # A distiller task with a pending question (it counts in the limit of clause F39-C). Returns its id.
        res = self.save(root, "--kind", "task", "--text", text, "--why", "The owner asked for it",
                        "--priority", "critical", sid=sid)
        self.assertEqual((res["status"], res["hold"], res["ask"]["reasons"]), ("proposed", 1, ["critical"]))
        self.as_distiller(root, res["id"], drop_question=False, created_at=created)
        return res["id"]

    def entry(self, root, entry_id):
        rows = self.rows(self.db_of(entry_id, root), "SELECT * FROM entries WHERE id = ?", (entry_id,))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def questions(self, root, entry_id, status="pending"):
        return self.rows(self.db_of(entry_id, root),
                         "SELECT * FROM questions WHERE entry_id = ? AND status = ? ORDER BY id", (entry_id, status))

    # ---- runs --------------------------------------------------------------------
    def nightly(self, now=NIGHT):
        code, out, _ = self.pa("nightly", "--no-backup", now=now)
        self.assertEqual((code, out), (0, ""))

    def skipped(self):
        return [e.get("part") for e in self.events("nightly_part_skipped")]

    def distill(self, sid, root, *lines):
        # One distill job of the session whose only model call answers with `lines` (LLD 7.5).
        self.uid += 1
        notes = [{"type": "assistant", "uuid": "n%d-%d" % (self.uid, i), "parentUuid": None, "sessionId": sid,
                  "timestamp": NOW_MS, "cwd": root,
                  "message": {"role": "assistant", "content": [{"type": "text", "text": "note %d " % i + "x" * 200}]}}
                 for i in range(6)]           # a window of more than 1,000 bytes
        self.transcript(sid, notes)
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump([{"result": "\n".join(lines)}], f)
        row = {"id": "01%024d" % self.uid, "type": "distill", "project_id": self.project_id(sid), "sid": sid,
               "trigger": '["pre_compact"]', "status": "queued", "created_at": NOW_MS}
        keys = list(row)
        self.execute(self.common_db(), "INSERT INTO jobs (%s) VALUES (%s)"
                     % (",".join(keys), ",".join("?" * len(keys))), [row[k] for k in keys])
        code, out, _ = self.pa("job", "run", "--drain", now=at(30))
        self.assertEqual((code, out), (0, ""))
        rows = self.rows(self.common_db(), "SELECT status FROM jobs WHERE id = ?", (row["id"],))
        self.assertEqual(rows, [{"status": "done"}])

    def typed_answer(self, sid, root, question, words, choice, minute=1):
        # Contract clause F39-L: the chat shows the question text, the owner types `words`, and the chat
        # runs `pa answer`. Returns (exit code, result object). The clock is NIGHT + `minute` minutes.
        t = [(datetime.datetime(2026, 12, 3, 3, 30) + datetime.timedelta(minutes=minute, seconds=s))
             .strftime("%Y-%m-%dT%H:%M:%SZ") for s in (0, 10, 20)]
        self.shows(sid, root, question["text"], t[0])
        self.say(sid, root, words, t[1])
        return self.pa_json("answer", question["tag"], "--choice", choice, "--quote", words, cwd=root, now=t[2],
                            CLAUDE_CODE_SESSION_ID=sid)


class F39Example(F39Case):
    def test_f39_nightly_asks_for_a_held_distiller_entry(self):
        self.live()
        root = self.chat()
        held = self.held(root, "Write the alpha runbook", priority="critical")
        before = self.entry(root, held)
        self.assertEqual((before["origin"], before["status"], before["hold"]), ("distiller", "proposed", 1))
        self.assertEqual(self.questions(root, held), [])

        self.nightly()
        found = self.questions(root, held)
        self.assertEqual(len(found), 1)                 # the binary before this work makes no question
        q = found[0]
        self.assertIsNone(q["chain"])
        self.assertIsNone(q["conflict_id"])
        self.assertEqual(json.loads(q["reasons"]), ["critical"])
        self.assertEqual(json.loads(q["options"]), ["Save as critical", "Save as important", "Do not save"])
        self.assertEqual(q["strict"], 1)
        self.assertRegex(q["tag"], r"^[0-9a-f]{8}$")
        self.assertEqual(q["text"], 'Save %s as critical? It goes into the Plot Armor section of CLAUDE.md for every '
                                    'chat of lossless-handoff. "Write the alpha runbook" (why: The owner asked for it; '
                                    'your words: "none") [q:%s]' % (held, q["tag"]))
        self.assertTrue(within(q["asked_at"], NIGHT))
        self.assertEqual(self.entry(root, held), before)          # the entry row does not change
        lines = [e for e in self.events("question") if e.get("question_id") == q["id"]]
        self.assertEqual([(e.get("entry_id"), e.get("reasons"), e.get("project")) for e in lines],
                         [(held, ["critical"], "LH")])
        self.assertNotIn("deferred_questions", self.skipped())
        self.assertTrue(self.skipped())                           # another part is still skipped

        self.nightly(now="2026-12-03T03:31:00Z")                  # a second run adds none
        self.assertEqual(self.questions(root, held), found)
        self.assertEqual(self.questions(root, held, status="answered") + self.questions(root, held, status="moot"), [])

    def test_f39_question_of_a_distiller_line_has_no_chain(self):
        self.live()
        root = self.chat()
        self.distill(SID, root, line("task", "Write the bravo runbook", priority="critical"))
        rows = self.rows(self.project_db(root), "SELECT id, origin, hold FROM entries WHERE text = ?",
                         ("Write the bravo runbook",))
        self.assertEqual([(r["origin"], r["hold"]) for r in rows], [("distiller", 1)])
        found = self.questions(root, rows[0]["id"])
        self.assertEqual(len(found), 1)
        self.assertIsNone(found[0]["chain"])            # the binary before this work writes the chain of the session

        saved = self.save(root, "--kind", "task", "--text", "Write the charlie runbook", "--priority", "critical")
        asked = self.questions(root, saved["id"])
        self.assertEqual([q["chain"] for q in asked], [SID])       # a `pa save` question keeps the caller's chain


if __name__ == "__main__":
    unittest.main()
```
