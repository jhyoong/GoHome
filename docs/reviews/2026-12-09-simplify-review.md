# Simplify review (2026-12-09)

A pass over every file in the project to find code that can be removed or made simpler with no change in behavior: dead code, repeated patterns, needless logic, and comments that add nothing. Line numbers refer to commit `ac88e21`.

Problems found along the way that need a behavior change are not part of this plan. They are listed at the end and added to `docs/FOLLOWUP_TASKS.md` as items 132 to 157.

## How the project was checked

- Nine read-only review passes, one area each. Every production and test file was read: `cmd/gohome` with `test/e2e` and CI; `agent`; `guard` with `headless`; `llm`; `config` with `session`; `tools` with `autoclass` and `sysprompt`; and three TUI areas (rendering and widgets; Model, handlers and approval; overlays, wizard and test infrastructure).
- `golangci-lint` with `dupl` (threshold 60), `funlen`, `gocognit`, `unparam`, `gocritic` and `nilnil` on top of the normal set.
- Each "unused" claim was checked with a grep over the whole repo. The main claims were checked again by hand: `RegisterSubagentTool` has one caller; `state.Model()` and `ModelConfig()` are used only together; chroma's `Get` never returns nil; `History.Next` never resets `pos`; `Guard.Yolo()` is test-only; `Compile` always returns a nil error.
- Size at the start: 22,859 lines of production Go and 41,594 lines of test Go.

## Summary

| Area | Production | Tests | Comments |
|---|---|---|---|
| `cmd/gohome`, `test/e2e`, CI | ~60 | ~470 | ~45 |
| `agent` | ~110 | ~1,150 | ~40 |
| `guard`, `headless` | ~85 | ~675 | ~45 |
| `llm` | ~53 | ~1,200 | ~30 |
| `config`, `session` | ~45 | ~950 | ~50 |
| `tools`, `autoclass`, `sysprompt` | ~45 | ~380 | ~25 |
| TUI rendering and widgets | ~185 (+20 optional) | ~500 | ~45 |
| TUI Model, handlers, approval | ~170 | ~650 | ~75 |
| TUI overlays, wizard, test infrastructure | ~160 | ~750 | ~25 |
| **Total** | **~900 (4%)** | **~6,700 (16%)** | **~380** |

Comment lines are counted inside the production and test columns.

- Production code is already lean. The duplicate-code scan at a low threshold found one repeated block (`tui/editor.go`). The production savings come from dead branches, wrappers that only forward a call, hand-written loops that the standard library covers, and small repeats inside packages.
- Most of the savings are in tests: repeated setup, near-copies that can be one table, tests of struct literals or of the fakes themselves, tests fully covered by another test or a golden file, and about 21 hand-written fake LLM clients.
- The test estimates are upper bounds from the reviewers. Expect about 5,000 once the merges are done.
- No orphan golden files: the 34 `TestSnapshots` subtests match the 34 files in `testdata/TestSnapshots`.

## Decisions

1. **Old-version files are not loaded.** No fallback logic for files from older versions (see the "no old-version compat" rule).
   - Session files whose `session_start` has no `startedAt` are not listed or loaded. `List` skips them and writes one warning to the log. `Load` returns an error that says the file is from an older gohome version. The `ts` fallback in `session/load.go:94-99` and `session/list.go:199-203` goes.
   - The special error text for a plain-string `systemPrompt` (`config/systemprompt.go:30-31`) goes. A string is still rejected, with the general "systemPrompt must be an object ..." error.
2. **The always-nil errors stay.** `guard.Compile`, `CompileDenylist`, `LoadWhitelist` and `LoadDenylist` keep their error results.
3. **`TruncateText` stays as it is.** It is not rewritten on top of `takeWidth`.
4. **Unused JSON decode fields in the SSE parsers are removed.** The fields are `Type` in four Anthropic payload structs (the outer one only; `ContentBlock.Type` and `Delta.Type` are used), `msgStartUsage.OutputTokens`, and OpenAI `chunkDelta.Role`, `chunkToolCall.Type` and `chunkChoice.Index`.
   - Both parsers choose the case from the SSE event name or other fields, never from these, and nothing else reads, logs or builds them.
   - The only change: if a server sent one of these keys with the wrong JSON type (for example `"index": "0"`), the turn fails today with a decode error. After the change that key is ignored and the stream decodes. A wrong type in a field gohome uses still fails as before.
