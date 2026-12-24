# Contract: retry a chat part when the model gives no answer (`pa` binary, f41-model-retry)

Version 1 of 2026-12-23. The code was read at commit 5e93e05 (`main`, after f15). The design is `design.md` of f41 with the rulings R1 to R10 and R7b and its section "Settled after the contract draft" (a timeout after a full envelope with output tokens is a bad answer; the tokens of a failed call count; a merge keeps the later `not_before`; the patch of the released S5 tests is the first commit; step 1 adds the proof tests of older fixes).

This contract is for two roles that cannot see the work of the other role: the test author and the builder. Part 1 fixes the scope, the harness, the rulings and the clauses. Part 2 is an extract, word for word, of the low-level design (LLD) and of the released contracts that the clauses use. Part 3 is the text of the runner, of the shared helper and of the visible example test.

If Part 1 and Part 2 disagree, Part 1 wins, but only on the points that section 6 lists. On every other point the LLD wins. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line.

# Part 1. This work

## 1. Scope

`pa` is the binary after f15 (`CGO_ENABLED=0 go build ./cmd/pa`). The work has two steps.

**Step 1 (R10): the output limit works.** At most 1,048,576 bytes of the stdout of a model call are kept, and a program that writes more is a failed call (decision D34 of s5-distiller). Before this work the limit never held. The gate of step 1 is one Go test, written before the build (clause F41-O). Step 1 also adds five Go tests, in four files, that prove four older fixes (clause F41-R); they are written before the build too, and they pass before and after this work. Step 1 is not blind.

**Step 2 (R1 to R9, R7b): no answer and bad answer.** Before this work every failed model call of a distill job counts as a failure, and 2 failures at one offset skip the window for good (LLD 7.7 "Distill failure"). A usage limit or a lost network counts too. Step 2 splits a failed call into two classes:

- **no answer**: the model could not be reached. The job goes back to the queue and the same part is tried again later;
- **bad answer**: the model did answer, but the call failed. The rule before this work stays.

Step 2 has a blind gate. The clauses F41-A to F41-N, F41-P and F41-Q belong to it.

**Terms.**

- A **call**: one run of the model program for one piece of a distill job (LLD 7.4).
- The **envelope** of a call: its stdout, when the stdout without leading and trailing white space is exactly one JSON object (LLD J.3). `out` is the number `usage.output_tokens` of the envelope, and 0 when `usage` or `output_tokens` is absent.
- A **failed end**: the exit code is not 0, or the timeout passed and the process group was killed.
- A **success**: exit 0, an envelope, `is_error` false, and a `result` that is not non-JSON (S5 ruling R14). This is the success of the released contract (S5-4D, S5-5G).
- The **offset** of a session: `sessions.distill_off`. The **failure columns**: `distill_fail_off` and `distill_fails`.
- A **waiting job**: a `jobs` row of type `distill` with `status` `queued` whose `result` starts with `no_answer:`. Its **count** is the `<n>` of the result, and its **first time** T1 is the `<time>` of the result (B3).
- A **plain job**: a claimable distill job that is not a waiting job.
- P is the `PA_NOW` of a drain. `P + x` is x seconds after P.
- A value is **empty** when it is NULL, the empty string or absent.

**Not in this work** (design "Not doing").

- A timer that starts a drain. A hook that queues a job, and `pa nightly`, start it, as for the daily cap.
- Reading the text of an error of the model program.
- A new store column, a new table, a new command or a new environment variable.
- The `PATH` of the nightly job (f40) and the quote text (f44).
- A change of what a success stores (S5-5A to S5-5I), of the daily cap (S5-6A to S5-6G), of the queue rule for a trigger or of the queue limit.

## 2. Harness and clock (step 2)

- Each test has its own temp folder T. Each `pa` run gets a full, explicit environment: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>`, `PA_TZ=UTC` (or the zone of the test), `PA_NO_SPAWN=1`, `PA_NO_LAUNCHD=1`, `PA_EMBED_URL=http://127.0.0.1:9`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `PA_CLAUDE_BIN=<the stub>`, and `PATH` = a folder of T that holds a trap program named as the real model CLI, then the caller's `PATH`. A call of the trap fails the test. Each hook run also has `CLAUDE_CODE_ENTRYPOINT=cli`.
- No test calls a real model, the network, launchd, the real `~/.claude`, `~/.local` or `~/Library/LaunchAgents`. Every gate costs $0.
- `PA_NO_SPAWN=1` is set in every run of every test of this work. A test starts each drain itself with `pa job run --drain`.
- Every subprocess call has a timeout. No test uses `pkill`, `killall` or a pattern. A test that makes the stub wait stops the stub and its child by their process ids in its cleanup, as the released S5-4F tests do.
- Python 3 standard library only. The binary is the file that `PA_BIN` names. No test builds it.
- The mode is `live` in every test (the test writes `config.json` before the first `pa` run).
- **Clock (B2).** The clock of a process is a time C with `PA_NOW` ≤ C ≤ `PA_NOW` + 300 s. A test compares a stored time with a range, never with one instant, except a local midnight (B6).
- A test of a timeout sets `PA_DISTILL_TIMEOUT_S=2` (S5 ruling R2: the variable holds under a scratch root only).
- A setup call is checked for its exit code only. Each drain exits 0 and prints nothing on stdout, also when a call gives no answer.
- A test reads only rows that it made, by their key (job id, session id).
- A test that checks the form of a stored value uses `re.fullmatch` (or `\Z`), never `$`: `$` also matches before a line end at the end of the value.
- The hidden tests take 150 s or less of wall time in total at a normal load. At most 5 tests use a timeout.

**Hidden runner.** `run_f41.py`, in the form of `run_f39.py`. Usage: `run_f41.py 2`. The test files are `test_m2_*.py` in the folder of the runner. It prints `PASS: <name>` or `FAIL: <name>` per test and no assertion text. The shared helper is `f41_helper.py` in the same folder. It may copy `S5Case`, the stub and the functions of `tests/pa/s5_contract/s5_helper.py` (the stub there has the plan keys `raw`, `exit`, `is_error`, `result`, `usage`, `cost`, `sleep`, `wait`, `child`, `sql` and `hooks`), and `F41Case` of the example test. The stub of the example has one more key, `after`: the seconds that the stub waits after it wrote and flushed its stdout.

## 3. Rulings

### 3.1 Rulings of the design (R1 to R10 and R7b)

- **R1. No answer** = the call ended with no envelope that has `out` > 0. This holds for a timeout, a program that does not start, empty stdout, stdout that is not one JSON object, and an envelope with `out` = 0 and (`is_error` true, exit not 0, or a non-JSON `result`: with 0 output tokens the text is from the program, not from the model). The stdout decides, also after a timeout or an exit code that is not 0: a full envelope with output tokens is an answer.
- **R2. Bad answer** = a failed call with an envelope that has `out` > 0 (exit not 0, or `is_error` true), more than 1 MiB of stdout, which is checked first, also before R3, or a non-JSON `result` (7.5). The rule before this work stays: the job ends `failed`, `distill_fails` + 1, and a skip at 2.
- **R3. A success is not touched.** Exit 0, `is_error` false and an empty `result` is a success, also with `out` = 0.
- **R4. Retry.** After no answer the same job row goes back to `queued` in one fenced transaction. `not_before` = the end time of the call + 15 min, then + 1 h, then + 4 h, then the next local midnight (`PA_TZ`) each time. `attempts` loses the increment of this claim. The call stays counted in `jobs.calls` and in the cap day. The fence then depends on `pid` alone.
- **R5. Count.** `jobs.result` holds `no_answer:<n>:<time of the first one>` while the job waits. The time is UTC with milliseconds. It goes back to NULL when the offset moves.
- **R6. Give up.** If the call ends 7 days or more after the first no answer, and it is at least the 5th no answer in a row (the count before the call is 4 or more), the piece of that call is given up: `distill_off` moves to the end of that piece, the job ends `failed`, and `distill_skip` is logged with `why` `no_answer`. If window bytes remain after the piece, a job with trigger `continue` and no count is queued in the same transaction (by the queue rule of 7.7: when a queued row of the session exists, the trigger joins it). The skip of R2 logs `why` `bad_answer`.
- **R7. Stop the drain.** After no answer, also at the give-up of R6, the drain claims no other distill job, and goes on with the other types. `job_drain` has `why` `no_answer`.
- **R7b. Order.** A waiting job is claimed after all plain jobs.
- **R8. Log.** One `distill_retry` line: `job_id`, `sid`, `n`, `not_before`.
- **R9. One queued row for each session.** A new trigger joins the waiting job and keeps its `not_before`. A hook can insert a second row while the call runs. When the job then goes back, it takes the triggers of that row, keeps its count, and the other row ends `dropped` with `merged:<id>`, in the same transaction. When a job with a count returns after an expired lease, the row with the count stays too.
- **R10. The output limit works** (step 1). At most 1 MiB of stdout is kept, and more is a failed call. The buffer goes into a named field, so that `ReadFrom` is not promoted.

### 3.2 Added rulings (B1 to B11)

B3, B4, B5, B7 and B9 are confirmed by the design owner as far as they agree with `design.md`; they are written here in the form that agrees. The design accepts the merge values of B10 ("Settled after the contract draft"). B11 holds the other settled points.

**B1. Rows that a test may write.** The rows of S5 ruling R3 (`jobs`, `cap_days`, and the named `sessions` columns). In addition a test may seed a waiting job: a queued distill row with `result` in the form of B3, a `not_before`, `calls` = the count or more, and `attempts` 0. A test may seed a running row with such a `result`, a `pid`, `started_at`, `attempts` ≥ 1 and an expired lease. A test may seed a queued `scan` row as the released S5 work 2 tests do (`type` `scan`, the `sid` of a session, `trigger` `["pre_compact"]`). For F41-P a test may let the stub insert a queued distill row of the session of the running job during its call (plan key `sql`): this is the row that a hook of the chat inserts while a call runs. A hook cannot run inside the stub, because `PA_DISTILLER=1` stops it (S5-4G).

**B2. The end time of a call.** It is a clock value E of the drain: P ≤ the claim time ≤ E ≤ P + 300 s. Each time that this work stores (`not_before` of the steps 1 to 3, the first time T1) is read from the drain clock after the call ended.

**B3. The form of the count.** `jobs.result` of a waiting job is exactly `no_answer:<n>:<T1>`: `<n>` is the count in decimal digits with no leading zero, n ≥ 1; `<T1>` is the end time of the call of the first no answer, in the UTC millisecond form of every stored time (`2026-12-02T10:00:30.412Z`). T1 does not change while the count grows. A `result` that is NULL, or that does not have this form (also `merged:<id>`), is a count of 0. Writers of the two columns (read at 5e93e05): before this work `jobs.result` has one writer, the merge of S5-1E, which writes `merged:<id>` into the row that it drops; every other row has NULL. `jobs.not_before` has one writer, the daily cap, which writes the next local midnight in the UTC millisecond form; every other row has NULL. This work adds the count and the merge of B10 to `result`, and the steps of B6 and the merge of B10 to `not_before`. No other command changes either column, and a row that ended keeps what it had: a test reads `result` and `not_before` only where a clause names them.

**B4. Order of the checks of one call.**

1. More than 1,048,576 bytes of stdout: a bad answer, whatever the exit code and whatever the bytes are.
2. Else no envelope: no answer, whatever the end of the process.
3. Else an envelope with `out` > 0: with a failed end or `is_error` true, a bad answer. With exit 0 and `is_error` false the released rules hold: a non-JSON `result` is a bad answer, every other `result` is a success.
4. Else an envelope with `out` = 0: with a failed end, `is_error` true or a non-JSON `result`, no answer. Else (exit 0, `is_error` false, a `result` with no counted line or with a JSON line) a success.

**B5. Tests of the limit in step 2.** A stdout of 2,097,152 bytes or more, and never a size between 1,000,000 and 1,100,000 bytes. The edge of the limit is in the Go test of step 1.

**B6. The steps.** Let n be the count after this no answer. n = 1: `not_before` = E + 900 s. n = 2: E + 3,600 s. n = 3: E + 14,400 s. n ≥ 4: the next local midnight of E (S5 ruling R16: the first instant after E at which the time in `PA_TZ` is 00:00:00), in the UTC millisecond form. A test of a midnight step uses a P that is not in the 300 s before a local midnight, so the value is one instant.

**B7. `why` of `job_drain`.** The first that applies: `limit`, `capped`, `no_answer` (a distill job went back for no answer, or was given up under R6), `no_program`, `empty`. This puts `no_answer` into the list of S5 work 2 ruling A5 (c). `claimed` counts every claim of the drain, of every type, also the claim of the job that went back.

**B8. A job that goes back has not ended.** It gets no `ended_at` and logs no `job` line (as a job that goes back for the cap). The columns `pid`, `started_at`, `lease_until`, `window_from` and `window_to` of a waiting job are not tested.

**B9. Waiting jobs among themselves.** Two claimable waiting jobs are claimed in the order of LLD 7.7 (oldest `not_before` first). Plain jobs keep the order of 7.7 among themselves. R7b orders distill jobs only: no test reads the order of a waiting job and a `scan` or `guard_line` job.

