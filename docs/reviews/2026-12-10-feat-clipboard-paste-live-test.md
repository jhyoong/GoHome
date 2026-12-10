# Live test: feat/clipboard-paste (HEAD 58e213d)

Date: 2026-12-10. Binary tested: the branch build from `compare-binaries.sh`. Models: `local-openai` and `local-direct-anthropic` (both Studio-General at local IPs; E2E config is 192.168.50.210:4000, openai wire). Machine: macOS, so the clipboard checks cover the macOS reader only.

## Results

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| go vet, go test -count=1, golangci-lint v2.15.0 (CI-pinned) | Pass (0 issues) | same run |
| Build, 4 cross-builds, govulncheck | Pass, no vulnerabilities | same run |
| E2E (e2e.config.json) | Pass, 12 tests. WebSearchSearXNG skipped. | not run (config is one endpoint) |
| Headless T1, T2, T3 | Pass | Pass |
| Compaction | Pass, 9 summaries, all describe earlier turns | Pass, 9 summaries, all describe earlier turns |
| TUI: clipboard screenshot, Ctrl+V | Pass (see below) | not repeated |
| TUI: clipboard text only, Ctrl+V | Pass (`No image or file in clipboard`, editor unchanged) | not repeated |
| TUI: copied file with a space in its name, Ctrl+V | Pass (path quoted, image attached) | not repeated |
| TUI: markdown and code | Pass (heading, list, bold, Go block; 11 colour codes) | not repeated |
| TUI: approval [1], [3], Escape | Pass (command ran; then no file created, twice) | not repeated |
| TUI: model switch | Pass, status bar shows local-direct-anthropic, settings.json hash unchanged | n/a |
| TUI: quit, resume | Pass (no process left, one JSONL appended, earlier answer recalled) | n/a |

## Clipboard checks (macOS, in tmux)

1. Put a real screenshot PNG on the clipboard with `osascript`, typed a question, pressed Ctrl+V. The editor showed `~/.gohome/clipboard/19be05d3e8345d53.png` after the text. `~/.gohome/clipboard/` was created with mode 0700 and the file with 0600.
2. Sent it. The chat showed `[image: 19be05d3e8345d53.png 1523x94]` and the model described the screenshot correctly. The session's image folder holds the resized copy.
3. Put text only on the clipboard (`pbcopy`), pressed Ctrl+V. The status line showed `No image or file in clipboard` and the editor did not change.
4. Put a file reference to `my shot.png` on the clipboard (as Finder does), pressed Ctrl+V. The editor showed `"/tmp/gh-tui.blTg/my shot.png"` in quotes. Sent it: the chat showed `[image: my shot.png 1523x94]`, so phase 1 found the quoted path.

tmux passes Ctrl+V to gohome. This does not show what iTerm2 or Windows Terminal do with Cmd+V or Ctrl+V; that is in `docs/MANUAL_TESTING.md` section 7.

## Binary size

| Build | Size |
|---|---|
| main (default flags) | 20,374,930 bytes |
| branch (default flags) | 20,409,986 bytes (+35,056) |
| branch linux/amd64 stripped | 15,608 KB |
| branch darwin/arm64 stripped | 15,051 KB |
| branch darwin/amd64 stripped | 15,883 KB |
| branch windows/amd64 (not stripped) | 21,063 KB (limit 22,528 KB) |

## Bugs

None found.

## Not tested

- The Windows reader (Win32 API) and the DIB to PNG conversion. No Windows machine was used, and the DIB samples are not captured yet.
- The Linux reader (`wl-paste`, `xclip`).
- Whether iTerm2 and Windows Terminal send an empty paste for Cmd+V or Ctrl+V when the clipboard holds only an image.
- A TIFF-only clipboard on macOS (for example Preview: Edit > Copy).
- The 24-hour cleanup at startup (covered by unit tests only).

## Scratch dirs

`/tmp/gh-bin.hWyN`, `/tmp/gh-work.GLDk`, `/tmp/gh-work.pq7B`, `/tmp/gh-proj.5LRh`, `/tmp/gh-proj.BsGb`, `/tmp/gh-tui.blTg`. Session logs are in `~/.gohome/sessions/<scratch-dir-name>-*`.
