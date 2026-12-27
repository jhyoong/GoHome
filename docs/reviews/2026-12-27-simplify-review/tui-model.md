# Area: tui-model

Scope: the Model, key, slash, submit, viewer, background and frontend files of `gohome/internal/tui` with their tests, at `be8bada8`. Paths are relative to `gohome/internal/tui`.

## 1. Summary

- Seven production findings, all tried together in one scratch copy: **-209 production lines** (measured in total; the lines per finding are estimates from the diff).
- Test merges and removals, also tried: **-709 test lines** (measured, helper moves and the fake-time change included). Coverage of the package went from 96.5% to 96.7%, measured after the merges and before the fake-time change.
- The package tests take 18.6 to 19.9 s instead of 24.4 to 26.3 s (three runs each, one after the other). This comes from TM-T2.
- Golden files are unchanged. `docs/design/flowchart.html` changes in one anchor name. `golangci-lint` reports 0 issues for the package, `go vet` passes for darwin, linux, windows and `-tags e2e`, and the package passes with `-race`.
- One bug found and confirmed with a test (TM-B1): after a parked call, Ctrl+C at a later prompt can close gohome.

How "same behaviour" was checked:

- The old package was placed next to the new one, and both got the same 1,500 random sessions (keys, typed commands, agent events, `/new`, `/resume`, the viewer, fake time). Every frame was equal.
- The generator was limited to event orders the agent can produce: a subagent starts under an open call of the live main session and then sends "sending", and `/new` returns an unused ID. Before that, it showed the difference named in TM2, and small differences in how soon a subagent line is refreshed.
- Approval and question prompts were not in the random sessions. They are covered by the package tests only.
- 30 mutations were run against the changed tests. 28 were caught. The other two led to two added checks, and are caught now.

Scratch files (all under `<scratch>`): trial copy `tui-model`, full diff `tui-model-out/tui-model-trial.diff`, comparison test `tui-model-cmp/repo/gohome/internal/tuicmp`, mutations `tui-model-out/mut.py` and `mut.txt`.

Overlap: TM2 and TR-T1 (tui-render) both change `spinner_test.go`; TM2 replaces the whole file. TM3 and TR2 both touch `model_keys.go`. TM5 and the start notices in the cmd report both touch `runTUI`; they fit together.

## 2. Findings

### TM1. The model tracks a parent per subagent, but the parent is always the main session

- **Where:** `Model.childToParent` (`model.go:148`), `SessionView.Title` (:115), `focusParent` (`focus.go:34`), `linkChild`, `linkedToCall`, `linkChildTo` (`model_agent.go:367-425`), `childStripState` (`strip.go:98`), `focusedChildRunning` (`subagent_line.go:99`), and the `parentID` parameter of `subagentStateOf`, `isLatestLinkedEntry` and `subagentInfoFor`.
- **Needless:** a subagent cannot start another one (`agent/spawn.go:22` refuses it, and `newChildAgent` removes the tool). So the map only ever holds the main ID, and every lookup of "the parent" ends at the main session. `Title` is always the session ID, so its one reader (`strip.go:124`) never uses it.
- **Change:** drop the map, the field and the parameter. Read `m.mainSession()`. Left goes to `m.mainID`. `linkChild` becomes two calls of `openSubagentCall`.
- **Lines:** about -37.
- **Same behaviour:** an unlinked subagent still falls back to its own running flag, because no call in the main timeline names it.
- **Risk:** low. **Flowchart:** node `s_back` anchors `focusParent`; it moves to `handleTimelineKey`, and `docs/design` needs a regeneration. **Verify:** `subagent_*_test`, `resume_*_test`, `strip_*_test`. **Tried.**

### TM2. The spinner keeps a second copy of the run state

- **Where:** `spinner.go` `SpinnerComponent`, `run_state.go:22-41`, `belowChat` (`model.go:733`), `spinnerTickMsg` in `update`.
- **Needless:** `spinner.active` is true exactly when `m.run == runRunning`: all three writers of `m.run` also start or stop the spinner. The message and the hint flag are set again on every frame. The spinner text was also worked out when no run is active, which walks the main timeline.
- **Change:** keep one `spinnerFrame int` on the Model and one function `renderSpinner(frame, msg, cancellable, width) string`. Draw it only when `m.run == runRunning`.
- **Lines:** about -48.
- **Behaviour:** the same, with one tiny exception. In the view of a subagent that has started but has not sent its first request, the old code showed the last text again, without a moving time. The new code shows the text of the main session, up to date.
- **Risk:** low. **Verify:** `run_state_test`, `activity_test`, `TestPrompt_HidesSpinnerCancelHint`, golden files. **Tried.**

