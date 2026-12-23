# Background Runs Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Keep a gohome session running after its terminal goes away (SIGHUP or Ctrl+Z / `/background`). Park tool calls that need approval, and let a later `gohome --resume` watch the live run and take over when it parks or finishes.

**Architecture:** Still one process per session (ADR-014). A session lock file, held with an OS file lock, says which process writes a session and in which mode. A new `parked` session event, together with a new `Agent.ResumeParked` entry point, stops a run at an approval and carries it on later without re-sending anything to the LLM. The TUI frontend gets a no-screen background mode with an approval policy. The viewer is the normal TUI `Model` in a read-only mode that reloads the session file. When the background process releases the lock, the viewer program exits and `runTUI` opens the session as a normal resume.

**Tech Stack:** Go 1.26, Bubble Tea v2 (`charm.land/bubbletea/v2`), `syscall.Flock` / `golang.org/x/sys/windows` (`LockFileEx`), golden snapshot tests (`charmbracelet/x/exp/golden`).

**Spec:** `docs/superpowers/specs/2026-12-23-background-runs-design.md`

## Global Constraints

- Build: `go build -ldflags "-X main.version=dev" -o bin/gohome ./gohome/cmd/gohome`. Tests: `go test ./gohome/...`. Lint: `golangci-lint run ./gohome/...`. Vet: `go vet ./gohome/...`.
- Headless `--prompt` keeps its refuse-and-carry-on behaviour (ADR-008). It never parks.
- At most one process writes a session file at a time.
- A parked call must never be filled in with a `skipped` result on load.
- Nothing that needs approval runs without an explicit choice from the menu. Yolo mode already being on counts as that choice.
- The detach key is **Ctrl+Z**, and `/background` does the same thing.
- The menu text, exactly:
  ```
  Send this session to the background
  When a tool call needs your approval:
  > [1] Park: stop and wait for me to resume
    [2] Carry on, deny: refuse it, the model tries another way
    [3] Carry on, auto: the classifier decides, else refuse
    [4] Carry on, yolo: allow everything
    [5] Back to the session
  Esc: back to the session | arrows to navigate
  ```
  `[2]` is greyed out and can't be chosen while yolo or auto is on. The menu must also say that the process keeps running and the shell prompt doesn't come back.
- Viewer panel header: `Watching a background run  ·  <state>`. States: `running`, `stopping`, `parked`, `finished`, `lost`.
- Viewer keys: `s` stop and `q` quit, each with a confirmation (`[1] Stop the run` / `[1] Quit the viewer`, `[2] Keep watching`, Esc keeps watching).
- Windows: no background mode. Ctrl+Z and `/background` show a notice.
- Project rule: when a task adds a value to a fixed list (events, outcomes, reasons, tools, slash commands, policies) or a new decision path, it adds the flowchart node in `gohome/internal/tui/flowchart_nodes_*_test.go` in the same task, and regenerates with `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`.
- Commit messages end with the line `Generated with AI`.
- Before each commit: `go vet ./gohome/...` and `go test ./gohome/...` pass.

## Review Focus