5. **Not doing.**
   - A shared base struct for the Anthropic and OpenAI clients. About 33 lines net, but it adds callback indirection and exported embedded fields (same conclusion as the 2026-12-07 review).
   - A shared test package for the wire test helpers. Only about 27 lines per package are identical.
   - Replacing `StripAnsi`, `VisualWidth` and `TruncateText` with `x/ansi`. Reset and width rules differ, so frames would change.

## Rules for every step

One branch (`refactor/simplify`), one commit per step or sub-step. Before the next step:

1. `go vet ./gohome/...`, `golangci-lint run ./gohome/...` and `go test -race ./gohome/...` pass. `go vet -tags e2e ./gohome/test/e2e/` compiles.
2. The TUI golden files and `docs/design/*.html` regenerate with no diff. The only allowed diff is a flowchart anchor that a step moves on purpose (step 3, `st_modes`).
3. Test coverage per package does not drop below the step 0 baseline.
4. Changes on the render path are checked with `BenchmarkWheelStep` and `BenchmarkStreamingRender`, and must not be slower.
5. Flowchart anchors keep their names unless a step says otherwise. Tool `Name()` methods stay one-line `return "x"`, because the flowchart coverage test parses them. `Reason: "x"` literals stay inside composite literals at their call sites.
6. At the end: a live test of the binary with the `gohome-full-test` skill.

## Plan

### Step 0: baseline

- Record `go test -coverprofile` per package and the two benchmark results.

### Step 1: dead code (~120 production lines)

- `session/events.go:87-89, 131-132`: the `TurnDone` event. Nothing in production writes it. Remove `TestEncodeTurnDone` and the emit in `headless/integration_test.go:129`.
- `session/session.go:19-22`: the `NewID` error branch. `crypto/rand.Read` cannot fail since Go 1.24.
- `agent/subagent_wire.go` (whole file): `RegisterSubagentTool` forwards to `Tools.Register(tools.NewSubagentTool(a))` and has one caller (`cmd/gohome/app.go:349`). The compile-time assertion repeats what `NewSubagentTool` already requires.
- `agent/state.go:153-165`: `Model()` and `ModelConfig()`. The only caller (`cmd/gohome/sessions.go:146-147`) can use `ModelSettings()`.
- `guard/yolo.go:14-18`: `Guard.Yolo()` is test-only; tests read `g.yolo.Load()`. Move `SetYolo` to `auto.go` and delete `yolo.go`. `Guard.Auto()` stays: it is the anchor of node `g_auto`.
- `tools/shell_dir.go:94-106`: `projectPath` calls `filepath.Rel` again after `withinDir` did; its error branch cannot run. `withinDir` returns `(rel, ok)` instead.
- TUI:
  - `markdown.go:460-467`: the `init` that replaces nil chroma styles. `Get` returns `Fallback`, never nil.
  - `editor.go:216-233`: `InsertRune` is test-only (13 call sites). Tests use `InsertText(string(r))`.
  - `editor.go:462-464` and the `browsing` field: the branch cannot run, and `e.browsing` always equals `e.history.Browsing()`. Up, Down and the three resets then use `history` directly. `history.go:39-41` stays as the single source.
  - `history.go:11-13`: the `maxSize <= 0` default; the only call is `NewHistory(100)`.
  - `approval.go:20-21`: the `approvalReqMsg` alias, missed by the last cleanup.
  - `model_agent.go:23-24`: the empty `EventThinkingDone` case.
  - `markdown.go:66-67, 145-147`: the `Document` and `ListItem` cases do the same as `default`.
  - `markdown.go:26`: `ansiReverse` is unused. `ansi.go:153` `ansiResetSeq` duplicates `ansiReset`.
  - Unreachable branches: `chat.go:398-400`, `editor.go:284-286`, `progress.go:30-32`, `model_approval.go:296,299`.
  - `export_test.go`: `Chat()`, `Auto()`, `GetPendingMessages()` and `ScrollTop()`; in-package tests read the fields.
