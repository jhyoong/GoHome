# TUI Design Gallery and Timeline Redesign Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a committed, full-color HTML gallery of real TUI timeline states, then restyle the main timeline into the "markers and indent" design.

**Architecture:** A flag-gated test (`-gallery`) builds timeline states with `Model.Update` and `AddTimelineEntry`, renders `View()` in TrueColor, converts ANSI to HTML with a test-only converter, and writes `docs/design/gallery.html`. The redesign changes `ChatComponent.renderEntry` and the cursor swap in `Render`. All timeline styles move to a new `style.Timeline` struct.

**Tech Stack:** Go 1.26.9, lipgloss, termenv, bubbletea. No new dependencies.

**Spec:** `docs/reviews/2026-12-01-tui-timeline-redesign-design.md`

## Global Constraints

- No new module dependencies. No `freeze` or `vhs`.
- No new key bindings. Up/Down, Enter, Ctrl+Y and Ctrl+Left/Right keep their current behaviour.
- Normal `go test ./gohome/...` must not write the gallery. It runs only with `-gallery`.
- The gallery renders through the real `Model.View()`. No hand-written HTML copies of the design.
- Theme colors are 256-color values (`lipgloss.Color("0".."255")`), dark terminals only.
- `chat.go` must not contain raw color numbers or raw `\x1b[` codes for timeline styling after Task 5. (Markdown rendering in `markdown.go` is out of scope.)
- Golden files in ASCII profile must not contain trailing padding added only for backgrounds: when a style emits no escape codes, do not pad.
- Only the main timeline changes. Approval prompt, editor, status bar, overlays and `/resume` stay as they are.

### Column layout (used by Tasks 4 to 6)

| Columns | Content |
|---|---|
| 0-1 | margin: `"  "`, or `"› "` on the first line of the selected entry |
| 2 | marker glyph |
| 3 | space |
| 4+ | header text, assistant text, notice text |
| 4 | tool gutter glyph `│` (last line `└`) |
| 5 | space |
| 6+ | tool output, hints, diff lines |

- The user prompt has no marker column. Its band starts at column 2 and fills to the full width. Its first line is `> ` + text, and continuation lines are `  ` + text.
- Shadow tool entries are shifted right by 4 more columns.
- Content widths are clamped to at least 1, so tiny widths never go negative.

Glyphs (constants in `chat.go`): `markerDot = "●"`, `markerThinking = "✻"`, `markerNotice = "!"`, `gutterMid = "│"`, `gutterEnd = "└"`, `selMarker = "›"`.

## Review Focus

1. **Tiny widths (5 to 10 columns) with tool, diff and shadow entries.** Expected: no panic and no line wider than the width. Pinned by `TestChat_ToolTinyWidth` (Task 5).
2. **Tool output that contains its own ANSI resets, shown in the selection band.** Expected: the background continues after each reset. Pinned by `TestFillBackground_ReappliesAfterReset` (Task 3).
3. **Wide characters (CJK) in a band.** Expected: padding counts visual width, not bytes. Pinned by `TestFillBackground_WideChars` (Task 3).
4. **Line counting must match rendering after the layout change.** Expected: `countLines` equals `len(Render)` for a mixed timeline with no height limit, so scrolling and the cursor stay correct. Pinned by `TestChat_CountLinesMatchesRender` (Task 4, extended in Task 5).
5. **A pending tool with no output yet.** Expected: a header plus a single `└ running` line, with no empty gutter lines. Pinned by `TestChat_PendingToolNoOutput` (Task 5).

---

### Task 1: ANSI-to-HTML converter (test code)

**Files:**
- Create: `gohome/internal/tui/ansihtml_test.go` (package `tui_test`)

**Interfaces:**
- Produces: `func ansiToHTML(s string) string`. It turns one rendered frame into escaped HTML with `<span style="...">` runs. Newlines are kept as-is (the caller wraps the result in `<pre>`).

