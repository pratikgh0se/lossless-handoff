# Contract: job runner, distill triggers, input window, the model call, output lines and the daily cap (`pa` binary, S5 work 1)

This contract is for two roles that cannot see the work of the other role: the test author and the builder. It has three parts. Part 1 fixes the scope, the rulings, the test harness and the clauses of this work. Part 2 is an extract, word for word, of the approved low-level design (LLD) of Plot Armor that the clauses use. Part 3 is the text of the helper module of the visible example tests and of the six visible example tests of this work. The test author may copy them.

If Part 1 and Part 2 disagree, Part 1 wins. Part 1 adds detail where the LLD is silent (the rulings R1 to R18). The owner answered the open questions on 2026-12-20; section 7 lists the answers and each deliberate difference from the LLD. If a case is decided by neither part, the test author does not test it and writes a `QUESTION:` line.

# Part 1. This work

## 1. Product and scope

`pa` is the binary of stage S4 with the fixes f9, f10, f19 and f28 (`CGO_ENABLED=0 go build ./cmd/pa`). This work adds:

- the command `pa job run --drain` (LLD 7.7, G.1: "log only");
- distill jobs that the hooks `pa hook pre-compact`, `pa hook session-end`, `pa hook post-tool`, `pa hook post-tool-failure` and `pa nightly --no-backup` queue (7.2);
- the work of a distill job: window, owner scan, segments, the call of `$PA_CLAUDE_BIN`, output lines that become entries, and the daily cap (7.3 to 7.6).

**Why.** Rules and decisions that the owner says in a chat must become entries also when the model of that chat does not run `pa save`.

**Terms.**

- The **stub** is the program that a test writes into its temp folder and names in `PA_CLAUDE_BIN` (LLD J.3). No test calls a real model. Every gate costs $0.
- The **clock** of a `pa` process is ruling R1.
- A **queued row**, a **running row**: a row of the table `jobs` of the common file (`PA_HOME/stores/common.db`) with that `status`.
- A **live lease**: `lease_until` at least 10 minutes after the clock. An **expired lease**: `lease_until` at least 10 minutes before the clock. No test uses a lease nearer to the clock.
- An **empty job** is ruling R4.
- A **segment record**, a **piece** and the **end offset** of a piece are ruling R11.
- The **size** of a transcript is the byte size of the file `sessions.transcript`; a missing file has size 0. The **open bytes** of a session are its size minus `sessions.distill_off`.
- An **interactive session** has `sessions.interactive = 1`.

## 2. Rulings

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

**R7. What a drain claims.** A drain claims jobs of type `distill` only. It never changes a row of another type (`guard_line`, `chain_repair`, `scan`, …), whatever its status or lease. A running `chain_repair` row has no lease (NULL) and stays as it is. It uses its own slot (`chain_repair` ≤ 1) and takes no distill slot: it never blocks a distill claim.

**R8. Queue limit.** The limit counts the queued rows of the table `jobs`. Tests seed queued rows of type distill only. An insert that would make the count 201 first drops one job (S5-2F). A trigger that merges into a queued job inserts nothing, so the limit does not apply to it.

**R9. The stdin of a call.** stdin is, in this order and with nothing between the parts:
1. the Appendix I text: 11 lines, each ended by one `\n`, byte for byte;
2. the line `SEGMENTS\n`, then the segment lines of the piece, each ended by one `\n`;
3. the line `KNOWN ENTRIES\n`, then the context lines (R12), each ended by one `\n`. The line `KNOWN ENTRIES` is there also when no context line follows.

**R10. Segments.** The window is read record by record (one JSON line each, LLD J.1). Each segment is one line `[S{n}] {label}: {content}`. `n` starts at 1 for each job and counts up over the whole window, across pieces. Content is made in this order: replace control characters and collapse spaces (4.2 step 1), mask (B.1), then cut to the byte cap at a character boundary. No mark is added at a cut.

| Record | Segment lines |
|---|---|
| A typed user record that has a confirmed `owner_inputs` row after the scan | `[S{n}] OWNER typed: {words}`, the `words` of the row, cap 2,000 bytes |
| A pop-up answer record (J.1) with confirmed rows `popup:<tool_use_id>:<i>` | one line `[S{n}] OWNER popup: {words}` per row, in the order of `i`, cap 2,000 bytes |
| An assistant record | first, if it has text: `[S{n}] CLAUDE: {text}`, the text blocks joined by one space, cap 1,500 bytes; then one line per `tool_use` block, in block order: `[S{n}] TOOL {name}: {input}`, cap 200 bytes; for `Bash` the input is the `command` string |
| The `tool_result` of a tool use of the window with `is_error: true` | no line of its own: ` ERROR: {text}` (cap 300 bytes) is added to the TOOL line of its tool use |

Every other record gives no segment: a user record with no confirmed owner row (also a typed record with no `origin.kind = "human"`), a tool result with no error, metadata, system records, thinking blocks. Tests use `Bash` tool uses whose result `content` is a string; the input text of another tool is not tested (only the line start `[S{n}] TOOL {name}: `).

**R11. Pieces and offsets.** A segment record is a record that gives at least one segment line. The lines of one record are never split. A piece is a run of consecutive segment records, filled in order: the next record joins the piece while the sum of the bytes of the segment lines of the piece (each with its `\n`) stays at or under 30,000. The end offset of a piece is the byte offset of the start of the first record of the next piece; the end offset of the last piece of the window is `window_to`. One piece is one call. A piece is finished when its call succeeded and its result is handled (step 5: its lines are stored or dropped). After each finished piece `sessions.distill_off` = its end offset. A window with no segment record makes no call; the job ends `done` and `distill_off` = `window_to`. Tests put `distill_off` on a record start and end the transcript with `\n`.

**R12. Context block.** The context lines are the active entries of the primary project file of the session and of the common file, in one list, newest `created_at` first, each as `- {id} [{kind}] {text}` with the text cut to 100 bytes at a character boundary. Whole lines are added while the sum of their bytes (each with its `\n`) stays at or under 6,000. Tests give the entries different `created_at` values.

**R13. Failed call.** A call fails when the stub exits with a code that is not 0, when stdout is not one JSON object, when `is_error` is true, when the timeout (R2) passes, or (from step 5) when the `result` is non-JSON (R14: it has counted lines and none is a JSON object). Then: the job ends `failed` and makes no other call; `distill_off` stays at the end offset of the last finished piece. Let F be that `distill_off`. If `distill_fail_off` = F, `distill_fails` + 1; else `distill_fail_off` = F and `distill_fails` = 1. If `distill_fails` is now 2: `distill_off` = the `window_to` of this job, `distill_fails` = 0, and one `distill_skip` line is logged (with `sid`; the form of its `window` field is not tested). Each time `distill_off` moves, `distill_fails` becomes 0. A failed call counts in `jobs.calls`. A failed job is not put back: the next trigger queues a new job. **Changed by f41-model-retry:** a call with no J.3 envelope, a timeout with no envelope, and a failed call whose envelope has 0 output tokens are "no answer": the job goes back to `queued` and no failure is counted (f41 contract, clauses F41-A and F41-B). The rule of this paragraph holds for a bad answer.

**R14. Lines of a result.** The `result` text is split at `\n`. A line of only spaces and a line that starts with three backticks (after leading spaces) are skipped and not counted. The other lines are the counted lines. An empty result, and a result with no counted line, is a success with 0 lines. If the result has at least one counted line and none of them is a JSON object, the result is non-JSON: the call failed (R13). Else counted lines after the tenth are dropped. A line is invalid when: it is not a JSON object; `kind` is not one of `rule`, `decision`, `task`, `dead_end`; `text` is missing, empty or over 300 bytes; `why` is over 300 bytes; `priority` is not one of `critical`, `important`, `normal`; `scope` is not `project` or `all`; `scope` is `all` and `kind` is `task` or `dead_end`; or, for `rule` and `decision`: `quote` is missing or shorter than 2 bytes, `seg` does not name an OWNER segment of the stdin of this call, or `norm(quote)` is not a substring of `norm` of the content of that segment line. `lines_invalid` of the `job` line = the invalid lines + the lines after the tenth, summed over the calls of the job. `lines_valid` = the other lines: each goes to the verifier, whatever the verifier then decides. Tests write lines with all seven keys; a `task` or `dead_end` line has `"quote":""` and `"seg":""`.

**R15. Mask at write (f16).** Before the checks, `text`, `why` and `quote` of a line are cleaned (4.2 step 1) and masked (B.1). So a secret in a line is stored as `[REDACTED:<kind>]` and V4 does not refuse a distiller line. This replaces "V4: refused" of LLD 4.4 for origin distiller only (LLD 4.2 step 3: "Secret masking (B.1) for stored transcript-derived text").

**R16. Cap day.** The cap day of a call is the calendar date of the clock at the call start in the time zone `PA_TZ` (an IANA name; tests always set it), written `YYYY-MM-DD` in `cap_days.day`. The cap is `distill_daily_cap` of `config.json` (default 100). The next local midnight is the first instant after the clock at which the time in `PA_TZ` is 00:00:00, stored in the UTC millisecond form.

**R17. A spawned drain.** With `PA_NO_SPAWN=1`, no hook and no `pa nightly` run starts a process. Without it, the spawned process is `pa job run --drain` (the same binary) with the environment of its parent, in its own session, and the parent does not wait for it. A test that leaves `PA_NO_SPAWN` out must: (a) set every variable of section 3, so that the child works in the temp folders and its model program is the stub, and set `PA_DRAIN_LIMIT_S=3`, so a drain that hangs ends by itself; (b) use only windows with no segment record (R11), so the child makes no call; (c) wait with a deadline of 30 s until the job is `done` and a `job_drain` line is in the log, read the `pid` of the drain from the job row or from the `job_drain` line, and wait with a deadline of 20 s until that process is gone; a test of "no drain" waits 5 s and then reads the log (a bounded wait is the only proof of an absence, and a drain that starts writes its line well inside it, because it has nothing to claim); (d) in its cleanup, send SIGKILL to that one process id if it still runs; a test that found no `pid` (S5-2H) waits out the limit of 3 s inside its 5 s wait, and reads the log once more in its cleanup to kill a late drain by the `pid` of its line. No test uses `pkill`, `killall` or a pattern.

**R18. One test, every later binary.** A hidden test of step k runs at the gate of step k and of every later step. So it must hold on the binary of step k and on the final binary:
- Step 1 tests use empty jobs only (R4) and seeded rows. They read no `window_from`, `window_to`, `distill_off` or `cap_days` value.
- Step 2 tests set `PA_NO_SPAWN=1` and run no drain, except the tests of S5-2G (R17).
- Step 3 tests leave the stub at its default answer (`result` empty). For a window with segment records they read `window_from`, `window_to`, `owner_inputs` and that the status is `done` or `failed`; the binary of step 3 makes no call yet, and no test reads which of the two it is.
- Step 4 tests leave `result` empty (the lines are step 5). Step 1 to 5 tests write no `cap_days` row, no `distill_daily_cap`, and make fewer than 100 calls.
- The binary of steps 1 and 2 ends every claimed distill job `done` at once (its work is not built yet).

## 3. Test harness

- Each test has its own temp folder T (under the system temp folder, a scratch root). Each `pa` run gets a full, explicit environment: `PA_HOME=T/pa`, `PA_CLAUDE_HOME=T/claude`, `HOME=T/home`, `PA_NOW=<RFC 3339>`, `PA_TZ=UTC` (or the zone of the test), `PA_NO_SPAWN=1` (left out only by R17), `PA_NO_LAUNCHD=1`, `PA_EMBED_URL=http://127.0.0.1:9`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `PA_CLAUDE_BIN=<the stub>`, and `PATH` = a folder of T that holds a trap program named as the real model CLI, then the caller's `PATH`. A call of the trap fails the test. Each hook run also has `CLAUDE_CODE_ENTRYPOINT=cli` (or `sdk-cli` for a session that is not interactive).
- No test reads or writes the real `~/.claude`, `~/.local` or `~/Library/LaunchAgents`, and no test runs `launchctl`.
- Mode live: the test writes `T/pa/config.json` (mode 0600, folder 0700) with `{"mode":"live"}` and other keys before the first `pa` run. Without it the mode is `capture`.
- An interactive session with a primary project: a git root, a transcript `T/claude/projects/<slug>/<sid>.jsonl` with a typed record (J.1, `origin.kind = "human"`), and `pa hook prompt` with the same text and `prompt_id` (Part 3, `S5Case.session`).
- The stub is a script of the test. It reads stdin to the end, records what the test needs (arguments, cwd, the file names in the cwd, `PA_DISTILLER`, stdin, its process id) in a file of T, and prints the J.3 envelope or what the test planned (a raw text, `is_error`, an exit code, a wait). A stub that waits does so on a file of T with its own deadline of 60 s or less, so it cannot outlive the test by more than that; the test removes the file in its cleanup.
- Every subprocess call of a test has a timeout (30 s for one `pa` run, unless the test needs more and says so). A test that waits for a state polls with a deadline; a bare sleep is never the proof. A test that starts a drain in the background keeps its process handle, waits for it with a deadline and kills that one process in its cleanup.
- Timing tests must hold at a load average of 6: they use the seams of R2 with a margin of 3 times or more between the seam value and the time that the test relies on, and they never assert an upper bound under 20 s.
- The hidden tests of one step take 90 s or less of wall time in total at a normal load.
- Python 3 standard library only. The binary is the file that `PA_BIN` names; no test builds it.

**Hidden runner.** The test author writes `run_s5.py`, a copy of the runner of f28 (`tests/pa/f28_contract/run_f28.py`) with two changes: the folder of the tests is `os.path.dirname(os.path.abspath(__file__))` (it reads no environment variable), and the test files of step k are `test_j<k>_*.py`. Usage: `run_s5.py <n> [<n> ...]`; it prints `PASS: <name>` or `FAIL: <name>` per test and no assertion text; exit 0 only when every test passed and at least one test of the last number ran. A shared helper is `s5_helper.py` in the same folder.

## 4. Clauses

Each clause is a black-box behaviour of the `pa` binary. The column "gate" of section 5 says in which step set its tests are.

### Step 1. Job runner core

