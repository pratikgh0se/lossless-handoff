# ADR-0024: Names in orders, resolved lines, and what the night job may delete

Status: proposed | Date: 2026-12-31

## Context
The builders and the security audits found more places where the design is wrong or silent. No command that is on main uses these rules yet, and no real import has run.
1. **A project name that is an ordinary word (LLD 11.1).** With a project named `later`, the words `move D17 later` order a move. A hook registers a project for each folder that a chat opens, so such a name can appear with no act of the owner, also after the message. Also, two projects can have the same name. With two projects named `api`, the words `link api` order a link to each of them, so the program that asks chooses, not the owner.
2. **A message that was typed during a turn (LLD 11.1).** An order with no `--quote` takes the newest typed message. A message that the owner types while the program works has another record form, and the code does not see it. The owner types `end D17` and then `wait, no`: the order still runs. In the chat files that changed in the last 12 days, 246 of 1,988 messages of the owner had this form.
3. **The lookup with `--quote` (LLD 11.1).** No requirement line names it. The works `s8-done` and `s8-link` each made their own copy of it with the same function name, so the two do not build together. The design also does not say what words must hold for an entry of a project that is not linked to the chat.
4. **Closing a note and linking (LLD 6.4, 10.2).** Two rules are in the code and in no requirement line: the reason when the writer of a note has no order of the owner, and the end of an open link question after `pa link`.
5. **A merge and a critical rule (LLD 10.3).** When the owner saves a rule for all projects, the same rules of single projects are archived. The design does not say what happens to a critical one. An archive would take it out of the md file with no question.
6. **Options in front of a guarded command (R-pa-89).** The guard refuses `bash -lc '...'` and `xargs -n1`, as it must. The line names only the words with no option, so a reviewer must call this a fault. The new guard also lets some rare forms pass that the old one refused, because it now allows a command that only prints or stores a text with `pa act` in it.
7. **Resolved lines of 0.25 (LLD 12.3).** 0.25 writes the reason first and the old text after `was:`. The design reads them the other way round. The real ledgers on this Mac hold 213 such lines. Each one has a ` | why: ` part after `was:`, and 169 have a tag there. The import would store the reason as the text of the entry.
8. **Owner words that are not distilled yet (R-pa-140).** The night job empties the words of the owner after 30 days. In the mode `capture` no distiller runs. After some weeks in this mode, a rule that the owner typed can be lost before the distiller reads it.
9. **A store file that is gone (R-pa-140).** If the store file of a project is deleted, the night backup gives no error. After 14 nights the last good copy is deleted too. The next write makes the file again, empty, so a test for a file that is not there finds nothing.
10. **The search row of a handoff note (LLD 6.2, 4.4).** The approved list of works gives `s7-handoff-close` "the search row of a note", and the code has it. No requirement line names it, so a reviewer must call it unasked.

## Drivers
- The words of the owner order only what the owner means.
- The night job deletes nothing that is the only copy.
- The import must be right before it runs one time on the real data.
- Few works start again.

## Options
- **O1. Correct each point in a work that is not merged, and take an open work where that is possible.** Cost: 7 new lines, 12 changed lines, and one more round of build, gate and audit for 4 built works: `s8-edges`, `s8-done`, `s8-link` and `s9-nightly-view`. `s9-doctor-live` still has to build R-pa-186 of ADR-0023, and takes its small part in that round. `s7-merge`, `s8-guard` and `s7-handoff-close` need no new code.
- **O2. Correct the points after the 70 works.** Cost: the first commands go in with points 1, 2 and 5, `s8-done` and `s8-link` do not build together, and reviewers judge against wrong lines.
- **O3. Correct only the lines, and leave out points 1, 8 and 9.** Cost: small now. A wrong order, a lost rule and a lost store stay possible, and points 8 and 9 give no notice.

