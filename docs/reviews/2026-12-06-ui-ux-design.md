# UI and UX refresh: scrolling, subagents, spinner

Date: 2026-12-06
Source: the "Set aside: UI" section of `docs/TODO`, and items 70, 80, 82, 93, 99, 111 in `docs/FOLLOWUP_TASKS.md`.

## Why

Two problems came up in real use:

1. Rereading a session is hard. The mouse wheel sometimes scrolls and sometimes moves the entry selector. It also feels off when you scroll without pausing.
2. You cannot see from the main chat how many tokens a subagent has used, either how full its context is or how much it has spent in total.

GOAL.md item 8 asks for a clean, minimal UI that shows the core information at a glance. This work applies that to scrolling, subagents and the spinner.

## Goals

- Mouse scrolling always scrolls the chat by lines and never moves the selection cursor.
- Copying text with the mouse still works, using the terminal's own selection.
- Scrolling stays smooth on long sessions.
- Each subagent takes one line on the main chat and shows its state, task, tool count, elapsed time, context fill, total tokens, and the tok/s of its latest finished reply.
- Moving into and out of a subagent view is direct.
- The spinner says what is happening, for how long, and how fast.

## Non-goals

- gohome handling mouse selection itself (drag to highlight, copy on release). Maybe later.
- A picker or list overlay for subagent sessions.
- The Bubble Tea v2 migration (item 57). It comes after this work.
- Streaming render cost (items 56, 98), Windows paste (54), grapheme editing (55).

## Anti-goals

- Copy and paste with the mouse must not get worse than today in iTerm2, PowerShell (Windows Terminal), or the VS Code terminal.
- No loss of detail. Everything a subagent did must still be reachable.
- Arrow-key behavior must not change, apart from what is listed below.

## Constraints

- Read `docs/ADR.md` first. This design changes ADR-009 (the main view shows the child session ID) and the ADR that says the spinner shows `Compacting...`. Update those ADRs.
- Decision paths change (keys, subagent states, spinner states). Update `gohome/internal/tui/flowchart_nodes_*_test.go` and regenerate `docs/design/` (see AGENTS.md).
- Snapshot tests in `tui_snapshot_test.go` must cover each new screen state.
- Users' terminals: iTerm2, PowerShell (Windows Terminal), VS Code terminal.

## Part 1: Scrolling

### 1.1 Mouse capture stays on

- Remove the 2-second idle timeout that turns mouse capture off (`mouseIdleMsg`, `scheduleMouseIdle`, `startMouseIdleTimer` in `model.go`). Today, once capture is off, the terminal sends wheel movement as up and down arrow keys, and those move the selector.
- Remove the approval-prompt rule in `model_approval.go` that turns capture back on. It only exists because of the idle timer.
- Keep `/mouse` as the manual switch for turning capture off. Update its status text, since capture no longer turns itself off.
- Text selection uses the terminal's own modifier-drag. The existing click hint (`statusbar.go`, "Hold Shift to select text") must name the right key for the terminal:
  - iTerm2 (`TERM_PROGRAM=iTerm.app`): Option
  - VS Code on macOS (`TERM_PROGRAM=vscode`, darwin): Option. This needs VS Code's `terminal.integrated.macOptionClickForcesSelection` setting, which is off by default. In this terminal the hint names the setting and mentions `/mouse` as the alternative. Today a plain drag works here because of the idle timeout, so this is the one terminal where copying needs a setting change. Try it, and revisit if it is a problem.
  - Terminal.app (`TERM_PROGRAM=Apple_Terminal`): Fn
  - Everything else, including Windows Terminal and VS Code on Windows: Shift
  - The builder confirms each of these by hand and documents them in README.md.

### 1.2 Wheel and cursor are separate

- The wheel moves the view only. It never changes the cursor. Today's code already works this way while capture is on.
- Arrow keys keep their current behavior: they move the cursor one entry at a time and may jump the view back to the cursor.
- The status bar position keeps following the cursor when one is set. No change.

### 1.3 Smooth scrolling

