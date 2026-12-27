# Area cmd: cmd/gohome, internal/control, internal/headless, test/e2e

## 1. Summary

- Production code here is already lean. Six small findings save 34 lines (measured, 9 files). The three frontends already share start-up, guard, agent, input loop and shutdown.
- Test code saves 529 lines (measured): 328 in `cmd/gohome` and `internal/headless`, and 201 in the e2e tests, which I could only vet and compile.
- The `cmd/gohome` tests get faster: median 17.5 s to 10.3 s on this Mac while it was busy, and 21.8 s to 10.7 s with `GOMAXPROCS=4` (close to a 4-core CI runner). No assertion is lost.
- All findings were tried together in an exported copy, except where marked. The full diff is the patch of this area in `scratch/simplify-review/patches/`.
- Checks on the copy: tests pass, also with `-race` (cmd, headless, control); `go vet` for darwin, linux, windows and the e2e tag; golangci-lint 0 issues; the flowchart and gallery tests pass. No anchored function is renamed or removed.
- Two problems found on the way (section 4): a wrong end reason in headless, and `go test -cover` fails for `cmd/gohome`.

## 2. Findings: production code

### CM1. `signal.NotifyContext` in `runHeadless`
- Where: `cmd/gohome/headless.go`, `runHeadless` (signal goroutine and the end of the function).
- Needless: a channel, a goroutine, an `atomic.Bool` and a conditional `close`, for what `runControl` already does with `signal.NotifyContext`.
- Change:
  ```go
  interrupt, stopInterrupt := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
  context.AfterFunc(interrupt, func() { time.Sleep(signalGrace); stopInterrupt() })
  ctx, cancel := context.WithCancel(interrupt)
  ...
  interrupted := interrupt.Err() != nil
  if !interrupted { stopInterrupt() }
  ```
- Lines: about -7 (measured; `headless.go` is -9 together with CM2).
- Turned down before: the 12-15 review skipped this because it added 34 KB on darwin and 7.7 KB on Windows. That reason is gone: `control.go` now links the same code. Measured for CM1 to CM3 together: darwin/arm64 +160 bytes, windows/amd64 -512, linux/amd64 -634.
- Same behaviour: the first signal cancels the run, a second one within 500 ms is dropped, later ones have the default action. The exit code is still 130.
- Risk: medium, because it is signal code. Verify: the three `TestHeadless_*Signal*` tests with `-race -count=4` (done, pass).
- Tried.

### CM2. The input loop works out the run outcome once
- Where: `cmd/gohome/loop.go` (`inputLoop.onRunEnd`, `run`), `headless.go`, `control.go`.
- Repeated: `runOutcome` is called by the loop, and again by the callback of each frontend that has one.
- Change: `onRunEnd func(outcome, text string)`. Control then passes `fe.RunEnded` directly.
- Lines: -1 or -2 in production, -2 in tests. The gain is clarity: one place decides what a run end is.
- Same behaviour: same function, same input, same order. `TestInputLoop_ParkIsNotAFailure` now checks the outcome "parked" and not the error value; `TestRunOutcome` still pins that `ErrParked` gives "parked".
- Risk: low. Tried.

### CM3. One helper for "print the error and exit" in `main`
- Where: `cmd/gohome/main.go`, `main`: 6 plain blocks of `if err != nil { printErr; os.Exit }`.
- Change: `func exitOn(err error, code int)`. The blocks with extra text or `flag.Usage` stay as they are.
- Lines: -10 (measured).
- Turned down before: the 12-15 trial of `fail(code, format, args...)` saved 1 line. `main` has more of these blocks now, and this form also drops the `if`.
- Same behaviour: same text, same codes. Risk: low. Tried.

### CM4. The vision check needs no generation counter
- Where: `cmd/gohome/vision.go`, `visionNotices.check`.
- Needless: every `gen++` is followed by a cancel of the earlier check, under the same lock. So `ctx.Err()`, read under the lock, already says whether the result is stale. The second `warned` test and the lazy map are not needed either.
- Lines: -6 production, +1 test (measured). The test helper must also make the `warned` map.
- Same behaviour: a stale or stopped check says nothing, and each config warns once.
- Risk: low. Verify: `TestVisionNotices_*` with `-race -count=3` (done, pass). Tried.

### CM5. One lookup for a session by id
- Where: `app.go` (`findSaved`, `noSessionError`) and `sessioncmd.go` (`findSession`).
- Repeated: the second half of `findSaved` is `findSession`, word for word.
- Change: `findSaved` ends with `return findSession(home, cwd, id)`, and `noSessionError` moves into it.
- Lines: -8 (measured). Risk: low. Tried.

