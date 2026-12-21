# In-TUI config editor and live settings reload

- Date: 2026-12-21
- Branch: `feature/modelconfig-ui-upgrade`
- Mockups (approved v2): `.superpowers/brainstorm/2634837-1797862023/content/config-editor-v2.html`

## Intent

Today a settings change needs a restart, and `/config` is a read-only summary with three exits: open the global file in `$EDITOR`, open the project file in `$EDITOR`, or run the setup wizard (global only, one model at a time, fixed steps). A model added to the file is invisible to `/model` until restart, because `activate` in `cmd/gohome/tui.go` closes over the settings loaded at startup.

The user wants to:

1. Change settings, model configs above all, without leaving or restarting the TUI.
2. Edit global and project settings in one consistent place, field by field, with arrow keys, inline validation, and a clear visual difference between a field this file sets and one it inherits.

## Goals

- `/config` opens a full-screen editor that edits **one file at a time** (Global or Project, switched with Tab).
- Every single-value setting in `config.Settings` and `config.ModelConfig` can be edited in the TUI. Lists, maps and long text are shown in the editor and edited in `$EDITOR` (Ctrl+E).
- **Grey means unset in this file.** A grey row shows the value it inherits and where from: `(global)` or `(default)`. Setting a field writes its key to the file; unsetting removes the key.
- Values are validated as you type; an invalid value cannot be accepted.
- After save, settings that can apply live do so at once. Settings that need a restart are marked `⟳` in the editor and listed after save.
- The file is still saved as JSON to the same paths. Unknown keys are kept.

## Non-goals

- Making every setting live. Restart-only settings are acceptable as long as the TUI says so clearly.
- Changing the settings file format, paths, or the global/project merge rules (ADR-007, the per-key merge described in the ADR on `config.Load`).
- Replacing the setup wizard for first run and broken-file repair (ADR-020). It stays as is.
- Editing the whitelist or denylist files.
- Watching the files for outside changes.

## Anti-goals

- An editor that loses keys it does not know, or reorders/rewrites values the user did not touch beyond what ADR-007 already accepts (key order may change).
- Writing a file that would not load. A save never leaves gohome unable to start.
- Hiding which settings did not take effect: a change that needs a restart must never look applied.

## Constraints

- Bubble Tea v2 TUI, existing component style (`SelectListComponent`, overlays, `WrapText`, theme colours).
- Snapshot tests (`tui_snapshot_test.go`) and the gallery/flowchart pages must be updated (`go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`); `/config` decision paths change, so flowchart nodes change.
- The agent runs on its own goroutine. Model changes must go through `SessionState.SetClientAndModel` (locked), as `/model` does.
- ADR-025: `contextWindow` below 128k is allowed but not a target, so it gets a warning, not a block.
- KISS.

## Approaches considered

**Editor data model**

- **A. Field table over the file's raw JSON object (chosen).** One table in `internal/config` describes every field: JSON path, kind, default, live or restart, a check, and an optional "only used when" rule. The editor works on the file as a raw JSON object (as the wizard does with `config.ReadObject`), so unset is simply "key absent" and unknown keys survive. Cost: each new setting needs a table row; a test fails if a `Settings`/`ModelConfig` JSON field has no row.
- B. Edit the typed `Settings` struct by reflection. Rejected: cannot tell unset from zero/false (breaks greying), drops unknown keys.

**Reload after save**

- **1. Reload and apply only the live parts (chosen).** A new `ReloadSettings` slash callback re-runs `config.Load`, swaps the settings `/model` and the TUI read, rebuilds the active client if needed, applies theme and thresholds, and returns the changed restart-only fields for the notice. Model swaps go through `SessionState`'s lock, so they are safe mid-run and take effect on the next request.
- 2. Rebuild agent, tools and guard on each save. Rejected: risky mid-run, and the user accepts restart-only fields.

## Design

### Screens (layout A, approved)

Main screen, one scrolling list grouped by heading:

```
 Configuration   [ Global ]  Project            ~/.gohome/settings.json
 ────────────────────────────────────────────────────────────────────────────
  MODELS
 ▸ claude                 anthropic · claude-sonnet-5-5           ★ default
   local-qwen             openai · qwen3-32b
   + Add model config
  GENERAL
   defaultModel           claude
   cacheSudoPassword      off                          (default)      [grey]
  SHELL
   shellTimeoutMs         120000                       (default)  ⟳   [grey]
   ...
   Run setup wizard
 ────────────────────────────────────────────────────────────────────────────
 ↑↓ move │ Tab switch file │ Enter edit │ Del unset │ Ctrl+S save │ Esc close
 ⟳ applies after restart │ grey = not set in this file │ ● unsaved
```

