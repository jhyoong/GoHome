# UI and UX Refresh Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make mouse scrolling independent of the selection cursor, show each subagent as one informative line with real token numbers, make moving between session views direct, and give the spinner useful detail.

**Architecture:** All display changes live in `gohome/internal/tui`. Two new agent events (`tool_started`, `retrying`) come from `gohome/internal/agent`. The session loader (`gohome/internal/session/load.go`) also reads usage and end reasons, so resumed views match live ones. Subagent lines are computed by the `Model` (which knows every session) and handed to `ChatComponent` through a comparable value on the entry, so the existing per-entry render cache keeps working.

**Tech Stack:** Go 1.26.9, Bubble Tea v1.3.10, Lip Gloss v1.1.0, golden snapshot tests (`charmbracelet/x/exp/golden`).

**Spec:** `docs/reviews/2026-12-06-ui-ux-design.md`

## Global Constraints

- Read `docs/ADR.md` before each task. Do not contradict an ADR without updating it in the same task.
- No new dependencies.
- Branch: `feat/ui-ux-refresh` from `main`. Commit after each task. Commit messages end with the line `Generated with AI`.
- Build: `go build -ldflags "-X main.version=dev" -o bin/gohome ./gohome/cmd/gohome`.
- Every task ends green on: `go vet ./gohome/...`, `golangci-lint run ./gohome/...`, `go test ./gohome/...`.
- A task that changes a decision path (keys, subagent states, spinner states, agent events) updates `gohome/internal/tui/flowchart_nodes_*_test.go` and regenerates with `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`. A task that changes a screen updates golden files with `go test ./gohome/internal/tui/ -run TestSnapshots -update` and the diff is reviewed, not accepted blindly.
- Token counts everywhere use input + cache read + cache write + output.
- No live token estimates while streaming. Real numbers only arrive with usage at the end of a reply.
- Esc is for cancelling only. It is never used for navigation.
- Plain English in all user-facing text. No emojis.

## Review Focus

1. A narrow terminal (40 columns) with a long task that has wide (CJK) characters: no subagent line, strip or spinner line is wider than the screen. Test in Task 7 and Task 9.
2. A task with newlines, tabs or ANSI escapes in it: only the first line shows, sanitized. Test in Task 7.
3. The run is cancelled while 3 subagents are queued: no line stays `○ waiting`. Test in Task 6.
4. `/new` or `/resume` while a child view is focused: focus goes to the new main session without a panic. Test in Task 12.
5. A saved view position from a different width (resize while in another view): restoring it stays in bounds and shows the same entry. Test in Task 8.

---

### Task 1: Mouse capture stays on

**Files:**
- Modify: `gohome/internal/tui/model.go` (remove the `mouseIdleMsg` case and the fields `mouseIdleSeq`, `lastWheel`, `mouseIdlePending`; remove `mouseIdleTimeout`, `scheduleMouseIdle`, `startMouseIdleTimer`; add fields `termProgram string`, `goos string` set in the constructor from `os.Getenv("TERM_PROGRAM")` and `runtime.GOOS`)
- Modify: `gohome/internal/tui/model_approval.go:31-36` and `:321` (remove the capture on/off rules tied to the idle timer)
- Modify: `gohome/internal/tui/statusbar.go:107-108` (use `mouseHintText`)
- Modify: `gohome/internal/tui/model_slash.go:229-238` (`/mouse` status text)
- Modify: `README.md` (mouse and text selection section; the line at `:463`)
- Test: `gohome/internal/tui/mouse_idle_test.go` (rewrite the idle tests), `gohome/internal/tui/statusbar_test.go`

**Interfaces:**
- Produces: `func mouseHintText(termProgram, goos string) string` in `statusbar.go`.

- [ ] **Step 1: Write the failing tests**

