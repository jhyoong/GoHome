# Follow-up Tasks

Open items, grouped by area. Each item keeps its number; `docs/TODO` refers to items by number. New items take the next free number (next: 126).

## Safety and guard

106. **`git --exec-path` and `git log --output` are not checked by the whitelist.** Like `git -c`, they can run other programs or write files, but a matching `^git` rule still allows them.
107. **Match the whitelist on a parsed command.** Whitelist matching works on raw shell text, and review keeps finding expansion forms that hide banned flags or commands (ANSI-C quotes, assignments, brace expansion, globs such as `find . -delet[e]`). Consider matching on a parsed command (for example with mvdan.cc/sh) instead.
125. **`cd X && cmd` does not match whitelist rules.** Set aside in ADR-011. A model that writes `cd sub && go test ./...` gets an approval prompt even when `^go test` is whitelisted. Item 107 may solve this.
122. **Shell commands that write into `.gohome` are not guarded.** The guard's config folder check covers only `write` and `edit`. A shell command such as `echo ... > .gohome/whitelist.json` can change the whitelist or settings. Known gap, listed as a non-goal in the approval/guard design.
41. **Sudo detection matches inside quoted strings.** `echo 'a; sudo b'` is treated as sudo. `VAR=/path/sudo cmd` (for example `SUDO=/usr/bin/sudo make install`) is also detected as sudo. The worst case is an extra password prompt. Fixing this needs a shell parser (`guard/sudo.go`).
71. **Whitelist `web_fetch` by domain.** The whitelist only matches tool names, so allowing `web_fetch` allows every URL. Add host patterns to the whitelist file, write one on **Allow always**, and suggest a host pattern in the approval prompt.
124. **The whitelist file lock does nothing on Windows.** `guard/flock_windows.go` has no-op `lockFile` and `unlockFile`. Two gohome processes choosing **Allow always** at the same time can lose a rule. Low impact.

## Sessions and shell folder

117. **A failed session swap leaves a closed writer, so nothing more is saved.** The `/new` and `/resume` swap functions in `cmd/gohome/main.go` close the old writer before `session.OpenWriter`. If the open fails, `SessionState` keeps the closed writer, and `Writer.Emit` drops every later event with only a `slog.Warn` (`session/writer.go`). Fix: open the new writer first, then close the old one. See ADR-017 for the lock rule these functions must follow.
112. **The shell folder resets on `--resume` without a notice.** The history still shows the earlier `cd`, so the model expects the old folder. Either restore the folder from the session log, or add a notice to the first shell result after a resume.
113. **The folder notice mixes resolved and plain paths.** On macOS: `Working directory: /private/tmp/x/sub (was /tmp/x)`. Show a folder inside the project as the project path plus the relative part.
123. **CLI session options (goal 2).** There is no `--resume <id>` and no `--cwd`. Positional arguments are dropped without an error. A failed `--resume` starts a new session with only a log line (`main.go`); it should fail or show a notice.

## Agent and subagents

121. **Subagent prompt and result limits.** A `system_prompt` from the model replaces the whole child base prompt (`agent/spawn.go`), so the child loses the built-in instructions. The child result returned to the parent has no size limit. Relates to TODO "Other impt" 1 (system prompt configs).
111. **The live subagent view does not show the task.** When a subagent runs, its view starts with the first thinking or tool line. A resumed task is also not shown. After `--resume`, each task is shown as a user message. Seen on `main` too.
82. **Queued subagent entries show `running` before they start.** With three subagent calls in one message, all three entries show `└ running` while the first one runs. Show queued entries as waiting. Relates to the subagent UI refactor in `docs/TODO`.
83. **The steer status stays after the run ends.** `Steer queued: delivered after the current step` is still shown after the steer was delivered and the run finished. Clear the status when the steer is read or the run ends.

## LLM wire

119. **OpenAI wire: missing tool call IDs and error flags.** Tool calls without an `id` are not given one (`llm/openai/translate.go`), which breaks result matching and ADR-001 linking on some local servers. Tool results also drop `IsError` (`openai/request.go`). The second part is minor.
101. **Stream pipeline.** Delete the per-wire `sse.go` adapters, which removes 2 goroutines per stream and fixes the lost `ErrStreamIdle` type.
115. **The classifier failure line names the server model, not the model config.** It says `no answer from Studio-General within 1ms`, while the user picked `local-openai`. Consider showing the config name, or both (`local-openai (Studio-General)`).

## Tools

120. **`write` and `edit` are not atomic, and read-before-edit has no mtime check.** Both use a plain `os.WriteFile` (`tools/write.go`, `tools/edit.go`), so a crash mid-write can leave a partial file. Read-before-edit does not check whether the file changed on disk since it was read. Write to a temp file and rename; store the mtime on read and compare before edit.
118. **`$EDITOR` or `$VISUAL` with arguments does not work.** Values such as `code --wait` or `emacs -nw` fail, because the whole value is passed as the program name (`tui/model_keys.go` and `tui/config_editor.go`, `exec.Command(editor, path)`). This breaks the external editor and `/config` editing. Split the value into words.
72. **`web_fetch` ignores the page charset.** Non-UTF-8 pages (Latin-1, Shift_JIS) lose their non-ASCII characters. Consider `golang.org/x/net/html/charset` to decode the body first.

## CPU, RAM and responsiveness

