# Live test of simplify pass 2

Branch `refactor/simplify-pass-2` at HEAD be78737, compared with `main`. Local endpoints only, models `local-openai` and `local-direct-anthropic`. The static checks (go vet native, windows and e2e, golangci-lint, `go test -race ./gohome/...`) were run by the controller and passed; they were not repeated.

## Binary comparison

| Item | Result |
|---|---|
| Branch binary size (local build) | 18,981,218 bytes (main: 20,481,714) |
| Release cross-builds | Pass: linux/amd64 14212 KB, darwin/arm64 13633 KB, darwin/amd64 14488 KB, windows/amd64 19703 KB (limit 25600 KB) |
| govulncheck, base and branch | No vulnerabilities |
| Deps or toolchain differences | None |

## Results

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| Build | Pass | Pass |
| E2E suite (endpoint 192.168.50.210, wire openai, model Studio-General) | Pass (80s) | not run separately (suite uses one configured endpoint) |
| Headless T1 tools, T2 subagent, T3 JSONL multi-turn | Pass | Pass |
| Compaction (10 summaries each, read) | Pass | Pass |
| TUI code highlighting (Go, Python, TypeScript, bash, JSON, YAML) | Pass | Pass (Go, bash) |
| TUI approval: 1 creates the file, 3 and Esc change nothing | Pass | Pass (1 only) |
| TUI `/config` opens; "Run setup wizard" opens wizard; Esc leaves without saving | Pass | not run |
| TUI `/yolo`, `/auto` toggle (`[YOLO]`, `[AUTO]` in status bar), turned off again | Pass | not run |
| TUI Shift+Tab cycles | Pass (off, AUTO, off, AUTO, off) | not run |
| TUI Esc Esc cancels a reply; spinner shows "(Esc Esc to cancel)" | Pass | not run |
| TUI model switch (settings hash unchanged) | Pass | Pass |
| TUI `/quit` (no tmux session, no gohome process) and `--resume` recalls earlier turn | Pass | Pass (quit) |
| TUI scrolling: PgUp and PgDown move 18 lines per press; Down moves the cursor one entry | Pass | not run |

## Findings

- Shift+Tab only toggled between normal and AUTO. It did not enter YOLO. Probably by design (yolo is `/yolo` only); not checked against the code or main.
- Up with an empty editor right after a long reply did nothing visible, and the same on `main` (identical key sequence, identical screens). The cursor starts on the first entry, so Up has nowhere to go. The B-P2 case (Up on a tall entry that is the first drawn entry) could not be reached through normal use, so B-P2 was not confirmed live; only the unit test covers it.
- The 120 line list request came back as one markdown paragraph from local-openai ("Line 1 Line 2 ..."), so a bullet list ("- Item N") was used to get a 120 line reply. Model behaviour, not a gohome bug.
- Unverified oddity: after `/model local-direct-anthropic` in a session where a long essay had been cancelled with Esc Esc, the next short question was followed by a long essay on the anthropic model, and `/quit` sent during generation still quit. Not reproduced in a fresh anthropic session. Not re-run on main. Cause found on 2026-12-19 (follow-up 69): the cancelled request stayed in the history with no reply, so the next question was joined to it and the model answered both. The model switch played no part. Fixed by ADR-027 (#101, v1.0.0-dev5).
- No regressions found against `main`.

## Not tested

- Mouse wheel scrolling (tmux cannot send it easily).
- `jsonata` code block (known upstream chroma hang). Fixed in #98 (follow-up 68, v1.0.0-dev4): the block shows as plain text.
- Allow always (writes the whitelist) and Deny + steer.
- E2E run on the base checkout (no failure to compare).
- Windows and Linux binaries were only cross-built, not run.

## Scratch

Binaries `/tmp/gh-bin.sCem`; TUI dirs `/tmp/gh-tui.*`; headless and compaction dirs `/tmp/gh-work.*` and `/tmp/gh-proj.*`. The BASE_SRC worktree was removed and tmux sessions killed.
