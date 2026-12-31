> HLD v5 = approved v4 (D133) + the 11 changes of approved LLD v6 section 17 (2026-12-09)
> Edited for publication: one private project name replaced by an example name; no design change.

# HLD content v5 for the artifact (v4 page kept in index.v4.html; the 11 v5 changes come from LLD section 17, approved 2026-12-09; each is marked "changed in v5" on the page) (v3 kept in hld-content.v3.md, v2 in hld-content.v2.md; author: orchestrator). Builder: turn this into the page. Keep all facts and numbers exactly.

Product name: **Plot Armor** (was Lossless Handoff; pop-culture: the hero survives anything = your rules survive every compaction). Page title: "Plot Armor Design". Eyebrow: "PLOT ARMOR (was Lossless Handoff) · HIGH-LEVEL DESIGN". CLI shown as `pa` (exact name decided in the LLD). Status chip: "High-level design · draft v5 · matches the approved low-level design · 2026-12-09". 15 sections.

## What changed in v5 (box under the TL;DR, above the v4 box; 11 one-line bullets that link to the changed sections)
1. Store: one SQLite file per project plus one common file; the common file also holds the chat state (sections 1, 4).
2. Entry home: an entry belongs to exactly one project file or the common file (section 5).
3. Four levels replace personal scope and promote; critical entries go into a marked CLAUDE.md section (sections 6, 7).
4. Subagents and testers: Plot Armor still sends nothing, but Claude Code loads the CLAUDE.md sections (section 7).
5. Other projects: a chat can pull in project B (sections 6, 7).
6. Confirmations: critical and all-projects entries by pop-up only; the pane acts on normal and important entries (sections 2, 8, 9).
7. Hooks: PreToolUse runs as depth only, no context (section 4).
8. Trust: on one macOS user nothing is tamper-proof against an evasive agent (section 8).
9. Migration: you review active projects first, then a Fable pass for the rest (section 11).
10. Cost: distiller cap 100 calls per day; same-day alert above 2% in week 1 (section 3).
11. Meaning search also covers store entries (section 10).

## What changed in v4 (box under the v5 box; full list in hld-v4-delta.md)
Kill rule unchanged plus a fixed counting method (topic search + second blind judge; rate with and without the biggest chat; 15 points = percentage points out of 100). NEW feature: handoff note (written by the working model; triggers: model decides, or "do handoff" / "plot armor handoff" / `/pa handoff`; on demand it updates the store note and replies with a paste-ready prompt; other open chats see it at the next message; a new chat shows open notes in its start block; closes when the receiver marks it done; why: ~16 hand relays in 21 days; not the cut 0.25 automatic handoff). Hard limit under 9,900 chars per hook (header, standing instructions, all-project entries included; one hook spills above 9,900 to a 2 KB preview); capsule-corp 31,726 full / 20,212 after step 2 / critical alone 4,935 = pass/fail Stage 1 replay; "100% of used entries at ~10k" holds for 3 projects. Cuts: timer checkpoint, Sonnet escalation (Haiku only), kind "fact", links "refines"/"related" ("related" scored 1 of 4). Earned autonomy designed, off until the 3 live weeks prove 95%. Proposed normal/important entries delivered at once, marked "proposed"; critical and personal wait. General status sync not in 1.0 (hand relays counted; handoff notes should reduce them). Triggers: SessionStart (start + compact), UserPromptSubmit, PostToolUse (+ failure; code only), PreCompact, SessionEnd; distiller at compaction, session end, key moments. Owner input = typed + pop-up answers + pane actions, each with a source id; paste detection best effort. One question after the verifier; verifier flags entry text that does not follow from its quote. Cost: budget line; distiller with stripped config; one real call measured before the LLD. Gates: gate 3 counts missed entries; Stage 2 tests `pa save` and one rule at ~150k tokens; imported entries "imported, quote not verified"; gate 2 session-continuation invariant. Rules stored as kind "rule" in general wording; code check (no-traces hook: 645 commands, 0 traces). 4 cross-project cases mapped; same-project delivery had no failure. Open: one distiller call, LLD thresholds/contracts/verifier method, benchmark and migration costs, migration review of all kind-rule entries (a test pass missed 7 of 11, including "no traces in git").

## TL;DR (3 lines)
1. Plot Armor (was Lossless Handoff) is a project memory layer: your rules survive every compaction. The working model saves your rules, decisions, tasks and dead ends as you work, and the main chat sees a small, ranked block.
2. Recall finds everything else on demand. Subagents get only what the main agent writes in their brief.
3. It is built in Go, every gate is written by a blind agent from the contract only, and it is stopped if it does not beat plain Claude Code.

