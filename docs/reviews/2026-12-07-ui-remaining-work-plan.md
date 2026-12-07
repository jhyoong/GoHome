# Remaining UI Work Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Move the TUI to Bubble Tea v2, split the three longest TUI handlers, make the editor work on graphemes, and stop streaming from re-rendering the whole reply on every token.

**Architecture:** Three branches, merged in order. Part A ports `gohome/internal/tui` and `cmd/gohome/tui.go` to the v2 modules with the same behavior, then splits the long handlers. Part B changes only `editor.go`. Part C changes how streamed text is stored, rendered and sent from `Frontend` to the TUI.

**Tech Stack:** Go 1.26.11, `charm.land/bubbletea/v2` v2.2.0, `charm.land/lipgloss/v2` v2.1.1, `charm.land/bubbles/v2` v2.2.2, `github.com/charmbracelet/x/exp/teatest/v2` v2.0.0-20261206002344-4cc49e817cf1, `github.com/charmbracelet/colorprofile` v0.4.3, `github.com/rivo/uniseg` v0.4.7 (already a dependency), goldmark v1.8.6.

**Spec:** The Scope section below, agreed in chat on 2026-12-07. Item numbers refer to `docs/FOLLOWUP_TASKS.md`.

## Scope

| Part | Branch | Items |
|---|---|---|
| A | `feat/bubbletea-v2` | 57 (v2 migration), 54 (Windows paste), 127 (ESC in a paste), Shift+Enter, 128 (split handlers), 126 (cursor stops on an empty entry), the manual mouse-hint check |
| B | `feat/editor-graphemes` (from `main` after A merges) | 55 |
| C | `perf/streaming-render` (from `main` after A merges) | 56, 98 |

Facts found while planning:

- Lip Gloss v2 has no `SetColorProfile`. `Style.Render` always writes full colour, and Bubble Tea v2 reduces colours when it writes to the terminal. Tests now choose the profile on the output instead (`tuitest.NoColor`).
- The golden files also hold escape codes written by hand in `markdown.go`, `editor.go`, `selectlist.go` and `config_wizard.go`. A plain-text snapshot would lose the cursor and the bold markers, so `NoColor` drops colours only and keeps text attributes.
- Tests build about 300 `tea.KeyMsg{...}` values in 81 files across the `tui` and `tui_test` packages.
- On Windows, v2 reads console input as VT sequences, and the shared parser handles bracketed paste. This is why item 54 is expected to be fixed in Windows Terminal. Only a test on Windows can confirm it.
- By default, v2 asks the terminal for key disambiguation, so Shift+Enter is a separate key where the terminal supports it.
- Baseline cognitive complexity (gocognit): `handleNormalKey` 158, `handleAgentEvent` 120, `handleSlashCommand` 90.
- goldmark v1.8.6 records each block's start (`Node.Pos()`). This makes incremental rendering per top-level block possible.

## Global Constraints

- Read `docs/ADR.md` before each task. ADR-018 (mouse capture, Enter, Left, Esc) stays as it is. Do not contradict an ADR without updating it in the same task.
- New dependencies allowed: only the modules in Tech Stack. The v1 Charm modules and `github.com/muesli/termenv` leave `go.mod`.
- Commit after each task. Commit messages end with the line `Generated with AI`.
- Build: `go build -ldflags "-X main.version=dev" -o bin/gohome ./gohome/cmd/gohome`.
- Every task ends green on: `go vet ./gohome/...`, `golangci-lint run ./gohome/...`, `go test ./gohome/...`. Part C tasks also run `go test -race ./gohome/internal/tui/ ./gohome/internal/agent/`.
- Golden files: update with `go test ./gohome/internal/tui/ -run TestSnapshots -update` and review the diff. Never accept it blindly. A task marked "no behavior change" must leave `gohome/internal/tui/testdata` unchanged.
- A task that changes a decision path updates `gohome/internal/tui/flowchart_nodes_*_test.go` and regenerates with `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`.
- Each cross-build stays under the 20 MB guard (`.github/scripts/size-guard.sh`). If a binary goes over, stop and ask. Do not raise the limit.
- No code for state left by older gohome versions.
- E2E and live tests use the local endpoint only, never a public cloud API.
- Plain English in user-facing text. No emojis. Test data with emoji uses Go escapes.

Complexity check (used in Tasks 3 to 5). Save it as `/tmp/gocog/.golangci.yml`:

```yaml
version: "2"
linters:
  default: none
  enable: [gocognit]
  settings:
    gocognit:
      min-complexity: 26
```

Run: `golangci-lint run -c /tmp/gocog/.golangci.yml ./gohome/internal/tui/`

## Review Focus

1. A paste while the approval prompt is in pattern edit, steer or sudo password mode must go into that field. It must never reach the main editor and never submit. Test in Task 1.
2. A multi-line paste with CRLF line ends and an ESC byte must give one editor value with every line, no CR, and the ESC kept. The ESC must not be drawn. Test in Task 1.
3. A ZWJ emoji at a wrap boundary at width 6 must never be split across rows, and no row may be wider than the editor. Test in Task 8.
4. A streamed reply with an unclosed code fence that has tab-indented code must match the full render at every step, at width 40. Test in Task 10.
5. Order and shutdown: an approval request must reach the TUI after the deltas emitted before it. A quit while merged deltas wait must not panic and must not leave `Emit` blocked. Test in Task 12.

---

# Part A: Bubble Tea v2 (`feat/bubbletea-v2`)

