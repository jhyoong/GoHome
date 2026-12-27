# Area: tui-render

Scope: the rendering files of `gohome/internal/tui` named in the task, with their tests, plus `style` and `tuitest`, at `be8bada8`. Paths below are relative to `gohome/internal/tui`.

## 1. Summary

- Five production findings, all tried together in a scratch copy: **-272 production lines** (measured).
- Test merges and removals, also tried: **-495 test lines** (measured). Coverage of the package goes from 96.5% to 96.7%.
- TR1 also makes rendering cheaper: markdown streaming 1.8x faster, a large expanded tool result 2.5x, plain wrapping 9.6x. The TUI tests use about 15 s of CPU instead of about 20 s.
- Golden files are byte-identical, `docs/design` regenerates with no diff (done in the copy only), `golangci-lint` reports 0 issues, and `go vet` passes for darwin, linux and windows. No flowchart anchor names a function that is renamed or removed here.
- Two problems found and kept apart: links with bold or code inside leak out of a wrapped line (TR-B1), and a file search test fails when macOS is slow to start a new script (TR-B2). TR-B2 failed 3 times in my runs, all of them in the trial copy. The original copy did not fail, but the cause is outside the changed code (see TR-B2).

How "same behaviour" was checked: for TR1 to TR4 the old functions were copied next to the new ones and both ran on random input (400,000 strings, 60,000 timelines, 30,000 key sequences, 60,000 markdown documents). Results were equal, with the one exception named in TR1. TR5 was checked with the package tests only.

Scratch files: trial copy `<scratch>/tui-render`, full diff the patch of this area in `scratch/simplify-review/patches/`, comparison tests `<scratch>/tui-zz`.

## 2. Findings

### TR1. One way to step over an escape sequence or a character

- **Where:** `ansi.go` `TruncateText` :29, `markDeepIndent` :120, `wrapSingleLine` :148, `takeColumns` :421, `takeGrapheme` :449, and `chat.go` `expandTabs` :556.
- **Repeated:** six copies of "if this is an escape sequence, skip it, else take the next grapheme". Each one searches the whole rest of the string for a sequence and then checks that the match is at position 0. Four of them also measure the character a second time, although the library call has just returned its width. `wrapSingleLine` (145 lines, complexity 29) strips each word again to find out if it is a space, which the word splitter already knew.
- **Change:**
  - `leadingEscape(s)` uses the same pattern anchored to the start.
  - `nextPiece(s) (piece, rest, width, escape)` is the one step; all six use it.
  - `splitWords` comes out of `wrapSingleLine`, and one `write` closure replaces the repeated "write, add width, apply state".
  - Three short fast paths: plain ASCII in `nextCluster` and `VisualWidth`, and "no ESC byte" in `StripAnsi` and `applyAll`.
- **Lines:** -62 production (measured, fast paths included).
- **Speed** (best of several interleaved runs):

| Benchmark | Before | After | Allocations |
|---|---|---|---|
| `StreamingRender/incremental` | 11.1 ms | 6.1 ms | 93,026 to 52,196 |
| `StreamingRender/full` | 690 ms | 256 ms | 5.78 M to 2.52 M |
| `StreamingRenderBracketColon` | 17.0 ms | 4.7 ms | 233,277 to 53,442 |
| `CollapsedLongLine` | 130 us | 60 us | 155 to 111 |
| `WheelStep`, `SelectedTallEntry` | 139 us, 106 us | same within noise | same |
| 2,000-line expanded tool result (own benchmark) | 19.5 ms | 7.6 ms | 164,181 to 46,147 |
| `WrapText`, plain text (own benchmark) | 226 us | 24 us | 3,413 to 113 |
| Whole frame, 100 entries, 6 subagents (own benchmark) | 143 us | 95 us | 451 to 376 |

- **Earlier decisions:** the 2026-12-09 review listed one iterator for these loops as "optional, medium risk, benchmark first", and the 2026-12-15 review did not propose it again. The benchmark is now done. 2026-12-09 also decided that `TruncateText` is not rewritten on top of `takeWidth`; it is not, it only shares the step function.
- **Behaviour:** the same, except for a link whose address has a space, whose text starts the line with a space, and which has a colour reset before the first word. That comes from the bug in TR-B1.
- **Risk:** medium (all rendering goes through it). **Verify:** `ansi_*_test`, golden files, the benchmarks. **Tried.**