1. **SIGHUP while an approval prompt or sudo password dialog is open.** The waiting call should park, not be denied. Test: `TestFrontend_DetachParksPendingApproval` (Task 6).
2. **Two gohome processes open the same session at the same moment** (two viewers taking over, or two `--resume`). Exactly one should get the lock. Test: `TestTryLock_OnlyOneWins` (Task 1).
3. **The background process is killed (SIGKILL, OOM) while a tool runs.** The lock frees itself, the viewer shows `lost`, and resume repairs the history as today. Tests: `TestReadLock_DeadHolderIsNotLive` (Task 1) and `TestViewerStatus_LostWhenNoSessionEnd` (Task 10).
4. **A resumed parked call answered with "Deny and stop".** The later calls of that message should get `denySkipMsg`, and the history should stay valid. Test: `TestResumeParked_DenyStopSkipsRest` (Task 4).
5. **Something writes to stdout or stderr after the detach** (a stray `fmt.Fprintf(os.Stderr, ...)` on shutdown, or Go's SIGPIPE on fd 1 or 2). The process must not die. Test: `TestRedirectStdio_WritesSucceed` (Task 8).

---

### Task 1: Session lock

**Files:**
- Create: `gohome/internal/session/lock.go`, `gohome/internal/session/lock_unix.go`, `gohome/internal/session/lock_windows.go`
- Modify: `gohome/internal/session/list.go` (add `Live` to `Listing`)
- Test: `gohome/internal/session/lock_test.go`, `gohome/internal/session/list_test.go`

**Interfaces:**
- Produces:
  ```go
  type LockMode string
  const (LockForeground LockMode = "foreground"; LockBackground LockMode = "background")
  type LockInfo struct {
      PID     int       `json:"pid"`
      Mode    LockMode  `json:"mode"`
      Policy  string    `json:"policy,omitempty"` // background only: park, deny, auto, yolo
      Updated time.Time `json:"updated"`
  }
  var ErrLocked = errors.New("the session is open in another gohome process")
  func LockPath(sessionPath string) string // <dir>/<name>.lock for <dir>/<name>.jsonl
  func TryLock(sessionPath string, info LockInfo) (*Lock, error) // ErrLocked when held
  func (l *Lock) Update(info LockInfo) error
  func (l *Lock) Release() error // unlocks, closes; leaves the file
  func ReadLock(sessionPath string) (info LockInfo, live bool, err error)
  // Listing gains: Live bool // a gohome process holds the session lock
  ```

The lock is an OS file lock on the `.lock` file. The OS frees it when the process dies, so there's no stale-lock or pid-reuse handling. This is a builder's choice the spec leaves open. The file's contents (the `LockInfo` JSON) are for display only. Unix: `syscall.Flock(fd, LOCK_EX|LOCK_NB)`; `EWOULDBLOCK` maps to `ErrLocked`. Windows: `windows.LockFileEx` with `LOCKFILE_EXCLUSIVE_LOCK|LOCKFILE_FAIL_IMMEDIATELY` on one byte at offset `1<<32` (beyond the JSON, so `os.ReadFile` still works); `ERROR_LOCK_VIOLATION` maps to `ErrLocked`. `ReadLock` reads the JSON, then tests liveness by trying the lock on a new descriptor and releasing it at once. Flock locks belong to the open file description, so a second descriptor in the same process conflicts, which is what the tests rely on.

- [ ] **Step 1: Write the failing tests** in `lock_test.go`:
  - `TestLockPath`: `LockPath("/a/2026-12-23-abc.jsonl") == "/a/2026-12-23-abc.lock"`.
  - `TestTryLock_SecondFails`: the first `TryLock` succeeds; a second returns an error with `errors.Is(err, ErrLocked)`; after `Release`, a third succeeds.
  - `TestTryLock_OnlyOneWins`: 8 goroutines call `TryLock` on the same path at once; exactly 1 succeeds.
  - `TestReadLock_LiveAndInfo`: after `TryLock(p, LockInfo{PID: 42, Mode: LockBackground, Policy: "park"})`, `ReadLock(p)` returns `live == true` and the same PID, Mode and Policy. After `Update(LockInfo{PID: 42, Mode: LockForeground})`, `ReadLock` returns Mode `LockForeground` and an empty Policy.
  - `TestReadLock_DeadHolderIsNotLive`: write a `.lock` file with JSON content but hold no lock; `ReadLock` returns `live == false`, `err == nil`. A missing `.lock` file also gives `live == false`, `err == nil`.
  - `TestReadLock_DoesNotKeepLock`: after `ReadLock` on a file nobody holds, `TryLock` succeeds.
  - In `list_test.go`, `TestList_MarksLive`: of two sessions, the one with a held lock has `Live == true` and the other `false`.
- [ ] **Step 2: Run** `go test ./gohome/internal/session/ -run 'Lock|TestList_MarksLive'`. Expected: FAIL (undefined: `TryLock`).
- [ ] **Step 3: Implement** the interfaces above. `TryLock` creates the file with `0o600`, takes the lock, then writes the info with `Update`. `Update` truncates to 0 and writes the JSON, setting `Updated` to `time.Now().UTC()` when it's zero. `session.List` sets `Live` from `ReadLock(l.Path)`.
- [ ] **Step 4: Run** the same command, plus `GOOS=windows go vet ./gohome/internal/session/`. Expected: PASS, and vet is clean.
- [ ] **Step 5: Commit** `feat(session): session lock file held with an OS lock`.

### Task 2: Every session writer holds the lock

**Files:**
- Modify: `gohome/cmd/gohome/app.go` (`openSession`, `finish`, the `app` struct), `gohome/cmd/gohome/sessions.go` (`resumeSession`, `newSession`), `gohome/internal/tui/session_browser.go` (live mark), `gohome/cmd/gohome/headless.go`
- Test: `gohome/cmd/gohome/app_test.go`, `gohome/cmd/gohome/headless_test.go`, `gohome/internal/tui/tui_snapshot_test.go`

**Interfaces:**
- Consumes: Task 1.
- Produces:
  ```go
  // app gains:
  lock *session.Lock        // lock of the current session file; replaced on /new and /resume
  viewer *viewerTarget      // set by openSession when the session is live in background mode
  type viewerTarget struct { Path string; Info session.LockInfo }
  var errSessionInUse = errors.New("session is open in another gohome terminal")
  ```

`openSession` behaviour once the session path is known:
- `ReadLock(path)` is live with `LockBackground`, in the TUI: set `a.viewer` and open **no** writer or lock. In headless: return an error.
- Live with `LockForeground`: return `fmt.Errorf("cannot resume: %w (pid %d)", errSessionInUse, info.PID)`.
- Otherwise: `TryLock(path, LockInfo{PID: os.Getpid(), Mode: LockForeground})`. An `ErrLocked` here (a race) is the same error as above.

`finish` calls `a.lock.Release()` **after** `closeWriter`. In `resumeSession`, lock the target before `state.Swap`, and release the old lock after the swap succeeds. A target whose lock is held returns `errSessionInUse` and doesn't swap. `newSession` locks the new path. The `/resume` list shows live sessions with a `(open)` suffix, and choosing one shows the error as a notice.

- [ ] **Step 1: Write the failing tests:**
  - `TestOpenSession_LocksSessionFile`: after `openSession` for a new session, `session.ReadLock(path)` is live with Mode `LockForeground` and PID `os.Getpid()`. After `a.finish(...)` it isn't live.
  - `TestOpenSession_RefusesForegroundLocked`: hold `TryLock(path, LockInfo{Mode: LockForeground})` in the test; `openSession(openOptions{id: sessID})` returns an error with `errors.Is(err, errSessionInUse)`.
  - `TestOpenSession_BackgroundLockedSetsViewer`: hold the lock with `LockBackground`; the TUI-mode `openSession` returns nil, `a.viewer.Path == path`, and `a.writer == nil`.
  - `TestHeadless_RefusesLockedSession`: `runHeadless` on a session locked in either mode returns `exitError`, and stderr contains `open in another gohome`.
  - `TestResumeSession_RefusesLockedTarget`: `resumeSession` on a locked listing returns `errSessionInUse`, and the active session is unchanged.
  - Snapshot `resume_list_live_session`: the `/resume` list with one `Live` listing shows `(open)`.
- [ ] **Step 2: Run** `go test ./gohome/cmd/gohome/ ./gohome/internal/tui/ -run 'OpenSession|RefusesLocked|ResumeSession_Refuses|TestSnapshots'`. Expected: FAIL.
- [ ] **Step 3: Implement** as described. `appOptions.headless` tells the TUI case from the headless one.
- [ ] **Step 4: Run** the same command with `-update` once for the new snapshot, then without it. Expected: PASS.
- [ ] **Step 5: Commit** `feat: lock the session file in every gohome process that writes it`.

### Task 3: The `parked` event and loading a parked session

**Files:**
- Modify: `gohome/internal/session/events.go`, `gohome/internal/session/load.go`, `gohome/internal/session/validate.go`, `gohome/internal/session/session.go`
- Test: `gohome/internal/session/load_test.go`, `gohome/internal/session/events_test.go`

**Interfaces:**
- Produces:
  ```go
  // Parked records that a run stopped at a tool call that waits for the
  // user's approval. ChildID is set when the call is a subagent call whose
  // child parked.
  type Parked struct {
      ToolUseID string `json:"toolUseId"`
      ChildID   string `json:"childId,omitempty"`
  }
  // EncodeEvent type name: "parked"
  // Session gains: Parked *Parked // pending park, set by Load; nil when none
  func repairToolResults(logger *slog.Logger, sessionID string, msgs []common.Message, parkedID string) []common.Message
  ```

Load rule: a `parked` event is pending until a later `user_message`, `assistant_message`, `tool_result` or `compaction` line. `session_end`, `approval`, `warning`, `model_change` and `subagent_*` lines don't clear it. When it's pending, `repairToolResults` doesn't add synthetic results for `parkedID`, or for the tool_use IDs after it in the same assistant message. Results already recorded for earlier IDs stay. If none were recorded, no RoleTool message is added. Update the `Load` doc comment's rule list.

- [ ] **Step 1: Write the failing tests:**
  - `TestEncodeEvent_Parked`: the line starts with `{"type":"parked"` and holds `"toolUseId":"t2"`.
  - `TestLoad_ParkedKeepsCallsOpen`: file = start, user, assistant with tool_use `t1,t2,t3`, tool_result `t1`, parked `t2`, session_end `parked`. Then `sess.Parked == &Parked{ToolUseID: "t2"}`, the last history message is RoleTool with exactly one block (`t1`), and no block has `ResultText == skippedResultText`.
  - `TestLoad_ParkedFirstCallNoToolMessage`: parked on `t1` with no results. The last history message is the assistant message.
  - `TestLoad_ParkedClearedByLaterActivity`: same as the first test, then a later `tool_result t2`. `sess.Parked == nil`, and `t3` gets the synthetic skipped result as today.
  - `TestLoad_ParkedChildID`: a parked line with `childId` is loaded into `sess.Parked.ChildID`.
- [ ] **Step 2: Run** `go test ./gohome/internal/session/ -run 'Parked'`. Expected: FAIL.
- [ ] **Step 3: Implement.** The other caller of `repairToolResults`, if any, passes `""`.
- [ ] **Step 4: Run** `go test ./gohome/internal/session/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(session): parked event; loading keeps parked calls open`.

### Task 4: Agent parks and resumes (main session and subagents)

**Files:**
- Modify: `gohome/internal/guard/guard.go`, `gohome/internal/agent/errors.go`, `gohome/internal/agent/run.go`, `gohome/internal/agent/spawn.go`, `gohome/internal/agent/frontend.go` (or wherever `UserInput` lives), `gohome/internal/tools/subagent.go`, `gohome/cmd/gohome/loop.go`
- Test: `gohome/internal/agent/park_test.go` (new), `gohome/internal/tools/subagent_test.go`, `gohome/cmd/gohome/loop_test.go`
- Flowchart: `flowchart_nodes_agent_test.go`, `flowchart_nodes_subagent_test.go`

**Interfaces:**
- Consumes: `session.Parked`, `Session.Parked` (Task 3).
- Produces:
  ```go
  // guard
  var ErrParked = errors.New("parked: the tool call waits for the user's approval")
  // agent
  type ParkedError struct{ ToolUseID, ChildID string }
  func (e *ParkedError) Error() string
  func (e *ParkedError) Is(target error) bool // target == guard.ErrParked
  func (a *Agent) ResumeParked(ctx context.Context, sess *session.Session) error
  // UserInput gains: ResumeParked bool // run Agent.ResumeParked instead of adding a message
  ```

Behaviour:
- A frontend parks by returning `guard.ErrParked` from `RequestApproval`. The guard passes that error through unchanged.
- In `dispatchTool`, a guard error that `errors.Is(err, guard.ErrParked)` is not a "guard error" result: return a new fourth value `parked *ParkedError{ToolUseID: block.ToolUseID}`. A tool error with `errors.As(execErr, &pe)` (a subagent whose child parked) returns `&ParkedError{ToolUseID: block.ToolUseID, ChildID: pe.ChildID}`.
- In `Run`'s tool loop, on `parked`:
  - Record no result for this call or the later ones.
  - Append the results collected so far as the RoleTool message (if any).
  - `a.save(session.Parked{ToolUseID, ChildID})`.
  - `sess.Parked = &session.Parked{...}`.
  - Return the `*ParkedError`.
  - The deferred `endCancelled` doesn't fire (ctx isn't cancelled), so no cancel marker is added.