### Task 1: Port to Bubble Tea, Lip Gloss and Bubbles v2 with the same behavior

**Files:**
- Modify: `go.mod`, `go.sum`
- Create: `gohome/internal/tui/tuitest/tuitest.go`, `gohome/internal/tui/tuitest/tuitest_test.go`
- Modify: `gohome/cmd/gohome/tui.go:86`
- Modify: every non-test file in `gohome/internal/tui` and `gohome/internal/tui/style` that imports a Charm v1 module
- Modify: every test file in `gohome/internal/tui` that builds key, mouse or paste messages, calls `View()` or sets a colour profile
- Delete: `gohome/internal/tui/tui_test_main_test.go` (it only set the colour profile)
- Create test: `gohome/internal/tui/paste_test.go`

**Interfaces:**
- Produces:
  - `package tuitest`: `func Text(s string) tea.KeyPressMsg` (one rune: `Code` is that rune; more than one: `Code` is `tea.KeyExtended`; `Text` is `s` in both cases) and `func NoColor(s string) string` (passes `s` through `colorprofile.Writer{Profile: colorprofile.ASCII}`)
  - `Interactive.HandleInput(msg tea.KeyPressMsg) tea.Cmd` (`component.go`)
  - `type Paster interface { HandlePaste(text string) }` (`component.go`), implemented by `*EditorComponent`, `*ConfigWizard`, `*SelectListComponent`
  - `func (m *Model) handlePaste(msg tea.PasteMsg) tea.Cmd` (`model_keys.go`)
  - `func (m *Model) updateFileSearch() tea.Cmd` (`model_keys.go`): the `@` query check that `handleNormalKey` runs after editor input (now lines 321-331), used by typing and by paste
  - `func (m *Model) View() tea.View`
  - `style.Presets map[string]color.Color`, `func style.ParseColor(s string) (color.Color, error)` (returns `nil` on error)

- [ ] **Step 1: Branch and keep copies for later comparison**

```bash
git checkout -b feat/bubbletea-v2 main
rm -rf /tmp/v1-golden /tmp/v1-design && cp -R gohome/internal/tui/testdata /tmp/v1-golden && cp -R docs/design /tmp/v1-design
```

- [ ] **Step 2: Add the v2 modules**

```bash
go get charm.land/bubbletea/v2@v2.2.0 charm.land/lipgloss/v2@v2.1.1 charm.land/bubbles/v2@v2.2.2 \
  github.com/charmbracelet/x/exp/teatest/v2@v2.0.0-20261206002344-4cc49e817cf1 \
  github.com/charmbracelet/colorprofile@v0.4.3
```

- [ ] **Step 3: Write `tuitest` with its test**

`tuitest_test.go`:

```go
func TestTextOneRune(t *testing.T)   // Text("a") == tea.KeyPressMsg{Code: 'a', Text: "a"}; .String() == "a"
func TestTextManyRunes(t *testing.T) // Text("abc").Code == tea.KeyExtended; .Text == "abc"
func TestNoColor(t *testing.T) {
	in := "\x1b[1;38;2;255;0;0mhi\x1b[m \x1b[7mx\x1b[0m"
	out := NoColor(in)
	// ansi.Strip(out) == "hi x"; out has no "38;" or "48;"; out still has bold and reverse video
}
```

Run: `go test ./gohome/internal/tui/tuitest/`. Expected: PASS.

- [ ] **Step 4: Port the production code**

Rewrite the imports: `github.com/charmbracelet/bubbletea` becomes `charm.land/bubbletea/v2`, `.../lipgloss` becomes `charm.land/lipgloss/v2`, and `.../bubbles/textinput` becomes `charm.land/bubbles/v2/textinput`. Then apply these rules:

| v1 | v2 |
|---|---|
| `case tea.KeyMsg:` in `Update` | `case tea.KeyPressMsg:`. Ignore `tea.KeyReleaseMsg`. |
| `switch msg.Type` / `msg.Type == tea.KeyX` | `switch msg.String()` with these names: `ctrl+c`, `esc`, `enter`, `alt+enter`, `tab`, `shift+tab`, `up`, `down`, `left`, `right`, `pgup`, `pgdown`, `home`, `end`, `backspace`, `delete`, `shift+down`, `ctrl+left`, `ctrl+right`, `ctrl+shift+left`, `ctrl+shift+right`, `ctrl+a`, `ctrl+d`, `ctrl+e`, `ctrl+g`, `ctrl+h`, `ctrl+k`, `ctrl+n`, `ctrl+p`, `ctrl+u`, `ctrl+y` |
| `msg.Alt` on Enter | `"alt+enter"` |
| `tea.KeyRunes` / `msg.Runes` / `tea.KeySpace` | Typed text is `msg.Text != ""` with no Ctrl or Alt in `msg.Mod`. The editor inserts it with `InsertText(msg.Text)`. `ConfigWizard` and `SelectListComponent` append it. Space now reaches both, which is accepted. |
| `keyRune(msg)` (`model.go:729`) | Returns the rune when `msg.Text` is exactly one rune, else 0 |
| `msg.Paste` branch (`editor.go:410`) | Removed. Paste arrives as `tea.PasteMsg` (next rule). |
| (new) `case tea.PasteMsg:` in `Update` | `handlePaste`: approval active: pass the msg to the focused `textinput` (`patternInput` while `editing`, `steerInput` while `steering`, `passwordInput` in `sudoStage`), else drop it. Modal active: call `HandlePaste` if it implements `Paster`, else drop it. Otherwise `m.editor.HandlePaste(msg.Content)` and return `m.updateFileSearch()`. |
| `case tea.MouseMsg:` with wheel buttons | `case tea.MouseWheelMsg:` with `tea.MouseWheelUp` / `tea.MouseWheelDown` |
| `tea.MouseButtonLeft` | `case tea.MouseClickMsg:` with `msg.Button == tea.MouseLeft` |
| `View() string` | `View() tea.View`: `tea.NewView(content)` with `AltScreen = true` and `MouseMode = tea.MouseModeCellMotion` when `m.mouseEnabled`, else `tea.MouseModeNone`. The `lastView` string cache and the `"gohome"` zero-size frame stay. The zero-size frame also sets `AltScreen = true`. |
| `/mouse` returning `tea.EnableMouseCellMotion` / `tea.DisableMouse` | Returns `nil`. `View` applies `mouseEnabled`. Delete the `mouseActive` field; it duplicates `mouseEnabled`. |
| `tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())` | `tea.NewProgram(m)` |
| `lipgloss.Color` as a type (`style/colors.go`, theme fields) | `color.Color` from `image/color`. `lipgloss.Color("#hex")` is now a function that returns one. |
| `textinput` `.Width = n` | `.SetWidth(n)` |

