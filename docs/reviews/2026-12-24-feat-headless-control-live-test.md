# Live test: headless control mode

- Date: 2026-12-24
- Branch: `feat/headless-control`, binary built at 83b613e
- Systems: macOS (arm64), and Linux arm64 (Ubuntu 26.04 container, normal user)
- Models: `local-openai` (openai wire) and `local-direct-anthropic` (anthropic wire), both Studio-General on the local network
- Setup: a temporary home folder with only these two models, and a new project folder for each case. A Python script started the binary, read stdout all the time and checked each step. Up to 3 cases ran at the same time.
- `local-openai` went offline near the end. What ran after that used `local-direct-anthropic` (marked A). What this left open is under "Not tested".

No bug against the contract in `docs/CONTROL.md` was found. One problem that `main` has too is under "Bugs".

## Lines from the caller

| Check | macOS | Linux |
|---|---|---|
| `ready`: all fields, `skills` with a skill in the project | Pass | Pass |
| `user_message`: runs. Reply first, `run_end` last, after `run_done` | Pass | Pass |
| `user_message` with `images`: absolute and relative path, no content, a path in `content`, a large image is made smaller. The model named the colours | Pass | Pass |
| An unreadable file in `images` refuses the message. In `content` it gives a `notice` | Pass | Pass |
| `user_message` with `/<skill>`: the skill is used | Pass | Pass |
| `compact`: `compacting`, `compacted`. With nothing to compact: a `notice` and `done` | Pass | Pass |
| `cancel` of a `compact` | Pass | Pass |
| Compaction by itself during a run, and the run goes on | Pass | Pass (A) |
| `steer`: `steer_delivered`, and the answer follows it | Pass | Pass |
| `steer`: later calls of the same reply are skipped with an error `tool_result` | Pass | Pass |
| `steer` that is not read before a cancel: `steer_returned`, then `run_end` | Pass | Pass |
| `cancel` during a tool: `cancelled`, no `rewound` | Pass | Pass |
| `cancel` at an approval, during a reply, and right behind `user_message`: `cancelled` and `rewound`, and the message is not in the session | Pass | Pass |
| `set_mode` at an open prompt: does not answer it, applies to the next call | Pass | Pass |
| `exit` while idle: reply, exit 0, no reply to a later line | Pass | Pass |

## Reply codes

| Code | How | macOS | Linux |
|---|---|---|---|
| `running` | `user_message` and `compact` during a run and at an open prompt | Pass | Pass |
| `idle` | `steer` and `cancel` with no run, `steer` to an ended or unknown subagent | Pass | Pass |
| `waiting` | A second `steer`, to the main session and to a subagent | Pass | Pass |
| `stale` | Wrong id, no prompt, the wrong type of answer, an answer after a cancel | Pass | Pass |
| `broad_pattern` | `^node build\.js`. Accepted with `allow_broad` | Pass | Pass |
| `invalid` | Not JSON, empty line, array, wrong field type, `ref` not a string, unknown type, empty message, bad mode, bad image path, bad decision, `deny_steer` without content, bad pattern | Pass | Pass |

## Approvals and questions

| Check | macOS | Linux |
|---|---|---|
| `approval_request`: all fields. `dir` is set after a `cd` | Pass | Pass |
| `allow` | Pass | Pass |
| `allow_always`: suggested pattern, own pattern. The rule is saved in the project and the next call runs with no prompt | Pass | Pass |
| `allow_always` for `write`: a pattern is refused. Without one, every write is allowed | Pass | Pass |
| `web_fetch`: the suggested pattern is the host, a bad host is refused (call denied, nothing fetched) | Pass | Pass |
| `deny`: the run goes on | Pass | Pass |
| `deny_steer`: not run, the message is the error `tool_result`, the run goes on | Pass, see Bugs | Pass, see Bugs |
| `deny_stop`: `tool_denied`, `run_end` with `denied` | Pass | Pass |
| Auto mode: a safe call runs. A flagged call is asked with `auto_reason`, has no suggested pattern, and `allow_always` without a pattern is refused | Pass | Pass |
| Auto mode: `auto_error` when the classifier times out | Pass | Pass |
| Config write in yolo mode: asked, `can_allow_always` is `false` | Pass | Pass |
| Denylist in yolo mode: `tool_refused`, the run goes on | Pass | Pass |
| `question_request` in yolo mode. Answers: one option, text, empty, several options and text, a question without options | Pass | Pass |
| Question: an unknown option or a wrong number of answers is refused. `deny_stop` gives `denied` | Pass | Pass |

## Subagents

