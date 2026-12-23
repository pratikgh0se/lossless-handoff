# ADR-0012: Try a chat part again when the model gives no answer

Status: proposed | Date: 2026-12-23

## Context
The distiller reads each chat part with a small model. In the design of today, 2 failed calls of any kind skip the part for good (LLD 7.7). A usage limit or a lost network counts as a failed call. So an outage loses rules and decisions that nobody can see are lost.

A second fault is in the code: the limit of 1 MiB on the output of the model program never worked.

## Drivers
- A chat part must not be lost because the model could not be reached.
- One outage must not cost many calls, and one stuck part must not stop other chats.
- No new store column, no timer and no reading of error texts.

## Options
- **A. Keep the rule.** No work and no new path. An outage of 2 calls loses the part.
- **B. Always wait until the next midnight.** Simple: no steps. A short outage delays the part by up to a day.
- **C. Wait 15 min, 1 h, 4 h, then each midnight; give up after 7 days and at least 5 tries.** Fast after a short outage. It adds a second failure path with a schedule.

## Outcome
Option C, chosen by the owner on 2026-12-22 ("Retry later"). Details in LLD 7.7:
- "No answer" is a failed call with no output tokens in the envelope, or with no envelope. This includes a timeout, and a program that starts but always fails with no envelope (an option that an update changed, a lost login). A bad answer still skips after 2.
- If no model program is found, nothing is tried and nothing is counted, as today.
- After one no answer, that run starts no more distiller calls. The other chats wait for the next run.
- A waiting part comes after the parts of other chats.
- The give-up skips only the part of the last call. The rest of the chat gets a new job.
- More than 1 MiB of output is a bad answer, and the limit is repaired.

Known cost: a part that always times out is tried for 7 days (about 10 calls), and the later parts of that chat wait for it. A try runs only when a chat hook or the nightly job starts a run, so nothing is tried while the Mac is off. The skip after 2 bad answers does not change: it still jumps to the end of the window, also over parts that no call read. That is a separate follow-up. The strongest argument against option C: no live data shows how often an outage happens, so option B could be enough.

## Confirmation
- `TestF41OutputLimit` and the hidden tests `run_f41.py 2` of the work f41-model-retry.
- Not proved yet: what the real program prints at a usage limit. In the chat files of one Mac, all 1,006 API errors have 0 output tokens. The first live run must confirm it.
