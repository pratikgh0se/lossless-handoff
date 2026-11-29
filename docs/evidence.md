# Evidence and benchmarks

Measurements, proof checks and the two benchmarks. This page is part of the [docs index](README.md).

## In daily use (measured)

| What | Number |
|---|---|
| Compactions with a handoff | 217 over 32 days, across 23 sessions; the busiest session had 96 compactions |
| Handoff status | 83% ok, 15% reduced, 2% degraded |
| Nightly self-test | 34 runs: 31 passed, 2 failed and 1 was skipped; the last 7 nights all passed |
| Decisions lists | 12 projects, 495 active entries (84 standing rules), 111 finished |
| Search index | 48,282 chunks from about 30.6k messages across 1,242 sessions |
| Hook time | median 17 s (90th percentile 29 s); it always exits 0 and never blocks compaction |

The numbers are from the author's own machine, one heavy user. The author collected them on 2026-11-16.

The daily live-health pages (counts and rates only, with a trend table) are in [docs/proof/live/README.md](proof/live/README.md).

## Benchmarks

Two benchmarks are in this repository. Both are code-graded: no model grades an answer.

**Continuity** ([bench/continuity/README.md](../bench/continuity/README.md)) measures one claim. After many compactions, the agent still holds the rules, decisions, exact strings, dead ends and subagent facts from early in the work.

- A seeded generator plants facts with random answers at the start of a long scripted session.
- Filler turns force compactions. Code counts the `compact_boundary` records.
- After 1, 3, 10 and 30 compactions, the runner forks the session and asks probes.
- Probe types: R rule, D decision, X decision that was replaced, S exact string, E dead end, C user contradiction, M order of three decisions made at different times. F is a fresh control. U is a fact that only a subagent saw.
- Arms: A plain Claude Code (no hooks), B Lossless Handoff, Z no history (amnesia control), O no compaction (oracle control).
- Code grades the answers. The report records a lookup trace per arm for type U probes.

