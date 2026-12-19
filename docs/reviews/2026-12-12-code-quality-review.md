# Code quality review (2026-12-12)

A review of all production Go under `gohome/` for three things: code that is too complex, code that is repeated, and race conditions. Every change proposed here keeps the current behaviour, except the two ordering fixes in section 1, which change behaviour only in the case that is wrong today. Line numbers refer to `main` at commit `eb7e7ae`.

The two earlier simplify passes (`docs/old/2026-12-09-simplify-review.md`, `docs/old/2026-12-11-simplify-review.md`) are merged. Items they turned down are not proposed again (see section 5).

## How the project was checked

- `go test -race -count=1 ./gohome/...`: all 20 packages with tests pass (3 test-only helper packages have no tests), and the race detector reports nothing.
- `golangci-lint` with extra linters on production code only: `gocognit` (over 25), `gocyclo` (over 18), `nestif` (6 or more), `funlen` (over 90 lines or 60 statements), `maintidx`, and `dupl` at thresholds 70 and 35. 56 complexity findings (full list in the appendix). `dupl` finds nothing at 70. At 35 it finds 4 small groups, covered in section 2.
- Every goroutine, channel, mutex and atomic in production code was read by hand, along with the Bubble Tea commands that run off the update loop. Bubble Tea's own code was checked for two facts: `Program.Send` uses an unbuffered channel, and `View` runs on the event loop goroutine.
- Both ordering problems in section 1 were confirmed with throwaway unit tests in `internal/agent`. The tests failed as expected, and both files were deleted afterwards. The working tree is unchanged.
- The flowchart anchors in `gohome/internal/tui/flowchart_nodes_*_test.go` were checked against the functions this report suggests splitting. Every suggestion keeps the anchored function under its current name.

## Summary

- **Race conditions.** No data race found. Two ordering problems found and confirmed, both with a narrow window and low impact (R1, R2). Five places are safe today only because of an unwritten rule; each needs a comment, not a code change.
- **Repeated code.** Little is left after the two simplify passes. Three small, safe merges (D1 to D3) and three optional ones (D4 to D6).
- **Complexity.** The highest scores are in the two stream translators, `htmlToText`, `session.Load`, the guard's interpreter check, and `Agent.Run` and `Agent.Turn`. Each can be split into named steps without changing what it does. Several flagged functions are flat `switch` dispatchers that read well, and are best left as they are.

## 1. Race conditions and ordering

### R1. A cancelled run can take a steer meant for the next run (confirmed) -- follow-up 70

