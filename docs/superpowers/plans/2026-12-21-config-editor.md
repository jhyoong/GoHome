# In-TUI Config Editor and Live Settings Reload Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the read-only `/config` overlay with a field-by-field editor for the global and project settings files, and apply saved settings without a restart where that is safe.

**Architecture:** A field table in `internal/config` describes every setting (path, kind, default, live or restart, checks). A new `SettingsEditor` modal in `internal/tui` edits each file as a raw JSON object (`config.ReadObject`), so "unset" means "key absent" and unknown keys survive. On save it checks both objects together, writes them with `config.WriteObject`, then calls a new `ReloadSettings` slash callback in `cmd/gohome/tui.go` that reloads settings, rebuilds the active client when needed and reports the restart-only changes.

**Tech Stack:** Go 1.26, Bubble Tea v2 (`charm.land/bubbletea/v2`), lipgloss v2, golden snapshots (`charmbracelet/x/exp/golden`).

**Spec:** `docs/superpowers/specs/2026-12-21-config-editor-design.md` (read it first; the screens in it are the target output).

## Global Constraints

- One file at a time: tabs `Global` and `Project`, switched with Tab. Grey = not set in this file; grey rows show the inherited value and `(global)` or `(default)`.
- Footer line 1: key/action pairs, key bold, action dim, ` │ ` between pairs; pairs wrap whole. Footer line 2, always: `⟳ applies after restart │ grey = not set in this file │ ● unsaved`.
- Main footer pairs: `↑↓ move │ Tab switch file │ Enter edit │ Del unset │ Ctrl+S save │ Esc close`. Edit mode: `Enter accept │ Esc cancel edit`. Model screen: `↑↓ move │ Enter edit │ Del unset │ n rename │ x delete config │ Esc back`. When an external row is selected, add `Ctrl+E edit in $EDITOR`.
- Restart-only (`⟳`): `shellTimeoutMs`, `maxShellTimeoutMs`, `shellAllowCdOutsideProject`, `autoCompact*`, `webSearch.*`, `autoMode.*`, `systemPrompt`, `skills.*`. Everything else is live.
- Lists, maps and long text (`modelConfig.<name>.headers`, `skills.disabled`, `systemPrompt`, `autoCompactPrompt`) are "external": shown as a one-line summary, edited only through Ctrl+E (or Enter on the row), Del still unsets.
- Never write a file that would not load: both objects are checked together before writing; on failure nothing is written.
- Saved files are JSON at the same paths via `config.WriteObject`; unknown keys are kept.
- Warnings (`⚠`) never block: `apiKeyEnv` names an unset variable; `contextWindow` below 128000.
- Wording rules (AGENTS.md / ADR style): plain, short sentences.
- After any change to `/config` decision paths: update `gohome/internal/tui/flowchart_nodes_app_test.go`, then `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart` and `go test ./gohome/internal/tui/ -run TestSnapshots -update`.

## Review Focus

1. **Untouched keys survive a save.** A file with an unknown key (`"futureKey": {"a": 1}`) and a hand-set value the user never edited must come back byte-equivalent in value after an unrelated edit and save. Test in Task 6.
2. **Secrets never render.** A literal `apiKey` must not appear in any row, in edit mode, or in the save dialog. Test in Task 4 and Task 6.
3. **Esc layering.** Esc in edit mode cancels only the edit; Esc on the model screen goes back; Esc on the main screen with no pending edits closes at once, with edits opens the save dialog. Test in Task 4.
4. **Missing files.** No project file (and no `.gohome/` folder): the Project tab shows everything grey and a save creates the folder and file. No global file: same for Global. Test in Task 6.
5. **Small terminals.** With `maxH` smaller than the list, the selected row stays visible while moving with ↑↓, and the footer pairs wrap whole at width 40. Test in Task 3.

---

### Task 1: Raw-object helpers and combined checks in `config`

**Files:**
- Create: `gohome/internal/config/objects.go`
- Test: `gohome/internal/config/objects_test.go`

**Interfaces:**
- Produces:
  - `func Lookup(obj map[string]json.RawMessage, path []string) (json.RawMessage, bool)`: the value at a nested path; false when missing, `null`, or a parent is not an object.
  - `func SetValue(obj map[string]json.RawMessage, path []string, v json.RawMessage)`: sets the value, creating parent objects; mutates `obj`.
  - `func DeleteValue(obj map[string]json.RawMessage, path []string)`: removes the key, then removes parent objects left empty (but never a `modelConfig.<name>` entry; deleting a whole entry is a delete of path `{"modelConfig", name}`).
  - `func CloneObject(obj map[string]json.RawMessage) map[string]json.RawMessage`: deep copy (export the existing `cloneObject` in `repair.go` rather than writing a second one).
  - `func Decode(global, project map[string]json.RawMessage) (Settings, error)`: merges with `mergeObjects` and unmarshals, starting from `Settings{AutoCompact: true}` like `merge`; no `validate`.
  - `func CheckObjects(global, project map[string]json.RawMessage) (Settings, error)`: merge + `validate(true)` + `CheckModel(s, s.DefaultModel)`. Errors name "the global settings" / "the project settings".

