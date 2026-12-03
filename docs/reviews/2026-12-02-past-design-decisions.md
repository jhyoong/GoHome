# Past design decisions inferred from the code

Date: 2026-12-02
Commit: 10e37bf (main)
Method: five subagents each read one area in full and listed the decisions they could infer from it. They noted where each decision is, the likely reason, how it fits docs/GOAL.md, and a recommendation. The items marked "verified" in the priority list were also checked by hand against the source.

Recommendation labels:
- **Keep**: fits the goals, no change needed.
- **Revisit**: a choice that should be reconsidered against the goals. It may need a decision from you.
- **Refactor**: the intent is fine, but the code is duplicated, dead, or in the wrong place.

ADR coverage: only ADR-001 to ADR-003 (subagent linking and steering) exist. Every other decision below is unrecorded. Item IDs are local to each section (for example "1.D2" means section 1, item D2).

---

## Priority summary

### P1. Security and data loss

| # | Item | Where | Goal |
|---|------|-------|------|
| 1 | The setup wizard overwrites the whole global `settings.json` (and `denylist.json`) when run from `/config`. Verified. | 4.10.1 | 7 |
| 2 | `--config` prints literal API keys to stdout. Verified. | 5.A6 | 1 |
| 3 | Project `.gohome/` files are fully trusted. A project denylist replaces the built-in defaults when there is no global file (verified). A project whitelist can allow `.*`. Project settings can redirect `baseURL`, `headers` and `apiKeyEnv`, or turn on sudo caching. | 3.4.1, 2.D1 | 1 |
| 4 | Once `write` or `edit` is whitelisted, the model can rewrite its own whitelist and settings. | 3.4.2 | 1 |
| 5 | Whitelisted interpreters let through any code in their arguments (`bash -c`, `awk`, `find -delete`, `env`). There is a PowerShell `( )` bypass. Suggested patterns for unknown commands are only the first word (`^rm`, `^bash`). | 3.4.3, 3.4.4 | 1 |
| 6 | In auto mode, `read` then `web_search` skips the classifier, which leaves an exfiltration path. | 3.4.7 | 1, 6 |
| 7 | Blank-session cleanup on exit deletes every blank session file in the project, including a second instance's live session. Verified. | 3.5.3 | 7 |

### P2. Slow local LLMs and context management (goals 4 and 7)

| # | Item | Where |
|---|------|-------|
| 8 | The context window defaults to 128k. With no usage from an OpenAI server there is no estimate to fall back on, so compaction may never trigger on local 8k to 32k models. | 2.D2, 2.B7 |
| 9 | Compaction runs only after a turn, shows nothing while it runs, logs failures only, and has no `/compact` command. Auto-compaction is off by default. | 1.B1-B3, 2.D4 |
| 10 | Fixed 5-minute header and idle timeouts. A header timeout is retried and re-sends the whole prompt (worst case about 20 minutes). | 2.A1, 2.A2 |
| 11 | The spinner shows only a phase name: no elapsed time, token count, retry state or compaction state. Tokens per second include prefill time. | 4.4.1, 1.C5 |
| 12 | "Thinking off" does nothing on the OpenAI wire, so the auto classifier can spend its 512 tokens thinking. | 2.B2, 2.C2 |
| 13 | An API key is required even for local endpoints. | 2.B13 |
| 14 | `ContextWindow` is not updated on `/model` or after the wizard, and it is copied into children (TODO item 4). | 1.A7, 5.A10 |

### P3. CLI and headless invocation (goal 2)

| # | Item | Where |
|---|------|-------|
| 15 | Headless mode requires `--yolo`, and the headless frontend approves everything. A script cannot run gohome under a whitelist-only policy. Sudo has no headless path. | 1.D2, 5.A4, 3.1.1 |
| 16 | JSONL mode exits on the first agent error, with exit code 0. It has no cancel or steer input. | 1.D3, 1.D4, 5.A3 |
| 17 | There is no `--resume <id>`, the session ID is not printed, positional arguments are dropped, exit codes are unclear, and a failed resume quietly starts a new session. | 1.D5, 5.A5, 5.A12 |

### P4. CPU and RAM (goal 5)

| # | Item | Where |
|---|------|-------|
| 18 | Every subagent spawn and every `/resume` parses all session files of the project. | 1.A4, 3.5.1 |
| 19 | Full re-renders on every background subagent token and on every 80 ms spinner tick. The streaming reply and open code blocks are parsed again each time. | 4.2.2, 4.2.3, 5.B4, 5.B5 |
| 20 | Timelines, rendered caches and old session views are never trimmed. | 4.2.6 |
| 21 | File search starts a process on every keystroke. The `find` fallback likely fails on Windows. | 5.B10 |
| 22 | Four goroutines and four channels per LLM stream. Replay decodes history that a compaction already replaced. | 2.A5, 3.5.2 |

### P5. Subagents and navigation (goal 3)

| # | Item | Where |
|---|------|-------|
| 23 | The model-supplied `system_prompt` replaces the child's whole base prompt. The child result has no size limit. A child error drops all of the child's work. | 1.A3, 1.A5, 1.A6 |
| 24 | Navigation only cycles through sessions in order. Strip chips are raw IDs. The cursor and scroll position are shared between views. Shadow entries stay "running" after a failure. | 4.3.2-3.4, 4.1.3 |

### P6. Structure and duplication (maintenance)

- `main.go` holds runtime behavior. The headless and TUI paths repeat the agent setup, system prompt and compaction defaults, and the copies have already drifted (5.A1-A3, 1.D1).
- Defaults are applied in about 7 places (2.D8). `Load` and `LoadAnnotated` repeat the merge logic (2.D6).
- `Model` has about 55 fields. The overlays use different placement, height and scroll patterns (4.1.1, 4.8.x).
- The ANSI helpers duplicate `charmbracelet/x/ansi` (5.B6). The two adapter `client.go` files are near copies (2.B1).
- Dead code:
  - `config.DefaultAutoCompactPrompt` (verified)
  - `EventToolCallPartial`
  - `StreamConfig.IdleTimeout`
  - `ProgressSink`/`NullSink`
  - `Result.Details`
  - `SessionState.CWD()`
  - the denylist `sources` map
  - the editor submit path and the `!` border
  - the headless one-shot `AwaitUserInput` branch
  - the unreachable "unknown command" branch
  - `style.Theme.Timeline`
- CI does not run `-race`, does not compile the e2e tests, has no tidy or vulnerability check, and the release workflow does not run tests (5.C3-C6).

### Decisions that need your call

