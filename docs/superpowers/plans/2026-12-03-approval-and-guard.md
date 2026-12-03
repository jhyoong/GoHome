# Approval, Deny Behavior and Guard Security Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Implement TODO items 84-91: headless approval policy and exit codes, three deny options, subagent stop and resume, and four guard security fixes.

**Architecture:** The guard gets two new outcomes (`DenyContinue`, `Refuse`) and a `Refused` flag on its decision. The headless frontend turns the `--approve` policy into those outcomes. The agent reports refused calls as an event and carries the denied call in a typed error, which `Spawn` turns into a normal result for the parent. Resume reloads the child's session file and appends to it.

**Tech Stack:** Go 1.26.9, Bubble Tea, standard library only (no new dependencies).

**Spec:** `docs/superpowers/specs/2026-12-03-approval-and-guard-design.md`. ADRs: ADR-008 and ADR-009 in `docs/ADR.md`.

## Global Constraints

- Go 1.26.9. No new module dependencies.
- All paths below are relative to the repo root. Go source is under `gohome/`.
- Messages to the model and the user are plain English with no emojis. Quoted texts in this plan and the spec are exact.
- No warnings or migrations for files written by older gohome versions.
- Commit messages end with the line `Generated with AI`.
- After each task: `go vet ./gohome/...` and `go test ./gohome/...` pass. Run `golangci-lint run ./gohome/...` before the last commit.
- Work on a new branch `feat/approval-guard` from `main` (bring the `docs/update-todo` commit along if it is not on `main` yet).

## Review Focus

1. **Case-insensitive file systems.** On macOS and Windows, `write` to `./.GOHOME/whitelist.json` or `./.gohome/../.gohome/x` must still count as a config write. Test in Task 2.
2. **Symlinks into `.gohome`.** A `write` to `link/whitelist.json` where `link` points to `.gohome` must count as a config write, including when the target file does not exist yet. Test in Task 2.
3. **Regex patterns that hide an interpreter.** `^(?:ba|z)sh`, `^b.sh`, `^.*`, `^python3?` must be refused like `^bash`. Test in Task 3.
4. **`ask` mode stdin interleaving.** A `user_message` or a wrong-id `approval_response` that arrives while waiting must not be lost or accepted. Test in Task 11.
5. **Resuming after the parent session was reopened.** A child resumed twice and then reloaded with `/resume` must link all three tool entries. Test in Task 10.

---

### Task 1: Guard outcomes and decision fields

**Files:**
- Modify: `gohome/internal/guard/guard.go`, `gohome/internal/guard/check.go`
- Test: `gohome/internal/guard/guard_test.go`

**Interfaces:**
- Produces:
  - `guard.DenyContinue ApprovalOutcome = "deny_continue"`, `guard.Refuse ApprovalOutcome = "refuse"`
  - `ApprovalRequest.ToolUseID string`, `ApprovalRequest.ConfigWrite bool`
  - `ApprovalDecision.Message string` (refusal text, used with `Refuse`)
  - `Decision.Refused bool` (policy refusal), `Decision.Summary string` (the `summaryFor` value, set on every decision)
  - `const guard.DenyContinueMsg = "The user denied this call. This was a user decision. Try a different approach."`
  - `Check` reads the tool_use ID with `tools.ToolUseIDFrom(ctx)` into `req.ToolUseID`. If importing `tools` from `guard` makes a cycle, add an equivalent ctx key in `guard` and set it in the agent instead.

- [ ] **Step 1: Write failing tests** in `guard_test.go`:
  - `TestCheckDenyContinue`: fake frontend returns `DenyContinue` -> `Decision{Allow:false, Reason:"user_denied_continue", DenyInfo: DenyContinueMsg}`, `Refused == false`.
  - `TestCheckRefuse`: frontend returns `{Outcome: Refuse, Message: "nope"}` -> `Allow:false, Reason:"policy_refused", DenyInfo:"nope", Refused:true`.
  - `TestCheckDenylistIsRefused`: a denylisted command -> `Refused == true`, `Reason == "denylisted"`.
  - `TestCheckSudoPasswordOnlyRefuse`: whitelisted sudo command, frontend returns `Refuse` with `Message` -> `Refused:true`, `DenyInfo` is the message.
  - `TestCheckSetsSummaryAndToolUseID`: shell `ls -la` with ctx carrying tool_use ID `tu1` -> `Decision.Summary == "ls -la"`, fake frontend saw `req.ToolUseID == "tu1"`.
