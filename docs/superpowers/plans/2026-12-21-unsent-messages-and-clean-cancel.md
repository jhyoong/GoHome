# Edit Unsent Messages and Clean Cancel Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** During a run, one Esc puts every unsent message back in the editor; a TUI cancel of a run in which no tool ran removes the user message from history, session file and screen, and puts it back in the editor.

**Architecture:** The agent records where each run's user message starts (history length, session file length, size mark, text). A TUI cancel uses `context.WithCancelCause(agent.ErrUserCancel)`; on such a cancel, if no tool ran, no compaction ran and no steer was delivered, the agent cuts history and file back and emits `EventRewound`. The TUI cuts its timeline back to the last user entry and restores the text. The Esc pull-back is TUI-only.

**Tech Stack:** Go 1.26, Bubble Tea v2, existing `session.Writer` goroutine.

**Spec:** `docs/superpowers/specs/2026-12-21-unsent-messages-and-clean-cancel-design.md`

## Global Constraints

- Headless mode never cuts: only a cancel whose cause is `agent.ErrUserCancel` (sent only by `inputLoop.cancelRun`, which only the TUI calls) can cut.
- A run in which any tool was executed (guard allowed it and `EventToolStarted` was emitted), a compaction ran, or a steer was delivered is never cut; it gets `[Cancelled by the user]` as today (ADR-027).
- Restored text order in the editor: the cut user message, then the pending steer, then queued messages in order, then text already in the editor, one per line (`restoreToEditor` prepends).
- Session file: no new event type; a cut truncates the file to its length before the user message.
- Tests: `go test ./gohome/...`, `go vet ./gohome/...`, `golangci-lint run ./gohome/...` must pass; regenerate `docs/design/` when flowchart nodes change.

## Review Focus

1. **Pending steer already taken by the agent, no queue.** Esc must not loop forever on "nothing pulled": it pulls nothing and falls through to the normal Esc Esc cancel arming. Test in Task 4.
2. **Cut after `markCancelled` already ran in `Turn`.** Turn's cancel path and Run's deferred cancel path both reach the cancel end; the second call must do nothing (no marker appended, no second `EventRewound`). Test in Task 2.
3. **Cancel while an approval prompt is open.** The tool call was asked for but never executed: the run is cut. Test in Task 2.
4. **Subagent context shares the cancel cause.** A child agent never called `AddUserMessage`, so it has no mark and must keep ADR-027 behaviour; the parent is blocked anyway because the `subagent` tool started. Covered by the `mark.set` guard; test in Task 2.
5. **Size mark after a cut.** A turn that ended before the cancel (tool calls asked, approval pending) updated `sizeMark`; the cut restores the mark saved at the start, so the next pre-turn estimate is not inflated. Test in Task 2.

---

### Task 1: Writer length and truncate requests

**Files:**
- Modify: `gohome/internal/session/writer.go`
- Test: `gohome/internal/session/writer_test.go`

**Interfaces:**
- Produces: `func (w *Writer) Len() int64` — waits until every event emitted before it is written, returns the file size; returns -1 after `Close` or when the size cannot be read. `func (w *Writer) Truncate(n int64)` — queued: after every earlier event is written, truncates the file to n bytes (error goes to `Err()`); dropped after `Close` like `Emit`.

- [ ] **Step 1: Write the failing tests**

