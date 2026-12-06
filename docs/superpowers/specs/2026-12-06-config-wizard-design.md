# Config wizard: repair on load failure, current values, more steps

Date: 2026-12-06. Source: TODO "Other impt" 2.

## Why

gohome is under active development for the owner's own use, and settings change shape between versions (for example, `systemPrompt` changed from a string to an object in PR #82). Today a settings file that fails to load makes gohome print the error and exit. The user has to fix the JSON by hand. The setup wizard exists to make setup easy, so it should also be the easy way to get from an old file to a working one, without retyping values that are still fine.

The wizard also covers too little. It sets one model's basics and the sudo cache. Common settings such as web search, system prompt additions, theme and the wire-specific model options must be edited by hand.

## Goals

1. At interactive start, when the global settings file fails to load: back it up, then run the wizard. The wizard writes a new file that loads.
2. The wizard offers the current value of each step as the first list item, "Keep current: <value>". It reads current values from the settings file, or from the broken file when the file failed to load.
3. Settings that the wizard does not ask about, and that are still valid, carry over from a broken file into the new one.
4. More wizard steps: wire-specific model options, max output tokens, web search, system prompt `append`, and theme.

## Non-goals

- No config version number. Only load failures count as incompatible. A file that loads is used as is, and unknown keys are ignored as today.
- No repair of the project file (`./.gohome/settings.json`). The wizard writes only the global file.
- No wizard in headless mode (`--prompt`).
- The wizard does not ask about every setting. Settings it does not ask about keep their current value, or the default when there is none.
- No multi-line input in the wizard.

## Anti-goals (failure even if it works)

- Losing the user's settings without a backup.
- Writing a settings file that then fails to load.
- Changing a file that loads, at startup, without the user running the wizard.
- Showing a literal API key in full on screen.

## Behaviour

### 1. Startup with a broken global file

- **What counts as a failure** *(my call)*: anything that stops gohome starting because of the settings:
  - the `config.Load` error
  - the per-model checks in `main.go` for the model being started (`ResolveThinking`, `ValidateMaxTokensField`)
  - "model config not found"

  These are all "this file does not work with this version".
- **Global or project** *(my call)*: the global file is not tested on its own unless the merged load fails.
  - When it fails, run `config.Load(global, "")` and the same per-model checks.
  - If that also fails, the global file is broken. If it passes, the project file is at fault.

  A working setup that relies on the project file (for example, a `contextWindow` set only there) never starts a repair.
- **Global file fails, interactive start:**
  1. Copy the file to `settings.json.bak-YYYYMMDD-HHMMSS` in the same folder, owner-only (0600).
  2. Open the startup wizard. A line at the top names the load error and the backup path.
  3. The original file is not changed until the wizard saves.
  4. If the user cancels the wizard, gohome exits with the original load error, as today. The backup stays.
- **Global file fails, headless:** exit with the load error, as today, plus the hint `run gohome without --prompt to repair it with the setup wizard`.
- **Project file fails:** exit with the error, as today. The project file is not changed.
- **Global file is not valid JSON at all:** back up and run the wizard. No current values are offered and nothing carries over.

### 2. Current values ("Keep current")

- Source: the global file read as a JSON object. When it loads, that is the merged-in global layer. When it fails, it is the broken file. The project file is not a source.
- **Which model:** the entry named by `defaultModel`. If there is none, and `modelConfig` has exactly one entry, use that entry. Otherwise no model values are offered. *(My call.)*
- **Valid values only:** a current value is offered only if it is valid for that step (for example, a context window greater than 0, or a thinking value of `off`, `adaptive` or `budget`). An invalid value is not offered.
- **Typed steps:** the list is "Keep current: <value>", then "Enter a new value", which opens the text input.
- **Pick-one steps:** the list is "Keep current: <value>", then the normal options.
- **Literal API key:** shown as `Keep current: ****` plus the last 4 characters. An env var name is shown in full.
- **Wire changes:** values that apply only to the other wire are not offered after the user changes the wire. `reasoningEffort` applies to both wires and is still offered.
- **No current value:** a step with no current value looks as it does today.
- **Esc:** goes back one step, as today.

### 3. Steps

The step header shows the group and the step, for example `Setup Wizard (step 7/14) · Model: reasoning effort`. The total counts the steps on the current path. *(The builder picks how the count is worked out.)*

**Model**

1. **Wire:** anthropic or openai.
2. **Base URL.**
3. **Key source:** env var, literal, or none. Then the key value, unless none.
4. **Model name.**
5. **Context window:** a whole number greater than 0.
6. **Max output tokens:** "Default (16384)" or a number greater than 0. Choosing the default leaves `maxTokens` out of the file.
7. **OpenAI wire only:**
   - **Reasoning effort:** low, medium, high, or "Not set (server default)".
   - **`maxTokensField`:** `max_tokens` (default) or `max_completion_tokens`.
