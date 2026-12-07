# Cleanup and refactor (2026-12-07)

Work on the "Structure and CI" section of `docs/TODO` (follow-ups 102, 103 and 104), plus a pass over the whole project for code that can be simplified. Core behavior must not change.

## How the project was checked

- Read `cmd/gohome`, `config`, `agent`, `session`, `llm`, `headless`, and the larger `tui` and `guard` files.
- `golangci-lint` with `unparam`, `dupl`, `unused`, `funlen` and `gocognit` on top of the normal set.
- A script that lists functions no production code calls.
- `go test -race ./gohome/...`: all 15 packages pass (macOS).
- `go vet -tags e2e ./gohome/test/e2e/`: compiles.
- `go mod tidy -diff`: no changes.
- Unstripped builds, as CI makes them: linux/amd64 18713 KB, darwin/arm64 18091 KB, darwin/amd64 19037 KB, windows/amd64 19124 KB.

## Findings

### `main.go` (102)

- 1000 lines. `main()` has a cognitive complexity of 136.
- The model client is built in 4 places: startup, `/model`, the setup wizard callback, and the auto mode classifier (`auto.go`).
- The startup model checks run 3 times: `config.CheckModel` (inside `startupPlan`), again in `main`, and again in `applyModelConfig`.
- The system prompt is built by `buildPrompt`, and its display text by 3 separate `sysprompt.Describe` calls.
- Compaction settings are split in two `Agent` fields (`CompactCfg`, `CompactPrompt`), and `agent.CompactConfig` copies `config.Compaction`.
- The context warning defaults are applied in `main` and again in `Model.SetContextThresholds`.
- The headless JSONL loop has drifted from `runLoop`. It never shows the "session not saved" notice, and it writes a `turn_done` line to the session file that nothing reads.
- The `/new` and `/resume` swap functions are closures inside `main`.
- `LoadAnnotated` calls `Load`, then reads both settings files again.

### Dead code (103)

All items on the list are still present, except `SessionState.CWD()`, which is already gone. `EventToolCallPartial` also has a flowchart node that must go with it.

### CI (104)

- `-race`, the e2e compile check and the `go mod tidy` check pass today, so they can be added as they are.
- The largest unstripped binary is 19.1 MB (Windows), so a 20 MB limit leaves about 1.3 MB.
- The size check is written 3 times across the two workflows.

### Other simplifications

- About 14 `Model` methods in `tui/model.go` exist only for tests. `ShowTokens`, `StatusBarForTest` and `SetSubmitHandler` are not used at all.
- Adding the user's message to the history and the session file is written 4 times: `runLoop`, headless, `deliverSteer` and `runChild`.
- `session.Load` returns the history and also sets `sess.History`. No production caller uses the returned copy.
- `session.Load` declares its own structs for events that already have named types.
- The type aliases `agentEventMsg` and `externalEditorMsg` are kept only "so existing code compiles".
- Unused parameters or results: `dispatchTool`'s first `ctx`, `fetchFail`'s error, `handleApprovalReq`'s `tea.Cmd`, and `pickResume`'s history.
- The help overlay height is computed by hand in `model_keys.go` although `overlayHeight()` exists.
- `headless.Frontend.ExitRequested` and `SessionState.SetClient` are used only by tests.

### Not changed now

- The long TUI handlers (`handleNormalKey`, `handleAgentEvent`, `handleSlashCommand`). The Bubble Tea v2 migration (57) rewrites key handling, so split them as part of it.
- The SSE parsers (`translateEvents`), `htmlToText` and `guard/interp.go`. They are complex but well tested, and they are wire or security code.
- The shared base struct for the Anthropic and OpenAI clients. Small gain; left out by choice.
- Moving `runHeadless` to `internal/headless`. It needs the same agent builder as the TUI path, so it stays in `cmd/gohome`.

## Decisions

- One input loop for the TUI and headless JSONL mode. Headless mode then:
  - shows the "session not saved" notice,
  - no longer writes the unread `turn_done` line,
  - removes a JSONL session file that never got input.
- `session.Load` returns only the session.
- The binary size limit is 20 MB.
- `Settings.WithDefaults()` is applied only to the settings used at runtime. `--config` output, `/config` and the saved files do not change.
- User-facing error text stays the same where possible.

## Plan

One branch (`refactor/v1-cleanup`), one commit per step. Each step must pass `go vet`, `golangci-lint`, `go test -race` and the flowchart and gallery check before the next.

1. CI (104): add `-race`, `go vet -tags e2e`, the `go mod tidy -diff` check and `govulncheck`. Run the tests in the release workflow before building. One size check script with a 20 MB limit.
2. Dead code (103): remove the list. Update ADR-017 and the flowchart.
3. Small cleanups: the items under "Other simplifications", and `session.Load` returning only the session.
4. Config: `Settings.WithDefaults()`. Merge `Load` and `LoadAnnotated` so each file is read once.
5. Split `main.go` (102):
   - `main.go`: flags, then the choice between TUI and headless.
   - `runtime.go`: one client builder, one agent builder, one system prompt, one compaction config.
   - `tui.go`: TUI setup, slash command callbacks, setup wizard, shutdown.
   - `sessions.go`: `/new` and `/resume` swaps, blank session cleanup.
   - `loop.go`: the shared input loop.
6. Docs: AGENTS.md, flowchart anchors, TODO and FOLLOWUP_TASKS.
7. Live test with the `gohome-full-test` skill before merge.

## Results