## Section 1: The one map (main diagram, before any prose)
Left-to-right flow with lanes. Nodes (short name + one-line purpose):
- YOU (chat): "you type rules, decisions, approvals"
- CHECKPOINT: "key moments, compaction, session end" (no timer)
- SAFETY NET (checkpoint distiller; background, Haiku only): "adds what the working model missed, as proposed"
- VERIFIER (code, no model): "quote is real, no secret, no duplicate, contradiction check"
- STORE (SQLite, one per project): "rules, decisions, tasks, dead ends, handoff notes, with priority, quote, why"
- DELIVERY (2 hooks, main chat only): "start block + changes from other chats"
- MAIN CHAT: "sees critical rules in full + an index of the rest"
- NEW capture path: WORKING MODEL (pa save) goes from MAIN CHAT straight into VERIFIER (drawn as the top arrow). The working model has the context the background model lacks.
Side paths:
- RECALL (word search + optional meaning search) <- main chat asks: "finds exact old details on demand"
- PANE + STATUS LINE <-> STORE: "you see and change entries"
- STORE -> VAULT (session end export, optional)
- STORE -> your CLAUDE.md (v5: critical entries only, in a marked Plot Armor section, written after a pop-up)
- STORE (v5): one SQLite file per project plus one common file; the common file also holds the machine-wide chat state (sessions, chains, owner inputs, receipts, jobs); recall stays one index per project.
- HANDOFF NOTE path (small, bottom-left): MAIN CHAT -> STORE -> OTHER/NEW CHAT, label "handoff note (on demand)"
- SUBAGENT <- brief written by main agent only (dashed line, label "nothing automatic")
Key path colour = the capture -> store -> delivery path.

## Section 2: The life of one rule (step cards, a real sequence, numbered)
1. You say "never put Claude traces in git" (minute 0).
2. The working model saves it with `pa save` (text, your quote, proposed priority, reason).
3. It drafts entry D120 with your exact words as the quote, priority "critical" (not saved yet; stored as kind "rule" in general wording). The distiller only catches misses.
4. The verifier checks: the quote exists in your typed words; no secret; no duplicate; no conflict with an active entry.
5. Critical, so the system asks you by pop-up, after the verifier. The pop-up shows the full text, the why and your quote: "Save D120 as critical?" You confirm. (v5: critical and all-projects confirmations come only by pop-up.)
6. Another open chat on the same project sees D120 at its next message.
7. After a compaction, the start block shows D120 in full again.
8. Weeks later you change it: new entry D131 "replaces" D120. D120 is archived: kept, openable, never injected. References to D120 now lead to D131.
If step 4 finds a conflict: the system shows you both entries with the old entry's "why" and you pick. Never a silent overwrite.

## Section 3: Six moments (timeline strip)
| Moment | What runs | Model? | Time you wait |
|---|---|---|---|
| Session start / resume | start block: critical in full + index | code only | ~0 (ms) |
| Each message you send | changes from other chats on this project, if any | code only | ~0 (<50 ms) |
| Key moments (failed build, commit, PR, guard block via PostToolUse) | distiller (also at compaction and session end) adds what the working model missed, as "proposed" | Haiku in background only, daily cap | 0 (detached) |
| Compaction | start block again; meaning re-index in background | code only | ~0 |
| Session end | last distiller run; vault export of changed entries | background | 0 |
| Handoff note | working model writes it when the next chat needs it, or on "do handoff" / `/pa handoff` | working model only | one model reply |
Cost note (v5: distiller cap 100 calls per day; same-day alert when week 1 passes 2% of the weekly limit): budget line (calls per day, tokens per call, share of weekly limit; at the cap queue and catch up at session end); distiller runs stripped (no MCP, no tools, no Plot Armor hooks, own transcripts excluded from recall); one real call measured before the LLD. Dropping the timer removes most calls.
Note: today a compaction makes you wait a median 14.7 s for two Sonnet calls. Plot Armor removes that.

