# Area: llm, tools, image, clipboard, lexers

Scope: `gohome/internal/llm` (common, anthropic, openai, llmtest), `gohome/internal/tools` (with toolstest), `gohome/internal/image` (with imagetest), `gohome/internal/clipboard`, and gohome's own files in `gohome/internal/lexers`. Every file was read in full, tests included. Line numbers are for `be8bada8`.

## 1. Summary

- Production: 125 lines fewer (measured, LT1 to LT6). The best item is LT1: one goroutine, one pipe and one copy step fewer in every shell call.
- Tests: 794 lines fewer (measured, LT7 to LT11). Most of it is the same test written once per wire or once per tool.
- All findings were built together in one exported copy, `<scratch>/llm-tools` (its own git history, one commit per step). Checks are in "How it was checked".
- `image`, `clipboard` and the `lexers` wrapper have no production finding worth listing.
- Two behaviour gaps were found and are not mixed in (section 4).

### How it was checked
- `go test ./gohome/...`; `llm/...` and `tools` with `-race`.
- `go vet ./gohome/...` for darwin, linux and windows; `golangci-lint run ./gohome/...`: 0 issues. The Windows shell tests were only compiled, not run.
- LT2, LT3, LT4 and LT6: old and new code side by side on random input (400,000 streams, 300,000 message lists, 400,000 block sequences, 1,000,000 pages). No difference, except the one named in LT4.
- Tests: the uncovered blocks before and after the test changes are the same, except one that is now covered. Then 459 small faults (negated conditions other than `err != nil`, deleted statements) were put one by one into 20 files of the new production code. The old and the new tests agree on every one: both catch 363, both miss 65, and 31 do not compile. This does not cover changed constants or texts, `err != nil` branches, or `html_text.go`.

## 2. Findings: production

### LT1. The shell tool pipes output through a second pipe and goroutine
- **Where:** `tools/shell.go:194-215`, and `:229-242` for the exit code.
- **Needless:** `Execute` makes an `io.Pipe`, starts a goroutine that copies it into the capped buffer, and closes and waits for both. `os/exec` already does this: for a writer that is not a file it makes an OS pipe and one copy goroutine, and `Wait` returns only after that goroutine has ended, also after `WaitDelay`. When `Stdout` and `Stderr` are the same value, only one goroutine writes. The exit code is also worked out in two branches, although `cmd.ProcessState.ExitCode()` is right in both.
- **Change:**
  ```go
  output := newCappedBuffer(shellOutputKeep, shellOutputKeep)
  cmd.Stdout, cmd.Stderr = output, output
  ...
  outputStillOpen := errors.Is(waitErr, exec.ErrWaitDelay)
  if _, exited := waitErr.(*exec.ExitError); waitErr != nil && !exited && !outputStillOpen {
      return ... "shell: command error"
  }
  ```
- **Lines:** -25 (measured).
- **Same behaviour:** the same bytes reach the same buffer in the same order. The exec source (Go 1.26.12, `awaitGoroutines`) was read for the `WaitDelay` case. `ProcessState` is nil only when the process wait itself fails, and that is the "command error" branch.
- **Risk:** low. The anchors `(ShellTool).Execute` and `newCappedBuffer` stay.
- **Verify:** `go test -race ./gohome/internal/tools/ -run 'TestBash|TestShell'`, also on Windows CI.
- **Tried.**

### LT2. `StreamConfig` and `StreamRequest` repeat `Endpoint`
- **Where:** `common/stream.go:68-74, 117-142, 151-160, 205-211`; `common/endpoint.go:35-54`; `common/retry.go:132-179`.
- **Repeated:** `StreamConfig` has five fields; four are copies of `Endpoint` fields. `StreamRequest` has one production caller, `Endpoint.Stream`, which copies the fields and passes a request builder. `open` wraps that builder in a second one, only to swap the context. `doWithRetry` takes six parameters and returns the retry count so that the caller can store it again. "Count, notify, sleep" is written twice.
- **Change:** `Endpoint.Stream` starts the stream itself. `streamer` embeds `Endpoint`, and `doWithRetry` is a method on it that builds the request and counts in `s.retries`. `waitToRetry(delay, err)` replaces `notifyRetry` and the two copies around it.
- **Lines:** -42 production, -26 test (measured). The test calls lose their request builder functions.
- **Same behaviour:** same order of checks, same errors, same retry numbers and notices. Timeouts are still not retried (ADR-010).
- **Not D5:** the two `Client` structs stay as they are.
- **Risk:** medium, because every model request goes through it.
- **Flowchart and ADR:** node `t_stream` moves from `common.StreamRequest` to `common.(Endpoint).Stream`; regenerate `docs/design/`. ADR-010 names `common.StreamRequest` once (`docs/ADR.md:163`): a name change only, not a change of the decision.
- **Verify:** `go test -race ./gohome/internal/llm/...`, `TestFlowchart`, then the `gohome-full-test` skill on both wires.
- **Tried** (the design pages were not regenerated).

