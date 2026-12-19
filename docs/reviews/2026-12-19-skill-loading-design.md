# Skill loading: design

- Date: 2026-12-19
- Status: Implemented in #100 (v1.0.0-dev5), ADR-026
- Tracked: `docs/TODO` plan item 2 ("SKILL files loading"), removed when done
- Background: `skill-info.md` (how five harnesses load skill files)
- Related records: ADR-004 (settings merge), ADR-008 (headless denies by default), ADR-019 (system prompt sections), ADR-025 (128k context window minimum)

## 1. Why

gohome has no way to give the model reusable instructions for a kind of task. Other harnesses use skill files for this: a folder with a `SKILL.md` file that holds a name, a description and instructions. The model sees a short list of skills and loads the full text only when a task needs it.

gohome should follow the pattern that most harnesses share, so a skill written for one of them works in gohome without changes.

## 2. Goals

- Find skills in the shared `.agents/skills` folders, in the project and in the user's home folder.
- Show the model a list of skills (name and description) in the system prompt.
- Let the model load a skill's full text with a `skill` tool.
- Let the user load a skill by typing `/<skill-name>`.
- Give subagents the same skills.
- Let the user choose, in settings, whether loaded skills are re-attached after compaction.

## 3. Non-goals

- Reading `.claude/skills`, `.opencode/skills`, `.gemini/skills` or any other harness's own folder. Users can symlink a skill into `.agents/skills`.
- Harness-specific frontmatter fields (`when_to_use`, `context: fork`, `metadata.openclaw`, and so on). They are ignored.
- Text processing before loading: no `$ARGUMENTS`, no `${CLAUDE_SKILL_DIR}`, no `` !`command` `` output. The body is delivered as written.
- Pre-approved tools. `allowed-tools` is read and ignored. The guard stays in charge of every tool call.
- Watching skill folders for changes, or rescanning during a run.
- Searching parent folders or nested project folders for skills.
- A skill marketplace, installer or `skills add` command.
- Running a skill in a subagent.

## 4. Anti-goals

The feature fails, even if it works, if:

- A skill can widen what the model may do without the user's approval.
- A project's skills can change gohome's behaviour in later sessions without the user seeing the write.
- The skill list grows without limit and crowds out the conversation.
- A skill in the shared format works in other harnesses but not in gohome because gohome is stricter than the standard about fields it does not use.

## 5. Constraints

- Keep it simple (KISS). One scan at startup, one new package, one new tool.
- gohome targets models with a context window of at least 128k tokens (ADR-025). Size limits are set for that.
- The CI binary size guard is 22 MB. A new dependency must fit.
- The `agent` package must not import `tui` (existing rule).
- Settings follow ADR-004: project settings override only the keys they set, and lists are replaced.
- When a change adds a decision path, update the flowchart nodes and regenerate `docs/design/` (AGENTS.md).
- No migrations or fallbacks for old gohome state.

## 6. Decisions made with the user

| Decision | Source |
|---|---|
| Follow the pattern most harnesses share | User |
| Read `.agents/skills` only, in the project and the home folder. No `.claude/skills` | User |
| Subagents get the skill list and the `skill` tool | User |
| The skill list is part of the system prompt and is sent with every request | User |
| After compaction, the default is to let the model load a skill again. Re-attach is a setting the user turns on | User |

Everything else below is a design call, listed again in section 20 for review.

## 7. Skill files and folders

A skill is a folder that holds a file named exactly `SKILL.md`:

```
.agents/skills/release-notes/
  SKILL.md
  references/format.md
  scripts/check.sh
```

gohome looks in two places, one level deep:

| Source | Folder |
|---|---|
| Project | `<cwd>/.agents/skills/<name>/SKILL.md` |
| User | `~/.agents/skills/<name>/SKILL.md` |

- `<cwd>` is the folder gohome starts in, the same folder it reads `./.gohome` from. Parent folders are not searched.
- gohome follows symlinks, both for skill folders and for `SKILL.md`. A skill reached by two paths loads once.
- Hidden folders (names starting with `.`) are skipped.
- A missing `.agents/skills` folder is not an error.
- If a project skill and a user skill have the same name, the project skill wins. The user skill is skipped with a warning.

## 8. Frontmatter

`SKILL.md` starts with YAML frontmatter between `---` lines. The opening `---` must be on line 1.

```markdown
---
name: release-notes
description: Writes release notes from the git log. Use when preparing a release or updating CHANGELOG.md.
---

Instructions for the model...
```

Fields:

| Field | Rule in gohome |
|---|---|
| `name` | Optional. If missing, the folder name is used. Must match the standard: 1 to 64 characters, lowercase letters, digits and single hyphens, no hyphen at the start or end. A name that breaks this rule skips the skill with a warning. A name that differs from the folder name loads, with a warning. |
| `description` | Required. A skill without one is skipped with a warning. Cut at 1,024 characters for the list. Control and bidi characters are removed. |
| `license`, `compatibility`, `metadata`, `allowed-tools` | Accepted and ignored. |
| Any other key | Ignored. Not an error. |

- Frontmatter that does not parse skips the skill with a warning.
- The body is everything after the closing `---`. It is not read at startup, only when the skill is loaded.
- Use a YAML library to parse the frontmatter, not a hand-written parser. Descriptions often use quoted strings or block scalars (`>` and `|`). `go.yaml.in/yaml/v3` is the maintained fork of `gopkg.in/yaml.v3`. Check the binary size against the size guard.

## 9. The skill list in the system prompt

The skill list is a new section of the system prompt (ADR-019), named `skills`.

- Order of sections: identity, tools, style, environment, **skills**, append. `append` stays last.
- The section is left out when skills are turned off or none are found.
- Skills are sorted by name, so the prompt is the same on every run and prompt caching works.
- Suggested text (the builder may adjust the wording):

```
Skills hold instructions for specific kinds of tasks. When a task matches a skill's description, call the skill tool with the skill's name before you start, and follow the instructions it returns. If a skill's text is already in the conversation, follow it without loading it again.

<available_skills>
<skill><name>release-notes</name><description>Writes release notes from the git log. Use when ...</description></skill>
</available_skills>
```

- Names and descriptions are XML-escaped.
- Size cap: the `<skill>` entries together may use at most 8,000 characters (about 2,000 tokens, under 2% of a 128k window). Entries are added in sorted order until the next one would pass the cap. That skill and every skill after it are left out of the list, and a warning names them. A skill left out of the list can still be loaded with the `skill` tool or `/<skill-name>`.
- `/systemprompt` and `--show-system-prompt` show the section with a header such as `[skills: 4 found]`, `[skills: none found]` or `[skills: off]`.
- `systemPrompt` settings have no field for this section. `skills.enabled` turns it off.

## 10. The `skill` tool

A new tool, `skill`, in `internal/tools`.

