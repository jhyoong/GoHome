# Usage

- [CLI flags](#cli-flags)
- [Keybindings](#keybindings)
- [Slash commands](#slash-commands)
- [Images](#images)
- [Subagents](#subagents)
- [Skills](#skills)

## CLI flags

gohome takes flags only. An extra argument prints the usage and exits with code 2. An empty value, for example from `--session "$ID"` with an unset variable, is an error (exit 2) for `--cwd`, `--model`, `--prompt`, `--session`, `--show-session`, `--stop-session` and `--delete-session`. When the TUI cannot start, for example without a terminal, gohome prints the error and exits with code 1; scripts use `--prompt`.

| Flag | Description |
|---|---|
| `--model <name>` | Select a configured model config by name |
| `--yolo` | Start in yolo mode: no approval prompts, except for writes to config files and skill folders and for a `sudo` password (see [Yolo and auto mode](APPROVALS.md#yolo-and-auto-mode)). With `--prompt`, shorthand for `--approve=yolo` |
| `--auto` | Start in auto mode: an LLM classifier allows safe tool calls and prompts only for destructive ones. Cannot be combined with `--yolo` or `--prompt` (use `--approve=auto` for headless runs) |
| `--approve <policy>` | Headless approval policy: `deny` (default), `auto`, `ask` or `yolo`. Requires `--prompt`. See [Headless mode](HEADLESS.md) |
| `--resume` | Resume the most recent session for the current working directory. If the session cannot be loaded, gohome exits with an error. With no sessions yet, it starts a new one. A session with no messages that another gohome has open is skipped |
| `--session <id>` | Resume the session of the current folder (or of `--cwd`) with this ID, or with its file name without `.jsonl`. The ID is also in the `gohome: resuming session <id>` line and the `Resumed: <id>` status. Works in the TUI, with `--prompt` and with `--control`. An unknown ID is an error. Cannot be combined with `--resume`. A session that a background run still uses opens a viewer (see [Background runs](BACKGROUND.md)) |
| `--cwd <dir>` | Run as if gohome was started in `<dir>`: it sets the working directory first, before settings, sessions and relative paths are resolved. A missing folder is an error (exit 2), except with the four session flags below: they then look for the sessions of that folder |
| `--prompt <text>` | Run a single prompt headlessly and exit. No `--yolo` needed: calls that are not whitelisted are refused unless `--approve` says otherwise. Use `--prompt -` for interactive JSONL-over-stdin/stdout mode (requires `--verbose`) |
| `--image <path>` | Attach an image to the `--prompt` message. Can be given more than once. Requires `--prompt <text>`; not allowed with `--prompt -` (use the JSONL `images` field). See [Images](#images) |
| `--control` | Run one session for another program, over JSON lines on stdin and stdout. Not on Windows. Takes only `--cwd`, `--session`, `--resume`, `--model`, `--auto` and `--yolo`. See [Control mode](CONTROL.md) |
| `--list-sessions` | Print the sessions of all folders as JSON lines and exit. Takes only `--cwd` |
| `--show-session <id>` | Print one session of the folder as JSON and exit |
| `--stop-session <id>` | Stop the background run of a session and exit |
| `--delete-session <id>` | Delete a session and exit |
| `--verbose` | Emit all agent events as JSON lines to stdout (for programmatic use with `--prompt -`) |
| `--silent` | With `--prompt`, do not print notices or denied calls to stderr. Errors are still printed. Cannot be used with `--verbose` |
| `--config` | Print merged configuration and exit. API keys and all header values are masked |
| `--show-system-prompt` | Print the final system prompt, with the state of each section, such as default or custom, and exit |
| `--version` | Print version and the git commit it was built from, then exit |

## Keybindings

| Key | Action |
|---|---|
| `Enter` | Submit input. With an empty editor: on a subagent line, open that subagent's view; on another entry, expand or collapse it |
| `Left` | With an empty editor, in a subagent view: go back to the main view |
| `Up` / `Down` | Move the cursor through timeline entries when input is empty |
| `Shift+Enter` or `Alt+Enter` | Insert newline. Shift+Enter needs a terminal that reports it (iTerm2, Ghostty, WezTerm, kitty; Windows Terminal not yet confirmed) |
| `Esc` `Esc` | Cancel the current run (a single `Esc` shows "Press Esc again to cancel"). `Esc` only cancels; it does not leave a subagent view. If no tool ran yet, the cancel undoes the send: your message leaves the chat and the session file and is back in the editor. Otherwise the text streamed before the cancel stays in the history, followed by `[Cancelled by the user]`, so the model answers only your next message. `Ctrl+C` and `/cancel` do the same. While a cancelled run is still stopping, for example in a shell command that takes a moment to end, new messages are queued and sent when it has stopped. `Ctrl+C`, `/cancel` or one `Esc` puts them back in the editor |
| `Esc` (once, during a run) | Put unsent messages (`Pending:` and `Queued:`) back in the editor, in the order you wrote them. The next `Esc` counts as the first press of a cancel |
| `Ctrl+C` (once) | Cancel current LLM turn or close approval prompt. At the prompt of a parked call: leave it parked and quit (see [Background runs](BACKGROUND.md)) |
| `Ctrl+C` (twice quickly) | Quit |
| `Ctrl+G` | Open current input in external editor (`$VISUAL`, then `$EDITOR`, then `vi`; `notepad` on Windows, the same lookup as `/config`). Arguments in the value are split on spaces, unless the whole value is a program path |
| `Ctrl+A` / `Ctrl+E` (or `Home` / `End`) | Move to start / end of the input line |
| `Ctrl+K` / `Ctrl+U` | Delete to the end / start of the input line |
| `Ctrl+P` / `Ctrl+N` | Previous / next submitted prompt. Your draft is saved and comes back after the newest prompt. When you change a recalled prompt, or a message comes back to the editor while one is shown, the new text is the draft and the old draft goes into this list, so `Ctrl+P` finds it. The list holds each text once and is not saved to disk |
| `Ctrl+H` | Open help overlay |
| `Ctrl+Z` | While a run is active: open the menu to send the session to the background (same as `/background`) |
| `Ctrl+Right` / `Ctrl+Shift+Right` | Focus next session (main, then subagents). On macOS use `Ctrl+Shift+Right`: macOS keeps `Ctrl+Right` for switching Spaces |
| `Ctrl+Left` / `Ctrl+Shift+Left` | Focus previous session |
| `Shift+Tab` | Toggle AUTO mode (same as `/auto`) |
| `Ctrl+D` | Pop last queued pending message (in the `/resume` browser: delete the selected session) |
| `PgUp` / `PgDn` | Scroll viewport |
| `@` | Open the file search popup: type a query after `@` at the end of the text. The query is a part of a file name or of a path in the project, such as `@parser` or `@internal/tui`; matches in the file name come first. `Enter` and `Tab` wait while the list is still from an older query. With [`fd`](https://github.com/sharkdp/fd) installed, hidden and ignored files are left out; without it, only `.git` is. The program must be named `fd`; on Debian and Ubuntu, link `fdfind` to that name. A prompt from the history or a message that comes back to the editor does not open it |
| `/` | Open slash command with inline autocomplete |
| `Tab` | Complete a slash command (the first match), or confirm the file search selection. In the sudo password dialog: show the full command |
| `v` | Show the full command, all arguments and the full change in an approval prompt, or less of it |
| `1`–`5` | Pick option in approval prompt |
| `↑` / `↓`, `←` / `→` | Move between the options of an approval prompt; left and right switch between Allow and Deny when they are side by side |
| `e` | Edit the rule for "Allow always" in an approval prompt: the shell pattern, or the host of a `web_fetch` call |
| `Esc` | Deny and stop / close overlay / dismiss file search |
| `Ctrl+Y` | Copy selected timeline entry to clipboard (when cursor is active). The status line says when it fails, or when the clipboard does not answer in 5 seconds. Linux needs `wl-copy` (Wayland), `xclip` or `xsel` |
| `Ctrl+V` / `Alt+V` | Paste an image or copied files from the clipboard as a path. Windows Terminal uses Ctrl+V itself, so use Alt+V there |

### Text in the editor

The editor sends the text that it shows. This holds for typed and pasted text, `Ctrl+G`, `Ctrl+P` and messages that come back to the editor:

- Control characters, bytes that are not valid text, and characters that reorder text show as text, such as `\x1b` or `\u202e`, and are sent like that. From a paste, the terminal library removes whole escape sequences that are not keys, such as colour codes, before gohome sees them, while a lone ESC and the code of a key show as text (`\x1b`), so what is sent is always what is shown. The direction marks of Hebrew and Arabic text (LRM, RLM, ALM) stay as they are.
- Invisible characters, such as a zero-width space, show as text too. Joiners and variation selectors stay as they are after a character that is not ASCII, and in key emoji such as `1` in a box, so emoji and scripts that need them work.
- Every kind of line end becomes a line break. A tab becomes four spaces.
- Blank lines before and after a message are not sent. The indentation of its first line is. In the chat, an indentation of more than half of the width shows as a mark such as `[204 spaces]`; the message itself is not changed. Thinking blocks and some text of the model, such as an HTML block, use the same mark.

A field with one line, such as a list filter or a value in `/config` and the setup wizard, takes a paste as one line: line breaks and tabs become a space.

### Timeline cursor

When the input editor is empty, `Up` and `Down` arrow keys move a `>` cursor through the conversation timeline. The cursor highlights the selected entry. Press `Enter` on a tool or thinking entry to expand or collapse its details. Thinking blocks are expanded by default, so reasoning content is visible as it streams in. In the view of a finished subagent the editor is hidden, so these keys work there also when you have a draft. The draft stays in the editor, and that view takes no typed or pasted text. To type a slash command, go back to the main view first (`Left` or `Ctrl+Left`).

When you scroll up, the status bar shows `Ln 63/119 (52%)`: the last line on the screen, of all lines in the view.

### Spinner

The spinner line shows what the agent is doing, with the elapsed time: `Sending`, `Thinking` and `Generating` (both with the time to the first token), `Running <tool>: <arg>`, `Waiting for approval`, `Waiting for your answer`, `Processing`, `Retrying (n/max) in <t>`, `Sending (retry n/max)`, `Compacting`, `Retrying compaction (n/max) in <t>`, and `Subagent i/n: <task>`. There is no live token estimate. Token counts in the status bar, `/tokens` and warnings include cache read and write tokens.

### Long tool output

A collapsed tool entry shows at most three rows of output. It takes the last three lines and shows the start of each, so an output of one long line can use all three rows. When something is left out, the last row says what, for example `+12 earlier lines, long line cut (enter to expand)`. In a narrow window it says only `enter to expand`. The answers to a `question` call are always shown in full.

When a line of output overwrites itself with carriage returns, as a progress bar does, the chat shows only its last state. The model gets all states of the line, within the limits below.

The timeline keeps at most 64 KiB of each tool's output for display: the first and last 32 KiB, with a line saying how many bytes were left out. This also applies to resumed sessions. This cap is for display only.

The tools have their own limits for what the model gets. `shell` keeps the first and last 32 KiB of the output of a command; the middle of a longer output is not saved. `read` returns at most 2000 lines (the model can ask for more), 2000 characters of each line and 100 KiB in one call, and a note tells the model where to continue. The limit for all tool results of one reply is in [Auto-compaction](CONFIGURATION.md#auto-compaction).

### Mouse and text selection

Mouse capture stays on, so the wheel always scrolls the chat. To select text, hold a modifier key while you drag:

| Terminal | Hold |
|---|---|
| iTerm2 | `Option` |
| macOS Terminal.app | `Fn` |
| VS Code terminal on macOS | `Option`, after you set `terminal.integrated.macOptionClickForcesSelection` to `true` |
| Other terminals (Ghostty, WezTerm, Alacritty, kitty, Windows Terminal, VS Code on Windows, Linux terminals) | `Shift` |

The status bar shows the right hint when you click. To turn capture off, run `/mouse`; it stays off until you run `/mouse` again. Then text selection is native but the wheel no longer scrolls the chat.

## Slash commands

| Command | Status |
|---|---|
| `/yolo` | Toggles yolo mode (no approval prompts, except for config writes and `sudo` passwords). Turning it on turns auto off |
| `/auto` | Toggles auto mode (an LLM classifier approves safe tool calls). Turning it on turns yolo off |
| `/tokens` | Opens token usage detail overlay |
| `/systemprompt` | Shows the system prompt sent to the model, with the state of each section, such as default or custom. Control and invisible characters show as codes such as `\x1b` |
| `/skills` | Lists the skills found, where each came from, whether it is listed, left out or disabled, and the scan warnings. See [Skills](#skills) |
| `/<skill-name> [text]` | Loads that skill into the message. See [Skills](#skills) |
| `/compact` | Summarize older messages now (only when no run is active) |
| `/quit` | Exits the process |
| `/background` | While a run is active: choose how approvals are handled, then send the session to the background. gohome keeps running in the terminal without a screen; the shell prompt does not come back |
| `/cancel` | Cancels the current run. Pending and queued messages go back into the editor |
| `/new` | Starts a new session. Refused while a run is active or still stopping |
| `/resume [filter]` | Opens a session browser to resume a previous session. Refused while a run is active or still stopping. The argument pre-fills the filter. Type to filter, `Enter` resumes, `Ctrl+D` then `y` (or `Ctrl+D` again) deletes the selected session and its image folder. The active session cannot be deleted |
| `/model <name>` | Switches the active model config (rebuilds the LLM client). Without arguments, opens a selector listing all configured model configs, with the active one first and marked `(current)` |
| `/mouse` | Turns mouse capture on or off. Off gives native text selection but no wheel scrolling |
| `/clear-queue` | Clears all pending queued messages |
| `/config` | Opens the settings editor for the global and project files. Saved settings apply at once, except `defaultModel`, which is used at the next start, and those marked `⟳` (see [Settings editor](CONFIGURATION.md#settings-editor)) |
| `/help` | Opens the help overlay (same as `Ctrl+H`) |

## Images

gohome can send images to models that support vision. Every image is resized before it is sent: the longest side is at most 1568 px and the area at most about 1.15 megapixels. Smaller images are not scaled up. Source files can be PNG, JPEG, GIF (first frame) or WebP, up to 20 MB and 50 megapixels. JPEG rotation (EXIF orientation) is applied, so a rotated phone photo is sent upright.

- **TUI:** put the path of an image file in your message. You can paste it, drag the file into the terminal, or type it. Quoted paths, escaped spaces, `file://` URLs and `~` work, and relative paths start from the project folder. The text stays as typed, and the chat shows a line such as `[image: shot.png 1200x800]`. A path that is not an image is left alone.
- **Clipboard paste (TUI):** in the main editor, Ctrl+V (Alt+V in Windows Terminal) pastes a copied image or copied files as paths. Copied files come before image data. If your terminal sends an empty paste when the clipboard holds no text, its own paste key does the same. An image over 20 MB is refused at once. Other images are saved as `~/.gohome/clipboard/<hash>.png`, and files there older than 24 hours are deleted when the TUI starts. macOS uses `osascript`, Linux needs `wl-paste` (Wayland) or `xclip` (X11), and Windows reads the clipboard directly. It does not work over SSH or in headless mode (use `--image`).
- **`read` tool:** when the model reads an image file, it gets the image. The same approval and whitelist rules apply as for any `read`.
- **`--image <path>`:** attaches an image to the `--prompt` message. It can be repeated. It needs `--prompt <text>` and cannot be used with `--prompt -`. An unreadable image is a usage error (exit code 2) and nothing is sent.
- **JSONL:** with `--prompt -`, a `user_message` can carry an `images` array of paths: `{"type":"user_message","content":"What is this?","images":["a.png"]}`. Relative paths start from the working directory. If a path cannot be read, gohome emits a warning and the whole message is skipped.
- **Paths in headless text:** as in the TUI, an image path written in the `--prompt` text or in a JSONL `content` field is attached too. Relative paths in the text start from the project folder. A path in the text that is not an image is left alone.

gohome saves the resized copy of each image next to the session file, in `sessions/<project>/<session name>-images/`. The session file stores only the path, never the image data. If a copy is deleted, resuming the session shows a warning and the model gets the text `[image missing: <path>]` instead.

**Vision notice.** At startup and after a model switch, the TUI asks the endpoint whether the model supports vision (LiteLLM, oMLX, Ollama and llama.cpp are checked). If it finds no support, it shows once: `Vision support not detected for <modelName>. Images may be ignored or rejected.` This is a warning only. Images are still sent. Headless mode does not run the check.

**Server rejects images.** If the server answers a request that has images with a 4xx error (for example 400 Bad Request, but not 401, 403 or 404, which are about the key or the model name, and not 408, 409 or 429), gohome sends the same request once more with each image replaced by the text `[image not sent: <path>]`. If the server accepts that, gohome shows one notice: `The server rejected the request with images. Images in this session are now sent as text. Switch to a vision model to send images.` For the rest of the session, requests to that model send the text instead of the images, so the session keeps working. This is kept in memory only: switching models or starting a new session sends images again. Timeouts, 5xx and connection errors never trigger this. If the request without images also fails, that error is shown as usual and images stay on.

## Subagents

The `subagent` tool spawns a fresh, isolated agent session from within the agent loop. The subagent shares the parent's guard and tool registry (but cannot itself spawn subagents), runs synchronously, and returns its final text as a tool result to the parent. In the main view each subagent call is one line: a mark (`○` waiting or parked, `◐` running, `✓` done, `✗` failed, `■` stopped or cancelled, `–` skipped), the task, and stats (state, tool count, elapsed time, current context size and %, tokens per second of the latest finished reply, and the reason when it failed or stopped). A running subagent also shows its latest two tool calls under the line. When a subagent was resumed, each of its lines shows its current figures. After `/resume` there are no tokens per second, and the elapsed time includes the time between runs. Press `Enter` on the line to open the subagent's view; press `Left` with an empty editor to go back. `Ctrl+Right` / `Ctrl+Left` (`Ctrl+Shift+Right` / `Ctrl+Shift+Left` on macOS) cycle through the sessions. Each view keeps its own cursor and scroll position.

A subagent view starts with `Subagent session <id>` and the task, and ends with a "returned" entry that holds the result.

The strip at the top is hidden until a subagent call is waiting or a subagent session exists. It has a tab for `main` and for each running or waiting subagent. A second line shows what each one does: its latest tool call, `needs approval`, `has a question` or `waiting`. A `!` marks a session that waits for you. Finished subagents fold into one tab, such as `3 done` or `2 done, 1 failed`, or `2 of 3: <task>` while one of them is open. The second line goes away when no subagent is active, and in a window under 60 columns or 20 rows. Tabs that do not fit fold into `+N more`.

While a subagent runs, a message typed in its view steers that subagent: it reads the message after its current tool call or turn. The remaining tool calls of that subagent's reply are not run. A message typed in the main view goes to the main session: the running subagent finishes, the remaining tool calls of that model reply are not run, and the model reads your message and decides whether to call them again. Once a subagent finishes, its view is read-only. Cancel always stops the main run. Resuming a session also loads its subagent sessions as read-only views.

If the user chooses **Deny and stop the subagent** inside a subagent, the parent gets a normal tool result with the denied call and the subagent's last reply, and the parent continues. If the subagent ends with an error, the parent gets an error tool result with the error and the subagent's last reply. The reply in the result is cut at 50,000 bytes, with a note that the subagent can be resumed for the rest. When the last reply has no text, the result says `(no text reply)` for a finished subagent and `(none)` for a stopped or failed one. The denied call and the error text are cut at 2,000 bytes. Every subagent result ends with the subagent ID and a hint on how to resume it. The `subagent` tool takes an optional `resume_id`: with it, `task` is a new message for that earlier subagent of the current session, and the subagent continues from its saved history. The ID is in the tool result and in the subagent's view, not on the main view line.

## Skills

A skill is a folder with a `SKILL.md` file that holds instructions for one kind of task, in the [Agent Skills](https://agentskills.io/specification) format that other coding agents also read. The model sees a short list of skills and loads the full text of a skill only when a task needs it.

**Where gohome looks** (one level deep, read once at startup):

| Source | Folder |
|---|---|
| Project | `./.agents/skills/<name>/SKILL.md` (the folder `gohome` starts in; parent folders are not searched) |
| User | `~/.agents/skills/<name>/SKILL.md` |

Symlinked skill folders are followed. Hidden folders are skipped. When a project skill and a user skill have the same name, the project skill is used. gohome does not read `.claude/skills` or other agents' own folders; symlink a skill into `.agents/skills` to share it.

**`SKILL.md` format:**

```markdown
---
name: release-notes
description: Writes release notes from the git log. Use when preparing a release or updating CHANGELOG.md.
---

Instructions for the model...
```

- The file must start with a `---` line, and the frontmatter must end with another `---` line.
- `name` is optional and defaults to the folder name. It must be 1 to 64 lowercase letters, digits and single hyphens, with no hyphen at the start or end. A name that differs from the folder name loads, with a warning.
- `description` is required. It says what the skill does and when to use it. It is cut at 1,024 characters.
- `license`, `compatibility`, `metadata`, `allowed-tools` and any other keys are accepted and ignored. Skills cannot pre-approve tools.
- A skill with no description, a bad name or frontmatter that does not parse is skipped. So is one whose folder or `SKILL.md` is a broken symlink. Startup shows a notice for each skipped skill (on stderr in headless mode).

**How skills are used:**

- The system prompt holds a `skills` section with the name and description of each skill, between the `environment` and `append` sections. The list is capped at 8,000 characters; skills past the cap are left out of the list (with a startup notice) but can still be loaded.
- The model loads a skill with the `skill` tool. It returns the body of `SKILL.md`, the skill's folder and up to 20 file paths in the folder. Paths in a skill are relative to its folder; the model reads them with `read` and runs scripts with `shell`, which go through the usual approval rules. A `SKILL.md` over 100 KiB, or one that is not a regular file, is skipped at startup and refused by the tool. When the same text is already in the conversation, the tool only says so. After a compaction removed it, or an edit of the file, it returns the full text again. A skill that is too large for the space left for tool results ([Auto-compaction](CONFIGURATION.md#auto-compaction)) is cut, and the result tells the model to read the rest of `SKILL.md` first.
- You can load a skill yourself by starting a message with `/<skill-name>`, for example `/release-notes v1.2.0`. The skill text is added before your message. This also works in a steer, in a subagent's view and in headless `--prompt` runs. A built-in command with the same name wins.
- Subagents get the same list and the `skill` tool.
- An edited `SKILL.md` body applies the next time the skill is loaded. A new skill or a changed name or description needs a restart.
- `/skills` lists the skills found, where each came from, whether it is listed, left out by the size cap or disabled, and every scan warning.

**Approval:** the `skill` tool runs in every mode without a prompt, because it can only return the text of a skill found at startup. `write` and `edit` calls to a file under `./.agents/skills` or `~/.agents/skills`, or in the folder a skill symlink points to, always prompt, like files under `.gohome`, because a skill the model writes would steer later sessions. File paths in warnings and in `/skills` are quoted when they hold characters that cannot be shown, such as terminal escape codes.

**Compaction:** compaction summarizes the older messages, and a skill loaded there becomes part of the summary. By default the model loads the skill again when it needs it. With `skills.reattachOnCompact` set to `true`, the skills loaded in the summarized messages are added to the summary message instead: up to 5,000 tokens per skill and 25,000 in total, most recently loaded first.

**Skills settings (`skills`):**

| Field | Default | Description |
|---|---|---|
| `enabled` | `true` | `false` turns off scanning, the skills list, the `skill` tool and `/<skill-name>` |
| `reattachOnCompact` | `false` | Add the skills loaded in the summarized messages to the compaction summary |
| `disabled` | `[]` | Names of skills to treat as not found. `/skills` shows them as disabled |

A project `skills` block overrides only the fields it sets; a project `disabled` list replaces the global one. Changes need a restart.