### LT3. OpenAI request: user messages are built, then taken apart again
- **Where:** `openai/request.go:124-144, 180-233, 274, 277-304`.
- **Needless:** `translateUserMessage` returns a list that always has one message. The caller then checks its type to put in "[Empty message]", and `userParts` turns it back into parts to join it to the message with the tool images.
- **Change:** `appendMessage(msgs, m)` calls one function per role, and each appends to `msgs`. `appendUserMessage` knows the text and the parts, so it does the join and the placeholder itself. `userParts` goes.
- **Lines:** -18 (measured).
- **Same behaviour:** the request body was byte for byte the same for 300,000 random message lists, errors included.
- **Risk:** low. **Tried.**

### LT4. Anthropic translator: three maps for one open block
- **Where:** `anthropic/translate.go:60-64, 83-90, 143-204, 238-252`.
- **Repeated:** `blockTypes`, `toolBlocks` and `sigBufs` are all keyed by the block index and are cleaned up apart.
- **Change:** one `map[int]*openBlock` with `kind`, `id`, `name`, `input` and `signature`. `blockStop` removes the block first, then sends its event.
- **Lines:** -7 (measured). The gain is one state to follow, not three.
- **Same behaviour:** yes for every stream that follows the protocol. One difference in a broken stream: a signature sent for a tool call, or before its block starts, is dropped now. The old code gave it to a later thinking block with the same index. A block that starts twice at one index without a stop also starts clean.
- **Risk:** low. **Tried.**

### LT5. SSE reader: decide "is this a stream" in one place
- **Where:** `common/sse.go:36-60` (`splitSSELines`), `:101-128` (the loop in `SSEFrames`).
- **Needless:** `isStream` is set in three places in the loop, and `addOther` is called in two. `splitSSELines` returns an error that is always nil (`unparam`) and has six returns.
- **Change:** `startsStream(line)` holds the rule. The loop is then: blank line, not a stream yet, `event:`, `data:`. The line cutter is one switch without the error.
- **Lines:** -10 (measured).
- **Same behaviour:** the same frames and errors for 400,000 random inputs with LF, CR, CRLF, HTML, plain text, long filler, one-byte reads and cut-off bodies. 157,803 of them were "not an event stream" cases.
- **Risk:** low. **Tried.**

### LT6. Tools: `htmlToText` as a small type, and one error result helper
Two separate changes; either can be done alone.
- **a. `htmlToText`** (`tools/html_text.go:24-168`, cyclomatic 46, the highest in this area). Item C2 of the 12-12 review proposed this split; I found no record that it was done or turned down. The state in nine local variables and four closures becomes a `pageWriter` with `startTag`, `endTag`, `addText`, `lineBreak` and `text`. The loop only reads tokens. **-18 lines** (measured). Same title and text for 1,000,000 random pages. Risk: low.
- **b. `failf`** (`shell.go`, `read.go`, `edit.go`, `write.go`, `web_fetch.go`, `web_search.go`, `subagent.go`, `skill.go`, `question.go`). `Result{IsError: true, Content: fmt.Sprintf(...)}, nil` is written out about 30 times, and `web_fetch` has its own helper for it (`fetchFail`). One `failf(format, a...) (Result, error)` in `tool.go` serves about 40 returns. **-5 lines** (measured, with two small clean-ups: the needless `replaceAll` copy at `edit.go:75`, and the nested `if` at `atomic_write.go:46`). The gain is reading. Same texts. Risk: low.
- **Tried**, both.

## 3. Tests

