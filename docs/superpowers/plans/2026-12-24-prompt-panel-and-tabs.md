# Prompt Panel and Subagent Tabs Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give every prompt one docked panel, with Allow and Deny side by side, and give the subagent strip two lines that show what each subagent does and which one waits for the user.

**Architecture:** A new `panel` type in `internal/tui` draws the title line, the body and the key line, and decides what to drop in a short window. Approvals, sudo, questions, the background menu and the viewer build a `panel` instead of a Lip Gloss box. The strip is rebuilt from a list of tab items that is rendered on one or two lines. Only the display changes, plus the Left and Right keys at an approval.

**Tech Stack:** Go, Bubble Tea v2, Lip Gloss v2. No new dependency.

**Spec:** This file. The design was agreed in chat on 2026-12-24. Mocks of all states (private to the user): https://claude.ai/artifact/RpN24DHDsoaGFQcPDNskC6, page "B: every state". The layouts that matter are copied below, so the plan can be followed without the link.

**Base branch:** `main` at `e5e9387` or later. Work on `feat/prompt-panel`.

## Design

### Panel

```
━━ Allow this shell command? ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━ +1 waiting ━━
  $ rm -rf build/ && go build ./...
  Classifier: deletes the build folder

  Allow                                  Deny
 › 1  once                               3  and stop the run
   2  always  ^rm -rf build              4  and tell it what to do instead
                                         5  and let it try another way

  arrows choose · Enter confirm · e edit rule · Esc deny and stop
```

| Part | Rule |
|---|---|
| Colours | Approval 179, sudo 203, question 75, menu and viewer 244. The colour is on the title line. The body has background 235. |
| Selected row | `selectRow`-style band with `tlTheme.SelectionBand`, so `theme.selection` applies. In two columns the band covers only its column. |
| Right side of the title | The task of the session that asks (`◐ <task>`), only when it is not the focused session. Then `+N waiting` when prompts are queued. Joined with ` · `. The task is cut first when space is short. |
| Titles | `Allow this shell command?`, `Allow this edit?`, `Allow this file write?`, `Allow this web fetch?`, `Allow this <tool> call?`, `sudo needs your password`, `Question` |
| Key line | Parts joined with ` · `. Parts are dropped when they do not fit. The Esc and Ctrl+C parts always stay. |

### Approval options

- Up and Down go through 1 to 5. In two columns, Right goes 1 to 3 and 2 to 4; Left goes 3 to 1, 4 to 2 and 5 to 2. In one column, Left and Right do nothing.
- Keys 1 to 5, Enter, Esc, `e`, `v`, Tab (sudo), PgUp, PgDn and Ctrl+C keep their meaning.
- One column is used when the window is under 70 columns, or when the rule is wider than 24 columns. A rule is never cut, because the user must see all of what is saved. In one column it wraps.
- One-column labels: `Allow once`, `Allow always  <rule>`, `Deny and stop the run`, `Deny and tell it what to do instead`, `Deny and let it try another way`.
- For a call from a subagent, option 3 says `the subagent` in place of `the run` (ADR-009).
- Rule text: the pattern or host; `every <tool> call`; `every web_fetch call` for an empty host; `no rule yet` for an empty shell pattern. Greyed: `not for this file` (config or skill write), `not for this command` (sudo without a pattern).
- Editing the rule and typing the steer message replace the options with one full-width field:
  - `Allow always for commands that match this rule` (web_fetch: `Allow always for this host, or empty for every URL`), keys `Enter keep rule · Esc cancel`
  - `Tell it what to do instead`, keys `Enter deny and send · Esc back`

### Previews

- **Edit:** path, `+A -D`, then the diff from `buildDiffPreview`. With `replace_all`, the path line also says `every match`.
- **Edit without a match:** `No diff: the old text is not in the file`.
- **Write:** path, `new file · N lines` or `replaces the file · N lines`, then the new content as added lines.
- At most 8 preview lines, then `+N more lines · v shows all`. With `v`, a window that PgUp and PgDn scroll: `lines A-B of N · PgUp/PgDn scroll · v show less`.