- [ ] **Step 1: Write the failing tests** in the same file:
  - `TestAnsiToHTML_Escapes`: `ansiToHTML("<a&b>")` == `"&lt;a&amp;b&gt;"`.
  - `TestAnsiToHTML_Basic16`: `"\x1b[31mx\x1b[0m"` contains `color:#cd3131` and `>x</span>`.
  - `TestAnsiToHTML_256`: `"\x1b[38;5;236mx"` contains `color:#303030`. `"\x1b[48;5;196mx"` contains `background:#ff0000`.
  - `TestAnsiToHTML_TrueColor`: `"\x1b[38;2;1;2;3mx"` contains `color:#010203`.
  - `TestAnsiToHTML_Attrs`: bold → `font-weight:bold`, dim → `opacity:0.6`, italic → `font-style:italic`, underline → `text-decoration:underline`. Code `22` clears bold and dim.
  - `TestAnsiToHTML_Reverse`: `"\x1b[7m \x1b[0m"` gives a span whose background is the default fg `#d4d4d4` and whose color is the default bg `#1a1b1e`.
  - `TestAnsiToHTML_ResetAndDefaults`: after `\x1b[0m`, `\x1b[39m` or `\x1b[49m`, the following text has no color or background set.
  - `TestAnsiToHTML_DropsOtherSequences`: an OSC 8 hyperlink and `\x1b[2K` are removed, and their text is kept.
  - `TestAnsiToHTML_KeepsUnicode`: `"│└●你好"` passes through unchanged.

- [ ] **Step 2: Run and confirm they fail**
  Run: `go test ./gohome/internal/tui/ -run TestAnsiToHTML`
  Expected: build failure, `undefined: ansiToHTML`.

- [ ] **Step 3: Implement `ansiToHTML`.**
  - Parse with a small state machine. Handle CSI `ESC [ params m` for SGR, and drop every other CSI and OSC sequence.
  - Palette: colors 0-15 use the VS Code dark terminal palette. 0-7 are `#000000 #cd3131 #0dbc79 #e5e510 #2472c8 #bc3fbc #11a8cd #e5e5e5`. 8-15 are `#666666 #f14c4c #23d18b #f5f543 #3b8eea #d670d6 #29b8db #ffffff`.
  - Colors 16-231 use the xterm 6x6x6 cube, with levels `0,95,135,175,215,255`. Colors 232-255 are grays `8+10*(n-232)`.
  - Codes 30-37/90-97 and 40-47/100-107 map to palette 0-15.
  - Emit a new span only when the state changes. Plain text with no active state is not wrapped.

- [ ] **Step 4: Run and confirm they pass**
  Run: `go test ./gohome/internal/tui/ -run TestAnsiToHTML`
  Expected: PASS.

- [ ] **Step 5: Commit**
  `git add gohome/internal/tui/ansihtml_test.go && git commit -m "test: add ANSI to HTML converter for the design gallery"`

---

### Task 2: Gallery test and "before" gallery

**Files:**
- Create: `gohome/internal/tui/gallery_test.go` (package `tui_test`)
- Create: `docs/design/gallery.html` (generated)
- Modify: `.gitignore` (add `.superpowers/`)

**Interfaces:**
- Consumes: `ansiToHTML` (Task 1), plus `newSized`-style setup and `apply` from `tui_snapshot_test.go`.
- Produces: `var galleryFlag = flag.Bool("gallery", false, "write docs/design/gallery.html")` and `func TestGallery(t *testing.T)`.

- [ ] **Step 1: Write `TestGallery`.**
  - If `!*galleryFlag`, call `t.Skip`.
  - Call `lipgloss.SetColorProfile(termenv.TrueColor)`, with `t.Cleanup` restoring `termenv.Ascii`.
  - Define `type galleryState struct{ name string; build func(w, h int) *tui.Model }`. Render each state at widths 80 and 120. Use height 24, except "long session", which uses height 40.
  - States, all from fixed strings. Use the spec list 1-12, with these details:
    - Fixed `Duration` values on tools.
    - Fixed `TurnStats` values.
    - Edit diffs set `DiffPreview` directly to a fixed unified-diff string in the `generateEditDiff` format (line number, two spaces, `-`/`+`/space, space, text). Do not read files.
    - The subagent entry has `ToolName: "subagent"`, `ChildSessionID: "sub-1"`, and is followed by 2 entries with `Shadow: true`.
    - Selected states press `tea.KeyMsg{Type: tea.KeyUp}` until the cursor is on the target tool. Expanded variants then press `tea.KeyEnter`.
  - Output:
    - Write to `../../../docs/design/gallery.html` (create the folder with `MkdirAll`).
    - The page is one HTML file with inline CSS and no `<script>`: body `#111`, `pre.term` with background `#1a1b1e`, color `#d4d4d4`, a monospace font, `line-height:1.3`, and `width:<w>ch`.
    - Add one `<section>` per state and width, with `<h2>` text `<name> · <w> cols`.

