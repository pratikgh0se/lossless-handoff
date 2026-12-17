# Contract: close the per-message delivery gaps (`pa` binary, queue item f10)

This contract is for two roles that cannot see the work of the other role: the test author and the builder. It has three parts. Part 1 fixes the scope, the rulings, the test harness and the clauses of this work. Part 2 is an extract of the approved low-level design (LLD) of Plot Armor, word for word: the hooks (1.2), the store rules (2.1), the tables that these tests read (2.3), the limits (5.1), the per-message block (5.4), the invariants I3, I11 and I15 (section 13), the log format (Appendix D) and the fixture formats (J.1, J.2). Part 3 is the text of the helper module of the visible example tests and of the three visible example tests of this work. The test author may copy them.

If Part 1 and Part 2 disagree, Part 1 wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line.

# Part 1. This work

## 1. Product and scope

`pa` is the binary of stage S4 (`CGO_ENABLED=0 go build ./cmd/pa`), with the fix f9 (one print per item when prompt hooks race). The commands that these tests use are `pa list`, `pa save`, `pa changes`, `pa nightly --no-backup`, `pa hook session-start` and `pa hook prompt`. All behaviour stays as the earlier contracts and Part 2 say, except the changes below. The four changes close the notes F1504 to F1507 of the final review of S2.

| Step | Note | Change |
|---|---|---|
| 1 | F1506 | A read of the prompt hook waits 40 ms for a locked file, not 200 ms. A read that stays locked ends the prompt with no output and one log line (rulings F10-1, F10-2). |
| 1 | F1507 | A refactor of two read helpers. No change of behaviour (ruling F10-6). |
| 2 | F1505 | A line of normal entries that does not fit in the 2,000-byte block is printed in a short form, and the next prompts deliver the rest (ruling F10-3). |
| 3 | F1504 | The per-message rule takes an entry whose `changed_at` is after the start receipt time minus 1 s, and each writer of `changed_at` reads the clock after it holds the write lock (rulings F10-4, F10-5; design decision D1, direction B). |

**The faults, measured on the binary before this work.**

- F1506: with the project file read-locked, a prompt hook took 225 to 234 ms from its stdin to its exit in 10 of 10 runs, logged `result` `error` and one `error` line (`database is locked`).
- F1505: with 300 normal entries of another chat, each of 3 prompts printed only `- 2 more changes (pa changes)` with a receipt of 0 items. The line and the `archived` notice after it never showed.
- F1504: an entry whose save started before the start receipt time and committed after the start block read the file was in no block of the cycle.

Not in this work, and never tested: every item of section 5; f19 and f29 (spool items of their own); the start block rules (LLD 5.2); a change counter in the stores.

## 2. Rulings (they add to Part 2)

**F10-1. The read wait of the prompt hook (LLD 1.2: "hooks use `busy_timeout` 40 ms (prompt, post-tool)").** When `pa hook prompt` builds a per-message block, each read connection that it opens has a wait of 40 ms. This holds for the reads of the common file and for the reads of each project file of the scope set. If a read stays locked past its wait, the hook stops the build of the block at that read:

1. It prints 0 bytes on stdout and exits 0.
2. It writes no `receipts` row, no `deliveries` row and no receipt record to the spool.
3. It keeps everything else of the event: the owner input is stored (4.3) and `sessions.last_hook_at` is set, as with a free file.
4. It logs the skip (F10-2).

Nothing is lost: the items stay not delivered, and the next prompt hook that can read the file picks them by the 5.4 rules. The hook waits at most once: it does not try the other reads after the first read that stays locked. Writes keep the 40 ms wait and the spool, as before this work. The deferred start block (5.2; the first `hook prompt` of a session with no start receipt; budget 300 ms) is not changed by this ruling.

**F10-2. The log line of a skipped read.** LLD Appendix D names no event for this case. This contract rules, in line with ruling F9-2 of the f9 contract:

- A prompt hook that stops at a locked read (F10-1) writes exactly one line with `ev` = `prompt_skipped` and these fields besides the common ones of Appendix D (`ts`, `v`): `sid` (the session id of the event), `chain` (its chain), `why` = the string `read_busy`, `cycle` (the integer cycle of the chain), `items` = an empty JSON array (the hook picked no item).
- That hook still writes its one `hook` line (1.2). Its `result` is the word that the run has with nothing to print: `empty`, or `spooled` when the rows of the run itself went to the spool. It is never `printed` and never `error`.
- That hook writes no line with `ev` = `error`.
- The `why` value `already_delivered` (F9-2) is not changed. No other run writes a `prompt_skipped` line.

**F10-3. The short form of the normal line (LLD 5.1, 5.4, I3).** Terms: the **normal line** is the one line `- {k} normal entries added by other chats: {id}, {id}, … (pa show <id>)` of 5.4 item 3, with K ids. Its ids are in this order: oldest `changed_at` first, then the id in ascending byte order. The **lines before** are the critical and important lines; the **lines after** are the notices and the handoff notes (A = their count). The **size** of a block is the count of UTF-8 bytes of the whole `additionalContext` (header with its marker, sections, lines).

The hook cuts lines from the end, as before. The one new rule: when the block with the lines before, the full normal line and (if A > 0) the count line of the A lines after is over 2,000 bytes, and at least 1 id fits (below), the block holds the **short form** in place of a cut of the whole line:

1. The lines before, all of them.
2. The line `- {m} normal entries added by other chats: {id}, …, {id} (pa show <id>)` with the first m ids of the normal line, in the same order. The number at the start is m: the count of ids on the line, not K.
3. The count line `- {1 + A} more changes (pa changes)`. The K − m ids that were cut count together as 1: they are the rest of one line. Each line after counts as 1.
4. m is the largest number from 1 to K − 1 for which the size of this block is at most 2,000 bytes.

The receipt of the block records only the items that the block shows: the items of the lines before and the m ids (form `line`). `deliveries` gets one row for each of them and no row for a cut id. So the next prompt hook builds the normal line again from the K − m ids that are left (short form again if they still do not fit), and the lines after come when they fit. Each id is printed once in the cycle.

What does not change: (a) a normal line that fits is printed in full with no count line for it; (b) when a line before the normal line is cut, the normal line is cut whole and counts as 1 in the count line, as S2 clause D6-D rules; (c) when not even 1 id fits beside the lines before and the sections in front of the changes, the normal line is cut whole and counts as 1; (d) no other line has a short form; (e) `pa changes` prints the normal line in full, with every id, with no cap and no delivery row (G.1).

**F10-4. The margin of the per-message rule (LLD 5.4 item 3; design D1).** 5.4 says "`changed_at` after this cycle's start receipt". This contract rules: an entry or a handoff note is a change for the per-message block when its `changed_at` is **after the start receipt time of the cycle minus 1,000 ms**. The compare is strict: with a start receipt time of `10:05:01.000`, a `changed_at` of `10:05:00.001` is inside and `10:05:00.000` is not. Every other condition of 5.4 item 3 stays (`changed_chain` ≠ this chain, status, hold, order).

An item that is already in `deliveries` for (chain, cycle, item, content_hash) is not shown (5.4). So an entry that the start block of the cycle delivered, or that an earlier prompt of the cycle delivered, is never printed again with the same `content_hash`, also when its `changed_at` is inside the margin. The margin only adds entries that no block of the cycle delivered.

`pa changes` (G.1): this contract does not rule whether `pa changes` uses the margin. No test asserts on `pa changes` for an entry whose `changed_at` is at or before the start receipt time.

**F10-5. The time of `changed_at` (LLD 2.1 one-writer rule; design D1).** Each writer that sets `entries.changed_at` reads the clock after it holds the write lock of the file of the entry, inside the write transaction. The writers are `pa save` (a new entry), `pa answer` (the edge of an answer and the entry that it retires) and the claim recovery (2.1). A writer that waits for the lock stamps the time at which it got the lock, not the time at which the process started.

The test seam `PA_NOW` replaces the clock of the whole process with one fixed time (section 0 of the LLD). A clock read after the lock gives the same `PA_NOW` value. So:

- With `PA_NOW`, the `changed_at` of a write is the `PA_NOW` of its process, in the format `YYYY-MM-DDTHH:MM:SS.mmmZ`, also when the process waited for the lock. A test drives the margin (F10-4) with `PA_NOW` values and with planted rows.
- Without `PA_NOW` (the real clock), a test can see the stamp: it holds the write lock, starts the writer, reads its own clock, frees the lock, and the `changed_at` of the row is at or after the clock value that the test read (both cut to the millisecond, UTC).

No test compares `created_at`, a ULID or a log `ts` with the real clock.

