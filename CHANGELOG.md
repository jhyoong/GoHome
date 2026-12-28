# Changelog

## v1.0.0

First full release since v0.5.0. The highlights sum up the six development releases, whose sections below have the details. The other sections cover the changes since v1.0.0-dev6 (#113 to #125).

### Highlights since v0.5.0

- **Settings editor** -- `/config` edits the global and project settings inside the TUI, and checks values as you type (ADR-028, #103).
- **Background runs** -- `Ctrl+Z` or `/background` sends a run to the background. When the terminal closes, the run goes on and waits at the first call that needs your approval. Linux and macOS (ADR-031, #106).
- **Agent Skills** -- gohome reads `SKILL.md` folders from `./.agents/skills` and `~/.agents/skills`. The model loads a skill when a task needs it, or you start a message with `/<skill-name>` (ADR-026, #100).
- **Image input** -- Put an image path in a message, paste an image, or use `--image`. It needs a model with vision (ADR-022, ADR-023, #92, #93).
- **Headless approval policies** -- `--approve=deny|auto|ask|yolo` decides what happens to a call that is not whitelisted, and the exit code says how the run ended (ADR-008, #72).
- **Control mode** -- `gohome --control` lets another program run a full session over JSON lines. Linux and macOS. `--list-sessions`, `--show-session`, `--stop-session` and `--delete-session` work on saved sessions (ADR-032, #108).
- **Questions from the model** -- The model can ask you 1 to 4 questions during a run and go on with your answers (ADR-030, #107).
- **Clearer approval prompts** -- The prompt shows the diff of an edit, the content of a write and all arguments of a call. You can also deny a call and let the model try another way (ADR-009, ADR-035, #72, #110, #114).
- **Subagents you can follow, steer and resume** -- Each subagent is one line with its state, tools, time and context use. Open its view to send it a message (ADR-002, ADR-009, ADR-018, #70, #72, #80).
- **The shell keeps its folder** -- A `cd` carries over to the next shell call, inside the project folder (ADR-011, #75).
- **Made for slow local servers** -- Retries and timeouts can be set for each model, and a server without an API key works (ADR-010, #74, #117).
- **Safer whitelist and denylist** -- Many commands that could get past a whitelist rule now ask, `web_fetch` can be allowed for single hosts, and the built-in denylist finds more forms of `rm -rf /` (ADR-021, ADR-036, #72, #84, #115, #122).
- **Docker images** -- Each release is on Docker Hub, without a model and with a small CPU-only one (#111).

### Added

- **All arguments in the approval prompt** -- Below the command, path or task, the prompt lists every other argument of the call, such as `timeout_ms`. `v` shows long ones in full (ADR-035, #114).
- **`@` search by path** -- The file search also matches a part of a path, such as `@internal/tui`, and ignores case (#114).
- **Notices for replies that did not end normally** -- An empty reply, a full context window, a refusal, a content filter and an unknown stop reason each give a notice (#114, #115).
- **Warnings at the start** -- For a whitelist file that cannot be read, a skipped denylist entry, an unknown denylist key, and a skill whose folder or `SKILL.md` is a broken symlink or not a regular file (ADR-026, #115, #117).
- **Fields for callers** -- In JSONL and control mode, `skip` says why a call was skipped, `dir` names the shell folder when it is not the project folder, and `retrying` has `retryCompact`. Control mode also has `pattern_warning`, and `--show-session` has `warnings` (ADR-032, #114, #122).
- **Examples for slow servers and overnight runs** -- In `docs/CONFIGURATION.md` (#122).
- **License** -- gohome is under the MIT license. The text is in `LICENSE`.

### Changed

Safety:

- **Built-in denylist** -- It also blocks `rm -rf ~/*`, `$HOME/*` (also quoted), a command with spaces in front, `eval "rm -rf /"`, and `rm` or `mkfs` after a shell keyword or a wrapper such as `timeout`, `setsid` or `strace`. `command -v mkfs` is no longer blocked. An existing `denylist.json` is used as written; the denylist step of the setup wizard adds the new patterns to it (ADR-036, #115, #122).
- **`denylist.json` without a usable `shell` list** -- When the list is missing, its key is misspelled, or no entry is valid, the built-in patterns stay in use and gohome warns at the start. `"shell": []` turns them off (ADR-004, #115).
- **`^git` whitelist rules allow less** -- Subcommands that run a program (such as `bisect run`, `submodule foreach` and `difftool`), `git config` calls that change a setting, `clone -c`, `--template`, and unknown flags before the subcommand never match a rule. Neither does a command that starts with a shell keyword such as `if` (ADR-036, #115, #122).
- **Rules `^strace` and `^unshare`** -- These count as wrappers, like `timeout`. A rule that does not name the wrapped command is skipped, with a warning (ADR-036, #122).
- **Suggested rules** -- A suggested rule always allows its own command and names the subcommand after flags, for example `^git -C sub status`. A risky rule shows its warning from the start (ADR-036, #115, #122).
- **`web_fetch` rules** -- Hosts are saved, compared and shown in ASCII, and the prompt names the real host of a URL with other letters. When a URL has no host for a rule, "Allow always" saves nothing until you type one (ADR-021, #115, #122).
- **Commands and hidden characters in prompts** -- Each real line of a command starts with `$ ` or `> `. Invisible characters and unusual spaces show as codes such as `\u200b`, with a warning (ADR-035, #114).
- **Linked skills** -- A `write` or `edit` to the target of a linked skill prompts also when gohome skipped that skill (ADR-026, #122).
- **Windows quotes** -- They are read as PowerShell reads them. Commands with quotes that can be read in two ways never match a rule (#122).
- **`--config` masks header values** -- As it already did for API keys (#115).

Models and context:

- **Timeouts of the server or a proxy are not retried** -- HTTP 408, 504 and 524 end the run at once, also with `maxRetries: -1`, because the server may still be working on the request (ADR-010, #117).
- **Large tool results are cut** -- All tool results of one reply together use at most 25% of `contextWindow`: 80,000 bytes with 128,000 tokens. A note tells the model how much it got (ADR-013, #122).
- **Compaction** -- The latest message you sent stays word for word, up to 16,000 bytes. Tool results count as 2.5 bytes per token in the size estimate, so compaction can start earlier. It also works with servers that send no token counts, and refuses a blank or cut-off summary (ADR-013, #114, #122).
- **Deny and steer** -- The model is told that you denied the call, before your message. In a live test with two local model configs, 30 of 30 runs followed the message, up from 13 of 30 (ADR-009, #116, #117).
- **Base URLs** -- A base URL that ends in `/v1` also works on the Anthropic wire. A 404 error names the URL that was called (#116).
- **Replies that are not a stream** -- A login page, a plain JSON reply or a reply with half a tool call fails at once, with an error that shows what came back (ADR-010, #114, #122).
- **`Retry-After`** -- The header can make a wait longer but never shorter (#114).
- **`read` and `web_fetch` say when they cut** -- `read` names the next offset when lines are left, and an `offset` past the end is an error. `web_fetch` says when only the first 5 MiB of a page were read (#125).
- **Skills are not sent twice** -- When the text of a skill is already in the conversation, the `skill` tool only says so (ADR-026, #122, #125).
- **Auto mode classifier** -- It sees URLs and search queries in full, and the start and the end of other long fields (ADR-034, #114).

Settings and command line:

- **Settings are checked at the start** -- Every number and URL is checked, also in a model config that is not in use, and an error names the file and the key. The model config in use and the one in `autoMode.model` need a known `wire`, a `baseURL` and a `modelName`. `--prompt`, `--control` and `--config` stop with the error. The TUI opens the repair wizard for a wrong global file, and skips a wrong project file with a notice. An empty file is fine (ADR-020, #114, #122).
- **Empty flag values** -- An empty value for `--session`, `--prompt`, `--cwd`, `--model` or a session command is a usage error with exit code 2 (#122).
- **Exit codes** -- The TUI exits with 1 when it cannot start. In headless mode, a call of a tool that does not exist no longer counts as refused (#115, #122).
- **JSON output** -- An empty `user_message` is skipped with a `warning` line. When the server itself sends the stop reason `error` or `cancelled`, gohome writes `server_error` or `server_cancelled`. The `summary` of a `subagent` or `skill` call is its task or name (#114, #122).
- **Shell folder on resume** -- When the last shell folder of a session is outside the project and `shellAllowCdOutsideProject` is off, the run goes back to the project folder and shows a notice (ADR-011, #117).
- **Sessions of a deleted folder** -- `--show-session` and `--delete-session` accept a `--cwd` that no longer exists (#122).
- **`/config` and the setup wizard** -- A save is refused when the file changed on disk. The wizard shows an API key as dots, and refuses a config name with a `.`. Renaming a model follows every setting that names it (ADR-028, #114, #122).

Tools and TUI:

- **`read` and `edit`** -- `edit` takes only regular files up to 10 MB. `read` refuses pipes, devices and sockets (#115, #122).
- **Messages while a run is stopping** -- They wait under `Queued:` and are sent when the run has stopped (ADR-029, #115).
- **View of a finished subagent** -- It takes no typed text (#115).
- **Sudo messages** -- They are a line in the tool call they belong to, and no longer stack up below all the calls (ADR-015, #124).
- **Chat** -- Collapsed tool output takes at most three rows. Progress bars show their last state. Wrapped lines keep their indentation. A tool time of a minute or more shows as `2m05s`, and a million tokens as `1.0M`. Hints go away after two seconds (#114, #122).

### Fixed

Runs and sessions:

- **Parked call could run twice** -- After a crash, a parked call that you had allowed could be offered again. The approval is now saved to disk before the call runs. If it cannot be saved, the call does not run and still waits (ADR-031, #120).
- **Parked questions** -- A question of a parked run is asked again after a crash. In control mode, SIGTERM before the parked call has started leaves it parked (ADR-031, ADR-032, #122).
- **Error reply that never ends** -- gohome reads the text of an error reply for at most 10 seconds. Before, a headless run could wait for ever (#116).
- **Messages lost or sent twice around a cancel** -- A message that waits at "Deny and stop" goes back into the editor. A late cancel no longer removes the message of a run that had just finished, or returns one that the model already got. When a cancelled message cannot be removed from the session file, a notice says so (ADR-029, #115, #121, #122).
- **Going to the background** -- A message that was just sent is no longer lost. One that a subagent has not read yet is printed, or logged (#122).
- **Damaged session files** -- A line cut off by a full disk or a power loss no longer swallows the next message, and such a session is no longer deleted as blank. A damaged line with your message leaves a placeholder (#115, #122).
- **Empty replies** -- They are saved as `[Empty reply]`, and blank text is no longer sent to the API (#114, #115).
- **Subagents** -- A subagent that crashes ends properly, with an error for the main agent. A subagent file that cannot be written gives a notice (#122, #125).
- **sudo password in headless mode** -- It is given only to commands that use `sudo`, and forgotten after sudo rejects it (ADR-008, #115, #122).
- **Ctrl+C in headless mode** -- It stops the running command first. A second signal after half a second ends gohome (#114).

Safety, tools and files:

- **`web_fetch` rule matched another host** -- A rule for `istanbul.com` also allowed `İstanbul.com`, which is a different host (#115).
- **Skill folder spelled another way** -- A write into `.gohome` or a skill folder asks also when the path names the same folder in another way (#115).
- **Allow rule that could not be saved** -- A notice names the file and the cause. `whitelist.json` is saved in one step, with a `whitelist.json.lock` file next to it (#115, #122).
- **`edit` and `write`** -- `edit` keeps CRLF line ends, and both keep the setuid, setgid and sticky bits (#115, #122).
- **Windows: timeout and cancel** -- They also stop the programs that the command started (#122).
- **Images** -- A pasted image over 20 MB is refused at the paste. A saved copy that was cut off is written again (#122).

TUI:

- **Slow TUI on long replies** -- Text with `]:` in it, such as Python code, made the TUI draw the whole reply again on every update (#116).
- **Screen frozen by a slow disk** -- `/model`, a cancel and the preview of an edit no longer wait for a disk or network mount that does not answer (ADR-024, ADR-035, #121, #122).
- **Crashes in `/config`** -- When unsaved changes were discarded on the last row, and when the save dialog scrolled (#115, #123).
- **Ctrl+C could quit instead of deny** -- This happened at a prompt when the server used the ID of an earlier parked call again (#123).
- **Edit preview** -- The diff uses the shell folder, also after a `cd` in the same reply (ADR-035, #122).
- **Context warning** -- It always matches the current size and model (#115).
- **Links** -- A link with bold or code inside stays a link on every line when it wraps (#123).
- **Low windows** -- `/model`, `/resume`, `/tokens`, `/config` and the setup wizard fit in a low window (#114, #122).
- **Clipboard** -- `Ctrl+Y` gives up after 5 seconds when the clipboard does not answer (#115, #122).

## v1.0.0-dev6

Sixth 1.0 development release. Covers #103 to #111: a settings editor in the TUI, background runs with a viewer, a control mode for other programs, questions from the model, redesigned prompts, and Docker images.

### Upgrading from v1.0.0-dev5

- **Closing the terminal during a run no longer ends gohome** -- On Linux and macOS the run goes on in the background and parks at the first call that needs approval. In yolo mode it carries on. Open the session again with `--resume` to continue (ADR-031, #106).
- **One gohome per session** -- A session that another gohome has open can no longer be opened or deleted. `--prompt` refuses such a session, and a parked one, with exit code 1. `.lock` files next to the session files are normal and stay on disk (ADR-031, #106).
- **`Esc` during a run** -- When there are unsent messages, the first `Esc` puts them back in the editor. The next one counts as the first press of a cancel (#104).
- **Cancel before any tool ran** -- In the TUI, this removes your message from the chat and the session file and puts it back in the editor. dev5 kept it with `[Cancelled by the user]`, which still happens when a tool ran (ADR-029, #104).
- **`^git` whitelist rules allow less** -- Flags that write a file or run a program now need approval, such as `format-patch -o`, `--exec`, `--upload-pack`, `--ext-diff` and `git -p` (follow-up 56, #109).

### Added

- **Settings editor** -- `/config` opens an editor for the global and project settings files, in place of the read-only summary. It shows which values are inherited, checks values as you type, and has a screen for model configs. Saved settings apply at once, except those marked `⟳`, which need a restart (ADR-028, #103).
- **Background runs** -- `Ctrl+Z` or `/background` during a run sends the session to the background and asks what to do with approvals: park, deny, auto or yolo. A parked run saves the open call and exits, and the call is asked again when you open the session. `Ctrl+C` at that prompt leaves it parked and quits. Linux and macOS (ADR-031, ADR-033, #106, #109).
- **Viewer** -- `--resume` or `--session` on a session that runs in the background opens a read-only view of it, with a key to stop the run. It becomes a normal session when the run parks or ends (ADR-031, #106).
- **Control mode** -- `gohome --control` runs one session for another program over JSON lines on stdin and stdout: send, steer, cancel, change the approval mode, and answer approvals (also allow always and deny with a message) and questions. When the program goes away, the run goes on and parks at the first approval or question. Linux and macOS. The protocol is in `docs/CONTROL.md` (ADR-032, #108).
- **Session commands** -- `--list-sessions`, `--show-session`, `--stop-session` and `--delete-session` print or act on saved sessions and exit, without settings or a model (ADR-032, #108).
- **`question` tool** -- The model can ask you 1 to 4 questions during a run and continue with the answers. Each question is pick one, pick any or text only, and you can always type your own answer. Several questions show as tabs with a review before sending. Subagents can ask too. Available in the TUI, in control mode and with `--prompt - --approve=ask` (`question_request` and `question_response` lines) (ADR-030, #107).
- **Docker images** -- Each release is on Docker Hub for amd64 and arm64: `jhyoong/gohome:<version>` for your own endpoint, and `jhyoong/gohome:<version>-llm` with a small CPU-only model. See `docs/DOCKER.md` (#111).

### Changed

- **Prompts redesigned** -- Approvals, sudo and questions share one panel in place of boxes. The title says what is asked and which subagent asks, by its task and not its ID. Allow and Deny are side by side, and the options say what they do. The keys are the same; Left and Right switch between Allow and Deny (ADR-035, #110).
- **Edit and write prompts show the change** -- The diff of an edit and the content of a write are in the prompt, also for a subagent. An edit with `replace_all` says that every match changes, and an edit that will fail says why. Control characters show as text, with a warning (ADR-035, #110).
- **A window too low for a prompt** -- The prompt says so and takes no answer but `Esc` and `Ctrl+C`, so a command that is not on the screen cannot be allowed (ADR-035, #110).
- **Subagent tabs** -- A second line shows what each subagent does, and `!` marks the ones that wait for you. This replaces the `is running` and `more prompt(s) queued` lines (ADR-035, #110).
- **Prompts wait while you type** -- A prompt that opens less than one second after a key or paste ignores keys for one second (ADR-033, #109).
- **Refusal texts** -- No longer say "headless", because background runs use them too (#109).
- **`Loaded skill: <name>`** -- Shown live for `/<skill-name>`, not only after a resume (#109).
- **Docs split** -- The README is now an overview with install and quickstart. The details moved to `docs/`: `CONFIGURATION.md`, `USAGE.md`, `APPROVALS.md`, `HEADLESS.md`, `BACKGROUND.md` and `TROUBLESHOOTING.md` (#112).

### Fixed

- **Prompt could show another command than the one that ran** -- The approval prompt read the exact input key, and the tools ignored its case, so `{"command":"ls","Command":"..."}` showed `ls` and ran the other command. A call with a known key in the wrong case, or given twice, is now refused before the prompt, and the model is told the right key (#108).
- **Prompt hidden by an overlay** -- An approval that arrived while the help or `/tokens` overlay was open was not shown, but its keys worked. The prompt now shows over the overlay, which returns after the answer (#107).
- **Prompt pushed off a short screen** -- Pending and queued messages above an open approval could push its last lines off the screen. The prompt now gets the lines that are left, and hides what is above it when there are too few (#107).
- **Blank text next to an image** -- With `--prompt -`, a message with images and only white space as text put a blank text block in the history, which the Anthropic API is expected to refuse. The block is now left out (#108).
- **Images turned off by other errors** -- 401, 403 and 404 no longer trigger the request without images, and images stay on when that request fails too (ADR-033, #109).
- **Token usage after compaction** -- The status bar and `/tokens` show the new size at once (#109).
- **Skills** -- A UTF-8 BOM or spaces after `---` no longer skip a skill, and an alias folder no longer hides the name of the real one (#109).
- **Smaller fixes** -- No `"tools": null` in a new whitelist file, no partial settings file after a failed write, a blank `$EDITOR` counts as not set, the image folder is deleted when the session file is already gone, and an abandoned subagent call no longer shows as running (#109).

## v1.0.0-dev5

Fifth 1.0 development release. Covers #100 and #101: Agent Skills loaded from `.agents/skills`, a cancelled run kept in the history, fixes for the "Agent and subagents" follow-ups, and stream translators run as iterators.

### Upgrading from v1.0.0-dev4

- **Existing `.agents/skills` folders are read** -- Skills you already keep in `./.agents/skills` or `~/.agents/skills` for another agent are listed in the system prompt, and the `skill` tool is registered. Set `skills.enabled` to `false`, or list names in `skills.disabled`, to turn them off (ADR-026, #100).
- **Skill folders are write-protected** -- `write` and `edit` calls to a file under `./.agents/skills` or `~/.agents/skills`, or in the folder a skill symlink points to, always prompt, also in yolo mode. In headless mode they are refused unless `--approve=ask` is set (ADR-026, #100).
- **Cancelled runs are kept** -- A cancel now adds an assistant message with the text streamed so far and `[Cancelled by the user]`, saved to the session file. A resumed session shows it (follow-up 69, ADR-027, #101).

### Added

- **Agent Skills** -- gohome reads `SKILL.md` folders from `./.agents/skills` and `~/.agents/skills` once at startup, one level deep, following symlinks. A project skill wins a name clash with a user skill. The frontmatter needs a `description`; `name` defaults to the folder name. Skipped skills get a startup notice, on stderr in headless mode (ADR-026, #100).
- **`skills` system prompt section** -- Lists the name and description of each skill, between `environment` and `append`. The list is capped at 8,000 characters; skills past the cap can still be loaded (ADR-026, #100).
- **`skill` tool** -- Returns the body of `SKILL.md`, the skill's folder and up to 20 file paths in it. It refuses a file over 100 KiB or one that is not a regular file. It runs in every mode without a prompt, headless included. Subagents get the list and the tool (ADR-026, #100).
- **`/<skill-name> [text]`** -- A message that starts with a skill name gets the skill text before the typed text. Works for new messages, steers, subagent views and headless `--prompt` runs. A built-in command with the same name wins (ADR-026, #100).
- **`/skills`** -- Lists the skills found, where each came from, whether it is listed, left out by the size cap or disabled, and the scan warnings. The slash palette lists skill names, and a resumed session shows a skill block as one line (#100).
- **`skills` settings** -- `enabled` (default `true`), `reattachOnCompact` (default `false`) and `disabled` (a list of names). With `reattachOnCompact` on, compaction adds the skills loaded in the summarized messages to the summary: 5,000 tokens per skill and 25,000 in total, most recent first (ADR-026, #100).

### Changed

- **Stream translators as iterators** -- Each translator returns an `iter.Seq` instead of a channel fed by its own goroutine, so each request uses one goroutine and one channel fewer. The response body is read only as fast as events are taken. Each translator is split into one method per frame type (Anthropic) or per part of a chunk (OpenAI), with a shared `decode` helper. Events, order, errors and retries are unchanged (follow-up 66, D-L1, C1, D3, #101).
- **Context window target** -- gohome is designed and tested for models with a `contextWindow` of 128k tokens or more. A smaller window is not refused, but it is not a target (ADR-025, #100).
- **Dependencies** -- `go.yaml.in/yaml/v3` v3.0.6 is added for skill frontmatter. It adds about 341 KB. The unstripped windows/amd64 build is about 20,179 KB of the 22,528 KB limit (#100).

### Fixed

- **Cancelled request answered again** -- A cancel left the user's request with no reply, so the next message was joined to it and the model often answered the cancelled request again. The cancel marker above fixes this (follow-up 69, ADR-027, #101).
- **Steer after a cancel** -- A run cancelled during a tool call no longer takes a steer meant for the next run. The steer is read only while the run is live (follow-up 70, R1, #101).
- **Queued session swap** -- An older queued `/resume` no longer overrides a newer `/new` or `/resume`. `Run` and `CompactNow` mark the agent idle before they send `RunDone`, and a swap applied at once clears an older queued swap (follow-up 71, R2, ADR-024, #101).
- **Skill loaded twice** -- The skills list intro tells the model to follow a skill's text that is already in the conversation without loading it again. `local-openai` still does this sometimes (follow-up 73) (follow-up 72, #101).
- **Config folder under a symlinked parent** -- The guard resolves each protected folder like a write target, so a `./.gohome` or skill folder that does not exist yet is still protected when its parent path holds a symlink, such as `/tmp` on macOS (#100).

## v1.0.0-dev4

Fourth 1.0 development release. Covers #96 to #98: fixes for most of the follow-up list, the `--session` and `--cwd` flags, atomic `write` and `edit`, stream retries for every request, a third simplify pass and a smaller binary.

### Upgrading from v1.0.0-dev3

- **Flags only** -- An extra argument that is not a flag prints the usage and exits with code 2. It used to be ignored (follow-up 12, #96).
- **Failed `--resume`** -- When the session cannot be loaded, `--resume` exits with an error. It used to start a new session (follow-up 12, #96).
- **`autoMode.model` is checked at load** -- It must name a model config. A wrong name stops gohome at startup, also with `--config` and `--prompt` (follow-up 45, #96).
- **`edit` and changed files** -- `edit` refuses a file whose modification time or size changed since the model last read or wrote it. The model has to read the file again (follow-up 26, #96).

### Added

- **`--session <id>`** -- Resumes the session of the current folder with this ID, or with its file name without `.jsonl`. Works in the TUI and with `--prompt`. An unknown ID is an error, and it cannot be combined with `--resume` (follow-up 12, #96).
- **`--cwd <dir>`** -- Runs as if gohome was started in `<dir>`, and sets `PWD` like a shell `cd`. A missing folder is an error (exit 2) (follow-up 12, #96).
- **JPEG EXIF orientation** -- JPEG rotation is applied before resizing, so a rotated phone photo is sent upright (follow-up 31, ADR-022, #96).

### Changed

- **Atomic `write` and `edit`** -- Both write a temp file and rename it over the target. They keep the file mode and write through symlinks. On Windows the rename is retried for about 500 ms. They write the file in place when a rename would break hard links, lose the owner or group, or cannot work (a folder that is not writable, a rename that fails, such as on a single-file bind mount). Extended attributes and ACLs are still lost on a rename (follow-ups 26 and 60, #96, #98).
- **Stream retries for every request** -- A stream that fails before any output is retried in `common.StreamRequest`, so compaction and the auto mode classifier get these retries too. HTTP and stream retries share one count. A response body that is cut off counts as a stream that ended early (follow-ups 20 and 21, ADR-010, #96).
- **Session swaps** -- `/new` and `/resume` open and close session files outside the state lock, so a swap no longer holds up readers of the client or model (follow-up 19, ADR-024, #96).
- **Subagent results** -- The reply returned to the parent is cut at 50,000 bytes, with a note that the subagent can be resumed for the rest. The denied call and the error text are cut at 2,000 bytes (follow-ups 18 and 62, #96, #98).
- **Classifier failure line** -- It names the classifier model as `<config name> (<server model>)` (follow-up 24, #96).
- **Smaller binary** -- chroma's lexer files are stored gzip-compressed in a copy of its `lexers` package (`internal/lexers`). Every language is kept. The unstripped windows/amd64 build goes from about 21,166 KB to about 19,713 KB. Startup is about 6 ms slower (A-S5, #97).
- **Simplify pass** -- Small clean-ups in the TUI, agent, guard, tools, llm, image, cmd, config and session packages, and shorter, faster tests. `common.DoWithRetry` and `RetryPolicyOf` are gone, and `Request.Retry` is replaced by `MaxRetries`. The yolo and auto callbacks moved into `SlashCallbacks` (#97).
- **Dependencies** -- `github.com/dlclark/regexp2/v2` is now a direct dependency, for the copied lexers. No new module (#97).
- **CI** -- The pages workflow no longer deploys from the old `docs/flowchart` branch (follow-up 44, #96).

### Removed

- **Windows manifest** -- `gohome/cmd/gohome/gohome.manifest` and the `ManifestFilename` key in `versioninfo.json` are gone. The manifest was never embedded, so the exe does not change (E-P1, #97).

### Fixed

- **Whitelist checks** -- A matching rule no longer allows `git --exec-path`, `git log --output`, unquoted `*` and `?` globs, or `${` (follow-ups 1 and 2, #96).
- **"Allow always" save failure** -- The rule is added in memory only after it is saved, so a failed save allows the call once and keeps no rule (follow-up 5, #96).
- **Yolo during a classifier call** -- Turning on yolo while the classifier runs allows the call without a prompt (follow-up 7, #96).
- **Model switch during a run** -- Compaction and subagents read the client and the model as one pair, so a `/model` switch no longer sends one model's name to the other model's client (follow-up 15, #96).
- **Late cancel of a subagent** -- A cancel that arrives after a subagent finished no longer drops its reply (follow-up 16, #96).
- **Two user messages in a row** -- User messages in a row are joined into one when the request is built, because some local chat templates reject them. This happened after a steer and Deny and stop (follow-up 17, #96).
- **Anthropic stream after `message_stop`** -- The parser stops at `message_stop`, so a proxy that keeps the response open no longer holds compaction or the classifier until the idle timeout (follow-up 23, #96).
- **OpenAI-wire tool calls** -- A tool call without an ID gets a unique one, and error results start with `Error:` (follow-up 22, #96).
- **Sessions** -- A broken last compaction line no longer drops earlier history (11). Deleting a session in `/resume` also removes its image folder (13). Sessions with the same start time keep their order in `/resume` (14). A classifier error at TUI startup no longer leaves a blank session file (45) (#96).
- **External editor** -- Ctrl+G uses the same editor lookup as `/config`. Arguments in the value, such as `code --wait`, are split on spaces, unless the whole value is a program path (follow-up 33, #96).
- **Smaller fixes (#96)** -- `web_fetch` blocks IPv4-compatible and Teredo IPv6 addresses (6). The interpreter refusal names every matching program in a fixed order (8). The `python -m` suggestion works for a full path such as `/usr/bin/python3` (9). The whitelist file is locked on Windows (10). Setup wizard repair keeps `&`, `<` and `>` as typed (25). `edit`'s CRLF retry no longer writes `\r\r\n` (27). A command that ends right at its deadline is no longer reported as timed out (28). A lone ESC in `web_fetch` or `web_search` text no longer drops the next byte (29). The headless image check decodes the whole file, so an image with a corrupt body is caught before anything is sent (30). A pasted ESC no longer hides the next character in the editor (35). The context warning clears after compaction, `/new` and `/resume`, and names the configured percentage (38). OSC 8 links are closed at every wrap or cut (39). A tool with empty output no longer takes a later result (40). Small `/config`, setup wizard, file search and notice fixes (42). Log setup errors respect `--silent`, and `--version` works without HOME or a working folder (46). The help overlay's CLI flag list is current (55).
- **Scroll position** -- At some scroll positions the view lagged one line, so one scroll step did nothing, because the blank line before an entry was not counted when choosing the visible entries (B-P1, #97).
- **Up on a tall entry** -- Up now moves the view one line from where it is. It used to jump to the top of the entry (B-P2, #97).
- **Selected entry cost** -- Only the lines on screen get the selection style, so a tall selected entry no longer slows each frame (B-T3, #97).
- **Test flake** -- Two agent tests no longer cancel on a fixed timer (F-X5, #97).
- **Deny and stop** -- After a plain deny, the later calls of the same message are skipped without an approval prompt (follow-up 58, ADR-009, #98).
- **Frozen render on a `jsonata` block** -- chroma's JSONata lexer gives empty tokens forever on input such as `"a" | b`. A lexer that stops moving forward now ends highlighting, and the block shows as plain text (follow-up 68, #98).
- **OpenAI-wire stream kept open** -- A reply ends once a `finish_reason` and the usage count are in, so a server that keeps the body open without `[DONE]` no longer hangs the turn until the idle timeout (follow-up 62, #98).
- **Smaller fixes (#98)** -- `Suggest` gives no rule for a command with `$'...'`, which no rule can allow (59). The spinner says "Compacting" during compaction retries (62). No retry notice after a cancel (62). An OpenAI-wire tool error that starts with "Error: " is not prefixed twice (62). A shell call cancelled before it starts says "cancelled" (60). `read` takes the file stamp before reading, so a change during the read makes `edit` ask for a new read (60). Headless decodes each image once, not twice (61, ADR-022).

## v1.0.0-dev3

Third 1.0 development release. Covers #92 to #94: image input for models with vision, clipboard image paste, and a second simplify pass.

### Added

- **Image input** -- An image path in a message (pasted, dragged or typed) attaches the image for models with vision. PNG, JPEG, GIF and WebP are resized to at most 1568 px on the longest side and saved as copies in a `<session name>-images/` folder next to the session file. The session stores only the path, and the message text stays as typed (ADR-022, #92).
- **Images from the `read` tool** -- `read` returns an image file as an image (#92).
- **Headless images** -- `--image <path>` (repeatable, with `--prompt <text>`) and the JSONL `images` field. Image paths in headless prompt text are attached too (#92).
- **Vision check** -- At TUI startup and after a model switch, gohome asks the endpoint (LiteLLM, oMLX, Ollama or llama.cpp) whether the model supports vision, and shows one notice if it finds no support. Images are still sent (#92, #94).
- **Rejected images** -- When the server rejects a request with images with a 4xx error that is not retried, gohome sends it once more with each image replaced by `[image not sent: <source>]`, shows one notice, and sends text for that model for the rest of the session (ADR-022, #92).
- **Clipboard paste** -- Ctrl+V (Alt+V in Windows Terminal) pastes a clipboard image or copied files as paths. Images are saved under `~/.gohome/clipboard/`, named by hash, and files older than 24 hours are removed at TUI startup. Works on macOS, Linux (with `wl-paste` or `xclip`) and Windows (ADR-023, #93).

### Changed

- **Go 1.26.12 and golang.org/x/net v0.64.0** -- Fixes the govulncheck findings GO-2026-7049, GO-2026-7051 and GO-2026-7052 in `net/http`. Building from source needs Go 1.26.12 (#94).
- **Dependencies** -- Added `golang.org/x/image` v0.49.0 for WebP and resizing (#92). `golang.org/x/sys` is now a direct dependency, for the Windows clipboard (#93).
- **Simplify pass** -- Shared helpers replace repeated code in the image, clipboard, config, guard, session and TUI packages. The TUI and headless frontends share startup and shutdown. New test-only helper package `image/imagetest` (#94).
- **`/resume` loads the chosen session directly** -- It no longer reads every session file a second time. A file deleted after the browser opened now reports the open error instead of "session not found" (#94).
- **Binary size guard** -- CI allows binaries up to 22 MB, raised from 20 MB for image input (#92).
- **Docs** -- Old plans and reviews are no longer in the repo. The follow-up list in `docs/FOLLOWUP_TASKS.md` was checked against the code and renumbered from 1.

### Fixed

- **`/compact` text** -- A message whose text was exactly `"\u0000/compact"`, including a headless JSONL message, ran a compaction. It is now sent as text. The TUI's `/compact` uses its own input field (ADR-013, #94).

## v1.0.0-dev2

Second 1.0 development release. Covers #86 to #90: the TUI moves to Bubble Tea v2, paste and Shift+Enter, grapheme-aware editing, faster streaming, and a simplify pass over the whole project.

### Upgrading from v1.0.0-dev1

- **Old session files** -- Session files whose `session_start` line has no `startedAt` (written by older gohome versions) are no longer listed by `/resume` or loaded by `--resume`. Listing logs one warning; loading returns an error that names the older version (#90).

### Added

- **Shift+Enter** -- Inserts a newline where the terminal reports it. Alt+Enter still works everywhere (#86).
- **Paste handling** -- Paste in the approval prompt goes to the focused field (pattern, steer or sudo password) or is dropped, and never submits. The `/resume`, `/model` and `/config` filters take paste. CRLF and bare CR line ends become newlines (#86).

### Changed

- **Bubble Tea v2** -- The TUI moves to Bubble Tea, Lip Gloss and Bubbles v2. The v1 Charm modules and `termenv` are removed (#86).
- **Timeline cursor** -- It skips entries that draw nothing (#86).
- **Faster streaming** -- Assistant replies render one markdown block at a time and keep finished blocks, streamed text is built with a `strings.Builder`, and token and thinking deltas are merged and sent every 16 ms. A delta for a session that is not in view reuses the last frame (#88).
- **Subagent line context** -- Subagent lines show the current context size, `ctx 23.4k (18%)`, in place of the total tokens. The total counted the re-sent history again on every request (#90).
- **Simplify pass** -- Dead code removed, standard library helpers used in place of hand-written loops, repeated logic merged, and tests merged into tables. New test-only helper packages `llm/llmtest`, `session/sessiontest` and `tools/toolstest`. About 800 fewer non-test lines and 6,900 fewer test lines (#90).
- **CI** -- Both workflows read the Go version from `go.mod`, and the three Unix cross-builds run in one step (#90).
- **Plain-string `systemPrompt` error** -- It now gets the general "systemPrompt must be an object" error instead of a special message (#90).

### Fixed

- **Editor and grapheme clusters** -- Left, Right, Backspace and Delete move or delete one whole cluster (emoji with ZWJ or skin tone, flags, combining marks). Wrapping never splits a cluster across rows, the cursor covers the whole cluster, and Up/Down land on a cluster boundary (#87).

## v1.0.0-dev1

First 1.0 development release. Covers #68 to #85: headless approval policies, subagent steering and resume, a shell folder that carries over between calls, retry and timeout settings for local servers, system prompt sections, setup wizard repair, a redesigned TUI timeline with one-line subagents, and a cleanup of the code and CI.

### Upgrading from v0.5.0

- **`systemPrompt` is an object** -- A plain string is now an error. Use `{"append": "..."}` to add text, or the `identity`, `tools`, `style` and `environment` sections. In the TUI, the setup wizard backs up a settings file that fails to load and repairs it (#82).
- **`contextWindow` is required** -- Every model config needs it, and the 128k fallback is gone (#71).
- **Auto-compaction is on by default** -- Set `"autoCompact": false` to turn it off (#71).
- **Project settings override only the keys they set** -- A key set to `0`, `""` or `false` in the project file now overrides the global value. Objects merge field by field (#71).
- **`retryBackoffMs` is replaced by `retry`** -- See Added (#74).

### Added

- **Headless approval policies** -- `--approve=deny|auto|ask|yolo` with `--prompt`. The default is `deny`: calls that are not whitelisted are refused and the run continues. `ask` (JSONL mode) writes `approval_request` lines and reads `approval_response`. Exit codes: 0 ok, 1 error, 2 bad flags, 3 finished with refused calls, 130 interrupted. `GOHOME_SUDO_PASSWORD` supplies the sudo password (ADR-008, #72).
- **Deny and continue** -- A third deny option tells the model the user said no and to try another approach, and the run continues. A denial inside a subagent stops only that subagent (ADR-009, #72).
- **Subagent resume** -- The subagent tool takes `resume_id` to continue an earlier subagent of the session (#72).
- **Steer a running subagent** -- A message typed in a running subagent's view goes to that subagent (ADR-002, #70).
- **Shell folder carries over** -- Each shell call starts in the folder the previous call ended in, inside the project unless `shellAllowCdOutsideProject` is set. `read`, `write` and `edit` resolve relative paths against it, and `--resume` restores it. The system prompt names the working directory (ADR-011, ADR-012, #75, #78).
- **`retry` setting** -- Global and per model: `mode` (`fixed` or `exponential`), `maxRetries` (`-1` no limit), `baseMs` and `maxDelayMs`. A notice shows before each retry (#74).
- **`headerTimeoutMs` and `idleTimeoutMs` model settings** -- Default 5 minutes. Neither timeout is retried, so a slow local server never gets the same prompt twice (ADR-010, #74).
- **Local server options** -- A model config with no `apiKey` or `apiKeyEnv` sends no auth header. `chatTemplateEnableThinking` turns thinking off on OpenAI-wire servers such as llama.cpp and vLLM (#74).
- **Classifier settings** -- `autoMode.maxClassifierRetries`, `autoMode.maxTokens` and `autoMode.timeoutMs` (#74).
- **`/compact` and compaction before each request** -- `/compact` compacts the main session now. Auto-compaction is checked before each request from the last reported usage plus the new messages, so one large tool result no longer overflows the window (ADR-013, #76).
- **`--silent` and headless notices** -- Plain `--prompt` runs print notices (retries, compaction, token limit) to stderr; `--silent` hides them (#76).
- **System prompt sections** -- `--show-system-prompt` and `/systemprompt` show the final prompt with the state of each section. A subagent's `system_prompt` replaces only the identity section (ADR-019, #82).
- **Setup wizard repair and more steps** -- Steps offer "Keep current" values. New steps: max output tokens, wire-specific options, web search, system prompt append and theme (ADR-020, #82).
- **`theme` setting** -- `selection` and `inlineCodeHighlights` take a preset name or a hex code (#68).
- **One-line subagents** -- Each subagent call is one line with its state, task, tool count, elapsed time, context use, tokens and speed. The two latest tool calls of a running subagent show under it. Enter opens its view and Left goes back (ADR-018, #80).
- **Spinner detail** -- The spinner shows the current step (Sending, Thinking, Generating, Running a tool, Retrying, Compacting) and its elapsed time (#80).
- **Shift+Tab and Ctrl+Shift+Left/Right** -- Shift+Tab toggles auto mode. Ctrl+Shift+Left/Right switch views, for macOS where Ctrl+Left/Right switch Spaces (#81).
- **`webFetchHosts` whitelist** -- `web_fetch` can be allowed per host. Allow always suggests the URL's host (ADR-021, #84).
- **Design docs** -- A TUI design gallery and an event flowchart in `docs/design/`, checked in CI and published to GitHub Pages (#68, #73).
- **Live denylist test** -- `inference/denylist-test.sh` sends bare `rm -rf /` forms through the binary with a small local model, each in a throwaway container (#84).
- **CI checks** -- Tests run with `-race` (Linux and macOS), plus `go mod tidy`, e2e compile and `govulncheck` checks. The release workflow runs the tests before it builds. The binary size limit is 20 MB (#85).

### Changed

- **Timeline redesign** -- New markers and gutters, a selection band instead of reverse video, and red multi-line errors (#68).
- **Mouse** -- Mouse capture stays on, the wheel scrolls once per frame, and the reading position is kept across resizes. The text selection hint depends on the terminal (#80).
- **Messages sent during a run** -- They stay under "Pending:" until the model reads them, instead of splitting the streaming reply. On cancel they go back to the editor (#79).
- **Compaction follows the active model** -- `/model` changes the context window compaction uses (ADR-006, #71).
- **Compaction request** -- Old messages are sent as one quoted transcript, so a local model does not read the request as part of the task (#76).
- **Setup wizard merges** -- It changes only its own keys in `settings.json` and adds missing patterns to `denylist.json` (ADR-007, #71).
- **Auto mode prompts** -- The approval prompt says whether the classifier flagged the call or failed. Timeouts name the setting to raise (#76).
- **Broken project settings file** -- An interactive start skips it with a notice instead of exiting. The file is not changed (#82).
- **Shell results** -- They start with `[exit code N]` (#84).
- **Faster file search, session scans and stream reading** -- File search is debounced, session listing stops reading early, and both wires read SSE frames directly (#83).
- **Headless JSONL mode** -- It uses the same input loop as the TUI: it shows the "session not saved" notice, removes a session file that never got input, and no longer writes `turn_done` to the session file (#85).
- **Go 1.26.11** -- From Go 1.26.9 (#85).
- **Code cleanup** -- `main.go` is split into smaller files, settings defaults are applied in one place (`Settings.WithDefaults`), and every LLM client is built by one function (#85).

### Fixed

- **Standard library vulnerabilities** -- Go 1.26.11 fixes GO-2026-6859 (`net/http`) and GO-2026-6809 (`crypto/x509`), which govulncheck reported as reachable (#85).
- **Whitelist bypasses** -- Interpreter and wrapper rules, `find` and `git` forms that run programs or write files, leading `NAME=value` words, `$'...'` quoting, brace expansion and globs can no longer get a command past a whitelist rule (#72).
- **Writes to gohome config** -- `write` and `edit` calls into `~/.gohome` and `./.gohome` always prompt, in every mode, including through symlinks and Windows short names (#72).
- **Subagent links** -- Several subagents started in one message are linked to their own tool entries (#69).
- **Blank session cleanup** -- Exit removes only the blank session files this process created, not another instance's live session (#71).
- **API keys in `--config`** -- Literal keys are masked (#71).
- **Subagents described as parallel** -- The system prompt and tool description say subagents run one at a time (#71).
- **Compaction failures** -- They show a notice instead of only a log line (#71).
- **Failed session switch** -- `/new` and `/resume` open the new file before closing the old one. A failed switch keeps the current session and says so (#78).
- **First-run setup wizard** -- It opens again on a first run (#82).
- **Anthropic idle timeout** -- The error keeps its type (#83).
- **`web_fetch` charset** -- Pages are decoded to UTF-8 using their charset (#84).
- **Sudo detection** -- Quoted text and `SUDO=/usr/bin/sudo` no longer count as sudo (#84).
- **Subagent resume on another model** -- The child's session file gets one `model_change` line, not two (#85).

### Removed

- **`retryBackoffMs`** -- Replaced by `retry` (#74).
- **The shell tool's `cwd` field** -- The folder carries over between calls instead (#75).
- **Old session compatibility** -- `/resume` links subagents only by tool call ID, and old Anthropic tool input is no longer checked (#71).
- **Per-call subagent shadow entries** -- Replaced by the one-line subagent entries (#80).
- **Yellow editor border for `!` input** -- It suggested a shell mode that does not exist (#85).

## v0.5.0

Adds auto mode (#66) and the `web_search` and `web_fetch` tools (#65). This release also includes all changes from v0.4.4-dev1 and v0.4.4-dev2 (see CHANGELOG.md).

Also fixes follow-up items 58-62 from the 2026-10-18 live test, file path fixes for items 39, 52 and 53, terminal output fixes for items 11, 12 and 13, whitelist and approval prompt fixes for items 5, 6, 7, 9, 10 and 14, setup wizard, logging and TUI fixes for items 16, 17, 18, 42, 44 and 65, session loading and writer fixes for items 21-29, subagent session fixes for items 30, 31 and 32, compaction and failed run fixes for items 40, 64 and 66, stream end fixes for items 33, 34, 35 and 37, retry and watchdog fixes for items 46 and 50, SSE and OpenAI wire fixes for items 47, 48 and 49, prompt caching for item 45, wizard wrapping for item 67, usage from message_delta for item 68, and the `/resume` age column for item 69.

### Added

- **Auto mode** -- `--auto` or `/auto` sends each tool call that is not denylisted or whitelisted to an LLM classifier. Safe calls run with no prompt. Dangerous calls show the approval prompt with an `Auto mode:` reason line. A classifier error, timeout or unreadable reply goes to the prompt. `read`, `web_search` and `subagent` skip the classifier. The status bar shows `[AUTO]`. Auto and yolo turn each other off, and `--auto` cannot be combined with `--yolo` or `--prompt` (#66).
- **`autoMode` setting** -- `autoMode.model` picks a `modelConfig` entry for the classifier. When unset, the classifier uses the active model (#66).
- **Web search and fetch tools** -- `web_search` queries a self-hosted SearXNG instance. `web_fetch` returns a page as plain text, refuses private, loopback, link-local and CGNAT addresses (checked at connect time, so redirects are covered), ignores proxy environment variables, reads at most 5 MiB and times out after 30 seconds. Both are registered only when `webSearch` is set (#65).
- **`webSearch` setting** -- `backend`, `baseURL`, `maxResults` and `fetchMaxBytes` (#65).
- **Commit in `--version`** -- `--version` prints the git commit the binary was built from, with `-dirty` when it was built with uncommitted changes (#66).
- **Guard debug logging** -- With `GOHOME_DEBUG=1`, every guard decision (whitelisted, denylisted, yolo, user choice) and every approval or sudo password prompt is written to the debug log with the session, tool and command. The sudo password is never logged (18).
- **`maxTokensField` model setting** -- Chooses `max_tokens` or `max_completion_tokens` for the OpenAI wire (47).
- **`promptCache` model setting** -- Opt-in Anthropic prompt caching (45).

### Changed

- **Approval prompts for web tools** -- The prompt shows the search query or URL. For tools other than shell, "Allow always" reads "Allow always (every <tool> call)" and pattern editing is hidden (#65).
- **Dependencies** -- Added `golang.org/x/net` v0.63.0. Updated `golang.org/x/sys` to v0.50.0 and `golang.org/x/text` to v0.44.0 (#65).

### Fixed

- **`/resume` age column** -- At narrow widths the session title is cut instead of the age, so "just now" no longer shows as "just" (69).
- **Anthropic usage counts** -- Input and cache token counts are also read from `message_delta`. Some endpoints send zero in `message_start` and the real counts in `message_delta`, so the context meter and compaction trigger under-counted. Non-zero `message_delta` values replace the `message_start` values and are not added (68).
- **Compaction summaries** -- The summary request now ends with a user message asking for the summary. Before, the request often ended with a tool call or tool result, and the model continued the conversation instead of summarizing it (58).
- **E2E compaction test** -- `TestE2EAutoCompact` raises `MaxTokens` to 4096 for the summary, because a reasoning model could spend the default 256 tokens on thinking and return no text. The test also checks that the summary is a summary (59).
- **Tabs on screen** -- Tabs in assistant markdown, code blocks and thinking entries are expanded to spaces. Raw tabs left old text, such as the spinner, visible until a full redraw (60).
- **Shell `cwd` errors** -- A missing `cwd` gives "cwd does not exist: <path>", and a file gives "cwd is not a folder: <path>", instead of `fork/exec /bin/sh: no such file or directory` (61).
- **Spinner during approval** -- The spinner says "Waiting for approval..." while the approval menu is open (62).
- **Edit after write** -- A file created or overwritten with `write` counts as read, so `edit` no longer needs a `read` first (52).
- **Read-before-edit follows symlinks** -- Reading a file through a symlink and editing it through its real path (or the other way round) now works. On macOS, `/tmp/x/a.txt` and `/private/tmp/x/a.txt` match (53).
- **One session folder per directory** -- Symlinks in the working directory are resolved before the session folder name is built, so `/resume` from `/tmp/x` and from `/private/tmp/x` finds the same sessions. Sessions saved earlier from a path that contains a symlink were stored under the unresolved path and no longer show in `/resume`. Paths without symlinks are not affected (39).
- **Bidi characters** -- Bidi controls (U+061C, U+200E, U+200F, U+202A-U+202E, U+2066-U+2069) can make a command look different from what runs. The approval prompt now shows them as `\uNNNN` with the control-character warning, timeline text drops them, and a command with one gets no suggested whitelist pattern (11).
- **Unknown-tool summaries** -- The 60-column cut is now made after control characters are removed (timeline) or written out (approval prompt), so it can no longer split an escape sequence (12).
- **File names and session titles** -- Control sequences are removed from file names in the file search list and from session titles in the `/resume` picker. The selected file path is unchanged (13).
- **No pattern for chained commands** -- A command with a shell operator (`;`, `|`, `&`, `$(`, redirects, newlines) gets no suggested whitelist pattern. Such commands are never auto-approved, so a rule like `^git status;` never matched (5).
- **Allow always on sudo** -- A sudo command with no suggested pattern shows "Allow always (not available for this command)" instead of failing with "pattern is empty". Sudo prompts no longer show the "(e edit)" hint, since editing is disabled for sudo (6).
- **Empty-pattern hint** -- "Allow always" shows "(e edit)" when there is no suggested pattern, and the error line clears when moving with the arrow keys (7).
- **Tabs in whitelist matching** -- A tab now counts as a word boundary, so `^ls` allows `ls<TAB>-la` (9).
- **Carriage return** -- `\r` counts as a shell operator, so a command with one is never auto-approved (10).
- **Whitelist file mode** -- A new project `whitelist.json` is created `0600` and its folder `0700`. Existing files keep their mode (14).
- **Session write errors at exit** -- A session write or close error is printed to stderr ("gohome: session not saved") when gohome exits, in both TUI and headless mode. Before, a failure on the last turn was never reported, and headless mode never reported one (26, 28).
- **No broken lines after a failed write** -- Each session line and its newline are written in one call, so a failed write no longer leaves a lone newline (27).
- **Late session events** -- An event emitted after the session file is closed is logged at Warn instead of Debug (29).
- **Repaired tool results** -- Synthetic "skipped: no result recorded" results are now in `tool_use` order with the recorded ones (24).
- **Session loading** -- Lines are decoded without an extra copy, and blank-session cleanup stops reading a file at the first user message (21, 22).
- **Subagent IDs after a crash** -- A new subagent also skips child IDs already used by subagent session files on disk. Before, a crash between the child's start and the parent's spawn marker let the next resume reuse `<parentID>-sub-N` (30).
- **Resumed subagent links** -- A child session now records the tool_use ID of the parent's subagent call, and `/resume` links the child to that entry. Two subagents with the same task no longer swap. Task matching and newest-to-oldest linking are kept for children without a unique ID match (31).
- **Task matching with invalid UTF-8** -- Resumed children are matched on the raw task from the history instead of the cleaned timeline text, so a task with invalid UTF-8 still finds its entry (32).
- **Denylist confirmation** -- After creating `denylist.json`, the setup wizard shows "Wrote <path>" as step 10/10 before it closes. Choosing No closes the wizard as before (16).
- **Wizard text wrapping** -- The wizard prompt and error line wrap to the terminal width (17).
- **Sudo dialog scrolling** -- The full command shown with Tab in the sudo password dialog is capped to the screen height and scrolls with PgUp/PgDn, like the approval menu (42).
- **Model on resume** -- A resumed session that runs with a different model writes a `model_change` record, so the session file shows the model the requests use. `/model` switches are recorded the same way (44).
- **Control characters in the editor** -- The editor, live user entries and queued messages remove control sequences and bidi controls when drawn. A file name with an escape sequence picked from the file search list, or a pasted ESC or U+202E, no longer reaches the terminal. The text sent to the model is unchanged (65).
- **Rejected compaction summaries** -- A summary is not applied when it stopped at the output token limit (`max_tokens` or `length`), is empty, or is not shorter than the messages it replaces. The full history is kept and a notice says why (64, 66).
- **Fewer repeated compactions** -- After a rejected summary, compaction waits until the messages it kept as recent are part of what gets summarized, instead of asking again on every turn (66).
- **Failed runs are marked** -- When a run fails (not cancelled), an assistant message "[Run failed] <error>" is added after the unanswered message and saved in the session file. It shows on resume, the model sees it on the next turn, and roles still alternate (40).
- **Stream ended early** -- Both wires return one `ErrStreamEndedEarly` sentinel, so `errors.Is` works across packages (34, 37).
- **Pending tools after a stream error** -- Pending tool entries are marked as failed when a stream error arrives (33).
- **Token limit notice on resume** -- The `max_tokens`/`length` notice is rebuilt when a session is resumed (35).
- **Overload retry** -- A mid-stream `overloaded_error` is retried when no content has been received yet (46).
- **Idle watchdog** -- The idle-read watchdog pauses while the stream consumer is slow, so a slow TUI or stdout no longer cuts the stream (50).
- **SSE parsing** -- One SSE parser serves both wires and handles CR and CRLF line endings and multi-line `data:` payloads (49).
- **OpenAI tool call ids** -- A new tool call id at an index already in use starts a new tool call instead of joining the arguments (48).
- **Wizard wrapping** -- Wizard option descriptions and notices wrap at narrow widths (67).

## v0.4.4-dev2

Fixes from the 2026-10-17 codebase audit. IDs such as S1 or D4 refer to that report.

### Added

- **`thinking` model setting** -- `off`, `adaptive` or `budget` for the Anthropic wire. When unset, gohome uses `budget` if `thinkingBudget > 0`, otherwise `adaptive`. Adaptive sends `{"type":"adaptive","display":"summarized"}`. The budget must be at least 1024 and below `maxTokens`, checked at startup and on `/model` (L1, #52).
- **`reasoningEffort` on the Anthropic wire** -- Now sent as `output_config.effort` (L1, #52).
- **Retry-After and jitter** -- Retries now cover 408, 409, 429, 5xx and connection errors, honor `Retry-After` (capped at 60 s) and add jitter (L4, #52).
- **HTTP timeouts** -- A 5-minute response-header timeout and a 5-minute idle-read watchdog. There is no total client timeout, so long streams still work (L4, #52).
- **Prompt history** -- `Ctrl+P` / `Ctrl+N` recall earlier prompts and restore the draft (A7, #51).
- **Scrollable approval prompt** -- The expanded approval prompt has a height cap and scrolls with PgUp/PgDn (A8, #51).
- **Full command in the sudo password dialog** -- `Tab` shows the whole command before you enter the password (S4, #48).
- **Control characters shown in approval prompts** -- They appear as `\xNN` with a warning line (S5, #48).
- **Resumed subagents** -- Resuming a session loads its subagent sessions as read-only views linked to their tool entries (D2, #50).
- **"session not saved" notice** -- Session file write errors are shown in the TUI (D8, #50).
- **Truncation notice** -- A `max_tokens` or `length` stop reason shows a notice (D5, #50).
- **Config overlay scrolling** -- The `/config` overlay is clipped to the screen and scrolls with PgUp/PgDn (R20, #54).
- **Restart notice after `/config`** -- Saving the config says to restart gohome, and setup wizard failures show a notice (H5, #49).

### Changed

- **Default thinking mode is now adaptive** -- A model config with no `thinkingBudget` used to send a 10240 budget. It now sends adaptive thinking. Older models or proxies without adaptive support need `"thinking": "budget"` or `"thinking": "off"` (L1, #52).
- **Invalid settings JSON is an error** -- gohome exits and prints the file path instead of treating the file as empty (L7, #52).
- **Error bodies are capped** -- HTTP error bodies are read up to 64 KiB (L4, #52).
- **Esc Esc cancels a run** -- One `Esc` shows "Press Esc again to cancel", and `Esc` closes the file popup first (A7, #51).
- **External editor moved to `Ctrl+G`** -- `Ctrl+E` now moves to the end of the input line (R18, #54).
- **Session delete in the `/resume` browser** -- Delete is `Ctrl+D` then `y` (or `Ctrl+D` twice), and `d` types into the filter (R17, #54).
- **Default denylist rules** -- New setups get regex rules for `rm` and `mkfs` that handle flag order, quotes, `~`, `$HOME` and wrappers such as `sudo` and `env`. Spaces are squeezed before matching (S7, #48).
- **Owner-only config files** -- New settings and denylist files are written `0600`, and new `~/.gohome` folders are created `0700` (S6, #48).
- **Subagent views are read-only** -- Steers go to the main run, and cancel always targets the main run (A4, #51).
- **`/new` and `/resume` are refused during a run** -- Cancel the run first (A4, #51).
- **Resume uses the current model config** -- A resumed session no longer sends the model name stored in the session file (A6, #51).
- **Headless output** -- `--prompt` prints only the final main-session reply (A10, #51).
- **Sudo in yolo mode** -- Yolo opens the password dialog for sudo commands. Windows no longer shows a sudo dialog (A9, #51).
- **Subagent session IDs** -- Child sessions are named `<parentID>-sub-N` and are hidden from resume lists (D2, #50).
- **Shell output cap** -- Shell output keeps the first and last 32 KiB with an omitted-bytes marker (T1, #53).
- **Read tool limits** -- Lines over 2000 characters are cut, and a read stops at 100 KiB with a note giving the offset to continue from (T1, #53).
- **Shell timeouts** -- `timeout_ms` of 0 or less uses the default, and the tool description shows the configured timeouts (T3, #53).
- **Thinking entries collapse** -- `Enter` collapses and expands thinking entries. They are expanded by default (#54).
- **Go 1.26.9** -- `go.mod` and both workflows move from Go 1.25, which is no longer supported. This fixes 15 reachable standard library vulnerabilities reported by govulncheck (#55).
- **Dependencies updated** -- `golang.org/x/sys` v0.49.0 (fixes GO-2026-5024), chroma v2.27.0, goldmark v1.8.6, `x/exp/golden` v0.1.0 and a newer `teatest` (#55).
- **CI and release workflows** -- GitHub Actions moved to their latest major versions, golangci-lint is pinned to v2.15.0, CI builds set `main.version`, and every built binary has the 25 MB size check (#55).
- **Release notes** -- A release uses only its own CHANGELOG section. The release fails if the section is missing (#55).

### Fixed

- **`sudo -n` and pipes into sudo failed** -- The password is checked with `sudo -v` and passed on a separate file descriptor instead of stdin. If the check fails, the command does not run (M5, #47).
- **Whitelisted commands could be chained** -- Commands with shell operators never auto-approve, patterns must match whole words, and alternations stay anchored (S1, #48).
- **"Allow always" could whitelist everything** -- Empty and invalid patterns are rejected, suggestions are regex-escaped, and sudo suggestions are the full command ending in `$` (S3, #48).
- **Terminal escape sequences reached the terminal** -- Agent text, tool output, tool names, diffs and resumed history are sanitized (S5, #48).
- **Settings save errors were hidden** -- The setup wizard stays on the current step and shows the error (S6, #48).
- **Shell tool hung on output lines over 1 MiB** -- The pipe is drained after a scanner error (H1, #49).
- **Shell timeout left child processes running** -- The process group is killed, and partial output and the exit code are kept (H2, #49).
- **TUI froze or crashed at small terminal widths** -- Wrapping and horizontal rules handle widths of 0 or less (H3, H4, #49).
- **Cancelling the setup wizard crashed on the first message** -- A missing client is now an error (H5, #49).
- **HTTP and stream errors were not shown in the TUI** -- They are now shown as errors (A1, #49).
- **Sessions with a line over 64 KiB could not be loaded or listed** -- Long lines now load (D1, #50).
- **Tool results skipped by a steer were not saved** -- They are saved, and a `tool_use` with no result is repaired on load (D3, #50).
- **Invalid tool-call JSON broke later Anthropic requests** -- Invalid input is stored as `{}` and the call returns an error result (D4, #50).
- **Streams that ended early were treated as complete** -- They are now errors on both wires (D5, A3, #50).
- **Compacting a resumed session could orphan tool results** -- Replayed tool results are grouped into one message (D6, #50).
- **Cancelling during compaction saved a cut-off summary** -- The summary is applied only after the turn completes (D7, #50).
- **Emit after Close panicked** -- The event is dropped instead (D9, #50).
- **Work continued after cancel** -- Remaining tool calls are skipped, and active and queued approvals are denied and cleared (A2, #51).
- **Steer, queue and run routing** -- Only the main session's run end stops the spinner and drains the queue, and a late run end from a cancelled run is ignored (A4, #51).
- **`/model` raced with the running turn** -- Model settings are behind a lock, and switching applies the startup defaults (A5, #51).
- **Input handling** -- Only known commands are treated as slash commands, Arrow Down resumes auto-scroll, and `/cancel` when idle says "Nothing to cancel" (A7, #51).
- **Sudo edge cases** -- Wrong-password detection works in non-English locales, more sudo forms are detected, and a trailing `\` no longer swallows the exit code (A9, #51).
- **Headless mode** -- `Ctrl+C` works while reading stdin, and long stdin lines work (A10, #51).
- **Edit tool bugs** -- An empty `old_string` is rejected, and on CRLF files an LF-only `old_string` is retried with CRLF line endings (T2, #53).
- **Read-before-edit compared raw paths** -- Paths are compared in clean absolute form (T3, #53).
- **Styling lost at wrap points** -- The full SGR state is kept across wraps, and words that fit on the next line are not broken (R1, R12, #54).
- **Markdown rendering** -- Raw HTML is shown as text, code blocks and headings wrap, nested lists are indented once per level, wide tables fit, and heading style survives emphasis (R2, R3, R13, #54).
- **Tool entries** -- Diff colors use the marker position, tabs expand by column, multi-line commands show their first line, and tool args use `path` and `task` (R6, R11, R14, R15, #54).
- **File search** -- The list scrolls with the selection, results are scored before the cap, `fd` gets `--`, and the `find` fallback skips `.git/` (R7, R8, #54).
- **Backspace removed one byte** -- It now removes one character (R16, #54).
- **`/resume` could delete the active session** -- It is refused, and delete errors are shown (R19, #54).
- **Highlight cache churn and wheel timers** -- The cache evicts one entry at a time, and the mouse wheel uses one idle timer (R21, R23, #54).
- **Thinking blocks were merged** -- Thinking blocks keep arrival order and their own signatures, and signature-only blocks are kept (L2, #52).
- **`redacted_thinking` blocks were dropped** -- They are read, saved and sent back (L3, #52).
- **OpenAI error chunks ended the turn normally** -- `{"error":...}` chunks are now errors (L5, #52).
- **OpenAI wire details** -- `delta.reasoning` is read, a thinking-only assistant turn sends `content: ""`, and user text blocks are joined with a newline (L8, #52).
- **Config skeleton wrote placeholders** -- The skeleton no longer has an `example` model or `"string"` values (L6, #52).
- **Project files could not turn settings off** -- A project file can set `autoCompact` and `cacheSudoPassword` to false (L7, #52).
- **`retryBackoffMs` had no effect** -- The clients now use it (L7, #52).
- **Compaction ignored cache tokens** -- Compaction counts cache-read and cache-write tokens (L9, #52).
- **Windows release binaries were stripped and cross-compiled** -- The release workflow builds Windows natively on `windows-latest` without `-s -w`, matching CI (#55).
- **Docs and in-app help were out of date** -- README, help overlay, AGENTS.md and FUTURE.md now match the code (#56).

### Removed

- **`autoCompactTargetPct`** -- It was never read (L7, #52).

## v0.4.4-dev1

### Added

- **Sudo password dialog** -- After choosing **Allow once** or **Allow always** on a sudo command, a separate password dialog opens. Every key goes to the password field; Enter runs the command, Esc goes back to the menu, and Ctrl+C denies. The dialog also shows for subagent sudo commands (#45).
- **`cacheSudoPassword` setting** -- Opt-in setting (default `false`) that keeps the sudo password in memory until `gohome` exits. If sudo rejects the cached password, the cache is cleared and the next sudo command asks again. The setup wizard offers this option (#45).

### Fixed

- **Password keys triggered approval menu shortcuts** -- Sudo approval is now two steps, so typing the password can no longer select menu options such as allow or deny (#45).
- **"Allow always" on a sudo command broke later sudo runs** -- Whitelisted sudo commands now skip the menu but still open the password dialog, instead of running without a password (M4, #45).
- **Terminal prompts drew over the TUI** -- Shell commands now run in a new session with no controlling terminal on Unix, so programs that prompt on the terminal (sudo without a password, ssh password prompts) fail instead of taking over the screen (#45).
- **Approval and sudo dialog text overflowed** -- Text now wraps to the real content width (#45).
- **Mouse wheel moved the approval menu** -- Mouse capture stays on during approvals, so the wheel scrolls the chat; hold Shift to select text (#45).

## v0.4.3

### Added

- **`Ctrl+Y` copies the selected timeline entry** -- Replaces the old `c` key binding for copying the entry under the timeline cursor (H6, #42).
### Fixed

- **Steering corrupted multi-tool turns** -- A steer arriving between tool calls now produces "skipped: user steered" results for the remaining tools, and the steer message is appended after the complete tool result message. Previously `tool_use` blocks were left without matching `tool_result` blocks, which made the history invalid (H1, #42).
- **Steer messages delayed on text-only turns** -- When the LLM replies without tool calls, pending steers are drained and the loop continues. Stale steers are also drained on cancel so they do not leak into the next run (H2, #42).
- **Headless `--prompt -` auto-approved tools** -- `--prompt -` now requires `--yolo`, the same as `--prompt "text"` (H3, #42).
- **Auto-compaction requests rejected by the Anthropic API** -- Tool blocks are converted to plain text before summarization, `MaxTokens` defaults to 4096 when unset, and the split point no longer separates a `tool_use` from its result (H4, #42).
- **Inconsistent history after resuming a compacted session** -- The `Compaction` event now stores the full post-compaction history, and `Load()` restores it. Older session files fall back to the summary-only behavior (H5, #42).
- **`c` key swallowed when the editor was empty** -- Typing `c` into an empty editor now inserts the character; copy moved to `Ctrl+Y` (H6, #42).
- **Spinner tick chains multiplied** -- Only one 80 ms tick chain runs at a time. Previously every token delta started a new chain, so redraws grew with response length (#43).
- **Render throttle had no effect** -- Throttled deltas now reuse the last rendered frame instead of only deferring `rebuildViewport`. `renderThrottleMs: 0` now applies the 16 ms default (L2, #43).

### Changed

- **Chat render caching** -- Entry renders are cached whenever they are computed, so streaming entries are no longer rendered twice per frame and offscreen entries stay cached after resume or resize. The cursor marker is applied at output time, so moving the cursor no longer invalidates caches (#43).
- **Syntax highlighting cached** -- Highlighted code blocks are cached by language and code, and the chroma style and formatter are resolved once (#43).
- **`renderThrottleMs` semantics** -- `0` means the 16 ms default; a negative value redraws on every token (#43).

## v0.4.2

### Added

- **Headless CLI mode (`--prompt`)** -- Non-interactive execution. `--prompt "text"` runs a single prompt headlessly (requires `--yolo`), prints the final assistant text, and exits. `--prompt -` enables interactive JSONL-over-stdin/stdout mode for programmatic multi-turn sessions (requires `--verbose`). New `--verbose` flag emits all agent events as JSON lines. New `internal/headless` package implements `agent.Frontend` (#38).
- **Denylist guard** -- Shell command denylist that rejects dangerous commands before yolo or whitelist checks. Default patterns block `rm -rf /`, `mkfs`, fork bombs, and writes to `/dev/sd*`. Users can override via `~/.gohome/denylist.json` and `.gohome/denylist.json`. Supports both substring and regex matching (prefixed with `regex:`). Denylist rejections return a `DenyInfo` message to the LLM so it can self-correct. Config wizard now offers optional denylist scaffolding (#38).
- **Mid-turn steering** -- Users can now inject messages between tool calls while the agent is in-flight, instead of waiting for all tools to complete. Steered messages appear as user entries in the timeline. New `EventRunDone` event distinguishes "turn done" from "run done", fixing the InFlight dead zone (#40).
- **Mouse idle timeout** -- After 2 seconds of no mouse wheel activity, mouse capture is automatically disabled so native text selection works. The next scroll re-enables it. Clicking shows a transient "Hold Shift to select text" hint in the status bar (#40).
- **`/mouse` slash command** -- Explicit toggle for mouse tracking on/off (#40).
- **`/clear-queue` slash command** -- Clears all pending queued messages (#40).
- **`Ctrl+D` to pop last queued message** -- Removes the most recently queued pending message (#40).
- **Pending message combining** -- When the agent finishes a run and pending messages exist, they are combined into a single message (joined with newlines) instead of firing one at a time (#40).
- **Approval prompt expand/collapse** -- Long approval summaries are now truncated to 3 lines with a "(v to expand)" hint. Press `v` to toggle full view (#40).
- **E2E test suite** -- 11 end-to-end tests against live LLM endpoints covering smoke roundtrip, headless tool call, shell tool, write+read chain, edit tool, error recovery, subagent spawn, session resume, headless multi-turn, interactive with tools, and auto-compaction. Runs with `-tags e2e` build tag (never in CI) (#39).
- **Windows Defender mitigations** -- PE application manifest embedded for UAC level, DPI awareness, and UTF-8 codepage. Version info embedded via `goversioninfo`. Windows binary now built natively on `windows-latest` CI runner instead of cross-compiled. Strip flags (`-s -w`) no longer used for Windows builds (#39).

### Fixed

- **Tool results matched to wrong entries** -- When multiple tool calls arrived in a single LLM turn, results were matched by backwards position search, causing tool A's output to display under tool B's entry. Now stores `ToolUseID` on `TimelineEntry` and matches by ID (#40).
- **Auto-scroll re-enable** -- Scrolling down to the bottom of the conversation now re-enables auto-scroll. Previously `ScrollDown` unconditionally disabled auto-scroll (#40).
- **Denylist rejection halted agent** -- Denylist rejections now return `DenyInfo` to the LLM (as a tool error result) instead of halting the agent, allowing it to self-correct (#38).
- **Partial compaction for cache preservation** -- Auto-compact now keeps the first 2 messages (stable prefix) and last 4 messages (recent turns) intact, only summarizing the middle portion. This preserves the prompt cache prefix and recent context (#40).
- **Config wizard unreachable** -- Model resolution exited with `os.Exit(1)` when `ModelConfig` was empty, making the setup wizard unreachable. Now defers model resolution so the wizard can trigger in interactive mode (#38).

### Changed

- **Chat rendering optimized** -- `Render()` now uses a two-pass approach: pass 1 computes line offsets via `entryLineCount` (cache-aware), pass 2 only renders entries overlapping the visible window. Skips offscreen entries entirely (#40).
- **`NewGuard` signature** -- Now accepts a `*Denylist` parameter (nil disables deny checking): `NewGuard(wl, fe, dl)` (#38).
- **`agent.Frontend` interface** -- Added `SteerCh() <-chan string` method (#40).
- **CI: Windows build now native** -- Windows binary is built on `windows-latest` runner instead of cross-compiled from Linux (#39).

## v0.4.1

### Added

- **Auto-compaction** -- Automatic conversation summarization when token usage approaches the context window limit. Configurable via `autoCompact`, `autoCompactMode`, `autoCompactPct`, and `autoCompactLeftover` settings. Supports percentage and leftover trigger modes (#35).
- **Sudo password handling** -- Shell commands requiring sudo now trigger a dedicated approval prompt with password input, forwarded to the process via stdin (#36).
- **Smart auto-scroll** -- Viewport no longer forces scroll-to-bottom on every update. Manual scroll position is preserved; auto-scroll resumes only on user submit, slash commands, session switching, or cancel (#36).
- **PgUp/PgDown during approval prompts** -- Timeline scrolling now works while an approval prompt is active (#36).
- **Mouse wheel scrolling** -- Mouse wheel events scroll the timeline viewport (#36).

### Changed

- **Shell tool (renamed from bash)** -- The tool exposed to the LLM is now named "shell". On Windows, the executor launches PowerShell instead of cmd /c, so the LLM generates native commands. Config fields renamed from `bashTimeoutMs`/`maxBashTimeoutMs` to `shellTimeoutMs`/`maxShellTimeoutMs` (#34).

## v0.4.0

### Added

- **Unified FIFO approval queue** -- Subagent tool approvals now surface in the main session without requiring session switching. A flat FIFO queue replaces the per-session pending map, with session labels on cross-session approval overlays (#30).
- **Denial return-to-user flow** -- Tool denial now returns control to the user instead of immediately sending the denial back to the LLM. New `ErrToolDenied` sentinel and `EventToolDenied` event, with a "Tool call denied" notice in the TUI (#31).
- **TUI spinner states** -- Spinner now transitions through Sending, Thinking, and Processing states for clearer feedback during LLM turns (#32).

### Fixed

- **Token tracking** -- Token counts are now replaced per-turn instead of accumulated, matching how Anthropic and OpenAI report total input tokens (#32).
- **OpenAI adapter usage capture** -- Usage data is now captured from non-empty-choices chunks, fixing missing token counts for OpenAI-wire endpoints (#32).
- **CWD in statusbar** -- The current working directory and git branch are now shown in the status bar (#32).
- **Windows clipboard null-byte stripping** -- Null bytes from Windows clipboard paste are now stripped (#28).
- **Scroll line counter** -- Scroll position now tracks cursor position correctly and reaches 100% (#28).

### Changed

- **Architecture: restored in-process** -- Removed the daemon-client model introduced in v0.3.0. The agent now runs in the same process as the TUI with direct channel communication, eliminating Unix socket dependency, RPC serialization overhead, and associated concurrency bugs. Windows support is restored (#29).
- **In-process model switching** -- /model command rebuilds the LLM client directly in-process instead of routing through daemon RPC. Agent params (maxTokens, thinkingBudget, reasoningEffort) are updated immediately.

### Removed

- **Daemon mode** -- Removed daemon server, JSON-RPC protocol, Unix socket communication, RPCFrontend, ClientFrontend, and --stop CLI flag (~3,085 LOC removed, net -4,127 LOC) (#29).
- **--stop CLI flag** -- No daemon to stop.

## v0.2.5

### Added

- **Subagent shadow entries** -- Child subagent tool calls are mirrored as indented, dimmed entries in the parent timeline, providing visibility into subagent activity without switching focus. A sliding window of max 3 shadows per child is maintained.
- **Tool output preview** -- Collapsed tool entries now show the last 3 lines of output as dimmed preview text, giving a quick glance at results without expanding.
- **Edit tool diff box** -- Edit tool calls render a bordered unified diff preview below the entry, with red/green line coloring for removals/additions. Error status shows a red border with dimmed content.
- **Subagent read-only mode** -- Completed subagent sessions now display a "[Session complete]" label and reject text input, preventing accidental interaction with finished sessions.
- **Cursor-viewport sync** -- Arrow key navigation through timeline entries now scrolls the viewport to keep the cursor on-screen, with pinning for entries taller than the viewport.

### Fixed

- **Subagent sessions stuck in "running" state** -- `EventSessionEnded` is now emitted when a subagent finishes or is cancelled, so the TUI correctly clears the InFlight flag (#16).
- **Subagent lifecycle state tracking** -- Subagent sessions now show accurate states: "running" while InFlight, "returning" when returning results to the parent, and "complete" when the parent receives the tool result (#18).
- **Scroll flicker on tall entries** -- `EnsureCursorVisible` no longer oscillates between top and bottom when an entry is taller than the viewport.
- **PgUp/PgDn scroll amount** -- Page scrolling now uses full-page increments instead of a fixed 5-line jump.
- **WrapText newline handling** -- Fixed line counting for content containing embedded newlines, correcting scroll math for multi-line tool output.

### Changed

- **LLM client scaffold deduplication** -- Extracted shared HTTP retry, error handling, and SSE pump logic into `common.StreamRequest`, eliminating ~165 lines of duplicated code between the Anthropic and OpenAI adapters. Deleted per-adapter `retry.go` files (M1).

## v0.2.4

### Fixed

- **Mutex self-deadlock in session swaps** -- `/new` and `/resume` slash command closures no longer deadlock by re-acquiring a held lock; closures now receive `(oldSess, oldWriter)` as parameters.
- **Data race in model switching** -- `SetModel` callback no longer writes `sess.ModelConfig` outside the lock; new `SetModelConfig()` method provides proper synchronization.
- **Stale model state on `/new`** -- `/new` now reads the current model config at call time instead of capturing the startup value.
- **Crash on `/new` after `/resume`** -- `runLoop` held stale session/writer references across the blocking `AwaitUserInput` call; a session swap closed the old writer, and sending on the closed channel panicked. References are now re-fetched after unblocking.

### Changed

- **Active modal system** -- Replaced the cascading flag-based modal system with an `activeModal` slot implementing the `Interactive` interface. New `HelpOverlay` and `TokensOverlay` types reduce `Update()` key dispatch from a 6-level priority ladder to a 3-level cascade (H4 completion).
- **Consolidated `/endpoint` and `/model`** -- Merged the half-implemented `/endpoint` and `/model` commands into a single `/model` command that rebuilds the LLM client at runtime. Config terminology renamed from `Endpoint` to `ModelConfig` throughout (M2).
- **File reorganization** -- Renamed `model_overlays.go` to `model_external_editor.go` (now contains only external editor logic).

## v0.2.3

### Added

- **Render caching** -- Per-entry render cache eliminates redundant markdown and syntax highlighting on unchanged timeline entries, dramatically improving TUI responsiveness in large conversations.
- **Render throttling** -- New optional `renderThrottleMs` config setting gates redraws during token streaming, preventing excessive refreshes on slow terminals. Defaults to 0 (no throttling).
- **Editor word wrap** -- Long lines in the input editor now wrap at word boundaries with sticky column navigation.
- **CLAUDE.md developer guide** -- Comprehensive documentation of project architecture, build/test commands, key interfaces, data flow, CI setup, and debug logging.
- **Code audit (FABLE_REVIEW.md)** -- Detailed technical review documenting high, medium, and low priority findings with line-number citations and suggested fixes.

### Fixed

- **Turn cancellation wired end-to-end** -- `/cancel`, Esc, and single Ctrl+C now properly cancel in-flight LLM turns via per-turn context cancellation, preventing UI/agent state divergence (H1).
- **Data races in session swaps** -- `/new` and `/resume` are now safe to call mid-turn. A new mutex-guarded `agent.State` type owns session and writer references, and swaps cancel the active turn first (H2).
- **OpenAI adapter parallel tool results** -- Multiple tool results in a single turn are no longer silently dropped. `buildOpenAIBody` now flattens `RoleTool` messages into one `openaiToolMessage` per `BlockToolResult` block (H3).

### Changed

- **TUI model decomposition** -- Split `model.go` (1407 lines) into focused subfiles: `model_agent.go`, `model_approval.go`, `model_keys.go`, `model_slash.go`, `model_overlays.go` (partial H4).
- **Main loop refactored** -- New `runLoop()` encapsulates the agent REPL with per-turn context cancellation, cleanly separating the event loop from session lifecycle management.

## v0.2.2

### Added

- **Help overlay** -- `/help` command and `Ctrl+H` keybinding open a scrollable overlay showing all keybindings, slash commands, and CLI flags.
- **Configurable settings** -- Context window, max tokens, thinking budget, bash timeouts, context warning thresholds, and retry backoff are now configurable via `settings.json` instead of being hardcoded. All new fields use `omitempty` so existing configs require no changes.
- **Copy to clipboard** -- Press `c` while browsing history to copy the selected entry to the system clipboard. ( Does not work over SSH )
- **Scroll-stable block expansion** -- Expanding thinking or tool blocks no longer jumps the viewport. The scroll position is anchored and expanded blocks get a subtle background highlight.
- **Thinking blocks in OpenAI wire protocol** -- The OpenAI-compatible adapter now parses `reasoning_content` deltas and emits thinking events, enabling thinking block rendering for OpenAI-wire endpoints.
- **Thinking block persistence** -- Thinking blocks (including signature data) are saved to session JSONL files so they are preserved and displayed when resuming a session.
- **Session load validation** -- Malformed thinking blocks (empty text) are logged as warnings when loading session files, providing visibility into data quality without blocking resume.

### Fixed

- Thinking block signature field is now captured from Anthropic `signature_delta` events and forwarded through the stream, fixing extended thinking continuations on session resume.
- LLM adapters now handle `BlockThinking` when building request messages for resumed sessions, preventing dropped thinking blocks.
- The `c` key no longer swallows input when the timeline is empty.
- Context warning thresholds are validated at startup to ensure the warning level is below the critical level.
- Thinking blocks now collapse automatically after reasoning completes, matching the collapsed-by-default behavior of resumed sessions.
- Resumed thinking blocks default to collapsed (previously expanded), reducing visual noise when loading old sessions.

## v0.2.1

### Added

- **Thinking blocks** -- Anthropic thinking/reasoning blocks are parsed from the SSE stream, forwarded through the agent event pipeline, and rendered in the TUI as collapsible entries with line counts. Spinner shows "Thinking..." during reasoning and "Generating..." during token output.
- **File search popup** -- Type `@` followed by a query to search project files using `fd` (with `find` fallback). Results are scored and ranked (exact filename > prefix > substring). Navigate with Up/Down or Tab, confirm with Enter to insert the path.
- **Pending message queue** -- Messages typed while the agent is streaming are queued and automatically sent when the current turn completes. Queue is cleared on `/cancel`.
- **Ctrl+C cancellation** -- Ctrl+C cancels in-flight turns or dismisses approval prompts; double-tap quits the app. Escape also cancels the spinner.
- **Table rendering** -- GFM tables are rendered with box-drawing borders in markdown output.
- **Tab completion for slash commands** -- Tab auto-completes slash commands with first-match highlighting in the palette.
- **Session browser** -- `/resume` now shows an interactive session browser with filtering and search via a new SelectListComponent.
- **Model selector** -- New `/model` command with interactive ModelSelectorComponent for switching LLM models at runtime.
- **Resume with history** -- When resuming a session, prior conversation history is loaded and displayed in the TUI.
- **Approval prompt navigation** -- Up/Down arrows navigate approval options with selection markers, Enter confirms. Press `e` to edit allow-always patterns, `4` for deny+steer with steering message input.
- **Blank session cleanup** -- Empty JSONL session files (no user messages) are automatically removed on shutdown.
- **Token usage overlay** -- `/tokens` overlay shows token usage breakdown and context window percentage.
- **Context fullness warnings** -- Warnings displayed at 80% and 95% context window thresholds.
- **Tool status colors** -- Tool execution results shown with pending/success/error color indicators.
- **Status bar** -- Session ID, model name, token progress bar, and YOLO mode indicator.

### Fixed

- CI release workflow now creates draft releases and handles pre-existing releases correctly.
- Anthropic API requests now include the `thinking` parameter so thinking blocks are actually returned.

## v0.2.0

Complete rewrite from web-based agent to a single-binary terminal UI (TUI) built with [Bubble Tea](https://github.com/charmbracelet/bubbletea). The old web server, SQLite session store, and browser frontend have been removed.

### Added

- **TUI** -- Bubble Tea app with markdown rendering, syntax highlighting, input editor with history, token progress bar, slash command palette, bracketed paste, and external editor support (`Ctrl+E`)
- **Dual LLM adapters** -- Anthropic-wire and OpenAI-compatible SSE streaming with shared retry logic
- **Tool-call guardrails** -- whitelist-based auto-approve, four-option approval prompt (allow once / allow always / deny / deny + steer), `/yolo` toggle
- **Subagents** -- spawn isolated child agent sessions from within the agent loop, with per-session TUI strips and focus cycling
- **JSONL sessions** -- file-based session persistence with `--resume` to continue the most recent session
- **Config** -- global (`~/.gohome/settings.json`) and project-level (`./.gohome/settings.json`) endpoint configuration
- **CLI flags** -- `--version`, `--endpoint`, `--model`, `--yolo`, `--resume`
- **CI** -- cross-platform test matrix, lint, cross-build (linux/amd64, darwin/arm64, darwin/amd64, windows/amd64), binary size guard

### Removed

- Web server, browser frontend, SQLite session store, MCP client, Goreleaser config, Dockerfile

## v0.1.1

- File edit tool
- Documentation updates

## v0.1.0

- Initial release with web-based agent UI
- Anthropic LLM client with thinking blocks
- File read, file write, and shell tools
- SQLite-backed session persistence
- MCP client support