- [ ] **Step 2: Run it twice and confirm the output is deterministic**
  Run: `go test ./gohome/internal/tui/ -run TestGallery -gallery && cp docs/design/gallery.html /tmp/g1.html && go test ./gohome/internal/tui/ -run TestGallery -gallery -count=1 && diff /tmp/g1.html docs/design/gallery.html`
  Expected: PASS, and `diff` prints nothing.

- [ ] **Step 3: Confirm normal test runs skip it**
  Run: `go test ./gohome/internal/tui/ -run TestGallery -v -count=1 | grep SKIP`
  Expected: `--- SKIP: TestGallery`.

- [ ] **Step 4: Open `docs/design/gallery.html` in a browser.** Check that all 12 states show the colors of the current design at both widths.

- [ ] **Step 5: Run the whole package so the profile restore is proven**
  Run: `go test ./gohome/internal/tui/ -gallery -count=1`
  Expected: PASS. The golden tests are unaffected.

- [ ] **Step 6: Commit**
  `git add gohome/internal/tui/gallery_test.go docs/design/gallery.html .gitignore && git commit -m "test: add design gallery of timeline states"`

---

### Task 3: Timeline theme and background-fill helper

**Files:**
- Modify: `gohome/internal/tui/style/style.go`
- Create: `gohome/internal/tui/style/style_test.go`
- Create: `gohome/internal/tui/band.go`, `gohome/internal/tui/band_test.go` (package `tui`)

**Interfaces:**
- Produces, in `style`:
  ```go
  type Timeline struct {
      UserBand, SelectionBand              lipgloss.Style // background only
      UserMarker, SelectionMarker          lipgloss.Style
      AssistantMarker, OKMarker, ErrMarker lipgloss.Style
      PendingMarker, SubagentMarker        lipgloss.Style
      ThinkingMarker, Thinking             lipgloss.Style
      UserText, ToolName, ToolArg          lipgloss.Style
      Gutter, Hint, ErrText, PendingText   lipgloss.Style
      DiffAdd, DiffDel, DiffLineNo         lipgloss.Style // DiffAdd/DiffDel set background + foreground
      Notice, Stats, Shadow                lipgloss.Style
  }
  func DefaultTimeline() Timeline
  ```
  `Theme` gets a `Timeline Timeline` field, which `Default()` fills.
- Produces, in `tui`: `func fillBackground(line string, width int, bg lipgloss.Style) string`.

- [ ] **Step 1: Write the failing tests**
  - `style_test.go` `TestDefaultTimeline_DistinctBands`: the `UserBand`, `SelectionBand`, `DiffAdd` and `DiffDel` background colors are all different (compare `GetBackground()`).
  - `band_test.go`. Each test sets the TrueColor profile and restores ASCII at the end, because `TestMain` forces ASCII:
    - `TestFillBackground_PadsToWidth`: `StripAnsi(fillBackground("ab", 6, bg))` == `"ab    "`.
    - `TestFillBackground_ReappliesAfterReset`: for input `"a\x1b[0mb"`, the bg sequence appears right after the inner reset.
    - `TestFillBackground_WideChars`: the visual width of `fillBackground("你好", 6, bg)` == 6.
    - `TestFillBackground_NoPadInAscii`: under the ASCII profile the output == the input, unchanged.
    - `TestFillBackground_TooWide`: if the input is wider than `width`, it is not truncated and gets no padding.

- [ ] **Step 2: Run and confirm they fail**
  Run: `go test ./gohome/internal/tui/... -run 'TestDefaultTimeline|TestFillBackground'`
  Expected: build failure.