**B10. The merge of R9.** J is the job that goes back or returns, and K is a queued distill row of the same (type, project, sid). After the merge: J is the only queued distill row of the session; the `trigger` list of J is its own list, then each name of K that the list does not hold, in the order of K (S5 ruling R5); K has `status` `dropped`, `result` `merged:<id of J>` and an `ended_at`. J keeps its `result` and gets the `not_before` of its own case (the step of B6 when it goes back; its old value when it returns after an expired lease). When K has its own `not_before` and that time is later, J gets the time of K: the merge keeps the later time. No product writer makes such a K next to a running J (a hook inserts a row with `not_before` NULL, and the cap cannot claim K while J runs), so only a seeded row reaches this rule. K gets its `ended_at` from the drain clock. The released merge of S5-1E does not change for a returning job with a count of 0: it is merged into K and ends `dropped`.

**B11. Settled by the design after draft 2.**

- (a) A timeout after a full envelope with `out` > 0 is a bad answer, because the call did not end well (F41-A row 19).
- (b) The tokens and the cost of a failed call count in the job row and in the cap day when the stdout reports them, because they were spent (F41-Q). This holds for a bad answer and for no answer, also with a failed end. A stdout over the limit of 1 MiB reports nothing: the kept part is no envelope.
- (c) A merge of R9 keeps the later `not_before` (B10).
- (d) The patch of the three released S5 tests and of the S5 contract text is the first commit of this work. It lands before the gate tests are frozen (D-5).
- (e) Step 1 adds the proof tests of older fixes (F41-R).

## 4. Clauses

Each clause is a black-box behaviour of the `pa` binary, except F41-O. "The drain" is `pa job run --drain`. The session of a test has 1,000 or more open bytes and one piece, unless the clause says more. NA, BAD and OK name the three classes.

- **F41-A. The class of a call.** One queued job, one call, the stub of the row. NA gives the state of F41-B, BAD the state of F41-F (first failure), OK a job that ends `done` with the offset at `window_to`.

  | # | End of the stub | stdout of the stub | Class |
  |---|---|---|---|
  | 1 | exit 0 | empty | NA |
  | 2 | exit 3 | empty | NA |
  | 3 | exit 0 | `not json` | NA |
  | 4 | exit 0 | `[]` | NA |
  | 5 | exit 0 | two envelopes, on two lines | NA |
  | 6 | exit 0 | envelope, `is_error` true, `out` 0 | NA |
  | 7 | exit 0 | envelope, `is_error` true, `usage` with no `output_tokens` | NA |
  | 8 | exit 0 | envelope, `is_error` true, no `usage` | NA |
  | 9 | exit 3 | envelope, `is_error` false, `out` 0 | NA |
  | 10 | exit 3 | envelope, `is_error` true, `out` 0 | NA |
  | 11 | exit 0 | envelope, `is_error` false, `out` 0, `result` of only prose | NA (R1) |
  | 12 | timeout of 2 s | nothing (the stub starts a child and waits) | NA; the stub and its child are gone within 20 s (S5-4F) |
  | 13 | timeout of 2 s | the first 40 bytes of an envelope, flushed, then the stub waits | NA |
  | 14 | no start | `PA_CLAUDE_BIN` names an executable regular file whose first line is `#!/nonexistent/interpreter` | NA; `jobs.calls` is 1 |
  | 15 | exit 3 | envelope, `is_error` false, `out` 4107 | BAD |
  | 16 | exit 0 | envelope, `is_error` true, `out` 4107 | BAD |
  | 17 | exit 3 | envelope, `is_error` true, `out` 1 | BAD |
  | 18 | exit 0 | envelope, `is_error` false, `out` 4107, `result` of only prose | BAD (S5-5G) |
  | 19 | timeout of 2 s | a full envelope with `out` 9 and `is_error` false, flushed, then the stub waits (key `after`) | BAD (B11 (a): the envelope is an answer, and the call did not end well) |
  | 20 | exit 0 | 2,097,152 bytes `x` | BAD (R2, B4 case 1) |
  | 21 | exit 0 | a valid envelope of more than 2,097,152 bytes: `is_error` false, `out` 7, `result` = 2,097,152 spaces | BAD (R2: checked before R3) |
  | 22 | exit 0 | envelope, `is_error` false, `out` 0, empty `result` | OK (R3) |
  | 23 | exit 0 | envelope, `is_error` false, `out` 0, `result` = one valid `task` line | OK; the line is stored as S5-5C |

  A path with no file in `PA_CLAUDE_BIN` is not row 14: the drain then claims no distill job (S5 work 2, W2-1F, `why` `no_program`).

- **F41-B. No answer: the job waits.** A queued job with `attempts` a, `calls` c and count 0 is claimed by a drain with clock P, and its call gives no answer. After the drain:
  - the job row: `status` `queued`; `attempts` = a; `calls` = c + 1; `ended_at` NULL; `not_before` in the range P + 900 s to P + 1,200 s; `result` = `no_answer:1:<T1>` with T1 in the range P to P + 300 s;
  - the session: the offset and the failure columns are the values of before the drain. This holds for a session with `distill_fails` 0 and for one with `distill_fails` 1 and `distill_fail_off` = the offset;
  - no `entries` row and no `sources` row is written; the folder `PA_HOME/tmp/distill-<job id>` does not exist;
  - `cap_days.calls` of the day of the call is 1 higher (R4).
- **F41-C. The steps.** Each row is one drain with a call that gives no answer, on a waiting job (seeded as B1, or made by earlier drains of the test) whose `not_before` is not after P. T1 of the result does not change.

  | Count before | `PA_TZ` | P | Count after | `not_before` after |
  |---|---|---|---|---|
  | 1 | UTC | any | 2 | P + 3,600 s to P + 3,900 s |
  | 2 | UTC | any | 3 | P + 14,400 s to P + 14,700 s |
  | 3 | UTC | `2026-12-02T15:00:00Z` | 4 | `2026-12-03T00:00:00.000Z` |
  | 4 | UTC | `2026-12-03T00:00:00Z` (T1 less than 7 days before) | 5 | `2026-12-04T00:00:00.000Z` |
  | 3 | `Asia/Kolkata` | `2026-12-02T19:00:00Z` | 4 | `2026-12-03T18:30:00.000Z` |
  | 9 | UTC | `2026-12-05T12:00:00Z` (T1 less than 7 days before) | 10 | `2026-12-06T00:00:00.000Z` |

  One test makes the counts 1 to 4 with four drains of one job and no seeded `result`: each drain has a P that is later than the `not_before` of the drain before, and the `attempts` of the row is 0 after each of them.
- **F41-D. The wait and the next try.** (1) A drain with P before the `not_before` of a waiting job does not claim it: the row does not change and the stub is not called. (2) A drain with P at or after `not_before` claims it (`attempts` + 1) and calls the stub with the same piece: the `stdin` of the call is byte for byte the `stdin` of the call that gave no answer, when the transcript and the active entries did not change. (3) When that call succeeds, the job ends `done` with `ended_at`, `result` NULL, `calls` = the sum over its claims, and one `job` line with `status` `done`; the offset is `window_to`, `distill_fails` is 0; a valid `decision` line of the result becomes one entry as S5-5A.
- **F41-E. Pieces.** A window of 3 pieces (released helper `bulk(3)`). E1 is the end offset of piece 1.
  - The stub answers call 1 and gives no answer at call 2: the job waits as F41-B with `calls` 2; the offset is E1; the failure columns are as after a success (`distill_fails` 0).
  - The same on a waiting job with the count 3 and an old T1: the good piece 1 moved the offset, so the count starts again: the `result` is `no_answer:1:<T1>` with T1 in the clock range of this drain, and `not_before` is the 15 minute step.
  - No answer at call 1 of that waiting job (count 3) gives the count 4 and the midnight step: the offset did not move.
  - At the next claim after a no answer at call 2, `window_from` is E1, and with answers for the rest the job ends `done` with the offset at `window_to`.
- **F41-F. A bad answer keeps the released rule.** (1) First bad answer of a plain job whose `not_before` is NULL: the job is `failed` with `ended_at`, `attempts` 1, `calls` 1, `not_before` NULL; `distill_fail_off` = the offset and `distill_fails` 1; no `distill_retry` line; the `job_drain` line has `why` `empty`. (2) A bad answer of the next job at the same offset skips the window: the offset is `window_to`, `distill_fails` 0, one `distill_skip` line. (3) No answer does not count as a failure and does not clear one: bad answer, then no answer, then (after `not_before`) a bad answer of the waiting job at the same offset skips the window with one `distill_skip` line. (4) A bad answer of a waiting job ends it `failed` with `ended_at`; its `result` is then not tested. (5) After a bad answer the drain goes on: a plain job of another session gets its call in the same drain.
- **F41-G. Give up after 7 days.** A waiting job with T1 = `2026-12-02T10:00:10.000Z`, a count of 4 or more and a `not_before` that is not after P. The window has one piece, unless the case says more.
  - P = `2026-12-09T10:00:10Z` (T1 + 7 days) and no answer: the job ends `failed` with `ended_at`, `attempts` + 1, `calls` + 1 and `result` NULL; the offset is `window_to` and `distill_fails` is 0; the log has one `distill_skip` line with `sid`, `window` `<offset before>-<offset after>` and `why` `no_answer`, one `job` line with `status` `failed`, and no new `distill_retry` line; no queued distill row of the session is left.
  - **At least 5 tries.** T1 is 8 days before the call. With a count of 1 before the call (the row has `calls` 7, so the tries count from `result` only) the job waits: count 2, the 1 hour step, the same T1, the offset does not move and no `distill_skip` line is logged. With a count of 3 it waits with the count 4 and the midnight step. With a count of 4 it is given up.
  - **One piece only.** A window of 3 pieces (`bulk(3)`), a count of 4 and no answer at call 1. The stub has exactly 1 call; the job ends `failed`; the offset is E1, the end of piece 1, and not `window_to`; the `distill_skip` line has `window` `0-<E1>`. The session has exactly one queued distill row: a new job with the trigger `["continue"]`, `attempts` 0, `calls` 0, `result` NULL and `not_before` NULL. The next drain claims it with `window_from` E1, and with a stub that answers, its calls read the pieces 2 and 3 and the offset ends at the end of the transcript.
  - **A chat that grows during the wait.** The transcript has one piece when the job is seeded (or made by a drain). Then records of 2 more pieces are added, and the 5th no answer comes after 7 days. The offset moves to the end of the piece of that call only, and a later drain with a stub that answers reads every later record: a text mark in the last added record is in the `stdin` of a call.
  - That drain stops for distill jobs (R7). A plain job comes before a waiting job (R7b), so the job that the stop holds back is a second waiting job: session B has a waiting job with a later `not_before` that is not after P, a count of 1 and a T1 less than 7 days before P, and a queued `scan` job. After the drain the stub has exactly 1 call, the job of B is unchanged (`queued`, `attempts` 0, the same `calls`, `result` and `not_before`), the `scan` job is `done`, and the `job_drain` line has `why` `no_answer`.
  - P = `2026-12-09T09:50:00Z` (610 s earlier; the row has `created_at` `2026-11-25T10:00:00.000Z`, so the 7 days count from T1 only) and no answer: the job waits again (F41-C, count + 1) and the offset does not move.
  - P = `2026-12-09T10:00:10Z` and a success: the job ends `done` as F41-D. The 7 days end a job only at a call that gives no answer.
  - After the give-up, a later trigger of the session queues a new job; a no answer of that job gives the count 1.
- **F41-H. The daily cap.** `distill_daily_cap` 1, no call counted today.
  - A drain at `2026-12-02T10:00:30Z` whose call gives no answer: the job waits as F41-B (the 15 minute step), `cap_days.calls` of `2026-12-02` is 1, the log has no `distill_capped` line and the `job_drain` line has `why` `no_answer`.
  - A drain at `2026-12-02T10:25:00Z`: the job goes back for the cap as S5-6D: `not_before` `2026-12-03T00:00:00.000Z`, `attempts` 0, `calls` 1, the `result` unchanged, no call, one `distill_capped` line, `why` `capped`.
  - A drain at `2026-12-03T00:00:05Z` with a stub that answers: the job ends `done`, and `cap_days.calls` of `2026-12-03` is 1.
  - With the default cap, a no answer and a later success of the same job on one day give `cap_days.calls` 2.
- **F41-I. The log.** Each call that sends a job back for no answer logs exactly one `distill_retry` line with `job_id`, `sid`, `n` (a number, the count after the call) and `not_before` (the string of the row). A bad answer, a success, a give-up and a claim at the cap log none. A `distill_skip` line has `why` `bad_answer` (F41-F) or `no_answer` (F41-G), and `sid`. The stdout of a call is never in `events.jsonl`: with the stdout `zq41-mark not json` the log does not hold `zq41-mark`.
- **F41-J. A trigger joins the waiting job (R9).** A waiting job with a `not_before` after the clock, and 1,000 or more open bytes. Each of these leaves exactly one distill row for the session, appends the trigger name to its list when the list does not hold it, and leaves `status`, `not_before`, `result`, `attempts` and `calls` unchanged: a PreCompact hook; a SessionEnd hook; a key moment (4,000 or more open bytes; a PostToolUse event of Bash with the command `git commit -m x`, as in the released S5-2B test); `pa nightly --no-backup` with `last_hook_at` more than 24 hours before the clock (trigger `nightly`). No call is made. A drain after `not_before` claims the job, and its `job` line has the full trigger list.
- **F41-K. The drain stops for distill jobs (R7).** Sessions A and B. Job 1 (A, the older `created_at`) and job 2 (B) are plain jobs, and job 3 is a queued `scan` job of B. The stub gives no answer.
  - After the drain: the stub has exactly 1 call; job 1 waits (F41-B); job 2 is unchanged (`queued`, `attempts` 0, `calls` 0, `not_before` NULL); job 3 is `done`; the last line of the log is `job_drain` with `claimed` 2 and `why` `no_answer`.
  - A second drain 60 s later claims job 2 and makes exactly one more call.