- `cmd/gohome`:
  - `sessions.go:89-91`: the `c == nil` guard in `removeBlank` exists only for tests. Set `created` in the test fixture.
  - `closeWriter`'s error and the `int` from `applyModelConfig` / `activateModel` (`app.go:270-312`) are never used.
- Old-version files (decision 1): `session/load.go:94-99`, `session/list.go:199-203`, `config/systemprompt.go:30-31`. Add the skip with a log warning in `List` and the error in `Load`.
- Unused decode fields (decision 4): `anthropic/translate.go:15, 23, 29, 42, 55` and `openai/translate.go:18, 29, 38`.

### Step 2: standard library (~200 production lines)

- `slices.Contains` / `ContainsFunc` / `Index` / `IndexFunc` / `Concat` / `Sorted(maps.Keys(...))`:
  - guard: `persist.go:56-66, 185-192`, `interp.go:334-341`, `compile.go:35-46, 65`, `load_denylist.go:26`
  - config: `config.go:421-425`, `repair.go:111-115`
  - tools and autoclass: `registry.go:31-37, 57-65`, `autoclass.go:149-153`
  - tui: `model_slash.go:332-337, 436-441`, `config_wizard.go:161-168, 640-648`, `config_wizard_save.go:146-150`, `session_browser.go:62-81`
  - cmd: `sessions.go:112-121`
- `maps.Copy`:
  - `config.go:332-334`, `repair.go:188-191` and `tui/config_wizard_save.go:64-67`
  - Always copy into a non-nil map. `maps.Clone(nil)` returns nil, which breaks repair mode.
- `cmp.Or`:
  - tui: `config_wizard.go` (`orDefault` and its 5 callers, `effectiveMaxTokens`, 587-590, 603-606), `config_overlay.go:78-81, 106-109, 124-127`, `tokens_overlay.go:43-46`, `statusbar.go:49-58, 73-84`, `model_keys.go:362-368`
  - Same idea in tests: `flowchart_types_test.go:40-45`, `gallery_test.go:136-139`, `ansihtml_test.go:277-282`
- `min` / `max` clamps:
  - `chat.go`: 74-77, 133-146, 163-167, 295-307, 344-360, 364-365
  - `chat_layout.go`: 166-169, 178-194
  - `editor.go`: 111-114, 149-156, 164-167, 187-191, 289-292, 338-341, 357-360
  - `diff.go`: 51-58
  - `progress.go`: 22-28, 49-55
  - `selectlist.go`: 72-85, 115-118
  - `statusbar.go`: 65-71, 127-130
  - `band.go`: 20-23
  - `help_overlay.go`: 41-59, 80-90
  - `tokens_overlay.go`: 38-41
  - `filesearch.go`: 110-113
- Small idioms:
  - `strings.CutPrefix` (`guard/denylist.go:43-44`) and string concatenation in place of `Sprintf` (`denylist.go:85`)
  - `strings.Join(slices.DeleteFunc(...))` (`sysprompt.go:61-69`)
  - `wg.Go` (`cmd/gohome/tui.go:199-204`)
  - `%*d` (`tui/diff.go:60-62`)
  - String concatenation in `editor.go:527-532, 548-554`
  - `var mdParser = goldmark.New(...).Parser()` (`markdown.go:31-36`)

### Step 3: repeated logic inside packages (~350 production lines)