`EditorComponent.HandlePaste(text)` calls `InsertText(text)`. `InsertText` already drops `\r` and keeps every line.

- [ ] **Step 5: Port the tests with scripted rewrites, then fix the rest by hand**

```bash
cd gohome/internal/tui
gofmt -l -w -r 'tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} -> tuitest.Text(s)' .
gofmt -l -w -r 'tea.KeyMsg{Type: x} -> tea.KeyPressMsg{Code: x}' .
```

Then fix what does not compile:
- Ctrl and Shift constants: `tea.KeyCtrlD` becomes `tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}`, `tea.KeyShiftTab` becomes `{Code: tea.KeyTab, Mod: tea.ModShift}`, and `tea.KeyCtrlShiftRight` becomes `{Code: tea.KeyRight, Mod: tea.ModCtrl | tea.ModShift}`.
- The one paste literal becomes `tea.PasteMsg{Content: ...}`.
- `pressKey(m, k tea.KeyType)` (`sudo_prompt_test.go:38`) becomes `pressKey(m *Model, k tea.KeyPressMsg)`.
- Mouse literals become `tea.MouseWheelMsg{Button: tea.MouseWheelUp}` or `tea.MouseClickMsg{Button: tea.MouseLeft}`.
- `m.View()` becomes `m.View().Content`. The snapshot helper in `tui_snapshot_test.go` compares `tuitest.NoColor(m.View().Content)`.
- Spy models (`frontend_test.go`) return `tea.View`.
- Delete every `lipgloss.SetColorProfile` call. Tests that checked colours with a profile (`band_test.go`, `progress_test.go`, `slash_test.go`, `gallery_test.go`, `flowchart_html_test.go`) assert on the full-colour output. Where a test needs a lower profile, it passes the output through a `colorprofile.Writer` with that profile.
- Imports: add `tuitest`, and remove `termenv`.

- [ ] **Step 6: Write the paste tests (`paste_test.go`, package `tui`)**

```go
func TestPasteMultiLineGoesToEditor(t *testing.T)      // PasteMsg "line1\r\nline2\nline3" -> editor Value "line1\nline2\nline3"; no KindUser entry added; nothing sent on the input channel
func TestPasteKeepsEscByte(t *testing.T)               // PasteMsg "echo a\x1bb" -> Value "echo a\x1bb"; after removing the cursor's "\x1b[7m" and "\x1b[0m", the rendered editor has no "\x1b" (item 127)
func TestPasteStartsFileSearch(t *testing.T)           // PasteMsg "@pars" -> m.fileSearching == true
func TestPasteIntoApprovalPattern(t *testing.T)        // approval in pattern edit; PasteMsg "go test" -> patternInput.Value() ends with "go test"; editor Value == ""
func TestPasteIntoApprovalSteer(t *testing.T)          // steering; PasteMsg "try x" -> steerInput.Value() == "try x"; editor Value == ""
func TestPasteIntoSudoPassword(t *testing.T)           // sudoStage; PasteMsg "pw" -> passwordInput.Value() == "pw"; editor Value == ""
func TestPasteIntoApprovalMenuIsDropped(t *testing.T)  // approval menu, no field focused; PasteMsg "y\n" -> no decision sent; editor Value == ""
func TestPasteIntoWizardAndSelectList(t *testing.T)    // ConfigWizard text step and SelectListComponent: HandlePaste("abc") gives the same state as typing "abc"
```

Run: `go test ./gohome/internal/tui/ -run Paste`. Expected: PASS.

- [ ] **Step 7: Get the package green and regenerate the golden files**

Run `go test ./gohome/internal/tui/...` and fix failures until only golden mismatches are left. Then run `-update`, and check that the text in every golden file is unchanged:

```bash
for f in /tmp/v1-golden/TestSnapshots/*.golden; do
  n=gohome/internal/tui/testdata/TestSnapshots/$(basename "$f")
  diff <(perl -pe 's/\e\[[0-9;:]*m//g' "$f") <(perl -pe 's/\e\[[0-9;:]*m//g' "$n") >/dev/null || echo "TEXT CHANGED: $n"
done
```

Expected: no output. Any line that prints is a layout change from the port. Fix the code so the layout matches v1. Do not accept the new golden.