- **S5-1A.** `pa job run --drain` exits 0 with empty stdout. With no queued distill row it changes no `jobs` row, logs no `job` line and logs one `job_drain` line with `claimed` 0 and `why` `empty`. Before this work the command is a usage error (exit 2).
- **S5-1B.** A queued empty job is claimed and ends `done`: `attempts` 1, `pid` = the process id of the drain, `started_at` in the range of R1, `lease_until` = `started_at` + 90 s, `ended_at` set, `calls` 0; one `job` line with `type` `distill`, `status` `done`, `attempts` 1, `calls` 0. The stub is not called. A second drain changes nothing.
- **S5-1C.** Order of claims: claimable jobs with `not_before` set come first, oldest `not_before` first; then the others, oldest `created_at` first. The order of the `job` lines in `events.jsonl` shows it. A job whose `not_before` is after the clock is not claimed (queued, `attempts` 0); a later drain with a clock after `not_before` claims it.
- **S5-1D.** Slots. With 2 running distill rows that have a live lease, no distill job is claimed. With 1 such row of session X, a queued job of X is not claimed and a queued job of another session is. A running row with an expired lease takes no slot.
- **S5-1E.** Expired leases, at the start of each claim: a running distill row with an expired lease and `attempts` < 3 goes back to `queued` with the same `attempts`; with `attempts` ≥ 3 it becomes `failed` with `ended_at`. If a queued row of the same (type, project, sid) exists, the returning row (`attempts` < 3) becomes `dropped` with `result` = `merged:<id of the queued row>`, and its trigger names are merged into the queued row (R5). A returned job is claimable in the same drain when a slot is free (`attempts` then counts up by 1).
- **S5-1F.** Other types: a drain leaves every row of a type that is not `distill` unchanged (R7), also a queued `guard_line` row and a running `chain_repair` row.
- **S5-1G.** Two drains at the same time over 20 queued empty jobs of 20 sessions: every job ends `done` with `attempts` 1 and has exactly one `job` line (one claim per job).
- **S5-1H** (gate: step 4). Lease renewal: while a call runs, the running row has `status` `running` and the `pid` of the drain, and with `PA_JOB_RENEW_S=1` its `lease_until` grows (a test sees a value later than the claim value within 30 s).
- **S5-1I** (gate: step 4). Drain limit: with `PA_DRAIN_LIMIT_S=3`, 3 queued jobs of 3 sessions and a stub that takes 9 s per call, the drain ends after the first job: 1 job is `done`, 2 are queued with `attempts` 0, and the `job_drain` line has `claimed` 1 and `why` `limit`.
- **S5-1J** (gate: step 4 and step 5). Fencing: when another writer changes the running row of a job during its call (`attempts` + 1, or another `pid`, or `status` `queued`), the job stops after the call. In the `status` `queued` variant the test sets, in the same UPDATE, a `not_before` 10 minutes or more after the clock, so the same drain cannot claim the row again; the two other variants keep `status` `running` with a live lease. Then: it makes no further call, stores no entry, does not move `distill_off`, `distill_fails` or `distill_fail_off`, does not change its `jobs` row, and logs one `lease_lost` line with `job_id`. The drain still exits 0.
- **S5-1K.** A running `chain_repair` row (no lease) does not block a distill claim: with such a row and one queued empty job, the drain claims the job and it ends `done`; the `chain_repair` row is unchanged. With such a row and 1 running distill row with a live lease, a queued job of another session is still claimed.
- **S5-1L.** Each drain logs exactly one `job_drain` line (R6), as its last line: `claimed` = the number of its claims, `why` `empty` when no claimable job is left.

### Step 2. Distill triggers and drain spawn

All clauses of this step: mode live and an interactive session, unless the clause says otherwise.

- **S5-2A.** `pa hook pre-compact` and `pa hook session-end` queue a distill job when the open bytes are 1,000 or more, and nothing when they are 999 or fewer. The row is as R6, with the trigger `pre_compact` or `session_end`. The hook still exits 0 with empty stdout and does its released work (`compact_marks`, `ended_at`).
- **S5-2B.** A key moment (7.1: `commit` or `pr` from `pa hook post-tool`, `build_fail` or `guard` from `pa hook post-tool-failure`, main session) queues a distill job with the trigger `key_moment` when `last_key_moment_distill` is NULL or 15 minutes or more before the hook time, and the open bytes are 4,000 or more. A queued (or merged) key-moment trigger sets `last_key_moment_distill` = the hook time. With 3,999 open bytes, or 14 minutes after the last one, nothing is queued and the column stays. A tool event that is no key moment queues nothing.
- **S5-2C.** Queue rule: while a queued distill row of the same (type, project, sid) exists, a due trigger inserts no row and appends its name to that row (R5). A running row does not block an insert: a due trigger then inserts a second row.
- **S5-2D.** No distill job is queued: in mode `capture`; for a session with `interactive` 0 or NULL (for example `CLAUDE_CODE_ENTRYPOINT=sdk-cli`); with `PA_DISTILLER=1`. The released test `test_c2_g_no_other_jobs` stays true.
- **S5-2E.** `pa nightly --no-backup` (with `PA_NO_SPAWN=1`) queues a distill job with the trigger `nightly` (queue rule S5-2C) for each interactive session whose `last_hook_at` is more than 24 hours before the clock, with 1,000 or more open bytes and `distill_fails` < 2. It queues none for a session with a hook in the last 23 hours, with 999 open bytes, with `distill_fails` = 2, with `interactive` 0, or in mode `capture`.
- **S5-2F.** Queue limit: with 200 queued rows, a due trigger of a session with no queued job (a) drops the oldest (`created_at`) queued distill job whose trigger names are all `key_moment` (`status` `dropped`, `ended_at` set), inserts the new job and logs `job_drop` with the `job_id` of the dropped job; or (b), when no such job exists, inserts nothing and logs one `job_drop` line. With 199 queued rows the insert happens and nothing is dropped.
- **S5-2G.** Spawn (R17): without `PA_NO_SPAWN`, a hook that inserted a claimable distill job starts one drain: the job is claimed and ends `done` with no action of the test, the `pid` of the row is not the process id of the hook, and the log has exactly one `job_drain` line (`claimed` 1). The same for `pa nightly --no-backup` when it leaves a claimable distill job. With `PA_NO_SPAWN=1` the job stays queued and no `job_drain` line is logged.
- **S5-2H.** No drain when nothing is claimable (R17): without `PA_NO_SPAWN`, a hook that queued nothing (not due), and a hook that inserted a job that is not claimable (2 running distill rows with a live lease hold both slots), start no drain: 5 s later the log has no `job_drain` line and the job is still queued with `attempts` 0. The same for `pa nightly --no-backup` with no claimable job.

### Step 3. Input window and segments

- **S5-3A.** Window: a claim of a distill job sets `window_from` = the `distill_off` of the session and `window_to` = the size of the transcript, both at the claim. They are NULL on a queued row that no process claimed.
- **S5-3B.** Owner scan: after the job, each typed record of the window with `origin.kind = "human"` has a confirmed `owner_inputs` row (`prompt:<promptId>`, kind `typed`, the cleaned and masked words), also a record that no hook saw; the unconfirmed row of a prompt hook whose record is in the window is confirmed. A typed record with no `origin` gets no row.
- **S5-3C.** A window with no segment record (R11) makes no call: the job is `done`, `calls` 0, and `distill_off` = `window_to`.
- **S5-3D** (gate: step 4). Segment lines are as R10: the labels, the order of records, the numbers from 1.
- **S5-3E** (gate: step 4). Caps: OWNER content ≤ 2,000 bytes, CLAUDE ≤ 1,500, TOOL input ≤ 200, ERROR text ≤ 300; a cut is at a character boundary (a test with 2-byte and 3-byte characters at the cap).
- **S5-3F** (gate: step 4). Mask: a B.1 secret in an assistant text, a command or an error text is `[REDACTED:<kind>]` in stdin, and the secret is in no stdin of any call.
- **S5-3G** (gate: step 4). Dropped records (R10, last paragraph) give no line: a tool result with no error, metadata, a typed record with no confirmed owner row.
- **S5-3H** (gate: step 4). Pieces (R11): the segment lines of one call are at most 30,000 bytes; a window with more gives consecutive pieces, no line is lost or sent twice, the numbers go on across pieces, and after each call `distill_off` is the end offset of its piece (the stub can read it at its next call).
- **S5-3I** (gate: step 4; the cap sentence: step 6). At most 3 calls per job. If the window has more pieces, the job ends `done` after 3 calls in its present claim (its row `calls` is 3 for a job with one claim; see S5-6C for a job claimed again) and `distill_off` at the end offset of piece 3, and a queued distill job of the session with the trigger `continue` exists; the same drain claims it. A window of 7 pieces ends as 3 jobs with 3, 3 and 1 calls, all `done`, and `distill_off` = the size. When the third call of a job is also the call that reaches the daily cap and the window has more pieces, the 3-piece rule wins: the job ends `done`, the `continue` job is queued, and `distill_off` is the end offset of piece 3; the `continue` job, when it is claimed while the day is at the cap, goes back as S5-6D.
- **S5-3J** (gate: step 4). Context block (R12): the active entries of the primary project file and of the common file as lines, newest first, whole lines, at most 6,000 bytes; proposed, archived and rejected entries and entries of another project are not in it.

### Step 4. The model call

- **S5-4A.** The arguments of each call are exactly these 15: `-p`, `--model`, `haiku`, `--output-format`, `json`, `--max-budget-usd`, `0.05`, `--strict-mcp-config`, `--mcp-config`, `{"mcpServers":{}}`, `--tools`, the empty string, `--setting-sources`, the empty string, `--no-session-persistence`. The program is the file that `PA_CLAUDE_BIN` names, run with no shell.
- **S5-4B.** The environment of the call has `PA_DISTILLER=1` and the variables of the drain. The cwd is `PA_HOME/tmp/distill-<job id>`; it is empty at each call; it does not exist after the job, also after a failed call and after a timeout.
- **S5-4C.** stdin is as R9: it starts with the Appendix I text, then `SEGMENTS`, the lines of the piece, `KNOWN ENTRIES`, the context lines.
- **S5-4D.** The envelope (J.3): with exit 0, one JSON object and `is_error` false the call succeeded. `jobs.calls` counts the calls; `tokens_in` = the sum of `input_tokens` + `cache_creation_input_tokens` + `cache_read_input_tokens`; `tokens_out` = the sum of `output_tokens`; `cost_usd` = the sum of `total_cost_usd`. The `job` line has the same numbers. With an empty `result` for every piece the job ends `done`, `distill_off` = `window_to`, `distill_fails` 0.
- **S5-4E.** A failed call (exit 3; `is_error` true; stdout `not json`; stdout empty) follows R13: the job is `failed` with `ended_at`; the first failure gives `distill_fail_off` = the `distill_off` and `distill_fails` 1; a failure of the next job at the same offset skips the window (`distill_off` = `window_to`, `distill_fails` 0, one `distill_skip` line). A failure of piece 2 keeps `distill_off` at the end offset of piece 1 and sets `distill_fail_off` to it. A success between two failures (the offset moved) starts the count again. **Changed by f41-model-retry:** a call with no J.3 envelope, a timeout with no envelope, and a failed call whose envelope has 0 output tokens are "no answer": the job goes back to `queued` and no failure is counted (f41 contract, clauses F41-A and F41-B). The rule of this paragraph holds for a bad answer.
- **S5-4F.** Timeout: with `PA_DISTILL_TIMEOUT_S=2` and a stub that starts a child process and then waits 60 s, the call fails as S5-4E, the drain ends within 30 s, and the stub and its child are gone within 20 s after that (the process group was killed). **Changed by f41-model-retry:** a call with no J.3 envelope, a timeout with no envelope, and a failed call whose envelope has 0 output tokens are "no answer": the job goes back to `queued` and no failure is counted (f41 contract, clauses F41-A and F41-B). The rule of this paragraph holds for a bad answer.
- **S5-4G.** Recursion guard (I13): `pa hook prompt` and `pa hook session-start` that the stub runs with its environment change no store row, print nothing and log `distiller_guard_hit`.

### Step 5. Output lines become entries

- **S5-5A.** A valid `rule` or `decision` line (R14) whose quote is in its OWNER segment becomes one entry in the primary project file of the session: `origin` `distiller`, `trust` `owner`, `status` `proposed`, `changed_chain` `distiller`, the `kind`, `text`, `why` and `priority` of the line; one `sources` row with the `source_id` and kind of the owner input of that segment, the quote and `verified` 1. With priority `important` or `normal`, scope `project` and no flag: `hold` 0 and no question.
- **S5-5B.** Dropped lines (R14) store nothing and count in `lines_invalid`: a quote that is not in the named OWNER segment; a `seg` that names a CLAUDE or TOOL segment, also when the quote is in that segment; an unknown `seg`; a line that is not a JSON object (when another counted line is one); a bad `kind`, `priority` or `scope`; a `text` of 400 bytes; `scope` `all` with `task` or `dead_end`; each line after the tenth.
- **S5-5C.** I10: after every drain, no entry with `origin` `distiller` and kind `rule` or `decision` has a `trust` other than `owner`. A valid `task` or `dead_end` line with an empty quote becomes an entry with `trust` `claude` and no `sources` row.
- **S5-5D.** The `job` line has `lines_valid` and `lines_invalid` as R14; the job ends `done` and `distill_off` moves as R11. No entry text, quote or segment text is in `events.jsonl`.
- **S5-5E.** Hold (4.8): a line with priority `critical`, or with scope `all` (the entry is then in the common file), is `proposed` with `hold` 1 and has one pending `questions` row.
- **S5-5F.** Duplicates (4.8): a line that is a duplicate of an active or proposed entry makes no entry; if that entry has `origin` `pa_save`, one `capture_both` line with its `entry_id` is logged. A line that is a duplicate of a rejected or an archived entry makes no entry and logs `distill_drop`.
- **S5-5G.** Non-JSON result (R14): a result of only prose (one or more counted lines, none a JSON object) fails the call as S5-4E: the job is `failed`, `distill_fails` counts, no entry is stored. An empty result and a result of only blank lines and fence lines is a success with `lines_valid` 0 and `lines_invalid` 0.
- **S5-5H.** Mask at write (R15, I6): a line whose `text` or `why` holds a B.1 secret (for example a GitHub token) is stored with `[REDACTED:github]` in its place; a task or dead_end line whose `quote` holds a B.1 secret is stored with the secret masked in the stored quote the same way; and the secret is in no column of any store file and not in `events.jsonl`.
- **S5-5I.** Fencing at the write (the three variants of S5-1J, the `queued` variant with its future `not_before`): when the running row changes during the call and the call then returns valid lines, no entry and no `sources` row is written and `lease_lost` is logged.
- **S5-5J.** A fenced result: valid lines between a line ```` ```json ```` and a line ```` ``` ```` are stored as S5-5A; the two fence lines count in neither `lines_valid` nor `lines_invalid`.
- **S5-5K.** A mixed result: with a sentence of prose, a valid line and a line of broken JSON, the valid line is stored, the job ends `done`, `lines_valid` is 1 and `lines_invalid` is 2.