- **agent**
  - One `emit(id, ev)` that sets `SessionID`, and one `notice(id, text)`. Together they replace 28 hand-built `Frontend.Emit` calls and the 6 notice blocks (`turn.go:294`, `retry.go:18`, `compact.go:102,129,137,294`).
  - `state.go:79-86` and `101-108`: Swap and DrainPending share one apply helper.
  - `turn.go:230-235`: call `emitTurnError`.
  - `turn.go:34-38` and `compact.go:233-237`: the 4096 max-tokens default is written once.
  - `compact.go:180-200, 215-231, 310-313`:
    - one guard is always true;
    - the `minRequired` check is implied by `splitIdx <= prefixCount`;
    - the copies become `slices.Concat`;
    - `beforeChars` is `messageBytes(oldMessages)`. Keep the `beforeTokens` loop, because that value is saved.
  - `compact.go:122`: `tools.WithSession` is not needed.
  - `spawn.go:142-147, 282-289`: `noSteerFrontend` is `childSteerFrontend` with a nil channel.
  - `run.go:195-197` and `spawn.go:191,196`: the nil-channel guards before a `select` with `default` do nothing.
  - `spawn.go:199-208`: the end reason becomes a switch.
  - `turn.go:273-292`: merge the two `usage != nil` blocks.
- **guard**
  - `load_denylist.go:31-47` and `load_whitelist.go:23-40`: one generic `loadJSONFile[T]` with the same log messages.
  - `check.go:93-111, 126-135`: one "allow, or ask for the sudo password" helper. Keep the `Reason` literals at the call sites.
  - `sudo.go:153-167`: merge `isSudoCommandOn` into `needsSudoPassword`.
  - `suggest.go:105-111, 137-161`: in `buildPrefix`, the `git`/`go`/`cargo` case equals `default`, and `join` can be inlined. Drop doc rule 6, which repeats rule 7.
  - `persist.go:87-92`: `filepath.Dir` never returns "".
  - `check.go:200-209`: one switch.
- **headless**: `frontend.go:52-59`, `NewInteractiveFrontend` calls `NewFrontend`.
- **llm**
  - `anthropic/client.go:48-55` and `openai/client.go:50-57`: inline `policy()`.
  - `openai/request.go:38-48`: one `openaiTextMessage` type.
  - `anthropic/translate.go:33-38`: reuse `msgStartUsage`.
  - `openai/translate.go:266-271`: call `finishReasoning`.
  - `openai/translate.go:144-172`: inline `emitToolCalls`.
  - Tool slices without the `len > 0` checks: `anthropic/request.go:106-113, 131-133` and `openai/request.go:116-126, 142-144`.
  - `anthropic/request.go:164-183`: merge `translateMessage` into the loop.
  - `openai/request.go:205-219`: one content branch.
  - `common/retry.go:177-200`: compute the delay once.
- **config and session**
  - `config.go:386-394`: inline `loadWithGlobal`.
  - `thinking.go:31-40`: reorder `ResolveThinking`.
  - `events.go:152-154`: rename `encode` to `EncodeEvent`.
  - `load.go:262-270`: one line-reader function.
  - `list.go:188-213`: decode into `SessionStart` and `UserMessage`.
  - `load.go:206-218`: `history = ev.History`.
- **tools**
  - `shell.go:229-254`: one path for start failure and wait.
  - `edit.go:55-59, 91-96`: one `ReplaceAll`.
  - `searxng.go:75-79` and `read.go:100-107`: small simplifications.
- **TUI rendering**
  - `editor.go:245-268`: `InsertNewline` becomes `InsertText("\n")`.
  - `editor.go:444-452, 467-475`: one `moveToRow` helper.
  - `markdown.go:92-133`: one `blockText` helper.
  - `markdown.go:386-397`: one shared reset write.
  - `strip.go:167-193`: a running count in place of the `hidden()` closure.
  - `chat.go:625-628`: `expandTabs` always gets 4.