### TR2. The prompt editor repeats itself per key

- **Where:** `editor.go` `wrapLine` :48, `findVisualRow` :111, `InsertText` :214, `clampScroll` :314, `HandleInput` :341; caller `model_keys.go:212`.
- **Repeated:**
  - Backspace, Delete, Ctrl+K and Ctrl+U each cut a range out of the line by hand; Backspace and Delete each join two lines by hand.
  - Up and Down are mirror copies.
  - `wrapLine` builds the same row in three places; `findVisualRow` loops twice.
  - `clampScroll` runs in six places, although `Render` clamps the scroll position every time.
  - `HandleInput` always returns nil.
- **Change:** helpers `cut(from, to)`, `joinNextLine()`, `moveVertical(dir)` and `lineLen()`; one row append in `wrapLine`; one loop in `findVisualRow`; `slices.Insert` in `InsertText`; no clamp outside `Render`; no return value.
- **Lines:** -71 (measured).
- **Behaviour:** text, cursor, wanted column, scroll position and drawn rows were equal after every step of 30,000 random key sequences, with a render after each key as in the program.
- **Risk:** low to medium. **Verify:** `editor_*_test`, `input_test`, `history_test`. **Tried.**

### TR3. `ChatComponent.Render` works out the visible part twice

- **Where:** `chat.go` `Render` :195, `EnsureCursorVisible` :119, `renderToolEntry` :377, `renderToolHeader` :651; `chat_layout.go` `layout` :16.
- **Needless:**
  - `Render` knows `viewStart` and `viewEnd`, but tracks a second start with a -1 marker, guards against states that cannot occur, and trims again with `skip`.
  - `EnsureCursorVisible` uses a `needsAdjust` flag over an if chain.
  - Tool lines are measured, then `TruncateText` measures them again; the header is also cut twice.
  - `layout` keeps `hasOutput` next to `last`, which is empty in exactly the same cases.
- **Change:** note the top line of the first visible entry, then `all = all[viewStart-allStart : viewEnd-allStart]`. The selection range is `starts[i]-viewStart`. Dim the first line if `viewStart > 0`, the last if `viewEnd < total`.
- **Lines:** -59 (measured).
- **Risk:** low to medium. **Verify:** `TestChat_SelectedFramesMatchFullRender`, `TestChat_ScrollOneLineAtATime`, golden files. **Tried.**

### TR4. Markdown: repeated code blocks, list cases and table guards

- **Where:** `markdown.go` `RenderMarkdown` :31, `renderNode` :49, `renderList` :131, `renderTable` :181; `markdown_stream.go` :62.
- **Repeated or needless:**
  - Fenced and indented code blocks differ only in the language and the "finished" check.
  - `renderList` has its own case for a nested list that does what `renderNode` does, and copies lines through two temporary slices.
  - `renderTable` guards against rows of different length and a missing header. The goldmark table parser pads or cuts every row to the header's length and always makes one header row (checked in its source).
  - The three table borders are the same expression. Trimming blank end lines is written twice.
- **Change:** `renderCode(code, lang, finished, width, out)`, a `border(left, mid, right)` closure, `trimBlankEnd(lines)`, and `renderNode` straight into `itemLines`.
- **Lines:** -43 (measured).
- **Risk:** low. **Verify:** `markdown_*_test`, golden files. **Tried.**

### TR5. Small shared helpers

- **Where and change:**
  - `gutterRows(lines)` for the gutter loop in `renderToolEntry` (`chat.go:428`) and `renderSubagentLine` (`subagent_line.go:252`).
  - `usedPct(used, total)` for the same percent sum in `statusbar.go:61` and `:92` and in `tokens_overlay.go:34`.
  - `FileSearchPopup.move(delta)` for `MoveUp`, `MoveDown` and `clampOffset` (`filesearch.go:65-91`); `Hide` resets by assigning a new popup.
  - `ellipsize` in place of a hand-written cut in `subagent_line.go:208`.
  - One `switch` on the block kind in `historyToTimeline` (`history_convert.go:18`).