## Section 4: Parts (layered stack, top to bottom)
1. Surfaces: chat sentences ("make D42 critical"), in-chat pane (stage S10, after the switch), status line, /pa command.
2. Claude Code hooks: SessionStart (start + compact), UserPromptSubmit, PostToolUse (+ failure; code only) for key moments, PreCompact, SessionEnd. PreToolUse (v5) runs as depth only: a guard against tool calls aimed at Plot Armor and the brief id check at subagent launch; it injects no context.
3. `pa` binary (Go, one static file): ingest, key-moment triggers, distiller jobs (detached), verifier, selector, recall, CLI, pane data.
4. Store (v5): one SQLite file per project (entries, quotes and sources, links, projects, conflicts) + one common file (all-project entries and the machine-wide chat state: sessions, chains, owner inputs, receipts, jobs) + one recall index per project (full-text search, plus meaning vectors through local Ollama bge-m3 as a fallback; no vector database). Transcripts stay as the lossless source; entries point to the source message ids.

## Section 5: The store's shape (diagram + small table)
- A flat list of entries with stable ids. Kinds: rule, decision, task, dead end, handoff note.
- Each entry: text, why, your quote + source message id, priority (critical / important / normal), status (active / archived), one home (one project file or the common file; a move gives a new id with moved_to), loose labels.
- A change gets a NEW id plus a "replaces" link. (A test showed the model cannot reliably tell "new version" from "new entry": 74% agreement, target was 85%.)
- 2 link types: replaces, depends on. A contradiction is a pending conflict that waits for you, not a link.
- Dead ends, three sources: guard blocks recorded by code (pattern, guard, counter); abandoned approaches saved by the working model; distiller safety net. Normal priority; blocked patterns collapse into ONE line per guard. Data: 79 repeated blocked commands, 78% after a compaction.
- No topic tree: 54% of 609 entries fit 2-3 topics, and 0 topic questions were ever asked.
Diagram: D3 "Python first" --replaced by--> D99 "Go core"; D99 --depends on--> D80. D3 grey (archived).

## Section 6: What the main chat sees (before/after bars + rules)
- Critical: always in full (if a project has more than ~10, the system asks you to demote some).
- Hard limit under 9,900 chars per hook incl. header, standing instructions, all-project entries. Steps: (1) full index; (2) drop normal lines; (3) tasks become one count line, important ranked, rest by recall; (4) still over: ask once to close stale tasks or demote.
- Standing instructions (save, recall, ask at once, handoff) live in the start block and count toward the limit.
- Each message: changes from other chats (critical/important in full, normal as one line).
Evidence bars (characters injected per compaction): today decisions dump 20,800 + handoff 12,800 = 33,600; Plot Armor under 9,900, old handoff 0. capsule-corp: 31,726 full / 20,212 after step 2 / critical alone 4,935 (pass/fail Stage 1 replay).
Test result: full index showed 100% of the entries agents really used (112) at ~10k for 3 projects; a budget with count lines showed only 55%.

## Section 7: Who gets what (matrix)
Rows: main chat, other chat (same project), subagent (any), blind reviewer/tester, vault, your CLAUDE.md.
- main chat: start block + changes + recall
- other chat: same, plus the new entry at its next message
- subagent: nothing automatic; only the main agent's brief (audit: briefs already carried needed context in 93%; old injection applied only 17% and leaked into 8 of 11 blind runs)
- handoff note: other open chats at next message; new chat in start block; closes when the receiver marks it done
- blind reviewer/tester: nothing; stays blind
- vault: export of changed entries at session end; never injected back
- your CLAUDE.md (v5): the marked Plot Armor section only; critical entries, written after a pop-up; it reaches every agent that loads the file
- v5: Plot Armor still sends subagents and blind testers nothing, but Claude Code loads the CLAUDE.md sections into general-purpose subagents and headless runs, and into blind testers unless their runner leaves them out
Four levels (v5, replace the three scopes; personal scope and promote are gone): all projects critical (common file; marked section of the user CLAUDE.md, after a pop-up); all projects important/normal (common file; start block of every main chat); one project critical (project file; marked section of the project CLAUDE.md, CLAUDE.local.md; CLAUDE.md by choice; the start block shows it in full only where the chat does not load that section); one project important/normal (project file; start block index, and index lines in chats that link the project). Recall stays per project (your D76): no cross-project chat search, so no global index.
Pulled-in project (v5): a chat can pull in project B: B's critical entries in full, B's other entries as index lines, a count line plus a question on overflow. Same-project delivery had no failure in the audit.
Note (v5): general-purpose subagents load the project CLAUDE.md and its imports (probe), so the Plot Armor sections in these files reach them. This is the owner's choice for critical entries.

