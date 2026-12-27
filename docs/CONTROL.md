| `pattern_warning` | Why `suggested_pattern` is broad, or `""`. Show it next to the pattern before the user picks `allow_always` |
# Control mode

`gohome --control` runs one session for another program. The program (the caller) starts gohome as a child process, writes JSON lines to its stdin and reads JSON lines from its stdout. There is no server and no listening socket. Four other flags list, show, stop and delete saved sessions.

This file is the contract for callers. Protocol version: **1**. The reasons behind it are in [ADR-032](ADR.md).

`--control` works on Linux and macOS. On Windows it exits with code 1.

## Versions

`ready.protocol` is the protocol version. A change that breaks callers raises it. A new field, event or line does not, so a caller must ignore fields, `kind` values and `type` values that it does not know.

## Start

```
gohome --control --cwd <dir> [--session <id> | --resume] [--model <name>] [--auto | --yolo]
```

| Flag | Meaning |
|---|---|
| `--cwd <dir>` | The project folder. Without it, the folder gohome is started in |
| `--session <id>` | Resume this session of the folder |
| `--resume` | Resume the session of the folder that was started last (`--list-sessions` sorts by last activity instead). With no sessions it starts a new one, and `ready.resumed` is `false` |
| `--model <name>` | A model config name from the settings. Without it, `defaultModel` |
| `--auto`, `--yolo` | Start in that approval mode. Without them, `ask` |

- Any other flag together with `--control` is a usage error (exit 2). So is an empty value for `--cwd`, `--session` or `--model`.
- A new session, a resume, or a change of model, project or settings needs a new process.
- A resumed session uses `--model` or `defaultModel`, not the model it last ran on. A caller that wants the old model passes it.
- The settings, whitelist and denylist files are read as usual. Control mode cannot change the settings.
- `GOHOME_SUDO_PASSWORD` works as in headless mode: gohome reads it at startup and removes it from its own environment.

If gohome cannot start, stdout is empty, the reason is on stderr, and the exit code is 1. This includes a session that does not exist and a session that another gohome process holds, also one that runs in the background. A wrong flag or a missing `--cwd` folder gives exit code 2, also with an empty stdout.

Otherwise the first line on stdout is always `ready`:

```json
{"type":"ready","protocol":1,"version":"dev","pid":78577,"session_id":"li2mhd7h","cwd":"/home/me/project","model":"local","context_window":128000,"mode":"ask","resumed":false,"parked":false,"skills":[]}
```