- **Lines:** -37 (measured). **Risk:** low. **Tried** (package tests only).

## 3. Tests

### TR-T1. Tests that another test already covers (-495 lines with TR-T2, tried)

| Removed | Kept test, and what it asserts |
|---|---|
| `TestChatScrolling` | `TestRender_ReusesCachedEntries`: at most 10 lines at height 10 |
| `TestChatRenderCacheReuse` | `TestRender_ReusesCachedEntries`: every entry is cached and the same lines are used again. `TestChat_SelectedFramesMatchFullRender`: repeated frames are equal |
| `TestChatRenderCacheInvalidatesOnWidthChange` | `TestLayoutRebuildsOnWidthChange`: the line total at the new width is right and differs |
| `TestChatRenderCacheInvalidatesOnTextChange` | `TestLayoutRecomputesFromChangedEntry`: a text change is drawn. `TestCacheKeyCoversEveryDrawnField`: text is in the key |
| `TestCountLinesCacheBehavior` | its one assertion moves into `TestScrollInfoFollowsViewport` |
| `TestMouseWheelUpScrollsTimeline` | `TestModelResizeKeepsTopEntry`: 50 entries, wheel up, auto-scroll is off |
| `TestChat_CountLinesMatchesRender` | `TestChat_CountLinesMatchesRenderWithTools`: same check, same entries plus tools |
| `TestWrapKeepIndentWraps` | `TestWrappedRowsKeepTheIndentOfTheirLine`: indent kept and rows fit |
| `TestRenderMarkdownTable` | `TestRenderMarkdownTableFitsUnchanged`: the exact table. `TestRenderMarkdownTableTooWide`: "foo", "bar", borders |
| `TestRenderMarkdownList` | `TestRenderMarkdownNestedListIndent`: exact list lines |
| `TestHighlightCodeCacheBounded` | `TestHighlightCodeCacheEvictsOne`, which gains the key count check |
| `TestEditorDynamicHeight` | `TestEditorUsesFreeRows` "higher window": the exact 6 rows at height 20 |
| `TestEditorWrappedScrolling` | `TestEditorRenderEmpty`: border on the first line. `TestEditorUsesFreeRows`: exact rows of scrolled text |
| `TestInsertTextJoinerKeepsCursorOutsideCluster` | `TestInsertJoinerKeepsCursorOutsideCluster`: same insert, checks the value too |
| `TestEditorRenderSanitizesText` | `TestEditorHoldsTheTextItShows`: value and shown text for colour, string sequence and bidi |
| `TestFileSearchPopup_SelectionWrap`, `_Render_WithResults` | `TestFileSearchPopup_SelectedRowStaysVisible`: wrap both ways, first row drawn |
| `TestFileSearchPopup_SelectedPath` | `TestFileSearchPopup_Render_SanitizesPath`: `SelectedPath` at row 1 |
| `TestReplaceAtQuery_RetainsAtPrefix`, `TestConfirmFileSearch_Tab` | `TestChosenPathIsInsertedWhole`: `read @<path> ` and popup closed. `TestRowOfAnOlderQueryIsNotTaken`: the same with Tab |
| `TestTokensOverlay_Render`, `_EscCloses` | `TestTokensOverlayShowsUsage`, which gains the input and output counts |
| `TestSpinnerRenderCancelHint` | `TestSpinnerRenderActive`, which gains the hint |
| `TestToolCallCollapsedLine` | `TestToolCallExpansionToggle`: tool name and argument in the view |

### TR-T2. Merges into tables (tried)

- `TestGenerateEditDiff` only checks that a diff is not empty. Its five cases move into the exact table of `TestGenerateEditDiffLineBreaks`. This is a stronger test.
- `TestWrapTextSGRState` moves into the `TestWrapText` table; both and `TestHardWrapText` compare with `slices.Equal` (the `dupl` hit in `ansi_test.go`).
- `TestMouseWheelScrollsDuringApproval` and `TestApprovalPgUpScrollsTimeline` become two rows of one test.
- `writeTree` replaces two copies of the file tree setup (the `dupl` hit in `filesearch_test.go`).
- `TestShowControls_Bidi` becomes a row of `TestShowControls`.