### LT7. One test per wire where one table over both wires does it
- **Where:** `anthropic/client_test.go:18-93, 120-140`, `openai/client_test.go:16-102, 148-170`, and `wire_test.go`.
- **Merge into `wire_test.go`:**
  - The two `TestClientStream_TextFixture` become `TestWire_TextFixture`: POST, the three deltas, stop reason, 10 tokens in, 15 out. The path is checked by the next test. The key and custom header checks of the OpenAI fixture server are in `TestWire_AuthHeader` and `TestWire_CustomHeaders`.
  - The two `TestClientStream_BaseURLForms` become `TestWire_BaseURLForms`, with every old row; OpenAI gains the `/proxy` rows.
- **Remove:**
  - `TestWire_HTTPError` checks only that a 401 gives an error. `BaseURLForms` checks that for a 400 on both wires, by the same path, and `TestStreamRequest_4xxError` checks the 401 text.
  - `TestWire_CutOffBodyEndsEarly`: `TestWire_CutOffBodyRetried` sees the same `ErrStreamEndedEarly` in the retry notice, and a retry happens only if it is retryable. The final error after the last retry is checked by `TestWire_StreamThatEndsEarlyIsRetried` and by the "body cut off" row of `TestStreamRequest_StreamRetriesExhausted`.
- **Helpers:** `newClient` and `collect` replace the client set-up and read loop written out in most `TestWire_*` tests.
- **Lines:** -241 (measured). **Risk:** low.
- **Note:** `TestWire_IdleTimeoutFromConfig` loses its own 3-second context. If the setting broke, it would hang until the default idle timeout. Keep the context if that matters.
- **Tried.**

### LT8. Duplicates in `llm/common`
- `TestStreamRequest_HeaderTimeoutError` (`timeout_test.go:70`): `ErrHeaderTimeout` and one request. `TestWire_HeaderTimeoutFromConfig` checks both, with the same three retries allowed.
- `TestStreamRequest_IdleTimeoutNamesSetting` (`:98`): one event, `ErrStreamIdle`, "idleTimeoutMs". `TestStreamRequest_IdleTimeout` checks the first two and gets the text check. A server that sends headers and no byte stays covered by `TestWire_IdleTimeoutFromConfig`.
- `TestRetryableStatus` (`:155`): each of its error codes is also sent through the real retry loop by `TestDoWithRetry_RetryableStatuses` and `StatusesNotRetried`. Its last code, 200, ends the loop in the first of them.
- `TestDoWithRetry_503TwiceThen200` (`retry_test.go:22`): `TestDoWithRetry_OnRetry` has the same two failures and then success, and `RetryableStatuses` checks the status and the number of requests.
- **Lines:** -84 (measured). **Risk:** low. **Tried.**

### LT9. Translator tests: shared helpers and folded rows
- **Where:** `anthropic/translate_test.go`, `openai/translate_test.go`.
- `turnDone`, `chanFrames` and `collectOpen` are the same 45 lines in both files. They move to `llmtest` as `TurnDone` and `CollectOpen`, with `Only(events, kind)` for the "pick the events of one kind" loop. `TurnDone` now also fails on two `turn_done` events.
- Anthropic: `OverloadedError` and `OtherErrorNotOverloaded` become one check in the `TransientErrors` table. `MessageStopWithoutMessageDelta` (usage is not nil) becomes a check in `UnknownEventIgnored`, which sends the same last frame. `ToolUseAccumulation` and `ThinkingBlock` compare the events with a list, not with six counters.
- OpenAI: `ErrorChunk` and `ErrorChunkNoTypeOrCode` become two rows of `ErrorShapes`, with the same exact texts.
- **Lines:** -178 net (measured). **Risk:** low. **Tried.**

