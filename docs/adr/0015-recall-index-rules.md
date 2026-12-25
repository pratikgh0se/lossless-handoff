# ADR-0015: Rules for the recall index, the search and the brief

Status: proposed | Date: 2026-12-25

## Context
Stage S6 builds the search of old chats (`pa recall`, `pa open`) and the brief for a subagent (`pa brief`). The LLD fixes the commands and the file layout. A check against the code found places where the LLD is silent or cannot work as written:

1. The LLD does not say what happens to the stored text when a chat file is deleted.
2. The embed call accepts any address in `PA_EMBED_URL`. With S6 it also sends chat text and searches.
3. `pa brief` stops at 4,000 bytes. The critical entries alone can be larger, and nothing says that some are missing.
4. An index job has no session, but the queue key of 7.7 needs one. A full queue would let an index job push out a distill job.
5. The word index of the entries (`entries_fts`) is written by the import only, so a saved entry is not found.
6. Scope, time limits, output cuts and reason words are not exact enough for a test.

## Drivers
- No loss of chat text without the owner's choice, and no chat text to another machine.
- A missing rule or a missing meaning search must be visible.
- The owner's work comes first: no index job blocks a hook, a save or a distill job.
- No new dependency and no change to the tables.

## Options
Text of a deleted chat file:
- **T1. Keep it.** Nothing is lost. The files grow with no limit, and it is a second store of private text (secrets are masked, names and plans are not) with no backup.
- **T2. Delete it.** Small files, and nothing is kept longer than the chat program keeps it. The search forgets each chat for good.

Address of the model service:
- **A1. This Mac only.** A wrong variable sends nothing. A remote service needs a code change.
- **A2. Any address.** A remote service works at once. One wrong variable sends chat text away with no warning.

Critical entries that do not fit in the brief:
- **C1. A count line.** The loss is visible. One more output line, and the subagent still misses the rules.
- **C2. No line.** The output is as designed. Nobody sees the loss.

## Outcome
T1, A1 and C1. The owner chose each one on 2026-12-25.

The other rules (LLD 2.4, 4.4, 7.6, 7.7, 9.1 to 9.4, 9.6 to 9.8, J.4, J.5):
- An index job has the key (type, project). It joins a waiting job of its key. In a full queue a new one is dropped itself, with one log line.
- `index_words` commits parts of at most 2,000 lines and tests its limit after a part, so each run moves on. The meaning index fills over several nights, the newest chat first.
- A save writes the word index row of its entry in the same transaction. `embed_entries` builds this index again in each run.
- Each line of the brief keeps the marks of 5.2, so a subagent also sees `[imported, not reviewed]`.
- The reason words for a missing meaning search are one fixed list.

Known cost:
- About 270 MB for a project with 42,000 messages (measured on made-up data).
- The first full meaning index takes 3 to 8 nights for 42,000 chunks (computed from an assumed rate).
- After 30 minutes with no call, the first search can fall back to words only while the model loads.
- The bytes after 15,000 of a message can be read only in the chat file.

The strongest argument against: the index becomes the only copy of old private text, on a disk with no backup of it.

## Confirmation
- The hidden tests of the works s6a-word-recall and s6b-meaning-recall, and each released suite.
- Not proved by a test: the speed with the real model, and the number of nights of the first build. The live health check measures both.