8. **Anthropic wire only:**
   - **Thinking:** adaptive (default), budget, or off. Budget mode adds a budget step: default 10240, at least 1024, and below max output tokens. The same rules as `config.ResolveThinking`.
   - **Reasoning effort:** the same choices as on OpenAI.
   - **Prompt caching:** off (default) or on.
9. **Config name.** The current name is offered. Keeping it replaces that entry. A new name gets a new entry with only the wizard's fields. *(My call.)*

**Wire-specific fields** *(my call)*: on save, the chosen entry drops every field that belongs only to the other wire.
- On the anthropic wire, `maxTokensField` and `chatTemplateEnableThinking` are dropped, because `validate()` rejects `chatTemplateEnableThinking` on anthropic.
- On the openai wire, `thinkingBudget` and `promptCache` are dropped.
- An existing `thinking` value is kept on the openai wire, because `"off"` works there together with `chatTemplateEnableThinking`.

**Sudo cache:** as today.

**Web search**

- Choices: off, or SearXNG with a base URL step. The URL is checked with `WebSearchConfig.Validate`.
- Off removes the `webSearch` key.
- SearXNG sets `backend` and `baseURL` and keeps any other existing `webSearch` fields, such as `maxResults`.

**System prompt**

- Choices: "Keep current: <append text>", "No extra instructions", or "Add instructions", which opens a single-line text input.
- Only `systemPrompt.append` is set. Other `systemPrompt` fields already in the file are kept.
- "No extra instructions" removes `append` only.

**Theme**

- Two pick-one steps: selection colour and inline code colour.
- The choices are the presets in `style.Presets`, with the default marked.
- An existing hex value is offered as Keep current.
- Picking the default removes that key. When both keys are removed, `theme` is left out.

**Confirm:** a summary of every value. Save, then the denylist offer, as today.

### 4. Saving

- **File loads:** merge as ADR-007 does today. Set the wizard's own keys and keep every other key. Wizard-owned keys:
  - the chosen `modelConfig` entry, with only the fields the wizard asks about (other fields of that entry, such as `headers`, `retry` and timeouts, are kept)
  - `defaultModel`
  - `cacheSudoPassword`
  - `webSearch.backend` and `webSearch.baseURL`
  - `systemPrompt.append`
  - `theme.selection` and `theme.inlineCodeHighlights`
- **File failed to load:** build the new file in four steps.
  1. Start from an empty object.
  2. Add the wizard's values.
  3. Carry over keys from the broken file in sorted key order. Keep each key only if the file built so far still loads with `config.Load`. Treat `modelConfig` entries one by one in the same way. Unknown keys load fine, so they carry over.
  4. List the dropped keys in a notice, together with the backup path.
- **Carry-over inside wizard-owned keys** *(my call)*: when the file failed to load, the sub-fields of the chosen `modelConfig` entry, `webSearch`, `systemPrompt` and `theme` also carry over one field at a time, with the same test.
  - The wizard's own fields win.
  - This keeps the chosen model's `headers`, `retry` and timeouts, and the other `systemPrompt` sections.
- **What "loads" means when saving** *(my call)*:
  - the merged load: `config.Load(new global file, project file)`
  - plus the per-model checks for the saved model

  These are the same checks that the reload after saving runs. Carry-over uses the same test.
- **Never write a file that fails to load.** If the final object fails to load, the wizard shows the error and stays on Confirm, as save failures do today.
- New files and folders are owner-only. Existing files keep their mode (ADR-007).

### 5. After saving

- **Startup wizard:** settings are reloaded as today. The agent's system prompt (`Agent.Prompt`), the `/systemprompt` text and the theme are rebuilt from the reloaded settings before the first run, so the new values apply straight away.
- **Wizard from `/config`:** as today for the model switch. The notice says that system prompt and theme changes apply after a restart. *(My call: a running session's prompt does not change mid-session, which keeps prompt caching stable.)*

### 6. Before the startup wizard saves

When the global file is broken, the TUI starts with the defaults plus the project file until the wizard saves. *(My call.)*

## Constraints

- Follow ADR-007 for merging and file modes, and ADR-019 for `systemPrompt`.
- No compatibility work for state left by older gohome versions beyond what this design describes.
- Add a new ADR (the wizard repairs broken files and sets more keys) and note it on ADR-007.
- Update the README (wizard section and startup behaviour).
- Add or change flowchart nodes for the startup decision (global load failure, then backup, then wizard; headless, then exit with the hint) and regenerate `docs/design/`.
- TUI snapshots for:
  - a Keep current step
  - the broken-file banner
  - the new step groups

## Left to the builder

- How the step machine is restructured (the current `wizardStep` iota list will not scale to conditional steps).
- The exact wording of prompts and descriptions, keeping the style of the existing steps.
- The step count shown in the header.
- Where the backup and carry-over code lives (`internal/config` is a sensible home).
