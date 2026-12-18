# Contract: the spool reader counts only receipts that the replay accepts (`pa` binary, queue item f19)

This contract is for two roles that cannot see the work of the other role: the test author and the builder. It has three parts. Part 1 fixes the scope, the rulings, the test harness and the clauses of this work. Part 2 is an extract of the approved low-level design (LLD) of Plot Armor, word for word, and the rules of the S2 and S3 contracts that say what a spooled receipt is (T13), what the spool replay accepts (N5) and what it does with a bad file (N6). Part 3 is the text of the helper module of the visible example tests and of the visible example test of this work. The test author may copy them.

If Part 1 and Part 2 disagree, Part 1 wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line.

# Part 1. This work

## 1. Product and scope

`pa` is the binary of stage S4 (`CGO_ENABLED=0 go build ./cmd/pa`), with the fixes f9 and f10. The commands that these tests use are `pa list`, `pa hook session-start` and `pa hook prompt`. All behaviour stays as the earlier contracts and Part 2 say, except the one change below (design decision D1, direction B).

**Terms.**

- The **spool** is the folder `PA_HOME/spool`. A **spool file** is a file `spool/<name>.json` (2.1). `spool/bad/` holds the files that a replay refused (N6).
- The **replay** is the step that each hook and each other `pa` process runs first: with the write lock of the common file it writes the records of the spool files into the common file, oldest name first, each file in one transaction (2.1). It **accepts** a file when every record of the file passes N5. It **refuses** a file with one record that does not pass: it writes no row of that file and moves the file to `spool/bad/` (N6).
- The **reader** is the part of `pa hook prompt` and `pa hook session-start` that reads the receipts of its own chain from the spool files (2.1: "A prompt hook reads the spooled receipts of its own chain before it picks items"). A receipt that the reader gives to the hook **counts**.
- A spool file stays in the spool only while a process cannot get the write lock of the common file. So the reader sees spool files only in that window.

**The change.** Before this work the reader checked only the shape of a spool file (N5 rules 1 and 2). It counted every receipt of its chain in such a file, also when the replay would refuse the file. After this work the reader counts the receipts of a file only when the replay would accept the file (ruling F19-1).

**The fault, measured on the binary before this work** (commit 5391117; common file write-locked; one planted spool file; one new important entry `LH-D2` of another chat):

| Planted file | The replay | The prompt hook before this work |
|---|---|---|
| A prompt receipt whose delivery row of `LH-D2` names another chain, another receipt id or another hook, or has cycle 1 under a receipt of cycle 2 | refuses, `receipt_chain` | prints 0 bytes: `LH-D2` is hidden |
| A receipt of an unknown chain, then a valid prompt receipt with a delivery row of `LH-D2` | refuses, `receipt_chain` | prints 0 bytes |
| A start receipt with cycle 3 (stored cycle 1) and a time of 10:30:00 | refuses, `receipt_cycle` | prints 0 bytes: the start time moved past the entry |
| A valid prompt receipt with a delivery row of `LH-D2`, and a `key_moment` record with a `detail` of 301 bytes | refuses, `bad_record` | prints 0 bytes |
| A valid prompt receipt with a delivery row of `LH-D2`, and a `session` record that puts a new session into the chain of the chat | refuses, `bad_record` | prints 0 bytes |
| A start receipt with cycle 5, read by `pa hook session-start` | refuses, `receipt_cycle` | spools its own start receipt with cycle 6, which the replay then refuses too |
| A start receipt (cycle 1) and a `key_moment` of 301 bytes, for a session with no start receipt in the store | refuses, `bad_record` | prints a per-message block; the session never gets its start block |

In each row the hook must act as if the file were not there.

**The second change (ruling F19-8).** A receipt that a hook writes for a block with no item had `"deliveries": null` in its spool record, and the replay refuses that file with `bad_record`. Measured on that binary: a `pa hook session-start` under the lock whose block has no item spools such a receipt; after the lock the file goes to `spool/bad/`, the start receipt is lost, and a session whose only start receipt it was gets its start block a second time. After this work that receipt has `"deliveries": []` and the replay accepts its file.

In a trial of the clauses of section 4 with 28 tests, 19 tests failed on that binary (every case of K1-A, K1-B, K1-C and K1-G, and K1-D.7). All 28 passed on a prototype of this contract, and every released test passed on it too.

Not in this work, and never tested: every item of section 5; f29 (two busy hooks that both spool); a change of what the replay accepts (N5) or of what it does with a bad file (N6). F19-8 changes what a hook writes, not what the replay accepts.

## 2. Rulings (they add to Part 2)

**F19-1. The reader counts a receipt only when the replay would accept its file (LLD 2.1, I11; N5, N6).** For each spool file the reader makes the verdict that the replay would make at that moment (F19-2). When the verdict is "refuse", the reader gives no receipt of that file to the hook, also when the receipt itself is valid and another record of the file is the refused one. When the verdict is "accept", every receipt of the file whose `chain` is the chain of the hook counts, as before this work. The verdict uses the N5 rules of the replay and no second set of rules.

What a counted receipt does, and so what a receipt that does not count must not do:

1. **Items shown** (5.4, I11): a delivery row of a counted receipt with the cycle of the chain marks its (`item`, `content_hash`) as delivered in the cycle. The prompt hook does not print that item again in the cycle. An item named only by a receipt that does not count is not delivered: the prompt hook prints it by the 5.4 rules.
2. **Items known** (5.4 item 3, notices): a delivery row of a counted receipt with form `full` or `line` makes its item known to the chain.
3. **Cycle and start time**: a counted start receipt (`hook` = `start`) with a cycle above the stored cycle of the chain gives the hook that cycle and its `ts` as the start time of the cycle; with the stored cycle and no stored start receipt of that cycle it gives its `ts`. With no such counted receipt, the cycle and the start time come from the store (`chains.cycle`, and `receipts.ts` of the start receipt of that cycle).
4. **Started** (5.2): a counted start receipt with the `sid` of the event means that the session got its start block. A session with no start receipt in the store and no counted one gets the deferred start block at its next `pa hook prompt` (5.2).
5. **The cycle of a new receipt**: a hook that writes or spools a receipt gives it the cycle of item 3 (a start receipt: that cycle + 1).

**F19-2. The verdict of the reader is the verdict of the replay (LLD 2.1; N5 rule 6: "a `session` record earlier in the same file can create it").** The replay takes the spool files oldest name first (byte order of the file names) and the records of a file in file order, and it holds each record against the store as the files and records before it have left it. The reader gives each file the verdict that this replay would give if it ran at that moment with the write lock. So the reader holds each record against the store as it would be after the files before it that the replay would accept, and after the records before it in its own file. Three effects follow, and a test can see each one:

1. **A chain that a session record makes.** A `session` record of a sid with no `sessions` row, with `chain` = `sid`, makes the `chains` row of that name with cycle 0 (N5 rule 4, K3). A receipt of that chain later in the same file, or in a later file, is valid with cycle 1. The reader counts such a file. **This is the ruling for a session record of an unknown session with its own chain, followed by a receipt of that chain in the same file: the replay accepts the file, so the reader counts its receipts.**
2. **A cycle that a receipt raises.** A receipt that the replay would accept sets the cycle of its chain to its own cycle when that is higher (2.1). A later receipt of that chain, in the same file or in a later file, is held against the raised cycle. Example: with a stored cycle of 1, a file with a start receipt of cycle 2 and a later file with a start receipt of cycle 3 are both accepted, and the reader counts both. Hooks write such files: three `pa hook session-start` runs under one lock spool the cycles 2, 3 and 4.
3. **A refused file leaves nothing.** A file that the replay would refuse changes the verdict of no other file. Example: with a stored cycle of 1, a file with a start receipt of cycle 2 and a `key_moment` of 301 bytes is refused, so a later file with a start receipt of cycle 3 is refused too (3 is more than 1 + 1), and the reader counts neither.

The reader does not make these rows: it writes nothing (F19-3). How it holds them without a write is the choice of the builder.

**F19-3. The reader writes nothing (design: "the reader moves and deletes nothing"; N6).** The reader changes no row of a store file. It does not move, change, delete or chmod a spool file, and it makes no `spool/bad/` folder. It logs no `spool_bad` line: only the process that moves a file logs it (N6). A file that the reader does not count stays in `spool/` with the same name, bytes and mode. The next process that replays with the write lock moves it to `spool/bad/` and logs it, as before this work (N6): this work changes nothing in the replay.

**F19-4. A locked common file in these tests.** A write lock of the common file stops the replay and every write of the hook, and no read (WAL). Under it a `pa hook prompt` and a `pa hook session-start` of a known session still run their reads, print their block and send their own rows and their receipt to one new spool file (2.1; S2 ruling T13). This is as before this work. That spool file is valid, so its receipt counts for the next hook under the same lock.

**F19-5. A read of the common file that fails.** The reader reads the common file to make its verdicts. If that read stays locked past the wait of the hook, or fails, the reader gives an error to its caller and counts nothing by guess. The prompt hook then acts by ruling F10-1 of the f10 contract (0 bytes, exit 0, one `prompt_skipped` line with `why` `read_busy`). No test covers this (section 5).

**F19-6. Time (LLD 1.2: the p95 budget of `hook prompt` is 50 ms; design: "Change the decision if the check of a whole file takes more than 10 ms per file").** The verdicts of 5 spool files add at most 0.050 s to the time of one locked prompt hook. The measure is clause K1-F. The released S2 test `test_d7_f_time_budgets` keeps the budget of a prompt hook with an empty spool.

**F19-7. A refusal that only the write finds is outside this work.** The replay also refuses a file when the write of a record breaks a CHECK or a key of the store (it reports `bad_record`): a `key_moment` with a `type` outside `commit`, `pr`, `build_fail`, `guard` (N5 rule 7); a receipt or delivery with a `hook` outside `start`, `prompt`; a delivery with a `form` outside `full`, `line`, `notice`, `question`. This contract does not rule whether the reader counts a receipt of such a file. No test plants one: every planted `key_moment` has `type` `commit`, every receipt and delivery has `hook` `start` or `prompt`, and every delivery has `form` `full`.

**F19-8. A hook-written receipt for a block with no item (LLD 2.1; T13; N5 rule 6: "`deliveries` is an array").** A hook that writes a receipt for a block with no item (a start block of a project with no entry to show; a per-message block that holds only the handoff reminder) gives the receipt record of its spool file the key `deliveries` with an empty JSON array (`[]`), not `null`. The replay accepts that file: the `receipts` row is written with no `deliveries` row, and `chains.cycle` rises to the cycle of the receipt. So the reader counts that receipt while it waits in the spool (F19-1): a spooled start receipt with no item sets `started`, the cycle and the start time. The N5 rules of the replay do not change: a planted receipt with `"deliveries": null` is still refused, and no test plants one.

## 3. Test harness rules