- [ ] **Step 8: Regenerate and compare the gallery and flowchart**

Run: `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`. Open `docs/design/gallery.html` next to `/tmp/v1-design/gallery.html` in a browser and compare every screen. Colours, bands and the cursor must match. If `ansihtml.go` meets an SGR form it does not parse (for example `4:1` underline), add the form to `ansihtml.go` with a case in `ansihtml_test.go`.

- [ ] **Step 9: Flakiness and size checks**

```bash
go test -race -count=10 ./gohome/internal/tui/
for t in linux/amd64 darwin/arm64 darwin/amd64 windows/amd64; do GOOS=${t%/*} GOARCH=${t#*/} go build -o /tmp/gh-${t%/*}-${t#*/} ./gohome/cmd/gohome; done
bash .github/scripts/size-guard.sh /tmp/gh-*
```

Expected: tests pass 10 times out of 10, and every size is under the limit. The release workflow strips the Linux and macOS binaries; these unstripped sizes are the worst case. A `teatest` test that fails only sometimes is because v2 writes only the cells that changed, so a `WaitFor` string may never appear in full. Rewrite such a test as a synchronous test: call `m.Update(msg)`, then check `tuitest.NoColor(m.View().Content)`.

- [ ] **Step 10: Commit**

```bash
go mod tidy && go vet ./gohome/... && golangci-lint run ./gohome/... && go test ./gohome/...
git add -A && git commit -m "refactor: move the TUI to Bubble Tea, Lip Gloss and Bubbles v2" -m "Generated with AI"
```

### Task 2: Shift+Enter inserts a newline

**Files:**
- Modify: `gohome/internal/tui/model_keys.go` (Enter handling), `gohome/internal/tui/help.go:20`, `README.md:395`
- Modify: `gohome/internal/tui/flowchart_nodes_app_test.go` (label of `ui_editor`: "Type in the editor; Shift+Enter or Alt+Enter adds a line")
- Test: `gohome/internal/tui/model_keys_test.go`

- [ ] **Step 1: Write the failing tests**

```go
func TestShiftEnterInsertsNewline(t *testing.T) // type "a", KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift} -> Value "a\n"; no KindUser entry; nothing sent
func TestAltEnterStillInsertsNewline(t *testing.T) // Mod: tea.ModAlt -> Value "a\n"
func TestPlainEnterSubmits(t *testing.T)        // KeyPressMsg{Code: tea.KeyEnter} -> KindUser "a" added; editor empty
func TestCtrlHOpensHelpBackspaceDoesNot(t *testing.T) // ctrl+h opens the help overlay; KeyPressMsg{Code: tea.KeyBackspace} on "ab" gives "a" and no overlay
```

- [ ] **Step 2: Run them.** `go test ./gohome/internal/tui/ -run 'Enter|CtrlH'`. Expected: `TestShiftEnterInsertsNewline` FAILS (Enter submits).
- [ ] **Step 3: Implement.** `"shift+enter"` joins `"alt+enter"` in the newline case. Help line: `"  Shift+Enter   Insert newline (Alt+Enter in every terminal)"`. README row: `` | `Shift+Enter` or `Alt+Enter` | Insert newline. Shift+Enter needs a terminal that reports it (iTerm2, Ghostty, WezTerm, kitty, Windows Terminal) | ``.
- [ ] **Step 4: Run the tests, update the golden files (help screens only; check the diff), regenerate the gallery and flowchart.** Expected: PASS.
- [ ] **Step 5: Commit** `feat: Shift+Enter inserts a newline`.

### Task 3: Split `handleNormalKey`; the timeline cursor skips empty entries (126)

**Files:**
- Create: `gohome/internal/tui/model_submit.go`
- Modify: `gohome/internal/tui/model_keys.go`
- Modify: `gohome/internal/tui/flowchart_nodes_app_test.go`, `flowchart_nodes_subagent_test.go` (anchors)
- Test: `gohome/internal/tui/model_keys_test.go`

**Interfaces:**
- Consumes: `updateFileSearch` (Task 1)
- Produces (all on `*Model`):
  - `handleEnter(msg tea.KeyPressMsg) tea.Cmd` (`model_submit.go`): newline keys, file search confirm, empty editor, slash command, submit
  - `activateSelectedEntry()` (`model_submit.go`): opens a subagent view, or shows "has not started yet" or "did not start", or toggles expand on a tool or thinking entry
  - `runSlashFromEditor(text string) tea.Cmd` (`model_submit.go`)
  - `submitText(text string) tea.Cmd` (`model_submit.go`): completed, child steer, read-only, busy or idle
  - `steerChild(sv *SessionView, text string)`, `steerOrQueue(sv *SessionView, text string)`, `startRun(sv *SessionView, text string) tea.Cmd` (`model_submit.go`)
  - `handleTimelineKey(msg tea.KeyPressMsg) bool` (`model_keys.go`): Ctrl+Y copy, Left back, and Up/Down while the editor is empty. Returns true when it used the key.
  - `moveCursor(delta int) bool` (`model_keys.go`): moves to the nearest entry in that direction that draws at least one line (`m.chat.entryLineCount(e, m.winW) > 0`). Returns false and leaves the cursor in place when there is none.
  - `scrollPage(down bool)` (`model_keys.go`)

- [ ] **Step 1: Write the failing test for 126**

