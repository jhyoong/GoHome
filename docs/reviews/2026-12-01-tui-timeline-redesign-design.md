# Design: TUI design gallery and main timeline redesign

## Why

The main timeline looks cramped, and the highlights make it hard to read. Entries are stacked with little space between them. Tool output is dim text on a dark gray background, which has low contrast. The ASCII golden snapshots cannot show any of this because they strip colors.

The redesign is part of a larger visual overhaul. It goes one screen at a time, starting with the main timeline. Other screens (approval prompt, `/resume`, editor, overlays, status bar) are out of scope here.

## Goals

1. A design gallery that renders real TUI states, in full color, to one HTML file that is committed to the repo.
2. A restyled main timeline in the "markers and indent" direction (direction B below).
3. All timeline colors defined in one theme in `internal/tui/style`, not hardcoded in `chat.go`.

## Non-goals

- Restyling any screen other than the main timeline.
- New key bindings. Today's keys stay the same.
- Light-terminal themes or user-configurable themes. (My call: the current colors assume a dark terminal, and this redesign keeps that assumption.)
- Recording animations (`vhs`) or adding external tools (`freeze`).

## Anti-goals

- The gallery must render through the real `Model.View()` code. It must not use a separate hand-made HTML copy of the design that can drift from the code.
- Do not copy the exact look of another tool. Claude Code and pi were references for general readability, not templates.

## Part 1: design gallery

### What it does
- A Go test in `internal/tui`, run only when a flag is set:
  `go test ./gohome/internal/tui -run TestGallery -gallery`
  Without the flag it is skipped, so normal `go test` and CI do not change.
- It builds each state the same way the snapshot tests do: synchronous `Model.Update` calls, no goroutines.
- It sets the lipgloss color profile to TrueColor for its own run. `TestMain` forces ASCII for every test in the package, so the gallery test sets the profile at its start and restores ASCII when it ends, so other tests are not affected.
- It renders each state at 80 and 120 columns.
- A small ANSI-to-HTML converter in Go turns the rendered output into HTML. It handles SGR codes for 16-color, 256-color and truecolor foreground and background, plus bold, dim, italic, underline, reverse and reset. Unknown codes are dropped. It escapes HTML and keeps box-drawing and other Unicode characters. It lives in test code only and is not built into the binary.
- The output is one self-contained file with inline CSS and no JavaScript: `docs/design/gallery.html` (my call on the path). It has a dark terminal-like background, a monospace font, and one section per state with its name and width.
- The file is committed, so PRs that change the look show a diff in it.

### States to include
Each state is built from fixed content so the output is deterministic:
1. User prompt (single-line and multi-line) followed by an assistant reply with markdown (list, inline code, bold).
2. Thinking entry, collapsed and expanded.
3. Shell tool, success, collapsed with more lines than the preview limit.
4. The same tool, expanded.
5. Tool that failed.
6. Tool still running (pending).
7. Edit tool with a diff (success, pending, denied).
8. Subagent entry with shadow tool calls underneath it.
9. Notice.
10. Turn stats line.
11. A selected entry (cursor on a tool call), collapsed and expanded.
12. A long session that fills the viewport, to judge overall density.

- Set `DiffPreview` on edit entries directly from fixed strings (for example through `generateEditDiff`), not through `buildDiffPreview`, which reads files from disk.

### Order of work
Build the gallery first against the current design and commit it. This gives a "before" to compare with. Then do Part 2 and regenerate.

## Part 2: main timeline in direction B

The approved mockups are in `.superpowers/brainstorm/28342-1796139174/content/` (`timeline-b-expanded.html` and `selection-options.html`, option 2). Glyphs and exact colors below can be adjusted by the builder if they render badly. The layout rules cannot.