### Short windows

Give up in this order: the blank lines between sections, then the preview (`v shows the diff` or `v shows the file` stays), then summary lines beyond the first. The title, the options, the warnings and the key line always stay.

### Tabs

```
 main     ◐ Review guard…     !  Write tests…     ○ Update REA…   ✓ 3 done
━━━━━━      read guard.go        needs approval     waiting
```

- Two lines while a subagent runs, waits to start or waits for the user, in a window of at least 60 columns and 20 rows. Otherwise one line, with the open tab on the selection band.
- Second line: the latest tool call of the subagent, `needs approval`, `has a question`, `waiting for you` (parked) or `waiting`. The open tab has the underline instead.
- `!` (dark on 179) marks every session with an open or queued prompt, also `main` while a subagent is viewed.
- Finished subagents: `✓ 3 done`, or `✗ 2 done, 1 failed`. While one is open: `✓ 2 of 3: <task>`. Stopped, cancelled and skipped ones count as done.
- Labels are at most 24 columns, and shrink together to no less than 12. After that, tabs fold into `+N more`. The open tab and tabs with `!` are never folded.
- The lines `! [id] is running` and `! N more prompt(s) queued` are removed. `! N tool call(s) waiting for you` (background menu open) and the context warning stay.

## Global Constraints

- No change to `internal/guard`, `internal/agent`, saved rules or what needs approval.
- Text from the model or a file is sanitized before display, as now (`showControls`, `sanitizeText`).
- The session ID is not shown in a prompt or tab.
- Meaning never depends on colour alone.
- `/config`, `/resume`, the subagent lines in the chat and the status bar do not change.
- No line of a frame is wider than the window, and no frame is taller than it.
- Every commit passes `go test ./gohome/...`, `go vet ./gohome/...` and `golangci-lint run ./gohome/...`.
- Read each changed golden file in the diff before committing it. Do not accept `-update` output unread.
- A task that changes flowchart nodes or screens regenerates the pages: `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`

## Review Focus

- A long rule on **Allow always**: the user must see all of it before saving it (Task 1).
- An edit with `replace_all`, or whose old text is not in the file: the prompt must not suggest a smaller change than the real one (Task 2).
- A very large or one-line file in `write`: the prompt opens without delay and stays within the window (Task 2).
- A prompt that opens in a 80x12 window with tabs, a spinner and queued messages: the options and the key line are visible (Tasks 1 and 5).
- A subagent asks while the user views another subagent: the title names the right task, and the right tab has `!` (Task 5).

---

### Task 1: Panel and approval prompt

**Files:**
- Create: `gohome/internal/tui/panel.go`, `gohome/internal/tui/panel_test.go`, `gohome/internal/tui/approval_options.go`
- Modify: `gohome/internal/tui/approval.go`, `model_approval.go`, `model.go` (`renderInputRegion`), `flowchart_nodes_guard_test.go`
- Test: `approval_deny_test.go`, `approval_pattern_test.go`, `approval_scroll_test.go`, `resume_parked_test.go`, `tui_snapshot_test.go`, `gohome/cmd/gohome/pty_test.go`

**Interfaces:**
- Produces, in `panel.go`:

```go
type panelKind int

const (
	panelApproval panelKind = iota
	panelSudo
	panelQuestion
	panelInfo
)

// scrollState is the position of a section that can be taller than its room.
type scrollState struct {
	pos, max, win int // max 0: everything fits
}

// panelSection is a block of rendered lines. Blank lines separate sections.
type panelSection struct {
	lines  []string
	scroll *scrollState // set: the section is a window when it does not fit
	mark   [2]int       // lines [from, to) kept in view when follow is set
	follow bool
	short  []string     // replaces lines when fewer than 3 lines are left
}

// panelKey is one part of the key line. Higher drop values go first; 0 stays.
type panelKey struct {
	text string
	drop int
}

type panel struct {
	kind     panelKind
	title    string // sanitized; may hold styles
	right    string // may be cut
	sections []panelSection
	keys     []panelKey
}

// render returns the panel. maxHeight 0 means no limit.
func (p panel) render(width, maxHeight int) string
```

