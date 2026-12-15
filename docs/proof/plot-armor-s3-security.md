# Plot Armor S3: security audit record

This page records the security audit of Plot Armor S3 (capture hooks), the fixes that came out of it, and the hardening notes that are still open. Each open item names the queue item that owns it.

## Result

Run-5 confirmed no vulnerability. It found 4 leads that need validation. All 4 are fixed in c1f931f, and each has a regression test that fails before the fix. A fifth candidate was rejected. Run-7 confirmed no vulnerability and raised no candidate.

| Run | Date (UTC) | Source | Profile | Scope | Agents | Findings |
|---|---|---|---|---|---|---|
| run-5 | 2026-12-15 | `18b343f` | full, standard profile, budget-limited partial pass | S3 diff `186263a..18b343f`: hook entry (session-start, pre-compact, session-end, post-tool, post-tool-failure, pre-tool), spool write and replay, chain join, chain repair and merge in `pa nightly`, pre-tool guard and brief id check | 29 of 32 (4 recon, 12 hunters, 4 critics, 5 candidate verifiers, 4 record verifiers); 6 units deferred | 5 |
| run-7 | 2026-12-15 | `83638dd` | full, standard profile, scoped second pass | the 4 units that run-5 deferred: log writer and masked log fields, pre-tool store-open failure path, hook-run write lifecycle, chain-apply store writes | 12 of 14 (4 recon, 5 hunters, 3 critics) | 0 |

Run-7 is a second pass on the 4 units that run-5 deferred (section Run-7 below). Both runs were source checks only. The host could not give a sandbox with all the controls that the audit skill needs, so no target code ran inside the audit. Both validators of the audit skill (`validate-findings.cjs` and `validate-coverage-ledger.cjs`) passed on the final files.

## Findings

| # | Finding | Verdict | Result |
|---|---|---|---|
| F501 | Pre-compact took uuids from nested transcript members (byte regex), so a forged compact mark could take a later session-start join. | needs validation | fixed c1f931f, test internal/cli/compact_uuids_test.go |
| F502 | Chain repair matched a candidate file by a uuid substring, so a nested member could forge the predecessor. | needs validation | fixed c1f931f, test internal/cli/repair_security_test.go |
| F503 | A spooled typed owner row kept a `text_sha` that did not match its words, so the owner scan could confirm forged words. | needs validation | fixed c1f931f, test internal/store/spool_bind_test.go |
| F504 | A spooled session record set an unchecked transcript and cwd, and nightly repair read that transcript and could merge the forged chain into another chat's chain. | needs validation | fixed c1f931f, test internal/store/spool_session_test.go |
| F505 | Spooled receipts were not bound to deliveries, so a forged receipt could suppress a handoff of another chain. | rejected | not confirmed: contract N5 rule 6 is this check, the case is in the accepted same-user limit of LLD 11.5, and the effect lasts one cycle |

## What the fixes changed

- **Compact marks (N7):** a uuid value is now the top-level `uuid` of a whole JSON line. Nested members do not count.
- **Repair:** repair treats a transcript outside the chat projects folder as missing, and a symbolic link is not a candidate file. It reads only top-level uuids.
- **Spool replay:** replay refuses a relative cwd. It refuses an unknown sid that has the clear form `<x>:<n>` of an existing chain. It stores the hash of a typed row's own words.
- **Pre-tool guard (N17):** the guard covers `PA_HOME/spool` and the `.db-wal`, `.db-shm` and `.db-journal` files, in any letter case.
- **F32 (from the step 6 check):** replay checks a session record before git runs in its cwd (18b343f). The audit checked 13 hostile git config forms with the exact flags of `pa`: no program started (git 2.56.1).

### Three replay rules are less strict than the first fix

The first fix refused more records at replay. 2 frozen tests failed with those rules, so 3 rules were relaxed (contract change v5, rulings O9 to O11). Each hole stays closed at another layer. The tests in 77e7eb3 prove it:

| Relaxed rule | Layer that closes the hole | Test | 18b343f | now |
|---|---|---|---|---|
| Replay stores a transcript outside the projects folder as it is | The owner scan and chain repair refuse it when they read it | `internal/owner/relaxed_rules_test.go`, `internal/cli/relaxed_rules_test.go` (`TestRelaxedOutsideTranscriptNotRead`) | scan: pass (check existed), repair: fail | pass |
| Replay refuses an unknown sid only in the clear form of an existing chain | Replay | `internal/store/spool_bind_test.go` (`TestReplayUnknownSidNamedLikeChain`) | no test | pass |
| Replay rewrites a wrong `text_sha` of a typed row, and does not refuse the row | Replay (the scan cannot match the row to another message) | `internal/owner/relaxed_rules_test.go` (`TestRelaxedForgedTypedRowNotConfirmed`) | fail | pass |

## Coverage

- **Units:** 27 in the ledger. 16 are covered, 5 hold a candidate, and 6 are deferred.
- **Waves:** 3 hunter waves (11, 7 and 3 units; 2, 3 and 0 candidates). A coverage critic ran after each wave, and a final-clean critic ran at the end.
- **The final-clean critic was not clean.** It found 4 more units. The 3 agents left in the budget could not pay for a hunter, a critic and a verifier, so these units are deferred.
- **Deferred units** (wave 3 was the last hunter wave of the budget plan):
  1. A hook write that read the chain before a nightly merge commits can leave an `owner_inputs`, `receipts` or `deliveries` row on the merged-away chain. Owner: f21.
  2. Replay does not bind the project and sid of a spooled `key_moment` or `guard_block`. No reader of these rows exists in S3, and the guard now covers `spool/`. Owner: f22.
  3. The order and concurrency of spool replay across parallel hook processes (a record applied twice, a partial apply after a crash, `keep()` when the store is busy). Owner: f23, covered by run-7.
  4. The log writer and the masks of the new log fields (line size, file mode, link on the log path, a newline in a session id). Owner: f23, covered by run-7.
  5. The pre-tool path after a store-open failure: whether the guard still denies, and what store setup does with a planted file in `PA_HOME/stores`. Owner: f23, covered by run-7.
  6. The write side of chain apply in `spool.go` (join, clear and provisional chain SQL) under a model-chosen sequence of valid session records. Owner: f23, covered by run-7.
