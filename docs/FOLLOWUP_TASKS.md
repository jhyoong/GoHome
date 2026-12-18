# Follow-up Tasks

Open items, grouped by area, most important first within each area. `docs/TODO` and `docs/MANUAL_TESTING.md` refer to items by number. Each item keeps its number; new items take the next free number (next: 70).

The list was checked against the code and renumbered from 1 on 2026-12-11, at commit 5f7b655. The items fixed on branch fix/followup-tasks were removed on 2026-12-12; line numbers now refer to that branch after its last merge (c64b9fa plus the final fix wave). Item numbers in older commits, the CHANGELOG and old reviews refer to the old list.

## Safety and guard

3. **Shell commands that write into `.gohome` are not guarded.** The guard's config folder check covers only `write` and `edit` (`isConfigWrite`, `guard/configdir.go:36-38`). A shell command such as `echo ... > .gohome/whitelist.json` can change the whitelist or settings. Redirects never match a whitelist rule, so the gap shows in auto and yolo mode, and with rules such as `^cp `. Known gap, listed as a non-goal in the approval/guard design.
4. **`cd X && cmd` does not match whitelist rules.** Set aside in ADR-011. A model that writes `cd sub && go test ./...` gets an approval prompt even when `^go test` is whitelisted. Low impact: ADR-012 notes that models rarely add a `cd` now. Parsing the command would solve this. The old fix for the glob problem (refusing unquoted `*`, `?`, `{`, `[` and `${`) did not parse commands, so this stays open.
56. **git flags that write files or run programs are not refused.** `unsafeAt` (`guard/interp.go:404`) refuses only `-c`, `--config-env`, `--exec-path` and `--output`. A matching `^git` rule still allows these: `format-patch -o` and `--output-directory`, `archive -o`, `--upload-pack`, `--receive-pack`, `--exec=`, `--ext-diff`, `--textconv`, `-O<orderfile>`, `--open-files-in-pager`, and `-p` or `--paginate` (which run a pager program).
57. **PowerShell quoting differs from the guard's quote scanner.** The scanner (`stripQuotes`, `guard/interp.go:35`; `maskQuotes`, `guard/sudo.go:33`; `unquotedAny`, `interp.go:500`) treats `\` as an escape, but PowerShell does not. Example: `find "a\" -del* "b\"` is allowed on Windows. Low risk, because PowerShell does not expand globs for native programs. It affects every quote-aware check.
58. **After a plain deny, later tool calls in the same message still go to approval.** `Run` keeps going through the other tool calls of the message and only returns the first denial at the end (`agent/run.go:115-147`). The user may have to answer prompts for calls that no longer matter. Check against ADR-009 before changing.
59. **Small guard follow-ups.**
    - `literalWords.check` sorts twice in the interpreter refusal (`guard/interp.go:260-268`): `sortedKeys` and then `slices.Sort`.
    - Reflow the `hasUnsafeForm` doc comment (`guard/interp.go:349-352`).
    - No test for sudo on the yolo-after-classifier path.
    - The `g_auto_recheck -> g_suggest` edge label could say "turned off, yolo not on" (`tui/flowchart_nodes_guard_test.go:118`).
    - The `Suggest` tests (`guard/suggest.go:43`) have no case with `?` and none with `${`.
    - `Suggest` does not refuse `$'...'` while `Allows` does. This predates the branch.
65. **Decide later: keep yolo and auto as one mode value in the guard.** Today they are two `atomic.Bool` fields, and only the setters keep them from both being on (`guard/check.go:25-26`, `guard/auto.go:39-63`). One `mode` value would make that rule part of the type, and the store-order comment could go. Medium risk, because this is safety code. The only change in behaviour is at one instant inside `SetYolo(true)`. Details: C-G4 in `docs/reviews/2026-12-15-simplify-binary-size-review.md`.

## Agent and subagents

