# Config Wizard Repair and More Steps Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A broken global settings file is backed up and repaired through the setup wizard. The wizard offers current values as "Keep current", carries over valid settings, and gains model, web search, system prompt and theme steps.

**Architecture:**
- `internal/config` gains:
  - startup checks (`CheckModel`, `DiagnoseStartup`)
  - raw object I/O
  - `LoadGlobalObject`, which checks an in-memory global object against the project file
  - `Backup`
  - `CarryOver`
- The TUI wizard is rewritten around a list of step definitions, with a path that depends on earlier choices. It takes a `WizardOptions` (output path, project path, current raw object, repair info).
- `main.go` decides between three outcomes: normal start, repair, or exit.

**Tech Stack:** Go, Bubble Tea.

**Spec:** `docs/superpowers/specs/2026-12-06-config-wizard-design.md`

## Global Constraints

- Only failures that stop startup count: the `config.Load` error, `ResolveThinking`, `ValidateMaxTokensField`, "model not found" and "no model configured". No config version number.
- The global file is tested on its own only after the merged load or checks fail.
- The backup is named `settings.json.bak-YYYYMMDD-HHMMSS`, sits in the same folder and is mode 0600. The original file is not changed until the wizard saves.
- The wizard never writes a file that fails `LoadGlobalObject(obj, projectPath)` plus `CheckModel` for the saved model.
- Keep current is the first list item, with the label `Keep current: <value>`. A literal key shows as `****` plus its last 4 characters.
- Headless with a broken global file exits 1 with the added line `run gohome without --prompt to repair it with the setup wizard`.
- The project file is never written.
- New files and folders are owner-only. Existing files keep their mode.

## Review Focus

1. A setup that loads only because of the project file (for example, `contextWindow` set only there) must not start a repair (Task 1: `TestDiagnoseProjectSuppliesField`).
2. Carry-over must not bring back a value the wizard removed. Examples: web search set to off, the reasoning effort set to "Not set", and fields of the other wire (Task 2: `TestCarryOverSkipsOwned`).
3. A global file that is not valid JSON: backup, no current values, nothing carried over, and the wizard still saves (Task 6: `TestRepairNonJSONFile`).
4. A file that has a literal API key must never show the full key in Keep current or in the summary (Task 4: `TestKeepCurrentMasksLiteralKey`).
5. Switching the wire from openai to anthropic with `chatTemplateEnableThinking` set must still save (Task 3: `TestSaveDropsOtherWireFields`).

---

### Task 1: Startup checks and diagnosis
**Files:** create `gohome/internal/config/startup.go` and `startup_test.go`

**Produces:**
- `func CheckModel(s Settings, name string) error`
  - An empty name with zero model configs returns nil (first run).
  - An empty name with some model configs returns `no model configured. Set defaultModel in ~/.gohome/settings.json or use --model.`
  - A name that is missing returns `model config %q not found. Check ~/.gohome/settings.json.`
  - Otherwise returns the `ResolveThinking` error, then the `ValidateMaxTokensField` error.
- `func DiagnoseStartup(globalPath, projectPath, modelFlag string) (Settings, bool, error)`
  - Runs the merged `Load` plus `CheckModel(s, modelFlag or s.DefaultModel)`. On success it returns `(s, false, nil)`.
  - On failure it runs `Load(globalPath, "")` plus `CheckModel(gs, gs.DefaultModel)`.
  - The bool (`globalBroken`) is true when that second check also fails. The error is always the merged error.

**Tests:**
- `TestCheckModelFirstRunOK`
- `TestCheckModelNotFound`
- `TestCheckModelBadThinking`
- `TestDiagnoseGlobalBroken`: global has a string `systemPrompt`, so the bool is true.
- `TestDiagnoseProjectBroken`: project has invalid JSON and global is fine, so the bool is false.
- `TestDiagnoseProjectSuppliesField`: the global model has no `contextWindow`, and the project sets it, so there is no error.

Commit.

### Task 2: Raw objects, backup, carry-over
**Files:** create `gohome/internal/config/repair.go` and `repair_test.go`. Move `readJSONObject`, `writeJSONObject` and `marshalNoEscape` from `tui/config_wizard.go` into this file, exported, and update their callers in tui.

**Produces:**
- `func ReadObject(path string) (map[string]json.RawMessage, error)`: the same rules as today's `readJSONObject`.
- `func WriteObject(path string, obj map[string]json.RawMessage) error`
- `func MarshalNoEscape(v any) ([]byte, error)`
- `func LoadGlobalObject(global map[string]json.RawMessage, projectPath string) (Settings, error)`: the same as `Load`, with the global layer taken from memory. Refactor `Load` to share a `loadLayers(global, project layer)` helper.
- `func Backup(path string, now time.Time) (string, error)`: copies to `path + ".bak-" + now.Format("20060102-150405")` with mode 0600, and returns the backup path.
- `func CarryOver(base, old map[string]json.RawMessage, skip func(path []string) bool, ok func(map[string]json.RawMessage) error) (map[string]json.RawMessage, []string)`
  - Goes through the keys of `old` in sorted order.
  - A path where `skip` is true is ignored.
  - If `base` has no such key, it adds old's value and keeps it only if `ok` returns nil.
  - If both values are objects, it recurses on the sub-keys. Base's values win.
  - It returns the result and the dropped paths, joined with dots.