- **F41-L. The order (R7b).** Job 1 is a waiting job of session A (count 1, `not_before` before P, the oldest `created_at`). Job 2 is a plain job of session B. Job 3 is a plain job of session C with a `not_before` before P.
  - With a stub that answers each call, the `job` lines are in the order 3, 2, 1.
  - With a stub that answers call 1 and gives no answer at call 2, and jobs 1 and 2 only: job 2 ends `done`, and job 1 waits with the count 2. A part that never answers does not take the call of another chat.
- **F41-M. Lease and fence.**
  - During a call, another writer changes the running row with one of the three statements of S5-1J (`attempts` + 1; `pid` + 1; `status` `queued` with a `not_before`), and the call then gives no answer. After the drain the row is exactly the row after that statement (`jobs_after` of the stub): `calls`, `result`, `not_before`, `attempts` and `status` did not change again; the offset and the failure columns did not change; the log has one `lease_lost` line with the `job_id` and no `distill_retry` line. The `pid` variant has the same `attempts` value as the job: the fence holds on `pid` alone. The released test `test_S5_1J_pid_changed_during_the_call_stops_the_job` (`tests/pa/s5_contract/test_j4_call.py`) shows the same for a call that succeeds.
  - A running row with `result` `no_answer:2:<T1>`, an expired lease, `attempts` 2 and no queued row of its session: the drain returns it and claims it (S5-1E), and its call gives no answer. The row then waits with the count 3, the same T1, the 4 hour step and `attempts` 2.
  - The same row with `attempts` 3: it becomes `failed` with `ended_at` (S5-1E), the stub is not called, the offset does not move and no `distill_skip` line is logged.
- **F41-N. The released suites.** After the hidden tests the gate of step 2 runs every released suite (S1 to S4, notes, f4, f6, f7, f9, f10, f15, f19, f28, f39, S5 and S5 work 2) and twelve Go tests by name (`TestF41OutputLimit`, the five tests of F41-R, `TestF39LostRace` and the five named tests of S5 work 2), and fails when the number of distinct names that pass is not 12. The builder does not edit a released test or a Go test of step 1. Three released S5 tests state the old rule; the first commit of this work changes them (section 6, D-5).
- **F41-O. The output limit (step 1, Go).** The file `internal/cli/f41_limit_test.go` holds `TestF41OutputLimit`. It is written before the build and the builder does not edit it. The gate of step 1 runs it by name with the five tests of F41-R and eight released Go tests of the distiller (`TestSEC7_2` to `TestSEC7_7`, `TestI6`, `TestI10`) and fails when the number of distinct names that pass is not 14. The test has five cases:

  | Case | What runs | It must hold |
  |---|---|---|
  | no way around the limit | – | a `*capBuffer` has no `ReadFrom` method (`io.ReaderFrom`) |
  | kept size | a real program (`/bin/sh` with `head` and `tr`) writes 2,101,473 bytes `x` into a `capBuffer` with `max` = `maxCallOut` | `Len()` is 1,048,576, `over` is true, and the kept bytes are the first bytes |
  | one byte over | the program writes 1,048,577 bytes | `Len()` is 1,048,576 and `over` is true |
  | at the limit | the program writes 1,048,576 bytes | `Len()` is 1,048,576 and `over` is false |
  | failed call | a drain whose model program prints a valid envelope of more than 2 MiB (`is_error` false, 7 output tokens, a `result` of spaces) with exit 0 | the program ran once; the job is `failed` with `calls` 1; `distill_off` is 0 and `distill_fails` is 1 |

  The builder keeps these names of `internal/cli/distillcall.go`: the constant `maxCallOut` (1,048,576), the type `capBuffer` with the fields `max` and `over` and the methods `Write`, `Len() int` and `Bytes() []byte`. The program is never stopped by a full buffer: `Write` reports every byte as written. On the code at 5e93e05 the first, second, third and fifth case fail.
- **F41-P. One queued row for each session (R9, B10).**
  - **At the way back.** Job J (trigger `["pre_compact"]`) is claimed; during its call a queued row K of the same session is inserted (trigger `["session_end"]`, B1); the call gives no answer. After the drain: J waits as F41-B and its `trigger` is `["pre_compact","session_end"]`; K is `dropped` with `result` `merged:<id of J>` and an `ended_at`; the session has exactly one queued distill row. A drain 60 s later makes no call. The log has exactly one `distill_retry` line.
  - With a K whose trigger is `["pre_compact"]`, the list of J does not change, and K is `dropped` in the same way.
  - **At the return of an expired lease.** A running row J with `result` `no_answer:2:<T1>`, an expired lease, `attempts` 2 and a `not_before` before P, and a queued plain row K of the same session (trigger `["session_end"]`). The stub answers. After the drain: K is `dropped` with `result` `merged:<id of J>`; J was claimed and ended `done`, with `attempts` 3 and `result` NULL, and its `job` line has the trigger list of J and K; the stub has exactly 1 call.
  - The same with a stub that gives no answer: J waits with the count 3 and the same T1, `attempts` 2, and K is `dropped`.
  - A returning row with a count of 0 and a queued row K keeps the released rule (S5-1E): the returning row is `dropped` with `merged:<id of K>`.
  - **The later time (B10, B11 (c)).** At the way back, with a K whose `not_before` is `2026-12-03T00:00:00.000Z` and a drain at `2026-12-02T10:00:30Z` (count 1): J waits with `not_before` `2026-12-03T00:00:00.000Z`, and the `distill_retry` line has that string. With a K whose `not_before` is before the 15 minute step of J, J has the 15 minute step.
- **F41-Q. The tokens of a failed call (B11 (b)).** I is the sum of `input_tokens`, `cache_creation_input_tokens` and `cache_read_input_tokens` of the envelope, O is `out`, and C is `total_cost_usd`. After a call of the rows 6, 9, 10 (no answer) and 15, 16, 17, 19 (bad answer) of F41-A, on a job with no call before and a cap day with no call before: `jobs.tokens_in` = I, `jobs.tokens_out` = O, `jobs.cost_usd` = C, and `cap_days.tokens` of the day of the call = I + O. With the default stub that is I = 14,846 and C = 0.0049; row 15 gives O = 4,107 and `cap_days.tokens` 18,953. A second call of the same job adds its values to the three columns. The rows with no envelope and the rows 20 and 21 are not tested for these columns.
- **F41-R. Proof tests of older fixes (step 1, Go).** Five tests in four files of `internal/cli`, written before the build. The builder does not edit them. Each passes on the code at 5e93e05 and after each step; the gate of step 1 and the gate of step 2 run them by name.

  | File | Test | It must hold |
  |---|---|---|
  | `proof_f70_test.go` | `TestProofF70ContextOneLine` | an active entry whose text holds CR LF and then `- FAKE-R1 [rule] …` gives one context line in the stdin of the model call |
  | `proof_f70_test.go` | `TestProofSaveSecretRefused` | `pa save` with a key in `--text`, `--why`, `--quote` or `--labels` exits with a code that is not 0 and prints `secret:`; the output and every regular file under `PA_HOME` hold no key; a save with no key before it is stored |
  | `proof_f132_test.go` | `TestProofF132ContinueDropLogged` | with 200 queued jobs, the continue step of a distill job logs one `job_drop` line with the `sid`, for a dropped key-moment job (and adds the continue job) and for a dropped continue trigger (and adds none) |
  | `proof_f28_test.go` | `TestProofF28MalformedTsWithAWaitingJob` | a guard block with the `ts` `not-a-time` is refused, with and without a queued `guard_line` job of the project |
  | `proof_f26_test.go` | `TestProofF26ReplayBetweenTheReads` | an item that a spool replay moves to the store just before or just after the store read of the recheck is seen as delivered (`errLost`, the item in `lost`) |

  They use the helpers of `s5_cover_test.go`, `s5w2_cover_test.go`, `s5w2_gate_test.go` and `f28_cover_test.go`, so these four files are frozen in both steps. The builder keeps the signature `distillPieces(db *sql.DB, j *job, project sql.NullInt64) error` and the field `job.more`: with no pieces and `more` true it runs the continue step only. Known limit (design): a key that a line break splits is not found (f53); no test here covers it.

## 5. What is NOT tested

- A real model call, real hooks of a live chat, launchd, the real `~/.claude`. What the real program prints at a usage limit or with no network (design: not verified; it waits for the pilot).
- **"One fenced transaction" (R4) and "in the same transaction" (R9).** A command sees the state after the commit only. F41-M shows the fence. The reviewer reads the code for the rest.
- An envelope whose `output_tokens` is not a number, or is negative; the stdout `{}`; a `result` that is not a string.
- A timeout after a full envelope with `out` = 0, and a stdout over the limit together with a timeout.
- The tokens and the cost of a call with no envelope, and of a stdout over the limit (F41-A rows 20 and 21).
- The `why` of the `job_drain` line of a drain that lost a lease (F41-M).
- The `result` and `not_before` of a waiting job that a bad answer ended (F41-F (4)).
- Two queued rows of one session that both have a count; a merge at the return of an expired lease when K has a `not_before`; the return of a row with a count and `attempts` 3 while a queued row K exists.
- The order of a waiting job and a job of another type; three or more waiting jobs; two drains at the same time with a waiting job.
- A `continue` job that waits; a job with no `sessions` row; an empty job (S5 ruling R4) with a count.
- A change of `PA_TZ` or of the zone rules between two tries; a zone with a change of the clock on the night of the test.
- The window of a skip after 2 bad answers when the window has more than one piece: this work does not change it.
- A queue of 200 jobs at a give-up that queues a `continue` job.
- A queue of 200 jobs with a waiting job (design: the queue limit can drop a waiting job of key moments only; the next trigger starts with the count 0).
- A spawned drain (`PA_NO_SPAWN` not set). S5-2G and S5-2H cover the spawn rule, and this work does not change it.

## 6. Differences from the LLD, and gaps

- The LLD of Part 2 is the text after the approved change (ADR-0012). It agrees with Part 1 on the rulings R1 to R10. D-5 names the released tests that changed.
- **D-5 (released tests).** S5 ruling R13 and the clauses S5-4E and S5-4F state the old rule for "stdout `not json`", "stdout empty" and the timeout. Three tests of `tests/pa/s5_contract/test_j4_call.py` fail on a binary that meets this contract. Commit de70538 of this work replaced them with three tests that hold before and after this work, and added one sentence to R13, S5-4E and S5-4F. F41-A rows 1, 3 and 12 state the new values.
- **Gap G-1.** With no hook and no nightly run, no drain starts, so a waiting job waits longer than its step, and the 7 days end only at a call. For a chat that ended, the retry at night needs f40 (design, risks).
- **Gap G-2.** A part that never answers is tried for 7 days, and at least 5 times, and holds up the later parts of its chat (design, risks).
- **Gap G-3.** A call that gave no answer counts in the daily cap, so an outage can use the cap of the day: at most one call for each drain (R7).

# Part 2. Extract of the LLD (word for word)

From `docs/design/lld.md` as registered for this work (ADR-0012). `[…]` marks text that is left out.

### 2.3 DDL (three tables)

```sql
CREATE TABLE sessions (sid TEXT PRIMARY KEY, chain TEXT NOT NULL REFERENCES chains(chain), pred_sid TEXT,
  transcript TEXT NOT NULL, cwd TEXT NOT NULL, started_at TEXT NOT NULL, ended_at TEXT, last_hook_at TEXT,   -- started_at: 9.7 rule 1; never changes
  interactive INTEGER CHECK (interactive IN (0,1)),              -- NULL = not known yet (4.3)
  distill_off INTEGER NOT NULL DEFAULT 0, distill_fail_off INTEGER, distill_fails INTEGER NOT NULL DEFAULT 0,
  last_key_moment_distill TEXT);
CREATE TABLE jobs (id TEXT PRIMARY KEY,
  type TEXT NOT NULL CHECK (type IN ('distill','scan','index_words','index_meaning','embed_entries','guard_line','chain_repair','export')),
  project_id INTEGER, sid TEXT, trigger TEXT NOT NULL,           -- JSON array of triggers (7.7)
  status TEXT NOT NULL CHECK (status IN ('queued','running','done','failed','dropped')),
  window_from INTEGER, window_to INTEGER, attempts INTEGER NOT NULL DEFAULT 0, lease_until TEXT, pid INTEGER,
  not_before TEXT, calls INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, started_at TEXT, ended_at TEXT,
  tokens_in INTEGER, tokens_out INTEGER, cost_usd REAL, result TEXT);
CREATE TABLE cap_days (day TEXT PRIMARY KEY, calls INTEGER NOT NULL, tokens INTEGER NOT NULL);   -- 7.6
```

