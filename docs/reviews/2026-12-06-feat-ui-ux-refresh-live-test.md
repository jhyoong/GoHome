# Live test: feat/ui-ux-refresh

Date: 2026-12-06
Branch head: 2f67ae9 (UI refresh, 21 commits on top of `main` f8a6992)
Endpoint: local LiteLLM at 192.168.50.210 (models `local-openai`, `local-direct-anthropic`)

## What reaches the binary

TUI code (`gohome/internal/tui`), two new agent events (`tool_started`, `retrying`), session loading of usage, end reason and end time. No `go.mod`, toolchain or workflow changes.

## Results

### Build and static checks

| Check | Result |
|---|---|
| `go vet ./gohome/...` | Pass |
| `go test -count=1 ./gohome/...` | Pass |
| golangci-lint v2.15.0 (CI pin) | Pass, 0 issues |
| Cross-builds (linux, darwin x2, windows) | Pass, largest 18045 KB (limit 25600 KB) |
| govulncheck | Same 2 standard library findings as `main` |
| Binary size | 17.41 MB (main 17.34 MB) |

### E2E

| Test | Result |
|---|---|
| 12 tests | Pass |
| `TestE2EWebSearchSearXNG` | Skipped (no SearXNG configured) |

### Headless

| Test | local-openai | local-direct-anthropic |
|---|---|---|
| T1 write, edit, shell, read | Pass | Pass |
| T2 subagent spawn | Pass | Pass |
| T3 multi-turn | Pass | Pass |

### Compaction

| Model | Summaries | Result |
|---|---|---|
| local-openai | 5 | Pass: every summary describes the earlier turns |
| local-direct-anthropic | 7 | Pass: every summary describes the earlier turns |

The new `tool_started` events appear in the headless event stream (9 and 10 events, one per tool call).

### TUI (local-openai, 120 x 45, tmux)

| Check | Result |
|---|---|
| Strip hidden with no subagents | Pass |
| Three subagent calls: `○ waiting` lines and waiting chips in the strip | Pass |
| Spinner `Waiting for approval · 1.6s` | Pass |
| Running line with stats and a tail line (`└ shell wc -l main.go`) | Pass |
| Spinner `Subagent 1/3: Count the lines in main… · 2.4s` | Pass |
| Finished lines `✓ done · 1 tool · 9.0s · ctx 1% · 2.4k total · 71 tok/s`, no blank lines between them | Pass |
| Strip folds finished children into `Subagent sessions (3)` | Pass |
| Status bar shows `enter to open` on a subagent line | Pass |
| Enter opens the child: `Subagent session <id>` notice, task, `returned` entry, tile `Subagent sessions 1/3: …`, `← back` | Pass |
| Left goes back, cursor kept on the same line | Pass |
| Long line drops tok/s first to fit 120 columns | Pass (as designed) |
| Wheel up while a reply streams: view stays put (`Ln 23/89`), stays put 4 s later | Pass |
| Wheel down x10, then a 3 s pause, then wheel up x4: the view scrolls each time and the cursor does not move | Pass |
| Spinner `Running shell: sleep 8 && echo slept > slept.txt · 3.9s` counting up | Pass |
| `/quit` ends the process | Pass |
| `--resume`: main usage restored in the status bar (3.7k); subagent lines keep state, tools, elapsed, ctx and total; tok/s omitted (ADR-009) | Pass |

## Bugs

- The cursor can stop on an entry that draws no lines (an empty text block before tool calls). No marker shows and Enter does nothing. `main` has the same behavior (checked with the base binary). Added as item 126 in `docs/FOLLOWUP_TASKS.md`.

## Not tested

- Mouse text selection with the modifier key in iTerm2, Windows Terminal and VS Code. tmux cannot test this; it needs a person at each terminal. This is still listed in `docs/TODO`.
- The retry spinner state (needs a failing endpoint).
- The TUI with `local-direct-anthropic` (headless and compaction covered it).
- Markdown rendering, approval deny paths and `/model` switching. This branch does not change them.

## Scratch dirs

- Binaries: `/tmp/gh-bin.V6I1`
- Headless: `/tmp/gh-work.8brI`, `/tmp/gh-work.MIUb`
- Compaction: `/tmp/gh-proj.1pWM`, `/tmp/gh-proj.R2EA`
- TUI: `/tmp/gh-tui.haTd` (branch), `/tmp/gh-tui.Quyu` (main)
- Session logs: `~/.gohome/sessions/<scratch-dir-name>-*`
