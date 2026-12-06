# System Prompt Sections Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the plain-string `systemPrompt` with optional named sections, and add `/systemprompt` and `--show-system-prompt` to print the final prompt.

**Architecture:** A new package `internal/sysprompt` holds the default texts and builds the prompt from `config.SystemPromptConfig` plus the environment block. `agent.Agent` swaps its `System` and `Env` fields for one `Prompt sysprompt.Prompt`. A subagent's `system_prompt` replaces only `Identity`.

**Tech Stack:** Go, Bubble Tea.

**Spec:** Agreed in chat on 2026-12-06 (no separate spec file). Summary:
- `systemPrompt` is an object with optional `identity`, `tools`, `style` (strings), `environment` (bool), `append` (string).
- Omitted field keeps its default. `""` removes that section. `environment: false` drops the generated block.
- Project settings override global field by field.
- Old plain-string form is a config error with a clear message. No migration.
- A subagent `system_prompt` replaces only `identity`.
- `/systemprompt` (TUI) and `--show-system-prompt` (CLI) print the final prompt with per-section headers marking default/custom/removed. Headers are not sent to the model.
- `/config` overlay lists which sections are custom.

## Global Constraints

- Section order: identity, tools, style, environment, append. Empty sections skipped, joined with `"\n\n"`.
- Omitted field keeps default; `""` removes; `environment: false` removes the block.
- No migration from the string form; it is a config error.
- Default texts are today's text split into sections, unchanged wording.

## Review Focus

1. Old string `systemPrompt` gives an error naming the new object form (Task 1).
2. Project `"style": ""` over global `style` text removes the section (Task 1).
3. Project `"systemPrompt": null` keeps the global sections (Task 1).
4. Every section removed and `environment: false`: `Text()` returns `""` (Task 2).
5. Resumed child with no saved override uses the parent's current prompt, including `append` (Task 3).

---

### Task 1: Config type
**Files:** `gohome/internal/config/config.go`, `config_test.go`

- Add `type SystemPromptConfig struct { Identity, Tools, Style *string; Environment *bool; Append *string }` with JSON tags `identity`, `tools`, `style`, `environment`, `append`.
- `Settings.SystemPrompt` becomes `*SystemPromptConfig` with tag `json:"systemPrompt,omitempty"`.
- `func (c *SystemPromptConfig) UnmarshalJSON(b []byte) error`: a JSON string returns `systemPrompt must be an object with optional identity, tools, style, environment and append fields (the plain-string form was removed)`.
- Tests: `TestSystemPromptStringRejected`, `TestSystemPromptProjectEmptyRemoves`, `TestSystemPromptProjectNullKeepsGlobal`, `TestSystemPromptFieldMerge`.
- Commit.

### Task 2: `internal/sysprompt`
**Files:** create `gohome/internal/sysprompt/sysprompt.go`, `sysprompt_test.go`

Produces:
- `const DefaultIdentity, DefaultTools, DefaultStyle` (moved from `main.go`, with the "must match the subagent tool description" comment).
- `type Prompt struct { Identity, Tools, Style, Env, Append string }`
- `func Build(cfg *config.SystemPromptConfig, env string) Prompt`
- `func (p Prompt) WithIdentity(id string) Prompt` (empty id returns p unchanged)
- `func (p Prompt) Text() string`
- `func Describe(cfg *config.SystemPromptConfig, env string) string` with headers `[<name>: default|custom|removed]`; append unset shows `[append: not set]`; `environment: true` counts as default.

Tests: nil config equals today's default text; order; removed skipped; all removed gives `""`; `WithIdentity` keeps the rest; Describe labels.
- Commit.

### Task 3: Agent uses `Prompt`
**Files:** `internal/agent/agent.go`, `turn.go`, `compact.go`, `spawn.go`, `internal/tools/subagent.go`, `internal/session/{session,events}.go` (comments), agent tests

- Replace `System`, `Env` with `Prompt sysprompt.Prompt`. `Turn` sends `a.Prompt.Text()`. Compaction estimate uses `len(a.Prompt.Text())`.
- `spawnChild` and `resumeChild` pass `a.Prompt.WithIdentity(override)` to `runChild` (parameter becomes `p sysprompt.Prompt`).
- Subagent tool `system_prompt` description: "Optional identity text for the subagent. It replaces only the identity section of the parent system prompt; tool notes, style, environment and appended instructions are kept."
- Tests: `TestSpawnOverrideReplacesIdentityOnly`, `TestResumeNoOverrideUsesParentPrompt`.
- Run `go test ./gohome/internal/agent/ ./gohome/internal/tools/`; commit.

### Task 4: Wiring and CLI flag
**Files:** `cmd/gohome/main.go`, `headless.go`, `main_test.go`

- `func buildPrompt(s config.Settings, cwd string) sysprompt.Prompt`, used for TUI and headless. Remove `defaultSystemPrompt`.
- Flag `--show-system-prompt` ("print the final system prompt and exit"), next to `--config`: load settings, print `sysprompt.Describe(settings.SystemPrompt, agent.EnvBlock(cwd))`, exit 0; config error exits 1.
- Test `TestBuildPromptAppend`. Commit.

### Task 5: `/systemprompt` in the TUI
**Files:** `internal/tui/help_overlay.go`, `slash.go`, `model_slash.go`, `help.go`, `config_overlay.go`, `flowchart_nodes_app_test.go`, `flowchart_nodes_subagent_test.go`, `tui_snapshot_test.go`

- `HelpOverlay` gets `lines []string`; `NewTextOverlay(lines []string, maxH int, onClose func()) *HelpOverlay`; `NewHelpOverlay` uses it with `helpLines`.
- `SlashCallbacks.SystemPrompt func() string`, set in `main.go` to a `Describe` string built at startup.
- `/systemprompt` opens the overlay; nil callback sets status `/systemprompt: not configured`. Add to `slashCommands` and help lines.
- Config overlay `systemPrompt` value: comma list of custom/removed sections, or `(defaults)`.
- Flowchart: node `ui_systemprompt` (Covers `slash:/systemprompt`, Anchor `internal/tui.NewTextOverlay`); `s_new` label "...parent system prompt; a given system_prompt replaces only the identity section".
- Snapshot `TestSnapshots/systemprompt`; regenerate goldens and docs/design. Commit.

### Task 6: Docs and final check
- ADR-019 "The system prompt is built from named sections"; note on ADR-012.
- README example and table; flag and slash command.
- FOLLOWUP 121: prompt half done, result size limit open. TODO "Other impt" 1 done.
- `go vet`, `golangci-lint`, `go test ./gohome/...`; commit.
