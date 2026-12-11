# Follow-up Tasks

Open items, grouped by area. Each item keeps its number; `docs/TODO` refers to items by number. New items take the next free number (next: 167).

## Safety and guard

106. **`git --exec-path` and `git log --output` are not checked by the whitelist.** Like `git -c`, they can run other programs or write files, but a matching `^git` rule still allows them.
107. **Match the whitelist on a parsed command.** Whitelist matching works on raw shell text, and review keeps finding expansion forms that hide banned flags or commands (ANSI-C quotes, assignments, brace expansion, globs such as `find . -delet[e]`). Consider matching on a parsed command (for example with mvdan.cc/sh) instead.
125. **`cd X && cmd` does not match whitelist rules.** Set aside in ADR-011. A model that writes `cd sub && go test ./...` gets an approval prompt even when `^go test` is whitelisted. Item 107 may solve this.
122. **Shell commands that write into `.gohome` are not guarded.** The guard's config folder check covers only `write` and `edit`. A shell command such as `echo ... > .gohome/whitelist.json` can change the whitelist or settings. Known gap, listed as a non-goal in the approval/guard design.
124. **The whitelist file lock does nothing on Windows.** `guard/flock_windows.go` has no-op `lockFile` and `unlockFile`. Two gohome processes choosing **Allow always** at the same time can lose a rule. Low impact.
132. **"Allow always" stays active when saving the rule fails.** `Whitelist.AddProject` (`guard/persist.go:50-80`) adds the rule in memory before it writes the file. If the write fails (for example a malformed project `whitelist.json`), the user is told the call was allowed once, but the rule stays active for the rest of the session. The flowchart label "saving failed: treated as allow once" is not accurate. Add the rule in memory only after the file is saved, or remove it on failure. Found in `docs/reviews/2026-12-09-simplify-review.md`, like items 133 to 157 (line numbers refer to commit ac88e21).
133. **The interpreter refusal names a random program.** `literalWords.check` (`guard/interp.go:257-263`) ranges over the `interpreters` and `wrappers` maps and names the first key that starts with a partial command word. Map order is random, so a rule such as `^p\S` is refused as "would let perl ..." on one run and "... python ..." on the next. The text shows in startup warnings and the pattern editor. Sort the keys or name every match.
134. **`web_fetch` does not block some IPv6 forms that embed IPv4.** IPv4-compatible addresses (`::7f00:1`, `::/96`) and Teredo (`2001::/32`) pass the checks in `tools/web_fetch.go:78-94`, because `IsLoopback` is false for them and `Unmap` does nothing. Whether they reach a local service depends on OS routing (Linux with `sit0` up routes `::/96`). Low risk.
135. **`suggest` decides `python -m` in two different ways.** `needsFullCommand` uses the normalized word, `buildPrefix` the raw first word (`guard/suggest.go:99, 135`). For `/usr/bin/python3 -m pytest` the suggested pattern ends in `-m`, `ValidatePattern` refuses it, and no suggestion is shown. Fails closed.
136. **Turning on yolo during a classifier call still prompts once.** `SetYolo` clears auto mode, so the re-check after the classifier answers (`guard/check.go:122`) shows the normal prompt even though yolo is now on. Conservative, but may surprise the user.

## Sessions and shell folder

123. **CLI session options (goal 2).** There is no `--resume <id>` and no `--cwd`. Positional arguments are dropped without an error. A failed `--resume` starts a new session with only a log line (`main.go`); it should fail or show a notice.
143. **A broken last compaction line drops all earlier history.** `lastCompactionLine` finds compaction lines by prefix (`session/load.go:51-70`), and `Load` skips every message line before the last one. If that line does not decode (for example it was cut short by a full disk), the history is not replaced, so everything before it is lost and no summary is added (`load.go:201-205`).
165. **Deleting a session in `/resume` leaves its image folder.** The browser's delete (`tui/model_slash.go:201-212`) calls `os.Remove(l.Path)` only, so the `<session name>-images/` folder next to it (ADR-022) stays on disk. `session.RemoveIfBlank` removes both. Remove the folder in the delete callback too, or add one `session.Remove(path)` used by both. Found in `docs/reviews/2026-12-11-simplify-review.md`.
144. **Sessions with the same start time can change order in `/resume`.** `List` uses `sort.Slice` (`session/list.go:46`), which is not stable; `ListChildren` uses `SliceStable`. Low impact, since start times have nanosecond precision.

