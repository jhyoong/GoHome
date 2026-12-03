# Live test: feat/approval-guard

Date: 2026-12-03. Branch `feat/approval-guard` at `c2c69a0`. Branch binary and `main` binary built by `compare-binaries.sh`. Endpoints are local only (192.168.50.210 for local-openai and E2E, 192.168.50.128 for local-direct-anthropic).

## What reaches the binary

`cmd/gohome` (new `headless.go`, `main.go`, `auto.go`), `internal/agent` (`run.go`, `spawn.go`, `errors.go`, `events.go`), `internal/guard` (new `configdir.go`, `interp.go`, plus `check.go`, `compile.go`, `suggest.go`, `auto.go`, `persist.go`), `internal/headless` (new `policy.go`, `frontend.go`), `internal/session`, `internal/tools/subagent.go` and `internal/tui` (approval menu, slash commands, resume links). No dependency or toolchain changes. Branch binary is 156 KB larger than `main`. Cross-builds are within the 25 MB limit (largest: windows/amd64 at 17877 KB). govulncheck reports the same 2 standard library findings on `main` and the branch.

## Results

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| Build (vet, unit tests, lint v2.15.0: 0 issues, cross-builds) | Pass | Pass |
| E2E suite | Fail as committed (does not compile). Pass with a 2-line test fix | (E2E uses local-openai only) |
| Headless (T1 tool chain, T2 subagent, T3 JSONL) | Pass (3/3) | Pass (3/3) |
| Compaction | Pass (4 summaries) | Pass (11 summaries, 1 "summary not shorter" notice) |
| TUI markdown and code | Pass | Not tested |
| TUI approval `1`, `3`, Esc | Pass | Not tested |
| TUI model switch (settings hash unchanged) | Pass | Pass (switched to it) |
| TUI quit and resume | Pass | Pass |

### E2E

On the branch, `go test -tags e2e ./gohome/test/e2e/` fails to build:

```
smoke_test.go:276:3: not enough arguments in call to headless.NewInteractiveFrontend
	have (*strings.Reader, bool, *strings.Builder)
	want (io.Reader, bool, io.Writer, headless.Options)
```

The same error is at line 960. `main` compiles (`go vet -tags e2e` passes in the `main` checkout). In a scratch worktree of `c2c69a0`, I added `headless.Options{Policy: headless.PolicyYolo}` at both calls (the test guard is in yolo mode, so behavior is unchanged). Then 12 tests pass and `TestE2EWebSearchSearXNG` is skipped. The fix is not committed; see follow-up 108.

### Compaction

All summaries describe the earlier turns (files, contents, commands, results). local-openai summary 3 mentions "the user instructed that this response be limited to a summary", which is the known wording issue in follow-up 81, but it still describes the turns. local-direct-anthropic summary 1 says no tool results were visible yet, which was true at that point. Files on disk were `notes1.txt` to `notes4.txt` for both models. No tool errors.

## Branch-specific checks (Task 14)

| # | Check | local-openai | local-direct-anthropic |
|---|---|---|---|
| 1 | Headless `--approve=deny` | Pass | Pass |
| 2 | JSONL `--approve=ask`: allow, deny, deny_stop | Pass | Pass |
| 3 | Sudo without and with `GOHOME_SUDO_PASSWORD` | Pass | Pass |
| 4 | TUI `[5] Deny and continue`; `3` and Esc stop | Pass | Pass (`5` only) |
| 5 | Subagent deny and stop, resume_id, links after `--resume` | Pass | Pass |
| 6 | Config write prompt with `write` whitelisted | Pass | Pass |