- `tools/subagent.go`: return the spawn error alongside the result (`return Result{IsError: true, Content: ...}, err`), so the agent can see the park. `safeExecute` already only logs `execErr`.
- `runChild`: when `errors.Is(runErr, guard.ErrParked)`, the end reason is `"parked"`. Write the child's `SessionEnd{Reason: "parked"}`, write no `SubagentDone`, and return `"", true, &ParkedError{ChildID: childID}`. Split `runChild` into a helper that builds the child agent (`newChildAgent`) and one that turns a finished run into the result text (`childResult`), so the resume path reuses them.
- `ResumeParked(ctx, sess)`:
  - Return an error when `sess.Parked == nil`.
  - Refactor `Run` into `run(ctx, sess, resume *session.Parked)`, with `Run` calling `run(ctx, sess, nil)`. With `resume` set, the first loop iteration skips compaction and `Turn`, and works on the last assistant message's tool_use blocks.
  - The results already recorded come out of the trailing RoleTool message. Dispatching starts at the index of `resume.ToolUseID`, and the results are merged back into one RoleTool message.
  - When `resume.ChildID != ""`, the parked block is run with `a.resumeParkedChild(ctx, sess, block, resume.ChildID)`. That loads the child file through `session.ListChildren`, builds the child agent with `newChildAgent`, runs `childAgent.ResumeParked(ctx, child)` (with `child.Parked` from its own file), and returns `childResult(...)` as the tool result. It emits `EventSessionStarted` with `ToolCallID: block.ToolUseID`, like `runChild`.
  - Set `sess.Parked = nil` once the parked call has a result. Nothing is sent to the LLM before that point (ADR-010).