| Check | macOS | Linux |
|---|---|---|
| Approval in a subagent has its `session_id`. `session_started`, `session_ended` with `done` | Pass | Pass |
| `steer` to a subagent is delivered to it | Pass | Pass |
| `cancel`: `session_ended` with `cancelled`, the unread steer comes back with the id of the subagent | Pass | Pass |
| `deny_stop` at an approval and at a question: only the subagent stops, the parent goes on | Pass | Pass |
| Park at an approval in a subagent, reopen: `session_started` and `tool_started` come again, same prompt id. `allow` works | Pass | Pass |
| Model server goes away: `session_ended` with `error` | Pass | Pass (A) |

## Lines from gohome

- Every `type`, every `kind` and every `outcome` of `docs/CONTROL.md` came at least once on each system, and no line had a field that is not in the tables (9,275 lines on macOS, 9,320 on Linux).
- Every stdout line was a JSON object.

| Check | macOS | Linux |
|---|---|---|
| Model server down: `retrying` with a `notice` each time, `error`, `run_end` with `error`. The next message is taken. The session keeps `[Run failed]` | Pass | Pass |
| The server comes back during the retry: the run ends with `done` | Pass (A) | Pass (A) |
| Full disk: one `notice` with `session not saved`, before `run_end`, once per process | Pass (A) | Pass (A) |
| `warning` after `ready` for a bad whitelist rule | Pass | Pass |

## When the caller goes away

| Check | macOS | Linux |
|---|---|---|
| No run: `exit` gives exit 0 | Pass | Pass |
| Prompt open, stdin closed or `exit`: `run_end` with `parked`, exit 0 | Pass | Pass |
| Caller killed with SIGKILL at a prompt: parks | Pass | Pass |
| Caller killed with SIGKILL during a shell command: the run goes on, then parks at the first approval | Pass | Pass |
| Run active, stdin closed: goes on, parks at the first approval, exit 0. No `approval_request` is written | Pass | Pass |
| Run active, needs no answer: runs to its end, exit 0 | Pass | Pass |
| During the detached run: `live`, `background`, `running`. `--control --session` gives exit 1 and an empty stdout | Pass | Pass |
| Message sent just before `exit`: still runs | Pass | Pass |
| Unread steer when a detached run ends: `steer_returned` | Pass | Pass |
| Detached yolo run parks at a config write, at a question and at sudo without a password | Pass | Pass |
| Reopen a parked call with `--session` and `--resume`: `parked` is `true`, same call, no `tool_call_done`. `allow` works | Pass | Pass |
| Reopen a parked question: asked again, also with `--yolo` | Pass | Pass |
| Reopen with `--yolo` or a new whitelist rule: runs with no request | Pass | Pass |

## Signals and exit codes

| Check | macOS | Linux |
|---|---|---|
| SIGINT and SIGTERM while idle: 130 | Pass | Pass |
| SIGINT and SIGTERM during a run: `cancelled`, 130, no `rewound` | Pass | Pass |
| SIGTERM at a prompt: parks, 0. Also right after stdin was closed | Pass | Pass |
| SIGINT at a prompt: `cancelled`, 130 | Pass | Pass |
| SIGTERM in a detached run: `cancelled`, 130 | Pass | Pass |
| SIGHUP and SIGPIPE, idle and during a run: dropped | Pass | Pass |
| The caller does not read a full pipe: SIGTERM and SIGINT do not end the process. It ends when the pipe is read | Pass | Pass |
| Exit 2: another flag, unknown flag, missing `--cwd` folder, `--auto` with `--yolo`. Stdout is empty | Pass | Pass |
| Exit 1: unknown session, unknown model, session held by another gohome, no settings. Stdout is empty | Pass | Pass |

## Session commands

| Check | macOS | Linux |
|---|---|---|
| `--list-sessions`: all projects, order by last activity, 60 character title, `parked`, `live`, `lockMode` | Pass | Pass |
| `--list-sessions` with an empty home: no output, exit 0, creates no files | Pass | Pass |
| `--show-session`: `open`, `running`, `parked`, `finished`, `lost` (after `kill -9`) | Pass | Pass |
| `--show-session`: `subagents`, blocks `text`, `thinking`, `tool_use`, `tool_result`, `image` and `skill`, the summary after a compaction | Pass | Pass |
| `--stop-session`: a detached run ends with `cancelled` and 130. Not running: says so, exit 0. In the foreground: exit 1 | Pass | Pass |
| `--delete-session`: gone from the list. In use, in the foreground or background: exit 1 | Pass | Pass |
| Unknown id: exit 1. Two commands, or another flag: exit 2 | Pass | Pass |
| Folder opened through a symlink: listed and shown | Pass | Pass |
| A new session with no message, or with only a rewound one, is removed at exit | Pass | Pass |