## Agent and subagents

121. **Subagent result limit.** The child result returned to the parent has no size limit. (The prompt half is done: a `system_prompt` from the model now replaces only the identity section, ADR-019.)
137. **The model name and the client are read under separate locks.** `Turn` reads `ModelSettings()` and then `Client()` (`agent/turn.go:34, 53`). `compact.go:233, 247` and `spawnChild`/`runChild` (`spawn.go:61, 148`) do the same. `/model` is allowed during a run (`tui/model_slash.go:224`), so a switch between the two reads sends model A's name to client B. `ClientAndModel()` exists for this.
138. **A cancel after a child has finished drops its reply.** If the context is cancelled after the child run returned without error, the end reason is "cancelled" and `Spawn` returns an empty result (`agent/spawn.go:200, 241-242`). The parent records an empty error result and the child's reply is lost.
139. **Deny-and-stop with a pending steer leaves two user messages in a row.** `Run` adds the steer to the history and sends `EventSteerDelivered`, then returns the denied error (`agent/run.go:149-161`). The model never answers the steer, and the next input adds a second user message straight after it.
140. **Session swaps run file I/O under the state lock.** The swap function runs while `SessionState.mu` is held (`agent/state.go:71-109`), including the writer close and open in `cmd/gohome/sessions.go`. Every reader of the client or model settings, including `Turn`, waits for that I/O, and the swap function must never call back into the state (noted only in `sessions.go:145`).

## LLM wire

119. **OpenAI wire: missing tool call IDs and error flags.** Tool calls without an `id` are not given one (`llm/openai/translate.go`), which breaks result matching and ADR-001 linking on some local servers. Tool results also drop `IsError` (`openai/request.go`). The second part is minor.
115. **The classifier failure line names the server model, not the model config.** It says `no answer from Studio-General within 1ms`, while the user picked `local-openai`. Consider showing the config name, or both (`local-openai (Studio-General)`).
141. **A stream cut off mid-response is not retried.** A chunked body that ends early gives `io.ErrUnexpectedEOF`, so the error is "sse: unexpected EOF", not `ErrStreamEndedEarly`, and it is never retried (`llm/common/sse.go:97-99`, `stream.go:45-47`). ADR-010 retries early-ended streams. Example: llama.cpp is killed after sending headers but before the first token. Also, at a clean EOF a final event with no closing blank line is still yielded (`sse.go:102-103`; the SSE spec discards it), which turns a cut-off frame into a JSON parse error that is not retried. The existing test covers only a clean early end.
164. **Early stream retries exist only in `Turn`.** `Turn` retries a stream that fails before any output (`agent/turn.go:103-115`, the `sent` flag, retry sites at 150-166 and 235-245). Compaction only checks that the stream ended with a turn end and never retries (`agent/compact.go:265-272`). The auto-mode classifier does neither: it parses whatever text arrived, even from a stream cut off without a turn end (`autoclass/autoclass.go:113-126`). Move both into `common.StreamRequest` (`llm/common/stream.go:139-200`): turn "closed without `EventTurnDone`" into an `EventError(ErrStreamEndedEarly)`, and restart the request under the same retry policy and `OnRetry` when a retryable error comes before the first event. `Turn` then keeps only the image fallback in its retry loop. Behavior change: compaction and the classifier gain early-stream retries (compaction also shows retry notices), a cut-off classifier stream becomes an error, and the retry count may combine HTTP and stream retries. Timeouts stay non-retryable (ADR-010). Relates to item 141. Found in `docs/reviews/2026-12-11-simplify-review.md` (decision C).
142. **The Anthropic parser keeps reading after `message_stop`.** `translateEvents` does not return at `message_stop` (`llm/anthropic/translate.go:237-244`), while the agent stops reading at `TurnDone`. If a proxy keeps the connection open, the goroutines and the connection stay alive until the idle timeout (5 minutes by default), and the timeout error then goes into a channel nobody reads. The OpenAI parser returns at `[DONE]`.

## Config