- [ ] **Step 3: Implement.**
  - `DefaultTimeline` values:

    | Style | Value |
    |---|---|
    | `UserBand` | bg `236` |
    | `SelectionBand` | bg `237` (a blue-gray in the 256 palette; adjust in Task 6 if it is too close to `236`, but keep them distinct) |
    | `UserMarker` | fg `75`, bold |
    | `SelectionMarker` | fg `75`, bold |
    | `AssistantMarker` | fg `255` |
    | `OKMarker` | fg `114` |
    | `ErrMarker` and `ErrText` | fg `203` |
    | `PendingMarker` and `PendingText` | fg `179` |
    | `SubagentMarker` | fg `177` |
    | `ThinkingMarker` | fg `240` |
    | `Thinking` | fg `245`, italic |
    | `UserText` | fg `255` |
    | `ToolName` | bold |
    | `ToolArg` and `Hint` | fg `244` |
    | `Gutter` | fg `240` |
    | `DiffAdd` | bg `22`, fg `151` |
    | `DiffDel` | bg `52`, fg `217` |
    | `DiffLineNo` | fg `242` |
    | `Notice` | fg `179` |
    | `Stats` | fg `244` |
    | `Shadow` | fg `244` |

  - `fillBackground`:
    1. Get the bg sequence by rendering `"x"` with the style and taking everything before `"x"`. If that is empty, return `line` unchanged.
    2. Otherwise return `seq + strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+seq) + spaces + "\x1b[0m"`, where `spaces` pads to `width` using `VisualWidth(StripAnsi(line))`.

- [ ] **Step 4: Run and confirm they pass**
  Run: `go test ./gohome/internal/tui/... -run 'TestDefaultTimeline|TestFillBackground'`
  Expected: PASS.

- [ ] **Step 5: Commit**
  `git commit -am "feat(tui): timeline theme and background fill helper"` (add the new files first).

---

### Task 4: Non-tool entries and spacing

**Files:**
- Modify: `gohome/internal/tui/chat.go` (`needsSeparator`; the `KindUser`, `KindAssistant`, `KindThinking`, `KindNotice` and `KindStats` cases of `renderEntry`; remove `userBlockStyle` and `noticeStyle`)
- Modify: `gohome/internal/tui/chat_test.go`
- Modify: golden files under `gohome/internal/tui/testdata/TestSnapshots/`

**Interfaces:**
- Consumes: `style.DefaultTimeline()` (Task 3), held in a package-level `var tlTheme = style.DefaultTimeline()` in `chat.go`; `fillBackground` (Task 3).
- Produces: `needsSeparator(kind, lastVisibleKind string) bool` with the new rule `!(kind == KindStats || lastVisibleKind == KindThinking)`.

- [ ] **Step 1: Write the failing tests** in `chat_test.go`:
  - `TestChat_SeparatorRule`: a table test.
    - assistant after assistant → true
    - assistant after thinking → false
    - stats after tool → false
    - tool after assistant → true
    - thinking after user → true
  - `TestChat_UserPromptLayout`: at width 40, line 0 of a user entry, stripped of ANSI, starts with `"  > hello"`.
  - `TestChat_AssistantMarker`: line 0 stripped starts with `"  ● "`, and continuation lines start with 4 spaces.
  - `TestChat_ThinkingMarker`: collapsed line 0 stripped starts with `"  ✻ "` and still contains `"enter to expand"`.
  - `TestChat_NoticeMarker`: line 0 stripped starts with `"  ! "`, and the text no longer contains `"[notice]"`.
  - `TestChat_CountLinesMatchesRender`: for a timeline of user, thinking, assistant, assistant, notice and stats entries, with `maxHeight: 0`, `c.countLines(80) == len(c.Render(80))`.
  - Update `TestChat_NoticeWrap...` (around line 786): `want := "! " + text`.

- [ ] **Step 2: Run and confirm the new tests fail**
  Run: `go test ./gohome/internal/tui/ -run 'TestChat_'`
  Expected: FAIL on the new asserts.

- [ ] **Step 3: Implement the five cases using the column layout and theme.**
  - User text wraps at `maxWidth-4`. Each band line is `"  " + fillBackground(styledLine, maxWidth-2, tlTheme.UserBand)`.
  - Stats has no marker: `"    " + tlTheme.Stats.Render(line)`.
  - The `marker` parameter of `renderEntry` is removed. Lines always start with the 2-column margin, and Task 6 handles selection.

- [ ] **Step 4: Run the package tests**
  Run: `go test ./gohome/internal/tui/`
  Expected: only `TestSnapshots` fails, plus any tool-related assertions that Task 5 owns.