## Section 8: Trust and safety (short bullets)
- Only owner input (typed messages, pop-up answers, pane actions, each with a source id) creates a rule or decision. Pasted text and tool output create only dead ends, marked lower trust. Paste detection best effort.
- A secret scanner rejects keys and tokens.
- The store file is readable only by you.
- Never a silent overwrite: conflicts wait for your choice.
- Claude proposes + you approve = a decision with both quotes. Normal/important proposed entries arrive at once, marked "proposed"; critical and all-projects entries wait. Claude's own findings = dead ends marked "said by Claude, lower trust". Code is never stored, only pointers (paths, commit ids).
- v5: on one macOS user nothing is tamper-proof against an evasive agent; the red-team bypasses are known limits (LLD 11.5).
- One question, after the verifier (v5: critical and all-projects confirmations only by pop-up, with full text, why and quote); the verifier also flags entry text that does not follow from its quote (method in the LLD).
- Earned autonomy (designed, off until the 3 live weeks prove 95%; until then always asks; only entries quoted from owner input; critical, all-projects, conflicts always ask), per kind: when you accept >= 95% of the last 40 proposals of that kind, they save automatically with a status-line note and an undo; 2 corrections in the next 20 drop that kind back to asking. Conflicts always ask.
- Project = the repo or folder where the chat starts; in a parent folder (like ~/CodeBase) it asks once "Link this chat to example-app?". It follows a chat that Claude Code moves to a new session file.

## Section 9: You in control (mock of pane + status line)
Pane mock (static drawing, labelled "mock"): header "example-app · 4 critical · 1 conflict"; a conflict card "D131 vs D120: new says X, old says Y (why: ...)" with buttons "Keep old" / "Use new"; list rows grouped Critical / Important / Normal with ids; a row action "Change priority", "End".
Stage (2026-12-29): the pane and its undo are stage S10, after the switch. Until then you use chat sentences, `/pa` and pop-ups, and there is no undo of a confirm, a reject or a conflict answer.
Pane rule (v5): the pane acts only on normal and important entries; each action is shown and can be undone; it still resolves a conflict between two such entries; critical rows show "Pop-up only"; the mock conflict is D131 vs D17.
Status line mock: "PA · 4 critical · 1 conflict waiting".
Chat examples: "make D42 critical", "end D17", "show the UI decisions", "do handoff", `/pa handoff` (on demand: updates the store note and replies with a paste-ready prompt).
Note: a full-screen terminal UI cannot run inside Claude Code; a mod pane can (documented: buttons, hotkeys, clicks).

## Section 10: Keep and cut (two columns, each with its fact; 14-day usage check)
KEEP:
- Recall word search: 166 searches, used in 9 of 10 compacted chats; fix it: in big projects the word scan hits the 120 s timeout (17 of 46 checked searches); a full-text index fixes it.
- Receipts: 106 of 106 delivered to the right chat.
- Simple delivery check (the nightly proof simplified: 4 of the last 5 alarms were false).
- Meaning search (v5: also covers store entries: pa brief, duplicate check): stays ON, merged with word search, as a fallback for wording mismatch (found the target in 3 of 4 tested "find it in another chat" requests; meaning-only search takes about 1-2 s). No vector database: one SQLite file per project, every vector compared directly (milliseconds in Go at ~42,000 chunks).
- Re-index after EVERY compaction and at session end (only new lines, background, per-project lock, queue limit; embedding 1.5-4 chunks per second, local Ollama, $0); the word index updates at every checkpoint; a light nightly pass only catches misses. Today the meaning index updates only at 03:30.
- Handoff note (new; not the cut automatic handoff). All 4 surfaces kept.
- Live-health eval: as a dev tool, outside the product.
CUT:
- Timer checkpoint; Sonnet escalation (Haiku only).
- Automatic handoff + Sonnet summary (ran at every compaction): agent used 1-2 of its facts per compaction; benchmarks showed no gain.
- Subagent rules injection: 17% applicable, leaked into blind runs.
- Drift refresh and token-position tracking: dropped. A $0 check found no position effect (broken rules 63% vs followed 61% position).
- Bento plugins: removed entirely on 2026-12-02 (the agent-file nudge used ~4,700 tokens per cycle; 0.7 facts used per compaction; no slowdown without it).
- Recall subagent (6 calls, 0 used), MCP recall tool (1 call ever), auto-recall / guards / re-anchor (all off), canary (14 runs, 0 true problems).
About 2,500 lines of 0.25 code do not carry over.