- [ ] **Step 2:** Run `go test ./gohome/internal/guard/ -run 'TestCheck'`. Expected: FAIL (undefined names).
- [ ] **Step 3:** Implement. `askSudoPassword` passes a `Refuse` outcome through as a refused decision. `AllowAlways` with `req.ConfigWrite` set is treated as `AllowOnce` (no whitelist write).
- [ ] **Step 4:** Run `go test ./gohome/internal/guard/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(guard): add deny-continue and refuse outcomes`.

### Task 2: Config-dir writes always prompt (90), classify web_search (91)

**Files:**
- Create: `gohome/internal/guard/configdir.go`, `gohome/internal/guard/configdir_test.go`
- Modify: `gohome/internal/guard/check.go`, `gohome/internal/guard/auto.go`, `gohome/internal/guard/auto_test.go`, `gohome/cmd/gohome/main.go` (call `SetConfigDirs` for both TUI and headless guards)

**Interfaces:**
- Produces: `func (g *Guard) SetConfigDirs(dirs ...string)` (main passes `<home>/.gohome` and `<cwd>/.gohome`); `func isConfigWrite(dirs []string, tool string, input json.RawMessage) bool`.

- [ ] **Step 1: Write failing tests** in `configdir_test.go` (use `t.TempDir()` for both dirs):
  - `TestIsConfigWrite`: table. True for `write`/`edit` with path `<proj>/.gohome/whitelist.json`, `<home>/.gohome/settings.json`, relative `.gohome/x` (test chdirs to `<proj>`), `<proj>/sub/../.gohome/x`, a symlink `<proj>/link -> <proj>/.gohome` with `link/new.json` (file does not exist). False for `read`, `shell`, `<proj>/.gohomex/a`, `<proj>/src/a.go`.
  - `TestIsConfigWriteCaseInsensitive`: on `darwin` and `windows` only (`t.Skip` otherwise), `<proj>/.GOHOME/whitelist.json` -> true.
  - `TestCheckConfigWritePrompts`: with `write` whitelisted, yolo on, and auto on with a classifier that says safe, a write to `<proj>/.gohome/a` reaches the frontend with `req.ConfigWrite == true` and `req.SuggestedPattern == ""`. A denylisted shell command still returns `denylisted` first.
  - In `auto_test.go`, change the skip-list test to `read` and `subagent` only, and add `TestAutoClassifiesWebSearch`: the classifier is called for `web_search`.
- [ ] **Step 2:** Run `go test ./gohome/internal/guard/`. Expected: FAIL.
- [ ] **Step 3:** Implement. `SetConfigDirs` stores each dir made absolute and symlink-resolved (`filepath.EvalSymlinks`, keep the plain path if the dir does not exist). `isConfigWrite` reads `path` from the input, makes it absolute (`filepath.Abs`), resolves symlinks of the nearest existing parent, and checks it is inside a dir with `filepath.Rel` (not starting with `..`). Compare case-insensitively when `hostGOOS` is `darwin` or `windows`. In `check`, after the denylist: if a config write, set `req.ConfigWrite` and go straight to the frontend (skip yolo, whitelist, auto, sudo steps). Remove `web_search` from `autoSkipTools` and update its comment.
- [ ] **Step 4:** Run `go test ./gohome/internal/guard/`. Expected: PASS.
- [ ] **Step 5:** Commit `fix(guard): always prompt for writes to gohome config, classify web_search`.

### Task 3: Interpreter patterns and match-time checks (88)

**Files:**
- Create: `gohome/internal/guard/interp.go`, `gohome/internal/guard/interp_test.go`
- Modify: `gohome/internal/guard/compile.go` (skip refused patterns, keep warnings; match-time checks), `gohome/internal/guard/whitelist.go` if `AddProject` validates patterns