- `inputLoop.runOnce`: `if in.ResumeParked { return l.a.ResumeParked(runCtx, sess) }`. A `*ParkedError` from a run isn't logged as a failure.

- [ ] **Step 1: Write the failing tests** in `park_test.go`. Use `llmtest.Client`, `fakeRecorder` with `approvalFunc`, `askGuard`, and `newTestAgentWithGuard`. Read the session file back with `session.Load`.
  - `TestRun_ParkStopsWithoutResults`: one assistant message with `fake` calls `t1` and `t2`. `approvalFunc` allows `t1` and returns `guard.ErrParked` for `t2`. `Run` returns an error with `errors.Is(err, guard.ErrParked)`. The file has `tool_result t1` and `parked t2`, with no `tool_result t2` and no `[Cancelled by the user]`. The client got exactly 1 request.
  - `TestResumeParked_RunsParkedCallThenContinues`: load that file into a new agent whose `approvalFunc` allows everything, and whose client has one turn ending `end_turn`. `ResumeParked` returns nil. The history has one RoleTool message with `t1, t2` in order, then the final assistant text. The client got exactly 1 request, and its last message is the RoleTool with both results. `sess.Parked == nil`.
  - `TestResumeParked_DenyStopSkipsRest`: parked at `t1` of `t1,t2`. On resume, `approvalFunc` returns `guard.Deny`. `ResumeParked` returns a `*DeniedError`. `t2`'s result is `denySkipMsg`. The client got 0 requests.
  - `TestResumeParked_NoParkedIsError`: `ResumeParked` on a session with `Parked == nil` returns a non-nil error and sends nothing.
  - `TestSpawn_ChildParkParksParent`: the parent calls `subagent` (`s1`), and the child calls `fake` (`c1`), which parks. The parent's `Run` returns an error with `errors.Is(err, guard.ErrParked)`. The parent file has `parked {toolUseId: s1, childId: <child>}`. The child file has `parked c1` and `session_end parked`. The parent file has no `subagent_done`.
  - `TestResumeParked_ChildThenParent`: resume both from those files with everything allowed. The child runs `c1` and finishes. The parent's `s1` result contains the child's final text and the `resume_id` hint. The parent then makes its next request.
  - In `tools/subagent_test.go`, `TestSubagentTool_ReturnsSpawnError`: a spawner returning `errX` gives `Execute` an error with `errors.Is(err, errX)`, and the result still has `IsError` set.
  - In `loop_test.go`, `TestInputLoop_ResumeParkedInput`: an input with `ResumeParked: true` calls `ResumeParked` and adds no user message.
- [ ] **Step 2: Run** `go test ./gohome/internal/agent/ ./gohome/internal/tools/ ./gohome/cmd/gohome/ -run 'Park|SpawnError|ResumeParkedInput'`. Expected: FAIL.
- [ ] **Step 3: Implement** as described.
- [ ] **Step 4: Run** `go test ./gohome/...`, and add or regenerate the flowchart nodes (park decision in the tool dispatch, resume entry, child park). Expected: PASS.
- [ ] **Step 5: Commit** `feat(agent): park a run at an approval and resume it, subagents included`.

### Task 5: Headless refuses parked sessions; shared policy decisions

**Files:**
- Modify: `gohome/internal/headless/policy.go`, `gohome/cmd/gohome/headless.go`
- Test: `gohome/internal/headless/policy_test.go`, `gohome/cmd/gohome/headless_test.go`

**Interfaces:**
- Produces:
  ```go
  // Decide returns the decision of policy p (deny, auto or yolo; not ask)
  // for req, with sudoPassword as the known password ("" when none). It is
  // what RequestApproval does for those policies, so the TUI background
  // mode uses the same rules.
  func Decide(p Policy, req guard.ApprovalRequest, sudoPassword string) guard.ApprovalDecision
  ```

`Frontend.RequestApproval` calls `Decide` for every policy except `ask`. `runHeadless` refuses a resumed session with `sess.Parked != nil`, printing `gohome: session <id> has a tool call waiting for approval; open it in the TUI (gohome --session <id>)`, and returns `exitError`.