- Add a benchmark first: a session with many entries (for example 2,000 mixed entries), timing one wheel step before and after.
- Store each entry's start line, plus the total, in `ChatComponent`. When an entry changes, recompute from that entry to the end. Rebuild everything when the width changes. `countLines`, `ScrollInfo`, `EnsureCursorVisible` and `Render` read from this table instead of walking the timeline.
- Combine wheel events: add up the wheel delta and apply it once per frame.

### 1.4 Resize keeps your place

- When the view is not following the bottom, store the scroll position as (entry index, line within that entry) and turn it back into a line number after a width change. The same text stays at the top of the view.

## Part 2: Subagents on the main chat

### 2.1 One line per subagent (Option A, with a two-line tail)

```
✓ subagent  Investigate the auth flow        done · 14 tools · 2m10s · ctx 31% · 120k total
◐ subagent  Review guard whitelist rules     running · 5 tools · 38s · ctx 12% · 38k total · 42 tok/s
    │ shell go test ./gohome/internal/guard/
    └ read gohome/internal/guard/guard.go
○ subagent  Write tests for the new parser   waiting
✗ subagent  Fix the parser                   failed · 5 tools · 38s · ctx 12% · 38k total · context limit reached
■ subagent  Refactor the config loader       stopped · 3 tools · 20s · ctx 8% · 12k total · you denied a call
– subagent  Update the README                skipped · steered before it started
```

- Task label: the first line of the task, cut to fit the screen width.
- States:
  - `○ waiting`: dimmed, shown until the child actually starts. This fixes item 82.
  - `◐ running`
  - `✓ done`
  - `✗ failed` (agent end reason `error`), with a short reason. Today a failed child's entries stay "running", and this fixes that.
  - `■ stopped` (end reason `stopped`: the user denied a call inside the child, ADR-009). Not shown as a failure.
  - `■ cancelled` (end reason `cancelled`: Esc).
  - `– skipped`, with a reason, for a child that never started: skipped by a main-view steer (ADR-003), its subagent call denied at approval, or the run cancelled while it was waiting. No line may stay `○ waiting` after its run ends.