**Interfaces:**
- Produces:
  - `var interpreters` (set): `bash sh zsh dash ksh fish pwsh powershell cmd python python3 node deno bun perl ruby php lua awk gawk mawk env xargs nice nohup timeout exec eval command busybox`
  - `var destructive` (set, used by Task 4): `rm rmdir mv dd chmod chown kill pkill killall shred truncate mkfs`
  - `func ValidatePattern(pat string) (warning string, err error)`: `err` for refused patterns and invalid regexes, `warning` for allowed patterns that start with an interpreter.
  - `func (w *Whitelist) Warnings() []string`: one line per skipped pattern, `whitelist rule "<pat>" skipped: <reason>`.

- [ ] **Step 1: Write failing tests** in `interp_test.go`:
  - `TestValidatePatternRefused`: each of `^bash`, `bash`, `^bash `, `^python`, `^python3?`, `^env`, `^(?:ba|z)sh`, `^b.sh`, `^.*`, `^bash -c`, `^python -c`, `^node -e`, `^perl -e`, `^pwsh -Command`, `^pwsh -command`, `^powershell -EncodedCommand` returns a non-nil error.
  - `TestValidatePatternWarns`: `^python -m pytest`, `^bash scripts/build.sh` return nil error and a non-empty warning.
  - `TestValidatePatternPlain`: `^git status`, `^ls`, `^go test` return nil error and empty warning.
  - `TestCompileSkipsRefused`: `Compile` with shell `["^bash", "^git status"]` allows `git status`, does not allow `bash -c 'rm x'`, and `Warnings()` has one entry naming `^bash`.
  - `TestAllowsMatchTimeChecks`: with `^find`, `^git` whitelisted: `find . -name x` allowed; `find . -delete`, `find . -exec rm {} +`, `find . -execdir x`, `find . -ok x`, `find . -fprint out` not allowed; `git status` allowed; `git -c core.pager=x log`, `git --config-env=a=b log` not allowed.
  - `TestAllowsParenOnWindows`: set `hostGOOS = "windows"` (restore after): with `^echo` whitelisted, `echo (Remove-Item x)` not allowed. With `hostGOOS = "linux"` it is allowed.
- [ ] **Step 2:** Run `go test ./gohome/internal/guard/ -run 'TestValidatePattern|TestCompileSkips|TestAllowsMatch|TestAllowsParen'`. Expected: FAIL.
- [ ] **Step 3:** Implement `ValidatePattern` by probing, not by parsing the regex: normalize the pattern the same way `compileShellPattern` does, then for each interpreter `I` test it with `matchesWholeWord` against the probes `I` and `I <flag> x` for each code flag in `-c -e -E -r -p --eval --command -Command -command -EncodedCommand -encodedcommand`. Any match -> refused (`err`: `"<pat>" would let <I> run any code`). Otherwise, if it matches the probe `I x` for any `I`, or its `LiteralPrefix()` first word is an interpreter -> warning `this rule lets <I> run code from its arguments`. Compile calls `ValidatePattern` and skips refused ones. Match-time checks go in `Allows` after `hasShellOperator`: a `find` command containing any of `-exec -execdir -ok -okdir -delete -fprint -fprint0 -fprintf` as a word, or a `git` command with `-c` or `--config-env` (with or without `=`) before the first non-flag word. `hasShellOperator` also returns true for `(` when `hostGOOS == "windows"`.
- [ ] **Step 4:** Run `go test ./gohome/internal/guard/`. Expected: PASS.
- [ ] **Step 5:** Commit `fix(guard): refuse interpreter whitelist patterns and unsafe find/git forms`.

### Task 4: Safer suggested patterns (89)

**Files:**
- Modify: `gohome/internal/guard/suggest.go`, `gohome/internal/guard/suggest_test.go`

**Interfaces:**
- Consumes: `interpreters`, `destructive`, `ValidatePattern` (Task 3).

- [ ] **Step 1: Write failing tests** (update the existing table in `suggest_test.go`):
  - `rm -rf build` -> `^rm -rf build$`; `bash -c 'echo hi'` -> `^bash -c 'echo hi'$` (QuoteMeta applied); `python script.py` -> `^python script\.py$`; `python -m pytest -q` -> `^python -m pytest`; `ls` -> `^ls$`; `cat a.txt b.txt` -> `^cat a\.txt`; `git status --short` -> `^git status`; `npm run build x` -> `^npm run build`.
  - `TestSuggestNeverRefused`: for a list of 20 mixed commands (include every interpreter and destructive name with one argument), `ValidatePattern(Suggest(...))` returns nil error.