- Language: Python 3 standard library only. No pip package, no network.
- The binary under test is the file that env `PA_BIN` names. Its file name is `pa`. No test builds it. A missing `PA_BIN` is a failed test.
- Hidden files live flat in the hidden folder: `run_f19.py`, one optional helper module `f19_helper.py`, and test files named `test_k1_<topic>.py`. A hidden file imports only the Python 3 standard library and `f19_helper`. It reads no file of the repo.
- `run_f19.py <n>` (the gate calls `run_f19.py 1`) loads the files `test_k<n>_*.py` from its own folder, runs every test, and prints one line per test: `PASS: <test name>` or `FAIL: <test name>`. An error or a skip counts as FAIL. A test name holds only letters, digits and `_` and starts with `test_k1`. It exits 0 when at least one test ran and all tests passed; else 1. It prints no assertion text.
- Each test makes a new temp folder T with `tempfile.mkdtemp()`, uses `os.path.realpath(T)` for every path, and removes T at the end. Folders: `T/pa` (`PA_HOME`), `T/claude` (`PA_CLAUDE_HOME`), `T/home` (`HOME`), `T/work` (cwd of runs that are not hooks).
- Each `pa` run gets a full, explicit environment: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>`, `PA_NO_SPAWN=1`, `PA_NO_LAUNCHD=1`, `PA_EMBED_URL=http://127.0.0.1:9`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1` and the caller's `PATH`. Each hook run also has `CLAUDE_CODE_ENTRYPOINT=cli`. No test reads or writes the real `~/.claude`, `~/.local`, `~/Library` or the repo. No test runs `launchctl`. Each run has a timeout of 30 s.
- A test stops a process only by the process object that it started (`proc.kill()`); never by a name pattern. No test of this contract needs a sleep.
- **Times.** A store time has the form `YYYY-MM-DDTHH:MM:SS.mmmZ` (K6). The tests use the fixed day 2026-12-02 and give each hook its own `PA_NOW`, later than the one before.
- **Live mode.** Before the first `pa` run the test makes `T/pa` (mode 0700) and writes `T/pa/config.json` with the bytes `{"mode":"live"}` (mode 0600). Then `pa list --project ALL` makes `stores/common.db`.
- **Project and entries.** A project root is a folder under T made with `git init`. The helper of Part 3 registers it (`seed_project`: prefix `LH`, project id 2) and writes `entries` rows (`seed_entry`). A test plants rows only when no `pa` process runs, with the Python `sqlite3` module, and commits and closes before the next run. A planted row goes into the project file, which is never locked in these tests. The hook does not compute `content_hash`: it uses the stored column. A test writes a 64-char lower-case hex value.
- **The chat.** One session id (`SID`), one transcript file `T/claude/projects/<slug>/<sid>.jsonl` with typed records (J.1), one active important entry `LH-D1` with a `changed_at` of 09:00:00 that is in the project file before the start hook, and one `pa hook session-start` (source `startup`, J.2, `PA_NOW` 10:01:00) that prints the start block. The session is then its own chain (`chain` = `sid`) with `chains.cycle` 1, and the store has its start receipt with `ts` 10:01:00.000 and one delivery row of `LH-D1`.
- **A start block with an item, and one with no item.** Outside K1-G, every start block of a test holds an item: the fixture has `LH-D1`, and each `pa hook session-start` prints a block that holds it. So no test of K1-A to K1-F depends on F19-8. In K1-G cases 1 and 2 the project has no entry before the start hooks, so each start block has no item (it is still printed: it starts with `[Plot Armor]`). A planted receipt always has `deliveries` as a JSON array, which can be empty.
- **A new entry of another chat (planted).** An `entries` row with `changed_chain` ≠ the chain of the chat, `status` `active`, kind `rule`, `priority` `important`, `created_at` = `changed_at`, later than the start time of the cycle. Its line in the block is `- {id} [rule, important] {text} | why: {why}` (5.4). Text and why are plain ASCII words. An id is `LH-D<num>`.
- **A block.** stdout is one JSON object `{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":"<block>"}}`. A per-message block is the header `[Plot Armor] changes from other chats · {marker}`, one empty line, and the change lines joined by `\n`. The marker is `PA-R` and 8 hex chars. A deferred start block (5.2) also has `hookEventName` `UserPromptSubmit`, and its first line does not start with `[Plot Armor] changes from other chats`.
- **The write lock of the common file.** `con = sqlite3.connect(T/pa/stores/common.db, timeout=10, isolation_level=None)`, then `con.execute("BEGIN IMMEDIATE")`. The test holds `con` open over the hook runs and ends the lock with `con.execute("ROLLBACK")` and `con.close()`. Every `pa` process still starts and reads under this lock. The test takes the lock when no `pa` process runs. The test writes no row through `con`.
- **A planted spool file.** The test writes `T/pa/spool/<name>.json` (it makes the folder with mode 0700 when it is missing), mode 0600, when no `pa` process runs. `<name>` is a 26-char ULID: the tests use `01` and 24 decimal digits (for example `01000000000000000000000007`), a new number for each file, rising in the order of planting. Such a name sorts before every name that a hook of the fixed day writes, so the planted files are the oldest. The content is one JSON array of records `{"type": …, "payload": {…}}` (2.1, N5). The test builds each payload from the DDL of 2.3 and N5:
  - **A valid receipt.** `id` (a new 26-char ULID of the same form), `ts`, `hook` (`prompt` or `start`), `sid`, `chain`, `cycle`, `project_id` 2, `bytes` (any number), `items` (a JSON text: an array of `[item, "full", "active", "important", 2]`), `scope` `"[2]"`, `md` `"[]"`, `sha256` (64 hex chars), `marker` (`PA-R` and 8 hex chars), `deliveries` (an array). A start receipt also has `source` `"resume"` and `step` 0. Each delivery row has `chain`, `cycle`, `item`, `content_hash`, `form` `"full"`, `hook`, `receipt`, `ts`, and for a valid receipt its `chain`, `cycle` and `hook` are those of the receipt and its `receipt` is the `id` of the receipt (N5 rule 6). To hide an entry, the delivery row has the `item` and the stored `content_hash` of the entry.
  - **A valid `key_moment`.** `sid` (the chat), `tool_use_id` (a new string), `ts`, `type` `"commit"`, `detail` of at most 300 bytes. With a `detail` of 301 bytes the record is refused (N5 rule 7).
  - **A `session` record.** `sid`, `chain`, `transcript` (the path of the transcript of the chat), `cwd` (the project root, absolute), `started_at`. For a sid with no `sessions` row it is valid only with `chain` = `sid` and no `pred_sid` (N5 rule 4): then it makes the chain. With the chain of the chat as `chain` it is refused.
- **The spool file of a hook.** A hook that runs under the lock writes one new spool file. The test finds it as a file of `spool/` whose name it did not plant. Its receipt record, when the hook printed a block, has the `hook`, the `cycle` and the `items` of that block. A locked prompt hook that prints 0 bytes writes a spool file with no receipt record.
- **After the lock.** With the lock free, the next hook of the chat replays first (a hook replays at most 5 accepted files in one run; a refused file does not count for the 5). The tests keep at most 5 spool files in total at that moment, or run `pa hook prompt` again until `spool/` holds no `.json` file. Then: each accepted file is deleted and its rows are in the store; each refused file is `spool/bad/<same name>` with one `spool_bad` log line (`file`, `why`).
- **A session with no start receipt (K1-C only).** The test writes `config.json` with the bytes `{"mode":"capture"}`, runs `pa list --project ALL`, makes the project and `LH-D1`, and runs `pa hook session-start`: it prints 0 bytes and stores the session (`interactive` 1, own chain, `chains.cycle` 0) with no receipt. Then the test writes `config.json` again with `{"mode":"live"}` (mode 0600). The next `pa hook prompt` of that session prints the deferred start block (5.2), unless a start receipt of that sid counts.
- Log checks read `T/pa/logs/events.jsonl` line by line as JSON and look only at `ev` and the fields that a clause names.
- **Time of a hook (K1-F only).** The wall time of one `pa hook prompt` run, from the start of the process to its exit (`time.perf_counter()` around `subprocess.run`). No other test measures time.
- Run-time budget: the gate stops after 900 s, and the released tests of the gate took 102 s (measured once). `run_f19.py 1` must end inside 120 s; plan for 40 s (the trial of 28 tests took 15 s without K1-F; one attempt of K1-F takes about 6 s). One locked hook takes about 0.13 s.
- **Fail before.** At least one test of each of K1-A, K1-B, K1-C, K1-E and K1-G must fail on the binary before this work. The visible example does: 3 of its 4 tests failed on that binary, and all 4 passed on a prototype of this contract.

## 4. Steps and clauses

### Step 1: the spool reader uses the check of the replay

Fixture of every clause, unless it says another: the chat (cycle 1, start time 10:01:00), one new important entry `LH-D2` of another chat with `changed_at` 10:02:00, then the write lock, then the planted spool files, then the hooks. "The hook prints `LH-D2`" means: it exits 0 and prints a per-message block whose change lines are exactly the line of `LH-D2`, and the spool file that it wrote has one receipt record with `hook` `prompt`, `cycle` 1 and `items` with exactly `LH-D2`.

**K1-A. A receipt that the replay refuses hides no item (F19-1 item 1; N5 rule 6).** One planted file per case. In each case the first prompt hook prints `LH-D2`.

1. A prompt receipt of the chat (cycle 1) with one delivery row of `LH-D2` whose `chain` is another chain name.
2. The same, and the `receipt` of the delivery row is another ULID than the `id` of the receipt.
3. The same, and the `hook` of the delivery row is `start` under a receipt with `hook` `prompt`.
4. A prompt receipt of the chat with `cycle` 2 and one delivery row of `LH-D2` with `cycle` 1.
5. Two receipts: a start receipt of a chain with no `chains` row (`chain` and `sid` = a new name, cycle 1, no delivery row), and a valid prompt receipt of the chat with one delivery row of `LH-D2`. The order of the two records does not matter: both orders are cases.

On the binary before this work the hook prints 0 bytes in each case.

**K1-B. A receipt that the replay refuses moves no cycle, no start time and no `started` (F19-1 items 3 to 5).**