- [ ] **Step 1: Write the failing tests:** `TestDecide_MatchesRequestApproval`, a table over `{deny, auto, yolo} × {plain, ConfigWrite, PasswordOnly with and without password, NeedsSudoPassword, AutoReason, AutoError}`, checks that `Decide` equals what `RequestApproval` returns. Also `TestHeadless_RefusesParkedSession`: exit code `exitError`, and stderr contains `waiting for approval`.
- [ ] **Step 2: Run** `go test ./gohome/internal/headless/ ./gohome/cmd/gohome/ -run 'Decide|RefusesParked'`. Expected: FAIL.
- [ ] **Step 3: Implement.** Existing headless tests must still pass unchanged.
- [ ] **Step 4: Run** `go test ./gohome/...`, and add a flowchart node for the headless parked refusal. Expected: PASS.
- [ ] **Step 5: Commit** `feat(headless): refuse parked sessions; share policy decisions`.

### Task 6: TUI frontend background mode

**Files:**
- Modify: `gohome/internal/tui/frontend.go`
- Create: `gohome/internal/tui/background.go`
- Test: `gohome/internal/tui/background_test.go`

**Interfaces:**
- Consumes: `guard.ErrParked` (Task 4), `headless.Decide` (Task 5).
- Produces:
  ```go
  type BackgroundPolicy string
  const (BackgroundPark BackgroundPolicy = "park"; BackgroundDeny = "deny"; BackgroundAuto = "auto"; BackgroundYolo = "yolo")
  // Detach puts the frontend in background mode: no screen. queued are the
  // user's queued messages; AwaitUserInput returns them in order, then
  // ErrBackgroundDone. Safe to call once; later calls do nothing.
  func (f *Frontend) Detach(p BackgroundPolicy, queued []agent.UserInput)
  func (f *Frontend) Background() (BackgroundPolicy, bool)
  var ErrBackgroundDone = errors.New("background run done")
  ```

Behaviour after `Detach`:
- `Emit` does nothing.
- `RequestApproval`:
  - `park` returns `guard.ApprovalDecision{}, guard.ErrParked` and marks the frontend parked.
  - Other policies return `headless.Decide(headless.Policy(p), req, "")`.
- A `RequestApproval` that was already blocked waiting on the TUI when `Detach` ran is unblocked by a `detached` channel that `Detach` closes, and is then decided as above.
- `AwaitUserInput` returns `ErrBackgroundDone` at once when parked. Otherwise it returns the queued inputs, then `ErrBackgroundDone`.
- `SteerCh` keeps its channel. A steer already in it is read by the agent as normal.

- [ ] **Step 1: Write the failing tests:**
  - `TestFrontend_DetachParkReturnsErrParked`.
  - `TestFrontend_DetachDenyRefuses`: Outcome `guard.Refuse`.
  - `TestFrontend_DetachYoloAllows`: `guard.AllowOnce`. A `ConfigWrite` request gives `guard.Refuse`.
  - `TestFrontend_DetachParksPendingApproval`: start `RequestApproval` in a goroutine with no program reading replies (use a test program stub, or `SetProgram` with a model that never replies), call `Detach(BackgroundPark, nil)`, and the goroutine returns `guard.ErrParked` within 1s.
  - `TestFrontend_AwaitUserInputQueuedThenDone`: two queued inputs come back in order, then `ErrBackgroundDone`.
  - `TestFrontend_AwaitUserInputDoneAfterPark`: after a park, `AwaitUserInput` returns `ErrBackgroundDone` even with queued inputs.
- [ ] **Step 2: Run** `go test ./gohome/internal/tui/ -run 'TestFrontend_Detach|TestFrontend_AwaitUserInput'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./gohome/internal/tui/`, and add flowchart nodes for the background approval policies. Expected: PASS.
- [ ] **Step 5: Commit** `feat(tui): background mode for the frontend`.

### Task 7: Detach menu, Ctrl+Z and `/background`

**Files:**
- Create: `gohome/internal/tui/background_menu.go`
- Modify: `gohome/internal/tui/model_keys.go`, `gohome/internal/tui/model_slash.go` (builtin list), `gohome/internal/tui/slash.go` (`SlashCallbacks`), `gohome/internal/tui/help.go`, `gohome/internal/tui/model.go`
- Test: `gohome/internal/tui/tui_snapshot_test.go`, `gohome/internal/tui/background_menu_test.go`

**Interfaces:**
- Consumes: `BackgroundPolicy` (Task 6).
- Produces:
  ```go
  // SlashCallbacks gains:
  // Background is called with the chosen policy and the queued messages.
  // It returns the text to print after the TUI exits, or an error to show as
  // a notice (for example on Windows).
  Background func(p BackgroundPolicy, queued []agent.UserInput) (string, error)
  // Model gains:
  func (m *Model) DetachMessage() string // set when Background succeeded; runTUI prints it
  ```

Behaviour:
- Ctrl+Z in `handleNormalKey`, or `/background`, opens the menu only when a run is active and no approval prompt, dialog or overlay is open. With no run active it shows the status `Nothing is running. Use /quit to leave; resume later with gohome --resume.`
- The menu text is exact (Global Constraints). `[2]` is greyed out (dim style, skipped by arrows and digit keys) when the model's yolo or auto flag is on. `[5]` and Esc close it.
- Choosing 1 to 4 calls `Background`. On success, store the message and return `tea.Quit`. On error, show the error as a notice and stay.
- On `runtime.GOOS == "windows"`, the cmd callback returns the error `background runs are not supported on Windows yet`. The TUI does nothing special for Windows.
- Help: add `"  Ctrl+Z        Send the session to the background"` and `"  /background   Send the session to the background"`.

- [ ] **Step 1: Write the failing tests:**
  - Snapshots `background_menu` and `background_menu_deny_greyed` (yolo on).
  - `TestBackgroundMenu_CtrlZIdleShowsStatus`.
  - `TestBackgroundMenu_ChoicesCallCallback`: keys `1`, `3` and `4` call `Background` with `park`, `auto` and `yolo`. Key `2` with auto on doesn't call it. Esc doesn't call it.
  - `TestBackgroundMenu_ErrorStaysInSession`: a callback error shows as a notice, and `DetachMessage() == ""`.
  - `TestBackgroundMenu_PassesQueued`: two queued messages reach the callback in order.
  - `TestBackgroundMenu_NotOverApproval`: Ctrl+Z with an approval prompt open doesn't open the menu.