### Layout rules
- **Left margin.** Every entry reserves 2 columns on the left. The margin is empty, except on a selected entry (see Selection).
- **Spacing.** Put one blank line between entries, including between two assistant entries (today `needsSeparator` skips that case). Exception: thinking and turn stats lines sit directly under the entry they belong to. (My call, to keep these one-line entries from adding too much height.)
- **User prompt.** It is the only entry with a background: a subtle gray band across the full width, starting with a bold blue `>`. The text is bright. Remove the thick blue left border used today.
- **Assistant text.** It starts with a white `●`. Markdown renders as today, indented 2 columns under the marker.
- **Tool header.** One line: a status-colored `●`, the tool name in bold, then the main argument dimmed (the value from `extractToolArg`). The duration is added in dim text at the end once the tool is finished, e.g. `· 1.2s`. This replaces the separate "Took 1.2s" line.
  - Status colors: green for success, red for error, amber for pending.
  - Tool names: use the names the tools already have. Capitalizing them, as in the mockup (`Shell`, `Edit`), is optional.
- **Tool output.** It goes under the header, indented, with a faint gutter: `│` on each line and `└` on the last line. Output text is normal brightness, not dim, and has no background. Only hints are dim, e.g. `+12 lines (enter to expand)` or `enter to collapse`.
  - Collapsed: show the same preview lines as today (`maxPreviewLines`).
  - Expanded: show the arguments and the full result, as today. Keep the `args:` and `result:` labels, in dim text.
- **Failed tool.** The red marker, plus the error text in red inside the gutter.
- **Running tool.** The amber marker, plus a dim or amber `running` line inside the gutter.
- **Edit diffs.** These stay always visible, as today (my call: the mockup showed one collapsed, but that is not a change you asked for). The diff sits inside the gutter, with no rounded box. Removed lines have a red-tinted background and added lines a green-tinted background. The line numbers that `generateEditDiff` already produces are shown dim. The header shows the `+N -M` counts.
- **Thinking.** A dim `✻` marker, then the text in dim italic. Collapsed and expanded behaviour is as today.
- **Notices.** An amber `!` marker, with the text in amber. Notices have no severity field today, so all notices use amber. Drop the `[notice]` prefix.
- **Turn stats.** One dim line, with no marker.
- **Subagent.** The `subagent` tool entry uses a magenta `●`. Its shadow tool calls (`Shadow: true`) are listed under it, indented one more level and dimmed, with the same header and gutter rules. When the subagent is done, the last gutter line shows a dim hint: `ctrl+→ to view`. That is the existing binding to focus the next session.

### Selection
- The behaviour is unchanged. Up/Down moves the cursor, Enter expands or collapses a tool or thinking entry, and Ctrl+Y copies the entry.
- Look (option 2): every line of the selected entry gets a faint full-width background, and the header line gets a blue `›` in the left margin.
- A selected user prompt keeps its gray band and only shows the `›` marker. (My call: swapping the band would mean stripping colors from cached lines.)
- The selection background must be clearly different from the user prompt band and from the diff tints. For example, use a cooler blue-gray for the selection and a neutral gray for the user prompt. The exact values are the builder's call, checked in the gallery.

### Theme
- Move every timeline color and style into `internal/tui/style`:
  - user band
  - selection band
  - each marker color
  - gutter
  - dim and hint text
  - diff add and remove tints
  - notice
  - code
- Use 256-color values, so the look is the same on terminals without truecolor.
- `chat.go` reads styles from the theme. It should no longer contain raw color numbers or raw `\x1b[` codes for timeline styling.

### Things that must keep working
- Every function that computes entry heights or wrapping must agree with the new layout:
  - `entryLineCount`
  - `countLines`
  - `EnsureCursorVisible`
  - scrolling
  - the width guards
  Otherwise scrolling and cursor visibility break.
- Text sanitising (`sanitizeText`, control characters removed from tool args) stays in place.
- Narrow widths must not overflow. The width guard tests must still pass.

## Testing
- Update the golden snapshots with `-update` after the redesign, and review the diffs by hand.
- Regenerate `docs/design/gallery.html` and commit it with the redesign.
- Add unit tests for the ANSI-to-HTML converter: each supported code, HTML escaping, and wide characters.
- Run a live check in a real terminal (gohome-full-test skill) before merging, because the gallery cannot show behaviour like scrolling and streaming.

## Housekeeping
- Add `.superpowers/` to `.gitignore`.

## Left to the builder
- Exact 256-color values and glyphs, within the rules above.
- How the gallery test sets up each state (helper functions, fixtures).
- How the HTML page is styled, as long as it is one file with no JavaScript.
