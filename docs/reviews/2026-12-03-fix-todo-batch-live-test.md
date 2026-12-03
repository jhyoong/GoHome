# Live test: fix/todo-batch

Date: 2026-12-03. Branch `fix/todo-batch` (TODO items 3-12). Branch binary and `main` binary built by `compare-binaries.sh`. Endpoints are local only (192.168.50.210, 192.168.50.128).

## What reaches the binary

`cmd/gohome/main.go`, `internal/config`, `internal/agent` (`compact.go`, `run.go`, `state.go`), `internal/guard/load_denylist.go`, `internal/session/list.go`, `internal/tools/subagent.go`, `internal/tui` (`config_wizard.go`, `model_slash.go`) and `internal/llm/anthropic/request.go`. No dependency or toolchain changes. Cross-builds are within the 25 MB limit. govulncheck reports the same 2 standard library findings on `main` and the branch.

## Results

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| Build, vet, lint (v2.15.0), unit tests | Pass | Pass |
| E2E suite (11 tests, web search skipped) | Pass, except `TestE2EShellTool` flaky (also fails 1 in 3 on `main`) | n/a |
| Headless T1-T3 | Pass | Pass |
| Compaction, main session, `autoCompact` not set (4 and 9 summaries, all describe earlier turns) | Pass | Pass |
| Compaction inside a subagent, `autoCompact` not set (2 compactions in the child, task finished) | Pass | Pass |
| Same subagent test on `main` | No compaction (confirms finding 3: it was off by default) | not run |

| Binary check | Result |
|---|---|
| `--config` masks every literal `apiKey` (5 of 5) and shows `autoCompact: true` | Pass |
| Model config without `contextWindow`: `gohome` stops with `model config "nocw": contextWindow is required` | Pass |
| Project entry with only `maxTokens` keeps the global `contextWindow`, `baseURL`, `wire` | Pass |
| `autoCompactMode: "percent"`: `gohome` stops with an error naming the valid modes | Pass |

| TUI check (tmux, 120x45, branch binary) | Result |
|---|---|
| Two instances in the same dir: quitting one removes only its own blank session; the other's file stays. Quitting the second removes its file | Pass |
| Markdown and Go code block with 256-color tokens (10 codes) | Pass |
| Approval `[1]` allow, `[3]` deny, `Escape` deny; only `approved1.txt` written | Pass |
| `/model local-direct-anthropic`: status bar shows the new model and its 200k window, settings hash unchanged | Pass |
| `/quit`: tmux session gone, no gohome process | Pass |
| `--resume` in the same dir: no picker, same JSONL appended (20 to 23 lines), answers about an earlier turn | Pass |

## Issues

- The E2E tests failed to build after `ContextWindow` moved from `CompactConfig` to `ModelSettings`. Fixed on the branch. CI does not vet the `e2e` tag yet (follow-up 104).
- `TestE2EShellTool` is flaky on `main` and the branch. Follow-up 105.
- The `gohome-full-test` skill's `compact.sh` copies the model config from `--config`. With literal keys now masked, the copy gets `********` as the key. For this run, a scratch copy read the config from the `main` binary. Fixed afterwards: `compact.sh` now reads the model from `~/.gohome/settings.json` directly, and a re-run with local-openai passed (4 compactions, all 4 files). Not a gohome bug.
- In one anthropic compaction run, the model wrote `notes4.txt` before `notes3.txt` after a compaction, then wrote `notes3.txt` later. All files exist and the summaries match the log. One "Compaction skipped: the summary was not shorter" notice, as designed.

## Not tested

- The new "Compaction failed" notice in a live session. It needs the summary request to fail. Covered by `TestRun_CompactionErrorShowsNotice`.
- A `/model` switch to a smaller window followed by compaction in a live session. Covered by `TestRun_CompactionUsesCurrentContextWindow`.
- The setup wizard (merge into existing files, the new context window step). Covered by unit tests; running it live would write to `~/.gohome/settings.json`.

## Scratch dirs

`/tmp/gh-bin.Vid6`, `/tmp/gh-work.K4hP`, `/tmp/gh-work.gzXc`, `/tmp/gh-work.H7Wp`, `/tmp/gh-proj.Z0Gb`, `/tmp/gh-proj.RepE`, `/tmp/gh-proj.oJrR`, `/tmp/gh-proj.uEiJ`, `/tmp/gh-proj.S472` (base), `/tmp/gh-tui.Hdjk`, `/tmp/gh-tui.ciD4`, `/tmp/gh-scripts.1Wuv` (test script copies). Session logs are in `~/.gohome/sessions/<scratch-dir-name>-*`.
