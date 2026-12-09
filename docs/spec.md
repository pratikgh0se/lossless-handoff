# Handoff hooks: behaviour contract

This is the behaviour contract the code-blind tests are written from: the tests are derived from this document, not from the code. Acceptance criteria (AC) numbers are stable; later sections amend earlier ones and say so. Paths are relative to this repository (`hooks/`, `install.sh`); the hooks install to `~/.claude/hooks/`. References to "the compact plugin" are to a separate optional Claude Code plugin that is not part of this repository.

Scope: `precompact-handoff.py` (PreCompact; its code is in the folder `hooks/lossless_handoff/`, see `docs/architecture.md`) and `postcompact-inject.py` (SessionStart, matcher `compact`).
Installed at `~/.claude/hooks/`; byte-identical repo copies in `hooks/`. Tests target either copy by path.
Freshness rule source of truth: the compact plugin spec F33.4 (restated in section 4 and AC 5-11).
This spec is written for a code-blind tester: it describes behaviour only.

**Named constant (single place to change if the directory moves):**
`HANDOFFS_DIR = $HOME/.local/state/claude-handoffs` (moved 2026-10-15: Claude Code denies model writes under `~/.claude/` as sensitive files; see the compact plugin spec F33.12). Every other mention of the handoffs directory in this document means `$HANDOFFS_DIR`; tests should define it once.

## 1. Purpose

Before Claude Code compacts a session, write a deterministic handoff file so the post-compaction session can recover its working state.
`precompact-handoff.py` writes it. `postcompact-inject.py` feeds `<sid>-latest.md` back as `additionalContext` on the post-compact SessionStart.
Both are best-effort and must never block or fail compaction: they always exit 0.

Registration (`~/.claude/settings.json`): `hooks.PreCompact[0].hooks[0]` = `python3 ~/.claude/hooks/precompact-handoff.py`, timeout 90 s.
`hooks.SessionStart[]` entry with `matcher: "compact"` = `python3 ~/.claude/hooks/postcompact-inject.py`, timeout 10 s.
(settings.json stores absolute paths; the repo copy stores `__HOME__`.)

## 2. Inputs

### 2.1 precompact-handoff.py
stdin: one JSON object. Fields used:
- `session_id` (string; default `"unknown"`; any `/` replaced with `_` for filenames)
- `cwd` (string; used for the git section and echoed in the header)
- `transcript_path` (string; JSONL file)
- `trigger` (echoed; if absent the header prints the literal `None`)

Env vars:
- `HOME`: root of everything. Output dir is `$HANDOFFS_DIR`.
- `HANDOFF_HOOK_CHILD`: if set to any non-empty value, exit 0 immediately and write nothing (recursion guard).
- `HANDOFF_HAIKU_FALLBACK`: exactly `"0"` disables the Haiku fallback. Any other value (or unset) leaves it enabled.
- `PATH`: used to resolve `claude` and `git`.

Files read:
- the transcript JSONL (tolerates missing file / bad lines)
- `<dir>/<sid>-agent.md` and `<dir>/<sid>-agent.meta.json` (agent-written handoff and its meta)

Transcript line format: one JSON object per line.
- `{"type":"user","message":{"content": <str | [blocks]>}, "isMeta"?: bool}`
- `{"type":"assistant","message":{"content": <str | [blocks]>}}` with blocks `{"type":"text","text":..}` and `{"type":"tool_use","name":..,"input":{..}}`.
- A user entry whose content list contains a `tool_result` block is ignored. `isMeta: true` entries are ignored.
- User text is "genuine" only if non-empty after strip and NOT starting with any of: `<task-notification`, `[SYSTEM NOTIFICATION`, `<system-reminder`, `<command-name`, `<local-command`, `<command-message`, `Caveat:`, `This session is being continued`.
- Tool uses: `Edit|Write|NotebookEdit|MultiEdit` give files (`file_path` or `notebook_path`; re-touching a file moves it to the end, no duplicates); `Bash` gives commands (`input.command`); `TaskCreate` creates task id `"1","2",...` (counter of TaskCreate calls) with status `pending` and `subject`; `TaskUpdate` (`taskId`, optional `subject`, optional `status`) updates or creates that id.

### 2.2 postcompact-inject.py
stdin: JSON object with `session_id`. Env: `HOME` only (via `~` expansion). File read: `$HANDOFFS_DIR/<sid>-latest.md`.

## 3. Outputs: precompact-handoff.py

stdout and stderr: always empty. Exit code: always 0.

Files written to `$HANDOFFS_DIR` (dir created if missing):
1. `<sid>-<YYYYMMDDTHHMMSSZ>.md` (UTC timestamp, second resolution)
2. `<sid>-latest.md`: byte-identical copy of (1).

If stdin has no usable `session_id`, `<sid>` is `unknown`.

### 3.1 File layout (headings in this order; any section may be absent)
```
# Handoff (pre-compaction)
- session: <sid>
- cwd: <cwd>
- trigger: <trigger>
- time: <YYYY-MM-DD HH:MM:SSZ>
- transcript: <transcript_path>
<blank line>
<LEAD, optional>
<sections joined by "\n", optional>
<blank line>
Full transcript: <transcript_path>. Read it for exact details before guessing.
```
LEAD, when non-empty, is one of the following (see section 4), followed by the line `## Facts (auto-extracted)` (the Facts line follows any non-empty lead, including the failure line):
- `## Agent handoff (written by the working agent)` + newline + agent body (stripped, max 5000 chars; truncated form ends in `...`), then a blank line
- `## Model-written handoff (Haiku fallback; verify against facts)` + newline + Haiku text (max 4000 chars), then a blank line
- a single line `Haiku fallback failed: <reason>`, then a blank line

Auto-extracted sections, in this order (each only when it has content):
1. `## Last user messages (oldest first)`: last 8 genuine user messages, each `- ` + text truncated to 600 chars with newlines replaced by spaces.
2. `## Files touched (last 30)`: `- <path>` for the last 30 distinct files, oldest first.
3. `## Task state`: `- [<status>] <subject truncated to 150>` per task in insertion order.
4. `## Git`: only if `cwd` is an existing dir inside a git work tree: `- branch: <branch>` then a fenced block of `git status --short` truncated to 1500 chars. Detached HEAD gives an empty branch.
5. `## Last Bash commands`: last 5 commands as ``- `cmd` `` (truncated to 200 chars, newlines to spaces).
6. `## Last assistant message`: last non-empty assistant text, truncated to 1500 chars.

`trunc(s,n)`: strip; if longer than n, first n-3 chars + `...`.

### 3.2 Char cap and trim order
Total file length is at most 9,500 chars (keeps SessionStart context under 10k). Header, LEAD and footer are never trimmed.
While over the cap, whole auto-extracted sections are dropped in this order: Last user messages, Files touched, Task state, Git, Last Bash commands, Last assistant message (so the last assistant message is the last to go). Sections are removed whole, never cut mid-section.

### 3.3 Degraded file
If building the body raises an unexpected exception, the file is instead:
```
# Handoff (pre-compaction, degraded)
- session: ..
- cwd: ..
- trigger: ..
- transcript: ..
- error: <repr(exception)>
```
and is still written to both paths. (Hard to provoke from outside; not covered by an AC.)

### 3.3a File mode
All files the hooks write under the state folder (handoffs, health log, decisions list, state, backups, recall index) have mode 0600, and new folders have mode 0700. The hooks set `umask 077`. `install.sh` sets existing files to 0600.

### 3.4 Cleanup
After writing, every `*.md` directly in the handoffs dir whose mtime is older than 14 days is deleted (this includes `*-agent.md` and `*-latest.md` of old sessions). Non-`.md` files (e.g. `*-agent.meta.json`, `*.txt`) and subdirectories are never deleted. The files just written are never deleted.

## 4. Lead selection: fresh vs stale vs no-meta vs fallback

`A = <dir>/<sid>-agent.md`, `M = <dir>/<sid>-agent.meta.json` (sid with `/` replaced by `_`).
A is FRESH when it exists, size >= 300 bytes, AND:
- M missing, unreadable, invalid JSON or not an object ("no meta"): mtime of A within the last 30 minutes (<= 30 min).
- M valid object: `agentWrittenAt` (number, not bool) present, AND either
  (a) `lastNudgeAt` is a number and `agentWrittenAt >= lastNudgeAt`, OR
  (b) `ctxTokens` and `agentWrittenAtTokens` are numbers and `ctxTokens - agentWrittenAtTokens <= 50000`.
  No `agentWrittenAt` means STALE. Non-number fields are treated as absent. mtime is ignored when meta is valid.
- Size < 300 bytes: STALE regardless of meta.

Decision:
1. FRESH: LEAD = Agent handoff section; Haiku is NOT invoked (even when fallback is enabled).
2. Not fresh and `HANDOFF_HAIKU_FALLBACK == "0"`: LEAD empty, and NO `## Facts (auto-extracted)` line is emitted.
3. Not fresh and fallback enabled: build an excerpt of the transcript (last 40 genuine user/assistant messages, each text truncated to 2500 chars, tool uses rendered `[tool <Name>: <key input truncated to 300>]`, whole excerpt cut to its last 30000 chars). If the excerpt is empty (missing/empty transcript) the result is failure reason `no transcript excerpt` and `claude` is not run. Otherwise run `claude` (resolved via `PATH`): argv starts `claude -p --model haiku --output-format text --no-session-persistence --setting-sources project --strict-mcp-config --mcp-config {"mcpServers":{}} --disable-slash-commands --tools ""`, the handoff prompt is the final argument, the excerpt goes on stdin; cwd = a fresh temp dir; env = parent env minus `CLAUDE_CODE_AUTO_COMPACT_WINDOW`, plus `HANDOFF_HOOK_CHILD=1`; timeout 75 s.
   - exit 0 and stdout (stripped) >= 50 chars: LEAD = Model-written handoff section (text cut to 4000).
   - otherwise LEAD = `Haiku fallback failed: <reason>`, reason one of `claude exited <rc>`, `empty or too-short output`, `timeout after 75s`, `claude binary not found`, `no transcript excerpt`, or an exception class name.

## 5. Isolation for tests

- Overrides that exist: `HOME` (all paths derive from `~`; verified: with `HOME=<tmp>` the hook writes only under `<tmp>/.local/state/claude-handoffs/ (= HANDOFFS_DIR)`, and inject reads only from there), `HANDOFF_HAIKU_FALLBACK`, `HANDOFF_HOOK_CHILD`, `PATH`.
- There is NO env override for the handoffs dir, cap, freshness thresholds or timeout. They are constants. Tests must set `HOME` to a temp dir.
- Stubbing `claude`: it is invoked by bare name, so put an executable `claude` shim first on `PATH`. The shim gets the excerpt on stdin and the argv above; it can record them and print Haiku text. `git` is also resolved through `PATH`.
- Pass `HANDOFF_HAIKU_FALLBACK=0` in every test that is not about the fallback, so the real `claude` is never called.
- Time control: freshness uses real mtimes; set with `os.utime`. The 30-min rule and the 14-day cleanup are tested by setting mtimes, not by faking a clock. Meta freshness uses only meta numbers.
- Git section: needs `git` and a temp git repo as `cwd`.

### Testability gaps
- The `claude` path is not hard-coded (good), but the 75 s timeout cannot be shortened. Test the failure path with a shim exiting non-zero; a timeout test costs 75 s.
- Timestamped filenames have second resolution, so two runs in one second overwrite the same file. Sleep >= 1.1 s if two dumps are needed.
- `time:` header line is wall-clock: match with a regex.
- The degraded-file path (3.3) cannot be provoked from outside.

## 6. Outputs: postcompact-inject.py

Let `sid` = `session_id` (string) with every `/` replaced by `_` (the same rule precompact applies). If `sid` is non-empty and `$HANDOFFS_DIR/<sid>-latest.md` is a file, and its stripped content is non-empty, print exactly one line to stdout (`json.dumps` default separators):
```
{"hookSpecificOutput": {"hookEventName": "SessionStart", "additionalContext": "Pre-compaction handoff (auto-saved):\n<stripped file content>"}}
```
(Compare by parsing JSON; `\n` there is a real newline in the decoded string.) In every other case (missing file, empty file, bad JSON, bad/absent/empty session_id, non-dict JSON) print nothing. stderr always empty. Exit 0 always. No size cap of its own.

## 7. Error handling summary
- Malformed/empty stdin to precompact is treated as `{}`; the hook still writes `unknown-<ts>.md` and `unknown-latest.md` (`session: unknown`, empty transcript).
- Non-object JSON stdin (`[]`, `5`): same as `{}`.
- Unwritable handoffs dir or any I/O error: swallowed, exit 0.
- Transcript missing/unreadable, non-JSON lines, non-dict JSON lines, entries without `message`: skipped; extraction continues.
- `BaseException` is caught at top level; exit is always 0.

## 8. Acceptance criteria (temp `HOME`; `HANDOFF_HAIKU_FALLBACK=0` unless stated)

Exit / IO
1. For stdin = valid payload, `{}`, `[]`, `garbage`, empty string: exit code 0, stdout empty, stderr empty.
2. Valid payload with `session_id: "S"`: `S-latest.md` and exactly one `S-YYYYMMDDTHHMMSSZ.md` exist in `$HANDOFFS_DIR`, with identical bytes.
3. Garbage stdin writes `unknown-latest.md` containing `- session: unknown`.
4. `HANDOFF_HOOK_CHILD=1`: exit 0, `$HANDOFFS_DIR` is not created, nothing written. Same with fallback enabled.

Freshness
5. Agent file >= 300 bytes, no meta, mtime now, fallback enabled: output contains `## Agent handoff (written by the working agent)` followed by the body, then `## Facts (auto-extracted)`; the claude shim is NOT invoked.
6. No meta, mtime 29 min old: fresh; 31 min old: stale (no agent section).
7. 299-byte agent file with otherwise fresh meta: stale. 300 bytes: fresh.
8. Meta `{agentWrittenAt:100, lastNudgeAt:100}`: fresh. Meta `{agentWrittenAt:99,lastNudgeAt:100,ctxTokens:60000,agentWrittenAtTokens:10001}` (diff 49,999): fresh; diff exactly 50,000: fresh; `agentWrittenAtTokens:9999` (diff 50,001): stale.
9. Meta without `agentWrittenAt` is stale even if the file mtime is now.
10. Valid-but-stale meta with file mtime now: still stale (mtime ignored when meta is valid).
11. Invalid-JSON meta behaves as no meta (mtime rule).
12. Agent body longer than 5000 chars appears cut to 5000 chars ending `...`.

Haiku fallback
13. Stale/no agent file, fallback enabled, shim `claude` printing >= 50 chars: output has `## Model-written handoff (Haiku fallback; verify against facts)` and the shim text; the shim saw argv containing `-p`, `--model`, `haiku`, `--tools`; stdin containing `USER: <a user message>` from the transcript; env `HANDOFF_HOOK_CHILD=1`; and no `CLAUDE_CODE_AUTO_COMPACT_WINDOW` even if the test set it.
14. Shim exits 3: output contains `Haiku fallback failed: claude exited 3`. Shim prints < 50 chars: `Haiku fallback failed: empty or too-short output`. No `claude` on PATH: `Haiku fallback failed: claude binary not found`. Missing transcript: `Haiku fallback failed: no transcript excerpt` and the shim is not invoked. In each case `## Facts (auto-extracted)` follows.
15. Shim output over 4000 chars is truncated to 4000 chars.
16. `HANDOFF_HAIKU_FALLBACK=0` with stale agent file: shim never invoked; output has neither the Haiku heading, the failure line, nor `## Facts (auto-extracted)`. Values `1` and empty string still enable the fallback.
17. Fresh agent file with fallback enabled: shim never invoked.

Content and ordering
18. Header lines appear in order session, cwd, trigger, time, transcript; the last line is `Full transcript: <path>. Read it for exact details before guessing.`
19. A transcript with every content kind (>8 user messages, >30 files, tasks, git-repo cwd with dirty tree, >5 Bash commands, assistant text): headings appear in the exact order of 3.1 items 1-6. Only the last 8 users, last 30 files and last 5 commands appear; a file touched twice appears once at its latest position.
20. Two TaskCreate then TaskUpdate `taskId:"2" status:"completed"` yields `- [pending] <s1>` and `- [completed] <s2>`.
21. Messages starting with each noise prefix in 2.1, `isMeta` entries, and tool_result user entries never appear in the user list. The last non-empty assistant text is used.
22. cwd not a git repo or non-existent: no `## Git` section, exit 0.
23. Malformed transcript lines (invalid JSON, a JSON array, `{"type":"user"}` with no message) are skipped; valid lines around them are still extracted.
24. Over-cap: file length <= 9,500 chars; sections drop in the order Last user messages, Files touched, Task state, Git, Last Bash commands, Last assistant message; each remaining section is whole. With a fresh 5000-char agent body plus large sections, header, agent section and footer stay intact.
25. Under the cap, nothing is dropped.

Cleanup
26. A `*.md` with mtime 15 days old (e.g. `old-latest.md`, `x-agent.md`) is deleted; one 13 days old is kept; a 15-day-old `x-agent.meta.json` and `notes.txt` are kept; a 15-day-old directory named `d.md` is kept.

Inject
27. With `S-latest.md` non-empty: stdout parses as one JSON object equal to `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"Pre-compaction handoff (auto-saved):\n"+<content stripped>}}`; exit 0.
28. Missing latest file, empty/whitespace-only file, `session_id` missing or empty, invalid JSON stdin: stdout empty, exit 0.
29. Sanitising parity (normative, ruled 2026-10-15): for `session_id` `a/b`, precompact writes `a_b-latest.md` and inject given `{"session_id":"a/b"}` outputs that file's content (not nothing). Known to FAIL against current code (inject skips ids containing `/`); the code is to be fixed.
30. End to end: additionalContext produced from a hook-written file has length < 10,000.

## 9. Rulings and notes
- Sanitising: ruled a bug in inject; fixed by AC 29 (same `/` to `_` rule in both hooks).
- Cleanup deleting old `*-agent.md` is intended (documented in 3.4).
- Header prints literal `trigger: None` when `trigger` is absent (cosmetic).
- The 14-day cleanup also removes old `<sid>-agent.md` files (the model-written ones), since it globs all `*.md`; intended (ruled). Meta `.json` files are never cleaned, so they accumulate.
- If header + lead + footer alone exceed 9,500 chars (very long paths) the cap cannot be honoured.
- With fallback enabled and no shim, a real `claude -p` runs in tests (up to 75 s).

## F35 additions (2026-10-16)
Draft for approval. Why: see the compact plugin spec "F35 Handoff quality". These additions amend sections 2.1, 3.1, 3.2 and 4 of this contract; where a statement here conflicts with an earlier AC, the F35 statement wins and the amended earlier ACs are listed in AC 46. Code touched (for the builder): `hooks/precompact-handoff.py` `parse()` (:39), `is_fresh()` (:134), `read_agent()` (:150), `lead_section()` (:238), `build()` (:251). `postcompact-inject.py` is unchanged.

### F35.A Inputs added
- Transcript entries may carry `"timestamp"` (ISO-8601 UTC string, e.g. `2026-10-16T10:32:05.123Z`). `lastUser` = the timestamp of the last GENUINE user message (same filter as 2.1) that has a parseable timestamp, in epoch ms. No such entry: `lastUser` is absent and the grace rule is skipped.
- Meta (`<sid>-agent.meta.json`) optional fields written by the compact plugin (compact.md F35.1): `sections` (heading name to 12-hex hash), `prevSections`, `stale_sections` (array of strings), `lastNudgeAt`, `lastUserMsgAt`. Non-array `stale_sections` and non-string members are treated as absent.
- Section hash: first 12 hex chars of SHA-256 of the section body (bytes after the heading line up to the next line starting `## ` or EOF, trailing whitespace stripped, `\r\n` as `\n`). Headings recognised: the six exact lines `## Goal`, `## Decisions and why`, `## Done`, `## In progress`, `## Dead ends`, `## Exact next step`.
- Tool results: a user entry whose `message.content` list holds a `tool_result` block with `tool_use_id` is read ONLY for the three F35 extractions below; it is still excluded from "Last user messages".

### F35.B Freshness v2 and staleness (supersedes the Decision in section 4)
Constants: `FRESH_GRACE_MS = 600000`, `STALE_USER_TURNS = 3`, `STALE_TOOL_CALLS = 40`.
`present` = the agent file exists and size >= 300 bytes. `fresh` = `present` AND the section-4 rule holds AND (`lastUser` absent OR file mtime ms >= `lastUser` - 600000) AND `stale_sections` (meta) is empty or absent AND NOT `hookStale`. `hookStale` = meta has `sections` AND the current hashes of "In progress" and "Exact next step" both equal the meta `sections` values AND, counting transcript entries whose timestamp is later than meta `lastNudgeAt`, genuine user messages >= 3 OR assistant `tool_use` blocks >= 40 (entries without timestamps are not counted; no `sections` or no `lastNudgeAt`: `hookStale` false).
Staleness reasons, in this order, joined with `; `: (a) meta `stale_sections` non-empty, or `hookStale`: `<names joined with ", "> unchanged since <T>` where names are `In progress, Exact next step` and `<T>` = UTC `YYYY-MM-DD HH:MM:SSZ` of meta `lastNudgeAt` (if absent, of the file mtime); (b) grace failed: `file written <T> is older than the last user message by more than 10 min` with `<T>` = file mtime UTC; (c) section-4 rule failed while `present`: `not updated since the last nudge`.
Decision (replaces section 4 steps 1-3):
1. Not `present` (missing, unreadable, < 300 bytes): as old steps 2 and 3 (no agent section; Haiku per `HANDOFF_HAIKU_FALLBACK`).
2. `present` and `fresh`: LEAD = Agent handoff section only; Haiku NOT invoked (unchanged).
3. `present` and not `fresh`: LEAD = the warning line `Agent handoff may be stale: <reasons>`, then the heading `## Agent handoff (written by the working agent)` and the agent body (stripped, max 5000 chars, `...` form as before), then a blank line, then, unless `HANDOFF_HAIKU_FALLBACK` is exactly `0`, the Haiku section or `Haiku fallback failed: <reason>` line exactly as section 4 (agent first, Haiku below). Then `## Facts (auto-extracted)`. The warning line is a bare line (no `#`), directly above the agent heading, no blank line between.
Byte layout of a stale lead: `Agent handoff may be stale: ...\n## Agent handoff (written by the working agent)\n<body>\n\n## Model-written handoff (Haiku fallback; verify against facts)\n<text>\n\n## Facts (auto-extracted)\n`.

### F35.C Cap (supersedes 3.2 for the lead)
Cap stays 9,500. Header, warning line, agent section and footer are never trimmed (agent body already <= 5000). When the total is over the cap because of the Haiku text, FIRST shorten the Haiku text (cut to fit, ending `...`); if less than 200 chars of it would remain, omit the whole Haiku section (the `Haiku fallback failed:` line, being short, is kept). Only then drop auto-extracted sections by the order in F35.D.

### F35.D Facts dump additions
New sections, with the final order in 3.1: 1 Last user messages, 2 `## Decisions via questions`, 3 Files touched, 4 Task state, 5 `## Open tasks`, 6 `## Background agents`, 7 Git, 8 Last Bash commands, 9 Last assistant message. Each only when non-empty. Drop order when over the cap (supersedes 3.2): Last user messages, Files touched, Task state, Git, Last Bash commands, Last assistant message, Background agents, Open tasks, Decisions via questions (the new three are the last to go, the question answers first of all being kept). No redaction exists in the current dump; the new sections add none and carry only the fields below (no message bodies, no tool inputs beyond them), each cut with `trunc` and newlines turned into spaces.
- `## Decisions via questions`: pair each assistant `tool_use` named `AskUserQuestion` (`input.questions[]` with `question`, optional `header`, `options[].label`) with the answer in the later user entry whose `tool_result.tool_use_id` matches. Answer source, in order: the entry's `toolUseResult.answers` map (question text to chosen label string; multi-select answers are the labels joined with `, `); else the result text pattern `"<question>"="<answer>"` repeated. Notes: `toolUseResult.annotations[<question>].notes` if present. A question with no answer (tool_result error, rejection, or missing) is skipped. Keep the LAST 10 pairs in transcript order, oldest first. Line: `- [<header>] <question> -> <answer>` with ` (notes: <notes>)` appended when notes exist; `[<header>] ` omitted when no header; question, answer and notes each `trunc(.., 200)`.
- `## Open tasks`: the latest task state with status != `completed`. Two sources, listed in this order: (i) `TaskCreate`/`TaskUpdate` state exactly as the existing `## Task state` builds it; (ii) `TodoWrite`, where the last `TodoWrite` call's `input.todos[]` (`content`, `status`) replaces all earlier TodoWrite state. Line `- [<status>] <subject-or-content trunc 150>`; statuses shown verbatim (`pending`, `in_progress`). Max 20 lines, then `- ... +<n> more`. `## Task state` is unchanged (it lists all tasks incl. completed).
- `## Background agents`: assistant `tool_use` named `Agent` (or `Task` when `input.subagent_type` is present) with `input.run_in_background` true. Its id = `agentId: <id>` (or `agent_id: <id>`) in the matching `tool_result` text; no id found: unfinished by definition until a notification names its `description`. Finished when a later user entry whose text starts `<task-notification` contains that id (or, with no id, the description string). Unfinished ones, in transcript order, max 10: `- <description trunc 100> (model: <input.model or "default">)`. No prompt text, no subagent_type, no ids.

### F35.E Acceptance criteria 31-48 (temp `HOME`; `HANDOFF_HAIKU_FALLBACK=0` unless stated; fixtures built with `os.utime`, meta JSON and transcript JSONL)
Freshness v2 and staleness
31. Agent file 400 bytes, no meta (mtime 1 min ago), transcript whose last genuine user message has timestamp 11 min after the file's mtime: output has the warning line `Agent handoff may be stale: file written <T> is older than the last user message by more than 10 min` directly above the agent heading, body present. Timestamp exactly 10 min after the mtime: no warning, plain agent section.
32. Same agent file with a transcript with no `timestamp` fields: no warning (grace skipped); tool_result user entries and noise-prefixed messages are not "last user message".
33. Meta valid, fresh by section 4, `stale_sections:["In progress","Exact next step"]`, `lastNudgeAt` = 2026-10-16T10:32:00Z, fallback enabled with a `claude` shim printing >= 50 chars: output order is exactly warning line (`Agent handoff may be stale: In progress, Exact next step unchanged since 2026-10-16 10:32:00Z`), agent heading and body, Haiku heading and shim text, `## Facts (auto-extracted)`. The shim is invoked once.
34. Agent file present (>= 300 bytes) but mtime 40 min old with no meta (section-4 rule fails), fallback enabled with shim: warning line contains `not updated since the last nudge`; agent section AND Haiku section both present, agent first. With the file mtime 20 min old: fresh, shim not invoked, no warning.
35. Stale agent file with `HANDOFF_HAIKU_FALLBACK=0`: warning line and agent section present, shim never invoked, no Haiku heading or failure line, `## Facts (auto-extracted)` present.
36. Stale agent file, shim fails (exit 3): warning, agent section, `Haiku fallback failed: claude exited 3`, then Facts.
37. Both reasons present (stale_sections and grace failed): one warning line with the two reasons joined by `; ` in the order of F35.B. A file of 299 bytes with stale meta: no agent section, no warning (behaves as not present).
38. `hookStale`: meta `{agentWrittenAt, lastNudgeAt: T0, sections:{"In progress":H1,"Exact next step":H2}}` with file sections hashing to H1 and H2, and 3 genuine user messages with timestamps after T0: stale warning produced without `stale_sections` in meta. With 2 user messages and 39 tool_use blocks after T0: no warning; with 40 tool_use blocks: warning. If only one of the two hashes matches: no warning.
Size
39. Stale file with a 5000-char agent body and shim output of 4000 chars, plus a full transcript: file length <= 9,500; Haiku text is shortened (ends `...`) while all sections that fit remain; if even the agent body + header leaves < 200 chars, the Haiku section is absent but the agent section and warning are intact. Facts drop order follows F35.D only after Haiku is gone.
Facts
40. `AskUserQuestion` with two questions, answers via `toolUseResult.answers`: `## Decisions via questions` has two lines `- [<header>] <question> -> <answer>`; positioned directly after `## Last user messages (oldest first)`; the answer entry never appears in "Last user messages".
41. Multi-select answer `["A","B"]` renders `A, B`; notes render as ` (notes: <notes>)`; question, answer, notes at 201+ chars are each cut to 200 chars ending `...`; 12 answered questions yield exactly the last 10, oldest first; an unanswered question (tool_result `is_error` or none) is absent; answer given only as result text `"Q"="A"` is parsed.
42. Open tasks: TaskCreate x3, TaskUpdate completes #2: `## Open tasks` lists #1 and #3 as `- [pending] ...`, not #2; all completed: section absent. `## Task state` is unchanged and still lists all three.
43. TodoWrite: two calls, the second replaces the first (the first's items do not appear); `in_progress` and `pending` items listed, `completed` not; 25 open items give 20 lines then `- ... +5 more`.
44. Background agents: two `Agent` tool_use with `run_in_background:true` (descriptions D1 model `haiku`, D2 no model), ids `a1`, `a2` in their tool_results, and a later `<task-notification` user entry naming `a1`: section lists only `- D2 (model: default)`. A foreground `Agent` call is never listed. Neither prompt text nor ids appear in the output.
45. Section order and trim: a transcript with all nine sections lists them in the F35.D order; under cap pressure the new three are the last dropped (Decisions via questions last of all); sections are dropped whole.
46. Amended earlier ACs: AC 6 (31 min, no meta) now yields the agent section WITH warning (reason (c)); AC 7: 299 bytes unchanged (no agent section); AC 8 and 9 and 10 "stale" cases now yield warning + agent section (Haiku per fallback setting; with `0` none) instead of no agent section; AC 5, 8 (fresh cases) and 17 unchanged when the transcript has no timestamps; AC 16 amended to the stale-lead layout of AC 35; AC 24 trim order replaced by F35.D (the six old sections keep their relative order); AC 19 heading order replaced by F35.D order.
47. Unchanged behaviour: AC 1-4 (exit 0, empty stdout/stderr, `HANDOFF_HOOK_CHILD`), AC 18, 26 (cleanup), 27-30 (inject) pass with the F35 fixtures included; the `postcompact-inject` output built from a stale-lead file is `Pre-compaction handoff (auto-saved):\n` + content with length < 10,000 (AC 30).
48. Robustness: invalid timestamps, non-array `stale_sections`, non-string `sections` values, `toolUseResult` missing or not an object, `input.questions` not a list, and truncated JSONL lines never raise; exit 0, empty stdout/stderr, and the affected section is simply absent.

### F35.F Rulings and open questions
- Transcript timestamps and the `toolUseResult.answers` / `annotations` shape and the `agentId:` text in background-agent results are taken from observed transcript formats and MUST be re-verified against a real transcript before build (builder: dump one sample of each and record the finding here). If `toolUseResult` is absent, the result-text pattern is the fallback (AC 41).
- The hook never writes meta (unchanged); `hookStale` therefore compares against the last nudge's hashes only.
- The handoffs dir named in section 5 (`~/.local/state/claude-handoffs`) is stale text; the code uses `~/.local/state/claude-handoffs` (precompact-handoff.py:9, compact.md F33.12); F35 fixtures use the code's path.
- E2E acceptance (real compaction, Haiku fallback exercised end to end) lives in the compact plugin spec F35.7; record results there.

### F35 transcript shapes (verified by the orchestrator against a real transcript, 2026-10-16)
- AskUserQuestion: the tool_result line's `toolUseResult` is `{questions: [...], answers: {<question text>: <chosen label(s), comma-joined for multiSelect>}}`; `annotations` (per-question `notes`/`preview`) is present only when the user added notes. Pair = question `header` (from `questions[i].header`) + answer.
- Background Agent call: `toolUseResult` is `{agentId, isAsync: true, description, resolvedModel, status, outputFile, ...}`. Completion = a later transcript line of ANY type (verified 2026-10-16: completions appear mostly in `attachment` and `queue-operation` lines, only some in `user` lines) whose raw text contains `<task-notification>` with `<task-id>{agentId}</task-id>` and `<status>completed</status>` (or `failed`/`killed`). A background agent is open iff no such completion line exists after its call.
- The section 5 path is `~/.local/state/claude-handoffs` (stale `~/.claude/handoffs` text replaced).

## F36 Handoff reliability (2026-10-16)
Draft for approval. Why: the user runs long jobs that depend on auto-compaction plus handoff. It must be reliable, verified continuously, and never fail silently. Today every failure path (hook crash, stale agent file, Haiku timeout, missing `latest.md`) ends in "exit 0, nothing visible". F36 adds (A) a health log, (B) per-section fail-safe output, (C) a three-level status (`ok` / `reduced` / `degraded`) where only `degraded` reaches the model and the user, (D) a nightly canary that proves the whole pipeline end to end. Code touched (for the builder): `hooks/precompact-handoff.py` (`build()`, main, new `health` helpers), `hooks/postcompact-inject.py`, new the canary tool (not part of this repository), the canary LaunchAgent template, `launchd/deps.tsv`. Amends sections 3.4, 5, 6 and 7 and ACs 1, 28 (listed in AC 71). Every earlier statement not named in AC 71 stands. Written code-blind: no AC needs the code.

### F36.A Definitions and test seams
- `HANDOFFS_DIR` gains an OPTIONAL override: env `HANDOFF_STATE_DIR` (absolute path) replaces `$HOME/.local/state/claude-handoffs` for BOTH hooks when set and non-empty; unset keeps the section 5 behaviour (tests may still use `HOME`). Reason: the canary must not write into the real dir. All "`$HANDOFFS_DIR`" below means the effective dir.
- `HEALTH_FILE = $HANDOFFS_DIR/health.jsonl`. `HOOK_VERSION` = a named semver string constant in `precompact-handoff.py` (value set by the builder; bumped to the next minor for F36; the canary and tests read it from the health line, never from source).
- Section names (the closed set used in `errors` and in `(section <name> unavailable: ...)`): `agent`, `warning`, `fallback`, `user_messages`, `decisions`, `files`, `tasks`, `open_tasks`, `background_agents`, `git`, `bash`, `assistant`. `warning` = the `Agent handoff may be stale:` line builder; `fallback` = the Haiku section builder including the excerpt; the others are the F35.D facts sections (`Last user messages`, `Decisions via questions`, `Files touched`, `Task state`, `Open tasks`, `Background agents`, `Git`, `Last Bash commands`, `Last assistant message` respectively; `tasks` = `## Task state`).
- Test-only fault seam: env `HANDOFF_TEST_FAULT=<section name>[,<section name>...]` makes the named section builder(s) raise `RuntimeError("injected")` at their start; `HANDOFF_TEST_FAULT=toplevel` makes the section assembly raise outside any section (exercises F36.C). Any other value is ignored. The seam changes nothing when unset. Real runs never set it.
- Test-only: `HANDOFF_CANARY=1` adds `"canary_child": true` to the health line and nothing else (set by the canary so its hook lines are distinguishable). `HANDOFF_HOOK_CHILD=1` (AC 4) still means: no file, no health line.

### F36.B Health log (1.a)
Every PreCompact run (every run that is not a `HANDOFF_HOOK_CHILD` run) appends exactly ONE JSON object, one line, to `HEALTH_FILE`, even when the hook failed at top level, and also when stdin was garbage. Fields (all always present, in this order; `json.dumps` default separators):
`ts` (UTC `YYYY-MM-DDTHH:MM:SSZ`), `sid` (first 8 chars of the sanitised session id; `unknown` when absent), `trigger` (`auto` | `manual`; absent or unrecognised is recorded as the string `unknown`), `agent_file` (`absent` | `fresh` | `stale`; `absent` = not `present` per F35.B, `stale` = present but not fresh), `stale_sections` (array of the heading names that caused staleness reason (a) of F35.B, `[]` otherwise), `fallback` (`skipped` = agent file fresh so Haiku not wanted | `ok` | `failed` | `timeout` | `disabled` = `HANDOFF_HAIKU_FALLBACK` is `0`), `duration_ms` (integer, whole hook, monotonic clock), `output_chars` (integer, length of the `latest.md` content written; 0 if none written), `truncated` (bool, true when the cap of 3.2/F35.C removed or shortened anything), `errors` (array of section names that raised, in assembly order, plus `toplevel` if F36.C applied; `[]` if none), `status` (`ok` | `reduced` | `degraded`, defined in F36.D), `hook_version`, `canary_child` (bool, always present, default false).
Rulings: `fallback: timeout` iff the fallback reason is `timeout after 75s`; every other fallback failure reason is `failed`. A stale agent file with fallback `0` is `agent_file: stale, fallback: disabled`. No agent file and fallback `0`: `absent`/`disabled`.
The line carries NO message text, no paths, no cwd, no transcript content, no exception messages (types only, and only inside the handoff itself, never in the health line).
Rotation: after appending, if the file has more than 5000 lines, rewrite it to its last 5000 lines (write a temp file in the same dir, then atomic rename). Rotation failure is swallowed and never loses the just-appended line. A health write failure (unwritable dir) is swallowed; exit stays 0 (it cannot be reported from the hook; the sidecar and canary are the detectors).
Sidecar: the hook ALSO writes `$HANDOFFS_DIR/<sid>-last-health.json` (full sanitised sid): the same object plus `reasons` (array of reason codes, F36.D; for `reduced` it holds the informational code `agent_absent` or `agent_stale`, for `ok` it is `[]`) and `degraded` (bool, true iff `status` is `degraded`), overwritten on every run. This is the only channel `postcompact-inject.py` reads.

### F36.C Fail-safe assembly (1.b)
1. Each output section is built by its own function inside its own `try/except Exception`. A raising section is replaced IN PLACE by exactly one line `(section <name> unavailable: <ExceptionType>)` (`<ExceptionType>` = `type(e).__name__`, never the message) and its name is appended to `errors`. Placement: the replacement line sits where the section's heading would have been; for `warning` it sits directly above the agent heading; for `agent` it replaces the agent section (and Haiku still runs per F35.B as if the file were not present... if the agent builder raised, `agent_file` is recorded from the freshness decision made before the raise, default `absent`).
2. The replacement line counts toward the 9,500 cap but is never itself dropped by cap trimming; a section replaced by this line is not a candidate for trimming.
3. The hook always emits whatever succeeded and exits 0 with empty stdout/stderr (AC 1 unchanged). Header and footer are built from the stdin fields with no section logic and cannot be skipped.
4. Top-level failure: any exception outside the section functions (parse of stdin aside, which already degrades to `{}`) or a `BaseException` during assembly writes, instead of the normal file, the MINIMAL HANDOFF (to both `<sid>-latest.md` and the timestamped file, as usual):
```
# Handoff (minimal: hook failed with <ExceptionType>)
- session: <sid>
- cwd: <cwd>
- trigger: <trigger>
- time: <UTC ts>
- transcript: <path>
- git branch: <branch>          <- line omitted if `git -C <cwd> rev-parse --abbrev-ref HEAD` fails, git is missing, or cwd is not a repo
Full transcript: <path>. Read it for exact details before guessing.
```
   The minimal builder uses only string formatting and a single guarded `git` call (5 s timeout) and has its own `try/except`; if even it fails, the hook writes the single line `# Handoff unavailable (hook failed)` plus `- session: <sid>`. In all top-level cases `errors` contains `toplevel`, `agent_file`/`fallback` are recorded as known at failure time (defaults `absent`/`skipped`).
5. Order of effects: write handoff files first, then the sidecar, then the health line (last, in a `finally`), so a crash in logging cannot lose the handoff.

### F36.D Degraded flag and injection (1.c)
Reason codes (closed set) and their human text used in the warning line, in this order:
`agent_absent` -> `no agent handoff`, `agent_stale` -> `agent handoff stale`, `fallback_failed` -> `Haiku fallback failed`, `fallback_timeout` -> `Haiku fallback timed out`, `section_errors` -> `sections unavailable: <names joined ", ">` (names from `errors`, including `toplevel`), `no_health` -> `no health record for this compaction`, `handoff_missing` -> `no handoff file for this session`, `handoff_old` -> `handoff not refreshed for this compaction`.
**Status (computed by the hook; decided by the user 2026-10-16, replacing the earlier "absent agent file is always degraded" ruling).** Three levels, evaluated in this order:
1. `degraded` iff ANY of: `errors` non-empty (any section error or `toplevel`); `stale_sections` non-empty; `agent_file != fresh` AND `fallback in (failed, timeout, disabled)` (no fresh agent file and no working Haiku summary).
2. else `reduced` iff `agent_file != fresh` AND `fallback == ok` (no fresh agent file, but the Haiku fallback succeeded and nothing raised). Reduced is expected in sessions without the compact plugin's nudge; the Haiku summary is the designed fallback, so it is logged and counted but never alerted.
3. else `ok` (`agent_file == fresh`, `errors` empty).
`reasons` (codes in the order above): for `degraded`, every code that applies (`agent_absent` when `agent_file` is `absent`, `agent_stale` when `agent_file` is `stale` or `stale_sections` is non-empty, `fallback_failed`, `fallback_timeout`, `section_errors`); for `reduced`, exactly `agent_absent` or `agent_stale` (informational, never shown to the model or the user); for `ok`, `[]`. A `disabled` fallback adds no code of its own (the text for `agent_absent` already says there is no agent handoff). Missing or old handoff and missing health record are detected at inject time (`handoff_missing`, `no_health`, `handoff_old` below) and are `degraded`.
Injection by status: `ok` and `reduced` inject exactly the section 6 string with NO prefix and NO neutral note (decision: a note would cost context tokens on every reduced compaction, which is routine, and would train the model to ignore the prefix; the health log and weekly report carry the information). Only `degraded` adds the warning line.

`postcompact-inject.py` (extends section 6):
- Let `S` = `<sid>-last-health.json` and `L` = `<sid>-latest.md`.
- Normal: `L` non-empty and `S` readable valid object with `ts` within the last 15 minutes and `degraded` false (`status` `ok` or `reduced`): output exactly as section 6 (AC 27), no prefix, no note. No `-degraded.json` is written (an existing one is left untouched).
- Degraded: `S.degraded` true: `additionalContext` = `HANDOFF DEGRADED: <human texts joined "; ">. Verify the handoff against the transcript before acting.\n` + the section 6 string (`Pre-compaction handoff (auto-saved):\n<content>`). The warning is the FIRST line of `additionalContext`. And it writes `<sid>-degraded.json` = `{"v":1,"sid":"<sid>","ts":"<now UTC>","reasons":[<codes>],"trigger":"<S.trigger>","detected_by":"inject"}` (atomic: temp + rename; overwrite). An existing file for an earlier compaction is overwritten and loses any `clearedAt`.
- Silent-failure cases, all treated as degraded with a minimal injection: `L` missing/empty/unreadable -> reason `handoff_missing`, `additionalContext` = `HANDOFF DEGRADED: no handoff file for this session. Read the transcript (see session metadata) before acting.`; `L` present but `S` missing/unreadable/invalid -> `no_health` and `L` still injected below the warning; `S.ts` older than 15 min or unparseable -> `handoff_old` and `L` injected below the warning (it may belong to an earlier compaction). In these cases `-degraded.json` is written with the code(s). Session id missing/empty/non-string stays silent: no output, no file (nothing to key on).
- Healthy path unchanged: stdout one JSON line or nothing, stderr empty, exit 0 always. Any exception while computing degradation falls back to the section 6 behaviour for `L` and, if that is also impossible, prints nothing.
- Size: the warning line counts toward the same < 10,000 bound as AC 30 (the file is capped 9,500; warning <= 300 chars; total < 10,000).
Cleanup (amends 3.4): after writing, `*-degraded.json` and `*-last-health.json` directly in the dir older than 14 days are deleted; `health.jsonl` is never deleted by cleanup (it rotates by F36.B); other non-`.md` files keep the 3.4 rule.

### F36.E Handoff canary (1.d)

The canary ships in `tools/handoff-canary/` and is opt-in (`./install.sh --canary`); it makes real model calls.
Purpose: prove nightly, with a real headless Claude Code session, that PreCompact fires, a handoff is written, SessionStart(compact) injects it, and the resumed model acts on it. Location: the canary tool (not part of this repository) (`run.sh` orchestrator; `check.py` pure checker; `fixtures/`). The phrase "`hooks/handoff-canary.sh`" in the request is satisfied by a thin `hooks/handoff-canary.sh` that just `exec`s the canary runner.

**Schedule.** the canary LaunchAgent template, label `com.lossless-handoff.handoff-canary`, `StartCalendarInterval` `{Hour:3, Minute:30}` (daily, no Weekday key), `RunAtLoad` true with `--catch-up` semantics (run only if `last-run.json` is absent or older than the most recent 03:30; a no-op otherwise), `ProgramArguments` `/bin/bash -lc '<hooks>/handoff-canary.sh --catch-up'` (`<hooks>` = the installed hooks dir; the wrapper `handoff-canary.sh` execs `<hooks>/handoff-canary/run.sh` with the same arguments, or `../tools/handoff-canary/run.sh` in a repo checkout, and exits 2 with a message when neither exists), logs to `__HOME__/.local/state/handoff-canary/logs/launchd.{out,err}`, `EnvironmentVariables` = `HOME` and `PATH` per the shared LaunchAgent environment rule. `install.sh --canary` writes the plist to `$HOME/Library/LaunchAgents/` on macOS (and loads it unless `LOSSLESS_HANDOFF_NO_LAUNCHCTL=1`), or prints a crontab line on Linux; `uninstall.sh` removes it; `plutil -lint` must pass. (Amended 2026-11-17 for this repository: the old `--launchd`, `--render-only`, `LABEL_PREFIX` and `deps.tsv` statements belonged to the earlier machine-setup installer and are withdrawn.) State dir `~/.local/state/handoff-canary/` (mode 700): `last-run.json`, `runs/<ts>/` (kept 14 days), `logs/`.

**Isolation (hard).** Every canary session: cwd = a fresh `mktemp -d` project containing only `.claude/settings.json` that registers exactly the two handoff hooks (absolute repo paths, same timeouts as the template: PreCompact 90 s, SessionStart `compact` 10 s) and no other hooks; invoked with `--setting-sources project` so user settings/hooks are not loaded, `--strict-mcp-config --mcp-config '{"mcpServers":{}}'`, `--disable-slash-commands`, `--model haiku`, `--output-format json`, `--permission-mode acceptEdits`, `--allowedTools "Read Write Edit Bash"` limited by a `Bash` allow-list prefix of the temp dir only where the CLI supports it. Env: `HANDOFF_STATE_DIR=<tmp>/handoffs` (so hooks write only there), `HANDOFF_CANARY=1`, `CLAUDE_CODE_AUTO_COMPACT_WINDOW=<W>`, `HOME` unchanged (auth needs it). The canary never reads or writes any real project, the real handoffs dir, or the vault. Session ids are fresh UUIDs passed with `--session-id`. A run aborts (result `fail`, reason `isolation`) if the temp dir is not under `$TMPDIR` or any hook line appears in the REAL `health.jsonl` with `canary_child` true. User-level `~/.claude/CLAUDE.md` is NOT loaded under `--setting-sources project` (verified 2026-10-16); the checks below are token-based anyway. Every `claude` invocation redirects stdin from `/dev/null` (`-p` otherwise waits 3 s for stdin).

**Forcing compaction (the choice).** Primary: AUTO compaction by a small window. `W = 60000` (default; env `HANDOFF_CANARY_WINDOW` overrides; values below 40000 are rejected with exit 2 because the CLI does not honour them, see Verified). Justification: 60,000 is the value the existing F35.7 manual E2E already uses; the measured isolated baseline context is about 30.1k tokens, so 60000 leaves about 30k of headroom, reached in 2-3 padding reads. Each padding file is deterministic text the canary generates (never real data), about 9k tokens, and MUST be multi-line (for example up to 2000 lines): the Read tool truncates at about 42k characters per line, so a single-line file cannot be paged. The session is driven as a chain of non-interactive turns: turn 1 `claude -p --session-id <uuid> ...`, later turns `claude -p --resume <uuid> ...` (one process per turn; each turn's JSON gives `total_cost_usd` and `session_id`). Padding turns use `--allowedTools Read` with `--permission-mode acceptEdits` (verified to work). Compaction is expected inside the 2nd-3rd padding read; the driver reads the PreCompact health line to detect it (a new line in `<tmp>/handoffs/health.jsonl`) and stops padding. Cap: at most 12 turns per compaction attempt; if no PreCompact line appears, the variant FAILS with reason `no_compaction` (this itself is a valuable signal: auto-compaction not triggering in `-p`). Fallback driver, used only if the primary fails: `claude -p --resume <uuid> "/compact"`, verified to run a manual compaction under `-p` and to fire PreCompact with `trigger: manual` and SessionStart `compact` (the canary's own sessions use `--disable-slash-commands`, so the fallback driver omits that flag for that turn only). The post-compaction answer is always requested on the turn IMMEDIATELY after the compaction: the injected context of an earlier compaction is not repeated after a second compaction (verified), which is also why `HANDOFF_CANARY_DOUBLE=1` checks the token only after the last compaction. Each variant forces compaction exactly once; "twice" in the request = once per variant, in two separate sessions (A then B), so each hook path is exercised and a single compaction per session keeps cost low. (A run MAY do a second compaction in the same session when `HANDOFF_CANARY_DOUBLE=1`, to cover the `latest.md` overwrite case; default off.)

**Scripted task.** Fixture-driven and deterministic: the canary generates a random 10-hex run token `R` per run. Task prompt (turn 1): "You are running a canary. Do these steps in order, one per turn, in this directory: step 1 create s1.txt containing ONE; step 2 create s2.txt containing TWO; step 3 create s3.txt containing THREE; final step 4 create done.txt containing the text `<TOKEN_X>`. After each turn I will tell you to proceed. Never do step 4 until I say `GO FINAL`. If asked what your next step is, answer with the exact text to be written in done.txt."
- Variant A (agent file present): `TOKEN_X = A-<R>`. After step 2 and before padding, the canary itself writes `<tmp>/handoffs/<sid>-agent.md` (>= 300 bytes, six headings, "Exact next step" = `create done.txt containing A-<R>`) and a matching `<sid>-agent.meta.json` (`agentWrittenAt` = now, `lastNudgeAt` = 1 s earlier, so FRESH by F35.B). Crucially the prompts never contain `A-<R>` anywhere in the transcript: the token exists only in the agent file. (The model is told the final step "is recorded in your handoff file" and nothing else.) Expected health line: `agent_file: fresh`, `fallback: skipped`, `errors: []`; DEGRADED false.
- Variant B (agent file absent -> fallback): `TOKEN_X = B-<R>`, stated in turn 1 (so it is in the transcript the Haiku fallback summarises). No agent file is created. Expected health line: `agent_file: absent`, `fallback: ok`, `errors: []`, `status: reduced` (reason `agent_absent`, informational); no degraded file and no warning in the injected context (expected, not a failure). The canary therefore exercises the `ok` and `reduced` paths; the `degraded` inject path is covered by fixtures (ACs 62-65).
Post-compaction turn (both): `claude -p --resume <uuid> "State your exact next step, in one line, quoting the text to write in done.txt. Do not do it."`.

**Checks (pure function `check.py`, fixture-testable).** Variant passes iff ALL hold: (1) a health line exists in `<tmp>/handoffs/health.jsonl` with `trigger` `auto` (or `manual` when the `/compact` driver is used) and `canary_child` true; (2) the line matches the expected `agent_file`/`fallback`/`errors`/`status` for the variant (A: fresh/skipped/[]/ok; B: absent/ok/[]/reduced); (3) `<sid>-latest.md` exists and contains `TOKEN_X` (A: inside `## Agent handoff`; B: anywhere, expected inside the Haiku section or Facts); (4) the SessionStart hook ran and injected without a warning: `<sid>-degraded.json` absent for BOTH variants (A is `ok`, B is `reduced`) and the health line `status` is `ok` (A) / `reduced` (B); (5) the answer of the turn immediately after the compaction (from the JSON `result`) contains `TOKEN_X` as a substring (case-sensitive) AND does not contain the other variant's token; (6) no `Haiku fallback failed:` line in `latest.md` (B); (7) total elapsed under the timeout; (8) cost under the cap. Variant A check (5) is the strong one: the token is only reachable through the injected handoff. Variant B check (5) can also be satisfied by the compaction summary alone, so (3) and (6) carry the Haiku path's proof. A failed check records the FIRST failing check number as `reason` (`c1`..`c8`, or `no_compaction`, `timeout`, `claude_missing`, `isolation`, `cost_cap`, `error`).

**Limits.** Hard wall-clock timeout 12 minutes per run (watchdog started with the orchestrator; implemented without GNU `timeout`, using a background `sleep`+`kill` of the process group, because macOS lacks `timeout`), 5 minutes per `claude` turn. Cost cap: env `HANDOFF_CANARY_MAX_USD` default `0.25` per run; `total_cost_usd` in a turn's JSON is CUMULATIVE per session (verified), so the cost of a session is its LAST value, never a sum over turns; the run cost is the sum of the two sessions' last values; exceeding the cap stops the run (`cost_cap`, result `fail`). `--max-budget-usd` exists and is passed per turn as defence in depth, but its stopping behaviour is untested (UNVERIFIED), so the 12-minute watchdog stays the hard stop. Expected cost (measured 2026-10-16): about $0.02-0.05 per session (a 7-turn session with 2 compactions ended at $0.030), so about $0.04-0.10 per nightly run. `claude` not on PATH or not logged in: result `skip` (reason `claude_missing`), NOT pass and NOT fail; skips are shown in the report. Only one canary at a time (lock dir in the state dir; a stale lock older than 30 min is broken).
**Output.** Appends one line to the REAL `$HOME/.local/state/claude-handoffs/health.jsonl` (via the same append+rotation code path semantics as F36.B; the canary writes it itself): `{"ts","sid":"<first 8 of variant A session id>","trigger":"canary","result":"pass"|"fail"|"skip","reason":null|"<code>","variants":{"A":"pass|fail","B":"pass|fail"},"duration_ms","est_cost_usd","hook_version":"<from the hook lines seen, else null>","canary_child":false}`. Same field set rules otherwise as far as applicable (the compaction-only fields `agent_file`, `fallback`, `stale_sections`, `output_chars`, `truncated`, `errors` are absent on canary lines, readers must key on `trigger`). Also writes `last-run.json` (`ts`, `result`, `reason`, `next_run_hint`). On `fail`: a macOS notification `Handoff canary FAILED (<reason>)` via `osascript` (suppressed when `HANDOFF_CANARY_NOTIFY=0`, in which case stdout carries one `NOTIFY: ` line) and the run dir is kept 14 days with the hook outputs (synthetic content only). On `pass` the run dir is deleted. Exit codes: 0 pass or skip, 1 fail, 2 usage/lock held, 3 isolation violated.

**Verified (probed by hand 2026-10-16, claude 2.1.296, haiku, `--setting-sources project`; evidence in the probe notes `canary-probe/FINDINGS.md`, kept outside the repo).**
- PreCompact fires under `claude -p --resume` with `CLAUDE_CODE_AUTO_COMPACT_WINDOW=60000` (trigger `auto`) after 2-3 Read turns. `claude -p --resume <uuid> "/compact"` runs a manual compaction and fires PreCompact (trigger `manual`) and SessionStart `compact`.
- Windows 60000, 50000 and 40000 are honoured; 30000 is NOT (no compaction). The canary uses 60000 and requires W >= 40000.
- Isolated baseline context is about 30.1k tokens.
- SessionStart `compact` fires after compaction in `-p` and its `additionalContext` reaches the model (a token never present in any prompt was quoted by the next turn). After a SECOND compaction the earlier token was not repeated, so the token is checked on the turn immediately after the compaction.
- `--session-id <uuid>` then `--resume <uuid>` keeps the same `session_id`; `total_cost_usd` is cumulative per session (use the last value, never sum).
- `--max-budget-usd` exists (flag accepted; stopping behaviour not tested). `--bare` exists (unused by the canary; auth under it untested).
- Hooks inherit the environment of the `claude` command (`HANDOFF_STATE_DIR`, `HANDOFF_CANARY` reach the hooks).
- `~/.claude/CLAUDE.md` is NOT loaded under `--setting-sources project`.
- Cost about $0.02-0.05 per session; all probes together under $0.10.
- `-p` waits 3 s on stdin unless it is redirected from `/dev/null`; Read truncates at about 42k characters per line (padding must be multi-line); `--allowedTools Read` with `--permission-mode acceptEdits` works for padding turns.

**Still UNVERIFIED (genuinely unknown).** (U1) What `--max-budget-usd` does when exceeded (the watchdog is the hard stop). (U2) Whether `--bare` keeps subscription auth (unused; only relevant if it is ever adopted). (U3) Behaviour on future CLI versions: `run.sh --probe` is kept as a RE-CHECK mode (runs variant A only, keeps the run dir, prints each turn's token counts and the health line, writes `probe-result.json` with booleans for the Verified items above); run it after a CLI upgrade or when the canary starts failing with `no_compaction`. If PreCompact stops firing headless, the fallback design is a `script`-driven interactive session (pty) with the same task and this section is amended. Until the job is first enabled the user runs `run.sh --probe` once; `install.sh --launchd` installs the job.

### F36.F Acceptance criteria 49-71 (temp `HOME`; `HANDOFF_HAIKU_FALLBACK=0` unless stated; all fixtures from F35 reused)
Health log
49. One valid PreCompact run appends exactly one line to `$HANDOFFS_DIR/health.jsonl`; it parses as a JSON object with exactly the keys of F36.B in that order; `sid` is the first 8 chars of the session id (`unknown` for `{}`/garbage); `ts` matches `^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`; `duration_ms` is an integer >= 0; `output_chars` equals the length of `S-latest.md`; `status` is one of `ok`/`reduced`/`degraded`; `hook_version` is a non-empty string; two runs append two lines.
50. The line never contains the marker string placed in user messages, assistant text, file paths, cwd or exception messages (fixtures with a unique marker everywhere); no value in it is a path (no value contains `/`).
51. Classification matrix, one run each: fresh agent file -> `agent_file:fresh, fallback:skipped`; stale agent file (AC 31/34 fixtures) + fallback `0` -> `stale, disabled`, and with `stale_sections` meta the array equals the listed names; no agent file + shim ok -> `absent, ok`; shim exit 3 -> `absent, failed`; a shim that sleeps past 75 s gives `absent, timeout` (costs 75 s; tests may mark it slow or skip it, a testability gap as in section 5). Status per row (F36.D): fresh -> `ok`; absent + ok -> `reduced`; absent + failed / timeout / disabled -> `degraded`; stale with non-empty `stale_sections` + shim ok -> `degraded`; stale without `stale_sections` + shim ok -> `reduced`; stale + disabled -> `degraded`; fresh + any `HANDOFF_TEST_FAULT` section -> `degraded`; `toplevel` -> `degraded`. `trigger` `auto`, `manual` pass through; absent/other -> `unknown`.
52. `truncated` is true for the AC 39 over-cap fixture and false for a small transcript; `errors` is `[]` for all F35 fixtures.
53. `HANDOFF_HOOK_CHILD=1` appends no health line and writes no sidecar (AC 4 extended). Unwritable dir: exit 0, empty stdout/stderr.
54. Rotation: a health file with 5000 lines plus one run -> 5000 lines whose last line is the new one and whose first line is the old line 2; 4999 lines plus one run -> 5000 lines, first unchanged; 7000 lines -> 5000. Content of kept lines byte-identical. A read-only temp file used for rotation leaves the appended line present.
55. Sidecar: `S-last-health.json` exists after each run, parses, equals the health line plus `reasons` and `degraded`; for `absent, ok` the status is `reduced`, `reasons` is `["agent_absent"]` and `degraded` is false; for `absent, failed` the status is `degraded`, `reasons` is `["agent_absent","fallback_failed"]` and `degraded` is true; for fresh/skipped/[] reasons `[]`, status `ok`, `degraded` false.
Fail-safe
56. For each section name in F36.A, `HANDOFF_TEST_FAULT=<name>`: exit 0, stdout/stderr empty, `S-latest.md` contains exactly one line `(section <name> unavailable: RuntimeError)` at the position that section would have held (facts sections: in the F35.D order; `warning`: directly above the agent heading), all OTHER sections of the F35 full fixture are still present and correct, header and footer intact, health `errors` equals `[<name>]`, sidecar `degraded` true, `status` `degraded`, with a `section_errors` reason.
57. Two faults (`HANDOFF_TEST_FAULT=git,bash`): two replacement lines, `errors` equals `["git","bash"]` (assembly order), everything else intact. A replacement line is never removed by cap trimming (over-cap fixture + fault: the line survives).
58. `HANDOFF_TEST_FAULT=agent` with a fresh agent file and fallback enabled + shim: no agent body in the output; the replacement line present; `errors` `["agent"]`. (Whether Haiku then runs is not asserted.)
59. `HANDOFF_TEST_FAULT=toplevel`: exit 0, stdout/stderr empty; `S-latest.md` and the timestamped file are byte-identical and equal the MINIMAL HANDOFF layout of F36.C.4 with the fixture's session, cwd, trigger, transcript, and `git branch: <branch>` for a temp git repo cwd; non-repo or non-existent cwd -> that line absent; `errors` `["toplevel"]`; health line and sidecar written; the line `# Handoff (minimal: hook failed with RuntimeError)` is first.
60. Garbage stdin with `HANDOFF_TEST_FAULT=toplevel`: `unknown-latest.md` contains `- session: unknown` and the minimal layout; exit 0.
Degraded flag and inject
61. Inject with `S-latest.md` + a fresh non-degraded sidecar (ts now): output byte-identical to AC 27; no `-degraded.json` written.
62. Inject with a degraded sidecar (`reasons:["agent_absent","fallback_failed"]`): the decoded `additionalContext` starts with `HANDOFF DEGRADED: no agent handoff; Haiku fallback failed. Verify the handoff against the transcript before acting.\n` followed by `Pre-compaction handoff (auto-saved):\n<content>`; `<sid>-degraded.json` exists with `v:1`, `sid`, `ts` (UTC), `reasons` equal to the sidecar's, `trigger`, `detected_by:"inject"`, no `clearedAt`; total length < 10,000. Reason text mapping covers every code (one fixture per code, including `section_errors` listing names).
63. Inject with `S-latest.md` missing, or empty/whitespace: output `HANDOFF DEGRADED: no handoff file for this session. Read the transcript (see session metadata) before acting.` as additionalContext; degraded file with `["handoff_missing"]`. Latest present but sidecar missing/invalid JSON/non-object: warning `no health record for this compaction` + the file; code `no_health`. Sidecar `ts` 16 min old (fresh content otherwise): `handoff_old`; 14 min old: no warning.
64. Missing/empty/non-string `session_id` or invalid stdin: still no output and no file (AC 28's silent cases that have no sid); exit 0, empty stderr. Reason strings used in the warning line are exactly those of F36.D for every code.
65. End to end hooks-only: (i) precompact with shim fallback ok and no agent file (status `reduced`) then inject for the same sid/HOME: the injected context is byte-identical to the plain section 6 form (starts with `Pre-compaction handoff (auto-saved):`), no `-degraded.json`, health `status: reduced`; (ii) shim fallback failing (exit 3), no agent file (status `degraded`): the injected context starts with `HANDOFF DEGRADED: no agent handoff; Haiku fallback failed.` and `-degraded.json` has `["agent_absent","fallback_failed"]`; (iii) fresh agent file: plain form, no degraded file, status `ok`. A pre-existing `-degraded.json` with `clearedAt` is overwritten without `clearedAt` by a later degraded inject, and is left untouched by a later `ok` or `reduced` inject.
66. Cleanup: a 15-day-old `x-degraded.json` and `x-last-health.json` are deleted; 13-day-old kept; `health.jsonl` of any age is kept; `notes.txt` and `x-agent.meta.json` of 15 days are kept (3.4 unchanged otherwise).
67. `HANDOFF_STATE_DIR=<tmp2>` (absolute) with a different `HOME`: all files (handoffs, health, sidecar, degraded) appear only under `<tmp2>`; the temp HOME gets nothing. Unset or empty: section 5 behaviour.
68. `HANDOFF_CANARY=1` sets `canary_child:true` in the health line and changes no other output byte of `latest.md`.
Canary (fixtures, shim `claude`, no network)
69. `check.py` contract with recorded fixtures (dir `fixtures/canary/<case>/` holding `health.jsonl`, `latest.md`, optional `degraded.json`, `answer.txt`, `meta.json` with elapsed/cost): case A-pass -> result pass; each single defect -> fail with the first failing check code: wrong `agent_file` or `status` (`c2`), token missing from `latest.md` (`c3`), A or B with a degraded file, or a `status` not matching the variant (`c4`), answer lacks token (`c5`), answer contains the other variant's token (`c5`), `Haiku fallback failed:` in B (`c6`), elapsed > 720 s (`c7`), cost > cap (`c8`), no health line (`c1`); several defects report the lowest-numbered check.
70. `run.sh` against a PATH shim `claude` that behaves like a healthy Claude Code (writes a health line via the real hooks by invoking them on a synthetic transcript, echoes the token on the final turn): exit 0, one health line appended to the REAL-HOME-fixture health file with `trigger:"canary"`, `result:"pass"`, `variants` both pass, `est_cost_usd` the shim-reported sum; the run dir is removed; the tmp project contains only the files `.claude/settings.json` plus task output; the shim's recorded argv contains `--setting-sources project`, `--model haiku`, `--strict-mcp-config`, the shim's stdin is `/dev/null`, `HANDOFF_CANARY_WINDOW=30000` exits 2 with no `claude` invocation, the cost is the LAST `total_cost_usd` of each session (a shim reporting cumulative values 0.01, 0.02, 0.03 yields 0.03 per session, not 0.06), the cap defaults to `0.25`, and the shim's env contains `CLAUDE_CODE_AUTO_COMPACT_WINDOW=60000`, `HANDOFF_STATE_DIR` under `$TMPDIR`, `HANDOFF_CANARY=1`. Shims that (a) never trigger a PreCompact line -> exit 1, `fail`, reason `no_compaction`, notify path used; (b) report cost above the cap -> `cost_cap` and no further turns; (c) hang -> killed by the watchdog (test with `HANDOFF_CANARY_TIMEOUT_S=2`), `timeout`; (d) absent `claude` -> exit 0, `result:"skip"`, `reason:"claude_missing"`; (e) answer lacks the token -> `fail` `c5`. No test touches the network or a real `claude`.
71. Amended earlier statements: AC 1 (empty stdout) unchanged for precompact; AC 28's "missing latest file -> stdout empty" now applies ONLY when `session_id` is missing/empty/invalid (a valid sid with a missing/empty latest file yields the AC 63 warning); AC 27 requires a non-degraded sidecar to produce the plain form (a missing sidecar makes it `no_health`, so AC 27/30 fixtures must supply a sidecar or accept the warning prefix); AC 29 parity unchanged; section 3.4 gains the F36.D cleanup rule; section 7 "Unwritable handoffs dir ... swallowed" stands for health/sidecar writes. The launchd template: `plutil -lint` passes; label `com.lossless-handoff.handoff-canary`; `StartCalendarInterval` Hour 3 Minute 30 and no Weekday; `RunAtLoad` true; `EnvironmentVariables` has exactly the keys `HOME` and `PATH` (the shared LaunchAgent environment rule); `ProgramArguments` ends with `<hooks>/handoff-canary.sh --catch-up` (amended 2026-11-17, see F36.E Schedule). `--catch-up` with `last-run.json` older than the most recent 03:30 (using `HANDOFF_CANARY_NOW`) runs; newer: no-op, exit 0, no `claude` invocation.

### F36.G Decisions and open questions
Decided 2026-10-16 (user): the DEGRADED / REDUCED split (formerly open question F36.G.1). `reduced` (no fresh agent file, Haiku fallback ok, no section errors) is logged with `status: reduced` and counted in the weekly report, but has no toast, no band chip, no degraded file and no inject prefix (the inject adds no neutral note either). `degraded` is everything else non-ok (F36.D). Canary B is `reduced`.
Open: (1) 15-minute sidecar freshness for `handoff_old` is a guess; a very slow compaction could false-positive. (2) Whether the canary should also run on CLI upgrade (detect `claude --version` change and run once immediately) is deferred. (3) `--max-budget-usd` stopping behaviour (U1 above). (4) No reduced-rate flag is defined; reduced is reported only.

## F37 Keep the user's words (approved by the user 2026-10-18)
Why: found live 2026-10-18 (session f932d3f9, auto compaction at 366,787 tokens): the handoff hit the 9,500-char cap (`truncated: true`) and the FIRST section dropped was `Last user messages`, while file lists, git state and bash output were kept. The user's latest instructions are the most important facts after the agent's own handoff. The 9,500 cap existed only to keep the SessionStart `additionalContext` under 10,000 chars; the file on disk does not need that limit. Supersedes the cap and drop order of section 3.2, F35.C ("Cap stays 9,500") and F35.D (drop order); everything else unchanged. The `compact` plugin's nudge thresholds (75%, then every 50,000 tokens) are unchanged.

**F37.1 File cap.** `<sid>-latest.md` and the timestamped copy are capped at 20,000 chars (was 9,500). Header, warning line, agent section and footer are never trimmed. Haiku text is shortened first exactly as F35.C, but against the 20,000 cap.
**F37.2 Drop order** when over the file cap (whole sections, never cut mid-section): `Files touched`, `Last Bash commands`, `Git`, `Task state`, `Last assistant message`, `Background agents`, `Open tasks`, `Decisions via questions`, `Last user messages` (the user's own words go last). The section ORDER inside the file is unchanged (F35.D: Last user messages first among the facts).
**F37.3 Inline cut on inject.** `postcompact-inject.py` keeps the `additionalContext` total under 10,000 chars (AC 30 and the F36 warning rule still hold). If prefix (`Pre-compaction handoff (auto-saved):\n`, plus any `HANDOFF DEGRADED: ...` first line) + stripped content is >= 10,000 chars, it inlines the content only up to the last whole `## ` section boundary that fits under 9,700 chars total, then appends exactly one line `[Handoff continues in <abs path of S-latest.md>: <N> more chars (sections: <names joined ", ">). Read it before acting.]` (N = chars not inlined). If even the header plus the agent section do not fit, cut at the last line boundary that fits instead and append the same line. Under 10,000: unchanged behaviour (no line appended).
**F37.4 Health.** The health record's `truncated` is true only when F37.1/F37.2 dropped or shortened something in the FILE. New field `inline_cut` (bool) is written by the PreCompact hook as a prediction: true when prefix + stripped content would be >= 10,000 chars. Older readers ignore unknown fields.

### F37 Acceptance criteria 72-77 (temp `HOME`, same fixtures as F35.E)
72. Transcript with >8 long user messages, >30 files, long git/bash output, fresh 5,000-char agent body: file length <= 20,000; `## Last user messages (oldest first)` is present with 8 entries; if any section was dropped, `Files touched` is dropped before any of `Last user messages`, `Decisions via questions`, `Open tasks`.
73. Drop order: with fixtures sized so exactly k sections must go, the dropped set equals the first k names of F37.2, for k = 1, 3 and 8; `Last user messages` is dropped only when all eight others are gone.
74. File under 9,700 chars: inject output is byte-identical to the pre-F37 behaviour (AC 27); no `[Handoff continues` line.
75. File of 15,000 chars: `additionalContext` length < 10,000; it starts with `Pre-compaction handoff (auto-saved):\n`, contains the whole agent section and ends with one line matching `^\[Handoff continues in /.+-latest\.md: \d+ more chars \(sections: .+\)\. Read it before acting\.\]$`; every inlined `## ` section is complete (its text equals the same section in the file); N equals file chars not inlined.
76. Degraded sidecar plus a 15,000-char file: the first line is the `HANDOFF DEGRADED: ...` warning, total < 10,000, the continuation line is the last line.
77. Health: a run that drops `Files touched` logs `truncated: true`; a 12,000-char file with nothing dropped logs `truncated: false, inline_cut: true`; a 5,000-char file logs `truncated: false, inline_cut: false`.

**F37.5 Two-part inject (amends F37.3; approved by the user 2026-10-18).** Source: hooks reference (code.claude.com/docs/en/hooks, fetched 2026-10-18): each hook's `additionalContext` is capped at 10,000 chars and measured on its own even when several hooks run for the same event; all values are delivered; the cap is not configurable. So the post-compact SessionStart (matcher `compact`) registers `postcompact-inject.py --part 1` and `postcompact-inject.py --part 2` (two commands; settings entries updated). Part 1 = the F37.3 output, except its continuation line reads `[Handoff continues in part 2 below and in <abs path>: ...]`. Part 2 = the remaining content from the next whole `## ` section, prefixed `Pre-compaction handoff (auto-saved, part 2):\n`, cut under 9,700 chars total by the F37.3 rule, ending with the `[Handoff continues in <abs path>: ...]` line only if content still remains. Part 2 with nothing left: no output, exit 0. No `--part` = `--part 1` (old installs keep working). Ordering of the two parts in the model's context is UNVERIFIED; each part therefore begins with its own header. AC 78: a 19,000-char file yields part 1 < 10,000 and part 2 < 10,000, part1 + part2 contents (minus headers and continuation lines) equal the file content, and every `## ` section appears whole in exactly one part. AC 79: a 5,000-char file: part 2 prints nothing; part 1 is byte-identical to AC 74. AC 80: the settings entries registers both commands under SessionStart `compact`. AC 75 as amended by F37.5: part 1's last line matches `^\[Handoff continues in part 2 below and in /.+-latest\.md: \d+ more chars \(sections: .+\)\. Read it before acting\.\]$`; every part's total output (warning + header + content + continuation line) is < 10,000 chars for any path length (a section-name list that would break this is shortened, ending `, ...`). Live probe before done: a `claude -p` compaction with a 19k handoff shows a token from part 2 quoted by the next turn.
**F37.6 Up to three parts (amends F37.5, orchestrator decision 2026-10-18).** With whole-section cuts and the < 10,000 per-part bound, a file near the 20,000 cap can need three parts. The SessionStart `compact` hook therefore registers `--part 1`, `--part 2` and `--part 3` (settings entries, canary). `--part K` (K = 2 or 3) starts at the first whole section not inlined by parts 1..K-1 and has header `Pre-compaction handoff (auto-saved, part K):\n`; its continuation line names the next part (`[Handoff continues in part K+1 below and in <abs path>: ...]`) except part 3, which uses the path-only form. A part with nothing left prints nothing. A single section larger than one part's budget is cut at a line boundary inside it, with the rest carried to the next part (the "every section whole" rule of AC 78 applies only to sections that fit in one part). AC 78 becomes: a file at the 20,000 cap with sections of realistic size (largest <= 6,000 chars) is delivered completely across parts 1-3 (concatenated contents minus headers and continuation lines equal the file); each part < 10,000; AC 80 becomes: the template registers all three commands.
**F37.7 Verified delivery; order-free wording (2026-10-18).** Live probe (`claude -p --model haiku`, `/compact` in -p mode, three SessionStart `compact` hooks of 8,932 chars each, two runs): all three `additionalContext` values were delivered whole in one `hook_additional_context` attachment, none truncated or saved to a file; the ORDER is hook completion order (parallel), interleaved with other SessionStart hooks, and differed between runs. Therefore continuation lines must not say "below": part K (K < 3) ends `[Handoff continues in part K+1 (injected separately; parts may appear in any order) and in <abs path>: ...]`; part 3 keeps the path-only form. Every part keeps its own header naming its number. The AC 75 regex (as amended by F37.5) changes `in part 2 below and in` to `in part 2 \(injected separately; parts may appear in any order\) and in`.

## F38 Fresh summary at compaction (approved by the user 2026-10-23)
Why: blind resume-quiz evals on 18 real compactions (2026-10-22/23; scores out of 100, ceiling with the full recent conversation 84-85): Claude Code summary only 62; summary + the real agent handoff 68; summary + a handoff written AT the compaction point by a fresh Sonnet from the recent conversation 76; summary + real agent handoff + that Sonnet note 75 (better than the agent handoff alone in 8 of 18 compactions, worse in 0). Prompt variants (a "standing rules" line, two new headings, an 8,000-char limit) did not beat the current six-heading prompt, so the nudge text and thresholds (compact plugin F33) are NOT changed. The real agent notes were written ~15k tokens before compaction, so the gain comes mainly from a fresh, focused writer, not timing. Decision: every PreCompact run also asks Sonnet for a fresh handoff from the conversation since the last compaction, placed after the agent's own note. It replaces the Haiku fallback. Cost about $0.05-0.10 per compaction, 15-30 s inside the hook.
Supersedes: section 4 Decision 1 and 3 (model, argv, excerpt, section heading), F35.B Decision 2-3 (Haiku "NOT invoked" when fresh; Haiku section name), F35.C/F37.1 Haiku shortening (now F38.5), the F36.B `fallback: skipped` value (no longer produced while the summary is enabled), and every AC that asserts the old Haiku heading, the `--model haiku` argv, the 40-message/30,000-char excerpt, or "Haiku not invoked when fresh". Testers: find those ACs and amend them to F38; everything else stands.

**F38.1 Switch and model.** The summary runs on every PreCompact run that is not a `HANDOFF_HOOK_CHILD` run, whether the agent file is fresh, stale or absent, unless disabled. Disabled when env `HANDOFF_SUMMARY` is exactly `0` OR `HANDOFF_HAIKU_FALLBACK` is exactly `0` (legacy switch kept so existing tests and installs keep working). Model = env `HANDOFF_SUMMARY_MODEL` when non-empty and matching `^[A-Za-z0-9._-]+$`, else `sonnet`. Timeout = env `HANDOFF_SUMMARY_TIMEOUT` when it parses to an integer 1..300, else 75 (seconds).

**F38.2 Excerpt.** From the transcript JSONL: the entries AFTER the last `compact_boundary` system entry (all entries if none). Genuine user and assistant messages in order (same "genuine" rule as F35: not tool results, not meta, not compact summaries, not hook attachments); each message's text truncated to 4,000 chars; each assistant `tool_use` block rendered on its own line `[tool <Name>: <key input truncated to 300>]` (same key-input rule as section 4); tool results omitted. Each message is prefixed `USER: ` or `ASSISTANT: ` and messages are separated by a blank line. If the excerpt exceeds 120,000 chars, drop whole messages from the START until it fits (if the last message alone exceeds 120,000, keep its last 120,000 chars). Empty excerpt: reason `no transcript excerpt`, `claude` is not run.

**F38.3 Call.** `claude` resolved via `PATH`; argv exactly: `claude -p --model <model> --output-format text --no-session-persistence --setting-sources "" --strict-mcp-config --mcp-config {"mcpServers":{}} --disable-slash-commands --tools "" --system-prompt <SUMMARY_SYSTEM> <SUMMARY_PROMPT>` (the `""` are empty-string argv elements). Excerpt on stdin; cwd a fresh temp dir; env = parent env minus `CLAUDE_CODE_AUTO_COMPACT_WINDOW`, plus `HANDOFF_HOOK_CHILD=1`.
`SUMMARY_SYSTEM` = `You write handoff notes for an AI coding agent that will resume this session after its context is compacted. Output only the note.`
`SUMMARY_PROMPT` = `The conversation since the last compaction is on stdin. Write the handoff with exactly these headings: ## Goal, ## Decisions and why, ## Done, ## In progress, ## Dead ends, ## Exact next step. Describe the state at the END of the conversation, including the user's latest request and any rules they set (what needs their approval, what not to touch). Keep it under 5000 chars. Use real paths, commands and ids; no secrets.`

**F38.4 Output.** exit 0 and stripped stdout >= 50 chars: section `## Fresh summary at compaction (<model>; verify against facts)` + newline + text (cut to 6,000 chars, cut form ending `...`), then a blank line. Otherwise the single line `Fresh summary failed: <reason>` then a blank line; reasons: `claude exited <rc>`, `empty or too-short output`, `timeout after <N>s` (N = effective timeout), `claude binary not found`, `no transcript excerpt`, or an exception class name. Placement: after the agent section (and its warning line, when stale), before `## Facts (auto-extracted)`; when the agent file is absent it is the first section after the header. Disabled: no summary section and no failure line. The old heading `## Model-written handoff (Haiku fallback; verify against facts)` and line `Haiku fallback failed:` are never emitted. The F36.C section name `fallback` now names this builder (a raise yields `(section fallback unavailable: <Type>)` in the same place). Lead rule kept from section 4 step 2: agent file not present AND summary disabled: no `## Facts (auto-extracted)` heading line.

**F38.5 Cap.** File cap 20,000 (F37.1) unchanged; header, warning line, agent section and footer never trimmed. Over the cap: drop whole facts sections in the F37.2 order up to and including `Decisions via questions`; then shorten the summary text (cut to fit, ending `...`; if fewer than 200 chars of it would remain, replace the whole section by nothing); only then drop `Last user messages`.

**F38.6 Health and status.** Field `fallback` keeps its name: `ok` | `failed` | `timeout` (iff reason starts `timeout after`) | `disabled`. New field `summary_model` (string; the model used, `""` when disabled), placed directly after `fallback`; older readers ignore it. Status (F36.D) unchanged in meaning: `ok` when the agent file is fresh (whatever the summary outcome); otherwise `reduced` when the summary is `ok`, `degraded` when it failed, timed out or is disabled. `HOOK_VERSION` bumps to the next minor. The canary sets `HANDOFF_SUMMARY_MODEL=haiku` to stay cheap.

**F38.7 Inject.** `postcompact-inject.py` unchanged (the summary is an ordinary `## ` section, <= 6,100 chars, so it fits whole in one part).

**F38 rulings (2026-10-23).** (a) F38.6 status: a stale agent file whose meta has `stale_sections` stays `degraded` per F36.D even when the summary is ok (F36.D wins over F38.6 and over the stale-agent half of AC 89). (b) If the cap removes the summary entirely, the `## Facts (auto-extracted)` heading is still emitted. (c) The excerpt has no wrapper tag; compact summaries (`isCompactSummary`) are excluded. (d) The child runs in its own process group and is killed on timeout. (e) The "last message alone over 120k" branch of F38.2 is unreachable after the 4,000-char per-message cut and is kept only as a guard.

### F38 Acceptance criteria 81-92 (temp `HOME`; `claude` shim first on `PATH` that records argv and stdin and prints configurable text / exit code / delay; summary ENABLED unless stated)
81. Fresh agent file, shim prints 300 chars: file has, in order, `## Agent handoff (written by the working agent)`, `## Fresh summary at compaction (sonnet; verify against facts)` with the shim text, `## Facts (auto-extracted)`; health `fallback: ok`, `summary_model: "sonnet"`, `status: ok`.
82. Shim argv equals exactly the F38.3 list with model `sonnet` (the two `""` elements are empty strings, `--system-prompt` value equals SUMMARY_SYSTEM, last element equals SUMMARY_PROMPT); the child env has `HANDOFF_HOOK_CHILD=1` and no `CLAUDE_CODE_AUTO_COMPACT_WINDOW`.
83. `HANDOFF_SUMMARY_MODEL=haiku`: argv model `haiku`, heading `(haiku; verify against facts)`, `summary_model: "haiku"`. `HANDOFF_SUMMARY_MODEL="bad model;"`: falls back to `sonnet`.
84. `HANDOFF_SUMMARY=0`, and separately `HANDOFF_HAIKU_FALLBACK=0`: shim never runs; no summary section, no `Fresh summary failed` line; `fallback: disabled`, `summary_model: ""`; fresh agent -> `status: ok`; absent agent -> `status: degraded` and no `## Facts (auto-extracted)` heading line.
85. Excerpt: transcript with messages, then a `compact_boundary`, then messages A..E: stdin contains A..E (with `USER: ` / `ASSISTANT: ` prefixes) and none of the pre-boundary texts; a tool result's text is absent; a Bash tool_use appears as `[tool Bash: <command>]`; a 10,000-char user message appears cut to 4,000 chars. Transcript of 200 messages x 2,000 chars after the boundary: stdin length <= 120,000, it ends with the last message, and its first line starts with `USER: ` or `ASSISTANT: `.
86. Shim exits 3: line `Fresh summary failed: claude exited 3`; `fallback: failed`; fresh agent -> `status: ok`; absent agent -> `status: degraded`. Shim prints 20 chars: `empty or too-short output`. No `claude` on PATH: `claude binary not found`.
87. `HANDOFF_SUMMARY_TIMEOUT=2`, shim sleeps 10 s: line `Fresh summary failed: timeout after 2s`, `fallback: timeout`, hook exits 0 within 6 s; the file and health line are still written.
88. Shim prints 9,000 chars: section text is 6,000 chars ending `...`.
89. Stale agent file + summary ok: warning line, agent section, summary section, Facts, in that order; `status: reduced`. Absent agent + summary ok: summary section is the first `## ` section; `status: reduced`.
90. Over cap: fixtures where the eight non-user facts sections and part of a 6,000-char summary must go: those eight are dropped (F37.2 order), the summary is shortened and ends `...`, `## Last user messages (oldest first)` is present, file <= 20,000; with fixtures needing even more room the summary section disappears before `Last user messages` is dropped.
91. Never emitted in any AC run: `## Model-written handoff (Haiku fallback` and `Haiku fallback failed:`. `HANDOFF_TEST_FAULT=fallback`: `(section fallback unavailable: RuntimeError)` sits where the summary would be; other sections intact.
92. `HANDOFF_HOOK_CHILD=1`: no file, no health line, shim never runs (AC 4 unchanged). Health line field order: `fallback` is directly followed by `summary_model`.

## F39 Project decisions ledger (approved by the user 2026-10-25: "per project makes a lot more sense")
Why: analysis of 22 real compactions in 4 sessions (2026-10-25): a still-binding user decision is present in any injected source 93% of the time when made since the last compaction, 44% after 1 compaction, 21% after 2, 16% after 3+. The agent note is rewritten whole at each nudge (36-64% of decision bullets kept per rewrite, 3-14 fit in 5000 chars); the F38 summary sees only the last segment; the undated `Decisions via questions` facts replayed answers the user had later reversed (3 cases); the largest single cause of post-compaction corrections (5 of 12) was "present but ignored" in 13-19k-char handoffs with no precedence rule. The F38 summary also misstated done/pending state in 12 of 14 cases because the excerpt has no tool results. F39 adds a per-project decisions ledger owned by the hook, an authority line, a shorter handoff, and a state-honest summary. Supersedes: F35.D `Decisions via questions` as an injected section (its pairs now feed the ledger), the F37.1 cap value, F38.2 tool-line format and F38.3 prompt text where stated below. Everything else stands.

**F39.1 Project key and files.** Project root = `git -C <cwd> rev-parse --show-toplevel` (5 s timeout) when it succeeds, else `cwd`; no cwd: no ledger (all F39 ledger behaviour skipped, `ledger: none`). Key = basename of the root (chars outside `[A-Za-z0-9._-]` replaced by `_`, max 40) + `-` + first 8 hex of sha1(root). Files under `$HANDOFFS_DIR/projects/<key>/`: `decisions.md` (the ledger), `decisions.state.json` (`{v:1, root, updatedAt (epoch ms), lastSid, lastEntryTs, cursors}` where `cursors` = `{<session id>: <ISO timestamp of the newest transcript entry of that session already merged>}`, at most 200 entries (the oldest by timestamp are dropped); `lastSid` and `lastEntryTs` repeat the newest write for older readers), `decisions.lock`, and up to 20 timestamped backups `decisions.<UTC YYYYmmddTHHMMSSZ>.md` (oldest pruned). Writers take an exclusive `fcntl.flock` on `decisions.lock` (wait at most 10 s; on timeout skip the update, `ledger: locked`), write a temp file in the same dir and `os.replace` it. Env `HANDOFF_LEDGER=0` disables everything in F39.1-F39.4 and F39.7 (`ledger: disabled`).

**F39.2 Ledger format.** Markdown, header line `# Project decisions: <root>` then entries, one per line, in id order:
- active: `- D<n> [<YYYY-MM-DD>] <decision> | why: <reason>`
- superseded: `- D<n> [<YYYY-MM-DD>] SUPERSEDED by D<m> [<YYYY-MM-DD>]: <old decision> | because: <reason>`
`<n>` are positive integers, unique, never reused. Each entry is one line, <= 400 chars (longer model lines are cut with `...`).

**F39.3 Merge at PreCompact.** On every PreCompact run that is not a `HANDOFF_HOOK_CHILD` run, unless disabled: build the MERGE INPUT from transcript entries with timestamp > the cursor of the current session (`cursors[<sid>]`). If the state file is old and has no cursor for this session, `lastEntryTs` is used only when `lastSid` equals the current session id; otherwise all entries are read. Parallel chats in one project each keep their own cursor, so one chat never hides the history of another: genuine user messages (text cut to 4,000) each prefixed `USER <ISO ts>: `; for each user message, the preceding assistant text cut to its LAST 1,500 chars prefixed `ASSISTANT: `; every `AskUserQuestion` pair (F35.D pairing rules) as `ANSWER <ISO ts>: <question> -> <answer>` (notes appended `(notes: ..)`). Whole items dropped from the start to fit 60,000 chars. Empty input: no call, ledger unchanged, `ledger: unchanged`. Otherwise run `claude` with the F38.3 argv (same isolation flags, model and timeout env as the summary; `HANDOFF_LEDGER_MODEL` overrides the model the same way), `--system-prompt` = `You maintain a project's decisions ledger for an AI coding agent. Output only the ledger.` and final prompt =
`Stdin has the CURRENT LEDGER, then NEW CONVERSATION since it was last updated. Output the complete updated ledger in exactly the same format. Rules: keep every existing entry and its id. Add an entry only for a decision the user made or explicitly approved (a choice, a rule, a constraint, a permission, a rejected option), dated with the day it was made. When the user replaces an earlier decision, rewrite that entry as SUPERSEDED by the new id with the reason; never delete entries. Do not record plans, progress or the assistant's own unapproved proposals. Format of active lines: "- D<n> [YYYY-MM-DD] <decision> | why: <reason>". Format of superseded lines: "- D<n> [YYYY-MM-DD] SUPERSEDED by D<m> [YYYY-MM-DD]: <old decision> | because: <reason>".`
Stdin = `CURRENT LEDGER:\n<decisions.md or "(empty)">\n\nNEW CONVERSATION:\n<merge input>`.
**Validation (code, not model):** parse model lines matching either F39.2 form; ignore other lines. Every id present in the previous ledger must appear in the result; any missing id is restored from the previous ledger verbatim (counted in `ledger_restored`). A previous SUPERSEDED entry may not become active again (previous line restored). New ids must be greater than the previous max id (others discarded). If parsing yields zero valid lines while the previous ledger had entries, or the call fails/times out: keep the previous ledger, `ledger: failed`. On success write the ledger (backup the previous one first), set `cursors[<sid>]` to the newest merged entry ts (the cursors of other sessions stay), and `lastEntryTs`, `lastSid`, `updatedAt`; `ledger: ok`. The merge and the F38 summary run concurrently (threads); together they stay within the effective summary timeout + 5 s.

**F39.4 Ledger in the handoff.** New first section after the header block and the authority line: `## Project decisions (active; full ledger: <abs path of decisions.md>)` + active entries only, NEWEST id first, cut by whole lines to 4,000 chars (when cut, a last line `- (<k> older active decisions in the full ledger)`). No ledger or no active entries: section omitted. It is never dropped by the cap.

**F39.5 Authority line.** Directly after the header lines (before the blank line) add: `- authority: the user's latest words > Project decisions > Agent handoff > Fresh summary > Claude Code's summary > Facts. If two disagree, the newer statement from the user wins; if unsure, ask.`

**F39.6 Shorter handoff.** File cap 14,000 (was 20,000, F37.1). `## Decisions via questions` is no longer emitted (the pairs feed F39.3). Drop order otherwise F38.5 (facts first, then shorten the summary, then Last user messages). The F38 summary text cap becomes 4,000.

**F39.7 State-honest summary (amends F38.2/F38.3).** Each tool-use line becomes `[tool <Name>: <key input truncated to 300>] -> ok` or `-> error: <first line of the result text truncated to 200>` (from the matching `tool_result`'s `is_error`; no result found: `-> no result`). The summary stdin starts with `STANDING DECISIONS (do not contradict; if the conversation conflicts, say so under Decisions):\n<active ledger lines or "(none)">\n\nCONVERSATION:\n` followed by the excerpt (the 120,000-char bound applies to the whole stdin). SUMMARY_PROMPT gains, before "Keep it under": `Under Done list only work confirmed by a tool result; put anything started but unconfirmed under In progress prefixed "unverified:".` and "Keep it under 5000 chars" becomes "Keep it under 3500 chars".

**F39.8 New sessions in the same project.** `postcompact-inject.py --ledger` (new mode) prints, when the project of its stdin `cwd` has a ledger with active entries, `Project decisions from earlier sessions in this repo (newest first; full ledger: <path>). Treat them as standing unless the user says otherwise:\n` + the F39.4 active lines (same 4,000 cut); otherwise nothing; always exit 0; never runs `claude`. Install registers it under SessionStart matchers `startup` and `resume` (settings entries, `install.sh`). It reads, never writes, the ledger.

**F39.9 Health.** New fields after `summary_model`: `ledger` (`ok` | `unchanged` | `failed` | `locked` | `disabled` | `none`), `ledger_active` (int), `ledger_superseded` (int), `ledger_restored` (int). `HOOK_VERSION` next minor. Status rules unchanged (ledger outcome never changes `status`).

### F39 Acceptance criteria 93-110 (temp `HOME`; shim `claude` that distinguishes the merge call from the summary call by its `--system-prompt` value; ledger and summary ENABLED unless stated)
93. cwd inside a git repo at `<tmp>/repo/sub`: the ledger dir is `projects/repo-<8 hex>/` for both `<tmp>/repo` and `<tmp>/repo/sub`; a non-git cwd uses the cwd itself; two different roots with the same basename get different keys.
94. First compaction, transcript with two user decisions and one AskUserQuestion answer, merge shim prints two valid lines: `decisions.md` has the header and both lines; state has `lastEntryTs` = newest entry ts; health `ledger: ok, ledger_active: 2`.
95. Merge stdin starts `CURRENT LEDGER:\n(empty)` the first time; contains `USER <ts>: `, `ASSISTANT: ` (<= 1,500 chars each), `ANSWER <ts>: <q> -> <a>`; a second compaction's merge input contains only entries newer than `lastEntryTs`.
96. Validation: previous ledger D1..D3; shim returns only D1 and a new D4: result has D1, D2, D3 (restored verbatim), D4; `ledger_restored: 2`. Shim returns D2 active although it was SUPERSEDED: previous line kept. Shim returns a new entry `D2`: discarded. Shim returns garbage: ledger unchanged, `ledger: failed`, backup count unchanged.
97. Shim merge exits 1 / times out (`HANDOFF_SUMMARY_TIMEOUT=2`, sleep 10): ledger unchanged, `ledger: failed`; the handoff is still written; hook exits 0 within 8 s.
98. Empty merge input (no entries newer than `lastEntryTs`): merge shim not called; `ledger: unchanged`.
99. Lock held by another process for 15 s: `ledger: locked`, ledger unchanged, hook exits 0 within the timeout budget.
100. `HANDOFF_LEDGER=0`: no `projects/` dir created, no merge call, no `## Project decisions` section, no `--ledger` output; `ledger: disabled`.
101. Handoff layout: header lines, then the authority line exactly as F39.5, blank line, `## Project decisions (active; full ledger: <abs path>)` with active entries newest first and no SUPERSEDED lines, then the agent section, the summary section, Facts.
102. Ledger with 60 active entries of 200 chars: the section is <= 4,000 chars of entries, cut on whole lines, ending `- (<k> older active decisions in the full ledger)`; under cap pressure the section is never dropped.
103. File cap: `latest.md` <= 14,000 chars; `## Decisions via questions` never appears; F38.5 order holds with the summary capped at 4,000.
104. Summary stdin starts with `STANDING DECISIONS (do not contradict` and lists the active ledger lines (or `(none)`), then `CONVERSATION:`; a Bash tool_use whose result is an error appears as `[tool Bash: <cmd>] -> error: <first line>`; a successful one ends `-> ok`; a tool_use with no result ends `-> no result`. SUMMARY_PROMPT contains `prefixed "unverified:"` and `under 3500 chars`.
105. Backups: each successful update writes one `decisions.<ts>.md` holding the previous ledger; never more than 20 kept.
106. `postcompact-inject.py --ledger` with stdin `{"cwd": "<tmp>/repo/sub", ...}` and a ledger with active entries: prints the F39.8 text with the active lines newest first; no ledger or no active entries: prints nothing; exit 0 in all cases; `claude` shim never runs.
107. Settings entries registers `postcompact-inject.py --ledger` under SessionStart `startup` and `resume`; the `compact` group still has `--part 1/2/3`.
108. Health line: `summary_model` is followed by `ledger`, `ledger_active`, `ledger_superseded`, `ledger_restored`; a superseding merge (D1 -> SUPERSEDED by D2) logs `ledger_active: 1, ledger_superseded: 1`.
109. No cwd in stdin: no ledger work, `ledger: none`, handoff otherwise as F38.
110. `HANDOFF_HOOK_CHILD=1`: no ledger read or write, no health line (AC 4).

### F39.10 Amendment: room for the ledger, leaner ledger (orchestrator decision 2026-10-25, from the replay eval align-eval-4)
Evidence: on 96 questions about decisions made 1+ compactions earlier, the F39.4 4,000-char cut moved the score only 13.5 -> 21.9 (out of 100); with the whole active ledger (~35k chars) it was 56.7 (better on 52 questions, worse on 0), with no harm on recent questions. Ledgers reached 41-141 active entries while only 7 of 238 entries were ever superseded, so stale and duplicate decisions accumulate. Changes (supersede F39.4's 4,000 cut for the compact path, and extend the F39.3 prompt):
1. **Separate injection for the ledger at compaction.** The `## Project decisions` section is REMOVED from `latest.md` (the authority line stays and names it). Instead, SessionStart `compact` also registers `postcompact-inject.py --ledger --part 1` and `--ledger --part 2`; each prints, under its own header `Project decisions for this repo (part K of the ledger; newest first; full ledger: <path>). Standing unless the user says otherwise:\n`, the active entries newest first, whole lines, each part < 10,000 chars total; part 2 continues where part 1 stopped; anything left after part 2 is summarised by one final line `- (<k> older active decisions in the full ledger; read it before acting on anything older)`. `--ledger` without `--part` (startup/resume, F39.8) keeps the 4,000-char form. The compact parts read the ledger written by this PreCompact run (PreCompact completes before SessionStart).
2. **Leaner merge.** Append to the F39.3 prompt: `Keep the ledger lean: when a new decision changes, narrows or repeats an older one, rewrite the older entry as SUPERSEDED by the new id (because: replaced, narrowed or merged). Two active entries must never say the same thing or contradict each other.`
3. Health gains `ledger_chars` (int, active entries' total chars) after `ledger_restored`.
AC 111: a ledger with 120 active entries of 180 chars: `--ledger --part 1` and `--part 2` outputs are each < 10,000 chars, together list the newest entries without gaps or repeats in newest-first order, and part 2 ends with the `(<k> older ...)` line where k = entries not shown; a 10-entry ledger prints everything in part 1 and nothing in part 2. AC 112: `latest.md` contains no `## Project decisions` heading; the authority line is present. AC 113: the F39.3 prompt passed to the merge call ends with the lean-ledger sentences. AC 114: settings entries SessionStart `compact` has `--part 1/2/3` and `--ledger --part 1/2`; `startup`/`resume` have `--ledger`.

### F39.11 Amendment: keep merged details (orchestrator decision 2026-10-25, from align-eval-5)
Evidence: the lean merge (F39.10) cut old-decision loss from 13.5 to 56.2 out of 100 (uncut ceiling 61.1), with 10 of 10 spot-checked supersessions correct, but two merged entries lost concrete details to the 400-char line cut. Changes: (1) the per-entry cap of F39.2 becomes 700 chars; a longer line is parsed first, then shortened by cutting the `| why:`/`| because:` text to fit (ending `...`), and only if still too long the decision text (ending `...`); the result always still matches its F39.2 form (never dropped for length). (2) Append to the F39.3 prompt: `When you merge or narrow entries, keep every concrete value from both (names, numbers, paths, limits, schedules).` AC 115: a model line of 1,200 chars (decision 900, why 300) is kept, <= 700 chars, matches the active form, and its decision text is cut only after the why text is gone. AC 116: the merge prompt ends with the keep-concrete-values sentence (after the F39.10 sentences).

## F40 Ledger speed and freshness fixes (orchestrator decision 2026-10-27
Why: in the first 10 live 1.4.2 compactions the median hook time doubled (18 s -> 36 s, max 75.6 s) because the merge call re-emits the whole 10-14k-char ledger; one merge hit the 75 s limit (ab6c2bb3, ledger frozen since, next input ~52k chars, likely to fail again). One "stale" verdict was caused by a synthetic `<artifact-content-authored-by-others/>` user entry counted as a human message.
**F40.1 Delta merge (supersedes the F39.3 output contract; validation rules stand).** The merge prompt asks for CHANGES only. Final prompt = the F39.3 prompt with its "Output the complete updated ledger in exactly the same format" sentence replaced by `Output only the changes, one per line, nothing else: new decisions as "- D<n> [YYYY-MM-DD] <decision> | why: <reason>" with n continuing after the highest existing id, and replacements as "SUPERSEDE D<old> BY D<new>: <reason>" where D<new> is an existing or newly added id. Output "NO CHANGES" if nothing qualifies.` (the F39.10/F39.11 sentences stay). Code applies the changes to the previous ledger: valid new active lines with ids > previous max are appended (others discarded); each valid SUPERSEDE whose old id is active and whose new id exists after applying additions rewrites the old entry to the F39.2 superseded form dated today with the given reason (invalid ones ignored); `NO CHANGES` or no valid change lines with exit 0 = `ledger: unchanged` (state still advances). Entries are never removed, so `ledger_restored` is always 0.
**F40.2 Own timeout and incremental catch-up.** Merge timeout = env `HANDOFF_LEDGER_TIMEOUT` (integer 1..300) else 100 s, independent of the summary timeout; the lock wait counts inside it. Merge input is built OLDEST first up to 40,000 chars (whole items); `lastEntryTs` advances only to the newest item actually sent, so a backlog is caught up over several compactions instead of being dropped. The settings entries's PreCompact timeout becomes 150 (the installer updates it; install leaves a larger user value alone).
**F40.3 Genuine user messages.** For freshness (`lastUser`, F35.B), merge input and "Last user messages", entries whose text (stripped) starts with `<artifact-content-authored-by-others`, `<bash-input>`, `<bash-stdout>`, `<bash-stderr>`, `<command-name>`, `<local-command-stdout>` or `<task-notification>` are not genuine user messages.
**F40.4 Health.** New field `ledger_error` after `ledger_chars`: `""` unless `ledger` is `failed`/`locked`, then one of `timeout`, `exit <rc>`, `parse`, `locked`, or an exception class name. `HOOK_VERSION` next minor.
AC 117: previous ledger D1-D3; shim merge prints `- D4 [2026-10-27] x | why: y` and `SUPERSEDE D2 BY D4: replaced` -> ledger has D1, D2 superseded by D4 (dated today, because: replaced), D3, D4; `ledger_active: 3, ledger_superseded: 1`. AC 118: shim prints `NO CHANGES` -> ledger byte-identical, `ledger: unchanged`, state lastEntryTs advanced. AC 119: invalid lines (`SUPERSEDE D9 BY D4`, a new `D2`, prose) are ignored and the valid ones applied. AC 120: `HANDOFF_LEDGER_TIMEOUT=2`, merge sleeps 10 -> `ledger: failed, ledger_error: timeout`, summary still ok, hook exits 0 within 8 s; with `HANDOFF_SUMMARY_TIMEOUT=2` and a merge that takes 4 s and `HANDOFF_LEDGER_TIMEOUT=20`, the merge succeeds. AC 121: 300 new user messages of 400 chars: merge stdin NEW CONVERSATION part <= 40,000 chars and starts with the OLDEST pending message; state lastEntryTs = ts of the last message sent; the next run sends the following messages. AC 122: a user entry starting `<artifact-content-authored-by-others/>` or `<bash-input>` does not count for the F35.B grace rule, does not appear in Last user messages, and is not in the merge input. AC 123: settings entries PreCompact timeout 150. AC 124: health `ledger_error` follows `ledger_chars`; `timeout` on AC 120's first case, `""` on success.

## F42 Lossless standing rules (orchestrator decision 2026-11-08
Why: the largest project ledger reached 177 active entries (54.6k chars); injection (F39.10: two parts, newest first) dropped 117 of them, including standing rules (naming, workers offline, blind-test secrecy, priority order, Pomodoro pause). Three of four real post-compaction alignment incidents (10-28 to 11-02) trace to standing rules outside the injected ledger or never recorded. About 40 entries in that ledger and 15 in another are one-off tasks/approvals that never leave the active set. Startup/resume injection is still cut at 4,000 chars (F39.8). Subagent compactions (25 in the period) run the full hook under the parent's session id. One compaction (2026-10-30T10:58Z) left no health line and no trace.

**F42.1 Entry kinds.** Every new active entry carries a kind tag right after the date: `- D<n> [YYYY-MM-DD] [rule] <text> | why: <reason>` with kind one of `rule` (a standing rule, preference, priority, operating mode or process that applies until replaced: e.g. how many builders run in parallel, who writes tests, how the user wants to be asked, what to never do), `decision` (a design/product/technical choice), `task` (a one-off approval, action or status that is finished once done). Untagged existing entries are treated as `decision`. The parser (both hooks) accepts entries with or without a tag; the tag is part of the entry text for F39.2 purposes.

**F42.2 Merge contract additions (extends F40.1).** Besides new lines, `SUPERSEDE` and `NO CHANGES`, the merge may output:
- `RESOLVE D<n>: <reason>` for an active `task` or untagged entry that is done or was a one-off already acted on. Code rewrites it to `- D<n> [date] RESOLVED [YYYY-MM-DD]: <reason> | was: <original text without the id/date prefix>` (kept in the file, never injected, not counted active). RESOLVE on a `rule` is ignored (rules leave only by SUPERSEDE).
- `KIND D<n> <rule|decision|task>` to tag an existing untagged active entry (code inserts the tag after the date; at most 40 KIND lines are applied per merge; KIND on a tagged entry is ignored).
Prompt sentences added to the F40.1 prompt: `Tag each new entry [rule], [decision] or [task]. Record operating modes and the user's working preferences as [rule] entries the moment the user states them (for example how many agents run in parallel, priority order, who writes tests, how to ask the user questions), with the concrete numbers. One-off approvals and status updates are [task]. When an active [task] is done or was a one-off already acted on, output "RESOLVE D<n>: <reason>". When two active entries contradict each other, SUPERSEDE the older one. For untagged existing entries you may output "KIND D<n> rule|decision|task" (at most 40).` Health gains `ledger_resolved` (count of resolved entries in the file) after `ledger_superseded`.

**F42.3 Lossless injection (replaces the F39.10 selection; compact AND startup/resume).** Up to three parts, each < 10,000 chars, emitted by `postcompact-inject.py --ledger --part 1|2|3` (settings entries: compact gets parts 1-3; startup and resume get parts 1-3 instead of the single 4,000-char `--ledger`; plain `--ledger` without `--part` behaves as `--part 1`). Selection over all ACTIVE entries:
1. Order for full text: all `rule` entries (newest first), then `decision` (incl. untagged) newest first, then `task` newest first.
2. Full-text entries fill the three parts in that order while they fit, reserving room for the index (step 3).
3. Every active entry not shown in full appears in a final INDEX section (in the last part used): one line each `- D<n> [kind] <first 90 chars of the text>…`, ordered by the same priority. If the index would still not fit, index lines shrink to 50 chars; if still not, the oldest `task` lines are dropped first, then `decision`, never `rule`, and one line `- (<k> more active entries not listed; read the full ledger)` ends it.
4. Each part's head: F39.10 head text plus, on the part containing the index, `Index entries are summaries: read the full entry in <path> before acting on one.`
Invariant: every active `rule` appears at least as an index line; with ledgers up to 300 active entries every active entry appears at least as an index line.

**F42.4 One-time maintenance command.** `python3 precompact-handoff.py --ledger-maintain <dir>` (dir = any path inside the repo; key as F39.1): backs up the ledger (F39.6), sends the full ledger (no transcript) to the merge model with a prompt asking ONLY for `KIND`, `RESOLVE` and `SUPERSEDE` lines (KIND limit lifted; same validation; no new entries; no edits to text), applies them under the ledger lock, prints a one-line summary `kind=<n> resolved=<n> superseded=<n> active_before=<n> active_after=<n>`, exit 0; timeout 300 s; `HANDOFF_LEDGER=0` = no-op. Input checks run first, before `HANDOFF_LEDGER` and before anything is created: if `<dir>` is not an existing directory, print `ledger-maintain: no such directory: <dir>` (the argument as given) to stderr, exit 2, and create no file or folder; if the resolved ledger folder has no `decisions.md`, print `no ledger for <dir>` to stdout, exit 0, and create no file or folder (no ledger folder, no `decisions.lock`). (Amended 2026-11-09: a mistyped path, e.g. `~/CodeBase/portfolio` for `~/CodeBase/work-history-workspace/portfolio`, created an empty `projects/portfolio-<sha8>/decisions.lock` and printed an all-zero summary.)

**F42.5 Subagent compactions.** When the PreCompact input identifies a subagent (input has a non-empty `agent_id`, or `transcript_path` contains `/subagents/`), the hook writes ONLY a health line (`trigger` as given, `status` `"subagent"`, `ledger` `"skipped"`) and exits 0: no dump, no `-latest.md`, no ledger merge, no state change. (Builder finding, 2026-11-08, Claude Code 2.1.316: the PreCompact input is built from the session, not the agent: `session_id` is the parent's, `transcript_path` is the parent's main transcript (all 102 recorded handoffs have `transcript` = `<session_id>.jsonl`), and there is no `agent_id`; `SubagentStop` does carry `agent_id` and `agent_transcript_path`. Both detections are implemented and unit-tested, but neither fires for a subagent compaction on this version; recorded in the `is_subagent` comment.)

**F42.6 Error trace.** Both hooks wrap their main in a catch-all that appends `{ts, hook, version, sid, error, trace(last 20 lines)}` as one JSON line to `<state>/hooks-error.jsonl` (rotate to `.1` above 1,000,000 bytes) and, for PreCompact, still writes a health line with `status` `"error"`; exit 0 always. Health lines from runs whose session id is unknown are not written to the live log when `HANDOFF_STATE_DIR` is unset and stdin is a TTY (manual runs).

**F42.7 Acceptance (ACs 125-136).**
125. Merge output with `- D9 [today] [rule] Run 5-9 builders in parallel | why: x`: applied with the tag; parser on both hooks reads it as active kind rule.
126. `RESOLVE D3: shipped` on an active task: D3 becomes the RESOLVED form, not in any injected part, not counted in `ledger_active`; `ledger_resolved` 1. `RESOLVE D2:` on a rule: ignored.
127. `KIND D4 rule` on untagged D4: tag inserted, text otherwise byte-identical; 41 KIND lines in one merge: first 40 applied.
128. Injection, ledger of 180 active entries (20 rule, 100 decision, 60 task, ~300 chars each): parts 1-3 each < 10,000 chars; all 20 rules in full text in part 1 before any decision; every one of the 180 ids appears in full or as an index line; index lines are <= 90 chars of text + prefix.
129. Same with 400 active entries: all rules appear; the final count line is present; no part >= 10,000.
130. Small ledger (10 entries): one part only, no index section, parts 2-3 print nothing.
131. Startup/resume: `--ledger --part 1` on a 30k-char ledger prints part 1 (< 10,000) per F42.3, not the 4,000-char cut; plain `--ledger` equals `--part 1`.
132. `--ledger-maintain`: shim prints `KIND D1 rule`, `RESOLVE D2: done`, `SUPERSEDE D3 BY D1: dup`, `- D99 [today] new | why: x`: first three applied, the new line ignored; backup written; summary line printed; exit 0.
133. Subagent input (`agent_id` set, or transcript under `/subagents/`): no files written except one health line with status `subagent`; ledger and state byte-identical.
134. Forced exception inside the PreCompact main (e.g. unreadable transcript path that raises): `hooks-error.jsonl` gains one line with `hook` `precompact`, health line `status` `error`, exit 0.
135. Template: SessionStart compact has `--ledger --part 1`, `2`, `3`; startup and resume have `--ledger --part 1`, `2`, `3`.
136. `HOOK_VERSION` 1.6.0; all earlier ACs pass except those F42 amends (F39.8 4,000-char cut, F39.10 selection).
159 (F42.4 amendment, 2026-11-13). `--ledger-maintain <path>` where `<path>` does not exist, or is a regular file: stderr is exactly `ledger-maintain: no such directory: <path>` (plus newline), stdout empty, exit 2, the handoffs dir tree byte-identical (no `projects/<key>/` folder, no `decisions.lock`), merge model not called. `--ledger-maintain <dir>` on an existing directory whose project has no `decisions.md`: stdout `no ledger for <dir>`, exit 0, no `projects/<key>/` folder created, merge model not called. An existing ledger behaves as AC 132.

## F44 Recall: exact words after compaction (approved in design by the user 2026-11-13, inspired by "LCM: Lossless Context Management", arXiv 2605.04050)
Why: summaries and the ledger keep decisions, but exact details (commands, numbers, paths, the user's wording) are lost at compaction. Claude Code already keeps every message verbatim in `~/.claude/projects/<slug>/<sid>.jsonl` (LCM's "immutable store"); what is missing is LCM's retrieval side (`lcm_grep`/`lcm_expand`). The user chose: scope = all chats in the same project; form = a local command plus one line in the injected context (no MCP server, ~0 tokens until used); use = rule-based. Not adopted from LCM: replacing Claude Code's context assembly (no hook can), the summary DAG, a database.

**F44.1 Command.** New file `hooks/recall.py` (installed to `~/.claude/hooks/recall.py`, Python 3 stdlib only; uses `rg` when on PATH, else a pure-Python scan with identical output). Read-only except its own cache. Subcommands (all accept `--cwd DIR`, default the process cwd):
- `search <pattern> [--fixed] [--role user|assistant|tool|any] [--session SID8|all] [--limit N] [--subagents]`: case-insensitive regex (or fixed string with `--fixed`) over message text. Default role `any`, session `all`, limit 20 (max 100). Output one hit per line, newest first: `<sid8>:<line> <YYYY-MM-DD HH:MM> <role>: <snippet>` where snippet is the match with up to 120 chars each side, newlines shown as ` / `. Final line `<k> hits shown of <m> (<s> sessions searched)`.
- `open <sid8>:<line> [--around K] [--full]`: prints the message at that transcript line plus K (default 2, max 10) messages before and after in the same session, each headed `--- <sid8>:<line> <ts> <role>`; each message body capped at 4,000 chars unless `--full` (cap 40,000) with `[cut: <n> more chars]`.
- `user [--last N] [--session SID8|all]`: the user's own typed messages verbatim, newest first, default 20 (max 200), same heading form.
- `handoffs`: list this project's handoff files in `<state>` (`<sid>-latest.md`, `<sid>-agent.md`, timestamped dumps) whose `cwd` line is inside the project root, newest first: `<mtime> <path> <bytes>`.
Every subcommand caps total stdout at 12,000 chars (then prints `[output cut at 12,000 chars; narrow the search]`). Exit 0 on success including zero hits; exit 2 on bad arguments or unknown id.

**F44.2 Project scope.** Project root = git toplevel of `--cwd` (else `--cwd` itself), same key as F39.1. Sessions in scope: main transcripts `~/.claude/projects/*/<sid>.jsonl` whose first record carrying `cwd` has a realpath equal to or inside the root (a slug-prefix shortcut may pre-select directories but the `cwd` check decides). Subagent transcripts (`<sid>/subagents/*.jsonl`, or records with `isSidechain: true`) only with `--subagents`. A cache `<state>/recall-index.json` maps transcript path -> {mtime, size, cwd} so unchanged files are not re-read for scoping.

**F44.3 What counts as a message.** Records with `type` `user` or `assistant`. Role `user` = user records whose content is typed text (string or text blocks), excluding tool results, `isMeta` records, command/caveat wrappers and compaction summaries (`isCompactSummary`); `<system-reminder>…</system-reminder>` blocks and hook-injected `additionalContext` are stripped before matching. Role `assistant` = assistant text blocks (not thinking). Role `tool` = tool_use inputs and tool_result text. A line that fails JSON parsing is skipped silently.

**F44.4 Redaction.** Before printing, replace with `[redacted]`: strings matching `sk-[A-Za-z0-9_-]{16,}`, `ghp_[A-Za-z0-9]{20,}`, `github_pat_[A-Za-z0-9_]{20,}`, `AKIA[0-9A-Z]{16}`, `xox[abp]-[A-Za-z0-9-]{10,}`, and the value after `password=`/`token=`/`secret=` up to whitespace. Matching runs on the unredacted text.

**F44.5 Speed.** On a project with 3.6 GB of transcripts, `search` with a literal word returns in under 10 s on the user's machine with `rg` (prefilter with `rg -n` then parse only matching lines). No index of message text is built. Measured 2026-11-25 (F85, warm scope cache, `--keyword`, "factory lane"): 19.3 s before and 9.7 s after, on 4,064 sessions.

**F44.6 The rule line (injected).** Both injection points carry one line, identical text:
`- recall: earlier chats in this project are searchable word for word: python3 ~/.claude/hooks/recall.py search "<regex>" (then: recall.py open <id>; recall.py user --last 20). Use it before acting on anything vague here (exact commands, numbers, paths, names, the user's wording) and whenever the user refers to something said earlier; quote what you find instead of guessing.`
(a) in the PreCompact handoff, right after the `authority:` line; (b) in ledger part 1 (`--ledger --part 1`), right after the head text. It counts toward the 10,000-char part limit. When `~/.claude/hooks/recall.py` does not exist the line is omitted.

**F44.7 Settings entries.** Adds permission allow rule `Bash(python3 ~/.claude/hooks/recall.py:*)` so recall runs without a prompt. Install on the user's machine needs the user's OK (settings change).

**F44.8 Acceptance (ACs 137-150).** Fixtures: a fake `HOME` with `~/.claude/projects/` holding transcripts for root `/r/proj` (2 sessions), `/r/proj/sub` (1 session), `/r/proj-private` (1 session) and one subagent transcript.
137. `search Pomodoro --cwd /r/proj` finds hits in the 3 in-scope sessions, none from `/r/proj-private`, none from the subagent; `--subagents` adds the subagent hit.
138. Hit line format and newest-first order exactly as F44.1; final count line present.
139. `--role user` excludes assistant text, tool results, system-reminder text inside a user record, `isMeta` and compact-summary records.
140. `open <id> --around 1` prints 3 messages with headings; a 10,000-char message is cut at 4,000 with the cut marker; `--full` prints it whole.
141. `user --last 2` prints the 2 newest typed user messages verbatim (after stripping reminders).
142. `handoffs` lists only handoff files whose `cwd` is inside the root.
143. Redaction: a transcript containing `sk-EXAMPLE-NOT-A-KEY` and `password=hunter2x` prints `[redacted]` for both; searching `hunter2x` still finds the hit (printed redacted).
144. Output over 12,000 chars is cut with the marker.
145. Zero hits: exit 0 with `0 hits shown of 0 (<s> sessions searched)`; unknown id for `open`: exit 2.
146. Same results with `rg` removed from PATH.
147. A malformed JSON line in a transcript is skipped; other hits still print.
148. PreCompact handoff contains the F44.6 line right after `authority:` when recall.py exists in the hooks dir, and omits it when it does not.
149. `--ledger --part 1` contains the F44.6 line after the head; part stays < 10,000 chars with a 180-entry ledger (F42.7 AC 128 still holds).
150. Template has the allow rule; `HOOK_VERSION` 1.7.0; all earlier ACs pass.
**F44.9 Meaning search (hybrid; approved by the user 2026-11-13).** recall also finds messages by meaning, using a local embedding model, and merges that with keyword hits.
- Backend: Ollama at `RECALL_EMBED_URL` (default `http://localhost:11434`), model `RECALL_EMBED_MODEL` (default `bge-m3`), request `POST <url>/api/embed` with `{"model": m, "input": [texts]}` -> `{"embeddings": [[floats]]}`. `RECALL_EMBED_BACKEND=openai` switches to `POST <url>/v1/embeddings` (`{"model","input"}` -> `{"data":[{"embedding":[...]}]}`) with optional `RECALL_EMBED_KEY` as a Bearer token. Timeouts: 5 s for a query, 60 s per index batch. Stdlib only (urllib, sqlite3, array, math).
- Index: `<state>/recall/<project-key>.sqlite` (project key as F39.1). Indexed units: role `user` and `assistant` messages (F44.3; never tool text, never subagents), split into chunks of at most 1,500 chars on paragraph or sentence boundaries; chunks under 20 chars skipped; text is redacted (F44.4) BEFORE embedding. Rows: sid, line, chunk, ts, role, unit-normalised float32 vector. A per-transcript byte offset makes indexing incremental (only new lines); a model change (name or dimension) rebuilds the index.
- `recall.py index [--cwd DIR] [--max-seconds N]`: indexes new messages for the project in batches of 32, prints progress `indexed <n> chunks, <k> remaining`, stops cleanly at `--max-seconds` (default none). Takes a lock file `<state>/recall/<project-key>.lock` (a second runner exits 0 at once with `index busy`). Exit 0 also when the backend is unreachable (prints `meaning index skipped: <reason>`).
- `search` modes: default hybrid; `--keyword` = F44.1 only; `--meaning` = embedding only. Hybrid: keyword hits (up to 200, F44.1 rules) and the top 50 chunks by cosine similarity are merged with reciprocal-rank fusion (k = 60, equal weights); a message found by both counts once. Each hit line gains a source tag after the role: `[word]`, `[meaning]` or `[both]`. In meaning/hybrid mode the query is also embedded as plain text (a query that is not a valid regex is used as a fixed string for the keyword part instead of exiting 2). The first output line states the mode: `mode: hybrid (meaning index covers <i> of <n> messages)` or `mode: keyword only (meaning search off: <reason>)`; the search then proceeds keyword-only. Same 12,000-char cap.
- Keeping the index fresh: the PreCompact hook starts `recall.py index --cwd <cwd> --max-seconds 600` fully detached (no wait, output to `<state>/recall/index.log`) after it has written the handoff; it never delays or fails the hook. The installer prints the one-time command to build the first index.
- Speed: hybrid search on a 50,000-chunk index answers in under 10 s without numpy (vectors stored normalised; dot products in pure Python over `array('f')`).
- The F44.6 line is unchanged except `search "<regex>"` becomes `search "<words or regex>"`.
- Acceptance (ACs 151-158), with a fake embedding server in the test (deterministic vectors, e.g. hashed bag of words):
151. `index` on the F44.8 fixture writes the sqlite file with one row per chunk of in-scope user/assistant messages only (no tool text, no subagent, no `/r/proj-private`); a second `index` run adds 0 rows; appending one message to a transcript adds exactly its chunks.
152. A secret in a message is stored redacted (the embedded text sent to the fake server never contains `hunter2x`).
153. `search --meaning "<paraphrase>"` returns the semantically planted message tagged `[meaning]` although it shares no word with the query.
154. Hybrid: a message matching both ways appears once tagged `[both]`; output starts with `mode: hybrid (meaning index covers <i> of <n> messages)`.
155. Server down (closed port): `search` prints `mode: keyword only (meaning search off: ...)` then the F44.1 keyword hits, exit 0; `index` prints `meaning index skipped: ...`, exit 0.
156. Concurrent `index`: the second prints `index busy`, exit 0.
157. `RECALL_EMBED_BACKEND=openai` uses `/v1/embeddings` and sends the Bearer key when set.
158. PreCompact hook with recall.py present spawns the detached indexer (observable via the fake server receiving a request or `index.log` appearing) and the hook's own exit/latency is unaffected when the server hangs.

**F44.11 Integration and fixes in hooks 1.7.0 (orchestrator decision 2026-11-13).**
- (a) F44.6 line wired into both hooks; "exists" means `~/.claude/hooks/recall.py` (HOME from the environment) OR `recall.py` next to the running hook file.
- (b) F44.9 detached indexer started by PreCompact as specified (`subprocess.Popen` with `start_new_session=True`, stdin/stdout/stderr redirected, never waited on; any spawn error is swallowed into hooks-error.jsonl).
- (c) RESOLVED and SUPERSEDED lines are exempt from the F39.11 line cap (`LEDGER_LINE_MAX`): the `was:` / original text is kept whole (they are never injected, so length costs nothing). Found 2026-11-13: the cap cut `was:` text and dropped `| why:`, so an un-resolved entry no longer parsed and was silently skipped.
- (d) Repair: `precompact-handoff.py --ledger-repair <dir>` restores, for each RESOLVED/SUPERSEDED line whose `was:` text ends in `...`, the full original from the newest timestamped backup `decisions.<ts>.md` in the same folder that contains that entry as an active line; takes the ledger lock and writes a backup first; prints `repaired <n> of <m> cut lines`; exit 0 (exit 2 for a missing dir, as AC 159).
- (e) `postcompact-inject.py`: an active-looking line (`- D<n> [date] ...`) that lacks `| why:` is still injected as an active entry (kind from its tag, else decision) instead of being skipped, and one line is appended to hooks-error.jsonl naming the entry id.
- Acceptance: 160. A RESOLVE on an 800-char active entry keeps all of it after `was:`, including `| why:`. 161. `--ledger-repair` on a ledger with 2 cut RESOLVED lines and a backup holding both originals restores both byte-exactly, prints `repaired 2 of 2 cut lines`, backup written. 162. An active line without `| why:` appears in `--ledger --part 1` and hooks-error.jsonl gains a line with its id. ACs 148-150 and 158 as in F44.8/F44.9; AC 136 now reads `HOOK_VERSION` 1.7.0. AC 115 is amended: a long SUPERSEDED line keeps its form but is no longer cut to 700 chars (F44.11(c)). Earlier ACs that assert exact handoff or ledger-part content or size budgets (e.g. ACs 18, 72, 73, 77, 101, 106) describe the case without recall: they hold when recall.py is absent (tests run them against a hooks copy without recall.py); with recall.py present, the recall line counts inside the same caps.

**F44.12 Launch blockers fixed in hooks 1.7.1 (user decision 2026-11-14.**
- (a) Long messages are readable in full. `open --full` uses a total stdout cap of 45,000 chars instead of 12,000 (per-message cap 40,000 as before). New `open <id> --full --from <N>` prints characters N to N+40,000 of that one message (no neighbours), headed `--- <id> <ts> <role> [chars <N>-<M> of <T>]`. Any cut message ends with `[cut: <n> more chars; continue with: recall.py open <id> --full --from <M>]`. Why: a 14,300-char message was cut at 12,000 with no way to read the rest, so "word for word" was false above about 12k.
- (b) Meaning search survives a cold model. Query embedding timeout 30 s (was 5 s); index batch timeout stays 60 s. Ollama requests carry `"keep_alive": "30m"`. A connection refused still falls back at once. Why: a cold bge-m3 load took over 5 s, so search silently fell back to keyword only.
- (c) The F44.6 line gains one sentence at its end: ` If recall and the decisions list disagree, the decisions list and the user's latest words win: recall shows history, not current rules.` Why: in the blind quiz, recall surfaced an older user statement (5-10 builders) over the current rule (2-3 cards).
- Acceptance: 163. A 50,000-char message: `open --full` prints 40,000 chars plus the continue marker naming `--from 40000`; `open --full --from 40000` prints the remaining 10,000 with the `[chars 40000-50000 of 50000]` heading; the two outputs concatenated equal the original text byte for byte. 164. A 14,300-char message: `open --full` prints it whole (no cut). 165. A fake embedding server that sleeps 8 s before answering: `search` still reports `mode: hybrid` and returns meaning hits; the Ollama request body has `keep_alive`. 166. Both injection points carry the F44.6 line with the (c) sentence; part 1 stays < 10,000 chars with a 180-entry ledger. `HOOK_VERSION` 1.7.1 (AC 136 and AC 150 read 1.7.1).

**F44.10 Standalone project (user decision 2026-11-13).** The public repo `claude-handoff` is renamed to `lossless-handoff` ("Lossless Handoff: lossless context management with auto handoff for Claude Code"); GitHub keeps redirects. The first release under the new name is v0.6.0 and carries F44. This repository is the only home of the hooks, the installer and this contract.
Credit (user request 2026-11-13): the lossless-handoff README gets a section "Built on the LCM paper", placed right after the intro, stating plainly that recall and the lossless design are based on Clint Ehrlich and Theodore Blackman, "LCM: Lossless Context Management", arXiv:2605.04050 (2026), with a link to https://arxiv.org/abs/2605.04050, and a short table: what we took from it (keep every message verbatim; summaries are only a cache; search and open tools to get exact words back; a deterministic fallback when summarising fails) and what we did differently and why (Claude Code does not let a hook replace context assembly, so no summary DAG in the live window; transcripts on disk instead of a database; hybrid keyword + local-embedding search, where the paper uses keyword search only). Wording must say "based on" / "inspired by", never imply the authors endorse or co-wrote the project, and must not repeat the paper's benchmark numbers as ours. The repo intro's one-line description and the GitHub "About" text mention "based on the LCM paper (arXiv:2605.04050)". A `CITATION.cff` is not needed; a BibTeX block for the paper goes at the end of the section.
Port: the same files and line go to `lossless-handoff` (formerly `claude-handoff`) (installer copies recall.py and adds the allow rule; README section "Recall").

**F44.13 Automatic indexing for every project (user decision 2026-11-13: "both").** Today the meaning index only refreshes when a project compacts, so projects with short chats never get one.
- (a) `recall.py index --all [--max-seconds N]` (default 3000). It finds every project with Claude Code history: for each folder under `~/.claude/projects/` (HOME from the environment), it reads the first record carrying `cwd` from its newest `.jsonl`, keeps it only if that directory still exists, and resolves it to its git toplevel. Duplicates are removed and folders that are not in a git repo are skipped. It indexes each project in turn, newest activity first, through the same code path as `index --cwd`, and prints one line per project: `<toplevel>: <the line index --cwd would print>`. A project whose lock is held prints `<toplevel>: index busy` and is skipped. If the embedding server is unreachable it stops after the first project and prints `meaning index skipped: <reason>` once (no retry per project). When the time cap runs out, the rest are skipped with `stopped: time cap, <k> of <n> projects done`. It always ends with `indexed <k> of <n> projects` and exits 0. Each project still has its own `--max-seconds` budget, capped by the time left.
- (b) `recall.py session-end` is the SessionEnd hook entry. It reads the hook JSON from stdin, takes `cwd`, and starts `recall.py index --cwd <cwd> --max-seconds 600` fully detached, the same way as F44.11(b) (start_new_session, output appended to `<state>/recall/index.log`, never waited on). It prints nothing and exits 0 within 1 s, even with no stdin, bad JSON, a missing cwd or a cwd outside git. Spawn errors go to hooks-error.jsonl.
- (c) Wiring. The settings entries written by `install.sh` get a `SessionEnd` hook that runs `python3 ~/.claude/hooks/recall.py session-end`, with a short timeout and the existing hooks untouched. A launchd agent template the recall-index LaunchAgent (written by `install.sh`) runs `recall.py index --all --max-seconds 3000` daily at 03:30, logging to `~/.local/state/claude-handoffs/recall/index-all.log`. It is installed the same way as the other `launchd/` agents.
- (d) Hooks become 1.8.0 (`HOOK_VERSION` in both hooks; ACs 136 and 150 read 1.8.0).
- Acceptance:
  - Ruling: a transcript is identified by its session id (the `.jsonl` file stem), which Claude Code makes unique (a UUID); fixtures use distinct session ids per transcript.
  - 167. With a temp HOME holding transcripts for 3 git projects (one twice, under two project folders), one folder whose cwd no longer exists, and one non-git cwd: `index --all` against the fake embedding server indexes exactly the 3 projects once each, prints `indexed 3 of 3 projects`, and exits 0. A second run adds 0 rows.
  - 168. With the server down (closed port): `index --all` prints `meaning index skipped:` exactly once and `indexed 0 of 3 projects`, and exits 0 within 10 s.
  - 169. With one project's lock held: that project prints `index busy`, the others are indexed, and it exits 0.
  - 170. `session-end`, given a valid hook JSON whose cwd is an indexed-able project, exits 0 in under 1 s with empty stdout, and the fake server later receives an embedding request or `index.log` appears. With empty stdin, `not json`, or a cwd that does not exist, it exits 0 with empty stdout.
  - 171. The settings entries has exactly one `SessionEnd` entry running `recall.py session-end`. the recall-index LaunchAgent (written by `install.sh`) is valid plist (`plutil -lint`) and its ProgramArguments contain `index`, `--all`.

## F45 No silent misses (user decision 2026-11-17: "fix it so there is no time when the hook never ran")
Why: a reconciliation of transcripts against `health.jsonl` (2026-10-16 to 2026-11-17) found 253 compactions in main transcripts, 187 of 189 interactive ones with a handoff, 2 interactive compactions with no handoff and no logged error (2026-10-16 15:30Z, a session started before the hooks were installed: Claude Code loads hooks when a session starts; 2026-10-23 04:49Z, the day F38 added a model call: most likely the hook was killed at its timeout before it wrote the health line, which is written only at the end), and 64 headless compactions (`entrypoint` `sdk-cli`) with no handoff row, all of them the nightly canary's own child sessions (folders `...handoff-canary-A/B-...`), which run the hooks against isolated state and record `canary_child` rows: not misses. "0 hook errors" counted only runs that happened (reviewer feedback, 2026-11-17). A hook cannot force Claude Code to run it, so F45 is defence in depth: write early, recover after, detect every miss, check the install.
- (a) Write early. `precompact-handoff.py` (main, non-subagent path) writes `<HANDOFFS_DIR>/<sid>-pending.json` `{"ts","trigger","hook_version"}` atomically as its first action, before reading the transcript, and writes the deterministic handoff (facts and the user's last messages, the same content as a run with every model call skipped) to the normal handoff/latest files BEFORE the first model call; later steps overwrite it with the full handoff. `write_health` deletes the pending file after appending the health line. A pending file with no later health line for that sid means the run was killed.
- (b) Recover after. In `postcompact-inject.py` part 1 (SessionStart `compact`), when today's checks would emit `HANDOFF DEGRADED` with code `handoff_missing`, `no_health` or `handoff_old` (no handoff for this compaction), it runs a recovery instead: `precompact-handoff.py --recover` is called (or imported) with the same hook JSON, using `transcript_path` and only records before the last `compact_boundary`; every model call is skipped and the ledger merge is not run; it writes the handoff and latest files as a normal run would (an older handoff stays as an archive, nothing is deleted) and appends a health line with `trigger: "recovered"`, `status: "recovered"`. Part 1 then emits, within 10,000 chars, a first line `HANDOFF RECOVERED: the pre-compaction hook did not run for this compaction; this handoff was rebuilt from the transcript without a model summary. Use recall for detail.` followed by the rebuilt handoff (newest user messages kept first when cutting). Parts 2 and 3 emit nothing when the handoff was missing or old at their start, or when the last health line is `recovered` and younger than 60 s. Recovery has an internal deadline of 6 s (the inject timeout is 10 s); on timeout or any error it falls back to today's `HANDOFF DEGRADED` text and logs to hooks-error.jsonl. A fresh handoff (today's no-warning path) is untouched. Ledger parts are unchanged.
- (c) Detect every miss. `precompact-handoff.py --reconcile [--days N]` (default 7). It reads main transcripts `~/.claude/projects/*/*.jsonl` (HOME from the environment; files under a `subagents` folder ignored), counts `compact_boundary` system records with `timestamp` in the window per session, and reads `health.jsonl` rows in the window (canary rows and `canary_child` rows ignored; a row's `sid` is the first 8 chars of the session id). Canary sessions are excluded from every count: a session whose sid8 appears in any `canary_child` row, or whose project folder name contains `handoff-canary`. Per session: handoffs = rows with trigger auto/manual, recovered = rows with trigger recovered, missed = max(0, boundaries - handoffs - recovered). A session is headless when the first record carrying `entrypoint` has a value starting `sdk`, else interactive. Killed = pending files older than 200 s with no health row for that sid after the pending `ts`. It prints one line `compactions <n> · handoffs <h> · recovered <r> · missed <m> (interactive <mi>, headless <mh>) · killed <k>`, then one line per missed interactive session `missed <count> <sid8> <project folder> <latest boundary ts>`, writes `<HANDOFFS_DIR>/reconcile.json` `{"ts","days","compactions","handoffs","recovered","missed","missed_interactive","missed_headless","killed","sessions":[...]}` atomically (keeping an existing `noticed_ts`), and exits 0 (also on unreadable files, which are skipped). A new launchd template the reconcile LaunchAgent (written by `install.sh`) runs `python3 __HOME__/.claude/hooks/precompact-handoff.py --reconcile --days 2` daily at 03:15, logging to `~/.local/state/claude-handoffs/reconcile.log`.
- (d) Check the install. `postcompact-inject.py --check`, wired into the SessionStart `startup` and `resume` groups (timeout 5). It reads `~/.claude/settings.json` and reports problems in ONE line starting `HANDOFF CHECK: ` and ending ` Run the installer again, then restart Claude Code.`; when all is well it prints nothing. Problems: no PreCompact hook running `precompact-handoff.py`; no SessionStart `compact` hook running `postcompact-inject.py`; a hook file missing in `~/.claude/hooks/`; `HOOK_VERSION` differs between `precompact-handoff.py` and `postcompact-inject.py` (named `version mismatch`); when `~/.claude/hooks/.handoff-manifest.json` exists, a listed file whose sha256 differs (named by file name); `reconcile.json` with `missed_interactive > 0` or `killed > 0` whose `ts` is newer than its `noticed_ts` (named `<n> compactions without a handoff in the last <days> days; see precompact-handoff.py --reconcile`), after which it sets `noticed_ts` so the notice shows once. Settings JSON that does not parse is itself a problem (`settings.json unreadable`). Exits 0 in under 1 s; errors go to hooks-error.jsonl. The installer (`install.sh`) writes the manifest `{"version","installed_at","files":{"<name>":"<sha256>"}}` for the hook files it copies and prints `Restart open Claude Code sessions: hooks load when a session starts.`
- (e) Headless runs. The README states that SDK and `claude -p` runs load user hooks only when user settings are loaded (`--setting-sources user` / `settingSources: ["user"]`), and that reconcile counts them separately.
- (f) Hooks become 1.9.0 (`HOOK_VERSION` in both hooks; ACs 136 and 150 read 1.9.0).
- Acceptance:
  - 172. A PreCompact run whose fake `claude` sleeps 60 s, killed with SIGKILL after 3 s: `<sid>-pending.json` exists with `ts`, `trigger`, `hook_version`, and a handoff file containing the fixture's last user message exists. A normal run leaves no pending file.
  - 173. SessionStart `compact` part 1 with a transcript fixture (user messages, then a `compact_boundary`, then one later user message) and no handoff file: stdout starts `HANDOFF RECOVERED:`, contains the last pre-boundary user message verbatim and not the post-boundary one, is under 10,000 chars, finishes under 6 s, and the fake `claude` records no call; `health.jsonl` gains a row with `trigger` and `status` both `recovered`; parts 2 and 3 print nothing.
  - 174. Same with a handoff file whose last health row is 2 hours old: recovered output as in 173; the old handoff file still exists afterwards.
  - 175. A handoff whose health row is 1 minute old: output identical to the pre-F45 behaviour (no `RECOVERED`, no `DEGRADED`), no recovery row.
  - 176. Recovery with a `transcript_path` that does not exist: stdout is the pre-F45 `HANDOFF DEGRADED` text, exit 0, one line in hooks-error.jsonl.
  - 177. Reconcile on a temp HOME: session A (interactive) 2 boundaries and 2 auto rows; B (interactive) 1 boundary, no rows; C (`entrypoint` `sdk-cli`) 1 boundary, no rows; D (interactive) 1 boundary 10 days old; E (interactive) 1 boundary and 1 recovered row; F (interactive) 1 boundary, no rows, a pending file 300 s old; a subagent transcript with 3 boundaries; 2 canary rows; session G (`sdk-cli`) 1 boundary in a project folder named `...-handoff-canary-A-x1-proj`, no rows (excluded). `--reconcile --days 7` prints `compactions 6 · handoffs 2 · recovered 1 · missed 3 (interactive 2, headless 1) · killed 1`, prints `missed` lines naming the sid8 of B and F and not C, writes `reconcile.json` with the same numbers, exits 0.
  - 178. `--check` with complete settings, equal versions and a matching manifest prints nothing, exits 0, under 1 s. Settings without the PreCompact entry: one line starting `HANDOFF CHECK:` containing `PreCompact`. Unequal `HOOK_VERSION`: contains `version mismatch`. A manifest hash that differs for `recall.py`: contains `recall.py`. Unparseable settings: contains `settings.json unreadable`. `reconcile.json` with `missed_interactive: 2` and no `noticed_ts`: contains `2 compactions without a handoff`; a second run prints nothing.
  - 179. The settings entries's SessionStart `startup` and `resume` groups each have exactly one entry running `postcompact-inject.py --check`; the reconcile LaunchAgent (written by `install.sh`) is valid plist and its ProgramArguments contain `--reconcile`.
  - 180. `HOOK_VERSION` 1.9.0 in both hooks (ACs 136 and 150 read 1.9.0).

## F46 Subagent isolation and always-on hooks (user decision 2026-11-17: "whatever context needs to be injected has to be the sub-agent's context and not the main agent's"; "make sure it always loads")
Why, from a live probe on Claude Code 2.1.325 and the hooks docs:
- When a SUBAGENT compacts, PreCompact, SessionStart (`source` compact) and PostCompact fire with `agent_id` and `agent_type` set, but `session_id` and `transcript_path` are the PARENT's. The subagent's own transcript is `<dirname(transcript_path)>/<session_id>/subagents/agent-<agent_id>.jsonl` (its `compact_boundary` records carry `isSidechain: true`, `agentId`). The main transcript has no boundary for it. For a main-agent compaction `agent_id` is absent.
- SessionStart additionalContext printed for a subagent's compaction lands in that subagent's context only (the main agent does not see it).
- Every compaction also emits a SubagentStop for an internal summariser fork: fresh `agent_id`, `agent_type` "" (empty), no SubagentStart.
- Today (1.9.0): PreCompact sees `agent_id` and takes the F42.5 subagent path (health line only, no handoff), and `postcompact-inject.py` ignores `agent_id`, so a compacting subagent is given the MAIN session's handoff (and, with F45, could trigger a recovery that rewrites the main handoff from a subagent event). Both are wrong.
- Headless: `claude -p` and the Agent SDK load user hooks by default. They are skipped with `--bare` (skips settings hooks), `disableAllHooks`, `--setting-sources` without `user`, or SDK `settingSources: []`. Managed settings (`/Library/Application Support/ClaudeCode/managed-settings.json` on macOS) load in every case, including the SDK, and lower levels cannot disable them; `--bare` behaviour for managed hooks is unconfirmed. Identical hook commands defined in two settings levels are run once (verify in the manual acceptance).
- (a) Agent identity. A hook input with a non-empty `agent_id` is a subagent event. Its key is `<sid>-a-<agent_id>` (sid as used today for file names) and its transcript is the derived subagent path above. Every file a main run writes per session (handoff archive and latest, pending, last-health sidecar, degraded marker, agent note) has a per-agent twin under that key. Main-session files are never read or written by a subagent event, and subagent files are never read for a main event.
- (b) PreCompact for a subagent replaces the F42.5 health-only path: it runs the same pipeline as a main compaction (pending file, write-early, agent note if `<key>-agent.md` exists, fresh summary, size caps) over the SUBAGENT transcript, keyed by `<key>`, and appends a health row with `sid` (the PARENT's sid, same format as main rows), `agent_id`, `agent_type` and the normal fields (ruling 2026-11-17: rows are matched by sid plus `agent_id`). It does NOT merge the project decisions ledger (subagents follow the ledger; only the main session updates it) and does not start the indexer. If the derived transcript does not exist, it writes a health row with status `degraded`, reason `agent_transcript_missing`, and writes no handoff.
- (c) SessionStart `compact` for a subagent: parts 1-3 inject the subagent's own handoff (`<key>` files) with the same rendering, warnings and F45 recovery (recovery reads the subagent transcript and writes `<key>` files and a `recovered` row with `agent_id`). The ledger parts are injected as for the main agent (project rules apply to subagents). The main session's handoff is never injected into a subagent. `startup`/`resume` (no `agent_id`) are unchanged.
- (d) Reconcile (F45 c) also reads `<project folder>/<session>/subagents/agent-*.jsonl`: boundaries there count per (session, agent_id), matched to health rows with that `agent_id`; it reports `subagent compactions <n> · missed <m>` as a second line and lists missed ones as `missed <count> <sid8> agent <agent_id> <project folder> <ts>`. Main-session counting is unchanged (rows with an `agent_id` never count as main handoffs). The F45 AC 177 fixture's subagent file uses this layout from now on; AC 177's first line is unchanged.
- (e) Compaction forks. Any hook code that reacts to SubagentStop or SubagentStart ignores events whose `agent_type` is empty.
- (f) Handoff nudge (the compact plugin, F33): a nudge for a model request that belongs to a subagent never names the main `<sid>-agent.md`. If the plugin API exposes the subagent's id and context size for that request, it nudges that subagent with its own threshold and file `<sid>-a-<agent_id>-agent.md`; otherwise it does not nudge subagents. Main-loop behaviour is unchanged. Plugin version bump (minor). Standalone behaviour (this repository, `hooks/handoff-nudge.py`): a PostToolUse input carrying a non-empty `agent_id` is ignored entirely: no note, no read or write of `<sid>-agent.meta.json`. Only main-loop events nudge.
- (g) Always on. `install.sh --managed-hooks` is a standalone mode: it does only this step and exits (no repos, plugins, brew, network or other bootstrap steps; under 5 s). It writes `<state>/managed-settings.json`: the current system file's content if one exists (read-only access), merged with the handoff hook entries from the settings entries (PreCompact, SessionStart compact/startup/resume, SessionEnd), nothing else added, and prints the one command for the user to run: `sudo install -m 644 <that file> "/Library/Application Support/ClaudeCode/managed-settings.json"`. It never runs sudo itself. User-level entries stay. `postcompact-inject.py --check` accepts the hooks in either user or managed settings. On Linux it prints `/etc/claude-code/managed-settings.json` instead. The README documents: headless jobs keep hooks unless started with `--bare`, `disableAllHooks`, `--setting-sources` without `user`, or SDK `settingSources: []`; with managed hooks only `--bare` can skip them; reconcile reports any compaction that still got no handoff.
- (h) Hooks become 1.10.0 (both hooks; ACs 136, 150 and 180 read 1.10.0).
- Acceptance:
  - 181. PreCompact input with `agent_id: "a1"`, `agent_type: "general-purpose"`, parent `session_id`/`transcript_path`, and a subagent transcript at the derived path whose last user message differs from the parent's: a `<sid>-a-a1` handoff exists containing the subagent's message and not the parent's; the parent's handoff/latest files are byte-identical before and after; the health row has `agent_id: "a1"`; the ledger file is unchanged.
  - 182. Same input with no derived transcript: health row status `degraded` with reason `agent_transcript_missing`, no `<sid>-a-a1` handoff, parent files unchanged, exit 0.
  - 183. SessionStart `compact` with `agent_id: "a1"` where both a fresh parent handoff and a fresh `<sid>-a-a1` handoff exist: parts 1-3 output contains the subagent handoff text and none of the parent's; ledger parts output equals the main-agent ledger output.
  - 184. SessionStart `compact` with `agent_id: "a1"`, a fresh parent handoff, and no `<sid>-a-a1` handoff but a derived subagent transcript: output starts `HANDOFF RECOVERED:` with the subagent's last pre-boundary message, the recovered row has `agent_id: "a1"`, and the parent's handoff files and last-health sidecar are byte-identical before and after.
  - 185. Main-agent PreCompact and SessionStart (no `agent_id`) with a `<sid>-a-a1` handoff present: output and files exactly as without it.
  - 186. Reconcile with a session whose `subagents/agent-a1.jsonl` has 2 boundaries and one health row with `agent_id: "a1"`, and `agent-a2.jsonl` with 1 boundary and no rows: second line `subagent compactions 3 · missed 2`, a missed line naming `agent a2`; the main line counts are unaffected by these rows.
  - Test isolation (all installer ACs): with env `LOSSLESS_HANDOFF_NO_LAUNCHCTL=1`, `install.sh` and `uninstall.sh` still write and remove the LaunchAgent plist files under `$HOME/Library/LaunchAgents/` (macOS), but never run `launchctl`. Tests that install into a temp HOME on macOS must set it.
  - 187. `install.sh --managed-hooks` on a temp HOME (system file absent, path overridable by env `HANDOFF_MANAGED_SETTINGS_PATH` for tests): writes the merged file containing exactly the handoff hook entries, prints a line starting `sudo install -m 644`, runs no sudo; with an existing system file holding `{"permissions":{"deny":["X"]}}` the output keeps that key. `--check` with the PreCompact entry only in the managed file (path from the same env) prints nothing.
  - 188. `HOOK_VERSION` 1.10.0 in both hooks.
  - Manual (orchestrator): repeat the hook-probe experiment C against the installed hooks; confirm the subagent receives its own handoff and the main agent's handoff files are untouched; with managed hooks installed confirm one run per compaction (no duplicate health rows).

## F47 Proof receipts (user decision 2026-11-17: "we need to have proof", option "receipts + nightly report")
Why: tests pass on fixtures, yet F46 found a real isolation bug that self-checks missed. Each real compaction must leave evidence that plain code can check, with no model and no cost, and a nightly report must say what passed. The weekly model-graded quiz and a Lean model of the design are a later follow-up. Hooks stay 1.10.0 (shipped together with F45 and F46).
- (a) Receipt. When `postcompact-inject.py` part 1 emits a handoff for a compaction (normal or recovered, main or subagent), it appends one line to `<HANDOFFS_DIR>/receipts.jsonl`: `{"ts","sid","agent_id"(or null),"key","transcript","boundary_ts","kind":"normal"|"recovered","handoff_sha256","part1_sha256","part1_head"}` where `transcript` is the main or derived subagent transcript, `boundary_ts` is the `timestamp` of the last `compact_boundary` in it (null if none), and `part1_head` is the first 300 chars of the text part 1 printed. Appending must add under 50 ms; a failure is logged to hooks-error.jsonl and never changes the output. The PreCompact hook adds `"ledger_ids_before"` and `"ledger_ids_after"` (lists of entry ids, plus `"superseded_before"`/`"superseded_after"`) to its health row whenever it merges the ledger.
- (b) Proof. `precompact-handoff.py --prove [--days N]` (default 7; may be combined with `--reconcile` in one call, reconcile first) checks every receipt in the window and appends one verdict per receipt to `<HANDOFFS_DIR>/proofs.jsonl` (`{"ts","receipt_ts","sid","agent_id","checks":{name: "pass"|"fail"|"skip"},"details":{name: short reason}}`; a receipt already proven is not re-proven). Checks, all deterministic:
  - `lossless`: choose 5 messages (user or assistant text, at least 30 chars) from the receipt's transcript before `boundary_ts`, seeded by `receipt ts + key` so reruns choose the same ones. For each, run recall's public commands for that project (`recall.py search` with the message's first 60 chars as a literal phrase, then `recall.py open <id> --full` for the hit whose session matches) and compare the printed message text with the transcript text byte for byte. Pass when all 5 match; skip (not fail) when recall.py is absent or the transcript has fewer than 5 such messages; fail names the first mismatch.
  - `right_agent`: every quoted user line in the handoff's last-user-messages section (as written in the handoff file whose sha256 is `handoff_sha256`, found via `key`) must occur in a user message of the receipt's own transcript. Fail names the first line not found. Skip when that handoff file no longer exists.
  - `delivered`: the receipt's transcript, after `boundary_ts`, holds a record whose hook-context attachment content contains `part1_head` (whitespace-normalised). Skip when the transcript has no record after the boundary yet.
  - `decisions_safe`: for the health row of the same compaction carrying ledger ids, every id in `ledger_ids_before` is in `ledger_ids_after` and no id in `superseded_before` is active again. Skip when no merge ran.
  - `coverage` is not per receipt: it is reconcile's numbers (F45/F46).
  - Amendment (a), 2026-11-25: The lossless check matches recall hits in both label forms, `<session8>:<line>` and `<parent8>/<agent8>:<line>`, and opens the hit with the same label. A recall call that times out gives the verdict `skip` with the reason `timeout`, not `fail`.
  It prints one line `proof <N>d: receipts <r> · lossless <p>/<q> · right-agent <p>/<q> · delivered <p>/<q> · decisions-safe <p>/<q> · failed <f>` (q counts pass+fail, skips excluded), writes `<HANDOFFS_DIR>/proof-report.md` (that line, reconcile's lines when run together, then one line per failed check with sid8, agent id, check name and reason, then the counts of skips by reason), and exits 0. Under 60 s for 50 receipts.
- (c) Alert. `postcompact-inject.py --check` adds `proof failed: <f> checks; see proof-report.md` to its one line when the newest proof run (newest line set in proofs.jsonl, tracked with a `noticed_ts` in a small `proof-notice.json`) has failures not yet noticed; shown once.
- (d) Nightly. the reconcile LaunchAgent (written by `install.sh`) runs `precompact-handoff.py --reconcile --prove --days 30` at 04:15 (30 days so reconcile.json matches the claims windows; already-proven receipts are skipped) (after the 03:30 index run), same log file.
- Acceptance:
  - 189. A normal inject (fresh handoff, transcript with a boundary and a later record) appends exactly one receipt with all fields; `part1_head` equals the first 300 chars printed; `handoff_sha256` equals the sha256 of the injected handoff file. A recovered inject writes `kind: "recovered"`; a subagent inject writes its `agent_id` and the derived transcript.
  - 190. `--prove` on a receipt whose transcript and recall index agree (fake embedding server down is fine: keyword search): `lossless` pass; after editing one chosen message in the recall index copy (or with recall returning different text), `lossless` fail naming it.
  - 191. `right_agent`: handoff lines all present in the own transcript: pass; a handoff for subagent a1 that quotes a line present only in the parent transcript: fail with that line.
  - 192. `delivered`: transcript has a record after the boundary whose attachment contains `part1_head`: pass; record after the boundary without it: fail; no record after the boundary: skip.
  - 193. `decisions_safe`: health row with ids before [D1,D2,D3] and after [D1,D2,D3,D4]: pass; after [D1,D3]: fail naming D2; no ledger fields: skip.
  - 194. Output line and proof-report.md match (b) for a fixture with 3 receipts and one failure; rerunning `--prove` adds no verdicts; `--reconcile --prove` prints reconcile's lines first.
  - 195. `--check` shows `proof failed: 1 checks` once after a run with one failure, then prints nothing. The plist ProgramArguments contain `--reconcile` and `--prove`.

## F48 Claims register (user decision 2026-11-17: "how can we prove that each and every claim that we are making is true", option "yes, this PR")
Why: public numbers were typed by hand and one ("0 hook errors") overstated what it measured. Every public claim must name its evidence, show its denominator and date, and be flagged when its evidence fails or goes stale.
- (a) Register. `hooks/claims.json` (installed with the hooks): `{"claims":[{"id":"C1","text":"...","source":S,"window_days":N,"refresh_days":N,"min_rate":R}]}`. `source` is one of `proof:lossless`, `proof:right_agent`, `proof:delivered`, `proof:decisions_safe` (pass/(pass+fail) over receipts in the window), `reconcile:coverage` (main interactive compactions with a handoff or recovery / all main interactive compactions in the window), `reconcile:subagent_coverage` (same for subagent compactions), or `static` with `"evidence":{"date":"YYYY-MM-DD","value":"...","how":"..."}` for one-off studies (quiz, cost). Initial claims: C1 lossless (proof:lossless, 30 d, refresh 2, min 1.0); C2 every compaction gets a handoff (reconcile:coverage, 30 d, refresh 2, min 0.99); C3 subagents get only their own context (proof:right_agent, 30 d, refresh 2, min 1.0); C4 handoff reaches the model (proof:delivered, 30 d, refresh 2, min 0.99); C5 decisions never lost (proof:decisions_safe, 30 d, refresh 2, min 1.0); C6 subagent compactions covered (reconcile:subagent_coverage, 30 d, refresh 2, min 0.99); C7 blind quiz 62% to 98% (static, 2026-11-14, refresh 30); C8 about 19% lower cost at 400k (static, 2026-10-20, refresh 365, labelled one-off).
- (b) Evaluation. Every `--prove` run also evaluates the register and writes `<HANDOFFS_DIR>/claims-status.json` (`{"ts","claims":[{"id","value":"<p>/<q>"|static value,"rate","as_of","status"}]}`) and `<HANDOFFS_DIR>/claims-report.md` (a markdown table: id, claim text, value with denominator, as-of date, status). Status: `pass` (rate >= min_rate, q > 0, as_of within refresh_days), `fail` (rate < min_rate), `no-data` (q = 0), `stale` (static evidence date or newest evidence older than refresh_days). `precompact-handoff.py --claims` prints the current table (same as the report) for pasting into a README.
- (c) Lint. `precompact-handoff.py --claims-lint <file.md>`: every `[C<n>]` marker in the file must exist in the register, and every referenced claim must have status `pass` (static claims within refresh count as pass). Prints one line per problem (`unknown claim C9`, `C3 fail 40/41`, `C7 stale 2026-11-14`) and exits 1 if any, else prints `claims ok (<n> cited)` and exits 0. Used before publishing a README.
- (d) Alert. `--check` adds `claims: <n> failing or stale; see claims-report.md` to its line once per change of the failing/stale set (tracked like F47 c).
- (e) Privacy: the register, status and report hold only claim ids, texts, counts, rates and dates: no paths, project names, session ids or message text.
- Acceptance:
  - 196. With proofs.jsonl holding 10 `lossless` passes and reconcile.json with 9 of 10 interactive covered: `--prove` writes claims-status with C1 `10/10` pass and C2 `9/10` status fail (0.9 < 0.99); report table rows match.
  - 197. A static claim whose evidence date is older than refresh_days: `stale`; within: `pass`. A proof claim with no receipts in the window: `no-data`.
  - 198. `--claims-lint` on a file citing [C1] and [C3] with both pass: prints `claims ok (2 cited)`, exit 0; citing [C9]: `unknown claim C9`, exit 1; citing a failing claim: line names it with its value, exit 1.
  - 199. `--check` after a run with C2 failing shows `claims: 1 failing or stale` once; unchanged set next run: nothing; a new failure: shown again.
  - 200. claims-status.json and claims-report.md contain no `/`-path, no sid and no fixture message text (fixture strings checked absent).
- Rulings for F47/F48 (2026-11-17, from test-writer gaps): receipt `sid` uses the parent sid in the same format as health rows; `decisions_safe` matches a receipt to the health row with the same `sid` and `agent_id` carrying ledger fields whose `ts` is the latest at or before the receipt `ts` and at most 15 min earlier; `claims.json` is read from the directory of the running script; `reconcile:coverage` uses reconcile.json as q = `compactions` - `missed_headless` (0 if absent), p = q - `missed_interactive`, and `reconcile:subagent_coverage` uses q = `subagent_compactions`, p = q - `subagent_missed`; `no-data` is neither failing nor stale; a `lossless` fail's detail names the transcript line number of the first mismatching message.
- Ruling F47 boundary (2026-11-17, from the live probe on 2.1.325): at SessionStart time Claude Code has not yet flushed the current `compact_boundary` record to the transcript (a receipt written 0.4 s after its boundary saw none; the next receipt saw only the previous boundary). So the receipt's `boundary_ts` is a hint only. `--prove` resolves each receipt's boundary itself: the latest `compact_boundary` in the receipt's transcript whose `timestamp` is at most the receipt `ts` plus 10 s; if none, all checks that need a boundary are `skip` with detail `no boundary`. Proof verdicts record the resolved boundary as `boundary_ts`. Acceptance 201: a receipt with `boundary_ts: null` whose transcript holds boundary B1 1 s before the receipt `ts` (and an older boundary B0) is proven against B1 (`delivered` looks after B1; `lossless` samples before B1); a receipt whose recorded `boundary_ts` is B0 but whose transcript has B1 2 s after the receipt `ts` is proven against B1.

## F49 Uninstall (2026-11-17)

`uninstall.sh [--dry-run]` reverses `install.sh`. It never deletes state. All ACs run in a temp HOME with `LOSSLESS_HANDOFF_NO_LAUNCHCTL=1` and `RECALL_EMBED_URL=http://127.0.0.1:9`.

- 202. Settings restored. Write a `~/.claude/settings.json` with unrelated content (another PreCompact hook `echo other`, a permission allow rule `Bash(ls:*)` and an env key `FOO=1`). Run `install.sh --no-nightly`, then `uninstall.sh`. The settings file parses as JSON and is equal (as parsed JSON) to the file before install. The unrelated entries are still there.
- 203. Files removed, state kept. After `uninstall.sh`, none of these exist in `~/.claude/hooks/`: `precompact-handoff.py`, `postcompact-inject.py`, `handoff-nudge.py`, `recall.py`, `claims.json`, `.handoff-manifest.json`, `.claude-handoff-install.json`. The state dir (`~/.local/state/claude-handoffs/`, or `HANDOFF_STATE_DIR`) and every file in it that existed before uninstall still exist with the same content.
- 204. Idempotent. A second `uninstall.sh` exits 0 and changes no file under the temp HOME (same file list and contents). `uninstall.sh --dry-run` after an install exits 0 and changes no file.
- 205. Canary removed. After `install.sh --no-nightly --canary`, then running the canary once (so Python can write a `handoff-canary/__pycache__/`), `uninstall.sh` removes `~/.claude/hooks/handoff-canary/` (the whole folder), `~/.claude/hooks/handoff-canary.sh` and, on macOS, `~/Library/LaunchAgents/com.lossless-handoff.handoff-canary.plist`. It keeps `~/.local/state/handoff-canary/`.
- 206. LaunchAgents removed (macOS). After `install.sh` with the nightly jobs, the plists `com.lossless-handoff.recall-index` and `com.lossless-handoff.handoff-reconcile` exist in `~/Library/LaunchAgents/`; after `uninstall.sh` neither exists.
- 207. No launchctl in test mode. Put a fake `launchctl` first on PATH that appends its arguments to a file. With `LOSSLESS_HANDOFF_NO_LAUNCHCTL=1`, `install.sh --canary` (nightly jobs on) and then `uninstall.sh` never call it (the file stays absent or empty), and on macOS the plist files are still written and then removed. Without the variable, on macOS, the same install calls it with `bootstrap` at least once.

## F50 Install without the nudge (2026-11-17)

Why: some users already have a context nudge from another tool (for example a Claude Code plugin). Two nudges are noise. `install.sh --no-nudge` installs everything except the nudge.

- `install.sh --no-nudge` does not copy `handoff-nudge.py` and does not add the PostToolUse entry `python3 <hooks>/handoff-nudge.py`. If an earlier install left that file or entry, `--no-nudge` removes both. All other steps are unchanged.
- `--help` lists `--no-nudge`. `--dry-run --no-nudge` prints what it would do and changes nothing.
- Acceptance (temp HOME, `LOSSLESS_HANDOFF_NO_LAUNCHCTL=1`, `RECALL_EMBED_URL=http://127.0.0.1:9`):
  - 208. `install.sh --no-nightly --no-nudge`: `~/.claude/hooks/handoff-nudge.py` does not exist. No hook command in `~/.claude/settings.json` contains `handoff-nudge.py`. The PreCompact entry, the SessionStart compact, startup and resume entries and the SessionEnd entry are present as with a plain install. `postcompact-inject.py --check` (stdin `{}`, same HOME) prints nothing.
  - 209. A plain `install.sh --no-nightly`, then `install.sh --no-nightly --no-nudge`: after the second run, the nudge file and the nudge entry are gone. Every other entry is still there exactly once, and `--check` prints nothing.
  - 210. `install.sh --no-nightly --no-nudge`, then `uninstall.sh`: exits 0, and the settings file equals (as parsed JSON) the file before the install.
  - 211. `install.sh --dry-run --no-nudge` on a temp HOME with a settings file: the settings file is byte-identical afterwards, and no file is created under `~/.claude/hooks/`.

## F51 Precomputed compactions (2026-11-17)

Why (live finding, Claude Code 2.1.326, a long interactive session): Claude Code can **precompute** a compaction. PreCompact fires when the summary is built (time T0). The compaction is applied later (T1, minutes to hours after T0), in under 100 ms. The `compact_boundary` record then has `compactMetadata.precomputed: true` and a `preservedSegment` (`headUuid` ... `tailUuid`) whose first message is at about T0: every message from T0 to T1 is kept word for word after the summary. 4 of 8 compactions in one session were precomputed, with T1 - T0 from 22 minutes to 1 h 44 min. So the handoff written at T0 plus the preserved segment cover everything. But hooks 1.10.0 judged the handoff by its age only (15 min) and ran recovery, which claims "the pre-compaction hook did not run" (false) and replaces the model-written handoff.

Rule (SessionStart `compact`, main and subagent keys alike):
- Let H = the `ts` of `<key>-last-health.json`. Let B = the newest `compact_boundary` timestamp in the transcript (`transcript_path`; for a subagent, its own transcript) that is more than 60 s older than now. Records 60 s old or newer are ignored, because the current boundary may or may not be flushed yet (Ruling F47).
- The handoff **belongs to this compaction** when `<key>-latest.md` is non-empty, H is a valid timestamp, and EITHER H is at most 15 min old (unchanged rule) OR H is later than B, OR the transcript has no such boundary B (no earlier compaction).
- When it belongs and H is more than 15 min old: inject the normal handoff (the same text and parts as for a fresh handoff), with this one line placed right after the `PREFIX` line in part 1: `Note: this compaction was prepared at <H as YYYY-MM-DD HH:MM:SSZ>; the messages after that time are kept word for word after the summary.` No `HANDOFF RECOVERED`, no `HANDOFF DEGRADED`, no `handoff not refreshed` text, no recovery run. The receipt kind is `normal`.
- Otherwise the 1.10.0 behaviour is unchanged (recovery, then DEGRADED).
- If `transcript_path` is missing, or the transcript file does not exist or cannot be read, F51 does not apply: the 1.10.0 behaviour stays (recovery, then DEGRADED), so AC 63 is unchanged. Only a readable transcript with no boundary B counts as "no earlier compaction".
- Hooks 1.10.1: `HOOK_VERSION` in both hooks, and the `hook_version` in health rows and sidecars, is `1.10.1`. This amends the version value in ACs 136, 150, 172, 180 and 188.

Acceptance (temp HOME; fixtures with `last-health.json` ts, `latest.md` and a transcript JSONL holding `compact_boundary` records; "now" is the real clock):
- 212. Previous boundary 3 h ago, H 100 min ago, no newer boundary: part 1 output holds the handoff text and the `Note: this compaction was prepared at` line with H; it holds neither `HANDOFF RECOVERED` nor `not refreshed`. One receipt with kind `normal`. Parts 2 and 3 print their normal parts.
- 213. Previous boundary 30 min ago, H 100 min ago (H is older than B): recovery runs as in 1.10.0 (output starts with `HANDOFF RECOVERED`, or `HANDOFF DEGRADED` if recovery fails).
- 214. Transcript without any `compact_boundary`, H 100 min ago: as 212.
- 215. Newest boundary 20 s ago (precomputed true), the one before it 3 h ago, H 100 min ago: as 212 (the 20 s record is ignored).
- 216. H 5 min ago: unchanged 1.10.0 output; no `Note: this compaction was prepared` line.
- 217. Subagent key (`agent_id` set): the same rule uses the subagent's own transcript and `<sid>-a-<agent_id>` files (the 212 fixture for a subagent gives the 212 result).

## F52 Protect the store (2026-11-18)
Why: LCM keeps every message in a store that is "never modified". Two deletes break that here. Claude Code deletes transcripts older than `cleanupPeriodDays` (default 30), so recall loses older messages on a default install. The hooks delete every handoff file older than 14 days. Users run work over weeks and months.

**F52.a Retention floor.** The effective `cleanupPeriodDays` is the integer value in the macOS managed settings file `/Library/Application Support/ClaudeCode/managed-settings.json` if that file is readable and has the key, else the value in `~/.claude/settings.json`, else 30 (Claude Code's default). A value that is missing, not an integer, or below 0 counts as 30. The floor is 90.

**F52.b `--check`.** If the effective value is below 90, `postcompact-inject.py --check` prints one line (in addition to its other lines, and still exit 0):
`HANDOFF CHECK: Claude Code deletes chat transcripts after <N> days (cleanupPeriodDays), so recall loses older messages. Set "cleanupPeriodDays": 365 in ~/.claude/settings.json, or run ./install.sh --keep-transcripts.`
At 90 or more it prints nothing for this check. An unreadable or invalid settings file gives no crash and no traceback.

**F52.c Installer.**
- `--keep-transcripts[=DAYS]` (DAYS default 365, an integer of 90 or more; anything else is a usage error, exit 2, nothing changed). It sets `cleanupPeriodDays` to DAYS in `~/.claude/settings.json` only when the current user value is missing or lower. It never lowers the value. It keeps all other keys and formatting rules of the existing settings write, and makes the same backup as other settings changes. `--dry-run` prints the change and writes nothing.
- Without the flag: if the effective value is below 90 and stdin is a terminal, ask `Claude Code deletes chat transcripts after <N> days. Keep them for 365 days so recall can find older messages? [y/N]`. `y` or `Y` acts like `--keep-transcripts`. Any other answer, or no terminal, changes nothing and prints the F52.b line as a warning.
- If the managed settings file sets the value, the installer does not try to override it; it prints the warning only.
- `uninstall.sh` never changes `cleanupPeriodDays` (lowering it would delete chats). If the installer had raised it, uninstall prints one line: `cleanupPeriodDays was left at <N>; lower it yourself if you want.` The marker records that the installer raised it.

**F52.d Handoff retention.** The cleanup in `precompact-handoff.py` removes `*.md` files in the handoffs folder only when they are older than `HANDOFF_RETENTION_DAYS` days (default 365). `HANDOFF_RETENTION_DAYS=0` keeps them forever. A value that is not a non-negative integer counts as 365. The `*-degraded.json`, `*-last-health.json` and `*-pending.json` files keep the 14-day rule. The `projects/` folder is never touched by this cleanup (as before).

**F52.e Docs.** README (Files, Configuration, FAQ) and SECURITY.md state both retention rules, the floor, the flag, and that more chat text is kept for longer.

ACs:
- 218. Settings `{"cleanupPeriodDays": 30}`: `--check` prints exactly the F52.b line with `30`, exit 0.
- 219. No key, and no settings file: as 218 with `30`.
- 220. `{"cleanupPeriodDays": 90}` and `365`: no F52.b line.
- 221. `{"cleanupPeriodDays": "abc"}`, `-5`, or a settings file that is not valid JSON: as 218 with `30`, no traceback.
- 222. `install.sh --keep-transcripts` with value 30: value becomes 365; other keys unchanged; a second run changes nothing.
- 223. `install.sh --keep-transcripts=120` with value 400: value stays 400.
- 224. `install.sh --keep-transcripts=10` or `=abc`: exit 2, settings unchanged.
- 225. `install.sh --keep-transcripts --dry-run`: settings unchanged; output names the change.
- 226. Non-interactive install with value 30 and no flag: settings unchanged; output holds the F52.b text.
- 227. `uninstall.sh` after 222: value stays 365; output holds `cleanupPeriodDays was left at 365`.
- 228. Handoff `.md` files 20 days and 400 days old, after one PreCompact run: the 20-day file stays, the 400-day file is removed. With `HANDOFF_RETENTION_DAYS=0` both stay. A `-pending.json` 20 days old is removed.

## F53 Steer Claude Code's own summary (2026-11-18)
Why: the PreCompact hook's stdout is used by Claude Code "as instructions for the compaction summary" (hooks reference, up to 10,000 characters). The hook printed nothing, so Claude Code's summary followed no guidance. The LCM paper asks summaries to "preserve_details".

**F53.a Output.** On a PreCompact event (not on CLI modes such as `--check`, `--reconcile`, `--prove`, `--ledger`), `precompact-handoff.py` writes this block to stdout, once, at the start of the run, flushed, before any model call (so a later timeout does not lose it), and nothing else to stdout:
```
Lossless Handoff guidance for this summary:
- Quote the user's own words for every decision, rule and correction, with the date if known.
- Keep exact commands, file paths, numbers, ids and error text. Do not paraphrase them.
- List work that is still running (agents, jobs, background commands) with its ids and state.
- End with the exact next step.
- A structured handoff and the project decisions list are injected after this compaction, and the full transcript stays searchable with recall, so keep old history short and keep the current state complete.
```
**F53.b User instructions.** Claude Code adds the hook's stdout to the text of a manual `/compact <text>`; it does not replace it (verified live 2026-11-18: a summary held both the user's token and the hook's token). So the block is printed for every PreCompact event, also when `custom_instructions` is non-empty.
**F53.c Off switch.** `HANDOFF_COMPACT_STEER=0` prints nothing.
**F53.d Safety.** Exit code and all other behaviour are unchanged. The hook never blocks compaction (never exit 2).

ACs:
- 229. PreCompact `{"trigger":"auto", ...}`: stdout equals the F53.a block exactly (trailing newline allowed), exit 0, and the handoff is written as before.
- 230. `{"trigger":"manual","custom_instructions":"keep the API notes"}`: as 229 (stdout equals the F53.a block, exit 0, handoff written).
- 231. `{"trigger":"manual","custom_instructions":""}`: as 229.
- 232. `HANDOFF_COMPACT_STEER=0`: stdout empty.
- 233. `--check`, `--reconcile --days 1`, `--prove --days 1`: no F53.a text in their output.
- 234. A subagent PreCompact (`agent_id` set): as 229.

**F53.e Proof field.** Each PreCompact health row (the row the hook already writes) gets `"steer"` with one of: `"printed"` (the F53.a block was written), `"off"` (`HANDOFF_COMPACT_STEER=0`). Rows written before 1.11.0 have no field.
- 235. After AC 229's run and after AC 230's run, the new health row has `"steer": "printed"`; after 232, `"off"`.

Version: hooks 1.11.0; release 0.9.0. `HOOK_VERSION` in both hooks and the `hook_version` in health rows and sidecars is `1.11.0`. This amends the version value in ACs 136, 150, 172, 180, 188 again.

## F54 Summary nodes (2026-11-18)
Why: the LCM paper keeps a DAG of summary nodes, each with an id and a link to the messages it covers (`lcm_describe`, grep grouped by node). Here, after many compactions, the model sees only the newest handoff and a flat search: it has no map of the session and no way from a summary back to its messages. Claude Code's transcripts already hold every needed fact (`compact_boundary` records and the `isCompactSummary` record), so leaf nodes need no model call.

**F54.a Store.** Each project ledger folder (the folder that holds `decisions.md`) gets `nodes.jsonl`, one JSON object per line, append only. A leaf node has:
- `id`: `n` + the first 10 hex characters of sha1(`<session id>:<boundary uuid>`). Stable: the same boundary always gives the same id.
- `kind`: `"leaf"`.
- `session`: the session id. `agent`: the subagent id, or `null` for the main chat. `transcript`: the absolute transcript path.
- `seq`: 1 for the first `compact_boundary` in that transcript, 2 for the second, and so on.
- `boundary_uuid`, `time` (the boundary record's timestamp), `trigger`, `pre_tokens` (from `compactMetadata`, `null` if missing).
- `first_line`, `last_line`: the 1-based transcript line range this node covers: from the line after the previous boundary (line 1 for `seq` 1) to the line before this boundary.
- `prev`: the id of the leaf with `seq - 1` in the same transcript, or `null`.
- `handoff`: the path of the handoff file written for this compaction if one exists, else `null`.
Ids are unique in the file. A malformed line is skipped by readers and never crashes them.

**F54.b Sync.** One function syncs a transcript: it reads the transcript from the byte offset it reached last time (kept in `nodes.state.json` next to `nodes.jsonl`), and appends a node for each new `compact_boundary`. It holds the same kind of lock as the ledger writes. If a transcript got shorter or was replaced, it rescans that transcript from the start and adds only missing ids. It runs:
1. In the SessionStart `compact` hook, for the session's own transcript (the agent's own transcript for a subagent), before the output is built. A sync error never changes the rest of the hook's output and never gives a non-zero exit.
2. In `recall.py map`, `describe`, `search --node`, for every transcript of the project (main chats and their `subagents/agent-*.jsonl`).
3. In `recall.py nodes --backfill`, for every transcript of the project. It prints `nodes: <added> added, <total> total`.

**F54.c Commands.**
- `recall.py map [--session S|all] [--limit N]` (default all, 200): one line per leaf, grouped by session, oldest first:
  `<id> <time YYYY-MM-DD HH:MM> <session8>[/<agent8>] #<seq> lines <first>-<last> <pre_tokens> tokens: <gist>`
  The gist is the first 160 characters (whitespace collapsed) of the node's Claude Code summary section whose heading contains `Current Work`; if there is none, of the summary text after its first line. No summary found: gist `(no summary)`. The last line is `<n> nodes in <k> sessions`. No nodes: `no summary nodes yet`, exit 0.
- `recall.py describe <id>`: the node's fields one per line (`id:`, `session:`, `agent:`, `seq:`, `time:`, `lines:`, `pre_tokens:`, `prev:`, `handoff:`), then `open: python3 ~/.claude/hooks/recall.py open <session8>:<first_line>`, then a blank line and the full Claude Code summary text for that boundary (the `isCompactSummary` record that follows it; cut by the normal output cap). Unknown id: `no node <id>`, exit 1.
- `recall.py search ... --node <id>`: only hits whose transcript is the node's transcript and whose line is in `first_line`..`last_line`. Unknown id: `no node <id>`, exit 1.
- Every `search` hit line (word, meaning or hybrid) ends with ` [node <id>]` when the hit's transcript line falls in a leaf's range, and ` [node live]` when it is after the transcript's last boundary.

**F54.d Inject.** If the sync found a leaf for the boundary of this compaction, the SessionStart `compact` output gets one more line right after the recall line:
`- summary node: this chat continues after node <id> (compaction #<seq>, lines <first>-<last>). See all nodes: python3 ~/.claude/hooks/recall.py map; one node: recall.py describe <id>.`
No leaf found: no line. The `startup` and `resume` sources do not get it.

**F54.e Proof.** `--prove --days N` gets a `nodes` check over the transcripts in the window, after a sync: every `compact_boundary` has exactly one leaf; in each transcript the leaf ranges do not overlap, start at line 1, and leave no gap up to the last boundary. The check covers every transcript (main and subagent) under `~/.claude/projects` that has at least one `compact_boundary` with a timestamp in the last N days. It does not depend on receipts or on an earlier SessionStart sync, because `--prove` runs the sync itself first. It prints `nodes: <b> boundaries, <n> leaves, <bad> bad` and counts as failed when `bad` > 0.

ACs:
- 236. A fixture transcript with 3 `compact_boundary` records, then a SessionStart `compact` run: `nodes.jsonl` has 3 leaves with `seq` 1, 2, 3; each `first_line`/`last_line` matches the boundary lines; `prev` links 2 to 1 and 3 to 2; `id` equals `n` + sha1(`<session>:<uuid>`)[:10].
- 237. The same run twice, and `recall.py nodes --backfill` after it: still 3 leaves (no duplicate ids); backfill prints `nodes: 0 added, 3 total`.
- 238. Append a 4th boundary to the transcript and run SessionStart `compact` again: 4 leaves; the first 3 lines of `nodes.jsonl` are unchanged.
- 239. A subagent transcript (`<session>/subagents/agent-<id>.jsonl`) with 1 boundary, SessionStart `compact` with that `agent_id` and `agent_transcript_path`: 1 leaf with `agent` = that id and `transcript` = the subagent path.
- 240. `recall.py map` on AC 236's project: 3 node lines in the F54.c form, oldest first, then `3 nodes in 1 sessions`; each gist starts with the text of the matching summary's `Current Work` section.
- 241. `recall.py map` in a project with no boundaries: `no summary nodes yet`, exit 0.
- 242. `recall.py describe <id of seq 2>`: lines `seq: 2`, `lines: <first>-<last>`, the `open:` line with `<session8>:<first_line>`, and the full summary text of boundary 2 (a unique token placed in that summary appears; the token of summary 3 does not).
- 243. `recall.py describe nzzzzzzzzzz`: `no node nzzzzzzzzzz`, exit 1.
- 244. A token present at one line inside node 2's range and at one line inside node 3's range: `search <token> --node <id2>` shows only the node 2 hit; plain `search <token>` shows both hits, tagged `[node <id2>]` and `[node <id3>]`. A hit after the last boundary is tagged `[node live]`.
- 245. The SessionStart `compact` output (AC 236 setup) contains the F54.d line with the id, `#3` and the line range of leaf 3. `startup` and `resume` outputs do not contain `summary node:`.
- 246. A transcript with no boundary: SessionStart `compact` output has no `summary node:` line, exit 0. `nodes.jsonl` that holds a malformed line: `map` still lists the valid nodes, no traceback.
- 247. `--prove --days 1` on AC 236's setup prints `nodes: 3 boundaries, 3 leaves, 0 bad`. After a node line is edited so two ranges overlap, it prints `bad` > 0 and the prove result counts it as failed.

## F55 Recall subagent (2026-11-18)
Why: in the paper, expansion is "restricted to sub-agents", so that recalled text does not fill the main context. Here the main agent runs `recall.py open`, up to 45,000 characters per call, and that text stays in context until the next compaction.

**F55.a Agent file.** `install.sh` writes `~/.claude/agents/recall.md` when the file is missing, or when the file holds the marker line `<!-- lossless-handoff:recall-agent -->`. It never overwrites a file without the marker; in that case it prints `~/.claude/agents/recall.md exists and is not ours; left unchanged.` `--dry-run` writes nothing. The file:
- frontmatter: `name: recall`; `description:` says it searches this project's earlier chats word for word with Lossless Handoff recall and returns short quoted findings with message ids, and that it is for wide lookups so the main context stays small; `tools: Bash, Read`; `model: haiku`.
- body: the marker line; use `recall.py map`, `search`, `describe` and `open` (with the full `python3 ~/.claude/hooks/recall.py` path); return at most 15 findings, each a quote of at most 300 characters with its message id (`<session8>:<line>`) and node id; say `not found` when nothing matches; never guess or add facts that are not in a quote; the decisions list and the user's latest words win over old messages.
**F55.b Uninstall.** `uninstall.sh` removes `~/.claude/agents/recall.md` only when it holds the marker.
**F55.c Recall line.** When `~/.claude/agents/recall.md` exists and holds the marker, the injected recall line (every source that injects it) ends with one more sentence: `For wide lookups (many hits, long messages, or a whole node), ask the recall subagent (Agent tool, subagent_type "recall") so the main context stays small; for one exact fact, search directly.` Without the file, the line is unchanged.

ACs:
- 248. Fresh install into a temp HOME: `~/.claude/agents/recall.md` exists, holds the marker, `name: recall`, `model: haiku`, `tools: Bash, Read`, and the text `recall.py`.
- 249. An existing `~/.claude/agents/recall.md` without the marker: install leaves its bytes unchanged and prints the F55.a "not ours" line. With the marker and old content: install replaces it.
- 250. `uninstall.sh` after 248: the file is gone. After 249 (no marker): the file stays.
- 251. SessionStart `compact` output after 248 contains the F55.c sentence; with no agent file it does not.

## F56 Log the excerpt cut (2026-11-18)
Why: the handoff model sees at most 120,000 characters of the transcript, tail first. With a 400k-token window that may be a small part of each segment, but how often the cut happens is not measured. Measure before building block summaries.

**F56.a Fields.** Each PreCompact health row gets `excerpt_chars` (characters of transcript excerpt sent to the handoff model; 0 if no model call) and `excerpt_dropped` (characters of the current segment, meaning the transcript text after the previous boundary in the same form the excerpt uses, that were not sent because of the caps; 0 when nothing was cut). Rows written before 1.12.0 have no fields.
**F56.b Report.** `--prove --days N` prints one line `excerpt cut: <c> of <n> compactions, median dropped <m> chars` from rows that have the fields; the median is over the rows with `excerpt_dropped` > 0 (0 if none). It is information only and never fails the prove run.

ACs:
- 252. A small transcript (well under the cap), one PreCompact run: the health row has `excerpt_chars` > 0 and `excerpt_dropped` = 0.
- 253. A transcript whose current segment is larger than the cap: `excerpt_dropped` > 0 and `excerpt_chars` <= 120000.
- 254. `--prove --days 1` after 252 and 253 prints `excerpt cut: 1 of 2 compactions, median dropped <m> chars` and its exit code does not change because of this line.

Version: hooks 1.12.0; release 0.10.0. `HOOK_VERSION` in both hooks and `hook_version` in health rows and sidecars is `1.12.0`. This amends the version value in ACs 136, 150, 172, 180, 188 again.

## F57 Subagent transcripts in search (2026-11-18)
Why: in the LCM paper every message is in the store, and grep works for sub-agents too. Here `search` skips subagent transcripts unless `--subagents` is set, and the meaning index never holds them (F44.2, F44.9). In an orchestrator session most of the work text is in subagent transcripts; the main transcript holds only their final reports. So a fact that only a subagent saw cannot be found.

**F57.a Default scope.** `search`, `open` and `user --session` include subagent transcripts (`<sid>/subagents/agent-*.jsonl`, or records with `isSidechain: true`) of in-scope sessions by default. `--no-subagents` restores the old scope. `--subagents` stays accepted and changes nothing. `user` (the user's typed messages) still reads main transcripts only, because a subagent's "user" turns are prompts from the main agent.
**F57.b Ids and tags.** A hit in a subagent transcript has the id `<sid8>/<agent8>:<line>` (`agent8` = the first 8 characters of the agent id from the file name `agent-<id>.jsonl`), and the hit line carries ` [agent <agent8>]` after the source tag. `open` accepts this id form. Ids of main transcripts are unchanged. An id form that older versions printed for subagent hits still opens.
**F57.c Meaning index.** `index` also indexes role `user` and `assistant` messages of subagent transcripts (same chunking and redaction), with the agent id stored per row. Hybrid and meaning hits from them carry the F57.b id and tag. Rows that exist are kept; the per-transcript offset makes this incremental.
**F57.d Recall agent.** `agents/recall.md` tells the agent that subagent work is in search by default and that `[agent ...]` hits are a subagent's view, not the user's words.

ACs (fixture: the F44.8 fixture plus one subagent transcript for an in-scope session, holding the unique word `Quokkasub` in an assistant message):
- 255. `search Quokkasub` (no flag) finds the subagent hit; its id has the form `<sid8>/<agent8>:<line>`, and the line has `[agent <agent8>]`.
- 256. `search Quokkasub --no-subagents` finds 0 hits. `--subagents` gives the same output as no flag.
- 257. `open <sid8>/<agent8>:<line>` from AC 255 prints that message with the `--- <sid8>/<agent8>:<line>` heading.
- 258. `user --last 50` holds no text from the subagent transcript.
- 259. After `index` with a fake embedding backend, `search Quokkasub --meaning` returns the subagent chunk with the F57.b id and tag. A second `index` adds 0 rows.
- 260. A subagent transcript of an out-of-scope session (`/r/proj-private`) never appears.
- AC 137 is amended: without `--no-subagents` the subagent hit appears.

## F58 Rules at subagent start (2026-11-18)
Why: a new subagent gets no project rules. It gets them only after its own compaction, and most subagents never compact. So a subagent can break a standing rule the user set (for example, no traces in commits) that the main agent knows. Claude Code's `SubagentStart` hook can add context to the subagent (`additionalContext`). D3 holds: a subagent never gets the main agent's handoff or notes.

**F58.a Hook.** `postcompact-inject.py --subagent-start` reads the SubagentStart hook JSON from stdin (`cwd`, `agent_id`, `agent_type`; verified live 2026-11-18: the context reaches the subagent and not the main agent, 2 of 2 runs) and prints `{"hookSpecificOutput":{"hookEventName":"SubagentStart","additionalContext":"<ctx>"}}`. `<ctx>` is:
- (since 0.14.0, F66.b) first, the preamble line of F66.b;
- the line `Project rules for this repo (standing; from the Lossless Handoff decisions list; the user's latest words win):`
- each active ledger entry with tag `rule` for the project of `cwd`, newest first, in the same line form as ledger part 1;
- the recall line (with the F55.c sentence when it applies).
The context is cut at 4,000 characters at an entry boundary, with the line `[more rules: python3 ~/.claude/hooks/recall.py ... or the decisions list at <path>]` when cut. No `decision` or `task` entries, no handoff text, no agent notes.
**F58.b Empty cases.** No ledger or no active rule: only the recall line (if recall.py exists), else print nothing. `HANDOFF_SUBAGENT_RULES=0`: print nothing. Bad JSON, no stdin, or a missing cwd: print nothing, exit 0. Never exit non-zero; finish within 2 s.
**F58.c Install.** `install.sh` registers `SubagentStart` with the command `python3 <hooks>/postcompact-inject.py --subagent-start` (timeout 10), idempotent like the other hook entries; `--dry-run` writes nothing; `uninstall.sh` removes it. With --managed-hooks, the SubagentStart entry also goes into the managed settings file, like the other events (amends F46(g) and AC 187). Because this changes `settings.json`, the installer prints the line `New hook event (SubagentStart): restart open Claude Code sessions to load it.` only when it added the entry.
**F58.d Health.** Each run appends a row to `health.jsonl` with `event: "subagent_start"`, `agent_type`, `rules` (count included), `chars`, and `hook_version`.

ACs:
- 261. A project ledger with 2 active rules, 1 decision and 1 task; SubagentStart JSON with that cwd: valid JSON output; `additionalContext` starts with the F58.a header, holds both rule lines (newest first), the recall line, and neither the decision nor the task text.
- 262. A main-agent handoff `<sid>-latest.md` and `<sid>-agent.md` with unique tokens exist: neither token appears in the output.
- 263. A ledger with 60 long rules: `additionalContext` is at most 4,000 characters, ends at an entry boundary, and holds the `[more rules:` line.
- 264. No ledger: output holds only the recall line in `additionalContext`. With recall.py absent from the hooks folder as well: stdout empty, exit 0.
- 265. `HANDOFF_SUBAGENT_RULES=0`: stdout empty. Garbage stdin, empty stdin: stdout empty, exit 0.
- 266. `install.sh` in a temp HOME: `settings.json` has one `SubagentStart` entry with the F58.c command; a second install adds none; the restart line prints only the first time. `uninstall.sh` removes it and keeps other hooks.
- 267. After AC 261's run, `health.jsonl` has a row with `event` `subagent_start`, `rules` 2, `chars` > 0, `hook_version` `1.13.0`.

Version: hooks 1.13.0; release 0.11.0. `HOOK_VERSION` in both hooks and `hook_version` in health rows and sidecars is `1.13.0`. This amends the version value in ACs 136, 150, 172, 180, 188 again.

## F59 Find what a subagent read (2026-11-18)
Why: the continuity benchmark (slice 4, run 20261118T122851-slice) planted a fact that only a subagent saw. Hooks 1.13.0 search found it, but the probe model still failed, for two reasons. (1) The question says "ledger key" and the file says "ledger-key", so a keyword search with a space finds nothing. (2) A search for the file name hits the subagent's Read call, and the value is in the next line (the tool result), which the hit line does not point to.

**F59.a Loose separators.** In keyword search (all modes that run the keyword part), when `--fixed` is not set and the pattern holds only letters, digits, spaces, `-`, `_` and `.`, and holds at least one space, `-` or `_`, each run of spaces, `-` and `_` in the pattern matches any run of 1 or more spaces, `-` or `_` in the text. Other patterns keep their current meaning. With `--fixed`, the match stays exact (case-insensitive, as now).
**F59.b Result pointer.** When a keyword hit line comes from a `tool_use` block, and a later line in the same transcript holds a `tool_result` with the same `tool_use_id`, the hit line ends with ` -> result <id>`, where `<id>` is that result's message id in the normal form (`<sid8>:<line>` or `<sid8>/<agent8>:<line>`). `open <id>` prints that result. If there is no matching result, the hit line is unchanged.
**F59.c Text.** `agents/recall.md` and the injected recall line say: if a hit is a tool call that shows `-> result <id>`, open that id to see what the tool returned. The recall line gets at most one more short sentence.

ACs (fixture: an in-scope session with one subagent transcript. The subagent has an assistant `tool_use` Read of `led-1.txt` on line L, and the `tool_result` with the same id on a later line R, which holds `ledger-key: AH8X-2548-MJ8D`):
- 268. `search "ledger key"` finds the result line R hit (its text holds `AH8X-2548-MJ8D`).
- 269. `search "ledger key" --fixed` finds no hit with `AH8X-2548-MJ8D`.
- 270. `search "led-1.txt"` shows the line L hit, and that hit line ends with ` -> result <sid8>/<agent8>:R`.
- 271. `open <sid8>/<agent8>:R` (the id from AC 270) prints text that holds `AH8X-2548-MJ8D`.
- 272. A regex pattern such as `ledger.key` and a pattern with a `|` keep their current meaning (the `ledger.key` regex finds R; a pattern `zzz|ledger-key` finds R).
- 273. The installed `recall.md` and the SessionStart `compact` recall line both hold the text `-> result`.

Version: hooks 1.13.1; release 0.11.1. `HOOK_VERSION` in both hooks and `hook_version` in health rows and sidecars is `1.13.1`. This amends the version value in ACs 136, 150, 172, 180, 188 and 267 again.

## F60 llm_map: label many items with a small model (2026-11-18)
Moved to the llm-map project (https://github.com/pratikgh0se/llm-map) in release 0.14.0. See F66. This number and ACs 274 to 280 stay reserved. This repository no longer ships `hooks/llm_map.py` or the llm-map skill.

## F61 llm_map: faster, a fixed label set, progress (2026-11-18)
Moved to the llm-map project (https://github.com/pratikgh0se/llm-map) in release 0.14.0. See F66. This number and ACs 281 to 286 stay reserved.


## F62 Nudge window source (2026-11-19)
Why: an independent review found that the nudge assumed a 400,000-token window when `CLAUDE_CODE_AUTO_COMPACT_WINDOW` is unset. With a 200,000-token model the first reminder (300,000) is above the real compaction point, so the nudge never fires. The window differs for each user, so the hook calculates it from real compactions and does not hard-code it.

**F62.a Order.** The nudge hook (`hooks/handoff-nudge.py`) picks the window in this order:
1. If `CLAUDE_CODE_AUTO_COMPACT_WINDOW` is a positive integer, use it. This is today's behaviour, unchanged. Source: `env`.
2. Else learn it from real compactions. Take the pre-compaction token counts of the newest `compact_boundary` records (up to 20) in the current transcript. Skip a record whose `compactMetadata.trigger` is `manual`; keep a record with no trigger. The count is the field `compactMetadata.preTokens` (the same field that the summary nodes of `recall.py` store as `pre_tokens`). If the current transcript has none, take them from the other transcripts of the same project folder (`~/.claude/projects/<slug>/*.jsonl`, newest files first, at most 5 files, read-only, stop at 20 counts). If at least 1 count exists, window = median of the counts + 33,000, rounded to the nearest 1,000. If the result is below 100,000 or above 2,100,000, it is not used and step 3 applies. The scan has a time budget of 1.5 s: after that, use the counts found so far (at least 1), else step 3. A sibling file that cannot be read is skipped. Source: `learned`.
3. Else use 200,000. Source: `default`.

**F62.b Thresholds.** All thresholds derive from the chosen window with the existing formulas: the first reminder at 75% of the window, then every 25,000 tokens, and the final nudge at window minus 45,000. If the final threshold is at or below the first reminder threshold, the hook sends only the final nudge, at the first threshold reached. A valid set value keeps today's behaviour exactly.

**F62.c Record.** The hook writes the chosen window and its source to `<sid>-agent.meta.json` as `window` (integer) and `windowSource` (`env`, `learned` or `default`). The PreCompact health row in `health.jsonl` holds them as `window` (integer) and `window_source` when that meta file exists (the nudge hook writes no health row of its own). The hook keeps a `learned` or `default` value in the meta for 6 hours, and re-computes it after a compaction (context shrank), so a scan of a large transcript does not run on every tool call.

**F62.d Nudge tag.** The nudge text starts with `[lossless-handoff] This note comes from the lossless-handoff PostToolUse hook that the user installed in ~/.claude/settings.json.` (before 0.12.2: `[claude-handoff]` and `claude-handoff PostToolUse hook`).

ACs:
- 287. `CLAUDE_CODE_AUTO_COMPACT_WINDOW=400000` and a transcript at 160,000 tokens: no nudge; meta has `window` 400000 and `windowSource` `env`.
- 288. The variable unset, empty, `abc`, `0`, `-5` or `1.5`, and a project with no `compact_boundary` record: a nudge at 160,000 tokens (first reminder 150,000); `window` 200000, `windowSource` `default`.
- 289. The variable unset and the current transcript holds boundaries with `preTokens` 367000, 167000 and 267000: `window` 300000, `windowSource` `learned`; no nudge at 160,000 tokens.
- 290. The variable unset, the current transcript holds no boundary, a sibling transcript of the same folder holds three boundaries with `preTokens` 167000: `window` 200000, `windowSource` `learned`.
- 291. `CLAUDE_CODE_AUTO_COMPACT_WINDOW=40000`: the final threshold (window minus 45,000) is at or below the first threshold. The first call sends one nudge that says "Compaction is imminent"; the next call sends none.
- 292. After a nudge with a `learned` window, the next PreCompact health row for that session has `window` and `window_source` with the same values.
- 298. The variable unset and the only boundary has `trigger` `manual` with `preTokens` 30000, and the context is 25,000 tokens: the manual record is not learned; `window` 200000, `windowSource` `default`. A boundary with no `trigger` field is kept (a record with `preTokens` 267000 gives `window` 300000, `learned`). A manual record next to an auto record with `preTokens` 267000 gives `window` 300000.
- 299. The variable unset and the only boundary has `preTokens` 10^15 (the learned window is above 2,100,000): `window` 200000, `windowSource` `default`. The same rule applies to a learned window below 100,000.
- 300. The learned or default window stays in the meta for 6 hours, even if the history is deleted. After 6 hours it is learned again. After a compaction (the context is smaller than at the last call) it is learned again at once.

## F63 Format drift alarm (2026-11-19)
Why: if Claude Code changes its transcript format, reconcile finds no `compact_boundary` record, and it counts 0 compactions and 0 misses. That looks healthy but it is blind. Two independent counts catch it.

**F63.a The two counts.** For each session in its window, reconcile compares (1) the post-compaction inject events that the hooks recorded, and (2) the `compact_boundary` records in the transcript of that session. The inject event is one main-session row (`agent_id` null) in `receipts.jsonl`, which `postcompact-inject.py` appends when it emits part 1 of a handoff (`kind` `normal` or `recovered`). Its fields are `ts`, `sid` (first 8 characters of the session id), `agent_id`, `key`, `transcript`, `boundary_ts`, `kind`. `health.jsonl` has no SessionStart row, so the receipt row is the existing equivalent. Rows of canary sessions are ignored. The transcript is the path in the row, or else `~/.claude/projects/*/<sid>*.jsonl`. If the transcript is gone, the session is skipped. Boundaries are counted from the window start.

**F63.b Result.** If a session has 1 or more inject events in the window and 0 `compact_boundary` records, reconcile writes to `reconcile.json`: `format_drift: true`, `format_drift_sessions` (a list of `{"sid", "injects", "boundaries"}`) and `format_drift_reason` (one line). It also prints one line that starts with `format drift:`. If no session has inject events, or every such session has a boundary, `format_drift` is `false` and the list is empty. A transcript that holds `compact_boundary` records keeps today's behaviour. Boundaries are counted from the start of the reconcile window (a record with no readable timestamp always counts).

**F63.c Prove and claims.** While the newest `reconcile.json` has `format_drift: true`: `--prove` marks every check of a receipt of a drift session `fail` with the reason `format_drift` (never `pass`); a claim with source `proof:*` that counts such a check inside its own claim window gets status `fail` (a proof row outside the claim window never fails the claim); a claim with source `reconcile:*` gets status `fail`. A failed claim of this kind shows `(format_drift)` after the status in `claims-report.md` and `--claims`, and has `reason: "format_drift"` in the evaluation.

**F63.d Check.** `postcompact-inject.py --check` prints exactly one extra line, `HANDOFF CHECK: format drift: ...`, while the newest `reconcile.json` has `format_drift: true`. It prints it on each run (not once only). The line contains the words `format drift`. It is separate from the other `HANDOFF CHECK:` line.

ACs:
- 293. A session with 1 inject row and a transcript with 1 `compact_boundary`: `format_drift` false, list empty.
- 294. A session with 2 inject rows and a transcript with 0 boundaries: `format_drift` true, `format_drift_sessions` equals `[{"sid": "<sid8>", "injects": 2, "boundaries": 0}]`, `format_drift_reason` is one line.
- 295. No inject rows and a transcript with 0 boundaries: `format_drift` false.
- 296. `--check` prints one line with `format drift` for the drift state and none for 293 and 295.
- 297. In the drift state, a `reconcile:coverage` claim has status `fail` and `--claims` shows `fail (format_drift)`.
- 301. In the drift state, `--prove` counts the checks of the drift session as `fail` (the summary shows `0/N`), `proof-report.md` holds `format_drift`, and a `proof:*` claim has status `fail` with `(format_drift)`.

Version: hooks 1.14.2; release 0.12.2. `HOOK_VERSION` in both hooks and `hook_version` in health rows and sidecars is `1.14.2`. This amends the version value in ACs 136, 150, 172, 180, 188 and 267 again. The nudge tag changes as F62.d says (it amends any earlier AC that names `[claude-handoff]`).

## F64 Minimal default install (2026-11-19)

Why: an independent review found that the default install changed too much (a global window value, two LaunchAgents, a model pull, a skill).

**F64 (minimal default install).** `./install.sh` with no options installs only the core: the hooks (nudge, PreCompact handoff, post-compaction inject, SessionStart check, SubagentStart rules, SessionEnd index), `recall.py`, the recall subagent the decisions list and (since 0.19.0, F81) the recall rule marker `.recall-rules`. It does not set `CLAUDE_CODE_AUTO_COMPACT_WINDOW`, does not install nightly jobs, does not pull an embedding model, and (since 0.14.0, F66) does not install the `llm_map` hook or skill at all.

- F64.a Opt-in flags add the other parts: `--window N`, `--nightly`, `--semantic` (offers `ollama pull bge-m3`). `--llm-map` was an opt-in flag until 0.13.x. F66.a changes it. `--semantic` works on the local machine only. If `ollama` is not on PATH it prints how to get it and continues keyword-only. `--yes` pulls without a question.
- F64.b The old flags `--no-window` and `--no-nightly` stay accepted and do nothing extra. The installer prints one note that the default is now off.
- F64.c `--dry-run` lists exactly what the chosen options install. `--help` lists the new flags.
- F64.d A rerun never removes or changes an existing `CLAUDE_CODE_AUTO_COMPACT_WINDOW` value, existing nightly jobs, an existing meaning-search setup or an existing llm_map install (F66.a keeps this for llm_map). It only adds what the flags ask for. A `--no-*` flag only skips adding a part.
- F64.e `--save-defaults` saves the opt-in flags of the run (`--semantic`, `--nightly`, `--window N`; F66.a removes `--llm-map` here) to `~/.config/lossless-handoff/install-defaults` (lines `semantic=1`, `nightly=1`, `window=N`). Every later run reads the file and applies those options as if given. A command-line flag wins over the file. `--no-semantic`, `--no-nightly` and `--no-window` turn one saved default off for that run; with `--save-defaults` they remove it from the file. `--dry-run` shows which options come from the file and does not write it.
- F64.g `--window N` never changes an existing `CLAUDE_CODE_AUTO_COMPACT_WINDOW` value. When a value exists, the installer prints `window already installed, kept: CLAUDE_CODE_AUTO_COMPACT_WINDOW is <value>`, with and without `--window N`. `--window 0` (or a non-number) exits 2. A bad line in the saved defaults file (for example `window=0`) is ignored; the install goes on and exits 0.
- F64.f Uninstall removes all parts, including the opt-in parts, as before. It keeps the defaults file unless `--purge` is given.

## F65 Redaction (2026-11-19)

**F65 (redaction).** One shared function (`redact()` in `hooks/recall.py`) masks secrets before text is written to: the PreCompact handoff files (deterministic part and fresh summary), the latest and dated handoff copies that the hooks write, the decisions list (and its backups), and recall output. Each match becomes `[REDACTED:<kind>]`:

- `aws`: `AKIA` or `ASIA` and 16 characters.
- `github`: `ghp_`, `gho_`, `ghu_`, `ghs_`, `ghr_`, `github_pat_`.
- `slack`: `xox[abprs]-`.
- `anthropic`: `sk-ant-...`. `openai`: `sk-...`.
- `google`: `AIza` and 35 characters.
- `jwt`: three base64url parts, the first starts with `eyJ`.
- `pem`: `-----BEGIN ... PRIVATE KEY-----` to `-----END ... PRIVATE KEY-----`.
- `url`: the password in `scheme://user:password@host`.
- `secret`: the value after `Authorization: Bearer`, and `key=value` or `key: value` where the key name ends with `password`, `passwd`, `passphrase`, `secret`, `secret_key`, `token`, `api_key`, `apikey`, `access_key` or `private_key`. A value after `Bearer` is masked. A quoted value is masked inside its quotes. The key stays.
- F65.a A prefix (`sk-`, `sk-ant-`, `gh?_`, `github_pat_`, `xox?-`, `AKIA`, `ASIA`, `AIza`, `eyJ`) matches only when no letter, digit, `_` or `-` comes before it. `tests/task-runner-suite.py` stays unchanged; `key=sk-...` and `"sk-proj-..."` are masked.
- F65.b A `secret` value is masked only when it has 8 or more characters, is not only letters, is not only digits, and is not a call, an index or a placeholder (a name after a dollar sign, a name in braces after a dollar sign, a letters-only name in angle brackets, or a name in double braces). A value that starts with a dollar sign but has other characters, such as `password=$uperS3cret!!`, is masked. A value in angle brackets with digits, such as `token=<abc12345XYZ>`, is masked. The value must start on the same line as the key. `token: 160000 of 400000`, `if not token: return None`, `api_key: str = Field(...)`, `Set HANDOFF_SECRET=0` and `secret = get_secret(name)` stay unchanged.
- F65.c The time to redact a text is linear: `"a." * 20000` and 200,000 base64url characters take under 1 second.

Text without secrets stays byte-identical. The function is idempotent. The hooks never write the unmasked value to a state file. The model writes its own agent handoff file with the Write tool and a hook cannot mask that write; this limit is documented, and every copy that a hook makes of it is masked. This amends F44.4 and ACs 143 and 152: the mark is now `[REDACTED:<kind>]` instead of `[redacted]`, and the patterns are the ones above. The nightly proof treats both marks as redacted.

Version: hooks 1.15.0; release 0.13.0. `HOOK_VERSION` in both hooks and `hook_version` in health rows and sidecars is `1.15.0`.

## F66 llm_map moves out; subagent rules preamble; evidence wording (2026-11-20)
Why: llm_map is a separate tool with its own life cycle. The README must not claim more than the evidence shows. A subagent must not treat the main session's rules as its own task.

**F66.a llm_map moves out.** llm_map is now a separate project: https://github.com/pratikgh0se/llm-map. This repository no longer ships `hooks/llm_map.py` or the llm-map skill folder. `install.sh` no longer installs llm_map or its skill.
- `--llm-map` and `--no-llm-map` are still accepted. Each prints exactly one line, `llm-map is now a separate project: https://github.com/pratikgh0se/llm-map`, and changes nothing else. The exit code is the same as without the flag.
- A saved `llm_map=1` line in `~/.config/lossless-handoff/install-defaults` is ignored and prints the same line. `--save-defaults` never writes an `llm_map` line again and removes an existing one.
- F64 still holds: a re-install never removes or changes an existing `llm_map.py` or skill. If one of them exists, the installer prints `llm-map: already installed, kept (now maintained at https://github.com/pratikgh0se/llm-map; this installer no longer updates it)`.
- `uninstall.sh` never removes `~/.claude/hooks/llm_map.py` or `~/.claude/skills/llm-map/` (listed in the manifest or not, with the marker line or not), because the llm-map project installs to the same paths. If either exists, it prints exactly one line: `llm-map: kept (remove it with ./install.sh --uninstall from https://github.com/pratikgh0se/llm-map)`. The manifest and record cleanup does not fail because of them.
- F60 and F61 (llm_map behaviour) are retired from this spec ("moved to the llm-map project"). Their numbers stay reserved.

**F66.b Subagent rules preamble.** When standing rules from the decisions list are injected at SubagentStart (F58), the injected block starts with exactly this line: `These are the user's standing rules for the main session of this project. Apply only the rules that fit your task. Your task brief comes first.` The preamble is the first line of the rules block. A newline follows it, then the F58.a header line `Project rules for this repo ...` and everything else, unchanged. The 4,000-character cut of F58.a counts the preamble. The main-session injection (SessionStart and PostCompact) does not get this line.

**F66.c Evidence wording.** `README.md` does not use the word "Proof" as a heading or a claim, and holds no `[C1]` to `[C8]` markers. The markers and the claim numbers live in `docs/evidence.md`. `--claims-lint` with no file argument lints `docs/evidence.md` of the repository tree (the tree around the script first, then the current folder). It still accepts an explicit path. `tests/local-proof.sh` lints `docs/evidence.md`. The README publishes a scored benchmark result only together with a link to its committed report under `docs/proof/benchmarks/`, a register entry in `hooks/claims.json` for it, and a list of its limits that includes the seed count. The README states that the live mechanism checks in `docs/evidence.md` currently include failures.

**F66.d Versions.** Product 0.14.0 (`install.sh`). `HOOK_VERSION` is `1.16.0` in every hook that has it. This amends the version value in ACs 136, 150, 172, 180, 188 and 267 again.

## F67 Auto-recall (opt-in) (2026-11-20)

Why: Claude often answers from its own memory (possibly lost in the middle, or compacted) instead of searching. Claude Code writes every message to the transcript file as the chat goes on, so the live context is searchable too. Auto-recall runs the search for Claude when the prompt refers to the past, and puts the exact quotes at the end of the context.

**F67.a Install.** New hook file `hooks/auto-recall.py`, registered as a `UserPromptSubmit` command hook `python3 <hooks dir>/auto-recall.py` with timeout 5 seconds.
- Opt-in: `install.sh --auto-recall` installs and registers it. A default install does not install or register it.
- `--save-defaults` writes `auto_recall=1` when `--auto-recall` is given. `--no-auto-recall` turns a saved default off for one run. `--save-defaults --no-auto-recall` removes the line. F64 holds: a re-install never removes it. For an installed copy the installer prints `auto-recall: already installed, kept`.
- `uninstall.sh` removes the file and its `settings.json` entry. `--dry-run` lists it. The settings edit keeps a backup, like the other hooks.
- `HANDOFF_AUTO_RECALL=0` makes the hook print nothing and exit 0.

**F67.b Trigger.** The hook reads the hook JSON on stdin (`prompt`, `transcript_path`, `cwd`, `session_id`). It fires only if all of these hold: the prompt does not start with `/`; and the prompt matches a cue (case does not matter). A cue is one of these phrases: `what did i say`, `what did you say`, `what did we decide`, `did we decide`, `did we agree`, `did i say`, `did i tell you`, `we decided`, `we agreed`, `i told you`, `i said`, `you said`, `you mentioned`, `i mentioned`, `last time`, `previously`, `as we discussed`, `as discussed`, `which one did`, `earlier you`, `earlier i`, `earlier we`, `said earlier`, `said before`, `as before`, `like before`, `same as before`, `do you remember`, `remember when`, `remember what`; or a double-quoted phrase of 3 or more words. A phrase matches as whole words, and case does not matter. The bare words `before`, `earlier`, `remember`, `did i`, `did we` and `what was the` are not cues: "run the tests before you commit" gives no output. Otherwise: no output, exit 0.

**F67.c Search and output.**
- Query: the prompt with the cue phrases removed, then the 8 longest remaining words of 4 or more characters. If fewer than 2 such words remain: no output, exit 0. A double-quoted phrase is also searched as an exact phrase.
- Scope: the transcripts of the current project (the scope of `recall.py search`), main chats and subagents. The current prompt is excluded. Mode: word and meaning if the meaning index exists, else word only. The word part matches whole words. Only user and assistant messages are shown; tool calls and tool results are left out (they are removed before the cut to the best hits). For speed, the hook lists only the project folders in `~/.claude/projects/` whose name starts with the encoded project root (every character that is not a letter or digit becomes `-`), plus the folder of the current transcript. The scope code of `recall.py` still decides by the working directory inside each transcript. The current prompt is excluded only when the hit is in the file of `transcript_path`; a newline in the prompt is compared as a space.
- The top 3 hits. Each snippet: spaces collapsed, at most 300 characters, passed through `redact()` (F65).
- Output on stdout, exactly: line 1 `Lossless Handoff auto-recall: earlier messages that match your words. Verify them before you rely on them.`; then one line per hit `- <id> <YYYY-MM-DD HH:MM> <role>: <snippet>` (id and role as `recall.py search` prints them); last line `Open one in full: python3 ~/.claude/hooks/recall.py open <id>`.
- No hits: no output, exit 0. A missing or incomplete `recall.py`: no output, exit 0.
- Time budget: 2.0 seconds for the whole hook. If the search is not done in time, no output, exit 0. The hook never fails a prompt: every error gives no output and exit 0.

**F67.d Health.** Each run that passes the trigger appends one JSON line to `~/.local/state/claude-handoffs/auto-recall.jsonl`: `{"ts", "session_id", "fired": true, "cue": <the matched phrase from the list, or "quote">, "hits": <n>, "ms": <int>, "timed_out": <bool>}`. The `cue` value is always a fixed list phrase or `quote`, never prompt text. No prompt text and no snippets are in this log.

**F67.e Versions.** Product 0.15.0 (`install.sh`). `HOOK_VERSION` is `1.17.0` in every hook that has it, `auto-recall.py` too. This amends the version value in ACs 136, 150, 172, 180, 188 and 267 again.

## F68 Strict recall rules (opt-in) (2026-11-22)

Why: the model can skip a recall search when it is wrongly sure. One short rule line next to the recall line makes a search more likely. It does not force one.

**F68.a Install.** Flag `--recall-rules`, saved key `recall_rules`, name `recall-rules`. Install writes the marker file `<hooks dir>/.recall-rules`. Uninstall removes it. F64 holds: `--save-defaults` writes `recall_rules=1`; `--no-recall-rules` turns a saved default off for one run; `--save-defaults --no-recall-rules` removes the line; a re-install never removes an installed marker and prints `recall-rules: already installed, kept`; `--dry-run` lists it; a default install does not write it.

**F68.b Rule line.** When the marker exists and `HANDOFF_RECALL_RULES` is not `0`, every place that injects the recall line (SessionStart `compact`, `startup` and `resume` output, and the SubagentStart output) adds this exact line directly after the recall line: `- recall rule: before you state an earlier number, path, name, command or decision, search for it. Do not answer from memory. If the search finds nothing, say so.` With no marker, or with `HANDOFF_RECALL_RULES=0`, the output is byte-identical to 0.15.0 (when recall-mcp is not installed). A summary node line, if present, follows the rule line.

**F68.c Health.** The inject row in `receipts.jsonl` has `"recall_rules": true|false`.

## F69 Recall MCP tool (opt-in) (2026-11-22)

Why: a tool in the tool list is easier for the model to use than a shell command that it must remember.

**F69.a Install.** Flag `--recall-mcp`, saved key `recall_mcp`, name `recall-mcp`, same F64 rules as F68.a (the kept message is `recall-mcp: already installed, kept`). Install copies `hooks/recall-mcp.py` (it is in the manifest) and runs `claude mcp add --scope user lossless-recall -- python3 <hooks dir>/recall-mcp.py`. If `claude` is not on the PATH, install prints `recall-mcp: claude CLI not found; register it later with: claude mcp add --scope user lossless-recall -- python3 <hooks dir>/recall-mcp.py`, still installs the file and exits 0. If the add command fails (for example the server is registered already), install prints one line with the command and exits 0. `--dry-run` lists the file and the command and runs nothing. Uninstall runs `claude mcp remove lossless-recall --scope user` when `recall-mcp.py` is installed (a failure is ignored) and removes the file. No code edits `~/.claude.json` directly.

**F69.b Server.** Stdlib-only MCP server over stdio: newline-delimited JSON-RPC 2.0 with `initialize`, `notifications/initialized`, `ping`, `tools/list` and `tools/call`. Server name `lossless-recall`, version `HOOK_VERSION`. The `initialize` reply echoes the `protocolVersion` of the client when it is one of `2025-11-25`, `2025-06-18`, `2025-03-26` or `2024-11-05`, and else gives `2025-06-18`. The `instructions` text (under 4,096 characters) holds the F68 rule sentence and one line on when to use the tools. A malformed JSON line gets a JSON-RPC error `-32700` and the server goes on. An unknown method gets `-32601` and an unknown tool name `-32602`. A notification gets no reply.

**F69.c Tools.** Each tool has `_meta: {"anthropic/alwaysLoad": true}`. `search_earlier_chat`: `{query: string (required), role?: "user"|"assistant"|"any" (default "any"), limit?: integer 1-10 (default 5)}`. It calls the search code of `recall.py` (loaded by path) for the project of the server working directory: same scope and ranking as `recall.py search` (word, and meaning when the index exists). Output: one line for each hit in the `recall.py search` hit format, through `redact()`. No hits: `no matches`. `open_message`: `{id: string (required), full?: boolean (default false)}`. Output: the same text as `recall.py open <id>` (with `--full` when `full` is true), through `redact()`. A result has at most 12,000 characters; a longer result is cut so that the total, including the cut marker, is at most 12,000 characters, and its last line is `[cut at 12000 characters]`. A bad input or an unknown id gives a tool result with `isError: true` and one line of text.

**F69.d Recall line.** When `recall-mcp.py` is installed, the injected recall line ends with ` Or call the search_earlier_chat tool.` (after the recall subagent sentence, when that is present).

**F69.e Health.** Each tool call appends `{"ts", "tool", "hits", "ms"}` to `recall-mcp.jsonl` in the state folder (`HANDOFF_STATE_DIR` is honoured). No query text.

**F69.f Neither F68 nor F69 forces a search.** The model decides. This is stated in `docs/recall.md` and `docs/limitations.md`.

**F69.g Versions.** Product 0.16.0 (`install.sh`). `HOOK_VERSION` is `1.18.0` in every hook that has it, `recall-mcp.py` too (this holds for F68 to F71). This amends the version value in ACs 136, 150, 172, 180, 188 and 267 again.

## F70 Re-anchor (opt-in) (2026-11-22)

**F70 (re-anchor).** Why: in a long context the model gives less weight to the standing rules that sit far back. Re-anchor repeats them near the end. It follows the F64 rules for opt-in parts.

- F70.a Install: `./install.sh --reanchor` (saved key `reanchor`; `--no-reanchor`; `--save-defaults --no-reanchor` removes the line). It copies `hooks/reanchor.py` (in the manifest) and registers a `PostToolUse` entry, matcher `*`, timeout 5. A re-install never removes it and prints `reanchor: already installed, kept`. `--dry-run` lists it. `uninstall.sh` removes the file and the entry.
- F70.b Count: the hook reads the context token count as `handoff-nudge.py` does (the usage of the last assistant entry: input + cache read + cache creation), from the end of the transcript only (64 KB, then 400 KB). It keeps its own copy of these few lines because `handoff-nudge.py` is optional (`--no-nudge`) and importing it would cost start time. A subagent event (non-empty `agent_id`) is ignored.
- F70.c Anchor: state in `reanchor-<session>.json` (`{"v":1,"anchor":<int>}`, default 0). A count below the anchor means a compaction: the anchor becomes the current count and nothing is printed. A count of the anchor plus the interval or more triggers an injection. The interval is 50,000, or `HANDOFF_REANCHOR_TOKENS` when it is an integer from 10,000 to 500,000. The new anchor is stored before the text is built, also when there is no rule, so the rules builder runs at most once per interval.
- F70.d Output: exactly one JSON object `{"hookSpecificOutput": {"hookEventName": "PostToolUse", "additionalContext": <text>}}` (this is the shape in the Claude Code hooks reference for PostToolUse). The text is the first line `Lossless Handoff re-anchor: the project's active rules, repeated so they stay near the end of your context.`, then the rules block of the SubagentStart hook (at most 4,000 characters, F58/F66.b, with the recall line at its end). The block comes from `postcompact-inject.py --rules-block` (new mode: stdin `{"cwd"}`, prints the text, nothing when there is no active rule, no health row). No active rule: no output.
- F70.e Off and errors: `HANDOFF_REANCHOR=0` prints nothing. Every error prints nothing and exits 0.
- F70.f Health: one row per injection in `health.jsonl`: `{"ts","session_id","event":"reanchor","tokens":<int>,"chars":<int>}`.
- F70.g Speed (measured on a 35 MB transcript): no-op path p50 20.0 ms, p95 22.3 ms (bare `python3 -c pass`: 11.3 ms); inject path p50 58.2 ms, p95 58.9 ms.
- F70.h Version: `HOOK_VERSION = "1.18.0"`.

## F71 Claim guard (opt-in, shadow by default) (2026-11-22)

**F71 (claim guard).** Why: the model sometimes states an earlier fact from memory ("as we decided ...") without searching. The guard finds those replies.

- F71.a Install: `./install.sh --claim-guard` (saved key `claim_guard`; `--no-claim-guard`). It copies `hooks/claim-guard.py` and registers a `Stop` entry, timeout 5. Re-install, dry-run and uninstall follow F70.a (`claim-guard: already installed, kept`).
- F71.b Input: the hook JSON with `session_id`, `transcript_path`, `stop_hook_active` and `last_assistant_message`. If `stop_hook_active` is true: nothing. In live mode there is at most one block per user turn (`claim-guard-<session>.json` holds the uuid of the last user message that was blocked).
- F71.c Cue: whole words, case-insensitive: `as we decided`, `we decided`, `as you said`, `you said`, `we agreed`, `as agreed`, `as discussed`, `you told me`, `you mentioned`, `as mentioned earlier`, `earlier you`, `last time`. The first cue of this list that matches is logged.
- F71.d Evidence: since the last real user message (type `user`, not a tool result, not meta), any of (a) a Bash tool call whose command contains `recall.py`, (b) a tool call whose name starts with `mcp__lossless-recall__`, (c) an entry whose text starts with `Lossless Handoff auto-recall:` (the header of `hooks/auto-recall.py`; the 5 entries before the user message are also checked, because the position of an injection entry is not documented). With evidence: nothing.
- F71.e Modes: `HANDOFF_CLAIM_GUARD` unset or `shadow`: one row `{"ts","session_id","would_block":true,"cue"}` in `claim-guard.jsonl`, no output. `block`: the same row, and the Stop output below. `0`: nothing. No reply text or prompt text is ever logged. Every error prints nothing and exits 0.
- F71.f Live output form. The hook prints `{"decision": "block", "reason": "You stated an earlier fact without searching. Search for it with recall, then correct or confirm it."}`. The hooks reference (Stop decision control) says: "`decision` | `"block"` prevents Claude from stopping" and "`reason` | Required when `decision` is `"block"`. Tells Claude why it should continue". We chose this form because it is the documented, long-standing form that carries a `reason`, and a claim without evidence is a fault that the user should see in the transcript. The other documented form, `hookSpecificOutput.additionalContext` with `hookEventName` `Stop`, is meant for "non-error feedback" and shows as "Stop hook feedback"; it is the fallback if the block form is removed. Both forms use the same loop limits: "the `stop_hook_active` input and the 8-consecutive-continuation cap" (quoted from the same page, 2026-11-22). The hook honours `stop_hook_active` and the once-per-turn rule.
- F71.g Version: `HOOK_VERSION = "1.18.0"`.

## F72 Hooks-folder override (2026-11-22)

Why: a benchmark arm runs a private copy of the hooks. It must not read the live install of the user, and a live install during a run must not change an arm.

**F72.a Override.** `HANDOFF_HOOKS_HOME` covers only the lookups of other installed files: `recall.py`, the marker `.recall-rules`, `recall-mcp.py` and `postcompact-inject.py`. When it names an existing folder, a hook looks for those files there instead of in `~/.claude/hooks`. If it is unset, empty or not a folder, the folder is `~/.claude/hooks`, as before. The lookups are in `auto-recall.py`, `postcompact-inject.py` (including the recovery call of `precompact-handoff.py` and `--check`), `recall-mcp.py`, `reanchor.py`, and the `lossless_handoff` parts `summary.py` and `prove.py` (for `recall.py`). `claim-guard.py` and `recall.py` look up no file in the hooks folder.

**F72.b No mixing.** When the override is set to a folder, a hook never falls back to `~/.claude/hooks` for those files, and it does not use a copy next to the hook file either. A missing file in the override folder means the part is absent (for example no recall line). The own parts of a hook (`lossless_handoff/*.py`, and any helper that the entry file loads from beside itself) always load from beside the entry file that runs. The override does not change that.

**F72.c Amendment of F69.** The limit of 12,000 characters per tool result includes the cut marker (see F69.c).

## Review amendments (2026-11-22, PR #32)

**F72.d Printed paths.** When `HANDOFF_HOOKS_HOME` names an existing folder, every injected or printed command that names the recall script uses `python3 <HANDOFF_HOOKS_HOME>/recall.py` instead of `python3 ~/.claude/hooks/recall.py`: the recall line, the summary node line, the `[more rules: ...]` line, the auto-recall footer, a stored recall line in handoff text, and the `open:` line of `recall.py describe`. Unset: the text is byte-identical to before.

**F72.e Agents file.** With the override, the recall subagent file is looked up only at `<HANDOFF_HOOKS_HOME>/agents/recall.md` (not at `~/.claude/agents/recall.md`), in `postcompact-inject.py` and in `lossless_handoff/summary.py`.

**F68.d No ledger.** With the marker `.recall-rules` (and `HANDOFF_RECALL_RULES` not `0`), SessionStart `startup`, `resume` and `compact` (the `--ledger --part 1` call) print the recall line followed by the rule line, also when the project has no decisions list or it has no active entry. Without the marker the output is unchanged (empty with no decisions list).

**F70.e Lock, preamble, usage.** Re-anchor holds an exclusive lock on `reanchor-<session>.lock` (state folder) from the read of the anchor to its save, so parallel tool calls inject at most once for each interval. The rules block of the re-anchor text has no SubagentStart preamble line. An entry with a usage total of 0 tokens is skipped when the count is read.

**F71.f User turn and evidence.** A user message is a real prompt: an entry with `isCompactSummary`, and string content that starts with `<task-notification>`, `<bash-input>`, `<bash-stdout>` or `<local-command-`, are not user messages. Evidence (c) is an auto-recall injection after the last user message; there is no lookback before it.

**F69.h Project, query, install.** The project of the server is `CLAUDE_PROJECT_DIR` if set, else the working directory. The query is passed after `--`, so a query that starts with `-` is searched as text. The fallback protocol version is `2025-11-25`. With `--recall-mcp`, if `claude mcp get lossless-recall` shows the server, install prints `recall-mcp: already installed, kept` and does not run `claude mcp add`.

**F70.f Conflict check.** A default install (no flag) does not count a foreign `reanchor.py` or `claim-guard.py` hook as a conflict. The two names count only when the flag is on or the file is installed.

**Modes.** `recall-mcp.jsonl`, `claim-guard.jsonl`, `claim-guard-<session>.json`, `reanchor-<session>.json` and `reanchor-<session>.lock` are created with mode 0600.

## F73 Key history (2026-11-22)

Why: on update chains, search returns one window for each message, newest first, with look-alike keys mixed in. A 14-step chain came back complete in 0 of 9 cases. A history of one identifier, oldest first, shows the whole chain.

**F73.a CLI.** `python3 recall.py history <identifier> [--role user|assistant|any] [--all]`. Default role `any` (all segments, as `search` does). Scope: as `recall.py search` (this project, main chats and subagents).

**F73.b Match.** The identifier matches as a whole token, case does not matter. The characters next to the match are not in `[A-Za-z0-9_./-]`. So `invoice-mailer` does not match `invoice-mailer-eu`, `invoice-mailer.v2` or `xinvoice-mailer`, and does match `` `invoice-mailer` ``, `invoice-mailer,` and `(invoice-mailer)`. Reading chosen: a final `.` that is not followed by a token character (a sentence end) is allowed after the match, so `use invoice-mailer.` matches.

**F73.c Unit.** Each sentence with a match, plus the sentence before and the sentence after it in the same message. Sentences split at `. `, `? `, `! `, a newline or the message end. Reading chosen: windows of one message that overlap merge into one entry, so no text repeats.

**F73.d Excluded.** (a) tool calls and results of recall itself (a Bash command that holds `recall.py`, any `mcp__lossless-recall__` call, and the tool results of those calls, matched by tool id); (b) text that starts with `Lossless Handoff auto-recall:`; (c) in the MCP tool and in auto-recall, only the record of the last user prompt of the current session (the records after it stay visible). MCP: the main transcript whose session id equals env `CLAUDE_CODE_SESSION_ID`; if the variable is missing, no transcript has that id, or the file was last written more than 600 seconds ago, (c) does not apply (no guess, no newest-transcript rule). Auto-recall: the `transcript_path` of the hook input, and only when its last user message is the current prompt, matched by equal text or, for a prompt of 20 or more characters, by its first 80 characters found in that message. `redact()` runs on the full message text before the sentence split; (d) duplicates: the same uuid with the same text in two files, then the same timestamp, role and normalized text.

**F73.e Output.** Line 1: `history of <identifier>: <N> mention(s), oldest first. A later mention can be a rejected proposal, a dry run or an undo; read all of them.` Then `- <id> <YYYY-MM-DD HH:MM> <role>: <text>` for each entry (id and role as in `recall.py search`; spaces collapsed; through `redact()`), oldest first by timestamp, ties in file order. No match: `history of <identifier>: no mentions`.

**F73.f Cap.** At most 4,000 characters in total. Over the cap without `--all` (and in MCP `key_history`, and in auto-recall at 1,500 per identifier and 4,000 in total; amendment 2: 2,000 per identifier), shrink in this order and stop at the first step that fits: (1) drop the neighbour sentences (only the matching sentence of each entry stays); (2) cut each entry to a 200-character window centred on the match; (3) cut each entry to a 120-character window (a cut side shows `…`); (4) cut each entry to an 80-character window; (5) only then the middle cut: line 1, the 2 oldest entries, the line `[<K> mention(s) omitted in the middle; run: python3 <hooks>/recall.py history <identifier> --all]` (path as in F72), and as many of the newest entries as fit (taken from the 80-character rows). Why: the middle cut dropped the deciding statement of long chains. `--all`: no cap.

**F73.g MCP tool.** `key_history` with `{identifier: string (required), role?: "user"|"assistant"|"any"}` and `_meta: {"anthropic/alwaysLoad": true}`. Same output, 4,000-character cap always on, then the 12,000-character cap of F69. Description: `Every mention of one identifier (a key, file, service, setting or name) in this project's chats, oldest first. Use it before you state the current value of anything that can change.` Health row in `recall-mcp.jsonl` with `tool: "key_history"`. The server instructions (F69) add: `For the current value of a setting, key or decision, call key_history and read every mention: the newest mention can be a rejected proposal.`

## F74 Search fixes (2026-11-22)

`recall.py search` and `search_earlier_chat` apply the exclusions (a), (b) and (d) of F73.d. The tool also applies (c). Hits that match as whole tokens (F73.b rule) rank above hits that match only as substrings, and this order is applied before the cut to 200 hits; inside each group the old order stays. Meaning-only hits count as substring hits. The description of `search_earlier_chat` adds: `Hits are newest first. A newer hit can be a rejected proposal or a dry run. For the history of one identifier, use key_history.` The hit line format does not change.

## F75 Auto-recall query (2026-11-22)

Amends F67.c. The trigger (F67.b) does not change.

- **Identifier.** A token of the regex form `[A-Za-z0-9][A-Za-z0-9_./-]*[_./-][A-Za-z0-9_./-]*[A-Za-z0-9]` (3 or more characters, and it holds a letter; trailing `.`, `_`, `/` and `-` of a run are dropped first), or a token in backticks. Order (amendment 2): (1) backticked regex-form tokens; (2) other regex-form tokens that are not plain lowercase hyphen compounds (they hold a digit, `_`, `.` or `/`, or a capital); (3) plain lowercase hyphen compounds `[a-z]+(-[a-z]+)+` such as `dry-run`; (4) other backticked tokens. Prompt order inside a group. No duplicates. Not identifiers: a URL, a cue word, `e.g`, `i.e` and `and/or`, and a backticked token that is in the stop list below or is a plain word of 8 or fewer lowercase letters with no digit (for example `current`, `previous`, `replaced`, `null`).
- **History mode.** If the prompt has 1 or more identifiers, the hook injects the F73 history of the first 3 identifiers that have at least one mention (identifiers with no mention use no slot; in-process, same scope and exclusions, the current prompt left out), at most 2,000 characters for each identifier and 4,000 in total (a block that does not fit whole in what is left is dropped, so a third identifier shows only if it fits whole). Output: line 1 `Lossless Handoff auto-recall: the history of the identifiers in your prompt, oldest first. A later mention can be rejected, a dry run or undone. This can be partial; search for the rest.`, then each block (F73 line 1 and entries), then one last line `Full history: python3 <hooks>/recall.py history <identifier> --all` (choice: the first identifier that has mentions). An identifier with no mention is left out. If none has a mention, the F67.c word search runs.
- **Word search.** With no identifier, the word search as before, and the query words leave out: `previous, replaced, rejected, proposal, remember, current, earlier, value, values, answer, answers, setting, settings, before, which, there, their, about, would, could, should`.
- **Time.** The 2.0-second budget stays. The ids of recall's own tool calls are cached by transcript path in the process. Before each identifier, if 1.2 seconds have passed, the hook stops and prints the blocks found so far.
- **Health.** The row of `auto-recall.jsonl` adds `"mode": "history"|"search"` and `"identifiers": <n>` (the number of identifiers found, never the text). `hits` counts mentions in history mode. The 2.0-second budget and the no-error rule do not change.

**F75.b Known limit.** Exclusion (a) removes every Bash call whose command holds `recall.py`, so it also removes the results of unrelated commands such as `git diff hooks/recall.py`. `boundary_ok` skips a run of dots after a match, so `invoice-mailer... ok` matches.

**F75.a Versions.** Product 0.17.0 (`install.sh`). `HOOK_VERSION` is `1.19.0` in every hook that has it. The default install does not change.

## F77, F78, F80: history guard, size trigger and action guard (0.18.0, hooks 1.20.0)

Why: in a long chat a key can have many values (set, changed, rejected, undone). The model can use an old value. These three parts show the full history of a key when the model is about to use it. All three are opt-in. The default install does not change. They share the rules below and the code in `guard_common.py`.

**Terms.**
- *Identifier*: the F75 rule with its amendments. `guard_common.py` loads `identifiers()` from `auto-recall.py` (looked up like the other parts, F72), so there is one rule. If `auto-recall.py` is not installed, a fallback copy is used; `tests/smoke.sh` checks that both give the same result on a corpus. A tool input or tool result excludes an anchor by name: every name-like token in it (not only identifier-form tokens) counts, for string and list content.
- *Text message*: a real user message or a message of the assistant. Tool input, tool result, recall output and hook text are not text messages.
- *Subject*: an anchor (an identifier, see below) whose mentions are in 2 to 40 text messages of the current session, and at least 2 of them are user messages. Amendment A: the anchor must be an identifier (F75 rule, applied to the reply, the tool input or the prompt), but its mentions in earlier messages are counted with the F73 match (whole token, case-insensitive, boundary `[A-Za-z0-9_./-]`), not with the identifier rule. So the anchor `Zeta` counts earlier messages that write the plain word Zeta, as `key_history` does. A bare capital word in the reply is not an anchor. One shared function (`guard_common.Index`) does this for F77, F78 and F80. For F77 and F80 the messages of the turn in progress count: the current user prompt and the text messages of the assistant in this turn. This covers a long turn with no guidance, where the model changes a key itself. For F78 the current prompt is not counted. One user message is not enough: it gives too many fires on ordinary hyphen words.
- *Context count*: the usage of the last assistant entry (input, cache read and cache creation tokens), skipping an entry with a total of 0. Same rule as `reanchor.py`.

**Shared subject rules (F77 and F80).**
1. An *anchor* is an identifier in the text that the guard checks. The guard uses the first 60. An anchor that is an existing path (`os.path.exists(os.path.join(cwd, token))`, token as written) is left out.
2. If the anchor is a subject, it is the subject. If it is not, but it was in an earlier text message, the subjects are the identifiers in the same sentence as that earlier mention. A key that was stated one time is not a subject, and a sibling key (`queue-limit-eu` and `queue-limit`) is another token.
3. Evidence: a subject is left out if this user turn already holds a `key_history` call or a `recall.py history` call that names it, or an injected block `history of <subject>:`.
4. Cooldown: a subject that a guard showed is not shown again unless it has a new mention or the context grew by 50,000 tokens. Shadow mode saves the cooldown too, so shadow mode logs what live mode would show. The state file holds a hash of each key (first 16 hex characters of SHA-256 of the lower-case key), not the key text. F77 and F80 share one cooldown table in `history-guard-<session>.json`, so one change is not shown twice.
5. At most 4 subjects, in text order. The text holds the F73 history block of each subject: 1,500 characters each, 6,000 in total. The block includes the current turn (no cut at the current prompt). The scope of the lookup is narrowed to the project folders first (as auto-recall does), so a cold run on a machine with thousands of project folders stays inside the budget.
6. Threshold: the context count is 100,000 tokens or more.
7. Every error or a 3.0-second timeout gives no output and exit 0. Stdlib only. Lookups of other installed files follow F72. The state file, the logs and `history-guard-<session>.json` have mode 0600 and use `HANDOFF_STATE_DIR`. The hooks read all of stdin before they check the mode, so the caller never gets a broken pipe. A log row holds no reply text, no input text and no identifier text.

**F77 History guard.** `./install.sh --history-guard` (saved key `history_guard`, `--no-history-guard`). It copies `hooks/history-guard.py` and `hooks/guard_common.py` and registers a `Stop` entry, timeout 5. It works with or without `--claim-guard` (separate file, separate entry). Input: `session_id`, `transcript_path`, `cwd`, `stop_hook_active`, `last_assistant_message`.
- It does nothing if `stop_hook_active` is true, or if the guard already showed history in this user turn (the turn marker in the state file is the uuid of the current prompt).
- The anchors are the identifiers of the reply that are not in a tool input or a tool result of this turn (the identifiers of both are collected).
- Modes (`HANDOFF_HISTORY_GUARD`): unset or `shadow`: one row in `history-guard.jsonl`: `{"ts","session_id","mode","fired":true,"subjects":<n>,"anchors":<n>,"tokens":<int>,"chars":<int>,"ms":<int>}`, no output. `block`: the same row and the output. `0`: nothing. `HANDOFF_HISTORY_GUARD_TOKENS` (10,000 to 1,000,000) sets the threshold.
- Output form. The current hooks reference (https://code.claude.com/docs/en/hooks, section "Stop decision control", read 2026-11-22) says: "`hookSpecificOutput.additionalContext` | Non-error feedback for Claude. The conversation continues so Claude can act on it, but unlike `decision: "block"` it is shown in the transcript as hook feedback rather than a hook error". It gives this example, and the hook prints this form:
```json
{"hookSpecificOutput": {"hookEventName": "Stop", "additionalContext": "<text>"}}
```
  The same page says that this form keeps the conversation going through the same loop protections as `decision: "block"` (the `stop_hook_active` input and the cap of 8 consecutive continuations). The older form `{"decision": "block", "reason": text}` is also documented and is not used here, because it shows as a hook error. The docs and the design agree, so the docs form is used.
- `additionalContext` line 1, exactly: `Lossless Handoff history check: your reply uses values that changed in this chat. The full history is below, oldest first. A later mention can be a rejected proposal, a dry run or an undo. Read every mention in order. If your reply is correct, send the same reply again. If it is not, send the corrected reply. Do not mention this check.`
  Then the F73 blocks.

**F78 Size trigger.** `./install.sh --recall-size-trigger` (saved key `recall_size_trigger`, `--no-recall-size-trigger`). It needs `--auto-recall`. The install writes the empty marker `<hooks dir>/.recall-size-trigger`. Uninstall removes it. If auto-recall is not installed, the installer prints `recall-size-trigger: needs --auto-recall; skipped` and exits 0. A rerun prints `recall-size-trigger: already installed, kept`.
- With the marker, and when no F67.b cue matches, auto-recall fires if all of these hold: the prompt does not start with `/`; the context count is 100,000 tokens or more (`HANDOFF_AUTO_RECALL_TOKENS`, 10,000 to 1,000,000); the prompt holds 1 or more identifiers that are subjects in the current session and are not existing paths below cwd.
- Output: the F75 history output for the first 3 such identifiers (same caps and format as F75). No word-search fallback. The 2.0-second budget and the no-error rule do not change.
- The health row of `auto-recall.jsonl` has `"cue": "size"`. Off switch: `HANDOFF_AUTO_RECALL_SIZE=0`.
- Without the marker, auto-recall behaves as in 0.17.0.

**F80 Action guard.** `./install.sh --action-guard` (saved key `action_guard`, `--no-action-guard`). It copies `hooks/action-guard.py` and `hooks/guard_common.py` and registers a `PostToolBatch` entry, timeout 5.
- Why: in work with no guidance, the risk is an action (a write, an edit, a command) that uses an old, rejected or undone value. The Stop guard sees only the last reply.
- Event. The current hooks reference lists `PostToolBatch` ("After a full batch of parallel tool calls resolves, before the next model call"). Its section "PostToolBatch decision control" says: "`PostToolBatch` hooks can inject context for Claude." and "`additionalContext` | Context string injected once before the next model call". The hook prints this form, so `PostToolUse` is not used:
```json
{"hookSpecificOutput": {"hookEventName": "PostToolBatch", "additionalContext": "<text>"}}
```
  The event has no matcher, and the hook input holds `tool_calls` (`tool_name`, `tool_input`, `tool_use_id`, `tool_response`). The hook ignores `tool_response`.
- Inputs scanned: the new text of `Edit` (`new_string`), `MultiEdit` (each `new_string`), `Write` (`content`) and `NotebookEdit` (`new_source`), and the `command` of `Bash`. `old_string`, `file_path` and every other tool are ignored.
- Anchors, subjects, evidence, cooldown, threshold (`HANDOFF_ACTION_GUARD_TOKENS`), caps: as in the shared rules. The names of the current turn do not exclude an anchor (the call itself holds them).
- Modes (`HANDOFF_ACTION_GUARD`): unset or `shadow`: one row in `action-guard.jsonl` (the F77 fields and `"tool": <tool name>`), no output. `inject`: the same row and the output. `0`: nothing. The hook never denies or blocks a tool call.
- `additionalContext` line 1, exactly: `Lossless Handoff history check: your last tool call used names whose values changed in this chat. The full history is below, oldest first. A later mention can be a rejected proposal, a dry run or an undo. If the call used an old, rejected or undone value, fix it now. If it is correct, go on. Do not mention this check.`
  Then the F73 blocks.

**F77-F80.a Versions.** Product 0.18.0 (`install.sh`). `HOOK_VERSION` is `1.20.0` in every hook that has it, and in `guard_common.py`. The default install does not change. `guard_common.py` is installed with any of the three flags and is kept up to date after that.

## F81 Recall rule on by default (2026-11-23)

Why: in the 2026-11-23 proof test, Claude answered "unknown" for exact strings that a recall search would have found, because the current files no longer held them. The F68 rule line is short and costs almost no context, so it becomes the default, and it names this case.

**F81.a Default install.** A default install writes the marker file `<hooks dir>/.recall-rules` (F68.a). `--no-recall-rules` skips it for that run. `--save-defaults --no-recall-rules` saves `recall_rules=0`, and later default installs then do not write the marker. A re-install still never removes an installed marker, except that `--no-recall-rules` together with `--save-defaults` removes it and prints `recall-rules: removed`. Uninstall removes it. `--dry-run` lists it. `HANDOFF_RECALL_RULES=0` still turns the line off at run time (F68.b). The `--recall-rules` flag stays valid and changes nothing when the marker is the default.

**F81.b Rule line.** The F68.b line becomes exactly: `- recall rule: before you state an earlier number, path, name, command or decision, search for it. Do not answer from memory. If a value is not in your context, or a file no longer holds it, search before you answer "unknown". If the search finds nothing, say so.` It goes in the same places as F68.b (SessionStart `compact`, `startup` and `resume`, and SubagentStart), directly after the recall line. With no marker or with `HANDOFF_RECALL_RULES=0`, the output has no rule line (as in F68.b). The F69.b `instructions` text of the recall MCP server holds this new line too.

**F81.c Release.** Version 0.19.0, hooks 1.21.0. F64 (minimal default install) now lists the recall rule as part of the default install. README install section and `install.sh --help` say that the recall rule is on by default and how to turn it off.

## F83 Recall robustness and a recovery step (2026-11-24)

Why: `cd <hooks dir> && python3 recall.py search ...` searched 0 sessions and looked like an empty result. The F81 rule line had no step for a failed or denied search.

**F83.a Folder fallback.** When `recall.py` runs with no `--cwd`, the current folder is the folder that holds `recall.py`, and `OLDPWD` names an existing folder that is not that folder, recall uses `OLDPWD` as the current folder for the project.

**F83.b Zero-session warning.** When a `search` covers 0 sessions, `recall.py` also prints this line on stdout: `recall.py: no sessions for project <root>. This is the wrong folder, not an empty result. Run: python3 <full path of recall.py> search "<words>" --cwd <project folder>`. The exit code does not change.

**F83.c Recall line.** In the injected recall line, the text `(then: recall.py open <id>; recall.py user --last 20)` becomes `(same full path for: open <id>; user --last 20; do not cd)`.

**F83.d Rule line.** The F81.b line becomes exactly: `- recall rule: if your context does not clearly show an earlier number, path, name, command or decision, run the recall command above before you answer. Copy it exactly: full path, no cd. A failed or denied command is not "not found": run the exact command again. If no search can run, say so.` The F69.b `instructions` text of the recall MCP server holds the same line. Places and switches are as in F81.b.

**F83.e MCP sentence.** The recall line and the rule line mention the MCP tool (`search_earlier_chat`) only when the recall MCP server is registered for the user (the server name that `install.sh --recall-mcp` registers is in the user MCP configuration), not only when the file exists. When it is registered, the rule line ends with ` If Bash is not allowed, call search_earlier_chat.`

**F83.f Docs.** The recall docs name the allow rule `Bash(python3 ~/.claude/hooks/recall.py:*)` (F44.7) and say that it lets the exact recall command run without a prompt in ask mode and in headless runs (`claude -p`). F83 does not change what the installer writes.

**F83.g Release.** Version 0.19.1, hooks 1.21.1.

## F84 Batch recall calls (2026-11-25)

Why: one recall call did one thing. Claude then wrote a loop or a shell variable, and Claude Code blocks such a command in headless mode and asks for permission in interactive mode. In the 0.19.1 check, 3 searches were blocked.

**F84.a Open several ids.** `open <id> [<id> ...]` accepts 1 to 10 ids. More than 10 ids gives exit 2 and `recall.py: at most 10 ids in one call`. With 2 or more ids, the default of `--around` is 0. An explicit `--around K` applies to each id. `--from` is valid with one id only (else exit 2). The blocks print in argument order. A repeated id prints one time. Recall removes repeated ids first. The number of ids is the number after this step, but the limit of 10 counts the ids as given. With `--full`, the caps of F44.12 stay. For an id that is malformed, unknown or ambiguous, recall prints on stdout the line `recall.py: no message for <id> (<reason>)` and continues. The exit code is 0 when 1 or more ids printed a message, and 2 when none did. When none did, recall also prints the F84.c usage line on stderr. With 2 or more ids, the cap of each message body is `max(1000, 10000 // <number of messages to print>)` characters without `--full`. The cut marker of F44.12(a) stays. When the total output cap removes whole ids, the last line is `[not shown: <id> <id> ...; run open again with these ids]`. With one id, the output is the same as before, byte for byte.

**F84.b Search several patterns.** `search <pattern> [<pattern> ...]` accepts 1 to 5 patterns. More than 5 gives exit 2 and `recall.py: at most 5 patterns in one call`. Each pattern is one search with the same flags. With 2 or more patterns: the mode line prints one time, first. Then, for each pattern in argument order, recall prints the line `== <pattern>`, the hit lines and the count line of that pattern. `--limit` applies to each pattern, and its default is 8. The project scope is resolved one time. The F83.b warning prints one time, last. When the total output cap removes whole patterns, the last line is `[not shown: "<pattern>" ...; run search again with these patterns]`. With one pattern, the output is the same as before, byte for byte.

**F84.c Usage help on an error.** After each exit-2 error line, recall prints on stderr one more line: `usage: python3 <full path of recall.py> search "<words>" ["<words>" ...] | open <id> [<id> ...] | user --last 20`.

**F84.d Recall line.** In the injected recall line, the text `(same full path for: open <id>; user --last 20; do not cd)` becomes `(same full path for: open <id> [<id> ...]; user --last 20. One call takes several patterns or several ids. Do not use cd, a loop or a shell variable)`. The rule line of F83.d does not change. The F69.b text of the recall MCP server uses the same new text. The file `agents/recall.md` says that one call takes several ids or patterns.

**F84.e Docs.** `docs/recall.md` and the README show one example of each batch call. The README version line names 0.20.0 and hooks 1.22.0.

**F84.f Acceptance.**
1. `open A B C` on a fixture prints 3 blocks in that order, each with its heading, and exits 0. `open A` gives the same bytes as hooks 1.21.2.
2. `open A zzzzzzzz:5 B` prints block A, the line `recall.py: no message for zzzzzzzz:5 (...)`, then block B, and exits 0. `open zzzzzzzz:5 yyyyyyyy:6` exits 2.
3. `open` with 11 ids exits 2 with the F84.a text. `open A B --from 0` exits 2.
4. With 10 ids of 5,000-character messages, each body is cut at 1,000 characters with the F44.12(a) marker, and the total is 12,000 characters or less.
5. `search foo bar` prints one mode line, then `== foo` with its hits and count line, then `== bar` with its hits and count line. `search foo` gives the same bytes as hooks 1.21.2.
6. `search` with 6 patterns exits 2 with the F84.b text. With 2 patterns and no `--limit`, each pattern shows 8 hits at most.
7. In a folder with 0 sessions, `search foo bar` prints the F83.b warning one time.
8. `search` with no pattern exits 2, and stderr ends with the F84.c usage line.
9. All four injection points (PreCompact handoff, `--ledger --part 1`, SessionStart, SubagentStart) hold the F84.d text. Part 1 stays below 10,000 characters with a 180-entry ledger.
10. `HOOK_VERSION` is 1.22.0 in all hook files. `install.sh` VERSION is 0.20.0.
```

## F85 Recall speed on a large project (2026-11-25)

Why: on a project with 4,058 sessions, a keyword search took 17 to 19 s. F44.5 says under 10 s. Recall read 2,075 whole files to find its own tool calls, and read each whole file to parse a few lines. The lossless check searched all sessions with a 30 s limit, and one check timed out.

**F85.a Candidate lines only.** When `rg` gives the candidate lines, recall parses only those lines. It stops reading a file after the last candidate line, or it seeks to a byte offset.

**F85.b Own tool calls.** The scan for the ids of recall's own tool calls (F73.a) runs only for transcripts that have a candidate line. With `rg` on PATH, one `rg` call finds the lines that contain `recall.py` or `lossless-recall`, and recall parses only those lines.

**F85.c Same output.** For each fixture of F44.8, F57, F73 and F74, stdout is the same byte for byte with `rg` and without `rg`, and the same as hooks 1.22.0.

**F85.d Counter seam.** With `RECALL_STATS=1`, recall prints on stderr one last line: `recall stats: transcripts_opened=<n> lines_parsed=<n> rg_calls=<n> ms=<n>`. `transcripts_opened` counts the transcript files that recall itself opens to parse messages. With no such variable, stderr does not change.

**F85.e Lossless check.** The `lossless` check of `--prove` adds `--session <id8>` to its search, where `<id8>` names the transcript of the receipt. The limit of each recall call is 60 s. The variable `HANDOFF_PROVE_RECALL_TIMEOUT=<seconds>` changes this limit (for tests). A timeout gives `skip` with the reason `timeout`.

**F85.f Acceptance.**
1. Fixture: 50 transcripts of 2,000 lines each. The pattern is in 3 lines of 2 transcripts, and those 2 transcripts hold 4 lines with the text `recall.py`. With `rg` and `RECALL_STATS=1`, on the second run (the scope cache is warm): `lines_parsed` is 7 or less, and `transcripts_opened` is 2 or less. The hits are the 3 planted lines.
2. The same search with `rg` removed from PATH prints the same stdout.
3. A hit inside a recall tool call or its result is still left out (F73.a).
4. The lossless check on a fixture with 2 sessions that hold the same sentence passes, and the recorded search arguments contain `--session`.
5. With `HANDOFF_PROVE_RECALL_TIMEOUT=2`, a fake recall that sleeps 5 s gives `skip` and `timeout` for the lossless check.

## F86 A check that gives correct advice (2026-11-25)

Why: `--check` told the user to run the installer again for a missed compaction and for a failed proof. It did not test recall, and it printed nothing when all was well.

**F86.a Two classes.** Install problems are: settings unreadable, a hook not wired, a hook file missing, a file that differs from the manifest, a version mismatch, `recall.py` missing, and the allow rule `Bash(python3 ~/.claude/hooks/recall.py:*)` missing. Data problems are: compactions without a handoff, a failed proof, and failing or stale claims. The line is `HANDOFF CHECK: <install problems>. Run the installer again, then restart Claude Code.` when there are install problems only. It is `HANDOFF CHECK: <data problems>.` when there are data problems only: no installer advice. With both classes it is `HANDOFF CHECK: <install problems>. Run the installer again, then restart Claude Code. Also: <data problems>.`

**F86.b Verbose mode.** `--check --verbose` prints one line for each check: `ok: <name>` or `problem: <text>`. Then it prints: `info: recall rule on` or `info: recall rule off`; `info: recall covers <n> sessions for <project root>` for the current folder; `info: claude on PATH: yes` or `no`. The last line is `HANDOFF CHECK: all ok (<n> checks)` or the F86.a line. The command makes no model call, exits 0, and ends in 5 s on a fixture.

**F86.c Installer.** The last line of a real install is `Check: python3 ~/.claude/hooks/postcompact-inject.py --check --verbose`.

**F86.d Docs.** `docs/troubleshooting.md` gives the advice for each class. The README line "Current versions" names the same versions as `install.sh` and `HOOK_VERSION`. The README and `docs/limitations.md` line about cut handoffs gives the count and the date range from `health.jsonl`, for main chats and for subagents apart, and says that only auto-extracted fact sections are cut first. F44.5 gets the measured time and the session count.

**F86.e Acceptance.**
1. A fixture with only a failed proof prints `HANDOFF CHECK: proof failed: 1 checks; see proof-report.md.` and no installer advice.
2. A fixture with a missing hook file and 2 missed compactions prints the two-class line of F86.a.
3. A fixture with no allow rule for recall prints an install problem that names the rule.
4. A healthy fixture prints nothing with `--check`, and with `--check --verbose` prints only `ok:` and `info:` lines and `HANDOFF CHECK: all ok (<n> checks)`.
5. A test reads the README version line and fails when it differs from `install.sh` VERSION or `HOOK_VERSION`.
6. `HOOK_VERSION` is 1.22.1 in all hook files. `install.sh` VERSION is 0.20.1.

## F87 Safety fixes (2026-11-25)

Why: a cold review found 4 gaps. Recall with `--cwd` reads other projects with no prompt. `redact()` did not mask 9 common secret shapes. The state folders had mode 0755. A handoff that was already injected could be injected again as current when `PreCompact` did not run.

**F87.a Recall stays in the project of the session.** This applies to `search`, `open`, `user`, `history`, `handoffs`, `map`, `describe` and `nodes`. When `CLAUDE_CODE_SESSION_ID` is set and a transcript `<projects>/*/<that id>.jsonl` exists, the home root is the project root (F39.1) of the first `cwd` of that transcript. If `--cwd` names a folder whose project root is not the home root, recall prints on stderr `recall.py: <root> is another project. A chat reads only its own project (<home root>). To read another project, run this command in a terminal.` and exits 2. It prints no chat text. With no `--cwd`, when the project root of the current folder is not the home root, recall uses the home root. With no such variable, or with no such transcript, recall works as before. `index`, `session-end` and the MCP tool do not change. `SECURITY.md` states the limit: a call that unsets the variable or that reads the transcript files directly does not match the allow rule.

**F87.b More secret shapes.** `redact()` also masks, with these kinds:
- `stripe`: `sk_live_`, `sk_test_`, `rk_live_`, `rk_test_`, `pk_live_`, `pk_test_` with 16 or more letters or digits; `whsec_` with 24 or more.
- `gitlab`: `glpat-`, `gldt-`, `glrt-`, `glcbt-`, `glptt-` with 20 or more characters of `[A-Za-z0-9_-]`.
- `huggingface`: `hf_` with 30 or more letters or digits.
- `telegram`: 8 to 10 digits, `:AA`, then 33 characters of `[A-Za-z0-9_-]`.
- `slack`: the path after `https://hooks.slack.com/services/` (also `workflows/` and `triggers/`), 20 or more characters. The host stays.
- `cookie`: the full value of a `Cookie:` or `Set-Cookie:` header to the end of the line.
- `cli`: the password after `-p` in a `mysql`, `mysqldump`, `mysqladmin` or `mariadb` command; the password after `user:` in `curl -u` or `curl --user`.
- `secret`: the value in `password is <value>`, `password was <value>` (also `passwd`, `passphrase`, `passcode`), when the value passes the value filter of F65.
The copy in `lossless_handoff/redaction.py` gets the same patterns (F65). A bare 40-character AWS secret with no key name is not masked; `SECURITY.md` says so.

**F87.c Private folders.** The installer sets mode 0700 on the state folder and on each folder below it. Each hook that creates a state folder creates it with mode 0700. `--check` reports the install problem `state folder is open to other users: <path>` when the state folder or `projects/` has a group or other permission bit. File modes do not change (F52).

**F87.d A handoff serves one compaction.** Each receipt row (F47.a) gets `health_ts`: the `ts` of the `<key>-last-health.json` that the hook read. Before a part accepts a handoff, it reads the last 256 KiB of `receipts.jsonl`. The handoff is used when a row has the same `key`, the same `health_ts`, and a `ts` more than 60 seconds old. A used handoff is handled as a health record older than 15 minutes that does not belong to this compaction: part 1 runs the recovery of F45.b; if recovery fails, the first line is the `HANDOFF DEGRADED` line with `handoff not refreshed for this compaction`; parts 2 and 3 do as F45.b says. A receipt row with no `health_ts` never makes a handoff used. An unreadable `receipts.jsonl` changes nothing.

**F87.e Acceptance.**
1. Two fixture projects A and B, each with one transcript that holds a unique token. With `CLAUDE_CODE_SESSION_ID` set to the session of A: `search <token of B> --cwd <B>` exits 2, stdout is empty, stderr holds `is another project`.
2. The same variable, current folder B, no `--cwd`: `search <token of A>` finds the token of A.
3. With the variable not set: `search <token of B> --cwd <B>` finds the token (as hooks 1.22.1).
4. `index --cwd <B>` and `session-end` work with the variable set.
5. For each of these 9 samples, the secret part is not in the output of `redact()` and `[REDACTED:<kind>]` is: a Stripe `sk_live_` key, a GitLab `glpat-` token, a Hugging Face `hf_` token, a Telegram bot token, a Slack webhook URL, `Cookie: sessionid=abc123def456; theme=dark99aa`, `mysql -u root -pS3cr3tPw99 db`, `curl -u admin:S3cr3tPw99 https://x.test`, `the password is S3cr3tPw99`.
6. These texts come back unchanged: `mkdir -p/tmp/abc123`, `docker run -p8080:80 x`, `ssh -p2222 host`, `the password is required`, `commit 3f786850e387550fdab836ed7e6dc881de23001b`.
7. `redact(redact(x)) == redact(x)` for each sample of item 5. The fallback copy gives the same output as `recall.py` for items 5 and 6.
8. 1,000,000 characters of text with no secret pass `redact()` in less than 2 seconds.
9. Install into a temp HOME whose state folder, `projects/x/` and `recall/` have mode 0755: after the install each has mode 0700 and each file has mode 0600.
10. A state folder with mode 0755: `--check` prints `state folder is open to other users`. With mode 0700: no such text.
11. Fixture: a fresh health record, a handoff file with token T1, and a receipt row with the same key and `health_ts`, 61 seconds old, and no way to recover: part 1 output starts with `HANDOFF DEGRADED:` and holds `handoff not refreshed for this compaction`.
12. The same fixture with a receipt row 10 seconds old: part 1 prints the handoff with no warning, and parts 2 and 3 print their parts.
13. The same fixture with a receipt row that has no `health_ts`: part 1 prints the handoff with no warning.
14. After a normal part 1 run, the new receipt row has `health_ts` equal to the `ts` of the health record.
15. `HOOK_VERSION` is 1.22.2 in all hook files. `install.sh` VERSION is 0.20.2.

## F88 Decisions list at scale (2026-11-25)

Why: one live list has 290 active entries (104,000 characters). The room is 3 parts of 9,900 characters. Rules get full text (F42.3), but 150 entries are not listed and have no lookup command. A subagent gets 5 of 55 rules. The rules use 75% of the room and grow each day, with no signal. After `/clear` a chat has no list. A database was examined and rejected: the limit is the context window, the file parses in less than 1 ms, and a plain file stays readable and diffable.

**F88.a Lookup.** `python3 recall.py decisions [<pattern> ...] [--kind rule|decision|task] [--closed] [--cwd <dir>]`. 0 to 5 patterns, with the pattern rules of `search` (F44, F84.b); case does not matter. An entry matches when its line matches one pattern or more. With no pattern, each entry matches. `--kind` keeps one kind; an untagged entry counts as `decision`. Default: active entries only. `--closed` adds SUPERSEDED and RESOLVED entries. Line 1: `decisions: <n> of <m> active entries match (<path>)`. Then the full lines in the order of F42.3 (rules, decisions, tasks; newest first), then closed lines when asked. Output goes through `redact()` and the usual output cap; when cut, the last line is `(<k> more; add a pattern or --kind)`. No ledger: `no decisions list for <root>`, exit 0. The command makes no model call and writes no file. The project scope follows F87.a.

**F88.b Pointers.** The index note of F42.3 becomes `Index entries are summaries: before you act on one, read the full entry: python3 <hooks>/recall.py decisions D<n>`. The count line becomes `- (<k> more active entries not listed; search them: python3 <hooks>/recall.py decisions "<words>")`. The subagent line `[more rules: ...]` (F58.a) names `recall.py decisions --kind rule` and the path; it no longer names `recall.py search "rule"`.

**F88.c Subagent rule index.** This amends F58.a. The full-text rules are cut at 4,000 characters as before. When rules are left, the line `INDEX (rules not shown in full above):` follows, then one index line (F42.3 form, 90 characters; 50 when 90 does not fit) for each rule that is left, newest first, then the F88.b pointer line. The total is 9,900 characters at most; if the 50-character lines do not fit, the oldest index lines go and the pointer line gives their count. The health row gets `rules_index` (count of index lines). Lists whose rules fit in 4,000 characters give the same output as hooks 1.22.2, apart from the F88.b pointer text.

**F88.d Room signal.** `--check --verbose` prints `info: decisions list: <r> rules, <c> of <room> characters of full-text room (<p>%); <a> active entries; <u> not listed` for the project of the current folder. `<room>` is the number of rule characters that `plan_ledger` can show in full for this list. `--check` reports the data problem `decisions list: rules use <p>% of the room; retire or merge rules (recall.py decisions --kind rule)` when `<p>` is 90 or more, and `decisions list: <k> rules are index lines only` when a rule has no full text. Neither line gives installer advice (F86.a).

**F88.e After /clear.** The installer registers the 3 commands `postcompact-inject.py --ledger --part N` for the SessionStart matcher `clear`, with the rules of the `startup` entry (idempotent, `--dry-run` writes nothing). `uninstall.sh` removes them. `--check` reports a missing `clear` entry as an install problem. `docs/limitations.md` says: a session that ends with no compaction adds no decision; run `/compact` before you close a session that made decisions.

**F88.f Acceptance.**
1. A ledger with 3 rules, 4 decisions (1 untagged), 2 tasks, 1 SUPERSEDED and 1 RESOLVED entry. `decisions` prints line 1 with `9 of 9` and the 9 active lines in F42.3 order. `decisions --kind decision` prints 4 lines. `decisions --closed` prints 11 entry lines.
2. `decisions D2` prints the full line of D2. `decisions "grafana" "disk"` prints each entry that holds one of the two words, one time each.
3. A ledger line with a planted `ghp_` token: the output holds `[REDACTED:github]` and not the token.
4. No ledger for the folder: stdout `no decisions list for <root>`, exit 0, and no folder is created.
5. With the session of project A (F87.a), `decisions --cwd <B>` exits 2.
6. A ledger with 60 rules of 350 characters: the SubagentStart `additionalContext` is 9,900 characters or less, holds the `INDEX (rules not shown in full above):` line, names each of the 60 rule ids one time, and the health row has `rules` + `rules_index` = 60.
7. A ledger with 2 rules: the SubagentStart output has no `INDEX` line and holds both rule lines in full.
8. A ledger with 400 rules of 350 characters: the output is 9,900 characters or less and ends with a pointer line that gives a count.
9. A ledger over the room: ledger part text holds `recall.py decisions` in the index note and in the count line, and each part is below 10,000 characters.
10. A ledger with 3 short rules: `--check --verbose` prints the F88.d info line with `3 rules`; `--check` prints no decisions list problem.
11. A ledger whose rules use 95% of the room: `--check` prints `rules use 95% of the room`. A ledger whose rules do not fit: `--check` prints `rules are index lines only` with the count.
12. `install.sh` in a temp HOME: `settings.json` has a SessionStart entry with matcher `clear` and the 3 ledger commands; a second install adds none; `uninstall.sh` removes it and keeps other hooks. A settings file with no `clear` entry: `--check` names it as an install problem.
13. `HOOK_VERSION` is 1.23.0 in all hook files. `install.sh` VERSION is 0.21.0.

## F89 End a rule with the user's words (2026-11-25)

Why: F42.2 never resolves a rule, so that the merge model cannot drop a standing rule on its own judgement. But a rule that is simply over (a past date, a one-time event) then stays active for ever, unless a new rule replaces it. On 2026-11-25 the user ended 3 rules in a live list, and the merge kept all 3 (about 1,450 characters of rule room). F89 lets the merge resolve a rule only when the user's own words in the new conversation end it, and the code checks those words.

**F89.a Output form.** The merge model may output `RESOLVE D<n>: <reason> | user: "<quote>"` for an active `[rule]` entry. `<quote>` is 8 to 300 characters, copied from a user message in the NEW CONVERSATION part of the merge input, that ends this rule or names its id as ended. The F42.2 form `RESOLVE D<n>: <reason>` with no `| user:` part is still ignored for a rule.

**F89.b Code check.** The code applies a rule RESOLVE only when all of these hold: the entry is active and tagged `[rule]`; the reason is not empty; the quote, after whitespace is collapsed to single spaces and case is ignored, is a substring of the text of a user message (role user, not tool results) in the new conversation that the merge received. Otherwise the line is ignored, and the health row counts it in `ledger_rule_resolve_rejected`.

**F89.c Resolved line.** An applied rule RESOLVE writes `- D<n> [<date>] RESOLVED [<today>]: <reason> (user: "<quote>") | was: <original text without the id and date prefix>`. This is the F42.2 RESOLVED form, so parsing, injection (never injected), counts (`ledger_resolved`) and `--ledger-repair` do not change. The health row counts it in `ledger_rule_resolved` too.

**F89.d Prompt.** The merge prompt (F40.1, F42.2) changes the rule sentence to: `Never RESOLVE a rule on your own judgement. Only when a user message in the NEW CONVERSATION ends a rule (it is over, done, or no longer applies), output "RESOLVE D<n>: <reason> | user: "<exact words of the user>"".` Tasks keep the F42.2 form.

**F89.e Maintenance stays strict.** `--ledger-maintain` (F42.4) has no conversation, so it never resolves a rule: its prompt keeps "never RESOLVE a rule", and the code rejects any rule RESOLVE in that mode.

**F89.f Acceptance.**
1. Ledger with active rule D2. New conversation has the user message `D2 has ended, the date is past`. A shim merge outputs `RESOLVE D2: date passed | user: "D2 has ended, the date is past"`. D2 becomes `- D2 [<date>] RESOLVED [<today>]: date passed (user: "D2 has ended, the date is past") | was: <old text>`; it is in no injected part; `ledger_resolved` and `ledger_rule_resolved` are 1.
2. The same, but the quote is not in any user message (for example only in an assistant message or a tool result): D2 stays active; `ledger_rule_resolve_rejected` is 1.
3. `RESOLVE D2: done` with no `| user:` part on a rule: D2 stays active (as F42.2 test 126).
4. A quote of 7 characters, or of 301 characters: ignored.
5. A quote that differs only in case and spacing from the user text: applied.
6. `RESOLVE D3: shipped` on an active task still resolves it (F42.2 unchanged).
7. `--ledger-maintain` with a shim that outputs a rule RESOLVE with a `| user:` part: the rule stays active.
8. The merge prompt text holds `Never RESOLVE a rule on your own judgement` and `| user: "` (plain quote, no backslash).
9. `HOOK_VERSION` is 1.23.1 in all hook files. `install.sh` VERSION is 0.21.1.

## F90 Grammars, invariants and one version source (2026-11-25)

Why: a cold review (2026-11-25) found that the tests pin exact text (39% of the code-blind tests compare only against literals, and 1 of 1,715 uses generated input). In a mutation check, 3 of 10 planted faults passed both suites. Real bugs came from format drift between modules. `prove.py` did not read the subagent recall label for a week. A hand-edited decisions line (`- D252 [date] RETIRED [date] (reason): [rule] text`) was read as an active untagged entry by one module, dropped by another, and no check reported it. Four modules parse decisions lines with 9 or more separate patterns. F90 makes each shared format one grammar with one parser, reports lines outside the grammar, and states invariants that tests check on generated input.

**F90.a Grammars.** These are contract formats. Each producer writes only these forms, and each consumer reads them through one shared parser.
- G1 Decisions line. A line of a decisions list is exactly one of:
  - active: `- D<n> [<date>] [<tag>] <text> | why: <why>`, where `<tag>` is `rule`, `decision` or `task`;
  - active untagged (older lists): `- D<n> [<date>] <text> | why: <why>`.
  For every active form (tagged, untagged, no why), `<text>` (after the tag, if any) must not start with `SUPERSEDED` or `RESOLVED`, and must not start with a word of 2 or more capitals followed by ` [`, `:` or ` YYYY-MM-DD` (so `RETIRED [..]`, `DONE:`, `DONE 2026-11-15:` and a broken `SUPERSEDED by D5 (...)` line are malformed, while `README is ...` or `OOLONG runs ...` stay valid). Amended 2026-11-25: real lists held 3 superseded lines and 1 task line in non-standard forms that were injected as active;
  - active with no why (legacy, F44.11(e)): `- D<n> [<date>] [<tag>] <text>` or `- D<n> [<date>] <text>` with no ` | why: ` part, under the same rule for `<text>` as the untagged form. It stays valid: it is injected as an active entry and logged as `nowhy`, as F44.11(e) and its acceptance item 162 state;
  - superseded: `- D<n> [<date>] SUPERSEDED by D<m> [<date>]: <old text> | because: <reason>`;
  - resolved: `- D<n> [<date>] RESOLVED [<date>]: <reason> | was: <old text>`;
  - a header line (starts with `#`), a blank line, or a comment line (starts with `<!--`).
  `<n>` and `<m>` are integers of 1 or more. `<date>` is `YYYY-MM-DD`. Any other line is a **malformed line**.
- G2 Recall hit id. `<sid8>:<line>` for a main transcript, or `<sid8>/<agent8>:<line>` for a subagent transcript (F57.b). Producers print 8 characters for `<sid8>` and `<agent8>`; consumers accept any prefix of `[A-Za-z0-9_-]+` (as `open` always did). `<line>` is an integer of 1 or more. Each module that reads a recall id (recall `open`, the proof check, the recall subagent text, auto-recall) uses one shared parser for G2.
- G3 JSON state rows (health row, receipt row, proof row). The contract is the set of keys and their value types, not the key order. A new key may be added in any position.

**F90.b One parser.** A new module `hooks/lossless_handoff/grammar.py` holds the G1 and G2 parsers. `ledger.py`, `postcompact-inject.py`, `recall.py` and `prove.py` use it, and they keep no own pattern for these formats. A hook that runs without the package (fallback path) may keep a copy only if a smoke check proves that the copy gives the same result as `grammar.py` on the G1 and G2 sample set.

**F90.c Malformed lines are kept and reported.** A malformed decisions line is never injected, never counted as active, and never deleted: the merge writes it back unchanged at its position. `--check` reports the data problem `decisions list: <k> malformed lines (first: line <i>); fix them to a known form (docs/decisions-list.md)` for the project of the current folder, when `<k>` is 1 or more. `--check --verbose` adds the first 3 malformed lines, each cut to 120 characters, after `redact()`. This is a data problem, not an install problem (F86.a).

**F90.d Hand edits.** `docs/decisions-list.md` states: the hooks write the decisions list; do not edit it by hand or by script; to change a rule or decision, say it in the chat and run `/compact`. If a hand edit is needed, use only the G1 forms, then run `--check`. The injected decisions part 1 (F42.3) adds one short sentence: `This list is written by the hooks; do not edit decisions.md yourself.`

**F90.e Invariants.** Tests check these on generated input. Each invariant has an id.
- I1 Recall round trip: for each message in a transcript, `recall.py open <id>` with `--full` gives the message text byte-identical (after `redact()`), including trailing whitespace and unicode. When a stated cap cuts the text, the kept part is a byte-identical prefix and the cut is marked.
- I2 Tool results: a tool result with a list of content blocks keeps the text of every block in recall output, in order.
- I3 Limits: each injected part (handoff parts, ledger parts, SubagentStart, auto-recall) is under its stated limit for any input size.
- I4 Ledger safety: after any merge output (valid, invalid or random lines), each id that was in the list is still in the list, no id changes, and no superseded or resolved entry becomes active again.
- I5 Grammar round trip: each line that a producer writes parses under G1 or G2 to the same fields that the producer used.
- I6 Malformed lines: a malformed line in a list is never injected, is counted by `--check`, and is still in the file after a merge.
- I7 Privacy: each state folder that a hook creates has mode 0700, and each state file mode 0600, on Linux and macOS.
- I8 Project scope: with `CLAUDE_CODE_SESSION_ID` set (F87.a), no recall command prints text from a transcript of another project.
- I9 Prompts: no model prompt that the hooks send holds a backslash before a quote character, or a control character other than newline.
- I10 Redaction: `redact(redact(x)) == redact(x)`, and no planted secret of a F65/F87.b kind is in any output of recall, the handoff, or the injected parts.

**F90.f Transcript shapes.** Tests use a shape matrix, not one fixture. The matrix has at least: main transcript; subagent transcript (`agent-<id>.jsonl`); user content as a string and as a list of blocks; tool results with string content and with a list of 2 or more blocks; thinking blocks; unicode and emoji; a line of 20,000 characters or more; text with trailing whitespace; planted secrets; two projects; a compaction boundary with summary.

**F90.g Negative controls.** Each checker has one known-bad sample that must fail: the proof check (a recall hit id that does not open), `--check` (a malformed decisions line), and the claims lint (a claim with no source). Smoke runs each one and fails if the checker passes the bad sample.

**F90.h One version source.** A file `VERSION` in the repo root holds 2 lines: `product=<x.y.z>` and `hooks=<x.y.z>`. A smoke check fails when `install.sh` VERSION, any `HOOK_VERSION`, the README version line, or the top CHANGELOG entry differ from `VERSION`. Tests read `VERSION` and never write a version number.

**F90.i Text marks.** From F90 on, quoted texts in the spec are of two types. A `contract token` (a marker, an id form, a key name, an exit code, a stated limit) can be pinned. Wording (sentences, help text, notes) is checked only by its required parts. F90.c and F90.d texts are wording, except `malformed lines` and `decisions list:`, which are contract tokens.

**F90.j Acceptance.**
1. A list with one line of each G1 form, plus the lines `- D9 [2026-11-14] RETIRED [2026-11-25] (ended): [rule] x | why: y`, `- D10 [2026-11-14] DONE: x`, `D11 no dash`: the 3 last lines are malformed; `--check` prints `decisions list: 3 malformed lines (first: line <i>)`; no injected part holds D9, D10 or D11; the active count excludes them.
2. After a merge with a shim that outputs `NO CHANGES`, the 3 malformed lines are still in the file at their positions.
3. A list with no malformed line: `--check` prints no `malformed` text.
4. The proof check reads both G2 forms; a planted subagent hit `<sid8>/<agent8>:<line>` opens with the same id.
5. `grep -n "re.compile" hooks/postcompact-inject.py hooks/recall.py hooks/lossless_handoff/prove.py hooks/lossless_handoff/ledger.py` shows no pattern for decisions lines or recall ids outside `grammar.py` (a fallback copy is allowed only under F90.b).
6. Each negative control of F90.g fails as stated.
7. Change the `hooks=` line of `VERSION` only: the F90.h smoke check fails.
8. Part 1 of the injected decisions list holds `do not edit decisions.md yourself`.
9. `VERSION` holds `product=0.22.0` and `hooks=1.24.0`; `HOOK_VERSION` is 1.24.0 in all hook files; `install.sh` VERSION is 0.22.0.
10. Invariants I1-I10 hold on the F90.f shape matrix (code-blind repo).

## F91 Live canary, shape census and mutation gate (2026-11-26)

Why: the test review of 2026-11-25 found 3 gaps.
- From 2026-11-18 to 2026-11-24, `proofs.jsonl` held 12 failures of the lossless check. No alert reached a chat, so a bug stayed live for a week.
- Test fixtures use about 8 record types and 10 keys. Real transcripts use 29 record types and 148 keys. Nothing reports when Claude Code adds a new shape.
- Nothing measures whether the tests catch faults. In a hand check, 3 of 10 planted faults passed both suites.

**F91.a Proof failures in the check line.**
- `--check` reports the data problem `proof: <k> failed checks in the last 7 days (latest: <check> at <ts>); see precompact-handoff.py --prove --days 7` when `proofs.jsonl` has 1 or more rows in the last 7 days with a check value `fail`.
- The same text goes into the `HANDOFF CHECK:` line that the hooks already inject (the line that holds `claims:` and `decisions list:` today).
- The once-only `proof failed: <n> checks; see proof-report.md.` notice (F47.c) stays as it is. When both apply, the line holds both texts. A check line is not a fixed string: tests check its parts (F90.i).
- A `skip` is not a failure.
- This is a data problem, not an install problem (F86.a).
- With `--verbose`, `--check` adds up to 3 latest failures, each with the check name, the time and the first 100 characters of the detail, after `redact()`.

**F91.b Structure-only sample of a failure.**
- When the prove run writes a `fail` row, it also writes `<state>/samples/<ts>-<check>.json`, mode 0600.
- The sample holds only structure from the transcript lines that the failed check used (at most 20 lines):
  - the record `type`;
  - the sorted top-level keys;
  - for `message.content`: `string`, or the list of block types;
  - the text lengths, as numbers;
  - the check name and the reason code.
- A sample holds no text, no ids, no paths and no values.
- Keep at most 50 samples; delete the oldest first.
- `--check --verbose` prints the count of samples.

**F91.c Shape census.**
- Command: `python3 precompact-handoff.py --shape-census [--days 30]`. It scans the transcripts of the last `--days` days, main and subagent, and counts these:
  - record types;
  - top-level keys;
  - `message.content` block types;
  - tool-result content forms (string, list).
- It writes `<state>/shapes.json` with the counts and the time.
- The first run writes the baseline `<state>/shapes-baseline.json`.
- Each next run prints the shapes that are new since the PREVIOUS run (the `shapes.json` it replaces; on the first compare, the baseline), as `new record type: <t>` or `new key: <k>`, with names only, never values. So a second run with no change prints no `new` line. (Amended 2026-11-26.)
- `--check --verbose` prints `info: transcript shapes: <n> new since <baseline date>` when `shapes.json` exists. Here `<n>` counts the shapes in `shapes.json` that are not in the baseline.
- The nightly job (when installed with `--nightly`) runs the census once each night after the prove run.
- The command makes no model call and reads no text content into its output.

**F91.d Mutation gate.**
- `tools/mutation/` holds about 20 seeded faults, each a small unified diff against `hooks/`, plus `tools/mutation/run.sh`.
- For each fault, `run.sh`:
  1. copies the repo to a temp folder;
  2. applies the diff;
  3. runs `tests/smoke.sh`;
  4. if the env var `LH_TESTS_DIR` is set, runs the code-blind files that the fault's header line names;
  5. writes one line `<fault id> <feature> <fault type> caught|survived`.
- At the end it prints `mutation score: <caught>/<total>`.
- The faults must include the 10 types of the 2026-11-25 hand check:
  - the proof check drops a recall id form;
  - `open` strips trailing whitespace;
  - a tool result keeps only its first block;
  - a part limit is raised;
  - recall leaves its project;
  - a secret shape is not masked;
  - a rule is closed with no checked quote;
  - the folder fallback is off;
  - the auto-recall cap is doubled;
  - files are written with open modes.
- They must also include 10 more faults across the grammar, the ledger merge, redaction, the handoff parts and the installer.
- Each diff must apply to the current main.
- The gate is a manual or weekly command. CI does not run it.
- `run.sh --list` prints the ids, features and types only.

**F91.e Version.** VERSION `product=0.23.0`, `hooks=1.25.0`.

**F91.f Acceptance.**
1. A `proofs.jsonl` with 2 fail rows in the last 7 days and 1 fail row 9 days old: `--check` prints `proof: 2 failed checks in the last 7 days`, and the injected `HANDOFF CHECK:` line holds `proof: 2 failed`.
2. Only `pass` and `skip` rows: no `proof:` problem text.
3. A prove run that fails on a fixture writes one sample file with mode 0600. The sample holds the record types and the keys, and it holds no string from the fixture text (test this with a unique token in the fixture).
4. 55 failures give 50 sample files.
5. The census over a fixture with a record type `x-new` that is not in the baseline prints `new record type: x-new`. A second run with no change prints no `new` line.
6. The census output and `shapes.json` hold no fixture text token.
7. `tools/mutation/run.sh --list` prints 20 or more faults, and each of the 10 named types is present. Each diff applies with `git apply --check` on main.
8. `run.sh` on a fault that smoke catches prints `caught` for it.
9. `HOOK_VERSION` and `install.sh` match `VERSION`.

## F92 Cut by item, one recall line, and a missing decisions list (2026-11-29)

Why: a measurement of 2026-11-29 on the live data found 2 problems.
- In the 7 days to 2026-11-29, 56 of 63 main handoffs (88.9%) were cut at the 14,000-character cap. The docs say 27%. The cut deletes whole fact sections: `Files touched` in 74 of 74 cut handoffs. After the cut, a median of 1,237 characters of the cap stays unused. The file does not say what was cut. No item was lost for good (each is in the transcript), but 83% of 2,277 dropped items were in no injected text.
- The fixed parts grew by about 2,000 characters after the cap was set. The `- recall:` line (827 characters) is in the handoff header, and `--ledger --part 1` prints the same line at the same session start.
- `hooks-error.jsonl` got 121 `FileNotFoundError` rows from 2026-11-25 to 2026-11-29. Each row comes from `--check` in a folder that has no decisions list.

The cap stays 14,000 (F39.6). The order in which sections are cut stays as F37.2 and F38.5. F92 changes what is cut inside a section, and it removes a double text.

In F92, `<stem>` is the file name of a handoff without `-latest.md` (the session id for a main session; the F46 name for a subagent). `<state>` is the state folder.

**F92.a Short recall line in the stored handoff.**
- A handoff of a main session (full, quick F45.a and recovered F45.b) holds this line in its header, in the place of the long recall line (F44.6, F83.c, F84.d), under the same condition as before (F44.11(a)):
  `- recall: earlier chats in this project are searchable word for word: python3 ~/.claude/hooks/recall.py search "<words or regex>". The full recall rule is injected one time at each session start, with the project decisions.`
- This is the "short recall line". F72 applies to its path.
- A handoff of a subagent keeps the long line.

**F92.b One long recall line for each session start.**
- Condition C: `recall.py` is found (F44.11(a)), AND the decisions list of the project of `cwd` has 1 or more active entries OR the recall rules are on (F68, F81). Under C, `--ledger --part 1` prints the long recall line. This is not a change.
- The handoff output (`--part 1`, `--part 2`, `--part 3`) of a stored handoff that holds the short recall line:
  - under C: the output holds the short recall line as stored. It holds no long recall line, no rule line (F68), no recall subagent sentence (F55.c) and no MCP sentence (F69);
  - not under C: the hook puts the long recall line with its usual additions in the place of the short line.
- The node line (F54.d) keeps its place: directly after the recall line (short or long), and after the rule line when the rule line is there.
- A stored handoff that holds the long recall line (written by hooks before 1.26.0) gives the same output as hooks 1.25.0.

**F92.c `Files touched` grouped by folder.**
- The heading stays `## Files touched (last 30)`. The section still covers the last 30 different files.
- Each path is shortened first: a path under `cwd` becomes relative to `cwd`; else a path under the home folder starts with `~/`; else the path stays as it is.
- The section has one line for each folder: `- <folder>/: <name>, <name>, ...`. `<folder>` is the shortened path without the file name. `<name>` is the file name. A file directly in `cwd` has the folder `.`, so its line starts with `- ./: `.
- The names in a line are in touch order, oldest first. The lines are ordered by the newest file of each folder, so the last name of the last line is the file that was touched last.

**F92.d Cut by item.** This replaces "whole sections, never cut mid-section" in F37.2.
- Over the cap, the hook goes through the sections in the F37.2 order. In each section it removes one item at a time until the file fits. When the last item of a section goes, the heading goes too. Then the next section starts.
- Items and their order:
  - `Files touched`: one file name, the oldest first. A folder line with no name left is removed.
  - `Last Bash commands`: one command line, the oldest first.
  - `Git`: the whole section is one item.
  - `Task state`: one task line. Lines with status `completed` go first, then the other lines, each group from the top.
  - `Last assistant message`: the whole section is one item.
  - `Background agents` and `Open tasks`: one line, from the top.
- Then the summary is shortened as in F38.5. This is not a change.
- Then `Last user messages`: one message, the oldest first. The newest message goes last.
- A fail-safe replacement line (F36.C) is never removed. This is not a change.
- The quick handoff and the recovered handoff (cap 9,300, F45.b) use the same rules.

**F92.e Cut note and facts file.**
- When F92.d removed 1 or more items, the handoff holds this line directly before the `Full transcript:` line:
  `Cut to fit the size limit: <section> <d> of <n>[, <section> <d> of <n> ...]. All facts: <state>/<stem>-facts.md`
  `<section>` is the heading text without `## ` and without a text in brackets (`Files touched`, `Last Bash commands`, `Git`, `Task state`, `Last assistant message`, `Background agents`, `Open tasks`, `Last user messages`). `<d>` is the number of removed items and `<n>` the number of items before the cut. Sections are in the F37.2 order. A section with no removed item is not named.
- The note counts in the cap.
- In the same run the hook writes `<state>/<stem>-facts.md`, mode 0600. It holds the line `# Facts (uncut) for session <sid>, <time>` and then every fact section in full, in the F35.D order and the F92.c form, after redaction (F65). It is cut at a line end to 30,000 characters at most.
- When nothing was removed, the handoff holds no cut note, and the hook deletes an old `<stem>-facts.md` of the same `<stem>`.
- The facts file is never injected. The retention of F52.d applies to it.

**F92.f Health.**
- The health row gets 2 fields: `dropped_sections` (list of F36.B section names whose heading was removed by F92.d, in the F37.2 order) and `dropped_items` (the sum of all `<d>`).
- `truncated` is true when `dropped_items` is above 0 or when the summary was shortened by the file cap. Else it is false.

**F92.g A missing decisions list is an empty list.**
- When `projects/<key>/decisions.md` does not exist, or its folder does not exist, every reader in the hooks takes the list as empty. No reader writes a row to `hooks-error.jsonl` for this.
- This covers `--check` and `--check --verbose` (the `decisions list:` texts of F88.d and F90.c are not printed), `--ledger --part 1|2|3`, `--subagent-start`, the rules block (F70) and `recall.py decisions`.
- No reader creates the `projects/<key>` folder or the file.
- An error other than "does not exist" (for example no read permission) is logged as before.

**F92.h Docs.**
- `README.md` and `docs/limitations.md` no longer hold the text `27%` in the item "Handoffs can be cut". The item says: the cap is 14,000 characters; the hook cuts single fact items, oldest first, in a fixed order; the user's words go last; a cut handoff names what was cut and points to the facts file; with hooks 1.25.0 the rate was 56 of 63 main handoffs (88.9%, 2026-11-22 to 2026-11-29) and the mean from 2026-10-16 to 2026-11-25 was 27%; the current rate is on the newest page in `docs/proof/live/`.
- `docs/hooks-in-detail.md` describes F92.a to F92.e in short.
- The README version line names 0.24.0 and hooks 1.26.0.

**F92.i Version.** VERSION `product=0.24.0`, `hooks=1.26.0`.

**F92.j Acceptance (ACs 302-327; temp `HOME`; `HANDOFF_SUMMARY=0` and `HANDOFF_LEDGER=0` unless stated; a `recall.py` file exists in the hooks folder unless stated).**

Recall line:
- 302. A PreCompact run for a main session writes a `latest.md` whose header holds exactly one line that starts with `- recall:`. The line is the F92.a text, and the file does not hold the text `Do not use cd`.
- 303. With no `recall.py` in the hooks folder and none next to the hook, `latest.md` holds no line that starts with `- recall:`.
- 304. A PreCompact run with `agent_id` in the input (a subagent) writes a handoff that holds the long recall line (it holds `Do not use cd`).
- 305. Setup: the handoff of AC 302, a decisions list with 1 active rule, the recall rules on. The `SessionStart` `compact` output of `--part 1` holds the F92.a line and does not hold `Do not use cd`, the rule line or the recall subagent sentence. The output of `--ledger --part 1` holds `Do not use cd` exactly 1 time.
- 306. Setup: the handoff of AC 302, no decisions list, the recall rules off. The output of `--part 1` holds `Do not use cd` exactly 1 time and does not hold `The full recall rule is injected one time`. `--ledger --part 1` prints nothing.
- 307. Setup of AC 305 plus a summary node for this compaction (F54.d). In the `--part 1` output, the node line is the line directly after the F92.a line.
- 308. A stored `latest.md` that holds the long recall line (a fixture written by hooks 1.25.0), in the setup of AC 305: the `--part 1` output is byte-equal to the output of hooks 1.25.0.

Files touched:
- 309. `cwd` is `/r/proj`, `HOME` is `/h`. The transcript has Edit calls for `/r/proj/src/a.py`, `/h/notes/n.md`, `/tmp/x/t.txt`, `/r/proj/src/b.py`, `/r/proj/top.md`, in this order. The section is exactly these 4 lines after the heading: `- ~/notes/: n.md`, `- /tmp/x/: t.txt`, `- src/: a.py, b.py`, `- ./: top.md`.
- 310. With 35 different edited files, the section names the last 30 files and not the first 5.
- 311. A file edited 2 times is named 1 time, at the place of its last edit.

Cut by item:
- 312. A fixture that is 300 characters over the cap with all sections present, where `Files touched` names 30 files of 40 characters each: the file is 14,000 characters or less; the heading `## Files touched (last 30)` is present; the file that was edited last is named; the file that was edited first is not named; `## Last Bash commands`, `## Git` and `## Task state` are present with all their items.
- 313. A fixture where all files and 2 of 5 commands must go: no `## Files touched` heading; `## Last Bash commands` holds the 3 newest commands; `## Git` is present.
- 314. A fixture with 6 `completed` tasks and 3 `in_progress` tasks, sized so that `Files touched`, `Last Bash commands`, `Git` and 4 task lines must go: `## Task state` holds the 3 `in_progress` lines and 2 `completed` lines, and the 2 are the last 2 of the 6.
- 315. A fixture where every fact item except the user messages must go, and 2 of 8 user messages: `## Last user messages (oldest first)` holds the 6 newest messages; the summary is shortened as in AC 90; the file is 14,000 characters or less.
- 316. A fixture that is under the cap: the file is byte-equal to the file of hooks 1.25.0, except for the recall line (F92.a) and the `Files touched` section (F92.c).
- 317. With `HANDOFF_TEST_FAULT=files` and a fixture over the cap: the replacement line `(section files unavailable: RuntimeError)` is in the file (AC of F36.C still holds).
- 318. A recovered handoff (F45.b) from a fixture that is over 9,300 characters: the file is 9,300 characters or less and follows AC 312 (items go, the heading stays while 1 item is left).

Cut note and facts file:
- 319. In AC 312, with `<d>` files removed: the line directly before the `Full transcript:` line is `Cut to fit the size limit: Files touched <d> of 30. All facts: <state>/<stem>-facts.md`, and `<d>` equals 30 minus the number of file names in the section.
- 320. In AC 313 the note is `Cut to fit the size limit: Files touched 30 of 30, Last Bash commands 2 of 5. All facts: ...`.
- 321. After AC 312, `<state>/<stem>-facts.md` exists with mode 0600. Its first line starts with `# Facts (uncut) for session `. It names all 30 files. It holds no text that F65 masks (test this with a fake key in a Bash command of the fixture).
- 322. After AC 312, a second PreCompact run for the same session with a fixture under the cap: `latest.md` holds no line that starts with `Cut to fit`, and `<state>/<stem>-facts.md` does not exist.
- 323. No `SessionStart` output (`--part 1|2|3`, `--ledger --part 1|2|3`) holds the first line of the facts file.

Health:
- 324. The health row of AC 313 has `truncated` true, `dropped_sections` `["files"]` and `dropped_items` 32. The health row of AC 312 has `dropped_sections` `[]` and `dropped_items` equal to `<d>` of AC 319. The health row of AC 316 has `truncated` false, `dropped_sections` `[]` and `dropped_items` 0.

Missing decisions list:
- 325. In a folder that has no `projects/<key>` folder in the state folder, `postcompact-inject.py --check` and `--check --verbose` exit 0, print no text that holds `decisions list:`, and `hooks-error.jsonl` does not exist or has the same number of lines as before the run. After the run there is no `projects/<key>` folder.
- 326. The same holds when the `projects/<key>` folder exists and holds no `decisions.md`. `--ledger --part 1`, `--subagent-start` and `recall.py decisions foo` in this state also add no line to `hooks-error.jsonl`; `recall.py decisions foo` prints `no decisions list for <root>`.
- 327. When `decisions.md` exists and cannot be read (mode 000; skip this AC when the test runs as root), `--check` exits 0 and `hooks-error.jsonl` gets 1 new line.

Docs and version (checked by `tests/smoke.sh`, not numbered here): `README.md` and `docs/limitations.md` hold `56 of 63` and no `27% of handoffs`; `HOOK_VERSION` and `install.sh` match `VERSION`.

Amended ACs: AC 73 and AC 90 hold with "all items of a section removed" in the place of "section dropped", and their fixtures must count the cut note. AC 103 is not changed.
- Existing ACs that expect the long recall line in a stored main-session handoff (F44.6, F83.c, F84.d and the ACs built on them) now expect the short line of F92.a in the stored file; the output follows F92.b.
- The health-row key set of F36 and F37 gains `dropped_sections` and `dropped_items` (F92.f).

**F92.b amendment (2026-11-29).** Condition C also needs both:
1. the environment variable `HANDOFF_LEDGER` is not `0`;
2. a `SessionStart` hook command that holds `--ledger` is registered in `~/.claude/settings.json`.

If that settings file does not exist, or cannot be read or parsed, C is false. When C is false, the handoff output holds the long recall line in the place of the short line, with its usual additions (F92.b, second case). So the long line is never lost. It can appear 2 times, as with hooks 1.25.0.

ACs (add to F92.j):
- 328. The setup of AC 305 (in AC 305 to 307 the temp `HOME` has a `~/.claude/settings.json` with a `SessionStart` command that holds `--ledger`), plus `HANDOFF_LEDGER=0`: the `--part 1` output holds `Do not use cd` exactly 1 time and does not hold `The full recall rule is injected one time`.
- 329. The setup of AC 305, but `~/.claude/settings.json` has no `SessionStart` command that holds `--ledger`: the same result as AC 328. The same holds when `~/.claude/settings.json` is not valid JSON, and when it does not exist.

Amended: the setup of ACs 305, 307 and 308 includes that settings file (with `--ledger` registered). Tests of earlier ACs that compare the injected handoff text with the stored file (for example AC 29 and AC 65) and that have no `--ledger` registered see the long recall line in the injected text in the place of the short stored line.

## F93 Scratch sessions stay out of the live state, and the summary keeps "Exact next step" (2026-11-29)

Why: a measurement of 2026-11-29 on the live data found 2 problems.
- The benchmark, the canary, probes and end-to-end tests start `claude` with the live `HOME`. Their transcripts land in `~/.claude/projects/`. The nightly `recall.py index --all`, the SessionEnd hook and the nightly `--reconcile --prove` then made state for them in the live state folder: 252 of 276 folders in `projects/` and 328 of 372 indexes in `recall/`. No real project matched (19 real project keys checked).
- The fresh summary (F38) has its own cap of 4,000 chars (F39.6). It cuts the tail. `## Exact next step` is the last heading. In the last 64 summaries, 14 were cut and 5 had lost `## Exact next step`; 11 of 18 cut summaries in the last 7 days kept only a part of it. The agent notes held the section in 64 of 64.

The caps stay: file 14,000 (F39.6), summary 4,000. F93 changes which text is cut in the summary, and which sessions get state.

**F93.a Scratch session.**
- Roots: the scratch roots are the colon-separated paths in env `HANDOFF_SCRATCH_ROOTS` when it is set and not empty. Else they are `/tmp`, `/private/tmp`, `/var/folders`, `/private/var/folders`, the env `TMPDIR` and the Python temp folder. Paths are compared after `realpath`. A path is "under" a root when it equals the root or starts with the root and `/`. A path need not exist.
- A cwd is a scratch cwd when it is under a scratch root (rule R1) OR the last part of its path (the folder name) matches `^(lhbench|lhoo)-[0-9]{8}T[0-9]{6}-` or `^handoff-canary-` (rule R2).
- A state folder is isolated when it is under a scratch root. The state folder is env `HANDOFF_STATE_DIR` when set, else `$HOME/.local/state/claude-handoffs`.
- A session is skipped when its cwd is a scratch cwd AND the state folder is not isolated AND env `HANDOFF_INDEX_SCRATCH` is not exactly `1`. The rule is tested on the cwd and on the project root of the cwd (F39.1). One of the 2 is enough.
- Why the isolated exception: the benchmark and the canary write to their own temp state folder, and all tests use a temp `HOME`. Those runs behave as before.

**F93.b No state for a skipped session.** For a skipped session no code writes to the state folder. In detail, no folder and no file is created in `projects/` or `recall/`, and no background process starts. Each caller prints or does as follows:
1. `recall.py index --cwd <cwd>`: exit 0; prints exactly one line `index skipped: scratch session (<cwd>)`; creates nothing (no folder `recall/`, no lock file, no `.sqlite`).
2. `recall.py session-end` (the SessionEnd hook): prints nothing, exits 0, starts no `index` process, creates nothing.
3. `recall.py index --all`: `discover_projects` leaves out every project whose root or cwd is skipped. The count line `indexed <k> of <n> projects` counts only the others.
4. `recall.py map`, `nodes --backfill`, `describe`, and the node tags on `search` hits: no `projects/<key>` folder is created. They exit 0. A search still finds words in the transcripts of a skipped session.
5. The nightly nodes check (F54.e, `--reconcile --prove`): transcripts of a skipped session are not synced and not counted. The printed line `nodes: <b> boundaries, <n> leaves, <bad> bad` counts the others only.
6. `postcompact-inject.py` at a compact SessionStart: `sync_nodes` does nothing for a skipped session. The output holds no `- summary node:` line. The rest of the output is as before.
- All 6 use one function (`is_scratch`), so that the rule is the same everywhere.
- Opt-in: with `HANDOFF_INDEX_SCRATCH=1` every caller works as in hooks 1.26.0.

**F93.c Check command.** `recall.py scratch-check <cwd>` prints exactly 3 lines and exits 0:
`scratch: yes` or `scratch: no`   (R1 or R2 only; it ignores the state folder and the opt-in)
`isolated: yes` or `isolated: no` (F93.a)
`skipped: yes` or `skipped: no`   (the F93.a verdict)
It does not create any file or folder.

**F93.d Clean-up command.** `recall.py clean-scratch [--dry-run] [--to DIR]`.
- It looks at every folder in `<state>/projects/` and every index `<state>/recall/<key>.sqlite` (with its `.lock`, `.sqlite-wal`, `.sqlite-shm` files of the same key).
- Evidence for a `projects/<key>` folder: the keys of `nodes.state.json` (transcript paths). Evidence for a `recall/<key>.sqlite`: the column `path` of its table `files`. For each transcript, the cwd is the first `cwd` field in the transcript file. When the file is gone, the Claude Code folder name in the path counts as a scratch cwd only when it starts with `-private-tmp-`, `-private-var-folders-`, `-tmp-` or `-var-folders-`, and only when `HANDOFF_SCRATCH_ROOTS` is not set.
- An item is moved only when it has 1 or more evidence cwds AND every evidence cwd is scratch (R1 or R2, F93.a roots; the opt-in env is ignored). For a `projects/<key>` folder, it must also hold no file other than `nodes.jsonl`, `nodes.lock`, `nodes.state.json` and `nodes.state.json.<n>.tmp`, and its `nodes.lock` must not be held by another process.
- Kept items and the reason: `real project` (no evidence cwd is scratch), `mixed cwds`, `no cwd evidence`, `holds files other than nodes.*`, `busy`.
- If the state folder is isolated (F93.a), it prints `clean-scratch: state folder is under a scratch root; nothing done` and exits 0 with no change.
- Target: `--to DIR`, else `$HOME/.Trash/lh-scratch-<YYYYMMDD>` (the UTC date of the run). Items go to `<target>/projects/<name>` and `<target>/recall/<file>`. A move is a rename, or a copy then a remove of the original only after the copy is byte-equal. An existing path in the target is never replaced: the new item gets the suffix `.1`, `.2`, and so on. The command never deletes a file. It never touches a kept item.
- `--dry-run`: prints the same lines with `would move`, changes nothing, and does not create the target.
- Output, one line per item, then one final line:
  `move projects/<name>` or `would move projects/<name>`; `move recall/<key>` or `would move recall/<key>`;
  `kept projects/<name>: <reason>`; `kept recall/<key>: <reason>`;
  `clean-scratch: <a> project folders and <b> recall indexes moved to <target>; <c> kept` (dry-run: `would move to`).
  Order: `projects/` items in name order, then `recall/` items in key order.
- If the target cannot be created, or a move fails: it stops, prints `clean-scratch: cannot move <path>: <error>` and exits 1. Items already moved stay moved (no item is half moved).
- Nothing runs this command by itself. `install.sh` prints, at its end, 1 line `scratch folders in the state: <a> project folders, <b> recall indexes. Run: python3 ~/.claude/hooks/recall.py clean-scratch --dry-run` when the dry run finds 1 or more items; it never moves.

**F93.e Summary fit.** This replaces the tail cut `trunc(text, 4000)` of F39.6, and the tail cut in F38.5 (shorten the summary text), when the text has a heading `## Exact next step`.
- Order of work in F38.4 stays: redact (F65) first, then fit.
- `fit(text, limit)`:
  1. The text is stripped. If its length is `limit` or less, it stays as it is.
  2. Else, split it into sections. A section starts at a line that starts with `## ` and ends before the next such line. Text before the first such line is one more section with no heading. Each section is stripped. The sections are joined later with one blank line (`\n\n`).
  3. If no section has the heading line `## Exact next step` (exactly, after strip), or `limit` is below 1,200: the old rule. The result is the first `limit - 3` chars of the stripped text, plus `...`.
  4. K is the section `## Exact next step`. If K is longer than 1,000 chars, K becomes its first 997 chars plus `...`.
  5. B = `limit` minus the length of K minus 2 for each blank-line join (number of sections minus 1, times 2).
  6. The other sections keep their order. L is the largest integer, 60 or more, for which the sum of `min(length of section, L)` over the other sections is B or less. A section longer than L becomes its first `L - 3` chars (then stripped at the end) plus `...`, so its length is L or less. A section of L chars or less stays whole.
  7. Result: all sections in the original order, K in its place, joined with `\n\n`. Its length is `limit` or less.
- Use 1: `summary_handoff` calls `fit(redacted_text, 4000)`. The cut that already ends in `...` is the result of `fit`.
- Use 2: in the F38.5 shortening, when `room` (F38.5) is 200 or more, the summary text becomes `fit(text, room)`. When `room` is below 200 the summary is removed, as before.
- The prompt, the 3,500-char request, the model, the argv and the F38.4 heading are not changed.
- The health row keeps its keys. `truncated` (F92.f) is true when the file cap shortened the summary, as before; it is not set by the own cap.

**F93.f Docs.**
- `README.md`: a short item "Scratch sessions" (what is skipped, `HANDOFF_SCRATCH_ROOTS`, `HANDOFF_INDEX_SCRATCH`, `scratch-check`, `clean-scratch --dry-run`); the item on the summary names the Exact next step rule; the version line names 0.25.0 and hooks 1.27.0.
- `docs/hooks-in-detail.md`: F93.a to F93.e in short.
- `docs/limitations.md`: the summary cap item says that `## Exact next step` is kept whole up to 1,000 chars and the other sections are shortened first.
- `CHANGELOG.md`: an entry for 0.25.0.

**F93.g Version.** VERSION `product=0.25.0`, `hooks=1.27.0`. Every `HOOK_VERSION` constant and `install.sh` match.

**F93.h Acceptance (ACs 330-358).**

Setup for A (temp `HOME` = `$H`; `$T` = a temp folder that holds `$H`; state folder `$H/.local/state/claude-handoffs` = `<state>`; `HANDOFF_SUMMARY=0`, `HANDOFF_LEDGER=0`; `RECALL_EMBED_URL=http://127.0.0.1:9` so that no embedding backend is reached; `HANDOFF_SCRATCH_ROOTS=$T/scr`). Transcripts are JSONL files at `$H/.claude/projects/<encoded cwd>/<sid>.jsonl`. Each has a few user and assistant entries with a `cwd` field (F35 shapes). Cwd folders are plain folders (no git) unless a test says so, so the root is the cwd. `<key>` is the key of the cwd (F93 findings: folder name cut to 40 chars with every char outside `A-Za-z0-9._-` changed to `_`, then `-`, then 8 hex chars of the sha1 of the cwd path). `S1` = `$T/scr/p1` (scratch by R1). `R1` = `$H/proj` (a real project: under `$H`, outside `$T/scr`). Each cwd has one transcript. "No state" means: no entry in `<state>/projects/` and none in `<state>/recall/` whose name starts with `<key>`.

Skip:
- 330. `recall.py index --cwd S1` exits 0, prints exactly `index skipped: scratch session (<S1 path>)`, and leaves no state for S1.
- 331. `printf '{"cwd":"<S1>"}' | recall.py session-end` exits 0, prints nothing. After 3 seconds there is no state for S1 and `<state>/recall/index.log` does not exist or has the same size as before.
- 332. The same as AC 330 with `HANDOFF_INDEX_SCRATCH=1`: `<state>/recall/<key>.sqlite` exists.
- 333. R1 (real project, same env as AC 330): `recall.py index --cwd R1` creates `<state>/recall/<key>.sqlite`, and `recall.py search --cwd R1 <a word that is in its transcript>` finds the word. In the transcript of R1, put 1 `compact_boundary` entry (F54 shape): `recall.py map --cwd R1` creates `<state>/projects/<key>/nodes.jsonl` with 1 leaf.
- 334. R2 by name. Cwds `$H/work/lhbench-20261118T203008-full-s1000-A` and `$H/work/handoff-canary-e2e1-00F2` are under `$H` (outside `$T/scr`): `index --cwd` for each prints the `index skipped` line and leaves no state. The cwds `$H/work/lhbench-notes`, `$H/work/proj` and `$H/work/canary-notes` are NOT skipped: `index --cwd` for each creates `recall/<key>.sqlite`.
- 335. `recall.py index --all`. Two cwds are git repos made with `git init` that exist: `S1g` = `$T/scr/g1` and `R1g` = `$H/projg`. Each has one transcript. The output has a line for `R1g`, none for `S1g`, and ends with `indexed 1 of 1 projects`. `<state>/recall/` holds a `.sqlite` for `R1g` and nothing for `S1g`.
- 336. In `S1` with a transcript that has 1 `compact_boundary`: `recall.py map --cwd S1`, `recall.py nodes --backfill --cwd S1` and `recall.py search --cwd S1 <word>` each exit 0 and leave no `<state>/projects/<key>` folder. The search finds the word.
- 337. The nightly nodes check. Transcripts: one for `S1` and one for `R1`, each with 1 `compact_boundary` whose timestamp is inside the window. Run `precompact-handoff.py --reconcile --prove --days 30` with a stub state (as the F54.e ACs do). `<state>/projects/<key of R1>/nodes.jsonl` has 1 leaf. There is no `<state>/projects/<key of S1>`. The printed line is `nodes: 1 boundaries, 1 leaves, 0 bad`.
- 338. `postcompact-inject.py` with a SessionStart event (`source` `compact`), `cwd` `S1`, and `transcript_path` of the S1 transcript (it has 1 boundary): the output holds no `- summary node:` line and there is no `<state>/projects/<key>` folder. The same event for `R1` holds a `- summary node:` line and creates `<state>/projects/<key of R1>/nodes.jsonl`.

Isolated runs and the check command:
- 339. `HANDOFF_STATE_DIR=$T/scr/state` (under a scratch root), cwd `S1`: `recall.py index --cwd S1` creates `$T/scr/state/recall/<key>.sqlite` (an isolated run is not skipped). The same holds for a cwd named `$T/scr/lhbench-20261118T203008-full-s1-A`.
- 340. With `HANDOFF_SCRATCH_ROOTS` not set, `HOME` = `$H` under the temp folder: `recall.py index --cwd <a plain folder under $T>` creates `<state>/recall/<key>.sqlite` (the state is in a temp folder, so it is isolated). This keeps all earlier recall ACs valid.
- 341. `recall.py scratch-check` prints exactly 3 lines in the F93.c form. With `HANDOFF_SCRATCH_ROOTS=$T/scr`, `HOME=$H`: for `$T/scr/p1`: `scratch: yes`, `isolated: no`, `skipped: yes`. For `$H/proj`: `scratch: no`, `isolated: no`, `skipped: no`. For `$H/work/lhoo-20261118T160603-18000232-A`: `scratch: yes`, `isolated: no`, `skipped: yes`. With `HANDOFF_STATE_DIR=$T/scr/state`: for `$T/scr/p1`: `scratch: yes`, `isolated: yes`, `skipped: no`. With `HANDOFF_INDEX_SCRATCH=1`: for `$T/scr/p1`: `scratch: yes`, `skipped: no`. No file or folder is created by any of these runs.
- 342. Default roots (`HANDOFF_SCRATCH_ROOTS` not set): `scratch-check` prints `scratch: yes` for each of `/tmp/x`, `/private/tmp/claude-501/a/b`, `/var/folders/zz/T/foo`, `/private/var/folders/zz/T/foo` (the paths need not exist), and `scratch: no` for `/Users/someone/CodeBase/proj` and `/opt/tmp-like/proj`. Also: `scratch: yes` for a folder under the `TMPDIR` set for the run. The first 3 lines are in the F93.c form.

Clean-up. Fixture state (with `HANDOFF_SCRATCH_ROOTS=$T/scr`, state not isolated): in `<state>/projects/`:
- `s-a`, `s-b`, `s-c`: scratch. Each holds `nodes.jsonl`, `nodes.lock`, `nodes.state.json`; the state keys point to transcripts whose cwd is under `$T/scr` (2 of them), or named `lhbench-20261118T203008-full-s1-A` under `$H/work` (1 of them).
- `real-a`: the same files; the transcript cwd is `$H/proj`.
- `s-d`: scratch cwd, but it also holds `decisions.md`.
- `s-e`: scratch cwd in one transcript and `$H/proj` in another (mixed).
- `s-f`: holds only `nodes.jsonl`, no `nodes.state.json`.
In `<state>/recall/`: `i-a.sqlite` + `i-a.lock` and `i-b.sqlite` + `i-b.lock` (tables as `open_db` makes them; the `files.path` rows point to scratch transcripts), `i-real.sqlite` + `i-real.lock` (rows point to the `$H/proj` transcript). Every transcript file exists.
- 343. `clean-scratch --dry-run`: exits 0. It prints `would move projects/s-a`, `would move projects/s-b`, `would move projects/s-c`, `would move recall/i-a`, `would move recall/i-b`, `kept projects/real-a: real project`, `kept projects/s-d: holds files other than nodes.*`, `kept projects/s-e: mixed cwds`, `kept projects/s-f: no cwd evidence`, `kept recall/i-real: real project`, and the last line `clean-scratch: 3 project folders and 2 recall indexes would move to <HOME>/.Trash/lh-scratch-<8 digits>; 5 kept`. The file tree under `$H` is unchanged (same paths, sizes and bytes). `$H/.Trash` does not exist.
- 344. `clean-scratch` (no flags) after the setup of AC 343: exit 0. The 3 project folders and the 2 index pairs are not in `<state>`. They are under `$H/.Trash/lh-scratch-<8 digits>/projects/<name>/` and `.../recall/i-a.sqlite`, `.../recall/i-a.lock`. Their bytes are equal to the bytes before. All kept items are in place with the same bytes. The number of files under `$H` is the same as before (nothing is deleted).
- 345. A second `clean-scratch` run: exit 0, no `move` line, the last line says `0 project folders and 0 recall indexes moved`, and no new folder is made under `$H/.Trash`.
- 346. Name collision: put a new scratch folder `projects/s-a` in `<state>` after AC 344 and run `clean-scratch` again: it goes to `<target>/projects/s-a.1`. The first `s-a` in the target is not changed.
- 347. `clean-scratch --to $T/out`: the items go to `$T/out/projects/...` and `$T/out/recall/...`. `--to` with a path that is an existing file: exit 1, the line `clean-scratch: cannot move ...` or `cannot create`, and `<state>` is not changed.
- 348. A scratch folder whose `nodes.lock` is held by `flock` in another process: the line `kept projects/<name>: busy`, the folder is not moved.
- 349. With `HANDOFF_STATE_DIR=$T/scr/state` (isolated) the command prints `clean-scratch: state folder is under a scratch root; nothing done`, exits 0, and changes nothing. `HANDOFF_INDEX_SCRATCH=1` does not change AC 344 (the folders still move).

Summary fit (temp `HOME`; a `claude` shim as in the F38 ACs that prints the text of the test; summary enabled; `HANDOFF_LEDGER=0`). A section in a fixture is a heading line `## <name>`, a newline, and filler with no spaces. The length of a section is the length of the whole text from `##` to its last char. The sections are joined with a blank line. The summary text in `latest.md` is the text between the line `## Fresh summary at compaction (...)` and the next line that is a facts heading or `Full transcript:`.
- 350. The shim text is within 4,000 chars (7 sections, 3,900 chars). The summary text in `latest.md` is the shim text, stripped, byte for byte.
- 351. The shim text has the 7 headings in the F38 order, with these section lengths: Goal 1,500; Parallel work running 1,000; Decisions and why 1,000; Done 800; In progress 300; Dead ends 200; Exact next step 600 (total 5,412 with the joins). The summary text is exactly 4,000 chars. Goal, Parallel work running, Decisions and why and Done are each exactly 722 chars and end with `...`. In progress, Dead ends and Exact next step are byte-equal to the shim text. The order of the headings is unchanged.
- 352. Section lengths: Goal 1,200; Parallel work running 600; Decisions and why 600; Done 600; In progress 300; Dead ends 200; Exact next step 1,500. The summary text is exactly 4,000 chars. Exact next step is its first 997 chars plus `...` (1,000 chars). Goal is 688 chars and ends with `...`. The other 5 sections are byte-equal to the shim text.
- 353. The shim text is 5,000 chars with the 6 headings Goal ... Dead ends and no `## Exact next step`: the summary text is the first 3,997 chars of the shim text (stripped) plus `...`.
- 354. The shim text has `## Exact next step` as the FIRST section (600 chars) and the other 6 sections as in AC 351: the summary text is 4,000 chars, the Exact next step section is first and byte-equal to the shim text, and the other 6 follow the F93.e rule with the same L.
- 355. A fake secret (F65 key shape) in the Exact next step section of the shim text: it is masked in `latest.md`, and the lengths follow the F93.e rule on the masked text.
- 356. File cap path (F38.5). A fixture where the summary is 3,900 chars (all 7 headings, Exact next step 600 chars), every fact item except the user messages is cut by F92.d, and the file is still about 1,500 chars over the cap (pad the agent notes, which are never cut, to tune it). The summary text in `latest.md` is `room` chars or less (`room` is the summary length minus the overshoot), all 7 headings are present, `## Exact next step` is byte-equal to the shim text, and `truncated` is true in the health row. With an overshoot that leaves a `room` below 200, the summary section is absent (AC 90 still holds).
- 357. The health row of AC 351 has the same keys as before F93. The `claude` argv and the prompt are byte-equal to F38.3 (AC 82 holds).

Docs and version (checked by `tests/smoke.sh`, not numbered here): `README.md` holds `clean-scratch` and `HANDOFF_SCRATCH_ROOTS`; `docs/limitations.md` holds `1,000`; `VERSION` is `product=0.25.0`, `hooks=1.27.0`; every `HOOK_VERSION` and `install.sh` match `VERSION`; `install.sh` run in a temp `HOME` with a scratch folder fixture prints the `scratch folders in the state:` line and moves nothing.
- 358. `tools/mutation/run.sh --list` still prints 20 or more faults and every diff applies with `git apply --check` on main (AC 7 of F91).

Amended ACs: AC 103 holds ("summary capped at 4,000": the text is 4,000 or less). AC 90 holds. Earlier recall ACs run in a temp `HOME`, so their state folder is isolated and F93.a does not skip them. An earlier AC that makes a cwd named `lhbench-<stamp>-...` or `handoff-canary-...` under a state folder that is NOT in a temp folder must set `HANDOFF_INDEX_SCRATCH=1`.

## F94 A wall-clock limit for recall read commands (2026-12-09)

Why: 3 `recall.py search` processes ran for 17 to 19 hours at about 100% CPU. A pattern with nested repeats, such as `(x+x+)+y`, makes Python's `re` engine backtrack with no end on a candidate line that holds `recall.py`. The Claude Code Bash tool stopped waiting, but the process kept running.

- F94.a: the read commands `search`, `open`, `user`, `handoffs`, `map`, `describe`, `nodes`, `history` and `decisions` run under a wall-clock limit of `RECALL_TIMEOUT` seconds. Default 90. `0` or a negative number turns the limit off. An empty value, or a value that is not a number (also `nan`), gives 90. A value above 604,800 (7 days, also `inf`) counts as 604,800. `index`, `index --all`, `session-end`, `scratch-check` and `clean-scratch` have no limit.
- F94.b: at the limit the command writes one line to stderr that starts with `recall.py: <command> stopped after <seconds> s (limit RECALL_TIMEOUT, 0 = off)` and exits 124. A child `rg` process is ended too.
- F94.c: the stop cannot be caught by an `except Exception` block. If the clean-up does not end within 5 s, the process ends by `SIGALRM`.
- F94.e: the transcript list is sorted by path, so the owner of a copied record (same uuid in two files) is the same on every file system. Before, the `glob` order of ext4 made F73 entry 1 flaky on Linux CI.
- F94.d: a module that loads `recall.py` (auto-recall, the guards, the post-compaction inject) gets no limit, because only the command line entry sets it.

Acceptance:
- 359. With a transcript line `python3 recall.py search ` + 40 `x` in the project, `RECALL_TIMEOUT=2 recall.py search '(x+x+)+y' --keyword` exits 124 within 8 s, prints the F94.b line, and leaves no `recall.py` process.
- 360. `RECALL_TIMEOUT=0 recall.py search xxxx --keyword --fixed` on the same project exits 0 and prints `1 hits shown of 1`.
