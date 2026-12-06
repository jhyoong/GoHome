# Live test: perf/cpu-ram-scans (PR #83)

Date: 2026-12-06. Branch binary built from `d9dc5ab`, compared with `main` (`34f96e2`). Endpoints: local only (`192.168.50.210`). Models: `local-openai` (OpenAI wire) and `local-direct-anthropic` (Anthropic wire).

The branch changes file search (item 100), session file scans (item 97) and SSE reading on both wires (item 101).

## Build

| Check | Result |
|---|---|
| `go vet`, `go test -count=1 ./gohome/...` | Pass |
| golangci-lint v2.15.0 (CI version) | Pass, 0 issues |
| Binary size | 17,552,946 bytes, 35 KB more than `main` |
| Deps and toolchain | No change |
| Cross-builds (25 MB limit) | Pass: linux/amd64 13.4 MB, darwin/arm64 12.8 MB, darwin/amd64 13.6 MB, windows/amd64 18.2 MB |
| govulncheck | 2 standard library findings, the same on `main` |

## E2E

| Test | Result |
|---|---|
| 12 tests (`local-openai` config) | Pass |
| `TestE2EWebSearchSearXNG` | Skipped (not configured) |

## Headless

| Test | local-openai | local-direct-anthropic |
|---|---|---|
| T1 write, edit, shell, read | Pass | Pass |
| T2 subagent | Pass | Pass |
| T3 JSONL multi-turn | Pass | Pass |

## Compaction

| Model | Summaries | Result |
|---|---|---|
| local-openai | 5 | Pass. Every summary describes the earlier turns. |
| local-direct-anthropic | 9 | Pass. Every summary describes the earlier turns. |

No tool errors.

## TUI

| Check | Result |
|---|---|
| `@main` file search, without `fd` (uses the new walk) | Pass. Lists `Main.go`, `a.b/main(1).go` and `sub/main_test.go`, ignoring case. A `.git` file is skipped. Tab inserts `@Main.go`. |
| `@(1)` file search | Pass. Brackets are matched as plain text. |
| Markdown and code colors | Pass |
| Approval: Allow once, Deny, Esc | Pass. Only the allowed file was created. |
| `/model local-direct-anthropic` | Pass. The status bar changed, the `settings.json` hash did not, and a follow-up reply streamed on the Anthropic wire. |
| `/quit` | Pass. No process left. |
| `--resume` | Pass. Appended to the same JSONL, and the model recalled the earlier turn. |
| `--resume` of a session with 9 compactions | Pass. Screen and token count match `main`. The model answered a question about turn 4 (`turn4`). |
| `/resume` picker | Pass. Same list as `main`. The child file is not listed. |
| `/resume` of a session with a subagent | Pass. Shows `Subagent sessions (1)`, same as `main`. |
| Resuming a subagent in a live run | Pass. `subagent_resumed` was appended to `byi3u564-sub-1.jsonl`, and no new child file was created. |

## Bugs

None found.

## Not tested

- File search with `fd` installed. `fd` is not on this machine, so the `-F` path is covered only by unit tests.
- The 150 ms search delay, beyond unit tests.
- A live stream idle timeout. The fix that keeps `ErrStreamIdle` on the Anthropic wire is covered by unit tests.
- Windows. Only a cross-build was run.

## Scratch dirs

`/tmp/gh-bin.1cp5`, `/tmp/gh-work.Htvl`, `/tmp/gh-work.Riq8`, `/tmp/gh-proj.20zQ`, `/tmp/gh-proj.vZKJ`, `/tmp/gh-tui.fuBN`. Session logs are in `~/.gohome/sessions/<scratch-dir-name>-*`.