```go
func TestMouseHintText(t *testing.T) {
	cases := []struct{ term, goos, want string }{
		{"iTerm.app", "darwin", "Hold Option to select text"},
		{"vscode", "darwin", "Hold Option to select text (needs VS Code setting terminal.integrated.macOptionClickForcesSelection, or use /mouse)"},
		{"vscode", "windows", "Hold Shift to select text"},
		{"Apple_Terminal", "darwin", "Hold Fn to select text"},
		{"", "windows", "Hold Shift to select text"},
		{"WezTerm", "linux", "Hold Shift to select text"},
	}
	for _, c := range cases {
		if got := mouseHintText(c.term, c.goos); got != c.want {
			t.Errorf("%s/%s: got %q want %q", c.term, c.goos, got, c.want)
		}
	}
}

// TestWheelAfterPauseStillScrolls: send a wheel-up, then a wheel-up again
// after the old idle timeout (no idle message exists any more). Both scroll
// the chat; m.cursor is unchanged; mouseActive stays true.
func TestWheelAfterPauseStillScrolls(t *testing.T)
```

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./gohome/internal/tui/ -run 'TestMouseHintText|TestWheelAfterPauseStillScrolls'`
Expected: FAIL. `mouseHintText` is undefined.

- [ ] **Step 3: Implement**

Remove the idle timer code paths listed above. Delete the old idle tests that only check the timer. `/mouse` ON text: `"Mouse tracking ON (wheel scrolls; " + lowercase-first(mouseHintText(...)) + ")"`. OFF text is unchanged. README: list the modifier per terminal, the VS Code setting, and `/mouse` as the way to turn capture off.

- [ ] **Step 4: Run the tests and the full suite**

Run: `go test ./gohome/internal/tui/ && go vet ./gohome/...`
Expected: PASS. Update the flowchart nodes that mention the idle timeout (search `flowchart_nodes_*_test.go` for "idle"), then regenerate.

- [ ] **Step 5: Manual check**

Build. In iTerm2: scroll, wait 5 seconds, scroll again. The view scrolls and the selector does not move. Option-drag selects text, and Cmd+C copies it. Record the result for Windows Terminal and VS Code in the task report. If you can't test those here, say so.

- [ ] **Step 6: Commit** `feat(tui): keep mouse capture on; per-terminal selection hint`

---

### Task 2: Cached line layout for the chat

**Files:**
- Modify: `gohome/internal/tui/chat.go` (`countLines`, `ScrollInfo`, `EnsureCursorVisible`, `DisableAutoScroll`, `ReEnableAutoScrollIfAtBottom`, `Render` pass 1)
- Create: `gohome/internal/tui/chat_layout.go`
- Test: `gohome/internal/tui/chat_layout_test.go` (exists; add to it), `gohome/internal/tui/chat_bench_test.go` (new)

**Interfaces:**
- Produces:
  - `type chatLayout struct { width int; starts []int; counts []int; sepBefore []bool; total int }`. `starts[i]` is the first line of entry i, after its separator.
  - `func (c *ChatComponent) layout(width int) *chatLayout`. Revalidates and returns the cached layout.
  - `func (l *chatLayout) entryAt(line int) (idx, offset int)`. Used by Task 4.

- [ ] **Step 1: Write the benchmark**

`BenchmarkWheelStep` builds a timeline of 2,000 mixed entries (user, assistant with markdown, tool with multi-line results, thinking, stats), renders once at width 120, then times one step: `DisableAutoScroll(120)`, `ScrollUp(3)`, `Render(120)`. Run it on `main` and save the numbers in the task report: `go test ./gohome/internal/tui/ -run x -bench BenchmarkWheelStep -benchmem`.

- [ ] **Step 2: Write the failing tests**

```go
// TestLayoutMatchesCountLines: for a mixed timeline at widths 40, 80 and 120,
// layout(w).total == the old line count, and starts[] matches a manual walk
// (separators included).
func TestLayoutMatchesCountLines(t *testing.T)

// TestLayoutRecomputesFromChangedEntry: change entry 5 of 10 (append text).
// Only entries 5..9 are recounted (count calls of renderEntry with a test
// hook or compare starts[0..4] identity), and total is correct.
func TestLayoutRecomputesFromChangedEntry(t *testing.T)

// TestLayoutRebuildsOnWidthChange: layout(80) then layout(60) gives the new
// total for width 60.
func TestLayoutRebuildsOnWidthChange(t *testing.T)
```

- [ ] **Step 3: Implement `layout`**

Revalidate by walking the entries once. The first index where the length changed, `cacheValid(width)` is false, or the cached line count differs from `counts[i]` is where recounting starts. Rebuild everything when the width changes. `countLines`, `ScrollInfo`, `EnsureCursorVisible`, `DisableAutoScroll`, `ReEnableAutoScrollIfAtBottom` and Render pass 1 read from the layout and don't walk the entries again.

- [ ] **Step 4: Run tests and benchmark**

Run: `go test ./gohome/internal/tui/ && go test ./gohome/internal/tui/ -run x -bench BenchmarkWheelStep -benchmem`
Expected: PASS. Snapshots are unchanged with no `-update`. Put the before and after benchmark numbers in the task report.

- [ ] **Step 5: Commit** `perf(tui): cache chat line layout per entry`

---

### Task 3: Combine wheel events per frame

**Files:**
- Modify: `gohome/internal/tui/model.go` (`tea.MouseMsg` wheel case; new `wheelFlushMsg` case)
- Test: `gohome/internal/tui/mouse_idle_test.go` (or a new `mouse_wheel_test.go`)

**Interfaces:**
- Produces: `type wheelFlushMsg struct{}`, fields `wheelDelta int`, `wheelPending bool` on `Model`, `const wheelFlushInterval = 16 * time.Millisecond`.

- [ ] **Step 1: Write the failing test**

```go
// TestWheelEventsCombined: three WheelUp messages leave ScrollTop unchanged
// and return a non-nil cmd only for the first; a wheelFlushMsg then moves
// ScrollTop up by 9 lines and clears wheelDelta. WheelUp+WheelDown then flush
// leaves ScrollTop unchanged.
func TestWheelEventsCombined(t *testing.T)
```

- [ ] **Step 2: Run to verify it fails.** Run: `go test ./gohome/internal/tui/ -run TestWheelEventsCombined`. Expected: FAIL.

- [ ] **Step 3: Implement.** A wheel event adds ±3 to `wheelDelta` and schedules one `tea.Tick(wheelFlushInterval)` if none is pending. The flush applies the delta through the existing `DisableAutoScroll`, `ScrollUp`/`ScrollDown` and `ReEnableAutoScrollIfAtBottom` calls. Update any existing tests that send a wheel message and expect an immediate scroll: they must also send `wheelFlushMsg{}`.

- [ ] **Step 4: Run.** Run: `go test ./gohome/internal/tui/`. Expected: PASS.

- [ ] **Step 5: Commit** `perf(tui): apply mouse wheel once per frame`

---

### Task 4: Keep the reading position on resize

**Files:**
- Modify: `gohome/internal/tui/chat.go`, `gohome/internal/tui/chat_layout.go`
- Test: `gohome/internal/tui/chat_layout_test.go`

**Interfaces:**
- Consumes: `chatLayout.entryAt` (Task 2).
- Produces:
  - `type chatScroll struct { Auto bool; Entry, Line int }`
  - `func (c *ChatComponent) ScrollState() chatScroll`
  - `func (c *ChatComponent) SetScrollState(s chatScroll)`

  Task 8 uses both to save and restore each view's position.

- [ ] **Step 1: Write the failing tests**

```go
// TestResizeKeepsTopEntry: 50 entries, width 120, scroll up so entry 20
// line 1 is the top line. Resize to width 60 and render: the top line is
// still entry 20 line min(1, count-1).
func TestResizeKeepsTopEntry(t *testing.T)