62. **Small agent and LLM follow-ups.**
    - The subagent result cap covers the reply but not the wrapper text or the `runErr` text (`agent/spawn.go:237-248`, `capReply`).
    - `spawn.go:188`: `case runErr != nil` is always true there. Use `default`.
    - During compaction retries the spinner shows "Retrying" or "Sending (retry n)" instead of "Compacting" (`tui/activity.go:57-58, 79-89`).
    - A "Retry n/m" notice can still appear just after a cancel (`llm/common/stream.go:242-243`).
    - `TestStreamRequest_StreamRetryWaitStopsOnCancel` cancels on a fixed 20 ms timer (`llm/common/stream_test.go:628`). Cancel from `OnRetry` instead.
    - `TestStreamRequest_StreamRetriesExhausted` (`stream_test.go:528`) covers only the closed-early case.
    - An OpenAI-wire tool error that already starts with "Error: " gets the prefix twice (`llm/openai/request.go:315`).
    - OpenAI-wire servers that keep the body open after `finish_reason` without `[DONE]` are not handled. The fix for the Anthropic parser covered only Anthropic.
66. **Decide later: run the stream translators as iterators.** Each request uses two goroutines and two channels today (`common/stream.go`, `anthropic/translate.go`, `openai/translate.go`). As `iter.Seq` pumps, they need one goroutine, about 48 fewer production lines and about 90 fewer test lines. Events, order, errors and retries stay the same; the translator no longer reads up to 16 events ahead. Medium risk. It changes the design of D3 and C1 in `docs/reviews/2026-12-12-code-quality-review.md`, so decide all three together. Details: D-L1 in `docs/reviews/2026-12-15-simplify-binary-size-review.md`.

69. **Check whether a cancelled prompt can be sent again after a model switch.** Seen once in the 2026-12-15 live test, not reproduced and not checked on `main`: on `local-direct-anthropic`, after Esc Esc cancelled a long reply and `/model local-direct-anthropic` was run, a long reply was generated again. Details: `docs/reviews/2026-12-15-simplify-pass-2-live-test.md` (Findings).

## Tools

60. **Small tools follow-ups.**
    - A context that is done before `Start` gives "failed to start: context canceled" instead of "cancelled" (`tools/shell.go:241, 259`).
    - `read` takes the file stamp after reading (`tools/read.go:109`). Taking it before would fail safe.
    - `shell_test.go`: the temp path is not quoted, and the finished-before-deadline test (`shell_test.go:107`) may flake and adds about 2 s.
    - The rename in `writeFileAtomic` (`tools/atomic_write.go`) has trade-offs: hard links break, owner, group, xattrs and ACLs are not kept, a single-file bind mount cannot be replaced, and the folder must be writable.
    - Read state is not restored on resume, so an edit after resume needs a read first. This predates the branch.
61. **Small image follow-ups.** `CheckPaths` and `Process` each do a full decode (headless only, `image/image.go:41, 119`). No test has a JFIF APP0 segment before the Exif segment.

## TUI

68. **A `jsonata` code block can freeze the TUI.** chroma's JSONata lexer (upstream, not gohome code) never finishes on input like `"a" | b`. This was there before `refactor/simplify-pass-2`. A model reply with such a fence hangs the render. Options: cap the tokens per highlight, or bound the highlight time, in `highlightUncached` (`tui/markdown.go`) and fall back to plain text; or skip the jsonata lexer. Also check whether a newer chroma fixes it.
32. **Multi-line paste on Windows submits only the first line.** Bubble Tea v1's Windows console input never set `Paste`, so each pasted Enter submitted. gohome is now on Bubble Tea v2 (#86), which reads a bracketed paste on Windows as one paste event. Still needs a check on Windows Terminal: `docs/MANUAL_TESTING.md` check W1.
34. **The windows/amd64 binary is close to the size guard.** The guard in `.github/scripts/size-guard.sh` is 22528 KB (raised from 20480 KB for image input, ADR-022). Measured 2026-12-12 on this branch (c64b9fa): the unstripped windows/amd64 build is about 21172 KB, about 1356 KB below the guard. darwin/amd64 was not measured again (about 21016 KB at 5f7b655). The Bubble Tea v2 port added about 1144 KB, image input about 620 KB and clipboard paste about 150 KB. Any new dependency needs a decision first. The 2026-12-15 review (`docs/reviews/2026-12-15-simplify-binary-size-review.md`) measured 21,168 KB at `eb7e7ae`. Decisions from it: charset decoding in `web_fetch` stays (it costs about 0.9 MB); chroma lexers are now stored compressed in `internal/lexers` (A-S5); `-trimpath` (about 83 KB) is skipped for now; the copied chroma formatter and style and the goldmark parser change (about 550 KB) are not done. After A-S5 (2026-12-15, `refactor/simplify-pass-2`): darwin/arm64 18,981,314 B (was 20,497,362), windows/amd64 20,185,600 B (about 19,713 KB, about 2,815 KB below the guard; was 21,673,472 B), darwin/amd64 20,102,464 B.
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