145. **The setup wizard's repair writes `&` as `\u0026`.** `config.mustMarshal` (`config/repair.go:196-201`) uses `json.Marshal`, which HTML-escapes the nested objects that `CarryOver` re-encodes (`<` and `>` too). A `baseURL` such as `http://h/?a=1&b=2` is saved as `http://h/?a=1\u0026b=2`. The value decodes the same, but the file text changes, against the purpose of `MarshalNoEscape`. Also low: `EnsureConfigFile` (`config/skeleton.go:36-44`) checks with `Stat` and then writes without `O_EXCL`, so a file created in between is overwritten.

## Tools

120. **`write` and `edit` are not atomic, and read-before-edit has no mtime check.** Both use a plain `os.WriteFile` (`tools/write.go`, `tools/edit.go`), so a crash mid-write can leave a partial file. Read-before-edit does not check whether the file changed on disk since it was read. Write to a temp file and rename; store the mtime on read and compare before edit.
118. **`$EDITOR` or `$VISUAL` with arguments does not work.** Values such as `code --wait` or `emacs -nw` fail, because the whole value is passed as the program name (`tui/model_keys.go` and `tui/config_editor.go`, `exec.Command(editor, path)`). This breaks the external editor and `/config` editing. Split the value into words.
146. **`edit`'s CRLF retry can write `\r\r\n`.** The retry for CRLF files turns every `\n` in `new_string` into `\r\n`, even when `new_string` already has `\r\n` (`tools/edit.go:72-76`). Example: `old_string` `"a\nb"` and `new_string` `"x\r\ny"` write `x\r\r\ny`.
147. **A lone ESC in tool output also drops the next byte.** `cleanText` (`tools/clean_text.go:57-58`) treats ESC and the byte after it as a 2-byte sequence. That byte can be a `\n`, or the first byte of a multi-byte character, whose other bytes are then dropped as invalid: `"a\x1b\nb"` becomes `"ab"`. Same cause as item 127 in the TUI sanitizer. The two sanitizers also differ on the C1 CSI byte (`0x9b`): `tools` keeps its body, the TUI removes it.
148. **A command that ends right at its deadline is reported as timed out.** `ShellTool.Execute` checks `ctx.Err()` after `Wait` returns (`tools/shell.go:249`). A command that finished just as the deadline passed is reported as "timed out" with an error, and the folder change from a final `cd` is lost. Example: `timeout_ms: 1000` with `sleep 0.99; cd sub`.
159. **JPEG EXIF orientation is not applied.** `internal/image` decodes the pixels as stored, so a rotated phone photo may be sent sideways. Read the orientation tag and rotate before resizing. Known limitation in ADR-022.
160. **Headless images are only checked from the header.** `--image` (`cmd/gohome/headless.go` `checkImageFlags`) and the JSONL `images` field (`headless/frontend.go` `checkImages`) call `image.CheckPaths`, which reads the header only. A file with a valid header but a corrupt body passes the check, then fails in `image.Process`: it is dropped with a notice, the prompt is still sent without it, and the exit code is 0. A full decode in the check would make `--image` exit 2 and skip the JSONL message, as documented.

## CPU, RAM and responsiveness


## TUI