RESOLVED in v1.0.0-dev5 (#101), with the fix and test below.

`agent/run.go:93-97`: in the tool-call loop, `drainSteer` runs before the cancel check. After a cancel, the loop marks every remaining call "skipped: cancelled" and returns at `run.go:130-132`. A steer it took off the channel in that loop is dropped, never delivered.

How it happens in the TUI:

1. The user cancels run A. `cancelRunWith` (`tui/model.go:483`) sets `InFlight = false` and empties the steer channel. Run A is still unwinding, for example inside a subagent or a slow tool.
2. The user sends message B. `startRun` sets `InFlight = true` and `mainRuns = 2`. B waits in `sendInputCmd` until the input loop is free.
3. The user types a steer S. `steerOrQueue` sends it on the steer channel and shows it as pending.
4. Run A reaches its next tool call. `drainSteer` takes S, then the call is skipped as cancelled, and A returns without delivering S.
5. Run B never sees S. When B ends, `takePendingSteer` puts S back in the editor with "The model did not read your message".

The test: two tool calls, the first one cancels the context and then puts a steer on the channel. After `Run` returns, the channel is empty and no `EventSteerDelivered` was sent.

Fix: read the steer only while the run is live: `if i > 0 && steerText == "" && ctx.Err() == nil`. Only the cancelled path changes, and that path throws the steer away today. Add a unit test like the one above to `run_test.go`. Check ADR-009 first; the fix does not touch deny handling.

### R2. An older queued session swap can override a newer one (confirmed) -- follow-up 71

RESOLVED in v1.0.0-dev5 (#101). Design note: `2026-12-19-queued-swap-design.md`.

`Run` clears the busy flag in a deferred `MarkIdle` (`agent/run.go:25-26`, `agent/state.go:72-77`). The input loop applies a queued swap later, in `drainPendingSwap` (`cmd/gohome/loop.go:67`, `state.go:139-151`). A `Swap` that runs between the two sees the agent idle and applies at once (`state.go:93-107`). `DrainPending` then applies the older queued target on top of it.

Sequence: a run is active and the user picks a session in `/resume`, so the swap to X is queued. The run ends, then the user runs `/new` (Y) before the loop reaches `drainPendingSwap`. Y is applied, then X. The TUI first shows Y, then gets `EventSessionSwapped` for X and switches to it. The user's last action is lost, and Y's file is left blank (it is removed at exit).

The test: `MarkBusy`, `Swap(x)` (queued), `MarkIdle`, `Swap(y)` (applied), `DrainPending`. The active session is then x.

The window is short: deferred cleanup, `onRunEnd`, the writer error check, and the run-failed log. A user is unlikely to hit it. Fixing it is not a pure cleanup. The fix must keep the state and the `EventSessionSwapped` session ID in step: if a swap is applied right after `DrainPending` returns, the loop can still send the old ID. ADR-017 and ADR-024 say a queued swap is never dropped. One direction to look at: end the run and apply the queued swap in one step under `swapMu`, and send the event with the session ID that step applied. I suggest a follow-up item with a short design note, not a change in a cleanup branch.

### Checked: no race

| Area | Why it is safe |
|---|---|
| Session history shared with the writer goroutine (`agent/turn.go:228`, `compact.go:298`, `run.go:391`) | History is only appended to and replaced, never changed in place (grep for writes into `History[...]` and `Content[...]` finds none). The writer reads only up to the length it was given. |
| `SessionState` (`agent/state.go`) | Every field is read and written under `mu`. Swaps are serialized by `swapMu`. `sess.Model` and `sess.ModelConfig` are written only under `mu` (`syncSessionModel`). |
| TUI `Frontend` (`tui/frontend.go`) | `sendMu` keeps send order. Deltas are merged under `mu`. `Program.Send` is unbuffered, so the agent waits until the update loop takes each non-delta event. That ordering is also what makes the subagent steer handoff safe (`agent/spawn.go:181-184` together with `takePendingSteer`). |
| Bubble Tea commands (`clipboard_paste.go:36`, `filesearch.go:153`, `model_agent.go:508`) | Each copies the values it needs before it returns the closure. No command reads or writes `Model` fields. |
| Approval replies (`tui/model_approval.go`) | Each reply channel has a buffer of 1 and gets exactly one send, because the prompt is removed from the queue as it is answered. |
| `session.Writer` (`session/writer.go`) | `Emit` holds the read lock while it sends, and `Close` takes the write lock. The write goroutine always drains, so `Close` cannot deadlock. |
| Guard mode flags (`guard/auto.go:42-58`) | Two atomics. Only the TUI update goroutine calls `SetYolo` and `SetAuto`, so the pair is never set from two goroutines at once. |
| Whitelist rules (`guard/compile.go:88-90`, `persist.go:61`) | Readers copy the slice header under `mu`. Appends write past that length, so a reader never sees a half-written element. |
| Stream pumps (`llm/*/translate.go`, `llm/common/stream.go`) | Each translator returns right after it sends an error, and the channel buffer holds 16 events, so a pump left behind on a retry cannot block. Changed in #101 (v1.0.0-dev5): the translators are iterators run by the `StreamRequest` goroutine, so there is no separate pump. |
| Code highlighting cache (`tui/markdown.go:411-445`) | Guarded by `highlightMu`. |

### Safe because of an unwritten rule (add a comment, no code change)

1. **`Agent.Prompt`** is written on the TUI goroutine by the setup wizard (`cmd/gohome/tui.go:185`), and read on the agent goroutine (`agent/turn.go:38`, `spawn.go:79, 120`). This is safe only because the wizard is modal (`tui/model_keys.go:28-31`), and the first input then reaches the agent through a channel, which orders the two. Say so next to the assignment.
2. **`headless.Frontend.pending` and `reader`** (`headless/frontend.go:28, 140-156`) have no lock. `readLine` runs from `readStdin` and from `askCaller`. Both run on the input loop goroutine, because JSONL mode runs the agent on that same goroutine. Say so on the field.
3. **`tools.Registry`** (`tools/registry.go`) is a plain map. Every `Register` call happens before any goroutine starts (`cmd/gohome/app.go:383`). Say so in the type comment.
4. **`tlTheme`** (`tui/chat.go:29`) is a package variable that `Model.SetTheme` replaces (`tui/band.go:55`). This is safe because `View` runs on the event loop goroutine, the same one as `Update`. It also means two `Model` values share one theme, which is why `theme_test.go` restores it. Moving it into `Model` is the clean fix, but it touches many render functions, so it has low value now.
5. **Copies for the writer goroutine.** `appendUserMessage` (`agent/run.go:253`) and `recordToolResult` (`run.go:396`) copy slices before `Emit`. `Turn` (`turn.go:229`) and `compact` (`compact.go:302`) do not. All four are safe because history is append-only. Write that rule once, on `session.Session.History`. Keep or drop the two copies to match; either way behaviour is the same.

## 2. Repeated code

### D1. Decoding the shell command in the guard (3 copies)

`guard/denylist.go:65-70`, `guard/suggest.go:51-56` and `guard/compile.go:82-87` each declare the same anonymous struct and unmarshal `{"command": ...}`. Add one helper in `guard`:

```go
// shellCommand returns the command of a shell call's input.
func shellCommand(input []byte) (string, bool)
```

Each caller keeps its own early return. `summaryFor` (`guard/check.go:216`) stays as it is: it returns the tool name for an empty command, which is a different rule. Safety net: the guard tests and `bash inference/denylist-test.sh`.

### D2. Cutting text at a UTF-8 boundary (3 copies)

The same "step back to a rune start" loop is in `capReply` (`agent/spawn.go:261-264`), the `web_fetch` truncation (`tools/web_fetch.go:234-241`), and the head cut of `capToolOutput` (`tui/chat.go:794-797`). Add one helper in `tools`, which `agent` and `tui` already import:

```go
// RuneCut returns the largest n' <= n where s can be cut without splitting a rune.
func RuneCut(s string, n int) int
```

Leave out the variants that follow other rules: `autoclass.cut` and `truncateForError` use `strings.ToValidUTF8`, and `cappedBuffer.String` (`tools/shell_output.go:50-75`) counts the moved bytes as omitted.

### D3. Stream translator scaffold (2 translators, 5 copies inside one)

REPLACED by D-L1 of `2026-12-15-simplify-binary-size-review.md` (follow-up 66), in v1.0.0-dev5 (#101): the translators are iterators, so the shared goroutine runner is not needed. The `decode` helper below was added with C1.

Both `translateEvents` functions (`llm/anthropic/translate.go:71`, `llm/openai/translate.go:119`) repeat the same steps: a channel with a buffer of 16, a goroutine that closes it, a `send` closure that gives up when `ctx` ends (`anthropic:88-95`, `openai:135-142`), a `ctx.Err()` check per frame, and "send the frame error, then return". Inside the Anthropic one, "unmarshal, or send the error and return" appears 5 times (`translate.go:115-118, 125-128, 148-151, 180-183, 211-214`; these are the `dupl` hits).

Proposal, combined with the complexity split in section 3 (C1):

- One function in `common`, for example `common.Translate(ctx, frames, t Translator) <-chan StreamEvent`. It owns the goroutine, the channel, `send`, the per-frame `ctx` check and the frame error. `Translator` has two methods: `Frame(f SSEFrame, send func(StreamEvent) bool) (done bool)` and `End(send)`, which handles the end of the stream. The two wires end the stream differently, and `End` keeps that difference.
- In `anthropic`, a small generic helper `decode[T any](data string, send ...) (T, bool)` replaces the 5 copies.

The SSE parsing, event order and error values stay the same. Safety net: the translator tests in both wire packages, `TestStreamRequest_*` in `llm/common`, and an e2e run on both wires.

### D4 to D6. Optional, low value

- **D4. Reading text from a stream.** `agent/compact.go:242-255` and `autoclass/autoclass.go:123-131` both collect text deltas and stop at `EventError`. A `common.CollectText(events) (text, stopReason string, done bool, err error)` covers both; the classifier ignores `done` and `stopReason`. About 10 lines saved. The 12-11 pass looked at these two loops and did not merge them.
- **D5. LLM client struct.** The `anthropic.Client` and `openai.Client` types share 7 fields, the same `New` assignments, `RetryPolicy`, and the start of `Stream` (default model, retry override, `StreamConfig`). A shared `common.Endpoint` value would remove about 30 lines. The June design (`docs/old/2026-06-15-deduplicate-llm-client-scaffold-design.md`) chose to keep a small `Client` per wire, so only do this if a third wire is planned.
- **D6. Wizard "keep current" for numbers.** `tui/config_wizard_current.go:120-127` repeats one pattern for `contextWindow` and `maxTokens`. A `keepInt` helper next to `keepStr` covers both.

### Flagged by `dupl`, but best left as is

- `tools/sudo.go` and `tools/tooluseid.go`: two context keys of the same form. This is the usual Go pattern.
- `tui/config_wizard.go:408-418`: the two theme colour steps. Two lines each.

## 3. Complexity

Each split below keeps the function's name and signature, and moves named steps into helpers in the same file. The anchored names (`(*Agent).Run`, `Turn`, `compact`, `runChild`, `session.Load`, `(ShellTool).Execute`, `(*Whitelist).Allows` and others) stay, so the flowchart needs no change.

| ID | Function | Score | Suggested split |
|---|---|---|---|
| C1 (done in v1.0.0-dev5, #101, follow-up 66) | `openai.translateEvents` (`llm/openai/translate.go:119`) | cognitive 119 | A `translator` struct holding `tools`, `toolOrder`, `stopReason`, `usage` and `inReasoning`. Methods `chunkError`, `choice`, `toolCallDelta`, `finishReasoning` and `turnDone`. Shared runner from D3. |
| C1 (done in v1.0.0-dev5, #101, follow-up 66) | `anthropic.translateEvents` (`llm/anthropic/translate.go:71`) | cognitive 96 | The same, with one method per frame type: `messageStart`, `blockStart`, `blockDelta`, `blockStop`, `messageDelta` and `messageStop`. |
| C2 | `htmlToText` (`tools/html_text.go:26`) | cognitive 112 | A `textWriter` struct holding the state that the closures hold today (`out`, `pending`, `bullet`, `liDepth`, the skip state, `inTitle`, `preDepth`). Methods `startTag`, `endTag`, `text` and `result`. The loop then only reads tokens and calls a method. |
| C3 | `session.Load` (`session/load.go:37`) | cognitive 79 | A `loader` struct holding `sess`, `history`, `spawned`, `shellDir`, `line` and `lastCompaction`. One method per event type, called from the `switch`. |
| C4 | `(literalWords).check` (`guard/interp.go:229`) | cognitive 66 | Pure helpers `checkAssignments`, `checkPartialWord`, `checkInterpreter` and `checkWrapper`. This code is a security check, so change it only with the full guard tests, `inference/denylist-test.sh`, and a review of the refusal text (it must stay byte for byte the same). `splitWords` (`interp.go:183`, cyclomatic 21) is a quote state machine; leave it. |
| C5 | `(*Agent).Run` (`agent/run.go:24`) | cognitive 58 | `toolUseBlocksOf(sess)` for `run.go:61-71`. `runToolCalls(ctx, tctx, sess, blocks) (results []common.Block, steer string, denied *DeniedError)` for `run.go:90-120`. Do R1 first, so the split moves fixed code. |
| C6 | `(*Agent).Turn` (`agent/turn.go:36`) | cognitive 46 | A `replyBuilder` struct holding `blocks`, `open`, `openText`, `stopReason` and `usage`. Methods for the delta, thinking-done, redacted, tool-call and turn-done events. A `streamWithImageFallback` helper for `turn.go:101-113`. |
| C7 | `(*Agent).compact` (`agent/compact.go:172`) | cyclomatic 27 | `compactSplit(history) (prefix, split int, ok bool)`, `requestSummary(ctx, ...) (summary, stopReason string, err error)` and `summaryRejectReason(...) string`. Keep the `beforeTokens` loop (`compact.go:214-222`) as it is: it rounds each field down on its own, so `messageBytes/4` would change the token numbers in the "Context compacted" notice. |
| C8 | `(*Agent).runChild` (`agent/spawn.go:126`) | 103 lines | `newChildAgent(...)`, `childEndReason(runErr, ctx) string` and `childResult(...) (string, bool, error)`. Follow-up 62 already notes that `case runErr != nil` at `spawn.go:195` should be `default`. Done in #98 (v1.0.0-dev4). |
| C9 | `(ShellTool).Execute` (`tools/shell.go:139`) | cognitive 36 | `prepareScript` (folder tracking file, sudo pipe, wrappers), `runCommand(cmd) (output string, waitErr, startErr error, killed bool)` and `shellResult(...)`. Keep the deferred notice append, because the timeout results depend on it. |
| C10 | `(*ChatComponent).renderEntry` (`tui/chat.go:351`) | cognitive 45 | One function per entry kind: `renderUserEntry`, `renderAssistantEntry`, `renderThinkingEntry` and `renderNoticeEntry`. Check with the golden files and `BenchmarkStreamingRender`. |
| C11 | `(*Model).sessionStrip` (`tui/strip.go:98`) | cognitive 53 | `stripItems() (items []string, pinned int, finished []string)`, `finishedTile(...)` and `fitChips(items, pinned, used, width) (keep []bool, hidden int)`. |
| C12 | `runTUI` (`cmd/gohome/tui.go:35`) | cognitive 31 | Move the wizard save callback (`tui.go:172-205`) into a named function, and the `SlashCallbacks` setup (`tui.go:112-137`) into another. |

### Flagged, but best left as is

These are flat `switch` statements with one short case per event, key or step. Splitting them would scatter code that reads well in one place: `(*Model).handleAgentEvent` (`tui/model_agent.go:18`), `(*Model).Update` (`tui/model.go:575`), `handleNormalKey` and `handleTimelineKey` (`tui/model_keys.go`), `handleApprovalKey` (`tui/model_approval.go:32`), `(*ConfigWizard).buildStep` and `keepFor` (`tui/config_wizard*.go`), and `(Settings).validate` (`config/config.go:416`). `dibToPNG` (`clipboard/dib.go:24`) already has an optional item in the 12-11 pass.

The other flagged TUI and session functions (`wrapSingleLine`, `renderTable`, `historyToTimeline`, the `SelectListComponent` methods, `listingReader`, `repairToolResults`, `escapeLen`, `jpegOrientation`, `tokenize`) were not read closely enough in this pass to suggest a split. They are listed in the appendix.

### Wasted work seen while reading

- **Compaction lines are decoded twice.** `lastCompactionLine` (`session/load.go:240-250`) fully decodes every compaction line to find the last valid one. The main pass then decodes each compaction line again (`load.go:192-208`), including the ones before the last, which have no lasting effect: the last compaction replaces the history completely. In the main pass, skip a compaction line when `line < lastCompaction`. The loaded session stays the same.
- **`rulePrefix` parses a rule's regex on every call** (`guard/compile.go:105-107, 171-178`), but only for commands that start with `NAME=value`. Working it out once in `Compile` and `AddProject` would avoid that. Low value.

## 4. Suggested order and checks

Order:

1. ~~R1, with its test (follow-up 70). It is small, it fixes a real problem, and C5 moves the same code.~~ Done in #101 (v1.0.0-dev5).
2. D1 and D2. Small and safe.
3. Comments for the five unwritten rules in section 1.
4. C5 to C8 (agent), then C3 and the double decode (session), C2 and C9 (tools).
5. ~~D3 with C1 (stream translators).~~ Done in #101 (v1.0.0-dev5), with D3 replaced by the iterators of D-L1.
6. C10 to C12 (TUI and startup).
7. C4 (guard) last, on its own branch, only if wanted.
8. ~~R2 as a follow-up item with a short design note.~~ Added as follow-up 71 (v1.0.0-dev4). Fixed in #101 (v1.0.0-dev5).

Before each step is merged, the same rules as the earlier passes apply:

- `go vet ./gohome/...`, `golangci-lint run ./gohome/...` and `go test -race ./gohome/...` pass. `go vet -tags e2e ./gohome/test/e2e/` and `GOOS=windows go vet ./gohome/...` build.
- The TUI golden files and `docs/design/*.html` regenerate with no diff (`go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`).
- Flowchart anchors keep their names.
- Render path changes (C10, C11) are no slower in `BenchmarkWheelStep` and `BenchmarkStreamingRender`.
- Guard changes (D1, C4) also pass `bash inference/denylist-test.sh`.
- No new dependencies (size guard, follow-up 34).
- At the end, a live test of the binary with the `gohome-full-test` skill, on both wires.

## 5. Not proposed again

The earlier passes turned these down, and this review does not change that:

- One shared bidi list and text cleaner beyond `tools.IsBidiControl`. The two cleaners have different rules.
- The "session shell folder, else a default" lookup (`autoclass.go:101`, `tools/session.go:46`). The two follow different rules.
- One "marshal or panic" helper, one key masking helper, one "first line of untrusted text" helper.
- One `file://` parser for `image.resolve` and `parseURIList`.
- Moving early stream retries out of `Turn` into `common.StreamRequest`.

## Appendix: complexity findings

From `golangci-lint` with the thresholds above, production code only, sorted by file.

| File:line | Function | Finding |
|---|---|---|
| `cmd/gohome/app.go:195` | `openSession` | nestif 7 |
| `cmd/gohome/headless.go:191` | `runHeadless` | nestif 9 |
| `cmd/gohome/tui.go:35` | `runTUI` | cognitive 31; nestif 7 at `:160` |
| `internal/agent/compact.go:172` | `(*Agent).compact` | cyclomatic 27 |
| `internal/agent/run.go:24` | `(*Agent).Run` | cognitive 58 |
| `internal/agent/spawn.go:126` | `(*Agent).runChild` | 103 lines |
| `internal/agent/turn.go:36` | `(*Agent).Turn` | cognitive 46 |
| `internal/clipboard/dib.go:24` | `dibToPNG` | cognitive 46; nestif 6 at `:70` |
| `internal/config/config.go:416` | `(Settings).validate` | cognitive 28 |
| `internal/guard/compile.go:80` | `(*Whitelist).Allows` | cognitive 26 |
| `internal/guard/interp.go:67` | `ValidatePattern` | cognitive 29 |
| `internal/guard/interp.go:183` | `splitWords` | cyclomatic 21 |
| `internal/guard/interp.go:229` | `(literalWords).check` | cognitive 66 |
| `internal/guard/interp.go:404` | `unsafeAt` | cognitive 28 |
| `internal/image/orientation.go:15` | `jpegOrientation` | cognitive 30 |
| `internal/image/paths.go:72` | `tokenize` | cyclomatic 22 |
| `internal/llm/anthropic/translate.go:71` | `translateEvents` | cognitive 96 |
| `internal/llm/openai/translate.go:119` | `translateEvents` | cognitive 119 |
| `internal/session/list.go:174` | `listingReader` | cognitive 30 |
| `internal/session/load.go:37` | `Load` | cognitive 79 |
| `internal/session/validate.go:48` | `repairToolResults` | cognitive 29 |
| `internal/tools/html_text.go:26` | `htmlToText` | cognitive 112 |
| `internal/tools/shell.go:139` | `(ShellTool).Execute` | cognitive 36 |
| `internal/tools/web_fetch.go:163` | `(WebFetchTool).Execute` | cyclomatic 26 |
| `internal/tui/ansi.go:160` | `wrapSingleLine` | cognitive 47 |
| `internal/tui/ansi.go:402` | `(*sgrState).apply` | cognitive 26 |
| `internal/tui/approval.go:185` | `renderApprovalOverlay` | cyclomatic 24; nestif 6 at `:200` |
| `internal/tui/chat.go:266` | `(*ChatComponent).Render` | cognitive 32 |
| `internal/tui/chat.go:351` | `(*ChatComponent).renderEntry` | cognitive 45 |
| `internal/tui/chat.go:454` | `renderToolEntry` | cognitive 28 |
| `internal/tui/chat.go:701` | (block in `chat.go`) | nestif 6 |
| `internal/tui/chat_layout.go:23` | `(*ChatComponent).layout` | cyclomatic 22 |
| `internal/tui/config_overlay.go:72` | (block in `config_overlay.go`) | nestif 6 |
| `internal/tui/config_wizard.go:294` | `(*ConfigWizard).buildStep` | cognitive 30 |
| `internal/tui/config_wizard_current.go:83` | `(*ConfigWizard).keepFor` | cognitive 50 |
| `internal/tui/editor.go:365` | `(*EditorComponent).HandleInput` | cognitive 31 |
| `internal/tui/history_convert.go:11` | `historyToTimeline` | cognitive 40 |
| `internal/tui/markdown.go:193` | `renderTable` | cognitive 41 |
| `internal/tui/model.go:575` | `(*Model).Update` | cognitive 37 |
| `internal/tui/model_agent.go:18` | `(*Model).handleAgentEvent` | cyclomatic 25 |
| `internal/tui/model_agent.go:342` | `(*Model).afterAgentEvent` | cyclomatic 19; nestif 6 at `:386` |
| `internal/tui/model_approval.go:32` | `(*Model).handleApprovalKey` | cyclomatic 26 |
| `internal/tui/model_keys.go:64` | `(*Model).handleNormalKey` | cyclomatic 21 |
| `internal/tui/model_keys.go:154` | `(*Model).handleTimelineKey` | cyclomatic 22 |
| `internal/tui/model_slash.go:313` | `(*Model).LoadResumedSession` | cognitive 26 |
| `internal/tui/sanitize.go:136` | `escapeLen` | cyclomatic 22 |
| `internal/tui/selectlist.go:62` | `(*SelectListComponent).Render` | cognitive 39; nestif 7 at `:97` |
| `internal/tui/selectlist.go:140` | `(*SelectListComponent).HandleInput` | cognitive 27 |
| `internal/tui/statusbar.go:54` | `(*Model).statusBar` | cyclomatic 20 |
| `internal/tui/strip.go:98` | `(*Model).sessionStrip` | cognitive 53 |
| `internal/tui/subagent_line.go:192` | `renderSubagentLine` | cyclomatic 22 |
