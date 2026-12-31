# ADR-0023: Small corrections from the early builds

Status: proposed | Date: 2026-12-31

## Context
The works of S7 and S8 are built side by side. The builders and the security audits found seven places where the design is wrong, silent or not possible to build.
1. **A question after a move (R-pa-69).** The line says that a moved entry gets a new question if a reason for one remains. For a move by an answer no reason can remain: the options of that question settle each reason, and an open conflict refuses the move. Only the later command `pa set` can leave a reason. So the work `s7-move` cannot build or test that half.
2. **A project name that looks like an order (LLD 11.1).** With a project named `17 app`, the words `move 17 app` count as an order to move entry D17. With a project named `not`, the words `not unlink` count as a refusal of the link. With a project named `drop box`, a correct order is refused.
3. **A wrong mode (LLD 15.2).** The mode is `capture` or `live`. The new stop of paid jobs (`s9-stop-jobs`, `internal/cli/job.go`) acts only on the exact text `capture`. If `config.json` holds a wrong value, for example a number, a waiting distiller job can still make a paid call.
4. **A question with a wrong reason (LLD 4.10).** The program asks about a full start block also when nothing is hidden, but the project has more than 10 critical entries. The text then says `0 important entries not shown`, and the list does not hold the critical entries.
5. **A count that grows each night (LLD 4.7).** `pa doctor` adds the `level_duplicate` lines of all nights. One pair that stays for 7 nights counts as 7. A night with no pair writes no line, so the log cannot show that the count is 0 again.
6. **An md file that is not usable (LLD 4.7, 5.2).** `pa save` reads `CLAUDE.md` and `CLAUDE.local.md` for duplicates. If one of them cannot be read or is a folder, the save fails with an error. A very large file or a pipe can also stop the hook at the start of a chat. The design says nothing about this.
7. **A hook that writes a project file (LLD 2.1).** The design says that hooks write only the common file. But the question about a full start block belongs to one project, and the hook at the start of a chat makes it.

## Drivers
- The words of the owner order only what the owner means.
- No paid call without a clear `live`.
- A question tells the owner the true reason.

## Options
- **O1. Correct each point in the next work that touches it.** Cost: seven works get a new or a changed line, and one more work gets two more files.
- **O2. Leave the design and note the points.** Cost: `s7-move` cannot pass its review, and the faults of points 2 and 3 go into the commands that change rules.
- **O3. Correct the points in the works that are finished now.** Cost: their gates, audits and reviews run again. No command uses that code yet, so nothing is gained.

## Outcome
O1:
- **R-pa-69 (changed, `s7-move`):** after a move by an answer, no question of the old entry stays open.
- **R-pa-183 (new, `s8-set-move`):** after a move by `pa set --scope project` or `pa set --project`, the new entry gets a new question if a reason remains.
- **R-pa-184 (new, `s8-edges`, before the first command uses the rule):** a number, an action phrase or a negative word is ignored only if all of it lies inside a match of the project name. A name or a prefix that holds only such words does not count, and a name that holds a negative word does not count. If a project has neither, a typed order cannot link, unlink or move to it. A link is then possible only by the answer to a link question; a move to that project is not possible. Words over 2,000 bytes are refused.
- **R-pa-185 (new, `s9-install-safety`):** each mode that is not exactly `live` counts as `capture`. The repair after the switch (LLD 15.2) covers each such mode.
- **R-pa-87 (changed, `s7-full-block`):** when nothing is hidden, the question gives the number of critical entries of the project, and its list holds these entries first. The hook at the start of a chat writes this question into the file of the project. If that write fails, the hook still prints the block.
- **R-pa-186 (new, `s9-doctor-live`):** each night run logs one line with the number of pairs, also for 0, and `pa doctor` reports the newest one. While the log has no such line, it counts as before.
- **R-pa-187 (new, `s7-md-health`):** for a save and for the start block, an md file that cannot be read, is no normal file or is over 1,000,000 bytes counts as a file with no lines, and the program logs it. Md sync does not make a file larger than that size.
- The work `s7-moved-follow` gets two more files (`save.go`, `move.go`), because the error for a duplicate and the restart of a stopped move are there. It gets no new line.

What the owner notices:
- There is one more text for the question about a full project.
- For a project with a name such as `drop` or `17`, an order must use the prefix. A project such as `end` (prefix `END`) takes no typed order for a link and cannot be the target of a move.
- A project whose name holds a negative word, for example `no-more-bugs`, needs its prefix in an order.
- A project name that holds `link` or `move` needs the word twice, for example `link link-checker`.
- A wrong `mode` turns Plot Armor to `capture`: no rules in the chat, and waiting paid jobs are dropped. `pa doctor` reports it.
- A save next to an md file that is not usable cannot warn about a duplicate in that file. The log says so.

The strongest argument against O1: R-pa-184 makes a rule longer that is already strict and hard to read, for project names that are rare. It is accepted because the rule guards each change of a stored rule, and because the owner chooses project names freely.

## Confirmation
- `zenkai design lint` prints nothing, and each line is in the refs of exactly one work.
- The Go tests of the seven works prove the lines.