- **TUI Model and handlers**
  - `focus.go:39-65`: one `focusStep(d)`.
  - One `scrollBy(delta)` for the wheel flush, `scrollPage`, `scrollApprovalPage` and Down (`model.go:623-631`, `model_keys.go:185-187, 229-241`, `model_approval.go:182-199`).
  - `pendingToolEntry` and `toolStatus`, shared by `onToolResult` and `historyToTimeline` (`model_agent.go:148-192`, `history_convert.go:62-87`). Read `e.ToolName` before the sudo notice append.
  - `approval.go:196-199, 209-218, 262-291, 355-402`: one `boxW`, one `infoLines` helper, and the editing branch folded into the menu branch.
  - `model_approval.go:37-158, 319-326`: one `chooseApprovalOption(i)`. `tea.Batch` of 0 or 1 commands needs no slice.
  - `model.go:514-521, 554-563`: one steer drain.
  - `model.go:457-460, 884-890`: one `baseChatHeight()`. `approvalMaxHeight` uses `overlayHeight()`.
  - `model_submit.go:98-133`: one `trySteer` helper.
  - The delta check written three times: `model.go:583`, `model_agent.go:348,352`, `frontend.go:98`.
  - `pending.go`: becomes `renderPending(...)`, and the `Model.pending` field goes.
  - `model.go:29-36` and `model_agent.go:209-216`: embed `agent.TurnStats` in `TurnStatsData`, keeping `TPS`.
  - `model_external_editor.go` moves into `model_keys.go`.
  - `subagent_state.go:52-74`.
  - `model.go:843-854`: one overlay type switch.
  - Small items: `model.go:684, 740-741`, `frontend.go:17-20, 59-60`.
- **TUI overlays and wizard**
  - `model_slash.go:224-268`: one `setModel(name)` for `/model <name>` and the selector.
  - `model_selector.go:59-68` and `session_browser.go:84-94, 115-116`: embed `*SelectListComponent`.
  - `model_selector.go:12, 48-52`: drop the unused `model` callback argument and the `configs` field.
  - The 7 `slash*` functions that always return a nil `tea.Cmd`.
  - `config_wizard.go` `buildStep`:
    - the prompt becomes the first argument of `selectStep` and `textOnly`;
    - drop the `group` and `title` fields and `stepTitle()`, and read `stepTitles[w.step]` in `Render`;
    - optional `numberStep` helper.
  - `config_wizard_current.go:164-175`.
  - `filesearch.go:116, 139, 169-171` and `config_overlay.go:134-141`.
- **cmd/gohome**
  - `loop.go:117-143`: `drainPendingSwap` sends the swap event once.
  - `loop.go:59-72`: one `drainPendingSwap` call. The anchors `st_loop` and `ss_write_fail` stay.
  - `auto.go:14-21`: move `validateModeFlags` into `resolveApprove` and drop `main.go:111-113`. Point the flowchart node `st_modes` at `resolveApprove` and regenerate `docs/design/`.
  - `app.go:46-49, 108` and `tui.go:147-150`: drop `repairCurrent`. Both wizard paths read the global file anyway.
  - `main.go:139-164`: one loader for `printConfig` and `printSystemPrompt`. Keep `maskAPIKeys`'s `len == 0` return.
  - `tui.go:221-224`, `headless.go:122-124`: close the log file once in `main`. "gohome exiting" stays TUI-only.
  - A `(*session.Session).StartEvent()` helper for the `SessionStart` literals in `app.go:211-219`, `sessions.go:146-163` and `agent/spawn.go:76`.
- **Optional, medium risk, benchmark first.** One iterator for the five "skip an ANSI escape, else take the next grapheme" loops (`ansi.go:46-78, 189-214, 442-462, 468-483`, `chat.go:636-661`). About 20 lines.

### Step 4: comments (~380 lines)

