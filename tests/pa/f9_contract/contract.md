# Contract: one print per item when prompt hooks of one chain race (`pa` binary, queue item f9, reader half)

This contract is for two roles that cannot see the work of the other role: the test author and the builder. It has three parts. Part 1 fixes the scope, the rulings, the test harness and the clauses of this work. Part 2 is an extract of the approved low-level design (LLD) of Plot Armor, word for word: the hooks (1.2), the store rules with the spool (2.1), the tables that these tests read (2.3), the per-message block (5.1, 5.4), the invariants I11 and I15 (section 13), the log format (Appendix D) and the fixture formats (J.1, J.2). Part 3 is the text of the helper module of the visible example tests and of the visible example test of this work. The test author may copy both.

If Part 1 and Part 2 disagree, Part 1 wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line.

# Part 1. This work

## 1. Product and scope

`pa` is the binary of stage S4 (`CGO_ENABLED=0 go build ./cmd/pa`): S1, S2 Delivery, S3 Capture hooks, S4 Import and install and the fixes before them are built and merged. The commands that these tests use are `pa list`, `pa nightly --no-backup`, `pa hook session-start` and `pa hook prompt`. All behaviour stays as the earlier contracts and Part 2 say, except the one change below.

**The fault (note F1503).** LLD 5.4 says: "An item already in `deliveries` for (chain, cycle, item, content_hash) is not shown." LLD I11 says: "No item with the same content hash is in two receipts of one (chain, cycle); spooled receipts count." Before this work, a prompt hook read the delivered items once, when it picked the items of its block. Two prompt hooks of one chain that ran at the same time both read "not delivered", so both printed the item and both wrote a receipt. Measured on the binary before this work: 8 hooks started together printed a new entry 2 to 8 times in 37 of 40 rounds.

**The change (design direction A).** A prompt hook checks the delivered items again at the moment when it writes its receipt, under the write lock of the common file. A hook that finds an item of its block already delivered prints nothing and writes no receipt (rulings F9-1 to F9-4).

| Step | Note | Change |
|---|---|---|
| 1 | F1503 | Prompt hooks of one chain that run at the same time print a new item once in total. |
| - | F1501, F1502 | Closed by S3 step 1. No change in this work. The released S3 tests stay green (clause R1-I). |

Not in this work, and never tested: every item of section 5; f19 (`SpooledReceipts` counts receipts of a spool file that the replay would refuse); the start block and its receipt; `pa changes`; every hook other than `prompt` and `session-start`.

## 2. Rulings (they add to Part 2)

**F9-1. The second check (LLD 2.1 spool paragraph, 5.4, I11).** `pa hook prompt` builds its per-message block as before (5.4). If the block has at least one item (an entry line, a `normal` id, a notice, a handoff note or a question; these are the rows that would go to `deliveries`), the hook then does this in the one write transaction of the common file that writes the receipt, before the receipt goes in:

1. It reads the `deliveries` rows of its (chain, cycle) again. The cycle is the one that the receipt would get.
2. It counts as delivered also each delivery of a receipt of that chain and cycle that waits in the spool (I11: "spooled receipts count").
3. If at least one item of the block is delivered with the same `content_hash`, the hook **lost the race**: it rolls the transaction back, writes no `receipts` row and no `deliveries` row, writes no receipt record to the spool, prints 0 bytes on stdout and exits 0.
4. If no item of the block is delivered, the hook writes the receipt and its delivery rows and prints the block, exactly as before.

The whole block is dropped, also its items that are not yet delivered and its handoff reminder (design D1, direction A). A later prompt hook picks those items again by the 5.4 rules. A block with no item (only the handoff reminder) has nothing to check and is printed as before.

**F9-2. The log line of a lost race.** LLD Appendix D names no event for this case, and no `result` word of the `hook` line fits it. This contract rules:

- A hook that lost the race (F9-1 step 3, or F9-4) writes exactly one line with `ev` = `prompt_skipped` and these fields besides the common ones of Appendix D (`ts`, `v`): `sid` (the session id of the event), `chain` (its chain), `why` = the string `already_delivered`, `cycle` (the integer cycle of the check), `items` (a JSON array of strings: the ids of the items of its block that were already delivered, in ascending byte order, each id once).
- The line holds no entry text and no prompt text (Appendix D).
- That hook still writes its one `hook` line (1.2). Its `result` is the word that the run has with nothing to print: `empty`, or `spooled` when the rows of the run itself went to the spool. It is never `printed` and never `error`.
- No other run writes a `prompt_skipped` line. A prompt hook that finds nothing to say when it picks its items (the item was already in `deliveries` or in a spooled receipt at that moment) writes none: it did not lose a race.

**F9-3. What does not change.** A hook that lost the race still does everything else of the event: it records the owner input (4.3), sets `sessions.last_hook_at`, replays the spool (2.1) and spools its own run rows when the store is busy. A single prompt hook, and each of several prompt hooks that run one after the other, prints the same bytes and writes the same rows and log lines as before this work (the clauses D6 and D7 of S2 and E1 of f7; the released tests of both run in the gate). The check is per (chain, cycle, item, content_hash): a hook of another chain is not affected, and an entry that was changed after its delivery (another `content_hash`) is shown again once (5.4).

**F9-4. The spool path (LLD 2.1).** When the write lock of the common file does not come inside the lock wait of the hook (40 ms for `prompt`, 1.2), no write transaction exists. The hook then does the F9-1 check with a read of the common file and with the spooled receipts of its chain, read again at that moment. If an item of its block is delivered, the hook lost the race (F9-1 step 3 and F9-2). If none is, it writes the receipt to its spool file and prints the block, as before (S2 clause D7-A).

**Known limit.** No lock covers the spool. Two hooks of one chain that both find the store busy at the same moment can both spool a receipt and both print. A hook that spools at the moment when another hook commits can do the same. This work does not close that window (design, "Not doing"), and no test asserts anything about it (section 5).

**F9-5. Which rounds a race test judges.** A race round (section 3) in which a receipt went to the spool can hit the known limit of F9-4. A round is **unjudged** when `events.jsonl` got a `spool_write` line with `type` = `receipt` during the round. A race test asserts R1-A only for a judged round. A race test with 6 rounds fails when fewer than 4 rounds are judged. The assertions of R1-B and R1-C hold for every round. On the binary before this work no receipt was spooled in 40 rounds (measured on an idle machine).

## 3. Test harness rules