- [ ] **Step 1: Write the failing tests**

`TestLookupSetDelete`: on `{"autoMode":{"timeoutMs":5}}`, `Lookup(.., {"autoMode","timeoutMs"})` gives `5`; `SetValue` of `{"retry","baseMs"}` to `100` creates `{"retry":{"baseMs":100}}`; `DeleteValue` of `{"autoMode","timeoutMs"}` leaves no `autoMode` key; `DeleteValue` of `{"modelConfig","a","maxTokens"}` on an entry with only `maxTokens` leaves `"a": {}`.
`TestDecodeNoValidate`: a model with no `contextWindow` decodes without error; `CheckObjects` on the same objects returns an error containing `contextWindow is required`.
`TestCheckObjectsProjectOverride`: global has model `a` (full), project sets `{"modelConfig":{"a":{"maxTokens":4096}},"defaultModel":"a"}`; `CheckObjects` succeeds and `s.ModelConfig["a"].MaxTokens == 4096`.
`TestCheckObjectsMissingDefault`: `defaultModel: "nope"` with one model returns an error containing `"nope" not found`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./gohome/internal/config/ -run 'TestLookupSetDelete|TestDecodeNoValidate|TestCheckObjects'`
Expected: FAIL, undefined functions.

- [ ] **Step 3: Implement the six functions in `objects.go`** (move `cloneObject` to `CloneObject` and update its callers in `repair.go`)

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./gohome/internal/config/`
Expected: PASS (including existing tests).

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/config/objects.go gohome/internal/config/objects_test.go gohome/internal/config/repair.go
git commit -m "feat(config): raw object helpers and combined settings check"
```

---

### Task 2: The field table

**Files:**
- Create: `gohome/internal/config/fields.go`
- Test: `gohome/internal/config/fields_test.go`

**Interfaces:**
- Consumes: `Lookup`, `Decode` (Task 1).
- Produces:

```go
type FieldKind int
const (
    FieldInt FieldKind = iota // JSON number, whole
    FieldFloat                // JSON number
    FieldText
    FieldBool
    FieldChoice               // Choices; ←→ cycles
    FieldSecret               // masked text
    FieldModelRef             // a model config name; ←→ cycles merged names
    FieldColor                // preset or hex; ←→ cycles Choices (style preset names)
    FieldExternal             // list, map or long text; edited in $EDITOR
)

type Field struct {
    Path    []string   // top-level fields: from the settings root; model fields: inside modelConfig.<name>
    Label   string     // shown name, e.g. "shellTimeoutMs", "retry.baseMs"
    Group   string     // heading, e.g. "SHELL"
    Kind    FieldKind
    Choices []string
    Default string     // shown when nothing sets it, e.g. "120000", "off", "none"
    Restart bool
    Wires   []Wire     // model fields only; nil = both wires
    // Check runs on the parsed value with the merged settings (pending
    // value applied). nil error = valid.
    Check   func(v json.RawMessage, s Settings) error
    // Warn returns a non-blocking warning, or "".
    Warn    func(v json.RawMessage, s Settings, env func(string) string) string
    // Applies reports whether the field has any effect given s, and why not.
    Applies func(s Settings, model string) (ok bool, why string)
}

