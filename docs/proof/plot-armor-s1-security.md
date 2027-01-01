# Plot Armor S1: security audit record

This page records the 2 security audits of Plot Armor S1 (the `pa` Go binary) and the hardening notes that are still open. Each note names the stage or queue item that owns it.

## Result

No vulnerability was confirmed in either run. No lead needs validation.

| Run | Date (UTC) | Source | Profile | Scope | Agents | Findings |
|---|---|---|---|---|---|---|
| run-1 | 2026-12-12 | `998386f` | quick | `cmd/`, `internal/`, `.github/workflows/` (diff `186cc82..998386f`) | 9 of 12 (4 recon, 4 hunters, 1 critic) | 0 |
| run-2 | 2026-12-13 | `90a59e0` | quick, scoped | `pa nightly` claim recovery and `pa ask`, the 2 units that run-1 deferred | 7 of 10 (4 recon, 2 hunters, 1 critic) | 0 |

Both runs were source checks only. Target code could run only in a sandbox with an empty environment, no network, and writes only to scratch. Both validators of the audit skill (`validate-findings.cjs` and `validate-coverage-ledger.cjs`) passed on the final files of each run.

## Coverage

- **run-1:** 8 units covered: owner quote binding, strict pop-up answers, hook stdin and the transcript root, the `PA_HOME` tree and file modes, secret masking, `pa migrate` and store isolation, the CI workflow, and the SQL sinks. The critic added 2 units, which the quick profile deferred.
- **run-2:** the 2 deferred units are covered. The critic found no missing unit.
- **Out of scope:** the Python 0.25 hooks, `install.sh` and `tests/`. The same-user tamper limits of LLD 11.5 are accepted by the owner and are not findings.
- **Partial coverage:** both runs used the quick profile, and both reports call themselves a partial pass. They make no claim of complete coverage. Run-1 did not apply the companion checks for web and auth, client side, cloud, protocols, memory safety, or resource exhaustion; its coverage ledger gives the reason for each.

## Fixed after run-1

These 4 notes were fixed in PR #103 (queue f3). F1511 and F1512 came from the code review of S1; F1513 and F1514 came from run-1 hardening notes 1 and 2.

- F1511: the transcript scan reads only transcripts in the chat projects folder.
- F1512: error text in the log is masked and cut to 20 lines.
- F1513: pop-up answers come only from real `AskUserQuestion` results.
- F1514: "Save as important" on a flagged critical entry keeps the flag question open.

## Open hardening notes from run-2

Run-2 found no boundary crossing. Each note is a robustness or defense-in-depth item, or it depends on a later stage.

| # | Note | Where | Owner |
|---|---|---|---|
| 1 | Claim race: the 30 s stale test has no lock or heartbeat. A `pa answer` that stalls for more than 30 s can lose its claim, and the owner quote can then be used again. | `internal/store/recover.go:31-60`, `internal/cli/answer.go:538-566` | S2 Delivery: acceptance criterion |
| 2 | Retire scope: `finishArchive` retires the old id in every store file. Scope it to the file of the id prefix. | `internal/store/recover.go:89-94` | f6 (proposed) |
| 3 | Ask entry state: `pa ask` does not check that the entry of the question is still proposed or active. Share one lookup with `pa answer`. | `internal/cli/question.go:201-218` | f6 (proposed) |
| 4 | Re-ask quote: the "your words" text of a re-ask does not go through `owner.Clean`. | `internal/cli/answer.go` (re-ask) | f6 (proposed) |
| 5 | Error echo: 2 errors echo the argument with no length cap. | `internal/cli/question.go:207`, `internal/cli/store.go:189` | f6 (proposed) |
| 6 | Spool poison: a spool file with a bad `ts` or an unknown type stays and is retried on each run. | `internal/store/spool.go:82-84, 220, 248` | f6 (proposed) |
| 7 | Retire reuse: a level-move path that reuses `Retire` must check the owner quote again. | `internal/store/recover.go:145` | f1 (contract) |

## Hardening notes from run-1

PR #103 did not fix 8 notes of run-1. They became follow-up f12 of the queue. This is the state of each note.

| Note | State |
|---|---|
| Stale status guard | Closed. An answer does not overwrite a newer status: `TestR_pa_65_AnAnswerDoesNotOverwriteANewerStatus` in `internal/cli/statusguard_test.go`. |
| Transcript path | Closed for a link with no target in any part of the path: `InClaudeProjects` gives false (`internal/paths/paths_test.go`). The path is stored as the hook gives it. Each reader of the text checks the path again; two callers take only the size of the file, with no check. |
| `PA_HOME` owner check | No code change. `paths.Ensure` sets the mode of the folder, and the system refuses that for a folder of another user, so a command that sets up the folder stops. The status line and an unknown command do not set it up, and they write nothing there. A link to a folder of the same user is accepted. |
| Size caps | Closed in PR #183 for hook events, the status line and the spool. The guard hook has no cap, because an error there lets the call pass (LLD 11.5). |
| `.gitignore` patterns | Closed: `.env`, `.env.*`, `*.pem` and `*.key`. |
| Stored quote | Open. The stored quote is the string of the model, which must match the words of the owner after Norm. A change needs a decision of the owner. |
| Store key width | Open. LLD 1.3 sets 8 hex characters. A change needs a decision of the owner. |
| Masking gaps | Open. LLD B.1 and B.2 set the patterns: a PEM key with no END line, a password of letters only, and a secret that is split between two fields are not masked. A change needs a decision of the owner. |

## Sources

- run-1 report: `~/security-audit-skill/lossless-handoff/run-1/REPORT.md` (local, not in the repo)
- run-2 report: `~/security-audit-skill/lossless-handoff/run-2/REPORT.md` (local, not in the repo)
- Decision: f2 changes no code; note 1 goes to S2, note 7 to f1, notes 2 to 6 to f6 (zenkai D1 of `s1-security-pass`).
