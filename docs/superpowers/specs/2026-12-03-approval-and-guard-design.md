# Approval, deny behavior and guard security

Covers TODO sections 1 and 2: items 84-91 in `docs/FOLLOWUP_TASKS.md`. Background: `docs/reviews/2026-12-02-past-design-decisions.md`, decisions 2 and 4 in "Decisions (2026-12-03)".

## Why

- gohome is called headless by scripts and other agents. Today `--prompt` needs `--yolo`, so a caller cannot run gohome with whitelist-only safety. Sudo runs with no password.
- A caller wants either work done (files changed) or research done, and always a final reply. A refused call should not end the run without a reply.
- In the TUI, Deny ends the whole run, even when the denial happens inside a subagent. The child's work is lost.
- The whitelist has gaps: interpreters let any code through, suggested patterns are too broad, the model can rewrite its own whitelist, and auto mode has an exfiltration path.

## Goals

1. Headless runs are safe by default and still end with a reply.
2. Callers can tell from the exit code whether some calls were refused.
3. In the TUI, the user can deny a call without ending the run.
4. A denial inside a subagent ends only that subagent. The parent can resume it.
5. Close the four guard gaps (88-91).

## Non-goals

- UI refactor of subagent views (set aside in TODO).
- Guarding shell commands that write into `.gohome` (only `write` and `edit` are covered).
- Parallel subagents or deeper nesting.
- Sudo password from a file descriptor.
- Migration or warnings for state from older gohome versions.

## Anti-goals

- A headless run that silently allows calls the user did not approve.
- A sudo password that a shell command run by the model can read.
- Changing what number keys [3] and [4] do in the approval prompt.

---

## Part A. Headless approval (84, 85)

### Flags

- New flag `--approve=deny|auto|ask|yolo`. Only valid with `--prompt`. Default `deny`.
- `--yolo` with `--prompt` is shorthand for `--approve=yolo`. `--yolo` together with `--approve` set to another value is an error.
- `--prompt` no longer requires `--yolo`.
- `--auto` with `--prompt` stays an error. Use `--approve=auto`.
- `--approve=ask` requires `--prompt -` (JSONL mode). Otherwise it is an error.
- The denylist always applies, in every policy.

### Policies

The headless frontend's `RequestApproval` implements the policy. The guard's check order stays the same (denylist, yolo, whitelist, auto, prompt).

- `deny`: calls that are not whitelisted are refused.
- `auto`: the guard runs in auto mode. Calls the classifier marks unsafe, and classifier failures, are refused. The refusal text includes the classifier reason.
- `yolo`: the guard runs in yolo mode.
- `ask`: gohome writes an `approval_request` line to stdout and waits for an `approval_response` line on stdin (see below).

A refused call gets a tool error, and the run continues, like "deny and continue" in Part B. Text:

`Refused: this call is not allowed by the headless approval policy (<policy>)[: <classifier reason>]. Try a different approach that does not need it.`

### `ask` protocol

Request (stdout):

```json
{"type":"approval_request","id":"<tool_use_id>","session_id":"...","tool":"shell","summary":"rm -rf build","input":{...},"needs_sudo_password":false,"password_only":false,"auto_reason":""}
```

Response (stdin):

```json
{"type":"approval_response","id":"<tool_use_id>","decision":"allow|deny|deny_stop","sudo_password":"..."}
```

- `allow` = allow once. `deny` = deny and continue. `deny_stop` = deny and stop.
- No "allow always" in headless mode.
- While waiting for the response, gohome keeps reading stdin. `exit` ends the run. A `user_message` is queued and becomes the next turn after the run ends, the same as a message sent mid-run today. `AwaitUserInput` reads the queue first. A response with the wrong `id` gets a warning and is ignored.
- `ApprovalRequest` needs the tool_use ID. Add a `ToolUseID` field to `guard.ApprovalRequest`, filled from the agent.

### Sudo

- At startup, gohome reads `GOHOME_SUDO_PASSWORD` and calls `os.Unsetenv` on it before any tool runs, so child processes cannot see it.
- Headless, any policy: when a command needs the sudo password, use that value. If it is not set, the call is refused: `Refused: sudo needs a password. Set GOHOME_SUDO_PASSWORD for headless runs.` In `ask` mode, the caller is asked instead (`needs_sudo_password: true`) when the env var is not set.
- The TUI ignores `GOHOME_SUDO_PASSWORD` (it still unsets it). Builder's call whether the TUI should use it; default is no.

