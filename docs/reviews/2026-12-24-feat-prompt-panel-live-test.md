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
| Compaction | Pass on `local-openai` (10 summaries). Pass on `local-direct-anthropic` (11 summaries), with one extra file, see below |

`local-direct-anthropic` also wrote `notes5.txt` in the compaction test, which nobody asked for. The session log shows that the model made up an earlier `notes5` request. One run on `main` did not do it. The branch changes no code outside `internal/tui`, so this is taken as chance in the model.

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

## After the code review

The final review found that the new prompts could hide something from the user. All findings were fixed, each with a regression test (`approval_safety_test.go`):

| Finding | Fix |
|---|---|
| Control characters in a write or edit could hide the lines after them | They show as text, with a warning |
| Long lines were cut without a mark, also after `v` | Marked as cut, and `v` wraps them |
| Previews ignored the shell folder of the session | A relative path uses it |
| A multi-line edit of a CRLF file showed `No diff`, but the edit worked | Prompt and tool share the match (`tools.MatchEdit`) |
| A low window could hide the command while Enter still allowed it | The start of the command stays, or the prompt takes no answer |
| After `v` twice, a long rule did not scroll | Fixed |
| Tabs in a task, a long folder, a very long path | Fixed |

Checked again with the rebuilt binary: an edit of a CRLF file (the diff matches the file afterwards), and a window of 5 rows (Enter does nothing). The E2E, headless and compaction tests ran before these fixes. The only code outside the TUI that changed since is the match in the `edit` tool, which moved to a function of its own without a change.

## Full run after the cleanup (commit 4504172)

All tests again, after the refactoring (`02e513d`) and the fixes for failing edits and the background menu in a low window (`4504172`). The binary was compared with `main` at `e5e9387`.

| Area | `local-openai` | `local-direct-anthropic` |
|---|---|---|
| Unit tests (uncached), vet, lint v2.15.0 | Pass | |
| CI on ubuntu, macos and windows, cross-build, checks | Pass | |
| Build: 20,221,314 B, `main` 20,100,210 B, windows/amd64 21,031 KB, same dependencies | Pass | |
| govulncheck, branch and `main` | Pass | |
| E2E (12 tests, config model `Studio-General`) | Pass | Not run |
| E2E web search (local SearXNG) | Pass on the second run, see below | Not run |
| Headless: tool chain, subagent, JSONL with several turns | Pass | Pass |
| Compaction | Pass, 9 summaries | Pass, 10 summaries |
| TUI | Pass | Pass, for what was run |

The web search test failed once: the first hit was a page that answers bots with HTTP 403. It then passed on the branch and on `main` (follow-up 98). Summary 7 of `local-openai` has a sentence where the model corrects itself, but its content is right.

TUI checks with the real binary (tmux):

| Check | Model | Result |
|---|---|---|
| Shell approval: `1`, `3`, Escape | local-openai | Pass, checked on disk |
| Edit with 3 matches and no `replace_all` | local-openai | Pass: `3 matches: the edit will fail`, and the tool refused it |
| Edit of a missing file | local-openai | Pass: `cannot read the file` |
| Edit prompt at 120x5, Enter | local-openai | Pass: too low, no answer taken, the prompt comes back |
| Command of 40 lines, `v`, PgDn | local-openai | Pass: the window goes to lines 27-40 |
| sudo: rule greyed, password stage, hidden text, Esc back, 120x5 | local-openai | Pass. No password was sent |
| Background menu at 120x6: `4`, Enter | local-openai | Pass: too low, nothing picked, the menu comes back |
| Park, viewer, take-over with the parked call | local-openai | Pass |
| Markdown and code colours | local-openai | Pass |
| `/model` for the session only | both | Pass: the settings file did not change |
| Two questions: pick one, pick any, review, send | local-direct-anthropic | Pass |
| Two subagents: tabs, `!`, second line, `2 done`, `2 of 2: <task>` | local-direct-anthropic | Pass. The model ran them one after the other |
| `/quit`, `--resume`, a question about an earlier turn | both | Pass: same session file |

Not tested in this run: a right sudo password, a parked subagent (its mark is now yellow, seen only in `docs/design/flowchart.html`), and other terminals by eye (PT1 to PT5).

## Full run on `main` after the merge (6d4cf03)

The merged code is identical to the last tested branch commit (`a83b677`). Compared with `main` before the merge (`e5e9387`).

| Area | `local-openai` | `local-direct-anthropic` |
|---|---|---|
| Unit tests (uncached), vet, lint, `go mod tidy -diff`, generated docs | Pass | |
| Build and cross-builds, govulncheck | Pass, same sizes and dependencies as on the branch | |
| E2E | Pass, 13 of 13 with web search | 11 of 12 on the first run, see below. Web search not run |
| Headless: tool chain, subagent, JSONL with several turns | Pass | Pass |
| Compaction | Pass, 10 summaries | Pass, 8 summaries |
| TUI | Pass | Pass, for what was run |

- `TestE2EEditTool` failed once on `local-direct-anthropic`: the model stopped after two tool calls with an empty reply. The edit itself was made. The endpoint also served the headless and compaction tests at that time. It then passed 3 of 3 on this commit and 3 of 3 on `e5e9387`.
- `local-direct-anthropic` wrote a `notes5.txt` that nobody asked for in one of two compaction runs, as in the first run above. One compaction per run was skipped with a notice, because the summary was not shorter than the messages. That is intended.
- TUI on `local-direct-anthropic`: allow, deny, Escape, failing edits, low window, sudo stage. On `local-openai`: markdown, questions, two subagents, model switch, resume, a command of 40 lines, background menu in a low window, viewer, a call parked in a subagent, Ctrl+C at the parked prompt, and a second resume.
- Not tested: a right sudo password, other terminals by eye (PT1 to PT5), and the yellow mark of a parked subagent. At take-over the prompt opens at once, so its tab shows `!`.