**F10-6. The refactor of step 1 (F1507).** `entriesOf` and `fileRows` share one file check and read open, and the closure `text := func(column string)` is written once. This is a fact of the code with no change of behaviour: its only proof in the gate is that every released test still passes (clause G1-R). The review of the code proves the structure, not a test.

## 3. Test harness rules

- Language: Python 3 standard library only. No pip package, no network.
- The binary under test is the file that env `PA_BIN` names. Its file name is `pa`. No test builds it. A missing `PA_BIN` is a failed test.
- Hidden files live flat in the hidden folder: `run_f10.py`, one optional helper module `f10_helper.py`, and test files named `test_g<n>_<topic>.py` (n = the step: 1, 2 or 3). A hidden file imports only the Python 3 standard library and `f10_helper`. It reads no file of the repo.
- `run_f10.py <n> [<n> ...]` (the gate calls `run_f10.py 1`, then `run_f10.py 1 2`, then `run_f10.py 1 2 3`) loads the files `test_g<n>_*.py` of each listed step from its own folder, runs every test, and prints one line per test: `PASS: <test name>` or `FAIL: <test name>`. An error or a skip counts as FAIL. A test name holds only letters, digits and `_` and starts with `test_g<n>`. It exits 0 when at least one test ran for each listed step and all tests passed; else 1. It prints no assertion text.
- Each test makes a new temp folder T with `tempfile.mkdtemp()`, uses `os.path.realpath(T)` for every path, and removes T at the end. Folders: `T/pa` (`PA_HOME`), `T/claude` (`PA_CLAUDE_HOME`), `T/home` (`HOME`), `T/work` (cwd of runs that are not hooks).
- Each `pa` run gets a full, explicit environment: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>` (left out only in a real-clock test of G3-D), `PA_NO_SPAWN=1`, `PA_NO_LAUNCHD=1`, `PA_EMBED_URL=http://127.0.0.1:9`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1` and the caller's `PATH`. Each hook run also has `CLAUDE_CODE_ENTRYPOINT=cli`. `pa save` and `pa changes` also have `CLAUDE_CODE_SESSION_ID=<sid>`. No test reads or writes the real `~/.claude`, `~/.local`, `~/Library` or the repo. No test runs `launchctl`. Each run has a timeout of 30 s.
- A test stops a process only by the process object that it started (`proc.kill()`); never by a name pattern.
- **Live mode.** Before the first `pa` run the test makes `T/pa` (mode 0700) and writes `T/pa/config.json` with the bytes `{"mode":"live"}` (mode 0600). Then `pa list --project ALL` makes `stores/common.db`.
- **Project and entries.** A project root is a folder under T made with `git init`. The helper of Part 3 registers it (`seed_project`: prefix `LH`, project id 2) and writes `entries` rows (`seed_entry`). A test plants or changes rows only when no `pa` process runs that reads them, with the Python `sqlite3` module, and commits and closes before the next run. The hook does not compute `content_hash`: it uses the stored column. A test writes a 64-char lower-case hex value and gives another value to a changed entry.
- **The chat.** One session id, one transcript file `T/claude/projects/<slug>/<sid>.jsonl` with typed records (J.1), and one `pa hook session-start` (source `startup`, J.2) that prints the start block. The session is then its own chain (`chain` = `sid`) in cycle 1. The start receipt time is the `PA_NOW` of that hook, in the format `YYYY-MM-DDTHH:MM:SS.mmmZ` (`receipts.ts`, `hook` = `start`).
- **A new entry of another chat (planted).** An `entries` row with `changed_chain` ≠ the chain of the chat, `status` `active`, kind `rule`, `created_at` = `changed_at`. With `priority` `important` its line in the block is `- {id} [rule, important] {text} | why: {why}` (5.4). With `priority` `normal` it is one id of the normal line. Text and why are plain ASCII words with no mark that 4.2 cleaning would change. An id is `LH-D<num>`.
- **An entry that the chat was shown and that another chat archives.** The test plants an active important entry before the start hook, so the start block delivers it. Later it sets `status` = `archived`, a later `changed_at` and another `content_hash`. Its line in the block is the notice `- {id} archived`.
- **A block.** stdout is one JSON object `{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":"<block>"}}`. The block is the header `[Plot Armor] changes from other chats · {marker}`, one empty line, and the change lines joined by `\n`, with no final newline (5.1). The marker is `PA-R` and 8 hex chars. With the handoff reminder (5.4 item 1) the reminder is a section of its own in front of the change lines: header, empty line, reminder, empty line, change lines.
- **Receipts.** `receipts.items` is a JSON array of `[item, form, status, priority, project_id]`. "The receipt of a block" is the `receipts` row with `hook` `prompt` and the marker of the block. Its `bytes` is the size of the block.
- **A read lock of a project file (step 1).** A lock that stops a read of a store file also stops the start-up of every `pa` process (the start-up opens every store file and waits up to 10 s). So the test takes the lock after the start-up of the hook: `pa hook prompt` reads its stdin after its start-up. The test starts the hook with an open stdin pipe and writes nothing, sleeps 0.5 s, takes the lock with `read_lock` of Part 3 (`test_f10_1_example.py`: it handles both journal modes and proves with a probe that a read is refused), then writes the stdin and closes it, waits for the exit, and frees the lock. The test locks only a project file, never the common file. This sleep is one of the two that this contract permits.
- **Time of a locked hook (G1-A only).** The time of one run is the wall time from the moment before the test writes the stdin to the exit of the process (`time.perf_counter()`). A test runs 5 locked hooks and asserts on the smallest of the 5 times only. No other test measures time.
- **A save that waits for the lock (step 3).** The first `pa save` of a project makes the project file. The test opens that file with `sqlite3.connect(path, isolation_level=None, timeout=5)`, runs `BEGIN IMMEDIATE`, starts `pa save` as a child process, sleeps 1.0 s or more, asserts that the child still runs, does what the clause says, and ends the lock with `ROLLBACK`. This sleep is the other one that this contract permits. `pa save` waits up to 10 s for the lock (2.1).
- **`pa save` in these tests.** Only the form of Part 3 (`test_f10_3_example.py`): the other chat types the sentence `always rotate nginx access logs weekly` (its typed record and its `pa hook prompt`), then `pa save --kind rule --text "rotate nginx access logs weekly" --why tidy --quote "<the sentence>" --priority important` with the session id of the other chat. It prints one JSON object with `status` `proposed`, `hold` 0 and the `id`. The line of that entry in a block is `- {id} [rule, important] {text} (proposed)`. A first save with another text makes the project file; no test asserts on its result except exit 0.
- **A real-clock test (G3-D only).** No run of the test has `PA_NOW`. The typed record of the owner sentence has the real UTC time as its `timestamp`, and its `pa hook prompt` runs at once after it (4.3: the hook row and the record match inside 5 s).
- Log checks read `T/pa/logs/events.jsonl` line by line as JSON and look only at `ev` and the fields that a clause names.
- Run-time budget: the gate stops after 900 s, and the released tests of the gate took 80 s on an idle machine (measured once). `run_f10.py 1 2 3` must end inside 120 s; plan for 30 s. One locked hook costs 0.6 s, one waiting save 1.5 s.
- **Fail before.** At least one test of each of G1-A, G1-B, G2-A, G3-A, G3-C and G3-D must fail on the binary before this work. The three visible examples do: each of their 5 tests failed on that binary, and all 5 passed on a prototype of this contract with every released test.

## 4. Steps and clauses

### Step 1: the prompt hook reads with a 40 ms wait (F1506); refactor (F1507)

Fixture of G1-A to G1-C: the chat, one new important entry of another chat, then 5 prompt hooks, one after the other, each with the project file read-locked (section 3). Each has its own `prompt_id`, typed record and `PA_NOW`.

**G1-A. The wait is 40 ms (F10-1; LLD 1.2).** The smallest of the 5 times is under 0.150 s. (A wait of 200 ms gives 0.2 s or more in every run. The binary before this work gave 0.225 s or more.)

**G1-B. A locked read skips the prompt (F10-1, F10-2).** Each of the 5 hooks exits 0 and prints 0 bytes. The 5 runs added: exactly 5 `hook` lines with `event` `prompt`, each with `result` `empty`; no line with `ev` `error`; exactly 5 `prompt_skipped` lines, each with `why` `read_busy`, `sid` and `chain` of the chat, `cycle` 1 and `items` = `[]`. `receipts` has no row with `hook` `prompt`, `deliveries` has no row with `hook` `prompt`, and the spool has no receipt record. `owner_inputs` has one row for each of the 5 prompts (`source_id` = `prompt:<prompt_id>`).

