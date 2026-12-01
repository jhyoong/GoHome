# Live test: feat/tui-timeline-redesign

Date: 2026-12-02. Branch binary and `main` binary built by `compare-binaries.sh`. Endpoints are local only (192.168.50.210).

## What reaches the binary

Only `internal/tui` rendering: `chat.go`, `band.go` and `style/style.go`. The gallery and the ANSI-to-HTML converter are test code. No dependency or toolchain changes.

## Results

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| Build, vet, lint (v2.15.0), unit tests | Pass | Pass |
| E2E suite (11 pass, web search skipped) | Pass | n/a |
| Headless T1-T3 | Pass | Pass |
| Compaction (all summaries describe earlier turns) | Pass | Pass |

| TUI check (tmux, 120x45, branch binary) | Result |
|---|---|
| Markdown: heading, list, bold, Go code block with 256-color tokens | Pass |
| New layout: `●` markers, `✻` thinking, gutter `│ └`, blank lines between entries, stats under the turn | Pass |
| Approval `[1] Allow once` for read, edit and shell; file changed on disk | Pass |
| Failed edit shows the error inside the gutter | Pass |
| Edit diff inside the gutter with `+1 -1` in the header, tints 22 and 52 | Pass |
| Selection: Up/Down moves `›`, band color 237 applied, Enter toggles the entry | Pass |
| `/model local-direct-anthropic`: status bar changes, settings hash unchanged | Pass |
| `/quit`: tmux session ends, no process left | Pass |
| `--resume`: same JSONL appended, no picker, earlier turn recalled | Pass |

## Issues

- Collapsed tool previews drop leading tab indentation (`println("new")` shown without indent). The same happens on `main`. Added as FOLLOWUP_TASKS 80.

## Observations

- Thinking entries are shown expanded after a live turn, and collapse with Enter. This is existing behaviour and did not change.
- `local-direct-anthropic` compacted 9 times in the compaction test, some with no size change (62 to 62). Compaction code did not change on this branch, so this was not investigated.

## Not tested

- Approval `[3] Deny` and `Escape` on this branch. The approval prompt is unchanged.
- Subagent run with the `ctrl+→ to view` hint in a live session. It is covered by unit tests and the gallery.
- Narrow terminal widths in a live session. They are covered by `TestChat_ToolTinyWidth` and the width guard tests.

## Scratch dirs

`/tmp/gh-bin.6w5D`, `/tmp/gh-work.PPvQ`, `/tmp/gh-work.GZu8`, `/tmp/gh-proj.kzf6`, `/tmp/gh-proj.ukjO`, `/tmp/gh-tui.jBOE`, `/tmp/gh-tui.nAF5`.
