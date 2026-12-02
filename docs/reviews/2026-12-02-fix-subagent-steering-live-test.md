# Live test: fix/subagent-steering

Date: 2026-12-02. PR #70. Branch binary and `main` binary built by `compare-binaries.sh`. Endpoints are local only (192.168.50.210).

## What reaches the binary

`internal/agent` (`spawn.go`, `events.go`, `run.go`) and `internal/tui` (`frontend.go`, `model.go`, `model_keys.go`). No dependency or toolchain changes. Cross-builds are within the 25 MB limit. govulncheck reports the same 2 standard library findings on `main` and the branch.

## Results

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| Build, vet, lint (v2.15.0), unit tests | Pass | Pass |
| E2E suite (11 pass, web search skipped) | Pass | n/a |
| Headless T1-T3 | Pass | Pass |
| Compaction (all summaries describe earlier turns) | Flaky: run 1 fail, run 2 pass; `main` pass | Pass |

| TUI check (tmux, 120x45, branch binary, local-openai) | Result |
|---|---|
| Steer typed in a running subagent view reaches that subagent (`b.txt` created, steer in the child JSONL) | Pass |
| Status after a steer: `Steer queued: delivered after the current step` | Pass |
| Finished subagent view refuses input; nothing sent to the child or main | Pass |
| Main-view steer during subagent 1 of 3: subagent 1 finishes, 2 and 3 get the new `not run: ...` result, the model follows the steer (`stop.txt`, no `s2.txt`/`s3.txt`) | Pass |
| Main-view steer that keeps the work: the model calls the 2 skipped subagents again (`r2.txt`, `r3.txt`, `extra.txt`; 2 extra spawns in the JSONL) | Pass |
| Approval `[1]` allow, `[3]` deny, `Escape` deny; nothing written on deny | Pass |
| `/model local-direct-anthropic`: status bar changes, settings hash unchanged | Pass |
| Markdown and Go code block with 256-color tokens | Pass |
| `/quit`: tmux session gone, no gohome process | Pass |
| `--resume` in the same dir: no picker, same JSONL appended (57 to 60 lines), answers about an earlier turn | Pass |

## Issues

- local-openai compaction, run 1: the model read the compaction prompt as a user instruction and skipped turn 1. Run 2 and `main` passed. Compaction did not change on this branch. Follow-up 81.
- Queued subagent entries show `running` before they start. Rendering code for this did not change on this branch. Follow-up 82.
- The steer status stays on screen after the run ends. Follow-up 83.

## Not tested

- The "Steer message not delivered" notice in a live session. It needs a steer to arrive in the short window after the child's last steer check. Covered by `TestSpawn_DropsLateChildSteer`.
- Child steering with local-direct-anthropic. The steering code does not depend on the wire format.
- Headless mode has no steering, so it is unchanged.

## Scratch dirs

`/tmp/gh-bin.71rO`, `/tmp/gh-work.j0Nk`, `/tmp/gh-work.aNCm`, `/tmp/gh-proj.aCty`, `/tmp/gh-proj.35zv`, `/tmp/gh-proj.uZEY`, `/tmp/gh-proj.JvzF` (base compaction), `/tmp/gh-tui.A0ZT`. Session logs are in `~/.gohome/sessions/<scratch-dir-name>-*`.