## Outcome
O1:
- **Point 1: R-pa-188 (new, `s8-edges`).** A project name or prefix counts only directly after `to` or `into`, after `from` for `pa link --decline`, or after the words that order the link or its end. `the` and `project` may stand between. The project must be registered before the message. When the name is also the name or the prefix of another project, only the prefix counts. When the prefix is also the name of another project, it does not count, and the owner answers the `link` question.
- **Point 2: R-pa-95 (changed, `s8-edges`).** A message that was typed during a turn is a later message. An order with no `--quote` is then refused with `input_not_confirmed`.
- **Point 3: R-pa-189 (new, `s8-edges`).** One function looks up a quote in the last 10 confirmed inputs, newest first. No match gives `quote_not_found`. If the newest match is paste-suspect, the refusal is `quote_in_paste`. Words for an entry of a project that is not linked to the chat must hold its prefix. `s8-done` and `s8-link` take out their copies.
- **Point 4: R-pa-25 (changed, `s8-done`) and R-pa-102 (changed, `s8-link`).** The lines say what the code does.
- **Point 5: R-pa-13 and R-pa-85 (changed, `s7-merge`), R-pa-190 (new, `s8-leave-critical`), R-pa-186 (changed, `s9-doctor-live`).** A critical rule of a project stays active and critical when the new rule for all projects is not critical. The code does this already. It is the one exception to the rule that no entry is at two levels. The level sweep marks such a pair with `kept_critical`, and `pa doctor` does not count it. Later the list `Also replaces` of a question for a rule that is not critical leaves such a rule out.
- **Point 6: R-pa-89 and R-pa-16 (changed, `s8-guard`).** The line names the options. LLD 11.5 names the 6 more groups of forms that the guard may refuse, and no others. It also names 5 rare forms that the guard may let pass, for example a text that is written to a `.txt` file, copied and then run. A comparison on 347 calls found no real call of that kind. The guard is one more layer: `pa act` comes only in stage S10 and refuses in a chat itself. A `pa hook` call in such a form can write a false session, receipt or owner message; a false message still proves no rule and answers no question, because it has no record in the chat file.
- **Point 7: R-pa-191 (new, `s9-import-ledgers`) and R-pa-152 (changed, `s9-nightly-view`).** The import takes the part after `was:` as the old text, with its kind and its why. The view writes the reason first, as 0.25 does, and then the tag, the text and the why. It leaves out and logs an entry that the 0.25 reader reads back with another value. Only the night job writes a view, because the switch and the way back do not read one. `s9-import-ledgers` now also needs `s9-nightly-view`, because both use the same line reader.
- **Point 8: R-pa-140 (changed, `s9-nightly-backup`; `s9-nightly-view` changes the code) and R-pa-192 (new, `s9-nightly-view`).** Words that the distiller has not read stay for up to 90 days while the chat file is there. When the night job empties words that the distiller perhaps did not read, it logs `owner_words_unread` with their number.
- **Point 9: R-pa-193 (new, `s9-nightly-view`), R-pa-170 (changed, `s9-uninstall-live`) and R-pa-177 (changed, `s9-rollback`).** Each new store file holds the time when it was made (`made_at`), and a copy keeps this time. If a store file, also the common file, is gone or has a later `made_at` than in a kept backup set, the night job logs an error with the name of the file. It deletes no old backup and no words, until the lost file is back or the owner moved the sets that hold it. `--purge` of the uninstall and of the rollback moves the night sets away, so a new import after it gives no error.
- **Point 10: R-pa-194 (new, `s7-handoff-close`).** `pa brief` finds an open handoff note by its new words, and not by the words that an update replaced.

What the owner notices:
- The owner types `move D17 to EA`, because `move D17 EA` is refused.
- With two projects of the same name, the owner types the prefix or answers the `link` question.
- After a message typed during a turn, the owner types an order again.
- After a merge, a critical rule can be active in one project and also in the list for all projects.
- A question can name a critical rule under `Also replaces` that then stays.
- The guard no longer refuses a note or a commit message that only names `pa act`. A few constructed commands get past it that it refused before.
- Masked words of the owner can stay on this Mac for 90 days in place of 30.
- After a store file is deleted, the night job gives an error until the owner puts it back or moves the backup sets that hold it.

Released tests that change with a yes of the owner: one sample line, `RESOLVED [2026-11-07]: fix the build | was: fixed in PR 12`, gets its two parts in the right order. It is in 10 files under `tests/pa/` (named in the files of `s9-import-ledgers`). The expected results in these tests stay. Two contracts (`s4_contract`, `f28_contract`) describe the mapping and change with it.

The strongest argument against O1: `s8-edges` is built and audited, and 29 later works need it, directly or through another work. A new round there delays them all, for a project name that is rare, and 3 more built works get a new round too. It is accepted because points 1, 2 and 3 are in a few functions of one work, because `s8-done` and `s8-link` must change in each case to build together, and because each command that comes later trusts these functions.

Not solved:
- `link maybe` still links a project named `maybe` that was registered before the message, and `move D17 to later` still moves the entry to a project named `later`. The link and the move can be taken back.
- After `end D17` and then `wait, no`, the form with `--quote` still passes, because a quote can name an older message.
- The words of a message that was typed during a turn prove no rule, answer no question and give no order, with or without `--quote`. The owner types an order again after the turn. A change needs a test of the record form first.
- Known limit: if the clock of the Mac was set back before a lost store file is made again, the new file can have an earlier `made_at` than the lost one. The night job then gives no error, and the last good copy is deleted after 14 nights. A test for each different `made_at` would find this case, but it would also give an error after a lost file is put back.

## Confirmation
- `zenkai design lint` prints nothing, and each line is in the refs of exactly one work.
- The Go tests of the changed works prove the lines.
- Before the real import, the resolved lines of a copy of the real ledgers are imported, and the text of each entry is the part after `was:`.