### Step 6. Daily cap

- **S5-6A.** Before each call the job adds 1 to `cap_days.calls` of the cap day of the call start (R16); a missing row is made. The stub, which reads the store at its call, already sees its own call counted. After the call the job adds `tokens_in` + `tokens_out` of the envelope to `cap_days.tokens`. A failed call counts 1 call.
- **S5-6B.** The cap day follows `PA_TZ`: a call at 19:00 UTC with `PA_TZ=Asia/Kolkata` counts in the next calendar day.
- **S5-6C.** (Precedence with S5-3I: the 3-piece rule wins.) A job that reaches the cap (its increment makes `calls` equal to the cap) at its first or second call, with pieces left, stops after that call: its piece is finished as usual, `distill_off` is the end offset of that piece (the last finished piece), the row is `queued` with `not_before` = the next local midnight (R16), `attempts` stays as the claim set it, `ended_at` is NULL, and one `distill_capped` line is logged with its `job_id`; the drain ends with `why` `capped` (it claims no other job, other queued jobs are untouched, and `claimed` counts this job). The 3-piece limit counts the calls of the present claim only: a job that goes back and is claimed again (S5-6E) may make up to 3 calls in the new claim, and its row `calls` sums the calls of all its claims. A job whose last piece is the call that reaches the cap ends `done`. When the third call of a job is also the call that reaches the daily cap and the window has more pieces, the 3-piece rule wins: the job ends `done`, the `continue` job is queued, and `distill_off` is the end offset of piece 3; the `continue` job, when it is claimed while the day is at the cap, goes back as S5-6D.
- **S5-6D.** A distill job that is claimed while `cap_days.calls` of the day is at or over the cap goes back at once; this holds also for an empty job (R4), because the cap check comes first after the claim (LLD 7.6): `queued`, `not_before` = the next local midnight, no call, `calls` unchanged, `attempts` as before the claim, `distill_off` unchanged (its value at the claim), one `distill_capped` line. The drain then ends: it claims no other job, and its `job_drain` line has `why` `capped` and `claimed` = the number of jobs it claimed, counting the one it returned.
- **S5-6E.** After that midnight (a drain with a later `PA_NOW`) the job is claimed and runs: the calls count in the new cap day.
- **S5-6F.** The cap holds for parallel drains: with cap 3 and 6 queued jobs of 6 sessions (one piece each), two drains at the same time make exactly 3 calls, and `cap_days.calls` is 3. A job with 0 finished calls in this claim whose increment before its first call would pass the cap (another drain took the last call) is treated exactly as a claim at the cap (S5-6D): no call, the increment is not kept, `attempts` goes back to its value before the claim, the row is `queued` with `not_before` = the next local midnight, `distill_off` is unchanged (its value at the claim), one `distill_capped` line is logged, and the drain ends with `why` `capped`. A job with 1 or 2 finished calls in this claim whose next increment would pass the cap makes no further call and behaves as S5-6C: `queued`, `not_before` = the next local midnight, `attempts` kept as the claim set it, `distill_off` at the end offset of its last finished piece, one `distill_capped` line, and the drain ends with `why` `capped`. After the two drains of this clause 3 jobs are `done` with `attempts` 1 and 3 are `queued` with `attempts` 0; each returned job has the midnight `not_before`, and a job that no drain claimed has `not_before` NULL.
- **S5-6G.** The default cap is 100: with no `distill_daily_cap` key and a seeded row of 100 calls today, a claim goes back as S5-6D; with 99 it makes one call.

## 5. Gate map

| Step | Test files of the hidden set | Clauses |
|---|---|---|
| 1 | `test_j1_*.py` | S5-1A to S5-1G, S5-1K, S5-1L |
| 2 | `test_j2_*.py` | S5-2A to S5-2H |
| 3 | `test_j3_*.py` | S5-3A to S5-3C |
| 4 | `test_j4_*.py` | S5-4A to S5-4G, S5-3D to S5-3J, S5-1H, S5-1I, S5-1J (no further call, no `distill_off` move, `lease_lost`) |
| 5 | `test_j5_*.py` | S5-5A to S5-5K |
| 6 | `test_j6_*.py` | S5-6A to S5-6G |

The gate of step k runs `run_s5.py 1 … k` and then every released suite (S1 to S4, notes, f4, f6, f7, f9, f10, f19, f28). No released test changes in this work.

## 6. What is NOT tested

- A real model call, real hooks of a live chat, launchd, the real `~/.claude`.
- The week-1 usage alert (7.6 last bullet): it waits for S9 (design decision).
- The scan job, `guard_line` jobs, index jobs, `export`, `pa job run --id`, `pa job list`: work 2 or later stages. Their slot rules are not tested.
- That a hook does not wait for its drain (the child ends at once in every binary that the step 2 tests see).
- The values 30 s, 120 s and 600 s themselves: the tests use the seams of R2. That a home outside a scratch root ignores the seams.
- A key moment of a subagent (it goes through the spool with the parent session).
- The exact 24-hour and 15-minute edges closer than one minute; a lease within 10 minutes of the clock.
- A returning job with `attempts` ≥ 3 that has a queued twin; duplicate trigger names; a queue of 200 rows of mixed types; `last_key_moment_distill` of a trigger that the queue limit dropped.
- The input text of a tool that is not `Bash`; a tool result whose content is a list; a record with more than 30,000 bytes of segment lines; a window that starts or ends inside a record; reserved strings (4.2 step 2) in a segment.
- The form of the `window` field of `distill_skip`; `distill_fail_off` after a skip; the `job` line of a job that goes back to the queue; `pid`, `lease_until` and the window columns of a row that went back.
- A line with a missing key, an unknown key or an empty `why`; a quote found only in a paste-suspect owner input; a conflict (V6) of a distiller line; the count of a line that the verifier refuses (`reserved_text`); the limit of 10 pending distiller questions per project; `created_sid` and `created_chain` of a distiller entry.
- That every chat of the project sees a hold-0 result once (7.5): the tests check the column `changed_chain` = `distiller` only.
- `distill_daily_cap` 0 or negative; a `PA_TZ` that is not a zone name; a day with a daylight-saving change.
- A session with no primary project (the target of a `scope: project` line).

## 7. Owner answers (2026-12-20) and differences from the LLD

No question is open. The answers:

- **Step order.** Kept. The segment text of step 3 (S5-3D to S5-3J) and the lease renewal, drain limit and fencing of step 1 (S5-1H, S5-1I, S5-1J) show only while a call of the stub runs, so their hidden tests are in the step 4 set.
- **Slots and `chain_repair`.** A running `chain_repair` row uses its own slot and does not block a distill claim (R7, S5-1K).
- **stdin layout (R9, R10, R12) and trigger names (R5).** The rulings stand.
- **Released tests.** No released test changes. If a released test fails because of a new distill job, the builder reports it and does not edit the test.
- **Gate time.** Each gate has `timeout_s` 1200: the released suites alone took 170 s on 2026-12-20 at a load average of 3 to 7, and the gate of step 6 needs about 710 s at a normal load.

Deliberate differences from the LLD text (f16, the mask at write of D-3, was agreed by Pratik 2026-12-14; D-1, D-2 and D-4 to D-7 were decided by the agent under D337, two-way; the LLD gets the same text later):

- **D-1. Test seams (R2), an addition to LLD section 0.** `PA_JOB_RENEW_S`, `PA_DISTILL_TIMEOUT_S`, `PA_DRAIN_LIMIT_S`; honoured only under a scratch root; the LLD values 30 s, 120 s and 600 s are the defaults.
- **D-2. The event `job_drain` (R6), a small addition to Appendix D.** Fields `pid`, `claimed` and `why` (`empty`, `limit`, `capped`). It makes "spawn only if a claimable job exists" (7.7) checkable (S5-2G, S5-2H).
- **D-3. Mask at write for distiller lines (R15, f16).** LLD 4.4 V4 says a secret refuses the write. For origin distiller only, the secret is masked and the line is stored; f16 was agreed by the owner after the LLD and wins. `pa save` keeps the V4 refusal.
- **D-5. Expired leases of other job types (R7).** LLD 7.7 returns every running job with an expired lease, of every type. The runner of this work handles distill rows only; `chain_repair` keeps its own claim in `pa nightly` (decision D2 of this work), and the other types get their runner in later work.
- **D-6. A job whose last piece reaches the cap ends `done` (S5-6C).** LLD 7.6 says a job that reaches the cap goes back to `queued`. Here that holds only when pieces are left; with nothing left to run the job ends `done`.
- **D-7. A drain ends at the daily cap (S5-6C, S5-6D, S5-6F).** LLD 7.7 says a drainer claims jobs until none is claimable or 600 s pass. Here a drain also ends when a job that it claimed goes back for the cap; its `job_drain` line then has the new `why` value `capped`, and `claimed` counts the returned job.
- **D-4. Fence lines and non-JSON lines (R14).** LLD 7.5 says "A non-JSON result fails the job". Here a fence line is skipped, a single non-JSON line is an invalid line (dropped and counted), and the call fails only when no counted line is a JSON object.

# Part 2. Extract of the LLD (word for word)

Source: `docs/design/lld.md`. Section numbers in Part 1 name these texts. Text of the LLD that is not here is not needed for a test.

---

**Extract: Section 0: time and test seams**

- **Time.** Stored and logged time is UTC (RFC 3339, millisecond precision). "After T" means strictly later; tests that need an order advance `PA_NOW`. The "cap day" of a UTC time is its calendar date in the time zone `PA_TZ` (default: the system zone).
- **Test seams** (every `pa` process reads them): `PA_HOME` (state folder, default `~/.local/state/plot-armor`), `PA_NOW` (RFC 3339; replaces the clock, but only when `PA_HOME` is under a scratch root (B.5); otherwise it is ignored and logged `pa_now_ignored`), `PA_TZ`, `PA_CLAUDE_HOME` (default `~/.claude`; holds `projects/`, `settings.json`, `commands/`), `PA_CLAUDE_BIN` (default `claude` on PATH; a stub in tests), `PA_EMBED_URL` (default `http://localhost:11434`), `PA_EMBED_MODEL` (default `bge-m3`), `PA_NO_LAUNCHD=1` (install and uninstall skip launchd), `PA_NO_SPAWN=1` (no detached `pa job run`; tests run jobs with `pa job run --drain`), `PA_SCRATCH_ROOTS` (colon list; replaces the B.5 scratch roots, honoured only when `PA_HOME` is under a B.5 root).

---

**Extract: Section 1.2: hooks (rules 6 and the event table)**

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

---

**Extract: Section 4.2: cleaning**

### 4.2 Cleaning (every stored free-text field)

Applies to entry `text`, `why`, `labels`, the quote, handoff fields, guard `reason`, `shape`, `alternative`, question text, and `owner_inputs.words`:
1. Replace each char U+0000 to U+001F, U+007F, U+2028, U+2029 with one space; collapse runs of spaces; trim.
2. Reserved strings (case-insensitive substring after step 1): `[plot armor]`, `pa-r` followed by 8 hex chars, `critical (always follow)`, `all projects (common`, `index (open one`, `open handoff notes`, `waiting for the owner`, `how to use plot armor`, `plot-armor:begin`, `plot-armor:end`, `<system-reminder`, `</system-reminder`, `[q:`, `<!--`, `-->`. In a model-written field (save, handoff, question parts taken from entries) a hit refuses the write: `reason: reserved_text`. In a code-written field from tool output (guard fields) each hit is replaced with `[x]`. In owner words each hit except `[q:` is replaced with `[x]` (a typed tag stays readable for 4.11).
3. Secret masking (B.1) for stored transcript-derived text; for `pa save` and handoff fields a secret refuses the write (V4).

---

**Extract: Section 4.3: owner-input records and lookup**

### 4.3 Owner-input records and lookup

**Provenance.** Owner inputs come only from main-chat hook events (`hook prompt`, `hook post-tool`) and the scan of main transcript files, only from a session with `sessions.interactive = 1`, and (typed records) only from a record with `"origin":{"kind":"human"}` (J.1). Data (all 6,014 transcript files, 2026-12-02): `sdk-cli` 5,440; `claude-desktop` 482, of which 142 not scratch and only 21 hold an `origin.kind = "human"` record; `cli` 84 (82 not scratch); `sdk-ts` 1 (owner decision Q7).