- Language: Python 3 standard library only. No pip package, no network.
- The binary under test is the file that env `PA_BIN` names. Its file name is `pa`. No test builds it. A missing `PA_BIN` is a failed test.
- Hidden files live flat in the hidden folder: `run_f9.py`, one optional helper module `f9_helper.py`, and test files named `test_r1_<topic>.py`. A hidden file imports only the Python 3 standard library and `f9_helper`. It reads no file of the repo.
- `run_f9.py <n>` (the gate calls `run_f9.py 1`) loads the files `test_r<n>_*.py` from its own folder, runs every test, and prints one line per test: `PASS: <test name>` or `FAIL: <test name>`. An error or a skip counts as FAIL. A test name holds only letters, digits and `_` and starts with `test_r1`. It exits 0 when at least one test ran and all tests passed; else 1. It prints no assertion text.
- Each test makes a new temp folder T with `tempfile.mkdtemp()`, uses `os.path.realpath(T)` for every path, and removes T at the end. Folders: `T/pa` (`PA_HOME`), `T/claude` (`PA_CLAUDE_HOME`), `T/home` (`HOME`), `T/work` (cwd of runs that are not hooks).
- Each `pa` run gets a full, explicit environment: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>`, `PA_NO_SPAWN=1`, `PA_NO_LAUNCHD=1`, `PA_EMBED_URL=http://127.0.0.1:9`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1` and the caller's `PATH`. Each hook run also has `CLAUDE_CODE_ENTRYPOINT=cli`. No test reads or writes the real `~/.claude`, `~/.local`, `~/Library` or the repo. Each run has a timeout of 30 s.
- **Live mode.** Before the first `pa` run the test makes `T/pa` (mode 0700) and writes `T/pa/config.json` with the bytes `{"mode":"live"}` (mode 0600). Then `pa list --project ALL` makes `stores/common.db`.
- **Project and entries.** A project root is a folder under T made with `git init`. The helper of Part 3 registers it (`seed_project`: prefix `LH`, project id 2) and writes `entries` rows (`seed_entry`). A test plants or changes rows only when no `pa` process runs, with the Python `sqlite3` module, and commits and closes before the next run. The hook does not compute `content_hash`: it uses the stored column. A test writes a 64-char lower-case hex value and gives another value to a revised entry.
- **The chat.** One session id, one transcript file `T/claude/projects/<slug>/<sid>.jsonl` with typed records (J.1), and one `pa hook session-start` (source `startup`, J.2) that prints the start block. The session is then its own chain (`chain` = `sid`) in cycle 1.
- **A new entry of another chat.** An `entries` row with `changed_chain` ≠ the chain of the chat, `status` `active`, `priority` `important`, kind `rule`, and `created_at` = `changed_at` = a time after the `PA_NOW` of the start hook and before the `PA_NOW` of the prompt hooks. Its line in the block is `- {id} [rule, important] {text} | why: {why}` (5.4). Text and why are plain ASCII words with no mark that 4.2 cleaning would change.
- **A race round.** The test writes one typed record and one stdin file per hook (each hook has its own `prompt_id` and its own prompt text), then starts N = 8 `pa hook prompt` processes of the same session so that they begin together: each child first waits for end of file on a pipe that the test holds (see `race` in Part 3) and then runs `pa`. All N runs of a round have the same `PA_NOW`. The test waits for all N to exit before it reads a file. Each round has one new entry of another chat. A race test has 6 rounds in one temp folder; `PA_NOW` grows from round to round.
- **Counting.** "Block" = a stdout that is one JSON object `{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":"<block>"}}`. "Prompt receipts of an item" = the `receipts` rows with `hook` `prompt` whose `items` JSON holds the item id, plus the receipt records with `hook` `prompt` in `T/pa/spool/*.json` whose `items` holds it. "Delivery rows of an item" = the `deliveries` rows with that `item`, plus the `deliveries` members with that `item` of the receipt records in the spool. A test never reads `spool/bad/`.
- **A locked common file** (R1-G): the test opens `stores/common.db` with `sqlite3.connect(path, timeout=10, isolation_level=None)`, runs `BEGIN IMMEDIATE` and keeps the connection open while the hooks run. It ends the lock with `ROLLBACK`.
- Log checks read `T/pa/logs/events.jsonl` line by line as JSON and look only at `ev` and the fields that a clause names.
- No test measures time. No test sleeps to order two `pa` runs: runs are either started together (a race round) or one after the other.
- Run-time budget: the gate stops after 900 s, and the released tests of the gate took 139 s on an idle machine (measured once, 665 tests). `run_f9.py 1` must end inside 120 s; plan for 30 s. One race round takes under 1 s.
- **Fail before.** At least one test of R1-A must fail on the binary before this work because more than one hook printed the entry. The visible example failed in 8 of 8 runs on that binary, in round 1.

## 4. Step and clauses

### Step 1: second check of the deliveries in the prompt receipt (F1503)

**R1-A. One print in total (F9-1; LLD I11).** In each judged round of a race test (F9-5): exactly 1 of the 8 hooks prints a block; the block is `[Plot Armor] changes from other chats · {marker}`, one empty line, and the line of the new entry; the new entry has exactly 1 prompt receipt, whose `marker` is the marker of that block; the new entry has exactly 1 delivery row, with `chain` = the chain of the chat, `cycle` 1, `form` `full` and `hook` `prompt`.

**R1-B. The lost race is logged once (F9-2).** In every round: each `prompt_skipped` line that the round added has `why` `already_delivered`, `sid` and `chain` of the chat, `cycle` 1 and `items` = the list with the id of the new entry of that round; the count of these lines is at most the count of hooks that printed nothing; the round added exactly 8 `hook` lines with `event` `prompt`, and none has the `result` `error`. In a judged round exactly 1 of these 8 lines has the `result` `printed`. Over the 6 rounds of a race test at least 1 `prompt_skipped` line exists.