1. A start receipt of the chat with `cycle` 3 and `ts` 10:30:00, no delivery row. The prompt hook (10:03:00) prints `LH-D2`. (Before this work: 0 bytes, because the start time moved to 10:30:00.)
2. A start receipt of the chat with `cycle` 2, `ts` 10:30:00 and one delivery row whose `receipt` is another ULID. The prompt hook prints `LH-D2`.
3. A start receipt of the chat with `cycle` 5. `pa hook session-start` (source `resume`) under the lock prints its start block, and the receipt record of the spool file that it wrote has `hook` `start` and `cycle` 2. (Before this work: cycle 6.)
4. The session with no start receipt (section 3). A planted file holds a start receipt with the `sid` and chain of the session, `cycle` 1, and a `key_moment` with a `detail` of 301 bytes. The prompt hook prints the deferred start block: its first line does not start with `[Plot Armor] changes from other chats`, and the receipt record of the spool file that it wrote has `hook` `start` and `cycle` 1. (Before this work: a per-message block with a prompt receipt.)

**K1-C. One refused record of another type refuses the whole file (F19-1; N5 rules 4 and 7).** Each file holds a valid prompt receipt of the chat with one delivery row of `LH-D2`, and one more record. The prompt hook prints `LH-D2`.

1. A `key_moment` with a `detail` of 301 bytes, after the receipt.
2. The same `key_moment`, before the receipt.
3. A `session` record of a sid with no `sessions` row whose `chain` is the chain of the chat.

A refused file leaves nothing (F19-2 effect 3): with two planted files, the first with a start receipt of the chat of `cycle` 2 and `ts` 10:28:00 and a `key_moment` of 301 bytes, the second with a start receipt of the chat of `cycle` 3 and `ts` 10:30:00, the prompt hook prints `LH-D2` with a receipt of cycle 1. After the lock, both files are in `spool/bad/`.

**K1-D. A valid file still counts (F19-1, F19-2, F19-4).** Cases 1 to 5 also hold on the binary before this work. They keep a builder from a reader that refuses too much.

1. One planted file: a valid prompt receipt of the chat with one delivery row of `LH-D2`, and a valid `key_moment` (`detail` of 300 bytes). The prompt hook prints 0 bytes, and its spool file has no receipt record. After the lock, the next hook prints 0 bytes, the planted file is gone from `spool/` and is not in `spool/bad/`, `deliveries` has exactly one row of `LH-D2` (`hook` `prompt`, `cycle` 1), and `key_moments` has the row.
2. A chain that the file makes (F19-2 effect 1). One planted file with three records in this order: a `session` record of a new sid X with `chain` X; a start receipt of chain X with `cycle` 1; a valid prompt receipt of the chat with one delivery row of `LH-D2`. The prompt hook prints 0 bytes. After the lock the file is replayed (not in `spool/bad/`, no `spool_bad` line), and `chains` has the row X with `cycle` 1 and `provisional` 1.
3. A spooled start receipt sets the cycle and the start time (F19-1 item 3). A second new entry `LH-D3` has `changed_at` 10:02:50. One planted file: a valid start receipt of the chat with `cycle` 2 and `ts` 10:02:30. The prompt hook (10:03:00) prints exactly the line of `LH-D3`, not `LH-D2`, and the receipt record of its spool file has `cycle` 2.
4. A spooled start receipt sets `started` (F19-1 item 4). The session with no start receipt (section 3). One planted file: a valid start receipt with the `sid` and chain of the session, `cycle` 1, `ts` 10:01:40, no delivery row. The prompt hook prints a per-message block with the line of `LH-D2` (the header starts with `[Plot Armor] changes from other chats`), and the receipt record of its spool file has `hook` `prompt` and `cycle` 1.
5. Cycles across files (F19-2 effect 2). (a) Under one lock, three `pa hook session-start` runs of the chat (source `resume`, 10:02:00, 10:02:10, 10:02:20) spool start receipts with the cycles 2, 3 and 4. Then `LH-D2` is planted with `changed_at` 10:02:30, and the prompt hook (10:03:00) prints `LH-D2` with a receipt of cycle 4. After the lock, the next hook prints 0 bytes, `spool/` and `spool/bad/` hold no file, and `chains.cycle` of the chat is 4. (b) Two planted files: a valid start receipt of the chat with `cycle` 2 and `ts` 10:01:40, then one with `cycle` 3 and `ts` 10:02:30; with `LH-D3` as in case 3, the prompt hook prints exactly the line of `LH-D3` with a receipt of cycle 3.
6. A hook's own spooled receipt counts (F19-4). After a locked prompt hook printed `LH-D2` (in any case of K1-A to K1-C), a second prompt hook under the same lock prints 0 bytes.
7. A valid file beside a refused file. Two planted files and two new entries: the first file is case K1-A.2 for `LH-D2`, the second is a valid prompt receipt with a delivery row of `LH-D3`. The prompt hook prints exactly the line of `LH-D2`.

**K1-E. The reader moves nothing; the replay moves the file as before (F19-3; N6).** In each case of K1-A, K1-B and K1-C:

1. After each locked hook, each planted file is in `spool/` with the same name, the same bytes and mode 0600; `spool/bad/` does not exist or holds no file; the log has no `spool_bad` line; `deliveries` has no row of `LH-D2`, `receipts` has no row with the `id` of a planted receipt, and `chains.cycle` of the chat is the value before the lock.
2. After the lock is free, the test runs one more `pa hook prompt` of the chat. Then `spool/` holds no `.json` file; each planted file that the replay refuses is `spool/bad/<same name>`; the log has exactly one `spool_bad` line for each of them with its `file` and its `why`: `receipt_chain` for K1-A.1 to K1-A.5 and K1-B.2, `receipt_cycle` for K1-B.1 and K1-B.3, `bad_record` for K1-B.4 and K1-C.1 to K1-C.3. `chains.cycle` of the chat is 1 in every case except K1-B.3, where it is 2 (the start receipt that the hook spooled was replayed).
3. In the cases where a locked prompt hook printed `LH-D2` (K1-A, K1-B.1, K1-B.2, K1-C), that one more prompt hook prints 0 bytes, and `deliveries` then has exactly one row of `LH-D2` (`hook` `prompt`, `cycle` 1): the item was printed once in the cycle. In K1-B.3 and K1-B.4 no test asserts on the rows of `LH-D2` or on what that prompt hook prints.

The first half of item 1 (the file stays) also holds on the binary before this work. The print of `LH-D2` under the lock does not.

**K1-F. The verdicts keep the time of the prompt hook (F19-6; LLD 1.2).** The chat and `LH-D2`, under the write lock. A **run** is one `pa hook prompt` that prints `LH-D2`; after each run the test deletes the spool file that the hook wrote, so each run does the same work. A **pair** is one run with no planted file and one run with 5 planted valid files; the test plants the 5 files before the second run and deletes them after it. Each planted file holds 3 records: a `session` record of a new sid with its own chain (another sid in each of the 5 files), a start receipt of that chain with `cycle` 1, and a `key_moment` with a `detail` of 200 bytes. One attempt is 20 pairs: `median(time with 5 files) − median(time with no file) ≤ 0.050 s`. The test passes when one of at most 5 attempts meets it (the style of the released `test_d7_f_time_budgets`). Measured: 0.005 s on the binary before this work and 0.009 s on a prototype.

