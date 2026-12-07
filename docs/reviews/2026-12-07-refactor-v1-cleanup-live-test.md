# Live test: refactor/v1-cleanup

Date: 2026-12-07. Branch binary built from `b253542` (Go 1.26.11), compared with `main` (`8dd9b32`, Go 1.26.9). Endpoints: local only (`192.168.50.210`). Models: `local-openai` (OpenAI wire) and `local-direct-anthropic` (Anthropic wire).

The branch is the cleanup in `docs/reviews/2026-12-07-cleanup-and-refactor.md`: CI changes (104), dead code removal (103), small cleanups, `Settings.WithDefaults()`, and the `main.go` split with one input loop for the TUI and headless JSONL mode (102). During this test the Go version was also raised to 1.26.11 (see Build).

## Build

| Check | Result |
|---|---|
| `go vet`, `go vet -tags e2e`, `go test -race -count=1 ./gohome/...` | Pass |
| golangci-lint v2.15.0 (CI version) | Pass, 0 issues |
| `go mod tidy -diff` | Pass, no changes |
| Binary size | 18,493,042 bytes, 32 KB less than `main` |
| Deps | No change. Toolchain: Go 1.26.9 to 1.26.11 |
| Release-style cross-builds (20 MB limit) | Pass: linux/amd64 14156 KB, darwin/arm64 13639 KB, darwin/amd64 14410 KB, windows/amd64 19107 KB (not stripped) |
| CI-style builds (not stripped, 20 MB limit) | Pass: largest windows/amd64 19107 KB, about 1.3 MB under the limit |
| govulncheck | Pass on the branch: no vulnerabilities. `main` (Go 1.26.9) has 2 reachable standard library findings |

govulncheck on Go 1.26.9 reports GO-2026-6859 (`net/http` MaxBytesReader header race, fixed in 1.26.11) and GO-2026-6809 (`crypto/x509` compromised intermediates, fixed in 1.26.10). The new CI govulncheck step would have failed, so `go.mod` and both workflows now use Go 1.26.11 (commit `b253542`).

## E2E

| Test | Result |
|---|---|
| 12 tests (`local-openai` config) | Pass |
| `TestE2EWebSearchSearXNG` | Skipped (`GOHOME_E2E_SEARXNG` not set) |

## Headless

| Test | local-openai | local-direct-anthropic |
|---|---|---|
| T1 write, edit, shell, read | Pass | Pass |
| T2 subagent | Pass | Pass |
| T3 JSONL multi-turn | Pass | Pass |

T3 uses the shared input loop. Its session file has `session_start`, two `user_message`, two `assistant_message` and `session_end`, and no `turn_done` line, as intended. The `turn_done` events on stdout are unchanged.

## Compaction

| Model | Summaries | Result |
|---|---|---|
| local-openai | 5 | Pass. Every summary describes the earlier turns. Summary 5 covers only turn 4 and leaves out notes1 to notes3. |
| local-direct-anthropic | 10, then 9 | Pass. Every summary describes the earlier turns. |

No tool errors.

In the first `local-direct-anthropic` run the model kept writing files (`notes5` to `notes17`) in the last turn, which only asks to list them. Summaries 8 to 10 record this. A run of `main` (7 summaries, one rejected with a notice) and a second branch run (9 summaries) both left only `notes1` to `notes4`. The branch does not change the compaction trigger or prompt (same values through `WithDefaults`, same built-in prompt), so this is the model, not the branch.

## TUI (`local-openai`, tmux 120x45)

| Check | Result |
|---|---|
| Markdown and code | Pass. Heading and bold render; code tokens get distinct 256-color codes. |
| Ctrl+H, `/help`, `/systemprompt` | Pass. Ctrl+H and `/help` now share one function. `/systemprompt` shows the section headers and the environment block. |
| Approval | Pass. `1` ran `touch approved.txt` (file created). `3` and Esc both denied (no file). |
| `/cancel` during a reply | Pass. "Cancelled." notice; the next message runs normally (now through `inputLoop.cancelRun`). |
| `/model local-direct-anthropic` | Pass. Status bar shows the new model and its 200k window; the next turn runs on it; `~/.gohome/settings.json` hash unchanged. |
| `/new`, `/resume` | Pass. `/new` opens a new session file; `/resume` lists both sessions and reopens the first; the model answers from its history. |
| Blank session cleanup | Pass. A `/new` with no message, then `/quit`: the blank file is removed, the two used files stay. |
| `/quit` | Pass. tmux session ends, no gohome process left. |
| `--resume` | Pass. Reopens the newest session in the folder with no picker, recalls its codeword, appends to the same file, and writes `model_change` for the switch back to `local-openai`. |
| First-run setup wizard (throwaway `HOME`) | Pass. 15 steps, saved to the throwaway home. After saving, the status bar shows `wiz-local (Studio-General)` and the 131.1k window, so the new `activateModel` path set the client. The next message reached the proxy, which answered 401 because the test chose "No key". |

## Not tested

- Windows, including the race detector (CI runs Windows tests without `-race`).
- `TestE2EWebSearchSearXNG` and the web tools (no SearXNG configured).
- The setup wizard in repair mode (broken settings file), and the wizard with an API key.
- `--approve=ask` and `--approve=auto` in headless mode (unchanged code paths, covered by unit tests).
- The CI and release workflows themselves. They run on the first push; YAML syntax was checked locally.

## Bugs

None found in the branch.

## Scratch dirs

- Binaries: `/tmp/gh-bin.DiAs` (the `main` worktree was removed).
- Headless: `/tmp/gh-work.t2C4`, `/tmp/gh-work.AkrC`.
- Compaction: `/tmp/gh-proj.X5ks`, `/tmp/gh-proj.3ac4`, `/tmp/gh-proj.5upt` (`main`), `/tmp/gh-proj.FYKH`.
- TUI: `/tmp/gh-tui.PSDb`. Wizard: `/tmp/gh-wiz.NpjA` (throwaway `HOME`).
- Session logs: `~/.gohome/sessions/<scratch-dir-name>-*`.