```go
// Timeline: user "hi", assistant "" (draws no lines), tool "shell". Cursor on the tool (2).
func TestTimelineCursorSkipsEmptyEntries(t *testing.T) // Up -> cursor 0; Down -> cursor 2
func TestTimelineCursorStaysWhenOnlyEmptyEntriesAhead(t *testing.T) // user "hi", assistant ""; cursor 0; Down -> cursor 0
```

- [ ] **Step 2: Run.** `go test ./gohome/internal/tui/ -run TimelineCursor`. Expected: FAIL (Up stops at 1).
- [ ] **Step 3: Split the function into the functions listed above and use `moveCursor` for Up/Down.** `handleNormalKey` keeps the Esc rules and one `switch msg.String()` whose cases each call one function. Move every flowchart anchor that pointed at `handleNormalKey` to the function that now holds its branch: `ui_enter` to `handleEnter`, `ui_toggle` and `s_view_none` to `activateSelectedEntry`, `ui_readonly` to `submitText`, `ui_child` to `steerChild`, `ui_busy` to `steerOrQueue`. `ui_editor` stays.
- [ ] **Step 4: Verify.**

```bash
go test ./gohome/internal/tui/...
go test ./gohome/internal/tui/ -run TestSnapshots -update && git diff --exit-code gohome/internal/tui/testdata
golangci-lint run -c /tmp/gocog/.golangci.yml ./gohome/internal/tui/ | grep -E 'model_keys.go|model_submit.go'
```

Expected: PASS, no golden diff, no lines from the complexity check.
- [ ] **Step 5: Regenerate the flowchart and commit** `refactor: split handleNormalKey; cursor skips empty entries`.

### Task 4: Split `handleAgentEvent` (no behavior change)

**Files:**
- Modify: `gohome/internal/tui/model_agent.go`
- Modify: `gohome/internal/tui/flowchart_nodes_*_test.go` (anchors whose branch moves)

**Interfaces:**
- Produces (all on `*Model`, in `model_agent.go`):
  - `appendDelta(sv *SessionView, kind string, text string)`: one function for the thinking and token delta cases
  - `onToolCallDone(sv *SessionView, ev agent.Event)`, `onToolResult(sv *SessionView, ev agent.Event)`, `onTurnDone(sv *SessionView, ev agent.Event)`
  - `onRunDone(sv *SessionView, sessionID string) tea.Cmd`: returns the send command for the dequeued messages, or nil
  - `onSessionStarted(ev agent.Event)`, `onSessionEnded(sv *SessionView, ev agent.Event)`, `onError(sv *SessionView, ev agent.Event)`
  - `afterAgentEvent(msg AgentEventMsg, sv *SessionView, dequeued tea.Cmd) tea.Cmd`: activity, spinner, and the redraw and throttle rules (now lines 284-340)

- [ ] **Step 1: Split.** Cases of five lines or fewer stay inline in the switch.
- [ ] **Step 2: Verify** with the three commands from Task 3 Step 4, filtered on `model_agent.go`. Expected: PASS, no golden diff, no complexity lines.
- [ ] **Step 3: Regenerate the flowchart and commit** `refactor: split handleAgentEvent`.

### Task 5: Split `handleSlashCommand` (no behavior change)

**Files:**
- Modify: `gohome/internal/tui/model_slash.go`
- Modify: `gohome/internal/tui/flowchart_nodes_app_test.go` (anchors)

**Interfaces:**
- Produces (all on `*Model`, each returns `tea.Cmd`, nil when the branch returns nothing): `slashYolo()`, `slashSystemPrompt()`, `slashCompact()`, `slashNew()`, `slashResume()`, `slashModel(args []string)`, `slashMouse()`, `slashConfig(args []string)`

- [ ] **Step 1: Split.** `handleSlashCommand` keeps the `switch`. Every case longer than five lines calls its function. Move anchors to the new functions: `ui_resume` to `slashResume`, `ui_new` to `slashNew`, `ui_yolo` to `slashYolo`, `ui_mouse` to `slashMouse`, and the same for every other node whose case moved.
- [ ] **Step 2: Verify** as in Task 4, filtered on `model_slash.go`. Expected: PASS, no golden diff, no complexity lines.
- [ ] **Step 3: Regenerate the flowchart and commit** `refactor: split handleSlashCommand`.

### Task 6: Part A docs and live test

**Files:**
- Modify: `AGENTS.md` (the TUI is Bubble Tea v2, `charm.land/bubbletea/v2`; the snapshot section says the view goes through `tuitest.NoColor`, which drops colours and keeps text attributes, and drops the `tui_test_main_test.go` sentence)
- Modify: `docs/FOLLOWUP_TASKS.md` (remove 57, 128 and 126; remove 54 and 127 only if the live test passes, otherwise rewrite them with what was seen)
- Modify: `docs/TODO` (UI list)
- Create: `docs/reviews/<test date>-feat-bubbletea-v2-live-test.md`

- [ ] **Step 1: Run the `gohome-full-test` skill** against the branch, on the local endpoint.
- [ ] **Step 2: tmux checks:** a multi-line paste with `paste-buffer -p` gives one editor value and no submit; `echo a<ESC>b` pasted keeps everything after the ESC (127); Shift+Enter, wheel scroll, `/mouse` off and on.
- [ ] **Step 3: Checks the user runs by hand.** Record each result in the live test file:
  - Windows Terminal: a multi-line paste gives one editor value and no submit (54). Shift+Enter adds a line.
  - iTerm2, Windows Terminal, VS Code: a click shows the selection hint, and the named modifier plus a drag selects text.
- [ ] **Step 4: Update the docs and commit** `docs: Bubble Tea v2 live test and follow-ups`.

