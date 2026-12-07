# Follow-up Tasks

Open items, grouped by area. Each item keeps its number; `docs/TODO` refers to items by number. New items take the next free number (next: 132).

## Safety and guard

106. **`git --exec-path` and `git log --output` are not checked by the whitelist.** Like `git -c`, they can run other programs or write files, but a matching `^git` rule still allows them.
107. **Match the whitelist on a parsed command.** Whitelist matching works on raw shell text, and review keeps finding expansion forms that hide banned flags or commands (ANSI-C quotes, assignments, brace expansion, globs such as `find . -delet[e]`). Consider matching on a parsed command (for example with mvdan.cc/sh) instead.
125. **`cd X && cmd` does not match whitelist rules.** Set aside in ADR-011. A model that writes `cd sub && go test ./...` gets an approval prompt even when `^go test` is whitelisted. Item 107 may solve this.
122. **Shell commands that write into `.gohome` are not guarded.** The guard's config folder check covers only `write` and `edit`. A shell command such as `echo ... > .gohome/whitelist.json` can change the whitelist or settings. Known gap, listed as a non-goal in the approval/guard design.
124. **The whitelist file lock does nothing on Windows.** `guard/flock_windows.go` has no-op `lockFile` and `unlockFile`. Two gohome processes choosing **Allow always** at the same time can lose a rule. Low impact.

## Sessions and shell folder

123. **CLI session options (goal 2).** There is no `--resume <id>` and no `--cwd`. Positional arguments are dropped without an error. A failed `--resume` starts a new session with only a log line (`main.go`); it should fail or show a notice.

## Agent and subagents

121. **Subagent result limit.** The child result returned to the parent has no size limit. (The prompt half is done: a `system_prompt` from the model now replaces only the identity section, ADR-019.)

## LLM wire

119. **OpenAI wire: missing tool call IDs and error flags.** Tool calls without an `id` are not given one (`llm/openai/translate.go`), which breaks result matching and ADR-001 linking on some local servers. Tool results also drop `IsError` (`openai/request.go`). The second part is minor.
115. **The classifier failure line names the server model, not the model config.** It says `no answer from Studio-General within 1ms`, while the user picked `local-openai`. Consider showing the config name, or both (`local-openai (Studio-General)`).

## Tools

120. **`write` and `edit` are not atomic, and read-before-edit has no mtime check.** Both use a plain `os.WriteFile` (`tools/write.go`, `tools/edit.go`), so a crash mid-write can leave a partial file. Read-before-edit does not check whether the file changed on disk since it was read. Write to a temp file and rename; store the mtime on read and compare before edit.
118. **`$EDITOR` or `$VISUAL` with arguments does not work.** Values such as `code --wait` or `emacs -nw` fail, because the whole value is passed as the program name (`tui/model_keys.go` and `tui/config_editor.go`, `exec.Command(editor, path)`). This breaks the external editor and `/config` editing. Split the value into words.

## CPU, RAM and responsiveness

98. **Avoidable re-renders.** Line offsets are now cached (UI refresh). Still left: token deltas from a background subagent re-render the focused view even though nothing on screen changed; merge deltas in `Frontend` (for example every 16 ms); and `Frontend.Emit` blocks the agent on every token, although its comment says it does not (`tui/frontend.go`), so fix the comment.
56. **Streaming re-parses the whole entry on every frame.** The render cache is keyed on the full text, so a streaming assistant entry is parsed and wrapped again for each delta. Needs incremental markdown rendering. Related: streamed text is built with `+=` (`agent/turn.go`, `tui/model_agent.go`), so long replies copy more and more text; use a `strings.Builder`.

## TUI

54. **Multi-line paste on Windows submits only the first line.** Bubble Tea v1's Windows console input never set `Paste`, so each pasted Enter submitted. The branch is now on Bubble Tea v2. Still needs a check on Windows Terminal: pending in `docs/reviews/2026-12-07-feat-bubbletea-v2-live-test.md`.
127. **The editor hides the character after a pasted ESC.** On Bubble Tea v2 the paste arrives complete and the editor value keeps it, but `sanitizeText` (editor draw path) drops the ESC and the next character as if they were a 2-byte escape sequence: `X<ESC>QQ Y` shows as `XQ Y`, `echo a<ESC>b tail` as `echo a tail`. Seen 2026-12-07 in tmux. Drop only the ESC, or show it as visible text like `showControls` (`\x1b`). Still to check on Windows Terminal. See `docs/reviews/2026-12-07-feat-bubbletea-v2-live-test.md`.
129. **The windows/amd64 binary is close to the size guard.** It is about 20250 KB against the 20480 KB guard in `.github/scripts/size-guard.sh`. The Bubble Tea v2 port added about 1144 KB. Any new dependency needs a decision first.
130. **Ctrl+Backspace on Windows Terminal opens help.** It sends 0x08, which Bubble Tea v2 reads as ctrl+h and the editor treats as help. Bubble Tea v1 treated it as Backspace.
131. **A skin-tone emoji can vanish in tmux at a narrow width.** In tmux (50 columns wide, resized to 14), the editor line `abcd`+family+`ef `+thumbs-up with skin tone+` `+flag showed no thumbs-up, though `Editor.Render` returns it. The border stayed straight. Likely the Bubble Tea v2 renderer or tmux measures the cluster differently from `uniseg`. Check in iTerm2 and with the renderer.

## Structure and CI

116. **Windows Defender: steps not yet taken.** The README covers the exclusion workaround and the no-strip rule. Not done: Authenticode code signing, and submitting the binary to Microsoft as a false positive. Switching the Windows shell to `cmd.exe` was also listed, but conflicts with ADR-016. (The `versioninfo.json` bump is now a documented release step in AGENTS.md.)

## Testing gaps

19. **The approval-prompt control-character warning was not tested manually.** Covered by unit tests only. Tried again on 2026-12-07: local-openai sends a JSON `\u001b` or a pasted U+202E as plain text (`\u001b`, `\u202E`), never as the character, and the editor could not take a raw ESC byte to test with (on Bubble Tea v2 a pasted ESC now reaches the editor, see item 127). Needs a model that keeps the character, or a scripted server. See `docs/reviews/2026-12-07-smaller-items-and-testing-gaps.md`.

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
