# ADR-0020: One requirement line for each visible behaviour, and smaller works

Status: proposed | Date: 2026-12-31

## Context
ADR-0019 gave each of the 48 works of S7 to S9 one short requirement. The first builds showed two problems:

1. **The line is too short for the review.** The reviewer of a work reads the requirement lines and not the low-level design (LLD). In `s7-answer-seams` it found no fault in the code, but it reported approved LLD behaviour as "not asked". In `s7-md-after` two parts were taken out for the same reason. A comparison of all 48 lines with the LLD shows this gap in 44 works.
2. **The sizes were too low.** `s7-caps-plain` was planned with 390 changed lines and has 719. One review covers 500. New estimates, made after that measurement, put 14 works above 500 lines. They are guesses.

The comparison also found places where the LLD is silent or disagrees with itself.

## Drivers
- A review must judge the approved behaviour, and must still refuse behaviour that nobody approved.
- A work fits into one review.
- New behaviour is visible to the owner before it is built.

## Options
- **O1. New lines and the splits now.** 131 new lines, 69 works. The order and the files are known before the build. More works mean more reviews and CI runs, and the sizes are estimates.
- **O2. New lines now, a split only when a built work passes 500 lines.** Fewer works if the estimates are too high. Each late split costs a rebase and a second round of proofs, as `s7-caps-plain` did.
- **O3. Keep the lines.** No design work. Each work repeats the same dispute in its review.

## Outcome
O1.

- **Lines.** `docs/design/lld/pa.md` gets R-pa-49 to R-pa-179. Each one names behaviour of the LLD that a user, a command or the log shows. The old lines stay, with 4 corrections (below).
- **Works.** `docs/design/model.json` has 69 works, each with its estimated size (`est`). Only a work that had an estimate above 500 lines, a size at the limit, or a measured size is split. The largest estimate is now 460. In a split the last part keeps the old id and the old line.
- **Correction of R-pa-25.** It said that `pa done` needs the words of the owner. LLD 3.1 and G.1 say that a chat closes a task that is not critical with its evidence. The line now names only the handoff note. R-pa-113 names the task.
- **Corrections of R-pa-8, R-pa-12 and R-pa-35.** They were false after a kill, in mode `capture`, and for a reader who does not see the design. The rules of the LLD do not change.
- **LLD 3.2 against 10.3.** The move of a critical entry had two answers. Now: a critical entry of a project file is refused `demote_first`. A critical entry of the common file asks the `leave_critical` question, stays critical in the project, and the question names both md files.

New behaviour, which the LLD did not have:

| Behaviour | Reason |
|---|---|
| md sync waits at most 10 s for the lock of an md file, then logs `md_lock_timeout` | today a write command can wait with no limit |
| md sync removes its own temp file of a killed run after 1 hour | the file holds the critical rules |
| md sync does not read a file over 1 MB | a very large file would stop each write command |
| the `md_sync` log line counts the lines that the owner wrote | the audit asked for it |
| a write makes a new handoff note when the owner ended the old one | today the write makes the ended note active again |
| the secret scan also reads the joined handoff prompt | a private key that is split over two fields passes today |
| a hook keeps its records when the common file does not open, and the guard still works | the scan finds the words later, but the receipts and key moments are lost today |
| a drain reads the chat and the project only from the stored job | it can keep the environment of another chat |
| a review question offers no `Critical` for a rule with an unsafe `@` | the answer could not work |
| `pa uninstall --remove-md` keeps the lines that the owner wrote in the section | the LLD did not say what happens to them |
| `pa uninstall` removes `install.json` | the code does it today; without it `pa install --capture` is refused later |
| `pa` with no command prints a list of its commands | the LLD names only the exit code |
| `pa set --priority critical` on a rule for all projects asks the question for all projects | the LLD did not say which question comes |
| the night job updates the search index late, just before the gate 2 checker | the code does it today, so that a long index run delays no other step |

Not taken: a second try of md sync for a file that it refused (the night job does it), one md backup for each day, and an import label in the conflict question.

The strongest argument against: a late split cost one rebase and one round of proofs, measured one time. 21 more works are 21 more reviews, audits and CI runs, and most of S8 is one chain, so they run one after the other. If the guesses are too high, O2 is ready earlier. The answer: the only measured guess was too low by a factor of 1.8, and in a chain a late split stops each work behind it.

Known limits: `s8-review-question` changes one released test (contract row IF5-G 3), and `s9-nightly-backup` can change one more. Each change asks the owner first. No live install may happen between `s9-switch-run` and `s9-switch`, because the switch then stops in the state `switching`. The same holds between `s9-rollback-write` and `s9-rollback-resume`: a rollback then stays open.

## Confirmation
- `zenkai design lint` prints nothing, each line is in the refs of exactly one work, and no work has an estimate above 500 lines.
- The next review of `s7-answer-seams` reports no approved behaviour as "not asked".