| Field | Meaning |
|---|---|
| `protocol` | Protocol version |
| `version` | The gohome version, as plain text |
| `pid` | Process id of gohome |
| `session_id` | The session. A new session with no user message is removed when gohome exits, also when its only message was cancelled and removed (`rewound`). A later `--session` with that id fails |
| `cwd` | The project folder |
| `model` | The model config name (what `--model` takes) |
| `context_window` | Context window of that model, in tokens |
| `mode` | `ask`, `auto` or `yolo` |
| `resumed` | `true` when a saved session was opened |
| `parked` | `true` when the session waits at a tool call. A run then starts at once, without a `user_message`. See [Parked sessions](#parked-sessions) |
| `skills` | Array of `{"name","description"}`, `[]` when there are none. A message that starts with `/<name>` uses the skill |

`warning` lines can follow `ready`, for example for a whitelist rule or a denylist entry that was skipped.

### Parked sessions

The run that starts with `parked: true` takes up the call that was waiting.

- The call is checked again with the approval mode and whitelist of the new process. With `--yolo`, `--auto` or a new whitelist rule it can run with no `approval_request`. A client that wants the user to be asked opens the session without `--yolo` and `--auto`.
- A question is always asked again.
- `tool_call_done` is not repeated. For a question or a subagent, `tool_started` comes again with the same id, and `session_started` comes again for the subagent.
- SIGTERM before the call has started, for example while the auto mode classifier checks it, leaves it parked and exits 0. A `run_end` with `parked` can be missing then, when the run had not begun. Once the call runs, which needs no `approval_request` with `--yolo`, `--auto` or a whitelist rule, SIGTERM cancels it.
- When the call is allowed, its approval is saved to disk before the call runs. If that fails, for example on a full disk, the call does not run and still waits, and the run ends with `outcome` `error`. After that, every `user_message` and `compact` of this process ends with `error` too, and nothing is sent to the model. A `user_message` also gives a `rewound` event with its text. Fix the cause, send `exit`, and open the session again.

## The pipes

- One JSON object per line, UTF-8, in both directions. A line can have any length.
- Lines from gohome are protocol lines, which have a `type`, or agent events, which have a `kind`. The events are the same as in `--prompt -`.
- **Always read stdout until it closes, or close your end of it.** This is also true after `exit`. While the caller holds a full pipe open and does not read it, the run blocks, and neither SIGINT nor SIGTERM can end the process.
- stderr gets plain text, for example `gohome: resuming session <id> (<file>)`. It is not part of the protocol. Read it or discard it, so that pipe cannot fill up.
- Start gohome in its own session or process group (`setsid`). In a shared terminal, Ctrl+C sends SIGINT to gohome too, and that cancels the run.
- To let go of a run, close stdin. Do not send SIGTERM, because it cancels a run that is at work.
- A caller that is a systemd service needs one more step. With the default `KillMode=control-group`, a stop or restart of the service sends SIGTERM to every process in its control group. `setsid` does not leave that group, so an active run is cancelled. Set `KillMode=process` for the service, or start each gohome in its own scope, for example with `systemd-run --user --scope`.

### Untrusted text

`summary`, `input`, `auto_reason` and session titles come from the model or a user. They can hold terminal escapes and bidi controls, which can make a command look like another one. A client:

- escapes them for the place where it shows them, and makes control characters visible;
- shows `input`, not only `summary`. For `write` and `edit` the summary is only the path;
- shows `auto_reason` as text written by a model, not as a fact from gohome.

## Lines from the caller

Every line gets exactly one `reply`, also an empty or broken one. Lines after `exit` are not read and get no reply. `ref` is an optional string that comes back in the reply.

| `type` | Fields | Accepted when |
|---|---|---|
| `user_message` | `content`, `images` (paths) | No run is active |
| `compact` | | No run is active |
| `steer` | `content`, `session_id` (a running subagent; default is the main session) | A run is active and no steer is waiting for that session |
| `cancel` | | A run is active, or was just accepted |
| `set_mode` | `mode`: `ask`, `auto` or `yolo` | Always |
| `approval_response` | `id`, `decision`, and the fields below | That approval is open |
| `question_response` | `id`, and `answers` or `"decision":"deny_stop"` | That question is open |
| `exit` | | Always. Same as closing stdin |

- `user_message` needs `content` or `images`. Give absolute image paths; a relative one starts from the project folder. Images can be PNG, JPEG, GIF (first frame) or WebP, up to 20 MB and 50 megapixels. If one file in `images` cannot be read, the whole message is refused. An image path written in `content` is attached too; if that file cannot be read as an image, a `notice` says so and the message is sent without it.
- A `steer` is a message for a run that is at work. The model reads it after the current tool call or turn. The first call of a reply, and a call that waits for approval, still go on. Only the later calls of that reply are skipped, each with an error `tool_result`. After a `deny_stop` that session reads no more steers: an unread one comes back as `steer_returned`.
- `cancel` ends the run. In the run of a `user_message`, the message and everything after it are removed from the session, and a `rewound` event carries its text, as long as in this run no tool started (`tool_started`, also for a question), no compaction succeeded, and no steer or `deny_steer` message reached the model. So a reply that is already streaming, or a call that waits for approval, is removed too: remove everything after the message. Otherwise the session keeps what happened, with `[Cancelled by the user]` after a partial reply. A cancel by signal never removes the message. A cancel that comes when the run has just finished changes nothing: the message stays, and `run_end` says how the run ended.
- `set_mode` works during a run. It applies from the next tool call that is checked, and does not answer a prompt that is already open.

### Replies

```json
{"type":"reply","ref":"1","ok":true}
{"type":"reply","ref":"4","ok":false,"code":"waiting","error":"a steer is already waiting for that session"}
```

`ref` is left out when the line had none, is not valid JSON, or has a `ref` that is not a string. `error` is text for a person; act on `code`.

| `code` | Meaning |
|---|---|
| `running` | A run is active, or gohome is about to exit |
| `idle` | No run is active, or the session of a `steer` is not running |
| `waiting` | A steer is already waiting for that session |
| `stale` | That prompt is not open |
| `broad_pattern` | The whitelist pattern is broad. Send the answer again with `"allow_broad":true` |
| `invalid` | The line or one of its values is wrong |

The reply to a line comes before any line that it causes. After `run_end`, the next `user_message` is accepted, unless gohome is shutting down.

## Approvals

```json
{"type":"approval_request","id":"call_1","session_id":"li2mhd7h","tool":"shell","summary":"go version","input":{"command":"go version"},"needs_sudo_password":false,"password_only":false,"auto_reason":"","auto_error":"","dir":"","suggested_pattern":"^go version","pattern_warning":"","can_allow_always":true}
```

| Field | Meaning |
|---|---|
| `id` | The id of the tool call. Send it back in the answer |
| `session_id` | The main session, or a subagent |
| `tool`, `summary`, `input` | The call. `input` is the tool's own JSON, or `null` |
| `needs_sudo_password` | An `allow` or `allow_always` answer must carry `sudo_password` |
| `password_only` | The call is already allowed and only needs the password |
| `auto_reason` | Why the auto mode classifier flagged the call, or `""` |
| `auto_error` | Why auto mode could not judge the call, or `""` |
| `dir` | The shell folder when it is not the project folder, or `""` |
| `suggested_pattern` | The whitelist pattern for `allow_always`, or `""` |
| `can_allow_always` | `false` when no whitelist rule can be saved for this call |

Answer:

```json
{"ref":"2","type":"approval_response","id":"call_1","decision":"allow"}
```

| `decision` | Extra fields | Effect |
|---|---|---|
| `allow` | `sudo_password` | Run it once |
| `allow_always` | `pattern`, `allow_broad`, `sudo_password` | Save a whitelist rule in `.gohome/whitelist.json` of the project and run the call. If the rule cannot be saved, the call runs once. The reply is still `ok`, and a `notice` event names the file and the cause. For a call of a subagent it comes twice: with the `sessionID` of the subagent, then with that of the main session and `Subagent <id>: ` in front |
| `deny` | | Refuse. The run goes on, and the model is told to try another way |
| `deny_steer` | `content` | Refuse, and give the model this message. The `tool_result` starts with a line that says the user denied the call |
| `deny_stop` | | Refuse and end the run. In a subagent, only the subagent ends |

A refused answer leaves the prompt open, so the caller can try again.

Rules for `allow_always`:

- For `shell`, `pattern` is a regular expression for the command. For `web_fetch` it is a host, and a host with other letters than ASCII is saved in its ASCII form (`xn--...`), which is also the form of `suggested_pattern`. Without `pattern`, `suggested_pattern` is used.
- For `shell` and `web_fetch`, when `suggested_pattern` is `""`, the caller must send a `pattern`, else the answer is refused as `invalid`. `can_allow_always` stays `true` there.
- A caller cannot save a rule for every URL: an empty `pattern` for `web_fetch` means the suggested host, and without one the answer is refused as `invalid`. The TUI can save such a rule.
- For other tools the rule allows every call of the tool, and `pattern` must be left out.
- A pattern that the caller changed and that is broad is refused as `broad_pattern`, unless `allow_broad` is `true`. A broad `suggested_pattern` that is sent back unchanged, or left out, is saved without `broad_pattern`, because `pattern_warning` already said so. A pattern that gohome never allows is refused as `invalid`.
- Broad means only that the pattern lets a program run code from its arguments, for example `^node build\.js`. A pattern that is one whole command ending in `$` is not broad, except with `xargs`. Other wide patterns, such as `^rm`, `^git` or `r`, are saved without `broad_pattern`. Show the user the pattern that is saved.
- `can_allow_always` is `false` for a write to a gohome config or skill folder, for a password-only prompt, and for a sudo command without a suggested pattern.
- The pattern of a sudo command cannot be changed.

In auto mode, a call that the classifier does not allow is asked of the caller, not refused.

A call whose input has a known key in the wrong case (`Command`), or the same known key twice, is never offered. The model gets an error `tool_result` and the run goes on.

Send each answer once. A prompt id is the tool call id of the model server. A server that repeats ids could make a resent answer fit the next prompt.

With `GOHOME_SUDO_PASSWORD` set, `needs_sudo_password` is `false`, and there is no password-only prompt. If sudo rejects that password, gohome forgets it: the call fails with an error in its `tool_result`, and from the next sudo call on, `needs_sudo_password` is `true` and the `sudo_password` of the answer is used. A `sudo_password` from an answer is used for that call only. The sudo password is never written to stdout, the log or the session file.

## Questions

The model has the `question` tool in every approval mode.

```json
{"type":"question_request","id":"call_2","session_id":"li2mhd7h","questions":[{"label":"Database","question":"Which one?","options":[{"label":"sqlite","description":"a file"},{"label":"postgres","description":"a server"}],"multiple":false}]}
```

Answer with one entry per question, in the same order:

```json
{"ref":"7","type":"question_response","id":"call_2","answers":[{"selected":["sqlite"],"text":""}]}
```

`selected` holds option labels and `text` a typed answer. Use one of them, or several labels and text when `multiple` is `true`. A question without options takes only `text`. Leave both empty for no answer. An answer that does not fit is refused as `invalid`. `{"type":"question_response","id":"call_2","decision":"deny_stop"}` ends the run. In a subagent it ends only the subagent, and the parent goes on.

## Lines from gohome

| `type` | Fields | Meaning |
|---|---|---|
| `ready` | see [Start](#start) | Started |
| `reply` | `ref`, `ok`, `code`, `error` | Answer to one input line |
| `approval_request` | see [Approvals](#approvals) | Waits for an answer |
| `question_request` | `id`, `session_id`, `questions` | Waits for an answer |
| `steer_returned` | `session_id`, `content` | The model never read this steer. Give it back to the user |
| `run_end` | `session_id`, `outcome`, `error` | The run is over |
| `warning` | `message` | For example, a skipped whitelist rule or a broken denylist file |

Only one prompt is open at a time, because subagents run one at a time. It closes when an answer is accepted, or at `run_end`.

### `run_end`

```json
{"type":"run_end","session_id":"li2mhd7h","outcome":"done"}
```

| `outcome` | Meaning |
|---|---|
| `done` | Finished |
| `cancelled` | Cancelled by a `cancel` line or a signal |
| `denied` | A `deny_stop` answer ended it |
| `parked` | It stopped at a tool call that waits for the user. gohome then exits |
| `error` | It failed. `error` holds the text. The process goes on and takes the next message, unless a [parked call](#parked-sessions) still waits |

When `run_end` is written, the session file holds the whole run, unless a `notice` event with `session not saved: ...` came before it. That notice comes once per process. After it, no later `run_end` promises a complete file. When lines of a subagent file are lost, a `notice` with `Subagent <id>: session not saved: ...` says so.

A failed model request gives an `error` event, and in the main session `run_end.error` reports the same failure: show one of them. In a subagent the `error` event has the `sessionID` of the subagent, and the run can still end as `done`, so show that event. The session keeps an assistant message that starts with `[Run failed]`.

A reply with no text and no tool call gives a `notice`, and the run ends as `done`. If it has no thinking either, the session keeps an assistant message `[Empty reply]`.

A `notice` also says when the model stopped for another reason than a normal end: the output token limit, a full context window, a refusal, a content filter, or a reason that gohome does not know. The run goes on as it does for a normal end. A reply never gets both notices.

A `compact` that fails also ends as `done`, with a `notice`. Only a `compacted` event means that it worked.

When stdout ends without a `run_end` for an accepted message, that message was not completed and may not be in the session file.

## Events

Every event has `kind` and `sessionID`. Durations are in nanoseconds. Empty fields are left out.

| `kind` | Other fields |
|---|---|
| `sending`, `compacting`, `thinking_done`, `tool_denied`, `run_done` | none |
| `token_delta` | `textDelta` |
| `thinking_delta` | `thinkingDelta` |
| `tool_call_done` | `toolCallID`, `toolName`, `inputJSON`, `dir`: the shell folder when it is not the project folder |
| `tool_started` | `toolCallID`, `toolName`, `inputJSON` |
| `tool_result` | `toolCallID`, `result` {`toolUseID`, `content`, `isError`, `duration`, `skip`}. `skip` says why gohome skipped the call: `steered`, `cancelled`, `denied` (you answered its approval with `deny_stop`) or `after_denied` (an earlier approval or question of the reply got `deny_stop`). Other results have no `skip`, also those for bad arguments and for calls refused with `deny` or `deny_steer` |
| `tool_refused` | `toolCallID`, `toolName`, `summary`, `errMessage` |
| `turn_done` | `stopReason`, `turnStats` {`inputTokens`, `outputTokens`, `cacheReadTokens`, `cacheWriteTokens`, `elapsed`}. `stopReason` is the value of the model server, or `cancelled` from gohome (then without `turnStats`). When the server itself sends `cancelled` or `error`, gohome passes on `server_cancelled` or `server_error` |
| `usage_updated` | `usage` {`inputTokens`, `outputTokens`, `cacheReadTokens`, `cacheWriteTokens`} |
| `retrying` | `retryAttempt`, `retryMax` (below 0: no limit), `retryDelay`, `errMessage`, `retryCompact` (true when the request that failed was for a compaction). A `notice` with the same content always comes with it: show one of them |
| `error` | `errMessage` |
| `notice` | `notice` |
| `compacted` | `compactBefore`, `compactAfter`: estimated tokens of the replaced part, before and after. Compaction can also start by itself during a run |
| `steer_delivered` | `steerText`, `images` |
| `user_images` | `images` |
| `rewound` | `rewoundText`: the cancelled message was removed, or the message was not sent because a [parked call](#parked-sessions) still waits. The `outcome` of the run is `cancelled` in the first case and `error` in the second |
| `session_started` | `parentSessionID`, `toolCallID`: a subagent started |
| `session_ended` | `endReason`: a subagent ended (`done`, `stopped`, `cancelled`, `parked` or `error`) |

An image is {`path`, `mediaType`, `width`, `height`, `origWidth`, `origHeight`, `source`}. `path` is the copy that gohome saved.

There is no event for a normal user message, because the caller sent it. `run_done` also comes for subagents, so use `run_end` for the end of a run.

## When the caller goes away

`exit`, a closed stdin and a crash of the caller all do the same:

| State | What happens |
|---|---|
| No run | Exit 0 |
| A prompt is open | The call parks, exit 0 |
| A run is active | It goes on without a caller and parks at the first approval or question, then exit 0. If it needs neither, it runs to its end, exit 0 |

- A parked session waits in its file. No process runs. Open it with `--control --session <id>`, or in a terminal with `gohome --session <id>`.
- While a detached run goes on, the session lock says `background`, so `gohome --session <id>` in a terminal shows the read-only viewer. No caller can take control of it again.
- In yolo mode a detached run parks only at the prompts that yolo does not skip: a write to a config or skill folder, sudo without a password, and a question.
- A message that was accepted just before the caller left still runs.
- A steer that a detached run has not read when it ends is written as `steer_returned`. It starts no new run.

## Signals and exit codes

| Signal | Effect |
|---|---|
| SIGTERM | Parks an open prompt, and exits 0. It leaves a run that is already parking alone (also exit 0), for example when stdin was closed just before. The call of a [parked session](#parked-sessions) that has not started yet stays parked (exit 0). Otherwise it cancels the run, if there is one |
| SIGINT | Cancels the run, also at an open prompt. The viewer's stop key and `--stop-session` send it |
| SIGHUP, SIGPIPE | Caught and dropped. The closed stdin already says that the caller is gone |

| Exit code | Meaning |
|---|---|
| `0` | After `exit` or a closed stdin, after a park, or at the end of a detached run |
| `1` | gohome cannot start |
| `2` | Usage error |
| `130` | After SIGINT or SIGTERM, also while idle. The exception is a SIGTERM that parks a call, leaves one parked or finds one parking (0). SIGTERM right after stdin was closed while idle can also give 130; nothing is lost |

## Session commands

One-shot flags that print and exit. Each one takes only `--cwd` besides its own flag, and only one can be given (else exit 2). An empty id or an empty `--cwd` is a usage error too. They read no settings and write no log. `--show-session`, `--stop-session` and `--delete-session` look in the folder of `--cwd` (without it, the current folder). An unknown id gives exit 1, the reason on stderr and nothing on stdout.

They do not take the session lock to read, so list and show work while a run is active.

### `--list-sessions`

One line per top-level session of **all** projects, newest activity first:

```json
{"id":"li2mhd7h","cwd":"/home/me/project","title":"run the tests","startedAt":"2026-12-23T17:10:16.247145Z","lastActive":"2026-12-23T17:10:16.279861984Z","parked":false,"live":false}
```

| Field | Meaning |
|---|---|
| `id` | The session id |
| `cwd` | The folder stored in the session file |
| `title` | The first 60 characters of the first message text. For a message that starts with `/<skill>` they come from the marker that gohome puts before the skill text, and the skill text. It can hold newlines, and it can be empty |
| `startedAt`, `lastActive` | When the session started, and when its file was last written (RFC 3339, UTC) |
| `parked` | A hint from the end of the file. After a kill it can be wrong; `--show-session` is exact |
| `live` | A gohome process holds the session |
| `lockMode` | `foreground` or `background`. Only when `live` is `true` |

A session whose project folder is gone is listed too. To show or delete it, give that folder as `--cwd`: only these flags accept a `--cwd` that does not exist. When the project folder itself was a symlink, give the real path.

### `--show-session <id>`

One object on one line:

```json
{"id":"li2mhd7h","cwd":"/home/me/project","model":"local","state":"finished","live":false,"usage":{"inputTokens":900,"outputTokens":20},"messages":[{"role":"user","content":[{"kind":"text","text":"run the tests"}]},{"role":"assistant","content":[{"kind":"tool_use","toolUseId":"call_1","toolName":"shell","inputJson":"{\"command\": \"go version\"}"}],"stopReason":"tool_calls"},...],"subagents":[]}
```

| Field | Meaning |
|---|---|
| `cwd` | The folder it looked in. It can differ from the `cwd` of `--list-sessions` through a symlink |
| `model` | The model config name of the session |
| `state` | `running` (a run in the background), `parked`, `finished`, `lost` (the process ended without a clean stop), or `open` (a gohome has it in the foreground, also a `--control` with its caller) |
| `live`, `lockMode` | As in `--list-sessions` |
| `usage` | Token use of the last request |
| `messages` | The history. After a compaction it holds the summary, not the replaced messages |
| `subagents` | Array of {`id`, `parentToolUseIDs`, `messages`} |
| `warnings` | Array of texts, only when there are any: one for each subagent that is left out because its session file cannot be read. The same texts go to stderr, and the exit code is still 0 |

A message is {`role`: `user`, `assistant` or `tool`, `content`, `stopReason`}. `stopReason` is the value of the model server (`server_cancelled` or `server_error` when the server sends one of these two words), or `cancelled` or `error` from gohome. A block of `content` has a `kind`:

| `kind` | Fields |
|---|---|
| `text` | `text` |
| `thinking` | `text` |
| `tool_use` | `toolUseId`, `toolName`, `inputJson`, `invalidInput` |
| `tool_result` | `toolUseId`, `resultText`, `isError`, `images`, `skip` (as in the event) |
| `image` | `images` |
| `skill` | `text`: the name of the skill. The skill text itself is left out |

Thinking signatures and redacted thinking are left out.

### `--stop-session <id>`

Sends the stop signal (SIGINT) to a run in the background and does not wait for its end. When nothing is running it says so on stderr and exits 0. It refuses a session that is open in the foreground (exit 1).

### `--delete-session <id>`

Deletes the session as `/resume` does. It refuses a session in use (exit 1). Subagent files stay on disk.

## Example

`>` is a line to gohome and `<` a line from it. The lines are shortened with `...`.

```
< {"type":"ready","protocol":1,"session_id":"li2mhd7h","mode":"ask","parked":false,...}
> {"ref":"1","type":"user_message","content":"run the tests"}
< {"type":"reply","ref":"1","ok":true}
< {"kind":"sending","sessionID":"li2mhd7h"}
< {"kind":"tool_call_done","sessionID":"li2mhd7h","toolCallID":"call_1","toolName":"shell",...}
< {"kind":"usage_updated","sessionID":"li2mhd7h","usage":{"inputTokens":900,"outputTokens":20}}
< {"kind":"turn_done","sessionID":"li2mhd7h","stopReason":"tool_calls",...}
< {"type":"approval_request","id":"call_1","tool":"shell","summary":"go version","suggested_pattern":"^go version",...}
> {"ref":"2","type":"approval_response","id":"call_1","decision":"allow"}
< {"type":"reply","ref":"2","ok":true}
< {"kind":"tool_started","sessionID":"li2mhd7h","toolCallID":"call_1",...}
< {"kind":"tool_result","sessionID":"li2mhd7h","toolCallID":"call_1","result":{"toolUseID":"call_1","content":"[exit code 0]\n...","isError":false,...}}
< {"kind":"sending","sessionID":"li2mhd7h"}
< {"kind":"token_delta","sessionID":"li2mhd7h","textDelta":"Done."}
...
< {"kind":"run_done","sessionID":"li2mhd7h"}
< {"type":"run_end","session_id":"li2mhd7h","outcome":"done"}
> {"ref":"13","type":"exit"}
< {"type":"reply","ref":"13","ok":true}
```