**K1-G. A hook-written receipt with no item is valid (F19-8).** The fixture of cases 1 and 2 has no `LH-D1`; case 3 uses the common fixture with `LH-D1`.

1. The chat with no entry (its start block of 10:01:00 has no item; cycle 1). Under the lock, `pa hook session-start` (source `resume`, 10:02:00) prints its block, and the receipt record of the spool file that it wrote has `hook` `start`, `cycle` 2, `items` `"[]"` and `deliveries` equal to an empty JSON array. Then `LH-D2` is planted with `changed_at` 10:02:30, and the prompt hook (10:03:00) prints `LH-D2` with a receipt of cycle 2: the reader counts the start receipt. After the lock, the next prompt hook prints 0 bytes; `spool/` and `spool/bad/` hold no file; the log has no `spool_bad` line; `receipts` has exactly a start row of cycle 1, a start row of cycle 2 and a prompt row of cycle 2; `chains.cycle` of the chat is 2. (Before this work: `deliveries` is `null`, and both spool files go to `spool/bad/`.)
2. The session with no start receipt (section 3), with no entry. Under the lock, `pa hook session-start` (source `resume`) prints its block and spools a start receipt of cycle 1. Then `LH-D2` is planted, and the prompt hook prints a per-message block with the line of `LH-D2` and spools a prompt receipt of cycle 1. After the lock, the next prompt hook prints 0 bytes, `spool/bad/` holds no file, and `receipts` has exactly a start row and a prompt row, both of cycle 1. (Before this work: after the lock the next prompt hook prints the start block again.)
3. The chat of the common fixture (with `LH-D1`) and no new entry. Under the lock, a prompt hook whose prompt text is `do handoff` prints a block with the handoff reminder (5.4 item 1), and the receipt record of its spool file has `hook` `prompt` and `deliveries` equal to an empty JSON array. After the lock, the next prompt hook (another text) prints 0 bytes, `spool/bad/` holds no file, and `receipts` has exactly 1 row with `hook` `prompt`.

**K1-R. No change of behaviour elsewhere.** No new test. The gate runs every released test: `tests/pa/contract` steps 1 to 7, `notes_contract` 1 to 3, `s2_contract` 7, `f4_contract`, `f7_contract` 1, `s3_contract` 1 to 6, `f6_contract` 1 to 3, `s4_contract` 1 to 6, `f9_contract` 1 and `f10_contract` 1 to 3. They hold the spool replay (S3 C1), the spooled receipts of a locked hook (S2 D7, f9 R1-G) and the time budget of a free prompt hook (`test_d7_f_time_budgets`).

## 5. Not tested (no hidden test), with the open questions

- **A refusal that only the write finds** (F19-7): not ruled, no test. Open question for the owner: the reader can count a receipt of a file that the replay later refuses for a `hook`, `form` or `type` value that only a CHECK of the store turns down. A fix is to make the N5 check refuse those values before the write; it changes no verdict of the replay.
- **A receipt with no item that a hook writes straight into the store** (no lock): as before this work, no new test. **A planted receipt with `"deliveries": null`**: still refused by the replay (F19-8), no test.
- **A locked or failed read of the common file by the reader** (F19-5): a lock that stops a read of the common file also stops the part of the hook that records the event, before the reader runs (f10 contract, section 5). No black-box test can reach it.
- **`pa changes`** reads the same spooled receipts. The rule F19-1 holds for it; no test.
- **The reader of the write path** (the second read of the spool inside the write of a receipt, f9 ruling F9-3): under the write lock of a test the hook cannot write, so only the spooled path is tested. The rule F19-1 holds for every read of the spool.
- **A spool file whose shape is bad** (not JSON, over 1,048,576 bytes, not a regular file, an unknown record type): the reader skipped it before this work and skips it now. The released S3 tests cover the replay of such files. No new test.
- **A receipt whose `id` is already in the store, and a file that a replay takes while the reader reads**: not ruled, no test.
- **A planted `owner_input`, `guard_block` or `compact_marks` record that is refused** (N5 rules 5, 8, 9): the rule F19-1 holds for them; the tests use `key_moment` and `session` only.
- **"The reader and the replay share one check function"** (design assumption) is a fact of the code. The review of the code proves it. K1-A to K1-E prove its effect.
- **How the reader holds the rows of F19-2 without a write** is the choice of the builder; no test looks at it.
- **Absolute time** of a prompt hook: no new test. K1-F measures only the time that the spool files add.

## 6. Report lines of the test author

End the answer with one `NOT TESTABLE: <clause> - <reason>` line for each clause with no test and one `QUESTION: <clause> - <question>` line for each unclear clause.

---

# Part 2. LLD extract (word for word) and the rules T13, N5 and N6

Source: the approved Plot Armor low-level design. Only the parts that this work needs are here; `…` marks a part that is left out.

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


## Rules of the earlier contracts (word for word): the spooled receipt (S2 T13), what the replay accepts (S3 N5), a bad spool file (S3 N6)

Sources: the released contracts of stage S2 (`tests/pa/s2_contract/contract.md`) and stage S3 (`tests/pa/s3_contract/contract.md`). Names of other earlier rulings in these lines (`F1501`, `F1502`, `A2`, `O2`, `O6`, `O9` to `O11`, `K5`, `N11`) are not needed for a test of this work.