- Produces, in `approval.go`: `func (m *Model) promptSource(sessionID string) string`, the text for `panel.right`. `renderApprovalOverlay(ap *approvalPrompt, width, maxHeight int, source string) string` takes it in place of `focusedSessionID`.
- Produces, in `approval_options.go`: `func approvalOptionLines(ap *approvalPrompt, width int) []string`, `func approvalColumns(ap *approvalPrompt, width int) int`, and `func (ap *approvalPrompt) moveColumn(d int)`.
- `approvalPrompt` gets `subagent bool` (set in `handleApprovalReq`, as `questionPrompt.subagent` is) and `columns int` (set at render time, read by `moveColumn`). `scroll`, `scrollMax` and `scrollWin` become one `scrollState`.

- [ ] **Step 1: Write failing panel tests** in `panel_test.go`

| Test | Asserts |
|---|---|
| `TestPanelWidth` | For widths 20, 44, 80 and 200: every line has exactly that `VisualWidth`, with a long title and a long right side |
| `TestPanelCutsRightFirst` | Width 44, title `Allow this shell command?`, right 60 columns: the title is whole and the right side ends in `…` |
| `TestPanelDropsBlankLinesFirst` | Two sections and `maxHeight` one less than needed: no blank line, all section lines present |
| `TestPanelUsesShort` | A section of 20 lines with `short`, room for 2: `short` is shown |
| `TestPanelScrollWindow` | A section of 20 lines with room for 6: 5 lines plus `lines 1-5 of 20 · PgUp/PgDn scroll`, and `scroll.max` is 15 |
| `TestPanelKeysKeepEsc` | Width 30: `Esc deny and stop` is there, the part with the highest `drop` is not |

- [ ] **Step 2:** Run `go test ./gohome/internal/tui/ -run TestPanel`. Expected: does not compile, `panel` undefined.
- [ ] **Step 3:** Write `panel.go`. Use `fillBackground` for the body, so spans inside keep the band. Add the colours to `style.Timeline` as `PanelApproval`, `PanelSudo`, `PanelQuestion`, `PanelInfo` and `PanelBand`.
- [ ] **Step 4:** Run the panel tests. Expected: PASS.
- [ ] **Step 5: Write failing approval tests**

| Test | Asserts |
|---|---|
| `TestApprovalTwoColumns` | Width 80: one line holds both `1  once` and `3  and stop the run` |
| `TestApprovalOneColumnNarrow` | Width 69: the lines hold `Allow once` and `Deny and stop the run`, on different rows |
| `TestApprovalLongRuleShownWhole` | A 25-column rule at width 80 gives one column with the whole rule. A 200-column rule wraps, and the joined lines hold all of it |
| `TestApprovalColumnKeys` | Right from 0 gives 2, from 1 gives 3; Left from 2 gives 0, from 3 and 4 gives 1. In one column nothing moves. Up and Down go 0 to 4 and stop at the ends |
| `TestApprovalSubagentSource` | A request from `c1` with task `Write tests`: the view holds `Write tests` and `and stop the subagent`, and does not hold `[c1]` |
| `TestApprovalQueueCount` | Two requests: the view holds `+1 waiting`. After the first answer it does not |
| `TestApprovalShortWindow` | 80x12 with a folder, a classifier reason and a warning: options, `Warning:` and `Esc deny and stop` are in the view, and it has at most 12 lines |