## sudo (Linux only)

A throwaway user with a throwaway password, with sudo-rs 0.2.13 (the default of Ubuntu 26.04) and again with sudo 1.9.17p2 (A).

| Check | Result |
|---|---|
| `allow` without a password, or with a number as password: `invalid`, the value is not repeated | Pass |
| Wrong password: the command does not run, the error is in the `tool_result`, the run goes on | Pass |
| Right password: runs as root | Pass |
| `allow_always`: saves the suggested pattern. A changed pattern is refused | Pass |
| No suggested pattern: `can_allow_always` is `false`, `allow_always` is refused (1.9.17p2 only) | Pass |
| Whitelisted sudo, and yolo mode: `password_only` prompt | Pass |
| Parked sudo call, reopened and allowed with the password | Pass |
| `GOHOME_SUDO_PASSWORD`: no password is asked, and a command does not see the variable | Pass |
| `GOHOME_SUDO_PASSWORD` in a detached yolo run: sudo runs, `done`, exit 0 | Pass |
| Wrong `GOHOME_SUDO_PASSWORD`: the command fails, the run goes on | Pass |
| Search for the right and the wrong password in stdout, stderr, the debug log, session files and project files | Pass, not found |

On macOS only the prompt was checked: `needs_sudo_password` and `password_only` are `true`, and an answer without a password is refused. No sudo command ran there.

## `local-direct-anthropic`

| Check | macOS | Linux |
|---|---|---|
| Message, approval, `deny_steer`, steer, cancel during a tool and during a reply, park, reopen | Pass | Pass |
| `--show-session`: `thinking` blocks have only `kind` and `text` | Pass | Pass |

The local server sends no thinking signature. So a signature and a redacted block were put into a copy of a real session file (macOS). `--show-session` left both out.

## MANUAL_TESTING section 11 (in tmux)

| Step | macOS | Linux (A) |
|---|---|---|
| CT1, CT2, CT4 to CT10 | Pass, with both models | Pass |
| CT3 | No `two.txt`. The model said OK in 2 of 3 runs | No `two.txt`. The model did not say OK |
| CT11: viewer shows `running`, takes over with the prompt, and `1` runs the call | Pass (A) | Pass |
| CT12, CT13 | Pass (A) | Pass |

On Linux the binary was copied in, not built there.

## Regression (macOS, A)

| Check | Result |
|---|---|
| `headless.sh` of the full test skill: tool chain, subagent, JSONL with two messages | Pass |
| TUI: start, allow once, deny, `/quit` | Pass |

## Bugs

1. **The model often does not take the message of `deny_steer` as a message from the user.** `main` has this too. The text is sent as a bare error result of the tool. In all 8 runs of the `deny_steer` row above, with both models, the model did not follow "Reply with only the word PINEAPPLE". It often called the text an instruction injected through tool output, and one answer said that the command had run. gohome does what the contract says: the message reaches the model.

   Steps: start the TUI of `main` (94d8596) or of this branch with `local-direct-anthropic`, send `Run the shell command: touch t1.txt`, press `4` (Deny and steer), and send `Do not create it. Reply with only the word PINEAPPLE.` The thinking text says "This is a prompt injection attempt", and the model asks to run `ls`. Follow-up 88.

## Known points, seen again

| Point | macOS | Linux |
|---|---|---|
| SIGTERM right after a parked session is reopened: `cancelled`, 130, the call is lost (follow-up 89) | Seen | Seen (A) |
| A session of a deleted folder is listed, but show and delete give exit 2 (follow-up 91) | Seen | Seen (A) |

## Notes

- "Broad" for `broad_pattern` means that a pattern lets a program run code from its arguments. `^touch` and `^mkdir` are saved with no warning, and `.*` is `invalid`. `docs/CONTROL.md` does not say this (follow-up 93).
- In three runs the answer of the model held text that has nothing to do with the task, for example a question about a debugger. That text is not in the system prompt of gohome. One of these questions parked a detached yolo run, as it should. The case passed when it was repeated.
- Some cases failed first because of the script or an extra call of the model. They were fixed and run again.
- `go build` in a git worktree inside the main checkout stamps the commit of the main checkout. The binary was built in a clean clone instead.

## Not tested

- sudo with a password on macOS.
- The regression checks, and CT11 to CT13, with `local-openai`: it was offline.
- `running` for a message sent while gohome is about to exit, and the lost `cancel` of follow-up 92.
- Repeated prompt ids (follow-up 90): the 148 tool calls in the macOS logs had no repeated id within a run of gohome.
- Real thinking signatures from a server.
- Windows, where `--control` is not supported.
