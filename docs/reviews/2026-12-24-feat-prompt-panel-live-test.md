# Live test: feat/prompt-panel (2026-12-24)

Branch `feat/prompt-panel`, base `main` at `e5e9387`. Plan: `docs/superpowers/plans/2026-12-24-prompt-panel-and-tabs.md`, ADR-035.

- Machine: macOS, tmux 3.6a. Endpoint: a LiteLLM proxy on the local network, model Studio-General.
- Models: `local-openai` and `local-direct-anthropic` for the headless and compaction tests, `local-openai` for the TUI.
- What reaches the binary: `internal/tui` only. No change to dependencies or the Go version.

## Results

| Area | Result |
|---|---|
| Unit tests, vet, lint | Pass |
| Build | Pass. Host binary 20,220,722 B, `main` 20,100,210 B. windows/amd64 unstripped 21,016 KB (guard 22,528 KB) |
| govulncheck | No vulnerabilities, branch and `main` |
| E2E (12 tests) | Pass |
| Headless: tool chain, subagent, JSONL with several turns | Pass on both models |
| Compaction | Pass on `local-openai` (10 summaries). `local-direct-anthropic`: see below |

## TUI with the real binary (tmux)

| Check | Result |
|---|---|
| Shell approval: `1` runs the command | Pass, file on disk |
| Edit approval: diff in the prompt | Pass |
| The same prompt at 60 columns and at 80x12 | Pass: one list, then `v shows the diff`. The options and keys stay in view |
| Left and Right, Down, Enter on option 4 | Pass: the message field opens |
| Deny with a message | Pass: the file did not change. The model did not trust the message (follow-up 88, `main` has it too) |
| Write approval: 8 lines, `v` shows more, `3` denies | Pass: no file written |
| sudo prompt from the menu, password hidden | Pass. Only a wrong password was tried |
| Two questions: tabs, pick one, pick any, review, send | Pass |
| Two subagents: tabs, `!`, second line, task on the title line, `and stop the subagent` | Pass |
| All subagents finished: one line, `2 done`, `1 of 2: <task>` | Pass |
| Background menu, Park, viewer, stop dialog, take-over with the parked call | Pass |
| `/quit` and `--resume` | Pass |

In a tmux server started by another app, gohome gets `no route to host` (macOS local network permission, seen before). A tmux server of its own (`tmux -L <name>`) works.

## Not tested

- Windows Terminal, iTerm2 and Terminal.app by eye: checks PT1 to PT5 in `docs/MANUAL_TESTING.md`.
- A sudo command with the right password.
- The TUI with `local-direct-anthropic`.