func SettingsFields() []Field
func ModelFields() []Field
func (f Field) Parse(input string) (json.RawMessage, error)   // kind parsing only
func (f Field) Format(v json.RawMessage) string               // display; FieldSecret → "••••••", FieldExternal → summary
func RestartChanges(old, new Settings) []string               // Labels of Restart fields whose merged value differs
```

Table contents (order = display order; groups in this order: GENERAL, SHELL, CONTEXT, COMPACTION, RETRY, AUTO MODE, WEB SEARCH, THEME, SYSTEM PROMPT, SKILLS):

| Label | Kind | Default | Restart | Check / Applies |
|---|---|---|---|---|
| defaultModel | ModelRef | none | no | must exist in merged models |
| cacheSudoPassword | Bool | off | no | |
| shellTimeoutMs, maxShellTimeoutMs | Int | 120000, 600000 | yes | ≥ 1 |
| shellAllowCdOutsideProject | Bool | off | yes | |
| contextWarnPct, contextCritPct | Float | 0.80, 0.95 | no | 0 < v ≤ 1; warn < crit (message `must be below contextCritPct (0.90)` / `must be above contextWarnPct (0.80)`) |
| renderThrottleMs | Int | 16 | no | ≥ 0 |
| autoCompact | Bool | on | yes | |
| autoCompactMode | Choice percentage, leftover | percentage | yes | applies when autoCompact on |
| autoCompactPct | Float | 0.80 | yes | 0 < v < 1; applies in percentage mode (`only used in percentage mode`) |
| autoCompactLeftover | Int | 32000 | yes | ≥ 1; applies in leftover mode (`only used in leftover mode`) |
| autoCompactPrompt | External | default | yes | |
| retry.mode | Choice exponential, fixed | exponential | no | |
| retry.maxRetries | Int | 3 | no | ≥ -1 |
| retry.baseMs | Int | 250 | no | ≥ 1 |
| retry.maxDelayMs | Int | 30000 | no | ≥ retry.baseMs; applies in exponential mode |
| autoMode.model | ModelRef | active model | yes | must exist |
| autoMode.maxClassifierRetries | Int | 1 | yes | ≥ 0 |
| autoMode.maxTokens | Int | 512 | yes | ≥ 0 |
| autoMode.timeoutMs | Int | 30000 | yes | ≥ 0 |
| webSearch.backend | Choice searxng | off | yes | |
| webSearch.baseURL | Text | none | yes | `WebSearchConfig.Validate`; applies when backend set |
| webSearch.maxResults, webSearch.fetchMaxBytes | Int | 5, 50000 | yes | ≥ 0; applies when backend set |
| theme.selection, theme.inlineCodeHighlights | Color (choices: sorted `style.Presets` names — pass them in from tui, see Task 4) | navy, gray | no | `style.ParseColor` (checked in tui; config keeps Check nil to avoid importing tui/style) |
| systemPrompt | External | defaults | yes | |
| skills.enabled, skills.reattachOnCompact | Bool | on, off | yes | |
| skills.disabled | External | none | yes | |

Model fields (groups CONNECTION, OUTPUT, THINKING, ADVANCED):

| Label | Kind | Wires | Check |
|---|---|---|---|
| wire | Choice anthropic, openai | both | |
| baseURL | Text | both | parses as http(s) URL with host |
| apiKey | Secret | both | |
| apiKeyEnv | Text | both | Warn `not set in this environment` when env(v) == "" |
| modelName | Text | both | non-empty |
| contextWindow | Int | both | ≥ 1; Warn `below 128k (ADR-025)` when < 128000 |
| maxTokens | Int | both | ≥ 0 |
| maxTokensField | Choice max_tokens, max_completion_tokens | openai | |
| thinking | Choice off, adaptive, budget | both | |
| thinkingBudget | Int | anthropic | `ResolveThinking` on the merged entry; applies when thinking = budget |
| reasoningEffort | Choice low, medium, high | both | |
| promptCache | Bool | anthropic | |
| chatTemplateEnableThinking | Bool | openai | |
| headers | External | both | |
| retry.mode / maxRetries / baseMs / maxDelayMs | as global retry, Default "inherits" | both | |
| headerTimeoutMs, idleTimeoutMs | Int, Default 300000 | both | ≥ 0 |

- [ ] **Step 1: Write the failing tests**

`TestFieldTableCoversSettings`: walk `Settings` and `ModelConfig` by reflection over `json` tags, descending into struct and pointer-to-struct fields (stop at `map`, slice, `SystemPromptConfig`, and `ModelConfig` map); every leaf JSON path must have exactly one Field (`modelConfig` itself excluded from `SettingsFields`). Fails listing missing paths.
`TestFieldParse`: `FieldInt.Parse("12a")` errors; `FieldFloat.Parse("0.75")` → `0.75`; `FieldBool.Parse("on")` → `true`; `FieldChoice` with an unknown value errors.
`TestFieldChecks`: contextWarnPct `0.95` with crit `0.90` → error text `must be below contextCritPct (0.90)`; retry.maxDelayMs `100` with baseMs `250` errors; thinkingBudget `500` on anthropic errors with `below the minimum of 1024`.
`TestFieldWarn`: apiKeyEnv `LOCAL_KEY` with env returning "" → `not set in this environment`; contextWindow `32768` → warning containing `128k`.
`TestApplies`: autoCompactLeftover not applicable in percentage mode, why = `only used in leftover mode`.
`TestRestartChanges`: old/new differing in `ShellTimeoutMs` and `ContextWarnPct` → `["shellTimeoutMs"]`.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./gohome/internal/config/ -run 'TestField|TestApplies|TestRestartChanges'`
Expected: FAIL, undefined.