### LT10. Tool tests: the same test for `write` and `edit`, and repeated set-up
- **write and edit** both write through `WriteFileAtomic`. "Keeps the mode, leaves no temp file" and "writes through a symlink" exist once for each tool. They become `TestFileWriters_*`, a table over both tools. The dangling symlink case is a row for `write`. `TestWrite_OverwriteExisting` is covered by it (old text replaced by new).
- **edit:** `TestEdit_EmptyOldStringRejected` makes the same three checks as the error rows of `TestEdit_Replacements`: three rows. `TestEdit_NoSessionSkipsCheck` is the "unique replacement" row again (same text, no session).
- **read:** `TestRead_RelativePath` uses an absolute path, so it repeats `BasicLineNumbers`; relative paths are in `TestFileTools_RelativePathUsesShellDir`. `ImageIgnoresOffsetLimit` merges into `ImageReturnsImage`, and `TextUnchanged` into `MarksPathInSession`.
- **shell:** six `SudoPreauth` tests and `NoSudoPassword_CommandUnchanged` become one table. `HugeSingleLineDoesNotHang` and `LongLineKeepsTailAndLaterOutput` send the same 2,000,000-byte line; keep the second, with the 5-second timeout of the first. `SchemaHasNoCwd` is covered by `TestCallArgsMatchTheTools`, which needs exactly `command` and `timeout_ms`.
- **skill:** `TestSkillTool_Schema` becomes a row of `TestToolMeta`.
- **Lines:** -228 (measured). **Risk:** low. **Tried.** `LastCommandKeepsShellAsParent` stays apart, because it compares two values from the output.

### LT11. Clipboard and image
- `TestSaveReusesFile` (same path, one file) merges into `TestSaveReuseRefreshesModTime`, which already saves twice.
- `TestCheck_OK`, and the second `decode` check in `RejectsHugePixelCount` and `NotAnImage`: left over from the old path check. `Process` calls the same `decode`.
- **Lines:** -33 (measured). **Risk:** low. **Tried.**

**Test time:** no real saving. The slow tests wait on purpose (`WaitDelay`, timeouts).

## 4. Behaviour gaps found (separate, not in the trial)

- **B1. `web_fetch` drops the end of a page over 5 MiB without a note.** `web_fetch.go:192` reads at most 5 MiB. The "[truncated: ...]" note only looks at the length of the text after conversion. Probe: a page with a 6 MiB script between two paragraphs returns only the first paragraph and no note. `docs/CONFIGURATION.md:314` gives the limit, but the model cannot see that it was hit. Possible fix: read one byte more and add a note.
- **B2. `read` does not say that it stopped.** At the line limit (default 2000) the result ends without a note, while the 100 KiB limit has one (`read.go:91-111`). An `offset` past the end returns an empty result that is not an error. Both were seen with a probe. The tool description gives the 2000 limit, so this may be on purpose.

## 5. Checked and left alone

- **Two `Client` structs, `Stream` and `pumpEvents`:** D5, only for a third wire. The rest that is written twice (tool list, `fail`, role switch) builds different types, or is three lines.
- **`(WebFetchTool).Execute`:** the 12-15 review left it as a list of steps. Still true.
- **`dibToPNG`:** reading 24-bit pixels with the same masks as 32-bit saves 1 line (tried, dropped). The samples in `testdata` do run on every OS.
- **`dibToPNG`, `extract`, `parseURIList`, `offeredTypes`, `isEmptyClipboardErr`, `renameWithRetry`:** each is used on one OS. They have no build tag so that their tests run on every OS, and the linker drops them elsewhere (12-15, L6). Keep.
- **`run` in clipboard returns stderr:** only the Linux reader uses it. The linter flags it on darwin only.
- **`writeInPlace` and `writeAndSync`:** they look alike, but the first ignores a failed chmod after the text is written, and the second returns the error.
- **Tool-side defaults** (`timeouts`, `maxBytes`, `maxResults`): kept by the 12-15 review.
- **JSON schemas by hand, and `callArgs`:** `TestCallArgsMatchTheTools` compares them. Deriving one from the other is more code. `ShellTool.InputSchema` could be a format string like `questionSchema` (about 6 lines), but that changes the key order sent to the model.
- **Input decoding:** a generic helper saves no lines, because each tool still needs its own return.
- **Cutting at a rune boundary:** covered by the agent report.
- **`jpegOrientation`, `tokenize`, `cleanText`, `applyOrientation`:** small state machines that read in order.
- **Exact error rows in `TestWire_RequestsForAnOddEnding`:** they overlap with the translator tables, but they are one line each and check the number of requests.
- **`lexers`:** the wrapper is 64 lines, and `update.sh` rewrites the rest. The upstream comparison tests are the check for a chroma upgrade.