**Tests:**
- `TestBackupCopiesOwnerOnly`
- `TestLoadGlobalObjectMergesProject`
- `TestCarryOverKeepsValid`: the old `shellTimeoutMs` is kept, and a string `systemPrompt` is dropped and listed.
- `TestCarryOverRecursesIntoEntry`: the chosen entry gets the old `headers`, and base's `baseURL` wins.
- `TestCarryOverSkipsOwned`: a skipped `webSearch` path is not added back.
- `TestCarryOverAddsOtherModelEntries`.

Commit.

### Task 3: Wizard step engine and new steps
**Files:** rewrite `gohome/internal/tui/config_wizard.go` (step list) and `config_wizard_test.go`. Add `config_wizard_save.go`.

**Produces:**
- `type WizardOptions struct { Path, ProjectPath string; Current map[string]json.RawMessage; Repair *WizardRepair }`
- `type WizardRepair struct { LoadErr error; BackupPath string }`
- `func NewConfigWizard(opts WizardOptions, onCancel func(), onSave func(path string)) *ConfigWizard`: an empty `Path` uses `~/.gohome/settings.json`.

**Step order:** each step has an ID string, and the path is computed from earlier choices.
1. `wire`
2. `baseURL`
3. `keySource`, then `keyValue` (left out when the key source is none)
4. `modelName`
5. `contextWindow`
6. `maxTokens`: "Default (16384)" or "Enter a number"
7. Wire-specific steps:
   - openai: `reasoningEffort`, then `maxTokensField`
   - anthropic: `thinking`, then `thinkingBudget` (budget mode only), `reasoningEffort`, `promptCache`
8. `configName`
9. `sudoCache`
10. `webSearch`: off or SearXNG, then `webSearchURL` (SearXNG only)
11. `systemPromptAppend`: "No extra instructions" or "Add instructions"; adding opens a text input
12. `themeSelection`
13. `themeInlineCode`
14. `confirm`
15. `denylistOffer`, then `denylistDone`

**Behaviour:**
- Header: `Setup Wizard (step N/M) · <Group>: <title>`. M counts the steps on the current path, from `wire` to `confirm`.
- Esc goes back along the path. On `wire` it cancels.
- Thinking budget check: at least 1024 and below max tokens (16384 when the default is chosen).
- Theme choices are `style.Presets` sorted by name, with the default marked `(default)`.
- The summary lists every value.

**Save** (`func (w *ConfigWizard) buildObject(base map[string]json.RawMessage) map[string]json.RawMessage` plus `save()`):
- `save()` starts from `ReadObject(Path)`, applies the wizard's values, checks the result with `config.LoadGlobalObject(obj, ProjectPath)` and `config.CheckModel(s, name)`, and writes it. A failed check stays on Confirm with `Save failed: <err>`.
- The entry named by `configName` keeps its unasked fields. The wizard sets or deletes its own fields:
  - choosing the default deletes `maxTokens`, `maxTokensField`, `promptCache` or `reasoningEffort`
  - adaptive thinking deletes `thinking` and `thinkingBudget`
  - only one of `apiKey` or `apiKeyEnv` is kept
- Fields of the other wire are deleted:
  - on anthropic: `maxTokensField` and `chatTemplateEnableThinking`
  - on openai: `thinkingBudget` and `promptCache`
- Web search off deletes `webSearch`. SearXNG merges `backend` and `baseURL` into the existing object.
- `systemPrompt.append` and the `theme` fields are set or deleted. A block left empty is deleted.

**Tests:** adapt the existing tests to step IDs, plus:
- `TestWizardOpenAIPathShowsReasoningAndField`
- `TestWizardAnthropicBudgetPath`
- `TestWizardBudgetMustBeBelowMaxTokens`
- `TestSaveKeepsUnaskedEntryFields`
- `TestSaveDropsOtherWireFields`
- `TestSaveWebSearchOffRemovesBlock`
- `TestSaveAppendKeepsOtherSections`
- `TestSaveThemeDefaultRemovesKey`
- `TestSaveRefusesUnloadableFile`: the project file makes the merged load fail, so the save stays on Confirm.

Update the `ShowStartupWizard` and `/config` callers in `model.go` to the new constructor. `/config` passes `Path: m.configGlobalPath`, `ProjectPath: m.configProjectPath` and `Current: ReadObject(global)` (nil on error).

Commit.

### Task 4: Keep current
**Files:** create `gohome/internal/tui/config_wizard_current.go` and `_test.go`; change `config_wizard.go`

**Produces:**
- `func currentValues(obj map[string]json.RawMessage) wizardCurrent`: reads the global file values for each step.
  - The model entry comes from `defaultModel`, or from the only entry when there is exactly one.
  - Each value is kept only if it is valid for its step:
    - context window and max tokens greater than 0
    - `thinking` in off, adaptive or budget
    - `maxTokensField` known
    - the theme passes `style.ParseColor`
    - the web search config passes `WebSearchConfig.Validate`
  - After a wire change, values for the other wire are left out. `reasoningEffort` is kept.