93. **Spinner feedback.** Show elapsed time, live token count, retry state, compaction start and end, and "Running <tool>". Measure tok/s from the first token, and show the time to first token. Today a long shell call shows "Generating...", and child (subagent) events change the shared spinner text with no label saying which session it is.
97. **Session file scans.** Each subagent spawn and `/resume` parses every session file. Find child IDs by file name. Stop listing reads early. On replay, decode only from the last compaction.
98. **Avoidable full re-renders.** These happen on background subagent deltas and on every 80 ms spinner tick, and each frame walks the whole timeline several times. Cache line offsets. `Frontend.Emit` blocks the agent on every token, although its comment says it does not (`tui/frontend.go`): fix the comment, and merge deltas in `Frontend` (for example every 16 ms).
99. **Never-trimmed state.** Drop old session views on `/new` and `/resume`. Cap the tool output kept for display.
100. **File search starts a process on every keystroke.** Pass `-F` to `fd`, debounce the search, and replace the `find` fallback with `WalkDir`, which also fixes Windows.
56. **Streaming re-parses the whole entry on every frame.** The render cache is keyed on the full text, so a streaming assistant entry is parsed and wrapped again for each delta. Needs incremental markdown rendering. Related: streamed text is built with `+=` (`agent/turn.go`, `tui/model_agent.go`), so long replies copy more and more text; use a `strings.Builder`.

## TUI

80. **Collapsed tool previews drop leading indentation.** A `cat main.go` preview shows `println("new")` without its tab indent, because `WrapText` trims leading spaces after `expandTabs`. Keep leading whitespace for preview and expanded tool output.
70. **The `/resume` delete confirm line is not cut to the screen width.** With a 40-column title the line is 62 columns wide, so it is wider than a 50-column screen. Minor.
54. **Multi-line paste on Windows submits only the first line.** Bubble Tea v1.3.10's Windows console input never sets `Paste`, so each pasted Enter submits. Fix with Bubble Tea v2 or a timing heuristic. Needs testing on Windows.
55. **The editor works per rune, not per grapheme.** ZWJ emoji and combining marks are split by cursor movement and Backspace. Needs a rewrite of the editor's cursor model.
57. **Bubble Tea, Lip Gloss and Bubbles v2 are out at `charm.land/...`.** gohome is on Bubble Tea v1.3.10, Lip Gloss v1.1.0 and Bubbles v1.0.0. Moving to v2 is a migration with API changes. It may also fix item 54 (Windows paste) and allow Shift+Enter.

## Structure and CI

102. **Split `main.go`.** Use `buildRuntime`, `headless.Run` and session swap helpers. Use one system prompt and one compaction config. Use one client builder (client building is written 4 times today). Use one `Settings.WithDefaults()`. Merge `Load` and `LoadAnnotated`. The headless REPL has drifted from `runLoop`; share one loop.
103. **Remove dead code:**
     - `EventToolCallPartial`
     - `ProgressSink`/`NullSink`
     - `Result.Details`
     - `SessionState.CWD()`
     - `SessionState.ClearPending` (no caller; see ADR-017)
     - the denylist `sources` map
     - the editor submit path and `!` border
     - the headless one-shot `AwaitUserInput` branch
     - the unreachable "unknown command" branch
     - `style.Theme.Timeline`
104. **CI additions.**
     - Run `go test -race`.
     - Run `go vet -tags e2e` so the e2e tests still compile.
     - Add a `go mod tidy` diff check and `govulncheck`.
     - Run tests in the release workflow.
     - Lower the binary size guard to about 20 MB.
116. **Windows Defender: steps not yet taken.** The README covers the exclusion workaround and the no-strip rule. Not done: Authenticode code signing, and submitting the binary to Microsoft as a false positive. Switching the Windows shell to `cmd.exe` was also listed, but conflicts with ADR-016. Also: `cmd/gohome/versioninfo.json` holds the version, and nothing in the release steps says to bump it and regenerate `resource_windows.syso`.

## Testing gaps

105. **`TestE2EShellTool` is flaky.** It failed once in a full E2E run on `fix/todo-batch` and once in three runs on `main`, against local-openai. Find out whether the model skips the tool or the check is too strict. On 2026-12-06 a `main` failure had an empty reply (`"\n\n"`) after the tool ran.
19. **The approval-prompt control-character warning was not tested manually.** The model removed raw ESC bytes from its tool calls. Covered by unit tests only.
20. **Bare `rm -rf /` forms were not run live.** The model refused them. They were tested as non-running forms (`false && ...`) and by calling the denylist check directly.

## Shelved

- **chroma syntax highlighting.** Revisit later. If added, highlight a code block only once it is closed, cap the render cache by bytes, and consider a build tag that turns highlighting off.
74. **Auto mode adds about 2 seconds to each tool call that is not whitelisted.** Measured 1.8 to 2.5 seconds per classifier call on the local endpoint. On 2026-12-06 the user found the speed fine. Options if it comes back: run the classifier only for `shell`, `write` and `edit` with a cheap pre-check, or cache verdicts for identical calls within a session.
114. **No usage from the server means no compaction.** If an OpenAI-wire server ignores `stream_options.include_usage`, the token bar does not move and auto-compaction never runs. Fallback would be an estimate (bytes / 4). Decision (2026-12-06): not built. gohome always asks for usage, and the user's LiteLLM proxy returns it on every request. Build this only when a server without usage is in use.

## Ideas

Not planned. Kept from the old `gohome/FUTURE.md`.

- Search across sessions.
- Export a session as Markdown.
- A whitelist for each subagent.
- An approval audit log (what was allowed or denied, and by which rule).
- Show images in the terminal (sixel or kitty protocol). Relates to GOAL.md item 9.
- Fuzz tests and benchmarks for the SSE parsers.
- Click to focus with the mouse.
