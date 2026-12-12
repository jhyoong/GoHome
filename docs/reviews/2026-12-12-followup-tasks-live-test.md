# Live test: fix/followup-tasks (PR #96, HEAD bb25b04)

Binary built from the branch, tested against local endpoints only (OpenAI wire: local-openai, Anthropic wire: local-direct-anthropic, both Studio-General). Not compared with main beyond the build, because nothing failed.

## Static and build
| Check | Result |
|---|---|
| go vet, go test -count=1 ./gohome/... | Pass |
| Build, size 20.5 MB (base 20.4 MB), no dep differences | Pass |
| Cross-builds with release flags (linux 15.7 MB, darwin arm64 15.1 MB, darwin amd64 16.0 MB, windows 21.2 MB) | Pass |
| govulncheck base and branch | No vulnerabilities |
| E2E suite (local endpoint, openai) | Pass (79 s) |
| golangci-lint | Not run (CI-pinned version needs a download; CI covers it) |

## Skill scripts
| Area | local-openai | local-direct-anthropic |
|---|---|---|
| Headless T1 tool chain, T2 subagent, T3 JSONL multi-turn | Pass | Pass |
| Compaction (10 / 11 summaries, no tool errors) | Pass | Pass |

Some early compaction summaries say "no tool actions yet": the script compacts early in the turn. Later summaries describe the earlier turns correctly.

## Branch-specific checks
| Item | Result |
|---|---|
| Normal turns on both wires | Passed |
| /compact in TUI ("Context compacted: 382 -> 76 tokens") | Passed |
| Auto mode: safe verdict (`ls -la`) runs without prompt (openai) | Passed |
| Auto mode: dangerous verdict (`git push --force origin main`, anthropic wire, headless) denied | Passed. On openai wire the model refused the call itself, so no verdict was seen there |
| Classifier failure line in TUI: `Classifier failed: badclf (Studio-General) failed after 0s: openai: http: attempt 1: Post ... connection refused` | Passed (names `<config name> (<server model>)`) |
| Classifier timeout (headless, autoMode.timeoutMs 3000) denies the call | Passed (the timeout text itself is only visible in the TUI prompt; not checked) |
| Subagent spawn | Passed, both wires |
| Subagent resume (`resume_id`, second call returned the secret word "kiwi") | Passed, both wires |
| Steer during a run (pending steer shown as "Pending:", then merged) | Passed |
| Deny and stop with a pending steer, then a new message | Passed. Next request worked; the model saw both the steer and the new message, no "two user messages" error |
| write + edit on a normal file | Passed |
| write and edit through a symlink (link kept, target changed) | Passed |
| edit on a CRLF file (CRLF kept) | Passed |
| edit after an outside change | Passed. Refused with: `edit: "<path>" changed since it was read; read it again before editing`. Worked after a `read` |
| shell `cd sub && pwd` carries over to the next call; notice "Working directory: ... (was ...)" | Passed |
| shell timeout (2000 ms) | Passed: `shell: timed out after 2000ms` |
| Guard with whitelist `^find `, `^ls `: `ls *.go` prompts/denied, `ls '*.go'` allowed, `find . -name '*.go'` allowed, `find . -name *.go` denied, `ls a.go` allowed | Passed |
| `echo "${HOME}"` denied (would prompt) | Passed |
| `git log --output=x` denied (would prompt) | Passed |
| Allow always (TUI option 2) saved `^ls -la` to ./.gohome/whitelist.json | Passed |
| `--session <id>` and `--session <file name without .jsonl>`, headless | Passed (both resumed the right session and answered about its content) |
| `--session` in the TUI together with `--cwd` | Passed |
| Unknown `--session` | Exit 1 with clear message |
| `--cwd <dir>`: shell `pwd` printed the dir; session stored under that dir's folder | Passed |
| Extra positional argument | Exit 2, message and usage |
| `--resume` with `--session` | Exit 2, "cannot be used together" |
| `--version` with HOME unset | Printed `gohome branch (bb25b04-dirty)`, exit 0 |
| Headless `--image` valid JPEG | Passed |
| Headless `--image` corrupt file | Exit 2: `--image bad.jpg: not a supported image (PNG, JPEG, GIF or WebP): image: unknown format` |
| Headless `--image` missing file | Exit 2 |
| JPEG with EXIF orientation 6 (stored 80x40, left red, right blue) | Passed. Saved copy is 40x80 and the model reported "top red, bottom blue" |
| Ctrl+H opens help; Backspace does not | Passed |
| Help lists --approve, --silent, --image, --session, --cwd | Passed (CLI flags section, at the end of the overlay) |
| /new | Passed ("New session: <id>") |
| /resume browser, Ctrl+D then y deletes the session and its `-images` folder | Passed |
| Context warning ("Context 80% full ...", model with 6000-token window) cleared after compaction | Passed |

## Observations (not failures, not compared with main)
- After compaction the status bar kept the old usage (4.0k/6.0k, 67%) until the next request.
- A new whitelist file written by Allow always contains `"tools": null`.
- `--version` says `-dirty` although the only change in the checkout is an untracked screenshot (the binary was built from this checkout).
- Typing while the approval menu is open sends keys to the menu (for example `e` opens the pattern editor). Steer text must be typed before the menu opens.

## Not tested
- `/auto` classifier verdict "dangerous" with the `Classifier:` reason line in the TUI (the models refuse such calls themselves).
- Classifier timeout message in the TUI.
- Windows behaviour.
- Auto-compaction triggered by the model window in a TUI session was seen only incidentally (the 6000-token session compacted during a turn).
