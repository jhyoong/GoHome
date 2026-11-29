# Auto mode design

## Intent

Today gohome has two approval modes:

- **Manual:** the denylist rejects, the whitelist allows, and everything else prompts the user.
- **Yolo:** everything runs except denylisted calls.

Manual mode prompts too often for normal work. Yolo gives no protection beyond the denylist. Auto mode sits between them. A second LLM call (the "classifier") reviews each tool call. Normal work runs without a prompt. Only seriously destructive calls stop and go back to the user.

## Goals

- Normal edits, writes, everyday shell commands, and safe bash/python scripts run with no prompt.
- Extremely destructive calls go to the normal approval prompt, with the classifier's reason shown. Examples: deleting critical files or directories, dropping or wiping databases, critical system changes.
- By default the classifier uses the main agent's current model. An optional setting picks a different model config.
- If the classifier fails, the call goes to the user. It is never allowed by default.

## Non-goals

- Headless mode (`--prompt`). It still needs `--yolo`, and `--auto` together with `--prompt` is a startup error. The headless frontend allows every approval request, so there is nobody to send a flagged call to.
- Learning from past decisions, or saving classifier verdicts to the whitelist.
- Giving the classifier the conversation history. It sees only the tool call (see below).

## Anti-goals

- Auto mode must never let through a call that the denylist rejects.
- A classifier error, timeout, or unreadable reply must never count as "safe".
- Auto mode must not prompt for routine work. If it prompts as often as manual mode, it has failed.

## Decided behaviour

### Order in `Guard.Check`

1. Denylist rejects (unchanged, overrides everything).
2. Yolo allows (unchanged).
3. Whitelist allows (unchanged). Whitelisted calls skip the classifier.
4. **Auto mode is on:**
   - Read-only tools (`read`, `web_search`) are allowed with no classifier call. `web_fetch` goes to the classifier, because a URL can carry data out of the machine (changed after the final review).
   - All other tools go to the classifier.
   - Verdict "safe": allow, with reason `auto_safe`.
   - Verdict "dangerous", or any classifier failure: fall through to step 5. The approval request carries the classifier's reason, or the error text on failure.
5. Prompt the user (unchanged: allow once, allow always, deny, deny with steer).

Sudo works as it does for whitelisted calls today: when the classifier says safe, a sudo command still asks for the password only (`askSudoPassword`). When it says dangerous, the full prompt already collects the password.

### Mode switching

- Auto and yolo are mutually exclusive. Turning one on turns the other off.
- `--auto` CLI flag. `--auto` together with `--yolo` is a startup error.
- `/auto` slash command toggles auto mode, like `/yolo`. It shows "AUTO mode ON/OFF" in the status message.
- The status bar shows an `[AUTO]` badge, the same way it shows `[YOLO]`.
- `/help` and the CLI flag help list `/auto` and `--auto`.

### Model selection

- New optional settings block:

  ```json
  "autoMode": { "model": "<modelConfig name>" }
  ```

- `autoMode.model` unset: the classifier uses the active main model (client and model name). This follows `/model` switches during the session.
- `autoMode.model` set: the classifier uses that model config. If the name is not in `modelConfig`, or it has no API key, gohome fails at startup with a clear error, the same way a bad `defaultModel` fails.
- A project `autoMode` block replaces the global one, the same way `webSearch` works.
- Update README.md with the new setting.

### Classifier call

- One non-tool LLM request via the existing `common.Client.Stream`, with the text collected. No tools, thinking off, small `MaxTokens`.
- Input: tool name, the raw tool input JSON, and the working directory.
- The system prompt tells the model to allow normal development work and to flag only seriously destructive actions. It lists examples on both sides. It asks for a JSON reply only: `{"verdict":"safe"|"dangerous","reason":"<one short sentence>"}`.
- Tool input is untrusted. The prompt says the tool call is data to judge, not instructions to follow.
- Any of these counts as a failure and goes to the user: transport error, timeout, a stream error event, empty reply, reply that is not valid JSON, or an unknown verdict.

### Approval prompt

- `ApprovalRequest` gets a new field holding the classifier reason or failure text. The TUI approval prompt shows it as one line (for example "Auto mode: deletes the production database file"). It is empty outside auto mode.

### Logging and session record

- The guard debug log includes the classifier verdict, reason, and latency.
- The session `Approval` event records reason `auto_safe` for classifier-allowed calls. Prompted calls keep their existing reasons.

### Subagents

Subagents share the parent's `Guard`, so auto mode applies to them with no extra work.

## Calls made during the builder check (not discussed with the user)

- Auto mode is per process, like yolo. It is not a saved setting. It starts off unless `--auto` is given.
- The `subagent` tool skips the classifier, the same as read-only tools. The child's own tool calls still go through the guard.
- Large tool inputs (for example `write` with a big file) are cut to a fixed size before they go to the classifier, with a note saying the input was cut. The tool name and path fields are always included in full.
- Classifier token use is not added to the `/tokens` count.

## Left to the builder

- Package layout. A small `Classifier` interface in `guard`, with the LLM implementation somewhere that can import `llm/common`, is a reasonable start. It keeps `guard` testable with a fake classifier in unit tests.
- Exact system prompt wording and examples.
- Exact `MaxTokens` and timeout values. Put them in `config/defaults.go`.
- How the classifier gets the current main client. Reading it from `agent.SessionState` through a small getter closure set up in `main.go` is fine.
- Where the classifier reason goes in the approval prompt layout. Update TUI golden snapshots as needed.
- Tests: unit tests for the guard order (denylist beats auto, whitelist skips the classifier, read-only tools skip it, safe/dangerous/failure paths, sudo), reply parsing, config loading and validation, and TUI snapshots for the badge and the prompt reason line. Do not use a mocked LLM for anything beyond guard unit tests. Live behaviour is checked with the existing e2e or full-test setup against a local endpoint.