- [ ] **Step 3: Implement `fields.go`**

`RestartChanges` marshals both `Settings` to objects and compares `Lookup` per Restart field. `Format` for External: `systemPrompt` uses the same summary as today's `systemPromptSummary` (move that function from `tui/config_overlay.go` to `config` as `SystemPromptSummary(*SystemPromptConfig) string`); `headers` → `N set`; `skills.disabled` → `N disabled`; `autoCompactPrompt` → first 30 runes + `…`.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./gohome/internal/config/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/config/fields.go gohome/internal/config/fields_test.go
git commit -m "feat(config): field table for the settings editor"
```

---

### Task 3: SettingsEditor main screen: rows, tabs, navigation, render

**Files:**
- Create: `gohome/internal/tui/settings_editor.go` (state, input), `gohome/internal/tui/settings_editor_render.go` (rows, footer)
- Test: `gohome/internal/tui/settings_editor_test.go`

**Interfaces:**
- Consumes: `config.SettingsFields`, `config.Lookup`, `config.Decode`, `Field.Format` (Tasks 1-2).
- Produces:

```go
type ConfigFiles struct {
    GlobalPath, ProjectPath string
    Global, Project         map[string]json.RawMessage // nil when the file failed to read
    GlobalErr, ProjectErr   error                      // read/parse error: tab shows it, only Ctrl+E works
    ProjectSkipped          error                      // project file skipped at startup: banner, still editable
}

type SettingsEditorOptions struct {
    OnClose    func()
    OnSaved    func() tea.Cmd          // after a successful write (Task 6)
    OnWizard   func()
    OnExternal func(path string) tea.Cmd // Ctrl+E (Task 6)
    Env        func(string) string     // nil → os.Getenv
    ThemeChoices []string              // sorted style.Presets names
}