---

# Part B: Editor graphemes (`feat/editor-graphemes`, item 55)

`cursorCol` stays a rune offset. Every move, deletion, wrap and cursor drawing steps by grapheme cluster, so the cursor sits on a cluster boundary.

Test strings (Go escapes): `family = "\U0001F468\u200d\U0001F469\u200d\U0001F467"` (5 runes, width 2), `thumbs = "\U0001F44D\U0001F3FD"` (2 runes), `flag = "\U0001F1F8\U0001F1EC"` (2 runes), `acute = "e\u0301"` (2 runes).

### Task 7: Cursor movement and deletion by grapheme

**Files:**
- Create: `gohome/internal/tui/editor_grapheme.go`, `gohome/internal/tui/editor_grapheme_test.go`
- Modify: `gohome/internal/tui/editor.go` (Left, Right, Backspace, Delete)

**Interfaces:**
- Produces:
  - `func prevGrapheme(line string, col int) int`: rune offset of the start of the last cluster that starts before `col`; 0 when `col` is 0
  - `func nextGrapheme(line string, col int) int`: rune offset of the end of the cluster that contains `col`; the line's rune count when `col` is at or past the end
  - Both use `uniseg.FirstGraphemeClusterInString` and count runes.

- [ ] **Step 1: Write the failing tests**

```go
func TestNextPrevGrapheme(t *testing.T)            // line "a"+family+"b": next 0->1, 1->6, 6->7, 7->7; prev 7->6, 6->1, 1->0, 0->0
func TestEditorRightLeftByGrapheme(t *testing.T)   // SetValue("a"+family+"b"), Home, then right x3 -> cursorCol 1, 6, 7; left x3 -> 6, 1, 0
func TestEditorBackspaceWholeGrapheme(t *testing.T) // "x"+thumbs, cursor at end, backspace -> "x"; "caf"+acute -> "caf"
func TestEditorDeleteWholeGrapheme(t *testing.T)   // flag+"x", cursor 0, delete -> "x"
func TestEditorCombiningMarkTyped(t *testing.T)    // type "e", then Text("\u0301"), then left -> cursorCol 0
```

- [ ] **Step 2: Run.** `go test ./gohome/internal/tui/ -run 'Grapheme|CombiningMark'`. Expected: FAIL.
- [ ] **Step 3: Implement the helpers and use them in Left, Right, Backspace (delete runes `[prevGrapheme(col), col)`) and Delete (delete `[col, nextGrapheme(col))`).** Line joins at the start and end of a line stay as they are.
- [ ] **Step 4: Run all tui tests.** Expected: PASS, no golden diff.
- [ ] **Step 5: Commit** `fix: editor moves and deletes by grapheme`.

### Task 8: Wrap and cursor drawing by grapheme

**Files:**
- Modify: `gohome/internal/tui/editor.go` (`wrapLine`, `logColFromVisualCol`, `renderCursorInRow`)
- Test: `gohome/internal/tui/editor_grapheme_test.go`
- Modify: `docs/FOLLOWUP_TASKS.md` (remove 55), `docs/TODO`

- [ ] **Step 1: Write the failing tests**

```go
func TestWrapLineKeepsGraphemesWhole(t *testing.T) // wrapLine(strings.Repeat(family, 10), 0, 5): every row's text is whole family clusters; uniseg.StringWidth(row) <= 5
func TestWrapNarrowWithEmojiAtBoundary(t *testing.T) // editor width 6, line "abcd"+family+"ef": Render rows never split family; every row's ansi.StringWidth <= 6 (Review Focus 3)
func TestRenderCursorCoversWholeGrapheme(t *testing.T) // renderCursorInRow("a"+family+"b", 1) == "a\x1b[7m"+family+"\x1b[0m"+"b"
func TestUpDownLandOnGraphemeBoundary(t *testing.T) // two wrapped rows of family clusters; Down then Up keeps cursorCol a multiple of 5
```

- [ ] **Step 2: Run.** Expected: FAIL (wrap measures one rune at a time).
- [ ] **Step 3: Implement.** `wrapLine` and `logColFromVisualCol` step one cluster at a time, using the cluster width that `uniseg` returns. `renderCursorInRow` reverses the runes `[localCol, nextGrapheme(text, localCol))`.
- [ ] **Step 4: Run all tui tests and update golden files if any change.** Expected: PASS. A golden change is allowed only on a screen that has wide or combined characters in the editor.
- [ ] **Step 5: Live check (tmux, plus iTerm2 by the user).** Type and paste the four test strings. Move across them and delete them. Check that the editor border stays straight. If Bubble Tea v2 measures a cluster differently from `uniseg` and the border breaks, record it in `docs/FOLLOWUP_TASKS.md` as a new item.
- [ ] **Step 6: Update the docs and commit** `fix: editor wraps and draws the cursor by grapheme`.

---

# Part C: Streaming render (`perf/streaming-render`, items 56 and 98)

### Task 9: Build streamed text with `strings.Builder`

**Files:**
- Modify: `gohome/internal/agent/turn.go:73-83` and every place that sets `open = false` (`:101`, `:164`, `:173`, `:184`), plus before `blocks` is used at `:237`
- Modify: `gohome/internal/tui/model.go` (field on `TimelineEntry`), `gohome/internal/tui/model_agent.go` (`appendStreamText`)
- Test: `gohome/internal/agent/turn_test.go`, `gohome/internal/tui/model_agent_test.go` (create if missing)

