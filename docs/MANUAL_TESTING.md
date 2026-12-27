# Manual testing: PRs 86, 87, 88, 93, 96 to 98, 100, 101 and 103 to 111

Manual checks for `main` at `aeba34f` (v1.0.0-dev6) or later, which includes:

- **#86** `refactor: move the TUI to Bubble Tea v2; paste, Shift+Enter, handler split` (old items 57, 126, 128)
- **#87** `fix: editor moves, deletes, wraps and draws the cursor by grapheme` (old item 55)
- **#88** `perf: incremental streaming render and merged deltas` (old items 56, 98)
- **#93** `feat: clipboard image paste` (section 7)
- **#96** `fix: work through the follow-up list` (W7 to W9)
- **#97** `refactor: simplify pass 2 and compressed chroma lexers` (K8, B-P2)
- **#98** `fix: follow-up items 58-62 and 68` (W7: the write in place)
- **#100** `feat: load Agent Skills from .agents/skills (ADR-026)` (section 8)
- **#101** `fix: follow-up items 66 and 69 to 72 (agent and subagents)` (K6: the cancel marker, ADR-027)
- **#103** `feat: in-TUI settings editor and live settings reload (ADR-028)`
- **#104** `feat: Esc pulls back unsent messages, and a clean cancel (ADR-029)`
- **#106** `feat: background runs, parked approvals and a viewer (ADR-031)` (section 10)
- **#107** `feat: question tool (ADR-030)` (section 9)
- **#108** `feat: headless control mode (ADR-032)` (section 11)
- **#109** `fix: clear easy follow-ups (ADR-033, ADR-034)`
- **#110** `feat(tui): one panel for all prompts, and two-line subagent tabs (ADR-035)` (section 12)
- **#111** `feat: Docker images for releases and local tests`

