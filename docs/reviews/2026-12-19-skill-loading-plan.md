# Skill Loading Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** gohome finds Agent Skills in `.agents/skills`, lists them in the system prompt, and loads them through a `skill` tool or a `/<skill-name>` message, with optional re-attach after compaction.

**Architecture:** A new package `internal/skills` scans and parses skills once at startup and renders every skill text (the list, the tool output, the `/skills` view, the markers). The rest of gohome holds a `*skills.Set` and calls it: `sysprompt` adds a `skills` section, `tools` adds a `skill` tool, `agent` expands `/<skill-name>` in `addUserMessage` and re-attaches skills in `compact`, `guard` always allows `skill` and protects the skill folders, and `tui` adds `/skills` and palette entries.

**Tech Stack:** Go 1.26.12, Bubble Tea v2, `go.yaml.in/yaml/v3` (new) for frontmatter.

**Spec:** `docs/reviews/2026-12-19-skill-loading-design.md`. Read it with this plan. Section numbers below (§N) refer to it.

## Global Constraints

- Folders: `<cwd>/.agents/skills/<name>/SKILL.md` (project) and `~/.agents/skills/<name>/SKILL.md` (user), one level deep. No other folders, no parent search.
- Name rule: 1 to 64 characters, `^[a-z0-9]+(-[a-z0-9]+)*$`.
- Description: required; cut at 1,024 characters; control and bidi characters removed.
- List cap: 8,000 characters for the `<skill>` entries together.
- `SKILL.md` over 100 KiB (102,400 bytes): error result, never cut.
- Tool file list: up to 20 paths, relative to the skill folder, hidden files and `SKILL.md` left out.
- Re-attach caps: 5,000 tokens per skill and 25,000 in total, counted as characters / 4.
- Settings: `skills.enabled` default `true`, `skills.reattachOnCompact` default `false`, `skills.disabled` default empty. Project overrides only keys it sets; lists are replaced (ADR-004).
- The `agent` package must not import `tui`. `internal/skills` imports none of `agent`, `tools`, `tui`, `guard`.
- Binary size guard: 22 MB (`.github/scripts/size-guard.sh`).
- Every new decision path gets a flowchart node in `gohome/internal/tui/flowchart_nodes_*_test.go`; regenerate `docs/design/` with `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`.
- Plain English in all user-facing text, no emojis.
- Commit messages end with the line `Generated with AI`.

## Review Focus

1. A skill folder that is a symlink to another skill folder, or two names for one folder: loads once, no clash warning against itself. Test in Task 1.
2. `/<skill-name>` for a skill whose file was deleted or grew past 100 KiB after startup: the message is sent as typed and a notice says why the skill did not load. The run must not fail. Test in Task 7.
3. A description or name holding `<`, `>` or `&`: the system prompt list stays valid XML-like text (escaped). Test in Task 2.
4. A second compaction with re-attach on: skills re-attached by the first compaction are re-attached again, not lost. Test in Task 9.
5. `skills.enabled: false` in the project file with skills present: no section, no tool, no expansion, `/skills` says skills are off. Test in Task 4 and Task 8.

---

### Task 0: Branch and commit the design

**Files:**
- Commit: `docs/reviews/2026-12-19-skill-loading-design.md`, `docs/reviews/2026-12-19-skill-loading-plan.md`, `docs/ADR.md` (ADR-025), `docs/TODO`

- [ ] **Step 1: Create the branch**

Run: `git checkout -b feat/skill-loading`
Expected: `Switched to a new branch 'feat/skill-loading'`

- [ ] **Step 2: Commit the docs**

```bash
git add docs/reviews/2026-12-19-skill-loading-design.md docs/reviews/2026-12-19-skill-loading-plan.md docs/ADR.md docs/TODO
git commit -m "docs: skill loading design, plan and ADR-025 (128k context window)

Generated with AI"
```

---

### Task 1: `internal/skills`: scan and parse

**Files:**
- Create: `gohome/internal/skills/skills.go` (types, `Get`, `Enabled`)
- Create: `gohome/internal/skills/scan.go` (`Scan`, frontmatter, name rule, description cleaning)
- Test: `gohome/internal/skills/scan_test.go`
- Modify: `go.mod`, `go.sum` (add `go.yaml.in/yaml/v3`)

**Interfaces:**
- Produces:

```go
type Source string
const (
	SourceProject Source = "project"
	SourceUser    Source = "user"
)

type Skill struct {
	Name        string
	Description string // cleaned and cut at MaxDescriptionChars
	Dir         string // absolute, symlink-resolved skill folder
	Path        string // Dir + "/SKILL.md"
	Source      Source
	Disabled    bool   // named in skills.disabled
	Listed      bool   // set by Task 2's list builder; false when disabled or over the cap
}

// Set is the result of one scan. A nil *Set has no skills; every method is nil-safe.
type Set struct {
	Skills   []Skill  // sorted by Name; includes disabled skills
	Warnings []string // one line each, naming the file and the reason
}

const (
	MaxNameChars        = 64
	MaxDescriptionChars = 1024
)

func Scan(projectDir, userDir string, disabled []string) *Set
func (s *Set) Get(name string) (Skill, bool) // found and not disabled
func (s *Set) Enabled() []Skill             // not disabled, sorted by name
func ValidName(name string) bool
```

- [ ] **Step 1: Write the failing tests**

Each test builds folders under `t.TempDir()`. Names and expectations:

- `TestScan_ValidSkill`: `proj/release-notes/SKILL.md` with `name: release-notes` and `description: Writes notes.` gives one skill, `Source == SourceProject`, `Dir` absolute, no warnings.
- `TestScan_NameFallsBackToFolder`: no `name` key gives `Name == "release-notes"`.
- `TestScan_NameDiffersFromFolder`: folder `notes`, `name: release-notes` loads as `release-notes` with one warning containing `differs from the folder name`.
- `TestScan_BadName`: `name: Release_Notes` is skipped; warning contains `name`.
- `TestScan_LongName`: a 65-character name is skipped.
- `TestScan_MissingDescription`: skipped; warning contains `no description`.
- `TestScan_BadYAML`: `description: [unclosed` is skipped; warning contains `frontmatter`.
- `TestScan_NoFrontmatter`: a file whose line 1 is not `---` is skipped.
- `TestScan_BlockScalarDescription`: `description: >\n  Line one\n  line two` gives `"Line one line two"`.
- `TestScan_ExtraFieldsIgnored`: `license`, `metadata`, `allowed-tools`, `when_to_use` present: loads, no warnings.
- `TestScan_DescriptionCleaned`: a description with `\x07` and U+202E loses both; a 2,000-character description is cut to 1,024.
- `TestScan_ProjectBeatsUser`: same name in both: the project skill is kept; warning names the user path.
- `TestScan_Symlink`: user folder `link -> ../real/x` loads with `Dir` = resolved `real/x`.
- `TestScan_SameTargetTwice`: two folder symlinks to one target: one skill, no clash warning.
- `TestScan_HiddenFolderSkipped`: `.hidden/SKILL.md` is not loaded.
- `TestScan_MissingDirs`: both folders absent gives an empty set, no warnings.
- `TestScan_Disabled`: `disabled = ["a"]`: `Get("a")` is false, `Skills` still holds `a` with `Disabled == true`.
- `TestScan_Sorted`: skills `b`, `a` come back as `a`, `b`.
- `TestNilSet`: `(*Set)(nil).Get("x")` is false and `Enabled()` is empty.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./gohome/internal/skills/`
Expected: FAIL (package has no non-test files / undefined: Scan)

- [ ] **Step 3: Add the YAML library**

Run: `go get go.yaml.in/yaml/v3 && go mod tidy`
Expected: `go.mod` lists `go.yaml.in/yaml/v3`.

- [ ] **Step 4: Implement `Scan` and the types**

- Read each `<dir>/*/SKILL.md`; `os.ReadDir` then `os.Stat` (follows symlinks). Resolve `Dir` with `filepath.EvalSymlinks`; skip a resolved `Dir` already seen.
- Frontmatter: line 1 must be exactly `---`; the block ends at the next line that is exactly `---`. Unmarshal into `struct{ Name, Description string }` with `yaml.Unmarshal` (unknown keys are ignored by default).
- Description cleaning: collapse whitespace runs to one space, drop runes where `unicode.IsControl` or in the bidi ranges U+202A–U+202E and U+2066–U+2069, then cut to 1,024 runes. Check `gohome/internal/tools/clean_text.go` for a helper to reuse first.
- Project skills are scanned first; a user skill with a name already taken is skipped with a warning.
- Warning format: `skill <path>: <reason>`, for example `skill /home/u/.agents/skills/x/SKILL.md: no description, skipped`.

- [ ] **Step 5: Run the tests to verify they pass**

Run: `go test ./gohome/internal/skills/`
Expected: PASS

- [ ] **Step 6: Check the binary size**

Run: `go build -o bin/gohome ./gohome/cmd/gohome && ls -l bin/gohome`
Expected: well under 22 MB. Write the size before and after in the commit message.

- [ ] **Step 7: Commit**

```bash
git add go.mod go.sum gohome/internal/skills
git commit -m "feat(skills): scan and parse SKILL.md files

Generated with AI"
```

---

### Task 2: `internal/skills`: list text, tool text, `/skills` text, markers

**Files:**
- Create: `gohome/internal/skills/text.go`
- Test: `gohome/internal/skills/text_test.go`

**Interfaces:**
- Consumes: `Set`, `Skill`, `Get`, `Enabled` (Task 1).
- Produces:

```go
const (
	MaxListChars = 8000
	MaxBodyBytes = 100 * 1024
	MaxFileList  = 20
	UserMarker     = "[Skill loaded by user: "               // + name + "]"
	ReattachMarker = "[Skill re-attached after compaction: " // + name + "]"
)

// buildList builds the skills section (§9), sets Listed on each skill and adds a
// warning naming the skills left out by MaxListChars. Scan calls it last.
func (s *Set) buildList()

// ListText returns the section built by buildList, or "" when no skill is listed.
func (s *Set) ListText() string

// Load returns the skill tool output (§10) for an enabled skill. The error
// text is meant for the model: unknown name (lists the enabled names), file
// unreadable, or file over MaxBodyBytes.
func (s *Set) Load(name string) (string, error)

// Expand reports whether text starts with "/<name>" for an enabled skill and
// returns that skill's name and Load output. ok is false when the first word
// is not a skill command; err is set when it is but Load failed.
func (s *Set) Expand(text string) (name, loaded string, ok bool, err error)

// Describe returns the /skills view (§11). enabled false gives "Skills are turned off".
func (s *Set) Describe(enabled bool) string

// MarkBlock returns marker + name + "]\n\n" + loaded.
func MarkBlock(marker, name, loaded string) string
// ParseBlock returns the name and loaded text of a block made by MarkBlock
// with either marker.
func ParseBlock(text string) (name, loaded string, ok bool)
```

- [ ] **Step 1: Write the failing tests**

- `TestListText_Format`: two skills give exactly the intro line from §9, a blank line, `<available_skills>`, one `<skill><name>…</name><description>…</description></skill>` line per skill in name order, `</available_skills>`.
- `TestListText_Escapes`: description `a < b & c` appears as `a &lt; b &amp; c`.
- `TestListText_Cap`: 30 skills with 300-character descriptions: the entries stop before passing 8,000 characters; every later skill has `Listed == false`; one warning names them.
- `TestListText_Empty`: no enabled skills gives `""`.
- `TestListText_SkipsDisabled`: a disabled skill is absent and `Listed == false`.
- `TestLoad_Output`: a skill with `references/a.md`, `scripts/b.sh`, `.hidden` gives text starting `<skill name="x" dir="<Dir>">`, containing `Paths in this skill are relative to <Dir>.`, the two files (not `.hidden`, not `SKILL.md`), the body without frontmatter, ending `</skill>`.
- `TestLoad_FileListCap`: 25 files list 20.
- `TestLoad_Unknown`: error text contains `unknown skill` and the enabled names.
- `TestLoad_Disabled`: same as unknown.
- `TestLoad_TooLarge`: a 102,401-byte `SKILL.md` gives an error containing `too large`.
- `TestLoad_ReadsFresh`: edit the body after `Scan`; `Load` returns the new body.
- `TestExpand`: `"/x fix it"` and `"/x"` give `ok` with name `x`. `"x fix"`, `"/unknown"`, `"/xy"`, `"hello /x"` and `"/x"` for a disabled skill give not ok.
- `TestMarkParseRoundTrip`: `ParseBlock(MarkBlock(UserMarker, "x", "body"))` gives `"x", "body", true`, same for `ReattachMarker`; plain text gives not ok.
- `TestDescribe`: lists each skill with source, path and one of `listed`, `left out (list size cap)`, `disabled`, then the warnings; `Describe(false)` is `Skills are turned off`.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./gohome/internal/skills/ -run 'TestListText|TestLoad|TestExpand|TestMark|TestDescribe'`
Expected: FAIL (undefined)

- [ ] **Step 3: Implement**

Escape with `html.EscapeString`. Add a `buildList()` call as the last line of `Scan` (Task 1), and store the text on `Set` in an unexported field. `Expand` splits on the first whitespace; the first word must be `"/"+name` exactly.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./gohome/internal/skills/`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/skills
git commit -m "feat(skills): list, load and marker text

Generated with AI"
```

---

### Task 3: Settings block

**Files:**
- Modify: `gohome/internal/config/config.go` (add field to `Settings`)
- Create: `gohome/internal/config/skills.go`
- Test: `gohome/internal/config/skills_test.go`

**Interfaces:**
- Produces:

```go
type SkillsConfig struct {
	Enabled           *bool    `json:"enabled,omitempty"`
	ReattachOnCompact *bool    `json:"reattachOnCompact,omitempty"`
	Disabled          []string `json:"disabled,omitempty"`
}
// in Settings:
Skills *SkillsConfig `json:"skills,omitempty"`

func (s Settings) SkillsEnabled() bool  // nil block or nil Enabled: true
func (s Settings) SkillsReattach() bool // nil: false
func (s Settings) SkillsDisabled() []string
```

- [ ] **Step 1: Write the failing tests**

- `TestSkills_Defaults`: empty settings: `SkillsEnabled() == true`, `SkillsReattach() == false`, `SkillsDisabled()` empty.
- `TestSkills_ProjectOverridesKey`: global `{"skills":{"enabled":false,"disabled":["a"]}}`, project `{"skills":{"reattachOnCompact":true}}` through `Load`: enabled false, reattach true, disabled `["a"]`.
- `TestSkills_ProjectListReplaces`: global disabled `["a"]`, project `["b"]`: `["b"]`.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./gohome/internal/config/ -run TestSkills`
Expected: FAIL (undefined)

- [ ] **Step 3: Implement**

`mergeObjects` already merges nested objects key by key, so no merge code is needed.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./gohome/internal/config/`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/config
git commit -m "feat(config): skills settings block

Generated with AI"
```

---

### Task 4: System prompt section and startup scan

**Files:**
- Modify: `gohome/internal/sysprompt/sysprompt.go`
- Test: `gohome/internal/sysprompt/sysprompt_test.go`
- Modify: `gohome/cmd/gohome/app.go` (`app` struct, `newApp`, `systemPrompt`, `newAgent`)
- Modify: `gohome/cmd/gohome/main.go:233-242` (`printSystemPrompt`)
- Modify: `gohome/cmd/gohome/tui.go:40-46,107,185` (warnings, prompt view)
- Modify: `gohome/cmd/gohome/headless.go:145` (warnings to stderr)
- Test: `gohome/cmd/gohome/main_test.go`

**Interfaces:**
- Consumes: `skills.Scan`, `(*Set).ListText`, `Settings.SkillsEnabled`, `Settings.SkillsDisabled`.
- Produces:

```go
// sysprompt
type Skills struct {
	State string // header word for Describe: "off", "none found" or "<n> found"
	Text  string // the section; "" leaves it out
}
// Prompt gains: Skills string
func Build(cfg *config.SystemPromptConfig, env string, sk Skills) Prompt
func Describe(cfg *config.SystemPromptConfig, env string, sk Skills) string

// cmd/gohome
// app gains: skills *skills.Set (nil when skills.enabled is false)
func scanSkills(s config.Settings, cwd, userHome string) *skills.Set
func systemPrompt(s config.Settings, cwd string, set *skills.Set) (sysprompt.Prompt, string)
```

- [ ] **Step 1: Write the failing tests**

- `TestBuild_SkillsSectionOrder` (sysprompt): `Text()` order is identity, tools, style, env, skills, append.
- `TestBuild_SkillsEmpty`: `Skills{}` leaves no extra blank lines.
- `TestDescribe_SkillsHeader`: headers `[skills: 2 found]`, `[skills: none found]`, `[skills: off]`.
- `TestWithIdentity_KeepsSkills`: `p.WithIdentity("x").Skills == p.Skills`.
- `TestSystemPrompt_Skills` (main_test): a temp cwd with `.agents/skills/x/SKILL.md` and a temp home: the prompt text contains `<name>x</name>`; with `skills.enabled: false` it does not, and the view shows `[skills: off]`.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./gohome/internal/sysprompt/ ./gohome/cmd/gohome/ -run 'Skills'`
Expected: FAIL (compile errors on new signatures)

- [ ] **Step 3: Implement**

- `scanSkills` returns nil when `!s.SkillsEnabled()`; else `skills.Scan(filepath.Join(cwd, ".agents", "skills"), filepath.Join(userHome, ".agents", "skills"), s.SkillsDisabled())`. Call it once in `newApp` and store `a.skills`. `printSystemPrompt` calls it itself.
- `systemPrompt` builds `sysprompt.Skills` from the set and passes it to `Build` and `Describe`. Update all callers (`app.go:369`, `main.go:239`, `tui.go:107`, `tui.go:185`, `main_test.go:685`).
- Show `a.skills.Warnings` as `KindNotice` entries next to the whitelist warnings in `tui.go`, and as `gohome: <warning>` lines on stderr in `headless.go`.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./gohome/internal/sysprompt/ ./gohome/cmd/gohome/`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/sysprompt gohome/cmd/gohome
git commit -m "feat: skills section in the system prompt

Generated with AI"
```

---

### Task 5: The `skill` tool

**Files:**
- Create: `gohome/internal/tools/skill.go`
- Test: `gohome/internal/tools/skill_test.go`
- Modify: `gohome/cmd/gohome/app.go:128,269` (`buildRegistry` registers it)
- Modify: `gohome/internal/tui/flowchart_nodes_subagent_test.go` (node `x_skill`)

**Interfaces:**
- Consumes: `(*skills.Set).Load`, `Enabled` (Tasks 1-2).
- Produces:

```go
type SkillTool struct{ Set *skills.Set }
func (SkillTool) Name() string { return "skill" }
// InputSchema: {"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}
// Execute: Load(name); a Load error becomes Result{IsError: true, Content: err.Error()}
func buildRegistry(s config.Settings, set *skills.Set) (*tools.Registry, error)
```

- [ ] **Step 1: Write the failing tests**

- `TestSkillTool_Loads`: result content equals `Set.Load("x")`, `IsError == false`.
- `TestSkillTool_Unknown`: `IsError == true`, content contains `unknown skill`.
- `TestSkillTool_BadInput`: `{}` and invalid JSON give `IsError == true`.
- `TestBuildRegistry_Skill` (cmd/gohome): registered when the set has an enabled skill; not registered for a nil set or a set with only disabled skills.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./gohome/internal/tools/ -run TestSkillTool`
Expected: FAIL (undefined: SkillTool)

- [ ] **Step 3: Implement, and add the flowchart node**

Description text for the model: `Load the instructions of a skill listed in the system prompt. Call it with the skill's name before you start a task that matches the skill's description.`

Node: `{ID: "x_skill", Area: "tools", Label: "skill: returns the SKILL.md body, the folder path and up to 20 file paths; unknown, disabled or over 100 KiB is an error result", Anchor: "internal/tools.(SkillTool).Execute", Covers: []string{"tool:skill"}}` plus an edge from the tool dispatch node the other tools use.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./gohome/internal/tools/ ./gohome/cmd/gohome/ ./gohome/internal/tui/ -run 'TestSkillTool|TestBuildRegistry|Flowchart'`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/tools gohome/cmd/gohome gohome/internal/tui
git commit -m "feat(tools): skill tool

Generated with AI"
```

---

### Task 6: Guard: always allow `skill`, protect skill folders

**Files:**
- Modify: `gohome/internal/guard/check.go:85-95`
- Modify: `gohome/cmd/gohome/app.go` (`newGuard`)
- Modify: `gohome/internal/tui/approval.go:420` (`allowAlwaysConfigWrite`)
- Modify: `gohome/internal/tui/flowchart_nodes_guard_test.go` (node `g_skill`, label of `g_config`, screen marker)
- Test: `gohome/internal/guard/check_test.go` (or the file holding the config-write tests)

**Interfaces:**
- Produces: decision reason `"skill"`.

- [ ] **Step 1: Write the failing tests**

- `TestCheck_SkillAlwaysAllowed`: for normal mode with an empty whitelist, auto mode with a classifier that would say dangerous, yolo, and a headless frontend that refuses: `Decision{Allow: true, Reason: "skill"}`, and the frontend and classifier are never called.
- `TestCheck_SkillDirWritePrompts`: with `SetConfigDirs(home, proj/.gohome, proj/.agents/skills, userHome/.agents/skills)`, a `write` to `proj/.agents/skills/x/SKILL.md` and an `edit` to `userHome/.agents/skills/x/SKILL.md` give `req.ConfigWrite == true`, in yolo mode too.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./gohome/internal/guard/ -run 'TestCheck_Skill'`
Expected: FAIL

- [ ] **Step 3: Implement**

- In `Guard.check`, after the config-write step: `if tool == "skill" { return Decision{Allow: true, Reason: "skill"}, nil }`. Update the `Check` doc comment's order line.
- `newGuard`: add `filepath.Join(a.cwd, ".agents", "skills")` and `filepath.Join(a.userHome, ".agents", "skills")` to `SetConfigDirs`.
- `allowAlwaysConfigWrite` becomes `not for gohome config or skill files`. Update the `g_config` node label and its screen marker to match.
- Node: `{ID: "g_skill", Area: "guard", Label: "skill tool? allow in every mode (reads only skills found at startup)", Anchor: "internal/guard.(*Guard).check", Covers: []string{"reason:skill"}}`, with edges `g_config -> g_skill` and `g_skill -> g_yolo` (`no`).

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./gohome/internal/guard/ ./gohome/internal/tui/`
Expected: PASS. Update snapshots with `-update` only for the changed approval label, and check the diff shows only that.

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/guard gohome/internal/tui gohome/cmd/gohome
git commit -m "feat(guard): allow the skill tool, protect skill folders

Generated with AI"
```

---

### Task 7: `/<skill-name>` expansion in the agent

**Files:**
- Modify: `gohome/internal/agent/agent.go` (field), `gohome/internal/agent/run.go:207-235` (`addUserMessage`), `gohome/internal/agent/spawn.go:136-144` (copy field)
- Modify: `gohome/cmd/gohome/app.go` (`newAgent` sets it)
- Modify: `gohome/internal/tui/flowchart_nodes_app_test.go` (node `ui_skill_cmd`)
- Test: `gohome/internal/agent/skills_test.go`

**Interfaces:**
- Consumes: `(*skills.Set).Expand`, `skills.MarkBlock`, `skills.UserMarker`.
- Produces: `Agent.Skills *skills.Set`. A user message for `/x text` holds two text blocks: `MarkBlock(UserMarker, "x", loaded)` then the typed text.

- [ ] **Step 1: Write the failing tests**

- `TestAddUserMessage_ExpandsSkill`: `AddUserMessage(sess, UserInput{Text: "/x fix it"})`: last history message has 2 text blocks; block 0 passes `skills.ParseBlock` with name `x`; block 1 is `"/x fix it"`. The saved `session.UserMessage` has the same blocks.
- `TestAddUserMessage_NoSkill`: `"/unknown hi"` and a nil `Skills`: one block, unchanged.
- `TestAddUserMessage_SkillLoadFails`: delete the file after `Scan`: one block with the typed text, and the frontend gets a notice containing `Skill x could not be loaded`.
- `TestSteer_ExpandsSkill`: a steer `"/x"` during a run adds the skill block (uses the path at `run.go:282`).
- `TestSpawn_ChildGetsSkills`: the child agent's `Skills` is the parent's, its `Prompt.Skills` matches, and its registry has `skill`.
- `TestAddUserMessage_WithImages`: `"/x see shot.png"` with an image: skill block, text block, image block, in that order.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./gohome/internal/agent/ -run 'Skill'`
Expected: FAIL

- [ ] **Step 3: Implement**

In `addUserMessage`, after building the blocks with `userBlocks`: when `a.Skills.Expand(in.Text)` gives `ok` and no error, put the marked block first. On error, emit a notice through the existing `a.notice(sess.ID, ...)` with `Skill <name> could not be loaded: <err>. The message was sent without it.` and send the message unchanged. Built-in TUI commands never reach the agent, so no built-in check is needed here.

Node: `{ID: "ui_skill_cmd", Area: "user_input", Label: "/<skill-name> as the first word: the skill text is added before the message (fails: notice, message sent as typed)", Anchor: "internal/agent.(*Agent).addUserMessage"}` with edges from the plain-message node.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./gohome/internal/agent/ ./gohome/internal/tui/ -run 'Skill|Flowchart'`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/agent gohome/internal/tui gohome/cmd/gohome
git commit -m "feat(agent): load a skill with /<skill-name>

Generated with AI"
```

---

### Task 8: TUI: `/skills`, palette, resumed sessions

**Files:**
- Modify: `gohome/internal/tui/model_slash.go` (`slashCommands`, switch, `slashComplete` and its two callers at lines 280 and 297, new `IsBuiltinCommand`)
- Modify: `gohome/internal/tui/slash.go` (`SlashCallbacks.Skills`)
- Modify: `gohome/internal/tui/model.go` (`skillNames []string`, `SetSkillNames`)
- Modify: `gohome/internal/tui/history_convert.go:15-32`
- Modify: `gohome/internal/tui/help.go:46` (help line)
- Modify: `gohome/cmd/gohome/tui.go` (wire callback, names, built-in clash warnings)
- Modify: `gohome/internal/tui/flowchart_nodes_app_test.go` (node `ui_skills`)
- Test: `gohome/internal/tui/skills_test.go`, snapshot tests in `gohome/internal/tui/tui_snapshot_test.go`

**Interfaces:**
- Consumes: `(*skills.Set).Describe`, `skills.ParseBlock` (Task 2).
- Produces:

```go
func IsBuiltinCommand(word string) bool        // word includes the "/"
func slashComplete(prefix string, skillNames []string) []string
func (m *Model) SetSkillNames(names []string) // enabled skill names, sorted
// SlashCallbacks gains: Skills func() string
```

- [ ] **Step 1: Write the failing tests**

- `TestSlashSkills_Overlay`: `/skills` with a callback returning `"x  project  /p/x  listed"` opens a text overlay with that text; with no callback the status says `/skills: not configured`.
- `TestSlashComplete_SkillNames`: `slashComplete("/re", []string{"release-notes"})` gives `["/resume", "/release-notes"]` (built-ins first).
- `TestSlashComplete_BuiltinNameNotDuplicated`: a skill named `model` does not add a second `/model`.
- `TestHistoryToTimeline_SkillBlock`: a user message with blocks `MarkBlock(UserMarker, "x", "...")` and `"/x fix"` gives one user entry with text `"/x fix"` and a notice entry `Loaded skill: x`.
- `TestHistoryToTimeline_ReattachBlock`: a summary message with a reattach block shows `Skill re-attached: x` and not the skill text.
- `TestIsBuiltinCommand`: `/model` true, `/release-notes` false.
- Snapshot `TestSnapshots/skills_overlay` and `TestSnapshots/palette_with_skill`.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./gohome/internal/tui/ -run 'Skill|IsBuiltin'`
Expected: FAIL

- [ ] **Step 3: Implement**

- Add `"/skills"` to `slashCommands` and a `case "/skills"` that opens `NewTextOverlay(m.slashCB.Skills(), ...)` like `slashSystemPrompt`.
- `slashComplete` appends `"/"+name` for each skill name after the built-ins, skipping names where `IsBuiltinCommand` is true. Its callers pass `m.skillNames`.
- In `runTUI`: `m.SetSkillNames(...)` from `a.skills.Enabled()`; `Skills: func() string { return a.skills.Describe(a.settings.SkillsEnabled()) }`; for each enabled skill with `tui.IsBuiltinCommand("/"+name)`, add a notice `Skill <name> has the name of a built-in command: /<name> runs the built-in. The model can still load the skill.`
- Help line: `  /skills       List the skills found and why any were skipped`.
- Node: `{ID: "ui_skills", Area: "user_input", Label: "/skills: skills found, their source and state, and scan warnings", Anchor: "internal/tui.NewTextOverlay", Covers: []string{"slash:/skills"}, Screen: ...}` modelled on `ui_systemprompt`.

- [ ] **Step 4: Run to verify they pass, update snapshots**

Run: `go test ./gohome/internal/tui/ -run TestSnapshots -update && go test ./gohome/internal/tui/`
Expected: PASS; `git diff gohome/internal/tui/testdata` shows only the new snapshots and the help line.

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/tui gohome/cmd/gohome
git commit -m "feat(tui): /skills, skill names in the palette, skill blocks on resume

Generated with AI"
```

---

### Task 9: Re-attach skills after compaction

**Files:**
- Create: `gohome/internal/agent/compact_skills.go`
- Modify: `gohome/internal/agent/compact.go:120-300` (`CompactConfig`, `compact`)
- Modify: `gohome/cmd/gohome/app.go:355-363` (`compactConfig`)
- Modify: `gohome/internal/tui/flowchart_nodes_agent_test.go` (node `r_compact_reattach`)
- Test: `gohome/internal/agent/compact_skills_test.go`

**Interfaces:**
- Consumes: `skills.ParseBlock`, `skills.MarkBlock`, `skills.ReattachMarker` (Task 2).
- Produces:

```go
// CompactConfig gains: ReattachSkills bool
const (
	reattachSkillTokens = 5000
	reattachTotalTokens = 25000
)
// reattachBlocks returns one text block per skill to re-attach, most recently
// loaded first, each made with skills.MarkBlock(skills.ReattachMarker, ...).
func reattachBlocks(old, kept []common.Message) []common.Block
```

- [ ] **Step 1: Write the failing tests**

- `TestReattach_Off`: `ReattachSkills == false`: the summary message has one block, as today.
- `TestReattach_ToolResult`: a `skill` tool_use for `x` and its result in the summarized range: the summary message gets a block that `ParseBlock` reads as `x` with the stored result text.
- `TestReattach_ErrorResultSkipped`: an `IsError` result is not re-attached.
- `TestReattach_UserBlock`: a `/x` skill block in the summarized range is re-attached.
- `TestReattach_LatestCopyWins`: `x` loaded twice with different text: one block with the later text.
- `TestReattach_SkipWhenKept`: `x` also loaded in the last 4 messages: not re-attached.
- `TestReattach_SecondCompaction`: compact twice with no new skill loads: the second summary message still holds the `x` block.
- `TestReattach_PerSkillCap`: a 30,000-character result is cut to 20,000 characters plus the line `[Cut at 5,000 tokens. Call the skill tool for the full text.]`.
- `TestReattach_TotalCap`: six 18,000-character skills: the total stays at or under 100,000 characters; the oldest skills are dropped.
- `TestReattach_ResumeKeepsBlocks`: after compaction, `session.Load` of the file gives a history with the re-attached block.
- `TestReattach_RejectCheckUsesSummaryOnly`: a summary shorter than the old messages is accepted even when the re-attached text makes the new message longer.

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./gohome/internal/agent/ -run TestReattach`
Expected: FAIL

- [ ] **Step 3: Implement**

- Tool results: map `ToolUseID -> InputJSON` of `BlockToolUse` blocks with `ToolName == "skill"` in `old`; a `BlockToolResult` with a mapped ID and `!IsError` is a load of the `name` in that input.
- User and earlier re-attach blocks: any `BlockText` in a user message where `skills.ParseBlock` is ok.
- `kept` is `History[:prefixCount]` plus `History[splitIdx:]`; a skill with any copy there is skipped.
- In `compact`, only when `a.CompactCfg.ReattachSkills`: append `reattachBlocks(...)` to `summaryMsg.Content` after the reject check, and add their characters / 4 to `afterTokens`.
- `compactConfig` sets `ReattachSkills: s.SkillsReattach()`. Subagents already copy `CompactCfg` (`spawn.go:142`).
- Node: `{ID: "r_compact_reattach", Area: "agent_loop", Label: "skills.reattachOnCompact on? add the skills loaded in the summarized part to the summary (5,000 tokens each, 25,000 in total; skipped when still in the kept messages)", Anchor: "internal/agent.reattachBlocks"}` with edges `r_compact -> r_compact_reattach` (`summary accepted`).

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./gohome/internal/agent/ ./gohome/internal/tui/ -run 'TestReattach|TestCompact|Flowchart'`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add gohome/internal/agent gohome/internal/tui gohome/cmd/gohome
git commit -m "feat(agent): optional skill re-attach after compaction

Generated with AI"
```

---

### Task 10: Docs, records and full checks

**Files:**
- Modify: `README.md` (new Skills section; `skills` block in the settings table)
- Modify: `AGENTS.md` (add `internal/skills` under Key packages)
- Modify: `docs/ADR.md` (ADR-026: skill loading, Status Implemented, listing the §20 calls as decisions)
- Modify: `docs/TODO` (item 2 points to the design file)
- Regenerate: `docs/design/gallery.html`, `docs/design/flowchart.html`

- [ ] **Step 1: Write the docs**

README Skills section covers: the two folders, the frontmatter rules (§8), the size limits, `/<skill-name>`, `/skills`, the `skills` settings block with defaults, and that writes to skill folders always ask.

- [ ] **Step 2: Regenerate the design pages**

Run: `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`
Expected: PASS; `docs/design/` changes.

- [ ] **Step 3: Run every check CI runs**

Run: `go vet ./gohome/... && go vet -tags e2e ./gohome/... && golangci-lint run ./gohome/... && go test -race ./gohome/... && go mod tidy -diff`
Expected: no output from vet, lint and tidy; all tests PASS.

- [ ] **Step 4: Check the size guard**

Run: `GOOS=linux GOARCH=amd64 go build -ldflags "-s -w" -o bin/gohome-linux ./gohome/cmd/gohome && bash .github/scripts/size-guard.sh bin/gohome-linux`
Expected: `size=...KB (limit 22528KB)` and exit 0. Compare with the size on `main` and note the change in the commit message.

- [ ] **Step 5: Live test**

Use the `gohome-full-test` skill against a local endpoint only. Check: the model loads a skill on its own for a matching task; `/<skill-name> <task>` works; `/skills` lists skills and warnings; `/compact` with `reattachOnCompact` off and on; a subagent can load a skill; a headless `--prompt` run can load a skill.

- [ ] **Step 6: Commit**

```bash
git add README.md AGENTS.md docs
git commit -m "docs: skill loading README, ADR-026 and design pages

Generated with AI"
```
