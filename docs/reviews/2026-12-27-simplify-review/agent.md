# Area: agent, autoclass, sysprompt

Scope: `gohome/internal/agent`, `gohome/internal/autoclass`, `gohome/internal/sysprompt` at `be8bada8`, production code and tests. Every file was read in full.

## 1. Summary

- Production code is already lean. Four findings, 27 lines fewer net (measured). The gain is mostly clarity: `Agent.run` goes from cyclomatic complexity 33 to 14, with a new `runCalls` at 17.
- Tests are where the volume is: 1,583 lines fewer (measured: agent 9,412 to 7,850, sysprompt 189 to 168). Most of it is set-up written out by hand although a helper exists, ten fake tools that can be one, and tests whose assertions another test already makes.
- All findings were built together in an exported copy: `<scratch>/agent` (last commit = production changes, staged = test changes).
- Checked there: `go test ./gohome/...`, the agent tests with `-race`; `go vet ./gohome/...` for darwin, linux and windows; `golangci-lint` with 0 issues. The same blocks are uncovered before and after.
- **Mutation check of the agent tests:** 426 small faults (negated conditions, deleted statements, deleted fields) were put one by one into the original code of 10 `agent` files. The old and the new test suite agree on every one: both catch 380, both miss 35, and 11 do not compile. After that run only one check was made stricter (`TestRun_Denylist`, the exact command in the summary). This does not cover `events.go`, wrong constants or texts, or sysprompt.

## 2. Findings: production

### AG1. Split the tool-call loop out of `Agent.run`, and drop the resume state from the loop
- **Where:** `run.go:49-160` (`run`), `run.go:203-216` (`takeParkedCalls`).
- **Needless:** `resume` and `first` are only for the first pass after a park, but every pass of the loop tests them. An empty `res.Content` means "not decided yet". `tctx` lives next to `ctx`, although it only adds a value to it.
- **Change:** handle the parked reply once, before the loop. `takeParkedCalls` returns `calls[first:]`, so `first` goes.
  ```go
  ctx = tools.WithSession(ctx, sess)
  if resume != nil {
      calls, results, err := takeParkedCalls(sess, resume.ToolUseID)
      if err != nil { return err }
      if err := a.runCalls(ctx, sess, calls, results, resume.ChildID); err != nil { return err }
  }
  for {
      calls, err := a.request(ctx, sess)
      ...
      if len(calls) > 0 { if err := a.runCalls(ctx, sess, calls, nil, ""); err != nil { return err }; continue }
      ... // cancel, or a steer that came during a reply without calls
  }
  ```
  `runCalls` is the old loop body and what follows it. `skipCall` returns the result of a call that must not run (cancelled, after a deny, steered, bad JSON, wrong key) and whether it was skipped.
- **Lines:** about +6 in `run.go` together with AG2 (measured). This is for reading, not for size.
- **Same behaviour:** same order of checks, events and file writes. A context made with `WithValue` has the same `Err` and `Cause` as its parent.
- **Risk:** medium, because it is the main loop and the park path (ADR-031). No ADR change.
- **Flowchart:** all anchors still resolve, because `run` keeps its name. `d_each` and `d_after` should point to `runCalls`; regenerate `docs/design/`.
- **Verify:** agent tests with `-race`, `cmd/gohome` tests (pty and control), then the `gohome-full-test` skill.
- **Tried.**

### AG2. One helper to add a reply to the history and the file
- **Where:** `run.go:244-248` (`markRunFailed`), `run.go:260-262` (`markCancelled`), `turn.go:200-209` (`finishReply`).
- **Repeated:** append an assistant message to `sess.History`, then save the same blocks as `session.AssistantMessage`.
- **Change:** `appendReply(sess, msg session.AssistantMessage)`, next to `appendUserMessage`.
- **Lines:** -9 in `turn.go`, about even in `run.go` (measured).
- **Same behaviour:** same file lines. One field in memory changes: see C2 in section 4. Nothing visible changes.
- **Risk:** low. **Tried.**

