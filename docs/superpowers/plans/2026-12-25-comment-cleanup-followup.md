# Comment Cleanup Follow-up Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task.

**Goal:** Fix the high and medium findings of the comment cleanup review, give every package a short go doc line, and hold the hidden rules in names, types and tests instead of comments.

**Spec:** `docs/reviews/2026-12-25-comment-cleanup-review.md`. Each task lists finding IDs. The finding text is the requirement; the decisions in the task settle what the finding leaves open. To print one finding:

```sh
awk -v id=C1 '/^#### |^### |^## /{p=($2==id)} p' docs/reviews/2026-12-25-comment-cleanup-review.md
```

**Scope:** 106 findings (13 high, 44 medium, 49 low). 60 are fixed here. 45 go to `docs/FOLLOWUP_TASKS.md` as 44 items (B7 and E14 are one): see Task 2. F14 needs no work.

**Branches:** seven, each stacked on the one before. Merge them in order.

| Branch | Tasks |
|---|---|
| `docs/comment-cleanup-rules` | 1, 2 |
| `fix/review-small-high` | 3, 4, 5 |
| `fix/review-run-state` | 6, 7, 8 |
| `fix/review-guard` | 9, 10, 11 |
| `fix/review-requests` | 12, 13, 14 |
| `fix/review-untrusted-text` | 15, 16 |
| `fix/review-tui-views` | 17, 18, 19 |

## Global Constraints

- Hold a rule with a name, a type or a test first. Add a code comment only if none of those can hold it and a reader would break something without it.
- Every new comment is 7 words or less, in total. This counts for test files too. Do not change the nine comments that were kept.
- Every behaviour fix starts with a failing test.
- KISS: the smallest change that fixes the finding. No refactoring outside the finding.
- No migrations or fallbacks for files or settings of older gohome versions. At most, warn and skip.
- Check `docs/ADR.md` before changing a decision. If a fix changes what an ADR says, update that ADR in the same task.
- A change to a setting, flag, key, command or visible behaviour updates the matching file in `docs/` (see AGENTS.md, "Ways of working").
- A change to a decision path updates the nodes in `gohome/internal/tui/flowchart_nodes_*_test.go`. Do not commit regenerated files in `docs/design/`: they are regenerated once per branch.
- Docs use clear, simple English. No emojis.
- E2E tests use a local endpoint only, never a public API.
- Before the task is done, these pass: `go vet ./gohome/...`, `golangci-lint run ./gohome/...`, `go test ./gohome/...`, and `GOOS=windows go vet ./gohome/...`.

---

## Task 1: go doc lines and hidden rules

**Findings:** X1. No behaviour change.

