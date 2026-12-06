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

Filled in as each step is done.