1. **Headless deny.** Prompt: run `uname -s` with the shell tool. Both models: exit 3, stderr `gohome: denied shell: uname -s`, and a final reply on stdout that explains the refusal. Both models then tried `read` as a fallback, which was also refused (`gohome: denied read: read`; the line has no path, see follow-up 109). `main` with the same command exits 1 with `gohome: --prompt (non-interactive mode) requires --yolo`.
2. **Ask mode.** A python driver answered `approval_request` lines. With `allow` then `deny`: `uname -s` ran, `whoami` got `The user denied this call. This was a user decision. Try a different approach.`, the model wrote a final reply with both results, exit 0. With `deny_stop` on the first call: the tool result is `Tool call denied by user.`, then `tool_denied` and `run_done`, no second call, no reply text, exit 0. Exit 0 is correct because the caller's own denials are not counted. A sudo command in ask mode had `needs_sudo_password: true`.
3. **Sudo** (`sudo echo hi`, `--yolo`). Without the variable: exit 3, `gohome: denied shell: sudo echo hi`, tool error `Refused: sudo needs a password. Set GOHOME_SUDO_PASSWORD for headless runs.` With a fake value: the command was attempted, output `Sorry, try again.` ... `gohome: sudo pre-authentication failed, command not run`, exit 0. No real password was used.
4. **TUI deny and continue.** Two shell calls in a row; `5` on the first. The model got `The user denied this call. This was a user decision. Try a different approach.`, went on to the second call, and finished with a summary. `four.txt` was not created, `five.txt` was. On local-direct-anthropic, `5` led the model to follow the prompt's fallback (reply SKIPPED). `3` and Esc both showed `Tool call denied. Waiting for your input.` and created no file.
5. **Subagent.** The child's shell call was denied with `3`. The child view showed `Tool call denied. The subagent stopped; the main session continues.` The parent got `Subagent <id> was stopped: the user denied shell "touch sub1.txt". This was a user decision, do not retry the same call.`, the last reply, and `To continue this subagent, call subagent with resume_id="<id>" and a new task.` The parent kept going. Calling the subagent tool with `resume_id` ran in the same child session (one `-sub-1.jsonl` file); the child view shows the first denied call, then `touch sub2.txt` and `DONE`. After `/quit` and `--resume`, both subagent entries show `subagent <id>` and `ctrl+→ to view`, and the child view shows both tasks.
6. **Config writes.** With `.gohome/whitelist.json` set to `{"tools":["write"]}`, a write to `.gohome/notes.txt` showed the menu with `[2] Allow always  (not for gohome config files)`. Denied with `3`; no file was written. A write to `plain.txt` ran with no prompt. In headless `--yolo`, a write to `.gohome/notes.txt` was refused with `Refused: writes to gohome config files need a user decision, and this headless run cannot ask.` and exit 3.

`[2] Allow always` was not chosen anywhere. No whitelist file outside the scratch dirs was changed.

## Bugs

| Bug | On main? |
|---|---|
| E2E suite does not compile (follow-up 108) | No, branch only |
| Refused-call stderr line shows no path for `read`, `write`, `edit` (follow-up 109) | The stderr line is new on the branch; the summary function is the same on `main` |
| Approval menu footer says `Esc: deny`, but Esc is deny and stop (follow-up 110) | Footer text is the same on `main`, but `main` had only one plain deny |
| Live subagent view does not show the task text (follow-up 111) | Yes, seen on `main` too |

Notes, not bugs:
- In yolo mode the model offered to write `.gohome/notes.txt` with a shell command instead. Shell writes into `.gohome` are a listed non-goal in the design spec.
- In one TUI run my `/quit` arrived while an approval for an `ls` was open; Enter picked the highlighted `Allow once`. This is expected menu behavior and was a timing issue in my test script.

## Not tested

- `--approve=auto` in headless mode.
- `[4] Deny and steer` and `[2] Allow always` (on purpose).
- TUI sudo password dialog.
- TUI markdown and `1`/`3`/Esc approval on local-direct-anthropic (only `5` was tested there).
- Headless `ask` with `sudo_password` in the response, and `user_message` lines sent while a request is open.
- Windows and Linux binaries were only cross-built, not run.

## Scratch dirs

- Binaries: `/tmp/gh-bin.9ZlJ` (base-src worktree removed). Patched E2E worktree `/tmp/gh-e2epatch.CEFd/src` removed.
- Headless: `/tmp/gh-work.0cKv`, `/tmp/gh-work.CmgF`.
- Compaction: `/tmp/gh-proj.yw2z`, `/tmp/gh-proj.oy9H`.
- Check 1: `/tmp/gh-work.ExN1`, `/tmp/gh-work.LlU6`, main `/tmp/gh-work.yC6I`.
- Check 2: `/tmp/gh-work.QUxq`, `/tmp/gh-work.EyTg`, `/tmp/gh-work.FSAG`, `/tmp/gh-work.CfRs`, `/tmp/gh-work.ni84`.
- Check 3: `/tmp/gh-work.BOxs`, `/tmp/gh-work.1yzT`, `/tmp/gh-work.7WvB`, `/tmp/gh-work.LnXa`.
- Headless config write: `/tmp/gh-work.QcT2`.
- TUI: `/tmp/gh-tui.xJnn` (standard checks, check 4), `/tmp/gh-tui.NqcM` and `/tmp/gh-tui.AYwo` (check 5), `/tmp/gh-tui.ELAQ` and `/tmp/gh-tui.r3Vu` (check 6), main `/tmp/gh-tui.CuBy`.
- Test scripts: `/tmp/gh-scripts`.
- Session logs: `~/.gohome/sessions/<scratch-dir-name>-*`.

## Fixes after the live test

Fixed in the commit "fix: live test findings 108-110" on `feat/approval-guard`:

- 108: the E2E tests now pass `headless.Options` to `NewInteractiveFrontend`. `go vet -tags e2e` compiles.
- 109: the guard summary for `read`, `write` and `edit` is the `path`, so refused-call lines show the file.
- 110: the approval footer says `Esc: deny and stop`. Snapshots updated.

Item 111 is still open.