- [ ] **Step 2:** Run `go test ./gohome/internal/guard/ -run TestSuggest`. Expected: FAIL.
- [ ] **Step 3:** Change `buildPrefix` and `Suggest`: exact full command ending in `$` for interpreters, destructive commands, `python`/`python3` without `-m`, and one-word commands. Otherwise the first two words. Keep the known-tool rules. Update the doc comment.
- [ ] **Step 4:** Run `go test ./gohome/internal/guard/`. Expected: PASS.
- [ ] **Step 5:** Commit `fix(guard): suggest narrower whitelist patterns`.

### Task 5: Agent reports refused calls and carries the denied call

**Files:**
- Modify: `gohome/internal/agent/errors.go`, `gohome/internal/agent/events.go`, `gohome/internal/agent/run.go`
- Test: `gohome/internal/agent/run_test.go`

**Interfaces:**
- Consumes: `Decision.Refused`, `Decision.Summary`, `DenyContinue` (Task 1).
- Produces:
  - `type DeniedError struct { Tool, Summary string }` with `Error()` returning `tool call denied by user: <tool> "<summary>"` and `Is(target error) bool` true for `ErrToolDenied`.
  - `EventToolRefused EventKind = "tool_refused"`; new `Event.Summary string` field (`json:"summary,omitempty"`). The event carries `ToolName`, `ToolCallID`, `Summary`, and `ErrMessage` = the refusal text.

- [ ] **Step 1: Write failing tests** in `run_test.go` (follow the existing fake client and frontend helpers there):
  - `TestRunDenyContinue`: frontend answers `DenyContinue` on the first call; the model's next turn ends with text. `Run` returns nil, and the tool result content is `guard.DenyContinueMsg` with `IsError` true.
  - `TestRunDenyStopReturnsDeniedError`: frontend answers `Deny` for shell `rm x`. `errors.Is(err, ErrToolDenied)` is true and `errors.As` gives `DeniedError{Tool:"shell", Summary:"rm x"}`.
  - `TestRunEmitsToolRefused`: a denylisted shell call emits one `EventToolRefused` with `ToolName "shell"`, the command as `Summary`, and the run continues.
- [ ] **Step 2:** Run `go test ./gohome/internal/agent/ -run 'TestRunDeny|TestRunEmitsToolRefused'`. Expected: FAIL.
- [ ] **Step 3:** Implement. `dispatchTool` emits `EventToolRefused` when `dec.Refused`, and returns the decision's tool and summary for plain denials so `Run` can return `&DeniedError{...}` for the first denied call. Existing `errors.Is(err, ErrToolDenied)` callers keep working.
- [ ] **Step 4:** Run `go test ./gohome/internal/agent/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(agent): deny-and-continue, refused-call events, typed denial error`.

### Task 6: TUI approval prompt: option 5, config writes, pattern warnings

**Files:**
- Modify: `gohome/internal/tui/approval.go`, `gohome/internal/tui/model_approval.go`, `gohome/cmd/gohome/main.go` (show `wl.Warnings()` as notices on the main view at start)
- Test: `gohome/internal/tui/tui_snapshot_test.go`, `gohome/internal/tui/approval_test.go` (or the existing approval test file), golden files

**Interfaces:**
- Consumes: `DenyContinue`, `ApprovalRequest.ConfigWrite` (Task 1), `ValidatePattern` (Task 3).

- [ ] **Step 1: Write failing tests:**
  - Key `5` resolves with `Outcome: guard.DenyContinue`. Down arrow reaches index 4; Enter on it resolves `DenyContinue`. Esc still resolves `Deny`. Keys `3` and `4` unchanged.
  - The menu renders `[3] Deny and stop`, `[4] Deny and steer`, `[5] Deny and continue`, in that order.
  - A request with `ConfigWrite: true` renders `[2] Allow always  (not for gohome config files)` and key `2` does nothing.
  - In the pattern editor, Enter on `^bash` shows the `ValidatePattern` error and stays in edit mode. Enter on `^python -m pytest` accepts the pattern and the menu shows the warning line `Warning: this rule lets python run code from its arguments`.
  - Snapshot: a new golden for the 5-option menu; update existing approval goldens with `-update` and review the diff.