163. **Show a pasted image path in the editor as `[image N]`.** Clipboard paste (ADR-023) types the full path of the saved image. The editor should store the path and show a tag that the cursor, backspace and line wrapping treat as one unit. A setting may choose between the tag and the path.
54. **Multi-line paste on Windows submits only the first line.** Bubble Tea v1's Windows console input never set `Paste`, so each pasted Enter submitted. The branch is now on Bubble Tea v2. Still needs a check on Windows Terminal: pending in `docs/reviews/2026-12-07-feat-bubbletea-v2-live-test.md`.
127. **The editor hides the character after a pasted ESC.** On Bubble Tea v2 the paste arrives complete and the editor value keeps it, but `sanitizeText` (editor draw path) drops the ESC and the next character as if they were a 2-byte escape sequence: `X<ESC>QQ Y` shows as `XQ Y`, `echo a<ESC>b tail` as `echo a tail`. Seen 2026-12-07 in tmux. Drop only the ESC, or show it as visible text like `showControls` (`\x1b`). Still to check on Windows Terminal. See `docs/reviews/2026-12-07-feat-bubbletea-v2-live-test.md`.
129. **The windows/amd64 binary is close to the size guard.** It was about 20250 KB against a 20480 KB guard; image input (ADR-022) raised the guard to 22528 KB and the binary to about 20945 KB in `.github/scripts/size-guard.sh`. The Bubble Tea v2 port added about 1144 KB. Any new dependency needs a decision first.
130. **Ctrl+Backspace on Windows Terminal opens help.** It sends 0x08, which Bubble Tea v2 reads as ctrl+h and the editor treats as help. Bubble Tea v1 treated it as Backspace.
131. **A skin-tone emoji can vanish in tmux at a narrow width.** In tmux (60 columns wide, resized to 14), the editor line `abcd`+family+`ef `+thumbs-up with skin tone+` `+flag showed no thumbs-up, though `Editor.Render` returns it. The border stayed straight. Likely the Bubble Tea v2 renderer or tmux measures the cluster differently from `uniseg`. Check in iTerm2 and with the renderer.
149. **The context warning never clears and always says "80%".** `contextNotice` (`tui/model_agent.go:505-517`) is set once and never reset, so after auto-compaction or `/new` the line still reads "Context 80% full -- consider /new...". The text says "80%" even when the warn threshold in settings is different. A subagent's usage also sets it, and it shows in the main view.
150. **OSC 8 links are not closed at wraps, cuts or the viewport edge.** Markdown links open an OSC 8 sequence (`tui/markdown.go:399-413`), but `sgrState` and the wrap and truncate helpers track only SGR. If the closing part is scrolled out of view, the link can run on over the spinner, editor and status bar, depending on the terminal.
151. **A tool with empty output can take a later result.** A tool entry counts as waiting while `ToolResult == ""` (`tui/model_agent.go:152`, `history_convert.go:69`). A tool that returned empty output can therefore be matched with a later result whose tool_use ID is empty.
152. **Small TUI issues.**
    - Help overlay: Down adds to the scroll with no upper limit until the next render (`help_overlay.go:84-85`), so the first Up presses after a fast burst do nothing visible.
    - `/config` overlay: typing in the filter can leave the selected action out of view (`config_overlay.go:183-195`).
    - `/tokens` with no focused view does nothing and leaves the old status message (`model_slash.go:58-63`).
    - Setup wizard: the Cancel item says "discard and go back" but closes the wizard (`config_wizard.go:527`).
    - File search: results with the same score keep the order `fd` returned (`filesearch.go:258`).
    - The mouse hint uses `time.Now()`, not the injectable `m.now` (`model.go:651`, `statusbar.go:98`).
    - Below 10 columns of content a notice is not wrapped, so one with a newline counts as one line but draws two (`chat.go:456-459`). List items never go below 10 columns (`markdown.go:188-191`).

## Structure and CI

166. **govulncheck reports three net/http findings.** GO-2026-7049, GO-2026-7051 and GO-2026-7052 are found in `net/http` of Go 1.26.11 (fixed in 1.26.12), and the last two also in `golang.org/x/net` v0.63.0 (fixed in v0.64.0). `main` and `refactor/simplify-2` report the same, so CI's govulncheck check is expected to fail until the `go` line in `go.mod` and x/net are raised. Found in the live test `docs/reviews/2026-12-11-refactor-simplify-2-live-test.md`.
116. **Windows Defender: steps not yet taken.** The README covers the exclusion workaround and the no-strip rule. Not done: Authenticode code signing, and submitting the binary to Microsoft as a false positive. Switching the Windows shell to `cmd.exe` was also listed, but conflicts with ADR-016. (The `versioninfo.json` bump is now a documented release step in AGENTS.md.)
153. **A TUI startup error leaves a blank session file.** `runTUI` returns early (`cmd/gohome/tui.go:53-66`) after `newApp` has created the session file, which skips `session_end`, `closeWriter` and `removeBlank`. Example: `"autoMode": {"model": "typo"}` is not checked at load, so every TUI start fails and leaves a blank file. Headless mode uses a `defer` and is not affected.
154. **`pages.yml` still deploys from the `docs/flowchart` branch.** The workflow triggers on that branch (`.github/workflows/pages.yml:9`), which was squash-merged in #73 and is stale. A push to it would deploy old docs over `main`'s.
155. **Log and `--silent` edge cases.** If `setupLogging` fails (`cmd/gohome/main.go:72-76`), slog's default logger writes to stderr: over the TUI, and ignoring `--silent` in headless mode. `app.go:194` and the whitelist warnings in `headless.go:127` also write to stderr under `--silent` (may be intended). `--version` exits 1 when the working folder was deleted or HOME is unset (`main.go:44-53`), although it needs neither.