These are design choices, not plain clean-ups:
1. Trust model for project `.gohome/` files: ignore them, add-only, or a one-time trust prompt (P1 #3).
2. Headless approval policy: deny by default with `--approve=yolo|whitelist|auto`, and how sudo works headless (env var or fd password, or NOPASSWD only) (P3 #15).
3. Whether auto-compaction should be on by default, and whether `contextWindow` should be required (P2 #8, #9).
4. Whether a user denial inside a subagent should stop the parent run (1.A6). Record the answer as an ADR.
5. Whether to keep chroma highlighting, or make it optional with a build tag (5.B4).
6. Whether to drop the resume linking tiers 2 and 3 and the Anthropic old-session JSON check, under the no-old-version-compat rule (4.9.1, 2.B5).

---

## 1. Agent loop, subagents, headless

Scope: `gohome/internal/agent/`, `gohome/internal/tools/subagent.go`, `gohome/internal/headless/`, plus the wiring for them in `main.go`. Only three decisions here have ADRs: ADR-001 (subagent link IDs), ADR-002 (child steer channel) and ADR-003 (steer skips the remaining tool calls).

### 1A. Subagents

**A1. One nesting level, enforced twice** -- Keep
- Location: `agent/spawn.go:28-30`, `spawn.go:103`
- Decided: the child has `Depth=1` and its registry has no `subagent` tool. `Spawn` also refuses when the parent depth is 1 or more.
- Goal fit: supports goal 3.

**A2. Subagents run one at a time, inside the parent's tool call** -- Keep (revisit the prompt text)
- Location: `spawn.go:133`, `run.go:102-138`
- Decided: no parallel children. The parent waits for each child.
- Likely reason: simpler state, lower CPU and RAM use, and most local LLM servers handle one request at a time.
- Goal fit: supports goals 4 and 5. The default system prompt in `main.go` says subagents are "for parallel work", which is wrong (TODO item 5).

**A3. The model-supplied `system_prompt` replaces the whole child system prompt** -- Revisit
- Location: `spawn.go:86-89`, `tools/subagent.go:35-42`
- Decided: when given, the child gets only that text. The gohome base instructions and `settings.SystemPrompt` are dropped. When it is left out, the child gets the parent prompt, which still tells it to spawn subagents even though it cannot.
- Goal fit: weakens goals 3 and 4, because small local models write weak system prompts.
- Recommendation: append the model text to a fixed child base prompt. Remove the subagent wording from the child prompt.

**A4. Each spawn reads and parses every session file of the project** -- Refactor
- Location: `spawn.go:40-44` -> `session.ListChildren` -> `listAll` (`session/list.go:85-113`)
- Decided: to avoid child ID collisions after a crash, every spawn reads the whole sessions folder of the project.
- Goal fit: conflicts with goal 5. The cost grows with session history.
- Recommendation: check file names only (`os.ReadDir` plus a match on `<parentID>-sub-N`), or scan once per parent session and cache the result.

**A5. The child result is only its last assistant text, with no size limit** -- Revisit
- Location: `spawn.go:183`, `spawn.go:208-223`
- Decided: there is no size cap. A final message that only has thinking returns an empty string with no error.
- Goal fit: goal 7. One long child reply goes into the parent context whole.
- Recommendation: cap the result size. Return "subagent finished with no text reply" when the text is empty.

**A6. A child error drops all of its work. A child denial does not stop the parent.** -- Revisit
- Location: `spawn.go:178-180`, `tools/subagent.go:60-63`
- Decided: any child error (including `ErrToolDenied`) becomes `"subagent: spawn error: <err>"` with no partial output, and the parent keeps going. A denial in the main session ends the run (`run.go:170-176`).
- Goal fit: goals 3 and 4. A long child run is lost because of one late error.
- Recommendation: return the child's last assistant text together with the error. Decide how a child denial should affect the parent, and record it in an ADR.

**A7. The child copies the parent's compaction config and model settings by value** -- Refactor
- Location: `spawn.go:100-112`
- Decided: `CompactCfg.ContextWindow` keeps its startup value and does not follow `/model` (TODO item 4).
- Recommendation: move `ContextWindow` into `ModelSettings` so that `/model` updates it for the parent and for children.

**A8. The parent session comes from `a.State.Session()`, not from ctx** -- Refactor
- Location: `spawn.go:25`, placeholder fallback at `spawn.go:32-35`
- Decided: `Run` already puts the session into ctx (`run.go:25`), but `Spawn` does not use it. The nil fallback builds a session with an empty ID and cwd `"."`.
- Recommendation: use `tools.SessionFrom(ctx)`. Return an error instead of building a placeholder.

**A9. Stale "ToolUseID left empty for v1" comment, and no link field on `SubagentSpawn`** -- Revisit
- Location: `spawn.go:123-130`, `session/events.go:57-60`
- Recommendation: add `ToolUseID` to `SubagentSpawn` and `SubagentDone`, or fix the comment.

**A10. Child writer errors are ignored** -- Revisit
- Location: `spawn.go:176` (`_ = cw.Close()`)
- Goal fit: goals 3 and 7. A child transcript can be lost without any warning.
- Recommendation: check `cw.Err()` and the close error, and emit a notice the same way `runLoop` does.

**A11. The child end reason is "done" even after an error** -- Revisit
- Location: `spawn.go:150-165`
- Recommendation: add an "error" end reason so the child view can show failure.

**A12. Steering children through an optional `ChildSteerer` interface and wrapper frontends** -- Keep (ADR-002)
- Location: `events.go:75-80`, `spawn.go:94-99`, `spawn.go:137-147`, `spawn.go:187-204`

**A13. `SubagentSpawner` interface lives in `tools`, wired by `RegisterSubagentTool`** -- Keep
- Location: `tools/subagent.go:12-14`, `agent/subagent_wire.go`
- Likely reason: avoids an import cycle.

### 1B. Context management and compaction

**B1. Compaction is checked only after a turn finishes** -- Revisit
- Location: `run.go:53-57`
- Decided: there is no size check before a request is sent. A large tool result can push the next request over the window. A context overflow error does not trigger compaction.
- Goal fit: conflicts with goal 7. Local servers often fail or silently cut the prompt.
- Recommendation: before each `Turn`, estimate the size from the last usage plus the new bytes. Optionally compact once and retry after an overflow error.

**B2. Compaction failures are only logged** -- Revisit (TODO item 3)
- Location: `run.go:54-56`
- Recommendation: emit an `EventNotice` on failure.

**B3. Compaction shows nothing while it runs, and there is no `/compact` command** -- Revisit
- Location: `compact.go:143-161`; slash list at `tui/model_slash.go:18`
- Goal fit: conflicts with goal 4 (the UI looks stuck on slow models) and goal 7 (no user control). `autoCompact` defaults to off.
- Recommendation: emit a "Compacting..." event at the start, and add `/compact`.

**B4. Fixed split: 2-message prefix, last 4 messages kept, the rest summarized** -- Keep (consider a token budget)
- Location: `compact.go:68-113`
- Likely reason: a stable prefix helps prompt caching, and tool pairs are never split.
- Recommendation: base the kept tail on tokens, because 4 messages with big tool results can still be huge.

**B5. The summary is added as a user message, so two user messages can end up next to each other** -- Revisit
- Location: `compact.go:194-204`
- Decided: no adapter merges consecutive messages with the same role.
- Goal fit: goal 4. Some local chat templates reject roles that do not alternate (not verified against a specific server).
- Recommendation: merge the summary into the next user message, or add a role normalization step in one place.

**B6. Display token counts are estimated as bytes / 4** -- Keep (label them as estimates)
- Location: `compact.go:115-124`, `compact.go:206`

**B7. `compactWait` limits retries of rejected summaries** -- Keep
- Location: `compact.go:40-61`, `compact.go:182-192`

**B8. The summary request uses the main model, is never retried, and does not `select` on ctx** -- Revisit
- Location: `compact.go:126-161`
- Recommendation: use the same `select`-on-ctx loop as `Turn`. Consider an optional cheaper compaction model.

**B9. The default compaction prompt exists twice, and one copy is never used** -- Refactor
- Location: `agent/compact.go:273-282` and `config/defaults.go:31` (`DefaultAutoCompactPrompt` is never referenced)

**B10. The trigger counts input, cache and output tokens, with "percentage" and "leftover" modes** -- Keep
- Location: `compact.go:24-36`
- Note: the default mode is set in `main.go` instead of `config/defaults.go`.

### 1C. Agent loop and turns

**C1. Tool calls run in order, steers are checked between calls, and skipped calls get placeholder results** -- Keep (ADR-003)
- Location: `run.go:99-138`, `run.go:202`

**C2. The append-and-persist code for user messages is copied in five places** -- Refactor
- Location: `run.go:78-91`, `run.go:154-168`, `main.go` `runLoop`, two places in the headless path
- Recommendation: add one `appendUserMessage` helper.

**C3. A hardcoded 4096 `max_tokens` fallback that does not match the config default of 16384** -- Refactor
- Location: `turn.go:36-39`, `compact.go:127-130`, comment at `state.go:123`
- Recommendation: use `config.DefaultMaxTokens`.

**C4. Only an "overloaded" stream error that arrives before any content is retried** -- Keep
- Location: `turn.go:84-97`, `turn.go:188-197`
- Note: HTTP status retries are a separate layer in `common/retry.go`.

**C5. Turn time includes prompt processing, so the shown tok/s is too low** -- Revisit
- Location: `turn.go:51`; tok/s at `tui/model_agent.go:164-165`
- Goal fit: goals 4 and 8. On local models, prompt processing takes a large part of the time.
- Recommendation: record the time to the first token, and compute tok/s from the first token on.

**C6. Empty assistant replies are not stored, and the run ends silently** -- Revisit
- Location: `turn.go:218-237`
- Recommendation: emit a notice ("model returned an empty reply").

**C7. A failed run adds a `[Run failed]` assistant message to history** -- Keep
- Location: `run.go:180-194`

**C8. Invalid tool input JSON is replaced with `{}` and returned as an error result** -- Keep
- Location: `turn.go:158-174`, `run.go:123-128`

**C9. A tool panic is recovered and returned as an error result** -- Keep
- Location: `run.go:279-302`

**C10. A plain denial ends the run. A denial with a reason or a steer does not.** -- Keep
- Location: `run.go:249-257`, `run.go:170-176`

**C11. `SessionState` has one mutex, a busy flag and one pending swap slot** -- Keep
- Location: `state.go:14-117`
- Recommendation: add a getter that returns the client and model name under one lock (FOLLOWUP). See A7 for `ContextWindow`.

**C12. One flat `Event` struct, emitted once per token** -- Keep
- Location: `events.go:47-66`, `turn.go:119-135`

**C13. Tool schemas are rebuilt on every turn** -- Keep (the cost is very small)
- Location: `turn.go:44`

### 1D. Headless and CLI

**D1. Agent setup is copied between the headless and TUI paths** -- Refactor
- Location: `main.go:486-527` and `main.go:683-718`
- Decided: the system prompt, the `CompactConfig` defaults and the `Agent` literal are copied in full.
- Recommendation: add one `buildAgent(...)` function. Move the compaction defaults into `config`.

**D2. Headless approval allows everything, `--yolo` is required, and sudo runs without a password** -- Revisit
- Location: `headless/frontend.go:72-74`, `main.go:301-304`, `guard/check.go:78-87`, `shell.go:156`
- Decided: `--prompt` requires `--yolo`. Headless `RequestApproval` returns `AllowOnce`, and is only reached for sudo, which then runs with no password. `--auto` is refused with `--prompt`.
- Goal fit: conflicts with goals 1 and 2. A script cannot call gohome with whitelist-only safety.
- Recommendation: make headless deny by default, and drop the `--yolo` requirement so the whitelist and denylist work on their own. Add a way to pass a sudo password (env var or fd), or deny sudo clearly.

**D3. Interactive JSONL mode exits on the first agent error** -- Revisit
- Location: `main.go:556-565`
- Goal fit: conflicts with goals 2 and 4.
- Recommendation: emit an error event and keep reading stdin.

**D4. Interactive mode has no cancel or steer, and stdout mixes two JSON formats** -- Revisit
- Location: `headless/frontend.go:159-166`, `186-188`, `173-182`
- Recommendation: add `cancel` and `steer` input types with a per-turn ctx. Emit warnings as `EventNotice`.

**D5. A caller cannot pick a session or learn its ID** -- Revisit
- Location: `main.go:41` (`--resume` is a bool for the most recent session only), `main.go:590-598`
- Goal fit: conflicts with goal 2. Parallel callers can resume each other's "most recent" session.
- Recommendation: add `--resume <id>`, print the session ID on stderr, and document the exit codes.

**D6. The one-shot `AwaitUserInput` branch is used only by tests** -- Refactor
- Location: `headless/frontend.go:21-24`, `56-70`

**D7. `--prompt -` requires `--verbose`, but the value is not used** -- Revisit
- Location: `main.go:309-312`, `main.go:477`

**D8. Plain-text mode prints only the main session's final reply** -- Keep
- Location: `headless/frontend.go:96-111`
- Consider: print compaction and token-limit notices to stderr.

**D9. A stdin reader goroutine that can be cancelled** -- Keep
- Location: `headless/frontend.go:115-131`

---

## 2. LLM wire, auto-mode classifier, config

Scope: `gohome/internal/llm/` (factory, common, anthropic, openai), `gohome/internal/autoclass/`, `gohome/internal/config/`. None of these decisions have ADRs. Paths are relative to `gohome/internal/`.

### 2A. Streaming, timeouts and retry (`llm/common`)

**A1. Fixed 5-minute header and idle timeouts, with no total timeout** -- Revisit
- Location: `llm/common/http.go:10-16`, `llm/common/stream.go:97-100`
- Decided: `StreamConfig.IdleTimeout` exists, but no caller sets it, and no setting exposes either value.
- Goal fit: goal 4. A large prefill on slow local hardware can take more than 5 minutes before the first byte.
- Recommendation: add a per-model timeout setting and pass it through `IdleTimeout`, or remove the unused field.

**A2. A header timeout is retried as a connection error, which re-sends the whole prompt** -- Revisit
- Location: `llm/common/retry.go:123-131`, `http.go:21-24`
- Decided: with the default 3 retries, the worst case is about 20 minutes before an error is shown. A single-slot local server may still be working on the request that was given up on.
- Goal fit: conflicts with goals 4 and 5.
- Recommendation: do not retry a header timeout (or retry it once), and show it as "endpoint slow".

**A3. Stream-level retry exists only for Anthropic "overloaded" errors** -- Revisit
- Location: `llm/common/retry.go:99-106`, `llm/anthropic/translate.go:259-271`, `agent/turn.go:188-197`
- Decided: OpenAI in-stream errors, idle timeouts and early stream ends are never retried, even before any content arrives.
- Recommendation: use the same "retry only if nothing was shown yet" rule on both wires.

**A4. The retry schedule cannot be turned off, and its default is written twice** -- Refactor
- Location: `llm/factory.go:17-29`, `config/defaults.go:29`, `agent/turn.go:83-86`
- Decided: an empty or negative value gives the default schedule (250 ms, 1 s, 2 s). `Backoff` returns the shared slice without copying it. This adds to the classifier's 3.5-second wait (FOLLOWUP 73).
- Recommendation: allow an explicit "no retries", give the classifier its own short schedule, and keep the default logic in one place.

**A5. Four goroutines and four channels for each stream** -- Refactor
- Location: `llm/common/sse.go:55-56`, `llm/anthropic/sse.go`, `llm/openai/sse.go`, `translateEvents` in both adapters, `common/stream.go:130-156`
- Decided: the per-wire `sse.go` adapters only reshape frames. They were left over when the parser moved into `common`.
- Goal fit: small cost against goal 5.
- Recommendation: have `translateEvents` read `common.SSEFrame` directly and delete both adapters. This also fixes A6.

**A6. The Anthropic adapter turns read errors into strings, so `errors.Is(ErrStreamIdle)` stops working** -- Refactor
- Location: `llm/anthropic/sse.go:23-24`, `translate.go:120-122, 270`

**A7. Retry-After is honored up to 60 s, and status 409 and every 5xx are retried** -- Keep
- Location: `llm/common/retry.go:14-15, 64-97, 137-141`
- Consider: stop retrying 501, and retry 500 at most once (local servers return fixed template errors as 500).

**A8. Error bodies are capped at 64 KB and shown as-is** -- Keep the cap, and shorten the text shown in the UI
- Location: `llm/common/retry.go:17-18`, `stream.go:117-121`

**A9. The idle watchdog pauses while the consumer is slow** -- Keep
- Location: `llm/common/stream.go:36-83, 146-153`

**A10. The SSE parser has a 1 MB line limit and accepts CR, LF and CRLF line endings** -- Keep
- Location: `llm/common/sse.go:20-48, 60-62`

**A11. Stop reasons keep their raw wire values** -- Keep for now
- Location: `llm/common/types.go:43-58`

**A12. `EventToolCallPartial` is never emitted** -- Refactor (delete it or build it)
- Location: `llm/common/types.go:64`

### 2B. Wire adapters

**B1. The two adapters' `client.go` files are near copies** -- Refactor (low priority)
- Location: `llm/anthropic/client.go:17-78`, `llm/openai/client.go:15-76`

**B2. The OpenAI wire ignores the `thinking` mode** -- Revisit
- Location: `llm/openai/request.go:84-135`, `config/thinking.go:31-37`
- Decided: "off", "adaptive" and "budget" all send the same request. Only `reasoningEffort` is passed. The classifier's `ThinkingModeOff` has no effect on this wire.
- Goal fit: conflicts with goal 4. Local reasoning models (Qwen3 and similar) cannot be told to stop thinking.
- Recommendation: map "off" to a server-specific opt-in flag (for example `chat_template_kwargs.enable_thinking=false`), or document that thinking is Anthropic only.

**B3. The OpenAI wire drops reasoning from past assistant turns** -- Revisit
- Location: `llm/openai/request.go:169-171`
- Consider: an opt-in setting that sends `reasoning_content` back.

**B4. The OpenAI wire drops the `IsError` flag on tool results** -- Revisit
- Location: `llm/openai/request.go:207-222`
- Recommendation: add an `Error:` prefix to the content when the result is an error.

**B5. The invalid tool-JSON check only exists on the Anthropic wire, for "older version" sessions** -- Refactor
- Location: `llm/anthropic/request.go:198-206`, `llm/openai/request.go:172-176`, `agent/turn.go:160-166`
- Decided: the agent already cleans tool input. This is compatibility code for old versions, which the project does not want.

**B6. OpenAI tool calls without an `id` are not given one** -- Revisit
- Location: `llm/openai/translate.go:270-285`
- Goal fit: goal 4. Some local servers leave out the ID, which breaks result matching and ADR-001 linking.
- Recommendation: create an ID when it is missing.

**B7. OpenAI usage depends on `include_usage`, with no estimate to fall back on** -- Revisit
- Location: `llm/openai/request.go:65-68, 121-123`, `translate.go:40-44, 217-225`
- Goal fit: conflicts with goal 7. With no usage, the token bar does not move and compaction never fires.
- Recommendation: fall back to an estimate (bytes / 4).

**B8. OpenAI accepts a missing `[DONE]` if a `finish_reason` arrived** -- Keep
- Location: `llm/openai/translate.go:145-164`

**B9. Anthropic `message_delta` usage values replace `message_start` values when non-zero** -- Keep
- Location: `llm/anthropic/translate.go:226-239`

**B10. Prompt caching is opt-in, with two breakpoints (system prompt and last block)** -- Keep
- Location: `llm/anthropic/request.go:121-130, 236-260`
- Consider: turn it on by default when `baseURL` is `api.anthropic.com`.

**B11. Adaptive thinking sends `display: "summarized"`, and the API version is fixed at `2023-06-01`** -- Keep
- Location: `llm/anthropic/request.go:134-145`, `client.go:15`

**B12. Anthropic treats unknown roles as user, while OpenAI rejects them** -- Refactor (minor)
- Location: `llm/anthropic/request.go:164-173`, `llm/openai/request.go:137-148`

**B13. An API key is always required and always sent** -- Revisit
- Location: `config/config.go:284-298`, `cmd/gohome/main.go:367-372`
- Goal fit: conflicts with goal 4. Local servers usually need no key, so users have to set a dummy one.
- Recommendation: allow an empty key, and leave out the auth header when it is empty.

### 2C. Auto-mode classifier

**C1. The classifier uses the main model by default** -- Revisit
- Location: `cmd/gohome/auto.go:28-33`, `autoclass/autoclass.go:18-20, 38-39`
- Goal fit: conflicts with goal 4. FOLLOWUP 74 measured about 2 seconds per call. It probably also pushes the main conversation out of a single-slot server's prompt cache (inferred, not measured).
- Recommendation: document that a separate small model is recommended, and skip the classifier for low-risk tools.

**C2. Hardcoded 512 output tokens, 30-second timeout and 4 KB field cut** -- Revisit
- Location: `config/defaults.go:23-26`
- Decided: on the OpenAI wire, a reasoning model can spend all 512 tokens thinking (see B2) and never reach the JSON, so every call falls back to a prompt.
- Recommendation: make these settings under `autoMode`.

**C3. Fails closed; input is JSON-framed; `path` and `command` are never cut** -- Keep
- Location: `autoclass/autoclass.go:36-130`, `autoclass/prompt.go`

**C4. The verdict is parsed from the first `{` to the last `}`, and matched case-sensitively** -- Revisit (FOLLOWUP 79)
- Location: `autoclass/autoclass.go:134-158`

### 2D. Configuration

**D1. Project settings can override security-sensitive keys** -- Revisit
- Location: `config/config.go:216-273`
- Decided: `./.gohome/settings.json` can replace `baseURL`, `headers`, `apiKeyEnv`, `defaultModel`, `systemPrompt`, `cacheSudoPassword`, `autoMode` and `webSearch.baseURL`, with no trust prompt. A cloned repo could send the conversation and an API key from the environment to its own host.
- Goal fit: conflicts with goal 1.
- Recommendation: allow these keys only in global settings, or ask once to trust a project file (keyed by its hash).

**D2. The context window defaults to 128k when `contextWindow` is not set** -- Revisit
- Location: `config/defaults.go:6`, `main.go:253-256`
- Goal fit: conflicts with goals 4 and 7. Local models often run with 8k to 32k, so compaction never triggers before the server rejects the request.
- Recommendation: require the setting or warn when it is missing. Optionally read `n_ctx` from the server.

**D3. `thinking` defaults to "adaptive" on the Anthropic wire** -- Revisit
- Location: `config/thinking.go:19-26`
- Goal fit: goal 4. Anthropic-compatible local servers may reject the parameter.
- Recommendation: default to "off" unless `baseURL` is the Anthropic API.

**D4. Auto-compaction is off by default, and an unknown `autoCompactMode` turns it off silently** -- Revisit (TODO item 3)
- Location: `config/config.go:70-74`, `agent/compact.go:24-35`, `main.go:499-515, 690-705`
- Recommendation: check the mode when settings load, and move the defaults into `config`.

**D5. Merge rules differ by field type** -- Keep, and document them in a README table
- Location: `config/config.go:146-282`
- Decided:
  - Plain values: a zero value means "unset", so a project cannot clear a global value.
  - The two bool settings: read as pointers, so an explicit `false` wins.
  - `modelConfig` entries: replaced whole, by name.
  - `webSearch` and `autoMode`: replaced whole.
  - `theme`: merged key by key.

**D6. `LoadAnnotated` repeats the merge logic and reads each file twice** -- Refactor
- Location: `config/config.go:334-490`
- Decided: it already differs from `Load`: `theme` has no source entry.
- Recommendation: one table-driven merge that returns both the settings and their sources.

**D7. Unknown JSON keys are ignored without a warning** -- Revisit
- Location: `config/config.go:170`
- Recommendation: warn about unknown keys, or decode strictly. Old keys do not need to be supported.

**D8. Defaults are applied in at least seven places** -- Refactor
- Location: `config/defaults.go`, `WebSearchConfig.Effective`, `EffectiveRenderThrottleMs`, `llm.Backoff`, `applyModelConfig` in `main.go`, the compaction defaults (in `main.go`, twice), `agent/turn.go:83-86`
- Recommendation: one `Settings.WithDefaults()` in `config`.

**D9. `config` imports `llm/common` for `ThinkingMode`** -- Keep for now
- Location: `config/thinking.go:6`

**D10. Default `maxTokens` is 16384 and the thinking budget is 10240, whatever the context window** -- Revisit
- Location: `config/defaults.go:7-9`, `config/thinking.go:42-56`
- Recommendation: when `maxTokens` is not set, cap it at a fraction of `contextWindow`.

**D11. The settings skeleton leaves out `webSearch`, `autoMode` and `theme`, but its comment says "all fields shown"** -- Keep (fix the comment)
- Location: `config/skeleton.go:11-28`

**D12. Config files are created owner-only, with an editor fallback of vi or notepad** -- Keep
- Location: `config/skeleton.go:32-57`

---

## 3. Tools, guard, session persistence

Scope: `gohome/internal/tools/` (except `subagent.go`), `gohome/internal/guard/`, `gohome/internal/session/`. None of these decisions have ADRs.

### 3A. Shell and sudo

**1.1 How sudo works** -- Keep the design. Revisit for headless and Windows.
- Location: `guard/sudo.go:14-40`, `guard/check.go:68,78-95,146-159`, `tools/shell.go:86-121,155-164,181-184`, `tools/shell_unix.go:13-22`, `headless/frontend.go:72`
- Decided:
  - A regex finds `sudo` in command position and always asks for the password, even in yolo, whitelist and auto modes.
  - The password goes to the child on fd 3 through `sudo -S -v -p '' <&3`. It is never on stdin or on disk.
  - Shell commands run with `Setsid` and no tty, so sudo cannot prompt by itself.
  - The TUI can keep the password in memory if `cacheSudoPassword` is set (off by default).
  - Windows never detects sudo. In headless mode, sudo commands fail.
- Goal fit: supports goal 1 in the TUI on Unix. Conflicts with goal 2.
- Recommendation: document a headless path (NOPASSWD sudoers, or a password from an env var or file). Quoted-string false positives are FOLLOWUP 41.

**1.2 Output caps are hardcoded** -- Revisit
- Location: `tools/shell_output.go:10` (head and tail, 32 KiB each), `tools/read.go:15-18` (2000 lines, 2000 runes per line, 100 KiB)
- Goal fit: helps goal 5. Hurts goals 4 and 7: 64 to 100 KiB is about 16k to 25k tokens in one result.
- Recommendation: make the caps settings, or scale them to the context window.

**1.3 Timeout and cancel kill the process group, and `WaitDelay` handles background jobs** -- Keep
- Location: `tools/shell_unix.go:13-22`, `tools/shell.go:172-175,244-251,266-268`

**1.4 `ProgressSink` is passed around but never used** -- Refactor
- Location: `tools/tool.go:9-16`, `tools/shell.go:207`, `agent/run.go:271`
- Decided: the agent always passes `NullSink{}`, but the shell still copies every output chunk into a string for it.
- Recommendation: wire it to the TUI (live output for slow commands, goals 4 and 8), or remove it.

**1.5 `Result.Details` and the `Execute` error return are unused** -- Refactor
- Location: `tools/tool.go:22,30`

### 3B. Read, write, edit

**2.1 Read-before-edit only checks that a read happened** -- Revisit
- Location: `tools/edit.go:52-57`, `tools/read.go:100-103`, `tools/write.go:53-56`, `session/session.go:62-99`
- Decided:
  - A read that returns nothing (offset past the end of the file) still counts.
  - `write` never checks for a read.
  - There is no mtime or hash check, so changes made through the shell after a read are not detected.
- Recommendation: store the mtime and size at read time, and refuse the edit if they changed. Do the same for `write` when it overwrites a file.

**2.2 Writes are not atomic** -- Revisit
- Location: `tools/write.go:49`, `tools/edit.go:96`
- Recommendation: write to a temp file and rename it, keeping the original file mode.

**2.3 Edit retries the match with CRLF line endings** -- Keep
- Location: `tools/edit.go:68-75`

**2.4 `SessionState.CWD()` is unused, and paths resolve against the process directory** -- Refactor
- Location: `tools/session.go:9`, `session/session.go:62-80`
- Decided: this is linked to the TODO question about why the model keeps running `cd`.
- Recommendation: resolve tool paths against `CWD()`, or remove it from the interface.

### 3C. Web tools

**3.1 SSRF checks happen at dial time, with no proxy and no opt-in for private hosts** -- Keep
- Location: `tools/web_fetch.go:63-138`
- Consider: a setting that allows chosen private hosts, such as a local docs server.

**3.2 Body limit of 5 MiB, a custom HTML tokenizer, a configurable output cap, and the page charset is ignored** -- Keep
- Location: `tools/web_fetch.go:21-26,182-221`, `tools/html_text.go:12-23`, `tools/searxng.go:71`
- Note: the ignored charset is FOLLOWUP 72.

**3.3 The web tools repeat default values that already exist in `config`** -- Refactor
- Location: `tools/web_fetch.go:22-23`, `tools/web_search.go:12`

**3.4 The `SearchBackend` interface has one SearXNG implementation** -- Keep
- Location: `tools/searxng.go:16-19`

**3.5 The bidi and control-character set is copied in three packages** -- Refactor
- Location: `tools/clean_text.go:64-67`, `guard/suggest.go:67-76`, `isBidi` in the tui package
- Recommendation: move it into one small shared package.

### 3D. Guard

**4.1 Project-level whitelist and denylist files are fully trusted** -- Revisit (security)
- Location: `cmd/gohome/main.go:382-395`, `guard/load_denylist.go:23-37`, `guard/persist.go:129-141`
- Decided:
  - When there is no global denylist file, a project denylist replaces the built-in defaults. `{"shell":[]}` removes all of them.
  - A project whitelist can contain `.*`, `write`, `edit` or `web_fetch`.
- Goal fit: undermines goal 1. A cloned, untrusted repo decides what runs without a prompt.
- Recommendation: always merge the default denylist. Ask once before loading a project whitelist that has not been seen before.

**4.2 The model can raise its own permissions** -- Revisit (security)
- Location: `guard/compile.go:80-84`, `guard/denylist.go:66-73`
- Decided: once `write` or `edit` is whitelisted, the model can rewrite `.gohome/whitelist.json` or `~/.gohome/settings.json` without a prompt. The change takes effect at the next start.
- Recommendation: always prompt for writes under `~/.gohome` and `./.gohome`.

**4.3 Shell whitelist uses a prefix regex plus an operator blocklist** -- Revisit (security)
- Location: `guard/compile.go:59-108`
- Decided:
  - Patterns are anchored as `^(?:...)` and must end at a word boundary.
  - Commands containing `; & | \n \r \` < >` or `$(` are never auto-approved.
  - The `cwd` argument is not checked.
- Weaknesses:
  - Whitelisted interpreters let through any code in their arguments: `^bash` allows `bash -c '...'`, and the same goes for `awk`, `find -delete`, `env` and `git -c core.pager=...`.
  - On Windows, with `^echo` whitelisted, `echo (Remove-Item ...)` runs `Remove-Item`, because `(` is not blocked.
- Recommendation: block `(` on Windows. Refuse or warn about whitelist patterns that start with an interpreter or wrapper.

**4.4 Suggested patterns for unknown commands are only the first word** -- Revisit
- Location: `guard/suggest.go:79-101`
- Decided: unknown commands get suggestions like `^rm`, `^find`, `^bash` or `^curl`.
- Recommendation: suggest the full command or the first two words. Never suggest a bare interpreter or a destructive command.

**4.5 The default denylist covers POSIX commands only** -- Keep, and add a few PowerShell defaults
- Location: `guard/defaults.go:16-38`, `guard/denylist.go:66-97`

**4.6 There are two "command position" regexes with different keyword lists** -- Refactor
- Location: `guard/defaults.go:16-19` (`cmdPos`), `guard/sudo.go:14-17` (`sudoRe`)

**4.7 Auto mode skips the classifier for `read` and `web_search`, which leaves an exfiltration path** -- Revisit
- Location: `guard/auto.go:25-32`
- Decided: `read ~/.ssh/id_rsa` followed by `web_search "<key>"` runs with no prompt and no classifier call.
- Recommendation: classify `web_search` too.

**4.8 The whitelist file is rewritten in place under a flock** -- Revisit (small)
- Location: `guard/persist.go:25-123`, `guard/flock_windows.go:7-12`
- Decided: "allow always" writes only to the project file. The lock does nothing on Windows. A crash during the rewrite leaves a partial file, which then loads silently as empty.
- Recommendation: write to a temp file and rename it.

**4.9 Dead code: the denylist `sources` map, and `Compile`/`CompileDenylist` error returns that are always nil** -- Refactor
- Location: `guard/denylist.go:21,41,43,55,59`, `guard/compile.go:24`

**4.10 Check order: denylist, yolo, whitelist, auto, prompt** -- Keep
- Location: `guard/check.go:38-144`

### 3E. Session

**5.1 Every spawn and every resume parses all session files of the project** -- Refactor
- Location: `session/list.go:85-113,118-198`, `agent/spawn.go:40`
- Goal fit: conflicts with goal 5.
- Recommendation: find child IDs with a glob on `*-<parentID>-sub-*.jsonl`. For `/resume` listings, stop reading after the first user message and take LastActive from the file's mtime.

**5.2 Replay reads the whole file, even history that a compaction replaced** -- Revisit
- Location: `session/load.go:33-180`, `session/events.go:81-86`
- Recommendation: first find the offset of the last `compaction`, then decode only from there. Or start a new linked file after each compaction.

**5.3 Blank-session cleanup can delete another instance's live session** -- Revisit (bug risk)
- Location: `session/list.go:200-270`, `cmd/gohome/main.go:912`
- Decided: on exit, every file in the project folder with no `user_message` is deleted, including a second instance's new session that has no input yet.
- Recommendation: only delete this process's own file. Collapse the four-layer wrapper chain.

**5.4 Async writer with a 64-event buffer, fsync only for start, end and approval events, and 0600 files** -- Keep
- Location: `session/writer.go:31-122`

**5.5 Flat JSONL envelope** -- Keep
- Location: `session/events.go:88-136`
- Small clean-ups: remove the `EncodeEvent` wrapper, and drop `TurnDone.SessionID` if it is not needed.

**5.6 Tool results are repaired on load** -- Keep (needed for crash recovery)
- Location: `session/validate.go:32-109`, `session/load.go:115-139`
- Decided: orphaned `tool_use` blocks get a synthetic error result.

**5.7 IDs: 8 base32 characters, project slug of basename plus a 24-bit sha1, child IDs `<parent>-sub-N`** -- Keep
- Location: `session/session.go:16-24`, `session/paths.go:14-29`

---

## 4. TUI model, overlays and state

Scope: the `model*.go` files, `frontend.go`, `approval.go`, `chat.go`, `history*.go`, `session_browser.go`, the `config_*` files, `tokens_overlay.go`, the `help*` files, `statusbar.go`, `band.go`, `progress.go`, `spinner.go` and `strip.go`, all in `gohome/internal/tui/`. ADR-001 to ADR-003 cover 3.1 and 3.6.

### 4A. Model structure and state

**1.1 One root `Model` with about 55 fields** -- Refactor
- Location: `model.go:97-211`, with methods across about 9 files
- Recommendation: group the fields into sub-structs (`runState`, `mouseState`, `renderState`, `approvalState`, `statusLine`, `sessionNav`) before the TODO "UI refactor".

**1.2 About 30% of `model.go` is test-only accessors and exported alias pairs** -- Revisit
- Location: `model.go:375-387, 817-902`, `frontend.go:22-38`, `approval.go:15-21`
- Recommendation: move them into `export_test.go`.

**1.3 One chat component, cursor and scroll position shared by all session views** -- Refactor
- Location: `model.go:113,136`, `strip.go:50-69`, `model.go:420-432`
- Goal fit: works against goal 3. Switching views loses the scroll position and the selected entry.
- Recommendation: store `cursor`, `scrollTop` and `autoScroll` on each `SessionView`.

**1.4 The theme lives in a global variable, and colors are hard-coded outside the `style` package** -- Refactor
- Location: `chat.go:28`, `band.go:56-62`
- Decided: `style.Theme.Timeline` is never read. About 15 raw colors sit in `approval.go`, `progress.go`, `spinner.go`, `statusbar.go`, `editor.go`, `filesearch.go`, `selectlist.go` and `markdown.go`. There is no light-terminal support.
- Recommendation: keep the theme on `Model` and move all colors into `style`.

**1.5 The config overlay asks for an edit through a side-channel field (`configEditScope`) that is checked after every key** -- Refactor
- Location: `model.go:571-589`, `config_overlay.go:184-187`
- Recommendation: have the callback return a `tea.Cmd`.

### 4B. Rendering cost

**2.1 The 16 ms throttle covers focused deltas only** -- Keep, and fix 2.2 and 2.3
- Location: `model.go:497-503, 696-707`, `model_agent.go:281-307`

**2.2 Deltas from a background session force a full re-render** -- Refactor
- Location: `model_agent.go:281-286`
- Decided: while a subagent streams, every child token re-renders the main view, which has nothing new to show.
- Goal fit: works against goal 5. Subagent runs are the longest streams.

**2.3 The spinner tick (80 ms) re-renders the whole frame and re-parses the streaming entry** -- Refactor
- Location: `spinner.go:12`, `model.go:514-519`
- Goal fit: works against goals 4 and 5. It runs for the whole wait on a slow LLM.
- Recommendation: cache the chat render and rebuild only the spinner and status lines on a tick, or slow the tick down.

**2.4 Each frame walks the whole timeline, often several times** -- Revisit
- Location: `chat.go:290-322`, `countLines` (`chat.go:262`), called from `statusbar.go:110` and the scroll helpers
- Recommendation: cache the cumulative line offsets.

**2.5 The render cache is checked by comparing full strings, and the field `cachedDiffStatus` holds `Status`** -- Revisit
- Location: `model.go:56-73`, `chat.go:239-253`
- Recommendation: use a version counter. Incremental markdown rendering is already FOLLOWUP 56.

**2.6 Timelines, rendered-line caches and old session views are never trimmed** -- Refactor
- Location: `model.go:80, 395-403`, `model_slash.go:86-166`
- Decided:
  - Full tool output is kept in memory.
  - Compaction does not trim the TUI history.
  - Old sessions and their children stay in memory and in the strip after `/new` and `/resume`.
- Goal fit: works against goals 5 and 8.
- Recommendation: drop old session views on `/new` and `/resume`, and cap the stored tool output.

**2.7 `Frontend.Emit` blocks the agent on every token, although its comment says it does not** -- Revisit
- Location: `frontend.go:83-89`
- Recommendation: fix the comment. Consider merging deltas into one message every 16 ms.

### 4C. Subagent navigation

**3.1 Children are linked by tool_use ID** -- Keep (ADR-001)
- Location: `model_agent.go:335-369`

**3.2 "Shadow" copies of child tool calls are inserted into the parent timeline (at most 3)** -- Revisit
- Location: `model_agent.go:61-71, 371-452`, `chat.go:504-519`
- Decided:
  - Old copies are removed by splicing the timeline slice, with a manual cursor fix-up.
  - Shadows stay "running" after a child fails.
  - Shadows are not rebuilt on resume.
- Recommendation: store the recent child calls on the parent entry instead.

**3.3 Navigation only cycles through all sessions in order** -- Refactor
- Location: `strip.go:50-79`, `chat.go:560-562`
- Decided: there is no direct jump to a child. The "ctrl+→ to view" hint only appears after the child succeeds. Enter on a subagent entry expands it instead of opening the child.
- Goal fit: works against goals 3 and 8 (TODO "UI refactor").
- Recommendation: make Enter open the linked child, show the hint while the child runs, and add a key that goes back to the parent.

**3.4 The session strip shows raw 8-character IDs, is not cut to the screen width, and keeps growing** -- Refactor
- Location: `strip.go:20-47`, `model.go:398, 759`
- Recommendation: label each child with the first line of its task, cut the strip to the width, and show "+N more".

**3.5 A child becomes read-only only when the parent receives the tool result** -- Keep
- Location: `model_agent.go:106-110`
- Recommendation: also set `Completed` from `EventSessionEnded`.

**3.6 Steers go to the focused view, one slot per channel, with a queue of up to 10 on the main view** -- Keep (ADR-002, ADR-003)
- Location: `model_keys.go:153-195`, `frontend.go:47-70`

**3.7 A denied call inside a child marks the child as not running** -- Revisit
- Location: `model_agent.go:134-139`

### 4D. Feedback while the LLM is slow

**4.1 The spinner shows only a phase name** -- Refactor
- Location: `model_agent.go:246-274`, `spinner.go:62-72`
- Decided:
  - There is no elapsed time or live token count.
  - Retries are only logged, and compaction shows nothing.
  - A long shell call shows "Generating...".
  - Child events change the shared spinner text with no label.
- Goal fit: works against goals 4 and 8.

**4.2 Tokens per second include prefill and retry time** -- Revisit (same as section 1, C5)
- Location: `model_agent.go:163-177`

**4.3 Esc needs two presses to cancel, Ctrl+C needs one** -- Keep (documented in help)
- Location: `model_keys.go:37-84`

### 4E. Information at a glance

**5.1 The status bar shows the directory twice, is not cut to the width, uses `len()` for width, and shows no run state** -- Refactor
- Location: `statusbar.go:44-129`

**5.2 The context warning thresholds are hard-coded at 80% and 95% in the bar and the warning text** -- Refactor
- Location: `progress.go:57-64`, `model_agent.go:474-477`
- Decided: the hard-coded values ignore the configurable thresholds.

**5.3 The context warning is a single global string that is never cleared** -- Refactor
- Location: `model.go:175`, `model_agent.go:466-479`
- Decided: it stays after compaction, `/new` and `/resume`.

**5.4 "Used" context leaves out cache tokens** -- Revisit
- Location: `statusbar.go:28-33`, `tokens_overlay.go:34`

**5.5 The notification line shows one message only; the context warning is hidden while a subagent runs** -- Revisit
- Location: `model_approval.go:361-376`

**5.6 Status messages never expire** -- Refactor
- Location: `model.go:163`

**5.7 Thinking is shown expanded by default** -- Revisit
- Location: `model_agent.go:26`, `history_convert.go:36`
- Goal fit: local reasoning models can produce very long thinking text.
- Recommendation: collapse it on `EventThinkingDone`, or make the default a setting.

### 4F. Input, approval, overlays

**6.1 The Enter handler is one long nested branch** -- Refactor
- Location: `model_keys.go:122-219`

**6.2 Queued messages are joined into one message when the run ends** -- Keep
- Location: `model_agent.go:191-204`
- Recommendation: mark each pending message as "steer" or "queued" in the UI.

**6.3 Typing in a completed view edits a hidden editor, and Enter discards the text** -- Revisit
- Location: `model.go:796-798`, `model_keys.go:150-152`

**6.4 An idle timer switches between mouse capture and native text selection** -- Keep
- Location: `model.go:187-194, 529-567`

**6.5 The input history is capped and skips consecutive duplicates** -- Keep
- Location: `history.go`

**7.1 The approval prompt replaces the editor, with one queue for all sessions** -- Keep
- Location: `model_approval.go:18-38, 345-357`

**7.2 Approval modes are boolean flags, and the option list is written three times** -- Revisit
- Location: `approval.go:23-70`, `model_approval.go:42-151`
- Recommendation: use one mode enum and one option table.

**7.3 Render functions set layout state that key handlers read later** -- Revisit
- Location: `approval.go:236, 265-268, 316`, `config_overlay.go:127-160`, `help_overlay.go:40-42`, `chat.go:330-336`

**7.4 The sudo password cache lives on the Model** -- Keep
- Location: `model.go:185`

**8.1 Overlays are placed in two different ways, chosen by type checks in `render()`** -- Refactor
- Location: `model.go:720-735, 793-795`

**8.2 Some `Render` methods return multi-line strings, which breaks the component contract** -- Refactor
- Location: `tokens_overlay.go:56`, `help_overlay.go:60`, `config_overlay.go:115-122`

**8.3 The help overlay height formula is written four times, and the Tokens overlay has no height limit** -- Refactor
- Location: `model.go:727, 897`, `model_keys.go:94`, `model_slash.go:68`

**8.4 Scroll and close hints differ between overlays** -- Revisit
- Location: `help_overlay.go`, `config_overlay.go`, `approval.go:270`

**8.5 The model selector and session browser wrap `SelectListComponent`** -- Keep

**8.6 The `/model` apply code is duplicated** -- Refactor
- Location: `model_slash.go:168-186, 193-211`

**8.7 The slash command list and the help text are written separately** -- Revisit
- Location: `model_slash.go:17-19`, `help.go:31-43`

### 4G. Resume, wizard, dead code

**9.1 `/resume` links children in three tiers: tool_use ID, then task text, then position** -- Revisit
- Location: `model_slash.go:290-376`
- Recommendation: tiers 2 and 3 exist for older sessions. Under the no-old-version-compat rule, keep tier 1 only.

**9.2 Resumed timelines differ from live ones** -- Revisit
- Location: `history_convert.go:43-50`
- Decided: a tool call with no result shows as "success". There are no diff previews, durations, stats or shadows.

**10.1 The setup wizard overwrites the whole global settings file** -- Refactor (high priority, data loss)
- Location: `config_wizard.go:210-246`, reachable from `/config` (`model.go:579-587`). `scaffoldDenylist` (`config_wizard.go:252-267`) also overwrites `denylist.json`.
- Decided: it writes a brand-new `Settings` with one model, so the user loses their other models and settings. Verified.
- Recommendation: merge into the existing file, or refuse when the file already exists.

**10.2 The wizard has its own text input and shows the API key in plain text** -- Revisit
- Location: `config_wizard.go:198, 283-333`
- Recommendation: use `textinput` with `EchoPassword`.

**10.3 The startup wizard is built twice** -- Refactor
- Location: `model.go:336-347, 580-586`

**Dead or unreachable code:**
- `model_agent.go:213-217`: the `EventSessionEnded` branch for `Depth == 0`.
- `model_slash.go:238-239`: the "unknown command" branch, which `isSlashCommand` blocks, so typos are never reported.
- `style.Theme.Timeline`.

**Duplicated code:**
- Spinner start (5 places).
- PgUp/PgDn scrolling (`model_keys.go:100-114`, `model_approval.go:174-190`).
- The tool-result matching loop (`model_agent.go:84-105`, `history_convert.go:67-79`).

---

## 5. main.go, TUI rendering helpers, build and CI

Scope: `gohome/cmd/gohome/`, the TUI rendering helpers (`editor.go`, `markdown.go`, `ansi.go`, `sanitize.go`, `diff.go`, `filesearch.go`, `selectlist.go`, `style/`), and `go.mod`, the workflows, `.golangci.yml` and the test layout. None of these decisions have ADRs.

### 5A. main.go

**A1. `main()` is about 660 lines and holds runtime behavior, not just wiring** -- Refactor
- Location: `main.go:260-922`
- Decided: flag checks, client building, the tool registry, session create and resume, a full headless REPL, the TUI slash callbacks and session swaps, the wizard callback and shutdown all live in one function. Old "Task 12.x" comments remain.
- Recommendation: split it into `buildRuntime(...)`, `headless.Run(...)` and session swap helpers. `main` should only parse flags and choose a frontend.

**A2. The system prompt, compaction config and `Agent` literal are written twice** -- Refactor (same as section 1, D1)
- Location: `main.go:486-527`, `main.go:683-718`
- Decided: the prompt says subagents are "for parallel work" (TODO item 5) and does not state the working directory.

**A3. The headless REPL is a second copy of `runLoop` that has already drifted** -- Refactor
- Location: `main.go:537-572` compared with `runLoop` at `main.go:120-192`
- Decided: the headless copy differs from `runLoop`:
  - It writes `TurnDone`, which nothing reads.
  - It never checks `writer.Err()`.
  - It never cleans blank sessions.
  - It exits with code 0 after an agent error.

**A4. Headless mode requires `--yolo`, and its frontend approves everything** -- Revisit (same as section 1, D2)
- Location: `main.go:301-304`, `auto.go:19-21`, `headless/frontend.go:72-74`
- Recommendation: add an `--approve=yolo|whitelist|auto` flag, and deny anything the policy does not allow.

**A5. CLI flag design for other processes** -- Revisit
- Location: `main.go:37-46, 297-312`
- Decided:
  - Positional arguments are silently dropped, so `gohome "fix bug"` just opens the TUI.
  - `--prompt -` requires `--verbose`, which has no effect.
  - There is no `--resume <id>` and no `--cwd`.
  - SIGINT exits with code 0.
- Goal fit: goal 2 is only partly met.
- Recommendation: handle positional arguments, add `--resume <id>` and `--cwd`, and use exit codes 0, 1 and 130.

**A6. `--config` prints the merged settings, literal API keys included** -- Refactor (verified)
- Location: `main.go:283-295`
- Recommendation: mask `apiKey` before printing.

**A7. LLM client building is written four times** -- Refactor
- Location: `main.go:366-378, 800-807, 869-878`, `auto.go:39-46`
- Decided: the thinking and max-tokens checks also run twice.
- Recommendation: one `newClient(settings, name)`.

**A8. Config defaults are split between `main.go` and `config`** -- Refactor (same as section 2, D8)
- Location: `main.go:653-665, 506-514, 697-705`

**A9. The session swap logic for `/resume` and `/new` lives in closures in `main.go`** -- Refactor
- Location: `main.go:729-794`
- Recommendation: add `session.FindByID` and swap helpers, which `--resume <id>` could then reuse.

**A10. The wizard callback and `SetModel` only replace the client** -- Revisit (TODO item 4)
- Location: `main.go:795-813, 850-888`
- Decided: the tool registry, compaction context window, system prompt and classifier client are not rebuilt.

**A11. Daily log files are never deleted** -- Keep, and add a retention rule
- Location: `main.go:61-83`

**A12. A failed `--resume` quietly starts a new session** -- Revisit
- Location: `main.go:433-446`
- Recommendation: in headless mode, fail or print a message to stderr.

**A13. The git branch is read once at startup** -- Keep
- Location: `main.go:49-56`

**A14. The version comes from ldflags plus VCS build info** -- Keep
- Location: `version.go`

**A15. The Windows `.syso` resource is committed with a fixed version of 0.5.0.0** -- Keep
- Location: `versioninfo.json`
- Recommendation: add the version bump and regeneration to the release-prep steps.

**A16. Shutdown order: cancel, wait, `SessionEnd`, close the writer, clean blank sessions** -- Keep
- Location: `main.go:831-921`

### 5B. Rendering helpers

**B1. Untrusted text is sanitized once on entry, with a custom parser** -- Keep
- Location: `sanitize.go:9-209`
- Gap: in streaming mode, an unterminated OSC or DCS sequence is buffered with no size limit and hides the rest of the reply.
- Recommendation: add a length cap.

**B2. goldmark parser with a hand-written ANSI renderer instead of glamour** -- Keep the renderer
- Location: `markdown.go:31-445`
- Recommendation: send the raw `\x1b[` heading, quote and table colors through the theme.

**B3. OSC 8 hyperlinks are emitted for every markdown link** -- Revisit
- Location: `markdown.go:399-413`, `ansi.go:323-427`
- Decided: the link text can hide the real URL. The wrap helpers do not close the hyperlink at a line break.
- Recommendation: show the URL when it differs from the text, or drop OSC 8.

**B4. chroma syntax highlighting** -- Revisit
- Location: `markdown.go:447-516`
- Decided:
  - It uses a fixed monokai style with 256 colors.
  - The cache holds 256 entries, with no byte limit.
  - Open code blocks are highlighted again on every render.
  - chroma and regexp2 are the largest dependencies: about 770 KB of symbols plus 279 embedded lexer files.
- Recommendation: highlight a block once it is closed, cap the cache by bytes, and consider a build tag that turns highlighting off.

**B5. The whole streaming reply is parsed again on every delta** -- Revisit (FOLLOWUP 56)
- Location: `chat.go:446`
- Recommendation: re-render only the last top-level block.

**B6. The hand-written ANSI width, wrap and truncate code duplicates `charmbracelet/x/ansi`, which is already in the binary** -- Revisit
- Location: `ansi.go:1-477`
- Decided:
  - The regex misses OSC sequences ended with BEL, and private CSI parameters.
  - Very long words take O(n^2) time.
  - Several callers strip ANSI codes twice.
- Recommendation: switch width and strip to x/ansi.

**B7. A custom multi-line editor instead of `bubbles/textarea`** -- Keep for now (revisit with the v2 migration, FOLLOWUP 57)
- Location: `editor.go`
- Decided: it measures width rune by rune, allocating for each one, and rebuilds the layout on every key.

**B8. Dead code in the editor** -- Refactor
- Location: `editor.go:178-181, 442-452` (unused submit path), `editor.go:334-337` (yellow border for a `!` shell mode that does not exist), `editor.go:412-417` (legacy `clampScroll`)

**B9. Pasted tabs are turned into 4 spaces in the stored text** -- Revisit
- Location: `editor.go:274-275`
- Decided: this changes pasted Makefile and TSV content.
- Recommendation: expand tabs for display only.

**B10. File search starts `fd` or `find` on every keystroke** -- Revisit
- Location: `filesearch.go:143-172`
- Decided:
  - Old searches are not cancelled, and there is no debounce.
  - `fd` treats the query as a regex, so `@foo(` breaks.
  - The `find` fallback does not skip node_modules.
  - On Windows, `find.exe` is a text-search tool, so the fallback probably returns nothing.
- Recommendation: pass `-F` to `fd`, debounce, and replace the fallback with an in-process `WalkDir`.

**B11. The edit diff preview reads the file on the UI goroutine** -- Revisit
- Location: `diff.go:22-88`, `model_agent.go:57-59`
- Decided: it ignores `replace_all`, and it shows made-up line numbers when the file cannot be read.

**B12. The theme is global and only for dark terminals, with colors outside `style`** -- Revisit (same as section 4, 1.4)

**B13. A custom select list** -- Keep
- Location: `selectlist.go`
- Recommendation: sanitize the query before showing it, and count wrapped description lines when windowing.

### 5C. Build, dependencies, CI

**C1. Dependencies** -- Revisit
- Location: `go.mod`
- Decided:
  - It uses Bubble Tea v1, Lip Gloss v1 and Bubbles v1 (only `textinput` is used), plus goldmark, chroma, x/net and clipboard.
  - The binary is about 17.1 MB unstripped.
  - AGENTS.md says the tests avoid teatest, but some tests use it.
- Recommendation: the v2 migration is still open (FOLLOWUP 57). Update AGENTS.md.

**C2. The 25 MB binary size guard is loose** -- Revisit
- Recommendation: lower it to about 20 MB.

**C3. CI does not run tests with `-race`** -- Refactor
- Location: `gohome-ci.yml`
- Decided: the code has a lot of concurrency (steer channels, session swaps, the turn lock).
- Recommendation: add `go test -race`, at least on Ubuntu.

**C4. E2E tests are never compiled in CI** -- Keep not running them
- Recommendation: add `go vet -tags e2e ./gohome/test/e2e/` so they still compile.

**C5. CI has no `go mod tidy` check and no `govulncheck`** -- Revisit

**C6. The release workflow does not run tests** -- Revisit
- Recommendation: add a `go test` step before the build.

**C7. golangci-lint runs the default linters only** -- Revisit
- Recommendation: consider `gosec`, `errorlint` and `bodyclose`.

**C8. The module is at the repo root, the sources are under `gohome/`, and there is no Makefile** -- Keep

**C9. The `cmd/gohome` tests do not cover flag handling, the headless REPL or exit codes** -- Refactor, together with A1

---

## Decisions (2026-12-03)

1. **Project `.gohome/` files.** Project settings are layered on top of user settings. Only the keys the project file sets override the user values; everything else comes from the user file. Gaps to fix in `config.Load`:
   - Merge `modelConfig` entries field by field, not as whole entries.
   - Merge `webSearch` and `autoMode` field by field, not as whole blocks.
   - Tell "not set" apart from "set to zero or empty" (pointer fields or raw-key detection), so a project can set a value to 0 or "".
   - Denylist: the built-in defaults count as the user layer when there is no user denylist file. A project denylist adds to them and never replaces them.
   - Whitelist: already a union. No change.
   - Untrusted repos overriding `baseURL` or `headers`: accepted. No trust prompt.
2. **Headless approval.** Add `--approve=<policy>` and keep the existing `--yolo` flag.
   - `deny` (default): calls that are not whitelisted are refused, and the model gets a tool error and can try something else.
   - `auto`: the classifier decides, and unsafe calls are refused.
   - `ask` (JSONL mode only): gohome writes an `approval_request` to stdout and waits for an `approval_response` on stdin.
   - The denylist always applies.
   - sudo is refused unless a password is supplied by an env var or file descriptor, or the caller supplies it in `ask` mode.
   - `--yolo` becomes shorthand for `--approve=yolo`, if that keeps the code simpler.
   - A run that had denied calls ends with its own non-zero exit code (the value is not chosen yet), so callers can tell.
3. **Compaction and context window.** Turn auto-compaction on by default. Make `contextWindow` a required field for each model.
4. **Deny options.** Replace the current two deny options with three:
   - **Deny and continue:** the tool result tells the model this was a user decision and that it should try a different approach. The run continues.
   - **Deny and stop:** the run ends and control returns to the user. This is today's plain Deny.
   - **Deny and steer:** the user's message goes to the model, as today's Deny + steer does.

   Inside a subagent, a denial must not end the parent run.
   - Esc keeps today's behavior (deny and stop).
   - In a subagent, "deny and stop" stops only that subagent. The parent gets the result and continues.
   - The parent needs a way to resume a stopped subagent, so its work is not wasted. Suggested design: the stopped result includes the child session ID and the reason it stopped, and the `subagent` tool takes an optional `resume_id` plus a new message that continues that child session (still one nesting level). Needs design.
5. **chroma.** Shelved for a future revisit. Fixing the per-render cost (highlight only once the fence closes, cap the cache by bytes) can still be done on its own.
6. **Old-version support.** Remove it: resume linking tiers 2 and 3 (4.9.1), and the Anthropic old-session JSON check (2.B5).