- [ ] **Step 6:** Run them. Expected: FAIL on the old text.
- [ ] **Step 7:** Build the approval `panel` in `renderApprovalOverlay`: summary, info lines, then options or field. Shell commands get `$ ` in front. Keep `capLines` at 3 lines, with `v shows the full command`. Remove `approvalSummaryLine` and `sessionPrefix` once Task 3 no longer needs them.
- [ ] **Step 8:** Change the tests that look for old text. In `pty_test.go` wait for `Allow this`, not `Allow once`, because the two words are no longer on one row. Update the flowchart markers `Esc: deny and stop`, `(Enter to confirm, Esc to cancel)` and `1 more prompt(s) queued` (now `+1 waiting`).
- [ ] **Step 9:** Run `go test ./gohome/internal/tui/ -run TestSnapshots -update`, read the diff, regenerate the pages, run all checks.
- [ ] **Step 10:** Commit: `feat(tui): docked panel for approval prompts`

### Task 2: Edit and write previews

**Files:**
- Create: `gohome/internal/tui/approval_preview.go`, `gohome/internal/tui/approval_preview_test.go`
- Modify: `gohome/internal/tui/diff.go`, `approval.go`, `tui_snapshot_test.go`

**Interfaces:**
- Consumes: `panelSection` with `scroll` and `short`, from Task 1.
- Produces:

```go
// callPreview is what an edit or write prompt shows below the path.
type callPreview struct {
	note  string // "+1 -1", "+1 -1 · every match", "new file · 24 lines"
	text  string // sanitized, in the line format of generateEditDiff
	total int    // lines in text
	short string // "v shows the diff" or "v shows the file"
}

// newCallPreview returns nil for other tools and for input it cannot read.
func newCallPreview(tool string, input json.RawMessage) *callPreview

func buildWritePreview(content string) string // "<num>  + <text>" lines
```

- The preview is built once in `newApprovalPrompt` and kept in `approvalPrompt.preview`. It is not read again on each frame.

- [ ] **Step 1: Write failing tests**

| Test | Asserts |
|---|---|
| `TestPreviewEdit` | A temp file with one match: note `+1 -1`, text equal to `buildDiffPreview` |
| `TestPreviewEditReplaceAll` | `replace_all: true`: the note ends in `every match` |
| `TestPreviewEditNoMatch` | The prompt shows `No diff: the old text is not in the file` |
| `TestPreviewWriteNewAndReplace` | A missing path gives `new file · 3 lines`, an existing one gives `replaces the file · 3 lines` |
| `TestPreviewWriteTrailingNewline` | `"a\nb\n"` counts as 2 lines, `""` as 0 |
| `TestPreviewCapsAt8` | 24 lines: 8 shown, then `+16 more lines · v shows all` |
| `TestPreviewExpandScroll` | `v` then PgDn moves the window; `v` again shows 8 lines |
| `TestPreviewSanitized` | Content with ESC and U+202E: neither is in the view. Check bytes, not text |
| `TestPreviewLargeWrite` | One line of 5 MB, and 200,000 lines: no view line is wider than the window, and only the visible lines are styled |

- [ ] **Step 2:** Run `go test ./gohome/internal/tui/ -run TestPreview`. Expected: does not compile.
- [ ] **Step 3:** Write `approval_preview.go`. Render with `renderDiffLines`, and pass it only the visible lines. `buildWritePreview` uses `os.Stat` only to choose the note, and does not read the old file.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Add snapshots `edit_approval_preview`, `edit_approval_preview_subagent`, `write_approval_new_file` and `write_approval_short_window`. Read them, run all checks.
- [ ] **Step 6:** Commit: `feat(tui): show the change in edit and write prompts`

### Task 3: Sudo and questions

**Files:**
- Modify: `gohome/internal/tui/approval.go` (`renderSudoDialog`), `question_render.go`, `question.go`, `statusbar.go`
- Test: `sudo_prompt_test.go`, `model_question_test.go`, `resume_parked_test.go`, `tui_snapshot_test.go`

**Interfaces:**
- Consumes: `panel`, `panelKey`, `scrollState`, `promptSource` from Task 1.
- Produces: `renderSudoDialog(ap *approvalPrompt, width, maxHeight int, source string) string` and `(q *questionPrompt) render(width, maxHeight int, source string) string`.