- T13 (spooled receipt). A `receipt` spool record has `payload` = the `receipts` row (K5) plus the key `deliveries`: an array of its `deliveries` rows keyed by their DDL column names. Its replay inserts the receipt (key `receipts.id`), each delivery (`INSERT OR IGNORE` on the primary key) and sets `chains.cycle = max(chains.cycle, receipt.cycle)`. A hook that spools still prints its block. For a start block the spooled receipt has `cycle` = 1 + the highest of `chains.cycle` and the cycles of the spooled start receipts of the chain. A hook that cannot get the lock while the chain or session row does not exist yet prints nothing (`result` `deferred`).
- N5 (spool write contract; design A2, notes F1501). A spool file is a file `spool/<name>.json`. An `owner_input` record for a sid with no `sessions` row and no `session` record in the file is accepted only when its `chain` = its `sid` and no `sessions` row has that chain (rule 5; released S1 tests replay such records). Replay accepts a file only when all of these hold; else the file is bad (N6):
  1. Its size is at most 1,048,576 bytes.
  2. Its content is one JSON array of 1 or more records. Each record is an object with exactly the keys `type` and `payload`; `type` is one of `owner_input`, `receipt`, `key_moment`, `guard_block`, `session`, `compact_marks`; `payload` is an object.
  3. Every key of a payload is a DDL column of its target table (plus `deliveries` for `receipt`; `compact_marks` has its own keys). A TEXT column takes a JSON string, an INTEGER column a JSON number with no fraction; JSON `null` only for a column without NOT NULL. A time column (`ts`, `started_at`, `ended_at`, `last_hook_at`) takes a string in the K6 form. Every column that is NOT NULL and has no DEFAULT must be there.
  4. `session` (table `sessions`): if no `sessions` row has its `sid`, then `chain` = `sid` and `pred_sid` is absent or `null` (a spool record never puts a new session into another chain). For a known `sid` the replay changes only `interactive` (from NULL), `last_hook_at` (the later time wins) and `ended_at` (set when the payload has a time); `chain`, `pred_sid`, `transcript`, `cwd` and `started_at` of the row never change. (change v5, ruling O10, audit run-5) A non-empty `cwd` is an absolute path (the hook path writes no other, 4.3). For a `sid` with no `sessions` row that has the clear form `<x>:<n>` (n > 1, digits only), no `chains` row has the name `sid` (a spool record must not put a new session into another chat's clear chain). The `transcript` value is stored as it is; its readers check it (N11 ruling O9, and the scan).
  5. `owner_input` (table `owner_inputs`): `kind` is `typed` or `popup`; `confirmed` is absent or 0; for `typed`, replay stores `text_sha` = SHA-256 of `norm(words)`, the value that the hook computes, whatever the record holds, and the `typedSeen` dedup uses that value (change v5, ruling O11, audit run-5: the scan confirms a typed row by `text_sha`, so a row with other words must not carry the hash of a message that the user will type); `chain` = the chain of its `sid` (the stored `sessions` row, or a `session` record earlier in the same file); for a `sid` with neither, `chain` = `sid` and no `sessions` row has `chain` = that value (so a record with sid and chain `<sid>:2` cannot write into the clear chain `<sid>:2` of a real session); else `bad_record` (orchestrator ruling O2: a spool record must not put owner words into another chat's chain).
  6. `receipt` (table `receipts`, S2 ruling T13): `cycle` is 1 or more; a `chains` row for `chain` exists when the record is applied (a `session` record earlier in the same file can create it); `cycle` is at most that row's `chains.cycle` + 1; `deliveries` is an array of objects with only `deliveries` columns; each delivery has `chain` = the receipt's `chain`, `cycle` = the receipt's `cycle`, `receipt` = the receipt's `id` and `hook` = the receipt's `hook`.
  7. `key_moment` (table `key_moments`): `type` is `commit`, `pr`, `build_fail` or `guard`; `detail` is at most 300 bytes.
  8. `guard_block` (table `guard_blocks`): `guard` is at most 24 bytes; `reason`, `shape` and `alternative` at most 120 bytes each.
  9. `compact_marks`: `payload` = `{"sid": "<sid>", "ts": "<K6 time>", "uuids": ["…", …]}` with exactly these 3 keys; `uuids` holds 1 to 5,000 strings of 1 to 64 bytes each. Replay writes one `compact_marks` row (`uuid`, `sid`, `ts`) per element; a row that exists stays.
  5a. (change v2, ruling O6; built in step 3 for the clear family and in step 4 for merges) Before the chain test of rule 5, replay resolves a record's `chain` C: while the `chains` row of C has `merged_into` set, C becomes that value (at most 10 hops; a loop makes the record `bad_record`). The record is then accepted when the resolved C equals the resolved chain of its `sid`, or when C is a former chain of the same sid: C = the sid or C = `<sid>:<k>`, a `chains` row for C exists, and the sid's present chain is `<sid>:<n>` with n > k (or, for C = the sid, any `<sid>:<n>`). The row is written with `chain` = the resolved C, so owner words spooled before a clear stay with the old chat and owner words spooled before a merge reach the merged chain. A hook that spools while `pa nightly` holds the write lock during a merge therefore loses no owner words. The `typedSeen` dedup of S1 uses the resolved chain.
  10. The file is applied in one transaction. If one record breaks a rule, or its insert fails for a reason other than a busy lock (a CHECK or a foreign key), no record of the file is written.
  A good file is replayed as in S1 and S2 (natural keys, `spool_replay` line, the file is deleted after its commit). Replay of a new `guard_blocks` row also inserts the `guard_line` job of N14 (from step 5 on). Replay never inserts a `distill` job in S3.
- N6 (bad spool file; design A2, notes F1502). A process that replays the spool and finds a bad file (N5, or a file that is not JSON, or a file it cannot read) moves it to `spool/bad/<same name>` (folder mode 0700, file mode 0600) and logs exactly one `spool_bad` line with `file` (the file name, masked by B.1 and cut by the same rule as the f2 `error` message, so no part that f2 cuts appears in `logs/`) and `why` (one of `too_big`, `not_json`, `bad_record`, `receipt_chain`, `receipt_cycle`). `receipt_chain` = a delivery that names another chain, cycle, receipt or hook than its receipt, or a receipt whose chain has no row; `receipt_cycle` = a cycle of more than `chains.cycle` + 1 or less than 1; `bad_record` = every other broken rule of N5. It also logs the `error` line that fix f2 requires (masked and cut; the message names the file). The other spool files of the run are still replayed, and the command or hook does its own work as if the bad file were not there. After the move no later run logs anything for that file. No `pa` process reads, replays or deletes a file in `spool/bad/`; a prompt hook does not count its receipts (I11). A file of more than 1,048,576 bytes is refused whatever its content is. No test asserts what `pa` does with a file in `spool/` whose name does not end in `.json`.
- K3. Unknown session (S1 ruling R3): a main-chat `hook prompt`, `hook post-tool`, `hook post-tool-failure`, `hook pre-compact` or `hook session-end` event for a sid with no `sessions` row creates a `chains` row (`chain` = the sid, `provisional` = 1) and the `sessions` row (`sid`, `chain`, `transcript` = `transcript_path`, `cwd`, `started_at`, `last_hook_at`). The project root comes from the `cwd` by 10.1; the chain gets that project with `role` `primary`. `hook session-start` follows N8 and N9 in place of this rule. `hook pre-tool` creates no row (N16).
- K6. Time format: stored and logged times are UTC text `YYYY-MM-DDTHH:MM:SS.mmmZ`. With `PA_NOW=2026-12-02T10:00:00Z` the stored value is `2026-12-02T10:00:00.000Z`. "The event time" = the `PA_NOW` of the hook run.

The `key_moments` table (LLD 2.3; the DDL extract above does not have it):

```sql
CREATE TABLE key_moments (sid TEXT NOT NULL, tool_use_id TEXT NOT NULL, ts TEXT NOT NULL,
  type TEXT NOT NULL CHECK (type IN ('commit','pr','build_fail','guard')), detail TEXT NOT NULL,
  PRIMARY KEY (tool_use_id));  -- sid = the first session that saw it
```

---

# Part 3. The visible helper and the visible example test (the test author may copy them)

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

## 3.2 `test_f19_1_example.py`

```python
"""Example test of step 1 of f19-spool-trust (contract clauses K1-A, K1-B, K1-D, K1-E, K1-G; rulings F19-1 to F19-4, F19-8).

A hook counts a spooled receipt only when the spool replay would accept its file (LLD I11, 2.1; N5, N6).
The common file is write-locked, so the prompt hook cannot replay the spool and must read it.

1. A planted spool file whose receipt has a delivery row of another receipt is refused by the replay.
   The prompt hook does not count it: it prints the entry that the receipt names. It moves and deletes
   nothing. After the lock is free, the next hook moves the file to spool/bad/.
2. A planted start receipt with a cycle of 2 above the stored cycle is refused by the replay.
   The prompt hook keeps the cycle and the start time of the store.
3. A planted valid file still counts, also when a session record of the file makes a new chain and a
   receipt of that chain follows it: the prompt hook prints nothing, and the replay accepts the file.
4. A start hook under the lock whose block has no item spools a receipt with "deliveries": []. The
   prompt hook counts it, and the replay accepts its file.

The write lock: a second connection to stores/common.db that runs BEGIN IMMEDIATE and holds it.
Readers go on (WAL), so every pa process starts and reads. No sleep is needed.
"""
import hashlib
import json
import os
import sqlite3
import unittest

from pa_harness import PaCase, mode

SID = "sess-f19-0001"
HEAD = "[Plot Armor] changes from other chats · "


def content_hash(fields, hold=0, rev=1):
    """fields is (kind, text, why, priority, status)."""
    raw = "%s|%s|%s|%s|%s|%d|%d" % (*fields, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def stamp(second):
    """A time of the fixed day: 10:00:00 plus `second` seconds."""
    return "2026-12-02T10:%02d:%02d" % (second // 60, second % 60)


def ms(second):
    """The same time in the store format."""
    return stamp(second) + ".000Z"


class F19Step1Example(PaCase):
    serial = 0

    # ---- the chat -------------------------------------------------------------
    def live(self):
        """The test writes config.json with mode live before the first pa run (S2 ruling T1)."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

    def entry(self, num, text, changed):
        """An important rule that another chat saved at the time `changed`. Returns (its line, its hash)."""
        why = "reason %d" % num
        digest = content_hash(("rule", text, why, "important", "active"))
        self.seed_entry(self.db, "LH-D%d" % num, 2, num, text, kind="rule", priority="important", why=why,
                        created_at=changed, changed_at=changed, changed_chain="other-chain", content_hash=digest)
        return "- LH-D%d [rule, important] %s | why: %s" % (num, text, why), digest

    def fixture(self, entries=True):
        """A live chat of the project LH: its start block of 10:01:00 delivered LH-D1; chain = SID, cycle 1.

        With entries=False the project has no entry, so each start block has no item.
        """
        self.live()
        self.root = self.git_root("lossless-handoff")
        self.db = self.seed_project(self.root, "LH", 2)
        if entries:
            self.entry(1, "run the linter before each commit", "2026-12-02T09:00:00.000Z")
        self.path = self.transcript(SID, [self.typed_record(SID, self.root, "hello there", "p0", "u0")])
        block = self.start(60, "startup")
        self.assertEqual("LH-D1" in block, entries)

    def start(self, second, source):
        """A session-start hook of the chat at 10:00:00 + second. Returns the printed start block."""
        stdin = json.dumps({"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                            "hook_event_name": "SessionStart", "source": source})
        code, out, _ = self.pa("hook", "session-start", cwd=self.root, stdin=stdin, now=stamp(second) + "Z",
                               CLAUDE_CODE_ENTRYPOINT="cli", PA_NO_LAUNCHD="1")
        self.assertEqual(code, 0)
        obj = json.loads(out)["hookSpecificOutput"]
        self.assertEqual(obj["hookEventName"], "SessionStart")
        return obj["additionalContext"]

    def prompt(self, n, second):
        """Prompt n of the chat at 10:00:00 + second. Returns the printed block, "" for 0 bytes."""
        text = "go on %d" % n
        self.transcript(SID, [self.typed_record(SID, self.root, text, "q%d" % n, "uq%d" % n, ts=ms(second))])
        stdin = json.dumps({"session_id": SID, "transcript_path": self.path, "cwd": self.root,
                            "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": "q%d" % n})
        code, out, _ = self.pa("hook", "prompt", cwd=self.root, stdin=stdin, now=stamp(second) + "Z",
                               CLAUDE_CODE_ENTRYPOINT="cli", PA_NO_LAUNCHD="1")
        self.assertEqual(code, 0)
        if out == "":
            return ""
        obj = json.loads(out)["hookSpecificOutput"]
        self.assertEqual(obj["hookEventName"], "UserPromptSubmit")
        return obj["additionalContext"]

    # ---- the write lock ---------------------------------------------------------
    def write_lock(self):
        """Hold the write lock of the common file. Returns the connection; write_unlock ends it."""
        con = sqlite3.connect(self.common_db(), timeout=10, isolation_level=None)
        con.execute("BEGIN IMMEDIATE")
        self.addCleanup(con.close)
        return con

    def write_unlock(self, con):
        con.execute("ROLLBACK")
        con.close()

    # ---- the spool ---------------------------------------------------------------
    def uid(self):
        """A 26-char ULID that sorts before every ULID of the fixed day."""
        F19Step1Example.serial += 1
        return "01%024d" % F19Step1Example.serial

    def spool_dir(self, bad=False):
        folder = os.path.join(self.home, "spool")
        return os.path.join(folder, "bad") if bad else folder

    def plant(self, records):
        """Write one spool file (mode 0600) with a ULID name. Returns (name, bytes)."""
        name = self.uid() + ".json"
        data = json.dumps(records).encode("utf-8")
        os.makedirs(self.spool_dir(), mode=0o700, exist_ok=True)
        path = os.path.join(self.spool_dir(), name)
        with open(path, "wb") as f:
            f.write(data)
        os.chmod(path, 0o600)
        return name, data

    def spool(self, bad=False):
        folder = self.spool_dir(bad)
        return sorted(n for n in os.listdir(folder) if n.endswith(".json")) if os.path.isdir(folder) else []

    def written(self, planted):
        """The receipt payloads of the spool files that the hooks wrote (not the planted files)."""
        found = []
        for name in self.spool():
            if name in planted:
                continue
            with open(os.path.join(self.spool_dir(), name), encoding="utf-8") as f:
                found += [r["payload"] for r in json.load(f) if r["type"] == "receipt"]
        return found

    def receipt(self, hook="prompt", cycle=1, **opts):
        """A valid receipt record (N5 rule 6) with one delivery row per (item, hash); `delivery` changes each row.

        opts: chain and sid (default SID), second (default 100), items (default none), delivery (default none).
        """
        chain, sid = opts.get("chain", SID), opts.get("sid", SID)
        items, delivery = opts.get("items", ()), opts.get("delivery")
        rid, at = self.uid(), ms(opts.get("second", 100))
        rows = []
        for item, digest in items:
            row = {"chain": chain, "cycle": cycle, "item": item, "content_hash": digest, "form": "full",
                   "hook": hook, "receipt": rid, "ts": at}
            row.update(delivery or {})
            rows.append(row)
        payload = {"id": rid, "ts": at, "hook": hook, "sid": sid, "chain": chain, "cycle": cycle, "project_id": 2,
                   "bytes": 10, "items": json.dumps([[i, "full", "active", "important", 2] for i, _ in items]),
                   "scope": "[2]", "md": "[]", "sha256": "a" * 64, "marker": "PA-R%08x" % F19Step1Example.serial,
                   "deliveries": rows}
        if hook == "start":
            payload.update(source="resume", step=0)
        return {"type": "receipt", "payload": payload}

    def session(self, sid, chain):
        """A session record. With chain = sid for an unknown sid it is valid and makes the chain (N5 rule 4)."""
        return {"type": "session", "payload": {"sid": sid, "chain": chain, "transcript": self.path, "cwd": self.root,
                                               "started_at": ms(100)}}

    def unlock_and_replay(self, lock):
        """Free the lock; the next hook replays every spool file, prints nothing and moves none to spool/bad/."""
        self.write_unlock(lock)
        self.assertEqual(self.prompt(2, 240), "")
        self.assertEqual((self.spool(), self.spool(bad=True)), ([], []))
        self.assertEqual(self.events("spool_bad"), [])

    def cycle(self):
        return self.rows(self.common_db(), "SELECT cycle FROM chains WHERE chain = ?", (SID,))[0]["cycle"]

    # ---- the tests ------------------------------------------------------------------
    def test_f19_1_a_refused_receipt_gives_nothing_and_stays(self):
        self.fixture()
        line, digest = self.entry(2, "rotate the access logs weekly", ms(120))
        lock = self.write_lock()
        # The delivery row names another receipt: the replay refuses the file with why receipt_chain (N6).
        name, data = self.plant([self.receipt(items=[("LH-D2", digest)], delivery={"receipt": "01" + "9" * 24})])
        # K1-A: the receipt does not count, so the hook prints the entry in this cycle.
        block = self.prompt(1, 180)
        self.assertEqual(block.split("\n")[1:], ["", line], "a refused spool file hid the entry")
        self.assertTrue(block.startswith(HEAD))
        own = self.written({name})
        self.assertEqual([(r["hook"], r["cycle"], [i[0] for i in json.loads(r["items"])]) for r in own],
                         [("prompt", 1, ["LH-D2"])])
        # K1-E: the reader moved and deleted nothing, and logged no bad file.
        path = os.path.join(self.spool_dir(), name)
        with open(path, "rb") as f:
            self.assertEqual(f.read(), data)
        self.assertEqual(mode(path), 0o600)
        self.assertEqual(self.spool(bad=True), [])
        self.assertEqual(self.events("spool_bad"), [])
        self.assertEqual(self.rows(self.common_db(), "SELECT item FROM deliveries WHERE item = 'LH-D2'"), [])
        # The hook's own spooled receipt is valid and counts: the entry is not printed again.
        self.assertEqual(self.prompt(2, 190), "")
        self.write_unlock(lock)
        # K1-E: with the lock free, the next hook replays: the planted file moves to spool/bad/, as before.
        self.assertEqual(self.prompt(3, 240), "")
        self.assertEqual(self.spool(), [])
        self.assertEqual(self.spool(bad=True), [name])
        self.assertEqual([(e.get("file"), e.get("why")) for e in self.events("spool_bad")], [(name, "receipt_chain")])
        self.assertEqual(self.rows(self.common_db(), "SELECT hook, cycle, form FROM deliveries WHERE item = 'LH-D2'"),
                         [{"hook": "prompt", "cycle": 1, "form": "full"}])
        self.assertEqual(self.cycle(), 1)

    def test_f19_1_b_refused_start_receipt_moves_no_cycle_and_no_start_time(self):
        self.fixture()
        line, _ = self.entry(2, "rotate the access logs weekly", ms(120))
        lock = self.write_lock()
        # Cycle 3 with a stored cycle of 1: the replay refuses the file with why receipt_cycle (N6).
        name, _ = self.plant([self.receipt(hook="start", cycle=3, second=1800)])
        # K1-B: the start time stays 10:01:00, so the entry of 10:02:00 is a change; the cycle stays 1.
        block = self.prompt(1, 180)
        self.assertEqual(block.split("\n")[1:], ["", line], "a refused start receipt moved the start time")
        self.assertEqual([(r["hook"], r["cycle"]) for r in self.written({name})], [("prompt", 1)])
        self.write_unlock(lock)
        self.assertEqual(self.prompt(2, 240), "")
        self.assertEqual(self.spool(bad=True), [name])
        self.assertEqual([e.get("why") for e in self.events("spool_bad")], ["receipt_cycle"])
        self.assertEqual(self.cycle(), 1)

    def test_f19_1_c_valid_file_counts_also_with_a_chain_that_the_file_makes(self):
        self.fixture()
        _, digest = self.entry(2, "rotate the access logs weekly", ms(120))
        lock = self.write_lock()
        # F19-2: the session record makes the chain sess-f19-0002, so its receipt is valid; the file is valid.
        other = "sess-f19-0002"
        name, _ = self.plant([self.session(other, other), self.receipt(hook="start", chain=other, sid=other),
                              self.receipt(items=[("LH-D2", digest)])])
        # K1-D: the valid receipt of this chain counts: the entry is not printed again in the cycle.
        self.assertEqual(self.prompt(1, 180), "")
        self.assertEqual(self.written({name}), [])
        self.assertEqual(self.spool(bad=True), [])
        # The replay accepts the file: it is deleted, its rows are in the store, nothing is in spool/bad/.
        self.unlock_and_replay(lock)
        self.assertEqual(self.rows(self.common_db(), "SELECT hook, cycle FROM deliveries WHERE item = 'LH-D2'"),
                         [{"hook": "prompt", "cycle": 1}])
        self.assertEqual(self.rows(self.common_db(), "SELECT cycle, provisional FROM chains WHERE chain = ?", (other,)),
                         [{"cycle": 1, "provisional": 1}])

    def test_f19_1_d_start_receipt_of_a_block_with_no_item_is_replayed(self):
        self.fixture(entries=False)
        lock = self.write_lock()
        # F19-8: the start block has no item; its spooled receipt has "deliveries": [] and is valid.
        self.assertTrue(self.start(120, "resume").startswith("[Plot Armor]"))
        own = self.written(set())
        self.assertEqual([(r["hook"], r["cycle"], r["items"], r["deliveries"]) for r in own], [("start", 2, "[]", [])],
                         "the receipt of a block with no item must carry an empty deliveries array")
        # K1-G: the prompt hook counts that receipt: cycle 2, and an entry after its time is a change.
        line, _ = self.entry(2, "rotate the access logs weekly", ms(150))
        self.assertEqual(self.prompt(1, 180).split("\n")[1:], ["", line])
        self.assertEqual([(r["hook"], r["cycle"]) for r in self.written(set())], [("start", 2), ("prompt", 2)])
        # K1-G: the replay accepts both files: the start receipt is in the store, nothing is in spool/bad/.
        self.unlock_and_replay(lock)
        self.assertEqual(self.rows(self.common_db(), "SELECT hook, cycle FROM receipts ORDER BY id"),
                         [{"hook": "start", "cycle": 1}, {"hook": "start", "cycle": 2}, {"hook": "prompt", "cycle": 2}])
        self.assertEqual(self.cycle(), 2)


if __name__ == "__main__":
    unittest.main()
```
