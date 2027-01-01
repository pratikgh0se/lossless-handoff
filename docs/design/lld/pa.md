# pa: requirements of the works of S7 to S9

## Job and boundaries
This file gives each work of `../model.json` its requirements. The rules are in `../lld.md`; the numbers in brackets name its sections. If this file and `../lld.md` differ, `../lld.md` wins.

## Interfaces
No new interface is defined here. Section G.1 of `../lld.md` lists the commands.

## Requirements

Notes for each line:
- When a work was split, the last part keeps the old line. An earlier part keeps only its own lines, so the old line is not complete before the last part.
- A test that needs a race, a kill or a long wait can use a pause variable (as `PA_MD_SYNC_PAUSE_MS`). Such a variable is a test tool and no behaviour of the product.
- `pending`, `moot`, `applied` and the other state words have the meaning of `../lld.md`. A quoted question text leaves out the ` [q:{tag}]` at its end.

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


R-pa-8: When an answer moves one entry to another level, the program shall write the entry in the target file, archive the old one with `moved_to`, and leave only the new one active; after a kill between the two writes the recovery shall do that. (LLD 10.3, 2.1, 3.3, 4.12)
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


R-pa-12: When the owner picks a critical option in the pop-up, the program shall make the entry critical at that level; in mode `live`, when the command returns, the md file shall hold its line, or start block section 4 shall hold it where 10.4 gives the file no line. (LLD 3.2, 3.3, 4.12, 10.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_12(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_12(_|\()' internal`


R-pa-13: When the owner saves an entry for all projects and the question lists project duplicates, the program shall archive each duplicate that the question shows in full, with `moved_to` as the new id; R-pa-85 gives the rule for a critical one. (LLD 10.3, 4.7, 4.12)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_13(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_13(_|\()' internal`


R-pa-14: When an important line does not fit into the start block, or a project has more than 10 active critical entries, the program shall make one question for that project in 7 days at most, and the start block shall still be printed when that write fails. (LLD 5.2, 4.10)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_14(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_14(_|\()' internal`


R-pa-15: When a save repeats the text of an imported entry, the program shall keep the mark `[imported, not reviewed]`; only an act of the owner on that entry shall end it. (LLD 4.7, 5.2, 12.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_15(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_15(_|\()' internal`


R-pa-16: When a Bash call runs `pa act` or `pa hook` through a wrapper word or in the quoted text of a shell, or a tool call writes the `/pa` command file, the guard shall deny it, except in the rare forms (g) to (k) of LLD 11.5. (LLD 11.5)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_16(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_16(_|\()' internal`


R-pa-17: When a typed message has a question mark, has more than 40 words, or has its entry number or action phrase after word 8, the program shall take no order from it and shall name the reason; the required test cases of 11.1 shall pass. (LLD 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_17(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_17(_|\()' internal`


R-pa-18: When `pa statusline` starts, the program shall make no file and no folder, shall change no mode, shall write no log line and no store row, and shall start no recovery; when `pa list`, `pa show` or `pa ask` starts, it shall start no recovery and shall apply no spool file; the `-wal` and `-shm` files that SQLite makes for a store that exists do not count. (LLD 11.3, 2.1)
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


R-pa-23: When Claude Code runs `pa statusline`, the program shall print one line and shall write nothing, as R-pa-18 says. (LLD 11.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_23(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_23(_|\()' internal`


R-pa-24: When the owner orders `pa confirm`, `pa reject`, `pa end` or `pa restore`, the program shall change that entry one time, and it shall refuse the act when no typed words of the owner support it. (LLD 11.1, 11.4, 3.1, 3.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_24(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_24(_|\()' internal`


R-pa-25: When the owner says that a handoff note is done, `pa handoff done` with these words shall close the note also in the chat that wrote it, with the message of the owner as its source; when that chat gives no `--quote`, and its newest typed message does not hold this order or it has no typed message, the program shall refuse with `author_cannot_close`. (LLD 6.4, 11.1, 11.4)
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


R-pa-30: When the import runs, the program shall set `num_floor`, and a later save, handoff note or guard line shall get no number up to it, so that these numbers stay free for new 0.25 lines; it shall put the ledger of a git worktree into the project of its repo. (LLD 2.2, 12.3, 12.5)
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


R-pa-35: When the night job runs, the program shall do its steps in the order of section G.1 (recovery, spool replay, chain repair and drain, question clean-up, missed distill jobs, deferred questions, backup, delivery check, md sync, level sweep, views, purges, index catch-up, gate 2 checker), and it shall purge only after a good backup of the same run. (LLD 2.1, 4.10, G.1)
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


R-pa-49: When the quote of `pa answer` locates a typed input of the owner that is paste-suspect, the program shall refuse the answer with the reason `quote_in_paste`, shall leave the question pending and shall change no entry and shall leave no `consumed` row; the same words in a typed input that is not paste-suspect shall be accepted. (LLD 4.11, 4.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_49(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_49(_|\()' internal`


R-pa-50: If another process closes the question after `pa answer` read it and before the first write to an entry, then the program shall refuse the answer with the reason `question_closed`, shall change no entry and shall leave no `consumed` row. (LLD 2.1, 4.11, 4.12)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_50(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_50(_|\()' internal`


R-pa-51: When an answer would put the active entries of the common file that are not critical above `COMMON_MAX` (1,500 bytes of start block lines), the program shall refuse it with the reason `level_full`, the `level` and exit code 1, shall leave the question of the entry pending and shall consume no input of the owner; a set of exactly the cap shall be accepted. (LLD 3.3, 4.12)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_51(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_51(_|\()' internal`


R-pa-52: When the program refuses a change with `level_full`, it shall make one `level_full` question that names the level, the used bytes and the cap; while that question is pending, a later refusal for the same level shall return it and shall make no second one. (LLD 3.3, 4.10)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_52(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_52(_|\()' internal`


R-pa-53: When the owner answers a `level_full` question with `Show me the list`, the result shall list the entries of the full level, oldest first, and the open tasks that did not change for 14 days, and no entry shall change; `Not now` shall close the question and change nothing else; the typed words `yes`, `ok`, `okay`, `show me` and `list` shall count for `Show me the list`, and `no`, `not now` and `later` for `Not now`, in each question that has these options, except a `review_rest` question, which takes its labels only. (LLD 4.12, 4.11)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_53(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_53(_|\()' internal`


R-pa-54: When an answer names a question that shows no entry text, the program shall accept a typed answer only if a record that the chat showed before holds the tag and the full question text, and a pop-up answer only if the pop-up had the option labels of the question; else it shall refuse with `question_not_shown`; `pa ask` shall print such a question. (LLD 4.11, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_54(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_54(_|\()' internal`


R-pa-55: When `pa handoff done` or `pa handoff --withdraw` is refused, the result shall name the reason: `author_cannot_close` for the chat that wrote the note when it gives no words of the owner, `not_author` for a withdraw by another chat, `not_open` for a note that is not open, and `not_handoff` for an entry of another kind; a refusal shall change no entry and no note. (LLD 6.4, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_55(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_55(_|\()' internal`


R-pa-56: When a handoff note is closed, the note shall have the state `done` with the chat that closed it, or the state `withdrawn`, the status source of its entry shall start with `model:` when no words of the owner close it, and the log shall get one `handoff_done` line; an `--evidence` text of more than 200 bytes shall give exit code 2; the next `pa handoff write` of the same chat and project shall make a new note. (LLD 6.4, 3.1, Appendix D)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_56(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_56(_|\()' internal`


R-pa-57: When the owner ended the entry of an open handoff note, the next `pa handoff write` of the same chat and project shall make a new note, shall set the old note to `done`, and the ended entry shall stay archived. (LLD 6.2, 3.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_57(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_57(_|\()' internal`


R-pa-58: When a secret is split over two fields of `pa handoff write`, so that only the joined prompt shows it, the program shall refuse the write as for a secret in one field, and shall change no entry and no note. (LLD 6.2, 6.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_58(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_58(_|\()' internal`


R-pa-59: When the per-message block shows the open handoff notes of other chats, the program shall show a note that is at most 7 days old in the format of the start block, and shall not show an older note in full. (LLD 6.4, 5.4, 5.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_59(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_59(_|\()' internal`


R-pa-60: When the scan counts file uses for the link question, it shall take the last 20 uses in the main chat files of the chain: the `file_path` of Read, Edit, Write and NotebookEdit, and a literal path after `cd` or `git -C` in a Bash command; it shall count a use only when its path, with links resolved, is inside a git repo that is a direct child folder of the session cwd; it shall count no use of a subagent file and shall expand no shell variable. (LLD 10.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_60(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_60(_|\()' internal`


R-pa-61: When the scan makes a link question, it shall register the repo as a project, and the question shall be in the common file for this chain, with the text `This chat works mostly in {name}. Link it?` and the options `Link {name}` and `Do not link`; the scan shall make it one time for each pair of chain and project and never for a chain that has a primary project; a hook shall make no link question. (LLD 10.2, 4.10)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_61(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_61(_|\()' internal`


R-pa-62: When the level sweep logs a `level_duplicate` line, the line shall hold the ids of both entries; two entries of different kinds shall make no pair; the night job shall no longer log the part `level_sweep` as skipped. (LLD 4.7, Appendix D, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_62(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_62(_|\()' internal`


R-pa-63: When `pa save --priority critical` gets md-unsafe text, the program shall refuse it with the reason `md_unsafe_text` and shall say: reword it, or put the path in backticks; a question that the distiller or `pa nightly` makes for such an entry shall offer only the other options and shall say why. (LLD 3.2, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_63(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_63(_|\()' internal`


R-pa-64: When the owner answers `Only this project` on an entry of the common file, the program shall write the entry into the file of the primary project of the chat that made it (for an entry of the distiller: the chat of its window), with a new id, the status active, the same kind, text, why, priority, trust, labels and sources and the origin `move`, so that `pa recall` finds the new entry, shall archive the old entry with `moved_to` as the new id, and shall close the question as answered; when that chat has no primary project, it shall refuse with `no_project`; as an exception, an accepted flagged entry gets the answer as a verified source and the trust `owner`. (LLD 10.3, 4.12)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_64(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_64(_|\()' internal`


R-pa-65: If the program is killed between the two writes of a move, then the first write command that starts when the claim is older than 30 s shall archive the old entry with `moved_to`; if another process closes the question before the move, then the move shall leave no new entry in the target file. (LLD 2.1, 4.11)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_65(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_65(_|\()' internal`


R-pa-66: When a move is applied, the log shall get one `move` line with the old and the new id and one `status` line with the field `moved_to`; the moved copy of an imported entry shall show no mark `[imported, not reviewed]`. (LLD 3.1, 5.2, 10.3, Appendix D)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_66(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_66(_|\()' internal`


R-pa-67: When the target file of a move holds a duplicate of the entry, or the candidate set that the entry would have after the move holds an entry that contradicts it, or the entry has a pending conflict question, the program shall refuse the move with `duplicate:<id>`, `conflicts_with:<id>` or `answer_needed`, shall leave the question pending and shall consume no input of the owner. (LLD 10.3, 4.6, 4.10, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_67(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_67(_|\()' internal`


R-pa-68: When the owner answers `Save for all projects` or `All projects, important` on an entry of a project file, the program shall move the entry into the common file after the `COMMON_MAX` check, with the priority of the option; a full level shall refuse the move with `level_full` and change nothing. (LLD 4.12, 10.3, 3.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_68(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_68(_|\()' internal`


R-pa-69: When an answer moves an entry, no question of the old entry shall stay pending. (LLD 10.3, 4.10)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_69(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_69(_|\()' internal`


R-pa-70: When `pa show` gets the id of an entry that moved, it shall print the old and the new id as `<old id> -> <new id>` and shall show the newest active successor, over at most 10 hops. (LLD 2.2, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_70(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_70(_|\()' internal`


R-pa-71: When the old entry of an open conflict moved, the conflict shall stay open, `pa ask` shall print its question, and the answer `Use new` shall archive the moved copy (reject it if it is only proposed); when the moved copy is no longer active or proposed, the program shall no longer show the question, and the next write to the file of the question shall make it `moot`. (LLD 4.10, 2.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_71(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_71(_|\()' internal`


R-pa-72: When the owner answers `Link {name}`, the chat shall get the project as its primary project if it has none, else as a linked project, the log shall get one `link` line, and the header of the next start block shall name a primary project; `Do not link` shall give the project the role `declined` for this chat. (LLD 10.2, 4.12, 5.2, Appendix D)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_72(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_72(_|\()' internal`


R-pa-73: When a typed answer to a link question is `yes`, `ok`, `okay` or `link`, the program shall take `Link {name}`; for `no`, `don't`, `do not link`, `don't link` or `no link` it shall take `Do not link`; while the chat of the question is not dead, an answer from another chat shall be refused with `wrong_chain`. (LLD 4.11)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_73(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_73(_|\()' internal`


R-pa-74: When the md file of a project or of the user is over 1 MB (1,000,000 bytes), md sync shall not read it, shall write nothing and shall set the state `write_failed`; the test for a stale file after a write command shall not read such a file either. (LLD 10.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_74(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_74(_|\()' internal`


R-pa-75: When md sync writes or checks a section, the `md_sync` log line shall have the field `unmarked_lines`: the count of the lines in the section that the owner wrote. (LLD 10.4, Appendix D)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_75(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_75(_|\()' internal`


R-pa-76: When md sync runs for an md file and the folder of that file holds a regular file `.pa-md-*` that is older than 1 hour, md sync shall remove that file before its write; it shall not remove a younger file, a folder or a link of that name; in mode `capture`, under the scratch guard, after a refusal and after a lock timeout it shall remove no file. (LLD 10.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_76(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_76(_|\()' internal`


R-pa-77: If md sync cannot get the lock of an md file in 10 s, then it shall write nothing for that file, shall leave `synced_at` as it is and shall log one `md_lock_timeout` line, and the command shall keep its exit code and its result. (LLD 10.4, Appendix D)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_77(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_77(_|\()' internal`


R-pa-78: When md sync tests a `CLAUDE.local.md` in a root with a `.git` entry in it or above it, only exit code 0 of `git check-ignore` shall count as private; for each other result (exit code 1, a failure, a timeout, no `git` program) md sync shall make no file and no section, shall take the marked lines out of a section that is there and keep its heading and its unmarked lines, shall set the state `write_failed` and shall log `md_not_private`. (LLD 10.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_78(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_78(_|\()' internal`


R-pa-79: When the md line of an entry has an `@`, the program shall take the `@` as safe only directly after a letter or a digit, directly after a `(` or a `"` that follows white space, or between the 2 backticks of a closed pair in a line with no backslash, no `<` and no 2 backticks side by side; each other `@` shall make the entry md-unsafe, md sync shall write no line for it, and the start block shall show the entry in section 4. (LLD 3.2, 10.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_79(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_79(_|\()' internal`


R-pa-80: When `pa doctor` runs its check of the md files, the check shall be `ok` when each md file has the state `ok` or no md file is known; it shall fail with exit code 1 and the path for a file with damaged markers; for a file that is not private it shall warn and not fail, and shall say that a commit made before can still hold the lines; it shall give the count of the active critical entries with no md line because of an `@`, and the root where an `AGENTS.md` stopped the md file. (LLD 10.4, 3.2, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_80(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_80(_|\()' internal`


R-pa-81: When the owner picks `Save as critical` in the pop-up, the program shall make the entry active and critical in its project; in mode `live` the md file of the project shall hold its marked line when the command returns, and a chat inside the root shall get no section 4 line for it; with damaged markers the answer shall still be applied, and the next start block shall show the entry in section 4. (LLD 4.12, 10.4, 5.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_81(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_81(_|\()' internal`


R-pa-82: When a critical answer would put the md lines of the project above `PROJECT_MD_MAX`, the program shall refuse it with `level_full` and the `level`, shall leave the bytes of the md file as they are and shall leave the question pending. (LLD 3.3, 4.12)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_82(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_82(_|\()' internal`


R-pa-83: When the owner picks `Save as critical` on a question whose text names another file than the md file of the project, the program shall not apply it: the question shall become `moot`, a new question shall name the md file, and the result shall be `asked`; a critical answer for md-unsafe text shall be refused with `md_unsafe_text`. (LLD 10.4, 3.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_83(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_83(_|\()' internal`


R-pa-84: When the owner picks `All projects, critical`, the entry shall become active and critical in the common file after the `USER_MD_MAX` check, and in mode `live` its line shall go into the Plot Armor section of `$PA_CLAUDE_HOME/CLAUDE.md`; when the owner picks `Only this project, critical`, the entry shall move into the project file and become critical there after the `PROJECT_MD_MAX` check. (LLD 4.12, 10.3, 3.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_84(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_84(_|\()' internal`


R-pa-85: When a merge is applied, the program shall archive only the listed entries that are active at the time of the answer, and an id that the question text does not show in full shall stay as it is; a listed entry that is active and critical shall stay active and critical when the new entry is not critical; if the program is killed after the write to the first project file, then the first write command that starts when the claim is older than 30 s shall archive the other listed entries. (LLD 4.12, 2.1, 10.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_85(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_85(_|\()' internal`


R-pa-86: When the owner picks `All projects, important` or `All projects, critical` on a question that lists `Also replaces`, the program shall do the same merge, with the priority of the option and the cap check of that level. (LLD 4.12, 10.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_86(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_86(_|\()' internal`


R-pa-87: When the program makes the `demote` question, its text shall give the number of important entries that are not shown, or, when none is hidden, the number of active critical entries in the file of the project, its options shall be `Show me the list` and `Not now`, and each chat of the project shall see it; `Show me the list` shall list the open tasks that did not change for 14 days and the entries of the index, oldest first, with the active critical entries of the project first when the text gives their number, and shall change no entry; if the write of the question fails, the hook shall still print the block. (LLD 2.1, 4.10, 4.12, 5.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_87(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_87(_|\()' internal`


R-pa-88: When the guard denies a call, it shall print the deny JSON of the PreToolUse hook with a reason, and the log shall get one `guard_deny` line with the rule: `pa_command` for a call of `pa act` or `pa hook`, and `command_file` for a write of the `/pa` command file by a Write, an Edit or a Bash redirect. (LLD 11.5, Appendix D)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_88(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_88(_|\()' internal`


R-pa-89: When a Bash command, or the content of a Write or an Edit, has `pa act`, `plotarmor act`, `pa hook` or `plotarmor hook` at a command position after the words `env` (with its `NAME=value` and `-u NAME` words), `command`, `exec`, `nohup`, `time` or `xargs`, each with or without options, or at a command position inside the quoted text of `sh -c`, `bash -c` or `zsh -c`, also with `c` in an option group or after other options (`bash -lc`, `sh -e -c`), the guard shall deny it, and it may also deny the forms (a) to (f) that LLD 11.5 names, and no others, and, as an exception to each deny of this line and to the forms (e), it may allow the rare forms (g) to (k) that LLD 11.5 names; a `PA_HOME=<value>` word before `pa act` or `pa hook` shall stay an exception (but not in the forms (e)), and the same words at a place that is no command position and in none of the forms (a) to (f) shall be allowed. (LLD 11.5)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_89(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_89(_|\()' internal`


R-pa-90: When the words of the owner name the action of another command, or do not name the action of this command, the rule shall refuse with `quote_not_owner_command`; the words `yes`, `ok` and `okay` shall count for `confirm` only when no other action matches; when a list N word remains after the matched phrases, and the command is not `reject` or `link --decline`, the rule shall refuse with `ambiguous_owner_words`. (LLD 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_90(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_90(_|\()' internal`


R-pa-91: When the words of the owner hold an entry number, the rule shall accept a `PREFIX-D<n>` form only with the prefix of the target, shall accept a bare number only as the first word after the action phrase, and shall refuse with `ambiguous_owner_words` when the number is in more than one file of the chat and the words have no prefix. (LLD 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_91(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_91(_|\()' internal`


R-pa-92: When the rule refuses a message for a question mark (`?` or `？`), it shall give the reason `owner_question`; for more than 40 words, or for a number or an action phrase that ends after word 8, it shall give the reason `owner_words_too_long`; each of the 2 refusals shall say: type the command first, for example `end D17`. (LLD 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_92(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_92(_|\()' internal`


R-pa-93: When `pa` gets no command or an unknown command, it shall end with exit code 2 and a usage text that names each command that the program has at that time. (LLD G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_93(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_93(_|\()' internal`


R-pa-94: When an answer of the owner changes the status or the priority of an entry, the program shall write the change, the owner source id as the status source, and one `status` log line with `field`, `from`, `to`, `actor` and `source`; if the program is killed during the write, then the entry shall show either no change, or the change with its source. (LLD 3.1, 2.1, Appendix D)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_94(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_94(_|\()' internal`


R-pa-95: When a command of the command-quote rule has no `--quote`, the program shall run the scan first and shall take only the newest typed message of the chat; it shall refuse with `input_not_confirmed` when that message is not confirmed after the scan, when the scan did not reach the end of each main transcript of the chat, or when a later message of the owner gave no row (also a message that was typed during a turn, which has an `attachment` record of the type `queued_command`), and with `quote_in_paste` when the message is paste-suspect; an older message shall never count. (LLD 11.1, 4.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_95(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_95(_|\()' internal`


R-pa-96: When a chat asks for its pending questions, the program shall show a question whose file is in the scope set of the chat and whose chain is this chat, no chat or a dead chat, oldest first; a chain shall be dead when a newer chain came from it by `clear`, or when each of its sessions ended or had no hook for 24 hours; the per-message block shall use the same set. (LLD 4.10, 5.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_96(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_96(_|\()' internal`


R-pa-97: When the program asks a review question, its text shall be `Review {id} ({kind}): "{text}" (why: {why})` with the full text and why, and its options shall be `Critical`, `Important`, `Normal` and `End`, with no `Critical` for md-unsafe text; the program shall apply an option only from a pop-up answer whose question text and labels equal the stored ones, and shall refuse a typed answer with `question_not_shown`. (LLD 4.10, 4.11)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_97(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_97(_|\()' internal`


R-pa-98: When the owner answers a review question with `Critical`, `Important` or `Normal`, the entry shall become active with that priority and shall lose the mark `[imported, not reviewed]`; `Critical` shall run the `PROJECT_MD_MAX` check and, in mode `live`, md sync; `End` shall archive the entry. (LLD 4.12, 5.2, 12.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_98(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_98(_|\()' internal`


R-pa-99: When the old entry of a conflict has the import mark, the program shall apply `Use new` only from a pop-up answer and shall refuse a typed answer with `question_not_shown`. (LLD 4.11)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_99(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_99(_|\()' internal`


R-pa-100: When the lines of a linked project are cut from the start block, the block shall show one count line for that project with its `pa list` command (or one line for all linked projects in the last step of the cut), the program shall make one `linked_full` question for this chat and this project in 7 days at most, and the log shall get one `linked_critical_cut` or `linked_index_cut` line. (LLD 5.2, 4.10)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_100(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_100(_|\()' internal`


R-pa-101: When the owner answers a `linked_full` question, `Show me the list` shall list the entries of the linked project, oldest first, and the open tasks that did not change for 14 days, and shall change no entry, `Unlink {name}` shall give the project the role `declined` for this chat, and `Not now` shall change nothing. (LLD 4.12, 4.11)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_101(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_101(_|\()' internal`


R-pa-102: When `pa link` is applied, the first project of a chat shall get the role `primary` and each later one the role `linked`, the result shall hold `chain`, `project` and `role`, and a project that the chat declined before shall be linked again; `pa link` and `pa link --decline` shall make the pending `link` and `linked_full` questions of that chat and project `moot`. (LLD 10.2, 4.10, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_102(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_102(_|\()' internal`


R-pa-103: When `pa link` or `pa link --decline` is refused, the result shall name the reason: `ambiguous_project` with both prefixes and exit code 2 for a name of 2 projects, `is_primary` for a decline of the primary project, and the reason of the command-quote rule when the words of the owner do not name the project and the action; `pa link --decline` with no name shall decline the project of the pending link question of the chat. (LLD 10.2, 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_103(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_103(_|\()' internal`


R-pa-104: When `pa statusline` prints its line, the line shall be `PA · {nc} critical`, then ` · {p} proposed`, ` · {k} conflict waiting` and ` · {q} question`, each only when its count is above 0; the counts shall be over the common file and the file of the primary project of the chat, else of the registered project whose root holds the `cwd` of the input; `q` shall count the pending questions that this chat can see and that are no conflict questions. (LLD 11.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_104(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_104(_|\()' internal`


R-pa-105: When `PA_HOME` or a store file is missing, `pa statusline` shall print `PA · not set up`; for each other error it shall print `PA · error`; the exit code shall be 0 in each case, and the command shall wait at most 50 ms for a lock. (LLD 11.3, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_105(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_105(_|\()' internal`


R-pa-106: When the owner orders `pa end <id>` with typed words that pass the command-quote rule, the program shall archive the active entry with the owner source id as its source, but a critical entry never without a pop-up answer, and the result shall hold `status` `applied`, `id`, `from` and `to`; for an entry that is not active it shall refuse with `not_active`; a second `pa end` with the same words shall be refused with `quote_used` (the test of the words comes first). (LLD 11.1, 3.1, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_106(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_106(_|\()' internal`


R-pa-107: When the owner types `/pa end D17`, the command `pa end D17` with no `--quote` shall be applied; when the newest typed message is `do not end D17`, or is paste-suspect, the command shall be refused and shall change nothing. (LLD 11.1, 11.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_107(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_107(_|\()' internal`


R-pa-108: When `pa end` names an imported rule or decision that has the import mark, the program shall return `asked` with its review question and shall change nothing else; `pa end` of an imported task shall be applied. (LLD 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_108(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_108(_|\()' internal`


R-pa-109: When the owner orders `pa restore <id>`, the program shall make the archived entry active again after the cap check; it shall refuse with `not_archived` for another status, with `replaced_by:<id>` when an active or proposed entry replaces it, with `conflicts_with:<id>` when it contradicts an active entry, and with `level_full` when its level is full. (LLD 3.1, 3.3, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_109(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_109(_|\()' internal`


R-pa-110: When `pa restore` would make an entry active as critical or in the common file, the program shall return `asked` with the strict question and shall change nothing else; for an imported entry with no applied pop-up answer it shall refuse with `imported`. (LLD 3.2, 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_110(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_110(_|\()' internal`


R-pa-111: When the owner orders `pa confirm <id>` on an entry with a pending question, the program shall apply the first option of that question by the rules of an answer; for a strict first option it shall return `asked`, for a conflict question it shall refuse with `answer_needed`, and for an entry that is not proposed it shall refuse with `not_proposed`. (LLD 4.12, 3.2, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_111(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_111(_|\()' internal`


R-pa-112: When the owner orders `pa reject <id>`, the program shall reject the proposed entry and shall make its pending question `moot`; `pa confirm` and `pa reject` on an entry with the import mark shall return `asked` with its review question and shall change nothing else. (LLD 4.12, 4.10, 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_112(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_112(_|\()' internal`


R-pa-113: When a chat runs `pa done <id>` for a task that is not critical and is active or proposed with no hold, the program shall archive it with `model:<evidence>` as its source; it shall refuse with `not_task` for another kind, with `not_open` for a task that is not open, and with `critical_task` for a critical task. (LLD 3.1, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_113(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_113(_|\()' internal`


R-pa-114: When `pa handoff` runs with no further word, it shall print the reminder line of the per-message block and shall end with exit code 0. (LLD 11.4, 5.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_114(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_114(_|\()' internal`


R-pa-115: When the owner orders `pa set <id> --priority important` or `--priority normal` for an entry that is not critical, the program shall change the priority, and the result shall hold `status` `applied`, `id`, `field`, `old` and `new`; an order that gives an active entry its present value shall be `applied` with `old` equal to `new`, shall use the input of the owner and shall write nothing else; for a proposed entry it shall be refused with `no_change`; for an active critical entry the command shall change no entry before a pop-up answer. (LLD 11.1, G.1, 3.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_115(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_115(_|\()' internal`


R-pa-116: When `pa set` names an entry with the import mark, the program shall return `asked` with its review question and shall change nothing else; when it gets none or more than one of `--priority`, `--scope` and `--project`, it shall end with exit code 2. (LLD 11.1, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_116(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_116(_|\()' internal`


R-pa-117: When the owner orders `pa set <id> --priority critical`, the program shall return `asked` with the critical question, whose options are `Save as critical` and `Keep as it is` for an active entry of a project file, and `All projects, critical` and `Keep as it is` for an active entry of the common file, and shall change nothing before the answer; it shall refuse with `not_allowed` for a handoff note or a guard line, and with `md_unsafe_text` for md-unsafe text. (LLD 3.2, 4.10, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_117(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_117(_|\()' internal`


R-pa-118: When the owner orders `pa set <id> --scope all`, the program shall return `asked` with the `all` question, whose options are `Save for all projects` and `Keep as it is` for an active entry that is not critical, and `All projects, critical` and `Keep as it is` for an active critical entry, and shall move nothing before the pop-up answer; for an entry that is no rule and no decision it shall end with exit code 2. (LLD 10.3, 3.2, 4.10)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_118(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_118(_|\()' internal`


R-pa-119: When the owner orders `pa set <id> --scope project` for an entry of the common file that is not critical, the program shall move it into the file of the primary project of the chat, and the result shall hold `new_id`; for an active critical entry the command shall move nothing before a pop-up answer. (LLD 10.3, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_119(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_119(_|\()' internal`


R-pa-120: When the owner orders `pa set <id> --project <PREFIX>`, the words of the owner shall name the project by its name or its prefix and shall hold the action `move`; the program shall refuse the move with `duplicate:<id>` or `conflicts_with:<id>` when the target file has such an entry, and with `demote_first` for an active critical entry of a project file; for an active critical entry of the common file the command shall move nothing before a pop-up answer. (LLD 10.3, 11.1, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_120(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_120(_|\()' internal`


R-pa-121: When the program asks the `leave_critical` question for `pa set --priority important`, `pa set --priority normal` or `pa end` of an active critical entry, or for `pa set --scope project` or `pa set --project` of an active critical entry of the common file, the text shall name the entry, the project, the change and the md file that the entry leaves, and for a move also the md file of the target project, the options shall be `Yes, change it` and `Keep as it is`, and the command shall return `asked`. (LLD 3.2, 4.10)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_121(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_121(_|\()' internal`


R-pa-122: When the owner picks `Yes, change it` in the pop-up, the program shall make the change that the question names, and in mode `live` the line of the entry shall be out of the md file that the question names when the command returns; an entry that moves shall stay critical in the target project after the `PROJECT_MD_MAX` check; an entry of the common file that becomes important or normal shall pass the `COMMON_MAX` check; `Keep as it is` shall change nothing; a typed answer for `Yes, change it` shall be refused with `question_not_shown`. (LLD 4.12, 4.11, 10.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_122(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_122(_|\()' internal`


R-pa-123: When the old entry of a conflict is an active critical entry, the program shall apply `Use new` only from a pop-up answer. (LLD 4.11)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_123(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_123(_|\()' internal`


R-pa-124: When the program stores a new entry (a save, a handoff note, a guard line), the entry shall get the next number above each number of the file and above its `num_floor`, if it has one; the common file shall have no floor, and a project file with no import shall have none until an import sets it, so the first entry of such a file is `D1`. (LLD 2.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_124(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_124(_|\()' internal`


R-pa-125: When the import puts 2 ledgers with one root into one project file, it shall import first the ledger whose header root is that root; a line of each other ledger shall get a new number, and `import_map` shall hold the pair of the old and the new id. (LLD 12.5, 2.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_125(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_125(_|\()' internal`


R-pa-126: When the import sets `num_floor`, the value shall be the highest number of the ledgers of the project plus 1,000 and never lower than before; the import shall store the hash of each imported ledger line in `import_seen`, in the transaction that imports the line. (LLD 2.2, 12.5)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_126(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_126(_|\()' internal`


R-pa-127: When `pa migrate run --delta` runs in a chat, the program shall refuse it with `in_chat`; with no finished import it shall refuse it with `wrong_stage`; a ledger line whose hash is in `import_seen` shall change nothing, and a second run with no new line shall change no entry; a ledger that changes during the read shall be read again, two times at most, else the run shall end with `ledger_busy`. (LLD 12.5, 11.5, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_127(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_127(_|\()' internal`


R-pa-128: When the delta finds, in an imported ledger, a line with no import, it shall make a new entry with the mark `[imported, not reviewed]` and the number of the line; if another entry has that number, then the line shall get the next number above `num_floor` and above each number of the file, `import_map` shall hold the pair and the output shall list it as `number_taken`; the output shall list the counts, the ids of the new rules and each line that is gone from the ledger. (LLD 12.5, 2.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_128(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_128(_|\()' internal`


R-pa-129: When the delta finds a line whose hash is new and whose form, kind, text and why are the same after the mapping, it shall store only the hash and the raw line; when the line is now `SUPERSEDED` or `RESOLVED` and the owner did not act on its entry, it shall archive the entry with the import source of that form. (LLD 12.5, 12.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_129(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_129(_|\()' internal`


R-pa-130: When the delta finds a line whose text, why or kind changed, and the owner did not act on its entry, it shall make a new entry with a new number, shall archive the old entry with a `replaces` link, and `import_map` shall name the new entry for that line. (LLD 12.5)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_130(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_130(_|\()' internal`


R-pa-131: When the delta finds a line that is now `SUPERSEDED` or `RESOLVED`, and the owner acted on its entry, it shall archive nothing and shall ask a `review` question; an entry that only a `review_rest` answer kept shall count as an entry with no act of the owner. (LLD 12.5)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_131(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_131(_|\()' internal`


R-pa-132: When the owner runs `pa migrate plan --leave-out <key>`, each later plan shall keep that ledger out; `pa migrate run --delta --plan <sha>` shall import a new ledger also when a hook already made its project file: it shall set `num_floor` first, a line whose number is taken shall get the next number above `num_floor` and above each number of the file, `import_map` shall hold the pair and the output shall list it as `number_taken`; the command shall refuse with `plan_stale` only when the root, the prefix or the left-out state of a ledger changed since the plan. (LLD 12.5, 2.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_132(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_132(_|\()' internal`


R-pa-133: While a ledger has no import and is not left out, `pa migrate status` shall show `switch_ready` false, and a refusal for it shall have the reason `new_ledger` with the keys of those ledgers. (LLD 12.5, 12.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_133(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_133(_|\()' internal`


R-pa-134: When a drain finds the mode `capture`, it shall claim no distill job, shall set each waiting distill job to `dropped` and shall log one `job_drop` line for each; a distill job that runs when the mode changes to `capture` shall make no further call; a hook shall queue no distill job in mode `capture`. (LLD 7.2, 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_134(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_134(_|\()' internal`


R-pa-135: When a drain runs a job, it shall take the chat, the project and the transcript of the job only from the stored job, and never from the environment of the process that started the drain. (LLD 7.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_135(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_135(_|\()' internal`


R-pa-136: When `pa uninstall` runs with no `--purge` and no `--remove-md`, the program shall open no store file, and it shall write the mode `capture` also over a `config.json` that is damaged. (LLD 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_136(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_136(_|\()' internal`


R-pa-137: While `install.json` has the state `live` or `switching`, `pa install --capture` shall be refused with `already_live` and shall change nothing. (LLD 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_137(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_137(_|\()' internal`


R-pa-138: When `pa install --capture` prints the restart list, the list shall hold each interactive main chat whose file changed in the last 30 days and whose session did not end, with the project name, the chat title or the first 60 bytes of the masked first words of the owner, the idle time and the reason; the chats that are idle for more than 24 hours shall be in a second part `may still be open`; the program shall restart no chat. (LLD 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_138(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_138(_|\()' internal`


R-pa-139: When the launchd job runs `pa nightly` with no flag, the program shall run its steps; when one step has an error, the program shall log the error and shall still run the next step. (LLD G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_139(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_139(_|\()' internal`


R-pa-140: When the night job runs, it shall copy every store file into one set `backups/<ts>/` and shall keep 14 sets (R-pa-193 names the case in which it keeps more and purges nothing); after a good backup it shall set the words of the owner inputs that are older than 30 days to empty (R-pa-192 names the words that stay longer) and shall delete the `compact_marks` rows that are older than 30 days; with `--no-backup`, or after a backup that failed, it shall purge nothing. (LLD G.1, 1.3, 2.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_140(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_140(_|\()' internal`


R-pa-141: When the night job cleans the questions, it shall set the chain of a pending question of a dead chat to no chat, shall make the `link` and `linked_full` questions of a dead chat `moot`, and shall make a conflict question `moot` when its old entry, followed through `moved_to`, is no longer active or proposed. (LLD 4.10, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_141(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_141(_|\()' internal`


R-pa-142: When a gate 2 checker is configured, the night job shall start it as its last step; with none configured it shall start nothing and shall log no error for it. (LLD G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_142(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_142(_|\()' internal`


R-pa-143: When `pa doctor` runs, its checks for Ollama and for the flags of the distiller call shall no longer be `skipped`: the first shall say if Ollama answers, and the second shall fail when the flags of the design do not keep the distiller call apart from the settings of the owner; `pa doctor` shall warn while `weekly_limit_tokens` is not set, and shall report `pane: not available`. (LLD G.1, 7.6, 11.4, Appendix C)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_143(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_143(_|\()' internal`


R-pa-144: When `pa doctor` finds the state `live` with a `config.json` that is missing, damaged or in mode `capture`, it shall fail with `mode_mismatch`; in each `switching` state it shall fail with `switch_open`; it shall also fail when a 0.25 entry is in `settings.json` in the state `live`; each of the 3 messages shall name the command that repairs the state. (LLD 5.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_144(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_144(_|\()' internal`


R-pa-145: When `install.json` has the state `live` and `config.json` is missing, damaged or in mode `capture`, the SessionStart hook of an interactive main chat shall print no entry and only the line `Plot Armor is off: its config file is missing or damaged. Tell the owner to run in a terminal: pa install --switch`, shall log `mode_mismatch`, and shall make this check before the config file is made again. (LLD 5.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_145(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_145(_|\()' internal`


R-pa-146: When `install.json` has the state `switching` and the mode is `live`, the start block shall have this line after its header: `The switch is not finished: the old and the new system both give rules. Tell the owner to run in a terminal: pa install --switch`; with the mode `capture` the hook shall print nothing. (LLD 5.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_146(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_146(_|\()' internal`


R-pa-147: When a hook cannot get the write lock in its wait time (40 ms for the prompt hook and the tool hooks, 200 ms for the start, compact and end hooks), it shall write all records of that run to one spool file, shall log `spool_write` and shall still print its output, but a SessionStart hook whose project, chain or session row does not exist yet shall print nothing, and the first prompt hook of that session shall print the start block; the next `pa` process that gets the lock shall write each record one time. (LLD 1.2, 2.1, Appendix D)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_147(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_147(_|\()' internal`


R-pa-148: If a hook cannot open the common file for another reason than a lock, then it shall write the records of that run to one spool file in the same way, shall log the error and shall print no block; the PreToolUse hook shall still print the deny of a guard pattern; at the replay a typed record shall become an input of the owner only by the tests of LLD 4.3. (LLD 1.2, 2.1, 11.5)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_148(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_148(_|\()' internal`


R-pa-149: When a command asks an `operation` question, the question shall be in the common file with the text `Plot Armor: {op_text} Proceed?` and the options `Proceed` and `Do not proceed`, its chain shall be the chat of the command, or no chat for a command outside a chat; the chat of that chain shall see it whatever its projects are, and each chat shall see it when the chain is empty or dead; the command shall return `asked`; the program shall apply `Proceed` only from a pop-up answer. (LLD 15.3, 4.10, 4.11)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_149(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_149(_|\()' internal`


R-pa-150: When a command runs with `--confirm <qid>`, the program shall refuse it with `op_not_confirmed` unless that question has an applied `Proceed` answer that is less than 30 minutes old and is for the same operation text; the log shall get one `operation` line with the result `asked`, `run` or `refused`. (LLD 15.3, Appendix D)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_150(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_150(_|\()' internal`


R-pa-151: When the night job checks the receipts of the last 24 hours, a receipt shall count as delivered when its marker is in an attachment record of the type `hook_additional_context` of a SessionStart or UserPromptSubmit hook in the transcripts of the chat, within 60 s after the receipt; the log shall get one `delivery_check` line for each receipt. (LLD 5.6, Appendix D)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_151(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_151(_|\()' internal`


R-pa-152: When the program writes a view, the file `views/<project_key>/decisions.md` shall have the mode 0400, the 2 header lines of the design and ids with no prefix; it shall hold the active entries and the proposed entries with no hold of the kinds rule, decision and task as `act` lines, archived entries with a successor as `sup` lines and each other archived entry as a `res` line, with the reason of its end before ` | was: ` and, after it, the tag of its kind, its text and its ` | why: ` part; it shall leave out dead ends, handoff notes, entries of the common file and rejected entries, and shall log `view_skipped` for an entry whose line the 0.25 reader would take as malformed or would read back with another value. (LLD 12.6)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_152(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_152(_|\()' internal`


R-pa-153: When `pa migrate plan` lists the active projects, a project shall be active when it has a `sessions` row of an interactive main chat of the last 30 days, or when a main chat file under the Claude projects folder changed in the last 30 days, holds a typed record of the owner from an interactive entry point and has a cwd that resolves to the project root, also when the chat is older than the capture install; a project whose root folder is gone shall never be active. (LLD 12.4, 12.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_153(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_153(_|\()' internal`


R-pa-154: When the owner runs `pa migrate review`, the program shall first take the pending `review` and `review_level` questions of the project that the chat can see, shall then make new `review` questions up to 10 in all, and shall print one batch as JSON with `batch`, `total`, `meter` and, for each question, `qid`, `tag`, `entry`, `kind`, `text`, `why`, `proposed` and `options`. (LLD 12.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_154(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_154(_|\()' internal`


R-pa-155: When the review makes its questions, it shall take the active projects by their number of chats, most first, and in a project only the imported rules that are active or proposed; `proposed` shall be the default priority of the entry or null; `--project` shall limit the batch to one project. (LLD 12.4, 4.9)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_155(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_155(_|\()' internal`


R-pa-156: When the owner answers `All projects` to a `review_level` question, the program shall move the entry into the common file by the rules of a merge, with the answered priority, the status active and the cap check of that level; `Only this project` shall change nothing; the program shall ask the `review_level` question after a `Critical`, `Important` or `Normal` answer, for an entry that is a merge candidate. (LLD 12.4, 4.12, 10.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_156(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_156(_|\()' internal`


R-pa-157: When the owner runs `pa migrate review --rest`, the program shall make one `review_rest` question for the imported rules and decisions of the project that are still proposed and have no `review` answer, without the new entry of a changed line whose own `review` question waits while the entry that it replaces is still active or proposed, with their number in the text and the options `Keep them`, `Show me the list` and `Not now`; a refusal in an active project shall have the reason `hard_words_first` and the count of the rules that the owner must read first. (LLD 12.4, 4.10)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_157(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_157(_|\()' internal`


R-pa-158: When the set of entries changed between the question and the answer `Keep them`, the program shall apply nothing, shall make the question `moot` and shall print a new one; the program shall apply `Keep them` only from a pop-up answer, and `Show me the list` shall list the entries and change none. (LLD 12.4, 4.11, 4.12)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_158(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_158(_|\()' internal`


R-pa-159: When the owner runs `pa migrate status`, the program shall print JSON with `ledgers`, `rules_total`, `rules_reviewed`, `active_projects_unreviewed` and `switch_ready`; `switch_ready` shall be true only when, in each active project, each imported rule has a `review` answer or a change by a command of the owner, is named by an applied `review_rest` answer or is archived, no `review` or `review_level` question of it is pending, and no new ledger is open; before the capture install and one finished import it shall be false. (LLD 12.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_159(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_159(_|\()' internal`


R-pa-160: When the owner runs `pa install --switch` with no `--confirm`, the program shall test the switch condition, shall refuse with `unreviewed_rules` or `new_ledger` when it is false, and else shall ask its `operation` question, which names the number of 0.25 entries and of md files, and shall return `asked`; it shall change no setting and no mode. (LLD 15.2, 15.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_160(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_160(_|\()' internal`


R-pa-161: When the owner runs `pa install --switch --dry-run`, the program shall print the delta counts, the settings diff, the md files and the restart list and shall write nothing; `pa install --switch --confirm <qid>` in a chat shall be refused with `in_chat`. (LLD 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_161(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_161(_|\()' internal`


R-pa-162: When `pa install --switch --confirm <qid>` runs in a terminal, the program shall make its checks in this order: `wrong_stage`, `rollback_open`, `in_chat`, `unreviewed_rules`, `new_ledger`, `op_not_confirmed`, `doctor_failed`; it shall then run the delta and make each check again, and a new rule or a new `review` question of an active project shall give `unreviewed_rules`. (LLD 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_162(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_162(_|\()' internal`


R-pa-163: When a switch is refused, the program shall change no setting and no mode, shall put the state of `install.json` back to `capture` and shall not consume the answer; the entries of the delta shall stay. (LLD 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_163(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_163(_|\()' internal`


R-pa-164: When the checks of a switch pass, the program shall back up `settings.json`, `config.json` and the store files, shall then write `install.json` with the state `switching`, `switched_at`, the backup paths, the 0.25 entries to remove and `status_line_before`, shall then set the mode `live`, and shall then consume the answer. (LLD 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_164(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_164(_|\()' internal`


R-pa-165: When the switch writes `settings.json`, it shall remove only the entries whose command holds `postcompact-inject.py`, `precompact-handoff.py`, `handoff-nudge.py`, `auto-recall.py` or `recall.py session-end`, shall keep each other handler, shall set the status line to `pa statusline` when `settings.json` has no `statusLine`, and shall keep a `statusLine` of another program and say so in its output; if `settings.json` changes during the write, then the program shall start the write again, 3 times at most, and then stop with the error `settings_changed`, exit code 1 and the state `switching`. (LLD 15.2, 11.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_165(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_165(_|\()' internal`


R-pa-166: When the switch has written the settings, it shall run md sync for each file with critical entries and shall list a file that cannot be written without a stop, shall set the state `live`, shall run `pa doctor`, and shall print the settings diff, the restart list and the launchd jobs of 0.25 that exist; a chat that started after the capture install shall be in the restart list with the reason that it has both hook sets. (LLD 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_166(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_166(_|\()' internal`


R-pa-167: When `install.json` has the state `live` and `config.json` is missing, damaged or in mode `capture`, `pa install --switch` in a terminal shall move a damaged file aside, shall make the file again with the values of the newest backup that can be read, shall set the mode `live`, shall list each key that has a default value and shall ask no question; in a chat it shall be refused with `in_chat`; with the state `live` and the mode `live` it shall be refused with `already_live`. (LLD 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_167(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_167(_|\()' internal`


R-pa-168: If a switch was killed before live mode was set, then the next run shall start again at the checks, shall need a valid answer and shall leave out only the doctor check `switch_open`; after live mode was set, the run in a terminal shall first run the delta, and new questions of the delta shall not stop it; in a chat the run shall be refused with `in_chat`. (LLD 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_168(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_168(_|\()' internal`


R-pa-169: When `pa uninstall` runs after a switch, the program shall add the recorded 0.25 entries again under their event and matcher and shall add no entry two times, shall put back the status line of before only if the present one is still the `pa` one, shall write the mode `capture`, and shall remove `commands/pa.md`, the launchd job and `install.json`; it shall work from the states `switching` and `live`. (LLD 15.2, 11.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_169(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_169(_|\()' internal`


R-pa-170: When `pa uninstall --remove-md` or `pa uninstall --purge` runs with no `--confirm`, the program shall ask an `operation` question of its own and return `asked`; with `--confirm` in a chat it shall be refused with `in_chat`; `--remove-md` shall take the markers, the heading and the marked lines out of the md files, shall keep the lines that the owner wrote in a section, and shall change no other byte; `--purge` shall also move each night set to `backups/purged-<ts>/`, which is no night set. (LLD 15.2, 15.3, 12.7)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_170(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_170(_|\()' internal`


R-pa-171: When the alert comes, the program shall make the `usage` question one time, with the share in its text and the options `Show me the numbers` and `Not now`, the status line shall get the part ` · distiller {x}% of week`, and the log shall get one `usage_alert` line; the program shall drop no job and shall not change the cap. (LLD 7.6, 4.10, 11.3, Appendix D)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_171(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_171(_|\()' internal`


R-pa-172: When the owner answers `Show me the numbers`, the result shall give the numbers of the distiller for each day since the switch; after the first 7 cap days after the switch the program shall make no alert. (LLD 4.12, 7.6)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_172(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_172(_|\()' internal`


R-pa-173: When `pa migrate rollback` runs with no `--confirm`, the program shall ask its `operation` question, which lists the ledgers and the number of lines for each, shall return `asked` and shall change no ledger. (LLD 12.7, 15.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_173(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_173(_|\()' internal`


R-pa-174: When the rollback counts the lines of a ledger, it shall plan one `act` line for each rule, decision or task that was made or replaced under 1.0 and is active, and one `res` line and one `act` line `D<n> no longer holds: <text>` for each imported or added line whose entry is no longer active; an active entry of the common file that was made under 1.0 shall go into the ledger of each active project; a project with more than one ledger shall get each new line in each of them, a closing line only in a ledger that holds the old line, and the output shall name the projects that do not get it. (LLD 12.7)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_174(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_174(_|\()' internal`


R-pa-175: When `pa migrate rollback --confirm <qid>` runs in a terminal, the program shall write `migrate/rollback.json` and consume the answer, shall back up each ledger before its write, and shall give a line of the project file its own number if the ledger does not use it and each other line the next number above each number of the ledger and of the project file; `import_map` and `import_seen` shall hold each added line. (LLD 12.7)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_175(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_175(_|\()' internal`


R-pa-176: If a ledger stays locked for 310 s, then the rollback shall finish the other ledgers, end with `ledger_busy` and leave Plot Armor live; `--confirm` in a chat shall be refused with `in_chat`; a project with rules, decisions or tasks and no ledger shall get a new ledger with its header line. (LLD 12.7, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_176(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_176(_|\()' internal`


R-pa-177: When the rollback has written the ledger lines, it shall run `pa uninstall`, shall then add the lines of the entries that a chat saved in the meantime, shall clear the latch `migrate_done` and shall close `rollback.json`; if the second pass meets `ledger_busy`, then the output and `pa migrate status` shall show `rollback_open`; the store files shall stay unless `--purge` has its own `operation` answer, and this `--purge` shall first move each night set to `backups/purged-<ts>/`. (LLD 12.7, 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_177(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_177(_|\()' internal`


R-pa-178: When `pa migrate rollback --resume` runs more than 24 hours after the answer, the program shall refuse it with `op_not_confirmed`; `--resume` and `--cancel` in a chat shall be refused with `in_chat`; `--cancel` shall delete the planned pairs, shall keep the added lines as known lines, and its output shall say which system is live. (LLD 12.7, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_178(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_178(_|\()' internal`


R-pa-179: When the rehearsal of the switch runs, the script shall work only on copies in a temp folder, shall do the switch with a kill between each two steps, shall finish each killed run with a second run, and shall fail when a state has no memory system active. (LLD 15.2, 13)
  - Check: `python3 tools/pa/test_rehearsal_switch.py`


R-pa-180: When the words of the owner hold a word that is no phrase of the command, not the id of the target, not the name or the prefix of the project, and not in the short list of LLD 11.1 test 3b (for `end`, `restore`, `confirm` and `reject`: `yes`, `ok`, `okay`, `please`, `now`, `thanks`, `the`, `entry`, `rule`, `decision`, `task`, `it`), the rule shall refuse with `ambiguous_owner_words` and shall say: type the command alone, for example `end D17`; for `reject` the words shall hold exactly one of `reject`, `don't save`, `do not save` and `discard`, with or without `no`, and no `don't` outside `don't save`, so `don't reject D17`, `don't touch D17` and `no, D17` reject nothing; for `link --decline` the words shall hold exactly one phrase of the command; a bare number with only `yes`, `ok` or `okay` shall confirm nothing; each of these refusals shall have the same reason and the same sentence; the required test cases of 11.1 shall pass. (LLD 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_180(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_180(_|\()' internal`

R-pa-181: When an answer moves an entry, the result shall hold the old id as `entry_id` and the new id as `new_id`; an answer that moves no entry shall hold no `new_id`. (LLD G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_181(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_181(_|\()' internal`

R-pa-182: When the free-text answer of a pop-up is over 2,000 bytes or over 30 lines, or an input of the owner holds the fixed first line of a handoff prompt with another letter case or other white space, the program shall treat that input as pasted text; `pa save` shall take no quote of a rule from it, and `pa answer` shall refuse it with `quote_in_paste` and shall leave the question pending; an answer that is a label of the pop-up shall never count as pasted text; a typed input that holds that line in any letter case or white space shall bring no handoff reminder. (LLD 4.3, 4.11, 5.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_182(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_182(_|\()' internal`

R-pa-183: When `pa set --scope project` or `pa set --project` moves an entry that still has a reason for a question, the new entry shall get a new question for that reason, and the pending question of the old entry shall become `moot`. (LLD 10.3, 4.10)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_183(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_183(_|\()' internal`

R-pa-184: When a command of the command-quote rule reads the words of the owner, an entry number, an action phrase or a list N word shall not count only if the whole of it lies inside one match of the project name; a name or a prefix that has no word outside the class of LLD 11.1 (numbers, entry ids, action phrases, list N words, words of the list of test 3b), and a name that holds a list N word or a phrase of the rows `reject` or `link --decline`, shall not count as the name or the prefix of the project; words of more than 2,000 bytes shall be refused with `owner_words_too_long`. (LLD 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_184(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_184(_|\()' internal`

R-pa-185: When `config.json` holds a `mode` that is not exactly the JSON string `live`, or holds none, the program shall act as in the mode `capture`. (LLD 15.2, G.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_185(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_185(_|\()' internal`

R-pa-186: When the level sweep ends, the night job shall log one line `level_sweep` with the number of pairs, also for 0 pairs; `pa doctor` shall report the number of the newest such line as the `level_duplicate` count, and, while the log holds no such line, the number of `level_duplicate` lines; a pair of a critical entry of a project and an entry of the common file that is not critical shall have `kept_critical` true in its `level_duplicate` line and shall count in neither number; the check shall never fail. (LLD 4.7, 10.3, Appendix D, G.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_186(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_186(_|\()' internal`

R-pa-187: When an md file that `pa save` or a start block reads cannot be read, is no regular file or is over 1,000,000 bytes, the program shall go on, shall take that file as a file with no lines and shall log `md_not_read`; when a write of md sync would make a file of more than 1,000,000 bytes, md sync shall write nothing and shall set the state `write_failed`. (LLD 4.7, 5.2, 10.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_187(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_187(_|\()' internal`

R-pa-188: When `pa link`, `pa link --decline` or `pa set --project` reads the words of the owner, a match of the name or the prefix of the project shall count only directly after `to` or `into`, for `pa link --decline` also after `from`, for `pa link` and `pa link --decline` also after an action phrase of the command, or directly after another match that counts, where the words `the` and `project` before the match are left out; a project that was registered at or after the time of the message (`owner_inputs.ts`) shall have no name and no prefix for it; a name that is also the name or the prefix of another project shall not count, so the words must hold the prefix; a prefix that is also the name of another project shall not count, so the owner answers the `link` question for a link; the own name of a project shall not count as the name of another project in this test; with no match that counts the program shall refuse with `quote_not_owner_command`. (LLD 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_188(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_188(_|\()' internal`

R-pa-189: When a command of the command-quote rule has `--quote`, the program shall look up the quote (2 to 300 bytes) in the last 10 confirmed owner inputs of the chain, newest first, and shall take the full words of the newest match; it shall refuse with `quote_not_found` when there is no match, and with `quote_in_paste` when the newest match is paste-suspect; with and without `--quote`, words for an entry of a project outside the scope set of the chat shall hold the prefix of that project, else the program shall refuse with `ambiguous_owner_words`. (LLD 11.1, 4.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_189(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_189(_|\()' internal`

R-pa-190: When the program makes a question for an entry that is not critical, the list `Also replaces` shall hold no active critical entry of a project. (LLD 4.7, 10.3)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_190(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_190(_|\()' internal`

R-pa-191: When the import or the delta reads a `RESOLVED` line, it shall take the part after ` | was: ` as the old text and the part before it as the reason in `status_source`; for a `RESOLVED` and a `SUPERSEDED` line, a tag at the start of the old text shall give the kind and shall not be in the text of the entry, and the part after the first ` | why: ` of the old text shall be the why. (LLD 12.3, B.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_191(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_191(_|\()' internal`

R-pa-192: When the night job purges, it shall keep the words of an owner input that is older than 30 days and not older than 90 days while an interactive session of the same chat has a transcript with 1,000 bytes or more after `distill_off`, in each mode; a session whose transcript is gone shall keep no words; it shall set the words of each input that is older than 90 days to empty; when it empties words that the distiller perhaps did not read (older than 90 days with such a transcript, or an interactive session of the chat whose transcript is gone), it shall log one line `owner_words_unread` with the number of these rows. (LLD G.1, 7.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_192(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_192(_|\()' internal`

R-pa-193: When the program makes a store file, it shall write the real time as `made_at` into its `meta`; when a kept night set holds a store file, also the common file, that is not in `stores/`, or that has a later `made_at` there than in the set (a file with no row counts as older than each file with a row, and two files with no row count as equal), the backup step shall make the new set, shall log an error that names the file and the newest set that holds the lost file, and shall remove no old set, and the night job shall purge nothing; when the lost file is back from a copy, or each set that holds it was moved out of `backups/`, the next run shall remove old sets and purge as before; after `--purge` the next night job has no such error. (LLD G.1, 2.1, 15.2)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_193(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_193(_|\()' internal`

R-pa-194: When `pa handoff write` makes or changes a note, the row of its entry in the word index shall hold the new text in the same transaction, so that `pa brief` finds an open note by its new words and not by its old words; a changed text shall also delete the vector of the entry. (LLD 6.2, 4.4)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_194(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_194(_|\()' internal`

R-pa-195: When `pa link`, `pa link --decline` or `pa set --project` reads the words of the owner, a match of the name or the prefix of the project that lies inside a longer `has_word` match of the name or the prefix of another registered project shall not count, so with the projects `scrap` and `scrap.it` the words `link scrap.it` shall order no link of `scrap`; with no match that counts the program shall refuse with `quote_not_owner_command`. (LLD 11.1)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_195(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_195(_|\()' internal`

R-pa-196: When a typed answer or a free-text answer to a `link` or a `linked_full` question holds the name or the prefix of another registered project in a match that lies neither inside a match of the name or the prefix of the project of the question nor inside a matched phrase of the option, the program shall refuse the answer with `ambiguous_owner_words` and shall change no role; with the projects `scrap` and `scrap.it` the words `link scrap.it` shall not answer the `link` question about `scrap`; an answer that is a label of the pop-up shall not get this test. (LLD 4.11)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_196(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_196(_|\()' internal`

R-pa-197: When the delta, or an answer to a `review` question of the delta that keeps the new entry, archives the old entry of a changed line (R-pa-130, R-pa-31), and that entry is the old entry of an open conflict in the same file, it shall run the detected test of LLD 4.6 between each held entry and the new entry in the same transaction, if the new entry is a rule or a decision and is active or proposed; on a hit it shall make a new conflict of the two entries and a conflict question for the held entry, and the hold shall stay; with no hit the held entry shall get a question for the reasons that stay, else its hold shall end. (LLD 12.5, 4.10, 4.6)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_197(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_197(_|\()' internal`

R-pa-198: When the delta makes a `review` question for a new entry that takes the place of an entry of the owner, the question shall name each entry that the answer archives, with its id and its full text; when the full texts do not fit in a strict question (1,300 bytes), the last entries shall be named by their id only, and no text shall be cut; if the entry to archive is another one at the time of an answer that keeps the new entry, the program shall change no entry, shall make the question `moot` and shall print a new one that names the entry of now. (LLD 12.5, 4.10)
  - Check: `go test ./internal/... -count=1 -run 'R_pa_198(_|$)'`
  - Check: `grep -rqE 'func TestR_pa_198(_|\()' internal`

## Test plan
Each requirement has at least one test with its id in the test name, for example `TestR_pa_3_AuthorCannotClose`. The tests of a work also cover the sections in brackets.

## Decisions
ADR-0019 to ADR-0024. Not here: the tools of gates 1 to 3, the review pass by a model, and the pane (S10).
