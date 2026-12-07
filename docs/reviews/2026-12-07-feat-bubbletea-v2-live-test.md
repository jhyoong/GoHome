# Live test: feat/bubbletea-v2

Date: 2026-12-07. Branch binary built from `dd78c27`, compared with `main`. Endpoints: local only (`192.168.50.210`). Models: `local-openai` and `local-direct-anthropic`.

The branch moves the TUI to Bubble Tea v2 (`charm.land/bubbletea/v2`). Paste arrives as `tea.PasteMsg` (also in the /resume and /model filters). Shift+Enter and Alt+Enter insert a newline. The timeline cursor skips entries that draw nothing (126). `handleNormalKey`, `handleAgentEvent` and `handleSlashCommand` are split.

## Build

| Check | Result |
|---|---|
| `go vet ./gohome/...`, `go test -count=1 ./gohome/...` | Pass |
| golangci-lint (CI version) | Pass, 0 issues |
| Release-style cross-builds | Pass: linux/amd64 15084 KB, darwin/arm64 14557 KB, darwin/amd64 15348 KB, windows/amd64 20252 KB (not stripped, cross-compiled here) |
| govulncheck, base and branch | No vulnerabilities |

Size: the windows/amd64 binary is about 20242 KB (20252 KB in this run's cross-build) against the 20480 KB guard in `.github/scripts/size-guard.sh`. That is about 230 KB of room. The new dependency set adds `golang.org/x/sync` and moves `go-runewidth`, `uniseg`, `go-colorful` and `xo/terminfo` to newer versions; it drops `termenv`, `go-isatty` and `muesli/ansi`.

## E2E and headless

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| E2E suite (`go test -tags e2e`, 81 s, one run with the model in `e2e.config.json`) | Pass | Pass (same single run) |
| Headless T1 (write, edit, shell, read) | Pass | Pass |
| Headless T2 (subagent) | Pass | Pass |
| Headless T3 (two runs, memory) | Pass | Pass |
| Compaction | Pass: 6 summaries, all describe the earlier turns | Pass: 7 summaries, all describe the earlier turns |

Compaction note: with `local-openai` the model wrote a fifth file (`notes5.txt`) when the script expects `notes1..4` only. This is model behaviour (the tool calls are write and shell pairs), not a gohome fault. The change does not touch the agent or compaction code.

## TUI in tmux (binary from this branch)

| Check | Result |
|---|---|
| Multi-line paste with `paste-buffer -p -r` | Pass. Three lines land in one editor value. No submit. |
| Multi-line paste with `paste-buffer -p` (no `-r`) | tmux turns each LF into CR. `InsertText` drops CR, so the lines join: `line1line2line3`. This is tmux behaviour, but see "Findings" below. |
| Shift+Enter (CSI u `ESC[13;2u` and modifyOtherKeys `ESC[27;2;13~`) | Pass. Each inserts a newline, no submit. tmux `send-keys S-Enter` sends a plain CR without extended keys, so it submits; that is a tmux limit. |
| Alt+Enter (`M-Enter`) | Pass. Inserts a newline. |
| Wheel up and down (SGR `ESC[<64;..M` / `<65;..M`) | Pass. The timeline scrolled up from bullets 65-100 to 50-86 and back. |
| `/mouse` off then on | Pass. Notice says "Mouse tracking OFF (native text selection, no mouse scroll)", then "ON (wheel scrolls; hold Shift to select text)". The pane's `mouse_any_flag` went 0 then 1. |
| Paste of `X<ESC>QQ Y` (127) | The paste content arrives complete: a small v2 program printed `"X\x1bQQ Y"`. So the paste is no longer cut short. The editor draws the raw ESC, so the terminal swallows the next character (`XQ Y` on screen). See "Findings". |
| Approval `1` (Allow once) | Pass. `approve1.txt` written. |
| Approval `3` (Deny) | Pass. `approve3.txt` not created. |
| `/model local-direct-anthropic` | Pass. Status bar changes. `~/.gohome/settings.json` hash unchanged. |
| `/quit` | Pass. tmux session gone, no gohome process left. |

Not run in tmux: Escape on the approval menu, markdown and code colour check, `--resume`.

## Findings

1. A pasted ESC byte is kept in the editor value but drawn raw (127). Real terminals read `ESC Q` as an escape sequence, so a character after it vanishes from the screen. The editor value looks correct in the data (`InsertText` does not strip ESC), but the view is wrong and a raw ESC can alter the terminal. Not fixed here. Same item stays in `docs/FOLLOWUP_TASKS.md` (127) with this detail.
2. `InsertText` removes every CR. A paste that uses CR alone for line breaks joins its lines. Bracketed paste on Linux and macOS terminals normally keeps LF, and Windows pastes use CRLF, so this is only seen with tmux without `-r`. Not a regression: the old code did the same.

No other bug was found. Nothing here blocked the branch.

## Pending: run by the user

These need a real Windows machine, iTerm2 and VS Code. The agent could not run them. Items 54 and 127 stay open in `docs/FOLLOWUP_TASKS.md` until they pass.

Windows Terminal:
- [ ] Paste three lines of text copied from an editor into the gohome input. Expect one editor value with three lines, and no submit (54).
- [ ] Press Shift+Enter after typing a word. Expect a new line in the editor, no submit.
- [ ] Type with AltGr, for example AltGr+Q for `@` on a German layout. Expect the character to appear in the editor.
- [ ] Paste `echo a`, then a literal ESC byte, then `b` if you can (for example from a file with `cat`). Note what shows in the editor (127).

iTerm2, Windows Terminal and VS Code (run in each, record the result per terminal):
- [ ] Click in the timeline. Expect the selection hint to show.
- [ ] Hold the modifier the hint names (Shift on Windows Terminal and VS Code, Option on iTerm2) and drag over text. Expect the text to be selected and copyable.

| Check | iTerm2 | Windows Terminal | VS Code |
|---|---|---|---|
| Selection hint on click | Pending | Pending | Pending |
| Modifier plus drag selects | Pending | Pending | Pending |
| Multi-line paste, one value, no submit | n/a | Pending | n/a |
| Shift+Enter adds a line | n/a | Pending | n/a |
| AltGr character types | n/a | Pending | n/a |

## Not tested

Windows and iTerm2 behaviour (see above). The base binary was built but no check failed, so none was repeated on it.

## Scratch files

`/tmp/gh-bin.bPVz`, `/tmp/gh-work.PKDD`, `/tmp/gh-work.CVuf`, `/tmp/gh-proj.KdPg`, `/tmp/gh-proj.JPZN`, `/tmp/gh-tui.odJe`, `/tmp/gh-tui.46F1`. The `base-src` worktree and the tmux sessions are removed.