- [ ] **Step 2: Run** `go test ./gohome/internal/tui/ -run 'BackgroundMenu|TestSnapshots'`. Expected: FAIL.
- [ ] **Step 3: Implement.** Reuse the approval box style and the `selectlist` keys for consistency.
- [ ] **Step 4: Run** with `-update` once for the new snapshots, then `go test ./gohome/internal/tui/`. Add flowchart nodes for `/background` and the menu. Expected: PASS.
- [ ] **Step 5: Commit** `feat(tui): Ctrl+Z and /background detach menu`.

### Task 8: Detaching the process (cmd wiring and SIGHUP)

**Files:**
- Create: `gohome/cmd/gohome/background.go`, `gohome/cmd/gohome/stdio_unix.go`, `gohome/cmd/gohome/stdio_windows.go`
- Modify: `gohome/cmd/gohome/tui.go`
- Test: `gohome/cmd/gohome/background_test.go`

**Interfaces:**
- Consumes: Tasks 2, 4, 6, 7.
- Produces:
  ```go
  // backgroundPolicy picks the policy for a SIGHUP: yolo when the guard is in yolo mode, else park.
  func hangupPolicy(yolo bool) tui.BackgroundPolicy
  // enterBackground applies p to the guard (auto: SetAuto(true); yolo: SetYolo(true)),
  // updates the lock to background with p, and detaches fe with queued.
  // park while the guard is in yolo mode becomes yolo (spec: yolo skips park).
  // It returns the policy it applied.
  func enterBackground(g *guard.Guard, lock *session.Lock, fe *tui.Frontend, p tui.BackgroundPolicy, queued []agent.UserInput) (tui.BackgroundPolicy, error)
  // detachMessage returns the text printed after a Ctrl+Z detach.
  func detachMessage(pid int, p tui.BackgroundPolicy, sessionID, logPath string) string
  // redirectStdio points fds 0, 1, 2 and os.Stdin/Stdout/Stderr at the null device. Unix only; Windows returns nil.
  func redirectStdio() error
  ```

`detachMessage` text, exactly:
```
gohome is now running in the background (pid <pid>, policy: <policy>).
You can close this terminal or disconnect.
Watch or take over from another terminal with: gohome --session <id>
Log: <logPath>
```

`runTUI` changes:
- Add `syscall.SIGHUP` to `signal.Notify` (Unix only, through a small build-tagged helper). On SIGHUP:
  - If `state` is busy: `enterBackground(g, a.lock, fe, hangupPolicy(g.Yolo()), nil)`, then `p.Quit()`.
  - Otherwise: the current SIGINT path (cancel and quit).
- The `Background` slash callback calls `enterBackground` with the menu's choice, after checking `runtime.GOOS != "windows"`, and returns `detachMessage(...)`.
- After `p.Run()` returns, when `fe.Background()` reports true:
  - Print `m.DetachMessage()` to stdout when it's set (Ctrl+Z).
  - Then `redirectStdio()`, `signal.Ignore(syscall.SIGHUP)`, and `wg.Wait()` **without** calling `cancel()` first.
  - Then run the normal shutdown with `a.finish("background_done", ...)`, or `"parked"` when the frontend parked. SIGINT and SIGTERM still cancel through the existing goroutine, which is how the viewer's stop works.
- On start, when `a.resumed && a.sess.Parked != nil` (resolve this before `a.sess` is cleared), send `agent.UserInput{ResumeParked: true}` to the frontend's input after the loop starts, so the approval prompt appears. Expose this as `fe.Submit(agent.UserInput)` if no such method exists.
- Add `Guard.Yolo() bool`, `Guard.Auto() bool` and `SessionState.Busy() bool` getters if they're missing.

- [ ] **Step 1: Write the failing tests:**
  - `TestHangupPolicy`: `hangupPolicy(true) == BackgroundYolo`, and `hangupPolicy(false) == BackgroundPark`.
  - `TestEnterBackground_ParkUnderYoloIsYolo`: with `g.SetYolo(true)`, `enterBackground(..., BackgroundPark, ...)` returns `BackgroundYolo`, and the lock policy is `yolo`.
  - `TestEnterBackground_AutoSetsGuardAndLock`: after `enterBackground(g, lock, fe, BackgroundAuto, nil)`, `g.Auto()` is true and `ReadLock` shows `LockBackground` with policy `auto`.
  - `TestDetachMessage`: exact text for pid 48213, policy `park`, session `7f3a91`, and the log path.
  - `TestRedirectStdio_WritesSucceed` (Unix): run in a subprocess (`os.Args` re-exec test pattern) whose stdout is a pipe the parent closes. After `redirectStdio()`, `fmt.Println` and `fmt.Fprintln(os.Stderr, ...)` don't kill the process, and it exits 0.
  - `TestResumeParkedOnStart`: with a parked session file, `runTUI`'s start-up helper (pull it out as `startInputs(a) []agent.UserInput`) returns `[{ResumeParked: true}]`.
