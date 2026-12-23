# Follow-up Tasks

Open items, grouped by area, most important first within each area. `docs/TODO` and `docs/MANUAL_TESTING.md` refer to items by number. Each item keeps its number; new items take the next free number (next: 96).

The list was checked against the code and renumbered from 1 on 2026-12-11, at commit 5f7b655. The items fixed on branch fix/followup-tasks (#96) were removed on 2026-12-12; line numbers now refer to that branch after its last merge (c64b9fa plus the final fix wave). Item numbers in older commits, the CHANGELOG and old reviews refer to the old list.

Items 58 to 62 and 68 were done on branch fix/followup-58-68 (#98) and removed on 2026-12-18. One bullet of 60 was closed as a decision, not a change: read state is not restored on resume, so the model reads a file again before it edits it after a resume. This is safe and costs one read.

Items 66 and 69 to 72 (all of the "Agent and subagents" section at the time) were done on branch fix/followup-agent-items (#101) and removed on 2026-12-19. Plan: `docs/reviews/2026-12-19-followup-agent-items-plan.md`.

## Safety and guard

3. **Shell commands that write into `.gohome` or a skill folder are not guarded.** The guard's config folder check covers only `write` and `edit`, for `.gohome` and for `.agents/skills` (ADR-026) (`isConfigWrite`, `guard/configdir.go:35-37`). A shell command such as `echo ... > .gohome/whitelist.json` can change the whitelist or settings. Redirects never match a whitelist rule, so the gap shows in auto and yolo mode, and with rules such as `^cp `. Known gap, listed as a non-goal in the approval/guard design.
4. **`cd X && cmd` does not match whitelist rules.** Set aside in ADR-011. A model that writes `cd sub && go test ./...` gets an approval prompt even when `^go test` is whitelisted. Low impact: ADR-012 notes that models rarely add a `cd` now. Parsing the command would solve this. The old fix for the glob problem (refusing unquoted `*`, `?`, `{`, `[` and `${`) did not parse commands, so this stays open.
56. **git flags that write files or run programs are not refused.** `unsafeAt` (`guard/interp.go:404`) refuses only `-c`, `--config-env`, `--exec-path` and `--output`. A matching `^git` rule still allows these: `format-patch -o` and `--output-directory`, `archive -o`, `--upload-pack`, `--receive-pack`, `--exec=`, `--ext-diff`, `--textconv`, `-O<orderfile>`, `--open-files-in-pager`, and `-p` or `--paginate` (which run a pager program).
57. **PowerShell quoting differs from the guard's quote scanner.** The scanner (`stripQuotes`, `guard/interp.go:35`; `maskQuotes`, `guard/sudo.go:33`; `unquotedAny`, `interp.go:500`) treats `\` as an escape, but PowerShell does not. Example: `find "a\" -del* "b\"` is allowed on Windows. Low risk, because PowerShell does not expand globs for native programs. It affects every quote-aware check.
65. **Decide later: keep yolo and auto as one mode value in the guard.** Today they are two `atomic.Bool` fields, and only the setters keep them from both being on (`guard/check.go:25-26`, `guard/auto.go:39-63`). One `mode` value would make that rule part of the type, and the store-order comment could go. Medium risk, because this is safety code. The only change in behaviour is at one instant inside `SetYolo(true)`. Details: C-G4 in `docs/reviews/2026-12-15-simplify-binary-size-review.md`.

## Agent and subagents

73. **local-openai still sometimes loads a skill again after `/<skill-name>`.** Follow-up 72 added a line to the skill list intro ("If a skill's text is already in the conversation, follow it without loading it again"). In the live test of branch fix/followup-agent-items (`docs/reviews/2026-12-19-fix-followup-agent-items-live-test.md`), `--prompt "/secret-word ..."` made an extra `skill` call in 1 of 4 runs on `local-openai` (4 of 4 on `main`) and 0 of 4 on `local-direct-anthropic` (2 of 4 on `main`). It costs one extra round trip on a slow local model (GOAL.md goal 4). Options: a short note in the `[Skill loaded by user: ...]` block itself saying the skill is already loaded, or have the `skill` tool answer "already loaded" when the skill's text is in the history. Check how often it happens over more runs first.

74. **Minor skill loading gaps.** Deferred in the branch review (`docs/reviews/2026-12-19-feat-skill-loading-review.md`, "Deferred (minor)"), plus two text gaps found at the v1.0.0-dev5 release prep:
    - An alias folder that sorts before the real folder gets a false "differs from the folder name" warning, and with no `name` key the skill takes the link's name (`skills/scan.go`).
    - Two skills from the same source with one frontmatter name get the wording "a project skill has the same name" (`skills/scan.go`).
    - A live `/<skill-name>` message shows no sign the skill loaded; only the resume view shows `Loaded skill: <name>` (`agent/run.go`).
    - A UTF-8 BOM, or trailing spaces on a `---` line, skip the skill (`skills/scan.go`, `frontmatter`).
    - No TUI snapshot of a resumed session with a skill block.
    - A symlinked skill folder that Scan skipped (for example, bad frontmatter) is not protected at its target.
    - The headless refusal text `configRefusedMsg` (`headless/policy.go:46`) says "gohome config files", but it also covers skill folders.
    - The help overlay (`tui/help.go`) lists `/skills` but not `/<skill-name>`.

88. **The model often does not take a "deny and steer" message as a message from the user.** The text is sent as a bare error result of the tool (`errorResult(dec.SteerMessage)`, `agent/run.go:558`), and nothing says that the user denied the call and wrote it. In the live test of 2026-12-24 (`docs/reviews/2026-12-24-feat-headless-control-live-test.md`) both local models called it an injected instruction and did not follow "Reply with only the word PINEAPPLE" in 8 of 8 runs, and one answer said that the command had run. With "Do not create it. Say OK." (step CT3 of `docs/MANUAL_TESTING.md`) the model did answer OK in 3 of 5 runs. The TUI of `main` does the same. Option: put a line before the text, as `DenyContinueMsg` does (`guard/guard.go:21`), for example "The user denied this call and says:".

95. **A call of a tool that does not exist is offered for approval.** The guard is asked before the tool is looked up (`agent/run.go:528`, `:563`), so the user sees a prompt for a call that cannot run. Only after an allow does the model get `unknown tool`. Seen twice in the live test of 2026-12-24, and `main` has it too. Option: look up the tool first.

## TUI

32. **Multi-line paste on Windows submits only the first line.** Bubble Tea v1's Windows console input never set `Paste`, so each pasted Enter submitted. gohome is now on Bubble Tea v2 (#86), which reads a bracketed paste on Windows as one paste event. Still needs a check on Windows Terminal: `docs/MANUAL_TESTING.md` check W1.
34. **The windows/amd64 binary is close to the size guard.** The guard in `.github/scripts/size-guard.sh` is 22528 KB (raised from 20480 KB for image input, ADR-022). At ecc4a6e (v1.0.0-dev5) the unstripped windows/amd64 build is 20,663,808 B, about 20,179 KB, about 2,349 KB below the guard; darwin/amd64 is 20,589,792 B and darwin/arm64 19,439,426 B. The Bubble Tea v2 port added about 1144 KB, image input about 620 KB, clipboard paste about 150 KB and the YAML library for skills about 341 KB (ADR-026). Any new dependency needs a decision first. The 2026-12-15 review (`docs/reviews/2026-12-15-simplify-binary-size-review.md`) measured 21,168 KB at `eb7e7ae`. Decisions from it: charset decoding in `web_fetch` stays (it costs about 0.9 MB); chroma lexers are now stored compressed in `internal/lexers` (A-S5); `-trimpath` (about 83 KB) is skipped for now; the copied chroma formatter and style and the goldmark parser change (about 550 KB) are not done. After A-S5 (2026-12-15, `refactor/simplify-pass-2`): darwin/arm64 18,981,314 B (was 20,497,362), windows/amd64 20,185,600 B (about 19,713 KB, about 2,815 KB below the guard; was 21,673,472 B), darwin/amd64 20,102,464 B.
37. **A skin-tone emoji can vanish when the terminal does not report grapheme width (mode 2027).** In tmux (60 columns wide, resized to 14), the editor line `abcd`+family+`ef `+thumbs-up with skin tone+` `+flag showed no thumbs-up, though `Editor.Render` returns it. Likely cause: Bubble Tea v2 measures width with wcwidth unless the terminal answers the mode 2027 query. wcwidth counts the thumbs-up with skin tone as 4 columns and the family as 6, but the editor (`uniseg`) counts 2 each, so the renderer sees a row wider than the screen and drops the cluster. Drawing the frame at 14 columns into an ultraviolet buffer loses the cluster with wcwidth and keeps it with grapheme width. Options: lay out editor rows with the renderer's width method, or accept it in terminals without mode 2027. Check in iTerm2.
41. **Show a pasted image path in the editor as `[image N]`.** Clipboard paste (ADR-023) types the full path of the saved image (`tui/clipboard_paste.go:60`). The editor should store the path and show a tag that the cursor, backspace and line wrapping treat as one unit. A setting may choose between the tag and the path.
63. **Small session, config and TUI follow-ups.**
    - `session.Remove` leaves the image folder when the session file is already missing (`session/list.go:278-282`).
    - `TestListSameStartTimeKeepsOrder` relies on name order without saying so (`session/list_test.go:245`).
    - `EnsureConfigFile` leaves an empty or partial file if the write fails (`config/skeleton.go:35`).
    - No test for `--resume` with no sessions starting a new session.
    - Rewrap the `pendingToolEntry` comment (`tui/model_agent.go:200-202`).
    - An empty editor value gives an `exec.Command("")` error (`tui/config_editor.go`).
    - `HardWrapText` closes only the link, not SGR, on a segment's last line (`tui/ansi.go:107-125`).
    - No test for a link inside a table cell or list item.
64. **Two small issues seen in the 2026-12-12 live test.** Not compared with `main` (`docs/reviews/2026-12-12-followup-tasks-live-test.md`).
    - After compaction the status bar keeps the old token usage until the next request.
    - A new whitelist file written by "Allow always" contains `"tools": null`.

76. **A prompt can be answered by keys meant for the editor.** An approval or question prompt takes the keys as soon as it shows. A user who is typing at that moment can answer it by accident: Enter picks the first row, and a digit picks a row (`tui/model_keys.go`, `handleKeyMsg`). Seen as a risk in the design of the `question` tool (ADR-030), and older for approvals. Option: ignore keys for a short time after a prompt opens, for both kinds.

77. **Small `question` tool follow-ups.** From the branch review (`docs/reviews/2026-12-22-feat-question-tool-review.md`).
    - Keycap emoji (`1️⃣`) and some Indic text shift a description by a column, because `VisualWidth` (`tui/ansi.go:32`) and Lip Gloss measure them differently. This affects every view.
    - After a resize to a narrower window, a long typed answer shows its start, without the cursor, until the next key (`tui/question_render.go`, `renderRows`).
    - A JSONL `text` answer may hold line breaks, so one answer can look like two in the result (`headless/question.go`, `checkAnswers`).
    - In a subagent the key line says `Esc: stop the run`, but only the subagent stops. The spinner says `(Esc Esc to cancel)` while a prompt is open, also for approvals.

## Background runs

Added with ADR-031 on branch feat/background-runs (2026-12-23).

78. **Windows background runs.** Ctrl+Z and `/background` show a notice, and a closed console ends gohome as before (`backgroundSupported`, `cmd/gohome/background.go:22`; `signals_windows.go`, `stdio_windows.go`). The session lock already works there (`session/lock_windows.go`). To do:
    - Try `FreeConsole` for a planned detach, so the process lets go of its console and the run goes on.
    - Test whether the Windows OpenSSH server kills the process tree when the connection drops. If it does, a lost connection cannot park the run.
    - Handle the console close event as a clean stop (Windows gives about 5 seconds before it kills the process), so the session file is complete.

79. **Small background run follow-ups.** Found in the reviews of branch feat/background-runs.
    - A message typed into the view of a running subagent that the subagent never reads is lost when the session is in the background. `nextBackgroundInput` returns only the main steer (`tui/background.go:93`), and the child steer channel is not read. In the TUI the message goes back to the editor.
    - A wrong cached sudo password is used again for later sudo calls in the background. `decideBackground` keeps the password it was given (`tui/background.go:77`). The TUI drops it after a rejection (`tui/model_agent.go:196`).
    - The approval prompt does not say when it ignores keys: in the first second at a parked call that is shown again, and after the Ctrl+Z menu (`guardPrompts`, `tui/model_approval.go:19`). A user who presses a key at once sees nothing happen.
    - A message sent at the same moment as the detach can be lost. There is a very short window between the Model returning the send command (`sendInputCmd`, `tui/model_agent.go:570`) and Bubble Tea starting it. `Handover` covers a lost terminal, but the menu path (`pickBackground`, `tui/background_menu.go:155`) takes only the queued messages.

Items 80 to 87 are from the review of the whole branch.

80. **No "not now" at a parked prompt that is shown again.** Ctrl+C answers the open prompt with a deny (`handleCtrlC`, `tui/model_keys.go:45`), so quitting there refuses the call. Only a closed terminal parks it again. Quitting at such a prompt could park the call again instead.

81. **Stop could signal a wrong process when `~/.gohome` is shared between containers or hosts.** The viewer sends SIGINT to the pid in the lock file (`runWatch.stop`, `cmd/gohome/viewer.go:125`). `LockInfo` (`session/lock.go:24`) has no host name and no process start time, so the viewer cannot tell that the pid belongs to another container or host, where the same number can be another process.

82. **gohome does not start where file locks are not supported.** On such a file system the lock call fails with ENOLCK or ENOTSUP, `lockSession` passes the error on (`cmd/gohome/sessions.go:62`), and gohome exits with `cannot lock the session` (`openNew`, `cmd/gohome/app.go:261`). Decide between a clear message that names the cause and running without a lock.

83. **`--resume` fails when another idle gohome is open in the folder.** The blank session of the other process is the newest one, `findSaved` picks it (`cmd/gohome/app.go:291`), and its lock is held in the foreground. The error says to use `--session <id>`. Consider skipping sessions that are held in the foreground.

84. **A panic in the background leaves no trace.** `redirectStdio` points stderr at the null device (`cmd/gohome/stdio_unix.go:15`), so the Go runtime prints the panic and the stack trace to nowhere. Point fd 2 at the log file instead.

85. **Refusal texts say "headless" in a background run.** The deny, auto and yolo policies use `headless.Decide`, whose messages name the headless policy, headless runs and `GOHOME_SUDO_PASSWORD` (`headless/policy.go:45-54`). The model, and the user who reads the session later, get the wrong reason.

86. **A subagent left parked after its parent moved on shows its open call as "running" in the read-only view.** `historyToTimeline` gives a call with no result the status `pending` (`tui/history_convert.go`), and the chat draws that as `running` (`tui/chat.go:512`). Nothing runs there.

87. **Small test gaps in background runs.**
    - No test for a parked subagent whose session file exists but does not load. `TestResumeParked_ChildCannotResume` covers a missing file and a child that is no longer parked (`agent/park_test.go:561`).
    - `TestTryLock_SucceedsWhileProbed` depends on timing: it passes without a retry when no probe holds the lock at that moment (`session/lock_test.go:166`).

## Control mode

ADR-032, `docs/CONTROL.md`. Items 89 to 92 were found in the reviews of branch feat/headless-control and left as they are. 89 and 91 were seen again in the live test of 2026-12-24, and 93 was found there. 93 (what a broad pattern is) was closed in `docs/CONTROL.md` on that branch and removed on 2026-12-24.

89. **SIGTERM right after a parked session is reopened loses the parked call.** Until the call is asked again no prompt is open, so SIGTERM cancels the run (`cmd/gohome/control.go:135`). In auto mode the time is longer, because the classifier runs first. `docs/CONTROL.md` tells callers to wait for the request. Parking there needs extra state, because in yolo mode the call can already be running.

90. **A repeated tool call id could make a resent answer fit the next prompt.** The id of a prompt is the tool call id of the model server (`control/prompt.go:133`, `:256`), and an answer is matched only by that id (`:82`). If a server repeats ids, an `allow` that the caller sends twice could allow the next call. `docs/CONTROL.md` says to send each answer once. Not seen with the local models. Option: an optional serial in `approval_request`, checked only when the answer carries it. This needs no new protocol version.

91. **A session whose project folder was deleted cannot be shown or deleted.** `--list-sessions` lists it, but `--show-session` and `--delete-session` need `--cwd`, and a missing folder is a usage error (`enterDir`, `cmd/gohome/main.go:183`). Making the folder again works around it.

92. **A cancel at the very end of a run can give `rewound` and then `run_end` with `done`.** When the cancel comes after the last check of the context (`agent/run.go:87`) and before the deferred `endCancelled` (`:65-69`), the message is removed but the run returns no error. The window is very small, and the TUI has it too.

## Structure and CI

43. **Windows Defender: steps not yet taken.** The README covers the exclusion workaround and the no-strip rule. Not done: Authenticode code signing, and submitting the binary to Microsoft as a false positive. Switching the Windows shell to `cmd.exe` was also listed, but conflicts with ADR-016. (The `versioninfo.json` bump is now a documented release step in AGENTS.md.)
67. **Check whether Windows Defender still flags gohome.** The application manifest (`gohome.manifest`) was meant to be one of the Defender mitigations in #39, but it was never embedded: `versioninfo.json` used the key `ManifestFilename`, while goversioninfo reads `ManifestPath`. It was removed on 2026-12-15 (E-P1 in `docs/reviews/2026-12-15-simplify-binary-size-review.md`), so the exe is unchanged. To do:
    - Scan a current release build with Defender, and note whether it is flagged and under which name.
    - If it is flagged, one option to test is embedding a manifest: `asInvoker`, Windows 10/11 `supportedOS`, the `ManifestPath` key, a fixed assembly version, and a `go generate` run. A bad manifest stops the exe from starting, so run it on Windows before a release.
    - Update `docs/old/windows-defender.md` with the result.

    Related: 43.

75. **ADR-004 still names `config.LoadAnnotated`, which is gone.** ADR-028 removed `LoadAnnotated` and the read-only `/config` overlay. ADR-004 still says "`Load` and `LoadAnnotated` repeated the merge rules" and "`LoadAnnotated` reports a key as coming from the project when the project file sets it, else from the global file, else from the default". The settings editor now shows the source of a value instead: a grey row shows `(global)` or `(default)`. An edit to ADR-004 was made and then reverted on branch feature/modelconfig-ui-upgrade, because the ADR file says not to edit an accepted record. To do: decide whether to mark ADR-004 as amended by ADR-028 or leave it as history.

## Testing gaps

49. **The approval-prompt control-character warning was not tested manually.** Covered by unit tests only. Tried again on 2026-12-07: local-openai sends a JSON `\u001b` or a pasted U+202E as plain text (`\u001b`, `\u202e`), never as the character, and the editor could not take a raw ESC byte to test with. A pasted ESC now reaches the editor (only the ESC is dropped, `docs/MANUAL_TESTING.md` check W4), so this may be testable now. Needs a model that keeps the character, or a scripted server.

94. **sudo with a password in control mode was not tested live on macOS.** It needs the user's own password. On Linux it was tested with sudo-rs and sudo 1.9.17p2 (`docs/reviews/2026-12-24-feat-headless-control-live-test.md`). To do: in a `--control` run on macOS ask for `sudo id -un`, answer with a wrong and then with the right `sudo_password`, and search stdout, the log and the session file for the password.

## Shelved

50. **The image fallback also fires on 4xx errors that have nothing to do with images.** When the history holds an image, any non-retried 4xx (401 or 403 for a bad key, 404 for a wrong model, a 400 for context overflow) makes one extra request without images, shows "The server rejected the request with images...", and keeps images off for that model for the rest of the session (`agent/turn.go:104-115`, `common.IsRejected`). The real error is still reported. Options: skip the fallback for 401, 403 and 404, and turn images back on when the text-only retry fails the same way. See ADR-022. Found in the final review of `feat/image-input` (2026-12-10). Another case, from the branch review: when the first attempt fails in-stream before any event and the stream retry gets a 4xx, the fallback does not run, because the 4xx comes inside the stream and not from `client.Stream`. The error is shown, and the next turn falls back.
51. **Auto mode adds about 2 seconds to each tool call that is not whitelisted.** Measured 1.8 to 2.5 seconds per classifier call on the local endpoint. On 2026-12-06 the user found the speed fine. Options if it comes back: run the classifier only for `shell`, `write` and `edit` with a cheap pre-check, or cache verdicts for identical calls within a session.
52. **No usage from the server means no token bar or context warning.** If an OpenAI-wire server ignores `stream_options.include_usage`, the token bar does not move and the context warnings never fire. Auto-compaction still runs: with no reported usage, the pre-turn check (`estimateTokens`, `agent/compact.go:67-79`) estimates the system prompt and history as bytes / 4. Decision (2026-12-06): no estimate for the display. gohome always asks for usage, and the user's LiteLLM proxy returns it on every request. Build this only when a server without usage is in use. Also: an OpenAI-wire reply ends without waiting for `[DONE]` only once usage is in (`openai/translate.go`), so a server that sends no usage and also keeps the body open after `finish_reason` still waits for the idle timeout.
53. **A read of an already attached image sends it twice.** Seen in the 2026-12-10 live test of `feat/image-input`. A bare relative name such as `shot.png` in a message is attached, and when the model then calls `read` on the same file the image goes to the model a second time (`tools/read.go:118`, `readImage` always returns the image). Decide whether `read` should reuse the attached image. Low priority.
54. **chroma syntax highlighting.** Highlighting is built in (`tui/markdown.go:80-97`). Revisit later whether to keep it. Decision (2026-12-15): keep every language. The lexer files are now stored gzip-compressed in `internal/lexers`, a copy of chroma's `lexers` package (A-S5 in `docs/reviews/2026-12-15-simplify-binary-size-review.md`; saves about 1.5 MB, startup about 6 ms slower). Not done: a block still streaming is highlighted again, uncached, on every render (`markdown.go:86-90`; only the cache waits for the closing fence); the cache is capped at 256 entries, not by bytes (`markdown.go:409`); no build tag turns highlighting off.

## Ideas

Not planned. Kept from the old `gohome/FUTURE.md`.

- Search across sessions. (The `/resume` filter matches only titles and times, in the current folder.)
- Export a session as Markdown.
- A whitelist for each subagent.
- An approval audit log (what was allowed or denied, and by which rule). Each decision is already written as an `approval` event in the session file, but without the matching rule and not across sessions.
- Show images in the terminal (sixel or kitty protocol). Relates to GOAL.md item 9. Image input is done (ADR-022); this is only about showing them.
- Fuzz tests and benchmarks for the SSE parsers.
- Click to focus with the mouse.