func NewSettingsEditor(files ConfigFiles, opts SettingsEditorOptions) *SettingsEditor
func (e *SettingsEditor) Render(width int) []string
func (e *SettingsEditor) HandleInput(msg tea.KeyPressMsg) tea.Cmd
func (e *SettingsEditor) HandlePaste(text string)
func (e *SettingsEditor) SetMaxH(h int)
```

Internal state the later tasks extend: `tab int` (0 global, 1 project), `objs [2]map[string]json.RawMessage` (pending), `orig [2]map[string]json.RawMessage` (as read), `cursor int`, `scroll int`, `screen` (main | model | save), `model string` (open model name).

Row source per tab: value in this tab's object → bright; else for Project, value in Global → grey `(global)`; else grey `(default)` with `Field.Default`. Model rows on main: `name  wire · modelName` and `★ default` for the merged `defaultModel`; on Project, a model the project doesn't touch is grey `(global)`, a partly overridden one shows `N fields overridden`. Then `+ Add model config`, then the settings groups, then a `Run setup wizard` action row. A row whose value differs from `orig` shows `●`; a tab with any pending difference shows `●` after its name. `⟳` at the right of Restart rows and on a heading whose fields are all Restart.

Header: `Configuration   [ Global ]  Project            <path>` (active tab reverse-video). Grey uses `lipgloss.Color("8")` as elsewhere in the TUI.

- [ ] **Step 1: Write the failing tests** (use `tuitest.NoColor` on rendered lines; temp dirs not needed yet)

`TestSettingsEditorGreyRows`: global `{"shellTimeoutMs": 60000}`, project nil-object `{}`; on Global, the shellTimeoutMs row contains `60000` and not `(default)`; maxShellTimeoutMs row contains `600000` and `(default)`; after Tab, shellTimeoutMs row contains `(global)`.
`TestSettingsEditorRestartMarker`: the shellTimeoutMs row ends with `⟳`; the contextWarnPct row does not.
`TestSettingsEditorFooter`: last two lines equal `↑↓ move │ Tab switch file │ Enter edit │ Del unset │ Ctrl+S save │ Esc close` and `⟳ applies after restart │ grey = not set in this file │ ● unsaved` at width 100.
`TestSettingsEditorFooterWraps` (Review Focus 5): at width 40 no footer line splits a pair (every line's pairs are whole items from the list) and no line is wider than 40.
`TestSettingsEditorScrollKeepsSelection` (Review Focus 5): `SetMaxH(10)`, press Down 25 times; the rendered output contains the `▸` row.
`TestSettingsEditorFileError`: `GlobalErr` set → Global tab shows the error text and `Ctrl+E` hint; Down does nothing.
`TestSettingsEditorSkippedBanner`: `ProjectSkipped` set → Project tab shows `⟳ This file was skipped at startup (` … `). Fixes apply after restart.`

- [ ] **Step 2: Run to verify failure**

Run: `go test ./gohome/internal/tui/ -run TestSettingsEditor`
Expected: FAIL, undefined.

- [ ] **Step 3: Implement** the type, row building, ↑↓ / PgUp / PgDn / Tab / Esc (close when nothing pending), and rendering. Footer wrapping: greedy, joining pairs with ` │ ` while they fit.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./gohome/internal/tui/ -run TestSettingsEditor`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/tui/settings_editor*.go
git commit -m "feat(tui): settings editor main screen"
```

---

### Task 4: Editing fields: inline input, toggles, choices, unset, validation

**Files:**
- Modify: `gohome/internal/tui/settings_editor.go`, `gohome/internal/tui/settings_editor_render.go`
- Create: `gohome/internal/tui/settings_editor_edit.go`
- Test: `gohome/internal/tui/settings_editor_edit_test.go`

**Interfaces:**
- Consumes: `Field.Parse/Check/Warn/Applies`, `config.Decode`, `config.SetValue/DeleteValue` (Tasks 1-2).
- Produces: `func (e *SettingsEditor) pending(tab int) map[string]json.RawMessage` used by Task 6, and the per-row error/warning state.

Rules (from the spec):
- Enter on Int/Float/Text/Secret opens an inline input; a grey row starts with the inherited value (Secret starts empty, placeholder `type to replace`). Every keystroke runs Parse + Check against `Decode(pending objects with the candidate applied)`; the error shows on the line under the row as `✗ <message>`; Enter is refused while there is an error; Esc cancels the edit only.
- Enter on Bool toggles (a grey Bool becomes set to the opposite of its inherited value).
- Choice / ModelRef / Color: Enter enters edit mode where ←→ cycles (ModelRef cycles sorted merged model names), Enter accepts, Esc cancels. Color also accepts typed text, checked with `style.ParseColor`.
- Del removes the key from this tab's object (`DeleteValue`).
- Not-applicable rows show `—  <why>` in place of the value, still editable.
- Warnings show as `⚠ <text>` at the end of the row, any time (not only in edit mode).
- Footer in edit mode: `Enter accept │ Esc cancel edit`.
- Esc on the main screen with pending edits opens the save screen (Task 6 renders it; here, set `screen = save` and test the state).

- [ ] **Step 1: Write the failing tests**

`TestEditIntValidation`: Enter on contextWarnPct with crit 0.90, type `0.95`; row below shows `✗ must be below contextCritPct (0.90)`; Enter keeps edit mode; Backspace×2 then `75` and Enter → object has `contextWarnPct: 0.75` and the row shows `●`.
`TestEditGreyStartsWithInherited`: on Project, Enter on shellTimeoutMs (global 60000) shows input `60000`.
`TestEditBoolToggle`: Enter on autoCompact (unset, default on) → object has `autoCompact: false`.
`TestEditChoiceCycles`: Enter on autoCompactMode, Right, Enter → `"leftover"`.
`TestDelUnsets`: Del on a set shellTimeoutMs removes the key; row turns `(default)`.
`TestNotApplicable`: autoCompactLeftover row shows `— only used in leftover mode`.
`TestEscLayers` (Review Focus 3): Enter on a field then Esc → still open, no edit mode; Esc with nothing pending calls OnClose; after one change, Esc sets the save screen and does not call OnClose.
`TestSecretNeverRendered` (Review Focus 2): model `a` with `apiKey: "sk-secret"`; no line of the main screen contains `sk-secret` (the model screen is covered in Task 5).

- [ ] **Step 2: Run to verify failure**

Run: `go test ./gohome/internal/tui/ -run 'TestEdit|TestDelUnsets|TestNotApplicable|TestEscLayers|TestSecretNeverRendered'`
Expected: FAIL.

- [ ] **Step 3: Implement** edit mode in `settings_editor_edit.go`. Reuse the editor's text-input approach from `config_wizard.go`'s typed input (`openInput`) rather than a new text widget if it fits; otherwise a minimal `[]rune` + cursor input.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./gohome/internal/tui/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/tui/settings_editor*.go
git commit -m "feat(tui): edit, unset and validate fields in the settings editor"
```

---

### Task 5: Model config screen, add, rename, delete, wire change

**Files:**
- Create: `gohome/internal/tui/settings_editor_model.go`
- Modify: `gohome/internal/tui/settings_editor.go`, `settings_editor_render.go`
- Test: `gohome/internal/tui/settings_editor_model_test.go`

