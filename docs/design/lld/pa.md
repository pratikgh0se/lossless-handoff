# pa: requirements of the works of S7 to S9

## Job and boundaries
This file gives each work of `../model.json` one requirement. The rules are in `../lld.md`; the numbers in brackets name its sections. If this file and `../lld.md` differ, `../lld.md` wins.

## Interfaces
No new interface is defined here. Section G.1 of `../lld.md` lists the commands.

## Requirements

R-pa-1: When an answer would put an entry above the size cap of its level, the program shall change no entry and make the `level_full` question; an answer to a question with no entry shall be stored one time. (LLD 3.3, 4.10 to 4.12)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_1(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_1(_|\()' internal`


R-pa-2: When a write command changes the active critical entries of a store file, the program shall run md sync before it returns; a refused sync shall not change the exit code or the printed result. (LLD 10.4, 2.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_2(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_2(_|\()' internal`


R-pa-3: When a chat that did not write a handoff note runs `pa handoff done`, the program shall close the note and archive its entry; when the chat that wrote it runs `pa handoff --withdraw`, the program shall withdraw it. Without words of the owner, the writer shall not close its own note, and another chat shall not withdraw it. (LLD 6.2, 6.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_3(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_3(_|\()' internal`


R-pa-4: When an input of the owner holds a pasted handoff prompt, the program shall treat that input as pasted text, take no quote of a rule from it and print no handoff reminder for it. (LLD 4.3, 5.4, 6.3, 6.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_4(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_4(_|\()' internal`


R-pa-5: When a chat with no project has at least 10 counted file uses and one repo has at least 60% of them, the scan shall make one link question for that repo. (LLD 10.1, 10.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_5(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_5(_|\()' internal`


R-pa-6: When the night job runs, the program shall log one `level_duplicate` line for each pair of active duplicates at two levels and shall change no row. (LLD 4.7, 10.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_6(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_6(_|\()' internal`


R-pa-7: When the program makes a critical question, it shall name the md file that md sync writes for that project, and it shall offer no critical option for md-unsafe text, by the same test as the md line builder. (LLD 3.2, 4.10, 10.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_7(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_7(_|\()' internal`


R-pa-8: When an answer moves one entry to another level, the program shall write the entry in the target file, archive the old one with `moved_to`, and never leave both active, also after a kill between the two writes. (LLD 10.3, 2.1, 3.3, 4.12)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_8(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_8(_|\()' internal`


R-pa-9: When a command or an answer names an entry that moved, the program shall use the entry that `moved_to` names; one claim that recovery cannot finish shall not stop the recovery of the other claims. (LLD 2.2, 4.10, 4.12, 2.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_9(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_9(_|\()' internal`


R-pa-10: When the owner answers a link question, the program shall link the project or record the refusal, and shall not ask about a refused project again in that chat. (LLD 10.2, 4.11, 4.12)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_10(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_10(_|\()' internal`


R-pa-11: When git does not ignore `CLAUDE.local.md`, or an entry has an unsafe `@`, the program shall write no such rule into the md file, and `pa doctor` shall name the file and the reason. (LLD 10.4, 3.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_11(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_11(_|\()' internal`


R-pa-12: When the owner picks a critical option in the pop-up, the program shall make the entry critical at that level; when the command returns, the md file shall hold its line, or start block section 4 shall hold it where 10.4 gives the file no line. (LLD 3.2, 3.3, 4.12, 10.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_12(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_12(_|\()' internal`


R-pa-13: When the owner saves an entry for all projects and the question lists project duplicates, the program shall archive each duplicate that the question shows in full, with `moved_to` as the new id. (LLD 10.3, 4.7, 4.12)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_13(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_13(_|\()' internal`


R-pa-14: When an important line does not fit into the start block, or a project has more than 10 active critical entries, the program shall make one question for that project in 7 days at most, and the start block shall still be printed when that write fails. (LLD 5.2, 4.10)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_14(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_14(_|\()' internal`


R-pa-15: When a save repeats the text of an imported entry, the program shall keep the mark `[imported, not reviewed]`; only an act of the owner on that entry shall end it. (LLD 4.7, 5.2, 12.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_15(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_15(_|\()' internal`


R-pa-16: When a Bash call runs `pa act` or `pa hook` through a wrapper word or in the quoted text of a shell, or a tool call writes the `/pa` command file, the guard shall deny it. (LLD 11.5)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_16(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_16(_|\()' internal`


R-pa-17: When a typed message has a question mark, has more than 40 words, or has its entry number or action phrase after word 8, the program shall take no order from it and shall name the reason; the required test cases of 11.1 shall pass. (LLD 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_17(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_17(_|\()' internal`


R-pa-18: When `pa list`, `pa show`, `pa ask` or `pa statusline` starts, the program shall write no file and shall start no recovery. (LLD 11.3, 2.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_18(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_18(_|\()' internal`


R-pa-19: When an act of the owner changes an entry, the program shall write the change and the message that supports it in one transaction; with no `--quote`, that message shall be the newest typed words of the owner that name the entry. (LLD 3.1, 4.3, 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_19(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_19(_|\()' internal`


R-pa-20: When `pa list` or the start block shows the pending questions, both shall show the same set for one chat, and a question that is no longer true shall not be shown. (LLD 4.10, 5.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_20(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_20(_|\()' internal`


R-pa-21: When an imported entry needs a review, the program shall ask a strict question, and the answer shall activate, change or archive that entry only. (LLD 4.10 to 4.12, 12.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_21(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_21(_|\()' internal`


R-pa-22: When the owner runs `pa link` or `pa link --decline`, the program shall link the project to the chat or remove it; when the entries of a linked project do not fit in the start block, the program shall make one `linked_full` question in 7 days at most. (LLD 10.2, 5.2, 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_22(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_22(_|\()' internal`


R-pa-23: When Claude Code runs `pa statusline`, the program shall print one line and shall write no file. (LLD 11.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_23(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_23(_|\()' internal`


R-pa-24: When the owner orders `pa confirm`, `pa reject`, `pa end` or `pa restore`, the program shall change that entry one time, and it shall refuse the act when no typed words of the owner support it. (LLD 11.1, 11.4, 3.1, 3.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_24(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_24(_|\()' internal`


R-pa-25: When the owner says that a task or a handoff note is done, the program shall close it with the words of the owner as its source. (LLD 6.4, 11.1, 11.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_25(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_25(_|\()' internal`


R-pa-26: When the owner orders `pa set --priority`, the program shall change the priority after the cap check, and critical shall need a pop-up answer. (LLD 3.2, 3.3, 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_26(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_26(_|\()' internal`


R-pa-27: When the owner orders `pa set --scope` or `pa set --project`, the program shall move the entry by the rules of a move, and all projects shall need a pop-up answer. (LLD 10.3, 3.2, 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_27(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_27(_|\()' internal`


R-pa-28: When an order would take a critical rule out of its level, the program shall ask the `leave_critical` question first and shall change nothing before the answer. (LLD 3.2, 4.10 to 4.12)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_28(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_28(_|\()' internal`


R-pa-29: When the owner runs the place script, the script shall build and check the program, put it at its fixed path and keep the version before it. (LLD 1.1, 15.2)
  - Check: `python3 tools/pa/test_place.py`


R-pa-30: When the import runs, the program shall keep the numbers up to `num_floor` free for new 0.25 lines, and it shall put the ledger of a git worktree into the project of its repo. (LLD 2.2, 12.3, 12.5)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_30(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_30(_|\()' internal`


R-pa-31: When `pa migrate run --delta` runs, the program shall take in each new or changed 0.25 line as not reviewed and shall give no two entries one number; a changed line of an entry that the owner acted on shall make a `review` question, whose answer shall archive the old or the new entry. (LLD 12.5)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_31(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_31(_|\()' internal`


R-pa-32: When a 0.25 ledger has no import, `pa migrate plan` shall list it, `pa migrate run --delta --plan` shall import it, and the switch condition shall be false until the owner imports it or leaves it out. (LLD 12.5, 12.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_32(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_32(_|\()' internal`


R-pa-33: While the mode is `capture`, the program shall make no distiller call and shall drop each waiting distiller job. (LLD 7.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_33(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_33(_|\()' internal`


R-pa-34: When `pa install --capture` runs, the program shall set the mode and list each open chat that needs a restart; `pa uninstall` shall work also when a store file is damaged. (LLD 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_34(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_34(_|\()' internal`


R-pa-35: When the night job runs, the program shall do its steps in the order of the design, and it shall purge only after a good backup of the same run. (LLD 2.1, 4.10, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_35(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_35(_|\()' internal`


R-pa-36: When two memory systems are active at one time or the mode is lost, `pa doctor` shall fail and name the cause. (LLD G.1, 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_36(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_36(_|\()' internal`


R-pa-37: If a store file is locked when a hook runs, then the hook shall keep the words of the owner in the spool and shall end inside its time limit. (LLD 1.2, 2.1, 5.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_37(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_37(_|\()' internal`


R-pa-38: When a live operation starts, the program shall ask a question that names the operation, and one answer shall permit one run. (LLD 15.3, 4.10, 4.11)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_38(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_38(_|\()' internal`


R-pa-39: When the night job runs, the program shall write the read-only view of each project and shall report each entry that was not delivered. (LLD 12.6, 5.6)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_39(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_39(_|\()' internal`


R-pa-40: When the owner runs `pa migrate review`, the program shall ask about one project at a time, rules with a hard word first, shall take only strict answers, and shall ask the `review_level` question for a rule that is in more than one project. (LLD 12.4, 4.12)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_40(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_40(_|\()' internal`


R-pa-41: When the owner keeps the rest of a project, the program shall activate each remaining imported rule and decision with the mark `[imported, kept, not read]`; in an active project it shall refuse this while a proposed rule with a hard word has no `review` answer. (LLD 12.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_41(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_41(_|\()' internal`


R-pa-42: When `pa install --switch` runs, the program shall make each check before it changes a setting or the mode, and it shall set live mode before it removes the 0.25 hooks. (LLD 15.2, 11.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_42(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_42(_|\()' internal`


R-pa-43: If a switch was killed after live mode was set, then the next run in a terminal shall finish it with no question; a kill at any step shall leave at least one memory system active. (LLD 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_43(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_43(_|\()' internal`


R-pa-44: When `pa uninstall` runs after a switch, the program shall remove its hooks, and it shall remove its md lines or its store only with the flag for it. (LLD 15.2, 10.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_44(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_44(_|\()' internal`


R-pa-45: When the distiller passes 2% of the weekly limit in the first week after the switch, the program shall show one alert on the same day. (LLD 7.6, 11.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_45(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_45(_|\()' internal`


R-pa-46: When `pa migrate rollback` runs, the program shall only add lines to the 0.25 ledgers, under the lock of 0.25, and shall change no byte that is there. (LLD 12.7)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_46(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_46(_|\()' internal`


R-pa-47: If a rollback stopped, then `pa migrate rollback --resume` shall finish it with no line added two times, and `--cancel` shall close it and keep the lines that were added. (LLD 12.7)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_47(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_47(_|\()' internal`


R-pa-48: When the rehearsal runs on a copy of the store, the script shall do the switch and each way back, with a kill at each step, and shall fail when an invariant breaks. (LLD 15.2, 12.7, 13)
  - Check: `python3 tools/pa/test_rehearsal.py`


## Test plan
Each requirement has at least one test with its id in the test name, for example `TestR_pa_3_AuthorCannotClose`. The tests of a work also cover the sections in brackets.

## Decisions
ADR-0019. Not here: the tools of gates 1 to 3, the review pass by a model, and the pane (S10).
