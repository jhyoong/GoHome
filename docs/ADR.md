# Architecture Decision Records

Each record states one decision, why it was made, and what follows from it. Add new records at the end with the next number. Do not edit an accepted record; add a new one that replaces it.

Status values: Proposed, Accepted (decided, not built yet), Implemented, Superseded.

---

## ADR-001: Link subagent sessions to their tool entry by tool_use ID

- Date: 2026-12-02
- Status: Implemented (commit `42ccc6e`, branch `fix/subagent-linking`)

### Context

When one assistant message has several `subagent` calls, all their tool entries are on the main timeline before the first child starts. The TUI linked each new child to the last unlinked `subagent` entry, so the links came out reversed (child 1 to entry 3, child 3 to entry 1). The child's tool calls then showed under the wrong entry on the main view.

The agent already knew the correct link: `Spawn` stores the parent's tool_use ID in the child session (`ParentToolUseID`), and `/resume` already links by it.

### Decision

- `EventSessionStarted` carries the parent session ID (`Event.ParentSessionID`) and the parent tool_use ID (`Event.ToolCallID`).
- The TUI links the child to the `subagent` entry with that exact tool_use ID.
- If the event has no ID, or no entry matches, the TUI links to the oldest unlinked `subagent` entry. This is correct because the agent runs the tool calls of one message in order.

### Consequences

- Live linking and `/resume` linking use the same key.
- The `session_started` event in headless JSONL output has two new optional fields: `parentSessionID` and `toolCallID`.

---

## ADR-002: Route steer messages by the focused view

- Date: 2026-12-02
- Status: Implemented (branch `fix/subagent-steering`)

### Context

Today a subagent cannot be steered:

- Child views are read-only. Enter shows "switch to the main session to send".
- The child agent gets no steer channel (`childSteerFrontend` with a nil channel in `internal/agent/spawn.go`).
- A steer sent from the main view while a child runs waits in the main steer channel. When the parent loop resumes, it skips every remaining tool call in that message with `skipped: user steered`. With three subagent calls, a steer sent during child 1 cancels children 2 and 3.

### Decision

- A steer sent while a child (subagent) view is focused goes to that running child.
- A steer sent from the main view goes to the main session.

### Consequences

- The child agent needs its own steer channel, and the TUI must send to the channel of the focused session.
- Child views stop being fully read-only while the child runs. They stay read-only once the child is done.
- The main-view behavior (a steer skips the remaining tool calls) is unchanged by this decision. Whether a main-view steer should skip remaining subagent calls is still open.

---

## ADR-003: A main-view steer skips the remaining tool calls of the current message

- Date: 2026-12-02
- Status: Implemented (branch `fix/subagent-steering`)
- Resolves the open question in ADR-002.

### Context

When one assistant message has several tool calls (for example three `subagent` calls A, B, C), the main agent runs them one after another. It checks the main steer channel before each call after the first. A steer sent from the main view while A runs is read when A finishes. B and C are then not run, and the steer is added to the main history after the tool results.

Two problems:

- The skip result text was `skipped: user steered`. It does not say the call never ran or that the model may call it again, so a model may drop work the user still wants.
- The TUI showed "Steer message sent", but the agent only reads the steer after the current tool call or reply ends. While a subagent runs, that can take a long time.

Options considered:

- Ask the model about the queued calls in the middle of the message. Not possible: the API needs a result for every tool call in a message before the model can take another turn.
- A separate control to cancel queued subagents. Not needed: a main-view steer already stops queued calls before they start, and Esc cancels the whole run.

### Decision

- Keep the current flow. A main-view steer only affects the main session. The running subagent is not interrupted. The steer is read after the current tool call ends, and every remaining tool call in that message (subagent or not) is not run.
- The result for each skipped call is: `not run: the user sent a new message before this call started. Read it, then call this tool again if it is still needed.`
- When the TUI accepts a steer (main view or running child view), the status reads `Message pending: the model reads it after the current step`. The message shows under "Pending:" below the chat, not in the chat. The agent sends `steer_delivered` when it adds the message to the history, and the TUI moves it into the chat at that point, so it never splits a reply that is still streaming. A message read after the final reply shows as a follow-up after that reply.
- If the run is cancelled, or ends before the agent reads the message, the message goes back into the editor. On cancel, queued messages go back into the editor too.
- Changed 2026-12-25: a deny and stop ends the run before it reads another message. The run used to read the message, show it as delivered and end without an answer. An unread message now goes back to the user, also in a subagent: into the editor in the TUI, and as `steer_returned` in control mode.
- Changed 2026-12-25: when a run ends with an unread message in the TUI, the queued messages go back into the editor with it, in the order they were written. They used to be sent at once, before the older message. With no unread message, the queue is sent as before.
- During a run, one Esc puts the pending and queued messages back into the editor without cancelling.

### Consequences

- In the next turn, the model sees the finished results, the skipped calls and the steer. It decides whether to call the skipped tools again, change them, or drop them. No work is lost because the skipped calls never started.
- The cost is one extra turn when the model calls the skipped tools again.

---

## ADR-004: Project settings override only the keys they set

- Date: 2026-12-03
- Status: Implemented (branch `fix/todo-batch`). Amended by ADR-028 (`LoadAnnotated` is gone)

### Context

`config.Load` merged the global (user) and project settings field by field in Go code, with these problems:

- A whole `modelConfig` entry, `webSearch` block or `autoMode` block in the project file replaced the global one. A project that changed only `baseURL` lost the API key, `contextWindow` and every other field.
- A zero value meant "not set". A project could not set a value to `0`, `""` or `false`, except for the two bool fields that had special pointer handling.
- Without a global denylist file, a project denylist replaced the built-in deny patterns. A repository could turn off the denylist.
- `Load` and `LoadAnnotated` repeated the merge rules, key by key.

### Decision

- `Load` reads each file as a JSON object and merges the two objects: a key in the project file overrides the global value. Objects (`modelConfig` entries, `webSearch`, `autoMode`, `retry`, `theme`, `headers`) merge key by key. Lists are replaced.
- A key that is present overrides, even when it is `0`, `""` or `false`. For most fields, `0` or `""` then means the built-in default.
- A `null` value counts as not set.
- Values that no file sets keep the defaults set in `Load` (for example `autoCompact: true`, see ADR-005).
- `LoadAnnotated` reports a key as coming from the project when the project file sets it, else from the global file, else from the default.
- A new settings file created by `/config` (the skeleton) is `{"modelConfig": {}}`. A template with every key set to an empty value would override all user settings.
- Denylist: the global file is the user layer. Without it, the built-in patterns are the user layer (changed 2026-12-25: also when the file is broken, has no `shell` list or has no valid entry; only `"shell": []` turns them off, and each problem is a warning at the start). A project denylist adds to the user layer and never replaces it. The whitelist was already a union and is unchanged.
- Untrusted repos may still override `baseURL` or `headers`. There is no trust prompt.

### Consequences

- One merge rule for all keys. New settings fields need no merge code.
- A wrong type in either file (for example `"shellTimeoutMs": "fast"`) is an error that names the file.
- An existing project file made from the old skeleton (every key set to `0` or `""`) now overrides the user values. No migration, by the no-old-version-support rule.

---

## ADR-005: Auto-compaction is on by default, and every model needs contextWindow

- Date: 2026-12-03
- Status: Implemented (branch `fix/todo-batch`)

### Context

- `autoCompact` defaulted to `false`. Users saw the 80% and 95% context warnings, but nothing compacted, in the main session or in subagents. The live test confirmed that `main` never compacts when `autoCompact` is not set.
- A model config without `contextWindow` got 128k. On local models with 8k to 32k windows, compaction triggered too late or never.
- A failed compaction was only logged. The user saw nothing.
- The compaction defaults were applied in `main.go`, once for the TUI and once for headless mode.

### Decision

- `autoCompact` is `true` when no settings file sets it. Set `false` to turn it off.
- `contextWindow` is required for every model config. `config.Load` refuses a config without it. The 128k fallback is removed.
- `config.Load` checks `autoCompactMode`: empty, `percentage` or `leftover`. Any other value stops startup.
- `config.Settings.WithDefaults()` applies the defaults for mode, trigger percentage and leftover, with the other runtime defaults (old follow-up 102). The TUI and headless paths both use it.
- A failed compaction shows a notice in the session's view: `Compaction failed: <error>. Keeping the full history.` A cancel during compaction shows no notice.

### Consequences

- Each compaction is one extra LLM request. Sessions that fill the window now compact instead of failing on a full context.
- Users with a model config that has no `contextWindow` must add it before `gohome` starts.
- The notice for a subagent's compaction shows in that subagent's view, not the main view.

---

## ADR-006: The compaction context window follows the active model

- Date: 2026-12-03
- Status: Implemented (branch `fix/todo-batch`)

### Context

`agent.CompactConfig.ContextWindow` was set once at startup. `/model` updated the window in the TUI display only. After a switch to a model with a smaller window, compaction triggered too late or never. Subagents copied the stale value. `CompactConfig` is a plain field read by the agent goroutine, while `/model` runs on the TUI goroutine, so updating it in place would race.

### Decision

- The context window moves from `CompactConfig` to `agent.ModelSettings`, which `SessionState` guards with its lock.
- `applyModelConfig` sets it on startup, on `/model`, and after the setup wizard.
- `Agent.Run` reads it from the session state each time it checks for compaction. A subagent copies the parent's current model settings when it starts.

### Consequences

- `CompactConfig` holds only the policy (enabled, mode, trigger percentage, leftover). The window belongs to the model.
- A switch takes effect from the next compaction check, including in subagents spawned after the switch. A subagent that is already running keeps the window it started with.

---

## ADR-007: The setup wizard merges into existing files

- Date: 2026-12-03
- Status: Implemented (branch `fix/todo-batch`)

### Context

The wizard runs at first start and from `/config`. On save it wrote a new `~/.gohome/settings.json` with only the new model, which wiped every other model and setting. The denylist step replaced `~/.gohome/denylist.json` with the built-in patterns, which dropped the user's own patterns. After ADR-005, a model saved by the wizard also needs `contextWindow`.

### Decision

- The wizard reads the existing `settings.json` as a JSON object. It sets only its own `modelConfig` entry, `defaultModel` and `cacheSudoPassword`, and keeps every other key, including keys it does not know.
- The denylist step keeps the existing patterns and other keys, and adds the built-in patterns that are missing.
- A file that is not a valid JSON object is not changed. The wizard shows an error and stays on the same step.
- The wizard has a step that asks for the model's context window (a whole number greater than 0).
- New files and folders are owner-only (0600 and 0700). Existing files keep their mode.

### Consequences

- Running the wizard from `/config` adds or replaces one model config and makes it the default. It is safe to run on a working setup.
- Later (ADR-020): the wizard owns more keys (web search, `systemPrompt.append`, theme and more model fields), offers current values, and repairs a global file that fails to load.
- Key order in the saved file can change, because the file is written back from a parsed object.

---

## ADR-008: Headless runs deny by default, with distinct exit codes and a sudo env var

- Date: 2026-12-03
- Status: Implemented (branch feat/approval-guard)

### Context

- Scripts and other agents call gohome headless. They expect work or research done, and always a final reply.
- `--prompt` required `--yolo`, so a caller could not run with whitelist-only safety. The headless frontend allowed every call that reached it, and sudo ran with no password.
- A caller could not tell from the exit code whether calls were refused. JSONL mode exited after the first agent error.

### Decision

- New flag `--approve=deny|auto|ask|yolo`, used with `--prompt`. The default is `deny`. `--prompt` no longer needs `--yolo`. `--yolo` is shorthand for `--approve=yolo`.
  - `deny`: calls that are not whitelisted are refused.
  - `auto`: the classifier decides. Unsafe calls and classifier failures are refused.
  - `ask`: JSONL mode only. gohome writes `approval_request` to stdout and reads `approval_response` from stdin. There is no "allow always".
  - `yolo`: everything is allowed.