**Interfaces:**
- Consumes: `config.ModelFields`, editing from Task 4 (model rows use the same edit mode with paths prefixed `{"modelConfig", name}`).

Rules:
- Enter on a model row opens `Configuration › <Tab> › Models › <name>` with groups CONNECTION, OUTPUT, THINKING, ADVANCED; only fields whose `Wires` include the entry's merged wire are listed. Esc goes back.
- `+ Add model config`: an inline name input (non-empty, not an existing name in this tab, no `.`); then the model screen for an empty entry `{}` in this tab. Rows `wire`, `baseURL`, `modelName`, `contextWindow` show `required` while unset in the merged view; the main-screen model row shows `incomplete`.
- `n` rename: only for an entry in this tab's own object; renames the key and, in the same object, `defaultModel` / `autoMode.model` values equal to the old name.
- `x` delete: asks `Delete <name> from this file? y/n`. On Global, removes the entry. On Project, removes the project's entry (whole project-only model, or just the overrides). Not offered (no footer pair, key ignored) when this tab has no entry for the model.
- Del on a model row does nothing.
- Changing `wire` deletes this tab's keys for that entry whose Field `Wires` exclude the new wire, and records them as `removed` for the save dialog (Task 6).

- [ ] **Step 1: Write the failing tests**

`TestModelScreenWireFields`: openai entry → rows include `maxTokensField`, `chatTemplateEnableThinking`, not `thinkingBudget`, `promptCache`.
`TestAddModelRequired`: add `new`; model screen shows `required` on the four fields; main row shows `incomplete`.
`TestRenameUpdatesRefs`: global `defaultModel: "a"`; rename `a` → `b`; object has `modelConfig.b`, no `modelConfig.a`, `defaultModel: "b"`.
`TestDeleteProjectOverride`: global has `a`; project has `{"modelConfig":{"a":{"maxTokens":1}}}`; on Project, `x`, `y` → project object has no `modelConfig.a`; global unchanged.
`TestDeleteNotOfferedForUntouched`: on Project with no project entry for `a`, `x` does nothing and the footer has no `x delete config`.
`TestWireChangeRemovesKeys`: openai entry with `chatTemplateEnableThinking: true`; set wire to anthropic → key gone, and `e.removed` lists `modelConfig.a.chatTemplateEnableThinking`.
`TestModelScreenSecretMasked` (Review Focus 2): apiKey row shows `••••••`, edit mode input is empty.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./gohome/internal/tui/ -run 'TestModelScreen|TestAddModel|TestRename|TestDelete|TestWireChange'`
Expected: FAIL.

- [ ] **Step 3: Implement** in `settings_editor_model.go`.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./gohome/internal/tui/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/tui/settings_editor*.go
git commit -m "feat(tui): model config screen in the settings editor"
```

---

### Task 6: Save dialog, writing, external rows and Ctrl+E

**Files:**
- Create: `gohome/internal/tui/settings_editor_save.go`
- Modify: `gohome/internal/tui/settings_editor.go`, `settings_editor_render.go`
- Test: `gohome/internal/tui/settings_editor_save_test.go`

**Interfaces:**
- Consumes: `config.CheckObjects`, `config.WriteObject`, `opts.OnSaved`, `opts.OnExternal`.
- Produces: `type ConfigSavedMsg struct{}` is not needed; `OnSaved` returns the follow-up command.

Rules:
- Ctrl+S, or Esc with pending edits, shows the save screen: per changed file, a header with its path, then one line per changed path `label  old → new` (`(unset)` for absent; secrets as `••••••`; removed-by-wire-change keys as `label  old → (removed)`), then `Applies now: …` and `After restart: …` (Restart fields; model fields are live), then the buttons `Save   Discard changes   Keep editing` chosen with ←→ / Enter.
- Save: `config.CheckObjects(pending global, pending project)`. On error, stay on the save screen and show `✗ <error>`; write nothing. On success, `WriteObject` each changed file (global first), set `orig = pending`, call `OnSaved()` and close via `OnClose`.
- Discard: reset pending to `orig`, close. Keep editing: back to the main screen.
- External rows: Enter or Ctrl+E calls `OnExternal(path of the current tab)`. If there are pending edits, first ask `Discard unsaved changes and open $EDITOR? y/n`.
- Ctrl+E is also active on a tab with a file error.

- [ ] **Step 1: Write the failing tests** (temp dir files)