**G1-C. Nothing is lost (F10-1).** After G1-B, with the lock free, one prompt hook prints the block with the line of the entry; the entry has exactly 1 prompt receipt and 1 delivery row (`form` `full`, `hook` `prompt`, `cycle` 1); this run adds no `prompt_skipped` line. One more prompt hook prints 0 bytes.

**G1-D. A free file works as before (F10-2).** With no lock: one prompt hook after one new entry prints its block with 1 receipt; a prompt hook with no change prints 0 bytes. The log has no `prompt_skipped` line, and the `hook` lines with `event` `prompt` have the results `printed` and `empty`, in this order. This clause also holds on the binary before this work.

**G1-R. No change of behaviour elsewhere (F10-6).** No new test. The gate runs every released test: `tests/pa/contract` steps 1 to 7, `notes_contract` 1 to 3, `s2_contract` 7, `f4_contract`, `f7_contract` 1, `s3_contract` 1 to 6, `f6_contract` 1 to 3, `s4_contract` 1 to 6 and `f9_contract` 1. `test_d7_f_time_budgets` (S2) keeps the prompt hook inside its time budget.

### Step 2: a normal line over the cap drains (F1505)

Fixture: the chat; then another chat adds K normal entries (K = 300 gives a full line of about 2,700 bytes). Terms and the rule: F10-3.

**G2-A. The short form (F10-3; LLD 5.1, I3).** With K normal entries and A lines after (the example has A = 1: one `archived` notice), the first prompt hook prints exactly: the header, one empty line, the line `- {m} normal entries added by other chats: …` with the first m ids, and the count line `- {1 + A} more changes (pa changes)`. m is the largest number for which the block is at most 2,000 bytes: the test computes it with the marker of the block. The block is at most 2,000 bytes. This holds for A = 0 too (the count line is `- 1 more changes (pa changes)`).

**G2-B. The receipt holds only what the block shows (F10-3).** The receipt of that block has `bytes` = the size of the block and `items` = exactly the m ids, each with form `line`. `deliveries` has exactly m rows of that receipt, with `form` `line`, `hook` `prompt`, `cycle` 1, and no row for a cut id or for a line after.

**G2-C. The next prompts drain the rest (F10-3).** The second prompt hook prints the line with the K − m ids that are left (`- {K − m} normal entries …`, when they fit) and then the lines after, with no count line when all fits. When the rest still does not fit (a larger K), the short form repeats with the next ids. After the last id and the last line after were printed, a prompt hook prints 0 bytes. Over all blocks of the cycle each of the K ids is in exactly 1 block and has exactly 1 delivery row, and each line after is printed once.

**G2-D. The lines before stay (F10-3).** With 2 new important entries of another chat and K = 300 normal entries, the first block is: the 2 important lines (oldest first), the short form with the largest m that fits beside them, and the count line `- 1 more changes (pa changes)`. Its receipt holds the 2 important entries (form `full`) and the m ids.

**G2-E. The sections in front count (F10-3; LLD 5.4 item 1).** With a prompt whose text is `do handoff` and K = 300, the block is: the header, the handoff reminder as its own section, then the short form and the count line; m is the largest number for which this whole block is at most 2,000 bytes.

**G2-F. What does not change (F10-3 a, b, e).** (a) 3 normal entries: the line is printed in full, `- 3 normal entries added by other chats: {id}, {id}, {id} (pa show <id>)`, with no count line. (b) The released S2 test `test_d6_d_the_normal_line_counts_as_one_cut_line` runs in the gate; no new test. (e) After the first block of G2-A, `pa changes` of the chat (exit 0) prints one line per change, and its normal line holds all K ids: `- {K} normal entries added by other chats: …`. (a) and (e) also hold on the binary before this work.

### Step 3: a save that races a start block is delivered (F1504)

**G3-A. The margin is 1 s, strict (F10-4).** The start hook runs with `PA_NOW` = S. After it, the test plants new important entries of another chat with `changed_at` = S − 500 ms, S − 999 ms and S − 1,000 ms. The next prompt hook prints exactly the entries of S − 999 ms and S − 500 ms, in this order (oldest first), and not the entry of S − 1,000 ms. An entry of S − 60 s never shows. An entry with `changed_at` after S shows as before.

**G3-B. One print per cycle (F10-4; LLD 5.4, I11).** (1) An important entry of another chat with `changed_at` = S − 500 ms that is in the file before the start hook runs: the start block holds its id, `deliveries` has its row with `hook` `start`, and no prompt hook of the cycle prints it. (2) After the block of G3-A, a second prompt hook prints 0 bytes. `deliveries` then has exactly one row per printed entry.

**G3-C. The race of the design (F10-4, F10-5).** The save of the other chat runs with `PA_NOW` = S − 500 ms and waits for the lock of the project file (section 3). While it waits, the start hook of the chat runs with `PA_NOW` = S; its block does not hold the text of the entry. The test frees the lock; the save exits 0 with `status` `proposed`, `hold` 0, and the row has `changed_at` = S − 500 ms in the store format. Then the first prompt hook of the chat prints exactly the header and the line `- {id} [rule, important] {text} (proposed)`, and the second prompt hook prints 0 bytes.

**G3-D. `pa save` stamps after the lock (F10-5).** Real clock (section 3). The save waits for the lock for 1.5 s. The test reads its clock (`freed`, UTC, cut to the millisecond, store format), frees the lock, and waits for the exit 0 of the save. The `changed_at` of the new row is at or after `freed` (string compare in the store format).

**G3-E. The seam still fixes the time (F10-5).** In G3-C the `changed_at` of the row is exactly the `PA_NOW` of the save, also though the save waited for the lock for 1 s. No new test beside G3-C.

## 5. Not tested (no hidden test), with the open questions

- **The 40 ms wait of the reads of the common file** (F10-1; `session`, `startReceipt`, `delivered`, `scopeOf`). A lock that stops a read of the common file also stops the part of the hook that records the event, before the prompt reads: on the binary before this work that part fails after 52 ms with `result` `error`, and the owner input is not stored. No black-box test can reach the prompt reads of the common file alone. Only the project-file reads are tested (G1-A, G1-B). Open question for the owner: the lost owner input with a read-locked common file is outside this work.
- **A locked file of a linked project**, with the primary file free: the same rule (F10-1), no test.
- **The deferred start block under a locked read** (F10-1): not changed, no test.
- **"Inside the write transaction"** (F10-5) is a fact of the code. G3-D proves its effect for `pa save`.
- **The stamp of `pa answer` and of the claim recovery** (F10-5). A real-clock test of `pa answer` needs a pop-up answer with real times in the transcript, and the claim recovery needs a claim that is 30 s old on the real clock. This contract gives no fixture for them, so no hidden test covers them. Their proof is the review of the code.
- **The structure of the refactor** (F10-6): a fact of the code. G1-R is its only gate proof.
- **`pa changes` and the margin** (F10-4): not ruled, no test.
- **A notice or a handoff note inside the margin** (F10-4): the rule holds for them, no test.
- **The short form when the lines before are cut, or when no id fits** (F10-3 b, c): the released test of D6-D covers (b); no new test for (c).
- **The old repro `test_race.py` as written** runs the save with a `PA_NOW` that is exactly 1 s before the start receipt time. With the strict margin (F10-4) and the fixed clock of `PA_NOW` (F10-5) that entry is not a change. G3-C uses 500 ms.
- **Absolute time** of a free prompt hook: no new test. The released S2 test `test_d7_f_time_budgets` runs in the gate.

## 6. Report lines of the test author

End the answer with one `NOT TESTABLE: <clause> - <reason>` line for each clause with no test and one `QUESTION: <clause> - <question>` line for each unclear clause.

---

# Part 2. LLD extract (word for word)

Source: the approved Plot Armor low-level design. Only the parts that this work needs are here; `…` marks a part that is left out.

One exception: in the handoff reminder text of 5.4 item 1 (`Owner asked for a handoff: run pa handoff write … now, ...`), the `…` is a literal character (U+2026) of the printed text, not a cut mark. A test may compare the reminder byte for byte with that text, or take the reminder section from the block of a prompt that has no change lines.

### 0. How to read this document (the test seams)