## Structure and CI

43. **Windows Defender: steps not yet taken.** The README covers the exclusion workaround and the no-strip rule. Not done: Authenticode code signing, and submitting the binary to Microsoft as a false positive. Switching the Windows shell to `cmd.exe` was also listed, but conflicts with ADR-016. (The `versioninfo.json` bump is now a documented release step in AGENTS.md.)
67. **Check whether Windows Defender still flags gohome.** The application manifest (`gohome.manifest`) was meant to be one of the Defender mitigations in #39, but it was never embedded: `versioninfo.json` used the key `ManifestFilename`, while goversioninfo reads `ManifestPath`. It was removed on 2026-12-15 (E-P1 in `docs/reviews/2026-12-15-simplify-binary-size-review.md`), so the exe is unchanged. To do:
    - Scan a current release build with Defender, and note whether it is flagged and under which name.
    - If it is flagged, one option to test is embedding a manifest: `asInvoker`, Windows 10/11 `supportedOS`, the `ManifestPath` key, a fixed assembly version, and a `go generate` run. A bad manifest stops the exe from starting, so run it on Windows before a release.
    - Update `docs/old/windows-defender.md` with the result.

    Related: 43.

## Testing gaps

49. **The approval-prompt control-character warning was not tested manually.** Covered by unit tests only. Tried again on 2026-12-07: local-openai sends a JSON `\u001b` or a pasted U+202E as plain text (`\u001b`, `\u202e`), never as the character, and the editor could not take a raw ESC byte to test with. A pasted ESC now reaches the editor (only the ESC is dropped, `docs/MANUAL_TESTING.md` check W4), so this may be testable now. Needs a model that keeps the character, or a scripted server.

## Shelved

50. **The image fallback also fires on 4xx errors that have nothing to do with images.** When the history holds an image, any non-retried 4xx (401 or 403 for a bad key, 404 for a wrong model, a 400 for context overflow) makes one extra request without images, shows "The server rejected the request with images...", and keeps images off for that model for the rest of the session (`agent/turn.go:106-115`, `common.IsRejected`). The real error is still reported. Options: skip the fallback for 401, 403 and 404, and turn images back on when the text-only retry fails the same way. See ADR-022. Found in the final review of `feat/image-input` (2026-12-10). Another case, from the branch review: when the first attempt fails in-stream before any event and the stream retry gets a 4xx, the fallback does not run, because the 4xx comes inside the stream and not from `client.Stream`. The error is shown, and the next turn falls back.
51. **Auto mode adds about 2 seconds to each tool call that is not whitelisted.** Measured 1.8 to 2.5 seconds per classifier call on the local endpoint. On 2026-12-06 the user found the speed fine. Options if it comes back: run the classifier only for `shell`, `write` and `edit` with a cheap pre-check, or cache verdicts for identical calls within a session.
52. **No usage from the server means no token bar or context warning.** If an OpenAI-wire server ignores `stream_options.include_usage`, the token bar does not move and the context warnings never fire. Auto-compaction still runs: with no reported usage, the pre-turn check (`agent/compact.go:119-123`) estimates the system prompt and history as bytes / 4. Decision (2026-12-06): no estimate for the display. gohome always asks for usage, and the user's LiteLLM proxy returns it on every request. Build this only when a server without usage is in use.
53. **A read of an already attached image sends it twice.** Seen in the 2026-12-10 live test of `feat/image-input`. A bare relative name such as `shot.png` in a message is attached, and when the model then calls `read` on the same file the image goes to the model a second time (`tools/read.go:115`, `readImage` always returns the image). Decide whether `read` should reuse the attached image. Low priority.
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