- Input: `{"name": "<skill-name>"}`.
- Registered only when skills are on and at least one skill was found.
- On each call it reads `SKILL.md` again from disk, so an edited body applies without a restart. A changed name or description needs a restart.
- A `SKILL.md` larger than 100 KiB (the `read` tool's output limit) returns an error result that says the file is too large. The body is never cut silently.
- Output, on success:

```
<skill name="release-notes" dir="/abs/path/.agents/skills/release-notes">
Paths in this skill are relative to /abs/path/.agents/skills/release-notes.

Files in this skill:
references/format.md
scripts/check.sh

...the body, as written...
</skill>
```

- The file list holds up to 20 paths relative to the skill folder. Hidden files and `SKILL.md` are left out.
- An unknown or disabled name returns an error result that lists the available skill names.
- A file that can no longer be read returns an error result with the reason.
- Extra files are read with the existing `read` tool, and scripts are run with `shell`. Both go through the guard as usual. A user skill lives outside the project, so in normal mode these reads ask for approval unless `read` is whitelisted.
- The timeline shows the call like other tools, for example `skill: release-notes`.
- Calling `skill` again for a skill already loaded returns the full text again. There is no "already loaded" check.

## 11. User trigger: `/<skill-name>` and `/skills`

### `/<skill-name>`

- When a message's first word is `/<name>` and `<name>` is a found skill, gohome loads that skill into the message.
- This happens in `agent.addUserMessage` (`gohome/internal/agent/run.go`). Every typed message goes through it: a new run, a queued message, a steer and a headless `--prompt`. So `/<skill-name>` works in all of them without TUI changes to the send path.
- The user message gets two text blocks:
  1. A skill block: a marker line, then the same text the `skill` tool returns. Suggested marker: `[Skill loaded by user: release-notes]`.
  2. The user's text as typed, including `/release-notes`.
- If the skill cannot be loaded (file gone, unreadable or over 100 KiB), the message is sent as typed and a notice says why. The run does not fail.
- Built-in commands are handled by the TUI before the text is sent, so the agent never sees them and needs no built-in check.
- A disabled skill, or any name that is not a found skill, is not expanded. The message is sent as plain text, as an unknown `/word` is today.
- Built-in commands win. A skill named like a built-in command (`model`, `help`, ...) still loads, and the model can use it, but `/<name>` runs the built-in. Startup shows a warning for it.
- The TUI already sends an unknown `/word` as plain text, so the TUI needs only two changes:
  - The slash palette and Tab completion list skill names after the built-in commands.
  - When a session is shown again (`/resume`), a skill block is shown as one line, such as `Loaded skill: release-notes`, not as the full text.

### `/skills`

A new built-in command. It shows, like `/systemprompt` does:

- each found skill: name, source (project or user), path, and whether it is in the list, left out by the size cap, or disabled in settings
- each warning from the scan (skipped files and why)
- `Skills are turned off` when `skills.enabled` is `false`

## 12. Guard rules

- **The `skill` tool is always allowed**, in every mode: normal, yolo, auto and headless. It takes only a skill name, has no side effects, and can only return the text of a skill found at startup. Add the step after the denylist and config-write checks in `Guard.check` (`gohome/internal/guard/check.go`), with its own decision reason, so the flowchart can show it. Without this step, headless runs would deny every skill call (ADR-008).
- **Writes to the skill folders always ask.** Add `<cwd>/.agents/skills` and `~/.agents/skills` to `SetConfigDirs` in `newGuard` (`gohome/cmd/gohome/app.go`). A skill the model writes would steer later sessions, the same risk as a write to `.gohome`. The approval label `not for gohome config files` (`gohome/internal/tui/approval.go`) should cover skill files too.
- Known limit, the same as for `.gohome` today: the protection covers the `write` and `edit` tools, not `shell`. A shell command that writes to a skill folder goes through the normal shell rules.
- Skills cannot pre-approve tools. `allowed-tools` is ignored.

## 13. Subagents and headless mode

- Subagents get the skill list and the `skill` tool without extra wiring. A child's prompt comes from `a.Prompt.WithIdentity(...)` and its tools from `a.Tools.Without("subagent")` (`gohome/internal/agent/spawn.go`). Check this with a test.
- The `/<skill-name>` expansion needs the found skills on the `Agent`. Copy them to the child agent in `spawn.go` too, so a steer to a subagent can use `/<skill-name>`.
- Headless runs scan skills, include the list in the prompt, register the tool, and expand `/<skill-name>` in the prompt. Scan warnings go to stderr, as other headless warnings do.

## 14. Compaction

Compaction keeps the first 2 and the last 4 messages and summarizes everything between them (`gohome/internal/agent/compact.go`). A skill loaded in the summarized part is lost from the history.

### Default: `skills.reattachOnCompact: false`

No change to compaction. The skill list is still in the system prompt, so the model can call `skill` again when it needs the instructions.

### Setting on: `skills.reattachOnCompact: true`

After a summary is accepted, and before the history is replaced:

1. In the messages being summarized, find:
   - successful `skill` tool results (not `IsError`). The skill name comes from the `<skill name="...">` first line of the result.
   - skill blocks in user messages (`/<skill-name>`)
   - skill blocks re-attached by an earlier compaction (they sit in the old summary message, which is part of the summarized range)
2. Keep only the latest copy of each skill.
3. Skip a skill that has any copy in the kept messages (the first 2 or the last 4). It is still in the history.
4. Use the stored text. Do not read the file again.
5. Caps, counted as characters / 4, the same estimate `compact.go` uses: 5,000 tokens per skill and 25,000 tokens in total. Take the most recently loaded skills first. A skill over the per-skill cap is cut, with a last line such as `[Cut at 5,000 tokens. Call the skill tool for the full text.]`. Skills past the total cap are dropped.
6. Add each skill as its own text block after the summary text, in the summary message, with a marker line such as `[Skill re-attached after compaction: release-notes]`, so step 1 finds it next time.

Notes:

- The check that rejects a summary that is not shorter than the old messages compares the summary only, as now.
- The `AfterTokens` count includes the re-attached text.
- No change is needed for saving or `/resume`. The compaction event already stores the full new history (`session.Compaction.History`), and loading uses it.
- Subagent compaction uses the same code, so the setting applies there too.

## 15. Settings

A new `skills` block in `settings.json`:

```json
"skills": {
  "enabled": true,
  "reattachOnCompact": false,
  "disabled": ["some-skill"]
}
```

| Key | Type | Default | Effect |
|---|---|---|---|
| `enabled` | bool | `true` | `false` turns off scanning, the list, the tool and `/<skill-name>`. `/skills` still works and says skills are off. |
| `reattachOnCompact` | bool | `false` | Re-attach loaded skills after compaction (section 14). |
| `disabled` | list of names | empty | Skills with these names are treated as not found, except that `/skills` lists them as disabled. |

- Merge per ADR-004: a project `skills` block overrides only the keys it sets. A project `disabled` list replaces the global one.
- `enabled` and `reattachOnCompact` need to tell "not set" from `false` (pointer fields, as other blocks do), and the defaults go in `defaults.go` / `Settings.WithDefaults()`.
- Settings changes apply after a restart, like the other settings that shape the agent.

## 16. Warnings

The scan returns a list of warnings. Each names the file and the reason:

- frontmatter does not parse
- missing description
- name breaks the naming rule
- name differs from the folder name (the skill still loads)
- a project skill hides a user skill with the same name
- a skill has the name of a built-in command (it still loads)
- skills left out of the list by the size cap

In the TUI they show as startup notices, the way whitelist warnings do (`gohome/cmd/gohome/tui.go`). In headless mode they go to stderr. `/skills` shows them again.

## 17. Code layout, docs and records

Suggested layout (the builder may change it):

- New package `internal/skills`: scan, parse, the list text, the size cap, loading a body, and the skill-block marker helpers. No dependency on `agent`, `tools` or `tui`.
- `internal/tools/skill.go`: the `skill` tool.
- `internal/sysprompt`: the new `skills` section in `Prompt`, `Text()` and `Describe()`.
- `internal/agent`: the `/<skill-name>` expansion in `addUserMessage`, and the re-attach step in `compact.go`.
- `internal/guard`: the always-allow step for `skill`.
- `internal/config`: the `skills` block, merge and defaults.
- `internal/tui`: `/skills`, palette entries, the one-line display of skill blocks.
- `cmd/gohome/app.go`: scan once in `newApp`, pass the result to the prompt, the tool registry, the agent, and the guard's protected folders.

Docs and records:

- New ADR entry for skill loading (next free number), Accepted, then Implemented.
- Flowchart: new nodes for the guard's `skill` step, the `skill` tool, `/skills`, the `/<skill-name>` path and the re-attach decision. Regenerate `docs/design/`.
- README: a Skills section with the folders, the frontmatter rules, the settings block and `/skills`.
- AGENTS.md: add `internal/skills` to the package list.
- `docs/TODO`: point item 2 at this file.

## 18. Testing

- `internal/skills`: table tests for parsing (valid, missing name, missing description, bad YAML, bad name, name differs from folder, extra fields, block-scalar description), the project-over-user rule, symlinks, hidden folders, the size cap and sorting.
- `internal/tools`: the `skill` tool output, the file list cap, unknown and disabled names.
- `internal/sysprompt`: the section order, the section left out when empty, `Describe()` headers.
- `internal/guard`: `skill` allowed in normal, auto, yolo and headless modes; writes to both skill folders ask.
- `internal/agent`: `/<skill-name>` expansion for a new message and a steer; a skill that fails to load sends the message as typed, with a notice; subagents get the list and the tool; re-attach on and off, including a second compaction, both caps, and skills already in the kept messages.
- `internal/config`: the merge and the defaults.
- TUI snapshot tests: `/skills` output, the palette with skill names, a resumed session with a skill block.
- Live test with the `gohome-full-test` skill against a local endpoint: the model picks a skill on its own, `/<skill-name>` works, and a forced `/compact` with re-attach on and off.

## 19. Left to the builder

- Exact wording of the skills section, markers, notices and `/skills` output.
- The YAML library, if `go.yaml.in/yaml/v3` does not fit the size guard.
- Function and type names, and the split between files.
- How `/skills` is laid out on screen.

## 20. Calls made without the user (for review)

These were not decided by the user. Check them while reading:

1. The project skill wins a name clash with a user skill.
2. Names must follow the standard's naming rule, or the skill is skipped. A name that differs from the folder name loads, with a warning.
3. A skill without a description is skipped.
4. The list is capped at 8,000 characters. Skills past the cap are left out of the list but can still be loaded.
5. The `skill` tool is always allowed, in every mode, including headless.
6. Writes to `.agents/skills` folders always ask for approval, like `.gohome`.
7. No rescan during a run. An edited body applies at once; a new skill or a changed description needs a restart. (Earlier in the discussion I said `/new` would rescan. This design drops that, because the agent's prompt is built once at startup and changing it mid-run would need new locking.)
8. `/<skill-name>` also works in headless `--prompt` and in steer messages. (Earlier I said TUI only. Doing the expansion in `addUserMessage` covers every path with one change, so limiting it would add code.)
9. The `skill` tool returns up to 20 file paths from the skill folder.
10. Re-attach caps: 5,000 tokens per skill and 25,000 in total, the same as Claude Code. These fit a 128k window (ADR-025).
11. A YAML library is added for frontmatter parsing.
12. A `skills.disabled` list turns off single skills.
13. A `SKILL.md` over 100 KiB is refused with an error result, not cut.
14. Loading a skill that is already loaded returns the full text again, with no "already loaded" check.
15. A `/<skill-name>` whose skill cannot be loaded sends the message as typed, with a notice, instead of failing the run.