### TM3. Guards for a focused or main session that does not exist

- **Where:** `rebuildViewport`, `clampCursor`, `render`, `belowChat` (`model.go`), `saveView` (`focus.go`), `editorHidden`, `handleTimelineKey`, `selectedEntry`, `moveCursor`, `pullBackUnsent` (`model_keys.go`), `statusBar`, `spinnerText`, `runningSubagentText`, `waitingCalls`, `refreshSubagentInfo`, `contextNotice`, `/tokens`. 15 lookups of `m.sessions[m.focused]` and 5 of `m.sessions[m.mainID]`.
- **Needless:** both always exist. `New` creates the main view, `dropOtherSessions` keeps it, and `setFocus`, `showView` and `focusLastEntry` only take an ID that has a view. `submitText` already relies on this.
- **Change:** `focusedSession()` next to the existing `mainSession()`, without nil checks. `clampCursor` becomes one line. The hand-written "is this a subagent call" test (7 places) uses the existing `isSubagentCall`.
- **Lines:** about -40.
- **Risk:** low. A future break of the rule would panic instead of drawing nothing. **Verify:** package tests. **Tried.**

### TM4. Session loading for `/resume`, start-up and the viewer repeats steps

- **Where:** `ShowResumed`, `LoadResumedSession`, `SetSessionUsage`, `dropOtherSessions`, `focusLastEntry` (`model_slash.go:288-410`), `loadViewer`, `reloadViewer`, `viewer.ended` (`viewer.go`).
- **Repeated or needless:**
  - The end of `dropOtherSessions` is a copy of `focusLastEntry`.
  - `LoadResumedSession` has one production caller, and `SetSessionUsage` has two that always mean the main session.
  - `reloadViewer` copies every `SessionView` to keep the old state. It can set the old map aside instead.
  - `viewer.ended` and `Model.detached` both mean "ignore all messages, gohome is closing".
- **Change:** `dropOtherSessions` calls `focusLastEntry`. The two callers set `m.mainSession().Usage`. `LoadResumedSession` moves to `export_test.go`. One flag, `Model.leaving`, replaces the two.
- **Earlier decision:** the 2026-12-15 review left `SetSessionUsage` alone because about 24 test call sites would change. With the helper in `export_test.go` only four lines in three test files change.
- **Lines:** about -26 production.
- **Risk:** low. **Verify:** `viewer_test`, `viewer_place_test`, `resume_*_test`, `session_swap_test`. **Tried.**

### TM5. Adding a notice is written out about ten times

- **Where:** `cancelRunWith`, `AddTimelineEntry` (`model.go`), `handleAgentEvent` (denied, compacted, notice), `onToolResult`, `onError` (`model_agent.go`), `loadSessionViews`, `SetTheme` (`band.go:50`), `addNotice` (`model_approval.go:183`), and four calls in `cmd/gohome/tui.go:71-81`.
- **Repeated:** `sv.Timeline = append(sv.Timeline, TimelineEntry{Kind: KindNotice, Text: sanitizeText(...)})`. `AddTimelineEntry` is only used for notices outside the tests, and `ShowNotice` already does that.
- **Change:** `func (sv *SessionView) addNotice(text string)`. The cmd package calls `m.ShowNotice(w)`. `AddTimelineEntry` moves to `export_test.go`. `SetTheme` keeps its scroll to the bottom.
- **Lines:** about -27 production.
- **Risk:** low. The fixed texts now also pass `sanitizeText`, which does not change them. **Tried.**

### TM6. Slash commands: near copies and repeated prefix checks

- **Where:** `slashSkills` (`model_slash.go:97`), `slashSystemPrompt` (:106), `completeSlash` (:259), `slashPalette` (:274), `NewHelpOverlay` and `NewTextOverlay` (`help_overlay.go`), and eight closures `func() { m.activeModal = nil }`.
- **Change:**
  - `showText(cmd string, text func() string)` for both commands.
  - `slashComplete` returns nothing for text without a leading "/", so its two callers do not check it.
  - `m.closeModal` in place of the closures.
  - No `maxH` parameter for the two overlays: `render` sets the height before every draw.
- **Lines:** about -20. **Risk:** low. The anchors `NewHelpOverlay` and `NewTextOverlay` keep their names. **Tried.**

### TM7. Small ones

