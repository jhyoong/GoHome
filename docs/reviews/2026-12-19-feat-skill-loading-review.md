# Branch review: feat/skill-loading

- Date: 2026-12-19
- Range reviewed: f2624aa..72dfcb7, by a fresh reviewer, against `docs/reviews/2026-12-19-skill-loading-design.md` and `docs/reviews/2026-12-19-skill-loading-plan.md`
- Verdict: ready to merge with fixes. No critical issues.

## Fixed on the branch

| Finding | Grade | Fix | Test |
|---|---|---|---|
| A skill folder symlinked into `.agents/skills` (the setup the README recommends) was not protected from `write` and `edit`: the write target resolves to the link's target, outside `.agents/skills` | Important | `newGuard` also protects the resolved folder of every skill found, disabled ones included (61e6b4b) | `TestNewGuard_SymlinkedSkillFolderWritesAsk` |
| Folder names with terminal escape codes reached the terminal through scan warnings, `/skills` and headless stderr | Important | Paths and error text with a character that cannot be shown are quoted (9ee5269) | `TestScan_NoControlCharsInText` |
| `SKILL.md` was read whole at startup with no limit, and `Load` blocked on a FIFO swapped in after startup | Minor, raised to Important (low RAM is GOAL.md goal 5) | One reader refuses a non-regular file and a file over 100 KiB and never reads more; Scan skips such a file with a warning (7a6e29b, cf2b3d6) | `TestScan_TooLargeSkipped`, `TestLoad_NotRegularFile` |
| `/skills` did not show the built-in name warning (design section 16) | Minor, raised to Important (missing planned behavior) | The warning is added to the set's warnings at TUI startup (56cc7ff) | `TestTUISkillWarnings` |

## Deferred (minor)

1. An alias folder that sorts before the real folder gets a false "differs from the folder name" warning, and with no `name` key the skill takes the link's name (`skills/scan.go`). Fix: accept either the link name or the resolved folder name.
2. Two skills from the same source with one frontmatter name get the wording "a project skill has the same name" (`skills/scan.go`). Fix: name the other skill's path.
3. A live `/<skill-name>` message shows no sign the skill loaded; only the resume view shows `Loaded skill: <name>` (`agent/run.go`). Fix: emit a notice on success.
4. A UTF-8 BOM, or trailing spaces on a `---` line, skip the skill (`skills/scan.go` `frontmatter`). Other parsers may accept these.
5. No TUI snapshot of a resumed session with a skill block; unit tests on `historyToTimeline` cover the logic.
6. A symlinked skill folder that Scan skipped (for example, bad frontmatter) is not protected at its target, so a write through the link could make it valid for the next session.

## Set aside by the reviewer, and the ruling on each

- Project skill text from a cloned repo enters the prompt and loads without approval. Stands: design decisions, and the guard still governs every tool call.
- Shell writes into skill folders are not guarded. Stands: known limit (design section 12), follow-up 3.
- The slash palette gets very wide with many skills. Stands: it was already wider than the terminal with built-ins alone.
- A subagent task text that starts with the skill marker is treated as a skill block on resume and re-attach. Stands: the text is the model's own and gains no permission.
- `SKILL.md` matching follows the file system's case rules. Stands: an OS property.
- The bidi check is copied into `internal/skills`. Stands: `internal/skills` may not import `tools`.
- Re-attach stops at the first skill over the total cap. Stands: at least five full-size skills always fit.
- The `/skills` callback reads `a.settings` while the setup wizard can reload settings. Stands: the wizard changes neither.

## Decisions made during implementation

- `SetConfigDirs` stores each folder resolved like a write target (`resolvePath`). A folder that does not exist yet, under a symlinked parent, was not matched before; this also closes the same gap for a missing `./.gohome`.
- A `SKILL.md` over 100 KiB is skipped at startup with a warning, since the tool could never return it.
- The TUI tool header shows `skill <name>`.
- `/skills` also prints the folders scanned, and `No skills found.` when empty.
- On resume, a skill block shows as a notice line after the user entry.