### CM6. TUI and viewer set up the model in one place
- Where: `tui.go` `runTUI`, `viewer.go` `runViewer`.
- Repeated: the same five setter calls (settings, theme, git branch, cwd, home folder). In `runTUI`, the same `AddTimelineEntry` line is also written four times.
- Change: `func (a *app) setUpModel(m *tui.Model)`, and one list of start notices with one loop.
- Lines: -2 net (measured). It is listed for clarity: a new setter cannot be forgotten in the viewer.
- Same behaviour: the notices keep their order; the setters do not depend on each other.
- Risk: low. Tried.

## 3. Tests

### CM7. Let the slow tests overlap (time, not lines)
- Where: `pty_test.go` `TestPTY`; `tui_cancel_test.go` and `tui_swap_test.go` (the two `RacesWithTheEndOfARun` tests); `headless_run_test.go` `TestHeadless_QuickSecondSignalKillsShellCommand`.
- Cause: `TestPTY` is not parallel itself, so its 36 parallel subtests hold up the whole package for 5 s. The two race tests add 1.9 s one after the other. The quick-signal test runs 12 processes in a row. Most of this time is sleeping: about 10 s of CPU in total, over 10 cores.
- Change: `t.Parallel()` in the first three; a parallel subtest for each of the 12 rounds; and `flag.Set("test.parallel", "20")` in `TestMain` (from CM8). A `-parallel` on the command line still wins.
- Lines: +7.
- Time, prebuilt test binaries, run in turn:
  | | now | `TestPTY` parallel only | all of CM7 |
  |---|---|---|---|
  | 10 cores, 4 runs, median | 17.5 s | 14.8 s | 10.3 s |
  | `GOMAXPROCS=4`, 3 runs, median | 21.8 s | not run | 10.7 s |

  Other work was running on the Mac, so the 10-core numbers are higher than the usual 11 to 13 s.
- Coverage: unchanged. Risk: low to medium: more load at once could show a timing-sensitive test. `-race -count=3` passed. Watch the first CI runs, and lower 20 if one becomes flaky.
- Tried.

### CM8. One way to run the real `main` in a child process
- Where: `TestPTY` with `dropTestFlags` (`pty_test.go`), `TestVersionNeedsNoHome` (`startup_test.go`), `TestHeadlessRefusalsExitCode` and `TestMainEscapesStartErrors` (`headless_test.go`). "Run to the end and give code, stdout, stderr" exists again in `ptyWorld.run`, `failWithoutTerminal` and `TestControl_StartFailures`.
- Repeated: four copies of "if this environment variable is set, call main()", with two variable names and two ways to pass arguments.
- Change: a new `run_main_test.go` (all systems) with `TestMain`, `dropTestFlags`, `mainCommand(userHome, cwd, args...)` and `runToEnd(t, cmd)`. The others use these.
- Lines: about -22 (measured, new file included).
- Coverage: every assertion stays. The child runs the same `main`. Risk: low. Tried.

### CM9. Remove one PTY subtest that is part of another
- Where: `pty_test.go`, "hangup at an open prompt parks".
- Kept test: "Ctrl+C at a parked call parks it again". It starts with the same steps in the same order: start a run, answer with the shell call, wait for "Allow this", close the terminal, wait for exit 0, `requireParked`. So it makes every assertion of the removed one.
- Lines: -12. Risk: low. Tried.

### CM10. Shared set-up in the `cmd/gohome` tests
- `app_test.go`: `TestRunHeadlessJSONLRemovesBlankSession` and `TestHeadlessQuestionTool` build an `app` by hand; `headlessApp` does the same.
- A `writeSkill` helper for 7 places that make a folder and a `SKILL.md` (`app_test.go`, `headless_test.go`, `main_test.go`, `control_run_test.go`).
- `recorderFrontend.notices()` for 4 loops that collect notices (`main_test.go`, `loop_test.go`).
- `startParkedLoop` for 4 copies of the parked-session set-up, and `captureLogs` for 2 copies of the log capture (`loop_test.go`).
- `TestOpenSession_ByID` and `_ByFileName` become one test over two ids, with the same assertions.
- Lines: about -120 (part of the measured -157 of this step). Coverage: same assertions. In `TestRunLoop_WriteFailureIsNoticeOnce` the check is a little stricter: exactly one notice in all, not one that matches.
- Risk: low. Tried.

### CM11. Two overlapping control tests
- `TestOpenSession_ControlOpensParked` (`control_test.go`): remove. It checks that control mode opens a parked session, with `resumed` set. `TestControl_ParkedSession` checks both in the `ready` line with `--resume`, and `TestControl_ParkTwice` checks `parked` with `--session`. Those run on darwin and linux only, but `--control` does not exist on Windows.
- `TestControl_Images`: merge into `TestControl_ImageWithBlankText`, which gets the `user_images` check. The image in the request is already checked there. Text together with an image stays covered by `TestAcceptedInputReachesTheAgent` (control) and `TestImageFlag_Attaches` (cmd).
- Lines: about -30. Risk: low. Tried.