Layouts:

```
━━ sudo needs your password ━━━━━━━━━━━━━━━━━━━━━━━━ ◐ Write tests for the new parser ━━
  $ sudo apt install ripgrep

  Password  *****

  Enter run · Esc back · Ctrl+C deny

━━ Database ✓   Auth   Table name  Send ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━ 2 of 3 ━━
  Which login methods should it support? (pick any)

   1  [x] Password    Stored as a bcrypt hash
 › 2  [x] OAuth       GitHub and Google
   3  [ ] Magic link  Needs an email service
   4  [ ] Type your own answer

  Space toggle · Enter next · Tab switch question · Esc stop the run
```

- [ ] **Step 1: Write failing tests**

| Test | Asserts |
|---|---|
| `TestSudoPanel` | The view holds `sudo needs your password`, `$ sudo apt` and `Esc back`; password-only holds `Esc deny`; the typed password is not in the view |
| `TestSudoPanelLongPassword` | 200 characters at width 80: one password line |
| `TestQuestionPanelTabs` | Three questions: the title line holds all labels, `Send` and `2 of 3`. The open one has the badge |
| `TestQuestionPanelTabsNarrow` | Width 44: only the open label and `2 of 3` |
| `TestQuestionPanelSubagent` | The task and `Esc stop the subagent` are in the view |

- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Build both with `panel`. Option rows become ` › 1  label  description`, and pick-any rows ` › 1  [x] label`. Replace `keyLine` with `panelKey` values that keep its drop order. The rows of the question section set `mark` and `follow`.
- [ ] **Step 4:** Remove `sudoBoxStyle`, `approvalSummaryLine`, `sessionPrefix` and the `sudo password needed` text in the status bar, because the panel says it.
- [ ] **Step 5:** Update old tests and snapshots, read the diff, regenerate the pages, run all checks.
- [ ] **Step 6:** Commit: `feat(tui): docked panel for sudo and questions`

### Task 4: Background menu and viewer

**Files:**
- Modify: `gohome/internal/tui/background_menu.go`, `viewer.go`, `model.go` (`baseChatHeight`)
- Test: `background_menu_test.go`, the viewer tests, `tui_snapshot_test.go`, `gohome/cmd/gohome/pty_test.go`

**Interfaces:**
- Consumes: `panel` with `panelInfo` from Task 1.
- `viewerBox` is replaced by `func (m *Model) viewerPanel(title, right string, info []string, rows []string, keys []panelKey) string`.

- [ ] **Step 1: Write failing tests:** `TestBackgroundMenuPanel` (five rows, label and description in columns, the greyed deny row cannot be selected) and `TestViewerPanelState` (each state is on the title line; running shows `s stop the run · q quit`, stopping shows only `q quit`).
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Build the menu and the viewer with `panel`. Keep the current texts, except: the menu labels are split into `Park`, `Carry on, deny`, `Carry on, auto`, `Carry on, yolo`, `Back to the session` with the rest as description, and the viewer state moves to `right`.
- [ ] **Step 4:** Remove `approvalBoxStyle`, `approvalBoxWidth` and `viewerPanelStyle`. `grep -rn 'approvalBox\|viewerPanelStyle\|sudoBoxStyle' gohome` finds nothing.
- [ ] **Step 5:** Update old tests and snapshots, read the diff, regenerate the pages, run all checks.
- [ ] **Step 6:** Commit: `feat(tui): docked panel for the background menu and the viewer`

### Task 5: Two-line subagent tabs

**Files:**
- Modify: `gohome/internal/tui/strip.go`, `model_approval.go` (`notificationLine`), `model.go`, `subagent_line.go`
- Test: `strip_chips_test.go`, `flowchart_nodes_app_test.go`, `flowchart_nodes_agent_test.go`, `tui_snapshot_test.go`

**Interfaces:**
- Produces:

```go
type tabItem struct {
	mark     string // "◐", "○", "✓", "✗" or "" (main)
	label    string
	activity string // second line
	needsYou bool
	open     bool
}

func (m *Model) stripTabs() []tabItem
func (m *Model) promptWaiting(sessionID string) string // "needs approval", "has a question" or ""
func renderTabs(tabs []tabItem, width int, twoLines bool) []string
func (m *Model) stripHeight() int // 0, 1 or 2
```

- `sessionStrip(width int) string` keeps its signature and joins the lines.
- The latest tool call comes from a helper split out of `subagentInfoFor`, so the strip does not build the whole info for each frame.

- [ ] **Step 1: Write failing tests**

| Test | Asserts |
|---|---|
| `TestStripHeight` | 0 without subagents; 2 with one running at 100x30; 1 when all are finished, at 59 columns, and at 19 rows |
| `TestTabActivity` | The second line holds the latest tool call of a running child, and `waiting` for one that has not started |
| `TestTabNeedsYou` | An open approval of `c1` and a queued question of `c2`: `needs approval` and `has a question`, both with `!` |
| `TestTabMainNeedsYou` | `c1` is viewed and `main` has a prompt: `main` has `!` |
| `TestTabNeedsYouNeverFolded` | Eight running children at 80 columns, the last one with a prompt: its tab is shown, and `+N more` counts the rest |
| `TestTabFinished` | `3 done`; `2 done, 1 failed`; with one open, `2 of 3: <task>` |
| `TestTabWidths` | For widths 20 to 200: no line is wider than the window, and each second-line text starts below its label |
| `TestNotificationLine` | No `is running` and no `queued`. The context warning shows while a child runs. `1 tool call(s) waiting for you` shows with the menu open |
| `TestFrameFits` | 80x12 and 80x24 with tabs, spinner, queued messages and an open approval: the frame has exactly the window height, with the options and the key line |

- [ ] **Step 2:** Run `go test ./gohome/internal/tui/ -run 'TestStrip|TestTab|TestNotification|TestFrame'`. Expected: FAIL.
- [ ] **Step 3:** Write the new strip. Replace `chipNormal`, `chipFocused`, `chipLabel`, `childChipLabel` and the tile code. Check every use of `stripHeight` (`baseChatHeight`, `overlayHeight`, `render`), and call `syncChatHeight` when the height changes, so the cursor stays in view.
- [ ] **Step 4:** Update old tests, flowchart markers and snapshots. Read the diff, regenerate the pages, run all checks.
- [ ] **Step 5:** Commit: `feat(tui): two-line subagent tabs`

### Task 6: Documents and live test

**Files:**
- Modify: `docs/ADR.md`, `README.md` (key table, "Guardrails and approval", "Sudo commands", questions, subagents, background runs, `theme.selection`), `docs/MANUAL_TESTING.md`, `docs/TODO`, `CHANGELOG.md`, `gohome/internal/tui/help.go`
- Create: `docs/reviews/<date>-feat-prompt-panel-live-test.md`

- [ ] **Step 1:** Add ADR-035: one panel for all prompts, the option wording (amends ADR-009; the decisions do not change), full rule always visible, previews in edit and write prompts, tabs in place of the "is running" and "queued" lines.
- [ ] **Step 2:** Update the README, the help overlay (`Left/Right  Switch between Allow and Deny`; `v  Show the full command or change`) and the changelog. Remove item 2 of the plan in `docs/TODO`.
- [ ] **Step 3:** Update the manual checks that name old text (P2 to P4, K5, BG18) and add checks for: each prompt kind, the narrow and short windows, a subagent that asks while another is viewed, and the look in iTerm2, Windows Terminal and tmux.
- [ ] **Step 4:** Use the gohome-full-test skill to run the branch with the real binary against the local endpoint. Write down what was tested and what was not.
- [ ] **Step 5:** Commit: `docs: prompt panel and tabs (ADR-035)`