- [ ] **Step 5: Update the goldens and review the diff by hand**
  Run: `go test ./gohome/internal/tui/ -run TestSnapshots -update && git diff --stat gohome/internal/tui/testdata`
  Check: blank lines between entries, `●`/`✻`/`!` markers, and no `[notice]`.

- [ ] **Step 6: Commit**
  `git commit -am "feat(tui): markers and spacing for non-tool timeline entries"`

---

### Task 5: Tool entries, diffs, shadow calls and subagent hint

**Files:**
- Modify: `gohome/internal/tui/chat.go` (the `KindTool` case, `renderToolSummary`, `renderDiffBox` → `renderDiffLines`; remove `toolBlockStyle`, `diffBoxDefault` and `diffBoxDenied`)
- Modify: `gohome/internal/tui/chat_test.go`, `gohome/internal/tui/diff_test.go` if it asserts box borders, and the goldens

**Interfaces:**
- Consumes: `tlTheme`, `fillBackground`.
- Produces:
  - `func renderToolHeader(e TimelineEntry, maxWidth int) string`, which replaces `renderToolSummary`. It returns marker + name + arg + duration, without the margin.
  - `func renderDiffLines(diff string, width int) []string`, which returns tinted lines with no gutter.
  - `func diffCounts(diff string) (add, del int)`.

- [ ] **Step 1: Write the failing tests:**
  - `TestChat_ToolHeader`: for a shell success entry with `Duration: 1200*time.Millisecond`, line 0 stripped == `"  ● shell go test ./parser/ · 1.2s"`. The duration format comes from the existing `formatDuration`; the name is the raw `ToolName`.
  - `TestChat_ToolCollapsedGutter`: a 5-line result shows 3 preview lines that start with `"    │ "`, then a last line `"    └ +2 lines (enter to expand)"`.
  - `TestChat_ToolExpanded`: there are dim `args:` and `result:` lines inside the gutter. The last line is `"    └ enter to collapse"`.
  - `TestChat_ToolError`: the marker uses `ErrMarker`. Under TrueColor, check that the `ErrMarker` sequence prefixes `●`. The result text is inside the gutter. The old `"-> ERROR"` text is gone.
  - `TestChat_PendingToolNoOutput`: exactly 2 lines, and line 1 stripped == `"    └ running"`.
  - `TestChat_EditDiffInGutter`: the header ends with `"+1 -1"` before the duration. The diff lines start with `"    │ "` (the last one with `└`). There are no `╭` or `╰` box characters.
  - `TestChat_ShadowIndent`: a shadow tool's line 0 stripped starts with `"      ● "` (4 extra columns).
  - `TestChat_SubagentDoneHint`: for a `subagent` success entry with `ChildSessionID` set, the last line contains `"ctrl+→ to view"`. There is no hint while it is pending.
  - `TestChat_ToolTinyWidth`: for widths 5 to 10, rendering tool, diff and shadow entries does not panic, and every stripped line has `VisualWidth <= width`.
  - Extend `TestChat_CountLinesMatchesRender` with collapsed, expanded and pending tools, a diff tool and a shadow tool.

- [ ] **Step 2: Run and confirm they fail**
  Run: `go test ./gohome/internal/tui/ -run 'TestChat_(Tool|Pending|Edit|Shadow|Subagent|CountLines)'`
  Expected: FAIL.

- [ ] **Step 3: Implement.**
  - Marker colors by `Status`: `success` uses `OKMarker`, `error` uses `ErrMarker`, and `pending` or `""` uses `PendingMarker`. `ToolName == "subagent"` overrides this with `SubagentMarker`.
  - The arg comes from `extractToolArg`, first line only, styled `ToolArg`. Truncate the header to the width.
  - Gutter body lines, in order:
    1. Preview or expanded content. Error text uses `ErrText`.
    2. Diff lines. Use `DiffAdd` or `DiffDel` filled to the content width for `+`/`-` lines, and `DiffLineNo` for the number prefix.
    3. The final hint or status line: `running`, `+N lines (enter to expand)`, `enter to collapse`, or `done · ctrl+→ to view`.
  - The last body line gets `└`, and the others get `│`.
  - If there are no body lines, render the header only.
  - Shadow entries render the same way at +4 columns, with all text in `Shadow` style.