- **Wrong or stale, fix:**
  - `cmd/gohome`:
    - `main.go:42-43`: `--version` does not need home or the working folder.
    - `main.go:187`: the log path is wrong.
    - `app.go:364, 367-368`: they say "main" does this; it is `newApp`.
    - `tui/model.go:388`: says "from main.go".
  - agent:
    - `run.go:79, 103` "during compaction": compaction now runs before the turn, ADR-013.
    - `turn.go:284-285`.
    - `spawn.go:175-176`.
    - `state.go:50, 58`.
  - `openai/translate.go:94-109`: tool calls are sent at `[DONE]` or EOF, not on `finish_reason`. `emitToolCalls` says "index order"; it is start order.
  - `session/load.go:17-43`: shorten to the non-obvious rules.
  - TUI:
    - `chat.go:272-277, 599-603, 686-688`.
    - `editor.go:53, 402`.
    - `model.go:40, 153-154, 222-224, 764`.
    - `model_agent.go:13, 333`.
  - `inference/Dockerfile:8-9`: this image is not used in CI.
  - Tests:
    - `config_test.go:96`.
    - `tui_snapshot_test.go:345-347`, plus the repeated `(d3)` and `(d4)` labels.
    - `tools/shell_test.go:87-88, 99, 263, 267`.
    - `tools/read_test.go:120`.
    - `smoke_test.go:267`.
    - `test/e2e/README.md`: add `TestE2ECompactKeepsTask`.
- **History notes, remove.** "Task 2.1", "Task 6.7", "Task 7", "Task 7.5", "Task 10.x", "Task 11.14", "Task 11.16" and "Task 4.x"; "follow-up 77", "follow-up 78" and "follow-up 112"; "item 31"; "audit item D2"; "(the fix we're testing)"; "as before".
- **Comments that repeat the code, remove.**
  - Production: `guard/persist.go` (10), `shell.go` (6), `markdown.go` (11), `ansi.go` (6), `editor.go` (7), `diff.go` (4), `model_approval.go` banners, `anthropic/request.go` (10 "wire shape" lines), `run.go`/`spawn.go`/`turn.go` (about 18), and the "relative path" line repeated in `read.go`, `write.go` and `edit.go`.
  - Tests: step comments in `tui_test.go`, `context_warn_test.go`, `load_test.go`, `list_test.go`, `smoke_test.go` and `persist_test.go`. Most of these go with step 5.

### Step 5: tests (~5,000 to 6,700 lines)

Each sub-step is one package and one commit. Coverage must not drop.

Patterns used everywhere:
- Turn near-duplicate tests into tables.
- Delete tests that only check struct literals, constants or the fakes themselves, or that another test or golden file fully covers.
- Add shared setup helpers.
- Replace teatest polling (2 s `WaitFor`) with direct `Update`/`View` calls where the test does not need a running program.

1. **agent (~1,150)**
   - spawn_test.go:
     - Merge the three child-file tests (182-422).
     - Fold the session-ended and end-reason tests into `TestSpawnEndReasons`.
     - Delete `CustomSystemPrompt` and `ResumeDefaultSystemPrompt`.
     - Use `buildSpawnParent` and one child-file finder.
   - compact_test.go and stream_end_test.go:
     - A `chat(texts...)` helper replaces the `dupl` hits.
     - Make tables of `ShouldCompact_*`, the too-short cases and the stream-error cases.
     - Delete `StripsToolBlocks`.
   - turn_test.go: delete four thinking and text tests that `BlocksInArrivalOrder` and `TextDeltaAndTurnDone` cover, and fold the `Overloaded*` tests into the stream_retry tables.
   - run_test.go and cancel_test.go:
     - Merge the deny tests, the steer-skip tests and the denylist tests.
     - Use `compileDenyGuard` and `compileYoloGuard`.
   - Shared fakes:
     - `fakeClient` records requests, so `capturingClient` (13 sites) can go.
     - `fakeRecorder` gets `count`, `first` and `notices`, and loses its unused fields.
     - `readJSONLEvents` uses `readJSONLLines`.
   - Delete `agent_test.go`, `TestEventStruct`, `TestClientGetterSetter` and `TestSafeExecute_Panic`, plus the `state_test` subsets. Keep `TestEventKindConstants`: it pins the headless JSONL wire values.