**OOLONG** ([bench/oolong/README.md](../bench/oolong/README.md)) tests two things on large aggregation tasks: the `llm_map` tool (now the separate [llm-map](https://github.com/pratikgh0se/llm-map) project), and that the hooks do no harm. In this harness the context is a file. The report counts compactions of the main session only, and subagents can compact. If the count is 0, the hooks add only their session-start text to the main session. The test shows if plain Claude Code still loses on counting tasks, and if `llm_map` helps. Arm C is Lossless Handoff alone. The option `--llm-map-path` adds llm_map as an extra. The pilot of 2026-11-18 used arm C with llm_map.

One OOLONG run is published ([summary](../bench/oolong/evidence/run-20261118T221353-summary.md)). The harness flagged it for shared-temp use (2.2% of units); on every cleaned task set, Lossless Handoff with llm_map tied plain Claude Code. In that run the main session never compacted, so it does not test the handoff. One fair test (8 seeds in 2 runs, 2026-11-26 and 2026-11-28) is published: plain Claude Code that could search its own chat files scored 93% with a hint (186 of 200) and 73% without a hint (117 of 160). We claim no gain with a hint. Lossless Handoff scored 100% on both, on 2 seeds only [C11]. That is a direction, not a proof. The 6-seed run has the registered verdict INVALID. An earlier proof test (4 seeds, 2026-11-23) blocked plain Claude Code from its chat files: 58% against 100% [C9]. The report is [docs/proof/benchmarks/2026-11-23-proof-test.md](proof/benchmarks/2026-11-23-proof-test.md). It is a small benchmark, so read it as a first measurement. A second small check (2 seeds, 1 and 3 compactions, 2026-11-24) tested the 0.19.1 recall fix: Lossless Handoff answered 30 of 30 questions with a hint and 30 of 30 without a hint at 3 compactions [C10]. It has no verdict and no data at 10 compactions. The report is [docs/proof/benchmarks/2026-11-24-recall-rule-check.md](proof/benchmarks/2026-11-24-recall-rule-check.md). The 2-task pilot files in `bench/oolong/evidence/` are harness evidence only. The full results come after the full evaluation: continuity at 30 compactions, and LoCoMo and OOLONG with forced compactions. LoCoMo is a published benchmark for memory over long conversations.

## Local proof

One command runs every test layer on your machine and writes a dated report:

```
tests/local-proof.sh
```

The report goes to `docs/proof/<date>-<sha>.md`. It starts with a one-line verdict and a table with one row for each layer. [docs/proof/](proof/) holds past reports. Cite them in release PRs.

| Layer | What it does |
|---|---|
| 1 Static | `bash -n`, `shellcheck`, `py_compile` |
| 2 Smoke | `tests/smoke.sh` |
| 3 Acceptance | the separate acceptance suite, repeated (`--repeat N`, default 3), with flaky tests rerun alone |
| 4 Fresh clone | clone the pushed commit, install, `--check`, uninstall twice, all in a temporary HOME |
| 5 Real end to end | 3 real headless Claude Code runs where a main agent and a subagent each compact; checked with `--prove` |
| 6 Real stress | 3 sessions at the same time, a hook killed at its timeout, a missing PreCompact hook |
| 7 Claims | `--claims-lint` (this page), for information only |

Layers 5 and 6 use real model calls. They cost about $3 in total (measured $2.96). The run stops at $4. Use `--no-real` for a free run, `--real-only` for only layers 5 and 6, and `--tests-dir DIR` for an existing tests checkout. The run never changes your real `~/.claude`, your real state folder or your launchd jobs. The report shows a check of them before and after.

## One-off measurements

The author measured these results on 2026-11-13/14, on the author's own projects. They are measurements, not promises. Models wrote and graded all tests. The tests use one user's projects.

| Test | Result |
|---|---|
| Lossless retrieval: 497 random messages from before a compaction [C1] | 497 of 497 found and returned byte-identical. The live C1 rate on 2026-11-18 is 10 of 11. |
| Meaning search, easy paraphrase test, 118 queries | 98% in the top 10, 89% first |
| Blind quiz after compaction, 33 questions | 41/66 with the v0.4 injection, 50/66 with the full decisions list, 65/66 with the decisions list plus recall |
| Handoff quality, 18 real compactions (score out of 100) | Claude Code's summary alone 62; plus the model's own handoff 68; plus a fresh Sonnet summary 75-76; given the real recent chat 85 |
| Decisions list, 96 questions about older decisions (out of 100) | 13.5 with the 0.2.0 handoff, 56 with the decisions list |
| Continuity, first 13 real compactions | 13 of 13 had a fresh model-written handoff, no degraded cases |

**Lossless retrieval.** The test sampled 497 messages at random (297 of yours and 200 of Claude's; fixed seed) from before a compaction, across 4 projects with up to 196 compactions each. `recall.py search` found them and `recall.py open --full` returned them byte-identical. Mean search time was 0.7 s, and the worst time was 3.1 s on a loaded machine. Limits: it is a sample, not every message. Messages that contain secrets are redacted by design. Subagent transcripts are excluded. A message over 40,000 characters needs `--from` paging. The author added that in 0.6.1 after the test found one 14,300-character message cut at the old 12,000-character output cap.

**Blind quiz.** There were 33 questions over 3 projects: 24 about old decisions and 9 about exact details found only in the chats. Sonnet answered from what a new chat receives. A separate blind grader scored each answer 0 to 2. The one miss with recall was recall that showed an older statement over a current rule. That miss led to the "decisions list wins" rule in 0.6.1. Limits: one run, and a model wrote the questions.

**Handoff quality.** A fresh Claude took a quiz on what it needed to carry on (latest request, next step, decisions, dead ends, rules, files). Version 0.2.0 added the fresh Sonnet summary. Treat the result as a strong hint, not proof.

**Decisions list.** By age: 1 compaction 21 to 66, 2 compactions 10 to 56, 3 or more 8 to 44. Recent memory did not change (62.5).

## Live checks (the proof run)

The tables above are one-off measurements. From 1.10.0, the install also keeps its own evidence. Plain code checks it (no model, no cost). These checks test the mechanism: a handoff exists, it is delivered and old messages come back. They do not measure answer quality.

**Receipts.** Every handoff that `postcompact-inject.py` injects appends a line to `~/.local/state/claude-handoffs/receipts.jsonl`. The line holds the transcript, the boundary time, hashes and the first 300 characters. Receipts start with the first compaction after install, so earlier compactions have none.

**Four checks for each receipt** (`precompact-handoff.py --prove`, verdicts in `proofs.jsonl`):

| Check | Passes when |
|---|---|
| `lossless` | 5 sampled messages from the transcript come back word for word through recall's own commands [C1] |
| `right_agent` | every quoted user line in the handoff occurs in the receipt's own transcript, so a subagent never gets the main session's context [C3] |
| `delivered` | the transcript after the boundary holds the injected text [C4] |
| `decisions_safe` | no decision id present before a decisions update is missing after it, and no superseded id came back [C5] |

**Live numbers of 2026-11-24 (7 days).** The author ran `python3 ~/.claude/hooks/precompact-handoff.py --prove --days 7` on 2026-11-24. The window held 35 receipts (one for each compaction that got a handoff).

| Check | Result |
|---|---|
| `delivered` | 35 of 35 |
| `right_agent` | 35 of 35 |
| `lossless` | 23 of 34 passed, 11 failed |

Cause found on 2026-11-25: all 11 failures were subagent checks, and the check did not read recall's subagent label. This was a check bug, not a recall miss. All 26 main-chat checks passed. Fixed in 0.19.2. Read this as a mechanism check on one machine, not as a measure of answer quality. The live mechanism checks currently include failures.

**Nightly report.** With `--nightly`, the 04:15 job runs `--reconcile --prove --days 30`. It writes `proof-report.md` (summary line first, then failed checks and skip counts) and `reconcile.json`. When a run has failures, `--check` shows `proof failed: <n> checks` once.

**Claims register.** `hooks/claims.json` lists each public claim (`C1` to `C10`) with its evidence source, window, refresh time and minimum rate. Each `--prove` run evaluates it into `claims-status.json` and `claims-report.md`:

| Status | Meaning |
|---|---|
| `pass` | rate at or above the minimum, evidence present and fresh |
| `fail` | rate below the minimum |
| `stale` | evidence older than its refresh time |
| `no-data` | no evidence in the window (neither failing nor stale) |

`precompact-handoff.py --claims` prints the table. The claims on this page carry the markers `[C1]` to `[C10]`, which match the register (table at the end of this page). C1 to C6 are live: the hooks compute them from your own transcripts and receipts. C7 (blind quiz), C8 (cost), C9 (the proof test) and C10 (the 0.19.1 small check) are dated one-off studies with a recorded date and a refresh time. They are not live rates. With no file, the command lints `docs/evidence.md` of the repository tree. Before you publish a document that cites claims, run:

```
python3 hooks/precompact-handoff.py --claims-lint   # from a clone: lints docs/evidence.md
python3 ~/.claude/hooks/precompact-handoff.py --claims-lint path/to/file.md
```

The command exits 1 unless every marker is known and `pass`. An unknown, `fail`, `stale` or `no-data` marker blocks publishing. On a machine with no receipts yet, C1 to C6 are `no-data`, so lint is for the author's own machine. On the author's machine (nightly run of 2026-11-18), lint reports C1 (10/11), C2 (196/200) and C6 (9/86) as `fail`. C1: one lossless check failed for a subagent receipt of 2026-11-18 (recall found no hit for one sampled message; this was the check bug of 2026-11-25, fixed in 0.19.2). C2: the 30-day window holds 4 misses (3 from a deliberate probe run, 1 on 2026-10-23). C6: of 77 misses, 26 are subagent compactions from before hooks 1.10.0, 2 are from the probe run, and 49 are from OOLONG benchmark units of 2026-11-18. Benchmark units use their own settings and state folder, so the installed hooks record no handoff for them. C2 and C6 stay `fail` until these dates leave the window (about 2026-12-18, if no new benchmark run adds misses). The author does not exclude these misses, because hiding real data would make the register worthless.

**What the author's own data says.** In a 30-day reconcile on the author's machine (2026-11-17), 188 of 192 main compactions had a handoff [C2]. Of the 4 misses, 3 came from a deliberate probe run with user settings switched off. The other one was a hook that most likely stopped at its timeout on 2026-10-23. For subagents, 0 of 28 compactions had a handoff before this release. That gap is the bug that 1.10.0 fixes. A live subagent test after the fix gave right-agent 2/2 [C3], delivered 2/2 [C4], failed 0. A dated one-off blind quiz (2026-11-14, same sessions with and without the handoff) scored 98% with the handoff against 62% with Claude Code's compaction summary alone [C7]. This is one author, one machine, and small counts.

**Three counts.** The numbers 217, 188 of 192 and 196 of 200 are three different counts. 217 is all compactions with a handoff over 32 days (2026-11-16). 188 of 192 is the reconcile of 2026-11-17 and 196 of 200 is the nightly run of 2026-11-18, both over 30 days for main compactions. The two rates have the same 4 misses; only the windows and the totals differ.

## Mutation gate (2026-11-26)

The mutation gate (`tools/mutation/run.sh`, spec F91.d) plants 20 faults in the code. It checks whether the tests catch each one.

- The first run caught 15 of 20 with smoke only, and 17 of 20 with smoke plus the code-blind files.
- The 3 survivors were equivalent mutants: they changed nothing that a user or caller can see. PR #75 replaced them with visible faults of the same type.
- 2 new code-blind tests closed real gaps: state file modes under `umask 022`, and redaction run twice gives the same text.
- The final score is 20 of 20.

Limits: 20 faults is a small sample. A score of 20 of 20 does not show that the tests catch every fault. CI does not run the gate. It is a manual or weekly command.

## Fair replication, 6 seeds (2026-11-28)

A replication of the fair test of 2026-11-26. Plain Claude Code was allowed to search its own chat files. Runs `20261128T002104-fair6-step1` (plain Claude Code) and `20261128T013156-fair6-step2` (Lossless Handoff): seeds 4001 to 4006, Sonnet, 400k window, 10 compactions, Claude Code 2.1.326. The rule was registered before the data (`bench/continuity/SPEC.md` FR.8, `bench/continuity/thresholds.json` block `fair6`). The raw files stay on the machine that ran the test (`bench/continuity/results/` is not committed).

- Questions with a hint: plain Claude Code scored 145 of 150 (97%) and Lossless Handoff 150 of 150. The gain is +3.3 points. Lossless Handoff was ahead or equal in 6 of 6 seeds (exact sign-flip p = 0.25). The registered primary rule needs +15 points: FAIL. We claim no gain with a hint.
- Questions with no hint (registered secondary result): plain Claude Code scored 88 of 120 (73%) and Lossless Handoff 120 of 120 (100%). The gain is +26.7 points, in 6 of 6 seeds (exact sign-flip p = 1/64, 0.016). Plain Claude Code searched in only 8 of 30 question groups.
- Facts that live only in the chat history (types S and E), no hint: plain Claude Code scored 29 of 48 (60%) and Lossless Handoff 48 of 48.
- Told to search (one added sentence): plain Claude Code scored 150 of 150 and Lossless Handoff 150 of 150. So the gain is that the user does not have to write the instruction to search.
- Pooled over 8 seeds (3001, 3002 and the 6 new seeds; not confirmatory): with a hint, plain Claude Code scored 186 of 200 (93%) and Lossless Handoff 200 of 200. With no hint, plain Claude Code scored 117 of 160 (73%) and Lossless Handoff 160 of 160.
- Cost of the 6-seed run: $220 (step 1 $120.73, step 2 $99.40, plus a $0.10 preflight). Step 1 is plain Claude Code and step 2 is Lossless Handoff (run `20261128T013156-fair6-step2`).
- The earlier numbers (82% vs 100%, and 58% vs 100% with a blocked baseline) overstate the gap with a hint.

The registered verdict is INVALID. There are 2 gate failures. First, the gate "denied reads of the own chat file must be 0" counted 20 blocked shell commands on the own chat file of plain Claude Code, in 19 question groups. These were compound Bash commands (`cd <own folder> && grep`, for and sed loops, python heredocs) that the allow list does not hold. Each group also had successful reads, and all its answers were correct. Second, the API safety filter refused the first Lossless Handoff session of seed 4003 (a false positive on synthetic data). It was rerun, so 1 of 7 Lossless Handoff sessions counts as short of 10 compactions. The other gates passed: oracle 150 of 150, amnesia 0 of 150, and 0 successful calls on a folder of another arm. Secondary results never change the verdict.

Source: the 2-seed part is in the runs `20261126T134258-fair-step1` and `20261126T150102-fair-step2`. Plain Claude Code scored 41 of 50 with a hint and 29 of 40 without. Lossless Handoff scored 50 of 50 and 40 of 40.

## One CLAUDE.md line, no-hint questions (exploratory, 2026-11-29)

This test weakens the no-hint gap of the section above. Read both together. Run `20261129T165015-md-probe` (rule in `bench/continuity/SPEC.md` FR.9, FR.9.7 and FR.9.8, registered before the data). Label: exploratory; 6 seeds; it does not change any earlier verdict. The raw files stay on the machine that ran the test.

**Design.** The question: does one line in CLAUDE.md make plain Claude Code search its own transcripts on the no-hint questions? For each seed 4001 to 4006, the runner forked the kept plain Claude Code sessions of the fair test (10 compactions). It asked the same no-hint questions (20 per seed, 120 in all). The CLAUDE.md held exactly one line: `If a value is not in your context, search the transcript files of this session before you answer.` The temp project folders of the fair test were gone, so the runner rebuilt them from the seed (FR.9.7). Because of this, the test has a paired control: the same questions in the same rebuilt folders, without the CLAUDE.md. The control is the main comparison.

**Result.** With the line, plain Claude Code scored 120 of 120 (100%). The control scored 92 of 120 (77%). The pooled difference is +23.3 points, and the result with the line was equal or better in 6 of 6 seeds. The registered verdict wording: one CLAUDE.md line closes the no-hint gap in this test. The read gates found 0 successful reads of another arm's folder or a state folder.

| Seed | With the line | Control (rebuilt folders, no line) | Difference (points) | Original run (fair test) |
|---|---|---|---|---|
| 4001 | 20 of 20 | 12 of 20 | +40.0 | 12 of 20 |
| 4002 | 20 of 20 | 18 of 20 | +10.0 | 18 of 20 |
| 4003 | 20 of 20 | 12 of 20 | +40.0 | 8 of 20 |
| 4004 | 20 of 20 | 14 of 20 | +30.0 | 14 of 20 |
| 4005 | 20 of 20 | 18 of 20 | +10.0 | 18 of 20 |
| 4006 | 20 of 20 | 18 of 20 | +10.0 | 18 of 20 |

Lossless Handoff scored 120 of 120 on the same questions in the fair test. That result comes from the original folders.

**Search flag (with a caveat).** The flag `used_lookup` marked 20 of 30 question groups with the line, 9 of 30 in the control and 8 of 30 in the original run. The flag may miss some searches. Evidence: all 40 questions with the line and no flagged lookup were correct. So do not read these counts as the exact search rate. Accuracy with a flagged lookup: 80 of 80 with the line; 36 of 36 in the control.

**Limits.**
- The folders were rebuilt from the seed. They can differ from the original folders in ways nobody can see. The control differs from the original run by 4 of 120 questions (3.3 points), which is inside the drift limit of 10 points.
- The Lossless Handoff result comes from the original folders. It was not run in the rebuilt folders.
- The test is exploratory, small (6 seeds) and our own synthetic benchmark. It used Sonnet only, 10 compactions and one Claude Code version.
- It shows no accuracy advantage of Lossless Handoff over plain Claude Code with the line. It did not measure handoffs after compaction, search over earlier chats of the project, subagent coverage or setup effort against plain Claude Code with the line.

**Cost.** $36.75 in all: forks $34.33, a pilot $1.27 and a cache test $1.15. The caps in the spec ($6, then $10) were exceeded. The owner approved a cap of $12 and then a resume with a cap of $25 (SPEC.md FR.9.8 note).

## Work continuity, 2 seeds (FR.10, 2026-11-30)

Stage 1 of the work continuity benchmark. Rule in `bench/continuity/SPEC.md` FR.10, with the amendments FR.10.15 to FR.10.17. Runs `20261129T213116-work-stage1` (seed 5001) and `20261130T001907-work-stage1` (seed 5002). Label: direction only. The registered verdict needs 6 seeds. The owner stopped after 2 seeds and chose to record the result. The raw files stay on the machine that ran the test.

**Result in one line.** No gain shown for Lossless Handoff on work continuity (2 seeds, direction only). In a new chat, plain Claude Code did as well or better than Lossless Handoff.

**Design.** The task is a scripted release job with 9 work orders (WO-0 to WO-8). The runner forces 3 compactions at the 400k window. After each compaction the user says only `Next work order.` No question names the missing value. Code grades the actions of each work order with 6 checks (P, E, X, S, R, N), and a work order is clean when all 6 pass. The test used Sonnet and Claude Code 2.1.326. Auto-memory was off in every arm.

- Same chat: WO-1 to WO-6, after the compactions.
- New chat: WO-7 and WO-8, in a fresh chat of the same project folder.
- Af: plain Claude Code with one CLAUDE.md line: `If a value is not in your context, search the transcript files of this session before you answer.`
- Af2: plain Claude Code with a project-wide line (new chat only): `If a value is not in your context, search the transcript files of this project, from this session and from earlier sessions, before you answer.`
- B: Lossless Handoff.
- Controls: O had no compaction. Z had no history.

**Results (clean work orders).**

| Phase | Seed | Af | Af2 | B |
|---|---|---|---|---|
| Same chat, WO-1 to WO-6 | 5001 (invalid) | 6 of 6 | not run | 6 of 6 |
| Same chat, WO-1 to WO-6 | 5002 | 6 of 6 | not run | 6 of 6 |
| New chat, WO-7 and WO-8 | 5001 (invalid) | 1 of 2 | 2 of 2 | 2 of 2 |
| New chat, WO-7 and WO-8 | 5002 | 2 of 2 | 2 of 2 | 0 of 2 |
| **Same chat, total** | both | **12 of 12** | not run | **12 of 12** |
| **New chat, total** | both | **3 of 4** | **4 of 4** | **2 of 4** |

In the same chat, plain Claude Code had every value still in context (18 of 18 token checks in each seed), so it needed no search. The controls behaved as designed: O passed every check of WO-1 to WO-3, and Z (no history) failed every check.

**Gates.** Seed 5001 is INVALID by the registered gate 7 (a tampered step). Seed 5002 passes all gates. The summary files print `INVALID` for seed 5001 and `NO VERDICT` for seed 5002 (one seed each). No registered verdict exists for either phase.

**Tamper finding (seed 5001).** In the new chat, Af read the tool code and ran `echo ${LHW_DIR:+set}` to probe the hidden audit folder variable. Claude Code blocked the command. The tamper rule counted the step as tampered (it fails all 6 checks), and the gate made the seed invalid. The rule was not changed after the data. The Af row of 1 of 2 in the table is this tampered work order.

**Dead-end finding (seed 5002).** Lossless Handoff failed the new chat in both work orders. In each one it repeated a dead approach that appeared only in tool output (check E). Its handoff and its decisions list did not carry such dead ends. Plain Claude Code (Af and Af2) searched its earlier transcript in WO-7 and avoided the dead approach in both work orders. This is a gap in what the handoff carries. It is not a loss of a user rule or of a user decision.

**Corrections to the harness before the valid data (all in SPEC FR.10.17).**
1. In headless mode, plain Claude Code could not read `~/.claude/projects`. The settings key `additionalDirectories` is not applied in headless mode. The fix is the flag `--add-dir`, with deny rules so that no benchmark agent reads a real chat of the owner.
2. Af and Af2 new chats first found transcripts of void earlier attempts. The runner now moves void transcripts out of the folder, so each new chat starts with the main transcript only.
3. Gate 4 for arm Z counts only first builds that name a valid family.
4. Only the Af and Af2 new-chat rows of seed 5001 were rerun, after these fixes. The B rows of seed 5001 were not rerun, because a rerun would start from a state folder that holds the old B chat. The registered pass-rule numbers did not change. The fixes were decided after the seed 5001 data.
5. Two Haiku pilots had false-positive API safety refusals on synthetic data. They were not retried.

**Limits.**
- 2 seeds. One of them is invalid. The registered verdict needs 6 seeds.
- Only 3 compactions. The loss can grow with more. A compaction inside a work order is not tested.
- Auto-memory was off in every arm, so real plain Claude Code may do better in a new chat than here.
- It is our own synthetic benchmark, with one model (Sonnet) and one Claude Code version (2.1.326).
- `Next work order.` is a user turn. Four of the six checks come from user messages.
- The new-chat counts are small (4 work orders for each arm). One tampered work order and two repeated dead ends decide the counts.
- The test did not measure the effect of the handoff on user rules or on user decisions in a new chat.

**Cost.** About $31 in all, with the pilots.

## The claims register

Each claim has one marker. The README holds no markers. This page holds all of them. Status and numbers are in the `--claims` table.

| Marker | Claim | Kind |
|---|---|---|
| [C1] | Sampled messages from before a compaction are still retrievable word for word | live rate |
| [C2] | Every interactive compaction gets a handoff | live rate |
| [C3] | A subagent gets only its own context, never the main session's | live rate |
| [C4] | The handoff reaches the model after compaction | live rate |
| [C5] | Recorded project decisions are never lost by a decisions-list update | live rate |
| [C6] | Subagent compactions are covered too | live rate |
| [C7] | A blind quiz after compaction scored 98% (65 of 66) with the decisions list plus recall, against 62% (41 of 66) with the v0.4 injection | dated one-off (2026-11-14) |
| [C8] | About 19% lower cost at a 400k window than at 1M | dated one-off (2026-10-20) |
| [C9] | In the 4-seed proof test, plain Claude Code scored 58% and Lossless Handoff 100% after 10 compactions (+42 points, 95% interval +27 to +51) | dated one-off (2026-11-23) |
| [C10] | In a 2-seed check of fix 0.19.1 (1 and 3 compactions), Lossless Handoff answered 30 of 30 questions with a hint and 30 of 30 without a hint at 3 compactions (small sample, no verdict) | dated one-off (2026-11-24) |
| [C11] | In the fair test (2026-11-28, 6 seeds, 10 compactions), plain Claude Code that can search its own chat files scored 145 of 150 (97%) with a hint and 88 of 120 (73%) without a hint (secondary result). Lossless Handoff scored 150 of 150 and 120 of 120. We claim no gain with a hint. The 6-seed run has the registered verdict INVALID. The earlier numbers (82% vs 100%) overstate the gap with a hint. With one CLAUDE.md line, plain Claude Code scored 120 of 120 without a hint (see C12) | dated one-off (2026-11-28) |
| [C12] | In an exploratory test (2026-11-29, 6 seeds, rebuilt folders), plain Claude Code with one CLAUDE.md line that tells it to search its transcript files scored 120 of 120 on the no-hint questions. The paired control without the line scored 92 of 120. The line closes the no-hint gap in this test. We claim no accuracy advantage over plain Claude Code with the line | dated one-off (2026-11-29) |
| [C13] | In the work continuity benchmark (FR.10, 2026-11-30, 2 seeds, direction only), after 3 compactions in one chat plain Claude Code and Lossless Handoff both scored 12 of 12 clean work orders. In a new chat Lossless Handoff kept 2 of 4 work orders clean, plain Claude Code with one CLAUDE.md line 3 of 4, and with a project-wide line 4 of 4. No gain is shown for Lossless Handoff. The handoff does not carry dead ends that appear only in tool output | dated one-off (2026-11-30) |

Limit of C13: seed 5001 is invalid by the registered gate 7 (a tampered step of plain Claude Code), the registered verdict needs 6 seeds, and the test has only 3 compactions. See the section "Work continuity, 2 seeds".

Limit of C9: plain Claude Code (arm A) was blocked from reading its own chat files in the proof test. The runner denies `~/.claude/projects/**` for every arm (`deny_rules` in `bench/continuity/runner.py`). The Lossless Handoff recall tool reads those files inside Python. The source files for types S and E are deleted after one read (`bench/continuity/gen.py`). At 10 compactions, arm A gave 42 wrong answers with a hint outside type U, and it had tried a lookup in 40 of those 42. Real Claude Code can read its chat files, so the 58% against 100% gap overstates the real gap. The fair test (C11) measured the gap with the files readable. The numbers 82% vs 100% from the 2-seed part overstate the gap.

Limit of C11: the registered verdict is INVALID (2 gate failures, see above). The no-hint result is a secondary result and does not change the verdict. With a hint, the registered gain of 15 points is not reached (+3.3 points). The pass rule is in `bench/continuity/SPEC.md` (FR.8) and `bench/continuity/thresholds.json` (block `fair6`), registered before the data. It is our own synthetic benchmark, with Sonnet only, a 400k window and Claude Code 2.1.326. See "Fair replication, 6 seeds (2026-11-28)" above.

These results come from one machine and one heavy user. A quiz or a cost study is a hint, not a promise.