- `update`, `handleKeyMsg`, `handleCtrlC` and `handleNormalKey` return `(tea.Model, tea.Cmd)`, but the model is always `m` and no caller reads it. Return `tea.Cmd`. This removes about 20 `return m, ...`.
- The mouse wheel case in `update` checks the button twice; one switch does it.
- `onRunDone` takes the session and also its ID.
- `Component` (`component.go`) is only used inside `Interactive`.
- **Lines:** about -11. **Risk:** low. **Tried.**

## 3. Tests

### TM-T1. Merges and removals (tried)

| Removed | Kept test, and what it asserts |
|---|---|
| `TestLoadResumedSession_LinksChildren`, `TestSlashResumeLoadsChildren`, `TestSlashResumeRestoresMainUsage` | `TestResumeDropsOldViews`: links, depth, read-only state and entry count of both children, focus, and now the usage |
| `TestNewDropsChildViews`, `TestNewDropsTheOldView` | `TestNewDropsOldViews`: only the new view is left, also after Ctrl+Right, and it takes a message |
| `_DeniedEntryNotLinked`, `_CompactedParent`, `_LinksByToolUseID`, `_ChildWithoutEntry`, `_LinksAllParentToolUseIDs`, `_RepeatedCallIDs`, `_DeniedCallTakesNoLink` (all `TestLoadResumedSession`) | one table, `TestLoadResumedSession_Links`, a row per case. Every row checks the links in order, that each child view is read-only, and the last entry of subagent 1 |
| `TestCancelRestoresUnsentMessages` | `TestUnsentMessagesReturnInWrittenOrder` "cancel": text with draft, empty queue, steer and channel. `TestCancelReturnsSteersInWrittenOrder`: at once, before the run ends |
| `TestRunDoneRestoresUnreadSteer`, `TestChildEndRestoresUnreadSteer` | `TestDenyStopRestoresUnreadSteer`: both messages come back and both channels are empty; it now also checks `PendingSteer` |
| `TestCancelCommandKeepsUnsentMessages` | `TestRewoundCutsTimelineAndRestoresMessage`: same steps, then the rewind |
| `TestBackgroundMenu_ChoicesCallCallback` | `TestBackgroundMenu_ApprovalArrivesWhileOpen`: every key gives its policy and quits, now also "no message passed on" |
| `TestBackgroundMenu_SlashOpensMenu` | `TestBackgroundMenu_Panel`: every row and the note; it now opens the menu with `/background` |
| `TestBackgroundMenu_PassesQueued` | `TestBackgroundMenu_TakesAnInputNotYetSent`: now with two queued messages joined, and the queue emptied |
| `TestPendingMessages_DrainCombines` | `TestDenyStopWithoutSteerSendsTheQueue`: one joined input, now also the user entry and the empty queue |
| `TestPendingMessages_RenderEmpty` | golden files without a queue |
| `TestEnterOpensChild` | `TestLeftGoesBack`: Enter on the call focuses the child |
| `TestFocusedDeltaStillRedraws` | `TestFocusedDeltaRedrawsAfterBackgroundDelta`: a focused delta is drawn and `renderPending` is false |
| `TestViewer_StoppingEndsWithTheRun` | `TestViewer_StopErrorOnlyWhileRunning` (late case): stopping, finished, then running again. `TestViewerPanelState`: the stop key while running |
| `TestHandleAgentEvent_ThinkingDoneIsNoOp` | `TestAgentEventThinkingDelta`: the second thinking line is now checked. No code handles the "thinking done" event |
| `TestSlashAutoToggles`, `_ClearsYolo`, `_CallbackFires`, `TestShiftTabTogglesAuto` | one table, `TestAutoToggles`, for `/auto` and Shift+Tab |
| `TestSlashAutoInCommandList` | `TestTabCompletesSlashCommand` "/" gives `/auto` |
| four Tab tests and `TestSlashPaletteSuggestsCommands` | one table, `TestTabCompletesSlashCommand`; `TestSlashPaletteHighlightsFirstMatch` shows the palette |
| `TestResumeDeleteRemovesFile` | `TestSlashResumeDeleteRemovesFileAndImages`: file, image folder and status text |
| `TestShiftEnterInsertsNewline`, `TestAltEnterStillInsertsNewline` | one loop, `TestModifiedEnterInsertsNewline` |
| `TestPendingQueue_EnterWhileStreaming`, `TestSpinnerStartsOnSend` | `TestPendingQueue_DequeueOnRunDone` and `TestInputTextareaSubmit`, which now also wait for "Queued:" and "Sending" |
| five spinner tests and `TestSpinnerHintMentionsDoubleEsc` | `TestRenderSpinner`: message, hint, next frame, width, and a tick through the Model |