2. **llm (~1,200)**
   - Compare whole request bodies to exact JSON strings (`anthropic/request_test.go:11-212`, `openai/request_test.go:11-227`). This also adds a test for the OpenAI `"content":null` case.
   - Make tables of the thinking, effort, max-tokens, no-tools and no-system tests.
   - Move the byte-identical `timeout_test.go` files, and the HTTP error, auth and custom-header tests, into package `llm` as tables over both wires. This adds custom-header coverage for Anthropic. Keep `TextFixture` in each package.
   - common:
     - Delete tests covered by others (`sse_test.go:112-152`, `stream_test.go:248-273`, `timeout_test.go:73-90`, `retry_test.go:48-70`).
     - Use `slices.Collect`.
     - Make tables of the `RetryAfter` and usage tests.
     - Delete the four `types_test.go` tests of in-memory constants. Keep the JSON round trip and `BlockThinking`.
   - translate tests: one "find TurnDone" helper (7 copies) and a per-package `translate(frames...)` helper.
3. **config and session (~950)**
   - config_test.go: about 17 merge tests become one raw-JSON table of `{global, project, want}` cases, plus one "every key decodes" case. Raw JSON also catches struct-tag typos.
   - Make tables of `LoadAnnotated`, `ResolveAPIKey`, `CheckModel` and `Diagnose`, and the `skeleton_test` and `ResolveEditor` tests.
   - load_test.go: a `loadEvents` helper, one `DeepEqual` against the expected history in `TestLoad`, and merge the numbering tests.
   - events_test.go: one table that compares full JSON; the `assert*Field` helpers go.
   - validate_test.go: one history with every form.
   - list_test.go: one `writeSession` helper.
   - Merges in writer_test.go, session_test.go and paths_test.go.
4. **TUI (~1,900)**
   - tui_snapshot_test.go:
     - The ten approval subtests become one table with `fcApproval`. Keep the names, so the goldens do not change.
     - A `sendEv(m, sid, evs...)` helper replaces about 40 event literals.
     - One completed-child setup.
     - Tables for the edit-diff and wizard subtests.
     - Remove the dead `view1`.
   - approval_test.go: ten teatest tests become one direct table, plus one teatest test.
   - slash_test.go, integration_test.go and the teatest tests in `statusbar_test.go`, `strip_test.go` and `tool_test.go`: run directly, or through one `startTM`/`waitOut` helper.
   - Package `tui` helpers:
     - `newSudoTestModel` (24 copies), `typeAndEnter` (38 copies) and `sendEv`;
     - one `sendReq(m, guard.ApprovalRequest)`;
     - `requireReply` replaces `recvDecision`;
     - one `stripAll`;
     - one `sizedModel(w, h)`.
   - Delete:
     - `help_overlay_test.go`;
     - `TestSlashYoloTogglesYolo`, `TestConfigEditMsg_Type`, and `TestSkeletonRender` / `TestSessionViewTimelineRender` / `TestAgentEventTokenDelta` (covered by goldens);
     - chat tests covered by `chat_tool_test.go` and the cache tests.
   - Tables:
     - history_convert_test.go, context_warn_test.go and filesearch_test.go `ScoreResults`;
     - editor_test.go, ansi_test.go, spinner_test.go, selectlist_test.go and sanitize_test.go;
     - the wizard test helpers.
   - flowchart_coverage_test.go: loop over `lists` directly and add `mustFcLists(t)`. The checks keep their strength.
5. **guard and headless (~675)**
   - One shell-input helper in place of three.
   - Tables for the decision outcomes, summaries, the denylist, loaders, `suggest` and `AwaitUserInput`.
   - Delete `whitelist_test.go`, `yolo_test.go` (add a `SetYolo(false)` check to `TestAutoYoloMutuallyExclusive`) and `defaults_test.go:5-27`.
   - `persist_test` helpers.
   - headless `integration_test.go`: use `AddUserMessage` and drop `TurnDone`.