```go
func TestWriterLenAndTruncate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	w, err := OpenWriter(path)
	// require no error
	w.Emit(UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "a"}}})
	n := w.Len()                     // n > 0: the first line is written before Len returns
	w.Emit(UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "b"}}})
	w.Emit(AssistantMessage{Content: []common.Block{{Kind: common.BlockText, Text: "c"}}})
	w.Truncate(n)
	w.Emit(UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "d"}}})
	// Close; the file holds exactly two lines: the "a" message then the "d" message.
	// w.Err() == nil
}

func TestWriterLenAfterClose(t *testing.T) {
	// OpenWriter, Close, then Len() == -1; Truncate(0) does not panic.
}
```

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./gohome/internal/session/ -run 'TestWriterLen'`
Expected: FAIL, `w.Len undefined`.

- [ ] **Step 3: Implement `Len` and `Truncate`**

Two unexported request types sent on `w.ch` (`lenReq{reply chan int64}`, `truncateReq{n int64}`); `run()` handles them with a type switch before `EncodeEvent`. `Len` sends under `w.mu.RLock` like `Emit`, returns -1 when closed, else waits on `reply` (size from `w.f.Stat()`, -1 on error). `Truncate` uses `w.f.Truncate(n)`; the file is `O_APPEND`, so later writes land at the new end.

- [ ] **Step 4: Run tests**

Run: `go test -race ./gohome/internal/session/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/session/writer.go gohome/internal/session/writer_test.go
git commit -m "feat(session): writer length and truncate requests"
```

---

### Task 2: Agent cuts a user-cancelled run in which no tool ran

**Files:**
- Modify: `gohome/internal/agent/events.go`, `gohome/internal/agent/run.go`, `gohome/internal/agent/turn.go`, `gohome/internal/agent/compact.go`, `gohome/internal/agent/agent.go`
- Create: `gohome/internal/agent/cut_test.go`
- Modify: `docs/ADR.md`

**Interfaces:**
- Consumes: `(*session.Writer).Len() int64`, `(*session.Writer).Truncate(n int64)` (Task 1).
- Produces:
  - `var ErrUserCancel = errors.New("cancelled by the user")` in `events.go` (or `errors.go`).
  - `EventRewound EventKind = "rewound"`, and `Event.RewoundText string` (`json:"rewoundText,omitempty"`): the text of the removed user message.
  - Agent field `mark runMark` with `runMark{set, blocked, cut bool; histLen int; fileLen int64; size sizeMark; text string}`.
  - `func (a *Agent) endCancelled(ctx context.Context, sess *session.Session, partial string)` — replaces both `markCancelled` calls (Turn's `cancelled` closure and Run's deferred check).
  - `func (a *Agent) cutRun(sess *session.Session)`.

- [ ] **Step 1: Write the failing tests in `cut_test.go`**

Use `newTestAgentWithGuard` (session file at `filepath.Join(sess.CWD(), "session.jsonl")`) and a ctx from `context.WithCancelCause`; cancel with `cancel(ErrUserCancel)`.

```go
// TestCut_CancelDuringReply: a turn streams "partial" then blocks (llmtest.Blocking
// or a client that waits on ctx); a.AddUserMessage(sess, UserInput{Text: "hello"});
// cancel(ErrUserCancel) during the stream; a.Run returns.
// Want: len(sess.History) == 0; exactly one EventRewound with RewoundText "hello";
// no EventRewound duplicates; session file (after closing the writer) has no
// user_message and no assistant_message lines.

// TestCut_PlainCancelKeepsMarker: same, but cancel() with no cause.
// Want: history = [user "hello", assistant ending in "[Cancelled by the user]"]; no EventRewound.

// TestCut_NotAfterToolRan: turn 1 asks for a whitelisted cancellingTool whose
// cancel is the cause-cancel (cancel(ErrUserCancel)).
// Want: no EventRewound; history ends with the cancel marker or tool results as today.

// TestCut_ApprovalPending: turn 1 asks for a non-whitelisted tool; the
// fakeRecorder approvalFunc calls cancel(ErrUserCancel) and returns ctx.Err().
// Want: len(sess.History) == 0, one EventRewound; tool never executed.

// TestCut_NotAfterSteerOrCompaction: set a.mark.blocked via a delivered steer
// (fe.steerCh holds "more" before a no-tool turn, second turn blocks and is
// cause-cancelled). Want: no EventRewound.

// TestCut_RestoresSizeMark: in TestCut_ApprovalPending, a.sizeMark before
// AddUserMessage equals a.sizeMark after the cut.

// TestCut_ChildWithoutMarkKeepsMarker: an Agent that never had AddUserMessage
// called (history seeded via appendUserMessage), Run cause-cancelled:
// history ends with the cancel marker; no EventRewound.
```

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./gohome/internal/agent/ -run TestCut`
Expected: FAIL to compile (`ErrUserCancel`, `EventRewound` undefined).

- [ ] **Step 3: Implement**

- `AddUserMessage`: before `addUserMessage`, set `a.mark = runMark{set: true, histLen: len(sess.History), fileLen: -1 or writer.Len(), size: a.sizeMark, text: in.Text}`. `deliverSteer` uses `addUserMessage` directly and must not reset the mark.
- Set `a.mark.blocked = true` at: the `EventToolStarted` emit in `dispatchTool` (`run.go`), the `a.sizeMark = sizeMark{}` line in `compact()` after a successful compaction, and `deliverSteer`.
- `endCancelled`: return if `a.mark.cut`; if `context.Cause(ctx) == ErrUserCancel && a.mark.set && !a.mark.blocked` call `cutRun`, else `markCancelled(sess, partial)`.
- `cutRun`: `sess.History = sess.History[:a.mark.histLen]`; if `fileLen >= 0` and writer not nil, `Truncate(fileLen)`; `a.sizeMark = a.mark.size`; `a.mark.cut = true`; emit `EventRewound{RewoundText: a.mark.text}`.
- Run's deferred block becomes `if ctx.Err() != nil { a.endCancelled(ctx, sess, "") }`; Turn's `cancelled` closure calls `a.endCancelled(ctx, sess, partial.String())`.

- [ ] **Step 4: Run tests**