- Add a package comment to each of the 26 packages, in the file named after the package or its main file. Check each line against the code first. Use:
  - `// Command gohome is a terminal coding agent.` (main)
  - `// Package agent runs the model loop.`
  - `// Package autoclass judges calls for auto mode.`
  - `// Package clipboard reads copied files and images.`
  - `// Package config loads and merges settings files.`
  - `// Package control serves a session over JSON.`
  - `// Package guard approves or blocks tool calls.`
  - `// Package headless runs prompts without a TUI.`
  - `// Package image checks and resizes images.`
  - `// Package imagetest makes images for tests.`
  - `// Package lexers holds chroma's compressed lexers.` (in gohome's own file, not one copied from chroma)
  - `// Package llm builds clients per wire format.`
  - `// Package anthropic speaks the Anthropic wire format.`
  - `// Package common holds shared client code.`
  - `// Package llmtest fakes a model client.`
  - `// Package openai speaks the OpenAI wire format.`
  - `// Package session stores sessions as JSONL.`
  - `// Package sessiontest writes session files for tests.`
  - `// Package skills finds and loads Agent Skills.`
  - `// Package sysprompt builds the system prompt.`
  - `// Package tools holds the model's tools.`
  - `// Package toolstest fakes session state for tests.`
  - `// Package tui is the terminal interface.`
  - `// Package style holds the TUI theme.` (correct it if the package holds something else)
  - `// Package tuitest holds TUI test helpers.`
  - `// Package vision checks model image support.`
- Do not add comments to exported functions or types.
- X1: rename the eight functions with the suffix `Locked`. Check each caller holds the named lock.
- Add these six comments, each only after checking that it is true and that no test or name already holds the rule. Leave one out if it fails that check, and say so in the report:
  - `tui/frontend.go`, `sendMu`: `// Never take sendMu inside Update.`
  - `control/control.go`, `outMu`: `// Lock order: mu, then outMu.`
  - `cmd/gohome/tui.go`, `go p.Quit()`: `// Quit blocks inside the update loop.`
  - `session/lock_windows.go`, `lockOverlapped`: `// Locking byte 0 would block readers.`
  - `session/writer.go`, `os.Truncate`: `// Windows cannot truncate O_APPEND handles.`
  - `agent/compact.go`, `summaryRequestMessages`: `// Real turns confused local models.`
- Add a test in `internal/control`: a line that is not valid JSON and holds `sudo_password` gets a reply without the password (`malformed`).
- `AGENTS.md`, "Ways of working": add the comment rule (the first two Global Constraints) in two or three sentences, and say that each package has a one-line package comment.

## Task 2: Follow-up list, ADR and TODO

**Docs only.** Runs beside Task 1, so do not touch `AGENTS.md` or any `.go` file.

- `docs/FOLLOWUP_TASKS.md`: replace every `file.go:line` and bare `:line` reference with the function, type or constant name, after finding it in the code. The comment cleanup made the numbers stale. Say in the intro that references use names, not line numbers.
- Update items that this plan changes: 52 (the zero-usage case is A3) and 97 (E4 adds the size and file type limits, but not the shell folder).
- Add the deferred findings as new items from number 99, in the matching section, most important first. Each item: the problem in one or two sentences, and the finding ID with a link to the review. Do not copy the whole finding. Update "next:".
  - A4, A9, A10, A11, A12, A13, A14
  - B7 with E14 (one item), B8, B9, B10, B11, B12, B13
  - C10, C12, C13, C14, C15, C16
  - D7, D8, D9, D10, D11, D12, D13, D14, D15
  - E10, E12, E13, E15, E16
  - F10, F11, F12, F13
  - G10, G11, G12, G14, G15, G16
  - Mark "needs a decision": B7 with E14 (ADR-017, ADR-024), A12 (ADR-024), D14 (ADR-029). Mark C10 "needs a Windows machine".
- `docs/ADR.md`: add ADR-036, how whitelist patterns are judged: a rule is judged by its literal prefix, one that leaves the command word open is refused, and commands with `$'`, `${`, an unbalanced quote or an unquoted `{ [ * ?` never match. Read `guard/interp.go`, `guard/compile.go` and `docs/APPROVALS.md` first. Same layout as the other ADRs.
- `docs/TODO`: add a short section that points to this plan.

---

## Task 3: Guard and command-line fixes

**Findings:** C1, B1, B2, B3.

- C1: `~/build` and `$HOME/build` stay allowed.
- B1: one small helper in `headless`, used by `Decide`, `askCaller` and control mode. Change the case "plain with password" in `TestPolicyDecisions`.
- B2: mask every header value. Do not change the settings map in place.
- B3: print the error after `finish` and return `exitError`. A detached run, a lost terminal and Ctrl+C keep their exit codes. Copy the pty test of the viewer.

## Task 4: Context warning, draft and edit preview

**Findings:** E1, E2, E4 with F4. Files in `internal/tui` other than the settings editor and session browser, and `tools/edit.go`.

- E1: remove `warned80`, `warned95` and the stored text. Work out the notice when it is drawn.
- E2: keep the draft when the view is `Completed`. Up, Down and Enter act on the timeline there, also with a draft. Typed text does not go to the hidden editor.
- E4, F4: one shared helper in `tools` that reads only a regular file up to a size limit, used by the diff preview and by `EditTool.Execute`. Use an existing size limit of the tools package if one fits; else 10 MB, as a named constant. When the preview cannot read the file, the prompt says so. Move the `ctrl+y` copy into a `tea.Cmd` with the 5 second limit of the clipboard read.

## Task 5: Settings dialog crash and session list

**Findings:** F1, G1. Files: `settings_editor_render.go`, `session_browser.go` and their tests.

- F1: tests for both reproduced cases.
- G1: the title stays on one row, at most 40 columns.

---

## Task 6: Session file after a cut-off line

**Findings:** D1.

- `OpenWriter` writes a newline first when the file does not end in one. The writer does the same after a short write.
- `load` logs each line that does not decode, and drops tool results with no matching call.

## Task 7: Agent: unread messages and empty replies

**Findings:** A1, A2, A8. Files in `internal/agent`.

- A1: do not read the steer channel once a call was denied with stop. Change `TestRun_DenyStopWithSteerSendsNoUserPair`. Check that the TUI and control mode give the message back, for the main run and for a subagent.
- A2: on an empty reply, store and save an assistant message `[Empty reply]` and show a notice.
- A2, A8: track the last reply text of the child during its run. An empty last reply gives the parent the "(no text reply)" text, never an older text.
- Update the flowchart nodes for both paths. Record the empty reply in ADR-027.

## Task 8: Cancel and run state in the TUI

**Findings:** E3, E9. Files in `internal/tui` and `cmd/gohome/loop.go`.

- E9: one run state on the Model (idle, running, stopping), changed in one start and one end function. Keys, slash commands and the spinner read only that. While stopping: `/new` and `/resume` say that the run is still stopping, `/cancel` adds no second "Cancelled." line, Ctrl+C does not offer to quit, and a late text delta does not set the run back to running.
- E3: a cancel belongs to an input. A message that waits when the user cancels does not run and goes back into the editor. A cancel that comes just after a run ended does not hit the next message.
- Test the race paths with `-race`.

---

## Task 9: Guard rules and suggestions

**Findings:** C2, C5, C8, C11, G13.

- C2: one shared list of wrappers and one of keywords, used by the denylist, the sudo check and `interp.go`. A test loops over all of them.
- C5, C11: refuse a git flag before the subcommand that is not on a known list. Refuse `clone -c` and `clone --config`.
- C8: one function that `Suggest` and `Allows` both call.
- G13: `Suggest` returns the warning too, and the prompt shows it from the start.
- Update `docs/APPROVALS.md` and ADR-036.

## Task 10: Skill folder check and line ends

**Findings:** C3, C9. Files: `guard/configdir.go`, `tools/edit.go` and their tests.

- C3: compare by `os.SameFile` on the existing parents, as well as by name.
- C9: convert the new text when the file uses CRLF only. A file with mixed line ends stays as it is.

## Task 11: Guard failures that the user must see

**Findings:** C4, C6, C7, C17. Runs after Tasks 9 and 10.

- C4: `Denylist.Warnings()`, shown where the whitelist warnings are shown, in all frontends. The defaults stay when the global file is malformed or has no `shell` key. Only an explicit `"shell": []` turns them off.
- C17: drop the error results that are never set.
- C6: allow `_` in a host, and turn a non-ASCII host into punycode with `golang.org/x/net/idna` (already a direct dependency module). Replace the empty pattern as "every URL" with an explicit field on the decision. The user can still choose every URL on purpose, as ADR-021 and the prompt say.
- C7: `Decision.SaveError`, and a notice from the agent. The call is still allowed once.
- Check the Windows binary size: `GOOS=windows GOARCH=amd64 go build -o <temp file> ./gohome/cmd/gohome`, then `.github/scripts/size-guard.sh <temp file>`. Report the size before and after.
- Update `docs/APPROVALS.md` and `docs/CONFIGURATION.md`.

---

## Task 12: Streams and retries

**Findings:** D3, D4, D5, D6. Files in `internal/llm`, and the notice in `internal/agent/turn.go`.

- D3: a 200 reply that is not an event stream is an error that is not retried and shows the content type and the first 200 bytes. Some local servers send streams with a wrong or missing content type, so decide by the body: an error only when the body ends with no SSE frame. Add a note to ADR-010.
- D4: all five cases, with a test each.
- D5: wait at least the policy delay.
- D6: a notice for each known stop reason, and a general one for an unknown reason. No notice for the normal ends (`end_turn`, `stop`, `tool_use`, `tool_calls`, `stop_sequence`).

## Task 13: Settings checks, classifier reload and headless input

**Findings:** D2, B4, B5, B6.

- D2: `validate` runs the `Check` of each field that is set. The error names the key and the allowed range. The setup wizard's repair mode (ADR-020) handles such a file.
- B5: rebuild the classifier client when the model config it uses changed. Add a note to ADR-028.
- B4: stop catching signals after the first one.
- B6: `userBlocks` in the agent drops blank text. Headless answers an empty message with a `warning` line, and control mode keeps its refusal. Update `docs/HEADLESS.md`.

## Task 14: Token count, classifier input and tool errors

**Findings:** A3, A5, A6, A7. Files in `internal/agent` and `internal/autoclass`.

- A3: a reply with zero input counts clears the mark.
- A5: send `url` and `query` in full. Other long fields keep the first 3 KB and the last 1 KB. The system prompt says that a cut field hides content, and that hidden content is a reason for doubt. A test checks that each name in the list exists in a tool schema. Update `docs/APPROVALS.md`.
- A6: write the model change again after the cut.
- A7: turn the error into an error result.

---

## Task 15: Text that the user types or approves

**Findings:** F5, F6, F8, E11.

- F5: `wrapSingleLine` keeps the spaces at the start of the text's own lines. Check the snapshots by eye before updating them.
- F6, E11: clean the text once, in one editor function used by `SetValue` and `InsertText`, so the value sent is the text shown. Control characters are shown, not hidden. A paste into a list filter becomes one line.
- F8: one one-line input, shared by the wizard and the settings editor: it cleans on paste, masks a key and keeps the end in view.

## Task 16: Text from project files and tool input

**Findings:** F9, G2, G9.

- F9, G9: clean the text where it enters the view (`showControls`, no line breaks in cells), in the settings editor, `NewTextOverlay` and the model name in the status bar.
- G2: list the other keys of the input below the main argument. `v` shows everything. Update ADR-035 and the snapshots.

---

## Task 17: Editor and file search

**Findings:** E7, G3, G4, G8.

- E7: check the popup once, after any change of the editor text.
- G3, G4: as suggested.
- G8: match the query against the relative path in both searches, ignoring case, with the same results at the time limit. fd is not installed on this machine: test the arguments, and test `walkFiles` for real.

## Task 18: Chat view

**Findings:** E5, G5, G6, G7.

- G5, G6: at most 3 rows on the screen while collapsed, with the "enter to expand" hint whenever something was cut.
- G7: always the bottom line of the viewport.
- E5: put a theme counter in the cache check.

## Task 19: Dialogs and model list

**Findings:** E6, E8, F2, F3, F7.

- E6: use `m.configName`, and delete both overwrites of `DefaultModel`.
- E8, F2: the settings editor and the wizard get their height from `renderInputRegion` on every frame. In the wizard, shorten the summary and banner first, never the list with Save and Cancel.
- F3: read the file again before writing. If it changed, do not write: show an error and offer a reload. Read the files again after `$EDITOR` ends with an error. Update ADR-028.
- F7: `agent` exports a skip kind on the tool result. The TUI does not match text.

---

## Finish

For each branch: merge its tasks, regenerate `docs/design/`, run all checks, and review the branch. Branches `fix/review-run-state` and `fix/review-requests` also get a live test with the `gohome-full-test` skill on a local endpoint. Pushing, pull requests and merges to `main` are up to the user.