// TestScrollStateRoundTrip: ScrollState at width 120, SetScrollState then
// render at width 60: same top entry. Entry index past the end clamps to the
// last entry; Line past the entry's count clamps to its last line.
func TestScrollStateRoundTrip(t *testing.T)
```

- [ ] **Step 2: Run to verify they fail.** Run: `go test ./gohome/internal/tui/ -run 'TestResizeKeepsTopEntry|TestScrollStateRoundTrip'`.

- [ ] **Step 3: Implement.** When not auto-scrolling, the chat stores its position as (entry, line within entry). It updates them when `scrollTop` changes and turns them back into `scrollTop` when the layout width changes.

- [ ] **Step 4: Run.** Run: `go test ./gohome/internal/tui/`. Expected: PASS.

- [ ] **Step 5: Commit** `feat(tui): keep reading position across resize`

---

### Task 5: Token numbers with cache tokens, running totals, and loaded usage

**Files:**
- Modify: `gohome/internal/tui/statusbar.go:28-33` (replace `usedTokens`), `gohome/internal/tui/tokens_overlay.go`, `gohome/internal/tui/model_agent.go` (`EventUsageUpdated`, `checkContextWarnings`), `gohome/internal/tui/model.go` (`SessionView`), `gohome/internal/tui/model_slash.go` (`LoadResumedSession`)
- Modify: `gohome/internal/session/session.go`, `gohome/internal/session/load.go`
- Test: `gohome/internal/tui/statusbar_test.go`, `gohome/internal/tui/tokens_test.go`, `gohome/internal/tui/resume_children_test.go`, `gohome/internal/session/load_test.go`

**Interfaces:**
- Produces:
  - `func contextTokens(u common.Usage) int` in `statusbar.go` (sum of the four fields)
  - `SessionView` fields: `TotalTokens int`, `StartedAt time.Time`, `EndedAt time.Time`, `EndReason string`, `Task string`
  - `session.Session` fields: `LastUsage common.Usage`, `TotalTokens int`, `EndReason string`

- [ ] **Step 1: Write the failing tests**

```go
func TestContextTokensIncludesCache(t *testing.T) {
	u := common.Usage{InputTokens: 100, OutputTokens: 50, CacheReadTokens: 1000, CacheWriteTokens: 10}
	if got := contextTokens(u); got != 1160 { t.Fatalf("got %d", got) }
}
// TestStatusBarCountsCacheTokens: same usage, contextWindow 10000 ->
// status bar contains "1.2k/10.0k (11%)".
// TestTotalTokensAccumulate: two EventUsageUpdated with the usage above ->
// sv.TotalTokens == 2320, sv.Usage == the second usage.
// TestLoadReadsUsageAndEndReason (session package): a file with two
// assistant_message events carrying usage {100,50,1000,10} and {200,20,0,0}
// and a session_end {reason:"stopped"} -> LastUsage == second,
// TotalTokens == 1380, EndReason == "stopped".
// TestLoadResumedSessionCopiesUsage: child with LastUsage/TotalTokens/
// EndReason set -> child view has Usage, TotalTokens, EndReason copied.
```

- [ ] **Step 2: Run to verify they fail.** Run: `go test ./gohome/internal/tui/ ./gohome/internal/session/`.

- [ ] **Step 3: Implement.** Use `contextTokens` in the status bar, the `/tokens` overlay and `checkContextWarnings`. Add each usage update's `contextTokens` to `TotalTokens`. Set `StartedAt` on `EventSessionStarted` and set `EndedAt` and `EndReason` on `EventSessionEnded`, both from the TUI clock. `Load` reads `usage` from `assistant_message` and `reason` from `session_end`. `LoadResumedSession` copies them into child views.

- [ ] **Step 4: Run.** Run: `go test ./gohome/...`. Expected: PASS, after `-update` for snapshots whose status bar numbers change. Review that diff.

- [ ] **Step 5: Commit** `feat: count cache tokens; keep per-session token totals and end reasons`

---

### Task 6: Subagent state model

**Files:**
- Create: `gohome/internal/tui/subagent_state.go`
- Test: `gohome/internal/tui/subagent_state_test.go`

**Interfaces:**
- Consumes: `SessionView.EndReason`, `InFlight` (Task 5).
- Produces:

```go
type subagentState string
const (
	stateWaiting   subagentState = "waiting"
	stateRunning   subagentState = "running"
	stateDone      subagentState = "done"
	stateFailed    subagentState = "failed"
	stateStopped   subagentState = "stopped"
	stateCancelled subagentState = "cancelled"
	stateSkipped   subagentState = "skipped"
)
// subagentStateOf returns the state of a subagent tool entry in session
// parentID, and a short reason for failed and skipped.
func (m *Model) subagentStateOf(parentID string, e *TimelineEntry) (subagentState, string)
// skipReason maps a never-started call's tool result to a short reason.
func skipReason(result string) string
```

Rules:
- No linked child: `pending` means waiting. Any other status means skipped.
- Linked child, and this entry is the child's latest linked entry: `InFlight` means running. Otherwise use `EndReason`: `done`→done, `error`→failed, `stopped`→stopped, `cancelled`→cancelled. An empty `EndReason` (a file with no `session_end`) falls back to the entry status: `error`→failed, else done.
- An older entry of a resumed child uses its own status: `success`→done, `error`→failed.
- `skipReason`:
  - prefix `not run:` → `steered before it started`
  - prefix `skipped: cancelled` → `cancelled before it started`
  - `Tool call denied by user.` → `denied at approval`
  - otherwise the first line, sanitized, cut to 60 columns
- Failed reason: the first line of the entry's `ToolResult`, cut to 60 columns.

- [ ] **Step 1: Write the failing tests**

```go
// TestSubagentStateTable: one case per rule above, including a resumed child
// linked to two entries (older one done, latest running).
// TestCancelWhileQueuedLeavesNoWaiting: main timeline with 3 subagent calls,
// child 1 started; send EventSessionEnded{EndReason:"cancelled"} for child 1,
// EventToolResult "skipped: cancelled" for calls 2 and 3, then EventRunDone.
// States: cancelled, skipped, skipped. None is waiting.
func TestSubagentStateTable(t *testing.T)
func TestCancelWhileQueuedLeavesNoWaiting(t *testing.T)
```

- [ ] **Step 2: Run to verify they fail.** Run: `go test ./gohome/internal/tui/ -run 'TestSubagentState|TestCancelWhileQueued'`.

- [ ] **Step 3: Implement** `subagent_state.go`.

- [ ] **Step 4: Run.** Expected: PASS.

- [ ] **Step 5: Commit** `feat(tui): subagent state model`

---

### Task 7: One-line subagent entries with a two-line tail

**Files:**
- Create: `gohome/internal/tui/subagent_line.go`
- Modify: `gohome/internal/tui/model.go` (`TimelineEntry`: add `Subagent *subagentInfo`, `cachedSubagent subagentInfo`; extend `cacheValid`; `rebuildViewport` fills `Subagent` for subagent entries in the focused session; the spinner tick refreshes it while a child of the focused session runs)
- Modify: `gohome/internal/tui/chat.go` (`renderEntry`: subagent entries render via `renderSubagentLine`; remove the `subagent <id>` and `ctrl+→ to view` body lines at `:560-565`)
- Modify: `gohome/internal/tui/model_agent.go` (remove the shadow-entry creation in `EventToolCallDone` and `EventToolResult`; remove `insertShadowEntry`, `updateShadowResult`)
- Modify: `gohome/internal/tui/model.go` (remove `TimelineEntry.Shadow` and every `Shadow` check)
- Test: `gohome/internal/tui/subagent_line_test.go`, snapshots `subagent_shadow_entries`, `tool_output_preview_shadow` (replace with `subagent_lines_*` cases)
- Flowchart: replace node `s_shadow` with a node for the subagent line and tail; add nodes or covers for each state.

**Interfaces:**
- Consumes: `subagentStateOf` (Task 6), `contextTokens`, `SessionView.TotalTokens/StartedAt/EndedAt` (Task 5).
- Produces:

```go
type subagentInfo struct {
	State       subagentState
	Reason      string
	Task        string        // first line, sanitized
	Tools       int           // KindTool entries in the child timeline, excluding the "returned" entry (Task 8)
	Elapsed     time.Duration // 0 = unknown (resumed from file)
	CtxPct      int
	HasCtx      bool          // false when the child has no usage yet
	TotalTokens int
	TPS         float64       // latest KindStats entry in the child; 0 = unknown
	Tail        [2]string     // running only: latest two child tool headers, oldest first
}
func (m *Model) subagentInfoFor(parentID string, e *TimelineEntry) subagentInfo
func renderSubagentLine(info subagentInfo, width int) []string
```

Line format, with the exact text:
- `<mark> subagent  <task>  <stats>`
- Marks:
  - waiting `○`
  - running `◐`
  - done `✓`
  - failed `✗`
  - stopped `■`
  - cancelled `■`
  - skipped `–`
- Styles: done uses `OKMarker`, failed uses `ErrMarker`, running uses `PendingMarker`. Waiting and skipped (the whole line) and the stats use `Hint`.
- Stats, joined with ` · `:
  1. state word
  2. `N tools`
  3. elapsed via `formatDuration`
  4. `ctx N%`
  5. `<formatTokens> total`
  6. `N tok/s` (integer)
  7. reason (failed, stopped: `you denied a call`, skipped)
- Waiting shows only `waiting`. Skipped shows `skipped · <reason>`.
- Narrow screens:
  1. Drop tok/s, then total, then ctx.
  2. Then cut the task to a minimum of 12 columns.
  3. Then cut the whole line.
- Tail lines: `    │ <header>` and `    └ <header>`, where the header is `toolname arg` as in `renderToolHeader` but without the marker. Shown only while running.

- [ ] **Step 1: Write the failing tests**

```go
// TestRenderSubagentLine: exact strings (ASCII profile) for each state at
// width 120, e.g. done ->
// "✓ subagent  Investigate the auth flow  done · 14 tools · 2m10s · ctx 31% · 120.0k total · 42 tok/s"
// (match formatDuration/formatTokens output exactly; adjust literal to them).
// TestRenderSubagentLineNarrow: width 40 with a CJK task: every line's
// VisualWidth <= 40; tok/s and total are dropped before ctx.
// TestSubagentTaskSanitized: task "fix\x1b[31m parser\nsecond line\tx" shows
// "fix parser" with no escape bytes and no second line.
// TestRunningTailTwoLines: child with 4 tool entries -> 2 tail lines, the
// latest two, oldest first; none once the child ends.
```

- [ ] **Step 2: Run to verify they fail.** Run: `go test ./gohome/internal/tui/ -run 'TestRenderSubagent|TestSubagentTask|TestRunningTail'`.

- [ ] **Step 3: Implement** the items listed under Files.

- [ ] **Step 4: Run, update snapshots and flowchart.** Run: `go test ./gohome/internal/tui/ -run TestSnapshots -update`, review the diffs, then regenerate gallery and flowchart and run `go test ./gohome/...`. Expected: PASS.

- [ ] **Step 5: Commit** `feat(tui): one-line subagent entries with live tail`

---

### Task 8: Moving between views

**Files:**
- Create: `gohome/internal/tui/focus.go` (holds `setFocus`; move `focusNext`, `focusPrev`, `focusedIndex` here from `strip.go`)
- Modify: `gohome/internal/tui/model.go` (`SessionView`: `view chatScroll`, `viewCursor int`, `viewSaved bool`)
- Modify: `gohome/internal/tui/model_keys.go` (Enter branch at `:130-139`; new Left branch in the empty-editor block at `:251`)
- Modify: `gohome/internal/tui/model_agent.go` (`EventSessionStarted`: first entries of a new child view; `EventToolResult`: append the "returned" entry to the child)
- Modify: `gohome/internal/tui/model_slash.go` (`LoadResumedSession`: same first entries and returned entry)
- Modify: `gohome/internal/tui/statusbar.go` (right-side hint), `gohome/internal/tui/help.go`
- Test: `gohome/internal/tui/focus_test.go`, `subagent_link_test.go`, `resume_children_test.go`
- Flowchart: update `s_view` (Enter and Left, not only ctrl+arrows); add a node for Left back.

**Interfaces:**
- Consumes: `ScrollState`/`SetScrollState` (Task 4).
- Produces: `func (m *Model) setFocus(id string)`. It saves the current view's cursor and `ScrollState` into the old `SessionView`, then restores the new one's. A view never focused before starts with the cursor on its last entry and auto-scroll on.

Behavior:
- Enter, with an empty editor, on a subagent entry with a linked child: `setFocus(child)`. On a subagent entry with no child: status `This subagent did not start`. Other entries keep the expand toggle.
- Left (`tea.KeyLeft`), with an empty editor, in a view with `Depth > 0`: `setFocus(parent)`. The parent comes from `childToParent`, or `mainID` if there is none. Confirm that `EditorComponent.HandleInput` does nothing useful with Left on an empty editor before taking the key.
- A new child view starts with two entries:
  1. `KindNotice` `Subagent session <id>`
  2. `KindUser` with the task, taken from the linked parent entry via `rawToolArg("subagent", e.Text)` and sanitized

  Set `SessionView.Task` to the task. A live resume (`resume_id`) of an existing view appends only the new task as `KindUser`. A view loaded from a file gets the notice inserted before its history. Its first user message is already the task.
- When the parent's subagent call gets its result, append it to the child: `TimelineEntry{Kind: KindTool, ToolName: "returned", ToolResult: content, Status: success|error}`. On load, do the same for the child's last linked call only.
- Status bar right side:
  - cursor on a subagent entry with a child: `enter to open`
  - focused view has `Depth > 0`: `← back`
  - Join with the existing `Ln` text using ` · `.
  - The sudo and mouse hints still win.
- Help lines:
  - `"  Enter         Submit input / toggle tool detail / open subagent"`
  - new line `"  Left          Back to parent session (empty input)"`

- [ ] **Step 1: Write the failing tests**

```go
// TestEnterOpensChild: cursor on linked subagent entry, empty editor, Enter
// -> m.focused == child ID.
// TestLeftGoesBack: focused child, empty editor, Left -> focused == parent;
// with text in the editor, Left moves the editor cursor and focus stays.
// TestEscInChildDoesNotNavigate: focused child during a run, Esc -> focus
// unchanged, status "Press Esc again to cancel".
// TestViewsKeepOwnPosition: scroll main up, open child, scroll child, go
// back -> main's ScrollState and cursor are what they were.
// TestRestoreAfterResizeElsewhere: save main at width 120, resize to 60
// while in child, go back -> same top entry, in bounds.
// TestChildViewStartsWithTask: EventSessionStarted for a linked call ->
// child timeline[0] is notice "Subagent session main-sub-1", [1] is the task.
// TestReturnedEntryAppended: parent EventToolResult for the linked call ->
// child's last entry is ToolName "returned" with the result text.
```

- [ ] **Step 2: Run to verify they fail.** Run: `go test ./gohome/internal/tui/ -run 'TestEnterOpensChild|TestLeftGoesBack|TestEscInChild|TestViewsKeepOwnPosition|TestRestoreAfterResize|TestChildViewStartsWithTask|TestReturnedEntryAppended'`.

- [ ] **Step 3: Implement** the items listed under Files.

- [ ] **Step 4: Run, snapshots, flowchart.** Same commands as Task 7. Expected: PASS.

- [ ] **Step 5: Commit** `feat(tui): Enter opens a subagent, Left goes back, per-view position`

---

### Task 9: Top strip

**Files:**
- Modify: `gohome/internal/tui/strip.go` (`sessionStrip`)
- Modify: every use of the `stripHeight` const (find with `grep -n stripHeight gohome/internal/tui/*.go`): replace with `m.stripHeight()`
- Test: `gohome/internal/tui/strip_test.go`, snapshots

**Interfaces:**
- Consumes: `subagentStateOf` (Task 6), `SessionView.Task` (Task 8).
- Produces: `func (m *Model) stripHeight() int` (0 when `len(m.order) <= 1`, else 1), `func (m *Model) sessionStrip(width int) string`, `func chipLabel(task string) string` (first line, sanitized, cut to 24 columns with `…`).

Content, left to right:
1. `Session:` plus a `main` chip.
2. A chip for each running child session (`◐ <chipLabel>`).
3. A display-only chip for each waiting call in the main timeline (`○ <chipLabel>`). These can't be focused.
4. If any finished children exist, the tile. It reads `Subagent sessions (N)`. When a finished child is focused, it reads `Subagent sessions i/N: <chipLabel>` in the focused style, where i is that child's place among the finished ones in `m.order`.

If the chips don't fit, show as many as fit and then `+N more`, keeping room for the tile. The result is always cut to `width`. ctrl+←/→ still cycle all of `m.order`.

- [ ] **Step 1: Write the failing tests**

```go
// TestStripHiddenWithoutSubagents: one session -> stripHeight()==0 and the
// View has no "Session:" line.
// TestStripActiveAndTile: one running, one waiting, two finished ->
// "Session:  main   ◐ Review guard rules   ○ Write tests   Subagent sessions (2)"
// (exact spacing per chip padding; assert by substring order).
// TestStripFocusedFinishedChild: focus finished child 2 of 2 -> contains
// "Subagent sessions 2/2: Investigate the auth flow".
// TestStripOverflow: 10 running-or-waiting at width 60 -> ends with
// "+N more" (N correct) before the tile; VisualWidth <= 60.
// TestStripNarrowCJK: width 40, CJK task labels -> VisualWidth <= 40.
```

- [ ] **Step 2: Run to verify they fail.** Run: `go test ./gohome/internal/tui/ -run TestStrip`.

- [ ] **Step 3: Implement.**

- [ ] **Step 4: Run, snapshots, flowchart.** Expected: PASS.

- [ ] **Step 5: Commit** `feat(tui): strip shows active subagents and folds finished ones`

---

### Task 10: Agent events for tool start and retry

**Files:**
- Modify: `gohome/internal/agent/events.go` (new kinds and fields)
- Modify: `gohome/internal/agent/run.go` (`dispatchTool`: emit before `safeExecute`)
- Modify: `gohome/internal/agent/retry.go` (`retryNotice`: also emit `EventRetrying`)
- Check: `gohome/internal/headless/` handles the two new kinds. Skip them, or write them as JSONL like other events, following what it does for `EventSending`.
- Test: `gohome/internal/agent/` (existing run and retry tests)
- Flowchart: add nodes covering `agent-event:tool_started` and `agent-event:retrying` (`TestFlowchartCoverage` fails until they exist).

**Interfaces:**
- Produces:
  - `EventToolStarted EventKind = "tool_started"`: carries `ToolCallID`, `ToolName`, `InputJSON`. Emitted after the guard allows the call, right before the tool runs.
  - `EventRetrying EventKind = "retrying"`: new `Event` fields `RetryAttempt int \`json:"retryAttempt,omitempty"\``, `RetryMax int \`json:"retryMax,omitempty"\``, `RetryDelay time.Duration \`json:"retryDelay,omitempty"\``, with the reason in `ErrMessage`. Same values as `common.RetryInfo`. A negative `MaxRetries` is passed as is.

- [ ] **Step 1: Write the failing tests**

```go
// TestToolStartedEmittedAfterApproval: an allowed shell call emits
// tool_started (with ToolCallID) before tool_result; a denied call emits no
// tool_started.
// TestRetryEmitsRetrying: OnRetry with {Retry:2, MaxRetries:5, Delay:4s,
// Err:"http 503"} emits both the existing notice and EventRetrying with
// those values.
```

- [ ] **Step 2: Run to verify they fail.** Run: `go test ./gohome/internal/agent/`.

- [ ] **Step 3: Implement.** The retry change must not add any new re-send path. It only reports the retries the existing policy already makes (see the ADR rule on never re-sending while the server may still be working).

- [ ] **Step 4: Run.** Run: `go test ./gohome/... && go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`. Expected: PASS.

- [ ] **Step 5: Commit** `feat(agent): emit tool_started and retrying events`

---

### Task 11: Spinner with per-session activity

**Files:**
- Create: `gohome/internal/tui/activity.go`
- Modify: `gohome/internal/tui/model_agent.go` (replace the spinner `SetMessage` switch at `:271-305` with activity updates on the event's session; the spinner start, stop and tick logic stays)
- Modify: `gohome/internal/tui/model.go` (`SessionView.activity activity`; before rendering, set the spinner message from `m.spinnerText(time.Now())`)
- Test: `gohome/internal/tui/activity_test.go`, `spinner_test.go`, snapshots
- Flowchart: update the spinner nodes. The compaction ADR line changes from `Compacting...` to `Compacting · <elapsed>`.

**Interfaces:**
- Consumes: `EventToolStarted`, `EventRetrying` (Task 10), `subagentStateOf` (Task 6), `SessionView.Task/StartedAt` (Tasks 5, 8).
- Produces:

```go
type activity struct {
	Label      string        // "Sending" | "Thinking" | "Generating" | "Running <tool>: <arg>" | "Retrying" | "Compacting"
	Since      time.Time     // start of the current step
	SentAt     time.Time     // last EventSending
	FirstToken time.Duration // time to first token of the current reply; 0 until known
	RetryN     int
	RetryMax   int
	RetryAt    time.Time
	RetryErr   string
}
func (a *activity) apply(ev agent.Event, now time.Time)
func formatActivity(a activity, now time.Time) string
func (m *Model) spinnerText(now time.Time) string
```

Rules:
- `apply` handles each event as follows:
  - Sending: sets Label, Since, SentAt and clears FirstToken.
  - The first thinking or token delta after Sending: sets FirstToken to `now - SentAt`.
  - A delta: switches the Label to Thinking or Generating. Since resets only when the Label changes.
  - ToolStarted: `Running <tool>: <arg>` from `extractToolArg`. For tools with no arg it is `Running <tool>`.
  - Retrying: sets the retry fields.
  - Compacting: `Compacting`.
- `formatActivity`:
  - Normally `<Label> · <elapsed>`, with elapsed from `formatDuration(now - Since)`.
  - Generating or Thinking with `FirstToken > 0`: append ` · first token <formatDuration(FirstToken)>`.
  - Retrying: `Retrying (<n>/<max>) in <remaining> · <err first line>`. Use `Retrying (<n>) in …` when max < 0, and floor remaining at 0.
- `spinnerText`:
  - Focused view is a running child: format that child's activity.
  - Focused view is main and one of its children is running: `Subagent <i>/<n>: <chipLabel(task)> · <elapsed since child StartedAt>`. Here n is the subagent entries in the contiguous block of tool entries holding the running one, and i is its 1-based place in that block.
  - Otherwise: the main session's activity.
  - The existing `(Esc Esc to cancel)` suffix is unchanged.

- [ ] **Step 1: Write the failing tests**

```go
// TestFormatActivity: table with a fixed now:
//   Sending since 3.2s           -> "Sending · 3.2s"   (match formatDuration output)
//   Generating since 22s, FT 1.1s -> "Generating · 22s · first token 1.1s"
//   Running shell: go test ./... since 64s -> "Running shell: go test ./... · 1m04s"
//   Retrying 2/5, RetryAt now+4s, err "503 Service Unavailable" -> "Retrying (2/5) in 4s · 503 Service Unavailable"
//   Compacting since 8s -> "Compacting · 8s"
// TestActivityFirstTokenMeasuredFromSending: Sending at t0, token delta at
// t0+1.1s -> FirstToken == 1.1s; second delta does not change it.
// TestChildEventsDoNotChangeMainSpinner: main focused, child emits
// EventToolStarted -> main view spinner text is "Subagent 1/1: ..." and does
// not contain the child's tool.
// TestSpinnerShowsSubagentIndex: block of 3 subagent calls, second running ->
// "Subagent 2/3: Review guard rules".
```

- [ ] **Step 2: Run to verify they fail.** Run: `go test ./gohome/internal/tui/ -run 'TestFormatActivity|TestActivityFirstToken|TestChildEventsDoNotChange|TestSpinnerShowsSubagentIndex'`.

- [ ] **Step 3: Implement.**

- [ ] **Step 4: Run, snapshots, flowchart.** Expected: PASS.

- [ ] **Step 5: Commit** `feat(tui): spinner shows step, elapsed time, first token, retries`

---

### Task 12: Small items 70, 80, 99

**Files:**
- Modify: `gohome/internal/tui/session_browser.go` (delete confirm line)
- Modify: `gohome/internal/tui/chat.go` (tool preview and expanded output wrapping)
- Modify: `gohome/internal/tui/model_slash.go` (`/new` and `/resume` handlers), `gohome/internal/tui/model_agent.go` (`EventToolResult`)
- Test: `session_browser_test.go`, `chat_tool_test.go`, `tui_test.go`

**Interfaces:**
- Produces:
  - `func wrapKeepIndent(s string, width int) []string` in `chat.go`. It wraps like `WrapText` but keeps the line's leading whitespace after `expandTabs`.
  - `const maxDisplayToolOutput = 64 * 1024`
  - `func capToolOutput(s string) string`: keeps the first and last 32 KiB, with the line `… <N> bytes not shown …` between them. Strings under the cap are returned unchanged.
  - `func (m *Model) dropOtherSessions(keep string)`

- [ ] **Step 1: Write the failing tests**

```go
// TestDeleteConfirmFitsWidth (70): 40-column title at width 50 -> every
// rendered line VisualWidth <= 50.
// TestPreviewKeepsIndent (80): result "func main() {\n\tprintln(\"new\")\n}"
// collapsed preview contains "    println(\"new\")"; expanded too.
// TestCapToolOutput (99): 200 KiB input -> len <= 64 KiB + marker line,
// starts with the input's first 32 KiB, ends with its last 32 KiB; a 1 KiB
// input is unchanged.
// TestNewDropsChildViews (99, Review Focus 4): focused child view, "/new" ->
// only the new main session remains in m.sessions/m.order, childToParent is
// empty, m.focused == m.mainID, View() does not panic. Same for /resume.
```

- [ ] **Step 2: Run to verify they fail.** Run: `go test ./gohome/internal/tui/ -run 'TestDeleteConfirmFitsWidth|TestPreviewKeepsIndent|TestCapToolOutput|TestNewDropsChildViews'`.

- [ ] **Step 3: Implement.** Apply `capToolOutput` to the displayed `ToolResult` only. The agent history is not changed.

- [ ] **Step 4: Run.** Run: `go test ./gohome/...`. Expected: PASS.

- [ ] **Step 5: Commit** `fix(tui): fit delete confirm, keep preview indent, trim display state`

---

### Task 13: Docs and records

**Files:**
- Modify: `docs/ADR.md`:
  - ADR-009: the main view shows the task and state, and the ID moves to the child view.
  - The compaction spinner line.
  - A new ADR recording that mouse capture is always on, Enter opens a subagent and Left goes back, Esc is for cancelling only, there are no live token estimates, and token counts include cache tokens.
- Modify: `docs/FOLLOWUP_TASKS.md`: remove 70, 80, 82, 93, 99 and 111 as done. Keep 54-57, 56 and 98.
- Modify: `docs/TODO`: replace the "Set aside: UI" block with what is left (Bubble Tea v2 migration next; 54, 55, 56, 98).
- Modify: `README.md`: keys (Enter, Left), the subagent line, the strip, and the spinner states.

- [ ] **Step 1:** Make the edits.
- [ ] **Step 2:** Run `go test ./gohome/... && go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart && git status`. Expected: PASS, with no stale generated files.
- [ ] **Step 3: Live check.** Use the `gohome-full-test` skill against a local endpoint (never a public cloud API). Run one prompt that starts 3 subagents. Check:
  - the subagent lines
  - Enter into a child and Left back
  - the strip
  - the spinner states
  - scrolling while a reply streams in

  Record the results in `docs/reviews/`.
- [ ] **Step 4: Commit** `docs: record UI refresh decisions and update TODO`