## Testing gaps

19. **The approval-prompt control-character warning was not tested manually.** Covered by unit tests only. Tried again on 2026-12-07: local-openai sends a JSON `\u001b` or a pasted U+202E as plain text (`\u001b`, `\u202E`), never as the character, and the editor could not take a raw ESC byte to test with (on Bubble Tea v2 a pasted ESC now reaches the editor, see item 127). Needs a model that keeps the character, or a scripted server. See `docs/reviews/2026-12-07-smaller-items-and-testing-gaps.md`.
156. **Paths with no test.** `/model <name>` (only the selector path is tested); the shell "failed to start" branch that is not a context error (`tools/shell.go`); `Request.Retry` through a real client (only a fake client uses it).
157. **Tests that do not prove what they claim.** Fix each one when step 5 of the simplify plan touches its file.
    - `TestBash_ContextCancelled` (`tools/shell_test.go:77-112`) cancels before or after the process starts, by chance.
    - The "denylist first" subtest in `guard/configdir_test.go:155-167` cannot test the order: a shell call is never a config write.
    - `TestLoadWhitelist_ProjectPathForwarded` (`guard/load_whitelist_test.go:99-115`) never checks the file.
    - `TestSlashResumeWithFilterPreFills` never checks that the filtered-out session is hidden. The Esc steps in the resume and model integration tests wait for "─", which is in every frame.
    - `cmd/gohome/main_test.go:142-152, 265-269` sleep a fixed 50 or 100 ms and may fail on slow `-race` runners.
    - `TestOpenExternalEditorReturnsCmd` and `TestCtrlGOpensExternalEditor` leave a `gohome-*.md` file in the temp folder on each run.

## Shelved

- **chroma syntax highlighting.** Revisit later. If added, highlight a code block only once it is closed, cap the render cache by bytes, and consider a build tag that turns highlighting off.
74. **Auto mode adds about 2 seconds to each tool call that is not whitelisted.** Measured 1.8 to 2.5 seconds per classifier call on the local endpoint. On 2026-12-06 the user found the speed fine. Options if it comes back: run the classifier only for `shell`, `write` and `edit` with a cheap pre-check, or cache verdicts for identical calls within a session.
114. **No usage from the server means no compaction.** If an OpenAI-wire server ignores `stream_options.include_usage`, the token bar does not move and auto-compaction never runs. Fallback would be an estimate (bytes / 4). Decision (2026-12-06): not built. gohome always asks for usage, and the user's LiteLLM proxy returns it on every request. Build this only when a server without usage is in use.
161. **A read of an already attached image sends it twice.** Seen in the 2026-12-10 live test of `feat/image-input`. A bare relative name such as `shot.png` in a message is attached, and when the model then calls `read` on the same file the image goes to the model a second time. Decide whether `read` should reuse the attached image. Low priority. (The live test also reported no notice for a text file named `bad.png`; a re-check on 2026-12-10 showed the notice `Could not attach image ...: not a supported image` in both the TUI and headless mode, so that part is not a bug.)
162. **The image fallback also fires on 4xx errors that have nothing to do with images.** When the history holds an image, any non-retried 4xx (401 or 403 for a bad key, 404 for a wrong model, a 400 for context overflow) makes one extra request without images, shows "The server rejected the request with images...", and keeps images off for that model for the rest of the session. The real error is still reported. Options: skip the fallback for 401, 403 and 404, and turn images back on when the text-only retry fails the same way. See ADR-022. Found in the final review of `feat/image-input` (2026-12-10).

## Ideas

Not planned. Kept from the old `gohome/FUTURE.md`.

- Search across sessions.
- Export a session as Markdown.
- A whitelist for each subagent.
- An approval audit log (what was allowed or denied, and by which rule).
- Show images in the terminal (sixel or kitty protocol). Relates to GOAL.md item 9. Image input is done (ADR-022); this is only about showing them.
- Fuzz tests and benchmarks for the SSE parsers.
- Click to focus with the mouse.
