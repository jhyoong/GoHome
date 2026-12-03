# Follow-up Tasks

Open items found while fixing and testing the 2026-10-17 audit items (PRs #48 to #56). Each section names the fixes it came from. None of these are regressions.

## Testing gaps

19. **The approval-prompt control-character warning was not tested manually.** The model removed raw ESC bytes from its tool calls. Covered by unit tests only.
20. **Bare `rm -rf /` forms were not run live.** The model refused them. They were tested as non-running forms (`false && ...`) and by calling the denylist check directly.

## Session files and streams (from the D1-D9 data loss fixes)

Minor items found while reviewing the D1-D9 fixes (plan: `docs/old/2026-10-17-data-loss-plan.md`). None of them lose data.

### Agent loop and TUI (found while fixing A1-A10)
41. **Sudo detection matches inside quoted strings.** `echo 'a; sudo b'` is treated as sudo. `VAR=/path/sudo cmd` (for example `SUDO=/usr/bin/sudo make install`) is also detected as sudo. The worst case is an extra password prompt. Fixing this needs a shell parser (`guard/sudo.go`).

### TUI (deferred from the R1-R23 fixes)
54. **Multi-line paste on Windows submits only the first line (audit R5).** Bubble Tea v1.3.10's Windows console input never sets `Paste`, so each pasted Enter submits. Fix with Bubble Tea v2 or a timing heuristic. Needs testing on Windows.
55. **The editor works per rune, not per grapheme (audit R9).** ZWJ emoji and combining marks are split by cursor movement and Backspace. Needs a rewrite of the editor's cursor model.
56. **Streaming re-parses the whole entry on every frame (audit R22).** The render cache is keyed on the full text, so a streaming assistant entry is parsed and wrapped again for each delta. Needs incremental markdown rendering.

### Dependencies (deferred from the outdated components fixes)
57. **Bubble Tea, Lip Gloss and Bubbles v2 are out at `charm.land/...`.** gohome is on Bubble Tea v1.3.10, Lip Gloss v1.1.0 and Bubbles v1.0.0. Moving to v2 is a migration with API changes. It may also fix item 54 (Windows paste) and allow Shift+Enter.

### TUI (found in the resume age column live test)
70. **The `/resume` delete confirm line is not cut to the screen width.** With a 40-column title the line is 62 columns wide (65 on main), so it is wider than a 50-column screen. Minor.

### Web tools (from the web search and fetch work)
71. **Whitelist `web_fetch` by domain.** The whitelist only matches tool names, so allowing `web_fetch` allows every URL. Add host patterns to the whitelist file, write one on **Allow always**, and suggest a host pattern in the approval prompt.
72. **`web_fetch` ignores the page charset.** Non-UTF-8 pages (Latin-1, Shift_JIS) lose their non-ASCII characters. Consider `golang.org/x/net/html/charset` to decode the body first.

### Auto mode (found in the auto mode live test)
73. **A classifier connection failure waits through the full retry schedule before the prompt opens.** With an unreachable `autoMode.model` the prompt took about 3.5 seconds (4 attempts with the main `retryBackoffMs`). Consider no retries, or a shorter schedule, for the classifier request.
74. **Auto mode adds about 2 seconds to each tool call that is not whitelisted.** Measured 1.8 to 2.5 seconds per classifier call on the local endpoint. Options: run the classifier only for `shell`, `write` and `edit` with a cheap pre-check, or cache verdicts for identical calls within a session.
75. **Turning `/auto` off does not stop a classifier call already running.** The guard reads the auto flag once, so a "safe" verdict still allows that call. Re-check the flag after the classifier returns and prompt if auto is now off.
76. **The classifier reads the client and the model name under separate locks.** A `/model` switch between the two reads can pair the new client with the old name, which causes one spurious prompt. Add a `SessionState` getter that returns both under one lock.
77. **The classifier reason is shown above the command in header style.** Injected tool input could make the classifier echo misleading text as the top line. Consider a fixed label, or showing the reason after the command.
78. **"Allow always" in an auto-mode prompt offers a broad pattern such as `rm*`.** Accepting it removes classifier review for every matching call, because the whitelist runs first. Consider no suggested pattern, or a warning, when the prompt came from the classifier.
79. **Classifier verdict matching is case-sensitive.** `"Safe"` goes to the prompt. Lower-case and trim the verdict before matching.
80. **Collapsed tool previews drop leading indentation.** A `cat main.go` preview shows `println("new")` without its tab indent, because `WrapText` trims leading spaces after `expandTabs`. Seen on `main` too, so it is not from the timeline redesign. Keep leading whitespace for preview and expanded tool output.
81. **local-openai compaction is flaky.** In one of two runs on `fix/subagent-steering`, the model read the compaction prompt as a user instruction: summaries said "the user clarified to only summarize", and `notes1.txt` was never created. The second run and a `main` run passed. Compaction code was not changed on that branch. Consider wording the compaction request so it cannot be read as part of the task, and re-check with several runs.
82. **Queued subagent entries show `running` before they start.** With three subagent calls in one message, all three entries show `└ running` while the first one runs. Show queued entries as waiting. Relates to the subagent UI refactor in `docs/TODO`.
83. **The steer status stays after the run ends.** `Steer queued: delivered after the current step` is still shown after the steer was delivered and the run finished. Clear the status when the steer is read or the run ends.

## Design review (2026-12-02)

Source: `docs/reviews/2026-12-02-past-design-decisions.md`. Section and item IDs in brackets refer to that file. Items that need design work say so.

### Approval and deny behavior (decisions 2 and 4)
84. **Headless approval policy.** Add `--approve=deny|auto|ask|yolo`, with `deny` as the default. `--yolo` becomes shorthand for `--approve=yolo`.
    - `deny`: calls that are not whitelisted get a tool error.
    - `auto`: uses the classifier.
    - `ask`: JSONL mode only. gohome writes `approval_request` to stdout and reads `approval_response` from stdin.
    - The denylist always applies.
    - sudo needs a password from an env var or file descriptor, or from the caller in `ask` mode. Otherwise it is refused.
    [1.D2, 5.A4]
85. **Distinct exit code for headless runs with denied calls.** Also document the exit codes for 0 (ok), 1 (error) and 130 (interrupted). JSONL mode currently exits 0 after an agent error. [5.A3, 5.A5]
86. **Three deny options.**
    - Deny and continue: the tool result tells the model this was a user decision and to try another approach.
    - Deny and stop: today's Deny.
    - Deny and steer: today's Deny + steer.

    Esc keeps today's behavior (stop). In a subagent, "stop" stops only the child, and the parent continues. Record as an ADR.
87. **Resume a stopped subagent.** Needs design. Suggested shape:
    - The stopped result includes the child session ID and the stop reason.
    - The `subagent` tool takes an optional `resume_id` and a new message, and continues that child session.
    - There is still only one nesting level.
    Related: a child error currently drops all of the child's work [1.A6].

### Guard security
88. **Interpreters in shell whitelist patterns.** Prefix rules let interpreters run any code through their arguments: `bash -c`, `awk`, `find -delete`, `env`, `git -c core.pager`. Warn on or refuse patterns that start with an interpreter or wrapper. Block `(` on Windows (PowerShell subexpressions). [3.4.3]
89. **Suggested whitelist patterns for unknown commands are only the first word** (`^rm`, `^bash`). Suggest the full command or the first two words, and never a bare interpreter or a destructive command. [3.4.4]
90. **The model can rewrite its own whitelist and settings** once `write` or `edit` is whitelisted. Always prompt for writes under `~/.gohome` and `./.gohome`. [3.4.2]
91. **Exfiltration path in auto mode.** `read` followed by `web_search` skips the classifier. Classify `web_search` too. [3.4.7]

### Slow local LLMs (goal 4)
92. **Timeouts and retries.** The 5-minute header and idle timeouts are fixed. A header timeout is retried and re-sends the whole prompt. Add a per-model timeout setting. Do not retry header timeouts. Retry early stream failures on both wires. [2.A1-A3]
93. **Spinner feedback.** Show elapsed time, live token count, retry state, compaction start and end, and "Running <tool>". Measure tok/s from the first token, and show the time to first token. [4.4.1, 1.C5]
94. **"Thinking off" does nothing on the OpenAI wire.** Add an opt-in server flag, for example `chat_template_kwargs.enable_thinking=false`. Make the classifier's token limit and timeout settings. [2.B2, 2.C2]
95. **API key is required for local endpoints.** Allow an empty key, and leave out the auth header when it is empty. [2.B13]
96. **No usage on the OpenAI wire means no compaction.** Fall back to a token estimate. Add a pre-turn size check, a `/compact` command, and a notice on compaction failure. [2.B7, 1.B1-B3]

### CPU and RAM (goal 5)
97. **Session file scans.** Each subagent spawn and `/resume` parses every session file. Find child IDs by file name. Stop listing reads early. On replay, decode only from the last compaction. [1.A4, 3.5.1, 3.5.2]
98. **Avoidable full re-renders.** These happen on background subagent deltas and on every 80 ms spinner tick. Merge deltas in `Frontend`. Cache line offsets. [4.2.2-2.4, 4.2.7]
99. **Never-trimmed state.** Drop old session views on `/new` and `/resume`. Cap the tool output kept for display. [4.2.6]
100. **File search starts a process on every keystroke.** Pass `-F` to `fd`, debounce the search, and replace the `find` fallback with `WalkDir`, which also fixes Windows. [5.B10]
101. **Stream pipeline.** Delete the per-wire `sse.go` adapters, which removes 2 goroutines per stream and fixes the lost `ErrStreamIdle` type. [2.A5, 2.A6]

### Structure and duplication
102. **Split `main.go`.** Use `buildRuntime`, `headless.Run` and session swap helpers. Use one system prompt and one compaction config. Use one client builder. Use one `Settings.WithDefaults()`. Merge `Load` and `LoadAnnotated`. [5.A1-A3, 5.A7-A9, 2.D6, 2.D8, 1.D1]
103. **Remove dead code:**
     - `EventToolCallPartial`
     - `StreamConfig.IdleTimeout` (unless used by item 92)
     - `ProgressSink`/`NullSink`
     - `Result.Details`
     - `SessionState.CWD()`
     - the denylist `sources` map
     - the editor submit path and `!` border
     - the headless one-shot `AwaitUserInput` branch
     - the unreachable "unknown command" branch
     - `style.Theme.Timeline`

     [review P6]

### CI
104. **CI additions.**
     - Run `go test -race`.
     - Run `go vet -tags e2e` so the e2e tests still compile.
     - Add a `go mod tidy` diff check and `govulncheck`.
     - Run tests in the release workflow.
     - Lower the binary size guard to about 20 MB.

     [5.C2-C6]

105. **`TestE2EShellTool` is flaky.** It failed once in a full E2E run on `fix/todo-batch` and once in three runs on `main`, against local-openai. Find out whether the model skips the tool or the check is too strict.

     [2026-12-03-fix-todo-batch-live-test]

### Shelved
- **chroma syntax highlighting.** Revisit later (decision 5). The per-render cost (5.B4) can be fixed on its own.