### Refused-call report

- In plain-text mode (`--prompt "..."`), each refused call prints one line to stderr: `gohome: denied <tool>: <summary>`.
- In JSONL mode, each refused call emits an event (builder picks the name, for example `tool_refused`) with tool, summary and reason.
- Denylist matches count as refused calls.
- Only policy refusals count: the denylist, the `deny` and `auto` policies, missing sudo password, and `.gohome` writes. In `ask` mode, the caller's own `deny` and `deny_stop` answers are not refused calls. They are not reported and do not cause exit code 3. Record this in ADR-008.

### Exit codes

| Code | Meaning |
|------|---------|
| 0 | Finished, no calls refused |
| 1 | Error |
| 2 | Bad flags or usage (Go `flag` already uses 2) |
| 3 | Finished, at least one call was refused |
| 130 | Interrupted (SIGINT or SIGTERM) |

- JSONL mode: an agent error no longer ends the process. gohome emits an error event and keeps reading stdin. The exit code at the end is 1 if any turn had an error, else 3 if any call was refused, else 0.
- Document the codes in README.md.

## Part B. Three deny options (86)

### Approval prompt

```
[1] Allow once
[2] Allow always
[3] Deny and stop
[4] Deny and steer
[5] Deny and continue
```

- [3] and [4] keep today's behavior. [5] is new.
- Esc = deny and stop.
- New outcome `guard.DenyContinue`, with decision reason `user_denied_continue`.
- Deny and continue result text: `The user denied this call. This was a user decision. Try a different approach.` The run continues. It does not set `anyDenied`.
- The password-only sudo prompt keeps its current options.

### Inside a subagent

- Deny and continue, and deny and steer, act only on the child, as in the main session.
- Deny and stop ends only the child. `Spawn` returns a normal tool result (not a spawn error) to the parent, and the parent run continues. Text:

  ```
  Subagent <child_id> was stopped: the user denied <tool> "<summary>". This was a user decision, do not retry the same call.
  Last reply from the subagent:
  <last assistant text, or "(none)">
  To continue this subagent, call subagent with resume_id="<child_id>" and a new task.
  ```

- To build this, the child's `ErrToolDenied` needs to carry the denied tool and summary. Builder picks how (wrapped error type is suggested).
- Child errors (1.A6): when a child ends with any other error, the result includes the error, the last assistant text, and the same resume hint. `IsError` is true.
- Child end reason: add `"stopped"` (user denial) and `"error"` next to `"done"` and `"cancelled"` (1.A11).

## Part C. Resume a subagent (87)

- The `subagent` tool schema gets an optional `resume_id`. With `resume_id`, `task` is the new user message for that child. `system_prompt` is ignored when resuming.
- A custom child system prompt is saved in the child's `session_start` event (new field), so a resumed child keeps its original prompt. A child without a custom prompt uses the parent's current prompt.
- A resumed child uses the parent's current model settings, the same as a new child.
- Any child of the current session can be resumed, not only stopped ones.
- `Spawn` (or a new `Resume` method on the same interface) finds the child file among the current session's children, loads it with `session.Load`, appends the new task as a user message, opens the same file with `session.OpenWriter` (append mode), and runs the child again. Depth stays 1.
- Errors (tool error results): unknown ID, ID that is not a child of this session, ID of a child that is currently running.
- The child's `ParentToolUseID` for this run is the new tool_use ID. The TUI links the new tool entry to the same child session (ADR-001 linking by tool_use ID). Opening it shows the full child history.
- The links must survive reopening the parent session with `/resume`. One child can link to several tool entries (the first spawn and each resume). Each resume writes a saved record of the new tool_use ID, for example a resume event in the child file or `ToolUseID` on `SubagentSpawn` (review item 1.A9). `session.Load` and `LoadResumedSession` (`tui/model_slash.go`) link every recorded tool_use ID to the same child. Builder picks the record format. Record this in ADR-009.
- When the TUI resumes a child it had marked completed, the child's view becomes live and steerable again.
- The subagent tool entry in the main view shows the child session ID, for both new and resumed subagents.
- Every subagent result (done, stopped, error) ends with the child ID, so the model can resume it later. Builder picks the exact wording for the "done" case.