**R1-C. A hook that prints nothing fails nothing (F9-3).** In every round each of the 8 hooks exits 0, and the stdout of a hook that prints no block has 0 bytes. After the last round and one `pa nightly --no-backup` (it replays the spool), `owner_inputs` has one row for each of the 48 prompts (`source_id` = `prompt:<prompt_id>`).

**R1-D. A single hook works as before (F9-3).** One prompt hook after one new entry of another chat prints the block of R1-A, and the entry has 1 prompt receipt and 1 delivery row. A second prompt hook with no new change prints 0 bytes and exits 0, and the entry still has 1 prompt receipt. The log then has no `prompt_skipped` line, and the two `hook` lines with `event` `prompt` have the results `printed` and `empty`, in this order.

**R1-E. The check is per chain (F9-3).** Two chats of the same project, each with its own session and its own start block (two chains), and one new entry of a third chain. 4 prompt hooks of each chat start together (8 in total). In a judged round each chat gets exactly 1 block with the entry (2 blocks in total), and the entry has exactly 1 prompt receipt and 1 delivery row per chain.

**R1-F. A revised entry is shown again once (F9-3; LLD 5.4).** After an entry was delivered to the chat by a prompt hook, the test changes its `text`, its `content_hash` and its `changed_at` (a later time). (a) One prompt hook then prints the entry with the new text, and `deliveries` has 2 rows of the item in cycle 1, one per `content_hash`. (b) In a race round after such a change, a judged round has exactly 1 block with the new text and exactly 1 prompt receipt that the round added for the entry.

**R1-G. Spooled receipts count (F9-4; LLD 2.1, I11).** With the common file locked (section 3) and one new entry of another chat: the first prompt hook prints the block and its spool file holds 1 receipt record with `hook` `prompt` for the entry (S2 clause D7-A). Each of 3 more prompt hooks of the same session, run one after the other while the lock is held, prints 0 bytes, exits 0 and adds no receipt record to the spool. After `ROLLBACK` and one `pa nightly --no-backup`, the entry has exactly 1 `receipts` row and 1 `deliveries` row, and the spool has no `.json` file. This clause also holds on the binary before this work; it keeps the reader half of the spool paragraph of 2.1 closed. The test asserts nothing about `prompt_skipped` lines here.

**R1-H. Later prompts are not blocked.** After a race round, one more new entry of another chat and a single prompt hook: the hook prints exactly the line of that entry (not the entry of the race round), with 1 new prompt receipt.

**R1-I. F1501 and F1502 stay closed.** No new test. The gate runs the released S3 tests (`tests/pa/s3_contract/run_s3.py 1 2 3 4 5 6`). `test_c1_b_receipt_rules` proves F1501: a spooled receipt whose delivery names another chain, cycle or receipt writes nothing and moves to `spool/bad/` with the reason `receipt_chain`. `test_c1_c_size_json_and_once` proves F1502: a spool file of 1,048,577 bytes moves to `spool/bad/` with the reason `too_big`.

## 5. Not tested (no hidden test), with the open questions

- **Two hooks that both spool at once** (F9-4, known limit): no lock covers the spool, so both can print. Also a hook that spools at the moment when another hook commits. No test starts two prompt hooks of one chain together while the common file is locked, and F9-5 takes a round with a spooled receipt out of R1-A.
- **The second check of the spool path** (F9-4) in the short time between the pick of the items and the spool write: no black-box test can put a receipt into the store or the spool at that moment. R1-G proves only the case in which the receipt was spooled before the hook started.
- **"Inside the write transaction"** (F9-1) is a fact of the code. The tests prove its effect (R1-A).
- **A block with several items of which only some are delivered** (F9-1, whole block dropped): a race cannot be arranged in which two hooks pick different items. R1-H proves only that a later prompt still prints new items.
- **A lost race of a block that holds the handoff reminder or a pending question.** Open question for the owner: the reminder of a hook that lost the race is not printed for that prompt. No test.
- **Racing deferred start blocks** (5.2: the first `hook prompt` of a session prints the start block, receipt hook `start`): not in this work.
- **Two sessions in one chain** (a continued chat): the tests use one session per chain.
- **The time of the hook** (1.2, 50 ms): no new test. The released S2 test `test_d7_f_time_budgets` runs in the gate.
- **Exactly which hook wins a race**: any one of the 8.