The `dupl` hit between `chat_test.go:549` and `mouse_idle_test.go:10` is not a duplicate: one tests tool arguments, the other mouse hints. Only the table shape is the same.

### Slow tests in these files

| Test | Before | With TR1 to TR5 | Why |
|---|---|---|---|
| `TestMdStreamMatchesFullRender` | 1.74 s | 0.85 s | draws every prefix twice; keep |
| three `TestFdSearch*` tests | 0.4 to 0.6 s each, up to 5.5 s | same | see TR-B2 |
| `TestTabWidths` | 0.51 s | 0.41 s | 1,086 strips |
| `TestCollapsedPreviewIsAtMostThreeRows` | 0.37 s | 0.12 s | 15 texts at 124 widths |
| `TestChat_SelectedFramesMatchFullRender` | 0.26 s | 0.25 s | every scroll position |

The slowest test of the package, `TestArgsInALowWindow` (6.5 s), belongs to the dialogs area.

CPU time of the package, three runs each: 20.7, 20.0 and 20.4 s before; 15.7, 14.7 and 14.8 s after. Wall time varied too much on the shared machine to quote.

## 4. Bugs or behaviour changes found

- **TR-B1. A link with bold, italic or code inside leaks when it wraps or is cut.**
  - `sgrState.apply` (`ansi.go:368`) clears the whole state on a reset, and the link with it. A colour reset does not end a link in the terminal.
  - Seen with `[one **two** three four five six seven](https://e.com/x) end` at width 14: line 1 ends with the link open, and lines 2 and 3 do not carry it.
  - Fix: `*s = sgrState{link: s.link}`. Tried: every line then opens and closes the link. No golden file changed. The only failure in that run was TR-B2. It needs its own test.
- **TR-B2. `TestFdSearchMatchesTheRelativePath` can fail on macOS.**
  - The test writes a fake `fd` script and searches through `searchFilesCmd`, which has a 3 second limit. The first start of a new script took 2.5 to 3.8 s here, measured with a plain `echo` script and no gohome code. The second start took 0.01 s.
  - Fix: let this test call `searchWithFd` and `rankFileResults` without the limit. `TestWalkSearchMatchesTheRelativePath` still covers `searchFilesCmd`. Read only.
- **TR-B3. Small.** Backspace in the one-line fields (`line_input.go:23`) removes one code point, the prompt editor removes the whole character. A family emoji needs several presses in a filter or a name field. Read only, behaviour confirmed.
- **TR-B4. Very rare.** `VisualWidth` counts one column too few for an emoji directly followed by a Devanagari letter, because of `uniseg.StringWidth`. The wrap and cut code counts per character and gets it right. TR1 keeps this as it is.

## 5. Checked and left alone

- **Two editors** (`EditorComponent` and `lineInput`): they share the cleaning step. The rest differs (several lines with a cursor, against one line that only grows at the end).
- **`sanitize.go` against `ansi.go`:** one removes any sequence from untrusted text, the other steps over the sequences gohome writes. Different rules, and `sanitize.go` is a security filter.
- **Width helpers in `settings_editor_render.go`** (`pad`, `padStyled`, `truncStyled`, with `x/ansi` and `lipgloss.Width`): they repeat `padRight` and `ellipsize`, but place the "…" differently around colour codes, so frames would change. Same reason as the 2026-12-09 decision on `x/ansi`.
- **`firstLine`, `cutLabel`, `cutLine`, `shortSummary`:** a shared first-line helper was turned down before.
- **`stripHeight` and `waitingCalls`** read the main timeline a few times per frame. This is about 4% of a frame with 5,000 entries, and a cache would add state.
- **`layout` checks every entry's cache on each frame:** about 40% of a 0.3 ms frame at 5,000 entries. Not worth more state.
- **`fillBackground`:** caching its colour code was turned down before.
- **`clipboard_copy.go` and `answerWithin`:** both wait with a limit, but the error text and the context differ. About 5 lines.
- **`sgrState.apply`, `activity.apply`, `escapeLen`:** flat switches that read well.
- **`style` and `tuitest`:** nothing to remove. Theme fields with equal colours have different meanings.