## Section 11: Moving today's data (new short section, after Keep and cut)
- Import all 19 ledgers (~1,154 entries, ~930 active); keep ids and history (superseded -> replaces; replaced/resolved archived).
- v5 order: a capture-only install comes first; you review active projects first (blocks the switch); then a Fable pass proposes priority and level for the rest, from your choices, and you review it (cost confirmed with you first; a test pass missed 7 of 11 rules, incl. "no traces in git"); imported entries marked "imported, quote not verified"; stale open tasks closed once per project.
- Backup first; the import only reads old files; Plot Armor also writes a read-only decisions.md view so a rollback loses nothing.
Diagram: 6 boxes in a row (backup, import, you review active projects, Fable pass, you review it, read-only decisions.md).

## Section 12: How we build it, step by step (the main workflow diagram; vertical flow with gates as diamonds)
1. HLD (this page) -> Fable review + your sign-off.
2. LLD: every mechanism as a contract (inputs, outputs, invariants, thresholds) -> Fable review + your sign-off.
3. BLIND GATE AUTHOR (a separate sandboxed agent, forge blind skill): gets only the contract, never the code. It writes every gate's tests and checks.
4. BUILDER (Sonnet): builds against the contract. It cannot see the hidden tests. It gets only filtered failure text.
5. GATE 1 "Built right": blind tests pass; planted-bug catch >= 90%.
6. GATE 2 "Runs right": runtime invariants report 0 violations (no archived entry injected; subagent gets 0 chars; block under 9,900; every rule has a verified quote, except imported entries; no silent conflict resolve; no secret stored; session continuation).
7. STAGE 1 replays on your history ($0 + under $5) + GATE 3 "Captures right": counts wrong AND missed entries (capture recall on the 11 cases and known rule set); 0 wrong critical entries.
8. Ship to your machine, without the pane (it is stage S10, after the switch), after gates 1 to 3, a rehearsal on a copy and 7 days of capture (your decision of 2026-12-29) -> STAGE 3: 3 weeks live + GATE 5 "Works live": receipts, 0 invariant violations, false alarms counted.
9. During live use, STAGE 2: small behaviour benchmark (cost confirmed with you first; tests the `pa save` path and one rule delivered at the start, checked ~150k tokens later) + GATE 4 "Test is valid": proof that compactions happened and hooks fired; perfect-memory and no-memory controls behave; no tamper.
10. KILL RULE check with both results (section 13) -> public later (polish install, consent, docs).
Rule on every arrow: correctness is checked at every gate. A fail goes back to the builder with filtered failure text only; points never count without the gates. Fable code review + blind review before every merge.

## Section 13: Proof and the kill rule
Baseline from your last 21 days (27 chats, 918 typed messages):
- Rule forgotten: 11 confirmed cases = 1.2 per 100 messages (7 from one capsule chat). Causes: 4 delivered but ignored, 3 from other chats/projects, 2 never captured, 2 captured but not delivered. A compaction sat between in 8 of 11.
- Chats out of sync: 1 real conflict, but you relayed status by hand ~16 times in 21 days (hand relays counted; handoff notes should reduce them).
- Dead ends: same blocked command hit again 79 times (78% after a compaction), 1 wasted call each.
Kill rule (fixed before any data; UNCHANGED): counting method fixed first (topic search + second blind judge; rate with and without the biggest chat); "15 points" = percentage points out of 100. Stop and keep plain Claude Code + the CLAUDE.md recall line + recall IF the benchmark gain is under 15 points AND the live repeat rate does not fall by half.
Open bet details: 3 of 4 ignored cases were stored as a narrow decision, so rules use kind "rule", general wording; capture split measured (working model vs distiller); code check for code-checkable rules (no-traces hook: 645 commands, 0 traces); Stage 2 tests one rule at ~150k tokens.
Honest limit: the hooks clearly fix ~2-4 of the 11 cases; checkpoints and promotion ~4 more; the 4 "ignored" cases are the open bet.

## Section 14: LCM paper alignment (small two-column)
Matches: transcripts kept whole as the lossless source; entries and summaries point to source ids; detail retrieved on demand, not re-injected.
Our addition (not in the paper): the decisions store with priority, conflicts and cross-chat sync.

## Section 15: Open items (checklist, unticked)
- Measure one distiller call (cents, needs your OK).
- Exact thresholds, contracts and the verifier's check method: in the LLD.
- Benchmark and migration costs (asked before running).
- Migration review covers all entries of kind rule, not only proposed criticals.
- Your further topics.
(Removed: "New name" is decided; meaning search default and cross-project recall are decided above.)

## End
Wrap-up line: "This is the whole system at a glance. Next: you review it, we discuss your topics, then the low-level design."
Primary action: "Reply in chat with what to change."