`TestSaveWritesBothFiles`: edit one global and one project field, Ctrl+S, Enter on Save → both files on disk contain the new values; OnSaved called once.
`TestSaveRefusesInvalid`: add model `n` with only `wire` set, Ctrl+S, Save → screen shows `✗` and `contextWindow is required`; files unchanged on disk (compare bytes).
`TestSaveKeepsUnknownKeys` (Review Focus 1): global file `{"futureKey":{"a":1},"shellTimeoutMs":60000,"modelConfig":{...valid...},"defaultModel":"a"}`; edit contextWarnPct; save → re-read object: `futureKey` equals `{"a":1}` and `shellTimeoutMs` equals `60000`.
`TestSaveCreatesProjectFile` (Review Focus 4): project path under a non-existent `.gohome` dir; set one project field; save → file exists.
`TestSaveDialogSplit`: change shellTimeoutMs and contextWarnPct → dialog shows `Applies now: contextWarnPct` and `After restart: shellTimeoutMs`.
`TestSaveDialogMasksSecret` (Review Focus 2): change apiKey → dialog line shows `•`, not the value.
`TestExternalRowOpensEditor`: Enter on systemPrompt row calls OnExternal with the current tab's path.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./gohome/internal/tui/ -run 'TestSave|TestExternalRow'`
Expected: FAIL.

- [ ] **Step 3: Implement** `settings_editor_save.go`.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./gohome/internal/tui/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/tui/settings_editor*.go
git commit -m "feat(tui): save dialog and external edits in the settings editor"
```

---

### Task 7: Wire it in: `/config`, `ReloadSettings`, remove the old overlay

**Files:**
- Modify: `gohome/internal/tui/slash.go`, `gohome/internal/tui/model_slash.go`, `gohome/internal/tui/model.go` (`ConfigEditMsg` case), `gohome/internal/tui/config_editor.go`
- Delete: `gohome/internal/tui/config_overlay.go`, `gohome/internal/tui/config_overlay_test.go`; `config.LoadAnnotated` / `AnnotatedSettings` if nothing else uses them (grep first)
- Modify: `gohome/cmd/gohome/tui.go`
- Test: `gohome/cmd/gohome/reload_test.go`, `gohome/internal/tui/settings_editor_slash_test.go`

**Interfaces:**
- Consumes: `NewSettingsEditor`, `ConfigFiles` (Task 3), `config.RestartChanges` (Task 2), `activateModel` (`cmd/gohome/app.go`).
- Produces (in `tui/slash.go`):

```go
type ActiveModel struct{ ConfigName, ModelName string; ContextWindow int }
type Reloaded struct {
    Settings config.Settings // with defaults
    Restart  []string        // changed restart-only labels
    Model    *ActiveModel    // set when the active model's client was rebuilt
    Notice   string          // e.g. active model removed
}
// in SlashCallbacks:
OpenConfig     func() (ConfigFiles, error)
ReloadSettings func() (Reloaded, error)
```

- `cmd/gohome/tui.go`: `func reloadSettings(state *agent.SessionState, old config.Settings, globalPath, projectPath string, activate func(string) (config.ModelConfig, error)) (tui.Reloaded, config.Settings, error)` as a plain function so it is testable. Steps: `config.Load` → `WithDefaults()`; `Restart = config.RestartChanges(old, new)`; active name = `state` model config name; if it is missing from new → `Notice = "Active model \"<name>\" was removed from settings; pick another with /model."`, no rebuild; else if `new.ModelConfig[name] != old.ModelConfig[name]` (compare by JSON) or `new.Retry` differs → `activate(name)` and set `Model`. The callback assigns the result to the `settings` variable that `activate` closes over. `projectPath` stays `a.projectPath` (empty when skipped).
- TUI side after `OnSaved`: call `ReloadSettings`; `m.SetSettings(r.Settings)` but keep `m.settings.DefaultModel` when that model still exists; `m.SetTheme(r.Settings.Theme)`; `SetActiveModel` from `r.Model`; notice `Settings saved and applied.` or `Settings saved. After restart: a, b.`; append `r.Notice` if set. Errors → notice `Settings saved, but reload failed: <err>`.
- `ConfigEditMsg` (Ctrl+E return, and old path): call the same reload instead of `"Config saved. Restart gohome to apply changes."`.
- Wizard from `/config`: `OnWizard` opens the existing `NewConfigWizard` exactly as `openConfigOverlayWith` does today; its `onSave` calls the same reload instead of the restart status.
- Ctrl+E return (`ConfigEditMsg` without error): reload, then reopen the settings editor on the same tab (fresh `OpenConfig`), so hand edits show at once.
- `OpenConfig` builds `ConfigFiles` with `config.ReadObject` for both paths; `ProjectSkipped = a.projectErr`; `ProjectPath = config.DefaultProjectPath(a.cwd)`.

- [ ] **Step 1: Write the failing tests**

`TestReloadAppliesModelChange` (`cmd/gohome`): temp global file with model `a` maxTokens 1000, state active on `a`; rewrite file with maxTokens 2000; `reloadSettings` → `Model != nil`, state's model settings `MaxTokens == 2000`, `Restart` empty.
`TestReloadRestartList`: change `shellTimeoutMs` → `Restart == ["shellTimeoutMs"]`, `Model == nil`.
`TestReloadActiveRemoved`: remove `a`, add `b` → `Notice` contains `was removed from settings`; state client unchanged.
`TestReloadNewModelVisibleToModelCmd` (`tui`): after a reload that adds `b`, `/model` selector lists `b`.
`TestConfigSlashOpensEditor` (`tui`): `/config` with an `OpenConfig` stub makes `activeModal` a `*SettingsEditor`.
`TestReloadKeepsSessionDefault` (`tui`): `/model b` then a reload whose file default is `a` → `/model` shows `★` on `b`.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./gohome/cmd/gohome/ -run TestReload && go test ./gohome/internal/tui/ -run 'TestReload|TestConfigSlash'`
Expected: FAIL.