### AG3. `runChild` takes the child agent, not its six parts
- **Where:** `spawn.go:54`, `spawn.go:74`, `spawn.go:156-179`, `spawn.go:244-249`.
- **Needless:** `runChild` has nine parameters. Five of them (child, writer, client, model, parent) only build the child agent or repeat `child.ParentID`. In `childResult`, the fallback `tool, summary := "a tool", ""` can never be used: nothing returns a bare `ErrToolDenied`, only a `DeniedError`.
- **Change:** `a.runChild(ctx, a.newChildAgent(child, cw, client, ms), task, false)`; `emitChildStarted(child)` reads `child.ParentID`; `case errors.As(runErr, &denied)` in the first switch, and use `denied` directly.
- **Lines:** -6 (measured).
- **Same behaviour:** the child agent is built at the same point, before the first write. All three paths set `child.ParentID = parent.ID`. The client and model are still read as one pair before `session.Create`.
- **Risk:** low. `runChild` and `childResult` keep their names, so the anchors hold. **Tried.**

### AG4. One pair of UTF-8 cut helpers (crosses into tools, tui)
- **Where:** the "step back or forward to a rune start" loop is in `spawn.go:285` (`cutUTF8`), `result_cap.go:83` (`endLines`), `autoclass.go:143` (`quoteCut`, twice), `tools/web_fetch.go:226`, `tui/chat.go:723` (`capToolOutput`, twice). "Cut, then add a note" is also written three times: `capReply`, `capDetail`, `reattachBlocks`.
- **Change:** `tools.CutHead(s, n)` and `tools.CutTail(s, n)`, which all four packages can already import, and `cutWithNote(text, n, note)` in `agent`.
- **Lines:** -18 net (measured: 52 removed, 34 added, 21 of them the helper file).
- **Same behaviour:** same loops and limits. `cappedBuffer.String` and `truncateForError` follow other rules and stay.
- **Note:** this is D2 of the 2026-12-12 review, which was accepted ("small and safe") but not done. There were 3 copies then, there are 7 loops now.
- **Risk:** low. **Tried**, with the tests of all four packages.

## 3. Findings: tests

### AG5. Use the helpers that exist, and add a few small ones (-455 lines, measured for the mechanical replacements alone)
- **Where:** nearly every file in `agent`. Counts are replacements made by script; the counts with "about" were made by hand and their lines are in the AG7 total:
  - 44 hand-written "text, then end_turn" turns, although `finalTurn` and `textTurns` exist; 17 "one call, then tool_use" turns, although `toolUseTurn` exists. `toolRunSequences` and `okEvents` are further copies.
  - 45 blocks of `if err := a.Run(...); err != nil { t.Fatalf }`, 18 for `compact` (`compactOnce` exists, but only one file uses it), 24 for `Spawn`, 12 for `Turn`. New: `mustRun`, `mustTurn`, `mustSpawn`.
  - 38 places build a `tools.Registry` line by line. Let `newTestAgentWithGuard` take `ts ...tools.Tool`.
  - 23 hand-written text messages and local `text` closures, although `textMsg` and `chat` exist. `longHistory` and `compactRunHistory` become one line each.
  - 5 places set the context window by hand, although `setWindow` exists.
  - About 9 places close the writer, then read or load `session.jsonl`. `sessionFile` exists; add `reload`.
  - About 6 nested loops look for one tool result. Add `toolResult(hist, id)`; `toolResultText` uses it.
  - About 9 loops over `fe.events` do what `fe.first` and `fe.count` do.
  - `spawnParentWithWriter` and `TestTurn_TextDeltaAndTurnDone` build an agent by hand that an existing constructor returns.
- **Kept apart on purpose:** the session IDs "parent" and "parent-sess". The 2026-12-15 review turned down merging those, and this does not touch them.
- **Risk:** low. **Tried.**