- [ ] **Step 2: Run** `go test ./gohome/cmd/gohome/ -run 'Hangup|EnterBackground|DetachMessage|RedirectStdio|ResumeParkedOnStart'`. Expected: FAIL.
- [ ] **Step 3: Implement.** `redirectStdio` on Linux uses `unix.Dup3(fd, n, 0)` and on darwin `unix.Dup2` (`golang.org/x/sys/unix`, already a dependency through `x/sys`). Split by build tags if needed.
- [ ] **Step 4: Run** `go test ./gohome/...`. Build the binary and check by hand: start `./bin/gohome` under `ssh localhost`, ask for a long shell command, kill the SSH client, and confirm the process is still alive (`ps`) and that a call needing approval ends in `parked` in the session file. Add flowchart nodes for SIGHUP and detach. Expected: PASS, and the manual check holds.
- [ ] **Step 5: Commit** `feat: SIGHUP and Ctrl+Z send the session to the background`.

### Task 9: Viewer mode in the TUI

**Files:**
- Create: `gohome/internal/tui/viewer.go`
- Modify: `gohome/internal/tui/model.go`, `gohome/internal/tui/model_keys.go`
- Test: `gohome/internal/tui/viewer_test.go`, `gohome/internal/tui/tui_snapshot_test.go`

**Interfaces:**
- Produces:
  ```go
  type ViewerState string
  const (ViewerRunning ViewerState = "running"; ViewerStopping = "stopping"; ViewerParked = "parked"; ViewerFinished = "finished"; ViewerLost = "lost")
  type ViewerStatus struct {
      State        ViewerState
      LastActivity time.Time
      PID          int
      Policy       string
      ParkedCall   string // summary of the parked call, e.g. "shell: rm -rf build/"
      Changed      bool   // the session files changed since the last poll
      History      []common.Message
      Children     []*session.Session
      TakeOver     bool   // the lock is free: the viewer should end so runTUI can resume
  }
  type ViewerCallbacks struct {
      Poll func() (ViewerStatus, error) // called every second
      Stop func() error                 // sends SIGINT to the background process
  }
  func (m *Model) StartViewer(sessionID string, cb ViewerCallbacks, first ViewerStatus) tea.Cmd
  func (m *Model) ViewerTakeOver() bool // true when the viewer ended to take over
  ```

Behaviour:
- In viewer mode, the editor area renders the panel (spec layout B). Line 1 is the header plus the state. Line 2 is `Last activity <n>s ago · pid <pid> · policy: <policy>` (minutes and hours past 60s and 60m). Line 3 is `You can type when it parks or finishes.  s: stop the run  q: quit`.
- `parked` shows `Waiting for your approval: <ParkedCall>` and then `Taking over...`. `finished` shows `The run finished. Taking over...`. `lost` shows `The background process ended without a clean stop. Resuming from the session file.`
- A 1s `tea.Tick` calls `Poll`. On `Changed` it replaces the timeline from `History` and `Children` (the same path as `LoadResumedSession`, after clearing). On `TakeOver` it sets the take-over flag and returns `tea.Quit`.
- Keys: `s` opens the stop confirmation. `[1]` calls `Stop` and sets the state to `stopping`. `q` opens the quit confirmation. `[1]` returns `tea.Quit` with the take-over flag off. Esc or `[2]` closes the confirmation. Scrolling and subagent views work as in a resumed session. All other keys do nothing.

- [ ] **Step 1: Write the failing tests:**
  - Snapshots `viewer_running`, `viewer_stopping`, `viewer_parked`, `viewer_finished`, `viewer_lost`, `viewer_confirm_stop`, `viewer_confirm_quit`. Use a fixed clock: `LastActivity` 12s before the test's `now`. Inject `now` through a Model field the tests set.
  - `TestViewer_StopConfirmCallsStop`: `s`, `1` calls `Stop` once, and the state becomes `stopping`. `s`, then Esc, doesn't call it.
  - `TestViewer_QuitConfirm`: `q`, `1` returns a quit cmd, and `ViewerTakeOver() == false`.
  - `TestViewer_TakeOverQuits`: a poll with `TakeOver: true` returns a quit cmd, and `ViewerTakeOver() == true`.
  - `TestViewer_TypingIgnored`: typing `hello` doesn't reach the editor or the input channel.
  - `TestViewer_ReloadOnChange`: a poll with `Changed` and a longer `History` shows the new assistant text.