- **Test seams** (every `pa` process reads them): `PA_HOME` (state folder, default `~/.local/state/plot-armor`), `PA_NOW` (RFC 3339; replaces the clock, but only when `PA_HOME` is under a scratch root (B.5); otherwise it is ignored and logged `pa_now_ignored`), `PA_TZ`, `PA_CLAUDE_HOME` (default `~/.claude`; holds `projects/`, `settings.json`, `commands/`), `PA_CLAUDE_BIN` (default `claude` on PATH; a stub in tests), `PA_EMBED_URL` (default `http://localhost:11434`), `PA_EMBED_MODEL` (default `bge-m3`), `PA_NO_LAUNCHD=1` (install and uninstall skip launchd), `PA_NO_SPAWN=1` (no detached `pa job run`; tests run jobs with `pa job run --drain`), `PA_SCRATCH_ROOTS` (colon list; replaces the B.5 scratch roots, honoured only when `PA_HOME` is under a B.5 root).

### 1.2 Hooks

All hooks: command `pa hook <event>`, settings timeout 10 s. Common rules:
1. If env `PA_DISTILLER=1`: log `{"ev":"distiller_guard_hit"}`, exit 0, no output, no store write.
2. Subagent event (non-empty `agent_id`): no output except the 11.5 deny, no direct store write, one `hook` log line. Exception: PostToolUse and PostToolUseFailure still classify key moments and guard blocks (7.1, 8.1); a match is appended to the spool (2.1) with the parent session id. Its replay writes the `key_moments` or `guard_blocks` row and, for a key moment, queues a distill job for the parent session by the 7.2 rule.
3. Any internal error: log it, print nothing, exit 0.
4. A detached child is started with a new session (setsid), stdin, stdout and stderr on `/dev/null`, cwd `$PA_HOME` (probe P5).
5. Every main-chat hook event sets `sessions.last_hook_at` = now in the transaction it already runs (or in its spool record); `post-tool` and `post-tool-failure` write it only when the stored value is older than 1 hour.
6. Only a session with `sessions.interactive = 1` (4.3) gets a printed block, and only in `config.mode = "live"` (15.2); the rule and its one exception are in 5.2. The 11.5 deny is printed for any session.

| Event (matcher) | Subcommand | Output | p95 budget | Inline work | Spawns `pa job run --drain` after queueing |
|---|---|---|---|---|---|
| SessionStart (`startup`, `resume`, `clear`, `compact`) | `hook session-start` | start block (5.2) | 300 ms | chain resolution (9.7), md section read, selection, receipt | on `compact`: `index_words`, `index_meaning`; `chain_repair` if needed |
| UserPromptSubmit | `hook prompt` | per-message block (5.4), a deferred start block (5.2; 300 ms budget), or nothing | 50 ms | record owner input (4.3); selection | `scan` when the transcript grew ≥ 65,536 bytes past `scan_cursors.off` |
| PostToolUse (`Bash|AskUserQuestion`) | `hook post-tool` | nothing | 30 ms | record a pop-up answer; classify a key moment | `distill` if due (7.2), `index_words` |
| PostToolUseFailure (`Bash`) | `hook post-tool-failure` | nothing | 30 ms | classify build failure or guard block | same |
| PreCompact | `hook pre-compact` | nothing | 200 ms | write `compact_marks` rows (9.7 rule 2) | `scan`, `index_words`, `distill` |
| SessionEnd | `hook session-end` | nothing | 100 ms | set `sessions.ended_at` | `scan`, `distill`, `index_words`, `index_meaning`, `export` if on |
| PreToolUse (`Bash|Write|Edit|Task|Agent`) | `hook pre-tool` | the 11.5 deny JSON, or nothing | 30 ms | guard patterns (11.5); brief id check (9.8); reads only | – |

Hook output (exact; verified for UserPromptSubmit by probe P3, used by 0.25 for SessionStart):

```json
{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"<block>"}}
```

(`"UserPromptSubmit"` for the prompt hook.) Nothing to say → print nothing.

Budget measuring method (for gate 1): the owner's Mac (Apple Silicon), warm file cache, a store fixture of 5,000 entries and 50,000 owner inputs, 200 runs per hook, p95 of wall time from process start to exit. Lock waits are inside the budget: hooks use `busy_timeout` 40 ms (prompt, post-tool) or 200 ms (session-start, pre-compact, session-end) and spool on timeout.

Hook input facts: Appendix J.2. A hook-blocked tool call is a transcript tool result with `is_error: true` whose text starts `PreToolUse:<Tool> hook error:` (seen in real transcripts).

No SubagentStart, Stop or PostCompact hook is registered. PreToolUse is depth only (11.5).

### 2.1 Store rules

- **Files** (owner decision Q1). One project file `stores/<project_key>.db` per project, created at the first write for that project, and one common file `stores/common.db`. Every file holds the entry tables (2.3 part A) for one project; the common file holds the entries of pseudo-project 1 (prefix `ALL`) and also the machine-wide tables (2.3 part B). Each entry is a row of exactly one file; no entry belongs to two projects.
- WAL mode, `synchronous=NORMAL`, `foreign_keys=ON`. `busy_timeout`: hooks per 1.2; CLI and jobs 10,000 ms.
- One-writer rule (per file): each write is one `BEGIN IMMEDIATE` transaction of at most 50 ms of work; no model call, network call or transcript read inside it. Exempt: migration (batches of 50 entries), the nightly backup (SQLite online backup API), the `compact_marks` insert of one PreCompact (≤ 5,000 rows, one transaction) and a chain merge (9.7 rule 4).
- **Lock order.** A process that holds two write locks takes the common file first, then one project file. It never holds two project files at once.
- **Cross-file write.** WAL gives no atomic commit across files. A write that changes two files (an owner command or answer whose `consumed` row is in the common file and whose edge is in a project file; a level move, 10.3) runs in three steps: (1) **claim**: one common-file transaction inserts the `consumed` row with `state = 'claimed'` and a new ULID `claim` (the primary key refuses a second use: `quote_used`); (2) **apply**: one transaction in each target file, target of a move first, each one also inserting `applied(claim)`; (3) **finish**: `state = 'done'`. A refusal in step 2 deletes the claim, so nothing is consumed. **Recovery** (every write process before its own work, and `pa nightly`): for a `claimed` row older than 30 s, if every target file holds `applied(claim)` → `done`; if the first target holds it and a later one does not → apply the rest (only the archive edge of a move can remain, and it has no checks) → `done`; if no target holds it → delete the row (log `claim_released`).
- **Spool.** Hooks write only the common file. A hook that times out on the write lock writes all records of that run to one file `spool/<ulid>.json`: a JSON array `[{"type":"owner_input|receipt|key_moment|guard_block|session|compact_marks","payload":{…}}, …]`, and still prints its output. A process that gets the common-file write lock first replays spool files, oldest ULID first: a hook at most 5 files, any other `pa` process up to 200. Each replayed file is deleted after commit. A prompt hook reads the spooled receipts of its own chain before it picks items, so it never prints an item twice in one cycle (I11). Replay is idempotent (natural keys: `owner_inputs.source_id`, `receipts.id`, `guard_blocks.tool_use_id`, `key_moments.tool_use_id`, `sessions.sid`, `compact_marks(uuid, sid)`), so the replay order of files with equal time does not matter. The ±5 s text-hash dedup of 4.3 also applies at replay. A receipt replay also replays its deliveries and sets `chains.cycle = max(chains.cycle, receipt.cycle)`.
- Mode 0600 on create, checked at each open, fixed and logged (`mode_fixed`) if wrong.
- **Schema version** in each file's `PRAGMA user_version`; `pa` refuses to write when any file has a newer version (exit 3). **Upgrade, all files or none:** copy every store file to `backups/upgrade-<ts>/`; upgrade the files one by one, each in one transaction that also sets its `user_version`; if one fails, restore every file already upgraded from its copy, log `schema_upgrade_failed`, exit 3. A process that finds files with mixed versions writes nothing, runs this restore and logs it. The nightly backup also loops over every file into one set `backups/<ts>/`.
- Readers open the files they need (common, primary, linked) read-only, one after the other; no snapshot across files is promised.

### 2.3 DDL (the tables that these tests read)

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
CREATE TABLE projects (id INTEGER PRIMARY KEY, root TEXT NOT NULL UNIQUE, prefix TEXT NOT NULL UNIQUE
  CHECK ((prefix = 'ALL' AND id = 1) OR (prefix <> 'ALL' AND prefix GLOB '[A-Z][A-Z0-9]*' AND length(prefix) BETWEEN 2 AND 6)),
  name TEXT NOT NULL, project_key TEXT NOT NULL UNIQUE,
  md_file TEXT CHECK (md_file IN ('CLAUDE.md','CLAUDE.local.md')),   -- NULL = not chosen yet (10.4)
  created_at TEXT NOT NULL);