## Part D. Guard security (88-91)

### 88. Interpreters and wrappers in whitelist patterns

Interpreter and wrapper list (one shared list in `guard`):
`bash sh zsh dash ksh fish pwsh powershell cmd python python3 node deno bun perl ruby php lua awk gawk mawk env xargs nice nohup timeout exec eval command busybox`.

Refused patterns (shell rules only):
- A bare interpreter: the pattern's fixed prefix is only the interpreter word (`^bash`, `^python`, `^env`).
- An interpreter followed by a code flag: `-c`, `-e`, `--eval`, `-E`, `-r`, `--command`, `-Command`, `-EncodedCommand` (case-insensitive for PowerShell). Builder may extend this list.

Where they are refused:
- "Allow always" editor in the TUI: the pattern is rejected with an error message, like other invalid patterns today.
- Whitelist files at load: the rule is skipped and a warning is shown (TUI notice, stderr in headless).

Other patterns that start with an interpreter (for example `^python -m pytest`) are allowed. The "Allow always" editor shows a warning line for them.

Since the patterns are regexes, "fixed prefix" means the literal text the pattern starts with after `^`. Builder decides how to extract it; a pattern whose literal prefix cannot be read (for example it starts with a group) and that could match an interpreter should be treated as refused.

Match-time checks (also apply to rules already in files):
- `find` commands with `-exec`, `-execdir`, `-ok`, `-okdir`, `-delete` or `-fprint*` are never auto-approved by a whitelist rule.
- `git` commands with `-c` or `--config-env` before the subcommand are never auto-approved.
- On Windows (`hostGOOS == "windows"`), a command that contains `(` is never auto-approved.

"Never auto-approved" means the whitelist does not allow it. Yolo and auto still apply.

### 89. Suggested patterns

- Known tools keep today's rules (`git`, `go`, `npm run`, `python -m`, ...).
- For `python`/`python3` without `-m`, and for any command in the interpreter list or the destructive list, the suggestion is the exact full command ending in `$`.
- Destructive list: `rm rmdir mv dd chmod chown kill pkill killall shred truncate mkfs`. Builder may extend it.
- Other commands: the first two words, or the full command ending in `$` if it has only one word.
- A suggestion must never be a pattern that Part D 88 refuses.

### 90. Writes to gohome's config

- `write` and `edit` calls whose target is under `~/.gohome` or `<project>/.gohome` always reach the approval prompt. This skips the whitelist, yolo and auto steps. The denylist still applies first.
- Paths are made absolute (relative to the project directory), cleaned, and symlinks resolved (for a file that does not exist yet, resolve the nearest existing parent).
- "Allow always" is not offered for these calls.
- Headless: refused in `deny`, `auto` and `yolo`. Sent to the caller in `ask`.

### 91. Auto mode and `web_search`

- Remove `web_search` from `autoSkipTools`. `read` and `subagent` stay.

## ADRs

Add two ADRs to `docs/ADR.md`, same format as the existing ones:
- ADR-008: Headless approval policy, exit codes and the sudo env var (Part A).
- ADR-009: Three deny options, a subagent stop ends only the child, and resuming subagents (Parts B and C).

## Docs to update

- README.md: `--approve`, `GOHOME_SUDO_PASSWORD`, exit codes, `ask` protocol, the new deny option, refused whitelist patterns.
- `docs/TODO` and `docs/FOLLOWUP_TASKS.md`: tick items 84-91.

## Testing

- Unit tests for each part: guard (patterns, suggestions, `.gohome` writes, auto skip list), headless frontend (each policy, `ask` protocol, sudo env var), agent (deny and continue, child stop, child error result, resume), TUI snapshots for the new prompt option and the child ID on the tool entry.
- Live test with the `gohome-full-test` skill against a local endpoint before merging.

## Left to the builder

- Event names for refused calls and JSONL errors.
- Internal structure (new files, type names).
- Exact wording of messages not quoted above.