Run: `go test -race ./gohome/internal/agent/`
Expected: PASS, including the existing `cancel_test.go` tests (they cancel without a cause).

- [ ] **Step 5: Add ADR-028 to `docs/ADR.md`**

"A TUI cancel before any tool runs removes the request" — Context: ADR-027 keeps a cancelled request even when nothing happened; Decision: the four conditions from Global Constraints, the file truncate, `rewound` event, headless unchanged; Consequences: the screen and file look as if the message was never sent, image copies stay. Add "Amended by ADR-028" to ADR-027's header, and to ADR-003's cancel bullet add: "During a run, one Esc puts the pending and queued messages back into the editor without cancelling."

- [ ] **Step 6: Commit**

```bash
git add gohome/internal/agent docs/ADR.md
git commit -m "feat(agent): cut a user-cancelled run in which no tool ran"
```

---

### Task 3: The input loop cancels with the user cause

**Files:**
- Modify: `gohome/cmd/gohome/loop.go`
- Modify: `gohome/cmd/gohome/loop_test.go`

**Interfaces:**
- Consumes: `agent.ErrUserCancel` (Task 2).
- Produces: `inputLoop.cancel` is a `context.CancelCauseFunc`; `cancelRun()` calls it with `agent.ErrUserCancel`.

- [ ] **Step 1: Update the test**

`TestRunLoop_CancelDuringImageAttach` now expects the cut: `len(l.sess.History) == 0`, `fe.count(agent.EventRewound) == 1`, model called 0 times. Rename it `TestRunLoop_CancelDuringImageAttachCuts` and update its comment.

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./gohome/cmd/gohome/ -run TestRunLoop_CancelDuringImageAttach`
Expected: FAIL, history has 2 messages.

- [ ] **Step 3: Implement**

`runOnce`: `runCtx, cancel := context.WithCancelCause(ctx)`; deferred `cancel(nil)`. `setCancel`/`cancelRun` take and call the cause func.

- [ ] **Step 4: Run tests**

Run: `go test -race ./gohome/cmd/gohome/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add gohome/cmd/gohome/loop.go gohome/cmd/gohome/loop_test.go
git commit -m "feat(loop): TUI cancel carries the user-cancel cause"
```

---

### Task 4: TUI handles `rewound`

**Files:**
- Modify: `gohome/internal/tui/model_agent.go`
- Create: `gohome/internal/tui/rewound_test.go`
- Modify: `gohome/internal/tui/flowchart_nodes_agent_test.go`, `gohome/internal/tui/flowchart_coverage_test.go` (event count, if the count check fails)
- Regenerate: `docs/design/`

**Interfaces:**
- Consumes: `agent.EventRewound`, `Event.RewoundText` (Task 2).
- Produces: `func (m *Model) onRewound(sv *SessionView, ev agent.Event)`; status text constant `rewoundMsg = "Cancelled. Your message is back in the editor"`.

- [ ] **Step 1: Write the failing test**

```go
// TestRewoundCutsTimelineAndRestoresMessage: startStreaming (steer_pending_test.go),
// type "fix it" + Enter (becomes PendingSteer), then "/cancel" + Enter (cancelRun: "fix it" in
// editor, "Cancelled." notice; /cancel, not Esc Esc, because Task 5 makes the first Esc a pull-back), then Update(EventRewound{RewoundText: "do the task"}).
// Want: main timeline has no KindUser "do the task", no assistant "part one", no
// "Cancelled." notice (len equals the length before the prompt was sent);
// m.editor.Value() == "do the task\nfix it"; m.statusMsg == rewoundMsg.
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./gohome/internal/tui/ -run TestRewound`
Expected: FAIL, timeline still holds the entries.

- [ ] **Step 3: Implement**

`case agent.EventRewound: m.onRewound(sv, ev)`. `onRewound`: find the last `KindUser` entry in `sv.Timeline`, cut the timeline to before it (nothing when none), clamp `m.cursor` to `len(sv.Timeline)-1`, `m.restoreToEditor(ev.RewoundText)`, set `m.statusMsg = rewoundMsg`. `afterAgentEvent` already rebuilds the view; if it does not after a shrink, call `m.rebuildViewport()`.

- [ ] **Step 4: Add the flowchart node**

In `flowchart_nodes_agent_test.go`: node `{ID: "r_cancel_cut", Area: "agent_loop", Label: "TUI cancel, no tool, compaction or steer in this run: remove the user message from history and session file, emit rewound; TUI removes it from the chat and puts it back in the editor", Anchor: "internal/agent.(*Agent).cutRun", Covers: []string{"agent-event:rewound"}}`. Edges: `{"r_cancelled", "r_cancel_cut", "TUI cancel, nothing run"}`, `{"r_cancel_cut", "r_done", ""}`. Change edge label `"no reply yet"` on `r_cancelled → r_cancel_mark` to `"no reply yet, something ran"`.

- [ ] **Step 5: Run tests and regenerate**

Run: `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart && go test -race ./gohome/internal/tui/`
Expected: PASS; `docs/design/flowchart.html` changed.

- [ ] **Step 6: Commit**

```bash
git add gohome/internal/tui docs/design
git commit -m "feat(tui): remove a cut message from the chat and restore it"
```

---

### Task 5: Esc pulls back unsent messages

**Files:**
- Modify: `gohome/internal/tui/model_keys.go`, `gohome/internal/tui/model.go` (`drainSteer`), `gohome/internal/tui/help.go`
- Create: `gohome/internal/tui/pullback_test.go`
- Modify: `gohome/internal/tui/flowchart_nodes_app_test.go`; snapshot goldens if the help overlay snapshot changes (`-update`)
- Regenerate: `docs/design/`

**Interfaces:**
- Produces: `func (m *Model) pullBackUnsent() bool` in `model_keys.go` — reports whether anything was put back. `drainSteer(ch chan string) string` now returns the text it took ("" when none; existing callers ignore it). Status constants: `unsentBackMsg = "Unsent messages are back in the editor"`, `unsentBackSteerTakenMsg = "Queued messages are back in the editor; the model already has the pending one"`.

- [ ] **Step 1: Write the failing tests**

```go
// TestEscPullsBackPendingAndQueued: startStreaming; type "a"+Enter (pending);
// type "b"+Enter, "c"+Enter (queued); type "draft" (not sent); Esc once.
// Want: m.editor.Value() == "a\nb\nc\ndraft"; main.PendingSteer == ""; len(m.pendingMessages) == 0;
// steer channel empty; run still active; m.statusMsg == unsentBackMsg;
// view has no "Pending:" or "Queued:"; m.lastEsc.IsZero().