- The denylist applies in every policy.
- A refused call gets a tool error that tells the model to try another approach, and the run continues. The run still ends with a reply.
- Sudo: gohome reads `GOHOME_SUDO_PASSWORD` at startup and removes it from its own environment before any tool runs, so child processes do not inherit it. Without it, sudo calls are refused. In `ask` mode the caller is asked for the password instead.
- Only policy refusals count as refused calls: the denylist, the `deny` and `auto` policies, a missing sudo password, and writes to `.gohome`. In `ask` mode, the caller's own deny answers do not count, because the caller already knows about them.
- Refused calls are reported: one stderr line each in plain-text mode, one event each in JSONL mode.
- Exit codes: 0 ok, 1 error, 2 bad flags, 3 finished with at least one refused call, 130 interrupted.
- `--yolo` combined with a different `--approve` value is an error, and usage errors exit 2.
- JSONL mode does not exit on an agent error. It emits an error event and keeps reading stdin. The final exit code is 1 if any turn had an error, else 3 if any call was refused, else 0.

### Consequences

- Headless runs are safe without extra flags. Callers that relied on `--yolo` keep working.
- Callers must handle exit code 3. It means "finished, but some calls were refused by policy", not a failure.
- The sudo password is still readable. Any process of the same user, including shell commands the model runs, can read it from gohome's process environment (`ps eww -p <pid>` on macOS, `/proc/<pid>/environ` on Linux), and from the calling process if that process exported it. `docs/HEADLESS.md` warns about this and suggests `NOPASSWD` sudoers rules for the needed commands, or `--approve=ask` where the caller supplies the password, as safer options.
- Changed 2026-12-24: `--control` runs one session over JSONL with its own approval answers: allow always, deny with a message, and auto mode that asks the caller when it cannot allow a call. `--prompt` keeps these rules (ADR-032).

---

## ADR-009: Three deny options, a subagent stop ends only the child, and subagents can be resumed

- Date: 2026-12-03
- Status: Implemented (branch feat/approval-guard)

### Context

- The approval prompt had two deny options: Deny (ends the run) and Deny + steer. There was no way to refuse one call and let the model try another way.
- A denial inside a subagent became a spawn error. The parent kept going, but the child's work was lost. Any other child error also dropped the child's work.
- A finished or stopped subagent could not be continued.

### Decision

- The approval prompt has three deny options. [3] and [4] keep their keys:
  - [3] Deny and stop: the run ends and control returns to the user. Esc does the same. Changed 2026-12-18: the later calls of the same message are not sent to approval or run; each gets the result `skipped: the user denied an earlier call in this message and stopped the run.` (follow-up 58).
  - [4] Deny and steer: the user's message goes to the model, as before. Changed 2026-12-26: the line `The user denied this call, so it did not run. The user says:` comes before it. Without it, local models took the message for text injected by the tool (follow-up 88).
  - [5] Deny and continue (new): the model is told this was a user decision and to try a different approach. The run continues.
- In a subagent, deny and stop ends only the child. The parent gets a normal tool result with the denied call, the child's last reply, and the child ID with a resume hint. The parent continues.
- A child that ends with any other error also returns its last reply, the error and the resume hint.
- The `subagent` tool takes an optional `resume_id`. With it, `task` is the new message for that child. Any child of the current session can be resumed, not only stopped ones. There is still only one nesting level.
- A resumed child loads its history from its session file and appends to the same file. It keeps its original custom system prompt, which is now saved in the child's `session_start` event. It uses the parent's current model settings.
- Each resume gets a new tool entry in the parent. Every tool entry links to the same child, live and after `/resume` of the parent session. Each resume saves its tool_use ID so the loader can rebuild all the links.
- The subagent tool entry in the main view showed the child session ID. Changed 2026-12-06 (UI refresh): the main view shows each subagent call as one line without the session ID. The ID is in the tool result the parent model gets, and in the child view.
- When several tool entries link to one resumed child, each line shows the child's current figures (tools, elapsed, ctx, total, tok/s), not its figures at the time that call ended. Keeping per-call figures would need a snapshot per call for little gain.
- After `/resume` (or `--resume`), a subagent line shows no tok/s, because per-reply stats are not saved in the session file. Its elapsed time spans the child's first start to its last `session_end`, so for a child resumed several times it includes the time between runs.

### Consequences

- The user can refuse one call without losing the run or a subagent's work.
- A parent model may retry a stopped child's work in another way. The result text tells it not to retry the same call.
- One child session can link to several tool entries. The TUI and the session loader must handle that.
- A child view the TUI marked completed becomes live again when the child is resumed.
- Changed 2026-12-24: a call is refused before the guard, with an error result and no prompt, when an input key is a property of the tool only if case is ignored, or when a property is given twice. The tools ignore the case of keys and a prompt does not, so a prompt could show one command and run another (`tools.CheckKeys`).

---

## ADR-010: Never re-send a prompt the server may still be working on (idle and header timeouts are not retried)

- Date: 2026-12-05
- Status: Implemented (commit `8099897`, branch `feat/retry-config`)
- Goal: `docs/GOAL.md` goal 4 (local LLMs, slow responses) and goal 5 (low resource use)

### Context

- gohome is built for local LLM servers (llama.cpp, vLLM, Ollama, LM Studio and similar). These servers often have one slot, or a few. They work on one request at a time and queue the rest.
- On slow local hardware, prefill of a large prompt can take minutes before the first token. During that time the server sends nothing.
- When a client gives up on a request, most local servers keep working on it. They do not notice the closed connection until they try to write the next token.
- Some servers (for example vLLM) send the response headers at once and then nothing until the first token. Others send no headers until the first token. So a slow prefill can show up as a header timeout or as an idle timeout, depending on the server.
- Review 2.A3 recommended retrying idle timeouts before any content was shown, the same as other early stream failures. Review 2.A2 found that header timeouts were retried and could take about 20 minutes before an error was shown.

### Decision

- A response header timeout is never retried. It fails at once with `ErrHeaderTimeout`, and the message names `headerTimeoutMs`.
- A stream idle timeout is never retried, even when nothing was shown yet. This goes against review 2.A3. The message names `idleTimeoutMs`.
- Both timeouts are per-model settings (`headerTimeoutMs`, `idleTimeoutMs`, default 5 minutes). A user with slow hardware raises them for that model instead of relying on retries.
- Failures that mean the server is not working on the request are still retried under the retry policy: connection errors, 408, 409, 429 and 5xx responses, and, before any content was shown, overloaded or transient in-stream errors and streams that end early.
- General rule for future work: gohome must not re-send a prompt when the server may still be working on the earlier copy. A timeout means "slow", not "failed". New retry, timeout, cancel or fallback paths (for example compaction, the classifier, subagents or headless mode) must follow this rule.

### Consequences

- No double work on a single-slot server. A retried prompt would queue behind the abandoned one, so the user would wait for the full prefill twice or more, while the server uses CPU, GPU and memory on output nobody reads.
- The worst-case wait before an error is about one timeout, not one timeout per retry. With the default 3 retries and a 5-minute timeout that was about 20 minutes.
- A real network stall during a stream (rare on a local network) also fails at once instead of being retried. The user can send the message again.
- Users with slow hardware must set `headerTimeoutMs` or `idleTimeoutMs` for the model. The error message tells them which one.
- `maxRetries: -1` (no limit) cannot turn a slow server into an endless loop of re-sent prompts, because timeouts never enter the retry loop.
- To change this decision, add a new ADR. Retrying idle timeouts is a one-line change in `common.RetryableStreamError`, so the rule above is what keeps it from being changed by accident.
- Changed 2026-12-11: the early stream retries moved from `Turn` into `common.StreamRequest`, so compaction and the auto mode classifier get them too. They happen only before the first stream event reaches the caller, and HTTP retries and stream retries of one request share one retry count. A body cut off before it ends (`io.ErrUnexpectedEOF`) counts as a stream that ended early. Timeouts are still never retried.
- Changed 2026-12-25: a 200 reply whose body has text (more than white space) but no line of an event stream is not a stream that ended early. Examples are a login page, and a complete JSON reply from a server that ignores `stream: true`. The server did its work, so the request is not sent again. The error shows the content type and the first 200 bytes of the body, on one line and without control characters. Reading stops after 4 KB of such text. The body decides, not the content type, because some local servers send a real stream with a wrong or missing content type. An empty body, a body with only white space, keep-alive comments, `id` or `retry` lines, and a body that is cut off before that still count as a stream that ended early.
- Changed 2026-12-25: an end marker does not make a broken reply complete, but it does mean that the server has done its work. So a broken reply with an end marker is an error that says what was missing, and the request is not sent again. A body that ends without an end marker is still a stream that ended early. On the OpenAI wire, `[DONE]` with no `finish_reason` is such an error when the arguments of a tool call are cut off, or when the reply has no text and no tool call. A text reply is still accepted, because a server may leave out `finish_reason`, and an error there would break every reply of such a server. A tool call with empty arguments is accepted too. On the Anthropic wire, `message_stop` with a tool call that got no `content_block_stop` finishes the call when its JSON is complete, and is an error when it is not. If the stop reason says that the model was cut off, such as the output token limit, the half call is passed on, and the agent refuses it as invalid input. An error at the top level of an OpenAI chunk (`"object":"error"`) is shown and not retried.
- Changed 2026-12-26: the text of an error response is read for at most 10 seconds (`errorBodyWait`). Before, an error status with a body that never ended held the request with no limit. This is not an idle timeout: the status has already arrived, so the server is done with the prompt, and the status alone decides about a retry. The limit is fixed and does not follow `idleTimeoutMs`, which can be hours for a slow server.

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
- `cd X && cmd` still does not match whitelist rules. That is left for later.

## ADR-012: The system prompt names the working directory, with a note not to cd to it