6. **cmd/gohome and e2e (~470)**
   - main_test.go:
     - `startLoop(t, fe, client)` replaces five copies of the input loop setup.
     - `waitFor` replaces six poll loops and two fixed sleeps.
     - One `scriptClient` replaces five fake clients; this also clears the `nilnil` warning.
   - headless_test.go: a `headlessApp` helper.
   - Tables in `auto_test.go` and for `startupPlan`.
   - smoke_test.go:
     - one "last assistant text" helper (10 copies);
     - `newE2EAgent(maxTokens)`;
     - a top-level `text(role, s)` helper;
     - one JSONL loop helper.
7. **tools, autoclass and sysprompt (~380)**
   - One `runTool` helper in place of eight.
   - `skipOnWindows` in place of 17 inline checks.
   - One table for the tool names and schemas.
   - Tables for the subagent, `htmlToText`, `parseVerdict` and `Build` tests.
   - Delete `tool_test.go`, `sudo_test.go` and three `session_test.go` tests.
   - `new("x")` in place of `str()` and `boolp()`.
8. **Fix weak tests found by the review.** No behavior change.
   - `guard_test.go:439-447, 638-648`: the rule `^sudo apt` does not match `sudo true` or `sudo ls`, so the password-only path, and `askSudoPassword`'s error and Refuse branches, have no test. Use a matching command.
   - `history_test.go:75-85`: assert `len(h.entries) == 1`.
   - `statusbar_test.go:86-88`: it passes on any "?".
   - `TestBash_DefaultTimeoutCapApplied`: check that a value above the maximum is capped.

### Step 6 (optional): shared test helpers across packages

Only after step 5, which removes many of the copies first. These go in packages imported only by tests, so the binary does not change.

- One scripted fake `common.Client` (events per call, recorded requests). About 21 copies today, in `cmd/gohome`, `agent`, `headless` and `autoclass`.
- One recording frontend: `fakeRecorder`, `recorderFrontend`, e2e `recordingFrontend` and guard `fakeFrontend`.
- One session-file writer for tests (about 38 `session.OpenWriter` call sites), and one settings-file writer (`writeRaw`, `writeCfg`, `writeSettings`).
- `tuitest.WaitFor(t, tm, s)` for the teatest polling.
- One `SessionState` fake (`tools`, `guard`, `autoclass`).

### Step 7: CI

- `gohome-ci.yml:66-81`: build the three Unix targets in one loop. Job names stay the same.
- Use `go-version-file: go.mod` in place of seven `go-version: "1.26.11"` pins, and update the Go version note in AGENTS.md.
- `.golangci.yml:3-9` lists exactly the default linters. Keep it, because it states the set on purpose.

## Production helpers repeated across packages

Not in the plan. Each one joins code with different rules, so it is not a pure cleanup.

- The bidi character check exists three times: `tools/clean_text.go:64`, `tui/sanitize.go:73` and inline in `guard/suggest.go:121`. A comment says the lists must match.
- Two terminal sanitizers with different rules: `tools.cleanText` and `tui.sanitizeText` (see item 147).
- The "session shell folder, else a default" lookup is in `autoclass.go:94` and `tools/session.go:41`.
- "Marshal or panic": `config.mustMarshal` (HTML-escaping, see item 145) and `tui.rawJSON`.
- The usage total (input + output + cache) is summed by hand in `agent/compact.go:31,59`, `tui/statusbar.go:31` and `session/load.go:242`. A `common.Usage.Total()` method would cover all four.
- First line of untrusted text: `cutLabel`, `firstLineReason` and `subagentCallTask` (`subagentTask` differs).
- Key masking: `maskKey` in the wizard keeps the last 4 characters; `maskAPIKeys` in `--config` hides the whole key.

## Problems found that change behavior

Added to `docs/FOLLOWUP_TASKS.md`:

- Safety and guard: 132 to 136.
- Agent and subagents: 137 to 140.
- LLM wire: 141 and 142.
- Sessions: 143 and 144.
- Config: 145.
- Tools: 146 to 148.
- TUI: 149 to 152.
- Structure and CI: 153 to 155.
- Testing gaps: 156 and 157.
