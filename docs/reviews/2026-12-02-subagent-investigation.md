# Subagent investigation

Date: 2026-12-02. Base: `main` at `a1e007d`.

Covers the subagent bugs listed in `docs/TODO`: mixed-up main view, wrong tool calls under a subagent entry, steering, and compaction.

## How subagents work today

### Agent side

1. The model calls the `subagent` tool (`internal/tools/subagent.go`) with `task` and an optional `system_prompt`.
2. `Agent.Run` (`internal/agent/run.go`) runs the tool calls of one assistant message **one after another** in a `for` loop. There is no parallel execution. If the model sends 3 subagent calls in one message, child 1 runs to completion, then child 2, then child 3.
3. `Agent.Spawn` (`internal/agent/spawn.go`):
   - Creates a child session `<parentID>-sub-N` with `Depth = 1`, `ParentID`, and `ParentToolUseID` (taken from the context).
   - Opens a separate JSONL file for the child and writes `SessionStart` + the task.
   - Builds a child `Agent` that shares the Guard and Frontend, has no `subagent` tool, copies `CompactCfg`, and gets a nil steer channel (`noSteerFrontend`).
   - Emits `EventSessionStarted` (only `SessionID` is set) to the frontend.
   - Writes `SubagentSpawn` / `SubagentDone` markers to the parent JSONL.
   - Returns the text of the child's last assistant message as the tool result.

### TUI side (`internal/tui/model_agent.go`)

- Every session (main and child) has its own `SessionView` and timeline. Child views are read-only.
- `EventSessionStarted`: links the child to a parent `subagent` tool entry by setting `ChildSessionID` and `m.childToParent`.
- Child `EventToolCallDone` / `EventToolResult`: also inserted as "shadow" entries (max 3) under the linked `subagent` entry in the parent timeline (`insertShadowEntry`, `updateShadowResult`).
- On `/resume`, linking uses `ParentToolUseID` from the child JSONL (`model_slash.go`), which is correct.

## Findings

### 1. Live child-to-entry linking is reversed (confirmed)

Covers both TODO items: "view on the main terminal got mixed up" and "sub1 session tool calls appear under sub3".

Cause: `EventSessionStarted` handling scans the parent timeline **from the end** and links the child to the **last** `subagent` entry with no `ChildSessionID`. All subagent entries from one assistant message are already in the timeline when child 1 starts, so:

- 2 calls: child 1 -> entry 2, child 2 -> entry 1.
- 3 calls: child 1 -> entry 3, child 2 -> entry 2, child 3 -> entry 1.

Shadow entries follow the wrong link, so they show under the wrong subagent. The child's own view is fine because its events are keyed by its own session ID.

Reproduced with a throwaway test: 3 pending subagent entries (`t1`, `t2`, `t3`) and one `EventSessionStarted` for `main-sub-1`. Result: `t3 -> main-sub-1`, `t1` and `t2` unlinked.

Side effects of the wrong link:
- When entry 1 gets its tool result, `matchedChildID` is empty (or another child), so the right child view is not marked `Completed`.
- Pressing into entry N opens the wrong child view.

Fix direction: the agent already knows the exact link (`child.ParentToolUseID`). Send it on `EventSessionStarted` (for example in `ToolCallID`, plus the parent session ID) and link by exact `ToolUseID` match, the same way `/resume` does. Keep the current scan only as a fallback when the ID is empty.

Status: fixed on branch `fix/subagent-linking`. `EventSessionStarted` now carries `ParentSessionID` and `ToolCallID` (the parent tool_use ID). The TUI links by exact ID, and falls back to the oldest unlinked subagent entry. Tests: `TestSpawn_SessionStartedCarriesParentLink`, `TestSubagentLinkByToolUseID`, `TestSubagentShadowsUnderOwnEntry`, `TestSubagentLinkFallbackOldestFirst`.

### 2. Steering does not reach subagents (by design), and a steer can skip later subagents

- Child views are read-only (`model_keys.go`: "switch to the main session to send").
- The child agent has a nil steer channel (`noSteerFrontend`), so it never reads steers.
- A steer typed in the main view while a child runs goes into the main steer channel (buffer 1). The TUI shows "Steer message sent", but nothing reads it until the parent loop runs again.
- The parent loop checks for a steer **before each remaining tool call**. So with 3 subagent calls, a steer sent while child 1 runs makes child 2 and child 3 return `skipped: user steered`. This is likely what looked like "steering subagents not working".

Decision (2026-12-02): a steer sent while a child view is focused goes to the running child. A steer sent from the main view goes to the main session.

### 3. Auto compaction is off in the current settings (likely cause)

- `autoCompact` defaults to `false` (`README.md`, `config.go`). Neither `~/.gohome/settings.json` nor `./.gohome/settings.json` sets it. With it off, `shouldCompact` always returns false, in the main session and in children.
- The 80% / 95% notices come from `contextWarnPct` / `contextCritPct` in the TUI. They are warnings only and do not trigger compaction, which can make it look like compaction should have run.
- If the session was run from another project directory with `autoCompact: true`, this finding does not apply. Then check the debug log for `auto-compact failed` or `compact: summary rejected`. Note: a compaction error only goes to `slog.Warn`; the UI shows nothing. A rejected summary shows a notice in the child view only, not the main view.

### 4. Model switch does not update the compaction context window (confirmed by reading)

`applyModelConfig` returns the new context window, and `main.go` (lines ~808 and ~879) passes it to the TUI only. `a.CompactCfg.ContextWindow` keeps the startup value. After switching to a model with a smaller window, compaction triggers too late (or never). Children copy the same stale value.

### 5. Smaller issues

- The `subagent` tool description says "The subagent runs sequentially". The model may still send several subagent calls in one message, expecting them to run in parallel. They do not.
- The main view token bar and context warnings use only the session's own usage. A child's usage is not shown on the main view (relates to TODO "subagent token/s, total tokens on main terminal").
- `insertShadowEntry` looks up the anchor from the start of the timeline each time. Fine for now; once linking is by tool use ID this stays correct.

## Not covered

- TODO question "why does the model keep running cd": not part of this investigation.