### AG6. One fake tool instead of ten (-103 lines, measured: 139 to 36)
- **Where:** `run_test.go` (`trackingTool`, `countingTool`, `spyContextTool`, `cdTool`, `stopTool`), `cancel_test.go` (`cancellingTool`), `park_save_test.go` (`hookTool`), `park_stop_test.go` (`runFuncTool`), `safe_execute_test.go` (`errTool`), `images_test.go` (`imageTool`).
- **Change:** `fakeTool{name, content, run func(context.Context) (tools.Result, error), runs int}`. `runs` replaces the `executed` and `count` pointers, `run` replaces the rest, and the unused `isError` field goes. `cancelOnStreamClient` goes too: `respondClient` does the same.
- **Risk:** low. **Tried.**

### AG7. Tests that another test covers, and tables (-1,004 lines: the rest of the measured total, with the hand-made items of AG5)

Removed or merged. "Kept" names the test that makes the same assertions; "+" is what was added to it.

| Removed | Kept, and what it asserts |
|---|---|
| `TestTurn_TokenLimitStopReasonEmitsNotice` | `TestTurn_StopReasonNotice`: the exact notice list for `max_tokens` and `length` |
| `TestTurn_StreamError`, `TestTurn_ChannelClosedWithoutTurnDone` | `TestTurn_LeavesStreamRetriesToClient`, renamed `TestTurn_FailedStream`: error, one request, one error event. + two rows, + empty history, + no `turn_done` |
| `TestTurn_ImagesStayOnWhenTextRetryFails` | `TestTurn_FallbackFailureReported` (same set-up). + no notice, + images still on |
| `TestAddUserMessage_ExplicitImageNotInText` | `TestAddUserMessage_PreparedImageNotDecodedAgain`: same input and check, with the source file deleted |
| `TestAddUserMessage_EmptyTextWithoutImageKeepsText` | `TestUserBlocks_BlankText`: one text block for blank text and no image |
| `TestAddUserMessage_SkillLoadedNotice` | `TestAddUserMessage_ExpandsSkill`. + the notice, once |
| `TestToolStartedNotEmittedWhenDenied` | `TestRun_Denied`. + no `tool_started`, for all four outcomes |
| `TestRun_UnknownTool` | `TestRun_UnknownToolIsNotOfferedForApproval`: the exact text. + `IsError` |
| `TestRunEmitsToolRefused` | `TestRun_Denylist`. + one `tool_refused` with its ID, tool, summary and message |
| `TestRun_MixedBatch` | `TestRun_PlainDenySkipsLaterCalls`, now with an allowed call first: who was asked, what ran, each result, one request |
| `TestRun_CancelMidTurn`, `TestRun_CancelMidStreamKeepsText` | `TestCut_PlainCancelKeepsMarker`. + `turn_done` with "cancelled", + the marker after a reload. The case without a mark is `TestCut_ChildWithoutMarkKeepsMarker` |
| `TestRun_CancelledRunMarksHistory` | `TestRun_NextRequestAfterCancel`. + the marker text |
| `TestCompact_KeepsRecentMessages`, `TestCompact_PreservesStablePrefix` | one test that compares the whole history |
| `TestCompact_EmitsEvent` | `TestCompact_BeforeTokensCountsImages`: the event, with its exact token count |
| `TestCompact_ErrorFromStream` | `TestCompact_StreamErrorKeepsHistory`. + a row |
| `TestCompact_DoesNotSplitToolPair`, `_PrefixEndsWithToolUse`, `_ResumedParallelToolResults` | table `TestCompact_KeepsCallsWithTheirResults`, checked with `checkHistory`, which is stricter |
| `TestCompact_SplitStepsBackOverAllToolMessages` | none: see the note below |
| 8 `TestReattach_*` tests | table `TestReattach`, same inputs and expected results |
| `TestSpawnDoneHasResumeHint` | `TestSpawn_Files`. + the exact text in place of a prefix |
| `TestSpawn_RecordsParentToolUseID`, `TestSpawn_SessionStartedCarriesParentLink` | one test, same set-up, both checks |
| `TestSpawnCopiesEnvToChild` | `TestSpawnOverrideReplacesIdentityOnly`. + an `Env` section in the exact prompt |
| `TestResumeParked_DenyStopSkipsRest` | `TestResumeParked_DenyStopLeavesSteer`. + history, skip text, no request |
| `TestQuestion_ParksAndIsAskedAgain`, `TestQuestion_ChildParksParent` | `TestQuestion_StaysParkedWhileItIsOpen`, which has both cases. + file lines before the resume, + the answer as result |
| `TestSwapWhileIdle` | `TestSwapMovesLock`: the same `checkSwapped`. Swaps without a lock still run in `TestIdleBeforeRunDone` |
| `TestSwapErrorReleasesTargetLock` | `TestSwapError`, now with locks |

