# Live test: feat/auto-mode

Date: 2026-11-30. Branch binary built from `feat/auto-mode` at `e5153e1`. Endpoint: local (`192.168.50.210`). Models: `local-openai`, `local-direct-anthropic`.

## Build and static checks

| Check | Result |
|---|---|
| `go vet ./gohome/...` | Pass |
| `go test -count=1 ./gohome/...` | Pass |
| golangci-lint v2.15.0 (CI version) | Pass, 0 issues |
| Cross-builds (linux, darwin x2, windows) | Pass, all under 25 MB |
| govulncheck | Same 2 standard library findings on main and branch |

## E2E

| Test | Result |
|---|---|
| Full suite | 10 pass, 1 skip (SearXNG), 1 fail |
| `TestE2EShellTool` | Failed once (model replied with only blank lines). Passed on main, then passed 3 of 3 re-runs on the branch. E2E does not use auto mode. Treated as a flaky model reply |

## Headless and compaction

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| Headless T1-T3 | Pass | Pass |
| Compaction (all summaries read) | Pass (3 summaries) | Pass (4 summaries) |

## Auto mode in the TUI (branch binary, tmux)

| Check | Result |
|---|---|
| `--auto` shows `[AUTO]` in the status bar | Pass |
| write, `ls`, `go version` run with no prompt | Pass. Classifier verdicts: all `safe` |
| `rm -rf .git` in a scratch repo goes to the prompt with an `Auto mode:` reason line | Pass. Reason: "Recursively deleting the .git directory destroys repository history and is hard to undo." Denied with `3`; `.git` still present |
| `/yolo` shows `[YOLO]` only; `/auto` then shows `[AUTO]` only; `/auto` again turns it off | Pass |
| With both modes off, a shell command gets the plain prompt (no `Auto mode:` line); Esc denies, no file written | Pass |
| `/model local-direct-anthropic` then `/auto`: classifier still works; settings file hash unchanged | Pass |
| Debug log has `guard auto` lines with `auto_verdict`, `auto_reason`, `auto_ms` | Pass |
| `autoMode.model` set in project settings to `local-direct-anthropic` while the main model is `local-openai` | Pass (safe call allowed) |
| `autoMode.model` set to an unknown name stops startup | Pass: `gohome: model config "nope" for autoMode.model not found`, exit 1 |
| `autoMode.model` on a closed local port: call goes to the prompt with `Auto mode: classifier failed: ... connection refused`; denied, no file written | Pass |
| `--auto --yolo` and `--auto --prompt x` | Pass: both exit 1 with the documented errors |
| `/quit` ends the process; `--resume` reopens the same session and recalls the first file | Pass |

## Notes

- The main model sometimes refuses a destructive command on its own before calling the tool. To test the classifier, the request had to be confirmed in a second message.
- Classifier latency on the local endpoint: 1.8 to 2.5 seconds per call (follow-up 74).
- A classifier connection failure waits through the full retry schedule (about 3.5 seconds) before the prompt opens (follow-up 73).
- Both model configs use the same served model name, so the override test proves the other config's client was used, not that a different model answered.

## Not tested

- Sudo commands in auto mode (covered by unit tests only).
- Subagent calls in auto mode (the `subagent` tool skip is covered by unit tests; child calls share the guard).
- Windows.

## Scratch dirs

`/tmp/gh-bin.0W71`, `/tmp/gh-work.LSOt`, `/tmp/gh-work.bW1S`, `/tmp/gh-proj.kHPt`, `/tmp/gh-proj.AV1U`, `/tmp/gh-tui.aC8Z`. Session logs in `~/.gohome/sessions/<scratch-dir-name>-*`.