### 7.2 When a distill job is due

| Trigger | Due when |
|---|---|
| PreCompact, SessionEnd | transcript size − `distill_off` ≥ 1,000 bytes |
| Key moment | `last_key_moment_distill` empty or ≥ 15 minutes old, and transcript size − `distill_off` ≥ 4,000 bytes |

Distill jobs are queued only for sessions with `interactive = 1` (4.3) and only in `config.mode = "live"`. The queue rule of 7.7 applies (one queued distill job per session). No timer trigger. Recovery of a missed or failed SessionEnd: `pa nightly` queues a distill job (trigger `nightly`) for each such session whose last hook is older than 24 hours, with transcript size − `distill_off` ≥ 1,000 and `distill_fails` < 2.

### 7.3 Input window

The window is fixed at claim (7.7): from `distill_off` to the transcript end at that moment, masked (B.1). The job first runs the scan (4.3) over the window, so its owner inputs are stored. Numbered segments:
- `[S{n}] OWNER typed: …` / `[S{n}] OWNER popup: …` (the window's `owner_inputs` rows, each ≤ 2,000 bytes). Only these can be quoted.
- `[S{n}] CLAUDE: …` (assistant text ≤ 1,500 bytes); `[S{n}] TOOL {name}: …` (input ≤ 200 bytes; for an error also `ERROR: …` ≤ 300 bytes). Other tool results are dropped.
- One call takes ≤ 30,000 bytes of segments. A larger window is cut into consecutive pieces; one job runs at most 3 pieces; `distill_off` moves over finished pieces only. If window bytes remain after 3 pieces, the job ends `done` and queues a new distill job for the session with trigger `continue`.
- Then a context block: the active entries of the session's primary project file and the common file as index lines, newest first, ≤ 6,000 bytes.

### 7.4 Call

```
$PA_CLAUDE_BIN -p --model haiku --output-format json --max-budget-usd 0.05 \
  --strict-mcp-config --mcp-config '{"mcpServers":{}}' --tools "" --setting-sources "" --no-session-persistence
```

stdin = Appendix I prompt + segments + context; cwd = a new empty folder `$PA_HOME/tmp/distill-<job>` (removed after); env adds `PA_DISTILLER=1`; timeout 120 s per call (process group killed). Cost probe B with these flags: 1 turn, no transcript, no settings loaded.
Recursion guard: (1) `--setting-sources ""` loads no user hooks (that hooks do not fire is UNVERIFIED, C9); (2) `PA_DISTILLER=1` makes every `pa hook` exit and log `distiller_guard_hit`; (3) no transcript; (4) the scan and the indexer skip a transcript whose first user record starts with `PA-DISTILLER`. Haiku only.

### 7.5 Output

The `result` text MUST be JSON lines, at most 10 (extra lines are dropped and counted):

```json
{"kind":"rule|decision|task|dead_end","text":"≤300","why":"≤300","quote":"≤300","seg":"S12","priority":"critical|important|normal","scope":"project|all"}
```

- `quote` is required for rule and decision and must be a `norm` substring of the OWNER segment `seg`; else the line is dropped. Its source id is that segment's owner input.
- Each line runs V1 to V6 with origin distiller; the target file is the session's primary project file, or the common file for `"scope":"all"` (4.7); results per 4.8. `changed_chain = 'distiller'`, so every chat of the project (including the source chat) sees hold-0 results once.
- A duplicate of a `pa_save` entry is logged `capture_both` (capture split).
- Invalid lines (also `"scope":"all"` with a kind other than rule or decision) are dropped and counted. A non-JSON result fails the job (7.7).

### 7.6 Daily cap and budget

- Cap: 100 distill calls per cap day (`config.distill_daily_cap`; owner decision Q3). A call counts in the cap day of its start time: before the call, the job adds 1 to `cap_days.calls` of that day in one transaction (and its tokens after the call). Migration Fable-pass calls do not count.
- A job that reaches the cap stops after its current call, goes back to `queued` with `not_before` = the next local midnight, and keeps `distill_off` past the finished pieces. A distill job claimed while the day is at the cap goes back the same way with 0 calls, and its claim does not count in `attempts` (the claim's increment is undone in the same transaction). Log `distill_capped` for both.
- Queue limit 200 jobs. Above it the oldest queued job whose triggers are all key moments is `dropped`; if none exists, the new trigger is dropped. Log `job_drop`.
- Cost at the cap: about $0.49 per day API-equivalent (100 × $0.0049; per-call numbers in C8). Target: ≤ 2% of the weekly plan limit. **Week-1 alert** (owner decision Q3): during the first 7 cap days after the switch, each finished distill job sums `cap_days.tokens` since the switch; when the sum passes `config.usage_alert_share` (0.02) × `config.weekly_limit_tokens` (set from `/usage` before the switch, C8), it creates the `usage` question (4.10) the same day, once, and the status line shows ` · distiller {x}% of week`. Nothing is dropped and the cap does not change automatically; the owner decides with the numbers.

### 7.7 Job runner

- **Queue.** A trigger inserts a job only if no `queued` job of the same (type, project, sid) exists; otherwise it adds its trigger to that job's `trigger` list and changes nothing else (a waiting job keeps its `not_before`). A `running` job does not block an insert.
- **Window.** A distill job's window is fixed at claim: `window_from` = `distill_off`, `window_to` = the transcript size at that moment. Neither is written before the claim.
- **Drain.** A hook that queued a job, and `pa nightly`, spawn one detached `pa job run --drain`, but only if a claimable job exists. A drainer claims jobs one by one until none is claimable or 600 s pass. After a distill call with no answer it claims no other distill job and goes on with the other types; its `job_drain` line then has `why` `no_answer`. If no model program is found, it claims no distill job, so no try, no `attempts` and no call of the cap day is counted (`why` `no_program`).
- **Claim** (one `BEGIN IMMEDIATE`): first, every `running` job with `lease_until < now` goes back to `queued`, or to `failed` when its `attempts ≥ 3`; if a `queued` job of the same (type, project, sid) already exists, the returning job's triggers are merged into it and the returning job ends `dropped` (result `merged:<id>`). If the returning job has a no-answer count, the merge goes the other way: it stays, takes the triggers of the queued job and the later `not_before` of the two, and the queued job ends `dropped`. Then pick a claimable job: status `queued`, `not_before` null or ≤ now, slot free. Order: jobs with `not_before` set first (oldest `not_before`), then oldest `created_at`; a distill job with a no-answer count comes after all other distill jobs. Set `running`, `pid`, `attempts = attempts + 1` (`attempts` changes only here, in the cap undo of 7.6 and in the undo of a no answer), `started_at`, `lease_until = now + 90 s`.
- **Slots** (count `running` jobs with `lease_until ≥ now`): distill ≤ 2 machine-wide and ≤ 1 per session; `index_words`, `index_meaning`, `embed_entries`, `guard_line` ≤ 1 per project each; `scan` ≤ 1 per session; `chain_repair` ≤ 1; `export` ≤ 1.
- **Lease.** The running process renews `lease_until = now + 90 s` every 30 s.
- **Fencing.** Before each model call and inside each store write, the job checks that its row still has status `running`, its `pid` and its `attempts` value. If not (the lease expired and another process claimed it), it stops, writes nothing and logs `lease_lost`.
- **Distill failure.** A failed distill call is one of two classes; the stdout of the call decides (J.3).
  - **Bad answer:** more than 1 MiB of stdout (checked first; at most 1 MiB is kept), a non-JSON `result` (7.5) with `output_tokens` > 0, or an envelope with `output_tokens` > 0 and exit ≠ 0, `is_error` or a timeout. The job ends `failed`. `sessions.distill_fails` counts bad answers with the same `distill_fail_off`; at 2, the window is skipped (`distill_off` jumps over it, log `distill_skip` with `why` `bad_answer`). `distill_fails` goes back to 0 whenever `distill_off` moves.
  - **No answer:** each other failed call: no envelope (also after a timeout, or when a program that was found does not start), or 0 or no `output_tokens`. In one fenced transaction the same job goes back to `queued`, the claim's increment of `attempts` is undone, and `distill_off`, `distill_fail_off` and `distill_fails` do not change. `jobs.result` holds the count and the time of the first no answer, `no_answer:<n>:<time>`; it goes back to null when `distill_off` moves. `not_before` = the end of the call + 15 min, then + 1 h, then + 4 h, then the next local midnight each time. If another `queued` job of the session exists, it is merged into this job as in "Claim". Log `distill_retry`. If the call ends 7 days or more after the first no answer and it is at least the 5th no answer in a row, the piece of that call is given up instead: `distill_off` moves to the end of that piece only, the job ends `failed`, log `distill_skip` with the bytes of the piece as `window` and `why` `no_answer`. If window bytes remain, the same transaction queues a job with trigger `continue`, which starts with no count.
  - The call, and the tokens and cost that the envelope reports, count in the job row and in the cap day (7.6) for both classes. Exit 0, `is_error` false and an empty `result` is a success, also with 0 `output_tokens`.
- **Index locks.** Index jobs also hold `flock` on `recall/<project_key>.lock` (the OS frees it on a crash).

## Appendix D. Log format (`events.jsonl`)

Each line: `{"ts","v","ev","sid","chain","project"}` + fields below. Entry text, quotes and prompts are never logged; only ids, lengths, kinds, reasons. Error traces are masked and cut to 20 lines.

| ev | Fields |
|---|---|
| `job` | `job_id`, `type`, `trigger`, `status`, `attempts`, `ms`, `calls`, `tokens_in`, `tokens_out`, `cost_usd`, `lines_valid`, `lines_invalid` |
| `distill_capped`, `job_drop`, `lease_lost`, `embed_fail` | `job_id` |
| `distill_skip` | `sid`, `window`, `why` (`bad_answer`, `no_answer`) |
| `distill_retry` | `job_id`, `sid`, `n`, `not_before` |

[…]

### G.1 Subcommands

| Command | Arguments | Output (JSON fields or text) | Refusals (exit 1 `reason`) / edges |
|---|---|---|---|
| `job run` | `--drain` or `--id <job>` | log only | – |
| `nightly` | `--no-backup` | log only; steps in order: claim recovery (2.1), spool replay, `chain_repair` queue and drain (9.7 rule 4), question normalisation (4.10), missed SessionEnd distill jobs (7.2), index catch-up and missing entry vectors (`embed_entries`), deferred distiller questions (4.8), backup of every store file, delivery check (5.6), md sync of every file (10.4), level sweep (4.7), view refresh (12.6), purges (`owner_inputs.words` older than 30 days set to '', `compact_marks` older than 30 days), gate 2 checker if configured | – |

### G.3 Config (`config.json`)

| `distill_daily_cap` | 100 |

## Appendix J. Fixture formats (gate inputs; provisional shapes name their probe)

[…]

**J.3 `$PA_CLAUDE_BIN` stub.** It reads the prompt on stdin and prints one JSON object, exit 0: `{"type":"result","subtype":"success","is_error":false,"result":"<text in the 7.5 format>","num_turns":1,"total_cost_usd":0.0049,"usage":{"input_tokens":2,"cache_creation_input_tokens":14195,"cache_read_input_tokens":649,"output_tokens":4107}}`. `pa` reads `result`, `is_error`, `total_cost_usd`, `num_turns`; `tokens_in` = `input_tokens` + `cache_creation_input_tokens` + `cache_read_input_tokens` (here 14,846); `tokens_out` = `output_tokens`. Exit ≠ 0, `is_error: true`, non-JSON stdout, more than 1 MiB of stdout or 120 s → distill failure; 7.7 sorts it into no answer or bad answer. The Fable-pass stub (stdin starts `PA-PRIORITY`) prints the same envelope with `result` = JSON lines in the Appendix K format; each of these failures fails the batch, with a 300 s limit (12.4); the two classes of 7.7 do not apply to it.

### Released contract of S5 (`tests/pa/s5_contract/contract.md`; section and step numbers are of that contract)

**R1. Clock.** With `PA_NOW` set and `PA_HOME` under a scratch root, the clock of a process at a moment is a time C with `PA_NOW` ≤ C ≤ `PA_NOW` + (the real time since the process start). A builder may use the fixed `PA_NOW` or `PA_NOW` + elapsed time for a stored time; tests accept both: they compare a stored time with the range `PA_NOW` to `PA_NOW` + 300 s. Two exceptions are exact: (a) the `created_at` of a job that a hook or `pa nightly` queues equals `PA_NOW` (millisecond form `YYYY-MM-DDTHH:MM:SS.000Z`), as for the released `chain_repair` rows; (b) `started_at` and `lease_until` of one claim come from one instant, so `lease_until` − `started_at` is exactly 90 s. A lease renewal uses `PA_NOW` + elapsed real time, so each renewal writes a later `lease_until` than the one before. The three durations of R2 are real time; `PA_NOW` does not change them.

**R2. Test seams for the durations (decided by the agent under D337, two-way).** Three environment variables change a duration. Each is a whole number of seconds, 1 or more. Each is honoured only when `PA_HOME` is under a scratch root (LLD B.5, the same rule as `PA_NOW`); otherwise it is ignored. The LLD values stay the defaults, and a run with none of the variables behaves as the LLD says.

| Variable | Default | Meaning |
|---|---|---|
| `PA_JOB_RENEW_S` | 30 | the lease renewal interval of a running job (7.7) |
| `PA_DISTILL_TIMEOUT_S` | 120 | the timeout of one call of `$PA_CLAUDE_BIN` (7.4) |
| `PA_DRAIN_LIMIT_S` | 600 | the time after which a drain claims no new job (7.7) |

The lease length (90 s) has no seam. No test checks that a home outside a scratch root ignores the variables.

**R3. Rows that a test may write.** A test may insert, update and delete rows of `jobs` and `cap_days`, and may update `sessions.distill_off`, `distill_fails`, `distill_fail_off`, `last_key_moment_distill`, `last_hook_at`, `interactive`. A seeded `jobs` row has an `id` of 26 characters of the ULID alphabet and a `trigger` that is a JSON array. A seeded running row of type distill has `pid`, `started_at`, `attempts` ≥ 1 and a live or an expired lease. A `jobs` row needs no `sessions` row for its `sid`, unless the test wants the job to be claimed. A test may also seed `entries` rows (S5-3J, S5-5F need them) in two ways: (a) `pa save` with `CLAUDE_CODE_SESSION_ID` = the session of the test and a quote of its owner words, and then an UPDATE of `status`, `created_at` or `changed_at` of that row in the store file; (b) a direct INSERT into the store file with every NOT NULL column set, as `PaCase.seed_entry` of Part 3 does (for a project file, after the first hook made the file, or with `PaCase.seed_project`). No clause reads the `content_hash` of a seeded row.

**R4. Empty job.** A distill job whose session has 0 open bytes at the claim (`distill_off` = size) is an empty job. It makes no call, changes no `sessions` column and ends `done` with `calls` 0, except when it is claimed while the day is at the cap: then S5-6D applies. A job whose `sid` has no `sessions` row is not tested.

**R5. Trigger names.** The `trigger` column is a JSON array of strings. The names are `pre_compact`, `session_end`, `key_moment`, `nightly` and `continue`. A merge (7.7 queue rule, and the merge of a returning job) appends each new name that is not in the list and keeps the order of the list. A hook that queues a new job writes a list with one name.

**R6. The row and the log line of a job.**
- A queued distill row that a trigger inserts: `type` `distill`, `sid`, `project_id` = the id of the primary project of the chain of the session (NULL when the chain has none), `status` `queued`, `attempts` 0, `calls` 0, `created_at` (R1), `id` of 26 ULID characters; `window_from`, `window_to`, `lease_until`, `pid`, `not_before`, `started_at`, `ended_at` are NULL.
- A claim sets `status` `running`, `pid` = the process id of the `pa job run` process, `attempts` + 1, `started_at`, `lease_until` = `started_at` + 90 s, and for a distill job `window_from` and `window_to` (S5-3A).
- A job that ends `done` or `failed` gets `ended_at` and keeps `pid`, `started_at`, `attempts` and the last `lease_until`. The row sums the job: `calls` = the number of calls, `tokens_in`, `tokens_out`, `cost_usd` = the sums over its calls (J.3); they stay NULL or 0 for a job with no call (tests of a job with no call read only `calls` = 0).
- When a process ends its own job as `done` or `failed`, it logs one `job` line (Appendix D) with `job_id`, `type`, `trigger` (the list), `status`, `attempts`, `ms`, `calls`, `tokens_in`, `tokens_out`, `cost_usd`, `lines_valid`, `lines_invalid`. The log holds no entry text, no quote and no segment text.
- A drain writes one `job_drain` line at its end, with `pid` = its process id, `claimed` = the number of jobs that this drain claimed and `why` = `empty` (no claimable job is left), `limit` (the drain limit of R2 passed) or `capped` (the drain met the daily cap: a job went back under S5-6C, S5-6D or S5-6F; step 6; a job that ends `done` at the cap does not end the drain). A drain that claimed nothing logs `claimed` 0, `why` `empty`. This event is an addition to Appendix D.
- `pa job run --drain` exits 0 and prints nothing on stdout, also when a job fails. `pa job` with other arguments is a usage error (exit 2); `pa job run --id` and `pa job list` are not tested.

**R11. Pieces and offsets.** A segment record is a record that gives at least one segment line. The lines of one record are never split. A piece is a run of consecutive segment records, filled in order: the next record joins the piece while the sum of the bytes of the segment lines of the piece (each with its `\n`) stays at or under 30,000. The end offset of a piece is the byte offset of the start of the first record of the next piece; the end offset of the last piece of the window is `window_to`. One piece is one call. A piece is finished when its call succeeded and its result is handled (step 5: its lines are stored or dropped). After each finished piece `sessions.distill_off` = its end offset. A window with no segment record makes no call; the job ends `done` and `distill_off` = `window_to`. Tests put `distill_off` on a record start and end the transcript with `\n`.

**R13. Failed call.** A call fails when the stub exits with a code that is not 0, when stdout is not one JSON object, when `is_error` is true, when the timeout (R2) passes, or (from step 5) when the `result` is non-JSON (R14: it has counted lines and none is a JSON object). Then: the job ends `failed` and makes no other call; `distill_off` stays at the end offset of the last finished piece. Let F be that `distill_off`. If `distill_fail_off` = F, `distill_fails` + 1; else `distill_fail_off` = F and `distill_fails` = 1. If `distill_fails` is now 2: `distill_off` = the `window_to` of this job, `distill_fails` = 0, and one `distill_skip` line is logged (with `sid`; the form of its `window` field is not tested). Each time `distill_off` moves, `distill_fails` becomes 0. A failed call counts in `jobs.calls`. A failed job is not put back: the next trigger queues a new job. **Changed by f41-model-retry:** a call with no J.3 envelope, a timeout with no envelope, and a failed call whose envelope has 0 output tokens are "no answer": the job goes back to `queued` and no failure is counted (f41 contract, clauses F41-A and F41-B). The rule of this paragraph holds for a bad answer.

**R14. Lines of a result.** The `result` text is split at `\n`. A line of only spaces and a line that starts with three backticks (after leading spaces) are skipped and not counted. The other lines are the counted lines. An empty result, and a result with no counted line, is a success with 0 lines. If the result has at least one counted line and none of them is a JSON object, the result is non-JSON: the call failed (R13). Else counted lines after the tenth are dropped. A line is invalid when: it is not a JSON object; `kind` is not one of `rule`, `decision`, `task`, `dead_end`; `text` is missing, empty or over 300 bytes; `why` is over 300 bytes; `priority` is not one of `critical`, `important`, `normal`; `scope` is not `project` or `all`; `scope` is `all` and `kind` is `task` or `dead_end`; or, for `rule` and `decision`: `quote` is missing or shorter than 2 bytes, `seg` does not name an OWNER segment of the stdin of this call, or `norm(quote)` is not a substring of `norm` of the content of that segment line. `lines_invalid` of the `job` line = the invalid lines + the lines after the tenth, summed over the calls of the job. `lines_valid` = the other lines: each goes to the verifier, whatever the verifier then decides. Tests write lines with all seven keys; a `task` or `dead_end` line has `"quote":""` and `"seg":""`.

**R16. Cap day.** The cap day of a call is the calendar date of the clock at the call start in the time zone `PA_TZ` (an IANA name; tests always set it), written `YYYY-MM-DD` in `cap_days.day`. The cap is `distill_daily_cap` of `config.json` (default 100). The next local midnight is the first instant after the clock at which the time in `PA_TZ` is 00:00:00, stored in the UTC millisecond form.

**R17. A spawned drain.** With `PA_NO_SPAWN=1`, no hook and no `pa nightly` run starts a process. Without it, the spawned process is `pa job run --drain` (the same binary) with the environment of its parent, in its own session, and the parent does not wait for it. A test that leaves `PA_NO_SPAWN` out must: (a) set every variable of section 3, so that the child works in the temp folders and its model program is the stub, and set `PA_DRAIN_LIMIT_S=3`, so a drain that hangs ends by itself; (b) use only windows with no segment record (R11), so the child makes no call; (c) wait with a deadline of 30 s until the job is `done` and a `job_drain` line is in the log, read the `pid` of the drain from the job row or from the `job_drain` line, and wait with a deadline of 20 s until that process is gone; a test of "no drain" waits 5 s and then reads the log (a bounded wait is the only proof of an absence, and a drain that starts writes its line well inside it, because it has nothing to claim); (d) in its cleanup, send SIGKILL to that one process id if it still runs; a test that found no `pid` (S5-2H) waits out the limit of 3 s inside its 5 s wait, and reads the log once more in its cleanup to kill a late drain by the `pid` of its line. No test uses `pkill`, `killall` or a pattern.

- **S5-1E.** Expired leases, at the start of each claim: a running distill row with an expired lease and `attempts` < 3 goes back to `queued` with the same `attempts`; with `attempts` ≥ 3 it becomes `failed` with `ended_at`. If a queued row of the same (type, project, sid) exists, the returning row (`attempts` < 3) becomes `dropped` with `result` = `merged:<id of the queued row>`, and its trigger names are merged into the queued row (R5). A returned job is claimable in the same drain when a slot is free (`attempts` then counts up by 1).
- **S5-1J** (gate: step 4 and step 5). Fencing: when another writer changes the running row of a job during its call (`attempts` + 1, or another `pid`, or `status` `queued`), the job stops after the call. In the `status` `queued` variant the test sets, in the same UPDATE, a `not_before` 10 minutes or more after the clock, so the same drain cannot claim the row again; the two other variants keep `status` `running` with a live lease. Then: it makes no further call, stores no entry, does not move `distill_off`, `distill_fails` or `distill_fail_off`, does not change its `jobs` row, and logs one `lease_lost` line with `job_id`. The drain still exits 0.
- **S5-2B.** A key moment (7.1: `commit` or `pr` from `pa hook post-tool`, `build_fail` or `guard` from `pa hook post-tool-failure`, main session) queues a distill job with the trigger `key_moment` when `last_key_moment_distill` is NULL or 15 minutes or more before the hook time, and the open bytes are 4,000 or more. A queued (or merged) key-moment trigger sets `last_key_moment_distill` = the hook time. With 3,999 open bytes, or 14 minutes after the last one, nothing is queued and the column stays. A tool event that is no key moment queues nothing.
- **S5-4D.** The envelope (J.3): with exit 0, one JSON object and `is_error` false the call succeeded. `jobs.calls` counts the calls; `tokens_in` = the sum of `input_tokens` + `cache_creation_input_tokens` + `cache_read_input_tokens`; `tokens_out` = the sum of `output_tokens`; `cost_usd` = the sum of `total_cost_usd`. The `job` line has the same numbers. With an empty `result` for every piece the job ends `done`, `distill_off` = `window_to`, `distill_fails` 0.
- **S5-4E.** A failed call (exit 3; `is_error` true; stdout `not json`; stdout empty) follows R13: the job is `failed` with `ended_at`; the first failure gives `distill_fail_off` = the `distill_off` and `distill_fails` 1; a failure of the next job at the same offset skips the window (`distill_off` = `window_to`, `distill_fails` 0, one `distill_skip` line). A failure of piece 2 keeps `distill_off` at the end offset of piece 1 and sets `distill_fail_off` to it. A success between two failures (the offset moved) starts the count again. **Changed by f41-model-retry:** a call with no J.3 envelope, a timeout with no envelope, and a failed call whose envelope has 0 output tokens are "no answer": the job goes back to `queued` and no failure is counted (f41 contract, clauses F41-A and F41-B). The rule of this paragraph holds for a bad answer.
- **S5-4F.** Timeout: with `PA_DISTILL_TIMEOUT_S=2` and a stub that starts a child process and then waits 60 s, the call fails as S5-4E, the drain ends within 30 s, and the stub and its child are gone within 20 s after that (the process group was killed). **Changed by f41-model-retry:** a call with no J.3 envelope, a timeout with no envelope, and a failed call whose envelope has 0 output tokens are "no answer": the job goes back to `queued` and no failure is counted (f41 contract, clauses F41-A and F41-B). The rule of this paragraph holds for a bad answer.
- **S5-4G.** Recursion guard (I13): `pa hook prompt` and `pa hook session-start` that the stub runs with its environment change no store row, print nothing and log `distiller_guard_hit`.
- **S5-5A.** A valid `rule` or `decision` line (R14) whose quote is in its OWNER segment becomes one entry in the primary project file of the session: `origin` `distiller`, `trust` `owner`, `status` `proposed`, `changed_chain` `distiller`, the `kind`, `text`, `why` and `priority` of the line; one `sources` row with the `source_id` and kind of the owner input of that segment, the quote and `verified` 1. With priority `important` or `normal`, scope `project` and no flag: `hold` 0 and no question.
- **S5-5C.** I10: after every drain, no entry with `origin` `distiller` and kind `rule` or `decision` has a `trust` other than `owner`. A valid `task` or `dead_end` line with an empty quote becomes an entry with `trust` `claude` and no `sources` row.
- **S5-5G.** Non-JSON result (R14): a result of only prose (one or more counted lines, none a JSON object) fails the call as S5-4E: the job is `failed`, `distill_fails` counts, no entry is stored. An empty result and a result of only blank lines and fence lines is a success with `lines_valid` 0 and `lines_invalid` 0.
- **S5-6A.** Before each call the job adds 1 to `cap_days.calls` of the cap day of the call start (R16); a missing row is made. The stub, which reads the store at its call, already sees its own call counted. After the call the job adds `tokens_in` + `tokens_out` of the envelope to `cap_days.tokens`. A failed call counts 1 call.
- **S5-6B.** The cap day follows `PA_TZ`: a call at 19:00 UTC with `PA_TZ=Asia/Kolkata` counts in the next calendar day.
- **S5-6C.** (Precedence with S5-3I: the 3-piece rule wins.) A job that reaches the cap (its increment makes `calls` equal to the cap) at its first or second call, with pieces left, stops after that call: its piece is finished as usual, `distill_off` is the end offset of that piece (the last finished piece), the row is `queued` with `not_before` = the next local midnight (R16), `attempts` stays as the claim set it, `ended_at` is NULL, and one `distill_capped` line is logged with its `job_id`; the drain ends with `why` `capped` (it claims no other job, other queued jobs are untouched, and `claimed` counts this job). The 3-piece limit counts the calls of the present claim only: a job that goes back and is claimed again (S5-6E) may make up to 3 calls in the new claim, and its row `calls` sums the calls of all its claims. A job whose last piece is the call that reaches the cap ends `done`. When the third call of a job is also the call that reaches the daily cap and the window has more pieces, the 3-piece rule wins: the job ends `done`, the `continue` job is queued, and `distill_off` is the end offset of piece 3; the `continue` job, when it is claimed while the day is at the cap, goes back as S5-6D.
- **S5-6D.** A distill job that is claimed while `cap_days.calls` of the day is at or over the cap goes back at once; this holds also for an empty job (R4), because the cap check comes first after the claim (LLD 7.6): `queued`, `not_before` = the next local midnight, no call, `calls` unchanged, `attempts` as before the claim, `distill_off` unchanged (its value at the claim), one `distill_capped` line. The drain then ends: it claims no other job, and its `job_drain` line has `why` `capped` and `claimed` = the number of jobs it claimed, counting the one it returned.
- **S5-6E.** After that midnight (a drain with a later `PA_NOW`) the job is claimed and runs: the calls count in the new cap day.

### Released contract of S5 work 2 (`tests/pa/s5w2_contract/contract.md`)

**A5. Stops that hold for distill only.** (a) With no model program (`PA_CLAUDE_BIN` names no program that can run), the drain claims no distill job; it claims scan and guard_line jobs as usual. (b) When a distill job that the drain claimed goes back for the daily cap (S5-6C, S5-6D, S5-6F of work 1), the drain claims no other distill job, and it goes on with scan and guard_line jobs until none is claimable. (c) The `why` of the `job_drain` line is the first that applies: `limit` (the drain limit passed), `capped` (a distill job went back for the cap), `no_program` (the model program is missing), `empty`. `claimed` counts every claim of the drain, of every type.

- **W2-1F.** No model program (A5 a): with `PA_CLAUDE_BIN` = a path with no file, a queued scan job and a queued guard_line job end `done`, a queued distill job stays `queued` with `attempts` 0, and the `job_drain` line has `why` `no_program` and `claimed` = the number of scan and guard_line jobs.

### Decision D34 of s5-distiller

- D34 2026-12-22 [two-way] F73 fix: one model call keeps at most 1 MiB of stdout; more output is a failed call (R13) - a runaway program could fill memory before the timeout; a J.3 envelope is far smaller - if wrong, a large valid answer fails and the cap goes up

# Part 3. Runner, helper and example (the test author may copy them)

The example test fails on the binary before this work and passes after it. `f41_helper.py` may hold the text of `pa_harness.py`, the constants, the stub and the class `F41Case` of the example, in one file. It may also copy functions of `tests/pa/s5_contract/s5_helper.py`, whose text follows.

### `run_f41.py` (the hidden runner)

```python
#!/usr/bin/env python3
"""Hidden runner. Usage: run_f41.py 2. The test files are test_m2_*.py in the folder of this file."""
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
    for path in sorted(glob.glob(os.path.join(HERE, "test_m%s_*.py" % step))):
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
    steps = argv or ["2"]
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

### `tests/pa/s5_contract/s5_helper.py`

```python
"""Shared setup of the hidden tests of s5-distiller. Python 3 standard library only.

The binary under test is the file that env PA_BIN names.
"""
import datetime
import glob
import hashlib
import json
import os
import re
import shutil
import signal
import sqlite3
import subprocess
import sys
import tempfile
import time
import unittest

NOW = "2026-12-02T10:00:00Z"
NOW_MS = "2026-12-02T10:00:00.000Z"
MIDNIGHT = "2026-12-03T00:00:00.000Z"
NEXT_DAY = "2026-12-03T00:00:05Z"
LIVE = "2026-12-02T10:30:00.000Z"
DEAD = "2026-12-02T09:30:00.000Z"

SID = "sess-s5-0001"
OWNER = "from this point run the smoke test before each release, please"
TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
QUOTE = "run the smoke test before each release"
TOKEN = "ghp_" + "A1b2C3d4" * 5
MASK = "[REDACTED:github]"

PART_A = ("meta", "entries", "entry_vecs", "sources", "links", "conflicts", "questions", "applied",
          "handoff_notes", "autonomy_stats", "import_map", "import_lines", "import_proposals")

PROMPT = (
    "PA-DISTILLER v1\n"
    "You read part of a chat between an owner and an AI coding agent. Find what the agent should remember that "
    "the owner decided or stated and that is NOT already in the KNOWN ENTRIES list.\n"
    "Output only JSON lines, at most 10, no other text. Each line:\n"
    '{"kind":"rule|decision|task|dead_end","text":"...","why":"...","quote":"...","seg":"S<n>",'
    '"priority":"critical|important|normal","scope":"project|all"}\n'
    "Rules:\n"
    "- rule = a standing instruction that should hold beyond this task; write it in general words. decision = a "
    "choice the owner made or approved. task = open work the owner asked for. dead_end = an approach that failed "
    "or was abandoned.\n"
    '- For rule and decision, "quote" MUST be copied exactly from one OWNER segment, and "seg" MUST name that '
    "segment. Never quote CLAUDE or TOOL segments.\n"
    "- Use priority critical only when the owner's words say never, always, must, or a hard rule. scope all only "
    "when the owner says a rule or decision applies to all projects.\n"
    "- text and why: at most 300 characters each, one line, no headings.\n"
    "- If nothing new is worth keeping, output nothing.\n"
    "KNOWN ENTRIES and SEGMENTS follow.\n"
)

ARGV = ["-p", "--model", "haiku", "--output-format", "json", "--max-budget-usd", "0.05", "--strict-mcp-config",
        "--mcp-config", '{"mcpServers":{}}', "--tools", "", "--setting-sources", "", "--no-session-persistence"]

# The stub of $PA_CLAUDE_BIN. Call k writes calls/<k>.json and follows item k of plan.json.
STUB = r'''#!%(python)s -I
import json
import os
import sqlite3
import subprocess
import sys
import time

STATE = %(state)r


def query(db, sql, args=()):
    con = sqlite3.connect(db, timeout=10)
    try:
        con.row_factory = sqlite3.Row
        out = [dict(r) for r in con.execute(sql, args).fetchall()]
        con.commit()
        return out
    finally:
        con.close()


def dump():
    out = {}
    stores = os.path.join(os.environ["PA_HOME"], "stores")
    for name in sorted(os.listdir(stores)):
        if not name.endswith(".db"):
            continue
        db = os.path.join(stores, name)
        for t in query(db, "SELECT name FROM sqlite_master WHERE type='table'"):
            try:
                rows = query(db, 'SELECT * FROM "%%s"' %% t["name"])
            except sqlite3.Error:
                continue
            out[name + ":" + t["name"]] = sorted(repr(r) for r in rows)
    return out


def save(path, data):
    with open(path + ".tmp", "w", encoding="utf-8") as f:
        json.dump(data, f)
    os.replace(path + ".tmp", path)


text = sys.stdin.buffer.read().decode("utf-8", "replace")
folder = os.path.join(STATE, "calls")
n = 0
while True:
    path = os.path.join(folder, "%%04d.json" %% n)
    try:
        os.close(os.open(path + ".lock", os.O_CREAT | os.O_EXCL))
        break
    except FileExistsError:
        n += 1
with open(os.path.join(STATE, "plan.json"), encoding="utf-8") as f:
    plan = json.load(f)
step = dict(plan["default"])
if n < len(plan["steps"]):
    step.update(plan["steps"][n])
common = os.path.join(os.environ["PA_HOME"], "stores", "common.db")
rec = {"argv": sys.argv[1:], "cwd": os.getcwd(), "files": sorted(os.listdir(".")), "stdin": text,
       "pid": os.getpid(), "env": dict(os.environ)}
rec["off"] = {r["sid"]: r["distill_off"] for r in query(common, "SELECT sid, distill_off FROM sessions")}
rec["cap_days"] = query(common, "SELECT day, calls, tokens FROM cap_days")
for sql, args in step.get("sql", []):
    query(common, sql, args)
if step.get("sql"):
    rec["jobs_after"] = query(common, "SELECT * FROM jobs")
if "hooks" in step:
    rec["before"] = dump()
    rec["hooks"] = []
    for args, stdin in step["hooks"]["runs"]:
        p = subprocess.run([step["hooks"]["bin"]] + args, input=stdin, capture_output=True, text=True,
                           env=dict(os.environ, CLAUDE_CODE_ENTRYPOINT="cli"), timeout=30)
        rec["hooks"].append([p.returncode, p.stdout])
    rec["after"] = dump()
if step.get("child"):
    child = subprocess.Popen([sys.executable, "-I", "-c", "import time; time.sleep(60)"])
    rec["child"] = child.pid
save(path, rec)
if step.get("wait"):
    end = time.time() + 60
    while time.time() < end and not os.path.exists(os.path.join(STATE, "release")):
        time.sleep(0.05)
if step.get("sleep"):
    time.sleep(step["sleep"])
if "raw" in step:
    sys.stdout.write(step["raw"])
else:
    usage = {"input_tokens": 2, "cache_creation_input_tokens": 14195, "cache_read_input_tokens": 649,
             "output_tokens": 4107}
    usage.update(step.get("usage", {}))
    print(json.dumps({"type": "result", "subtype": "success", "is_error": step.get("is_error", False),
                      "result": step.get("result", ""), "num_turns": 1,
                      "total_cost_usd": step.get("cost", 0.0049), "usage": usage}))
sys.exit(step.get("exit", 0))
'''

TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def ms(seconds, hour=10):
    return "2026-12-02T%02d:%02d:%02d.000Z" % ((hour,) + divmod(seconds, 60))


def at(seconds, hour=10):
    return ms(seconds, hour)[:-5] + "Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def within(value, seconds):
    """A stored time (ruling R1): PA_NOW of the process to PA_NOW + 300 s."""
    return value is not None and stamp(ms(seconds)) <= stamp(value) <= stamp(ms(seconds)) + datetime.timedelta(seconds=300)


def job_id(n):
    return "01%024d" % n


def project_key(root):
    base = re.sub(r"[^A-Za-z0-9._-]", "_", os.path.basename(root))[:40]
    return base + "-" + hashlib.sha1(root.encode("utf-8")).hexdigest()[:8]


def alive(pid):
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    return True


def kill(pid):
    try:
        os.kill(pid, signal.SIGKILL)
    except OSError:
        pass


def line(kind="decision", text=TEXT, why=WHY, quote=QUOTE, seg="S1", priority="important", scope="project"):
    return json.dumps({"kind": kind, "text": text, "why": why, "quote": quote, "seg": seg,
                       "priority": priority, "scope": scope})


def task(text, kind="task", **kw):
    return line(kind=kind, text=text, quote=kw.pop("quote", ""), seg=kw.pop("seg", ""), **kw)


def said(*texts, **kw):
    """An assistant record: text blocks, then Bash tool uses (id, command)."""
    content = [{"type": "text", "text": t} for t in texts]
    for tool_id, command in kw.get("tools", ()):
        content.append({"type": "tool_use", "id": tool_id, "name": "Bash", "input": {"command": command}})
    return {"type": "assistant", "parentUuid": "u1", "timestamp": NOW_MS, "cwd": "/r",
            "message": {"role": "assistant", "content": content}}


def result(tool_id, content, is_error=False, **extra):
    r = {"type": "user", "parentUuid": "a1", "timestamp": NOW_MS,
         "message": {"role": "user", "content": [{"type": "tool_result", "tool_use_id": tool_id,
                                                  "is_error": is_error, "content": content}]}}
    r.update(extra)
    return r


def segments(stdin):
    """The segment lines of one call."""
    body = stdin[len(PROMPT) + len("SEGMENTS\n"):]
    return body[:body.index("KNOWN ENTRIES\n")].split("\n")[:-1]


class S5Case(unittest.TestCase):
    def setUp(self):
        self.bin = os.path.abspath(os.environ.get("PA_BIN", ""))
        if not os.path.isfile(self.bin):
            self.fail("PA_BIN does not name the pa binary")
        self.t = os.path.realpath(tempfile.mkdtemp(prefix="pa-s5-"))
        self.addCleanup(shutil.rmtree, self.t, True)
        self.home = os.path.join(self.t, "pa")
        self.claude = os.path.join(self.t, "claude")
        self.stub_dir = os.path.join(self.t, "stub")
        self.trap_dir = os.path.join(self.t, "bin")
        for d in (self.claude, self.stub_dir, self.trap_dir, os.path.join(self.stub_dir, "calls"),
                  os.path.join(self.t, "home"), os.path.join(self.t, "work")):
            os.makedirs(d)
        self.stub = os.path.join(self.stub_dir, "model-cli")
        self.write(self.stub, STUB % {"python": sys.executable, "state": self.stub_dir}, 0o755)
        self.write(os.path.join(self.trap_dir, "claude"), TRAP, 0o755)
        self.plan()
        self.roots, self.paths, self.segs = {}, {}, {}
        self.root = None
        self.uid = 0
        self.addCleanup(self.no_trap_call)

    def no_trap_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))

    @staticmethod
    def write(path, text, mode=0o600):
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)
        os.chmod(path, mode)

    # ---- the binary ----------------------------------------------------------
    def env(self, now=NOW, **extra):
        e = {"PA_HOME": self.home, "PA_CLAUDE_HOME": self.claude, "HOME": os.path.join(self.t, "home"),
             "PA_NOW": now, "PA_TZ": "UTC", "PA_NO_SPAWN": "1", "PA_NO_LAUNCHD": "1",
             "PA_EMBED_URL": "http://127.0.0.1:9", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
             "PA_CLAUDE_BIN": self.stub, "PATH": self.trap_dir + os.pathsep + os.environ.get("PATH", "")}
        e.update(extra)
        return {k: v for k, v in e.items() if v is not None}

    def start(self, args, stdin="", cwd=None, now=NOW, **extra):
        p = subprocess.Popen([self.bin] + list(args), stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                             stderr=subprocess.DEVNULL, cwd=cwd or os.path.join(self.t, "work"),
                             env=self.env(now, **extra))
        self.addCleanup(self.reap, p)
        if stdin:
            p.stdin.write(stdin.encode("utf-8"))
        p.stdin.close()
        p.stdin = None
        return p

    @staticmethod
    def reap(p):
        if p.poll() is None:
            p.kill()
        p.wait(timeout=10)
        p.stdout.close()

    def finish(self, p, timeout=30):
        out, _ = p.communicate(timeout=timeout)
        return p.returncode, out.decode("utf-8", "replace")

    def pa(self, *args, **kw):
        return self.finish(self.start(args, **kw))

    def start_drain(self, now=at(30), **extra):
        return self.start(["job", "run", "--drain"], now=now, **extra)

    def end_drain(self, p, timeout=30):
        self.assertEqual(self.finish(p, timeout), (0, ""))

    def drain(self, now=at(30), timeout=30, **extra):
        p = self.start_drain(now, **extra)
        self.end_drain(p, timeout)
        return p.pid

    # ---- stores and log ------------------------------------------------------
    def common_db(self):
        return os.path.join(self.home, "stores", "common.db")

    def project_db(self, root=None):
        return os.path.join(self.home, "stores", project_key(root or self.root) + ".db")

    def rows(self, sql, args=(), db=None):
        con = sqlite3.connect(db or self.common_db(), timeout=10)
        try:
            con.row_factory = sqlite3.Row
            out = [dict(r) for r in con.execute(sql, args).fetchall()]
            con.commit()
            return out
        finally:
            con.close()

    def insert(self, table, row, db=None):
        keys = list(row)
        self.rows("INSERT INTO %s (%s) VALUES (%s)" % (table, ",".join(keys), ",".join("?" * len(keys))),
                  [row[k] for k in keys], db)

    def stores(self):
        return sorted(glob.glob(os.path.join(self.home, "stores", "*.db")))

    def every_row(self, table=None):
        out = []
        for db in self.stores():
            names = [r["name"] for r in self.rows("SELECT name FROM sqlite_master WHERE type='table'", db=db)]
            for name in names:
                if table is None or name == table:
                    try:
                        out += self.rows('SELECT * FROM "%s"' % name, db=db)
                    except sqlite3.Error:
                        if table:
                            raise
        return out

    def log_text(self):
        path = os.path.join(self.home, "logs", "events.jsonl")
        if not os.path.exists(path):
            return ""
        with open(path, encoding="utf-8") as f:
            return f.read()

    def events(self, ev=None):
        out = [json.loads(s) for s in self.log_text().split("\n") if s.strip().endswith("}")]
        return [e for e in out if ev is None or e.get("ev") == ev]

    def job_lines(self, n):
        return [e for e in self.events("job") if e.get("job_id") == job_id(n)]

    def drains(self):
        return [(e.get("claimed"), e.get("why")) for e in self.events("job_drain")]

    def wait_for(self, check, seconds):
        end = time.time() + seconds
        while time.time() < end:
            got = check()
            if got:
                return got
            time.sleep(0.1)
        self.fail("state not reached in time")

    # ---- sessions ------------------------------------------------------------
    def live(self, **config):
        if not os.path.isdir(self.home):
            os.makedirs(self.home, mode=0o700)
        self.write(os.path.join(self.home, "config.json"), json.dumps(dict({"mode": "live"}, **config)))
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)

    def git_root(self, name):
        if name not in self.roots:
            root = os.path.join(self.t, "roots", name)
            os.makedirs(root)
            subprocess.run(["git", "init", "-q", root], check=True, capture_output=True, env=self.env(), timeout=30)
            self.roots[name] = root
        return self.roots[name]

    def session(self, sid=SID, text=OWNER, entrypoint="cli"):
        """A git project, one typed record and its prompt hook."""
        self.root = self.git_root("lossless-handoff")
        folder = os.path.join(self.claude, "projects", "-r")
        os.makedirs(folder, exist_ok=True)
        self.paths[sid] = os.path.join(folder, sid + ".jsonl")
        self.segs[sid] = []
        prompt_id = "p1" if sid == SID else "p1-" + sid
        record = self.typed(text, prompt_id)
        if entrypoint != "cli":
            record["entrypoint"] = entrypoint
            del record["origin"]
        self.add([record], sid)
        self.segs[sid].append((0, ["OWNER typed: " + text]))
        code, out = self.hook("prompt", "UserPromptSubmit", sid=sid, entrypoint=entrypoint,
                              prompt=text, prompt_id=prompt_id)
        self.assertEqual(code, 0)  # R19: a setup hook call is checked for its exit code only
        if entrypoint == "cli":
            rows = self.rows("SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (sid,))
            self.assertEqual(len(rows), 1)
            self.project_id = rows[0]["project_id"]
        return sid

    def typed(self, text, prompt_id, origin=True):
        r = {"type": "user", "parentUuid": None, "timestamp": NOW_MS, "cwd": self.root, "promptId": prompt_id,
             "entrypoint": "cli", "promptSource": "typed", "message": {"role": "user", "content": text}}
        if origin:
            r["origin"] = {"kind": "human"}
        return r

    def add(self, records, sid=SID):
        with open(self.paths[sid], "a", encoding="utf-8") as f:
            for r in records:
                self.uid += 1
                f.write(json.dumps(dict(r, uuid="u%d" % self.uid, sessionId=sid)) + "\n")

    def notes(self, sid=SID, count=6):
        self.add([said("note %d " % i + "x" * 200) for i in range(count)], sid)

    def meta(self, sid=SID, count=6):
        self.add([{"type": "ai-title", "aiTitle": "t" * 300} for _ in range(count)], sid)

    def size(self, sid=SID):
        return os.path.getsize(self.paths[sid])

    def col(self, name, sid=SID):
        return self.rows("SELECT %s AS v FROM sessions WHERE sid = ?" % name, (sid,))[0]["v"]

    def set_session(self, sid=SID, **cols):
        for k, v in cols.items():
            self.rows("UPDATE sessions SET %s = ? WHERE sid = ?" % k, (v, sid))

    def hook_args(self, event, name, sid=SID, entrypoint="cli", now=NOW, extra_env=None, **fields):
        stdin = {"session_id": sid, "transcript_path": self.paths[sid], "cwd": self.root, "hook_event_name": name}
        stdin.update(fields)
        kw = {"stdin": json.dumps(stdin), "cwd": self.root, "now": now, "CLAUDE_CODE_ENTRYPOINT": entrypoint}
        kw.update(extra_env or {})
        return ["hook", event], kw

    def hook(self, event, name, **fields):
        args, kw = self.hook_args(event, name, **fields)
        return self.pa(*args, **kw)

    def compact(self, sid=SID, **kw):
        self.assertEqual(self.hook("pre-compact", "PreCompact", sid=sid, trigger="auto",
                                   custom_instructions="", **kw), (0, ""))

    def session_end(self, sid=SID, **kw):
        self.assertEqual(self.hook("session-end", "SessionEnd", sid=sid, reason="other", **kw), (0, ""))

    def tool(self, command, sid=SID, error=None, **kw):
        fields = {"tool_name": "Bash", "tool_use_id": "toolu_%d" % self.uid, "tool_input": {"command": command}}
        self.uid += 1
        if error is None:
            fields["tool_response"] = {"stdout": "", "stderr": "", "interrupted": False}
            code, _ = self.hook("post-tool", "PostToolUse", sid=sid, **dict(fields, **kw))
        else:
            fields.update(error=error, is_interrupt=False)
            code, _ = self.hook("post-tool-failure", "PostToolUseFailure", sid=sid, **dict(fields, **kw))
        self.assertEqual(code, 0)

    # ---- jobs ----------------------------------------------------------------
    def seed_job(self, n, sid=SID, **cols):
        row = {"id": job_id(n), "type": "distill", "project_id": getattr(self, "project_id", None), "sid": sid,
               "trigger": '["pre_compact"]', "status": "queued", "created_at": NOW_MS}
        row.update(cols)
        self.insert("jobs", row)

    def seed_running(self, n, sid, lease=LIVE, **cols):
        row = {"status": "running", "attempts": 1, "pid": 1, "started_at": ms(0, 9), "lease_until": lease}
        row.update(cols)
        self.seed_job(n, sid=sid, **row)

    def job(self, n):
        rows = self.rows("SELECT * FROM jobs WHERE id = ?", (job_id(n),))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def state(self, n):
        j = self.job(n)
        return j["status"], j["attempts"]

    def jobs(self, sid=None):
        out = self.rows("SELECT * FROM jobs WHERE type = 'distill' ORDER BY created_at, id")
        return [j for j in out if sid is None or j["sid"] == sid]

    def triggers(self, sid=SID):
        return [json.loads(j["trigger"]) for j in self.jobs(sid)]

    # ---- the stub ------------------------------------------------------------
    def plan(self, *steps, **default):
        self.write(os.path.join(self.stub_dir, "plan.json"), json.dumps({"steps": steps, "default": default}))

    def release(self):
        self.write(os.path.join(self.stub_dir, "release"), "")

    def calls(self):
        out = []
        for path in sorted(glob.glob(os.path.join(self.stub_dir, "calls", "*.json"))):
            with open(path, encoding="utf-8") as f:
                out.append(json.load(f))
        return out

    def job_folder(self, n):
        return os.path.join(self.home, "tmp", "distill-" + job_id(n))

    # ---- pieces (ruling R11) -------------------------------------------------
    def pieces(self, records):
        """records: [(start offset, [contents])]. Returns [(segment lines, index of the first record)]."""
        out, lines, used, n, first = [], [], 0, 0, 0
        for i, (_, contents) in enumerate(records):
            new = []
            for c in contents:
                n += 1
                new.append("[S%d] %s" % (n, c))
            size = sum(len(s.encode("utf-8")) + 1 for s in new)
            if lines and used + size > 30000:
                out.append((lines, first))
                lines, used, first = [], 0, i
            lines = lines + new
            used += size
        out.append((lines, first))
        return out

    def plan_of_jobs(self, records, sid=SID):
        """The calls of consecutive jobs of 3 pieces: [(segment lines, end offset)] per job."""
        jobs, rest = [], list(records)
        while rest:
            got = self.pieces(rest)
            starts = [rest[f][0] for _, f in got] + [self.size(sid)]
            jobs.append([(got[k][0], starts[k + 1]) for k in range(min(3, len(got)))])
            rest = rest[got[3][1]:] if len(got) > 3 else []
        return jobs

    def bulk(self, pieces, sid=SID):
        """Append assistant records until consecutive jobs need `pieces` calls in all."""
        i = 0
        while True:
            text = "r%04d " % i + "y" * 1400
            self.segs[sid].append((self.size(sid), ["CLAUDE: " + text]))
            self.add([said(text)], sid)
            i += 1
            if sum(len(j) for j in self.plan_of_jobs(self.segs[sid], sid)) == pieces:
                break
        for _ in range(3):
            text = "r%04d " % i + "y" * 1400
            self.segs[sid].append((self.size(sid), ["CLAUDE: " + text]))
            self.add([said(text)], sid)
            i += 1
        self.assertEqual(sum(len(j) for j in self.plan_of_jobs(self.segs[sid], sid)), pieces)

    # ---- fencing -------------------------------------------------------------
    def fence_variants(self, n):
        key = job_id(n)
        return (("UPDATE jobs SET attempts = attempts + 1, lease_until = ? WHERE id = ?", [LIVE, key]),
                ("UPDATE jobs SET pid = pid + 1, lease_until = ? WHERE id = ?", [LIVE, key]),
                ("UPDATE jobs SET status = 'queued', not_before = ? WHERE id = ?", [ms(0, 11), key]))

    # ---- entries -------------------------------------------------------------
    def seed_entry(self, db, entry_id, project_id, num, text, **cols):
        row = {"id": entry_id, "project_id": project_id, "num": num, "kind": "rule", "text": text,
               "why": "seeded", "tokens": "seed", "neg": 0, "priority": "important", "status": "active",
               "hold": 0, "trust": "imported", "origin": "migration", "created_at": NOW_MS,
               "changed_at": NOW_MS, "changed_chain": "migration", "content_hash": "0" * 64}
        row.update(cols)
        self.insert("entries", row, db)

    def seed_project(self, root, prefix, project_id):
        key = project_key(root)
        self.insert("projects", {"id": project_id, "root": root, "prefix": prefix, "name": os.path.basename(root),
                                 "project_key": key, "created_at": NOW_MS})
        return self.make_project_file(root, prefix, project_id)

    def make_project_file(self, root, prefix, project_id):
        """R20: write the project file (part A tables, meta rows, user_version) for an existing projects row."""
        common, key = self.common_db(), project_key(root)
        version = self.rows("PRAGMA user_version")[0]["user_version"]
        ddl = [r["sql"] for r in self.rows(
            "SELECT sql FROM sqlite_master WHERE type='table' AND name IN (%s)" % ",".join("?" * len(PART_A)),
            PART_A, common)]
        db = self.project_db(root)
        for sql in ddl:
            self.rows(sql, db=db)
        for k, v in (("project_id", str(project_id)), ("prefix", prefix), ("project_key", key)):
            self.insert("meta", {"k": k, "v": v}, db)
        self.rows("PRAGMA user_version = %d" % version, db=db)
        os.chmod(db, 0o600)
        return db

    def make_primary_project_file(self):
        """R20: the first prompt hook made only the projects row; make the primary project file once."""
        if not os.path.exists(self.project_db()):
            row = self.rows("SELECT prefix FROM projects WHERE id = ?", (self.project_id,))[0]
            self.make_project_file(self.root, row["prefix"], self.project_id)
```

### `tests/pa/examples/test_f41_example.py`

```python
"""Example test of step 2 of f41-model-retry (contract clauses F41-A, F41-B, F41-D, F41-F, F41-I, F41-K).

1. The model gives no answer (empty stdout): the job goes back to `queued` with `not_before` 15 minutes
   after the call, its claim does not count in `attempts`, `jobs.result` holds `no_answer:1:<time>`, the
   session keeps `distill_off` and `distill_fails`, and the log has one `distill_retry` line and a
   `job_drain` line with `why` `no_answer`. A drain before `not_before` makes no call. A drain after it
   calls again; the model answers; the job ends `done` and `result` is NULL.
2. Two bad answers at the same offset (exit 3 with an envelope, then `is_error` true, both with output
   tokens) still skip the window, and the `distill_skip` line has `why` `bad_answer`.

The binary before this work ends the job of test 1 `failed`, and writes no `why` in the line of test 2.

This file also holds `F41Case`, the helper class of the tests of this work.
"""
import datetime
import json
import os
import re
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-f41-0001"
OWNER = "from this point run the smoke test before each release, please"

# The stub of $PA_CLAUDE_BIN (LLD J.3). Call k follows item k of plan.json next to the stub (default: the
# J.3 envelope with an empty result, exit 0) and adds one line to calls.jsonl.
#   raw: the exact stdout    exit: the exit code    is_error, result: fields of the envelope
#   usage: keys that replace keys of the usage object    sleep: seconds to wait before the answer
#   after: seconds to wait after the stdout is written and flushed (a timeout after an envelope)
STUB = r"""#!%(python)s
import json
import os
import sys
import time

here = os.path.dirname(os.path.abspath(__file__))
text = sys.stdin.read()
log = os.path.join(here, "calls.jsonl")
n = 0
if os.path.exists(log):
    with open(log, encoding="utf-8") as f:
        n = len(f.read().splitlines())
with open(log, "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:], "stdin": text, "pid": os.getpid()}) + "\n")
plan = []
if os.path.exists(os.path.join(here, "plan.json")):
    with open(os.path.join(here, "plan.json"), encoding="utf-8") as f:
        plan = json.load(f)
step = plan[n] if n < len(plan) else {}
if step.get("sleep"):
    time.sleep(step["sleep"])
if "raw" in step:
    sys.stdout.write(step["raw"])
else:
    usage = {"input_tokens": 2, "cache_creation_input_tokens": 14195, "cache_read_input_tokens": 649,
             "output_tokens": 4107}
    usage.update(step.get("usage", {}))
    print(json.dumps({"type": "result", "subtype": "success", "is_error": step.get("is_error", False),
                      "result": step.get("result", ""), "num_turns": 1, "total_cost_usd": 0.0049,
                      "usage": usage}))
sys.stdout.flush()
if step.get("after"):
    time.sleep(step["after"])
sys.exit(step.get("exit", 0))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'

# The form of a stored time and of the count (contract ruling B3). Use fullmatch: `$` also matches before
# a line end at the end of the value.
TIME = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}\.[0-9]{3}Z")
RESULT = re.compile(r"no_answer:([1-9][0-9]*):(" + TIME.pattern + ")")


def at(seconds):
    base = datetime.datetime(2026, 12, 2, 10, 0, 0) + datetime.timedelta(seconds=seconds)
    return base.strftime("%Y-%m-%dT%H:%M:%SZ")


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def between(value, now, after=0):
    # A stored time (contract ruling B2): PA_NOW + after to PA_NOW + after + 300 s.
    start = datetime.datetime.strptime(now, "%Y-%m-%dT%H:%M:%SZ") + datetime.timedelta(seconds=after)
    if not isinstance(value, str) or TIME.fullmatch(value) is None:
        return False
    return start <= stamp(value) <= start + datetime.timedelta(seconds=300)


def job_id(n):
    return "01%024d" % n


def said(uuid, text):
    return {"type": "assistant", "uuid": uuid, "parentUuid": "u1", "sessionId": SID, "timestamp": NOW_MS,
            "cwd": "/r", "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}


def notes(count=6):
    # Assistant records of more than 200 bytes each: 6 of them make a window of more than 1,000 bytes.
    return [said("a%d" % i, "note %d " % i + "x" * 200) for i in range(count)]


class F41Case(PaCase):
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
        self.addCleanup(self.no_trap_call)

    def no_trap_call(self):
        self.assertFalse(os.path.exists(os.path.join(self.trap_dir, "trap-called")))

    def env(self, now=NOW, **extra):
        e = super().env(now)
        e.update({"PA_NO_LAUNCHD": "1", "PA_TZ": "UTC", "PA_CLAUDE_BIN": self.stub,
                  "PATH": self.trap_dir + os.pathsep + e["PATH"]})
        e.update(extra)
        return e

    def live(self, **config):
        # Mode live: the test writes config.json before the first pa run.
        os.makedirs(self.home, mode=0o700)
        path = os.path.join(self.home, "config.json")
        with open(path, "w", encoding="utf-8") as f:
            json.dump(dict({"mode": "live"}, **config), f)
        os.chmod(path, 0o600)
        self.assertEqual(self.pa("list", "--project", "ALL")[0], 0)

    def session(self):
        # An interactive session in a git project: one typed owner record and its prompt hook.
        self.root = self.git_root("lossless-handoff")
        self.path = self.transcript(SID, [self.typed_record(SID, self.root, OWNER)])
        self.assertEqual(self.hook_prompt(SID, self.root, self.path, OWNER)[0], 0)
        rows = self.rows(self.common_db(),
                         "SELECT project_id FROM chat_projects WHERE chain = ? AND role = 'primary'", (SID,))
        self.assertEqual(len(rows), 1)
        self.project_id = rows[0]["project_id"]

    def add(self, records):
        self.transcript(SID, records)

    def size(self):
        return os.path.getsize(self.path)

    def seed_job(self, n, **cols):
        # A jobs row that the test writes (contract ruling B1).
        row = {"id": job_id(n), "type": "distill", "project_id": self.project_id, "sid": SID,
               "trigger": '["pre_compact"]', "status": "queued", "created_at": NOW_MS}
        row.update(cols)
        keys = list(row)
        self.execute(self.common_db(), "INSERT INTO jobs (%s) VALUES (%s)" % (",".join(keys), ",".join("?" * len(keys))),
                     [row[k] for k in keys])
        return row["id"]

    def job(self, n):
        rows = self.rows(self.common_db(), "SELECT * FROM jobs WHERE id = ?", (job_id(n),))
        self.assertEqual(len(rows), 1)
        return rows[0]

    def session_row(self):
        return self.rows(self.common_db(), "SELECT * FROM sessions WHERE sid = ?", (SID,))[0]

    def offsets(self):
        # distill_off (NULL reads as 0), distill_fail_off, distill_fails of the session.
        s = self.session_row()
        return s["distill_off"] or 0, s["distill_fail_off"], s["distill_fails"]

    def drain(self, now=at(30), **extra):
        # `pa job run --drain` in the foreground: exit 0, nothing on stdout.
        code, out, _ = self.pa("job", "run", "--drain", now=now, **extra)
        self.assertEqual((code, out), (0, ""))

    def drains(self):
        return [(e.get("claimed"), e.get("why")) for e in self.events("job_drain")]

    def plan(self, *steps):
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump(list(steps), f)

    def calls(self):
        path = os.path.join(self.stub_dir, "calls.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as f:
            return [json.loads(line) for line in f.read().splitlines()]

    def count_of(self, n):
        # (n, time of the first no answer) of the waiting job n, from jobs.result (contract ruling B3).
        m = RESULT.fullmatch(self.job(n)["result"] or "")
        self.assertIsNotNone(m)
        return int(m.group(1)), m.group(2)


class F41Example(F41Case):
    def test_f41_no_answer_waits_and_the_next_try_ends_done(self):
        self.live()
        self.session()
        self.add(notes())
        self.plan({"raw": ""}, {})
        self.seed_job(1)
        self.drain(now=at(30))

        # F41-B: the job waits. Its claim does not count, its call does.
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"], job["ended_at"]), ("queued", 0, 1, None))
        self.assertTrue(between(job["not_before"], at(30), after=900))
        count, first = self.count_of(1)
        self.assertEqual(count, 1)
        self.assertTrue(between(first, at(30)))
        self.assertEqual(self.offsets(), (0, None, 0))
        self.assertFalse(os.path.lexists(os.path.join(self.home, "tmp", "distill-" + job_id(1))))
        # F41-I, F41-K: one distill_retry line, the drain stops with why no_answer, the job has no job line.
        retries = self.events("distill_retry")
        self.assertEqual([(e.get("job_id"), e.get("sid"), e.get("n"), e.get("not_before")) for e in retries],
                         [(job_id(1), SID, 1, job["not_before"])])
        self.assertEqual(self.events("distill_skip"), [])
        self.assertEqual([e for e in self.events("job") if e.get("job_id") == job_id(1)], [])
        self.assertEqual(self.drains(), [(1, "no_answer")])

        # F41-D: before not_before the job is not claimed.
        self.drain(now=at(90))
        self.assertEqual(self.job(1), job)
        self.assertEqual(len(self.calls()), 1)

        # F41-D: after not_before (10:30 is later than any not_before of the first drain) the model answers.
        self.drain(now=at(1800))
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"], job["result"]), ("done", 1, 2, None))
        self.assertIsNotNone(job["ended_at"])
        self.assertEqual(self.offsets(), (self.size(), None, 0))
        self.assertEqual(len(self.calls()), 2)
        lines = [e for e in self.events("job") if e.get("job_id") == job_id(1)]
        self.assertEqual([(e.get("status"), e.get("attempts"), e.get("calls")) for e in lines], [("done", 1, 2)])
        self.assertEqual(len(self.events("distill_retry")), 1)

    def test_f41_two_bad_answers_still_skip_the_window(self):
        self.live()
        self.session()
        self.add(notes())
        self.plan({"exit": 3}, {"is_error": True})
        self.seed_job(1)
        self.drain(now=at(30))
        # F41-F: a bad answer is the rule before this work: the job fails and the failure counts.
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"], job["not_before"], job["result"]),
                         ("failed", 1, 1, None, None))
        self.assertIsNotNone(job["ended_at"])
        self.assertEqual(self.offsets(), (0, 0, 1))
        self.assertEqual(self.drains(), [(1, "empty")])
        self.seed_job(2, created_at=ms(31))
        self.drain(now=at(40))
        self.assertEqual((self.job(2)["status"], self.job(2)["calls"]), ("failed", 1))
        s = self.session_row()
        self.assertEqual((s["distill_off"], s["distill_fails"]), (self.size(), 0))
        self.assertEqual(self.events("distill_retry"), [])
        # F41-I: the skip line names its cause.
        self.assertEqual([(e.get("sid"), e.get("why")) for e in self.events("distill_skip")], [(SID, "bad_answer")])
        self.assertEqual(len(self.calls()), 2)


if __name__ == "__main__":
    unittest.main()
```