- **`TestCompact_SplitStepsBackOverAllToolMessages`** uses two tool messages in a row. No code writes that: `runCalls` adds one message per reply, and `session.Load` groups results (`TestLoad_ToolResults`). Decide this one on its own; it is 33 lines.
- **`TestNoTUIImport`** starts `go list` 8 times. One call for `agent` and `llm` covers all 8 packages, because those two import the other six; the new version fails if that stops being true. 7 fewer processes, 15 lines fewer.
- **Risk:** low to medium. Review it row by row. **Tried.**

### AG8. sysprompt: four tests become table rows (-21 lines, measured)
- `TestBuildEnvironmentTrueKeepsEnv`, `TestBuild_SkillsSectionOrder` and `TestBuild_SkillsEmpty` become rows of `TestBuild`; `TestWithIdentity_KeepsSkills` becomes a `Skills` field in `TestWithIdentityKeepsRest`.
- **Risk:** low. **Tried.**

**Test time:** no real saving. The agent package takes about 2.8 s before and 2.6 to 3.0 s after (one run of 4.6 s was an outlier). `TestNoTUIImport` alone goes from 0.30 to 0.26 s. The gain is in reading and upkeep.

## 4. Bugs or behaviour changes (separate)

- **C1. The same skill called twice in one reply is loaded in full twice.** `dispatchTool` checks `skillTextShown(sess.History)`, but the results of the current reply are added to the history only after all its calls (`run.go:140`, `run.go:433`). The second call should say that the skill is already loaded. Confirmed with a throwaway test. Low harm: extra tokens. A fix has to pass the results so far to the check.
- **C2. A cancelled or failed reply has no stop reason in memory, but has one in the file.** `markCancelled` and `markRunFailed` leave it out of `sess.History`. The only reader, `tui/history_convert.go:65`, ignores "cancelled" and "error", so nothing shows. AG2 makes the two equal.

## 5. Checked and left alone

- `dispatchTool` (complexity 20): its steps read in order, and seven flowchart nodes anchor to it. Moving the deny block out would only move lines.
- `compact`, `childResult`, `readReply`, `skillLoads` (14 to 15): each is one sequence or a flat switch.
- `compactIfLarge` and `CompactNow` share a warning and a notice, but differ on cancel and on "nothing to compact". A helper saves 1 line.
- `messageTokens`, `messageBytes`, `imageTokens`: three short loops with different units and callers.
- `SessionState` getters: each needs its own lock. The lock order (ADR-024) must stay visible.
- `autoclass.New` defaults: kept by the 2026-12-15 review.
- autoclass tests: a `newClassifier` helper was tried and made the file 6 lines longer.
- `fakeStateClient`, `recordingClient`, `TestEventKindConstants`: kept by earlier reviews, and the reasons still hold.
- `cancelMidStreamClient`: it cancels while the reader waits. `respondClient` cancels before that.
- `Build` and `Describe` in sysprompt both check `cfg == nil`: `Describe` reads `cfg` itself.
- Runtime: no wasted work worth changing was found. `skillTextShown` is lazy, and the history is copied once per request.