CREATE TABLE owner_inputs (            -- written only by hooks, the scan and pane actions; never by a model command
  source_id TEXT PRIMARY KEY, sid TEXT NOT NULL, chain TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('typed','popup','pane')),
  words TEXT NOT NULL,                 -- owner words, cleaned and masked; '' after the 30-day purge
  question TEXT NOT NULL DEFAULT '',   -- pop-up only: question text + option labels (model-written)
  labels TEXT NOT NULL DEFAULT '',     -- pop-up only: JSON array of chosen labels
  paste_suspect INTEGER NOT NULL DEFAULT 0, text_sha TEXT NOT NULL, ts TEXT NOT NULL,
  confirmed INTEGER NOT NULL DEFAULT 0 CHECK (confirmed IN (0,1)));   -- 4.3; pane rows 1
CREATE TABLE chains (chain TEXT PRIMARY KEY, cycle INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL,
  forked_from TEXT, merged_into TEXT, provisional INTEGER NOT NULL DEFAULT 0);
CREATE TABLE sessions (sid TEXT PRIMARY KEY, chain TEXT NOT NULL REFERENCES chains(chain), pred_sid TEXT,
  transcript TEXT NOT NULL, cwd TEXT NOT NULL, started_at TEXT NOT NULL, ended_at TEXT, last_hook_at TEXT,   -- started_at: 9.7 rule 1; never changes
  interactive INTEGER CHECK (interactive IN (0,1)),              -- NULL = not known yet (4.3)
  distill_off INTEGER NOT NULL DEFAULT 0, distill_fail_off INTEGER, distill_fails INTEGER NOT NULL DEFAULT 0,
  last_key_moment_distill TEXT);
CREATE TABLE chat_projects (chain TEXT NOT NULL, project_id INTEGER NOT NULL REFERENCES projects(id),
  role TEXT NOT NULL CHECK (role IN ('primary','linked','declined')), source TEXT NOT NULL, created_at TEXT NOT NULL,
  PRIMARY KEY (chain, project_id));
CREATE TABLE deliveries (chain TEXT NOT NULL, cycle INTEGER NOT NULL, item TEXT NOT NULL,   -- full entry id or question id
  content_hash TEXT NOT NULL,          -- entry: entries.content_hash; question: sha256(questions.text)
  form TEXT NOT NULL CHECK (form IN ('full','line','notice','question')),   -- 5.2
  hook TEXT NOT NULL CHECK (hook IN ('start','prompt')), receipt TEXT NOT NULL, ts TEXT NOT NULL,
  PRIMARY KEY (chain, cycle, item, content_hash));
CREATE TABLE receipts (id TEXT PRIMARY KEY, ts TEXT NOT NULL, hook TEXT NOT NULL CHECK (hook IN ('start','prompt')),
  source TEXT, sid TEXT NOT NULL, chain TEXT NOT NULL, cycle INTEGER NOT NULL, project_id INTEGER,
  bytes INTEGER NOT NULL, step INTEGER,                          -- start block: last adaptive step run (5.2)
  items TEXT NOT NULL,                                           -- JSON [[item, form, status, priority, project_id], …]
  scope TEXT NOT NULL,                                           -- JSON array: the chain's scope set at build time
  md TEXT NOT NULL DEFAULT '[]',                                 -- JSON array: project ids whose md section the session loads (5.2)
  sha256 TEXT NOT NULL, marker TEXT NOT NULL);                   -- sha256 of the printed block; marker 2.2
