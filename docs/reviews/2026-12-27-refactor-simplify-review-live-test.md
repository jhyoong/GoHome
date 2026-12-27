# Live test: refactor/simplify-review (2026-12-27)

- Branch at `ce4b449d` against `main` at `be8bada8`. Machine: macOS, arm64.
- Models on the local network: `local-openai` (OpenAI wire) and `local-direct-anthropic` (Anthropic wire).
- What reaches the binary: nearly all packages. No runtime dependency and no Go version changed.

| Area | `local-openai` | `local-direct-anthropic` |
|---|---|---|
| E2E suite (12 tests, SearXNG skipped) | Pass | not run |
| Headless: tool chain, subagent, JSONL with two messages | Pass | Pass |
| Compaction: every summary read | Pass (9 of 9) | Pass (7 of 7, one more was skipped with a notice) |
| TUI: markdown, code colours, approval keys 1, 3 and Esc, `/model`, `/quit`, `--resume` | Pass | Pass (`/model`, subagent and resume only) |

- **Build:** lint 2.15.0 has 0 issues, govulncheck finds nothing, all release targets build. The binary is 49 KB smaller on darwin/arm64.
- **`/config` crash (TD-B1), in the real program:** add two models, go to the last row, Ctrl+E, `y`. `main` ends. The branch goes on, and `settings.json` is unchanged.
- **Bugs found:** none.

A new binary gets `no route to host` in a tmux server that another app started. `main` does the same. It is the macOS local network permission; a tmux server of its own (`tmux -L <name>`) works.

## Not tested

- Windows: the code and tests were compiled and vetted, not run.
- `docker/denylist-test.sh`, and the static Linux binary on Alpine.
- A run in the background, the viewer, control mode and a sudo password by hand. The process tests of `cmd/gohome` cover them.
