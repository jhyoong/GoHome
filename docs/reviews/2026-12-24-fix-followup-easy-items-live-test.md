# Live test: fix/followup-easy-items

- Date: 2026-12-24
- Branch: `fix/followup-easy-items` (PR #109), compared with `main` at ceb569d
- Models: `local-openai` and `local-direct-anthropic`, both local
- Host: macOS, arm64

The first round (headless, compaction, E2E, binary comparison) ran at 56d605f. It found bug 1 below. The TUI, git flag and image checks ran on a build with that fix.

## Results

| Area | Check | local-openai | local-direct-anthropic |
|---|---|---|---|
| Static | vet (also Windows), lint 2.15.0, unit tests with `-race`, govulncheck | Pass | Pass |
| Build | 20,100,178 B, `main` 20,064,834 B (+35 KB); windows/amd64 20,892 KB; no new dependencies | Pass | Pass |
| E2E | 12 pass, 1 skipped (`TestE2EWebSearchSearXNG`) | Pass | Not run (the suite uses one endpoint) |
| Headless | Tool chain, subagent, JSONL with two messages | Pass | Pass |
| Compaction | All summaries describe the earlier turns (9 and 12) | Pass | Pass |
| TUI | Markdown, allow, deny, Escape, model switch, quit, resume | Pass | Pass |
| TUI | A prompt that opens while typing ignores keys, says so, and works after a second (76) | Pass | Pass |
| TUI | Hangup, prompt again, early key ignored, Ctrl+C parks again, allow on the next open (80) | Pass | Pass |
| TUI | Ctrl+C at a normal prompt denies | Pass | Pass |
| TUI | `--resume` skips a blank session that is open elsewhere (83) | Not run | Pass |
| TUI | `/help` names `/<skill-name>` | Not run | Pass |
| TUI | Skill with a BOM and an alias: no warnings, live `Loaded skill` notice; token bar after `/compact` | Pass | Not run |
| Headless | `^git` rule and `git format-patch -o` (56): refused; `main` runs it | Pass | Not run |
| Headless | Image with an unknown model name (50): images stay on; `main` turns them off | Pass | Not run |

One summary of `local-direct-anthropic` said that `notes3.txt` holds `turn4` (it holds `turn3`). That is a mistake of the model, not of gohome.

## Bugs found

1. **Token usage after compaction was far too low (new on this branch, fixed).** The status bar took `compactAfter` as the whole context. The event counts only the messages that the summary replaced: 107 tokens, while the next request reported 1,861 input tokens. It now takes the saving off the last reported usage. In the test the bar went from 2.9k to 2.3k.
2. **A new unit test expected `/` in a path and failed in Windows CI (fixed).** CI then cancelled the macOS and Ubuntu test jobs.
3. **Control mode could end as killed by SIGTERM after a clean save (in `main` since #108, fixed).** `TestControl_CallerGoneThenSIGTERM` failed at random in CI, also on `main`. SIGTERM was no longer caught just before the process exits. With a signal sent in that gap, `main` failed 20 of 20 rounds and the fix 0 of 20.

## Not tested

- Windows and Linux, other than in CI.
- A rejected sudo password in the background, a panic in the background, a lock from another host, and a file system without file locks. Unit tests cover them.
- Images accepted by a vision model: gohome detected no image support on either endpoint.

## Note for the next live test

In a tmux server that was started by another app, gohome got `no route to host` for both endpoints, while `curl` worked. The likely cause is the macOS local network permission. A tmux server of its own (`tmux -L <name>`) fixed it.