- **Partial coverage:** this run is budget-limited and calls itself a partial pass. It makes no claim of complete coverage.
- **Out of scope:** files outside the S3 diff, the Python 0.25 hooks, `install.sh` and `tests/`. The same-user tamper limits of LLD 11.5 are accepted by the owner and are not findings.

## Run-7: second pass on the 4 deferred units

Run-7 confirmed no vulnerability, and no hunter raised a candidate. It ran 2 hunter waves and 3 coverage critics. The second critic found 1 more unit, which the budget could not hunt (see the gaps below). The final-clean critic found no more units. Run-7 is a partial pass with source checks only: it does not exhaust these units, and it does not cover the rest of the repository. The values that reach the log, chain names and spool records with no cap (`session_id`, `agent_id`, `source`, `tool_name`) come from Claude Code, not from the model. Log lines are JSON-encoded, so a field cannot forge a line.

### Run-7 coverage

| Unit | Area | Status | Note |
|---|---|---|---|
| U701 | log writer and masked log fields | covered | json lines stop forged lines; no cap for each field |
| U702 | pre-tool store-open failure path | covered | deny rules run before the store error; brief and interactive checks skip |
| U703 | hook-run write lifecycle | covered | double replay is idempotent; wave 2 added the stdin read and the spool folder |
| U704 | chain-apply store writes | covered | join re-checks its predecessor under the write lock |

### Run-7 findings

| # | Finding | Unit | Verdict | Owner |
|---|---|---|---|---|

Run-7 raised no candidate.

### Run-7 gaps and notes

- **Deferred:** hook events other than pre-tool stop before `hook()` when a store file cannot be opened, so the owner words of that event are neither written nor spooled. The budget could not pay for a third wave. Owner: f25 (proposed).
- **Out of scope:** the cost of the brief id check. `badIDs` opens a store once for each distinct id in a model-written prompt, and `tmp/brief` marks have no sweep. Owner: f25 (proposed).
- **Hardening notes:** caps for log fields and brief ids, a limit for kept-file retries, the `<x>:<n>` sid form on the direct start, a uuid charset in `checkMarks`, flock timeouts, the early pre-tool exits that skip the guard when `PA_HOME` or the config cannot be set up, `fixModes` that follows a link, `maskFields` that cuts by lines and not by bytes, a pasted prompt over 1 MiB on a busy store, a busy read that drops a run, a late replay that sets `ended_at` back, two concurrent `/clear` starts, a busy `/clear` that loses the clear, a stale `distill_off`, and `guard_block.tool` with no cap at replay. None of these crosses a boundary. The full list is in section 7 of the run-7 report. Owner: f26 (proposed). The stdin cap and the sweeps of `spool/bad`, `tmp/spool-*` and `tmp/brief` stay with f22 (open hardening notes 4 and 5).

## Verdicts on the check notes of steps 1 to 6

| Note | Verdict | Owner |
|---|---|---|
| check F32 | Fixed in 18b343f. | closed |
| check F64 | Hardening: `runOffset` reads the transcript with no byte limit. Same-user input from Claude Code. | f22 |
| check F74 | Partly fixed in c1f931f (no symbolic link candidates, top-level uuids only). The whole-file read with no line cap stays as hardening. | f22 |
| check F80 | Partly fixed in c1f931f (`.db-wal`, `.db-shm`, `.db-journal`, any case, and `spool/`). A quoted variable path and `--db=` stay open, in the known limit of N17 and 11.5. | f20 |
| check F81 | Hardening: `>|`, `>&path`, `dd of=`, `cp` and `mv` are not write targets. In the known limit of N17. | f20 |
| check F82 | Hardening: `pa act;`, `$(pa act)` and wrapper words pass. In the known limit of N17. | f20 |
| check F83 | Hardening: the guard takes the first `PA_HOME` word, and the shell takes the last. `env` opens the same path, so nothing new opens. | f20 |

## Open hardening notes

| # | Note | Owner |
|---|---|---|
| 1 | False project row: a forged session record with a cwd that the model chooses makes a project row and a chat link for that folder. Git starts no program there. | f22 |
| 2 | A spooled `guard_block` or `key_moment` can name any project. Bind it when the first reader lands. | f22 |
| 3 | `WriteSpool` has no size gate, but replay refuses a spool file over 1 MiB. One huge prompt on a busy store loses that run. | f22 |
| 4 | Leftover `tmp/spool-*` files and `tmp/brief` marks have no sweep. The spool directory is not synced after a rename. | f22 |
| 5 | Hook stdin is read with no size cap. | f22 |
| 6 | `pa nightly` stops at the first error. | f22 |
| 7 | The pre-tool guard has no rule for MultiEdit and NotebookEdit (N17: no guard for other tools). | f20 |

## Sources

- run-5 report: `~/security-audit-skill/lossless-handoff/run-5/REPORT.md` (local, not in the repo)
- run-7 report: `~/security-audit-skill/lossless-handoff/run-7/REPORT.md` (local, not in the repo)
- Contract change v5 with rulings O8 to O11: approved by the owner (zenkai D21 of `s3-capture-hooks`).
- Relaxed-rule proof: `.zenkai/s3-capture-hooks/evidence/s07-relaxed-rules.txt`.
