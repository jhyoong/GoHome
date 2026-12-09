# Live test: refactor/simplify (HEAD 4b3acad)

Date: 2026-12-10. Plan: docs/reviews/2026-12-09-simplify-review.md.

## Setup notes

- The model `local-openai` (and the E2E config endpoint) points at 192.168.50.210:4000. That host was down ("host is down", ping 100% loss) during the run.
- Reachable local endpoint: 192.168.50.128:8080. It serves `local-direct-anthropic` (anthropic wire) and `local-mac-direct` (openai wire). `local-mac-direct` was used as the openai-wire stand-in.
- E2E was run with `GOHOME_E2E_ENDPOINT/WIRE/MODEL/API_KEY` set from `local-direct-anthropic` (anthropic wire, local IP). All endpoints used are local.
- Python steps ran in a throwaway venv, removed at the end.

## Results

| Area | Result |
|---|---|
| go vet, go test, golangci-lint (CI-pinned) | Pass (0 issues) |
| Build, 4 cross-builds, govulncheck | Pass. Branch 19672066 bytes vs base 19670210. No dep changes. No vulnerabilities. |
| E2E (anthropic wire, .128) | Pass, 12 tests. WebSearchSearXNG skipped (no SearXNG set). |
| E2E with e2e.config.json (.210) | Not runnable, host down (all tests failed on connection, not on code) |
| Headless local-direct-anthropic | Pass (T1, T2, T3) |
| Headless local-mac-direct | Pass (T1, T2, T3) |
| Headless local-openai | Not testable, host down |
| Compaction local-direct-anthropic | Pass, 8 summaries, all describe earlier turns |
| Compaction local-mac-direct | Pass, 5 summaries. Summary 5 says no tool calls were visible, but it still describes the user goal. Not a fail. |
| TUI local-direct-anthropic | Pass (below) |

## TUI checks (branch binary, local-direct-anthropic)

- Markdown and code: heading, list, bold and code block rendered, with several 256-color codes.
- Approval: [1] ran the command (file created). [3] denied (no file). Escape denied (no file, "Tool call denied" shown). [2] not tested on purpose.
- /model selector: opens, lists all models, Down+Enter switches, status bar updates, settings.json hash unchanged. `/model <name>` also works.
- /resume browser: opens and lists sessions.
- Decision 1: a session with `startedAt` removed from its header is not shown by `/resume`. `--resume` skipped it and started a new session, then later resumed the newest valid one.
- `--resume` in the same dir reopened the last session, appended to the same JSONL (19 to 21 lines) and answered a question about an earlier turn.
- /quit: session ended, no leftover gohome process.

## Bugs

No new bugs. One small existing quirk: when started with `--model X`, the `/model` selector marks the settings default model as "(current)" while the status bar shows X. The base (main) binary does the same.

## Not tested

- openai wire through the `.210` proxy (`local-openai`), host down.
- SearXNG web search E2E.
- Approval option [2].
- `--resume` with a stripped session loaded by explicit id (the CLI has no id argument). Load rejection is covered only by unit tests.
- Windows binary run (cross-build only).

## Scratch

/tmp/gh-bin.xSuo (binaries), /tmp/gh-work.*, /tmp/gh-proj.*, /tmp/gh-tui.*, /tmp/gh-nostart-backup.jsonl. BASE_SRC worktree removed.

## E2E rerun with default endpoint (2026-12-10)

Branch refactor/simplify, HEAD 4b3acad. Command: `go test -tags e2e ./gohome/test/e2e/ -v -count=1 -timeout 900s`, no env overrides.

Endpoint: local IP (192.168.50.210:4000), wire openai, model Studio-General. The endpoint answered HTTP 200 before the run. No keys are recorded here.

Result: 12 passed, 0 failed, 1 skipped. Total 76.2s.

| Test | Result | Duration |
| --- | --- | --- |
| TestE2ESmokeRoundtrip | pass | 2.31s |
| TestE2EHeadlessToolCall | pass | 2.24s |
| TestE2EHeadlessMultiTurn | pass | 0.91s |
| TestE2EAutoCompact | pass | 14.90s |
| TestE2ECompactKeepsTask | pass | 20.13s |
| TestE2EShellTool | pass | 3.34s |
| TestE2EWriteReadChain | pass | 3.83s |
| TestE2EEditTool | pass | 6.36s |
| TestE2EToolErrorRecovery | pass | 4.49s |
| TestE2ESubagentSpawn | pass | 4.01s |
| TestE2ESessionResume | pass | 2.76s |
| TestE2EInteractiveWithTools | pass | 9.84s |
| TestE2EWebSearchSearXNG | skip | 0.00s |

Skip reason: TestE2EWebSearchSearXNG skips because GOHOME_E2E_SEARXNG is not set.

Failure analysis: none. No test failed, so no flake re-run or main comparison was needed.

## Follow-up: SearXNG, approval options, headless and compaction (2026-12-10)

Binary built from HEAD f2e3fe7 (`/tmp/gh-bin-simplify/gohome`). All endpoints are local IPs.

### SearXNG setting

- `~/.gohome/settings.json` has `webSearch` with `backend: "searxng"`, `baseURL: "http://192.168.50.210:8081"`, `maxResults: 5`, `fetchMaxBytes: 50000`.
- This matches the README schema (key `webSearch`, `backend` must be `searxng`, valid http URL with a host). `gohome --config` shows the same values.
- `GET <url>/search?q=test&format=json` returns HTTP 200, so JSON output is enabled.

### SearXNG tests

| Test | Result |
|---|---|
| E2E TestE2EWebSearchSearXNG | pass on re-run (2 of 3 runs). The first run failed: web_fetch of a public stackoverflow page returned HTTP 403. The search part worked. This is the public site refusing the fetch, not gohome. |
| Headless web_search, local-openai | pass: web_search call, non-error result. The model also tried a non-existent tool `WebSearch` once (result "unknown tool", model recovered). |
| Headless web_search, local-direct-anthropic | pass: web_search call, non-error result |

### Approval options (TUI, local-openai, scratch dir)

The menu now has five items: [1] Allow once, [2] Allow always, [3] Deny and stop, [4] Deny and steer, [5] Deny and continue ([5] not tested).

| Option | Result |
|---|---|
| [1] Allow once | pass: a.txt created; a similar command prompted again |
| [2] Allow always | pass: with `touch e.txt`, file created, `./.gohome/whitelist.json` in the scratch dir got `^touch e\.txt`, a repeat ran with no prompt. The global whitelist was not touched (shasum unchanged, restore not needed). `echo hi > x` style commands (shell operator) get no suggested pattern, as the README says; pressing 2 then opens the pattern editor. |
| [3] Deny and stop | pass: nothing written |
| [4] Deny and steer | pass: model received the steer text and the command did not run |
| Escape | pass: denied, nothing written |

`/quit` left no gohome process.

### Headless and compaction

| Model | headless.sh (T1, T2, T3) | compact.sh |
|---|---|---|
| local-openai | pass, pass, pass | pass: 7 summaries, all describe the earlier turns, no tool errors |
| local-direct-anthropic | pass, pass, pass | pass: 8 summaries, all describe the earlier turns, no tool errors |

No bugs found, so no main comparison was needed.