- On each step with a current value, the first list item is `Keep current: <display>`. Typed steps add a second item, "Enter a new value", which opens the input.

**Tests:**
- `TestKeepCurrentFirstItem`
- `TestKeepCurrentMasksLiteralKey`: `sk-abcdef1234` displays as `****1234`, and the summary also masks it.
- `TestKeepCurrentInvalidValueNotOffered`: a `contextWindow` of 0 is not offered.
- `TestKeepCurrentWireChangeHidesThinking`
- `TestKeepCurrentPicksOnlyEntry`
- `TestKeepCurrentNoneLooksLikeToday`

Commit.

### Task 5: Snapshots for the wizard
**Files:** `tui_snapshot_test.go`

- Add snapshots `wizard_keep_current`, `wizard_openai_reasoning` and `wizard_theme`.
- Run `go test ./gohome/internal/tui/ -run TestSnapshots -update` and check the goldens by eye.

Commit.

### Task 6: Repair mode in the wizard
**Files:** `config_wizard.go`, `config_wizard_save.go`, `model.go`

- When `opts.Repair` is set, the header has two extra lines:
  - `Settings could not be loaded: <err>`
  - `Backup saved to <path>. Valid settings will be kept.`
- In repair mode, `save()` uses a different base:
  - `base := buildObject(empty)`
  - then `config.CarryOver(base, opts.Current, w.ownedPath, check)`, where `check` is the same load plus `CheckModel`
  - `ownedPath` is true for every field the wizard sets or deletes (Task 3 list), including all of `webSearch` when off
- The dropped paths go into `w.Dropped()`, which `onSave` callers can read.
- Change `ShowStartupWizard(opts WizardOptions, onSave func(path string, dropped []string), onCancel func())`. A nil `onCancel` closes the modal, as today.

**Tests:**
- `TestRepairBannerShown`
- `TestRepairCarriesOverAndListsDropped`
- `TestRepairNonJSONFile`: `Current` is nil, the save works, and nothing is dropped.
- `TestRepairCancelCallsOnCancel`

Snapshot `wizard_repair_banner`. Commit.

### Task 7: Startup wiring
**Files:** `cmd/gohome/main.go`, `main_test.go`

- Replace the load and model-check block with `config.DiagnoseStartup`.
  - Not broken and an error: print the error and exit 1, as today.
  - Broken and headless: print the error plus the hint line, and exit 1.
  - Broken and interactive:
    - `backup, err := config.Backup(global, time.Now())`; on error, exit 1 with the error
    - `settings = config.Load("", project)`
    - `current, _ := config.ReadObject(global)` (nil when it is not a JSON object)
    - `needsWizard = true`
    - open the wizard with `Repair{LoadErr, BackupPath}`
    - `onCancel` records the error and calls `p.Quit()`; after `p.Run()` returns, main prints `gohome: config load error: <err>` and `backup kept at <path>`, then exits 1
- The startup `onSave` does what it does today, and also:
  - `a.Prompt = buildPrompt(reloaded, cwd)`
  - `promptView = sysprompt.Describe(...)`
  - `m.SetTheme(reloaded.Theme)`
  - when `dropped` is not empty, a notice: `Dropped settings that did not load: a, b (see <backup>)`
- Move the startup decision into a testable function: `func startupPlan(globalPath, projectPath, modelFlag string, headless bool) (plan startupDecision, err error)`, with `startupDecision` being `{Settings; Repair bool}`.

**Tests:**
- `TestStartupPlanRepairInteractive`
- `TestStartupPlanBrokenHeadlessHint`: the error text contains the hint.
- `TestStartupPlanProjectBrokenExits`

Commit.

### Task 8: Flowchart, docs, final check
- Flowchart nodes in `flowchart_nodes_app_test.go`:
  - `st_global_broken`: "Merged load or model checks fail and the global file alone fails: global is broken", anchor `internal/config.DiagnoseStartup`
  - `st_repair`: "Interactive: back up settings.json, then run the wizard in repair mode", anchor `internal/config.Backup`, with a screen built with a Repair option
  - `st_broken_headless`: "Headless: exit with a hint to run gohome interactively", anchor `cmd/gohome.startupPlan`
  - Update the `st_wizard` label to "Config wizard writes settings (Keep current offers existing values)".
  - Edges: from `st_settings` to `st_global_broken`, and from `st_global_broken` to `st_repair` (interactive) and to `st_broken_headless` (headless).
  - Regenerate: `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`
- `docs/ADR.md`: add ADR-020, "The setup wizard repairs a broken settings file and offers current values", and add a note to ADR-007 that wizard-owned keys are extended (ADR-020).
- `README.md`: the wizard section (steps, Keep current) and the startup behaviour with a broken file.
- `docs/TODO`: mark "Other impt" 2 done.
- Run `go vet ./gohome/...` (also with `-tags e2e`), `golangci-lint run ./gohome/...` and `go test ./gohome/...`.

Commit.