Steps 1 to 6 are on `refactor/v1-cleanup`, one commit each. Step 7, the live test, passed: `docs/reviews/2026-12-07-refactor-v1-cleanup-live-test.md`. It also raised Go to 1.26.11, because govulncheck found two reachable standard library vulnerabilities on 1.26.9 (on `main` too). Every step passed `go vet`, `go vet -tags e2e`, `golangci-lint`, `go test -race` (all packages, macOS) and the flowchart and gallery check.

### Size and complexity

- `main.go`: 1000 lines to 211. `main()` had a cognitive complexity of 136. The most complex function left in `cmd/gohome` is `runTUI` at 34.
- Non-test Go code: 22300 lines to 22210. Most of `main.go` moved into smaller files, with doc comments added. The gain is structure, not line count.
- Test code: 40316 lines to 40470 (new tests for `WithDefaults`, `newClient`, `pickModel`, the shared loop and headless blank-file cleanup; tests for removed code deleted).

### Step 1: CI (104)

- `gohome-ci.yml`: tests run with `-race` on ubuntu and macos. Windows runs without it, because the race detector needs cgo and a C compiler there.
- New `checks` job: `go mod tidy -diff`, `go vet -tags e2e`, `govulncheck` and the generated docs check (moved from the test job).
- `release.yml`: a test job (`go vet`, `go test` on all three systems) runs before the build. The CI workflow is not reused through `workflow_call`, because the release job downloads every artifact in the run and would pick up the CI binaries too.
- `.github/scripts/size-guard.sh` replaces three copies of the size check. Limit 20 MB. Checked with the four current builds (largest 19124 KB) and a 21 MB file (fails).
- `govulncheck` found two standard library vulnerabilities on Go 1.26.9 (GO-2026-6859, GO-2026-6809). Go is now 1.26.11, and govulncheck finds none.

### Step 2: dead code (103)

- Removed: `ProgressSink` and `NullSink` (so `Tool.Execute` has no sink parameter), `Result.Details`, `SessionState.ClearPending`, `EventToolCallPartial` and its flowchart node, the denylist `sources` map, `style.Theme.Timeline`, the editor's submit path and `!` border, the headless one-shot `AwaitUserInput` branch, and the "unknown command" branch.
- The shell output reader is now an `io.Copy` into the capped buffer, since nothing streams the output.
- A one-shot headless frontend now returns `ErrExit` from `AwaitUserInput`. Nothing calls it in one-shot mode.

### Step 3: small cleanups

- Test-only accessors moved to `tui/export_test.go`. `ShowTokens` and `StatusBarForTest` were removed. Ctrl+H and `/help` share `openHelpOverlay`.
- `Agent.AddUserMessage` replaces four copies. It gives the history and the saved event separate block slices, because the writer encodes on its own goroutine.
- `session.Load` returns only the session and decodes into the named event types. The cheap partial decodes for lines a compaction replaces are kept.
- Removed the `agentEventMsg` and `externalEditorMsg` aliases, `SessionState.SetClient` and production `headless.Frontend.ExitRequested` (both test-only), `dispatchTool`'s unused `ctx` and `handleApprovalReq`'s always-nil command.
- Kept: `fetchFail` returning `(Result, error)`. Each failure stays a one-line return.
- Found while checking `runChild`: resuming a subagent on a different model wrote two identical `model_change` lines, one from `resumeChild` and one from `SetModelSettings`. The `resumeChild` one is removed; a test now checks for exactly one. The task message is now saved after the model switch, not before. `Load` gives the same session either way.

### Step 4: config

- `Settings.WithDefaults()` replaces `EffectiveRenderThrottleMs`, `WebSearchConfig.Effective`, `Settings.Compaction`, the threshold block in `main` and the check in `Model.SetContextThresholds`. It keeps the old rules, including "warn >= crit or either above 1 resets both". A negative `renderThrottleMs` is kept as "off".
- The classifier limits keep their own methods, and a model's `maxTokens` default stays in `applyModelConfig`.
- `agent.CompactConfig` carries the compaction prompt; `Agent.CompactPrompt` is gone.
- `Load` and `LoadAnnotated` share one `load`, so each file is read once.

### Step 5: `main.go` split (102)

- `newClient` builds every LLM client: startup, `/model`, the setup wizard and `autoMode.model`.
- The startup model checks are no longer repeated in `main`; `startupPlan` already runs them.
- Headless JSONL mode uses the shared `inputLoop`. As decided, it now shows the "session not saved" notice, no longer writes `turn_done` to the session file, and removes a session file that never got input. A test checks the cleanup and fails without it.
- Smoke test of the binary with a throwaway `HOME`: `--version`, `--config` (key masked, no runtime defaults shown), `--show-system-prompt`, a usage error (exit 2), an unknown model, an unset `apiKeyEnv` (with the hint), JSONL with no input (exit 0, no file left), and a one-shot run against a closed port (exit 1, session file kept).

### User-facing text that changed

- Three startup errors lost their final full stop (staticcheck ST1005). "model config "x" not found. Check ..." now reads "model config "x" not found: check ...", the same as `config.CheckModel`.
- A client build failure reads `model config "x": cannot create LLM client: ...` at startup and for `/model`.
- After the setup wizard, a failed client build or model check shows one notice, "Could not set up the model: ...", instead of three different labels. A missing default model keeps its own notice.
- `autoMode.model` errors read `autoMode.model: model config "x" ...`.

### Follow-ups

- 128 (new): split the long TUI handlers as part of the v2 migration (57).