Repeated set-up that goes: a second message spy (`approvalSpy`), a second `subagentTurn`, the parked session built by hand three times, the `/resume` callbacks built by hand, and `typeRunes` plus Enter where `submit` exists.

### TM-T2. Tests that wait for real time (tried)

- **Where:** `sentInputs` (`resume_parked_test.go:35`) waits 50 ms on every call to see that nothing more is sent. 26 tests use it, some many times. `TestViewer_InitTicks` waits for a real one second tick.
- **Change:** run them in `testing/synctest`, which the package already uses. A helper `runBubble(t, name, f)` replaces `t.Run` in six tests; 20 tests get a `synctest.Test` wrapper. `sentInputs` loses its `want` parameter and can wait a full minute of fake time, so the check is also stronger.
- **Saved:** about 5.5 s of about 25 s. It costs about 45 test lines, which are already in the total.

### Slow tests

| Test | Before | After | Why |
|---|---|---|---|
| `TestViewer_InitTicks` | 1.00 s | about 0 | real one second tick |
| `TestStopping_SecondCancelReturnsWaitingMessage` | 0.47 s | about 0 | waits of 50 ms |
| `TestUnsentMessagesReturnInWrittenOrder` | 0.42 s | about 0 | waits of 50 ms |
| `TestParkedRun_NoWorkingModel`, `_NotStartedAgain` | 0.38 s, 0.36 s | about 0 | waits of 50 ms |
| `TestParkedAndCompactRunsStartAndEnd` | 0.31 s | about 0 | waits of 50 ms |
| `TestFlowchartAnchors` | 1.0 s | same | no list names this file; not looked into |

The rest of the time is in other areas: `TestArgsInALowWindow` (6.5 to 7 s) is the largest by far.

## 4. Bugs or behaviour changes found

- **TM-B1. Ctrl+C at a later prompt can close gohome after a parked call.**
  - `parkedCallID` is set when a parked session is opened and is only replaced by the next `/resume`. `openPrompt` (`model_question.go:23`) marks every prompt with that tool call ID as the parked one.
  - Some servers repeat call IDs, and the code already handles that elsewhere (`linkSavedCalls`, `TestResumedChildRepeatedToolUseID`). Then a new call with the same ID shows "Ctrl+C not now", and Ctrl+C detaches with the park policy and quits, instead of denying the call.
  - Confirmed twice with a scratch test: in the same run after the parked call was answered, and in a new session after `/new`.
  - Fix, not tried: clear `parkedCallID` when the result of that call arrives (`onToolResult`) and in `dropOtherSessions`. ADR-031 only gives Ctrl+C this meaning at the parked call, so no ADR change is needed.
- **TM-B2. Small gap.** No test compares the command list with `/help`. The three lists (`slashCommands`, the switch in `handleSlashCommand`, `helpLines`) agree today (checked with a script). A short test that looks for each entry of `slashCommands` in `helpLines` would keep it so, as `TestHelpOverlayListsEveryFlag` does for the flags. Read only.

## 5. Checked and left alone

- **One table for all slash commands** (name, help, function): the switch is flat and short, the help order differs from the palette order, and a flowchart test already covers the list. A table whose functions lead back to the list also risks an initialization cycle in Go.
- **`activeApproval` and `activeQuestion` as one field:** about 8 lines saved, for about 90 changed test lines.
- **`ChildRunning`, `Completed` and `EndReason`:** all three are needed. Between the end of a subagent and its result, the view still shows the editor and refuses the message (`TestEnterInChildViewIsRefused`).
- **`parkPending`, `modelMissing`, `guardNextPrompt`:** they start and end at different moments.
- **`yolo` and `auto` as one mode value:** no real saving; both setters already keep them apart.
- **`inputCh`, `steerCh`, `childSteerCh` copied from the Frontend:** 24 test lines set the channels directly.
- **`"/x: not configured"` checks:** turned down on 2026-12-15, and nothing has changed.
- **`RequestApproval` and `AskUser`:** the start is the same, but the approval message reads files for its preview, which must not happen after a detach. A shared helper would need a function argument for that.
- **`Frontend.send` and `flush`:** sharing the "deliver what is pending" part saves no lines (tried, then undone).
- **`viewerConfirm` and `BackgroundMenu`:** both already use `choiceSection`; the key handling differs.
- **`pickBackground` and `Handover`:** same two calls, but a different result when it fails.
- **`handleAgentEvent`, `update`, `handleNormalKey`:** flat switches, decided earlier.