**Interfaces:**
- Produces:
  - In `Turn`: a local `openText strings.Builder` and a local `closeOpen()` that sets `blocks[len(blocks)-1].Text = openText.String()`, resets the builder and sets `open = false`
  - `TimelineEntry.stream *strings.Builder` (a pointer, because entries are copied by value). `appendStreamText` rebuilds it from `e.Text` when it is nil or `stream.Len() != len(e.Text)`, writes the clean delta, and sets `e.Text = e.stream.String()`.

- [ ] **Step 1: Write the tests**

```go
func TestTurn_ManyDeltasThenToolThenText(t *testing.T) // fake stream: 1000 text deltas "x", a tool_use block, text "y" -> blocks[0].Text == strings.Repeat("x", 1000), blocks[1] is the tool, blocks[2].Text == "y"
func TestTurn_ThinkingSignatureClosesBlock(t *testing.T) // thinking deltas "a","b", signature, text "c" -> thinking Text "ab" with the signature, then text "c"
func TestAppendStreamTextLong(t *testing.T)            // 10000 deltas "ab" -> e.Text == strings.Repeat("ab", 10000)
func TestAppendStreamTextAfterTextReplaced(t *testing.T) // append "a", set e.Text = "z", append "b" -> "zb"
func BenchmarkAppendStreamText(b *testing.B)          // one 20-byte delta onto an entry that already holds 1 MB
```

Use the fake client the existing `TestTurn_*` tests use.
- [ ] **Step 2: Run.** `go test ./gohome/internal/agent/ -run TestTurn_ && go test ./gohome/internal/tui/ -run AppendStreamText`. Expected: PASS before the change too. This task changes cost, not output. Record `go test -bench AppendStreamText -run ^$ ./gohome/internal/tui/` before and after.
- [ ] **Step 3: Implement**, then run the tests with `-race`. Expected: PASS, and the benchmark no longer grows with the entry size.
- [ ] **Step 4: Commit** `perf: build streamed text with strings.Builder`.

### Task 10: Incremental markdown for assistant entries

**Files:**
- Create: `gohome/internal/tui/markdown_stream.go`, `gohome/internal/tui/markdown_stream_test.go`, `gohome/internal/tui/testdata/markdown_stream.md`
- Modify: `gohome/internal/tui/chat.go:411`, `gohome/internal/tui/model.go` (field `md *mdStream` on `TimelineEntry`)

**Interfaces:**
- Produces:

```go
// mdStream renders markdown that only grows, such as a streaming reply. Every
// top-level block before the last one is finished, so its lines are kept and
// only the text from the last block on is parsed again.
type mdStream struct {
	width   int
	doneRaw int      // byte offset in the raw source where the unfinished tail starts
	doneSrc string   // source[:doneRaw], to check that the text only grew
	done    []string // lines of the finished blocks, trailing blank lines kept
}

func (s *mdStream) Render(source string, width int) []string
```

Rules for `Render`:
1. If `strings.TrimSpace(source) == ""`, return nil, as `RenderMarkdown` does.
2. Reset (`doneRaw = 0`, `done = nil`) when `width` changed or `source` does not start with `doneSrc`.
3. If `source` has a link reference definition (`(?m)^ {0,3}\[[^\]\n]+\]:`), return `RenderMarkdown(source, width)` and reset. Definitions apply to the whole document.
4. Expand tabs in `tail := source[doneRaw:]` (the tail starts at a line start), parse it, and walk the top-level children. Render each child except the last with `renderNode` and append its lines to `done`. Move `doneRaw` to the start of the last child's line. The child's `Pos()` is in the expanded text, so scan back to its line start, count the `\n` before it, and take the same line start in the raw tail.
5. Return `done` plus the lines of the rest of the tail, with trailing blank lines removed, as `RenderMarkdown` does.

`renderEntry` for `KindAssistant` creates `e.md` on first use and calls `e.md.Render(e.Text, contentW)`. The other markdown paths are unchanged.

- [ ] **Step 1: Write the fixture and tests.** The fixture (about 3 KB) has: ATX and setext headings; paragraphs; a loose ordered list split by blank lines; a nested list; a Go fenced block with tab indentation; a fence that is still open at some cut points; a table whose delimiter row comes after its header; a blockquote; a thematic break; an HTML block; and a line of CJK text.

```go
func TestMdStreamMatchesFullRender(t *testing.T) {
	// for width in {40, 80}: one mdStream; for every rune boundary i of the fixture:
	// slices.Equal(s.Render(src[:i], w), RenderMarkdown(src[:i], w)) must hold (Review Focus 4)
}
func TestMdStreamRandomChunks(t *testing.T)       // same check with chunk sizes from rand.New(rand.NewPCG(1, 2)), 1 to 64 bytes
func TestMdStreamRefDefinition(t *testing.T)      // "[a][x]\n\ntext\n\n[x]: https://example.com\n" at each cut equals RenderMarkdown
func TestMdStreamWidthChangeResets(t *testing.T)  // render at 80, then at 40 -> equals RenderMarkdown(src, 40)
func TestMdStreamTextReplaced(t *testing.T)       // render "a\n\nb\n\nc", then "x\n\ny" -> equals RenderMarkdown("x\n\ny", w)
func BenchmarkStreamingRender(b *testing.B)       // fixture repeated to 30 KB; sub-benchmarks "full" (RenderMarkdown) and "incremental" (one mdStream), each rendering the last 2 KB in 20-byte steps
```