- [ ] **Step 2:** Run `go test ./gohome/internal/tui/`. Expected: FAIL.
- [ ] **Step 3:** Implement. Update the `selected` comment (0-4). The password-only sudo dialog is unchanged. Use `m.AddTimelineEntry(mainID, TimelineEntry{Kind: KindNotice, Text: w})` in `main.go` for each whitelist warning.
- [ ] **Step 4:** Run `go test ./gohome/internal/tui/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(tui): add deny-and-continue option and config-write prompt`.

### Task 7: Subagent stop and error results

**Files:**
- Modify: `gohome/internal/agent/spawn.go`
- Test: `gohome/internal/agent/spawn_test.go`

**Interfaces:**
- Consumes: `DeniedError` (Task 5).
- Produces: end reasons `"done"`, `"cancelled"`, `"stopped"`, `"error"` on `EventSessionEnded` and `SessionEnd`. Result texts (exact; `<text>` is `lastAssistantText`, or `(none)` when empty):
  - stopped (isError false, err nil):
    ```
    Subagent <id> was stopped: the user denied <tool> "<summary>". This was a user decision, do not retry the same call.
    Last reply from the subagent:
    <text>
    To continue this subagent, call subagent with resume_id="<id>" and a new task.
    ```
  - error (isError true, err nil):
    ```
    Subagent <id> failed: <err>
    Last reply from the subagent:
    <text>
    To continue this subagent, call subagent with resume_id="<id>" and a new task.
    ```
  - done (isError false): `<text, or "(no text reply)">` + `\n\n[subagent <id>. To continue it, call subagent with resume_id="<id>" and a new task.]`
  - cancelled: unchanged (returns the ctx error).

