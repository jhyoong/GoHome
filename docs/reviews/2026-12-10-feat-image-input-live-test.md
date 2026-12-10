# Live test: feat/image-input (HEAD 7c31e19)

Date: 2026-12-10. Binary tested: the branch build from `compare-binaries.sh`. Models: `local-openai` and `local-direct-anthropic` (both Studio-General at local IPs; E2E config is 192.168.50.210:4000, openai wire).

## Results

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| go vet, go test -count=1, golangci-lint (CI-pinned) | Pass (0 issues) | same run |
| Build, 4 cross-builds, govulncheck | Pass, no vulnerabilities | same run |
| E2E (e2e.config.json) | Pass, 12 tests. WebSearchSearXNG skipped. | not run (config is one endpoint) |
| Headless T1, T2, T3 | Pass | Pass |
| Compaction | Pass, 8 summaries, all describe earlier turns | Pass, 11 summaries (see note) |
| TUI: markdown and code | Pass (heading, list, bold, Go block; 10 colour codes) | not repeated |
| TUI: approval [1], [3], Escape | Pass (file created, then not created, not created) | not repeated |
| TUI: model switch | Pass, settings.json hash unchanged | n/a |
| TUI: quit, resume | Pass (no process left, one JSONL appended, earlier turns recalled) | Pass (quit and resume used in image checks) |

Compaction note (anthropic): in the first branch run the model also wrote `notes5.txt` (the script expects notes1..4). A second branch run and a run on the base binary did not. It is model variation, not the branch. Summaries 1 and 4 say no tool results were visible but still give the goal, so they pass.

Note: this endpoint is the same for both models, so "both wires" means the openai wire adapter and the anthropic wire adapter against Studio-General.

## Binary size

| Build | Size |
|---|---|
| main (default flags) | 19,672,034 bytes |
| branch (default flags) | 20,375,106 bytes (+703,072) |
| branch linux/amd64 stripped | 15,588 KB |
| branch darwin/arm64 stripped | 15,034 KB |
| branch darwin/amd64 stripped | 15,862 KB |
| branch windows/amd64 | 21,013 KB (limit 22 MB, about 22,528 KB) |

Dependency changes: added `golang.org/x/image v0.49.0`; `x/sys` v0.50.0 to v0.51.0 and `x/text` v0.44.0 to v0.45.0.

## Image checks

| Check | local-openai | local-direct-anthropic |
|---|---|---|
| 1. No "Vision support not detected" notice, 14 s after start | Pass | Pass |
| 2a. TUI attach with absolute path, entry shows `[image: shot.png 1523x94]` | Pass | Pass |
| 2b. Answer matches the screenshot (subagent panel, `refactor/simplify`, 27 tools, 2m32s, waiting rows) | Pass | Pass |
| 2c. Apostrophe form `what's in <path>` attaches | Pass | Pass |
| 2d. Resize note: `wide.png` shows `(resized from 4000x247)` and `1568x97`; `big.png` shows `1237x929 (resized from 4000x3000)` | Pass | Pass (wide.png) |
| 3. read tool: approval, then `Image: <path> (1523x94)`, answer matches | Pass | Pass |
| 4a. Copy in `~/.gohome/sessions/<slug>/<date>-<id>-images/` | Pass | Pass |
| 4b. Session JSONL has the path, no `base64` (0 matches), max line 3.0 KB and 3.8 KB | Pass | Pass |
| 5a. Headless `--prompt ... --image <copy>` works, answer matches | Pass | Pass |
| 5b. `--image bad.png`: exit 2, `gohome: --image bad.png: not a supported image (PNG, JPEG, GIF or WebP): image: unknown format` | Pass | not repeated (same code path) |
| 5c. `--image` without `--prompt`: exit 2, `gohome: --image requires --prompt` | Pass | not repeated |
| 5d. JSONL `images` field works (user_images event, matching answer) | Pass | Pass |
| 5e. JSONL bad path: `{"type":"warning",...,"message":"user_message skipped: image ...: no such file or directory"}`, message skipped, next message answered | Pass | Pass |
| 6. Resume with the copy deleted: notice `Saved images missing from this session (sent as text): <path>`, new message answered (`OK`) | Pass | Pass |
| 7. Binary size under the 22 MB CI limit | Pass (windows 21,013 KB) | same |

## Bugs

None that fail the branch. Minor points, filed as FOLLOWUP 161 (not tested against main, since they are design behaviour of the new feature and main has no image input):

- A text file named `bad.png` in a TUI message was reported as sent with no notice. A re-check by the controller (TUI in tmux and headless, `local-openai`, file in the launch folder) showed the notice `Could not attach image .../bad.png: not a supported image (PNG, JPEG, GIF or WebP): image: unknown format`, and the message still sent. The first run most likely used a path that did not resolve from the launch folder, which is sent as plain text by design. Not a bug.
- A bare relative name like `shot.png` in a message is attached. If the model then calls `read` on it, the image is sent a second time. The two image paths (attach and read) could not be tested apart in the TUI for this reason. The read tool path itself was confirmed by the `Image: ... (1523x94)` entry.
- The approval menu now has five options ([5] Deny and continue). The skill text lists four.

Both models called `read` and `shell` on their own after the image was attached. This is model behaviour.

## Not tested

- Approval option [2] (writes to the whitelist), on purpose.
- A model that does not support vision (the notice path against a real endpoint). Only the no-notice case was seen; the notice is covered by the snapshot tests.
- GIF and WebP input, JPEG input, and animated images.
- Windows and Linux binaries were built, not run.
- Markdown, approval and model-switch checks were run with local-openai only; the anthropic wire was covered by the image, headless, compaction and resume checks.
- `big.png` was only run on local-openai.
- The branch was not re-run on main for the TUI image checks, since main has no image input. Compaction on the anthropic model was run on main as a control (8 summaries, notes1..4 only, Pass).

## Scratch dirs

- `/tmp/gh-bin.7dCw` (binaries; the base-src worktree was removed)
- `/tmp/gh-img.VRT9` (images, TUI dirs `oa`, `an`, `gen`, headless dir `hl`, `base-compact.out`)
- `/tmp/gh-work.Dyv7`, `/tmp/gh-work.loTs` (headless.sh)
- `/tmp/gh-proj.6BDf`, `/tmp/gh-proj.6XBG`, `/tmp/gh-proj.tYM8` (compaction on branch), `/tmp/gh-proj.YdVI` (compaction on main)
- Session logs: `~/.gohome/sessions/oa-ac12bd`, `an-f82999`, `hl-7fdce0`, `gen-*`, and the `gh-work.*` and `gh-proj.*` folders.