- [ ] **Step 2: Run** `go test ./gohome/internal/tui/ -run 'Viewer|TestSnapshots'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** with `-update` once, then `go test ./gohome/internal/tui/`, and add flowchart nodes for the viewer states and keys. Expected: PASS.
- [ ] **Step 5: Commit** `feat(tui): read-only viewer for a background run`.

### Task 10: Viewer wiring and take-over

**Files:**
- Create: `gohome/cmd/gohome/viewer.go`
- Modify: `gohome/cmd/gohome/tui.go`, `gohome/cmd/gohome/main.go`
- Test: `gohome/cmd/gohome/viewer_test.go`

**Interfaces:**
- Consumes: `viewerTarget` (Task 2), Task 9.
- Produces:
  ```go
  // viewerStatus builds the status of the session at path: lock state, files' newest mtime, history.
  func viewerStatus(home, cwd, path string, last time.Time) (tui.ViewerStatus, error)
  // runViewer runs the viewer program. It returns true when the run parked or
  // ended and this process should take over.
  func runViewer(a *app) (takeOver bool, code int)
  ```

`viewerStatus` rules:
- Load the session with `session.Load(path)` and the children with `loadChildren`.
- `LastActivity` is the newest mtime of the session file and its child files. `Changed` means `LastActivity.After(last)`.
- Lock live: `ViewerParked` if `sess.Parked != nil`, else `ViewerRunning`. `PID` and `Policy` come from `LockInfo`.
- Lock not live: `TakeOver: true`. The state is `ViewerParked` if `sess.Parked != nil`. Otherwise it's `ViewerFinished` if the last line of the file is a `session_end` event, and `ViewerLost` if not.
- The viewer's own `stopping` state wins over `running` in the TUI (Task 9).

`Stop` sends `syscall.SIGINT` to `Info.PID` (Unix). `runTUI` runs `runViewer` first when `a.viewer != nil`. On `takeOver`, it calls `a.openSession(openOptions{id: <session id>})` and `a.startState()`, then carries on with the normal TUI. If the lock was taken by another process in between, it exits with the `errSessionInUse` message. On quit it exits `exitOK` and writes nothing.

- [ ] **Step 1: Write the failing tests** (build the session files with `session.OpenWriter` and `EncodeEvent`, and hold locks with `TryLock`):
  - `TestViewerStatus_RunningWhenLocked`.
  - `TestViewerStatus_ParkedWhenLockedAndParked`.
  - `TestViewerStatus_FinishedTakesOver`: no lock, and the last event is `session_end`.
  - `TestViewerStatus_LostWhenNoSessionEnd`: no lock, and the last event is `tool_result`. Gives `ViewerLost` with `TakeOver: true`.
  - `TestViewerStatus_ChangedOnlyWhenNewer`: the same `last` gives `Changed == false`, and an older `last` gives `true`.
  - `TestViewer_TakeOverLostRaceExits`: if another holder takes the lock before the take-over, `runTUI` returns `exitError`, and stderr has `open in another gohome`.
- [ ] **Step 2: Run** `go test ./gohome/cmd/gohome/ -run 'ViewerStatus|TakeOverLostRace'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./gohome/...`. Build and check by hand in two terminals: detach with Ctrl+Z under Park, run `./bin/gohome --resume` in the second terminal, see `running`, wait for the park, and confirm the approval prompt appears and the run carries on. Repeat with `s` (stop) and with a run that finishes. Expected: PASS, and the manual checks hold.
- [ ] **Step 5: Commit** `feat: watch a background run and take over when it parks or ends`.

### Task 11: logind notice

**Files:**
- Create: `gohome/cmd/gohome/logind_linux.go`, `gohome/cmd/gohome/logind_other.go`
- Modify: `gohome/cmd/gohome/tui.go`
- Test: `gohome/cmd/gohome/logind_linux_test.go`

**Interfaces:**
- Produces:
  ```go
  // logindNotice returns the startup notice when logout will kill this process, else "".
  func logindNotice() string
  // logindKills reports whether cgroup (the text of /proc/self/cgroup) is in a
  // login session scope and confs (logind.conf, then logind.conf.d/*.conf in
  // name order) set KillUserProcesses=yes. The last setting wins.
  func logindKills(cgroup string, confs []string) bool
  ```

The notice text: `Logging out will end gohome, even in the background (logind KillUserProcesses=yes). To keep it running: loginctl enable-linger, then start gohome with systemd-run --user --scope gohome.` It's added as a startup notice in `runTUI`. `logind_other.go` returns `""`.

- [ ] **Step 1: Write the failing test** `TestLogindKills`, as a table:
  - `0::/user.slice/user-1000.slice/session-3.scope` with `[Login]\nKillUserProcesses=yes` gives true.
  - The same with `no` gives false.
  - With no setting, false.
  - A drop-in setting `yes` after the main file's `no` gives true.
  - `0::/user.slice/user-1000.slice/user@1000.service/app.slice/x.scope` with `yes` gives false.
  - Commented `#KillUserProcesses=yes` gives false.
- [ ] **Step 2: Run** `go test ./gohome/cmd/gohome/ -run TestLogindKills` (on Linux, or `GOOS=linux go vet` on macOS). Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the test, plus `GOOS=linux go vet ./gohome/cmd/gohome/` and `GOOS=windows go vet ./gohome/cmd/gohome/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat: warn when logind will kill gohome on logout`.

### Task 12: Docs

**Files:**
- Modify: `docs/ADR.md`, `README.md`, `docs/MANUAL_TESTING.md`, `docs/FOLLOWUP_TASKS.md`, `docs/TODO`, `AGENTS.md` (package roles: `session` lock, `cmd/gohome` background.go and viewer.go)
- Regenerate: `docs/design/gallery.html`, `docs/design/flowchart.html`

- [ ] **Step 1: ADR-031** "Background runs park at approvals, and a viewer takes over". Cover:
  - Context (SIGHUP kills gohome; tmux isn't required).
  - Decision: the lock file with an OS lock; the `parked` event and load rule; SIGHUP means park, or yolo when yolo is on; the Ctrl+Z menu policies, with deny greyed out under yolo or auto; queued messages dropped on park; the viewer is read-only and gets control only on park or finish, plus a stop via SIGINT; headless refuses locked and parked sessions.
  - Why this isn't the client/server split ADR-014 rejects: one writer, no socket, the file and one signal.
  - Consequences: the shell prompt doesn't come back; no Windows support; logind.
  Add a line to ADR-014's consequences pointing to ADR-031.
- [ ] **Step 2: README:** Ctrl+Z, `/background`, the policies, watching with `--resume` or `--session`, the stop and quit keys, the logind workaround, and that Windows isn't supported yet.
- [ ] **Step 3: MANUAL_TESTING:** an SSH disconnect on Linux and macOS (parks); Ctrl+Z with each policy; the viewer stop; take-over after a park and after a finish; a parked subagent; a `lost` state after `kill -9`.
- [ ] **Step 4: FOLLOWUP_TASKS:** Windows background runs (`FreeConsole` for a planned detach; test whether Windows OpenSSH kills the process tree; handle the console close event as a clean stop). Mark `docs/TODO` item 3 as done, with a pointer to ADR-031.
- [ ] **Step 5: Regenerate** with `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`, then run `go test ./gohome/...`, `go vet ./gohome/...` and `golangci-lint run ./gohome/...`. Expected: all clean.
- [ ] **Step 6: Commit** `docs: ADR-031 background runs, README, manual tests, follow-ups`.