- [ ] **Step 1: Write failing tests** in `spawn_test.go`: `TestSpawnDenyStopEndsOnlyChild` (child frontend answers `Deny`; `Spawn` returns err nil, isError false, the stopped text; the parent `Run` continues to its next turn), `TestSpawnErrorKeepsLastReply` (child's second turn fails; result has the error, the first turn's text, isError true), `TestSpawnDoneHasResumeHint`, `TestSpawnEndReasons` (stopped and error reasons on the emitted `EventSessionEnded` and in the child file's `session_end`).
- [ ] **Step 2:** Run `go test ./gohome/internal/agent/ -run TestSpawn`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run `go test ./gohome/internal/agent/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(agent): a denial in a subagent stops only the subagent`.

### Task 8: Session records for resume

**Files:**
- Modify: `gohome/internal/session/events.go`, `gohome/internal/session/load.go`, `gohome/internal/session/session.go`
- Test: `gohome/internal/session/load_test.go` (or the existing loader test file)

**Interfaces:**
- Produces:
  - `SessionStart.SystemPrompt string` (`json:"systemPrompt,omitempty"`); `Session.SystemPrompt string` set by `Load`.
  - `type SubagentResumed struct { ParentToolUseID string `json:"parentToolUseId"` }`, encoded as `"subagent_resumed"`.
  - `Session.ParentToolUseIDs []string`: the `session_start` ID first (if not empty), then one per `subagent_resumed`, in file order. Keep `ParentToolUseID` as the first one.
  - `SubagentSpawn.Resumed bool` (`json:"resumed,omitempty"`). `Load` does not count resumed spawns for child numbering.

- [ ] **Step 1: Write failing tests:** a child file with `session_start` (systemPrompt "be brief", parentToolUseId "tu1"), messages, `subagent_resumed` "tu2", more messages, `subagent_resumed` "tu3" -> `SystemPrompt == "be brief"`, `ParentToolUseIDs == ["tu1","tu2","tu3"]`, history has all messages. A parent file with one spawn and one resumed spawn -> `NextSubagentID` continues from 1, not 2.
- [ ] **Step 2:** Run `go test ./gohome/internal/session/`. Expected: FAIL.
- [ ] **Step 3:** Implement. Update the `Load` doc comment's event list.
- [ ] **Step 4:** Run `go test ./gohome/internal/session/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(session): record subagent system prompt and resumes`.

### Task 9: Resume a subagent (87)

**Files:**
- Modify: `gohome/internal/tools/subagent.go`, `gohome/internal/agent/spawn.go`, `gohome/internal/agent/subagent_wire.go` if needed
- Test: `gohome/internal/tools/subagent_test.go`, `gohome/internal/agent/spawn_test.go`

**Interfaces:**
- Consumes: Task 7 result texts, Task 8 session fields.
- Produces: `SubagentSpawner.Spawn(ctx context.Context, task, systemPrompt, resumeID string) (resultText string, isError bool, err error)`. Schema adds `"resume_id": {"type":"string","description":"ID of an earlier subagent of this session to continue. task is then the new message for it, and system_prompt is ignored."}`. The tool description adds one sentence: `Pass resume_id to continue an earlier subagent with a new message.`

- [ ] **Step 1: Write failing tests:**
  - tools: `resume_id` is passed through to the spawner; empty `task` with `resume_id` is still an error.
  - agent `TestSpawnResume`: spawn child (custom system prompt "be brief"), it finishes; resume it with task "more". The child agent's request uses system prompt "be brief", history has the first run plus "more", the same file has a `subagent_resumed` line with the new tool_use ID, and the parent file has a `subagent_spawn` with `resumed: true`. `EventSessionStarted` is emitted with the child ID and the new tool_use ID.
  - `TestSpawnResumeUnknownID`: `resume_id` "nope" -> err `subagent "nope" is not a subagent of this session`. An ID that is a child of another session -> same error.
  - `TestSpawnResumeModelChange`: if the parent's current model differs from the child file's model, a `model_change` line is written to the child file.
- [ ] **Step 2:** Run `go test ./gohome/internal/tools/ ./gohome/internal/agent/`. Expected: FAIL.
- [ ] **Step 3:** Implement. New spawns write `SystemPrompt` in `SessionStart` only when the model supplied one. Resume finds the child with `session.ListChildren(a.Home, parent.CWD(), parent.ID)`, loads it with `session.Load`, sets `child.ParentToolUseID` to the new tool_use ID, appends the task, opens the same path with `session.OpenWriter`, writes `SubagentResumed`, and runs through the same code path as a new child (factor the shared part out of `Spawn`). System prompt: the child's saved one, else `a.System`.
- [ ] **Step 4:** Run `go test ./gohome/internal/tools/ ./gohome/internal/agent/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(agent): resume a subagent with resume_id`.

### Task 10: TUI links for resumed subagents and child ID on the tool entry

**Files:**
- Modify: `gohome/internal/tui/model_agent.go`, `gohome/internal/tui/model_slash.go`, `gohome/internal/tui/chat.go`
- Test: `gohome/internal/tui/` tests and goldens

**Interfaces:**
- Consumes: `Session.ParentToolUseIDs` (Task 8), `EventSessionStarted` for an existing child ID (Task 9).

- [ ] **Step 1: Write failing tests:**
  - Live: child `c1` linked to entry `tu1` and completed; then a new `subagent` entry `tu2` and `EventSessionStarted{SessionID:"c1", ToolCallID:"tu2"}` -> both entries have `ChildSessionID "c1"`, the child view has `InFlight` true and `Completed` false, and its timeline is kept (not reset).
  - `/resume`: `LoadResumedSession` with a child whose `ParentToolUseIDs` is `["tu1","tu2","tu3"]` and a parent timeline with those three entries -> all three link to the child.
  - Render: a linked subagent tool entry shows a hint line `subagent <childID>` in every status (pending, success, error). Update goldens with `-update` and review the diff.
- [ ] **Step 2:** Run `go test ./gohome/internal/tui/`. Expected: FAIL.
- [ ] **Step 3:** Implement. `LoadResumedSession` loops over `ParentToolUseIDs`.
- [ ] **Step 4:** Run `go test ./gohome/internal/tui/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(tui): link resumed subagents and show the subagent ID`.

### Task 11: Headless frontend policies, sudo, ask protocol

**Files:**
- Create: `gohome/internal/headless/policy.go`, `gohome/internal/headless/policy_test.go`
- Modify: `gohome/internal/headless/frontend.go`, `gohome/internal/headless/frontend_test.go`

**Interfaces:**
- Consumes: `Refuse`, `DenyContinue`, `Deny`, `ApprovalRequest.ToolUseID/ConfigWrite` (Task 1); `EventToolRefused` (Task 5).
- Produces:
  - `type Policy string`; `PolicyDeny = "deny"`, `PolicyAuto = "auto"`, `PolicyAsk = "ask"`, `PolicyYolo = "yolo"`; `func ParsePolicy(s string) (Policy, error)`.
  - `type Options struct { Policy Policy; SudoPassword string; Stderr io.Writer }`
  - `NewFrontend(prompt string, verbose bool, output io.Writer, opts Options) *Frontend`, `NewInteractiveFrontend(input io.Reader, verbose bool, output io.Writer, opts Options) *Frontend`
  - `func (f *Frontend) RefusedCount() int`, `func (f *Frontend) SetCancel(cancel context.CancelFunc)`, `func (f *Frontend) ExitRequested() bool`
- Refusal texts (exact):
  - policy: `Refused: this call is not allowed by the headless approval policy (<policy>). Try a different approach that does not need it.`; in auto mode with a reason: `Refused: this call is not allowed by the headless approval policy (auto): <reason>. Try a different approach that does not need it.`
  - sudo: `Refused: sudo needs a password. Set GOHOME_SUDO_PASSWORD for headless runs.`
  - config write: `Refused: writes to gohome config files need a user decision, and this headless run cannot ask. Try a different approach.`

- [ ] **Step 1: Write failing tests** in `policy_test.go` (call `RequestApproval` directly):
  - deny: non-whitelisted request -> `Refuse` with the policy text. auto with `AutoReason "deletes files"` -> `Refuse` with the auto text. yolo: plain request -> `AllowOnce`.
  - `PasswordOnly` with `SudoPassword "pw"` -> `AllowOnce`, `SudoPassword "pw"`; without one (deny/auto/yolo) -> `Refuse` with the sudo text.
  - `ConfigWrite` in deny, auto, yolo -> `Refuse` with the config text.
  - ask: writes one `approval_request` line with `id`, `session_id`, `tool`, `summary`, `input`, `needs_sudo_password`, `password_only`, `auto_reason`; then reads `{"type":"approval_response","id":"tu1","decision":"allow","sudo_password":"x"}` -> `AllowOnce` with password `x`. `deny` -> `DenyContinue`. `deny_stop` -> `Deny`. Unknown decision -> warning, keep waiting.
  - ask interleaving: input lines `user_message "later"`, a response with id `wrong`, then the right response -> the decision uses the right one, one warning is written for the wrong id, and the next `AwaitUserInput` returns `"later"`.
  - ask `exit` while waiting -> `RequestApproval` returns an error, the cancel func set by `SetCancel` was called, `ExitRequested()` is true.
  - ask with `NeedsSudoPassword` and `Options.SudoPassword` set -> request has `needs_sudo_password: false` and the allow decision carries the env password.
  - Reporting: `Emit` of `EventToolRefused` increments `RefusedCount()`; in plain mode it writes `gohome: denied shell: rm -rf build\n` to `Stderr`; in verbose mode the event is written as a JSON line (no stderr line). Caller denies in ask mode do not change `RefusedCount()`.
  - `ParsePolicy("")` and `ParsePolicy("bogus")` return errors; the four names parse.
- [ ] **Step 2:** Run `go test ./gohome/internal/headless/`. Expected: FAIL.
- [ ] **Step 3:** Implement. In ask mode `RequestApproval` reuses `readLine`; queued `user_message` lines are returned first by `AwaitUserInput`. Update existing callers of the two constructors in tests.
- [ ] **Step 4:** Run `go test ./gohome/internal/headless/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(headless): approval policies, sudo env password, ask protocol`.

### Task 12: Flags, env var, exit codes, JSONL error handling

**Files:**
- Modify: `gohome/cmd/gohome/main.go` (move the headless path into `func runHeadless(...) int`), `gohome/cmd/gohome/main_test.go` (or the existing flag test file)

**Interfaces:**
- Consumes: Task 11 API; `guard.SetYolo`, `SetAuto`, `SetClassifier`.
- Produces:
  - `--approve` flag, help text `headless approval policy: deny (default), auto, ask or yolo (requires --prompt)`. `--prompt` help drops "(requires --yolo)".
  - `func resolveApprove(approve string, approveSet, yolo, auto bool, prompt string) (headless.Policy, error)`
  - `func takeSudoPasswordEnv() string`: reads `GOHOME_SUDO_PASSWORD` and calls `os.Unsetenv`. Called at the top of `main`, before anything starts a process.
  - Exit codes: `0` ok, `1` error, `2` bad flags or usage, `3` finished with refused calls, `130` interrupted.

- [ ] **Step 1: Write failing tests** for `resolveApprove`: `("", false, false, false, "x")` -> deny; `--yolo` with prompt -> yolo; `--approve=auto` -> auto; `--approve=deny --yolo` -> error; `--approve=yolo --yolo` -> yolo; `--approve` set without `--prompt` -> error; `ask` with prompt `"x"` -> error; `ask` with prompt `"-"` -> ask; `--auto` with prompt -> error. And `takeSudoPasswordEnv`: with `t.Setenv("GOHOME_SUDO_PASSWORD","pw")` returns `pw` and `os.LookupEnv` then reports unset.
- [ ] **Step 2:** Run `go test ./gohome/cmd/gohome/`. Expected: FAIL.
- [ ] **Step 3:** Implement. Remove the `--prompt requires --yolo` check. Flag and usage errors exit 2. Headless guard setup per policy: yolo -> `SetYolo(true)`; auto -> the same classifier wiring as the TUI path (share one helper) and `SetAuto(true)`. Call `hfe.SetCancel(cancel)`. JSONL loop: on an agent error that is not a cancel or denial, emit `agent.Event{Kind: agent.EventError, SessionID: sess.ID, ErrMessage: err.Error()}` through `hfe.Emit`, remember it, and keep reading. Exit code at the end: 130 if a signal arrived; else 1 if any run errored (one-shot: the run errored); else 3 if `hfe.RefusedCount() > 0`; else 0. `ExitRequested()` is a normal end, not 130. `GOHOME_SUDO_PASSWORD` is passed only to the headless frontend. Print each `wl.Warnings()` line to stderr as `gohome: <warning>` at headless start. The spec's "child is currently running" resume error is not needed: subagents run one at a time inside the parent's tool call, so a child cannot be running when the parent calls `subagent`.
- [ ] **Step 4:** Run `go test ./gohome/...` and build `go build -ldflags "-X main.version=dev" -o bin/gohome ./gohome/cmd/gohome`. Expected: PASS, binary builds. Check by hand: `./bin/gohome --approve=deny` exits 2; `./bin/gohome --prompt x --approve=ask` exits 2.
- [ ] **Step 5:** Commit `feat(headless): --approve flag, exit codes, keep JSONL running after errors`.

### Task 13: Docs

**Files:**
- Modify: `README.md`, `docs/ADR.md`, `docs/TODO`, `docs/FOLLOWUP_TASKS.md`

- [ ] **Step 1:** README: flag table (`--approve`, `--prompt` without `--yolo`, `--yolo` shorthand), a headless section with the policies, the `ask` request and response formats, `GOHOME_SUDO_PASSWORD`, the refused-call report, and the exit code table; the approval prompt options [1]-[5]; refused whitelist patterns and the find/git/Windows `(` rules; config-file writes always prompt; the auto mode line no longer lists `web_search` as skipped; "Auto mode is not available in headless mode" becomes `--approve=auto`; `resume_id` on the subagent tool.
- [ ] **Step 2:** `docs/ADR.md`: set ADR-008 and ADR-009 status to `Implemented (branch feat/approval-guard)`.
- [ ] **Step 3:** `docs/TODO`: tick items 84-91. `docs/FOLLOWUP_TASKS.md`: mark 84-91 done the way earlier finished items are marked.
- [ ] **Step 4:** Run `golangci-lint run ./gohome/...` and `go test ./gohome/...`. Expected: no issues, PASS.
- [ ] **Step 5:** Commit `docs: approval policy, deny options, subagent resume, guard rules`.

### Task 14: Live test

- [ ] **Step 1:** Use the `gohome-full-test` skill against the local endpoint (never a public cloud API). Cover: headless `--approve=deny` with a non-whitelisted command (exit 3, stderr line, final reply printed); `--approve=ask` JSONL allow and deny; sudo with and without `GOHOME_SUDO_PASSWORD`; TUI [5] Deny and continue; deny and stop inside a subagent, then the parent resumes it; `/resume` of that session shows all links; a `write` to `.gohome/whitelist.json` with `write` whitelisted prompts.
- [ ] **Step 2:** Write the results to `docs/reviews/2026-12-03-approval-guard-live-test.md`. Fix any failures through the normal task cycle before finishing.