Section 7 covers clipboard paste (ADR-023, #93). Section 8 covers skills (ADR-026, #100). Section 9 covers questions (ADR-030, #107). Section 10 covers background runs (ADR-031, #106). Section 11 covers control mode (ADR-032, #108). Section 12 covers prompts and tabs (ADR-035, #110).

The automated tests and the tmux live tests already passed on each branch. This file lists the checks that need a real terminal: Windows Terminal, iTerm2 and VS Code. It also includes a short check of the merged `main`, because #87 and #88 were tested only on their own branches.

"Old item" numbers are from the follow-up list before it was renumbered on 2026-12-11; those items are closed. Section 13 covers branch fix/followup-list.

## Setup

Build from `main`. Run against a local endpoint (not a public cloud API):

```sh
git checkout main && git pull
go build -ldflags "-X main.version=dev" -o bin/gohome ./gohome/cmd/gohome
./bin/gohome --version      # expect "gohome dev (aeba34f)" or later, without "-dirty"
./bin/gohome --model <local model>
```

On Windows, build `bin/gohome.exe` on the Windows machine with the same command. Do not use `-ldflags "-s -w"` (see AGENTS.md).

Run each test in a throwaway project folder.

## What changed

### #86: Bubble Tea v2

- The TUI uses `charm.land/bubbletea/v2`, `lipgloss/v2` and `bubbles/v2`. Keys are matched by name. The view now sets the alt screen and mouse mode.
- Paste arrives as one paste event:
  - In the approval prompt, paste goes to the focused field (shell pattern, steer text or sudo password). If no field is focused, the paste is dropped. It never reaches the editor and never submits.
  - The `/resume`, `/model` and `/config` filters accept paste.
  - Otherwise paste goes to the editor, and file search runs after it.
  - CRLF and bare CR line endings become newlines.
- Shift+Enter inserts a newline in terminals that report it. Alt+Enter still works everywhere.
- The timeline cursor (Up/Down) skips entries that draw nothing (old item 126).
- `handleNormalKey`, `handleAgentEvent` and `handleSlashCommand` were split into smaller functions. This should not change behaviour.

### #87: Editor graphemes

- Left, Right, Backspace and Delete move over or delete one whole grapheme cluster: ZWJ emoji, skin tones, flags and combining marks.
- Wrapping never splits a cluster across rows, and no row is wider than the editor.
- The cursor covers the whole cluster. Up and Down land on a cluster boundary.

### #88: Streaming render

- Streamed text is built with `strings.Builder`.
- Assistant markdown is rendered one top-level block at a time. A reply containing `]:` falls back to a full render.
- Deltas for a session that is not focused reuse the last frame.
- `Frontend` merges token and thinking deltas and sends them every 16 ms. Other events, including approval requests, send any waiting deltas first, so the order is kept.

## Known issues (expected results, do not report as new)

- A skin-tone emoji can disappear from the editor in tmux at a narrow width (about 14 columns). Likely cause: Bubble Tea measures width with wcwidth when the terminal does not report grapheme width (mode 2027), and the editor counts graphemes. The renderer then sees a row wider than the screen and drops the emoji. G5 checks whether iTerm2 has the problem. If it does, the fix is to lay out the editor rows with the width method of the renderer.
- After `/<skill-name>`, `local-openai` sometimes calls the `skill` tool again for the same skill. The tool then answers only that the skill is already loaded.

## Test strings

Use these for the paste and grapheme checks. Copy them to the clipboard with the commands below. Typing them by hand does not give the exact code points.

| Name | Code points | Runes | Width |
|---|---|---|---|
| family | U+1F468 U+200D U+1F469 U+200D U+1F467 | 5 | 2 |
| thumbs | U+1F44D U+1F3FD | 2 | 2 |
| flag | U+1F1F8 U+1F1EC | 2 | 2 |
| acute | `e` U+0301 | 2 | 1 |

macOS (iTerm2, VS Code):

```sh
# The four test strings, space separated
perl -CS -e 'print "ab\x{1F468}\x{200D}\x{1F469}\x{200D}\x{1F467}cd \x{1F44D}\x{1F3FD} \x{1F1F8}\x{1F1EC} e\x{301}f"' | pbcopy

# Three lines, LF line endings
printf 'line1\nline2\nline3' | pbcopy
```

Windows (PowerShell):

```powershell
# The four test strings, space separated
$f = [char]::ConvertFromUtf32(0x1F468) + [char]0x200D + [char]::ConvertFromUtf32(0x1F469) + [char]0x200D + [char]::ConvertFromUtf32(0x1F467)
$t = [char]::ConvertFromUtf32(0x1F44D) + [char]::ConvertFromUtf32(0x1F3FD)
$g = [char]::ConvertFromUtf32(0x1F1F8) + [char]::ConvertFromUtf32(0x1F1EC)
Set-Clipboard ("ab" + $f + "cd " + $t + " " + $g + " e" + [char]0x301 + "f")

# Three lines, CRLF line endings
Set-Clipboard "line1`r`nline2`r`nline3"

# Text with an ESC byte
Set-Clipboard ("echo a" + [char]27 + "b tail")
```

## 1. Windows Terminal

| # | Step | Expected | Result |
|---|---|---|---|
| W1 | Copy three lines from an editor (or use the CRLF command above) and paste into the gohome input. | One editor value with three lines. No submit. (Bubble Tea v1 submitted only the first line.) | |
| W2 | Type a word, press Shift+Enter, type another word. | A new line in the editor. No submit. | |
| W3 | Type with AltGr, for example AltGr+Q for `@` on a German layout. | The character appears in the editor. | |
| W4 | Paste the ESC text from the PowerShell command. | The editor shows the ESC as text: `echo a\x1bb tail`. No raw escape reaches the terminal and the screen is not corrupted. | |
| W5 | Type a few words, then press Ctrl+Backspace. | Help does not open. Checked by the user on 2026-12-11 in Windows PowerShell: Ctrl+Backspace and Backspace do not open help. No change needed. | Done 2026-12-11 |
| W6 | Paste the four test strings. Do G1 to G5 below. | Same as G1 to G5. | |
| W7 | Ask gohome to `edit` or `write` a file that another program holds open (for example open in an editor, or being scanned). | The change succeeds. The write retries the rename for up to about 500 ms, then writes the file in place. | |
| W8 | Set `$env:EDITOR` to a program path with spaces, for example `C:\Program Files\Notepad++\notepad++.exe`. Press Ctrl+G, then run `/config`. | The editor opens in both cases. | |
| W9 | In PowerShell run `gohome --cwd <dir>`, then `gohome --session <id>` and `gohome --session <file name without .jsonl>`. | gohome starts in `<dir>`. Both session forms resume the session. | |
| W10 | Scan the `gohome.exe` of a current release build with Windows Defender. | Defender does not flag it. If it does, note the name it gives, and update `docs/old/windows-defender.md`. One option to test then is an application manifest (`asInvoker`, Windows 10/11 `supportedOS`, the `ManifestPath` key in `versioninfo.json`, a fixed assembly version, then `go generate`). A bad manifest stops the exe from starting. | |

## 2. Selection hint and mouse (iTerm2, Windows Terminal, VS Code)

Run in each terminal and record the result per terminal.

| # | Step | Expected |
|---|---|---|
| M1 | After one reply, click in the timeline. | The selection hint shows. |
| M2 | Hold the modifier the hint names (Option on iTerm2, Shift on Windows Terminal and VS Code) and drag over text. | Text is selected and can be copied. |
| M3 | Scroll the wheel up and down over the timeline. | The timeline scrolls. |
| M4 | Run `/mouse` twice. | First notice: "Mouse tracking OFF (native text selection, no mouse scroll)". Second: "ON (wheel scrolls; hold Shift to select text)". With tracking off, a plain drag selects text. |

| Check | iTerm2 | Windows Terminal | VS Code |
|---|---|---|---|
| M1 Selection hint on click | | | |
| M2 Modifier plus drag selects | | | |
| M3 Wheel scrolls | | | |
| M4 `/mouse` off and on | | | |

## 3. Editor graphemes (iTerm2, plus Windows Terminal as W6)

Paste the four test strings into an empty editor.

| # | Step | Expected | iTerm2 | Windows Terminal |
|---|---|---|---|---|
| G1 | Look at the editor line. | All four clusters are visible. The editor border is straight. | | |
| G2 | Press Home or Ctrl+A, then Right one key at a time to the end. | Each press moves over one character or one whole cluster. The cursor never stops inside the family, thumbs or flag cluster, or between `e` and the accent. The cursor covers the whole cluster. | | |
| G3 | From the end, press Backspace one key at a time. | Each press deletes one whole cluster. No half emoji, lone skin tone or single regional indicator letter is left behind. | | |
| G4 | Paste again. Press Ctrl+A, then Delete one key at a time. | Same as G3, from the front. | | |
| G5 | Make the window narrow (about 20 columns) and type `abcd` before the strings so a cluster lands at the wrap point. | No cluster is split across two rows. No row goes past the border. Note whether the thumbs emoji disappears (see known issues). | | |
| G6 | Type enough text to fill three rows. Move with Up and Down across rows with emoji. | The cursor lands on a cluster boundary on each row. | | |
| G7 | Submit the strings as a prompt. | The user entry in the timeline shows the same text. | | |

## 4. Paste routing (any terminal, iTerm2 preferred)

| # | Step | Expected |
|---|---|---|
| P1 | Paste three lines into the editor. | One value with three lines. No submit. |
| P2 | Ask the model to run a shell command that is not whitelisted (for example `ls -la`). At the approval prompt, paste text without focusing a field. | Nothing changes. The editor stays empty. Nothing is submitted. |
| P3 | At the approval prompt, press `e` to edit the shell pattern, then paste. | The text goes into the pattern field only. |
| P4 | At the approval prompt, press `4` (Deny and tell it what to do instead), then paste. | The text goes into the steer field only. |
| P5 | Open `/resume`, paste part of a session name. Repeat with `/model` and `/config`. | The paste goes into the filter and the list is filtered. |
| P6 | Paste `@gohome` into the editor (if the project has a `gohome` folder). | File search opens with results. |
| P7 | Install `fd`. In a project with a `.gitignore`, type `@` and a folder with a part of a file name, such as `@internal/tui/ch`. Then type `@` and the name of a folder above the project. | The first query lists the files along that path, without hidden and ignored files. The second one lists only files of the project with that name in their path, or none. |

## 5. Keys and timeline (any terminal)

| # | Step | Expected |
|---|---|---|
| K1 | Alt+Enter in the editor. | Newline, no submit. |
| K2 | After a turn with tool calls, press Up and Down through the timeline. | The cursor never stops on an entry that shows nothing (old item 126). |
| K3 | On a tool entry press Enter. On a subagent entry press Enter, then Left with an empty editor. | Tool detail toggles. The subagent session opens, and Left returns to the parent. |
| K4 | Ctrl+H, Esc. Ctrl+P and Ctrl+N. Ctrl+G. | Help opens and closes. Prompt history moves. The external editor opens and its text returns to the editor. |
| K5 | Approval prompt: `1` (Allow once), `2` (Allow always, check the rule is saved), `3` (Deny and stop the run), `5` (Deny and let it try another way), Esc, `v` on a long command, Left and Right. | Each works as the help says. |
| K6 | During a turn, after a tool ran: Ctrl+C once, then Esc Esc on a later turn while the reply after a tool call streams. Then ask a short new question. Shift+Tab. Quit and run `./bin/gohome --resume`. | The turn is cancelled. The new question gets only its own answer, not an answer to the cancelled request (ADR-027). AUTO mode toggles in the status bar. After `--resume`, the cancelled reply shows the text streamed before the cancel, then `[Cancelled by the user]`. |
| K7 | `/model <other model>`, `/new`, `/resume`, `/tokens`, `/compact`, `/quit`. | Each works. After `/quit` no gohome process is left. |
| K8 | Ask for a reply taller than the window (for example 120 lines). With an empty editor and the view at the bottom, press Up once (B-P2). | The view moves up one line. It does not jump to the top of the reply. |
| K9 | (a) Send a prompt and press Esc Esc while the first reply streams, before any tool call. (b) In a new run, type two messages while the reply streams, then press Esc once. | (a) The prompt and the partial reply leave the chat, and the prompt is back in the editor. After `/quit` and `--resume`, neither shows. (b) Both messages are in the editor, `Pending:` and `Queued:` are gone, and the run goes on (ADR-029). |

## 6. Streaming (iTerm2 preferred, then Windows Terminal)

| # | Step | Expected |
|---|---|---|
| S1 | Ask for a long answer with no tools, for example "Write a guide of at least 20000 characters on Go error handling with code blocks, lists and tables." Watch it stream. | Text appears smoothly. No blank frames, no flicker, no frame that stops updating while text is still coming. Code blocks, lists and tables render correctly while streaming. |
| S2 | When it finishes, compare the end of the screen with the end of the reply. Then quit and run `./bin/gohome --resume`. | The screen after `--resume` shows the same text and layout as the live view. |
| S3 | Ask for a reply that uses reference-style links, for example "Use reference-style markdown links like `[Go][1]` with `[1]: https://go.dev` at the end." | The links render the same while streaming and after `--resume` (this reply uses the full render). |
| S4 | Ask the model to call the subagent tool for a long answer. Approve it. Watch the main view, then press Ctrl+Right (Mac: Ctrl+Shift+Right) to focus the subagent. Switch back with Ctrl+Left. | The main view stays steady while the subagent streams in the background. The subagent view streams with no lost text. Switching views shows the latest text at once. |
| S5 | Ask for a reply that streams some text and then runs a non-whitelisted shell command. | All streamed text before the tool call shows before the approval prompt. Nothing appears after the prompt that belongs before it. |
| S6 | Use a model with thinking. Ask a question that needs reasoning. | The thinking entry streams, then the reply. Both are complete. |
| S7 | During a long stream, press Ctrl+C twice to quit. | gohome exits at once. It does not hang or panic, and the terminal is restored. |

## 7. Clipboard paste (iTerm2 and Windows Terminal with PowerShell)

ADR-023. The key is Ctrl+V (macOS, Linux) or Alt+V (Windows, because Windows Terminal uses Ctrl+V itself). Records go in the two result columns.

| # | Step | Expected | iTerm2 | Windows Terminal |
|---|---|---|---|---|
| C1 | Take a screenshot, then press Cmd+V (iTerm2) or Ctrl+V (Windows Terminal). | Record whether the terminal sends an empty paste (the path appears) or nothing happens. | | |
| C2 | Take a screenshot, then press Ctrl+V (macOS) or Alt+V (Windows). | The editor shows `~/.gohome/clipboard/<hash>.png` at the cursor. | | |
| C3 | Copy one file in Finder or Explorer, then press the gohome key. | The file's path appears, not an icon. | | |
| C4 | Copy three files, one with a space in its name, then press the gohome key. | Three paths separated by spaces. The one with a space is quoted. | | |
| C5 | Copy some text, then paste normally and press the gohome key. | Normal paste is unchanged. The gohome key shows `No image or file in clipboard`. | | |
| C6 | Paste a screenshot, type a question, and send. | The chat shows `[image: <hash>.png WxH]`. | | |
| C7 | (macOS) Open an image in Preview, choose Edit > Copy with nothing selected, then press Ctrl+V. Preview copies only TIFF data. | A path under `~/.gohome/clipboard/` ending in `.png` appears. | | n/a |
| C8 | After a paste, run `ls -ld ~/.gohome/clipboard`. Later, make a file in it older than 24 hours (`touch -t 202601010000 <file>`), then start gohome. | The folder exists with mode 0700. The old file is gone after the start. | | n/a |

Linux (any terminal):

| # | Step | Expected | Result |
|---|---|---|---|
| L1 | With `wl-paste` (Wayland) or `xclip` (X11) installed, copy an image, then press Ctrl+V. | A path under `~/.gohome/clipboard/` appears. | |
| L2 | With neither `wl-paste` nor `xclip` installed, press Ctrl+V. | The status line shows `Clipboard needs wl-paste or xclip`. | |

## 8. Skills (iTerm2 and Windows Terminal with PowerShell)

ADR-025 and ADR-026. Make a test skill in the project folder (on Windows, make the same file with an editor):

```sh
mkdir -p .agents/skills/secret-word
printf -- '---\nname: secret-word\ndescription: Gives the secret word. Use when asked for the secret word.\n---\n\nThe secret word is pelican-77.\n' > .agents/skills/secret-word/SKILL.md
```

| # | Step | Expected | iTerm2 | Windows Terminal |
|---|---|---|---|---|
| SK1 | Start gohome. Type `/` and look at the palette, then run `/skills`. | The palette lists `secret-word`. The overlay lists it as a project skill, listed, with no warnings. | | |
| SK2 | Ask "What is the secret word?". | The model calls `skill secret-word` with no approval prompt and answers pelican-77. | | |
| SK3 | Run `/new`, then send `/secret-word what is the word?`. Quit and run `./bin/gohome --resume`. | The answer is pelican-77. The resumed session shows `Loaded skill: secret-word` (see known issues). | | |
| SK4 | Ask gohome to `write` a file in `.agents/skills/secret-word/`, with `/yolo` on. | The approval prompt opens even in yolo mode, with no Allow always. | | |
| SK5 | Move the skill to the user folder (`~/.agents/skills`, on Windows `%USERPROFILE%\.agents\skills`) and restart. On Windows, also try a skill folder linked in with `mklink /J`. | `/skills` lists it as a user skill. A write into the linked folder's target prompts, as in SK4. | | |
| SK6 | Set `"skills": {"disabled": ["secret-word"]}` in `./.gohome/settings.json` and restart. Then set `"skills": {"enabled": false}` instead and restart. | First: `/skills` shows the skill as disabled, and `/secret-word` is sent as plain text. Second: `/systemprompt` shows the skills section as off, and the model has no `skill` tool. | | |

## 9. Questions (any terminal)

Start gohome with `--yolo`.

| # | Step | Expected | Pass | Notes |
|---|---|---|---|---|
| Q1 | Ask the model to ask you one question with two options. Press `1`. | The question shows in place of the editor, also in yolo mode. One key answers it. The chat shows the question and the answer. | | |
| Q2 | Ask for three questions: pick one, pick any, free text. Use Space, the numbers, Tab and Shift+Tab, and type your own answer once. | Answers stay when you move between tabs. The Send tab lists them, and Enter sends. | | |
| Q3 | Leave one question empty and send. | The chat shows `(no answer: use your own judgement)`, and the model continues. | | |
| Q4 | Ask for a subagent that asks a question. Stay in the main view. Answer it. Repeat, and press Esc. | The title line names the subagent's task. Esc stops only the subagent, and the main agent replies. | | |
| Q5 | During Q2, make the window 40 columns wide and 14 lines high. | The marked option and the key line stay visible. PgUp and PgDn show the rest. | | |

## 10. Background runs (Linux and macOS)

ADR-031. Use a local model that can call `shell`, in a throwaway project folder.

`gohome/cmd/gohome/pty_test.go` already covers, with a fake model in a pseudo-terminal: a lost terminal and a SIGHUP while a run is active, with an open approval prompt, with queued messages and while idle; the detach menu with the park policy and the message after it; SIGINT and SIGTERM to a background run; the viewer (a parked run taken over, stop, quit, signals, no terminal, a killed run shown as lost) and the first-second input guard after a take-over. The checks below are what those tests cannot do: a real SSH disconnect, a real terminal window and logout, and a real model with each policy.

**A parked run has no process.** With the Park policy, gohome exits as soon as a call needs approval; only the session file waits. A run stays alive only while it works (a model request, or a call that needs no approval) or under a carry-on policy. So the task below has a long call that needs no approval, followed by one that does.

Setup, once, in the project folder:

```sh
mkdir -p .gohome && printf '{"shell": ["^sleep"]}\n' > .gohome/whitelist.json
```

Task (send it as one message): `Run the command sleep 60 on its own. When it is done, run the command touch parked-marker on its own. Do not combine the two commands.` `sleep` runs with no prompt. `touch` needs one approval. If the model joins them with `;` or `&&`, the whole command needs approval: ask again.

Window: the run is alive for about 60 seconds from the model's first reply (the `sleep`). Each step that needs a live run must start inside that window. "Second terminal" means a second terminal on the same host and user, in the same folder. `./bin/gohome --resume` there opens the newest session of the folder. When the process has already exited, `--resume` is a normal resume with no viewer.

| # | Step | Expected |
|---|---|---|
| BG1a | (Linux and macOS) SSH to the host, start gohome, send the task. While `sleep 60` runs, cut the connection (`kill -9` the ssh client, or pull the network cable). In a new SSH session, inside the 60 seconds, run `ps aux \| grep gohome`, then `./bin/gohome --resume`. | Policy: Park (a lost terminal parks, unless yolo is on). The gohome process of this run has no terminal in the `ps` list (`?`), and the viewer shows `running`. When `sleep` ends the model asks for `touch`: the viewer may show `parked` for a moment, then the process exits and the viewer takes over with the approval prompt for `touch`. One approval is needed (`touch`). Allow it: `parked-marker` exists and the model finishes. |
| BG1b | Start a new run as in BG1a. Before you cut the connection, run `pgrep -n gohome` in a second terminal on the host and note the pid: it is the newest gohome, the one you just started. Cut the connection. This time do not open gohome until the process has exited: wait about 90 seconds and run `ps -p <pid>`, then `./bin/gohome --resume`. | `ps` shows no process with this pid (other gohome sessions may still be open). The session is parked: `--resume` is a normal resume with no viewer, and the approval prompt for `touch` shows at once. `1` or Enter pressed in the first second does nothing. `sleep` ran and `touch` did not. Allow it: `parked-marker` exists and the model finishes. |
| BG2a | Start gohome, send the task, close the terminal window during `sleep 60` (not `/quit`). Inside the 60 seconds, open a new terminal and run `./bin/gohome --resume`. | The same as BG1a. |
| BG2b | Start a new run as in BG2a, note the pid as in BG1b and close the window. Wait about 90 seconds, then open a new terminal and run `./bin/gohome --resume`. | The same as BG1b. |
| BG3 | Start gohome with `--yolo`, send the task, cut the connection during `sleep 60`. Check `ls` after a minute or two, then `./bin/gohome --resume`. | Policy: yolo (a lost terminal under yolo carries on). `touch` runs with no approval. The process exits when the model has answered, and `parked-marker` exists. `--resume` is a normal resume of a finished session. |
| BG4 | Start gohome, send the task, press Ctrl+Z during `sleep 60`. Pick `[1] Park`. Read the message, close the terminal. In a second terminal run `ps aux \| grep gohome`. | The last line of the menu says `gohome keeps running here. The shell prompt does not come back.` The message after the pick shows the pid, `policy: park`, `Ctrl+C here stops the run.` and `gohome --session <id>`. The process is alive during `sleep`. After the model asks for `touch`, the process exits and the session is parked: `--resume` shows the approval prompt. |
| BG5 | Repeat BG4 with `[2] Carry on, deny`, then with `[3] Carry on, auto` (start with `/auto` on, or let the menu turn it on), then with `[4] Carry on, yolo`. Then press Ctrl+Z with `/auto` on, and with `/yolo` on. | Deny: `touch` is refused, the model tries another way or gives up, and the process exits when the run ends. Auto: the classifier decides. A harmless `touch` should run; a call it rejects is refused. Yolo: `touch` runs. After each run the process is gone and `--resume` shows a finished session (no approval prompt). With `/auto` or `/yolo` on, row 2 is greyed out and cannot be picked. With yolo on, picking Park shows `policy: yolo` in the message. |
| BG6 | Start gohome, send the task, type `/background`, pick Park (same menu as Ctrl+Z). In a second terminal, during `sleep 60`, run `./bin/gohome --resume`. | The viewer shows `running`, then, when the model asks for `touch`, `parked` with the call (this may show only for a moment), then takes over by itself and shows the approval prompt. Keys pressed in the first second do not answer it. |
| BG7 | As BG6 (Park), in the viewer press `s`, then `2`. Press `s` again, then `1`, all during `sleep 60`. | `2` keeps watching. `1` shows `stopping`. The process cancels the run and exits, and the viewer takes over and shows the editor. The session ends with `[Cancelled by the user]`. |
| BG8 | As BG6, in the viewer press `q`, then `1`. Then run `./bin/gohome --session <id>` again and press Ctrl+C twice. | Both exits print `The run goes on in the background. Watch it again with: gohome --session <id>` (while the process is alive). The run goes on and parks at `touch`. If you quit after the process has gone, the line says `The run has parked or ended.` |
| BG9 | Take over after a finish: start with `/yolo` on, send the task, press Ctrl+Z and pick `[4] Carry on, yolo`. Open the viewer in a second terminal. Then repeat, and open `./bin/gohome --resume` only after the process has ended. | First: the viewer shows `running`, then `finished` and takes over by itself with the editor ready. Second: a normal resume with no viewer. A new message works in both. |
| BG10 | Ask: `Use the subagent tool for this task: run the command sleep 60 on its own, then run touch child-marker on its own.` Approve the `subagent` call (approval 1 of 2). During the subagent's `sleep`, press Ctrl+Z and pick Park. Open `./bin/gohome --session <id>` in a second terminal in the window, or after it. | The subagent's `touch` parks, both session files record it, and the process exits. The take-over (or the resume) shows the approval prompt for `touch child-marker` (approval 2 of 2). After you allow it, the subagent finishes, the parent carries on from its `subagent` call and the model answers. The model is not asked again before the prompt. |
| BG11 | As BG6 (Park). Open the viewer in a second terminal and press `s` (leave the question open). From a third terminal run `kill -9 <pid>` (pid from the detach message). Press Esc in the viewer. | The viewer shows `lost` ("The background process ended without a clean stop"), then takes over. Unfinished calls show as skipped, and the session works. Without the open question the viewer takes over at once. |
| BG12 | As BG6. During `sleep 60`, start a second gohome in a normal terminal in the same folder (a new session) and run `/resume`. Try to resume the session marked `(open)`, then delete it with Ctrl+D. Then run `./bin/gohome --prompt hi --session <id>`. | The list marks the session `(open)`. Resume and delete are refused with a message. The one for resume ends with `watch it with: gohome --session <id>`. The headless command exits with code 1 and says the session is open in another gohome process (pid, running in the background). |
| BG13 | After a park (BG4 after the process has exited), run `./bin/gohome --prompt hi --session <id>`. | Exit code 1. The message says the session has a tool call waiting for you and to open it in the TUI. |
| BG14 | (Linux) Log in over SSH with `KillUserProcesses=yes` in `/etc/systemd/logind.conf` (or a drop-in), and start gohome. Repeat with the setting off. | With the setting: one notice at startup says that logging out ends gohome, with the `loginctl enable-linger` and `systemd-run --user --scope gohome` advice. Without it, no notice. |
| BG15 | (Linux, `KillUserProcesses=yes`) First without a workaround: start gohome, send the task, press Ctrl+Z, pick Park, log out completely, wait a minute, log in, run `./bin/gohome --resume`. Then run `loginctl enable-linger`, start gohome with `systemd-run --user --scope gohome`, do the same. | Without: the process is gone after logout (logind sends SIGTERM, which gohome treats as a cancel, or kills it). `touch` was never reached, so there is no approval prompt for it. The state of the session file can differ (for example a cancel marker); do not expect one exact state. With: the run goes on after logout, reaches `touch` and parks, and `--resume` shows the approval prompt for `touch`. |
| BG16 | Do the following on three separate runs, each sent to the background with Park during `sleep 60`, in the old terminal: Ctrl+C; Ctrl+\\; Ctrl+Z. | Ctrl+C stops the run cleanly (`[Cancelled by the user]`) and the shell prompt returns. Ctrl+\\ kills the process, with no `session_end` line in the file; the next `--resume` repairs the session. Ctrl+Z does nothing: the process keeps running. |
| BG17 | (Windows) Press Ctrl+Z with no run active, then during a run, and pick any policy. | No run: the status shows `Nothing is running`. During a run: the menu opens, and after a policy is picked a notice says `/background: background runs are not supported on Windows yet`. The session stays in the TUI. |
| BG18 | Start gohome, send the task, press Ctrl+Z during `sleep 60` and leave the menu open until the model asks for `touch`. Press Esc, and at once `1`. Wait two seconds and deny the call. Repeat, and this time press `1` in the menu when the call waits. | The menu stays on the screen, and the line above the chat says `1 tool call(s) waiting for you`. After Esc the approval prompt shows, and the quick `1` does not answer it. The second time gohome goes to the background and parks at `touch`: `parked-marker` does not exist, and `--resume` shows the approval prompt. |
| BG19 | Send the task. During `sleep 60` type three messages: `one`, `two`, `three` (the first shows as Pending, the others as Queued). Press Ctrl+Z and pick `[4] Carry on, yolo`. After the process has exited, run `./bin/gohome --resume`. | `one` is in the chat by itself. `two` and `three` are one message with two lines. |
| BG20 | Open a parked session with `/resume` from another session: press Enter twice quickly in the list. Then press Ctrl+C at the prompt, and resume again. | The second Enter does not approve the call. Ctrl+C quits, and gohome prints `The call still waits for you.` with the command to open the session. The prompt shows again after the resume. |
| BG21 | Ask: `Run the command sleep 60 on its own. When it is done, use the question tool to ask me which database to use.` During `sleep 60` press Ctrl+Z and pick `[1] Park`. After the process has exited, run `./bin/gohome --resume` and answer. Repeat with `[4] Carry on, yolo`. | Park: the question shows again on resume, a key in the first second does not answer it, and the run goes on with your answer. Yolo: the model gets no answer and goes on by its own judgement. |

### A disk that is full or does not answer

The unit tests cover this with simulated write errors. These two checks use a real disk. They have not been run yet, so the commands may need a change. Use a throwaway home folder, so that your own sessions are not touched. Only the `sessions` folder is on the test disk.

```sh
export HOME=/tmp/gohome-disk
mkdir -p "$HOME/.gohome/sessions" "$HOME/project"
# Copy a settings.json with two model configs to $HOME/.gohome/, and set the variables that apiKeyEnv names.
# Linux:
truncate -s 16M /tmp/gohome-disk.img && mkfs.ext4 -q /tmp/gohome-disk.img
sudo mount -o loop /tmp/gohome-disk.img "$HOME/.gohome/sessions" && sudo chown "$USER" "$HOME/.gohome/sessions"
# macOS:
hdiutil create -size 16m -fs HFS+ -volname gohometest /tmp/gohome-disk.dmg
hdiutil attach /tmp/gohome-disk.dmg -mountpoint "$HOME/.gohome/sessions"
cd "$HOME/project"
```

| # | Step | Expected |
|---|---|---|
| BG22 | (Linux and macOS, #120) Ask for `sleep 60` and then `touch parked-marker`, as in the task above, and park it (BG4). Open the session with `--resume`. While the prompt is open, fill the disk from a second terminal: `cat /dev/zero > /tmp/gohome-disk/.gohome/sessions/fill`. Allow the call. Type a message. Quit, delete the `fill` file and open the session again. | The call does not run: no `parked-marker`. The chat shows `the approval could not be saved, so the call did not run` with the cause. The message goes back to the editor. After the restart the prompt for `touch` shows again. Allow it: `parked-marker` exists. |
| BG23 | (Linux, #121) Start a new session and wait for one answer. Freeze the disk from a second terminal: `sudo fsfreeze -f /tmp/gohome-disk/.gohome/sessions`. Switch between the two models with `/model <name>` more than 64 times (a `tmux send-keys` loop helps), and scroll the chat. Then send a message. Unfreeze: `sudo fsfreeze -u /tmp/gohome-disk/.gohome/sessions`. | The screen reacts all the time while the disk is frozen. The message is sent only after the unfreeze. After that the run goes on, and a restart with `--resume` shows the whole chat. |

Clean up: quit gohome, unfreeze the disk, then `sudo umount` (Linux) or `hdiutil detach` (macOS) the `sessions` folder. Delete the image file and `/tmp/gohome-disk`, and open a new terminal, because `HOME` was changed.

## 11. Control mode (Linux and macOS)

ADR-032. The protocol is in `docs/CONTROL.md`. `gohome/cmd/gohome/control_run_test.go` covers it with a fake model. These steps drive a session by hand with a real model. Use a local model that can call `shell`.

Setup, in the gohome repository:

```sh
go build -ldflags "-X main.version=dev" -o bin/gohome ./gohome/cmd/gohome
export GOHOME_BIN="$PWD/bin/gohome"
mkdir -p /tmp/gohome-control/.gohome
printf '{"shell": ["^sleep"]}\n' > /tmp/gohome-control/.gohome/whitelist.json
cd /tmp/gohome-control
```

Start gohome. Add `--model <name>` if the default model is not the local one:

```sh
"$GOHOME_BIN" --control --cwd /tmp/gohome-control
```

It prints a `ready` line with the `session_id`. Now type the input lines below, one per line, and press Enter after each. Output can appear while you type; the line is still sent whole. Where a line has `<id>`, copy the `id` of the last `approval_request` or `question_request`.

| # | Type | Expected |
|---|---|---|
| CT1 | `{"ref":"1","type":"user_message","content":"Run the command touch one.txt"}` | A `reply` with `ok`, events, then an `approval_request` for `shell` with a `suggested_pattern`. `one.txt` does not exist yet. |
| CT2 | `{"ref":"2","type":"approval_response","id":"<id>","decision":"allow"}` | `tool_started`, `tool_result`, the answer of the model, and `run_end` with `done`. `one.txt` exists. |
| CT3 | `{"ref":"3","type":"user_message","content":"Run the command touch two.txt"}`, then `{"ref":"4","type":"approval_response","id":"<id>","decision":"deny_steer","content":"Do not create it. Say OK."}` | No `two.txt`. The model reads the message and answers, then `run_end` with `done`. |
| CT4 | `{"ref":"5","type":"user_message","content":"Run the command sleep 20 on its own, then say done."}`, then during the sleep `{"ref":"6","type":"steer","content":"Also name the current folder."}` | No approval for `sleep`. After it, `steer_delivered`, and the answer names the folder. |
| CT5 | The same message as CT4 with `"ref":"7"`, then `{"ref":"8","type":"cancel"}` during the sleep | `run_end` with `cancelled`. gohome keeps running. |
| CT6 | `{"ref":"9","type":"user_message","content":"Use the question tool to ask me which database to use, with two options."}`, then `{"ref":"10","type":"question_response","id":"<id>","answers":[{"selected":[],"text":"sqlite"}]}` | A `question_request`, then the model goes on with `sqlite`. |
| CT7 | `{"ref":"11","type":"nonsense"}`, then `hello` | Two replies with `ok` false and code `invalid`. The session goes on. |
| CT8 | `{"ref":"12","type":"user_message","content":"Run the command touch three.txt"}`, then at the `approval_request` press Ctrl+D | `run_end` with `parked`, and gohome exits. `echo $?` prints `0`. No `three.txt`. |

Session commands, with the `session_id` of the `ready` line:

```sh
"$GOHOME_BIN" --list-sessions
"$GOHOME_BIN" --cwd /tmp/gohome-control --show-session <session_id>
```

| # | Step | Expected |
|---|---|---|
| CT9 | Run the two commands above. | The list line of this session has `"parked":true,"live":false`. The show output has `"state":"parked"` and the messages. |
| CT10 | `"$GOHOME_BIN" --control --cwd /tmp/gohome-control --session <session_id>`, then answer the request with `allow`, then type `{"type":"exit"}` | `ready` has `"parked":true`, and the request for `touch three.txt` follows with no input. After the answer, `three.txt` exists. |
| CT11 | Start a new run with `"$GOHOME_BIN" --control --cwd /tmp/gohome-control`, send `{"type":"user_message","content":"Run the command sleep 60 on its own. When it is done, run the command touch four.txt on its own."}`, and press Ctrl+D during the sleep. In a second terminal, export `GOHOME_BIN` with the same path, `cd /tmp/gohome-control` and run `"$GOHOME_BIN" --session <session_id>`. | The first process goes on. The viewer shows `running`. At `touch` the process parks and exits, and the viewer takes over with the approval prompt. |
| CT12 | Repeat CT11 up to the Ctrl+D. In the second terminal run `"$GOHOME_BIN" --cwd /tmp/gohome-control --stop-session <session_id>` during the sleep. | The first process cancels the run and exits within a moment. `echo $?` there prints `130`. No `four.txt`. |
| CT13 | `"$GOHOME_BIN" --cwd /tmp/gohome-control --delete-session <session_id>`, then `"$GOHOME_BIN" --list-sessions` | The session is gone from the list. |

### sudo with a password (macOS)

Tested on Linux only (`docs/reviews/2026-12-24-feat-headless-control-live-test.md`). It needs your own password.

| # | Type | Expected |
|---|---|---|
| CT14 | In a `--control` run send `{"type":"user_message","content":"Run the command sudo id -un"}`. Answer the request with `"decision":"allow"` and a wrong `sudo_password`. Ask again, and answer with the right one. Then search stdout, `~/.gohome/logs` and the session file for the password. | The first call fails with a sudo error, the second prints `root`. The password is in none of the three places. |

## 12. Prompts and tabs (iTerm2, Windows Terminal and tmux)

| # | Step | Expected | Pass | Notes |
|---|---|---|---|---|
| PT1 | Ask for a shell command, an edit, a new file, a web page and (Linux or macOS) a sudo command. Look at each prompt. | Allow and Deny are side by side and the columns line up. The selected option has the `theme.selection` colour. The edit shows a diff, the new file its content. The title line reaches the right edge. | | |
| PT2 | At an edit prompt with a long change press `v`, PgDn, PgUp, `v`. | The change scrolls, and the path, the options and the keys stay. | | |
| PT3 | Make the window 60 columns wide, then 80 columns and 12 rows, with a prompt open. | One list of options at 60 columns. In the low window the change goes and `v shows the diff` stays. The options are always in view. | | |
| PT3a | With a prompt open, make the window 5 rows high and press Enter. Then make it higher. | `The window is too low to show this prompt`. Enter does nothing. The prompt comes back. The background menu (Ctrl+Z) does the same. | | |
| PT4 | Ask for two subagents that each run a shell command that is not whitelisted. Stay in the main view, then open the first subagent. | The prompt names the task of the subagent. The tab of the one that waits has `!` and `needs approval`. | | |
| PT5 | Wait until all subagents have finished, and open one with Enter. | The tabs go to one line: `2 done`, then `1 of 2: <task>`. | | |

## 13. Checks from the follow-up list (branch fix/followup-list)

Everything here has automated tests, except where the row says so. What is left needs the system or the program in the first column.

| # | Where | Step | Expected | Pass |
|---|---|---|---|---|
| FL1 | Windows CI | Look at `TestShell_StopKillsChildProcesses` and `TestShell_BackgroundChildOutlivesACommandThatEnds`. They have never run. | Both pass. | |
| FL2 | Windows | Let the model run `ping -n 300 127.0.0.1` with a `timeout_ms` of 5000. | `timed out`, and no `ping.exe` is left in the Task Manager. | |
| FL3 | Windows | Press `Ctrl+Y` on an entry and paste it into another program. The copy code of Windows was never run. | The text arrives. | |
| FL4 | Windows | Open two gohome windows in one project and choose **Allow always** once in each. | Both rules are in `whitelist.json`. | |
| FL5 | Windows | Paste the same image twice. | The same path both times, no error. | |
| FL6 | Windows | `gohome --cwd C:\deleted\folder --show-session <id>` for a session of a folder that you deleted. | The session is printed. | |
| FL7 | Linux, X11 and Wayland | `Ctrl+Y` on an entry, paste elsewhere, quit gohome and paste again. | The text arrives both times. | |
| FL8 | Real terminal | Copy an image over 20 MB and press `Ctrl+V`. | `Clipboard read failed: file is ... MB, the limit is 20 MB`. Nothing is typed. | |
| FL9 | Real terminal | Let the model run a command with a `\r` progress bar. Resume the session. | One line with the last state, both times. | |
| FL10 | Real terminal | Scroll up in a long chat with code and tool output. | The first and last line are dim over the full width, and readable in your theme. | |
| FL11 | Real terminal, 80x24 | `/config`, PgDn to the end, PgUp back. | Every row is shown at some point. | |
| FL12 | Real terminal | Set `"wire": "opnai"` in the default model of the global file and start gohome. | The repair wizard opens, and its text names the file. | |
| FL13 | Real terminal | Park a run at a question from the model. Open the session, and `kill -9` gohome while the question shows. Open it again. | The question shows again. | |
| FL14 | Real terminal | Type a message in the view of a running subagent, then at once `Ctrl+Z` and `1`. | The message is printed below the detach text. | |
| FL15 | sudo with a password | `GOHOME_SUDO_PASSWORD=wrong gohome --prompt "Run sudo -k; sudo id. Then run sudo id again." --yolo` | The first call fails with `sudo pre-authentication failed`, the second is refused, exit code 3. | |
| FL16 | sudo with a password | The same with `--control`. | The next `approval_request` has `needs_sudo_password` `true`, and the right `sudo_password` works. | |
| FL17 | Live model, `contextWindow` 32000 | Ask for a file of 100 KB. | The result ends with `[Cut: ...]`, and the model goes on with `offset`. | |
| FL18 | Live model, `contextWindow` 32000 | Load a skill of over 20 KB. | The model reads the rest of `SKILL.md` before it starts. | |
| FL19 | SearXNG | `GOHOME_E2E_SEARXNG=<local url> go test -tags e2e ./gohome/test/e2e/ -run TestE2EWebSearchSearXNG` | Pass. | |

## Results

Record failures as new items in `docs/FOLLOWUP_TASKS.md`. When the tables in sections 2 and 3 are filled in, remove the pending lines for them from `docs/TODO`. For section 7, also write the C1 result in the Consequences of ADR-023.
