# Review of ADR.md against the code

- Date: 2026-12-26
- Scope: all 36 records in `docs/ADR.md`, compared with the code at commit `3aeda23a` (branch `fix/adr-review`, PR #117). Line numbers are those of `docs/ADR.md` at that commit.
- Done in PR #117: ADR-011, ADR-022, ADR-026 and ADR-036. This document covers the other 32.
- Progress on these: see the next section. The text after it is the review as written at that commit.

## Progress (2026-12-27)

All 36 records are done: 23 in PR #117 and the last 13 on branch docs/adr-review-2. `docs/ADR.md` went from 19,030 to 11,843 words. The code changes D4, D5 and D6 are done too, on their own branches.

| State | Records |
|---|---|
| Done before this review | 011, 022, 026, 036 |
| Done in PR #117, rewritten or corrected | 001, 003, 004, 005, 008, 009, 010, 012, 013, 014, 015, 016, 018, 020, 024 |
| Done in PR #117, merged into another record | 002 (into 003), 006 (into 005), 007 (into 020), 017 (into 024) |
| Done on branch docs/adr-review-2 | 019, 021, 023, 025, 027, 028, 029, 030, 031, 032, 033, 034, 035 |

### Decisions

| # | State |
|---|---|
| D1, D2 | Accepted and in use since ADR-001 and ADR-002 |
| D3 | Done in PR #118. Tests on the old code showed that the TUI refuses `/new` and `/resume` in 13 busy states. `Swap` now returns an error during a run |
| D4 | Done on branch fix/session-writer-queue. When another process changed the session file, the cut is still skipped, but the `session not saved` notice now says so |
| D5 | Done on branch fix/session-writer-queue. The queue of the session writer has no limit, so a disk that stalls no longer blocks the readers of the state or `/model` |
| D6 | Done on branch fix/parked-call-approval. The approval of a parked call is on disk before the call runs, and a damaged line clears the park. If the approval cannot be saved, the call does not run and still waits |

### Moved

- To `CONFIGURATION.md`: what a rename, a delete and a change of `wire` do in `/config`, the write order, and a project file that was skipped at startup.
- To `USAGE.md`: files before images, the empty paste, and the time limit of `Ctrl+Y`.
- To `BACKGROUND.md`: an unread steer is sent before the queued messages, and the stop key does not work across hosts.
- From ADR-033 to ADR-022 (images) and ADR-031 (parked calls, the session lock).

### Found on the way

- **Fixed, ADR-010:** a timeout that the server or a proxy reports (408, 504, 524, and the timeouts of LiteLLM) was retried, so the prompt was sent again. It now fails at once.
- **Fixed, ADR-009:** Enter on an empty deny message sent the denial. The prompt now stays open.
- **Corrected in `CONFIGURATION.md`:** what a compaction keeps, and how `idleTimeoutMs` works with a server that sends a sign of life, such as oMLX.
- **New follow-up 165, important:** large tool results can push a request past the context window, and the size estimate is too low for them. It needs a closer look.
- **Follow-up 103 corrected:** the classifier already refuses a reply that was cut off.
- **Follow-up 106:** only the lookup of views is still open.

## Summary

- The decisions match the code. Five records state something that is no longer true, and some contradict each other.
- The file has 19,030 words. 48 passages (about 3,600 words) are dated notes that were added inside old records. Five records (031, 028, 035, 010 and 032) hold a third of the text.
- Most of the text to cut describes screens, keys and messages. The user docs already have most of it.

## Decisions for you

Each one has a recommendation. The rest of the document follows from these.

| # | Question | Recommendation |
|---|---|---|
| D1 | May a record be edited after it is accepted? Line 3 says no, `AGENTS.md` says the ADR can be modified, and 48 passages were added anyway. | Yes. Change line 3: a record states the current decision. When a decision changes, edit the record and name the PR in its status. Git keeps the history. |
| D2 | What happens to a record that is merged into another? | Keep its heading with one line that says where it went. Never renumber: code comments, docs and a `/config` warning use the numbers. |
| D3 | The queue for session swaps (017, 024) looks unused. Remove it from the code? | Yes, as its own PR (follow-up 106). `/new` and `/resume` are the only callers of `Swap`, and the TUI refuses both during a run. I found no path that reaches the queue, but this comes from reading the code, not from a test. |
| D4 | ADR-029 describes what happens when another process writes the session file. Since ADR-031 the session lock should prevent that. | Remove the text, and make the code return an error if it happens (follow-up 125). |
| D5 | ADR-024 says that readers of the state never wait for file work. They can wait when the queue of the session writer is full. | Fix the code (follow-up 102), and keep the ADR. Add `cutFile` (`agent/state.go`) to that follow-up: it has the same problem. |
| D6 | ADR-031 says that an allowed call is never offered again. After a crash it can be. | Fix the code (follow-up 143), and keep the ADR. |

## Wrong or outdated text

### No longer true

| ADR | Line | Text | What is true now | Fix |
|---|---|---|---|---|
| 012 | 355 | `Turn()` appends the environment block on every turn, also to a custom prompt | The prompt is built before the run (`sysprompt.Build`), and `systemPrompt.environment: false` removes the block | Rewrite the bullet. Drop lines 356 and 364, which only correct it |
| 014 | 419 | Works the same on all platforms | Background runs and `--control` do not work on Windows (031, 032) | Say that the single process design does, and name the two exceptions |
| 014 | 420 | Closing the TUI ends the agent. There is no reconnecting | A run can go on in the background and be watched (031). The notes below the line say so | Merge the notes into the line |
| 018 | 502 | Esc only cancels | The first Esc during a run puts unsent messages back in the editor (003). At the sudo password, Esc goes back to the menu (015) | Say that Esc never leaves a view. Point to 003 |
| 019 | 530 | The section headers say `default`, `custom` or `removed` | `append` can also say `not set`, and the `skills` section has its own states | Drop the list of states |
| 020 | 557 | `/config` still offers "Edit project config" | The item is gone. The editor has a Project tab (028) | Name the Project tab |

`docs/USAGE.md` has the same short list of states for `/systemprompt`. Fix it together with ADR-019.

### Contradicted by a later record

| ADR | Line | Text | Replaced by |
|---|---|---|---|
| 002 | 40 | "Today a subagent cannot be steered" | Its own decision. The question at line 55 ("still open") was answered by 003 |
| 004 | 116 | What `LoadAnnotated` reports | 028 removed the function |
| 007 | 190 | The wizard sets only three things | 020 has the longer list |
| 009 | 253 | The names of the deny options | 035 changed the wording. The keys are the same |
| 024 | 688, 696 | A TUI swap is never queued, and a queued swap still runs after a cancel | See D3 |
| 030 | 909 | Keys typed for the editor can answer a prompt by accident (follow-up 76) | 033 fixed this, and the follow-up is closed |
| 031 | 941 | A prompt in a normal run has no wait for early keys | 033 added one |

### Small points

- **005, line 144:** the 128k fallback is gone from the settings, but the TUI still shows 128k when no context window is known (`SetContextWindow`). This is only a display value. No change needed.
- **013, line 390:** a bullet stands alone after a blank line. Move it into the list.
- **025, line 703:** the status is "Accepted", which line 5 defines as "not built yet". Change it to "Implemented".
- **Status lines:** twelve records name only a branch, and two (001, 010) name a commit that is not on `main`. Use the PR number, or only the date.
- **Separators:** some records have a `---` line between them and some do not. Drop them all.

## Proposal for each record

"Stub" means the heading and one line that says where the text went.

| ADR | Words | Proposal |
|---|---|---|
| 001 Subagent links | 207 | Cut to a few lines. It records a bug fix; the decision is to link by tool_use ID |
| 002 Steer by view | 207 | Merge into 003, leave a stub |
| 003 Steer skips calls | 611 | Take over 002. Merge the two dated notes. Drop status texts |
| 004 Settings merge | 432 | Drop `LoadAnnotated` and the old skeleton. Keep the denylist rule |
| 005 Auto-compaction | 267 | Light trim |
| 006 Context window | 184 | Cut to a few lines. The decision: the window belongs to the model |
| 007 Wizard merges | 260 | Merge into 020, leave a stub |
| 008 Headless policies | 520 | Keep the policies and exit codes. The sudo warning is in `HEADLESS.md` |
| 009 Deny options | 692 | Merge four dated notes. Drop how the subagent line is drawn |
| 010 No re-send | 1,049 | See below |
| 012 Working directory | 329 | Rewrite as in the table above. Keep the live test result: it is the reason for the wording |
| 013 When to compact | 672 | Merge three dated notes. Keep why zeros mean "not known" |
| 014 One process | 254 | Fix two lines. Keep the rest: later records depend on the reasons |
| 015 Sudo on fd 3 | 291 | Keep |
| 016 `shell` tool | 145 | Keep |
| 017 Swap waits | 194 | Merge into 024, leave a stub |
| 018 Mouse and keys | 309 | Fix the Esc line. Drop key lists that are in `USAGE.md` |
| 019 Prompt sections | 301 | Add `skills` to the order. Drop the upgrade notes |
| 020 Wizard repair | 643 | Take over 007. Drop the steps that `CONFIGURATION.md` has. Keep which file counts as broken |
| 021 `web_fetch` hosts | 387 | Merge two dated notes |
| 023 Clipboard | 891 | See below |
| 024 Session swap | 485 | Rewrite after D3. Without the queue it is about half as long |
| 025 128k target | 217 | Change the status |
| 027 Cancelled run | 542 | Move the empty reply rules under their own heading: they are not about a cancel |
| 028 `/config` editor | 1,460 | See below |
| 029 Clean cancel | 543 | Merge four dated notes. Apply D4 |
| 030 `question` tool | 342 | Drop line 909. Light trim |
| 031 Background runs | 1,743 | See below |
| 032 Control mode | 952 | See below |
| 033 Early keys and more | 450 | It holds six small decisions. Move each into the record it amends (022, 031), and keep the early key rule here |
| 034 Yolo and auto | 374 | Keep. Merge one dated note |
| 035 Prompt panel | 1,106 | See below |

## The six longest records

For each: what the user docs already have, what must stay, and what exists only in the ADR. The last group needs a new home before the text is cut.

### ADR-031 Background runs (1,743 words)

- **Already in `BACKGROUND.md`:** the menu and policies, parking, the viewer and its keys, logind, Windows.
- **Must stay:** one process and one writer per session, why this is not the daemon of ADR-014, why a run parks instead of guessing, and what clears a parked call. Also: a lock frees itself when the process dies, SIGHUP is caught and not ignored, and a cancel wins over a park.
- **Only in the ADR:** a steer that was not read is delivered before the queued messages. Move it to `BACKGROUND.md`.

### ADR-028 `/config` editor (1,460 words)

- **Already in `CONFIGURATION.md`:** grey rows, checks while typing, live and restart settings, the save checks, and a file that changed on disk.
- **Must stay:** one table of fields for the editor and for loading, editing the file as a raw JSON object, both files checked before any write, and why there is no merge (it could put an API key next to the URL of another server).
- **Only in the ADR:**
  - A rename also updates `defaultModel` and `autoMode.model` in the same file.
  - A delete is refused while one of them names the model.
  - A change of `wire` removes the keys that the new wire does not use.
  - The global file is written first. A notice says when the project file then fails.
  - When the active model is deleted, the session keeps its client.

  Move these to `CONFIGURATION.md`.

### ADR-035 Prompt panel (1,106 words)

- **Already in `APPROVALS.md`:** all arguments, line marks, indentation, hidden characters, a low window.
- **Must stay:** the rule that a prompt hides nothing without saying so, and the reason for each mark. For example, a no-break space before `#` does not start a comment, and a command after a long comment looked like part of the comment.
- **Only in the ADR:** which parts a low window gives up first, and the exact joiner rules. The tests cover the behaviour, so these can go.

### ADR-010 No re-send (1,049 words)

- **Already in `CONFIGURATION.md`:** which failures are retried, both timeouts, the 10 second limit on an error text, and a 200 reply that is not a stream.
- **Must stay:** the general rule, and why: a timeout means "slow", and a local server may still be working on the first copy. Also that an end marker means the server has done its work.
- **Only in the ADR:** what counts as a broken reply on each wire, for example `[DONE]` with no `finish_reason`. Keep one short bullet for each wire.

### ADR-032 Control mode (952 words)

- **Already in `CONTROL.md`:** approvals, the caller going away, signals, exit codes, `KillMode`.
- **Must stay:** why a new frontend and not `--prompt -`, no server and no socket, why it parks in yolo mode too, why settings cannot be edited, and why this is not the daemon.
- **Can go:** the list "What changes from earlier records", once 008, 029, 030 and 031 say it themselves. The start time and memory figures are from the time of writing; I did not measure them again.

### ADR-023 Clipboard paste (891 words)

- **Already in `USAGE.md`:** the keys, the tools for each system, the folder and the 24 hours, no SSH.
- **Must stay:** a path and not a tag, files before images, no `powershell.exe` on Windows, and the repeated colour masks (a comment in `clipboard/dib.go` points here).
- **Only in the ADR:** an empty paste from the terminal also reads the clipboard. Move it to `USAGE.md`.
- **Move:** the notes on cleaned text and on `Ctrl+Y` are not about image paste. `USAGE.md`, "Text in the editor", covers the first.

## Suggested order

1. D1 and D2, the wrong and outdated text, and the small points. Docs only.
2. The merges and light trims.
3. The six longest records, one commit each, so that each one can be reviewed alone.
4. The code changes from D3 to D6, each in its own PR with its ADR change.

I expect the file to end at about 10,000 words. This is an estimate: the four finished records went from 2,724 to 1,919 words.

## How this was checked

- I read the whole ADR and compared it with the code by reading. File names, function names and message texts were searched for in the source.
- The user docs were read or searched to see what they already cover.
- Not checked: Windows behaviour, real model servers, the measured figures (sizes, start time, live test counts), and every layout detail in 028 and 035.