- Date: 2026-12-06
- Status: Implemented (commit `5a2f772`, PR #75)
- Goal: `docs/GOAL.md` goal 4 (local LLMs)

### Context

- The model was not told its working directory, platform or shell, so it guessed, and often ran `cd` first.
- Live tests with two local models showed that adding `Working directory: <path>` to the system prompt made things worse: both models copied the path into `cd <path> && ...` on most shell calls (for example 5 of 5 and 4 of 4). The shell tool description had no effect on this.
- Leaving out the path, or adding a note after it, brought the count to 0 in every run.

### Decision

- `agent.EnvBlock` builds a fixed block: `Working directory: <launch folder> (shell commands already run here; do not cd to it)`, then the platform and the shell.
- `Turn()` appends the block to the system prompt on every turn. It is added to a custom `systemPrompt` too. Subagents get the same block.
- Later (ADR-019): the block is the `environment` section of the system prompt. It is still on by default, and `systemPrompt.environment: false` removes it.
- The block holds only values that stay the same for the whole session. It names the launch folder, not the current shell folder (ADR-011), so the prompt prefix does not change and prompt caching keeps working.

### Consequences

- Models see the folder and are told not to `cd` to it. In the live test this gave 0 `cd` prefixes in all final runs.
- After a `cd`, the prompt still names the launch folder. The model learns the new folder from the notice line in the shell result (ADR-011).
- The note was tuned on two local models. Other models may react differently; re-check with a live test when changing the wording.
- Until ADR-019, a custom `systemPrompt` could not remove the block.

## ADR-013: Compaction is checked before each request, from the last reported usage plus new bytes

- Date: 2026-12-06
- Status: Implemented (branch `feat/local-llm-fixes`)
- Follow-up: 52
- Goal: `docs/GOAL.md` goal 4 (local LLMs) and goal 7 (context management)

### Context

- Compaction was checked only after a turn, from that turn's usage. Tool results are added after the turn, so one large result (a big file, long command output) could push the next request past the context window before any check ran. Local servers often fail or cut the prompt when that happens.
- There was no way to compact on demand, and nothing on screen while a compaction ran.
- The user's servers (LiteLLM in front of local models) return usage on every request, so the last reported usage is a good base.

### Decision

- There is one check, before each request (`compactIfLarge` at the top of the `Run` loop). The after-turn check is removed.
- The size is estimated as the token count the server reported for the last request of this session, plus bytes / 4 for the messages added since. With no usable mark (after a compaction, a resume or a session swap, or when no reply had input counts yet), the system prompt and the whole history are estimated as bytes / 4.
- Added 2026-12-25: a reply has input counts when the sum of its input, cache read and cache write tokens is above zero. The Anthropic wire reports zeros when the server sent no usage, so zeros mean "not known", not "empty". A reply without input counts sets no new mark. An earlier real count stays, and the bytes added since are counted on top of it: that is a better estimate than the whole history as bytes / 4.
- Added 2026-12-25: a summary is refused when it has only white space, or when the stop reason says that it was cut off (output token limit, full context window, content filter, refusal). A summary with a stop reason that gohome does not know is accepted, because a server with its own word for a normal end could otherwise never compact. A notice names that reason.
- Added 2026-12-25: after a refused summary, automatic compaction waits until there are as many new messages as it had kept. The same wait now follows a summary request that failed with an error that is not retryable (such as a 400 answer, an idle timeout or a reply with half a tool call), because each new try costs one more full summary call. There is no wait after a cancel or after a retryable error (no connection, 408, 409, 429, 5xx, overloaded, a stream that ended early).
- `/compact` (TUI only) runs `CompactNow` on the agent goroutine like a run: it ignores the threshold and the wait, shows "Nothing to compact" when the history is too short, and is refused while a run is active. The TUI sends it as `agent.UserInput{Compact: true}` on the input channel, so no message text can start a compaction.
- Every compaction emits `EventCompacting`; the TUI spinner shows `Compacting · <elapsed>`.
- No bytes / 4 estimate for the token bar and context warnings when a server sends no usage; auto-compaction still uses its own estimate (follow-up 52). No compact-and-retry after a context overflow error.

- Images are counted as `width * height / 750` tokens in this estimate, not bytes / 4 (ADR-022).

### Consequences

- A large tool result is caught before it is sent. If it is among the last 4 messages, compaction keeps it, so the request can still be large.
- A run that ends with no tool calls no longer compacts at its end. The next message compacts first, so a session the user leaves is never compacted for nothing.
- bytes / 4 is rough (code is often closer to 3 bytes per token), but it only covers the bytes added since the last real count.
- `/compact` is not available in headless mode.


## ADR-014: gohome runs in one process, with no daemon

- Date: 2026-07-10 (recorded 2026-12-06)
- Status: Implemented (v0.4.0)

### Context

- v0.3.0 (PR #20) added a daemon: the agent ran in a background process and the TUI talked to it with JSON-RPC over a Unix socket (about 3,100 lines).
- After release, 8 or more critical bugs were fixed that all came from this split: races, channel stalls, goroutine leaks and Ctrl+C hangs.
- Unix sockets broke Windows.
- The benefits (several clients, reconnecting the TUI) are not needed for a personal CLI.

### Decision

- v0.4.0 went back to the v0.2.5 in-process design and ported the non-daemon v0.3.x features forward.
- One process: the TUI, and one agent goroutine that talks to it through channels (`agent.Frontend`). The guard's frontend is set once at startup, so it needs no mutex.

### Consequences

- Works the same on all platforms.
- Closing the TUI ends the agent. There is no reconnecting to a running session; `--resume` replays the session file instead.
- Do not add a daemon or client/server split again without a new ADR that answers the problems above.
- Changed 2026-12-23: a run can go on after its terminal is gone, and another gohome can watch it and take it over. This is one process with one writer, with no socket (ADR-031).
- Changed 2026-12-24: `--control` lets another program drive one session over stdin and stdout. There is still one process and no socket, and the TUI is not a client (ADR-032).

## ADR-015: Sudo authenticates first on fd 3, then runs the command unchanged

- Date: 2026-10-03 (recorded 2026-12-06)
- Status: Implemented

### Context

- Earlier, the shell tool piped the password into stdin and rewrote `sudo` to `sudo -S`. This failed when the model passed `-n` (`sudo -S -n` never reads a password), when data was piped into sudo (sudo read the pipe), and when `sudo` was on a later line.
- With the password field inside the approval menu, typed digits and letters triggered menu shortcuts.

### Decision

- On Unix, when a sudo password is given, the shell tool runs `sudo -S -v -p '' <&3` with the password on fd 3 (`cmd.ExtraFiles`), closes fd 3 (`exec 3<&-`), then runs the command exactly as written, followed by `exit $?`. The `exit $?` stops the shell from exec-ing the last command, which would change sudo's parent process and miss the cached credentials.
- Rejected: patching the `sudo -S` rewrite (pipes into sudo and nested sudo stay broken), and an askpass wrapper (`-n` still blocks it, and the password would sit in a temp file or env var the command could read).
- The password is asked for in a second step after the approval menu, where all keys go to the password field. Esc returns to the menu.
- Caching the password is off by default (`cacheSudoPassword`). When on, it is kept in memory only, never written to disk, and a notice says the cached password is used.

### Consequences

- `sudo -n`, pipes into sudo and stdin all work as the model wrote them.
- The command cannot read the password: fd 3 is closed before it runs.
- On Windows the password is not passed to the command.

## ADR-016: The tool is named `shell`, and uses PowerShell on Windows

- Date: 2026-07-11 (recorded 2026-12-06)
- Status: Implemented

### Context

- The tool was named `bash`. On Windows the name made models write Unix commands.
- On Windows it ran `cmd /c`. Models saw that `cmd` cannot script well and wrapped commands in `powershell -Command "..."`, which added a fragile extra layer and wasted tokens.

### Decision

- The tool is named `shell`. Unix runs `/bin/sh -c`. Windows runs `powershell.exe -NoProfile -NonInteractive -Command`.
- This was a clean break with no compatibility for the old name (whitelist key, settings keys `shellTimeoutMs` and `maxShellTimeoutMs`).

### Consequences

- Antivirus tools may flag a binary that starts `powershell.exe`. The Windows Defender notes list switching to `cmd.exe` as a possible step (follow-up 43). That would bring back the problem above, so weigh it against this ADR first.

## ADR-017: Session swaps wait for the run to end, and the swap function gets the old session as arguments

- Date: 2026-06-14 (recorded 2026-12-06)
- Status: Superseded in part by ADR-024 (the swap function). Swaps still wait for the run to end.

### Context

- `/new` and `/resume` replace the active session and its writer. During a run the agent is still using them.
- `SessionState.Swap` and `DrainPending` run the swap function while holding `s.mu`. The first version of the swap functions in `main.go` called `state.Writer()`, which locks the same mutex. The TUI froze on `/new` and `/resume`.

### Decision

- When a run is active (`MarkBusy`), `Swap` stores the swap function and the agent runs it after the run returns (`DrainPending`).
- The swap function receives the old session and writer as arguments: `func(oldSess *session.Session, oldWriter *session.Writer) (*session.Session, *session.Writer, error)`.

### Consequences

- A swap function must never call a `SessionState` method that takes the lock (`Session()`, `Writer()`, `Model()` and others). That deadlocks the TUI.
- A queued swap still runs after a cancelled run. There is no way to drop a queued swap; the unused `ClearPending` was removed (old follow-up 103).

## ADR-018: Mouse capture is always on, Enter opens a subagent, Left goes back, and Esc only cancels

- Date: 2026-12-06
- Status: Implemented (branch feat/ui-ux-refresh)

### Context

- Mouse capture used to turn off after an idle time so users could select text. The wheel then stopped scrolling until the next click, and the switch was hard to predict.
- Subagent navigation only cycled through sessions. Enter on a subagent entry expanded it. Esc closed the file search popup or cancelled a run.
- The spinner showed only the current step ("Sending...", "Generating..." and so on), with no elapsed time. Token counts left out cache read and write tokens.

### Decision

- Mouse capture is always on. There is no idle timeout. Text selection uses a modifier key that depends on the terminal (`docs/USAGE.md`, "Mouse and text selection"). `/mouse` turns capture off until you run `/mouse` again.
- Enter on a subagent line opens its view. Left, with an empty editor, goes back. Ctrl+Left and Ctrl+Right cycle through sessions. Ctrl+Shift+Left and Ctrl+Shift+Right do the same, because macOS keeps Ctrl+Left/Right for switching Spaces (added later). Each view keeps its own cursor and scroll position.
- Esc only cancels (a run, an approval prompt, an overlay). It never leaves a subagent view.
- There are no live token estimates. The spinner shows the step and elapsed time. Token counts come from server usage and include cache read and write tokens, in the status bar, `/tokens` and warnings.

### Consequences

- The wheel always works, but selecting text needs a modifier key. The hint for iTerm2, Windows Terminal and VS Code still needs a manual check (`docs/TODO`).
- Left with an empty editor has a second meaning in subagent views. In the main view it does nothing.
- Token totals can be higher than before, because cache tokens are now counted.

## ADR-019: The system prompt is built from named sections

- Date: 2026-12-06
- Status: Implemented (branch feat/system-prompt-sections)
- Goal: `docs/GOAL.md` goal 1 (core client) and goal 3 (subagents)

### Context

- `systemPrompt` was a plain string that replaced the whole built-in prompt. Users could not add a rule without copying and keeping the built-in text in sync.
- Users could not see the exact prompt sent to the model.
- A subagent `system_prompt` from the model replaced the whole child prompt, so the child lost the built-in tool notes (follow-up item 18).

### Decision

- `systemPrompt` is an object with optional fields `identity`, `tools`, `style` (text), `environment` (true or false) and `append` (text). Package `internal/sysprompt` holds the defaults and builds the prompt.
- Order: identity, tools, style, environment, append. Empty sections are left out. Sections are joined with a blank line.
- A field left out keeps its default. `""` removes the section. `environment: false` removes the generated block (ADR-012). Project settings override global settings field by field.
- The plain-string form is a config error. There is no migration.
- A subagent `system_prompt` replaces only `identity`. The child keeps tools, style, environment and append. A resumed child keeps its saved identity override.
- `/systemprompt` and `--show-system-prompt` print the prompt with a header per section that says `default`, `custom` or `removed`. The headers are not sent to the model. `/systemprompt` shows the prompt built at startup, which is what the agent uses.

### Consequences

- Users can add instructions with `append` and keep every default.
- Settings files with a string `systemPrompt` stop loading until they are changed to the object form.
- The default wording is unchanged, but identity, tools and style are now separated by blank lines. Users with no `systemPrompt` get one prompt cache miss after upgrading.

## ADR-020: The setup wizard repairs a broken settings file and offers current values

- Date: 2026-12-06
- Status: Implemented (branch feat/config-wizard-repair). Superseded in part by ADR-028 (what happens after a `/config` save)
- Goal: `docs/GOAL.md` goal 1 (core client)

### Context

- Settings change shape between versions (for example, `systemPrompt` became an object in ADR-019). A file that failed to load made gohome exit, and the user had to fix the JSON by hand.
- The wizard asked only for one model's basics and the sudo cache. It did not show existing values.
- The first-run wizard never opened: startup applied the empty model config before the wizard, and the `contextWindow` check exited.

### Decision

- **Incompatible** means anything that stops startup because of the settings: the `config.Load` error, `ResolveThinking`, `ValidateMaxTokensField`, a missing default model, or no model configured. There is no config version number. A file that loads is used as is, and unknown keys are ignored.
- **Which file is broken** (`config.DiagnoseStartup`):
  - The global file is tested on its own only when the merged check fails, so a setup that relies on the project file never starts a repair.
  - The global file counts as broken when it fails to load on its own, or when its own `defaultModel` fails the checks, and only if the project file loads on its own and its model fields pass the checks.
  - A `--model` typo exits with the error. A broken project file is never changed.
  - **Project file at fault** (interactive only): when the merged check fails, the global file is not broken, and planning again with the global file alone works (or leads to a global repair), gohome starts without the project file for that run. The error is shown as a timeline notice, and `/config` still offers "Edit project config". Headless runs exit with the error. Before this, a project file left in an old shape (such as a plain-string `systemPrompt`) stopped gohome with no way in.
- **Interactive repair:**
  1. Copy the global file to `settings.json.bak-YYYYMMDD-HHMMSS` (0600).
  2. Run the wizard in repair mode, with a banner that shows the error and the backup path.
  3. On save, build the file from the wizard's values, then add each setting from the broken file one at a time (`config.CarryOver`), keeping it only if the file still loads. Settings the wizard owns are never added back. Dropped settings are listed in a notice.
  4. Leaving without a save (Esc, Cancel or Ctrl+C) exits with the original error.
- **Headless repair:** headless runs exit with a hint.
- **Current values:**
  - The wizard shows "Keep current: <value>" as the first item of each step that has a valid value in the global file, for the `defaultModel` entry (or the only entry).
  - Literal keys are masked.
  - Values for the other wire are not offered after a wire change.
- **Wizard-owned keys:**
  - the model fields it asks about, including the other wire's fields, which it removes
  - `defaultModel` and `cacheSudoPassword`
  - `webSearch.backend` and `webSearch.baseURL` (all of `webSearch` when off)
  - `systemPrompt.append`
  - `theme.selection` and `theme.inlineCodeHighlights`

  Everything else is kept.
- **Save check:** the wizard does not write a file that fails `config.LoadGlobalObject` with the project file plus `config.CheckModel`.
- **After the startup wizard saves:** the system prompt and theme are rebuilt before the first run. After a `/config` save, settings reload (ADR-028).
- **First run:** startup skips `applyModelConfig` while the wizard is pending.

### Consequences

- Moving to a new settings shape takes one wizard run, and the values that still work are offered.
- Key order in the saved file can change (as in ADR-007).
- Only the model, system prompt and theme are applied after a repair save. Other carried-over settings (shell, web search tools, auto mode, compaction) apply after a restart, and a notice says so.

## ADR-021: web_fetch is whitelisted by host, and only the requested URL is checked

- Date: 2026-12-06
- Status: Implemented
- Goal: `docs/GOAL.md` goal 6 (web search)

### Context

- The whitelist matched `web_fetch` by tool name only. **Allow always** on one URL allowed every URL, so the choice was a prompt for each fetch or no check at all (old follow-up 71).

### Decision

- The whitelist file gets a `webFetchHosts` list. A rule is an exact host or `*.` and a domain of at least two labels, which matches subdomains only. Rules are stored lowercased with no trailing dot. Changed 2026-12-25: a label may hold `_`, and a non-ASCII host becomes its ASCII (punycode) form with the same conversion that `net/http` uses. The suggestion, the saved rule and the host of a call go through one function (`NormalizeHost`), so the prompt shows a lookalike host as `xn--...`. Rules with a scheme, path, port or userinfo are refused at load (with a notice) and in the **Allow always** editor.
- A call is allowed when `tools` lists `web_fetch` (every URL, as before) or when the URL's host matches a rule. The host is read with `url.Parse` and `Hostname()`, as the tool does, so `https://allowed.com@evil.com/` is checked as `evil.com`. The port is ignored.
- **Allow always** on `web_fetch` suggests the URL's host. The user can edit it (`e`) or clear it, which saves `web_fetch` to `tools` (every URL). Changed 2026-12-25: every URL is its own field of the answer (`ApprovalDecision.EveryURL`). A host that cannot be converted gives no suggestion, and an answer with no host and without that field saves nothing. A call the auto classifier flagged still gets the host suggestion, because the empty fallback is broader.
- Rejected: regex host rules like `shell` rules. Hosts are a closed format, and a plain list is easier to read and harder to get wrong.
- Redirects are not checked against the rules. Rejected: refusing redirects to hosts outside the rules. It would need the guard decision passed into the tool.

### Consequences

- An allowed host with an open redirect can send a fetch to any public host without a prompt. Private and local addresses stay blocked by the tool on every hop.
- `tools: ["web_fetch"]` keeps its old meaning, so existing whitelist files work as before.

## ADR-022: Images are processed once, saved as copies, and sessions store only paths

- Date: 2026-12-10
- Status: Implemented (PR #92). Amended by ADR-033 (when images are turned off)
- Goal: `docs/GOAL.md` item 9 (image input for models with vision)

### Context

- gohome could not send an image. Vision models need one in the TUI, from the `read` tool and from scripts.
- The user runs local models that can be slow and gohome must stay light (goals 4 and 5). Image bytes in session files or in memory for the whole session would break that.

### Decision

- **One processing step.** `internal/image` decodes PNG, JPEG, GIF (first frame) and WebP, detecting the format from the content. Files over 20 MB or 50 megapixels are refused from the header, before decoding. The image is resized to at most 1568 px on the longest side and about 1.15 megapixels, and is never scaled up. Output is PNG for PNG, GIF or transparent sources, and JPEG (quality 85) otherwise.
- **Copies, not bytes.** The copy is saved in `<session name>-images/` next to the session file, named by the first 16 hex characters of the SHA-256 of its bytes. The session JSONL stores the path, media type and size, never image bytes. Bytes are read from the copy when a request is built and are not kept in the history. A blank session removed on exit has its image folder removed too. On resume, a missing copy gives one warning and is sent as the text `[image missing: <path>]`.
- **Entry points.** The TUI attaches each token of a message that is a path to an image (pasted, dragged or typed; quoted paths, escaped spaces, `file://` and `~` are handled). The message text stays as typed. The `read` tool returns the image when the file decodes as one. Headless uses `--image` (repeatable, only with `--prompt <text>`) and the JSONL `images` field. A bad `--image` path exits with a usage error. A bad path in JSONL emits a warning and skips the whole message. Phase 2, clipboard paste, is ADR-023.
- **Path detection.** A quote in a message starts a quoted path only at the start of a word and only when it is closed later. Apostrophes in normal text therefore do not stop paths from being found.
- **Cancel.** Images are processed before the run starts, and the run's cancel is registered first, so a cancel during image processing stops the run.
- **Wire formats.** Anthropic gets `image` blocks, also inside `tool_result` content. OpenAI tool messages cannot hold images, so after the tool messages of a turn, one user message is added with the images and the text `Image from tool result <id>: <source path>`. It is built at request time only and not written to the session. If the next history message is also a user message, the two are merged, because some servers reject two user messages in a row.
- **Vision check.** A background goroutine at TUI startup and after each model switch asks the endpoint: LiteLLM `GET /model/info` (`supports_vision`), oMLX `GET /v1/models` (`model_type` is `vlm`), Ollama `POST /api/show` (`capabilities` has `vision`) and llama.cpp `GET /props` (`modalities.vision`). Each is tried at the host root and at the base URL, with a 5 second timeout, and stops at the first positive answer. If none is positive, one notice shows per model config per process: `Vision support not detected for <modelName>. Images may be ignored or rejected.` This is a warning only. Images are always sent, and the result is not saved. Headless mode skips the check.
- **Rejected images (extends ADR-010).** When the server answers a request with images with a 4xx error that is not retried (not 408, 409 or 429), the same request is sent once more with each image replaced by `[image not sent: <source>]` (a tool result keeps its text). One notice shows, and later requests for that model in that session send the text too. This is in memory only and resets on a model switch or a new session. The history keeps the images. Timeouts, idle errors, 5xx and connection errors never trigger it, because the server may still be working on the prompt (ADR-010). Before image input, reading a `.png` on a non-vision model returned junk text and the session kept working; without this a rejected image would stay in the history and fail every later request.
- **Compaction (extends ADR-013).** The size estimate counts each image as `width * height / 750` tokens, not bytes / 4. The "summary not shorter" check counts each image as 4 bytes per token of that estimate. The summary request sends images as text placeholders (`[image: <path> WxH]`).
- **Subagents.** The subagent task stays text. A parent passes an image by mentioning its path, and the child reads it with `read`.
- **Size guard.** The binary size guard is raised from 20 MB to 22 MB. Image support adds about 600 KB, mostly debug info, and the unstripped CI binaries were already near 20 MB (darwin/amd64 20,246 KB before and 20,886 KB after; windows/amd64 20,323 KB before and 20,945 KB after). Build flags are unchanged (no strip on Windows, see `AGENTS.md`).
- Rejected: a vision setting per model (the endpoint is asked instead); storing base64 in the session; showing images in the terminal.

### Consequences

- Session files stay small, and resume works while the copies exist.
- A false "not detected" notice is possible for servers that report nothing. The images are still sent.
- JPEG EXIF orientation is not applied, so a rotated phone photo may be sent sideways (follow-up 31). Changed 2026-12-12: JPEG EXIF orientation (tag 0x0112, values 1 to 8) is now applied after resizing (the fit is computed from the upright size), so the saved copy has upright pixels and no orientation tag. Other EXIF data is dropped; a tag that cannot be read is treated as upright.
- Changed 2026-12-18: headless prepares each `--image` and JSONL image once when it checks it (decode, resize, encode) and keeps only the encoded copy in memory until the message is added. The copy is then saved without a second decode (follow-up 61).
- New dependency: `golang.org/x/image`.

## ADR-023: Clipboard paste inserts a path

- Date: 2026-12-10
- Status: Implemented (PR #93)
- Goal: `docs/GOAL.md` item 9 (image input for models with vision)

### Context

- Terminals paste text only. After a screenshot, the paste key did nothing in gohome. ADR-022 attaches an image when a message holds a path to an image file, so the paste key only has to produce such a path.
- The user mainly runs gohome in iTerm2 on macOS and in PowerShell inside Windows Terminal. Windows Defender notes (`docs/old/2026-07-30-windows-defender-mitigations.md`) list PowerShell use as an antivirus red flag.

### Decision

- **Insert a path, not a tag.** The editor gets the file path at the cursor, with a space before and after when needed, and paths with spaces are quoted. Phase 1 then attaches the image on send with no change. Showing `[image N]` in place of the path is follow-up 41.
- **Keys.** `ctrl+v` and `alt+v` are bound on every OS, in the main editor only (not in approval prompts, modals or the sudo field). Windows Terminal binds Ctrl+V itself, so Alt+V is the key there. An empty `tea.PasteMsg` that would reach the main editor starts the same read, for terminals that send an empty paste when the clipboard has no text. While a read runs, another press is ignored. The read runs in a `tea.Cmd` with a 5 second limit, never in `Update`.
- **Check order.** Copied files first, then image data, then an error. Files go first so a file copied in Finder or Explorer pastes its path and not its icon.
- **Readers (`internal/clipboard`, build-tagged, no cgo).** macOS uses `osascript` (JXA for copied file URLs, PNG written straight to the target file; a TIFF is converted to PNG inside the JXA script with `NSBitmapImageRep`, and Go only reads the file back). Windows calls the Win32 clipboard API from Go (`CF_HDROP`, the registered `PNG` format, else `CF_DIBV5` or `CF_DIB` converted to PNG in Go, keeping 32-bit alpha and bottom-up rows; when Windows builds `CF_DIBV5` from a bitfields `CF_DIB`, it repeats the three colour masks after the V5 header, and the decoder skips them). Windows does not start `powershell.exe`, because that is an antivirus red flag and a process start is slow. Linux uses `wl-paste` when `WAYLAND_DISPLAY` is set, else `xclip -selection clipboard` when `DISPLAY` is set (`text/uri-list` for files, `image/png` for images). If listing the types fails and the tool's stderr is an empty-clipboard message (`wl-paste`: "Nothing is copied" or "No selection"; `xclip`: "target TARGETS not available"), the reader returns the empty error, so the user sees `No image or file in clipboard` and not a read failure.
- **Saved images.** Written to `<gohome home>/clipboard/` (`~/.gohome/clipboard/`, mode 0700), file mode 0600, named by the first 16 hex characters of the SHA-256 of the PNG bytes plus `.png`. The same image reuses its file, and its time is set to now. Phase 1 resizes and copies it into the session folder on send. At TUI startup, files in the folder older than 24 hours are deleted; errors are logged at debug level only. The 24 hours protect an unsent draft in another gohome window.
- **Status messages.** `No image or file in clipboard`, `Clipboard needs wl-paste or xclip`, `No clipboard on this machine`, `Clipboard read failed: <err>`.
- **Dependency.** `golang.org/x/sys` becomes a direct dependency, for the Win32 calls.
- **Out of scope.** SSH (gohome would read the remote machine's clipboard; copy the file over and paste the path), headless mode (it has `--image`), and a setting for any of this.
- Rejected: PowerShell on Windows; a tag in the editor in this phase; resizing at paste time.

### Consequences

- No change to text paste or to the image pipeline.
- Changed 2026-12-25: the editor cleans all text in one place (`cleanInput`), also a pasted path. Control and invisible characters become text such as `\x1b`, so the text that is sent is the text on the screen. From a paste, the terminal library removes whole escape sequences that are not keys, such as colour codes, before gohome sees them, while a lone ESC and the code of a key show as text (`\x1b`), so what is sent is always what is shown. The direction marks LRM, RLM and ALM stay as they are: Hebrew and Arabic text needs them. They can move a neutral character such as a bracket or a digit, but they cannot override the direction of letters. An approval prompt still shows them as text. A path with such a character is not found and stays text.
- Over SSH the key shows a failure message.
- The 5 second limit holds for the macOS and Linux commands and for opening the clipboard on Windows. On Windows, `GetClipboardData` can block while another app renders the data, and the limit cannot stop it. The read runs in a background command, so the UI does not freeze, and another press is ignored until the read returns.
- Changed 2026-12-25: the `Ctrl+Y` copy also runs in a `tea.Cmd` with the same 5 second limit. When the limit passes, the status says so. While a copy runs, another press is ignored.
- Whether iTerm2 and Windows Terminal send an empty paste is unknown until the manual tests in `docs/MANUAL_TESTING.md` are run. If they do not, the clipboard key is the only way.

## ADR-024: A session swap is values, not a function, and its file I/O runs outside the state lock

- Date: 2026-12-11
- Status: Implemented (PR #96, follow-up 19)
- Replaces the swap-function decision of ADR-017. ADR-017's other decision still stands: when a run is active, a swap is queued and applied after the run returns (`DrainPending`).

### Context

- Under ADR-017, `SessionState.Swap` and `DrainPending` ran a swap function while holding the state lock `s.mu`. The swap functions in `cmd/gohome/sessions.go` opened the new session file and closed the old one (`switchWriter`), so that file I/O ran under the lock. Every reader of the client or model settings, including `Turn`, waited for it.
- The swap function could call back into the state. A call to a method that takes `s.mu` deadlocks the TUI, as the first version did. Only a comment kept that from happening.

### Decision

- `Swap` takes values, not a function: `SwapTarget{Session, Path, New}`. `Path` is the session file the new writer appends to. `New` marks a new session, whose `session_start` line is written first.
- `SessionState` applies a swap in three steps: it opens the writer for `Path` without `s.mu`; it replaces the session and writer under `s.mu`; after releasing `s.mu`, it writes `session_end` "switch" to the old writer and closes it. If the open fails, the old writer stays in use and the error is returned.
- A queued swap stores the `SwapTarget` and opens its file only when it is applied.
- A second lock, `swapMu`, is held for a whole swap (`Swap`, `DrainPending`) and by `MarkBusy`, so a swap that started while the agent was idle finishes before a run starts. Lock order: `swapMu`, then `s.mu`. Readers take only `s.mu`.
- Changed 2026-12-19 (follow-up 71, PR #101): a swap applied at once clears any older queued swap, so the older one is not applied on top of it. `Run` and `CompactNow` mark the agent idle before they send `RunDone`, so a TUI swap, which the TUI allows only after `RunDone`, is never queued. Design: `docs/reviews/2026-12-19-queued-swap-design.md`.
- Changed 2026-12-23 (ADR-031): `SwapTarget` also carries `Lock`, the session lock of `Path`. `SessionState` holds the lock next to the writer. A swap takes it over in every case: it is released with the old writer after a successful swap, and at once when the swap fails or a newer swap replaces a queued one.

### Consequences

- No code given by the caller runs under either lock, so a swap cannot call back into the state and deadlock the TUI.
- Readers such as `Turn` never wait for a swap's file I/O. `MarkBusy` waits for a swap that is being applied.
- `switchWriter` is gone; `SessionState` opens and closes the session writers for a swap.
- A queued swap still runs after a cancelled run, and there is still no way to drop one (ADR-017). Only a newer swap replaces it.

---

## ADR-025: gohome targets models with a context window of at least 128k tokens

- Date: 2026-12-19
- Status: Accepted (PR #100)
- Goal: `docs/GOAL.md` goal 4 (local LLMs) and goal 7 (context management)

### Context

- Agentic work fills the context quickly: the system prompt, tool definitions, file reads, shell output and subagent results all share one window.
- With less than 128k tokens, a session compacts so often that the agent loses the details it needs to finish a task.
- Earlier records and examples allowed for local models with 8k to 32k windows (ADR-005, the README examples). Sizing features for those windows makes them weaker for every user.

### Decision

- gohome is designed and tested for models with a `contextWindow` of 128k tokens or more.
- New features, defaults and size limits (compaction, skill loading, tool output caps) are sized for a 128k window, not for smaller ones.
- gohome does not refuse a smaller `contextWindow`. A model with less than 128k may work, but it is not a target.

### Consequences

- Size limits can assume room for a 128k window: for example, a fixed budget for a skill list or for text kept after compaction.
- Users with smaller models may see frequent compaction or features that do not fit.

---

## ADR-026: Skills are read from `.agents/skills` and loaded with a `skill` tool or `/<skill-name>`

- Date: 2026-12-19
- Status: Implemented (PR #100)
- Design: `docs/reviews/2026-12-19-skill-loading-design.md`
- Adds a `skills` section to the system prompt order of ADR-019, and an exception to the headless deny-by-default of ADR-008 for the `skill` tool.

### Context

- gohome had no way to give the model reusable instructions for a kind of task.
- Other coding agents read Agent Skills: a folder with a `SKILL.md` file holding a name, a description and instructions. Four of five common harnesses read `.agents/skills`, use the frontmatter `name`, list name and description up front, and load the body with a tool.

### Decision

- gohome reads `<cwd>/.agents/skills/<name>/SKILL.md` and `~/.agents/skills/<name>/SKILL.md`, once at startup, one level deep, following symlinks. It does not read `.claude/skills` or other harnesses' folders, and does not search parent folders. A project skill wins a name clash with a user skill.
- Frontmatter is YAML (`go.yaml.in/yaml/v3`). `name` defaults to the folder name and must follow the Agent Skills naming rule. `description` is required and cut at 1,024 characters. Other keys, `allowed-tools` included, are ignored. A skill that breaks a rule is skipped with a warning.
- The system prompt gets a `skills` section, after `environment` and before `append`, listing name and description. The entries are capped at 8,000 characters; skills past the cap stay loadable.
- A `skill` tool returns the `SKILL.md` body, the skill folder and up to 20 file paths. It reads the file again on each call and refuses a file over 100 KiB or one that is not a regular file; Scan skips such a file with a warning. It is registered only when an enabled skill exists. Subagents get the list and the tool.
- The guard allows the `skill` tool in every mode, headless included, right after the config-write check. Writes to both skill folders, and to the resolved folder of each skill found (so a symlinked skill is covered at its target), always prompt, like `.gohome`. `SetConfigDirs` resolves each folder like a write target, so a folder that does not exist yet still matches under a symlinked parent.
- A user message whose first word is `/<skill-name>` gets the skill text as a marked block before the typed text (`agent.addUserMessage`), for new messages, steers and headless prompts. A skill that cannot be loaded gives a notice and the message is sent as typed. Built-in commands win.
- `/skills` shows the skills found, their source and state, and the scan warnings. A resumed session shows a skill block as one line.
- Settings: `skills.enabled` (default `true`), `skills.reattachOnCompact` (default `false`), `skills.disabled` (list). With re-attach on, compaction adds the skills loaded in the summarized messages to the summary message: the latest copy of each, most recent first, 5,000 tokens per skill and 25,000 in total, skipping skills still in the kept messages.

### Consequences

- A skill written for another harness that uses `.agents/skills` works in gohome without changes. Skills in `.claude/skills` need a symlink.
- Every request carries the skills list, about 50 to 100 tokens per skill.
- Adding a skill or changing its name or description needs a restart. An edited body applies at once.
- With re-attach off, a skill summarized away is gone until the model loads it again.
- The binary grows by about 341 KB for the YAML library.

---

## ADR-027: A cancelled run is recorded in the history

- Date: 2026-12-19
- Status: Implemented (PR #101, follow-up 69). Amended by ADR-029 (a TUI cancel before any tool runs)
- Follows the rule of ADR-010: gohome does not send a prompt again by mistake.

### Context

- A cancel (Esc Esc, Ctrl+C, `/cancel`) left the history with no assistant message after the user's request. The text streamed before the cancel was shown, but not kept.
- The next user message was joined to the unanswered one (`joinUserMessages`), so the model got both requests in one message and often answered the cancelled one again. Seen in the 2026-12-15 live test as a long essay after a short question.
- A failed run already adds a `[Run failed]` reply (`markRunFailed`) for the same reason.

### Decision

- When a run ends by cancel and the history does not end with an assistant message, the agent adds one (`markCancelled`): the text streamed so far, then `[Cancelled by the user]`. Partial thinking and partial tool calls are dropped. The message is saved to the session file with stop reason `cancelled`.
- This covers a cancel during the reply, during the tool calls (after the tool results), during the pre-turn compaction and while images are attached. A cancel after the reply ended adds nothing.
- Subagents follow the same rule in their own history.
- Added 2026-12-25: a reply is empty when it has no tool call and no text other than white space. The run ends as usual, and a notice says that the reply was empty, unless the stop reason already has a notice, such as the output token limit. A parent whose subagent ends this way gets `(no text reply)`, never an older text of the subagent. If the reply has no content at all, not even thinking, an assistant message `[Empty reply]` is saved with the stop reason of the server, for the same reason as above: the next message is not joined to the unanswered one. Any content that did arrive is saved as it is, without the marker.
- Added 2026-12-25: a server can refuse blank text in every later request, so the wire adapters do not send a text block of only white space, for any role. A reply left with no text and no tool call (blank, or only thinking) is sent as `[Empty reply]`, after its thinking blocks on the Anthropic wire. A user message with nothing left is sent as `[Empty message]`, so that the roles still alternate. The history and the session file keep what arrived. A tool result keeps its text, also when it is empty.
- Added 2026-12-26: a reply that fails partway, such as when the server goes away, is not kept. The history and the session file get only `[Run failed]` with the error, also when text was already on the screen. Only a cancel keeps the partial text.

### Consequences

- The model sees that the earlier request was cancelled and answers only the new message. It can still pick the cancelled task up if the user asks.
- A resumed session shows the cancelled reply with the marker.
- `/compact` is not a reply and is not marked.

---

## ADR-028: `/config` edits settings in the TUI and applies them live where safe

- Date: 2026-12-21
- Status: Implemented (PR #103)
- Goal: `docs/GOAL.md` goal 1 (core client)
- Supersedes in part: ADR-020 (changes after a `/config` save apply on restart).

### Context

- A settings change needed a restart. A model added to the file was not in `/model` until then.
- `/config` was a read-only summary. Editing meant `$EDITOR` on the raw file, or the wizard (global file only, one model at a time).
- Global and project settings were edited in different ways, and the summary did not show which file set a value.

### Decision

- **Editor:** `/config` opens a full-screen editor for one file at a time. Tab switches between Global and Project.
- **Field table:** `internal/config` has one table with a row per setting: JSON path, kind, default, live or restart, a check, and an optional "only used when" rule. A test fails when a `Settings` or `ModelConfig` JSON field has no row.
- **Raw JSON object:** the editor works on the file as a JSON object (`config.ReadObject`). Unset means the key is absent. Unknown keys are kept. Key order can change (ADR-007).
- **Grey rule:** a grey row is not set in this file. It shows the inherited value and `(global)` or `(default)`. Enter on it starts from that value. Del removes the key from this file.
- **Checks:** a value is checked as you type, and Enter is refused while it is invalid. Warnings never block: `apiKeyEnv` names an unset variable, and `contextWindow` is below 128k (ADR-025).
  - Added 2026-12-25: loading the settings runs the same check on each value that is set (`Settings.checkFields`), so there is one list of rules for the editor and for a file edited by hand. A `0` or `""` that means the default is not checked. `defaultModel` and `autoMode.model` have their own checks, because `--model` or the other file can supply the model. A wrong value is a load error, so ADR-020 repairs it.
- **Text fields (added 2026-12-25):** the editor and the setup wizard share one input line (`lineInput`). A paste becomes one line, control characters show as text, and the end of a long value stays in view. Names, values and paths from the files show the same way everywhere in the editor, with a line break as `\n`, because a project file comes with a cloned repo. Opening such a value and accepting it without an edit does not change it; after an edit, the text on the screen is saved. An API key shows as dots only, and a pasted key loses spaces and characters that cannot be seen.
- **External fields:** lists, maps and long text (`headers`, `skills.disabled`, `systemPrompt`, `autoCompactPrompt`) show a one-line summary and are edited in `$EDITOR` with Ctrl+E (or Enter on the row). Ctrl+E on a plain row opens the whole file.
- **Model configs:** add, rename and delete in the editor. Rename updates `defaultModel` and `autoMode.model` in the same file. A delete is refused on save while either still names the model. Changing `wire` removes the keys the new wire does not use, and the save dialog lists them.
- **Save:** Ctrl+S, or Esc with unsaved edits, opens a dialog that lists each change per file, then what applies now and what needs a restart. Before any write, both objects are checked together (`config.CheckObjects`, the same check as the wizard, plus the `defaultModel` check). The global object is also checked alone (`config.CheckGlobal`, as startup's `globalBroken` does), since the global file loads in every folder; the error names the file at fault. A project file skipped at startup with no edits is left out of the check. If the check fails, nothing is written.
- **Changed on disk (added 2026-12-25):** before a save, both files are read again and compared byte by byte with what the editor read. If one was changed, deleted or created, or cannot be read, nothing is written. The dialog says which file, and that `r` reads both files again and drops the unsaved edits. Esc goes back to the edits, and the next save is refused again until the reload. There is no merge: it takes much code for a rare moment, and a wrong merge can put an API key next to the URL of another server. Until the reload the dialog lists the edits, so the user can see what to enter again. A change in the very short time between this check and the write is not seen. The wizard reads the global file when it saves, so it has no such check.
- **The list of changes (added 2026-12-25):** a list that does not fit scrolls with PgUp and PgDn, and says how many changes are hidden. Messages stay on the screen. When even they do not fit, they scroll with the list. The buttons always stay.
- **Write order:** global first, then project. If the project write fails after the global write, settings still reload and the notice says `Global settings saved; project file not written: <err>.`
- **Reload:** after a save, `ReloadSettings` (`cmd/gohome.reloadSettings`) loads the settings again. It swaps what `/model` and the TUI read.
- **Client:** it rebuilds the active client when that model's config or the global retry changed. If the rebuild fails, the old client stays and the notice says so. If the active model was deleted, the client stays and the notice says to pick another with `/model`.
- **Classifier client:** (added 2026-12-25) `autoMode` needs a restart, but the model config that `autoMode.model` named at startup does not. When that entry or the global retry changed, the reload builds the classifier client again. If this fails, the old client is not kept: auto mode has no classifier, each call it would judge goes to the prompt, and the notice says why. If the entry is gone, the client stays until the restart, as for the active model. With no `autoMode.model`, the classifier always uses the client of the active model.
- **Defaults:** a changed `defaultModel` does not switch the running session. Changed 2026-12-25: `/model` marks the active model as `(current)`, whatever `defaultModel` says, also after `--model`. After a rename or a delete of the active model in `/config`, no entry is marked, because the session still uses the old config.
- **Restart-only fields:** they are compared with the settings from startup, so a restart-only change never looks applied.
- **Notice:** one line: `Settings saved and applied.` or `Settings saved. After restart: <fields>.` A save that writes a project file skipped at startup says `Project file changes apply after restart (it was skipped at startup).` A reload after a Ctrl+E hand edit that fails says `Settings not reloaded: <err>`.
- **Wizard and Ctrl+E:** the "Run setup wizard" row and Ctrl+E ask `Discard unsaved changes and …? y/n` when there are unsaved edits.
- **After the wizard or the editor:** both files are read again and the settings reload, also when `$EDITOR` ends with an error, because it may have saved before that.
- **Low windows (added 2026-12-25):** the editor and the setup wizard get their height on every frame, from the room that is left. The editor gives up the notes at the bottom first, then keys, the lines at the top and the rules, so the selected row or button is always in view. The wizard shortens the summary first, then the banner of a repair, and `…` marks each cut. Save, Cancel and the error of a step stay.
- **Broken files:** a broken file shows its error on its tab, and only Ctrl+E works there. A project file skipped at startup shows a banner. It stays skipped until restart.
- **Global tab:** ←→ on `defaultModel` and `autoMode.model` cycle only the global file's models, and `required` and `incomplete` count only the global file. Project cycles and counts both files.
- The read-only overlay and `config.LoadAnnotated` are removed.

| Applies live | Needs restart (`⟳`) |
|---|---|
| `modelConfig` (add, edit, rename, delete) | `shellTimeoutMs`, `maxShellTimeoutMs`, `shellAllowCdOutsideProject` |
| `defaultModel` | `autoCompact*` |
| `retry` (global and per model) | `webSearch` |
| `theme` | `autoMode` |
| `contextWarnPct`, `contextCritPct`, `renderThrottleMs` | `systemPrompt` (a mid-session change also loses the prompt cache) |
| `cacheSudoPassword` | `skills` |

### Consequences

- Most changes apply at once. A restart-only change is marked `⟳` in the editor and named in the notice after save.
- Each new setting needs one row in the field table.
- Files are not watched. An outside edit is picked up when the editor is opened, when Ctrl+E returns, or with `r` when a save finds it.
- The setup wizard stays for first run and for repair (ADR-020).

---

## ADR-029: A TUI cancel before any tool runs removes the request

- Date: 2026-12-22
- Status: Implemented (PR #104)
- Amends ADR-027.

### Context

- ADR-027 keeps a cancelled request in the history with `[Cancelled by the user]`, even when nothing happened outside the conversation. A user who cancels to fix a typo then has the wrong message and a marker in the history, and must type the message again.

### Decision

- A cancelled run is removed (`cutRun`) when all of these hold. Otherwise ADR-027 applies unchanged.
  - The TUI cancelled it (Esc Esc, Ctrl+C, `/cancel`). The cancel cause is `agent.ErrUserCancel`, which only `inputLoop` sends: for the run that is going, and in `runOnce` for an input that was cancelled before it started.
  - No tool ran in the run. A call that was skipped, denied or still waiting for approval did not run.
  - No compaction ran in the run.
  - No steer was delivered in the run. A message typed in an approval prompt counts as one.
- The agent decides, not the TUI: only the agent knows for sure whether a tool started.
- The history and the session file are cut back to their length before the user message. There is no new session event, so loading a session does not change.
- Added 2026-12-25: a model switch made during the run stays. The cut removes its `model_change` line, so the line is written again after the cut when the model differs from the one before the message.
- The agent sends `rewound` with the message text. The TUI removes the message and everything after it from the chat, and puts the text back into the editor.
- Headless mode is unchanged: its cancel has another cause, so the prompt stays recorded.
- Subagents are unchanged: their parent already ran the `subagent` tool.

### Consequences

- The chat and the session file look as if the message was never sent. The model does not see it.
- The partial reply is lost with the message.
- If another gohome process wrote to the same session file during the run, the file is not cut, so its lines are not lost. The removed message then shows again on resume.
- Image copies saved for the message stay next to the session file. Nothing points at them.
- Ctrl+C twice quits: the first press can already have removed the message, and the editor text is not saved.
- Changed 2026-12-24: in control mode a `cancel` line also removes a cancelled run, under the same conditions (ADR-032).
- Changed 2026-12-25: a TUI cancel belongs to one input (`UserInput.Cancel`), not to the run that happens to be going. An input that is cancelled before the input loop takes it starts as a cancelled run: no request is sent, and the message goes back into the editor. A cancel that comes just after a run ended does not reach the next message.
- Changed 2026-12-25: the TUI has one run state: idle, running or stopping. It sends one input at a time. A message sent while a cancelled run is still stopping waits in the queue until that run is done, and a second cancel puts it back into the editor.

---

## ADR-030: The model asks questions with a `question` tool, on a path beside approvals

- Date: 2026-12-22
- Status: Implemented (PR #107)
- Goal: `docs/GOAL.md` goal 4 (slow local models)
- Extends ADR-008 (headless policies) and ADR-009 (deny and stop).
- Design: `docs/superpowers/specs/2026-12-22-question-tool-design.md`

### Context

- The model could only ask by ending its turn. With a slow local model, a wrong guess or an extra round trip is expensive.
- Approval prompts already block a run until the user answers, also for subagents.

### Decision

- A `question` tool takes 1 to 4 questions, each with up to 6 options or text only. One call for all questions saves round trips.
- The tool calls `tools.Asker` and blocks. It does not go through `guard.ApprovalRequest`, so the approval types stay about safety.
- The guard always allows the tool, in every mode. Yolo skips approvals, not questions.
- The tool is registered only when there is a user to ask: the TUI, and `--prompt -` with `--approve=ask`. In other headless runs the model never sees it.
- Esc or one Ctrl+C dismisses the questions and ends the run like Deny and stop. In a subagent only the child stops. The tool returns `tools.ErrStopRun`, which `dispatchTool` turns into a `DeniedError`.
- A question left without an answer is sent as such, and the model is told to use its own judgement.
- Approvals and questions share one queue in the TUI, and show in any view and over the help and tokens overlays.

### Consequences

- There are two kinds of blocking prompt to keep in step (queue, Ctrl+C, paste, cancel).
- A question counts as a tool that ran, so ADR-029 does not remove a run after one.
- Answers are saved in the session file. The tool description tells the model not to ask for secrets, but nothing enforces it.
- Keys typed for the editor can answer a prompt by accident (follow-up 76).
- Changed 2026-12-24: control mode registers the `question` tool too, in every approval mode (ADR-032).

---

## ADR-031: Background runs park at approvals, and a viewer takes over

- Date: 2026-12-23
- Status: Implemented (PR #106). Amended by ADR-033 (Ctrl+C at a parked call, early keys in a normal run)
- Goal: `docs/GOAL.md` goal 1 (core client)
- Adds to ADR-014 (no way back to a running session). Amends ADR-024 (`SwapTarget` carries the lock). Design: `docs/superpowers/specs/2026-12-23-background-runs-design.md`.

### Context

- gohome runs in a plain terminal over SSH, often with no tmux. A lost connection sends SIGHUP, which killed gohome in the middle of a run.
- The user also wants to leave on purpose, and to watch the run, or step back into the session, from another terminal on the same host.
- A run must never use an approval the user did not give. A call that needs approval has to wait for the user, or follow a policy the user chose.

### Decision

- **Session lock:** every gohome process that writes a session file holds `<id>.lock` next to `<id>.jsonl`. The lock is an OS file lock (flock, or LockFileEx on Windows), so it frees itself when the process dies. The text in the file (pid, mode `foreground` or `background`, policy, time) is only for display. The file stays on disk after a release and is harmless. The TUI, `--resume`, `--session`, `/new`, `/resume` and headless mode all take the lock before they open the file.
- **Who owns the lock:** `SessionState` holds it next to the writer. `SwapTarget` carries it, and a swap hands it over. The old lock is released after the old writer is closed.
- **Parked event:** a run that stops at a call that needs approval writes `parked` with the tool_use ID (and the child ID when a subagent parked) and ends. The gohome process then shuts down and exits (`session_end` reason `parked`): nothing runs while a session is parked, and only the session file waits. The parked call and the calls after it in the same reply get no result. A subagent writes its own `parked` event, then the parent writes one for its `subagent` call.
- **Load rule:** a `parked` event is pending until a later user message, assistant message, tool result, approval or compaction line. Any of them clears it, an approval line too: a call that was allowed just before a crash may have run, so it is never offered again. A pending park keeps its calls open, with no `skipped` result, and sets `Session.Parked`. If the ID is not a call of the last reply, the session is not parked.
- **Hangup:** after the TUI program has ended, a SIGHUP, or a lost terminal, with a run active sends the session to the background. The policy is `park`, or `yolo` when yolo mode is on. Nobody can answer a prompt, so yolo means the user already agreed. With no run active, gohome shuts down as usual. A SIGINT or SIGTERM never goes to the background.
- **Ctrl+Z and `/background`:** a menu opens over the plain session view, with a run active. The policies: park, carry on with deny, carry on with auto, carry on with yolo, or back. Deny is greyed out while yolo or auto is on. The deny, auto and yolo policies decide as the headless policies do (`headless.Decide`), so the TUI and headless mode share the rules. Writes to config or skill folders and a missing sudo password are refused under them. A cached sudo password is used by the background run, also under park: a call that is already allowed and only needs the password runs.
- **Approvals while the menu is open:** the menu opens only during a run, which is when approval requests arrive, and its keys mean something else in the prompt: `1` or Enter is Park in the menu and allow in the prompt. So a request that arrives while the menu is open is held back, and a line above the chat says that a tool call is waiting. A picked policy leaves it unanswered, and the policy decides it. Going back to the session, or a detach that fails, shows the prompt. Ctrl+C cancels the run, denies the held requests and closes the menu. The end of the run drops them. For one second after the menu closes no prompt takes an answer, and the same after Ctrl+Z at an open prompt, where the menu does not open: the next key can be meant for the menu.
- **Questions (ADR-030):** a `question` call that nobody can answer follows the same policies. Under park the run parks at the call (`tools.ErrParked`), also in a subagent, and the question is asked again on resume. Under deny, auto and yolo it gets no answer, and the model is told to use its own judgement: these policies mean that the run carries on. A question is held back while the menu is open, and drops early input, as an approval prompt does. An answer given before the detach still counts.
- **Auto mode and park:** if the guard is in auto mode when the session parks, the classifier still runs. A rejection or a classifier failure reaches the frontend, which parks.
- **No screen:** the frontend is detached (`Frontend.Detach`) without cancelling the agent. After the program has ended, stdio goes to the null device, and the old terminal is free. SIGHUP and SIGTSTP are caught and dropped, not ignored, because child processes would inherit an ignored signal. SIGINT and SIGTERM still cancel the run in the usual way, then gohome exits.
- **Cancel wins:** a cancel that arrives while a call parks ends the run as a cancel, and the call gets the cancel result.
- **Queued messages:** when the run ends in any way other than parking, the messages queued before the detach are delivered as one message, joined with newlines as in the TUI, so the model sees a correction before it acts on the message it corrects. A steer the run did not read is delivered before them, as its own message. When the run parks, they are dropped.
- **Resuming a parked session:** it is a normal run started by the TUI, at startup and after `/resume` (`Agent.ResumeParked`). It shows the approval prompt again, goes through the guard as usual, and carries on from that call. Nothing is sent to the model again (ADR-010). The prompt that is shown again takes no answer but Ctrl+C for one second, whether the session was opened with `--resume`, `--session` or `/resume`, or by a take-over: a repeated Enter, or a key typed for the viewer, must not approve the call. A prompt in a normal run has no such wait. In a subagent, the child carries on first and its result becomes the result of the parent's `subagent` call. If a parked subagent cannot be resumed, the parent's call gets an error result.
- **Viewer:** `--resume` or `--session` on a session that a background process runs opens a read-only viewer. It polls the lock and the session files every second and loads them without the `skipped` repair while the run is live. It shows a panel in place of the editor: running, stopping, parked, finished or lost. Two keys: `s` stops the run, `q` quits. Each asks for confirmation first. Stop checks the lock again and then sends SIGINT to the pid in it. Quit leaves the run going.
- **Take-over:** when the run parks, finishes, or the lock is free (`lost`: the process died, with the usual repair), the viewer ends and the same process opens the session as a normal resume. A take-over waits for an open confirmation.
- **Other windows:** `/resume` marks a session another process holds and does not open or delete it. When that process runs in the background, the message says how to watch it. Headless mode takes the lock too. It refuses a locked session and a parked session with exit code 1; it never parks (ADR-008).
- **logind:** on Linux the TUI shows one notice at startup when the process is in a login session scope and logind has `KillUserProcesses=yes`.
- **Windows:** not supported yet. With no run active, Ctrl+Z shows `Nothing is running`. During a run the menu opens, and after a policy is picked a notice says that background runs are not supported on Windows yet; the session stays in the TUI. The lock works there.

### Why this is not the split ADR-014 rejects

- There is one process per session, and one writer for its file. No agent runs in a daemon with a client in front of it.
- The viewer is a second gohome that reads files and sends one signal. There is no socket, no protocol and no state shared between the two processes besides the session file, the lock file and SIGINT.
- ADR-014 listed races, channel stalls and Ctrl+C hangs from the JSON-RPC split. None of that is here: the viewer cannot send input, so there is nothing to keep in step.

### Consequences

- After Ctrl+Z, the shell prompt does not come back, because Go cannot fork a running process. The old terminal shows the pid, how to stop the run and how to watch it, and is safe to close. In it, Ctrl+C stops the run cleanly, Ctrl+\ kills it and Ctrl+Z does nothing.
- On Linux, logging out can still end gohome. With `KillUserProcesses=yes` the user needs `loginctl enable-linger` and `systemd-run --user --scope gohome`.
- The viewer cannot type, steer or answer approvals. Control comes only when the run parks or ends, or after a stop.
- Streamed text is not saved, so the viewer shows whole messages.
- After a take-over the `edit` tool's read state is gone, so the model reads a file again before it edits it. Settings and the model come from the current files. Yolo and auto toggles of the background run are not carried over.
- Stale `.lock` files stay next to the session files.
- A parked session has no process. The viewer sees a parked run only in the short time between the `parked` event and the exit of the process.
- Windows background runs are open work (`docs/FOLLOWUP_TASKS.md`).
- Changed 2026-12-24: control mode differs: it parks and opens parked sessions, SIGTERM parks an open prompt, a detached run parks at prompts that a TUI yolo run refuses or leaves unanswered, and an unread steer of a detached run starts no run (ADR-032).

---

## ADR-032: Headless control mode, so another program can run a session

- Date: 2026-12-24
- Status: Implemented (PR #108)
- Goal: `docs/GOAL.md` goal 2 (CLI invocation)
- Amends ADR-008, ADR-029, ADR-030 and ADR-031. Answers ADR-014 (no daemon or client/server split without a new ADR). Design: `docs/superpowers/plans/2026-12-23-headless-control.md`.

### Context

- Another program needs to run a full session without the TUI: send, steer, stop, answer approvals and questions, and read saved sessions. The first one is GoMii, a separate web app for phones.
- `--prompt -` (ADR-008) is not enough for this. It reads stdin during a run only while it waits for an answer to a prompt, so the caller cannot steer, and has no line that cancels a working run. It also refuses a parked session.

### Decision

- **`--control`:** runs one session over JSONL on stdin and stdout, and reads stdin all the time, also during a run. Its frontend is new, in `internal/control`, and `--prompt -` keeps its behaviour and tests, because scripts may depend on them. The protocol has a version and is written down in `docs/CONTROL.md`.
- **Session commands:** one-shot flags list, show, stop and delete sessions. gohome gets no server and no listening socket.
- **One process per session,** as in ADR-031. A new session, a resume, or a change of model, project or settings is a restart with other flags. Starting is cheap: about 30 ms, 50 ms with a 5 MB session, and 21 MB of memory when idle.
- **No message queue:** the caller queues. A `user_message` during a run is refused.
- **Approvals:** besides allow, deny and deny and stop, the caller can allow always, which saves a whitelist rule, and deny with a message for the model. In auto mode, a call the classifier does not allow is asked of the caller, not refused.
- **Cancel:** a `cancel` line counts as a user cancel, so ADR-029 removes the run under the same conditions.
- **Questions:** the `question` tool is registered in every mode, because the caller can answer.
- **Caller gone** (`exit`, a closed stdin or a crash, which all do the same): with no run, gohome exits. An open prompt parks. An active run goes on without a caller and parks at the first approval or question, and another gohome can watch it (ADR-031). Restarting the caller loses nothing, as long as the restart does not signal gohome too. Under systemd the default `KillMode=control-group` sends SIGTERM to every process of the service, which cancels an active run; `docs/CONTROL.md` says how to avoid it. A steer still unread when a detached run ends starts no new run.
- **It parks in yolo mode too.** Yolo still asks for writes to config or skill folders, for sudo without a password, and for the `question` tool. One rule for all modes, and the user can still answer later.
- **Signals:** SIGTERM parks an open prompt and exits 0. It leaves a run that is already parking alone, also with exit 0. Otherwise it cancels the run, if there is one. SIGINT always cancels the run. Exit code 130 means that a signal ended the process, by a cancel or while idle.
- **SIGHUP and SIGPIPE are caught and dropped.** Both can come when the caller goes away, and each would end the process before the run can go on or park. The closed stdin already says that the caller is gone. They are caught, not ignored, because an ignored signal stays ignored in every program that gohome starts.
- **Not on Windows:** `--control` exits 1 there with a message.

### What changes from earlier records

- **ADR-008:** `--prompt` keeps its rules. The added approval answers and the auto mode fallback are for control mode only.
- **ADR-029:** only the TUI removed a cancelled run. A `cancel` line of control mode does it too.
- **ADR-030:** the tool was registered only in the TUI and in `--prompt -` with `--approve=ask`. Control mode registers it in every mode.
- **ADR-031,** four differences:
  - Headless mode never parks and refuses a parked session. Control mode parks, and opens parked sessions.
  - SIGTERM cancels the run in ADR-031. In control mode it parks an open prompt first.
  - A TUI background run under yolo refuses a config write or a sudo call without a password, and leaves a question unanswered. A detached control run parks at all three.
  - A steer still unread when a detached run ends is written as `steer_returned` and starts no run. In ADR-031 it is delivered as its own message.

### Why this is not the split ADR-014 rejects

- The old daemon made a new frontend for each connection and made the TUI its client. Here the TUI is not involved, there is no socket, and one frontend lives as long as the process.
- There is no reconnecting: once the caller is gone, no other caller takes control of that process. It can be watched and stopped, and the session can be opened when it ends.
- The protocol runs over the pipes of a child process, so it needs no Unix socket, which broke Windows before.

### Consequences

- There is a second headless frontend and a protocol that callers depend on, so a change to it has to respect its version.
- The caller must always read stdout. If it stops, the agent blocks when the pipe is full.
- A caller that wants a session's earlier model has to pass `--model`; a resume does not restore it, as with `--session` today.
- Settings cannot be edited through control mode, because that would put API keys and safety rules on the network path of the caller.

---

## ADR-033: Prompts wait while the user types, a parked call can wait longer, and images stay on after other errors

- Date: 2026-12-24
- Status: Implemented (PR #109)
- Amends ADR-022 (rejected images) and ADR-031 (prompts, session lock). Closes follow-ups 50, 53, 76, 80, 82 and 83.

### Context

- An approval or question prompt took keys as soon as it opened. A user who was typing in the editor could answer it by accident.
- Ctrl+C at a parked call that was shown again denied it. Only closing the terminal left it waiting.
- `--resume` failed when an idle gohome was open in the same folder, because its blank session was the newest one.
- Any 4xx error, such as a bad key, turned images off for the rest of the session.

### Decision

- **Early keys:** when a key or a paste arrived less than one second before a prompt opens, the prompt drops all input but Ctrl+C for one second. Otherwise it takes keys at once. A key that answers one prompt does not count for the next. The status line says when a key was dropped.
- **Not now:** Ctrl+C at the prompt of the call a resumed session waited at leaves it parked and quits. Nothing answers the call. This also works for a question and for a call inside a subagent, and in yolo mode. At any other prompt Ctrl+C denies, as before.
- **`--resume`:** a session with no messages that another process holds is skipped. A session with messages that is open elsewhere is still an error, so that an older session is not opened by surprise.
- **No file locks:** where the file system has none, gohome still exits, with an error that names the folder and the cause. Running without a lock was rejected: two processes could write one session file.
- **Lock host:** the lock file names the host. The viewer does not send a signal for a lock from another host or container, because the pid belongs to another process here.
- **Rejected images:** 401, 403 and 404 do not start the request without images. Images are turned off only when the server accepts the request without them.
- **An image read twice:** when the model reads an image that is already attached, it is sent again. This is accepted: the model asked for the file, and after a compaction it needs the image again.

### Consequences

- A user who types all the time can still answer a prompt after its first second.
- A server that fails for another reason with a 4xx gets one extra request on each turn while the history has images.

---

## ADR-034: Yolo and auto are separate modes, and yolo keeps two checks

- Date: 2026-12-24
- Status: Implemented (the behaviour is older; this record writes it down)
- Closes follow-up 65.

### Context

- Yolo and auto both let calls run without a prompt, but for different reasons. No record said what each mode still checks.
- The guard stores them as two flags. Follow-up 65 asked whether to make them one value.

### Decision

- **Yolo** means that the user takes the risk: calls run without the whitelist, the classifier or a prompt. Two checks stay:
  - The shell denylist (for example `rm -rf /`) still blocks a call.
  - `write` and `edit` calls into `.gohome` or a skill folder still ask the user, because they can change the rules themselves. Where nobody can answer, they are refused or the run parks, depending on the policy.
- **Auto** means that a classifier decides. The denylist, the config folder check and the whitelist come first. `read` and `subagent` calls skip the classifier. A call that the classifier does not find safe, or cannot judge, goes to the user or to the policy of the run.
  - The classifier gets the fields `path`, `command`, `url` and `query` in full, because they say what a call acts on or sends out. Of any other field longer than 4 KB it gets the first 3 KB and the last 1 KB, so a large file does not make the request large. The mark of the cut stands outside the JSON strings, where the text of a field cannot fake it. The working directory is a JSON string too, because the model can choose its name. The classifier is told that hidden content is a reason for doubt (added 2026-12-25).
- In both modes a sudo command still needs its password, and the `question` tool still asks (ADR-030).
- Only one of the two can be on. Turning one on turns the other off.
- The guard keeps two flags. One value would change nothing for the user, and it would mean a change in safety code.

### Consequences

- Yolo is not a sandbox and not a complete bypass. The denylist catches common mistakes only.

---

## ADR-035: One panel for all prompts, and tabs that show who waits

- Date: 2026-12-24
- Status: Implemented (PR #110)
- Amends ADR-009 (the wording of the options; what they do does not change) and ADR-018 (Left and Right at a prompt).
- Plan: `docs/superpowers/plans/2026-12-24-prompt-panel-and-tabs.md`

### Context

- Approvals and questions had the same yellow box, and sudo and the viewer had others. The command had the same weight as the rest of the text.
- "Deny and steer" and "Deny and continue" did not say what happens next.
- A prompt of a subagent showed its session ID. An edit prompt showed only the path, so the user had to open the subagent's view to see the change.
- The strip did not show which subagent waited for the user.

### Decision

- **One panel** (`internal/tui/panel.go`) draws every prompt: a title line in the colour of its kind, sections, and a key line. Meaning never depends on the colour alone.
- **The options** say what they do, with Allow and Deny side by side. Keys 1 to 5 are the same. Under 70 columns they are one list.
- **A rule for Allow always is never cut.** When it does not fit beside its option, the options become one list, and a very long rule gets its own part that scrolls. The user must see what is saved.
- **Edit and write prompts show the change.** An edit with `replace_all` says "every match", because the diff shows only the first place. When the old text is not in the file, or the edit will fail because the text is there more than once or the file cannot be read, the prompt says so.
- **A prompt hides nothing without saying so.** Control characters show as text, such as `\x1b`, with a warning. Removing them could hide the lines after them. The same holds for characters that cannot be seen, such as a zero-width space (`\u200b`) or a tag character (added 2026-12-25). Joiners and variation selectors stay only where they are normal: in an emoji, after a Han or Mongolian character, between two letters of a script that needs them (a vowel mark may stand before the joiner), and after an Indic virama. A joiner in an unusual place shows as a code, also when it is harmless, and so do the tag characters of a few flag emoji. In the prompt only, each space that is not the ASCII space, and each character that many fonts draw as a blank (U+2800, U+FFFC and four more), shows as a code too, because a shell does not split words at them: with U+00A0 before `#`, the text after it is not a comment. An ideographic space (U+3000) between two Han or Kana characters stays.
- **Cuts and indentation are marked.** Long lines are marked as cut, and `v` shows them wrapped. The indentation of a command stays (added 2026-12-25), because in Python or YAML it decides what runs. When it takes more than half of the width, a mark such as `[204 spaces]` stands in its place, or `[204]` in a narrow window. So the text after it is always on the screen, and two depths never look the same. The user's own messages, thinking blocks and some text of the model in the chat, such as an HTML block, use the same mark for deep indentation. The preview finds the file and the match the same way as the tool (`tools.MatchEdit`, the shell folder of the session).
- **A real line break of a command never looks like a wrapped row (added 2026-12-25).** The column before the text holds `$ ` on the first line, `> ` on each other real line, as a shell shows it, and only spaces on a wrapped row. The text of the command always starts after this column, so it cannot fake a mark. Without this, a command after a long comment looked like the end of the comment.
- **A prompt lists the whole input (added 2026-12-25).** Below the main argument (the command, the path, the task) stands each other key with its name, also a key that the tool does not know and a value that is the default. A call without a known main argument lists all keys. The keys that the called tool knows come first, in a fixed order (`callKeys`), then all others by name, so made-up keys cannot push `system_prompt` away, also not with the name of a key of another tool. At first the prompt shows 4 keys with one line each, marks a cut and counts the rest; `v` shows everything. `old_string`, `new_string` and `content` are left out while the change below shows them. Keys and values come from the model: a key with other characters than letters, digits, `_`, `-` and `.` is in quotes, and the lines after the first of a value or of the main argument are indented. So no text can look like a key of its own.
- **A low window** gives up the blank lines first, then the rule and the change, then text, then the title. The start of the command and the options stay. The other keys of the input become a count beside the command or path, such as `+2 args`, and this count is never dropped. When even these do not fit, the prompt says that the window is too low, and takes no answer but Esc and Ctrl+C. The background menu does the same. When only the warning of the rule does not fit, the words "a risky rule" or "Always, risky" at the option take its place.
- **Tabs** have a second line while a subagent is active, and `!` on each session with a prompt that is not on the screen. The lines "is running" and "more prompt(s) queued" are gone, because the tabs and the title show this. The context warning is no longer hidden behind them.

### Consequences

- An edit prompt reads the file when it opens, as the chat already did. Changed 2026-12-25: the prompt, the chat and the `edit` tool read it with `tools.ReadForEdit`, which takes only a regular file of at most 10 MB. A named pipe or a device blocked the TUI for ever before. The diff can be out of date if the file changes while the prompt is open; `edit` still refuses a file changed since it was read.
- The tabs take one more line of the chat while a subagent is active.
- Text that scripts or tests look for on the screen has changed.

---

## ADR-036: How whitelist patterns are judged

- Date: 2026-12-25
- Status: Implemented (the behaviour is older; this record writes it down)
- Code: `internal/guard/interp.go` (`ValidatePattern`, `hasUnsafeForm`), `internal/guard/compile.go` (`Allows`, `neverMatches`). User view: `docs/APPROVALS.md`.

### Context

- A whitelist rule is a regex. A rule that is too open lets one approval cover commands the user never saw.
- A model can write a command that looks like an allowed one but that bash reads another way, with a brace, a glob, `$'...'` or a quote that is not closed.
- Nothing recorded how a rule and a command are judged. The behaviour had to be read from the code.

### Decision

- **A rule is judged in two ways.** First `ValidatePattern` runs the regex against every known interpreter name, also with each code flag (for example `bash -c x`), and refuses the rule if one matches. Then it takes the literal prefix of each branch, the fixed text at its start, and splits it into words. 
- **A rule that leaves the command word open is refused.** A rule with no fixed first word, or one whose open end could become an interpreter or wrapper name (for example `^ba.*`, `^ba.`, `^py.*` or `^py[a-z]+`), is refused. `^ba` and `^py` are accepted, because a match must end at a word boundary and so allows only a command word `ba` or `py`. So is a rule that names an interpreter or wrapper without pinning what it runs. The same applies after leading `NAME=value` words. Repeats and more than 2 single-character wildcards in a partly known script word count as open.
- **A command is never matched when its form is unsafe.** A command with `$'`, `${`, an unbalanced quote, or an unquoted `{`, `[`, `*` or `?` never matches a rule and gets no suggested pattern, because bash expands these in ways that can hide flags. Shell operators (`;`, `&`, `|`, `<`, `>`, a backtick, `$(`, a newline) also never match.
- A match must end at a word boundary, so `^git status` does not allow `git statusx`.
- A command that never matches is treated as a command with no rule, so the mode decides: yolo allows it, auto asks the classifier and then the user, the normal mode asks the user, and a headless run applies its approval policy (`deny` refuses it).
- **Suggest and match ask one function** (`neverMatches`). A command that no rule can allow gets no suggested pattern, because the saved rule would be wider than the command and the command would still prompt.
- **One list of wrappers and one of shell keywords** (`internal/guard/wrappers.go`) serve the rule checks, the denylist and the sudo check. In the denylist any flag of a wrapper may take one value, so that no value hides a command; the price is that `sudo -n echo rm -rf /` is denied. The sudo check knows which flags take a value, so that `xargs -0 grep sudo` does not ask for a password. A command that starts with a keyword, such as `! cmd`, never matches a rule.
- **A `git` flag before the subcommand must be on a known list.** With an unknown flag it is not clear which word is the subcommand, so the command never matches a rule. `git clone -c` and `--config` (config that can name a program) and `--template` of `clone` and `init` (hooks) never match either.
- **A suggested rule carries its warning** (`PatternWarning`). The TUI shows it before the first choice and not only after an edit; control mode does not send it (follow-up 149). A rule that is one whole command ending in `$` has no warning, because it allows only that command. `xargs` is the exception: it takes arguments from its input.

### Consequences

- A rule such as `^cd x && go test` or `^go test *` is accepted when it is saved, but it never allows anything that matches its text: a command with `&&` or an unquoted `*` never matches any rule. Such a command follows the mode, as said above. In the normal mode, this is why `cd X && cmd` still prompts (follow-up 4).
- The checks read quotes with a scanner, not a shell parser. Follow-up 57 lists where it differs from PowerShell.
- A change to what counts as open or unsafe changes what users approve without seeing. Update `docs/APPROVALS.md` with it.
