# Live test: fix/followup-agent-items

- Date: 2026-12-19
- Branch: `fix/followup-agent-items` at 448d372, compared with `main` at e2a475b
- Models: `local-openai` and `local-direct-anthropic` (both local, `Studio-General` on 192.168.50.210)
- Plan: `docs/reviews/2026-12-19-followup-agent-items-plan.md`

## What reaches the binary

All the code changes: the cancel marker (69, ADR-027), the steer check after a cancel (70), idle before `RunDone` and the swap rule (71), the skill list intro line (72), and the stream translators as iterators split into methods (66). No dependency or toolchain change. Docs, tests and the flowchart do not reach the binary.

## Build

| Check | Result |
|---|---|
| `go vet` (native, `GOOS=windows`, `-tags e2e`), `go mod tidy -diff` | Pass |
| golangci-lint v2.15.0 (CI version), also with `GOOS=windows` | Pass, 0 issues |
| `go test -race ./gohome/...`, generated docs check | Pass, no diff |
| Size, darwin/arm64 dev build | 19,418,786 bytes on main, 19,439,426 on the branch (+20,640) |
| Release cross-builds | linux/amd64 14,560 KB, darwin/arm64 13,945 KB, darwin/amd64 14,841 KB, windows/amd64 20,179 KB (guard 22,528 KB) |
| govulncheck, main and branch | No vulnerabilities found |

The binary is about 20 KB larger, not smaller as the D-L1 estimate suggested. The method split (C1) and the generic `decode` helper probably account for it. Windows stays about 2,349 KB under the guard.

## E2E

`go test -tags e2e ./gohome/test/e2e/`: all 12 tests pass. `TestE2EWebSearchSearXNG` is skipped (no SearXNG configured).

## Headless

| Test | local-openai | local-direct-anthropic |
|---|---|---|
| T1 write, edit, shell, read | Pass | Pass |
| T2 subagent | Pass | Pass |
| T3 JSONL multi-turn | Pass | Pass |

## Compaction

| Model | Compactions | Summaries |
|---|---|---|
| local-openai | 3 | Pass: each describes the earlier turns, the files and what is pending |
| local-direct-anthropic | 3 | Pass: same |

No tool errors.

## Item 72: skill loaded again after `/<skill-name>`

A scratch project with `.agents/skills/secret-word/SKILL.md` ("The secret word is pelican-77"). `--prompt "/secret-word What is the secret word? Reply with only the word."`, 4 runs per model and binary. All 16 runs answered pelican-77.

| Binary | local-openai: runs with an extra `skill` call | local-direct-anthropic: runs with an extra `skill` call |
|---|---|---|
| main | 4 of 4 | 2 of 4 |
| branch | 1 of 4 | 0 of 4 |

The new line in the list intro cuts the extra calls a lot, but does not remove them for local-openai.

Regression check S1 (`--prompt "What is the secret word?"`, no `/secret-word`) on the branch: the model still calls `skill` and answers pelican-77, 2 of 2 runs on each model.

## Item 69: cancelled reply

TUI in tmux: ask for a 1500-word essay on local-openai, Esc Esc while the essay text streams, `/model local-direct-anthropic`, then "What is 2+2? Reply with only the number."

| Binary | Result |
|---|---|
| main | Confirms the cause. The model's thinking quotes one joined message: "...start writing right away. What is 2+2? Reply with only the number." and says "user has multiple requests". This time it answered "4" only, but the cancelled request was sent again. 1.4k input tokens. |
| branch | Pass. Answer "4"; the thinking mentions only the new question. The session file has an `assistant_message` with stop reason `cancelled`: the essay text streamed so far, then `[Cancelled by the user]`. 2.7k input tokens, because the partial essay is now in the history. Later, asked about "the essay I asked for earlier", the model said it was about bridges and was cancelled before it was finished. |

A cancel during a tool call (`--yolo`, `sleep 30`, Esc Esc while it runs): the tool result is `shell: cancelled`, then the `[Cancelled by the user]` message. The next message ("Reply with only OK.") got "OK".

## TUI (existing checks, branch binary)

| Check | Result |
|---|---|
| Markdown and Go code block | Pass: heading, list and code shown; code tokens use 8 different 256 colours |
| Approval: `1` (Allow once) | Pass: `approved.txt` created, `user_once` in the log |
| Approval: `3` (Deny and stop) | Pass: no file, `user_denied` |
| Approval: `Escape` (in a `/new` session) | Pass: no file, `user_denied` |
| `/model local-direct-anthropic` | Pass: status bar changed, `~/.gohome/settings.json` hash unchanged |
| `/new` and `/resume` right after a run (item 71) | Pass: both applied at once (new session file; "Resumed: gxpgp7fr") |
| `/quit` | Pass: tmux session gone, no gohome process |
| `--resume` | Pass: reopened the latest session with no picker, answered a question about its earlier turn (`esc.txt`), and appended to the same JSONL (10 to 12 lines) |

`--resume` reopens the session with the latest start time, not the one used last. After `/new`, then `/resume` of an older session, `--resume` opens the `/new` session. That is how `session.List` sorts (by `StartedAt`) on main too; it is not a change on this branch.

## Item 66: stream translators

Covered by E2E (openai wire), headless and compaction on both wires, and the TUI on both models, including a cancel in the middle of a stream. No stream errors and no events after a cancel.

## Bugs and findings

- No failures. Nothing needed a re-run on main, apart from the item 69 comparison above.
- Item 72 is improved, not removed: local-openai still loaded the skill again in 1 of 4 runs.

## Not tested

- Item 70 (a steer taken by a cancelled run) by hand. A run must still be unwinding after the cancel when the next message and a steer are sent, and the shell tool and subagents stop at once on a cancel. Only the unit test covers it (`TestRun_CancelledRunLeavesSteer`).
- The item 71 race itself. Each of its two steps must land in a gap of a few microseconds. The unit tests cover both parts (`TestSwapReplacesOlderPending`, `TestIdleBeforeRunDone`); the live test checked only that `/new` and `/resume` after a run still apply at once.
- `[2] Allow always`, which writes to the whitelist.

## Scratch dirs

- Binaries: `/tmp/gh-bin.MDBm`
- Headless: `/tmp/gh-work.6sbh`, `/tmp/gh-work.YSnJ`
- Compaction: `/tmp/gh-proj.H1RX`, `/tmp/gh-proj.oNBm`
- Skill runs: `/tmp/gh-proj.hncq`, `/tmp/gh-proj.qd4K`, `/tmp/gh-proj.GdoM`, `/tmp/gh-proj.1FYd`
- TUI: `/tmp/gh-tui.Ky29` (branch), `/tmp/gh-tui.w153` (main), `/tmp/gh-tui.bt9f` (tool cancel)
- Session logs: `~/.gohome/sessions/<scratch-dir-name>-*`
