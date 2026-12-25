# Live test: fix/review-run-state (2026-12-25)

Branch `fix/review-run-state` at `eb6d7bad`, base `main`. Code changes are in `internal/tui` (new `run_state.go`) and a few small files elsewhere.

- Machine: macOS, tmux 3.6a (own tmux server, `tmux -L ghx`). Endpoint: LiteLLM proxy at 192.168.50.210:4000, model Studio-General.
- Models: `local-openai` and `local-direct-anthropic`. Both answered.
- Static checks were skipped on request (they pass at this commit).

## Results

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| Build (4 targets, release flags), govulncheck | Pass (windows unstripped 21,058 KB, limit 25,600 KB; no vulnerabilities, branch and base) | same binary |
| E2E (12 run, 1 skip: SearXNG) | Pass | not run (config has one model) |
| Headless T1 tools, T2 subagent, T3 JSONL | Pass | Pass |
| Compaction (9 and 11 summaries) | Pass | Pass, see note |
| TUI extra checks | see below | check 6 only |

Compaction note: the `local-direct-anthropic` summary 11 shows the model running `find / -name notes5.txt`, a file nobody asked for. It is the same model habit as in the 2026-12-24 prompt-panel report. No `notes5.txt` was written. Summaries 3 and 4 of `local-openai` say "no tool results" about the turn but still name the goal, so they pass.

## Extra TUI checks

| # | Check | Result |
|---|---|---|
| 1 | Cancel a long reply, type at once, Enter | Pass with a note. See bug 1. A message sent while the run is still stopping shows `Queued: [1] ...` and `Message queued: the run is still stopping`, then runs after the run ends (BANANA answered) |
| 2 | Cancel a shell that is slow to stop, send a message, cancel again | Pass. `Unsent messages are back in the editor`; the message is not in the session file |
| 3 | While stopping: `/new`, Ctrl+C | Pass. `/new: the run is still stopping`; Ctrl+C shows `Cancelled: the run is still stopping` and the program stays |
| 4 | Deny and stop (option 3) with a message sent while the reply streamed | Pass. `The model did not read your message; it is back in the editor`, no file made |
| 5 | Damaged session, resume, send, quit, resume again | Pass, two variants (see below) |
| 6 | Reply with only thinking | Pass on `local-openai`. Not produced on `local-direct-anthropic` |

Notes per check:

- 1 and 2 use a stubborn shell: `perl -e 'setpgrp(0,0); $SIG{TERM}="IGNORE"; sleep 20' & wait` in a script. A plain `trap "sleep 3" TERM` or `trap "" TERM` stopped at once (`shell: cancelled` within 2 s), so the stopping window did not exist with those.
- 5a: the last line (`session_end`) cut in half. Resume showed the earlier turns, the new message and reply were saved, and a second resume showed all of them. The server accepted every request.
- 5b: the last `assistant_message` cut in half (reply lost). Resume showed only the user message, the follow-up was answered (MAPLE), saved, and a third resume plus a new message worked.
- 6: a project `.gohome/settings.json` in the scratch folder set `maxTokens` to 40 for `local-openai`. The model only thought. The screen showed `! Response cut off: the model reached its output token limit (length).` The next request ("Now say only HELLO") was accepted (cut off again, same notice). With `local-direct-anthropic` (`maxTokens` 1100, thinking budget 1024) the reply had text and was cut off with `(max_tokens)`; the next request was accepted. A thinking-only reply was not reached there. `~/.gohome/settings.json` was not changed.

## Bugs

1. Cancel with partial reply: the cancelled message goes back into the editor (`Cancelled. Your message is back in the editor`), also after 48 s of streamed text. If you type at once, your text is added to the restored message and both are sent as one. The run does not send your message alone. Also on main: yes (same screen with `gohome-base`). It matches check 1 only in part: the new text does run after the cancel, but joined with the old one.
2. After a cancel the model said "the user hasn't asked anything yet" for the BANANA message (thinking text). The answer was right. Seen once, on this branch only, not repeated on main. Not investigated. Also on main: not tested.

## Not tested

- E2E with `local-direct-anthropic` (the config holds one model).
- Checks 2 to 6 on the base binary (they test new branch behaviour); only check 1 was repeated on main.
- A thinking-only reply on the Anthropic wire.
- Windows, other terminals.

## Scratch folders

- Binaries: `/tmp/gh-bin.yX8i` (BASE_SRC worktree removed).
- Headless and compaction: `/tmp/gh-proj.*`, `/tmp/gh-work.*`.
- TUI: `/tmp/gh-tui.*` (the check 5 sessions are `gh-tui.C7D5` and `gh-tui.Uds8`; check 6 is `gh-tui.0uYY` and `gh-tui.JyeO`).
- Raw outputs: `/private/tmp/claude-501/s/105405853207/scratchpad/`.

## Note after the test

Bug 1 is not a bug: ADR-029 says that a cancel before any tool ran removes the request and puts its text back into the editor, also when part of a reply was shown.
