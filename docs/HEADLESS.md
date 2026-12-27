# Headless mode

`--prompt <text>` runs one prompt and exits. `--prompt -` reads JSONL messages from stdin and writes events to stdout (it needs `--verbose`). The approval policy decides what happens to a tool call that is not whitelisted:

| Policy | Behavior |
|---|---|
| `deny` (default) | The call is refused |
| `auto` | The auto mode classifier decides. Unsafe calls and classifier failures are refused |
| `ask` | JSONL mode only (`--prompt -`). gohome asks the caller for each call |
| `yolo` | Every call is allowed, except commands on the denylist, writes to `.gohome` or a skill folder, and `sudo` without a password. `--yolo` is shorthand for this |

**Empty messages.** In JSONL mode, a `user_message` with no text (or only white space) and no images is not sent. gohome writes a `warning` line with `user_message skipped: the message is empty` and reads the next line.

**Images.** `--image <path>` and the JSONL `images` field attach images. An image path written in the prompt text is attached too, as in the TUI. See [Images](USAGE.md#images).

The denylist applies in every policy. `--yolo` with a different `--approve` value is an error. A refused call returns a tool error that tells the model to try another approach, and the run continues.

`--prompt` with `--resume` or `--session` takes the session lock like the TUI. It refuses a session that another gohome holds, and a session that is parked at a tool call, with exit code 1. Headless mode never parks. See [Background runs](BACKGROUND.md).

**Ask protocol.** gohome writes one line to stdout:

```json
{"type":"approval_request","id":"<tool use id>","session_id":"...","tool":"shell","summary":"...","input":{},"needs_sudo_password":false,"password_only":false,"auto_reason":"","auto_error":"","dir":""}
```

`auto_reason` is the classifier's reason when it flagged the call. `auto_error` says why auto mode could not judge the call (the classifier failed or none is configured). Both are empty otherwise.

`dir` is the shell folder when it is not the project folder, and empty otherwise. Shell commands and relative paths in the call use it.

The caller answers on stdin with a line that has the same `id`:

```json
{"type":"approval_response","id":"<tool use id>","decision":"allow"}
```

`decision` is `allow`, `deny` (refuse the call and continue) or `deny_stop` (refuse the call and end the run). Inside a subagent, `deny_stop` ends only that subagent; the parent gets the result and continues. For a sudo command, an `allow` response can carry `"sudo_password"`. `user_message` lines sent while a request is open are queued, and `exit` ends the run. There is no "allow always" in headless mode.

**Questions.** With `ask`, the model also has the `question` tool. gohome writes one line, and waits:

```json
{"type":"question_request","id":"<tool use id>","session_id":"...","questions":[{"label":"Database","question":"Which database?","options":[{"label":"SQLite","description":"Single file"}],"multiple":false}]}
```

The caller answers with one entry per question, in the same order:

```json
{"type":"question_response","id":"<tool use id>","answers":[{"selected":["SQLite"],"text":""}]}
```

`selected` holds option labels and `text` a typed answer. Use one of them, or several labels and text when `multiple` is true. Leave both empty for no answer. An answer that does not fit gets a `warning` line, and gohome keeps waiting. `"decision":"deny_stop"` instead of `answers` ends the run. The other policies do not have the `question` tool.

**Sudo.** Set `GOHOME_SUDO_PASSWORD` to let sudo commands run. gohome reads it at startup and removes it from its own environment, so child processes do not inherit it. Without it, sudo calls are refused (in `ask` mode the caller is asked for the password). If sudo rejects the password, gohome forgets it, and later sudo calls of the run are handled as if it was not set. The TUI ignores this variable.

**Warning:** removing the variable does not hide the value. Any process of the same user, including shell commands the model runs, can read it from gohome's process environment (for example `ps eww -p <pid>` on macOS or `/proc/<pid>/environ` on Linux), and from the calling process if that process exported it. Safer options: add `NOPASSWD` sudoers rules for only the commands the run needs, or use `--approve=ask` and let the caller supply the password.

**Refused calls.** A call refused by policy (the denylist, the `deny` and `auto` policies, a missing sudo password, or a write to `.gohome` or a skill folder) is reported. Plain-text mode prints `gohome: denied <tool>: <summary>` on stderr. JSONL mode emits an event with `"kind":"tool_refused"`. In `ask` mode, the caller's own deny answers are not counted. The `tool_result` event of a skipped call has a `skip` field with the reason (see [Events](CONTROL.md#events)).

**Notices.** Plain-text mode also prints each notice on stderr, for example `gohome: Retry 2/3 in 4s: <error>`, an empty or cut off reply of the model, or a compaction failure, so a long retry loop does not look like a hang. Notices from a subagent start with `gohome: subagent <id>:`. JSONL mode emits them as events with `"kind":"notice"`. `--silent` turns off both the notice and denied lines; errors are still printed. Warnings at the start, for example about a skipped whitelist rule, denylist entry or skill, go to stderr in both modes, also with `--silent`. Control characters in the text on stderr are written as escapes, such as `\x1b`, because the text can come from a server or from a settings file. This holds for errors before the run starts too. The reply on stdout is not changed.

**Long runs.** For a slow server or a run that may take all night, raise the timeouts and the retries first. See [Slow servers and overnight runs](CONFIGURATION.md#slow-servers-and-overnight-runs).

**Exit codes:**

| Code | Meaning |
|---|---|
| `0` | Finished with no errors and no refused calls |
| `1` | An error. JSONL mode does not stop at an agent error: it emits an error event and keeps reading stdin, then exits `1` |
| `2` | Bad flags |
| `3` | Finished, but at least one call was refused by policy |
| `130` | Interrupted by SIGINT or SIGTERM. The run is cancelled and the running command is stopped first. If gohome is still there after half a second, the next signal ends it at once, without this code |

If a run has both an error and a refused call, the exit code is `1`.

## Control mode

`gohome --control` is for another program that runs a full session without the TUI, on Linux and macOS. It reads JSON lines on stdin all the time, so the program can send messages, steer and cancel a run, change the approval mode, and answer approvals and questions. Agent events go to stdout.

```sh
gohome --control --cwd <dir> [--session <id> | --resume] [--model <name>] [--auto | --yolo]
```

Unlike `--prompt -`, it can save "allow always" rules, deny with a message and park: when the program goes away, a run goes on and waits at the first call that needs approval.

Four flags work on saved sessions and exit: `--list-sessions`, `--show-session`, `--stop-session` and `--delete-session`.

The protocol, the output of these flags and the exit codes are in [CONTROL.md](CONTROL.md).
