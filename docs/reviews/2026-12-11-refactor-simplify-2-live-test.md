# Live test: refactor/simplify-2 (HEAD f73dedc)

Date: 2026-12-11. Plan: `docs/reviews/2026-12-11-simplify-review.md`. Base: `main` at a8cdebb.

## Setup notes

- Models: `local-openai` (openai wire, 192.168.50.210:4000) and `local-direct-anthropic` (anthropic wire, 192.168.50.128:8080). Both local, both up.
- E2E endpoint: 192.168.50.210:4000, openai wire, model Studio-General (local).
- The skill's Python steps ran in a throwaway venv in the session scratchpad, removed at the end.
- The clipboard test replaced the clipboard with a PNG. The clipboard text was saved before and restored after.

## Results

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| go vet, go test -count=1, golangci-lint v2.15.0 | Pass (0 issues) | |
| Build and cross-builds | Pass. Branch 20409746 bytes vs base 20409986. No dependency changes. windows/amd64 21060 KB (unstripped). | |
| govulncheck | 3 findings, the same on base and branch (follow-up 166) | |
| E2E (openai wire) | Pass, 12 tests. WebSearchSearXNG skipped (no SearXNG set). | |
| Headless T1, T2, T3 | Pass | Pass |
| Compaction (10 summaries each) | Pass. Every summary describes the earlier turns. | Pass. Every summary describes the earlier turns. |
| TUI | Pass (below) | Pass (below) |
| Headless `--image` | Pass ("Windows PowerShell") | Pass ("Windows PowerShell") |
| Headless JSONL `images` field | Pass (`user_images` event, correct answer) | Pass |

## TUI checks (branch binary, tmux 120x45)

- **Markdown and code:** heading, list, bold and Go code block rendered, with several 256-color codes on the code.
- **Status bar:** shows the folder name (`gh-tui.7p7P`, now taken from the working folder), the model config and the model name.
- **Image, openai wire:** "Look at shot.png ..." showed `[image: shot.png 888x616]`, and the model described the screenshot correctly. The session file's user image block has only the `images` key (decision A), and the copy is saved as `<16 hex>.png` in the session's image folder.
- **Approval:** [1] ran `touch a1.txt` (file created). [3] and Escape each showed "Tool call denied by user", and no file was created. [2] not tested on purpose.
- **/model local-direct-anthropic:** the status bar changed to the new config and its 200.0k context window. `settings.json` hash unchanged.
- **Image, anthropic wire:** the same image, asked again, answered correctly ("Windows PowerShell").
- **Clipboard paste (macOS, Ctrl+V):** with a PNG on the clipboard, Ctrl+V typed `~/.gohome/clipboard/a33dd88d76c8229e.png` at the cursor. The folder is mode 0700 and the file 0600. Sent with a question, it attached as `[image: a33dd88d76c8229e.png 888x616]` and the model read it.
- **/compact:** "Context compacted: 1.1k -> 162 tokens". The session file has one `compaction` line and no user message for the command (decision B).
- **/new, then /resume:** the browser listed both sessions. Choosing the older one showed "Resumed: j5konv4u" with its history, and the model answered a question about its first shell call (`a1.txt`).
- **/quit:** the tmux session ended and no gohome process was left.
- **--resume:** reopened the newest session in the folder with no picker, appended to the same file (4 to 8 lines), and answered a question about its earlier turn.

## Decision B on the binary

A headless JSONL message with the text `"\u0000/compact"`:

- Branch: sent to the model as a message (1 `sending` event, no `compacting`).
- Base (`main`): treated as a compaction request ("Nothing to compact: the conversation is too short to compact."), and nothing was sent.

## Bugs

- No new bugs in the branch.
- govulncheck now reports GO-2026-7049, GO-2026-7051 and GO-2026-7052 (net/http, fixed in Go 1.26.12; two also in golang.org/x/net, fixed in v0.64.0). Base and branch are the same, so `main` is affected too, and CI's govulncheck job will fail until Go and x/net are raised. Follow-up 166.

## Not tested

- Clipboard paste on Windows (Alt+V, Win32 clipboard; the rewritten `openClipboard` loop) and on Linux (`wl-paste` or `xclip`; the new type loop). This machine is macOS. Both need a manual check (`docs/MANUAL_TESTING.md` section 7).
- Approval option [2].
- SearXNG web search E2E.
- Windows binary run (cross-build only).

## Scratch

/tmp/gh-bin.d0Ik (binaries), /tmp/gh-work.84IN and /tmp/gh-work.L3BE (headless), /tmp/gh-proj.9coO and /tmp/gh-proj.7vLU (compaction), /tmp/gh-tui.7p7P (TUI and headless image runs). Session logs are in `~/.gohome/sessions/gh-*`. The BASE_SRC worktree is removed.