```

### 5.1 Limits

| Block | Hook | Hard limit of the whole additionalContext |
|---|---|---|
| Start block | SessionStart | ≤ 9,899 bytes |
| Per-message block | UserPromptSubmit | ≤ 2,000 bytes |

Evidence: probe P3 (9,900 chars inline; 10,100 spill to a 2 KB preview). The limit is per hook command (C11). The start block is one hook command and is never split.

Layout of both blocks: sections are joined by one blank line, lines inside a section by `\n`, no final newline; an empty section is left out with its heading.

### 5.2 Start block (first paragraph)

**Who gets blocks.** A start block (any source) and a per-message block are built only for a main-chat event of a session with `interactive = 1` (4.3), for the scope set of its chain. A session with 0 gets nothing (`hook` result `not_interactive`): headless runs, agent runs and blind testers stay blind (HLD section 7) and get entries only through a brief (`pa brief`). The harness opt-in of 4.3 is the only exception. In capture mode (15.2) no block is printed (result `empty`). If the value is NULL at SessionStart, or the hook cannot get the lock while the project, chain or session row does not exist yet, the hook prints nothing (result `deferred`); the first `hook prompt` of that session that finds `interactive = 1` prints the start block in place of the per-message block (receipt hook `start`, source `deferred`; probe P3 shows the same 9,899-byte limit for UserPromptSubmit).

### 5.4 Per-message block

`hook prompt` first stores the owner input, then builds, in order:
1. Handoff reminder, if `has_word(prompt, "do handoff")` or `has_word(prompt, "plot armor handoff")` or the prompt starts with `/pa handoff`: `Owner asked for a handoff: run pa handoff write … now, then reply with the text that pa handoff prompt <id> prints.`
2. The oldest visible pending question (4.10), not yet delivered in this cycle, in the 5.2 section 3 format (form `question`).
3. Changes from other chats: entries of the scope set's files with `changed_chain` ≠ this chain, `changed_at` after this cycle's start receipt, and status active or proposed hold 0 (pane, distiller and code changes count as other chats for every chain). In this order: critical, then important lines `- {id} [{kind}, {priority}] {text} | why: {why}` (no why for proposed; + marks; form `full`); one line `- {k} normal entries added by other chats: {id}, {id}, … (pa show <id>)` (form `line` per id); entries archived or rejected this cycle that were delivered: `- {id} {archived|rejected}` + ` (replaced by {new})` when replaced (form `notice`); new or revised open handoff notes of the primary project not authored by this chain, in the 5.2 section 6 format (form `full`); each pane action of this cycle on such an entry: `- pane: {action} {id} {value} (undo in the pane)` (form `notice`). A new critical line shows here even when its file is md-loaded, because the running chat loaded CLAUDE.md before the change.
Header: `[Plot Armor] changes from other chats · {marker}`.

Rules: cap 2,000 bytes; lines are cut from the end of the order above, and the cut lines are counted in `- {k} more changes (pa changes)` (space for this line is reserved first). An item already in `deliveries` for (chain, cycle, item, content_hash) is not shown. Nothing left → no output.

## 13. Runtime invariants (gate 2), rows I3, I11 and I15

| Id | Invariant | Data |
|---|---|---|
| I3 | Start block ≤ 9,899 bytes; per-message block ≤ 2,000 bytes. | `receipts.bytes` |
| I11 | No item with the same content hash is in two receipts of one (chain, cycle); spooled receipts count. | receipts |
| I15 | Every main-chat SessionStart `hook` event with result `printed` or `spooled` has exactly 1 receipt (spooled receipts included); a `not_interactive` event has none; after a `deferred` event the session has at most 1 receipt with source `deferred`, and none before its `interactive` became 1. | events, receipts |

## Appendix D. Log format (`events.jsonl`)

Each line: `{"ts","v","ev","sid","chain","project"}` + fields below. Entry text, quotes and prompts are never logged; only ids, lengths, kinds, reasons. Error traces are masked and cut to 20 lines.

| ev | Fields |
|---|---|
| `hook` | `event`, `source`, `agent_id`, `ms`, `bytes`, `result` (`printed`, `empty`, `subagent`, `spooled`, `not_interactive`, `deferred`, `error`) |
| `save` | `id`, `status`, `kind`, `priority`, `origin`, `flags`, `reason`, `source_kind`, `lens` |
| `question`, `answer` | `question_id`, `entry_id`, `reasons`, `choice`, `answer_source`, `reason` (a refused answer) |
| `status` | `id`, `field`, `from`, `to`, `actor`, `source` (3.1) |
| `conflict_open`, `conflict_close` | `conflict_id`, `new_id`, `old_id`, `type`, `reason`, `score`, `close_source` |
| `job` | `job_id`, `type`, `trigger`, `status`, `attempts`, `ms`, `calls`, `tokens_in`, `tokens_out`, `cost_usd`, `lines_valid`, `lines_invalid` |
| `distill_capped`, `job_drop`, `lease_lost`, `embed_fail` | `job_id` |
| `spool_write`, `spool_replay` | `type`, `count` |
| `guard_block` | `guard`, `agent_id`, `has_alternative` |
| `chain_merge`, `chain_fork`, `chain_unresolved` | `old_chain`, `new_chain` |
| `capture_both`, `distill_drop`, `distill_skip` | `entry_id` or `window` |
| `linked_critical_cut`, `linked_index_cut`, `block_over` | `receipt`, `bytes`, `step`, `project` |
| `delivery_check` | `receipt`, `delivered` |
| `owner_input_skipped` | `entrypoint`, `why` (`not_interactive`, `scratch`, `missing`, `no_origin`) |
| `owner_input_revoked` | `source_id`, `why` (`no_origin`, `no_record`) |
| `md_sync`, `md_markers_bad`, `md_line_missing`, `md_line_restored` | `file`, `project`, `lines`, `outside_sha_before`, `outside_sha_after`, `entry_id`, `receipt` |
| `guard_deny`, `brief_bad_id`, `brief_bad_id_override` | `tool`, `rule`, `ids`, `agent_id` |
| `claim_released`, `move`, `level_duplicate`, `view_skipped` | `claim`, `old_id`, `new_id`, `ids` |
| `pane_action`, `pane_undo` | `action_id`, `action`, `target` |
| `usage_alert` | `share`, `tokens`, `limit` |
| `schema_upgrade`, `schema_upgrade_failed` | `from`, `to`, `files` |
| `handoff_write`, `handoff_done`, `link`, `owner_input` | `id`, `rev`, `project`, `role`, `source_id`, `kind` |
| `fable_pass` | `run_id` (ULID), `batch`, `status` (`done`, `failed`), `lines_valid`, `lines_invalid`, `cost_usd` |
| `distiller_guard_hit`, `mode_fixed`, `pa_now_ignored`, `migrate`, `error` | free fields |

## Appendix J. Fixture formats (J.1 and J.2)

**J.1 Transcript records.** One JSON object per line in `$PA_CLAUDE_HOME/projects/<slug>/<sid>.jsonl`. Subagent file: `<slug>/<sid>/subagents/agent-<agentId>.jsonl` (main sid in the path). Fields not shown are ignored.
- Typed: `{"type":"user","uuid":"u1","parentUuid":null,"sessionId":"S","timestamp":"2026-12-02T10:00:00.000Z","cwd":"/r","promptId":"p1","entrypoint":"cli","promptSource":"typed","origin":{"kind":"human"},"message":{"role":"user","content":"make D42 critical"}}` (`promptId`: C4). A desktop owner record has `"entrypoint":"claude-desktop","promptSource":"sdk"` and the same `origin`.
- Headless run (not owner input, 4.3): the same shape with `"entrypoint":"sdk-cli"` and no `origin`; an agent's run inside a desktop chat: `"entrypoint":"claude-desktop","promptSource":"sdk"` and no `origin`. A task notification has `"origin":{"kind":"task-notification"}`.
- Tool use: `{"type":"assistant","uuid":"a1","parentUuid":"u1","sessionId":"S","timestamp":"…","cwd":"/r","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"git commit -m x"}}]}}`
- Tool result (paired by `tool_use_id` = `id`): `{"type":"user","uuid":"u2","parentUuid":"a1","sessionId":"S","timestamp":"…","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","is_error":false,"content":"[main abc] x"}]}}`
- Guard block: as the tool result, with `"is_error":true` and content `"PreToolUse:Bash hook error: BLOCKED by dcg …"`.
- Pop-up answer: a tool result record plus `"toolUseResult":{"questions":[{"question":"Save LH-D42 as critical? \"…\" [q:7f3a9c21]","header":"Plot Armor","multiSelect":false,"options":[{"label":"Save as critical","description":""},{"label":"Save as important","description":""},{"label":"Do not save","description":""}]}],"answers":{"Save LH-D42 as critical? \"…\" [q:7f3a9c21]":"Save as critical"},"annotations":{}}`. Multi-select answers are joined by `, `; a free-text answer is the typed text.
- Continuation: `{"type":"system","subtype":"compact_boundary","uuid":"b1","parentUuid":null,"logicalParentUuid":"bff23605-fd94-4041-abda-e4f3efa3e769","sessionId":"S2","timestamp":"…","compactMetadata":{"trigger":"auto"}}`
- Successor head (9.7 rules 1 and 4): metadata records, then the leading boundary (the continuation record above; it often has the `uuid` and `timestamp` of the predecessor's last boundary), then copied records (the same `uuid` values as in the predecessor; their `sessionId` is the successor's or the predecessor's and is ignored), then the successor's own records. The metadata records before the leading boundary can be larger than 64 KB (P1 review: up to 183 KB). A rule 4 fixture gives each file a first-seen time: a `sessions.started_at` row, or the file creation order (birth time); with both, the earlier one counts. "Not known" needs no fixture: it acts as "earlier" (rule 4 step b). A copy of S in a fixture holds records of S whose `timestamp` is later than S's `sessions.started_at`. The leading boundary counts in the run.
- Metadata: `{"type":"ai-title","sessionId":"S","aiTitle":"…"}` (any `type` that is not `user`, `assistant` or `system`).
- Delivered context: `{"type":"attachment","uuid":"x1","sessionId":"S","timestamp":"…","attachment":{"type":"hook_additional_context","hookEvent":"SessionStart","content":["<block>"]}}` (field names provisional, C5a; 5.6 and I18 read it).

**J.2 Hook and status line stdin.** Every hook event has `session_id`, `transcript_path`, `cwd`, `hook_event_name`. A subagent event also has `agent_id` and `agent_type` (C13).
- SessionStart: `+ "source":"startup|resume|clear|compact"`. A `/clear` may keep the `session_id` of the old chain (C5b; 9.7 rule 7).
- UserPromptSubmit: `+ "prompt":"make D42 critical","prompt_id":"p1"` (`prompt_id`: C4). No hook stdin has `origin`; 4.3 rule (b) reads the transcript.
- PostToolUse Bash: `+ "tool_name":"Bash","tool_use_id":"toolu_1","tool_input":{"command":"…"},"tool_response":{"stdout":"…","stderr":"","interrupted":false}`
- PostToolUse AskUserQuestion: `+ "tool_name":"AskUserQuestion","tool_use_id":"toolu_2","tool_input":{"questions":[…as J.1]},"tool_response":{"questions":[…],"answers":{"<question>":"<label>"}}` (C3)
- PreToolUse: `+ "tool_name":"Bash|Write|Edit|Task|Agent","tool_use_id":"toolu_4","tool_input":{…}` (Task/Agent: `{"prompt":"…","description":"…"}`; C23).
- PostToolUseFailure: `+ "tool_name":"Bash","tool_use_id":"toolu_3","tool_input":{"command":"…"},"error":"PreToolUse:Bash hook error: BLOCKED by dcg …","is_interrupt":false` (C1)
- PreCompact: `+ "trigger":"auto|manual","custom_instructions":""`
- SessionEnd: `+ "reason":"clear|logout|prompt_input_exit|other"`
- Status line (`pa statusline`): `{"session_id":"S","transcript_path":"…","cwd":"/r"}`; other fields are ignored.

---

# Part 3. The visible helper and the visible example tests (the test author may copy them)

## 3.1 `pa_harness.py`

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

## 3.2 `test_f10_1_example.py`

```python
"""Example test of step 1 of f10-delivery-gaps (contract clauses G1-A to G1-C; rulings F10-1, F10-2).

A read of the prompt hook that finds its project file locked waits 40 ms, not 200 ms (LLD 1.2, note F1506).
The hook then prints nothing for this prompt, exits 0, keeps the owner input and logs one
`prompt_skipped` line with why `read_busy`. It logs no `error` line. The next prompt delivers the item.

The lock: a lock that stops a read also stops the start-up of every pa process, so the test takes it
after the start-up of the hook. The hook reads its stdin after its start-up, so the test starts the
hook with an open stdin pipe, waits, takes the lock and then writes the stdin.
"""
import hashlib
import json
import os
import sqlite3
import subprocess
import time
import unittest

from pa_harness import PaCase

SID = "sess-f10-0001"
HEAD = "[Plot Armor] changes from other chats · "
ROUNDS = 5       # locked prompt hooks of the test
BOOT = 0.5       # seconds that the test gives the start-up of a hook before it takes the lock
LIMIT = 0.150    # seconds: the fastest locked hook, from the stdin write to the exit, is under this


def content_hash(fields, hold=0, rev=1):
    """fields is (kind, text, why, priority, status)."""
    raw = "%s|%s|%s|%s|%s|%d|%d" % (*fields, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def stamp(second):
    """A time of the fixed day: 10:00:00 plus `second` seconds."""
    return "2026-12-02T10:%02d:%02d" % (second // 60, second % 60)


def read_lock(path):
    """Lock a store file so that no other connection can read it. Returns the connection that holds the lock."""
    con = sqlite3.connect(path, timeout=10, isolation_level=None)
    if con.execute("PRAGMA journal_mode").fetchone()[0].lower() == "wal":
        con.execute("PRAGMA locking_mode=EXCLUSIVE")
        con.execute("BEGIN IMMEDIATE")
        con.execute("CREATE TABLE IF NOT EXISTS f10_lock (x)")
    else:
        con.execute("BEGIN EXCLUSIVE")
    probe = sqlite3.connect(path, timeout=0)
    try:
        probe.execute("SELECT count(*) FROM entries").fetchall()
    except sqlite3.OperationalError:
        return con
    finally:
        probe.close()
    con.close()
    raise AssertionError("the lock does not stop a read")


def read_unlock(con):
    con.execute("ROLLBACK")
    con.close()


class F10Step1Example(PaCase):
    def live(self):
        """The test writes config.json with mode live before the first pa run (S2 ruling T1)."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

    def fixture(self):
        """A live chat of the project LH whose session got its start block at 10:01:00."""
        self.live()
        self.root = self.git_root("lossless-handoff")
        self.db = self.seed_project(self.root, "LH", 2)
        self.path = self.transcript(SID, [self.typed_record(SID, self.root, "hello there", "p0", "u0")])
        stdin = json.dumps({"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=self.root, stdin=stdin, now=stamp(60) + "Z",
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        self.assertIn("[Plot Armor]", json.loads(out)["hookSpecificOutput"]["additionalContext"])

    def entry(self, num, text, changed):
        """An important rule that another chat saved at the time `changed`. Returns its line of the block."""
        why = "reason %d" % num
        self.seed_entry(self.db, "LH-D%d" % num, 2, num, text, kind="rule", priority="important", why=why,
                        created_at=changed, changed_at=changed, changed_chain="other-chain",
                        content_hash=content_hash(("rule", text, why, "important", "active")))
        return "- LH-D%d [rule, important] %s | why: %s" % (num, text, why)

    def stdin_of(self, n):
        """The typed record of prompt n and the stdin of its hook."""
        text = "go on %d" % n
        self.transcript(SID, [self.typed_record(SID, self.root, text, "q%d" % n, "uq%d" % n)])
        return json.dumps({"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                           "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": "q%d" % n})

    def locked_prompt(self, n, second):
        """One prompt hook whose project file is read-locked after its start-up.

        Returns (exit code, stdout, seconds from the stdin write to the exit).
        """
        proc = subprocess.Popen([self.bin, "hook", "prompt"], cwd=self.root,
                                env=self.env(stamp(second) + "Z", CLAUDE_CODE_ENTRYPOINT="cli"),
                                stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        data = self.stdin_of(n).encode("utf-8")
        time.sleep(BOOT)  # the start-up of the hook ends; the hook now waits for its stdin
        lock = read_lock(self.db)
        try:
            began = time.perf_counter()
            out, _ = proc.communicate(data, timeout=30)
            took = time.perf_counter() - began
        finally:
            read_unlock(lock)
        return proc.returncode, out.decode("utf-8"), took

    def check_skip_log(self, new):
        """G1-B: the skip is logged once per hook, and it is not an error."""
        hooks = [e for e in new if e.get("ev") == "hook" and e.get("event") == "prompt"]
        self.assertEqual([e.get("result") for e in hooks], ["empty"] * ROUNDS)
        self.assertEqual([e for e in new if e.get("ev") == "error"], [])
        skipped = [e for e in new if e.get("ev") == "prompt_skipped"]
        self.assertEqual(len(skipped), ROUNDS)
        for e in skipped:
            self.assertEqual((e.get("why"), e.get("sid"), e.get("chain"), e.get("cycle"), e.get("items")),
                             ("read_busy", SID, SID, 1, []))

    def check_no_receipt(self, common):
        """G1-B: no receipt and no delivery row; the owner inputs are stored."""
        self.assertEqual(self.rows(common, "SELECT id FROM receipts WHERE hook = 'prompt'"), [])
        self.assertEqual(self.rows(common, "SELECT item FROM deliveries WHERE hook = 'prompt'"), [])
        stored = self.rows(common, "SELECT source_id FROM owner_inputs WHERE source_id LIKE 'prompt:q%' "
                                   "ORDER BY source_id")
        self.assertEqual([r["source_id"] for r in stored], ["prompt:q%d" % n for n in range(ROUNDS)])

    def check_next_prompt(self, common, line):
        """G1-C: with the file free again, the next prompt delivers the entry."""
        code, out, _ = self.pa("hook", "prompt", cwd=self.root, stdin=self.stdin_of(9), now=stamp(300) + "Z",
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        block = json.loads(out)["hookSpecificOutput"]["additionalContext"]
        marker = block.split("\n")[0][len(HEAD):]
        self.assertEqual(block, HEAD + marker + "\n\n" + line)
        receipts = self.rows(common, "SELECT marker, items FROM receipts WHERE hook = 'prompt'")
        self.assertEqual([(r["marker"], [i[0] for i in json.loads(r["items"])]) for r in receipts],
                         [(marker, ["LH-D1"])])
        self.assertEqual(len([e for e in self.events() if e.get("ev") == "prompt_skipped"]), ROUNDS)

    def test_f10_1_a_locked_read_waits_40_ms_and_skips_the_prompt(self):
        self.fixture()
        line = self.entry(1, "rotate the access logs weekly", stamp(120) + ".000Z")
        before = len(self.events())
        times = []
        for n in range(ROUNDS):
            code, out, took = self.locked_prompt(n, 180 + 10 * n)
            self.assertEqual((code, out), (0, ""), "a locked read prints nothing and exits 0")
            times.append(took)
        self.check_skip_log(self.events()[before:])
        common = self.common_db()
        self.check_no_receipt(common)
        # G1-A: the wait is 40 ms. A wait of 200 ms gives at least 0.2 s in every round.
        self.assertLess(min(times), LIMIT, "the fastest locked hook took %.3f s" % min(times))
        self.check_next_prompt(common, line)


if __name__ == "__main__":
    unittest.main()
```

## 3.3 `test_f10_2_example.py`

```python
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
```

## 3.4 `test_f10_3_example.py`

```python
"""Example test of step 3 of f10-delivery-gaps (contract clauses G3-A to G3-D; rulings F10-4, F10-5).

Note F1504: an entry that another chat saves while the start hook of this chat runs was in no block.
- The per-message rule takes an entry whose `changed_at` is after the start receipt time minus 1 s
  (tests a and b; these use the fixed clock of PA_NOW).
- An item that the start block delivered is not printed again (test a).
- `pa save` reads the clock for `changed_at` after it holds the write lock (test c; real clock, no PA_NOW).
"""
import datetime
import hashlib
import json
import os
import sqlite3
import subprocess
import time
import unittest

from pa_harness import PaCase

SID = "sess-f10-0003"
OTHER = "sess-f10-other"
HEAD = "[Plot Armor] changes from other chats · "
SAID = "always rotate nginx access logs weekly"
TEXT = "rotate nginx access logs weekly"
START = "2026-12-02T10:05:01Z"          # PA_NOW of the start hook; its receipt time is 10:05:01.000
INSIDE = "2026-12-02T10:05:00.500Z"     # 0.5 s before the start receipt time: inside the margin
EDGE = "2026-12-02T10:05:00.000Z"       # exactly 1 s before: not inside
LAST = "2026-12-02T10:05:00.001Z"       # the oldest time that is inside


def content_hash(fields, hold=0, rev=1):
    """fields is (kind, text, why, priority, status)."""
    raw = "%s|%s|%s|%s|%s|%d|%d" % (*fields, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def clock():
    """The real UTC time in the format of the store, cut to the millisecond."""
    t = datetime.datetime.now(datetime.timezone.utc)
    return t.strftime("%Y-%m-%dT%H:%M:%S.") + "%03dZ" % (t.microsecond // 1000)


class F10Step3Example(PaCase):
    def live(self):
        """The test writes config.json with mode live before the first pa run (S2 ruling T1)."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)

    def entry(self, db, num, text, changed):
        """An important rule that another chat saved at the time `changed`. Returns its line of the block."""
        why = "reason %d" % num
        self.seed_entry(db, "LH-D%d" % num, 2, num, text, kind="rule", priority="important", why=why,
                        created_at=changed, changed_at=changed, changed_chain="other-chain",
                        content_hash=content_hash(("rule", text, why, "important", "active")))
        return "- LH-D%d [rule, important] %s | why: %s" % (num, text, why)

    def start(self, root, now):
        """The start hook of the chat. Returns its block and the transcript path."""
        path = self.transcript(SID, [self.typed_record(SID, root, "hello there", "p0", "u0")])
        stdin = json.dumps({"session_id": SID, "transcript_path": path, "cwd": root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=root, stdin=stdin, now=now,
                               CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)
        return json.loads(out)["hookSpecificOutput"]["additionalContext"], path

    def prompt(self, root, path, n, now):
        """One prompt hook of the chat. Returns its block, "" when it prints nothing."""
        text = "go on %d" % n
        self.transcript(SID, [self.typed_record(SID, root, text, "q%d" % n, "uq%d" % n)])
        code, out, _ = self.hook_prompt(SID, root, path, text, "q%d" % n, now=now)
        self.assertEqual(code, 0)
        return json.loads(out)["hookSpecificOutput"]["additionalContext"] if out else ""

    def test_f10_3_a_margin_of_one_second(self):
        self.live()
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)
        root = self.git_root("lossless-handoff")
        db = self.seed_project(root, "LH", 2)
        # In the file before the start hook reads it: the start block delivers it.
        self.entry(db, 1, "keep the changelog current", INSIDE)
        block, path = self.start(root, START)
        self.assertIn("LH-D1", block)
        ts = self.rows(self.common_db(), "SELECT ts FROM receipts WHERE hook = 'start'")
        self.assertEqual(ts, [{"ts": "2026-12-02T10:05:01.000Z"}])
        # Committed after the start hook read the file, with change times before the start receipt time.
        inside = self.entry(db, 2, "rotate the access logs weekly", INSIDE)
        last = self.entry(db, 3, "pin the base image digest", LAST)
        self.entry(db, 4, "review the alert rules monthly", EDGE)

        # G3-A: the two entries inside the margin show, oldest first. The entry at the edge does not.
        # G3-B: the entry that the start block delivered is not printed again.
        first = self.prompt(root, path, 1, "2026-12-02T10:06:00Z")
        marker = first.split("\n")[0][len(HEAD):]
        self.assertEqual(first, HEAD + marker + "\n\n" + last + "\n" + inside)
        # G3-B: once in the cycle.
        self.assertEqual(self.prompt(root, path, 2, "2026-12-02T10:07:00Z"), "")
        rows = self.rows(self.common_db(), "SELECT item, hook FROM deliveries WHERE chain = ? ORDER BY item", (SID,))
        self.assertEqual([(r["item"], r["hook"]) for r in rows],
                         [("LH-D1", "start"), ("LH-D2", "prompt"), ("LH-D3", "prompt")])

    def test_f10_3_b_save_that_races_the_start_block(self):
        self.live()
        root = self.git_root("lossless-handoff")
        # The other chat: its owner input, and a first save so that the project file exists.
        other = self.transcript(OTHER, [self.typed_record(OTHER, root, SAID)])
        self.assertEqual(self.hook_prompt(OTHER, root, other, SAID)[0], 0)
        code, _ = self.pa_json("save", "--kind", "rule", "--text", "keep the changelog current", "--why", "w",
                               "--quote", SAID, "--priority", "important", cwd=root,
                               now="2026-12-02T10:01:00Z", CLAUDE_CODE_SESSION_ID=OTHER)
        self.assertEqual(code, 0)
        db = self.project_db(root)
        # The project file is write-locked. The save of the other chat starts 0.5 s before the start hook and waits.
        blocker = sqlite3.connect(db, isolation_level=None, timeout=5)
        blocker.execute("BEGIN IMMEDIATE")
        proc = subprocess.Popen([self.bin, "save", "--kind", "rule", "--text", TEXT, "--why", "tidy",
                                 "--quote", SAID, "--priority", "important"], cwd=root,
                                env=self.env(INSIDE, CLAUDE_CODE_SESSION_ID=OTHER),
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        try:
            time.sleep(1.0)
            self.assertIsNone(proc.poll(), "the save did not wait for the lock")
            block, path = self.start(root, START)
            self.assertNotIn(TEXT, block)
        finally:
            blocker.execute("ROLLBACK")
            blocker.close()
        out, _ = proc.communicate(timeout=30)
        saved = json.loads(out)
        self.assertEqual((proc.returncode, saved["status"], saved["hold"]), (0, "proposed", 0))
        row = self.rows(db, "SELECT changed_at, changed_chain FROM entries WHERE id = ?", (saved["id"],))
        self.assertEqual(row, [{"changed_at": INSIDE, "changed_chain": OTHER}])

        # G3-C: the entry shows in a per-message block of the cycle, once.
        line = "- %s [rule, important] %s (proposed)" % (saved["id"], TEXT)
        blocks = [self.prompt(root, path, n, "2026-12-02T10:%02d:00Z" % (5 + n)) for n in (1, 2)]
        self.assertNotEqual(blocks[0], "", "the entry of the other chat is in no block of the cycle")
        marker = blocks[0].split("\n")[0][len(HEAD):]
        self.assertEqual(blocks, [HEAD + marker + "\n\n" + line, ""])

    def test_f10_3_c_save_stamps_after_the_lock(self):
        """Real clock: no run of this test has PA_NOW."""
        self.live()
        root = self.git_root("lossless-handoff")
        env = self.env(CLAUDE_CODE_SESSION_ID=OTHER, CLAUDE_CODE_ENTRYPOINT="cli")
        del env["PA_NOW"]

        def run(*args, stdin=""):
            return subprocess.run([self.bin] + list(args), input=stdin, capture_output=True, text=True,
                                  cwd=root, env=env, timeout=30)

        # The typed record has the real time: the hook row and its record match inside 5 s (LLD 4.3).
        other = self.transcript(OTHER, [self.typed_record(OTHER, root, SAID, ts=clock())])
        hook = json.dumps({"session_id": OTHER, "transcript_path": other, "cwd": root,
                           "hook_event_name": "UserPromptSubmit", "prompt": SAID, "prompt_id": "p1"})
        self.assertEqual(run("hook", "prompt", stdin=hook).returncode, 0)
        first = run("save", "--kind", "rule", "--text", "keep the changelog current", "--why", "w",
                    "--quote", SAID, "--priority", "important")
        self.assertEqual(first.returncode, 0, first.stdout + first.stderr)
        db = self.project_db(root)
        blocker = sqlite3.connect(db, isolation_level=None, timeout=5)
        blocker.execute("BEGIN IMMEDIATE")
        proc = subprocess.Popen([self.bin, "save", "--kind", "rule", "--text", TEXT, "--why", "tidy",
                                 "--quote", SAID, "--priority", "important"], cwd=root, env=env,
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        try:
            time.sleep(1.5)
            self.assertIsNone(proc.poll(), "the save did not wait for the lock")
            # The clock of the test at the moment before the lock ends, cut to the millisecond.
            freed = clock()
        finally:
            blocker.execute("ROLLBACK")
            blocker.close()
        out, _ = proc.communicate(timeout=30)
        self.assertEqual(proc.returncode, 0)
        saved = json.loads(out)
        row = self.rows(db, "SELECT changed_at FROM entries WHERE id = ?", (saved["id"],))[0]
        # G3-D: the save got the lock after `freed`, so a clock read after the lock is not before it.
        self.assertGreaterEqual(row["changed_at"], freed)


if __name__ == "__main__":
    unittest.main()
```


# Part 4. Fixture rules added after step 3 attempts 1 and 2 (contract v2)

Step 3 attempts 1 and 2 failed only `test_g3_c_e_save_that_races_the_start_block`, the same way both times. A diagnosis of the build ran G3-C in 30 or more fixture variants that follow section 3; all passed. Three variants failed on every build, the binary before this work too, because section 3 left them open. These rules close them. They apply to every hidden test of step 3, and they add to section 3; they change no clause and no ruling.

- **R4-1. Owner input time under `PA_NOW`.** The `timestamp` of the typed record of the owner sentence (the `--quote` of a `pa save`) is the `PA_NOW` of its `pa hook prompt`, or at most 5 s before it, in the format `YYYY-MM-DDTHH:MM:SS.mmmZ` (LLD 4.3: the hook row and the record match inside 5 s). A save whose quote record is further away is refused with `quote_not_found`, which is not the behaviour under test.
- **R4-2. Receipts of the other chat.** The `pa hook prompt` of the other chat writes rows of its own chain: a deferred start block gives a `receipts` row with `hook` = `start` for the other chat. Every check on `receipts`, `deliveries` and log lines filters on the `sid` or the chain of the chat under test. "The start receipt" of the chat is the row with `hook` = `start` and `chain` = the sid of the chat.
- **R4-3. The first save.** The first save, the one that makes the project file, has the text `keep the changelog current`, why `w`, priority `important`, and the `PA_NOW` `2026-12-02T10:01:00Z` or earlier, well before S - 1 s. Its text must not be a duplicate of the raced text (4.7 V5).