// TestEscAfterPullBackArmsCancel: after the pull back, Esc once more:
// run still active, statusMsg "Press Esc again to cancel".

// TestEscSteerAlreadyTaken: pending "a" sent, then test drains m.steerCh itself
// (agent took it); queue "b"; Esc. Want: editor "b"; PendingSteer still "a";
// statusMsg == unsentBackSteerTakenMsg.

// TestEscSteerTakenNothingElse: pending "a", test drains m.steerCh; Esc.
// Want: editor unchanged, PendingSteer "a", statusMsg "Press Esc again to cancel".

// TestEscPullsBackChildSteer: as routing_test.go TestEnterInRunningChildViewSteersChild,
// child view focused, steer sent on m.childSteerCh; Esc. Want: text in editor,
// child sv.PendingSteer == "", childSteerCh empty.
```

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./gohome/internal/tui/ -run TestEsc`
Expected: FAIL, Esc arms cancel instead.

- [ ] **Step 3: Implement**

In `handleNormalKey`, after the file-popup rule and before the cancel rule: `if key == "esc" && m.spinner.Active() && m.pullBackUnsent() { m.lastEsc = time.Time{}; return m, nil }`. `pullBackUnsent`: focused view `sv := m.sessions[m.focused]`; channel is `m.childSteerCh` when `sv.Depth > 0`, else `m.steerCh`; if `sv.PendingSteer != ""`, `drainSteer(ch)` — a non-empty result means pulled (clear `PendingSteer`), empty means the agent has it. Take all of `m.pendingMessages`. Nothing pulled → return false. Else `m.restoreToEditor(steer?, queued...)`, set the status constant (taken variant when the steer stayed), return true.

Help (`help.go`, the running-keys block): add `"  Esc           Put unsent messages back in the editor"` above `Esc Esc`.

- [ ] **Step 4: Add the flowchart node**

In `flowchart_nodes_app_test.go`: `{ID: "ui_esc_pullback", Area: "user_input", Label: "Esc while running with Pending or Queued messages: put them back in the editor (a pending message the model already took stays); the next Esc starts Esc Esc", Anchor: "internal/tui.(*Model).pullBackUnsent"}`; edge `{"ui_esc_pullback", "ui_escesc", "next Esc"}`, and `{"ui_editor", "ui_esc_pullback", "Esc, unsent messages"}` (the existing `{"ui_editor", "ui_escesc", "Esc Esc"}` stays).

- [ ] **Step 5: Run everything and regenerate**

Run: `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart && go test ./gohome/internal/tui/ -run TestSnapshots -update && go test -race ./gohome/... && go vet ./gohome/... && golangci-lint run ./gohome/...`
Expected: all PASS; review the snapshot diff (only the help text line changes).

- [ ] **Step 6: Commit**

```bash
git add gohome/internal/tui docs/design
git commit -m "feat(tui): Esc puts unsent messages back in the editor"
```