- [ ] **Step 2: Run.** `go test ./gohome/internal/tui/ -run MdStream`. Expected: FAIL (`mdStream` not defined).
- [ ] **Step 3: Implement**, then run. Expected: PASS. Run `go test -bench StreamingRender -run ^$ ./gohome/internal/tui/` and keep the numbers for Task 13.
- [ ] **Step 4: Run all tui tests.** Expected: PASS, no golden diff.
- [ ] **Step 5: Commit** `perf: render streaming markdown one block at a time`.

### Task 11: A background delta keeps the last frame

**Files:**
- Modify: `gohome/internal/tui/model_agent.go` (`afterAgentEvent`, from Task 4)
- Test: `gohome/internal/tui/model_agent_test.go`

The focused view shows nothing that changes with another session's streamed text. `subagentInfo` uses tool counts, usage and stats only, and is refreshed on non-delta events. So a delta for an unfocused session sets `m.renderPending = true`, and `View` reuses `lastView`. The next non-delta message (a spinner tick, for example) clears it.

- [ ] **Step 1: Write the failing test**

```go
func TestBackgroundDeltaKeepsLastFrame(t *testing.T) {
	// main focused, child "c1" running; render once (m.View())
	// Update(AgentEventMsg{SessionID: "c1", Ev: agent.Event{Kind: agent.EventTokenDelta, TextDelta: "x"}})
	// m.renderPending == true; child timeline's last entry Text == "x"
	// Update(spinnerTickMsg{}) -> m.renderPending == false
}
func TestFocusedDeltaStillRedraws(t *testing.T) // renderThrottleMs = 0; focused delta -> View content contains the text
```

- [ ] **Step 2: Run.** Expected: `TestBackgroundDeltaKeepsLastFrame` FAILS.
- [ ] **Step 3: Implement**, then run all tui tests. Expected: PASS, no golden diff.
- [ ] **Step 4: Commit** `perf: background deltas reuse the last frame`.

### Task 12: `Frontend` merges deltas

**Files:**
- Modify: `gohome/internal/tui/frontend.go`
- Test: `gohome/internal/tui/frontend_test.go`

**Interfaces:**
- Produces:

```go
// deltaFlushInterval is how long token and thinking deltas wait in Frontend
// before they go to the TUI as one message.
const deltaFlushInterval = 16 * time.Millisecond

// New Frontend fields:
//   sendMu     sync.Mutex      // held while sending, so messages keep their order
//   mu         sync.Mutex      // guards pending and flushArmed
//   pending    []AgentEventMsg
//   flushArmed bool

func (f *Frontend) Emit(sessionID string, ev agent.Event) // delta: merge into pending under mu, arm time.AfterFunc(deltaFlushInterval, f.flush) if not armed, return. Other events: f.send(...)
func (f *Frontend) send(msg tea.Msg)                       // under sendMu: send the pending deltas in order, then msg
func (f *Frontend) flush()                                 // under sendMu: send the pending deltas
func mergeDelta(pending []AgentEventMsg, msg AgentEventMsg) []AgentEventMsg // joins TextDelta or ThinkingDelta into the last message when SessionID and Kind match; otherwise appends
```

`RequestApproval` uses `f.send`. The new `Emit` comment says: deltas are merged and sent every 16 ms, so they do not wait for the TUI. Any other event first sends the waiting deltas, then waits until the TUI takes it.

- [ ] **Step 1: Write the failing tests** (spy model as in the existing `frontend_test.go`, run with `-race`)

```go
func TestMergeDelta(t *testing.T)                       // table: same session and kind joins; other kind or session appends
func TestEmitMergesDeltas(t *testing.T)                 // 100 token deltas "a", then TurnDone: the spy gets fewer than 100 deltas, the joined text == 100 "a", TurnDone last
func TestEmitFlushesLoneDelta(t *testing.T)             // one delta and nothing else: the spy gets it within 200 ms
func TestEmitKeepsOrderAcrossSessions(t *testing.T)     // A, B, A deltas -> three messages in that order
func TestApprovalComesAfterEarlierDeltas(t *testing.T)  // delta "x", then RequestApproval in a goroutine: the spy sees the delta before ApprovalReqMsg (Review Focus 5)
func TestDeltaEmitDoesNotBlock(t *testing.T)            // spy Update blocks on a channel; 1000 delta Emits return within 1 s
func TestEmitAfterQuit(t *testing.T)                    // p.Quit(), wait for Run to end, Emit deltas and TurnDone: returns, no panic (Review Focus 5)
```

- [ ] **Step 2: Run.** `go test -race ./gohome/internal/tui/ -run 'Emit|MergeDelta|Approval'`. Expected: FAIL.
- [ ] **Step 3: Implement**, then run with `-race -count=20` for these tests. Expected: PASS every time.
- [ ] **Step 4: Commit** `perf: Frontend merges stream deltas`.

### Task 13: Part C docs, numbers and live test

**Files:**
- Create: `docs/reviews/<test date>-perf-streaming-render-live-test.md` (benchmarks before and after from Tasks 9 and 10, live test results)
- Modify: `docs/FOLLOWUP_TASKS.md` (remove 56 and 98), `docs/TODO`

- [ ] **Step 1: Run the `gohome-full-test` skill** on the local endpoint. Ask for a long reply (more than 20 KB with code blocks and a table) in the main view and in a subagent view, and watch for flicker, lost text or a stuck frame.
- [ ] **Step 2: Write the review file with the benchmark numbers, update the docs, and commit** `docs: streaming render numbers and live test`.