- While running, the two latest child actions show under the line. They are removed when the child finishes.
- The per-call shadow entries (today's nested tool list) are no longer shown on the main view. The child view has the full detail.
- tok/s is the rate of the child's latest finished reply, from real usage. There are no live estimates (see Part 3).
- When the line is too long, the task label is cut first, down to 12 columns. Only then does the stats line drop pieces from the right: tok/s first, then total, then ctx.
- The child session ID is no longer on the main line. It shows at the top of the child view (2.3). Update ADR-009.

### 2.2 Token numbers

- Token counts include cache tokens: input + cache read + cache write + output. This matches `shouldCompact` in `agent/compact.go`.
- `ctx %`: the child's latest request usage, counted as above, divided by the context window.
- `total`: the sum of that count over every request the child made. This is new. Keep it on `SessionView` and add to it on each usage update.
- Fix the status bar and `/tokens` overlay to use the same count. Today they use input + output only (`usedTokens` in `statusbar.go`), which undercounts on Anthropic, where cached input is reported separately.
- On `/resume` and `--resume`, rebuild the total from the usage saved in the session file (`session/events.go` already stores `Usage`). The line must look the same after resume. This also fixes "shadow entries are not rebuilt on resume".
- A resumed child (ADR-009, `resume_id`) links to more than one tool entry. Each line shows the child's figures at the time the call ended, so older calls keep their own numbers. The builder may decide this is not worth the effort and show the child's current figures instead. If so, record that as a decision.

### 2.3 Moving between views

- Enter on a selected subagent line opens that child's view. It no longer expands the entry.
- Left arrow, with an empty editor, in a child view goes back to the parent. Esc keeps its current job (press twice to cancel) and is not used for navigation. Left and Right are unused when the editor is empty today. The builder confirms that.
- The subagent's result text (what the parent model received, including stop or failure details and the resume hint) shows at the end of the child view.
- ctrl+←/→ keep cycling through every session in order, finished ones included.
- Each session view keeps its own cursor and scroll position. Today they are shared.
- A child view starts with its task as the first entry, both live and after resume (item 111). It also shows the child session ID.
- A selected subagent line shows `enter to open` in the hint area, and a child view shows `← back`, in every state. Remove the "ctrl+→ to view" hint that only shows after success.

### 2.4 Top strip

- Hidden when the session has no subagents.
- Active children (waiting or running) each get a chip labeled with the first words of their task, not the raw ID. If they don't fit the width, the strip ends with `+N more`.
- Finished children fold into one tile: `Subagent sessions (5)`.
- When the focused view is a finished child, the tile shows its position and name: `Subagent sessions 2/5: Investigate the auth flow`.
- The strip is always cut to the screen width.

```
Session:  main   ◐ Review guard rules   ○ Write tests   Subagent sessions (3)
Session:  main   [Subagent sessions 2/3: Investigate the auth flow]
```

### 2.5 Completion indicator

The TODO item "a clearer indicator when a subagent completes" is covered by the `✓` line and the strip tile. Nothing else is needed.

## Part 3: Spinner (item 93)

One line per state:

```
◐ Sending · 3.2s
◐ Thinking · 14s
◐ Generating · 22s · first token 1.1s
◐ Running shell: go test ./... · 1m04s
◐ Retrying (2/5) in 4s · 503 Service Unavailable
◐ Compacting · 8s
◐ Subagent 2/3: Review guard rules · 38s
```

- Elapsed time counts from the start of the current step.
- No live token counts or tok/s while streaming. Neither wire format reports output tokens until the reply ends, and estimates are not wanted. Real tokens and tok/s (measured from the first token, not from sending) appear when each reply ends, through the existing stats entry and the subagent line.
- When compaction finishes, add a notice to the timeline, for example `Compacted 92k → 18k`. Check first whether `EventCompacted` already produces one.
- While a child runs, the main view's spinner shows only which subagent is active (`Subagent i/n: <task>`). `n` is the number of subagent calls in the current assistant message. Child events must no longer overwrite the main spinner text. Each child view has its own spinner state.
- New agent events:
  - Tool execution start, for "Running <tool>". Emitted after approval, when the tool actually starts.
  - Retry, with attempt number, maximum, wait time and reason. The retry logic must keep the ADR rule that gohome never re-sends while the server may still be working on the earlier copy.
- Keep the existing `(Esc Esc to cancel)` hint.

## Part 4: Smaller items in scope

- 70: cut the `/resume` delete confirm line to the screen width.
- 80: keep leading whitespace in tool previews and expanded tool output.
- 99: drop old session views on `/new` and `/resume`, and cap the tool output kept for display. The builder picks the cap and records it.

## Order

1. Scrolling (Part 1)
2. Subagent line and token numbers (2.1, 2.2)
3. Navigation and strip (2.3, 2.4)
4. Spinner (Part 3)
5. Smaller items (Part 4)

Then the Bubble Tea v2 migration, as separate work.

## Left to the builder

- Exact colors and styles, using the existing theme.
- How stats are dropped at narrow widths, within the order given in 2.1.
- How many words a strip chip label keeps.
- The display cap for item 99.

## Decisions made during design

Decided by the user:
- Mouse capture always on; terminal modifier-drag for copying; no in-app selection for now.
- Option A subagent line with a two-line tail.
- Enter opens a child view; Left arrow goes back; Esc is for cancelling only.
- Strip shows active children; finished ones fold into one tile; ctrl+←/→ cycles all sessions; no picker.
- No live token estimates.
- Stopped, cancelled and skipped states as listed in 2.1.
- Token counts include cache tokens, status bar included.
- This work goes before the Bubble Tea v2 migration.

Calls made by Claude (check these):
- The strip is hidden when there are no subagents.
- Resize keeps the reading position (1.4).
- Items 70, 80 and 99 are in scope.
- The subagent line's tok/s is from its latest finished reply.
- The total-token figure is rebuilt from saved usage on resume.
- The subagent result text shows at the end of the child view.
- `n` in "Subagent i/n" counts the subagent calls in the current message.
- The approval-prompt mouse rule is removed.
