# Architecture Decision Records

Each record states one current decision, why it was made, and what follows from it. Add new decisions at the end with the next number. When a decision changes, edit its record and name the PR in the status. Git keeps the old text. A record that is merged into another keeps its heading and one line that says where the text went.

Status values: Proposed, Accepted (decided, not built yet), Implemented, Superseded.

## ADR-001: Link subagent sessions to their tool entry by tool_use ID

- Date: 2026-12-02
- Status: Implemented (PR #69)

### Context

One assistant message can have several `subagent` calls, and all their entries are on the main timeline before the first subagent starts. Linking by position put subagents under the wrong entry.

### Decision

- The `session_started` event of a subagent carries the parent session ID and the tool_use ID of the call. The TUI links by that ID, live and on `/resume`.
- A resumed subagent (ADR-009) has one ID for each call, and is linked to all of them.
- Live, without a matching ID, the oldest unlinked `subagent` entry is used. The calls of one message run in order.

## ADR-002: Route steer messages by the focused view

Merged into ADR-003.

## ADR-003: A steer goes to the focused session and skips its remaining tool calls

- Date: 2026-12-02
- Status: Implemented (PR #70). Changed in PR #115 (unread messages after a deny and stop)

### Context

A steer is a message sent while a run is at work. One reply can hold several tool calls, for example three `subagent` calls, and they run one after another. The API needs a result for every call before the model can take another turn, so the model cannot be asked about the waiting calls in between.

### Decision

- **Target.** A steer goes to the session in view: the main session or the running subagent. A steer to the main session does not interrupt a running subagent. The view of a finished subagent is read-only.
- **When it is read.** Before each tool call of a reply except the first, and at the end of the reply. A steer corrects the run and does not stop it, so the reply and its first call are completed. To stop them, the user cancels.
- **Remaining calls are not run.** Their result says that the call never ran and can be made again if it is still needed. With a shorter text ("skipped"), a model may drop work the user still wants.
- **Shown as pending until it is read.** The TUI moves the message into the chat on `steer_delivered`, so it never splits a reply that is still streaming.
- **One waiting steer for each session.** More messages to the main session are queued and sent when the run ends. A second one to a subagent is refused.
- **An unread steer goes back to the user:** into the editor in the TUI, as `steer_returned` in control mode. This happens on a cancel, on an error, and on a deny and stop, which ends the run before it reads another message. In the TUI the queued messages come back with it, in the order they were written. Without an unread steer, the queue is sent after a run that was not cancelled.
- Rejected: a separate control to cancel waiting subagents. A steer already stops them, and a cancel ends the whole run.

### Consequences

- No work is lost, because skipped calls never started. The cost is one extra turn when the model makes them again.

## ADR-004: Project settings override only the keys they set

- Date: 2026-12-03
- Status: Implemented (PR #71). Changed in PR #115 (a global denylist that cannot be used)

### Context

The global and project settings were merged field by field in Go code. A project that changed only `baseURL` lost the rest of that model config, and could not set a value to `0`, `""` or `false`. A project denylist could replace the built-in patterns, so a repository could turn off the denylist.

### Decision

- **Settings.** Both files are read as JSON objects and merged. A key in the project file overrides the global value, also when it is `0`, `""` or `false`. For most fields, `0` or `""` then means the built-in default. `null` counts as not set. Objects merge key by key at every level, and lists are replaced.
- **Denylist.** A project file only adds patterns. The global file replaces the built-in patterns. They stay in use when that file is missing or cannot be used, and only `"shell": []` turns them off.
- **Whitelist.** The global and project rules are added together.
- **No trust prompt.** gohome uses the project files of any folder it starts in. A repository can therefore choose the server, name the environment variable that is sent to it as the API key, and allow its own tool calls. The TUI contacts the server at startup. A warning in `docs/CONFIGURATION.md` is enough.

### Consequences

- One merge rule for all keys. New settings fields need no merge code.
- A value of the wrong type is an error that names the file. A check of the merged settings looks up which file set the key and names that file.

## ADR-005: Auto-compaction is on by default, and uses the context window of the active model

- Date: 2026-12-03
- Status: Implemented (PR #71)

### Context

Compaction was off by default, so users saw the context warnings but nothing compacted. A model config without `contextWindow` was treated as 128k, and the window was set once at startup. On a smaller local model, or after `/model` switched to one, compaction came too late or never. A failed compaction was only logged.

### Decision

- `autoCompact` is on unless a settings file turns it off.
- `contextWindow` is required in every model config. gohome does not guess it, and does not start without it.
- The window belongs to the model settings, not to the compaction settings. `/model` also works during a run, so the client, the model and its window are always swapped together. A switch counts from the next request.
- A subagent takes the model settings of its parent when it starts, and keeps them until it ends.
- A failed compaction shows a notice in the view of the session it belongs to, and the run goes on with the full history. A cancel shows no notice.

### Consequences

- A session that fills the window is compacted instead of failing. Each compaction costs one extra LLM request.

## ADR-006: The compaction context window follows the active model

Merged into ADR-005.

## ADR-007: The setup wizard merges into existing files

Merged into ADR-020.

## ADR-008: Headless runs deny by default, with distinct exit codes and a sudo env var

- Date: 2026-12-03
- Status: Implemented (PR #72). Changed in PR #122 (a rejected sudo password is forgotten)
- Policies, messages and exit codes for the user: `docs/HEADLESS.md`

### Context

Scripts and other agents call gohome headless. They expect the work done and a final reply. `--prompt` used to need `--yolo`, so a caller could not run with only the whitelist, and could not see that calls were refused.

### Decision

- **Deny by default.** `--approve` sets the policy for calls that are not whitelisted: `deny` (default), `auto`, `ask` (JSONL only, the caller answers) or `yolo`.
- **Some checks stay in every policy.** The denylist always applies. Writes to `.gohome` or a skill folder need an answer from the caller (`ask`), and are refused in the other policies, also in `yolo`. Sudo without a password works the same way.
- **A refusal does not end the run.** The model gets an error that tells it to try another way, so the caller still gets a reply.
- **Exit code 3 means that the run finished, but calls were refused by policy.** It is not a failure. In `ask`, the caller's own denials do not count, because the caller knows about them.
- **An agent error does not end JSONL mode.** gohome reports it, reads the next message, and exits with 1 at the end.
- **The sudo password comes from `GOHOME_SUDO_PASSWORD`.** gohome removes it from its environment at startup, so child processes do not inherit it. A password that sudo rejects is forgotten: `ask` and `--control` then ask the caller, and the other policies refuse later sudo calls.

### Consequences

- The sudo password is not hidden. A process of the same user can still read it from gohome's process environment. `docs/HEADLESS.md` names safer options.
- `--control` has its own approval answers (ADR-032).

## ADR-009: Three deny options, a subagent stop ends only the child, and subagents can be resumed

- Date: 2026-12-03
- Status: Implemented (PR #72). Changed in PR #98 (later calls after a stop) and PR #116 (the line before a user's message)
- For the user: `docs/APPROVALS.md`, and `docs/USAGE.md`, "Subagents"

### Context

A denial could only end the run or send a message. The user could not refuse one call and let the model go on. A denial or an error inside a subagent lost its work, and a finished subagent could not be continued.

### Decision

- **Three ways to deny:**
  - *Stop:* the run ends. The later calls of the same reply are not run, and the user is not asked about them.
  - *Tell it what to do instead:* the model gets the user's message, after a line that says the user denied the call. Without that line, local models took the message for text injected by the tool.
  - *Let it try another way:* the model is told that this was a user decision, and the run continues.
- **A stop inside a subagent ends only that subagent.** The parent gets a normal result, not an error, with the denied call, the last reply and how to resume the subagent. It is told not to retry the same call.
- **An error keeps the work too.** The parent gets the error with the last reply and how to resume.
- **Any subagent of the current session can be resumed** with `resume_id`. It goes on in its own session file, with its own system prompt and the parent's current model. A subagent still cannot start subagents.
- **One subagent can belong to several calls** (ADR-001). Each of their lines shows its current figures. Figures for each call would need a snapshot per call, for little gain.

### Consequences

- The user can refuse one call without losing the run or a subagent's work.

## ADR-010: Never re-send a prompt the server may still be working on (idle and header timeouts are not retried)

- Date: 2026-12-05
- Status: Implemented (PR #74). Changed in PRs #96, #114, #116 and #117 (timeouts of the server or a proxy) and PR #122 (a web page is found by its text)
- Retries, timeouts and messages for the user: `docs/CONFIGURATION.md`, "Retry settings" and "Timeouts"

### Context

Local model servers often have one slot, or a few, and queue the rest. A large prompt can take minutes before the first token. Some servers are silent during that time, and some send the headers only with the first token. Others, such as oMLX, send the headers at once and then a sign of life every few seconds. When a client gives up, some servers stop at once (oMLX does). Others keep working on the prompt, because they do not notice the closed connection until they write the next token. gohome cannot tell which kind it talks to.

### Decision

- **The rule:** gohome does not re-send a prompt when the server may still be working on the earlier copy. A timeout means "slow", not "failed". Every new retry, timeout, cancel or fallback path must follow this.
- **No timeout is retried.** This covers `headerTimeoutMs`, `idleTimeoutMs`, and a timeout that the server or a proxy reports: 408, 504 and 524, also inside a stream. LiteLLM reports its own timeouts as 408 in a 200 stream. On the Anthropic wire it sends a plain `api_error`, so gohome looks for `litellm.Timeout` in the text.
- **Both timeouts are set per model.** A user with slow hardware raises them, and the error names the setting.
- **Other failures are retried** when they mean that the server is not working on the prompt: no connection, 409, 429, other 5xx, a transient error in the stream, and a stream that ended early. In a stream, this stops at the first event that reaches the caller. All retries of a request share one count. Replies, compaction and the classifier use the same code (`common.Endpoint.Stream`).
- **A server that has done its work is not asked again.** These are errors that say what is wrong:
  - *A 200 reply with text that is not an event stream,* such as a login page. The body decides, not the content type, because some local servers send a real stream with a wrong one. A body that starts with `<` is a web page, also when a later line looks like an event.
  - *OpenAI wire:* `[DONE]` with no `finish_reason`, when a tool call is cut off or there is no text and no tool call. A text reply is accepted, because some servers leave out `finish_reason`.
  - *Anthropic wire:* `message_stop` with a tool call that has no `content_block_stop` and no complete JSON. When the stop reason says that the model was cut off, the call is passed on, and the agent refuses it as invalid input.
- **The text of an error response is read for at most 10 seconds.** The status has arrived, so the server is done, and the status decides about a retry. The limit does not follow `idleTimeoutMs`, which can be hours.

### Consequences

- A slow server does not get the same prompt twice from gohome, also with `maxRetries: -1`. A proxy can still re-send it by itself (`docs/TROUBLESHOOTING.md`).
- A real network stall also fails at once. The user can send the message again.
- Users with slow hardware must raise the timeouts, in gohome and in the proxy.

## ADR-011: The shell folder carries over between calls, inside the project by default

- Date: 2026-12-06
- Status: Implemented (commit `5a2f772`, PR #75)
- Goal: `docs/GOAL.md` goal 4 (local LLMs)

### Context

- Each shell call is a new `/bin/sh` or PowerShell process. Before this change, every call started in the launch folder and a `cd` ended with the call.
- Telling the model its working directory (system prompt and tool descriptions) was not enough. A local model still started almost every command with `cd <the folder it was already in> && ...`. Such commands never match the whitelist (`&&`), so each one caused an approval prompt or a classifier call.
- A long-running shell process was rejected earlier: the guard could not tell the folder, and timeouts, kill and Windows get harder.

### Decision

- Each call is still a new process. gohome reads the folder the shell ended in (an `EXIT` trap on Unix, a `finally` block on Windows) and starts the next call there. Only the folder carries over, not environment variables.
- By default the folder only carries over inside the project (the launch folder and its subfolders). A call that ends outside resets the next call to the project folder. The setting `shellAllowCdOutsideProject` lifts this limit.
- A change or reset adds a notice line to the tool result. The system prompt does not change during a session, so prompt caching is not affected.
- `read`, `write`, `edit`, read-before-edit tracking, and the guard's config folder check resolve relative paths against the current shell folder through one function (`tools.ResolvePath`).
- The approval prompt (TUI and headless `ask`) and the auto mode classifier get the current folder.
- The shell `cwd` input field stays removed. A call that sends it gets an error.

### Consequences

- gohome always knows the folder a call runs in, so the guard, the user and the classifier can see it.
- A model that writes `cd X && cmd` gets what it expects, and later calls need no `cd`.
- A command that replaces the shell (`exec`) or sets its own `EXIT` trap leaves the folder unchanged. A timeout or kill also leaves it unchanged.
- A new subagent starts in the project folder. A resumed session or subagent starts in the folder its last tool call ended in, so that the folder matches the history and a parked call runs where it was asked. If that folder is outside the project and `shellAllowCdOutsideProject` is off, the run starts in the project folder and a notice says so.
- `cd X && cmd` still does not match whitelist rules, by decision (2026-12-27). A match would need a shell parser in the guard, and models rarely add a `cd` now (ADR-012).

## ADR-012: The system prompt names the working directory, with a note not to cd to it

- Date: 2026-12-06
- Status: Implemented (PR #75). Changed in PR #82 (the block is a section of the system prompt)

### Context

The model was not told its folder, platform or shell, so it guessed, and often ran `cd` first. The path alone made this worse: in live tests, two local models copied it into `cd <path> && ...` on most shell calls (5 of 5 and 4 of 4 in one test). Such a command matches no whitelist rule (ADR-011). The description of the shell tool made no difference. With a note after the path, no call started with `cd`.

### Decision

- The system prompt has a block with `Working directory: <launch folder> (shell commands already run here; do not cd to it)`, the platform and the shell (`agent.EnvBlock`).
- The block is the `environment` section (ADR-019). It is on by default, also when other sections are custom, and `systemPrompt.environment: false` removes it. Subagents get the same block.
- The block is built before the first run and holds only values that stay the same for the whole session, so prompt caching keeps working. It names the launch folder, not the current shell folder.

### Consequences

- After a `cd`, the prompt still names the launch folder. The model learns the new folder from the notice in the shell result (ADR-011).
- The wording depends on the model. Repeat the live test when it changes.

## ADR-013: Compaction is checked before each request, from the last reported usage plus new bytes

- Date: 2026-12-06
- Status: Implemented (PR #76). Changed in PR #92 (images), PR #114 (missing counts, refused summaries, the wait) and PR #122 (2.5 bytes per token for results, the 25% limit, the latest message is kept)
- For the user: `docs/CONFIGURATION.md`, "Auto-compaction"

### Context

Compaction was checked only after a turn, from the usage of that turn. Tool results are added later, so one large result could push the next request past the context window with no check. Local servers often fail or cut the prompt then. The user also had no way to compact on demand.

### Decision

- **One check, before each request.** A run does not compact at its end, so a session that the user leaves is not compacted for nothing.
- **The size is an estimate:** the tokens that the server reported for the last request and its reply, plus an estimate of what was added since. After a compaction or a resume, or when the server never sent counts, the system prompt and the whole history are estimated. Text of tool results counts as 2.5 bytes per token, other text as 4. An image counts as `width * height / 750` tokens (ADR-022).
- **Zeros mean "not known", not "empty".** The Anthropic wire has zeros when the server sent no usage. Such a reply does not replace an earlier real count, which is a better base than an estimate of everything.
- **All tool results of one reply together may use 25% of the context window** (estimated as above, images included). They are taken in order, and each gets what is left. A result that does not fit is cut before it is recorded, and a note in it says how much is shown and what to do. The reason for 25%: compaction keeps the last 4 messages, which hold at most two groups of results, so two full groups and a summary still fit.
  - Each result may have 1,000 bytes even when nothing is left, so that short results and errors are never lost.
  - `shell` and `subagent` keep the start and the end, because the end holds the error of a command, or the ID of the subagent. Other tools keep the start: a `read` can go on from the last line number shown.
  - A cut skill says that it is incomplete and that the model must read the rest of `SKILL.md` first. Skills are not left out of the limit, because one of 100 KiB would not fit in a small window.
  - Text that the user wrote (answers to a `question`, the message of a deny) is not cut.
- **A bad summary is refused,** and the full history stays: when it is blank, cut off, or not shorter than the messages it replaces. A stop reason that gohome does not know is accepted with a notice. Otherwise a server with its own word for a normal end could never compact.
- **The summary says what it is, and the latest message of the user stays word for word.** The summary goes into the history as a user message, with a line that says it is not a new request. When a long run has only one request, that request would be summarized away. A small model then guessed what the user wanted and made up work. So the request is added after the summary, up to 16,000 bytes, unless a newer one is still in the history. The summary request also says that newer messages exist, because the model wrote "nothing has been done yet".
- **After a refused summary or a failed request, automatic compaction waits** until there are as many new messages as it had kept, because each try costs a full summary request. There is no wait after a cancel, or after an error that can be retried (ADR-010). A switch to another model ends the wait, because that model may do better.
- **`/compact` ignores the threshold and the wait.** The TUI and control mode have it, and only when no run is active. It has its own input field (`agent.UserInput.Compact`), so no message text can start a compaction.
- **Not done, by decision:** an estimate for the token bar and the context warnings. When a server sends no usage, the bar does not move and the warnings do not show, but compaction still works from the estimate. Also not done: a compaction after the server refused a request as too long.

### Consequences

- A large tool result is caught before it is sent, and what a compaction keeps fits in the window by the estimate. A request can still be too large when the text has far fewer bytes per token than estimated, when a very small window meets many calls in one reply (the 1,000 bytes each) or re-attached skills, or when a compaction failed or was refused.
- 2.5 is the average of large results in saved sessions; the lowest was 1.56, and random numbers have about 1. With real counts the estimate only covers what was added since.
- With a window under about 164,000 tokens, one full `read` (100 KiB) is cut.

## ADR-014: gohome runs in one process, with no daemon

- Date: 2026-07-10 (recorded 2026-12-06)
- Status: Implemented (v0.4.0, PR #29). Extended by ADR-031 (background runs) and ADR-032 (control mode)

### Context

- v0.3.0 (PR #20) added a daemon: the agent ran in a background process, and the TUI talked to it with JSON-RPC over a Unix socket (about 3,100 lines).
- After the release, 8 or more critical bugs came from this split: races, channel stalls, goroutine leaks and Ctrl+C hangs.
- Unix sockets broke Windows.
- A personal CLI does not need several clients at once.

### Decision

- One process holds the frontend (TUI, headless or control mode) and one agent goroutine. They talk through `agent.Frontend`, with no socket. The guard gets its frontend once at startup, so it needs no mutex.
- A run can go on after its terminal is gone, and another gohome can watch it and take it over (ADR-031). Another program can drive a session over stdin and stdout (ADR-032). In both cases one process runs the session and is the only one that writes it.
- Do not add a daemon or a client/server split again without an ADR that answers the problems above.

### Consequences

- The design works on every platform. Background runs and `--control` are not built for Windows yet.

## ADR-015: Sudo authenticates first on fd 3, then runs the command unchanged

- Date: 2026-10-03 (recorded 2026-12-06)
- Status: Implemented (PR #45 and #47)
- For the user: `docs/APPROVALS.md`, "Sudo commands", with the limits

### Context

- Earlier, the shell tool piped the password into stdin and rewrote `sudo` to `sudo -S`. This failed when the model passed `-n` (`sudo -S -n` never reads a password), when data was piped into sudo (sudo read the pipe), and when `sudo` was on a later line.
- With the password field inside the approval menu, typed digits and letters triggered menu shortcuts.

### Decision

- On Unix, when a sudo password is given, the shell tool runs `sudo -S -v -p '' <&3` with the password on fd 3 (`cmd.ExtraFiles`), closes fd 3 (`exec 3<&-`), then runs the command exactly as written, followed by `exit $?`. The `exit $?` stops the shell from exec-ing the last command, which would change sudo's parent process and miss the cached credentials.
- Rejected: patching the `sudo -S` rewrite (pipes into sudo and nested sudo stay broken), and an askpass wrapper (`-n` still blocks it, and the password would sit in a temp file or env var the command could read).
- The password is asked for in a second step after the approval menu, where all keys go to the password field. Esc returns to the menu. A call that needs no approval (whitelist, yolo, auto) has only this step, and there Esc denies the call.
- Caching the password is off by default (`cacheSudoPassword`). When on, it is kept in memory only, never written to disk, and a line in the tool call says that the cached password is used.

### Consequences

- `sudo -n`, pipes into sudo and stdin all work as the model wrote them.
- The command cannot read the password from fd 3, because it is closed before the command runs. A password from `GOHOME_SUDO_PASSWORD` can still be read from gohome's process environment (ADR-008).
- On Windows no password is asked for or passed.

## ADR-016: The tool is named `shell`, and uses PowerShell on Windows

- Date: 2026-07-11 (recorded 2026-12-06)
- Status: Implemented (PR #34)

### Context

- The tool was named `bash`. On Windows the name made models write Unix commands.
- On Windows it ran `cmd /c`. Models saw that `cmd` cannot script well and wrapped commands in `powershell -Command "..."`, which added a fragile extra layer and wasted tokens.

### Decision

- The tool is named `shell`. Unix runs `/bin/sh -c`. Windows runs `powershell.exe -NoProfile -NonInteractive -Command`.
- The old name has no compatibility: not in the whitelist, and not in the settings.

### Consequences

- Antivirus tools may flag a binary that starts `powershell.exe` (`docs/TROUBLESHOOTING.md`). Going back to `cmd.exe` would bring back the problem above.

## ADR-017: Session swaps wait for the run to end, and the swap function gets the old session as arguments

Merged into ADR-024.

## ADR-018: Mouse capture is always on, Enter opens a subagent, Left goes back, and Esc never leaves a session view

- Date: 2026-12-06
- Status: Implemented (PR #80). Changed in PR #110 (Left and Right at a prompt, ADR-035)
- For the user: `docs/USAGE.md`, all keys, "Spinner" and "Mouse and text selection"

### Context

- Mouse capture used to turn off after an idle time so that users could select text. The wheel then stopped scrolling until the next click, and the switch was hard to predict.
- Moving between sessions was only possible by cycling through them. Enter on a subagent entry expanded it.
- The spinner showed only the current step, with no time. Token counts left out cache tokens.

### Decision

- **Mouse capture is always on,** with no idle timeout. Selecting text needs a modifier key that depends on the terminal. `/mouse` turns capture off and on.
- **Enter on a subagent line opens its view, and Left goes back.** Left does this only when the editor is empty or hidden, so it still moves the cursor in text. Each view keeps its own cursor and scroll position.
- **Ctrl+Shift+Left and Ctrl+Shift+Right cycle through the sessions too,** because macOS keeps Ctrl+Left and Ctrl+Right for switching Spaces.
- **Esc never leaves a session view.** It closes what is open (a prompt, an overlay, the file search), takes back unsent messages (ADR-003), or cancels a run when pressed twice.
- **No live token estimates.** The spinner shows the step and the elapsed time. Token counts come from the server and include cache read and write tokens.

### Consequences

- The wheel always works, but selecting text needs a modifier key. The hint for iTerm2, Windows Terminal and VS Code still needs a manual check (`docs/TODO`).

## ADR-019: The system prompt is built from named sections

- Date: 2026-12-06
- Status: Implemented (PR #82). Changed in PR #100 (the `skills` section)
- For the user: `docs/CONFIGURATION.md`, "System prompt"

### Context

`systemPrompt` was one string that replaced the whole built-in prompt. To add one rule, a user had to copy the built-in text and keep it up to date. Nobody could see the prompt that the model got. A `system_prompt` that the model gave to a subagent also replaced everything, so the subagent lost the notes on its tools.

### Decision

- **Sections in a fixed order:** identity, tools, style, environment (ADR-012), skills (ADR-026), append. An empty section is left out.
- **`systemPrompt` is an object with a field for each section,** except `skills`, which has its own settings. A field that is left out keeps its default, and `""` removes the section. `append` adds text and changes no default.
- **The old plain string is a config error.** There is no migration.
- **A subagent `system_prompt` replaces only the identity.** The subagent keeps the other sections. A resumed subagent keeps its saved identity.
- **The user can see the prompt,** with the state of each section, through `/systemprompt` and `--show-system-prompt`. `/systemprompt` shows the prompt built at startup, because that is the one the agent uses.

### Consequences

- A user can add instructions and still get later changes to the built-in text.

## ADR-020: The setup wizard merges into the settings file, and repairs a broken one

- Date: 2026-12-06
- Status: Implemented (PR #71, PR #82). Changed in PR #122 (required model fields)
- Steps and messages for the user: `docs/CONFIGURATION.md`, "Setup wizard"

### Context

- The wizard used to write a new settings file. This wiped every other model and setting, and the denylist step dropped the user's own patterns.
- Settings change shape between versions. A file that failed to load made gohome exit, and the user had to fix the JSON by hand.

### Decision

- **Merge, not replace.** The wizard sets the keys it asks about and keeps every other key, also keys it does not know. Two exceptions: it removes model fields that the chosen wire does not use, and all of `webSearch` when web search is off. The denylist step only adds missing built-in patterns.
- **Broken means that it stops the start.** There is no version number in the file. A file that loads is used as it is, and unknown keys are ignored. `wire`, `baseURL` and `modelName` are required only in the model configs that are used (the default model or `--model`, and `autoMode.model`), so an unfinished second config does not stop the start.
- **The global file is repaired only when it is at fault.** The merged settings must fail, the global file must fail on its own, and the project file must be fine on its own. So a global file that is complete only with the project file never starts a repair. A wrong `--model` is not a broken file, also when it names an unfinished config: the wizard sets the default model, so it would not repair that one.
- **A project file is never changed.** When it is at fault, an interactive start skips it for that run, so an old project file cannot lock the user out.
- **A repair keeps what still works.** gohome makes a backup and writes the wizard's values. Then it adds the other old settings one at a time, and keeps each one only if the file still loads. Leaving without a save exits with the original error.
- **The wizard never saves a file that would not load** together with the project file of the current folder.
- **Headless runs exit with the error,** because nobody can answer the wizard.

### Consequences

- A new settings shape needs one wizard run and no migration code.
- Key order in the saved file can change, because the file is written from a parsed object.

## ADR-021: web_fetch is whitelisted by host, and only the requested URL is checked

- Date: 2026-12-06
- Status: Implemented (PR #84). Changed in PR #115 (ASCII form of hosts, "every URL" as its own answer) and PR #122 (the ASCII host in the prompt)
- For the user: `docs/APPROVALS.md`, "Whitelist file format"

### Context

The whitelist knew `web_fetch` only by its tool name. **Allow always** on one URL allowed every URL, so the choice was a prompt for each fetch or no check at all.

### Decision

- **`webFetchHosts` lists the allowed hosts.** A rule is an exact host, or `*.` and a domain of at least two labels, which matches only subdomains. A rule with a scheme, path, port or userinfo is refused. `web_fetch` in `tools` still allows every URL.
- **The host is read in the same way as the tool reads it** (`url.Parse` and `Hostname()`), so `https://allowed.com@evil.com/` is checked as `evil.com`. The port is ignored.
- **The suggestion, the saved rule and the host of a call go through one function** (`NormalizeHost`). It gives the ASCII form, with the same conversion as `net/http`, so a lookalike host is visible in the rule, and below the URL in the prompt, as `xn--...`.
- **Allow always suggests the host of the URL.** Every URL is a separate field of the answer (`ApprovalDecision.EveryURL`). An answer with no host and without that field saves nothing, so a host that cannot be converted never becomes a rule for every URL.
- **A call that the auto classifier flagged still gets the suggestion,** unlike other tools. Without it, the only rule on offer would be the wider one.
- Rejected: regex rules, as for `shell`. A list of hosts is easier to read and harder to get wrong.
- Rejected: refusing a redirect to a host outside the rules. The decision of the guard would have to be passed into the tool.

### Consequences

- An allowed host with an open redirect can send a fetch to any public host without a prompt. The tool blocks private and local addresses on every hop.

## ADR-022: Images are processed once, saved as copies, and sessions store only paths

- Date: 2026-12-10
- Status: Implemented (PR #92). Changed in PR #109 (when images are turned off)
- Goal: `docs/GOAL.md` item 9 (image input for models with vision)
- Limits, entry points and notices for the user: `docs/USAGE.md`, "Images". Code: `internal/image`, `internal/vision`.

### Context

- gohome could not send an image. Vision models need one in the TUI, from the `read` tool and from scripts.
- The user runs local models that can be slow and gohome must stay light (goals 4 and 5). Image bytes in session files or in memory for the whole session would break that.

### Decision

- **One processing step.** Every image is checked from its header before it is decoded, turned upright, made smaller when it is too large, and encoded as PNG or JPEG. All entry points use this step.
- **Copies, not bytes.** The result is saved in `<session name>-images/` next to the session file, named by a hash of its bytes. The session file and the history hold only the path, media type and size. The bytes are read from the copy when a request is built.
- **A path in the message text attaches the image,** and the text stays as typed. The clipboard key builds on this (ADR-023). A quote starts a quoted path only at the start of a word and when it is closed later, so apostrophes do not hide a path.
- **Images from tools on the OpenAI wire.** Tool messages there cannot hold images, so one user message with the images follows them. It exists only in the request, not in the session. It is merged with a user message that comes next, because some servers reject two in a row.
- **The endpoint is asked about vision, and the answer is only a warning.** The TUI does this in the background at startup and after a model switch. Images are always sent, because many servers report nothing.
- **Rejected images (extends ADR-010).** When the server refuses a request with images with a 4xx error that is not retried, other than 401, 403, 404 and 408, the request is sent once more with text in place of the images. If the server accepts it, images stay off for that model in that session, in memory only. Without this, one rejected image in the history would fail every later request. Timeouts, 5xx and connection errors never trigger it, because the server may still be working on the prompt.
- **An image that the model reads twice is sent twice.** The model asked for the file, and after a compaction it needs the image again.
- **Compaction (extends ADR-013).** An image counts as `width * height / 750` tokens. The summary request holds a text placeholder with the file name and size in place of each image.
- **Subagents.** The task stays text. A parent passes an image by its path, and the child reads it with `read`.
- Rejected: a vision setting per model (the endpoint is asked instead); storing base64 in the session; showing images in the terminal.

### Consequences

- Session files stay small. Resume works while the copies exist; a missing copy gives a warning and is sent as text.
- The "not detected" notice can be wrong for servers that report nothing.
- Image support added about 600 KB and the dependency `golang.org/x/image`. The binary size guard went from 20 MB to 22 MB.

## ADR-023: Clipboard paste inserts a path

- Date: 2026-12-10
- Status: Implemented (PR #93)
- For the user: `docs/USAGE.md`, "Images". Code: `internal/clipboard`

### Context

Terminals paste only text, so after a screenshot the paste key did nothing in gohome. ADR-022 attaches an image when a message holds the path of an image file, so the paste key only has to produce such a path.

### Decision

- **A path, not a tag.** The editor gets the path as text, and nothing changes in how images are sent. Showing `[image N]` in its place is only an idea for now.
- **Copied files first, then image data.** A file copied in Finder or Explorer then pastes its path and not its icon.
- **`Ctrl+V` and `Alt+V` on every system,** because Windows Terminal uses `Ctrl+V` itself. An empty paste from the terminal starts the same read, because some terminals send one when the clipboard holds no text.
- **The read never blocks the TUI.** It runs in a `tea.Cmd` with a limit of 5 seconds, and another press is ignored until it returns.
- **No `powershell.exe` on Windows.** A program that starts it is an antivirus red flag (seen with Windows Defender in July 2026), and it starts slowly. gohome calls the Win32 clipboard API from Go. macOS uses `osascript`, and Linux uses `wl-paste` or `xclip`. There is no cgo.
- **Repeated colour masks.** When Windows builds `CF_DIBV5` from a bitfields `CF_DIB`, it can repeat the three colour masks after the header. The decoder skips them.
- **Images are saved in `~/.gohome/clipboard/`,** named by a hash, so the same image uses one file. Files older than 24 hours are deleted when the TUI starts. The 24 hours protect an unsent draft in another gohome window.
- Rejected: resizing when the image is pasted, because sending it does that. Paste over SSH, because gohome would read the clipboard of the remote machine.

### Consequences

- On Windows, `GetClipboardData` can block while another app renders the data, and the limit cannot stop it. Paste then does nothing until it returns.
- It is not known yet whether iTerm2 and Windows Terminal send an empty paste (`docs/MANUAL_TESTING.md`). If they do not, the keys are the only way.

## ADR-024: A session swap is values, not a function, and its file I/O runs outside the state lock

- Date: 2026-12-11
- Status: Implemented (PR #96). Includes ADR-017. Changed in PR #101 (idle before `RunDone`), PR #106 (the session lock), PR #118 (no queue for swaps), PR #121 (no limit on the queue of the session writer) and PR #122 (one step starts a run)

### Context

`/new` and `/resume` replace the session and its writer in `SessionState`, while other goroutines read them. The first versions passed `Swap` a function and ran it under the state lock `mu`. That caused two problems:

- The function called a `SessionState` method that takes `mu`, and the TUI froze.
- The function opened and closed session files, so every reader of the client or the model settings waited for that file I/O.

A run uses one session from start to end, so a swap must not happen in the middle of it. An earlier version put such a swap in a queue and applied it after the run. Nothing reached that queue, because the TUI refuses both commands during a run.

### Decision

- **Values, not a function.** `Swap` takes a `SwapTarget`: the session, the path of its file, whether it is new, and its session lock. No code of the caller runs under a lock of `SessionState`.
- **No swap during a run.** The TUI refuses `/new` and `/resume` while a run is active or stopping. `Swap` also returns `ErrRunActive` then, and the TUI shows it. `Run` and `CompactNow` mark the agent idle before they send `RunDone`, so a swap that the TUI allows is not refused.
- **File I/O outside `mu`.** `Swap` opens the new file, replaces the session, writer and lock under `mu`, and then ends and closes the old file.
- **Two locks.** `swapMu` is held for a whole swap and by `MarkBusy`, so a swap and the start of a run cannot overlap. `MarkBusy` also returns the session and its writer, and the input loop calls it before it adds the message, so both belong to the run. The order is `swapMu`, then `mu`. Readers take only `mu`.
- **The queue of the session writer has no limit.** Some events are queued under `mu`, which keeps them in order. This never waits for the disk. With a limit, a disk that stalls would block every reader of the state. It would also freeze the screen, because `/model` runs on the TUI goroutine.
- **`Swap` owns the session lock it is given (ADR-031).** After a swap, `SessionState` holds it, and the old lock is released after the old file is closed. When the swap is refused or the file does not open, `Swap` releases the new lock, and the old session stays in use.

### Consequences

- Readers of the state never wait for file I/O.
- While the disk does not answer, the queue grows in memory, and a crash loses what is in it. A new message waits until the queue is written, so the queue holds about one run at most.
- `/new`, `/resume` and quitting wait until the old file is written and closed.

## ADR-025: gohome targets models with a context window of at least 128k tokens

- Date: 2026-12-19
- Status: Implemented (PR #100)

### Context

The system prompt, tool definitions, file reads, shell output and subagent results share one window. With less than 128k tokens, a session compacts so often that the agent loses details it needs to finish a task. Features sized for small windows are weaker for every user.

### Decision

- gohome is designed and tested for models with a `contextWindow` of 128k tokens or more. New features, defaults and size limits (compaction, skills, tool output) are sized for that.
- A smaller `contextWindow` is not refused. It may work, but it is not a target. The settings editor shows a warning.

### Consequences

- A limit can be a fixed size, such as the budget of the skills list.
- Users with smaller models may see frequent compaction, or features that do not fit.

## ADR-026: Skills are read from `.agents/skills` and loaded with a `skill` tool or `/<skill-name>`

- Date: 2026-12-19
- Status: Implemented (PR #100). Changed in PR #122 (skipped links, a skill that is already loaded)
- Design: `docs/reviews/2026-12-19-skill-loading-design.md`. File format, limits and settings: `docs/USAGE.md`, "Skills".
- Adds a `skills` section to the system prompt order of ADR-019, and an exception to the headless deny-by-default of ADR-008 for the `skill` tool.

### Context

- gohome had no way to give the model reusable instructions for a kind of task.
- Other coding agents read Agent Skills: a folder with a `SKILL.md` file holding a name, a description and instructions. Four of five common harnesses read `.agents/skills`, use the frontmatter `name`, list name and description up front, and load the body with a tool.

### Decision

- **One place, read once.** gohome reads `.agents/skills` in the project and in the home folder at startup, one level deep, following symlinks. It does not read other harnesses' folders or search parent folders. A project skill wins a name clash with a user skill.
- **A skill that cannot be used is skipped with a warning,** also when its folder or its `SKILL.md` is a broken symlink, or `SKILL.md` is not a regular file. A folder without a `SKILL.md` is not a skill and gives no warning.
- **The prompt lists, the tool loads.** The system prompt gets a `skills` section with names and descriptions, up to 8,000 characters. A `skill` tool returns the body, and reads the file again on each call. When exactly that text is already in the live history, or in an earlier result of the same reply, it answers only that the skill is loaded, because small models load a skill again after `/<skill-name>`. It is registered only when an enabled skill exists. Subagents get the list and the tool.
- **The user can load a skill too.** A message whose first word is `/<skill-name>` gets the skill text as a marked block before the typed text, also in steers and headless prompts. Built-in commands win.
- **The guard allows the `skill` tool in every mode,** because it can only return the text of a skill found at startup. In return, `write` and `edit` calls into the skill folders, and into the target of a symlinked skill (also one that was skipped), always prompt, like `.gohome`. `allowed-tools` in the frontmatter is ignored: a skill cannot approve tools.
- **Compaction can bring skills back.** With `skills.reattachOnCompact` (off by default), compaction adds the latest copy of each skill it summarized away to the summary message, most recent first, up to 5,000 tokens per skill and 25,000 in total.

### Consequences

- A skill written for another harness that uses `.agents/skills` works in gohome without changes. Skills in `.claude/skills` need a symlink.
- Every request carries the skills list, about 50 to 100 tokens per skill.
- Adding a skill or changing its name or description needs a restart. An edited body applies at once.
- With re-attach off, a skill summarized away is gone until the model loads it again.
- The binary grows by about 341 KB for the YAML library.

## ADR-027: A cancelled run is recorded in the history

- Date: 2026-12-19
- Status: Implemented (PR #101). Changed in PRs #114 and #115 (empty replies) and PR #116 (a reply that fails partway)
- ADR-029 removes the request instead, when nothing has happened yet

### Context

A cancel left the user's request without a reply in the history. The next message was joined to it, because the roles must alternate, and the model often answered the cancelled request again.

### Decision

- **A cancelled run ends with an assistant message:** the text streamed so far, then `[Cancelled by the user]`. Partial thinking and partial tool calls are dropped. This holds at every point of a run: during the reply, the tool calls, a compaction, or while images are attached. A cancel after the reply ended adds nothing.
- **Subagents do the same** in their own history.
- **A reply that fails partway is not kept.** The history gets only `[Run failed]` with the error, also when text was already on the screen. Only a cancel keeps the partial text.
- `/compact` is not a reply and is not marked.

### Empty replies

A reply is empty when it has no tool call and no text other than white space.

- **The run ends as usual, with a notice,** unless the stop reason already has one, such as the output token limit.
- **A parent whose subagent ends this way gets `(no text reply)`,** never an older text of the subagent.
- **A reply with no content at all is saved as `[Empty reply]`,** for the same reason as a cancel: the next message must not be joined to the unanswered one. Any content that did arrive is saved as it is.
- **The wire adapters never send a blank text block,** because a server can then refuse every later request. A message with nothing left is sent as `[Empty reply]` or `[Empty message]`, so that the roles still alternate. The history and the session file keep what arrived. A tool result keeps its text, also when it is empty.

### Consequences

- The model answers only the new message, and can still go on with the cancelled task when the user asks for it.

## ADR-028: `/config` edits settings in the TUI and applies them live where safe

- Date: 2026-12-21
- Status: Implemented (PR #103). Changed in PR #114 (checks when settings are loaded, files changed on disk, the classifier client)
- For the user: `docs/CONFIGURATION.md`, "Settings editor", with the settings that need a restart

### Context

A settings change needed a restart. Editing meant the raw file, or the wizard, which knows only the global file and one model at a time. Nothing showed which file set a value.

### Decision

- **One table of fields** in `internal/config` (`SettingsFields`, `ModelFields`) says for each setting its path, kind, default, check, and whether it applies live. The editor and the loading of the files use the same checks, so a file edited by hand follows the same rules. A test fails when a setting has no row.
- **`defaultModel` and `autoMode.model` have their own checks,** because `--model` or the other file can supply the model.
- **The editor works on one file at a time, as a raw JSON object.** A setting that is not set is absent from the file, and unknown keys are kept.
- **Both files are checked before any write,** together and the global file also alone, because it is used in every folder. If a check fails, nothing is written.
- **No merge with a file that changed on disk.** The save is refused until the user reads the files again, which drops the edits. A merge takes much code for a rare moment, and a wrong one can put an API key next to the URL of another server.
- **Live where safe.** Model configs, retry, the theme and the display limits apply at once. What is built at startup needs a restart: tools, compaction, auto mode, skills and the system prompt, whose change would also lose the prompt cache. The notice compares with the settings from startup, so a change that needs a restart never looks applied.
- **The session keeps a client that works.** The active client is built again when its model config or the retry settings change. If that fails, or the model was deleted, the old client stays and a notice says so. A new `defaultModel` does not switch the session.
- **The classifier does not go on with outdated settings.** If the client for its changed model config cannot be built, auto mode has no classifier and its calls go to the prompt.
- **Names and values from a file show control characters as codes,** because a project file comes with a cloned repository. Accepting such a value without an edit does not change it.

### Consequences

- Each new setting needs one row in the table.
- Files are not watched. The editor reads them when it opens, after `$EDITOR`, and when a save finds a change. A change in the very short time between that check and the write is lost.
- Key order in a saved file can change.
- The setup wizard stays for the first start and for repair (ADR-020). `/config` offers it only when the global file can be read, because a repair needs a backup and belongs to the start.

## ADR-029: A cancel before any tool runs removes the request

- Date: 2026-12-22
- Status: Implemented (PR #104). Changed in PR #108 (control mode), PR #114 (a model switch during the run), PR #115 (a cancel belongs to one input), PR #121 (an error when the file is not cut) and PR #122 (a late cancel changes nothing)
- Exception to ADR-027

### Context

With ADR-027 a cancelled request stays in the history, also when nothing has happened yet. A user who cancels to fix a typo then has the wrong message in the history, and must type it again.

### Decision

- **The run is removed when all of these hold.** Otherwise ADR-027 applies.
  - The user cancelled it, in the TUI or with a `cancel` line in control mode. A cancel by a signal does not count, and `--prompt` has no such cancel.
  - No tool ran. A call that was skipped, denied or still waiting for approval did not run. A `question` call did.
  - No compaction changed the history.
  - No steer reached the model. A message typed in an approval prompt counts as one.
- **The agent decides, not the frontend.** Only the agent knows for sure whether a tool started.
- **The history and the session file are cut back** to where they were before the message. There is no session event for it, so loading a session needs no extra rule. A model switch made during the run stays: its line is written again after the cut.
- **The agent sends `rewound` with the text of the message.** The TUI removes the message and all that follows from the chat, and puts the text back into the editor.
- **A cancel belongs to one input, not to the run that happens to be active.** The TUI and control mode both set a cancel flag on the input they sent last, and cancel the run if it has started. An input that is cancelled before the input loop takes it never sends a request. A cancel just after the end of a run does not reach the next message. A cancel that comes when the run is already finished or denied changes nothing, so the message is never removed from a run that ended in another way.
- **The TUI is idle, running or stopping, and sends one input at a time.** A message sent while a cancelled run is still stopping waits in the queue.
- **Subagents are not affected.** Their parent already ran the `subagent` tool.

### Consequences

- The partial reply is lost with the message. Copies of its images stay next to the session file.
- Ctrl+C twice quits. The first press can already have removed the message, and the editor text is not saved.
- If another process changed the session file in spite of the session lock (ADR-031), the file is not cut, because that could remove its lines. The `session not saved` notice then says that the message comes back on resume.

## ADR-030: The model asks questions with a `question` tool, on a path beside approvals

- Date: 2026-12-22
- Status: Implemented (PR #107). Changed in PR #108 (control mode)
- For the user: `docs/APPROVALS.md`, "Questions from the model". Design: `docs/superpowers/specs/2026-12-22-question-tool-design.md`

### Context

The model could only ask by ending its turn. With a slow local model, a wrong guess or an extra round trip costs a lot of time.

### Decision

- **One call holds up to 4 questions,** to save round trips. Each has up to 6 options, or takes only text.
- **The tool calls `tools.Asker` and blocks.** It does not use `guard.ApprovalRequest`, so the approval types stay about safety.
- **The guard allows the tool in every mode.** Yolo skips approvals, not questions.
- **The tool exists only when there is somebody to ask:** in the TUI, in control mode, and in `--prompt -` with `--approve=ask`. In other headless runs the model never sees it. A run in the background follows its policy (ADR-031).
- **Dismissing the questions ends the run like Deny and stop** (ADR-009). In a subagent, only the subagent ends.
- **A question without an answer is sent as such,** and the model is told to use its own judgement.
- **Approvals and questions share one queue in the TUI,** and show in any view.

### Consequences

- There are two kinds of prompt to keep in step (queue, Ctrl+C, paste, cancel).
- Answers are saved in the session file. The tool description tells the model not to ask for secrets, but nothing enforces it.

## ADR-031: Background runs park at approvals, and a viewer takes over

- Date: 2026-12-23
- Status: Implemented (PR #106). Changed in PR #109 (Ctrl+C at a parked call, the host in the lock), PR #120 (the approval of a parked call is on disk before the call runs) and PR #122 (questions save no approval)
- For the user: `docs/BACKGROUND.md`. Design: `docs/superpowers/specs/2026-12-23-background-runs-design.md`
- Control mode has its own rules for a run without a caller (ADR-032)

### Context

gohome often runs over SSH without tmux. A lost connection sent SIGHUP, which killed gohome in the middle of a run. The user also wants to leave on purpose, and to watch the run or step back into the session from another terminal on the same host. A run must never use an approval that the user did not give.

### Decision

**One process and one writer for each session**

- **A process that writes a session file holds its lock,** `<id>.lock` next to the file. It is a lock of the operating system, so it frees itself when the process dies. The text in the file (pid, host, mode, policy) is only for display and for the stop key. `SessionState` holds the lock, and a swap hands it over (ADR-024).
- **Without file locks, gohome exits** with an error that names the folder. Running without a lock was rejected, because two processes could write one file.
- **`--resume` skips a session without messages that another process holds.** A session with messages that is open elsewhere is an error, so that an older one is not opened by surprise.

**Leaving**

- **A lost terminal during a run sends the session to the background.** SIGHUP is caught and not ignored, because every program that gohome starts would inherit an ignored signal. SIGINT and SIGTERM still cancel the run.
- **The same process goes on without a screen.** Its output goes to the null device, and the agent does not notice.
- **The user chooses what happens at a call that needs approval:** park, or carry on with deny, auto or yolo. After a lost terminal it is park, or yolo when yolo mode was on, because the user agreed to that. The other policies decide as in headless mode (`headless.Decide`).
- **A prompt that arrives while the menu is open is held back,** because the same keys mean something else in it: `1` is Park in the menu and Allow in the prompt. For one second after the menu closes, no prompt takes an answer.

**Parking**

- **A run that needs the user stops at the call, and the process exits.** It does not guess and does not wait. The session file gets a `parked` event with the ID of the call. The call and the later calls of the reply have no result yet. A `question` call parks in the same way. In a subagent, the subagent parks first, and then its parent at the `subagent` call.
- **A later message, tool result, approval or compaction in the file clears the park.** An approval too: a call that was allowed just before a crash may have run, so it must not be offered again. A later line that is damaged counts as an approval, because it may have been one. The model is told that the call may or may not have run.
- **A `question` call saves no approval.** Its result clears the park, so a question that was open when gohome was killed is asked again.
- **The approval of a parked call is on disk before the call runs.** Only this call waits for the file. If the approval cannot be saved, for example on a full disk, the call does not run and stays parked, and the run ends with an error. In a subagent, its parent stays parked too. gohome takes no message for the session until it is opened again, because the history ends in a call without a result.
- **A failed write is cut out of the session file,** so that half a line does not clear the park of a call that never ran. If the cut fails too, the park is cleared. That is the safe direction.
- **Opening the session carries on from the call.** The call goes through the guard again, and nothing is sent to the model a second time (ADR-010). The prompt takes no answer for one second, so that a key meant for the viewer cannot approve it. Ctrl+C leaves the call parked and quits.
- **A cancel wins over a park** that happens at the same time.
- **Messages that were queued before the detach** are sent when the run ends, and dropped when it parks. A message for a subagent that has not read it yet is printed at the detach, because it is lost when the subagent ends first.

**Watching**

- **The viewer only reads.** It polls the lock and the session files every second. It cannot type, steer or approve. Its stop key sends SIGINT to the pid in the lock, but not when the lock is from another host or container, because the pid means another process here.
- **When the run parks, ends or dies, the viewer opens the session** as a normal resume in the same terminal.

### Why this is not the split that ADR-014 rejects

One process runs the session and is the only one that writes it. The viewer is a second gohome that reads files and sends one signal. There is no socket and no protocol, and the viewer sends no input, so there is nothing to keep in step.

### Consequences

- After Ctrl+Z the shell prompt does not come back, because Go cannot fork a running process.
- On Linux, logging out can still end gohome (`KillUserProcesses=yes`). A notice says so at startup.
- The viewer shows whole messages, because streamed text is not saved.
- After a take-over, settings and the model come from the current files, yolo and auto are off unless a flag sets them, and `edit` needs a new `read`.
- Windows has the lock, but no background runs yet.

## ADR-032: Headless control mode, so another program can run a session

- Date: 2026-12-24
- Status: Implemented (PR #108). Changed in PR #122 (SIGTERM and a call that has not started, `pattern_warning`)
- The contract for callers: `docs/CONTROL.md`. Design: `docs/superpowers/plans/2026-12-23-headless-control.md`

### Context

Another program needs to run a full session without the TUI: send, steer, stop, answer approvals and questions, and read saved sessions. The first one is GoMii, a separate web app for phones. `--prompt -` (ADR-008) reads stdin during a run only while it waits for an answer, so a caller cannot steer or cancel.

### Decision

- **A new frontend,** `--control`, runs one session over JSON lines and reads stdin all the time. `--prompt -` stays as it is, because scripts may depend on it. The protocol has a version.
- **No server and no socket.** The caller starts one gohome process for each session. A resume, or another model, project or settings, is a new process, because starting one is cheap. One-shot flags list, show, stop and delete sessions.
- **The caller holds the queue.** A message during a run is refused.
- **An answer is matched by the tool call id only.** If a model server repeats ids, an answer that the caller sends twice could fit the next prompt. The caller sends each answer once, so a second key such as a serial was not built (decided 2026-12-27).
- **Every prompt goes to the caller.** This includes calls that the auto mode classifier does not allow, and the `question` tool in every mode.
- **A `cancel` line is a user cancel,** so it can remove the request (ADR-029). A signal is not.
- **When the caller goes away, the run goes on and parks at the first prompt** (ADR-031). An open prompt parks at once. So a caller can restart without losing work.
- **It parks in yolo mode too,** at the prompts that yolo keeps (ADR-034). A background run of the TUI refuses these calls. Here there is one rule for all modes, and the user can still answer later.
- **A steer that was not read goes back to the caller** as `steer_returned`, and starts no new run.
- **SIGTERM parks an open prompt,** and otherwise cancels the run. The call of a reopened session stays parked until it starts, also when no prompt is open yet, so that a quick restart does not lose it. SIGINT always cancels. SIGHUP and SIGPIPE are caught and dropped, because both can come when the caller goes away and would end the process before it can park. They are not ignored, for the reason in ADR-031.
- **Settings cannot be changed through control mode.** That would put API keys and safety rules on the network path of the caller.

### Why this is not the split that ADR-014 rejects

The old daemon made the TUI its client and made a new frontend for each connection. Here the TUI is not involved, and one frontend lives as long as the process. Nobody can reconnect: once the caller is gone, the run can only be watched or stopped until it ends. The protocol uses the pipes of a child process and no Unix socket.

### Consequences

- Callers depend on the protocol, so a change that breaks them must raise its version.
- The caller must always read stdout. If it stops, the agent blocks when the pipe is full.
- A resume does not restore the model of the session. The caller passes `--model`.
- `--control` does not work on Windows.

## ADR-033: Prompts wait while the user types

- Date: 2026-12-24
- Status: Implemented (PR #109). Its other decisions are now in ADR-022 (images) and ADR-031 (parked calls and the session lock)

### Context

An approval or question prompt took keys as soon as it opened. A user who was typing in the editor could answer it by accident.

### Decision

- When a key or a paste arrived less than one second before a prompt opens, the prompt drops all input but Ctrl+C for one second. Otherwise it takes keys at once. The status line says when a key was dropped.
- A key that answers one prompt does not count for the next, so a user can answer several prompts quickly.

### Consequences

- A user who types all the time can still answer a prompt after its first second.

## ADR-034: Yolo and auto are separate modes, and yolo keeps two checks

- Date: 2026-12-24
- Status: Implemented (the behaviour is older; this record writes it down). Changed in PR #114 (what the classifier sees)
- For the user: `docs/APPROVALS.md`, "Yolo and auto mode"

### Context

Yolo and auto both let calls run without a prompt, but for different reasons. No record said what each mode still checks.

### Decision

- **Yolo** means that the user takes the risk: calls run without the whitelist, the classifier or a prompt. Two checks stay:
  - The shell denylist (for example `rm -rf /`) still blocks a call.
  - `write` and `edit` calls into `.gohome` or a skill folder still ask the user, because they can change the rules themselves. Where nobody can answer, they are refused or the run parks, depending on the policy.
- **Auto** means that a classifier decides. The denylist, the config folder check and the whitelist come first. `read` and `subagent` calls skip the classifier. A call that the classifier does not find safe, or cannot judge, goes to the user or to the policy of the run.
- **The classifier sees in full what a call acts on or sends out:** the fields `path`, `command`, `url` and `query`. Of any other field longer than 4 KB it gets the first 3 KB and the last 1 KB. The mark of the cut stands outside the JSON strings, so the text of a field cannot fake it. The working directory is a JSON string too, because the model can choose its name. The classifier is told that hidden content is a reason for doubt.
- **In both modes** a sudo command still needs its password, and the `question` tool still asks (ADR-030).
- **Only one of the two can be on.** Turning one on turns the other off. The guard keeps two flags: one value would change nothing for the user, and it would mean a change in safety code.

### Consequences

- Yolo is not a sandbox and not a complete bypass. The denylist catches common mistakes only.
- The config folder check covers `write` and `edit`, not `shell`. A command such as `cp x .gohome/whitelist.json` can change the rules when yolo, auto or a whitelist rule allows it. This is a known gap (decided 2026-12-27): a check of the command text is easy to get around, and would only look safe.
- Auto mode adds the time of one classifier request, about 2 seconds on a local model, to each call that no rule allows. That is accepted. A cache of verdicts, or a cheap check before the classifier, was not built.

## ADR-035: One panel for all prompts, and tabs that show who waits

- Date: 2026-12-24
- Status: Implemented (PR #110). Changed in PR #114 (all arguments, line marks, indentation, invisible characters), PR #115 (`tools.ReadForEdit`) and PR #122 (the file is read outside the update loop)
- For the user: `docs/APPROVALS.md`, "The approval prompt". Plan: `docs/superpowers/plans/2026-12-24-prompt-panel-and-tabs.md`

### Context

Approvals, questions, sudo and the viewer each had their own box. The names of the deny options did not say what happens next. An edit prompt showed only the path, and a prompt of a subagent only its session ID, so the user had to look elsewhere before answering. Nothing showed which subagent was waiting.

### Decision

- **One panel** (`internal/tui/panel.go`) draws every prompt. Meaning never depends on colour alone.
- **A prompt hides nothing without saying so.** The user approves what is on the screen, so each cut is marked, `v` shows everything, and a rule for Allow always is never cut. In a window that is too low for the command and the options, the prompt takes no answer but Esc and Ctrl+C.
- **The whole input is listed,** also keys that the tool does not know and values that are the default. Keys that the tool knows come first, so made-up keys cannot push `system_prompt` out of view.
- **Text from the model cannot look like part of the prompt.** Unusual key names are in quotes, and the later lines of a value are indented.
- **A real line break never looks like a wrapped row.** The first line of a command starts with `$ `, and each other real line with `> `, in a column that the command cannot write to. Without this, a command after a long comment looked like the end of the comment.
- **Indentation stays,** because in Python or YAML it decides what runs. A very deep one becomes a mark such as `[204 spaces]`, so the text after it stays on the screen.
- **Control and invisible characters show as codes, with a warning.** Removing them could hide the text after them. Joiners stay only where a script or an emoji needs them. In a prompt, every space that is not the ASCII space shows as a code too, because a shell does not split words at it: with a no-break space before `#`, the text after it is not a comment. A wide space between Chinese or Japanese characters stays.
- **Keys must be written exactly.** A call is refused without a prompt when a key differs from a key of the tool only in case, or is given twice. The tools ignore case and a prompt does not, so a prompt could show one command and run another.
- **Edit and write prompts show the change.** The preview finds the file and the match with the same code as the tool (`tools.MatchEdit`, `tools.ReadForEdit`), and says when the edit will fail. Only regular files of at most 10 MB are read, because a named pipe blocked the TUI for ever. The agent goroutine reads the file before it sends the event or the request, for at most one second, so a dead network mount cannot freeze the screen and the chat shows the file as it was before the edit.
- **Tabs mark a session that waits for the user with `!`,** and show what each active subagent does.

### Consequences

- A keycap emoji or some Indic text can shift what follows it on the line by a column. The renderer of Bubble Tea changes its width method with the terminal (mode 2027), so no fixed width function is right everywhere (decided 2026-12-27).
- The diff can be out of date if the file changes while the prompt is open. `edit` still refuses a file that changed since it was read.
- The tabs take one more line of the chat while a subagent is active.

## ADR-036: How whitelist patterns are judged

- Date: 2026-12-25
- Status: Implemented (the behaviour is older; this record writes it down). Changed in PR #122 (git subcommands, suggested rules)
- The full rules and lists: `docs/APPROVALS.md`, "Whitelist file format". Code: `internal/guard`.

### Context

- A whitelist rule is a regex. A rule that is too open lets one approval cover commands the user never saw.
- A model can write a command that looks like an allowed one but that bash reads another way, with a brace, a glob, `$'...'` or a quote that is not closed.

### Decision

- **A rule that could run any code is refused** (`ValidatePattern`). It must fix the command word, and for an interpreter or a wrapper also what it runs. So `^py.*` is refused, because it could match `python`.
- **A match ends at a word boundary.** `^git status` does not allow `git statusx`, and `^ba` is accepted because it does not allow `bash`.
- **A command that bash can read another way never matches a rule** (`neverMatches`): shell operators, expansions, globs and unbalanced quotes, `find` and `git` flags that write a file or run a program, `git` subcommands that run a program or change the configuration, and unknown `git` flags before the subcommand.
- **Suggest and match ask the same function.** A command that no rule can allow gets no suggested rule, because the saved rule would be wider than the command and the command would still prompt. A suggested rule is tried on its own command first.
- **A rule that lets a program run code from its arguments carries a warning.** The TUI shows it before the user saves the rule. Control mode sends it in `pattern_warning`.
- **The rule checks, the denylist and the sudo check share one list of wrappers and one of shell keywords** (`wrappers.go`). The denylist lets any wrapper flag take a value, so that no value hides a command. The price is that the harmless `sudo -n echo rm -rf /` is denied.

### Consequences

- A command that never matches is treated as one with no rule, so the mode decides. In the normal mode, this is why `cd X && cmd` still prompts (ADR-011).
- A rule can be accepted and still never allow anything, such as `^cd x && go test`: every command it describes has `&&`. In a rule, `*` is a regex repeat and not a glob: `^go test *` allows `go test ./...`, but not a command with an unquoted `*`.
- The checks read quotes with a scanner, not a shell parser. On Windows it uses the escape character of PowerShell, and a quote that PowerShell 5.1 passes on changed never matches a rule. The sudo check reads quotes as a POSIX shell only, because no password is asked for on Windows.
- A change to what counts as open or unsafe changes what users approve without seeing. Update `docs/APPROVALS.md` with it.
