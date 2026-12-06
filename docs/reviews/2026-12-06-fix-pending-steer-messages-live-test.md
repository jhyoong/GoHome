# Live test: fix/pending-steer-messages (PR #79)

Date: 2026-12-06. Endpoint: local (192.168.50.210, Studio-General). Models: `local-openai`, `local-direct-anthropic`.

## Build and static checks

| Check | Result |
|---|---|
| `go vet ./gohome/...` | Pass |
| `go test -count=1 ./gohome/...` | Pass (14 packages) |
| golangci-lint v2.15.0 (CI pin) | Pass, 0 issues |
| Binary size vs main | +352 bytes |
| Cross-builds (25 MB limit) | Pass, largest windows/amd64 17968 KB |
| govulncheck | Same 2 stdlib findings on main and branch |
| PR CI | Pass on all jobs |

## E2E

| Test | Result |
|---|---|
| 12 tests | Pass |
| TestE2EWebSearchSearXNG | Skipped (no SearXNG) |

## Headless

| Test | local-openai | local-direct-anthropic |
|---|---|---|
| T1 write, edit, shell, read | Pass | Pass |
| T2 subagent | Pass | Pass |
| T3 multi-turn | Pass | Pass |

## Compaction

| Model | Summaries | Result |
|---|---|---|
| local-openai | 5, all describe earlier turns | Pass |
| local-direct-anthropic | 6, all describe earlier turns | Pass |

## TUI (branch binary, local-openai)

| Check | Result |
|---|---|
| Message sent during a streaming reply shows under "Pending:", reply is not split | Pass |
| Same check on main binary | Reply split mid-sentence around the message (bug confirmed on main) |
| Pending message lands after the full reply and is answered as a follow-up | Pass |
| Status "Message pending" clears on delivery | Pass |
| Esc Esc with a pending and a queued message: both back in the editor | Pass |
| Restored text sent once as a new prompt; no leftover steer (checked JSONL) | Pass |
| Steer between tool calls: first call runs, others skipped, message after results | Pass |
| Main-view steer while a subagent runs: pending until the subagent ends | Pass |
| Steer in a running subagent view: pending, later calls skipped, message in child view | Pass |
| Typing in a finished subagent view is refused | Pass |
| Markdown and Go code block (8 distinct 256-color codes) | Pass |
| Approval: Allow once wrote the file; Deny and Escape did not | Pass |
| `/model local-direct-anthropic`: status bar changes, settings.json hash unchanged | Pass |
| `/quit`: tmux session and process gone | Pass |
| `--resume`: same JSONL appended (28 to 32 lines), earlier turn recalled | Pass |

## Not tested

- Pending message when a run ends on an LLM error (covered by unit test only).
- Subagent that ends before reading a pending message (covered by unit test only).
- Redraw comparison of the markdown screen after `--resume`.
- TUI checks with `local-direct-anthropic` beyond the model switch.

## Observations (not caused by this branch)

- Studio-General thinking text sometimes refers to things gohome does not send, for example "translate the previous thinking into English" and "deferred tools". The replies were still correct. Not investigated; likely the endpoint or model.
- Ctrl+Left from the main view wraps to the last subagent view. Easy to land on a finished view by mistake.
