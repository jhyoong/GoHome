# Live test: fix/review-tui-views (2026-12-25)

Branch `fix/review-tui-views` at `8de69220` plus the uncommitted simplify pass that is committed together with this report. Base: `origin/main`.

- Machine: macOS, own tmux server (`tmux -L ghx3`). Endpoints: 192.168.50.210:4000 (openai) and 192.168.50.128:8080 (anthropic), model Studio-General behind both.
- Models: `local-openai` and `local-direct-anthropic`. Headless and compaction ran one at a time. The TUI checks without a planned model call ran at the same time as headless.
- `~/.gohome/settings.json` and `whitelist.json` have the same shasum before and after.

## Results

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| Static: `go vet` (also e2e tag and windows), CI-pinned lint, unit tests, `-race` on tui, config, agent and cmd | Pass | same code |
| Build (4 targets, release flags), govulncheck | Pass (windows unstripped 21,481 KB, limit 25,600 KB; no vulnerabilities) | same binary |
| E2E | Pass, 13 of 13 (SearXNG run separately with `GOHOME_E2E_SEARXNG` on the local instance) | not run (config has one model) |
| Headless T1 tools, T2 subagent, T3 JSONL | Pass | Pass |
| Compaction | Summaries pass in 3 of 3 runs; extra files in 1 run, see note 1 | Pass (10 summaries) |
| TUI: markdown and code, approval 1/3/Esc, edit diff, quit | Pass | approval 1: Pass |
| TUI: `/model` switch, resume | Pass (switch away, resume) | Pass (switch to, resume and answer about an earlier edit) |

## Checks of the code that the simplify pass changed

All in the TUI, project settings file only.

| Check | Result |
|---|---|
| `@` file popup: opens, Tab inserts the path, second query, Esc closes it | Pass |
| `/model` filter: typing, Backspace, Esc | Pass |
| `/config`: a bad `webSearch.baseURL` | Pass: `must be an http:// or https:// URL with a host, got "ftp://x"` |
| `/config`: save `autoCompactPct` to the project file | Pass |
| `/config`: file changed on disk before the save | Pass: nothing saved, the file kept its outside value, `r` loaded it |
| `/config` in a 60x9 window | Pass |
| Edit diff in the approval prompt and in the chat | Pass |
| `/tokens` and the status bar show the model name | Pass |

## Notes

1. In one of three compaction runs with `local-openai` on the branch, the model created `notes5.txt` to `notes10.txt`. The session log shows that it made up a request for "9 more scratch files" right after a compaction. The two repeat runs were clean, and so were the files of two runs on `main`. The compaction prompt, the summary text and the message built from it are the same as on `main`, so the branch is not the likely cause. Added as follow-up 163.
2. In one of two compaction runs on `main`, a stored summary was a JSON to-do list and not a summary. Not seen on the branch. Also follow-up 163.

## Not tested

- "Allow always" (writes the whitelist), Deny + steer, a save to the global settings file, the setup wizard in a real terminal, control mode against a live model, background runs, E2E with the second model, Windows.

## Scratch folders

`/tmp/gh-bin.1U4X` (binaries; base worktree removed), `/tmp/gh-work.3HFO`, `/tmp/gh-work.dv4L` (headless), `/tmp/gh-proj.DSJh`, `.dA9t`, `.g382`, `.lpjF` (compaction, branch), `/tmp/gh-proj.oa8s`, `.Iq2C` (compaction, main), `/tmp/gh-tui.il5D`, `.H38t`, `.Xv8s`, `.3CuG` (TUI).