- Groups, in order: Models, General (`defaultModel`, `cacheSudoPassword`), Shell, Context (warn/crit pct, `renderThrottleMs`), Compaction, Retry, Auto mode, Web search, Theme, System prompt, Skills. Then a "Run setup wizard" action row.
- Header shows both tabs with the active one highlighted, and the active file's path. A tab with unsaved edits shows `●`.
- Footer line 1: key/action pairs; keys bold, actions dim, `│` between pairs; pairs wrap whole in narrow terminals and change with context (edit mode shows `Enter accept │ Esc cancel edit`; model screen adds `n rename │ x delete config │ Esc back`). Footer line 2, always shown: `⟳ applies after restart │ grey = not set in this file │ ● unsaved`.
- A heading whose fields are all restart-only carries `⟳` on the heading too.
- Changed-but-unsaved rows show `●`.

Project tab: same list. Rows the project file does not set are grey with `(global)` or `(default)`. A model config defined only in global shows grey `(global)`; one the project overrides partly shows "N fields overridden".

Model config screen (Enter on a model row): `Configuration › Global › Models › <name>`, groups Connection, Output, Thinking, Advanced. Only fields valid for the entry's wire are listed (`thinkingBudget`, `promptCache` hidden on openai; `chatTemplateEnableThinking`, `maxTokensField`, `reasoningEffort` per the existing wire rules in `config`). Keys: `n` rename, `x` delete config, `Esc` back.

### Editing

- **Enter** on a row edits it. On a grey row the input starts with the inherited value; accepting it adds the key to this file.
- **Del** unsets: removes the key from this file; the row turns grey.
- By kind:
  - number / text: inline input; the check runs on each keystroke; the error shows under the field (`✗ must be below contextCritPct (0.90)`); Enter is refused while invalid; Esc cancels.
  - on/off: Enter toggles.
  - choice (wire, `autoCompactMode`, `retry.mode`, `thinking`, `maxTokensField`, `reasoningEffort`, theme presets, `webSearch.backend`): ←→ cycles, Enter accepts.
  - secret (`apiKey`): shown masked; the input starts empty ("type to replace").
  - model reference (`defaultModel`, `autoMode.model`): ←→ cycles through model names in the merged settings.