### CM12. `internal/headless` tests
- `TestRequestApproval_ReturnsAllowOnce`: remove. `TestPolicyDecisions` "plain/yolo" compares the whole decision for the same kind of request.
- `TestEmit_SetsSessionID`: its check moves into `TestEmit_Verbose_WritesJSONLines`.
- `TestJSONL_BadImageSkipsMessage` and `TestJSONL_CorruptImageBodySkipsMessage` become one test with two files. Same assertions.
- `integration_test.go` (106 lines): remove.
  - `TestHeadless_EndToEnd` checks the final text of one prompt. `TestRunHeadlessPromptNotices` checks that on stdout, through the real `runHeadless`.
  - `TestHeadless_Interactive_MultiTurn` drives a hand-written copy of the input loop. A new 13-line `TestRunHeadlessJSONLManyMessages` in `cmd/gohome` sends the same lines through the real one, and checks exit code 0 and one reply for each message.
- Lines: -143 (measured). Coverage of the package goes from 91.6% to 91.1%: the only difference is `SteerCh`, which returns nil and still runs in the `cmd/gohome` tests.
- Risk: low. Tried.

### CM13. e2e tests: one way to build and run the agent
- Where: `test/e2e/smoke_test.go`.
- Repeated: `newE2EAgent` exists, but three tests build the same agent by hand (`HeadlessMultiTurn`, `SubagentSpawn`, `SessionResume`, which does it twice). Nine tests repeat the timeout and `a.Run` block, six repeat the locked loop over the events, two repeat the search for the compaction summary.
- Change: `agentFor(t, cfg, fe, sess, path, maxTokens, tools...)` under `newE2EAgent`, plus `run`, `recordingFrontend.count` and `compactSummary`.
- Lines: -201 (measured).
- Same behaviour: the same tools, limits and prompts for each test. The subagent test now uses the session id `e2e-test`; its checks look only for `-sub-`.
- Risk: low to medium: tried, but only vetted and compiled. Run it once against a local endpoint before merging.

## 4. Bugs or behaviour changes (not clean-ups)

- **CM-B1. Headless writes the wrong end reason when the classifier cannot be set up.** `runHeadless` returns `exitError` when `setupClassifier` fails, but the deferred `finish` writes `prompt_done` (or `exit` in JSONL mode). `runTUI` and `runControl` write `error` in the same case. Confirmed with a probe test in the copy: exit code 1, session file ends with `"reason":"prompt_done"`. A new session is blank and gets removed, so this shows only on a resumed session. Fix: `endReason = session.EndError` before that return. Severity: low.
- **CM-B2. `go test -cover ./gohome/cmd/gohome` fails.** Three tests fail on unchanged HEAD: `TestPTY/viewer:_quit`, `TestSessionCommands_NoSettings` and `TestSessionCommands_RunningSession`. The child processes print "warning: GOCOVERDIR not set" on stderr. CI does not use `-cover`, so nobody sees it. With CM8 the fix is one more variable in `mainCommand`: `GOCOVERDIR` set to a temporary folder. Tried: all tests pass with `-cover`.

## 5. Checked and left alone

- **One prompt and JSONL in `runHeadless`:** sending the single prompt through `inputLoop` as well would drop a branch, but a failed session write would then be reported in another way (a notice, and again at close). That changes output.
- **Shared approval and question handling in `headless` and `control`:** the request lines, `CheckAnswers` and `SudoPassword` are already shared. The rest differs on purpose: headless warns and waits, control refuses with a code (ADR-032).
- **Shared JSON line writer for both frontends:** control must hold its output lock over the mode change, headless must not. A shared type would save about 5 lines.
- **`SetMainSession` fallback, the `createdFiles` mutex, more shared wiring:** turned down on 12-15. The reasons still hold.
- **Lock update in `callerLeft` and `enterBackground`:** two lines each.
- **`watchSignals`, `runControl` signals:** the three frontends treat SIGHUP, SIGTERM and SIGTSTP differently (ADR-031, ADR-032).
- **`checkControl`, `sessionCommand`, `checkFlags`:** each is a different rule, and each is short.
- **`session.ReadLock` errors wrapped in 4 places:** moving the wrap saves no lines.
- **`TestControl_CallerGone` (12 processes) next to `TestCallerLeaves`:** the unit test pins the frontend, the process test pins the session file, the exit code and the lock.
- **`TestHeadless_RefusesSession` next to `TestHeadlessRefusalsExitCode`:** the first checks that the file and lock are untouched, the second checks the exit code and stderr.
- **The two loops of 20 processes (`CallerGoneThenSIGTERM`, `SIGTERMRightAfterReopen`):** they look for races, and take about 1 s in parallel.
- **The fixed sleeps in the PTY tests:** they check that early keys are dropped, and the wait is set by the TUI.
- **Fake model servers:** there is one HTTP fake (`startFakeModel`) and one in-process fake (`llmtest.Client`). The small server in `TestReloadClassifier` only records the key header.