## 6. Report lines of the test author

End the answer with one `NOT TESTABLE: <clause> - <reason>` line for each clause with no test and one `QUESTION: <clause> - <question>` line for each unclear clause.

---

# Part 2. LLD extract (word for word)

Source: the approved Plot Armor low-level design. Only the parts that this work needs are here; `…` marks a part that is left out.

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

## 13. Runtime invariants (gate 2), rows I11 and I15

| Id | Invariant | Data |
|---|---|---|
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

## 3.2 `test_f9_1_example.py`

```python
"""Example test of step 1 of f9-spool-reader (contract clauses R1-A to R1-D; rulings F9-1 to F9-5).

8 prompt hooks of one chain start at the same time, after another chat added one entry.
The entry is printed in exactly 1 block in total, with 1 prompt receipt and 1 delivery row (LLD I11).
A hook that prints nothing exits 0, and a hook that lost the race logs one `prompt_skipped` line.
A single prompt hook prints and records as before, and logs no `prompt_skipped` line.
"""
import hashlib
import json
import os
import subprocess
import time
import unittest

from pa_harness import PaCase

HOOKS = 8    # prompt hooks of one round
ROUNDS = 6   # rounds of one test; each round has one new entry
JUDGED = 4   # rounds that must be judged (ruling F9-5)
SID = "sess-f9-0001"
HEAD = "[Plot Armor] changes from other chats · "

# The child reads the gate pipe until the test closes it, so all hooks of a round start together.
GATED = 'cat "/dev/fd/$1" > /dev/null; exec "$2" hook prompt < "$3"'


def content_hash(fields, hold=0, rev=1):
    """fields is (kind, text, why, priority, status)."""
    raw = "%s|%s|%s|%s|%s|%d|%d" % (*fields, hold, rev)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def stamp(second):
    """A time of the fixed day: 10:00:00 plus `second` seconds."""
    return "2026-12-02T10:%02d:%02d" % (second // 60, second % 60)


class F9Step1Example(PaCase):
    def live(self):
        """The test writes config.json with mode live before the first pa run (S2 ruling T1)."""
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            f.write('{"mode":"live"}')
        os.chmod(path, 0o600)
        code, _, _ = self.pa("list", "--project", "ALL")
        self.assertEqual(code, 0)

    def entry(self, db, num, text, changed):
        """An important rule that another chat saved at the time `changed`. Returns its line of the block."""
        why = "reason %d" % num
        self.seed_entry(db, "LH-D%d" % num, 2, num, text, kind="rule", priority="important", why=why,
                        created_at=changed, changed_at=changed, changed_chain="other-chain",
                        content_hash=content_hash(("rule", text, why, "important", "active")))
        return "- LH-D%d [rule, important] %s | why: %s" % (num, text, why)

    def fixture(self):
        """A live chat of the project LH whose session got its start block at 10:01:00."""
        self.live()
        root = self.git_root("lossless-handoff")
        db = self.seed_project(root, "LH", 2)
        self.entry(db, 1, "Run the linter before each commit", "2026-12-02T09:00:00.000Z")
        path = self.transcript(SID, [self.typed_record(SID, root, "hello there")])
        stdin = json.dumps({"session_id": SID, "transcript_path": path, "cwd": root,
                            "hook_event_name": "SessionStart", "source": "startup"})
        code, out, _ = self.pa("hook", "session-start", cwd=root, stdin=stdin, now=stamp(60) + "Z",
                               CLAUDE_CODE_ENTRYPOINT="cli", PA_NO_LAUNCHD="1")
        self.assertEqual(code, 0)
        self.assertTrue(out, "hook session-start printed nothing in live mode")
        return root, db, path

    def stdin_of(self, root, path, prompt_id, second):
        """Write the transcript record of an owner message. Returns the stdin of its prompt hook."""
        text = "carry on with %s" % prompt_id
        self.transcript(SID, [self.typed_record(SID, root, text, prompt_id=prompt_id, uuid="u-" + prompt_id,
                                                ts=stamp(second) + ".000Z")])
        return json.dumps({"session_id": SID, "transcript_path": path, "cwd": root,
                           "hook_event_name": "UserPromptSubmit", "prompt": text, "prompt_id": prompt_id})

    def race(self, root, path, number, second):
        """Start HOOKS prompt hooks of the session at the same time. Returns [(exit code, stdout)]."""
        gate, release = os.pipe()
        env = self.env(stamp(second) + "Z", CLAUDE_CODE_ENTRYPOINT="cli", PA_NO_LAUNCHD="1")
        children = []
        for k in range(HOOKS):
            feed = os.path.join(self.t, "stdin-%d-%d.json" % (number, k))
            with open(feed, "w", encoding="utf-8") as f:
                f.write(self.stdin_of(root, path, "p-%d-%d" % (number, k), second))
            # pass_fds gives the child the read end only; the write end stays in the test.
            child = subprocess.Popen(["/bin/sh", "-c", GATED, "sh", str(gate), self.bin, feed], cwd=root, env=env,
                                     stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                     pass_fds=(gate,))
            self.addCleanup(self.reap, child)
            children.append(child)
        os.close(gate)
        time.sleep(0.2)    # every child now waits in its read of the gate
        os.close(release)  # end of file for all of them at once
        done = []
        for child in children:
            out, _ = child.communicate(timeout=30)
            done.append((child.returncode, out.decode("utf-8")))
        return done

    def reap(self, child):
        if child.poll() is None:
            child.kill()
        child.communicate()

    def blocks(self, done):
        """The printed blocks of a list of (exit code, stdout). Every hook exits 0 (R1-C)."""
        found = []
        for code, out in done:
            self.assertEqual(code, 0)
            if out == "":
                continue
            obj = json.loads(out)
            self.assertEqual(obj["hookSpecificOutput"]["hookEventName"], "UserPromptSubmit")
            found.append(obj["hookSpecificOutput"]["additionalContext"])
        return found

    def spooled_receipts(self):
        """The receipts that wait in the spool (they count for I11)."""
        folder = os.path.join(self.home, "spool")
        found = []
        for name in sorted(os.listdir(folder)) if os.path.isdir(folder) else []:
            if not name.endswith(".json"):
                continue
            with open(os.path.join(folder, name), encoding="utf-8") as f:
                found += [r["payload"] for r in json.load(f) if r["type"] == "receipt"]
        return found

    def receipts_of(self, item):
        """The prompt receipts, in the store or in the spool, whose items hold the entry."""
        common = self.common_db()
        rows = self.rows(common, "SELECT marker, chain, cycle, items FROM receipts WHERE hook = 'prompt'")
        rows += [p for p in self.spooled_receipts() if p["hook"] == "prompt"]
        return [r for r in rows if item in [i[0] for i in json.loads(r["items"])]]

    def deliveries_of(self, item):
        """The delivery rows of the entry, in the store or in a receipt that waits in the spool."""
        rows = self.rows(self.common_db(), "SELECT chain, cycle, form, hook FROM deliveries WHERE item = ?", (item,))
        return rows + [{"chain": d["chain"], "cycle": d["cycle"], "form": d["form"], "hook": d["hook"]}
                       for p in self.spooled_receipts() for d in p["deliveries"] if d["item"] == item]

    def test_r1_racing_prompt_hooks_print_a_new_entry_once(self):
        root, db, path = self.fixture()
        judged, skipped_before, spooled_before = 0, 0, 0
        for number in range(1, ROUNDS + 1):
            item = "LH-D%d" % (number + 1)
            second = 120 + 60 * number
            line = self.entry(db, number + 1, "Rule number %d of the other chat" % number,
                              stamp(second - 30) + ".000Z")
            done = self.race(root, path, number, second)
            blocks = self.blocks(done)  # R1-C: every hook exits 0, also a hook that prints nothing

            skipped = self.events("prompt_skipped")
            new, skipped_before = skipped[skipped_before:], len(skipped)
            spooled = [e for e in self.events("spool_write") if e.get("type") == "receipt"]
            unjudged, spooled_before = len(spooled) > spooled_before, len(spooled)
            # Every hook logs its one hook line, as before.
            self.assertEqual(len([e for e in self.events("hook") if e.get("event") == "prompt"]), HOOKS * number)
            # R1-B, ruling F9-2: only a hook that printed nothing logs a prompt_skipped line, and it has these fields.
            self.assertLessEqual(len(new), HOOKS - len(blocks), "round %d: prompt_skipped lines" % number)
            for e in new:
                self.assertEqual((e.get("why"), e.get("sid"), e.get("chain"), e.get("cycle"), e.get("items")),
                                 ("already_delivered", SID, SID, 1, [item]))
            if unjudged:
                continue  # ruling F9-5: a receipt went to the spool in this round (the known limit of F9-4)
            judged += 1

            # R1-A: exactly 1 block in total, and it holds the line of the new entry.
            self.assertEqual(len(blocks), 1, "round %d: %d of %d hooks printed a block" % (number, len(blocks), HOOKS))
            self.assertEqual(blocks[0].split("\n")[1:], ["", line])
            # R1-A: 1 prompt receipt holds the entry, and it is the receipt of that block.
            receipts = self.receipts_of(item)
            self.assertEqual(len(receipts), 1, "round %d: prompt receipts of %s" % (number, item))
            self.assertEqual(blocks[0].split("\n")[0], HEAD + receipts[0]["marker"])
            # R1-A: 1 delivery row of the entry.
            self.assertEqual(self.deliveries_of(item), [{"chain": SID, "cycle": 1, "form": "full", "hook": "prompt"}],
                             "round %d: delivery rows of %s" % (number, item))

        self.assertGreaterEqual(judged, JUDGED, "too many rounds with a spooled receipt")
        # R1-B: in the rounds at least one hook lost the race inside its write transaction and logged it.
        self.assertGreaterEqual(skipped_before, 1, "no prompt_skipped line in %d rounds" % ROUNDS)
        # The owner message of every hook is stored: the fix changes only what is printed.
        self.pa("nightly", "--no-backup", now=stamp(3000) + "Z")  # replays what waits in the spool
        self.assertEqual(self.rows(self.common_db(),
                                   "SELECT count(*) AS n FROM owner_inputs WHERE source_id LIKE 'prompt:p-%'"),
                         [{"n": HOOKS * ROUNDS}])

    def test_r1_single_prompt_hook_prints_as_before(self):
        root, db, path = self.fixture()
        line = self.entry(db, 2, "Squash commits before merging", stamp(90) + ".000Z")
        code, out, _ = self.pa("hook", "prompt", cwd=root, stdin=self.stdin_of(root, path, "p-a", 120),
                               now=stamp(120) + "Z", CLAUDE_CODE_ENTRYPOINT="cli", PA_NO_LAUNCHD="1")
        blocks = self.blocks([(code, out)])
        self.assertEqual(len(blocks), 1)
        receipts = self.receipts_of("LH-D2")
        self.assertEqual(len(receipts), 1)
        self.assertEqual(blocks[0], HEAD + receipts[0]["marker"] + "\n\n" + line)
        self.assertEqual(self.deliveries_of("LH-D2"), [{"chain": SID, "cycle": 1, "form": "full", "hook": "prompt"}])

        # The next message with no new change: nothing printed, no new receipt. That is not a lost race.
        code, out, _ = self.pa("hook", "prompt", cwd=root, stdin=self.stdin_of(root, path, "p-b", 180),
                               now=stamp(180) + "Z", CLAUDE_CODE_ENTRYPOINT="cli", PA_NO_LAUNCHD="1")
        self.assertEqual((code, out), (0, ""))
        self.assertEqual(len(self.receipts_of("LH-D2")), 1)
        self.assertEqual(self.events("prompt_skipped"), [])
        self.assertEqual([e.get("result") for e in self.events("hook") if e.get("event") == "prompt"],
                         ["printed", "empty"])


if __name__ == "__main__":
    unittest.main()
```