- [ ] **Step 4: Run the package tests, then update the goldens and review them by hand**
  Run: `go test ./gohome/internal/tui/ && go test ./gohome/internal/tui/ -run TestSnapshots -update && git diff --stat gohome/internal/tui/testdata`
  Expected: the first run fails only on snapshots. After `-update`, everything passes.

- [ ] **Step 5: Confirm there are no raw codes left in chat.go timeline styling**
  Run: `grep -n 'lipgloss.Color(\|\\\\x1b\[' gohome/internal/tui/chat.go`
  Expected: no matches.

- [ ] **Step 6: Commit**
  `git commit -am "feat(tui): marker and gutter layout for tool entries and diffs"`

---

### Task 6: Selection band

**Files:**
- Modify: `gohome/internal/tui/chat.go` (the cursor swap in `Render`, around line 397)
- Modify: `gohome/internal/tui/chat_test.go` (the existing test at about line 460 that checks `"> "`)

**Interfaces:**
- Consumes: `fillBackground`, `tlTheme.SelectionBand`, `tlTheme.SelectionMarker`, and `selMarker`.

- [ ] **Step 1: Write and update the tests:**
  - At line ~460, change the check to `strings.HasPrefix(StripAnsi(l), "› ")`.
  - `TestChat_SelectionBand`: under TrueColor, every line of the selected tool entry starts with the `SelectionBand` bg sequence and has a stripped width equal to `maxWidth`. Lines of other entries do not contain that sequence.
  - `TestChat_SelectionUserPrompt`: a selected user entry gets `"› "` in the margin, and its lines are not wrapped in `SelectionBand`.
  - The cache test (the cursor move does not re-render) must still pass unchanged.

- [ ] **Step 2: Run and confirm the new tests fail**
  Run: `go test ./gohome/internal/tui/ -run 'TestChat_Selection|TestChat_.*Cursor'`
  Expected: FAIL.

- [ ] **Step 3: Implement.**
  - At output time, the first line's 2-column margin is replaced with `tlTheme.SelectionMarker.Render(selMarker) + " "`.
  - For entries other than user entries, every line then becomes `fillBackground(line, maxWidth, tlTheme.SelectionBand)`.
  - Cached lines are not changed.

- [ ] **Step 4: Run all TUI tests**
  Run: `go test ./gohome/internal/tui/... && go test ./gohome/internal/tui/ -run TestSnapshots -update`
  Expected: PASS. Under ASCII, only the margin glyph changes in the goldens.

- [ ] **Step 5: Update the spec line about a selected user prompt.** In `docs/reviews/2026-12-01-tui-timeline-redesign-design.md`, the sentence "the selection band replaces the user band" becomes "a selected user prompt keeps its gray band and only shows the `›` marker".

- [ ] **Step 6: Commit**
  `git commit -am "feat(tui): background band for the selected timeline entry"`

---

### Task 7: Regenerate the gallery and verify

**Files:**
- Modify: `docs/design/gallery.html` (regenerated)
- Modify: `docs/TODO` or `docs/FOLLOWUP_TASKS.md` (only if the live check finds follow-ups)

- [ ] **Step 1: Regenerate the gallery**
  Run: `go test ./gohome/internal/tui/ -run TestGallery -gallery -count=1`
  Then open it in a browser. Check every state against the spec:
  - spacing
  - marker colors
  - gutter
  - the diff tints are distinct from the selection band and the user band
  - nothing overflows at 80 columns

  If `SelectionBand` and `UserBand` look too close, adjust the value in `style.go`, then re-run Step 1 and the golden update.

- [ ] **Step 2: Run the full checks**
  Run: `go vet ./gohome/... && golangci-lint run ./gohome/... && go test ./gohome/...`
  Expected: no output from vet or lint, and all tests PASS.

- [ ] **Step 3: Build the binary and live-check it using the gohome-full-test skill.** In a real terminal, check:
  - streaming
  - scrolling with Up/Down
  - Enter to expand and collapse
  - Ctrl+Y
  - a subagent run with the Ctrl+→ hint
  - an edit diff
  - a narrow window

  Save the results to `docs/reviews/2026-12-01-tui-timeline-redesign-live-test.md`.

- [ ] **Step 4: Commit**
  `git add docs/design/gallery.html docs/reviews/ && git commit -m "docs: regenerate design gallery after timeline redesign"`