- [ ] **Step 3: Implement** the callbacks, `reloadSettings`, TUI wiring, and remove the old overlay.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./gohome/...`
Expected: PASS (fix the flowchart anchor failure for `ui_config` in Task 8 if it shows here; if `TestFlowchart` fails only on the missing anchor, continue to Task 8 before committing).

- [ ] **Step 5: Commit**

```bash
git add -A gohome/
git commit -m "feat: /config opens the settings editor and saved settings reload live"
```

---

### Task 8: Snapshots, flowchart, gallery, ADR, README

**Files:**
- Modify: `gohome/internal/tui/flowchart_nodes_app_test.go`, `gohome/internal/tui/tui_snapshot_test.go`, `docs/ADR.md`, `README.md`
- Regenerate: `gohome/internal/tui/testdata/*.golden`, `docs/design/gallery.html`, `docs/design/flowchart.html`

- [ ] **Step 1: Snapshot tests** — add cases in `tui_snapshot_test.go` for: main screen Global, main screen Project, edit mode with a validation error, model screen, save dialog. Use the values from the spec's mockups (models `claude` anthropic `claude-sonnet-5-5`, `local-qwen` openai `qwen3-32b`; `contextWarnPct` edit to `0.95` with crit `0.90`).

- [ ] **Step 2: Flowchart nodes** — replace `ui_config` (anchor `internal/tui.(*Model).openConfigOverlayWith`) with nodes:
  - `ui_config`: `/config: settings editor, one file at a time; grey = not set in this file`, anchor `internal/tui.NewSettingsEditor`, covers `slash:/config`, screen built from a `ConfigFiles` stub.
  - `ui_config_check`: `Edit a field: checked as you type; an invalid value cannot be accepted`, anchor `internal/config.(Field).Parse`.
  - `ui_config_save`: `Save: both files checked together; nothing written if they would not load`, anchor `internal/config.CheckObjects`.
  - `ss_reload`: `Reload after save: live settings apply, active model client rebuilt if changed, restart-only changes listed in a notice`, anchor `cmd/gohome.reloadSettings`.
  Edges: `ui_slash → ui_config → ui_config_check`, `ui_config → ui_config_save → ss_reload`. Update `st_wizard`'s label if it mentions restart.

- [ ] **Step 3: Regenerate and check**

Run: `go test ./gohome/internal/tui/ -run TestSnapshots -update && go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart && go test ./gohome/...`
Expected: PASS. Inspect the new golden files against the spec mockups.

- [ ] **Step 4: ADR-028** in `docs/ADR.md`: "`/config` edits settings in the TUI and applies them live where safe". Context (restart needed, disjointed editing), Decision (field table over raw JSON; one file at a time; grey rule; live/restart table copied from the spec; external fields via `$EDITOR`; combined check before write; reload rules incl. active-model removal and ★), Consequences. In ADR-020, change "After a `/config` save, changes apply on restart." to "After a `/config` save, settings reload (ADR-028)." and mark it superseded in part by ADR-028.

- [ ] **Step 5: README** — in the settings section, describe `/config`, the grey rule, `⟳`, and Ctrl+E for lists and long text.

- [ ] **Step 6: Final checks**

Run: `go vet ./gohome/... && golangci-lint run ./gohome/... && go test ./gohome/...`
Expected: no findings, PASS.

- [ ] **Step 7: Commit**

```bash
git add -A gohome/ docs/ADR.md docs/design README.md
git commit -m "docs: ADR-028, flowchart, gallery and snapshots for the settings editor"
```