`sessions.interactive` (NULL = not known yet) is set by hooks and the scan. It never moves from 1 to 0; a 0 from (a) is final:
- (a) 0: the entrypoint is not in `config.interactive_entrypoints` (default `["cli","claude-desktop"]`), the session is scratch (B.5), or its first user record starts with `PA-DISTILLER`. The hook reads env `CLAUDE_CODE_ENTRYPOINT` (C20), the scan the first user record's `entrypoint`. `sdk-cli` = `claude -p`; `sdk-ts` = Agent SDK.
- (b) 1: a typed record (rules below) carries `origin.kind = "human"`. The scan tests this; a hook tests it on the last 64 KB of `transcript_path` while the value is NULL.
- (c) 1: the hook env says `cli` and (a) does not apply (a headless child of a `cli` chat has `sdk-cli`).
- (d) 0, which only the scan can move to 1 by (b): the first typed record has no `origin`. A hook decides `claude-desktop` only by (b) until probe C21 gives a hook-side value (an agent's `claude -p` run inside a desktop chat inherits `claude-desktop`).
- (e) A session that joins a chain (9.7) with NULL takes its predecessor's value.
- Order: (a) wins over all; (b), (c), (d) and (e) apply only while the value is NULL, except that the scan's (b) moves a 0 from (d) to 1. Hooks set (a) to (c); the scan sets (a), (b) and (d).
- Fail closed: no owner input while the value is not 1. Log `owner_input_skipped` once per session (`why`: `not_interactive`, `scratch`, `missing`, `no_origin`). `pa doctor` fails when the last 7 days hold typed records in non-scratch `cli` or `claude-desktop` sessions and none of them has `origin.kind = "human"` (Claude Code dropped or renamed the field). Never from subagent files.
- **Harness opt-in** (the only exception; Stage 2, 14.3): `config.harness_scripted_owner = true`, written by the harness before the run and honoured only when `PA_HOME` is under a scratch root (the live store ignores it). With it, `sdk-cli` sessions get 1, rows are confirmed without the `origin` test, and typed text can apply a strict option (owner decision 2; 4.11). A `PA-DISTILLER` session stays 0 (rule (a) wins).
- **Confirmed rows.** A row written by `hook prompt` or `hook post-tool` starts with `confirmed = 0` and is not owner input until the scan sets `confirmed = 1`: a typed row when the scan finds its record (same chain, same `text_sha`, ±5 s) with `origin.kind = "human"`; a pop-up row when the scan finds the user record with that `tool_use_id` and a `toolUseResult`. A row the scan writes itself is confirmed at once (it has read the record). A hook row whose record has no `origin.kind = "human"`, or that is still 0 when the scan cursor is 60 s past its `ts` or 24 hours have passed, is deleted (log `owner_input_revoked`). Pane rows are confirmed at once. `hook prompt` writes a typed row only when the value is 1, after the typed-record rules below (empty after them → not owner input).

Records (`owner_inputs`):
- **Typed.** Written by `hook prompt` (source `prompt:<prompt_id>`). The scan writes a message the hook missed: source `prompt:<promptId>` if the record has `promptId` (equality with the hook value: C4), else `tx:<uuid>` (no sid, so a record copied into a successor file maps to the same id). Dedup: the same chain and the same `text_sha` = SHA-256 of `norm(words)` within ±5 s is one message; the second writer (hook, scan or spool replay) skips it. A typed record is a user record with no `isMeta`, no `isCompactSummary`, no `tool_result` block, reminders removed, not starting with a `WRAPPER_PREFIXES` value (B.3) or `[Request interrupted`; a `/pa …` command is typed, with its args as words: the scan reads a record that holds `<command-name>/pa</command-name>` in its first 200 bytes (either order with `<command-message>`) and takes the `<command-args>` content (shape: C2).
- **Words kept:** cleaned (4.2) and masked; text between triple-backtick fences removed; lines starting with `>` removed. Paste suspect (best effort): more than 2,000 bytes or more than 30 lines.
- **Pop-up.** One row per question of an AskUserQuestion call, source `popup:<tool_use_id>:<i>` (i = question index from 0). Read from the user record's `toolUseResult` (`questions[i].question`, `questions[i].options[].label`, `answers` = `{question: answer}`; J.1), or from the hook `tool_response` with the same shape (C3). `question` = the question text + option labels (model-written; cleaned by 4.2 step 1 and masked only); `labels` = the chosen labels (a multi-select answer is split on `, `); `words` = the answer string. An answer that equals no option label is free text ("Other"). `QA_RE` (B.3) is the last resort when `toolUseResult` is missing.
- **Pane.** `pane_actions` row; words = `<action> <target> <value>` (11.2).

Lookup for a quote:
1. Search space: confirmed rows of the chain, newest first, at most 200 rows and 7 days.
2. Match = `norm(quote)` is a substring of `norm(words)`. A non-paste-suspect match is preferred; then newest wins.
3. On a miss, or when an unconfirmed row would match: scan the chain's main transcripts from their cursors (inline, limit 2 s), then search again. An unconfirmed row never matches.
4. The `question` field is never searched for a quote.

**Session trust.** `pa save`, `pa answer` and every session-bound command (G.1) take the session from env `CLAUDE_CODE_SESSION_ID` (missing → exit 2 `no_session`; C19). The session must be live: a `sessions` row with `last_hook_at` at most 24 hours old (1.2 rule 5); else exit 1 `session_not_live`. No command creates a session row; only hooks and the scan do. The quote must be in that chain's owner words. The model can set the env var and so borrow another live chat's owner words; known limit (11.5).

---

**Extract: Sections 4.4 and 4.5: verifier**

### 4.4 Verifier, in order

V1 runs first. V2 to V4 only read. Before the lock, `pa save` embeds `text + "\n" + why` (9.4 call, timeout 2 s; a failure skips the meaning part and logs `embed_fail`) and reads the candidates of the other files (4.7). V5, V6, the id allocation, the insert and the `entry_vecs` row run in ONE `BEGIN IMMEDIATE` transaction of the target file, so two chats that save the same rule into one file at once get one entry and one duplicate (two saves into different files can both pass; the level sweep of 4.7 reports them). V5 and V6 compare the stored `entries.tokens` and `entries.neg`, so no tokenising happens inside the lock.

| # | Check | Result |
|---|---|---|
| V1 | Schema (4.1 limits, enums), cleaning (4.2) | usage error exit 2; reserved text → `refused`, `reserved_text` |
| V2 | Quote in owner words (4.3) | rule/decision: miss → `refused`, `quote_not_found`; match only in a paste-suspect message → `refused`, `quote_in_paste` (pasted text creates only dead ends); task/dead_end with no match → trust claude (or tool); with a match only in a paste-suspect message → trust tool |
| V3 | Text follows from quote (4.5); `near_duplicate`, `md_duplicate`, `md_conflict` (4.7) | flags |
| V4 | Secret scan (B.1) on text, why, quote, labels | `refused`, `secret:<kind>` |
| V5 | Duplicate (4.7) | table 4.8 |
| V6 | Contradiction (4.6) | conflict record |

Nothing is stored for a refusal; the log holds reason and lengths only.

Trust: a verified quote in owner words, not paste-suspect → `owner` (source row: kind of that owner input, `verified = 1`); an unmatched quote of a task or dead end is stored as a source with kind `claude` or `tool`, `verified = 0`; no quote or `--source claude` → `claude`; `--source tool` → `tool`; guard capture → `code`; migration → `imported`; handoff → `claude`. When the owner accepts a flagged entry (4.12), the answer's source id is added to `sources` (`verified = 1`, kind typed, popup or pane) and trust becomes `owner`.

### 4.5 Text-follows-from-quote check (V3)

Code only, using Appendix A. `Q` = content tokens of the quote, `T` = content tokens of the text.

| Flag | Condition |
|---|---|
| `short_quote` | `|Q| < 2` |
| `weak_support` | `|T| = 0`, or `|Q ∩ T| / |Q| < 0.50` (when `|Q| > 0`), or `|T \ Q| / |T| > 0.70` |
| `polarity_mismatch` | `polarity(quote) ≠ polarity(text)` (A.3) |

A flagged entry gets hold 1 and the flag question. Flags never refuse. Example: quote "never put Claude traces in git", text "No Claude traces in commits, PRs, tags or releases": Q = {claud, trac, git}, T = {claud, trac, commit, pr, tag, releas}; 2/3 = 0.67 ≥ 0.50; 4/6 = 0.67 ≤ 0.70; both negative → no flag.

V3 is a word-overlap check, not a security control; the strict pop-up (3.2) and the "(proposed)" mark are the controls. Calibration: Stage 1 S1-e; only the 0.50 and 0.70 thresholds may change, by a signed-off LLD amendment.

---

**Extract: Sections 4.7 and 4.8: target file, duplicates, save result table**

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

---

**Extract: Section 7: distiller and job runner**

## 7. Distiller (safety net) and job runner

### 7.1 Key moments

`cmd` = `tool_input.command` of a Bash call (main or subagent; subagent matches go through the spool with the parent session).

| Type | Source | Rule |
|---|---|---|
| commit | PostToolUse | `cmd` matches `(^|[;&|(]\s*)git\s+(-C\s+\S+\s+)?commit\b` |
| pr | PostToolUse | `cmd` matches `\bgh\s+pr\s+(create|merge)\b` or `\bglab\s+mr\s+(create|merge)\b` |
| build_fail | PostToolUseFailure | `cmd` matches `\b(make|go\s+(build|test|vet)|(npm|pnpm|yarn|bun)\s+(run\s+)?(build|test)|cargo\s+(build|test)|pytest|python3?\s+-m\s+pytest|gradle|mvn|swift\s+(build|test)|xcodebuild|tsc)\b` |
| guard | PostToolUseFailure or the scan | 8.1 |

A PostToolUse event counts as success (a failed Bash call goes to PostToolUseFailure; UNVERIFIED, C12). The scan applies the same rules to tool_use / tool_result pairs of main and subagent transcripts (a result with `is_error: true` = failure), so key moments are found even if a hook event is missing. Each key moment writes `key_moments` (detail masked, ≤ 300 bytes); the key `tool_use_id` dedups hook, scan and copied records.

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

- **Queue.** A trigger inserts a job only if no `queued` job of the same (type, project, sid) exists; otherwise it adds its trigger to that job's `trigger` list. A `running` job does not block an insert.
- **Window.** A distill job's window is fixed at claim: `window_from` = `distill_off`, `window_to` = the transcript size at that moment. Neither is written before the claim.
- **Drain.** A hook that queued a job, and `pa nightly`, spawn one detached `pa job run --drain`, but only if a claimable job exists. A drainer claims jobs one by one until none is claimable or 600 s pass.
- **Claim** (one `BEGIN IMMEDIATE`): first, every `running` job with `lease_until < now` goes back to `queued`, or to `failed` when its `attempts ≥ 3`; if a `queued` job of the same (type, project, sid) already exists, the returning job's triggers are merged into it and the returning job ends `dropped` (result `merged:<id>`). Then pick a claimable job: status `queued`, `not_before` null or ≤ now, slot free. Order: jobs with `not_before` set first (oldest `not_before`), then oldest `created_at`. Set `running`, `pid`, `attempts = attempts + 1` (`attempts` changes only here and in the cap undo of 7.6), `started_at`, `lease_until = now + 90 s`.
- **Slots** (count `running` jobs with `lease_until ≥ now`): distill ≤ 2 machine-wide and ≤ 1 per session; `index_words`, `index_meaning`, `embed_entries`, `guard_line` ≤ 1 per project each; `scan` ≤ 1 per session; `chain_repair` ≤ 1; `export` ≤ 1.
- **Lease.** The running process renews `lease_until = now + 90 s` every 30 s.
- **Fencing.** Before each model call and inside each store write, the job checks that its row still has status `running`, its `pid` and its `attempts` value. If not (the lease expired and another process claimed it), it stops, writes nothing and logs `lease_lost`.
- **Distill failure.** A failed distill call (timeout, non-JSON, `is_error`, exit ≠ 0; J.3) ends the job `failed`. `sessions.distill_fails` counts failures with the same `distill_fail_off`; at 2, the window is skipped (`distill_off` jumps over it, log `distill_skip`). `distill_fails` goes back to 0 whenever `distill_off` moves.
- **Index locks.** Index jobs also hold `flock` on `recall/<project_key>.lock` (the OS frees it on a crash).

---

**Extract: Section 8.3: other dead ends**

### 8.3 Other dead ends

Abandoned approaches: `pa save --kind dead_end --source claude` (trust claude). Distiller dead ends: trust claude. Tool output or Claude text never creates a rule or decision (I10).

---

---

**Extract: Section 13: invariants I6, I10, I13**

| I6 | No secret stored: the B.1 scan over every text column of 2.3 and 2.4, views, plan files, logs and the Plot Armor md sections finds nothing (masks are not hits). | all |
| I10 | No active entry with trust claude, tool or code has kind rule or decision. | entries |
| I13 | 0 transcripts start with `PA-DISTILLER`; 0 `distiller_guard_hit` events. If probe C9 shows that hooks fire in a distiller call, the second half becomes: every `distiller_guard_hit` event has no receipt, no store write and no output. | transcripts, events |

---

**Extract: Section 0, terms: `norm`**

| Term | Rule |
|---|---|
| `norm(s)` | Lower case; `’` and `‘` to `'`; `“` and `”` to `"`; each run of whitespace to one space; trim; strip trailing `.,;:!?`. |

---

**Extract: Appendix A: text rules (tokens, lists, polarity, stemmer, Jaccard)**

## Appendix A. Text rules (V3, V5, V6, score, polarity)

A.1 Tokens: apply `norm`; delete `'` between two letters (`don't` → `dont`); split on every char that is not a Unicode letter or digit; drop 1-char tokens that are not digits; drop stop words; stem (A.4). Number token = all digits. Content tokens = what is left, minus list N (removed after stemming, so `stops` → `stop` is removed).

A.2 Lists.
- Stop words: `a an the and or but if then else of to in on at by for with from into onto as is are was were be been being it its this that these those there here we you i me my our your he she they them their his her us so too very just also only all any each every some more most other such than can could should would will shall may might have has had having do does did done doing get got put make made let please ok okay yes go ahead now when what which who how why where about up down out over under again one thing things way like want need`.
- List N (polarity): `never not no dont doesnt didnt isnt arent wont cannot cant without stop avoid forbid forbidden none nothing nobody nowhere neither nor`.
- Hard words (4.9), matched with `has_word`: `never`, `always`, `must`, `hard rule`, `no exception`, `do not`, `don't`, `every time`.

A.3 `polarity(s)` = negative if any token of s (A.1 before stop-word removal) is in list N, else positive.

A.4 Stemmer, in order: (1) `ies` → `y`; (2) else strip a final `s` if the token has 3+ chars and does not end in `ss`; (3) strip `ing`, else `ed`, if 3+ chars remain; (4) strip a final `e` if 3+ chars remain. Examples: traces → trac; trace → trac; releases → releas; commits → commit; prs → pr; claude → claud.

A.5 Jaccard = |A ∩ B| / |A ∪ B| of content-token sets; 0 if both are empty.


---

**Extract: Appendix B.1: secret patterns**

## Appendix B. 0.25 rules copied into this design

Regexes are Python `re` syntax as in 0.25. Go RE2 has no look-around: implement `(?<![…])X` as "X where the char before is not in the class or is the start", and `(?!…)` likewise.

B.1 Secret patterns (kind, regex, group masked: 0 = whole match):

| Kind | Regex | Group |
|---|---|---|
| aws | `(?<![A-Za-z0-9_-])(?:AKIA\|ASIA)[0-9A-Z]{16}` | 0 |
| github | `(?<![A-Za-z0-9_-])gh[pousr]_[A-Za-z0-9]{20,}` | 0 |
| github | `(?<![A-Za-z0-9_-])github_pat_[A-Za-z0-9_]{20,}` | 0 |
| slack | `(?<![A-Za-z0-9_-])xox[abprs]-[A-Za-z0-9-]{10,}` | 0 |
| anthropic | `(?<![A-Za-z0-9_-])sk-ant-[A-Za-z0-9_-]{16,}` | 0 |
| openai | `(?<![A-Za-z0-9_-])sk-[A-Za-z0-9_-]{16,}` | 0 |
| google | `(?<![A-Za-z0-9_-])AIza[0-9A-Za-z_-]{35}` | 0 |
| jwt | `(?<![A-Za-z0-9_-])eyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+` | 0 |
| pem | `-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY-----(?:[^-]\|-(?!----))*-----END [A-Z0-9 ]{0,40}PRIVATE KEY-----` | 0 |
| url | `(?i)\b[a-z][a-z0-9+.-]{1,20}://[^\s/:@]{1,100}:([^\s/@]{3,200})@` | 1 |
| secret | `(?i)\bauthorization["']?\s*[:=]\s*["']?(?:bearer\|basic)\s+([A-Za-z0-9._~+/=-]{8,})` | 1 |
| stripe | `(?<![A-Za-z0-9_-])(?:[sr]k\|pk)_(?:live\|test)_[A-Za-z0-9]{16,}` | 0 |
| stripe | `(?<![A-Za-z0-9_-])whsec_[A-Za-z0-9]{24,}` | 0 |
| gitlab | `(?<![A-Za-z0-9_-])gl(?:pat\|dt\|rt\|cbt\|ptt)-[A-Za-z0-9_-]{20,}` | 0 |
| huggingface | `(?<![A-Za-z0-9_-])hf_[A-Za-z0-9]{30,}` | 0 |
| telegram | `(?<![0-9A-Za-z])\d{8,10}:AA[A-Za-z0-9_-]{33}(?![A-Za-z0-9_-])` | 0 |
| slack | `https://hooks\.slack\.com/(?:services\|workflows\|triggers)/([A-Za-z0-9/_-]{20,})` | 1 |
| cookie | `(?i)\b(?:set-)?cookie["']?[ \t]*:[ \t]*([^\n"']{8,2000})` | 1 |
| cli | `\b(?:mysql\|mysqldump\|mysqladmin\|mariadb)\b[^\n\|;&]{0,200}?\s-p([^\s"']{3,200})` | 1 |
| cli | `\bcurl\b[^\n\|;&]{0,300}?\s(?:-u\|--user)[ =]+["']?[^\s:"']{1,100}:([^\s"']{3,200})` | 1 |
| secret | `(?i)\b(?:password\|passwd\|passphrase\|passcode)[ \t]+(?:is\|was\|:\|=>\|->)[ \t]+["'\x60]?([^\s"'\x60,;]{8,200})` | 1 |
| secret | `(?i)(?:password\|passwd\|passphrase\|secret(?:[_-]?key)?\|token\|api[_-]?key\|apikey\|access[_-]?key\|private[_-]?key)["']?\s*[:=][ \t]*(?:bearer[ \t]+)?("[^"\n]{1,200}"\|'[^'\n]{1,200}'\|[^\s"'\x60,;]+)` | 1 |

(`\|` is a table escape for `|`; `\x60` is a backtick.) For kind `secret`, a quoted value is masked inside its quotes, and the value must pass B.2. A span already starting with `[REDACTED` or `[redacted]` is skipped. Overlapping spans: sort by start, then longest first; a span that overlaps an earlier one joins it and takes the earlier kind; at an equal start and length the first table row wins (`sk-ant-…` gives `anthropic`). Mask: `[REDACTED:<kind>]`.

---

**Extract: Appendix B.2 to B.5**

B.2 Value filter (`_value_ok`): true when the value has 8+ chars, is not only digits, does not fully match `[A-Za-z_.]+`, does not match `[A-Za-z_][\w.]*[(\[]` at its start, and does not fully match `\$\{?\w+\}?|<[A-Za-z_ -]*>|\{\{.*\}\}`.

B.3 Transcript records (`segments`): only records of type `user` or `assistant` with a `message` object. User records with `isMeta` or `isCompactSummary` are skipped. User: `text` blocks (or string content) joined with newlines form the typed text, after removing `<system-reminder>.*?</system-reminder>` (dot matches newline) and trimming; kept only if not empty and not starting with a `WRAPPER_PREFIXES` value: `<task-notification`, `[SYSTEM NOTIFICATION`, `<command-name`, `<local-command`, `<command-message`, `<command-args`, `Caveat:`, `<artifact-content-authored-by-others`, `<bash-input>`, `<bash-stdout>`, `<bash-stderr>`, `This session is being continued`. Each `tool_result` block is a `tool` segment (text of string content, or the joined `text` fields of a list). Assistant: `text` blocks form the assistant text; each `tool_use` block is a `tool` segment `"<name> <input as compact JSON>"`. Pop-up pairs: `QA_RE` = `"([^"]*)"="([^"]*)"` over the AskUserQuestion result text: group 1 = question, group 2 = answer.

B.4 Grammars. `DATE` = `\d{4}-\d{2}-\d{2}`. G1 (decisions line), tried in this order after trimming (blank lines and lines starting `#` or `<!--` are skipped):
- `res`: `^- D(\d+) \[(DATE)\] RESOLVED \[(DATE)\]: (.+?) \| was: (.+)$`
- `sup`: `^- D(\d+) \[(DATE)\] SUPERSEDED by D(\d+) \[(DATE)\]: (.+?) \| because: (.+)$`
- `act`: `^- D(\d+) \[(DATE)\] (.+?) \| why: (.+)$`; else `nowhy`: `^- D(\d+) \[(DATE)\] (.+)$`
- tag at the start of the act/nowhy text: `^\[(rule|decision|task)\] `; a line whose text (after the tag) matches `^(?:SUPERSEDED|RESOLVED|[A-Z]{2,}(?: \[|:| \d{4}-\d{2}-\d{2}))` is malformed; an id < 1 is malformed.
G2 (recall hit id): `^([A-Za-z0-9_-]+)(?:/([A-Za-z0-9_-]+))?:(\d+)$` = session prefix, optional agent prefix, line number.

B.5 Scratch sessions: scratch roots = `/tmp`, `/private/tmp`, `/var/folders`, `/private/var/folders`, `$TMPDIR` (real paths). A session is scratch if its `cwd` or its project root is under a root, or the basename matches `^(lhbench|lhoo)-[0-9]{8}T[0-9]{6}-|^handoff-canary-`. If `PA_HOME` itself is under a scratch root (tests), nothing is skipped.

B.6 `chunk_text(text, 1500)`: trim; ≤ 1,500 → one chunk. Else split on blank lines into paragraphs; a paragraph over 1,500 splits on `(?<=[.!?])\s+` into sentences, and a sentence over 1,500 is cut into 1,500-char pieces. Pieces are packed greedily, joined with a blank line, while the chunk stays ≤ 1,500. Chunks under 20 chars are dropped. Text is masked before chunking.

---

**Extract: Appendix D: log format**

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

---

**Extract: Appendix G.3: config**

### G.3 Config (`config.json`)

| Key | Default |
|---|---|
| `mode` | `capture` or `live` (15.2) |
| `distill_daily_cap` | 100 |
| `weekly_limit_tokens` | null (set from `/usage` before the switch; 7.6, C8) |
| `usage_alert_share` | 0.02 |
| `priority_pass_model` | the Fable model alias (C25) |
| `meaning_search` | true |
| `interactive_entrypoints` | `["cli","claude-desktop"]` |
| `harness_scripted_owner` | false (honoured only with `PA_HOME` under a scratch root; 4.3) |
| `status_compose` | previous statusLine command or empty |
| `export_vault`, `export_common` | false, false |
| `gate2_checker` | empty |

Fixed in 1.0: 9,899 / 2,000 bytes per block; `PROJECT_MD_MAX` 5,200, `USER_MD_MAX` 2,000, `COMMON_MAX` 1,500, `CRIT_BLOCK_MAX` 5,200 bytes; strict question ≤ 1,300 bytes; verifier thresholds (meaning 0.90 until S1-e); RRF k = 60; distiller concurrency 2.

---

**Extract: Appendix I: distiller prompt**

## Appendix I. Distiller prompt (exact text before the segments)

```
PA-DISTILLER v1
You read part of a chat between an owner and an AI coding agent. Find what the agent should remember that the owner decided or stated and that is NOT already in the KNOWN ENTRIES list.
Output only JSON lines, at most 10, no other text. Each line:
{"kind":"rule|decision|task|dead_end","text":"...","why":"...","quote":"...","seg":"S<n>","priority":"critical|important|normal","scope":"project|all"}
Rules:
- rule = a standing instruction that should hold beyond this task; write it in general words. decision = a choice the owner made or approved. task = open work the owner asked for. dead_end = an approach that failed or was abandoned.
- For rule and decision, "quote" MUST be copied exactly from one OWNER segment, and "seg" MUST name that segment. Never quote CLAUDE or TOOL segments.
- Use priority critical only when the owner's words say never, always, must, or a hard rule. scope all only when the owner says a rule or decision applies to all projects.
- text and why: at most 300 characters each, one line, no headings.
- If nothing new is worth keeping, output nothing.
KNOWN ENTRIES and SEGMENTS follow.
```

---

**Extract: Appendix J.1 to J.3: fixture formats**

## Appendix J. Fixture formats (gate inputs; provisional shapes name their probe)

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

**J.3 `$PA_CLAUDE_BIN` stub.** It reads the prompt on stdin and prints one JSON object, exit 0: `{"type":"result","subtype":"success","is_error":false,"result":"<text in the 7.5 format>","num_turns":1,"total_cost_usd":0.0049,"usage":{"input_tokens":2,"cache_creation_input_tokens":14195,"cache_read_input_tokens":649,"output_tokens":4107}}`. `pa` reads `result`, `is_error`, `total_cost_usd`, `num_turns`; `tokens_in` = `input_tokens` + `cache_creation_input_tokens` + `cache_read_input_tokens` (here 14,846); `tokens_out` = `output_tokens`. Exit ≠ 0, `is_error: true`, non-JSON stdout or 120 s → distill failure (7.7). The Fable-pass stub (stdin starts `PA-PRIORITY`) prints the same envelope with `result` = JSON lines in the Appendix K format; the same failure rules apply per batch, with a 300 s limit (12.4).


# Part 3. Helper module and visible example tests

The examples run as `PA_BIN=<binary> python3 tests/pa/examples/test_s5_<n>_example.py`. All six fail on the binary before this work (`.zenkai/s5-distiller/evidence/example-red.txt`).

## `tests/pa/examples/pa_harness.py`

`````python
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
`````

## `tests/pa/examples/test_s5_1_example.py`

`````python
"""Example test of step 1 of s5-distiller (contract clauses S5-1A, S5-1B, S5-1D, S5-1E, S5-1F, S5-1K, S5-1L).

`pa job run --drain` claims queued distill jobs. The jobs of this file are empty jobs (ruling R4: the
window holds no byte), so no step of the work calls the stub.

1. One queued job: the claim sets attempts, pid, started_at and a lease of 90 s, the job ends done and
   one `job` line is logged. A second drain changes nothing.
2. No free slot (2 running distill jobs with a live lease): a queued job waits. An expired lease goes
   back to queued, or to failed at attempts 3. Jobs of other types are not claimed.
3. A job with `not_before` in the future waits until that time.
4. A running `chain_repair` row has its own slot and does not block a distill claim.
Each drain logs one `job_drain` line at its end.
The binary before this work has no `pa job` command (exit 2).
"""
import datetime
import json
import os
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-s5-0001"
OWNER = "from this point run the smoke test before each release, please"
TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
QUOTE = "run the smoke test before each release"

# Appendix I of the LLD, byte for byte (contract ruling R9).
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

# The exact arguments of LLD 7.4 after the program name (contract clause S5-4A).
ARGV = ["-p", "--model", "haiku", "--output-format", "json", "--max-budget-usd", "0.05", "--strict-mcp-config",
        "--mcp-config", '{"mcpServers":{}}', "--tools", "", "--setting-sources", "", "--no-session-persistence"]

# The stub of $PA_CLAUDE_BIN (LLD J.3, contract section 3). It writes one line per call into calls.jsonl
# next to itself and answers call k with item k of plan.json (default: an empty result, exit 0).
STUB = r"""#!%(python)s
import json
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
text = sys.stdin.read()
log = os.path.join(here, "calls.jsonl")
n = 0
if os.path.exists(log):
    with open(log, encoding="utf-8") as f:
        n = len(f.read().splitlines())
with open(log, "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:], "cwd": os.getcwd(), "files": sorted(os.listdir(".")),
                        "distiller": os.environ.get("PA_DISTILLER"), "stdin": text, "pid": os.getpid()}) + "\n")
plan = []
if os.path.exists(os.path.join(here, "plan.json")):
    with open(os.path.join(here, "plan.json"), encoding="utf-8") as f:
        plan = json.load(f)
step = plan[n] if n < len(plan) else {}
if "raw" in step:
    sys.stdout.write(step["raw"])
else:
    print(json.dumps({"type": "result", "subtype": "success", "is_error": step.get("is_error", False),
                      "result": step.get("result", ""), "num_turns": 1, "total_cost_usd": 0.0049,
                      "usage": {"input_tokens": 2, "cache_creation_input_tokens": 14195,
                                "cache_read_input_tokens": 649, "output_tokens": 4107}}))
sys.exit(step.get("exit", 0))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def at(seconds):
    return "2026-12-02T10:%02d:%02dZ" % divmod(seconds, 60)


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def job_id(n):
    return "01%024d" % n


def said(uuid, text):
    return {"type": "assistant", "uuid": uuid, "parentUuid": "u1", "sessionId": SID, "timestamp": NOW_MS,
            "cwd": "/r", "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}


def notes(count=6):
    # Assistant records of more than 200 bytes each: 6 of them make a window of more than 1,000 bytes.
    return [said("a%d" % i, "note %d " % i + "x" * 200) for i in range(count)]


class S5Case(PaCase):
    # Harness rules of contract section 3: a temp HOME, PA_HOME and PA_CLAUDE_HOME, PA_NO_SPAWN=1,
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

    def hook(self, event, name, now, **extra):
        stdin = {"session_id": SID, "transcript_path": self.path, "cwd": self.root, "hook_event_name": name}
        stdin.update(extra)
        code, _, _ = self.pa("hook", event, cwd=self.root, stdin=json.dumps(stdin), now=now,
                             CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)

    def seed_job(self, n, **cols):
        # A jobs row that the test writes (contract ruling R3).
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

    def distill_jobs(self):
        return self.rows(self.common_db(), "SELECT * FROM jobs WHERE type = 'distill' ORDER BY created_at, id")

    def session_row(self):
        return self.rows(self.common_db(), "SELECT * FROM sessions WHERE sid = ?", (SID,))[0]

    def set_distill_off(self, value):
        self.execute(self.common_db(), "UPDATE sessions SET distill_off = ? WHERE sid = ?", (value, SID))

    def drain(self, now=at(30), **extra):
        # `pa job run --drain` in the foreground: exit 0, nothing on stdout.
        code, out, _ = self.pa("job", "run", "--drain", now=now, **extra)
        self.assertEqual((code, out), (0, ""))

    def plan(self, *steps):
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump(list(steps), f)

    def calls(self):
        path = os.path.join(self.stub_dir, "calls.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as f:
            return [json.loads(line) for line in f.read().splitlines()]


class S5Step1Example(S5Case):
    def empty_session(self):
        self.live()
        self.session()
        self.set_distill_off(self.size())

    def test_j1_one_queued_job_is_claimed_with_a_lease_and_ends_done(self):
        self.empty_session()
        self.seed_job(1)
        self.drain()
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"]), ("done", 1, 0))
        self.assertIsInstance(job["pid"], int)
        self.assertGreater(job["pid"], 1)
        started = stamp(job["started_at"])
        self.assertLessEqual(stamp(ms(30)), started)
        self.assertLessEqual(started, stamp(ms(30)) + datetime.timedelta(seconds=300))
        self.assertEqual(stamp(job["lease_until"]) - started, datetime.timedelta(seconds=90))
        self.assertIsNotNone(job["ended_at"])
        self.assertEqual(self.calls(), [])
        lines = [e for e in self.events("job") if e.get("job_id") == job_id(1)]
        self.assertEqual([(e.get("type"), e.get("status"), e.get("attempts"), e.get("calls")) for e in lines],
                         [("distill", "done", 1, 0)])
        self.assertEqual([(e.get("claimed"), e.get("why")) for e in self.events("job_drain")], [(1, "empty")])
        self.drain(now=at(90))
        self.assertEqual(self.job(1), job)
        self.assertEqual(len(self.events("job")), 1)
        self.assertEqual([(e.get("claimed"), e.get("why")) for e in self.events("job_drain")],
                         [(1, "empty"), (0, "empty")])

    def test_j1_slots_expired_leases_and_other_types(self):
        self.empty_session()
        live, dead = "2026-12-02T10:30:00.000Z", "2026-12-02T09:30:00.000Z"
        for n in (1, 2):   # 2 running distill jobs with a live lease: no distill slot is free
            self.seed_job(n, sid="other-%d" % n, status="running", attempts=1, pid=1, started_at=NOW_MS,
                          lease_until=live)
        self.seed_job(3)
        self.seed_job(4, sid="other-4", status="running", attempts=1, pid=1, started_at=dead, lease_until=dead)
        self.seed_job(5, sid="other-5", status="running", attempts=3, pid=1, started_at=dead, lease_until=dead)
        self.seed_job(6, type="guard_line", sid=None, trigger='["guard_block"]')
        self.seed_job(7, type="chain_repair", sid="other-7", status="running", attempts=1, trigger='["nightly"]')
        self.drain()
        got = {n: (self.job(n)["status"], self.job(n)["attempts"]) for n in range(1, 8)}
        self.assertEqual(got, {1: ("running", 1), 2: ("running", 1), 3: ("queued", 0), 4: ("queued", 1),
                               5: ("failed", 3), 6: ("queued", 0), 7: ("running", 1)})
        self.assertIsNotNone(self.job(5)["ended_at"])
        self.assertEqual(self.calls(), [])

    def test_j1_not_before_in_the_future_waits(self):
        self.empty_session()
        self.seed_job(1, not_before="2026-12-02T11:00:00.000Z")
        self.drain()
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"]), ("queued", 0))
        self.drain(now="2026-12-02T11:10:00Z")
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"]), ("done", 1))

    def test_j1_running_chain_repair_does_not_block_a_distill_claim(self):
        self.empty_session()
        self.seed_job(1, type="chain_repair", sid="other-1", status="running", attempts=1, trigger='["nightly"]')
        self.seed_job(2)
        self.drain()
        self.assertEqual((self.job(1)["status"], self.job(1)["attempts"]), ("running", 1))
        self.assertEqual((self.job(2)["status"], self.job(2)["attempts"]), ("done", 1))


if __name__ == "__main__":
    unittest.main()
`````

## `tests/pa/examples/test_s5_2_example.py`

`````python
"""Example test of step 2 of s5-distiller (contract clauses S5-2A, S5-2B, S5-2C, S5-2D).

In mode live, hooks of an interactive session queue a distill job when it is due (LLD 7.2). Every run
has PA_NO_SPAWN=1, so no hook starts a drain.

1. PreCompact queues one job with the trigger `pre_compact`; SessionEnd then adds `session_end` to the
   same queued job (the 7.7 queue rule).
2. The due rule: 999 bytes after `distill_off` queue nothing, 1,000 bytes queue a job.
3. A commit is a key moment: with 4,000 bytes or more it queues a job with the trigger `key_moment` and
   sets `last_key_moment_distill`; a second key moment 14 minutes later adds nothing.
4. In mode capture nothing is queued.
The binary before this work queues no distill job.
"""
import datetime
import json
import os
import re
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-s5-0001"
OWNER = "from this point run the smoke test before each release, please"
TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
QUOTE = "run the smoke test before each release"

# Appendix I of the LLD, byte for byte (contract ruling R9).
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

# The exact arguments of LLD 7.4 after the program name (contract clause S5-4A).
ARGV = ["-p", "--model", "haiku", "--output-format", "json", "--max-budget-usd", "0.05", "--strict-mcp-config",
        "--mcp-config", '{"mcpServers":{}}', "--tools", "", "--setting-sources", "", "--no-session-persistence"]

# The stub of $PA_CLAUDE_BIN (LLD J.3, contract section 3). It writes one line per call into calls.jsonl
# next to itself and answers call k with item k of plan.json (default: an empty result, exit 0).
STUB = r"""#!%(python)s
import json
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
text = sys.stdin.read()
log = os.path.join(here, "calls.jsonl")
n = 0
if os.path.exists(log):
    with open(log, encoding="utf-8") as f:
        n = len(f.read().splitlines())
with open(log, "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:], "cwd": os.getcwd(), "files": sorted(os.listdir(".")),
                        "distiller": os.environ.get("PA_DISTILLER"), "stdin": text, "pid": os.getpid()}) + "\n")
plan = []
if os.path.exists(os.path.join(here, "plan.json")):
    with open(os.path.join(here, "plan.json"), encoding="utf-8") as f:
        plan = json.load(f)
step = plan[n] if n < len(plan) else {}
if "raw" in step:
    sys.stdout.write(step["raw"])
else:
    print(json.dumps({"type": "result", "subtype": "success", "is_error": step.get("is_error", False),
                      "result": step.get("result", ""), "num_turns": 1, "total_cost_usd": 0.0049,
                      "usage": {"input_tokens": 2, "cache_creation_input_tokens": 14195,
                                "cache_read_input_tokens": 649, "output_tokens": 4107}}))
sys.exit(step.get("exit", 0))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def at(seconds):
    return "2026-12-02T10:%02d:%02dZ" % divmod(seconds, 60)


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def job_id(n):
    return "01%024d" % n


def said(uuid, text):
    return {"type": "assistant", "uuid": uuid, "parentUuid": "u1", "sessionId": SID, "timestamp": NOW_MS,
            "cwd": "/r", "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}


def notes(count=6):
    # Assistant records of more than 200 bytes each: 6 of them make a window of more than 1,000 bytes.
    return [said("a%d" % i, "note %d " % i + "x" * 200) for i in range(count)]


class S5Case(PaCase):
    # Harness rules of contract section 3: a temp HOME, PA_HOME and PA_CLAUDE_HOME, PA_NO_SPAWN=1,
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

    def hook(self, event, name, now, **extra):
        stdin = {"session_id": SID, "transcript_path": self.path, "cwd": self.root, "hook_event_name": name}
        stdin.update(extra)
        code, _, _ = self.pa("hook", event, cwd=self.root, stdin=json.dumps(stdin), now=now,
                             CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)

    def seed_job(self, n, **cols):
        # A jobs row that the test writes (contract ruling R3).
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

    def distill_jobs(self):
        return self.rows(self.common_db(), "SELECT * FROM jobs WHERE type = 'distill' ORDER BY created_at, id")

    def session_row(self):
        return self.rows(self.common_db(), "SELECT * FROM sessions WHERE sid = ?", (SID,))[0]

    def set_distill_off(self, value):
        self.execute(self.common_db(), "UPDATE sessions SET distill_off = ? WHERE sid = ?", (value, SID))

    def drain(self, now=at(30), **extra):
        # `pa job run --drain` in the foreground: exit 0, nothing on stdout.
        code, out, _ = self.pa("job", "run", "--drain", now=now, **extra)
        self.assertEqual((code, out), (0, ""))

    def plan(self, *steps):
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump(list(steps), f)

    def calls(self):
        path = os.path.join(self.stub_dir, "calls.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as f:
            return [json.loads(line) for line in f.read().splitlines()]


class S5Step2Example(S5Case):
    def compact(self, now):
        self.hook("pre-compact", "PreCompact", now, trigger="auto", custom_instructions="")

    def commit(self, now, tool_use_id):
        self.hook("post-tool", "PostToolUse", now, tool_name="Bash", tool_use_id=tool_use_id,
                  tool_input={"command": "git commit -m x"},
                  tool_response={"stdout": "", "stderr": "", "interrupted": False})

    def test_j2_pre_compact_queues_one_job_and_session_end_joins_it(self):
        self.live()
        self.session()
        self.add(notes())
        self.compact(at(60))
        jobs = self.distill_jobs()
        self.assertEqual(len(jobs), 1)
        job = jobs[0]
        self.assertTrue(re.fullmatch(r"[0-9A-HJKMNP-TV-Z]{26}", job["id"]))
        self.assertEqual((job["sid"], job["project_id"], job["status"], job["attempts"], job["calls"],
                          job["created_at"]), (SID, self.project_id, "queued", 0, 0, ms(60)))
        self.assertEqual(json.loads(job["trigger"]), ["pre_compact"])
        for col in ("window_from", "window_to", "lease_until", "pid", "not_before", "started_at", "ended_at"):
            self.assertIsNone(job[col], col)
        self.hook("session-end", "SessionEnd", at(61), reason="other")
        jobs = self.distill_jobs()
        self.assertEqual([j["id"] for j in jobs], [job["id"]])
        self.assertEqual(json.loads(jobs[0]["trigger"]), ["pre_compact", "session_end"])
        self.assertEqual(jobs[0]["status"], "queued")

    def test_j2_due_at_1000_bytes_after_distill_off(self):
        self.live()
        self.session()
        self.add(notes())
        self.set_distill_off(self.size() - 999)
        self.compact(at(60))
        self.assertEqual(self.distill_jobs(), [])
        self.set_distill_off(self.size() - 1000)
        self.compact(at(61))
        self.assertEqual(len(self.distill_jobs()), 1)

    def test_j2_key_moment_queues_a_job_once_in_15_minutes(self):
        self.live()
        self.session()
        self.add(notes(20))
        self.assertGreaterEqual(self.size(), 4000)
        self.commit(at(60), "toolu_1")
        jobs = self.distill_jobs()
        self.assertEqual([json.loads(j["trigger"]) for j in jobs], [["key_moment"]])
        self.assertEqual(self.session_row()["last_key_moment_distill"], ms(60))
        self.execute(self.common_db(), "UPDATE jobs SET status = 'done' WHERE id = ?", (jobs[0]["id"],))
        self.commit(at(60 + 14 * 60), "toolu_2")
        self.assertEqual(len(self.distill_jobs()), 1)
        self.commit(at(60 + 15 * 60), "toolu_3")
        self.assertEqual(len(self.distill_jobs()), 2)
        self.assertEqual(self.session_row()["last_key_moment_distill"], ms(60 + 15 * 60))

    def test_j2_mode_capture_queues_nothing(self):
        self.session()
        self.add(notes(20))
        self.compact(at(60))
        self.commit(at(61), "toolu_1")
        self.hook("session-end", "SessionEnd", at(62), reason="other")
        self.assertEqual(self.distill_jobs(), [])


if __name__ == "__main__":
    unittest.main()
`````

## `tests/pa/examples/test_s5_3_example.py`

`````python
"""Example test of step 3 of s5-distiller (contract clauses S5-3A, S5-3B, S5-3C).

A claimed distill job fixes its window and runs the owner scan over it (LLD 7.3, 7.7).

1. The window: `window_from` = `distill_off` and `window_to` = the transcript size, both at the claim.
   The scan stores a typed owner record that no hook saw, and confirms the row of the prompt hook.
2. A window with no OWNER, CLAUDE or TOOL segment makes no call: the job ends done and `distill_off`
   moves to the window end.
The segment text itself (clauses S5-3D to S5-3J) is seen only on the stdin of the stub, so its tests
are in the step 4 set.
The binary before this work has no `pa job` command (exit 2).
"""
import datetime
import json
import os
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-s5-0001"
OWNER = "from this point run the smoke test before each release, please"
TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
QUOTE = "run the smoke test before each release"

# Appendix I of the LLD, byte for byte (contract ruling R9).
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

# The exact arguments of LLD 7.4 after the program name (contract clause S5-4A).
ARGV = ["-p", "--model", "haiku", "--output-format", "json", "--max-budget-usd", "0.05", "--strict-mcp-config",
        "--mcp-config", '{"mcpServers":{}}', "--tools", "", "--setting-sources", "", "--no-session-persistence"]

# The stub of $PA_CLAUDE_BIN (LLD J.3, contract section 3). It writes one line per call into calls.jsonl
# next to itself and answers call k with item k of plan.json (default: an empty result, exit 0).
STUB = r"""#!%(python)s
import json
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
text = sys.stdin.read()
log = os.path.join(here, "calls.jsonl")
n = 0
if os.path.exists(log):
    with open(log, encoding="utf-8") as f:
        n = len(f.read().splitlines())
with open(log, "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:], "cwd": os.getcwd(), "files": sorted(os.listdir(".")),
                        "distiller": os.environ.get("PA_DISTILLER"), "stdin": text, "pid": os.getpid()}) + "\n")
plan = []
if os.path.exists(os.path.join(here, "plan.json")):
    with open(os.path.join(here, "plan.json"), encoding="utf-8") as f:
        plan = json.load(f)
step = plan[n] if n < len(plan) else {}
if "raw" in step:
    sys.stdout.write(step["raw"])
else:
    print(json.dumps({"type": "result", "subtype": "success", "is_error": step.get("is_error", False),
                      "result": step.get("result", ""), "num_turns": 1, "total_cost_usd": 0.0049,
                      "usage": {"input_tokens": 2, "cache_creation_input_tokens": 14195,
                                "cache_read_input_tokens": 649, "output_tokens": 4107}}))
sys.exit(step.get("exit", 0))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def at(seconds):
    return "2026-12-02T10:%02d:%02dZ" % divmod(seconds, 60)


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def job_id(n):
    return "01%024d" % n


def said(uuid, text):
    return {"type": "assistant", "uuid": uuid, "parentUuid": "u1", "sessionId": SID, "timestamp": NOW_MS,
            "cwd": "/r", "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}


def notes(count=6):
    # Assistant records of more than 200 bytes each: 6 of them make a window of more than 1,000 bytes.
    return [said("a%d" % i, "note %d " % i + "x" * 200) for i in range(count)]


class S5Case(PaCase):
    # Harness rules of contract section 3: a temp HOME, PA_HOME and PA_CLAUDE_HOME, PA_NO_SPAWN=1,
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

    def hook(self, event, name, now, **extra):
        stdin = {"session_id": SID, "transcript_path": self.path, "cwd": self.root, "hook_event_name": name}
        stdin.update(extra)
        code, _, _ = self.pa("hook", event, cwd=self.root, stdin=json.dumps(stdin), now=now,
                             CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)

    def seed_job(self, n, **cols):
        # A jobs row that the test writes (contract ruling R3).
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

    def distill_jobs(self):
        return self.rows(self.common_db(), "SELECT * FROM jobs WHERE type = 'distill' ORDER BY created_at, id")

    def session_row(self):
        return self.rows(self.common_db(), "SELECT * FROM sessions WHERE sid = ?", (SID,))[0]

    def set_distill_off(self, value):
        self.execute(self.common_db(), "UPDATE sessions SET distill_off = ? WHERE sid = ?", (value, SID))

    def drain(self, now=at(30), **extra):
        # `pa job run --drain` in the foreground: exit 0, nothing on stdout.
        code, out, _ = self.pa("job", "run", "--drain", now=now, **extra)
        self.assertEqual((code, out), (0, ""))

    def plan(self, *steps):
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump(list(steps), f)

    def calls(self):
        path = os.path.join(self.stub_dir, "calls.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as f:
            return [json.loads(line) for line in f.read().splitlines()]


class S5Step3Example(S5Case):
    def test_j3_window_is_fixed_at_claim_and_the_scan_stores_owner_inputs(self):
        self.live()
        self.session()
        second = "we deploy only from the main branch"
        self.add([self.typed_record(SID, self.root, second, prompt_id="p2", uuid="u2")] + notes())
        self.seed_job(1)
        self.drain()
        job = self.job(1)
        self.assertEqual((job["window_from"], job["window_to"]), (0, self.size()))
        self.assertNotIn(job["status"], ("queued", "running"))
        rows = self.rows(self.common_db(),
                         "SELECT source_id, sid, kind, words, confirmed FROM owner_inputs ORDER BY source_id")
        self.assertEqual(rows, [
            {"source_id": "prompt:p1", "sid": SID, "kind": "typed", "words": OWNER, "confirmed": 1},
            {"source_id": "prompt:p2", "sid": SID, "kind": "typed", "words": second, "confirmed": 1}])

    def test_j3_window_with_no_segment_moves_distill_off_with_no_call(self):
        self.live()
        self.session()
        start = self.size()
        self.set_distill_off(start)
        self.add([{"type": "ai-title", "sessionId": SID, "aiTitle": "t" * 300} for _ in range(4)])
        self.assertGreaterEqual(self.size() - start, 1000)
        self.seed_job(1)
        self.drain()
        job = self.job(1)
        self.assertEqual((job["status"], job["calls"], job["window_from"], job["window_to"]),
                         ("done", 0, start, self.size()))
        self.assertEqual(self.session_row()["distill_off"], self.size())
        self.assertEqual(self.calls(), [])


if __name__ == "__main__":
    unittest.main()
`````

## `tests/pa/examples/test_s5_4_example.py`

`````python
"""Example test of step 4 of s5-distiller (contract clauses S5-4A to S5-4E, S5-3D; rulings R9, R10, R13).

Each piece of a distill job is one call of `$PA_CLAUDE_BIN` (LLD 7.4, J.3). The stub of this file
writes what it gets into `calls.jsonl`.

1. One call: the exact 15 arguments, `PA_DISTILLER=1`, a new empty cwd `PA_HOME/tmp/distill-<job>`
   that is gone after the job, stdin = the Appendix I text, then `SEGMENTS` and the numbered segment
   lines, then `KNOWN ENTRIES`. The job ends done with the tokens and the cost of the envelope, and
   `distill_off` moves to the window end.
2. A failed call (exit 3) ends the job failed and counts in `distill_fails`; a second failure at the
   same offset (`is_error`) skips the window and logs `distill_skip`.
The binary before this work never calls the stub.
"""
import datetime
import json
import os
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-s5-0001"
OWNER = "from this point run the smoke test before each release, please"
TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
QUOTE = "run the smoke test before each release"

# Appendix I of the LLD, byte for byte (contract ruling R9).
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

# The exact arguments of LLD 7.4 after the program name (contract clause S5-4A).
ARGV = ["-p", "--model", "haiku", "--output-format", "json", "--max-budget-usd", "0.05", "--strict-mcp-config",
        "--mcp-config", '{"mcpServers":{}}', "--tools", "", "--setting-sources", "", "--no-session-persistence"]

# The stub of $PA_CLAUDE_BIN (LLD J.3, contract section 3). It writes one line per call into calls.jsonl
# next to itself and answers call k with item k of plan.json (default: an empty result, exit 0).
STUB = r"""#!%(python)s
import json
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
text = sys.stdin.read()
log = os.path.join(here, "calls.jsonl")
n = 0
if os.path.exists(log):
    with open(log, encoding="utf-8") as f:
        n = len(f.read().splitlines())
with open(log, "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:], "cwd": os.getcwd(), "files": sorted(os.listdir(".")),
                        "distiller": os.environ.get("PA_DISTILLER"), "stdin": text, "pid": os.getpid()}) + "\n")
plan = []
if os.path.exists(os.path.join(here, "plan.json")):
    with open(os.path.join(here, "plan.json"), encoding="utf-8") as f:
        plan = json.load(f)
step = plan[n] if n < len(plan) else {}
if "raw" in step:
    sys.stdout.write(step["raw"])
else:
    print(json.dumps({"type": "result", "subtype": "success", "is_error": step.get("is_error", False),
                      "result": step.get("result", ""), "num_turns": 1, "total_cost_usd": 0.0049,
                      "usage": {"input_tokens": 2, "cache_creation_input_tokens": 14195,
                                "cache_read_input_tokens": 649, "output_tokens": 4107}}))
sys.exit(step.get("exit", 0))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def at(seconds):
    return "2026-12-02T10:%02d:%02dZ" % divmod(seconds, 60)


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def job_id(n):
    return "01%024d" % n


def said(uuid, text):
    return {"type": "assistant", "uuid": uuid, "parentUuid": "u1", "sessionId": SID, "timestamp": NOW_MS,
            "cwd": "/r", "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}


def notes(count=6):
    # Assistant records of more than 200 bytes each: 6 of them make a window of more than 1,000 bytes.
    return [said("a%d" % i, "note %d " % i + "x" * 200) for i in range(count)]


class S5Case(PaCase):
    # Harness rules of contract section 3: a temp HOME, PA_HOME and PA_CLAUDE_HOME, PA_NO_SPAWN=1,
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

    def hook(self, event, name, now, **extra):
        stdin = {"session_id": SID, "transcript_path": self.path, "cwd": self.root, "hook_event_name": name}
        stdin.update(extra)
        code, _, _ = self.pa("hook", event, cwd=self.root, stdin=json.dumps(stdin), now=now,
                             CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)

    def seed_job(self, n, **cols):
        # A jobs row that the test writes (contract ruling R3).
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

    def distill_jobs(self):
        return self.rows(self.common_db(), "SELECT * FROM jobs WHERE type = 'distill' ORDER BY created_at, id")

    def session_row(self):
        return self.rows(self.common_db(), "SELECT * FROM sessions WHERE sid = ?", (SID,))[0]

    def set_distill_off(self, value):
        self.execute(self.common_db(), "UPDATE sessions SET distill_off = ? WHERE sid = ?", (value, SID))

    def drain(self, now=at(30), **extra):
        # `pa job run --drain` in the foreground: exit 0, nothing on stdout.
        code, out, _ = self.pa("job", "run", "--drain", now=now, **extra)
        self.assertEqual((code, out), (0, ""))

    def plan(self, *steps):
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump(list(steps), f)

    def calls(self):
        path = os.path.join(self.stub_dir, "calls.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as f:
            return [json.loads(line) for line in f.read().splitlines()]


class S5Step4Example(S5Case):
    def test_j4_one_call_has_the_exact_command_env_cwd_and_stdin(self):
        self.live()
        self.session()
        self.add(notes())
        self.seed_job(1)
        self.drain()
        calls = self.calls()
        self.assertEqual(len(calls), 1)
        call = calls[0]
        self.assertEqual(call["argv"], ARGV)
        self.assertEqual(call["distiller"], "1")
        folder = os.path.join(self.home, "tmp", "distill-" + job_id(1))
        self.assertEqual(os.path.realpath(call["cwd"]), os.path.realpath(folder))
        self.assertEqual(call["files"], [])
        self.assertFalse(os.path.lexists(folder))
        head = PROMPT + "SEGMENTS\n[S1] OWNER typed: " + OWNER + "\n[S2] CLAUDE: note 0 " + "x" * 200 + "\n"
        self.assertEqual(call["stdin"][:len(head)], head)
        self.assertTrue(call["stdin"].endswith("\n[S7] CLAUDE: note 5 " + "x" * 200 + "\nKNOWN ENTRIES\n"))
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"], job["tokens_in"], job["tokens_out"]),
                         ("done", 1, 1, 14846, 4107))
        self.assertAlmostEqual(job["cost_usd"], 0.0049, places=6)
        session = self.session_row()
        self.assertEqual((session["distill_off"], session["distill_fails"]), (self.size(), 0))
        lines = [e for e in self.events("job") if e.get("job_id") == job_id(1)]
        self.assertEqual([(e.get("status"), e.get("calls"), e.get("tokens_in"), e.get("tokens_out")) for e in lines],
                         [("done", 1, 14846, 4107)])

    def test_j4_two_failed_calls_skip_the_window(self):
        self.live()
        self.session()
        self.add(notes())
        self.plan({"exit": 3}, {"is_error": True})
        self.seed_job(1)
        self.drain()
        job = self.job(1)
        self.assertEqual((job["status"], job["calls"]), ("failed", 1))
        self.assertIsNotNone(job["ended_at"])
        session = self.session_row()
        self.assertEqual((session["distill_off"], session["distill_fail_off"], session["distill_fails"]), (0, 0, 1))
        self.assertFalse(os.path.lexists(os.path.join(self.home, "tmp", "distill-" + job_id(1))))
        self.assertEqual(self.events("distill_skip"), [])
        self.seed_job(2, created_at=ms(31))
        self.drain(now=at(40))
        self.assertEqual((self.job(2)["status"], self.job(2)["calls"]), ("failed", 1))
        session = self.session_row()
        self.assertEqual((session["distill_off"], session["distill_fails"]), (self.size(), 0))
        self.assertEqual(len(self.events("distill_skip")), 1)
        self.assertEqual(len(self.calls()), 2)


if __name__ == "__main__":
    unittest.main()
`````

## `tests/pa/examples/test_s5_5_example.py`

`````python
"""Example test of step 5 of s5-distiller (contract clauses S5-5A, S5-5B, S5-5C, S5-5D, S5-5F).

The `result` text of the envelope is JSON lines (LLD 7.5). Each valid line goes through the verifier
with origin `distiller`.

1. Three lines: a decision whose quote is in the OWNER segment S1 becomes one proposed entry (origin
   distiller, trust owner, hold 0, `changed_chain` = `distiller`) with a verified typed source. A rule
   whose quote the owner did not type, and a rule that quotes the CLAUDE segment S2, are dropped and
   counted in `lines_invalid`. No entry text is in the log.
2. A line that is a duplicate of a `pa save` entry makes no entry and logs `capture_both`.
The binary before this work stores no entry with origin distiller.
"""
import datetime
import json
import os
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-s5-0001"
OWNER = "from this point run the smoke test before each release, please"
TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
QUOTE = "run the smoke test before each release"

# Appendix I of the LLD, byte for byte (contract ruling R9).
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

# The exact arguments of LLD 7.4 after the program name (contract clause S5-4A).
ARGV = ["-p", "--model", "haiku", "--output-format", "json", "--max-budget-usd", "0.05", "--strict-mcp-config",
        "--mcp-config", '{"mcpServers":{}}', "--tools", "", "--setting-sources", "", "--no-session-persistence"]

# The stub of $PA_CLAUDE_BIN (LLD J.3, contract section 3). It writes one line per call into calls.jsonl
# next to itself and answers call k with item k of plan.json (default: an empty result, exit 0).
STUB = r"""#!%(python)s
import json
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
text = sys.stdin.read()
log = os.path.join(here, "calls.jsonl")
n = 0
if os.path.exists(log):
    with open(log, encoding="utf-8") as f:
        n = len(f.read().splitlines())
with open(log, "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:], "cwd": os.getcwd(), "files": sorted(os.listdir(".")),
                        "distiller": os.environ.get("PA_DISTILLER"), "stdin": text, "pid": os.getpid()}) + "\n")
plan = []
if os.path.exists(os.path.join(here, "plan.json")):
    with open(os.path.join(here, "plan.json"), encoding="utf-8") as f:
        plan = json.load(f)
step = plan[n] if n < len(plan) else {}
if "raw" in step:
    sys.stdout.write(step["raw"])
else:
    print(json.dumps({"type": "result", "subtype": "success", "is_error": step.get("is_error", False),
                      "result": step.get("result", ""), "num_turns": 1, "total_cost_usd": 0.0049,
                      "usage": {"input_tokens": 2, "cache_creation_input_tokens": 14195,
                                "cache_read_input_tokens": 649, "output_tokens": 4107}}))
sys.exit(step.get("exit", 0))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def at(seconds):
    return "2026-12-02T10:%02d:%02dZ" % divmod(seconds, 60)


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def job_id(n):
    return "01%024d" % n


def said(uuid, text):
    return {"type": "assistant", "uuid": uuid, "parentUuid": "u1", "sessionId": SID, "timestamp": NOW_MS,
            "cwd": "/r", "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}


def notes(count=6):
    # Assistant records of more than 200 bytes each: 6 of them make a window of more than 1,000 bytes.
    return [said("a%d" % i, "note %d " % i + "x" * 200) for i in range(count)]


class S5Case(PaCase):
    # Harness rules of contract section 3: a temp HOME, PA_HOME and PA_CLAUDE_HOME, PA_NO_SPAWN=1,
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

    def hook(self, event, name, now, **extra):
        stdin = {"session_id": SID, "transcript_path": self.path, "cwd": self.root, "hook_event_name": name}
        stdin.update(extra)
        code, _, _ = self.pa("hook", event, cwd=self.root, stdin=json.dumps(stdin), now=now,
                             CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)

    def seed_job(self, n, **cols):
        # A jobs row that the test writes (contract ruling R3).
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

    def distill_jobs(self):
        return self.rows(self.common_db(), "SELECT * FROM jobs WHERE type = 'distill' ORDER BY created_at, id")

    def session_row(self):
        return self.rows(self.common_db(), "SELECT * FROM sessions WHERE sid = ?", (SID,))[0]

    def set_distill_off(self, value):
        self.execute(self.common_db(), "UPDATE sessions SET distill_off = ? WHERE sid = ?", (value, SID))

    def drain(self, now=at(30), **extra):
        # `pa job run --drain` in the foreground: exit 0, nothing on stdout.
        code, out, _ = self.pa("job", "run", "--drain", now=now, **extra)
        self.assertEqual((code, out), (0, ""))

    def plan(self, *steps):
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump(list(steps), f)

    def calls(self):
        path = os.path.join(self.stub_dir, "calls.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as f:
            return [json.loads(line) for line in f.read().splitlines()]


def line(kind, text, why, quote, seg):
    # One result line of LLD 7.5 with priority important and scope project.
    return json.dumps({"kind": kind, "text": text, "why": why, "quote": quote, "seg": seg, "priority": "important",
                       "scope": "project"})


class S5Step5Example(S5Case):
    def fixture(self):
        self.live()
        self.session()
        self.add([said("a0", "I will always deploy on Fridays")] + notes())

    def test_j5_owner_quoted_line_becomes_an_entry_and_other_lines_are_dropped(self):
        self.fixture()
        self.plan({"result": "\n".join([
            line("decision", TEXT, WHY, QUOTE, "S1"),
            line("rule", "Deploy only on Fridays", "The owner said so", "the owner approved a deploy on Friday", "S1"),
            line("rule", "Always deploy on Fridays", "The agent planned it", "I will always deploy on Fridays", "S2")])})
        self.seed_job(1)
        self.drain()
        self.assertEqual(len(self.calls()), 1)
        db = self.project_db(self.root)
        rows = self.rows(db, "SELECT id, kind, text, why, priority, status, hold, trust, origin, changed_chain FROM entries")
        self.assertEqual(len(rows), 1)
        entry = rows[0]
        self.assertEqual({k: entry[k] for k in entry if k != "id"}, {
            "kind": "decision", "text": TEXT, "why": WHY, "priority": "important", "status": "proposed", "hold": 0,
            "trust": "owner", "origin": "distiller", "changed_chain": "distiller"})
        self.assertEqual(self.rows(db, "SELECT entry_id, quote, source_id, source_kind, verified FROM sources"),
                         [{"entry_id": entry["id"], "quote": QUOTE, "source_id": "prompt:p1", "source_kind": "typed",
                           "verified": 1}])
        self.assertEqual(self.rows(self.common_db(), "SELECT id FROM entries"), [])
        job = self.job(1)
        self.assertEqual((job["status"], job["calls"]), ("done", 1))
        self.assertEqual(self.session_row()["distill_off"], self.size())
        lines = [e for e in self.events("job") if e.get("job_id") == job_id(1)]
        self.assertEqual([(e.get("status"), e.get("lines_valid"), e.get("lines_invalid")) for e in lines],
                         [("done", 1, 2)])
        with open(os.path.join(self.home, "logs", "events.jsonl"), encoding="utf-8") as f:
            log = f.read()
        self.assertNotIn(TEXT, log)
        self.assertNotIn("smoke test", log)

    def test_j5_duplicate_of_a_pa_save_entry_logs_capture_both(self):
        self.fixture()
        code, saved = self.pa_json("save", "--kind", "decision", "--text", TEXT, "--why", WHY, "--quote", QUOTE,
                                   cwd=self.root, CLAUDE_CODE_SESSION_ID=SID)
        self.assertEqual((code, saved["status"]), (0, "proposed"))
        self.plan({"result": line("decision", TEXT, WHY, QUOTE, "S1")})
        self.seed_job(1)
        self.drain()
        self.assertEqual(len(self.calls()), 1)
        rows = self.rows(self.project_db(self.root), "SELECT id, origin FROM entries")
        self.assertEqual(rows, [{"id": saved["id"], "origin": "pa_save"}])
        self.assertEqual([e.get("entry_id") for e in self.events("capture_both")], [saved["id"]])
        self.assertEqual(self.job(1)["status"], "done")


if __name__ == "__main__":
    unittest.main()
`````

## `tests/pa/examples/test_s5_6_example.py`

`````python
"""Example test of step 6 of s5-distiller (contract clauses S5-6A, S5-6B, S5-6D, S5-6E).

The daily cap of LLD 7.6: `cap_days` counts the calls and the tokens of a cap day, and a claim at the
cap goes back to the queue.

1. One call at 19:00 UTC with `PA_TZ=Asia/Kolkata` counts in the cap day 2026-12-03 (00:30 local):
   calls 1, tokens = tokens_in + tokens_out of the envelope.
2. With `distill_daily_cap` 1 and one call already counted today, a claimed job goes back to queued
   with `not_before` = the next local midnight, 0 calls and `attempts` 0, and `distill_capped` is
   logged. After that midnight a drain runs the job.
The binary before this work writes no `cap_days` row.
"""
import datetime
import json
import os
import sys
import unittest

from pa_harness import NOW, NOW_MS, PaCase

SID = "sess-s5-0001"
OWNER = "from this point run the smoke test before each release, please"
TEXT = "Run the smoke test before each release"
WHY = "A broken release reached users once"
QUOTE = "run the smoke test before each release"

# Appendix I of the LLD, byte for byte (contract ruling R9).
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

# The exact arguments of LLD 7.4 after the program name (contract clause S5-4A).
ARGV = ["-p", "--model", "haiku", "--output-format", "json", "--max-budget-usd", "0.05", "--strict-mcp-config",
        "--mcp-config", '{"mcpServers":{}}', "--tools", "", "--setting-sources", "", "--no-session-persistence"]

# The stub of $PA_CLAUDE_BIN (LLD J.3, contract section 3). It writes one line per call into calls.jsonl
# next to itself and answers call k with item k of plan.json (default: an empty result, exit 0).
STUB = r"""#!%(python)s
import json
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
text = sys.stdin.read()
log = os.path.join(here, "calls.jsonl")
n = 0
if os.path.exists(log):
    with open(log, encoding="utf-8") as f:
        n = len(f.read().splitlines())
with open(log, "a", encoding="utf-8") as f:
    f.write(json.dumps({"argv": sys.argv[1:], "cwd": os.getcwd(), "files": sorted(os.listdir(".")),
                        "distiller": os.environ.get("PA_DISTILLER"), "stdin": text, "pid": os.getpid()}) + "\n")
plan = []
if os.path.exists(os.path.join(here, "plan.json")):
    with open(os.path.join(here, "plan.json"), encoding="utf-8") as f:
        plan = json.load(f)
step = plan[n] if n < len(plan) else {}
if "raw" in step:
    sys.stdout.write(step["raw"])
else:
    print(json.dumps({"type": "result", "subtype": "success", "is_error": step.get("is_error", False),
                      "result": step.get("result", ""), "num_turns": 1, "total_cost_usd": 0.0049,
                      "usage": {"input_tokens": 2, "cache_creation_input_tokens": 14195,
                                "cache_read_input_tokens": 649, "output_tokens": 4107}}))
sys.exit(step.get("exit", 0))
"""

# A program named as the real model CLI, first on PATH. No test may reach it.
TRAP = '#!/bin/sh\necho called >> "$(dirname "$0")/trap-called"\nexit 97\n'


def at(seconds):
    return "2026-12-02T10:%02d:%02dZ" % divmod(seconds, 60)


def ms(seconds):
    return at(seconds)[:-1] + ".000Z"


def stamp(text):
    return datetime.datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%fZ")


def job_id(n):
    return "01%024d" % n


def said(uuid, text):
    return {"type": "assistant", "uuid": uuid, "parentUuid": "u1", "sessionId": SID, "timestamp": NOW_MS,
            "cwd": "/r", "message": {"role": "assistant", "content": [{"type": "text", "text": text}]}}


def notes(count=6):
    # Assistant records of more than 200 bytes each: 6 of them make a window of more than 1,000 bytes.
    return [said("a%d" % i, "note %d " % i + "x" * 200) for i in range(count)]


class S5Case(PaCase):
    # Harness rules of contract section 3: a temp HOME, PA_HOME and PA_CLAUDE_HOME, PA_NO_SPAWN=1,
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

    def hook(self, event, name, now, **extra):
        stdin = {"session_id": SID, "transcript_path": self.path, "cwd": self.root, "hook_event_name": name}
        stdin.update(extra)
        code, _, _ = self.pa("hook", event, cwd=self.root, stdin=json.dumps(stdin), now=now,
                             CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(code, 0)

    def seed_job(self, n, **cols):
        # A jobs row that the test writes (contract ruling R3).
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

    def distill_jobs(self):
        return self.rows(self.common_db(), "SELECT * FROM jobs WHERE type = 'distill' ORDER BY created_at, id")

    def session_row(self):
        return self.rows(self.common_db(), "SELECT * FROM sessions WHERE sid = ?", (SID,))[0]

    def set_distill_off(self, value):
        self.execute(self.common_db(), "UPDATE sessions SET distill_off = ? WHERE sid = ?", (value, SID))

    def drain(self, now=at(30), **extra):
        # `pa job run --drain` in the foreground: exit 0, nothing on stdout.
        code, out, _ = self.pa("job", "run", "--drain", now=now, **extra)
        self.assertEqual((code, out), (0, ""))

    def plan(self, *steps):
        with open(os.path.join(self.stub_dir, "plan.json"), "w", encoding="utf-8") as f:
            json.dump(list(steps), f)

    def calls(self):
        path = os.path.join(self.stub_dir, "calls.jsonl")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as f:
            return [json.loads(line) for line in f.read().splitlines()]


class S5Step6Example(S5Case):
    def fixture(self, **config):
        self.live(**config)
        self.session()
        self.add(notes())
        self.seed_job(1)

    def cap_days(self):
        return self.rows(self.common_db(), "SELECT day, calls, tokens FROM cap_days ORDER BY day")

    def test_j6_a_call_counts_in_the_cap_day_of_its_start(self):
        self.fixture()
        self.drain(now="2026-12-02T19:00:00Z", PA_TZ="Asia/Kolkata")
        self.assertEqual(len(self.calls()), 1)
        self.assertEqual(self.cap_days(), [{"day": "2026-12-03", "calls": 1, "tokens": 14846 + 4107}])

    def test_j6_a_claim_at_the_cap_goes_back_until_the_next_local_midnight(self):
        self.fixture(distill_daily_cap=1)
        self.execute(self.common_db(), "INSERT INTO cap_days (day, calls, tokens) VALUES ('2026-12-02', 1, 0)")
        self.drain()
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"], job["not_before"]),
                         ("queued", 0, 0, "2026-12-03T00:00:00.000Z"))
        self.assertEqual(self.calls(), [])
        self.assertEqual(self.cap_days(), [{"day": "2026-12-02", "calls": 1, "tokens": 0}])
        self.assertEqual([e.get("job_id") for e in self.events("distill_capped")], [job_id(1)])
        self.drain(now="2026-12-03T00:00:01Z")
        job = self.job(1)
        self.assertEqual((job["status"], job["attempts"], job["calls"]), ("done", 1, 1))
        self.assertEqual(self.cap_days(), [{"day": "2026-12-02", "calls": 1, "tokens": 0},
                                           {"day": "2026-12-03", "calls": 1, "tokens": 14846 + 4107}])


if __name__ == "__main__":
    unittest.main()
`````


## Ruling added after the step 1 gate limit

**R19. Session setup in tests.** The first `hook prompt` of an interactive live session prints the start block (LLD 5.2; LLD 1.2 extract in this contract). A test checks only the exit code (0) of a setup hook call, never its stdout, unless the clause under test is about that output.

**R20. The project file in tests (rules on R3 (b)).** The first prompt hook does not make the project file: hooks write only the common file, and a project file is made at the first write for that project (LLD 2.1). A test that inserts entries into a project file first makes that file, in one of two ways: `pa save` (R3 (a)); or, for the project row that the hook made, a helper that writes the part A tables, the `meta` rows and `user_version` as `PaCase.seed_project` does (without a new `projects` row).
