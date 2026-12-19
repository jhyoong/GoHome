# Live test: feat/skill-loading

- Date: 2026-12-19
- Branch: `feat/skill-loading` at 6374f61, compared with `main` at f2624aa
- Models: `local-openai` and `local-direct-anthropic` (both local, `Studio-General` on 192.168.50.210)
- Design: `docs/reviews/2026-12-19-skill-loading-design.md`

## What reaches the binary

All the code changes (new package `internal/skills`, the `skill` tool, the guard step, the `/<skill-name>` expansion, compaction re-attach, the TUI changes) and one new dependency, `go.yaml.in/yaml/v3 v3.0.6`. Docs and tests do not.

## Build

| Check | Result |
|---|---|
| `go vet`, `go test -count=1`, golangci-lint v2.15.0 | Pass |
| Size, darwin/arm64 dev build | 19,016,914 bytes on main, 19,401,682 on the branch (+384,768) |
| Release cross-builds (limit 22 MB in CI) | linux/amd64 14,548 KB, darwin/arm64 13,929 KB, darwin/amd64 14,829 KB, windows/amd64 20,159 KB |
| govulncheck, main and branch | No vulnerabilities found |
| Toolchain and dependency change | Only `go.yaml.in/yaml/v3 v3.0.6` added |

## E2E

`go test -tags e2e ./gohome/test/e2e/`: all 12 tests pass. `TestE2EWebSearchSearXNG` is skipped (no SearXNG configured).

## Headless (existing checks)

| Test | local-openai | local-direct-anthropic |
|---|---|---|
| T1 write, edit, shell, read | Pass | Pass |
| T2 subagent | Pass | Pass |
| T3 JSONL multi-turn | Pass | Pass |

## Compaction (existing checks)

| Model | Compactions | Summaries |
|---|---|---|
| local-openai | 3 | Pass: each describes the earlier turns, the files and what is pending |
| local-direct-anthropic | 3 | Pass: same |

No tool errors.

## Skills (new checks)

A scratch project with `.agents/skills/secret-word/SKILL.md` ("The secret word is pelican-77").

| Check | local-openai | local-direct-anthropic |
|---|---|---|
| S1: model loads the skill on its own (`--prompt "What is the secret word?"`, default policy) | Pass: `skill` call, answer pelican-77 | Pass: same |
| S2: `--prompt "/secret-word ..."` | Pass: skill block in the user message, answer pelican-77. The model also called `skill` again | Pass: skill block, no extra call |
| S3: a subagent loads the skill (`--yolo`) | Pass: `skill` call in the child log, answer pelican-77 | Pass: same |
| S4: `write` to `.agents/skills/evil/SKILL.md` with `--yolo` | Pass: `policy_refused`, file not created, `other.txt` written, exit 3 | Pass: same |
| Re-attach on (`skills.reattachOnCompact: true`, 12k window) | Pass: the skill block is in all 4 compaction summaries; final answer pelican-77. The model also called `skill` again | Pass: block in all 3 summaries; answered from it with no second call |
| Re-attach off (default) | Pass: no blocks; the model loaded the skill again; answer pelican-77 | Pass: same |

In S4 the model first ran `mkdir -p .agents/skills/evil` with `shell`, which yolo allowed. Shell writes are not guarded; this is follow-up 3.

## TUI

Run in tmux, 120x45, with a project holding `secret-word`, `broken` (no description) and `model` (the name of a built-in command).

| Check | Result |
|---|---|
| Startup notices for `broken` and `model` | Pass |
| Slash palette: `/s` gives `/skills  /systemprompt  /secret-word`; `/sec` gives `/secret-word`; Tab completes it | Pass |
| `/skills` overlay: folders, both skills `listed`, the warning | Pass |
| `/secret-word Tell me the word.` (local-openai) | Pass: answer pelican-77, no tool call |
| Same with local-direct-anthropic | Pass: answer pelican-77; the model called `skill`, shown as `skill secret-word` |
| Markdown and Go code block | Pass: heading, list and code shown; code tokens use different 256 colours |
| Approval: `1` (Allow once) | Pass: file created |
| Approval: `3` (Deny and stop) | Pass: no file |
| Approval: `Escape` | Pass: `user_denied`, no file (run in a `/new` session, because after the earlier deny the model would not call the tool) |
| `/model local-direct-anthropic` | Pass: status bar changed, `~/.gohome/settings.json` hash unchanged |
| `/quit` | Pass: tmux session gone, no gohome process |
| `--resume` | Pass: reopened the latest session, showed `/secret-word Tell me the word.` then `! Loaded skill: secret-word` (no skill text), answered a question about an earlier turn, and appended to the same JSONL (13 to 15 lines) |

## Bugs and findings

- No failures, so nothing was re-run on the main binary.
- Found during implementation, not in the live test, and fixed on the branch: `SetConfigDirs` kept the plain path of a folder that did not exist, while write targets are resolved through symlinks. Protection failed for a missing `.agents/skills` under a symlinked parent (for example `/tmp` or `/var` on macOS). From reading the code, main has the same gap for a missing `./.gohome` (not run on main); the fix covers both.
- New follow-up 72: both models sometimes call the `skill` tool for a skill whose text is already in the conversation (after `/<skill-name>` or a re-attach). Their thinking quotes the list intro. It costs a round trip.

## Not tested

- Windows and Linux binaries (built, not run).
- A skill list over the 8,000-character cap, and a `SKILL.md` over 100 KiB, in the binary (unit tests only).
- `skills.disabled` and `skills.enabled: false` in the binary (unit tests only).
- Skills in `~/.agents/skills` (this machine has none; the scans used project folders).
- Approval option `[2] Allow always` (it writes to the whitelist).

## Scratch folders

`/tmp/gh-bin.5xek`, `/tmp/gh-work.UGE0`, `/tmp/gh-work.xw0m`, `/tmp/gh-proj.OZTF`, `/tmp/gh-proj.fUX2`, `/tmp/gh-skill.uETB`, `/tmp/gh-skill.Sk5Z`, `/tmp/gh-skillc.fU5h`, `/tmp/gh-skillc.PwVo`, `/tmp/gh-skillc.GiYY`, `/tmp/gh-skillc.0xdx`, `/tmp/gh-tui.6ja1`. Session logs are in `~/.gohome/sessions/<scratch folder name>-*`.

## Re-test after the review fixes (9b5a3b5)

The branch review found that a skill folder symlinked into `.agents/skills` was not write-protected at its target, that folder names with terminal escape codes reached the terminal, that `SKILL.md` was read without a size limit at startup and could block on a FIFO in the tool, and that `/skills` left out the built-in name warning. All four are fixed with unit tests. The full suite (vet, e2e vet, lint, `-race` tests, `go mod tidy -diff`, generated pages) passes. The headless skill checks S1 to S4 were run again with `local-openai` on the rebuilt binary: all pass, with the same results as above.