- **Edited in `$EDITOR` only (user's decision):** lists and maps (`modelConfig.<name>.headers`, `skills.disabled`) and long text (`systemPrompt.*`, `autoCompactPrompt`). Their rows show a one-line summary (e.g. `headers  2 set`, `systemPrompt  identity (removed), append`) with the usual grey/set state, and the footer offers `Ctrl+E edit in $EDITOR` when one is selected. Enter on such a row does the same as Ctrl+E. Del still unsets them. The field table marks them as an "external" kind, and the coverage test accepts that kind.
- **Not applicable** (an "only used when" rule is false, e.g. `autoCompactLeftover` in percentage mode): value shows `—` plus the reason, still editable.
- **Warnings** (`⚠`, never block): `apiKeyEnv` names an unset variable; `contextWindow` below 128k (ADR-025).
- **Cross-field checks** (warn < crit, `maxDelayMs` ≥ `baseMs`, `autoMode.model` exists, `chatTemplateEnableThinking` only on openai) run against the merged view of both tabs plus pending edits, on accept.

### Add, rename, delete model configs

- "+ Add model config" asks for a name, then opens the model screen as an empty form in the current tab. `wire`, `baseURL`, `modelName` and `contextWindow` are required: the entry is marked incomplete and save is refused until they are set. Everything else stays grey.
- Rename (`n`) changes the key and updates `defaultModel` / `autoMode.model` references to it in the same file.
- Delete (`x`) asks for confirmation. If `defaultModel` or `autoMode.model` in the merged view still names it, save is refused with that reason.

### Save

- **Ctrl+S**, or **Esc** with unsaved edits, opens the save dialog. It lists each change as `path  old → new` per file, then `Applies now: …` and `After restart: …`. Buttons: Save, Discard changes, Keep editing.
- One save writes every tab with pending edits. Before writing, the new global and project objects are checked together with the same check the wizard uses (`config.LoadGlobalObject` with the project file, plus `config.CheckModel` for `defaultModel`). If it fails, nothing is written and the error is shown in the dialog (and on the field when the path is known).
- Files are written through the existing safe write path. A missing project file is created (`.gohome/` folder included).
- After a successful write the TUI calls `ReloadSettings`, then shows one timeline notice: `Settings saved. After restart: shellTimeoutMs, autoCompact.` (or `Settings saved and applied.`).

### Live vs restart

| Applies live | Needs restart (`⟳`) |
|---|---|
| `modelConfig` (add, edit, rename, delete; visible to `/model` at once) | `shellTimeoutMs`, `maxShellTimeoutMs`, `shellAllowCdOutsideProject` |
| `defaultModel` | `autoCompact*` |
| `retry` (global and per model) | `webSearch` |
| `theme` | `autoMode` |
| `contextWarnPct`, `contextCritPct`, `renderThrottleMs` | `systemPrompt` (changing it mid-session also loses the prompt cache) |
| `cacheSudoPassword` | `skills` |

`ReloadSettings` (in `cmd/gohome/tui.go`, beside `OpenConfig`):

1. `config.Load` then `WithDefaults()`.
2. Replace the `settings` variable that `activate` and the `Skills` callback read, and call `m.SetSettings` and `m.SetTheme`.
3. If the active model's config (or the global retry) changed, rebuild its client with `activateModel` and update `m.SetActiveModel`. If the active model's config was deleted, keep the current client and show `Active model "<name>" was removed from settings; pick another with /model.`
4. Changing `defaultModel` does not switch the running session's model; it sets what `/model` marks as default and what the next start uses.
5. Return the list of changed restart-only field paths (old merged settings vs new, compared per table row).

### Builder-check calls (made by Claude, to be checked by the user)

- **Theme fields** are text fields checked with `style.ParseColor`; ←→ cycles the presets, typing accepts a hex code. A hex value already in the file shows as is.
- **Wire change** removes the model's keys that are not valid on the new wire (as the wizard does, ADR-020). The removed keys are listed in the save dialog, so nothing is dropped silently.
- **Model actions on the Project tab:** `x` removes the project's own entry for that model (the whole entry for a project-only model, or just the overrides for a global one) and is unavailable on a model this file does not touch. `n` rename only works on a model defined in this file. Del on a model row does nothing (use `x`). Required fields (`wire`, `baseURL`, `modelName`, `contextWindow`) are checked on the merged view, so a project override of a global model needs none of them.
- **Project file skipped at startup** stays skipped until restart. Its tab shows a banner: `⟳ This file was skipped at startup (<error>). Fixes apply after restart.`
- **★ in `/model` after a reload** keeps the session's current choice: `ReloadSettings` carries the in-memory `DefaultModel` over when that model still exists.

### Other entry points

- "Run setup wizard" row opens the existing wizard, as today. After the wizard saves from `/config`, it also calls `ReloadSettings` instead of the "Restart gohome to apply changes" status.
- **Ctrl+E** opens the current tab's file in `$EDITOR` (escape hatch for long text and hand edits). If there are unsaved edits it asks to discard them first. When the editor exits, the editor re-reads both files and calls `ReloadSettings`.
- If a file is not valid JSON, its tab shows the parse error and offers only Ctrl+E. (A broken global file at startup is still handled by the repair wizard.) A project file skipped at startup (`projectErr`) shows its error the same way.

### Records to update

- New ADR (next number, ADR-028): in-TUI config editor and live reload; it supersedes ADR-020's "After a `/config` save, changes apply on restart" and lists the live/restart split.
- `docs/design/flowchart.html` nodes for `/config` (edit, validate, save, reload, restart-only notice), regenerated with the gallery.
- README settings section: mention the editor and `⟳`.
- Remove the read-only `ConfigOverlay` summary and the "Edit global/project config" actions it carried.

## Left to the builder

- Package and file layout of the field table and editor component; how the table is keyed for nested paths (`retry.baseMs`, `modelConfig.<name>.retry.maxRetries`).
- How the full-screen editor fits into the existing modal/overlay plumbing and `approvalMaxHeight` scrolling.
- Exact wording of error and warning messages, following the style of the existing `config` errors.
- Test split: field-table unit tests, editor key-handling tests through `Model.Update`, snapshot tests for each screen in the mockups, a reload test in `cmd/gohome`.
