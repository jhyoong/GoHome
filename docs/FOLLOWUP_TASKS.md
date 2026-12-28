# Follow-up Tasks

Open items, grouped by area, most important first within each area. Name code by function, type or constant, not by line number, because line numbers go stale. Each item keeps its number; new items take the next free number (next: 177).

Only open items are listed. Finished items are removed; the git log and `CHANGELOG.md` have their history. Item numbers from before 2026-12-11 refer to an older list.

None of these is urgent. Items 172 to 175 come from the simplify review of 2026-12-27.

## TUI

- **172. Backspace in a one-line field removes only a part of an emoji.** `lineInput` removes one code point, the prompt editor the whole character.
- **173. No test compares the slash commands with `/help`.** The lists agree today. A test for each entry of `slashCommands` in `helpLines` keeps it so.
- **174. The save list of `/config` is slow to draw with about 30 changed models** (about 25 ms for a frame).
- **175. `VisualWidth` is one column short for an emoji directly before a Devanagari letter.** This comes from `uniseg`. Very rare.

## Tests

- **176. `TestE2EShellTool` allows only 256 output tokens.** A model that thinks longer can end with no reply, and the test fails. Seen once in 7 runs on 2026-12-28.

Closed as a decision, and not written down elsewhere: read state is not restored on resume, so the model reads a file again before it edits it. This is safe and costs one read.

## Ideas

Not planned.

- Search across sessions. (The `/resume` filter matches only titles and times, in the current folder.)
- Export a session as Markdown.
- A whitelist for each subagent.
- An approval audit log (what was allowed or denied, and by which rule). Each decision is already written as an `approval` event in the session file, but without the matching rule and not across sessions.
- Show images in the terminal (sixel or kitty protocol). Relates to GOAL.md item 9. Image input is done (ADR-022); this is only about showing them.
- Fuzz tests and benchmarks for the SSE parsers.
- Click to focus with the mouse.
- Show a pasted image path in the editor as `[image N]`. The cursor, backspace and line wrapping would treat the tag as one unit, and the path is still what gets sent (ADR-023).
- Background runs on Windows (ADR-031). It needs a Windows machine: try `FreeConsole` for a planned detach, test whether the Windows OpenSSH server kills the process tree when the connection drops, and handle the console close event as a clean stop. The code is `backgroundSupported` in `cmd/gohome/background.go`.
