# Headless Control Mode Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let another program run a full gohome session without the TUI: send, steer, stop, answer approvals and questions, and read saved sessions. The first user is GoMii, a separate web app for phones.

**Base branch:** `main`, at `94d8596` or later. That commit (#106) brought in the session lock, parked runs and `LoadLive`, which the plan uses. Checked against `main` on 2026-12-24.

**Architecture:** A new flag `--control` runs one session over JSONL on stdin and stdout, with a new frontend in `internal/control`. It reads stdin all the time, also during a run. Four one-shot flags list, show, stop and delete sessions. gohome gets no network code.

**Tech stack:** Go standard library. No new dependency.

## Decisions

| Decision | Why |
|---|---|
| New frontend in `internal/control`, not new branches in `internal/headless` | `--prompt -` keeps its exact behaviour and tests. It does not read stdin during a run, and scripts may depend on that. |
| One process per session | Same as ADR-031. A new session, resume, or change of model, project or settings is a restart with other flags. Measured: about 30 ms to start, 50 ms with a 5 MB session, 21 MB idle. |
| gohome keeps no message queue | The caller queues. A `user_message` during a run is refused. |
| When the caller goes away, the run goes on and parks at the first approval or question | Same as a lost terminal in ADR-031. A restart of the caller loses nothing. |
| It parks in yolo mode too | Decided 2026-12-24. Yolo still asks for writes to config or skill folders, for sudo without a password, and for the `question` tool. One rule for all modes, and the user can still answer later. |
| Not on Windows | Decided 2026-12-23. `--control` exits 1 there with a message. |

### ADRs this touches

Task 1 writes ADR-032. It must cover:

- **ADR-014 (no daemon without a new ADR).** The old daemon made a new frontend for each connection and made the TUI its client. Here the TUI is not involved, there is no socket, and one frontend lives as long as the process.
- **ADR-008 (headless).** `--prompt` keeps its rules. Control mode adds allow always, deny with a message, and auto mode that falls back to asking.
- **ADR-029 (only the TUI removes a cancelled run).** A `cancel` line does it too.
- **ADR-030 (the question tool is only in the TUI and in `--prompt -` with `--approve=ask`).** Control mode registers it too, in every mode.
- **ADR-031 (background runs).** Three differences:
  - Headless never parks and refuses a parked session. Control mode parks, and opens parked sessions.
  - SIGTERM cancels the run there. In control mode it parks an open prompt, and cancels only when no prompt is open.
  - A TUI background run under yolo refuses a config write or a sudo call without a password, and leaves a question unanswered. A detached control run parks at all three.

## Protocol, version 1

This section is the contract with callers. Task 6 moves it to `docs/CONTROL.md`.

### Start

```
gohome --control --cwd <dir> [--session <id> | --resume] [--model <name>] [--auto | --yolo]
```

- Any other flag together with `--control` is a usage error (exit 2).
- The first line on stdout is always `ready`. If gohome cannot start, stdout is empty, the reason is on stderr, and the exit code is 1.
- A resumed session uses `--model` or `defaultModel`, not the model it last ran on. That is how `--session` works today. A caller that wants the old model passes it.
- One JSON object per line, UTF-8, in both directions. Protocol lines have a `type`. Agent events have a `kind` and are the same as in `--prompt -`.
- The caller must always read stdout. If it stops, the agent blocks when the pipe is full.

### Lines from the caller

Every line gets exactly one `reply`. `ref` is optional and comes back in the reply.

| `type` | Fields | Accepted when |
|---|---|---|
| `user_message` | `content`, `images` (absolute paths) | No run is active |
| `compact` | | No run is active |
| `steer` | `content`, `session_id` (a running subagent; default is the main session) | A run is active and no steer is waiting for that session |
| `cancel` | | A run is active, or was just accepted |
| `set_mode` | `mode`: `ask`, `auto` or `yolo` | Always |
| `approval_response` | `id`, `decision`, and the fields below | That approval is open |
| `question_response` | `id`, and `answers` or `"decision":"deny_stop"` | That question is open |
| `exit` | | Always. Same as closing stdin |

`decision` of an approval:

| Value | Extra fields | Effect |
|---|---|---|
| `allow` | `sudo_password` | Run it once. Refused without a password when one is needed |
| `allow_always` | `pattern`, `allow_broad`, `sudo_password` | Save a whitelist rule and run it. Without `pattern`, the suggested one is used |
| `deny` | | Refuse. The run goes on |
| `deny_steer` | `content` | Refuse, and give the model this message |
| `deny_stop` | | Refuse and end the run. In a subagent, only the child ends |

A refused answer leaves the prompt open, so the caller can try again.

### Lines from gohome

| `type` | Fields | Meaning |
|---|---|---|
| `ready` | `protocol`, `version`, `pid`, `session_id`, `cwd`, `model`, `context_window`, `mode`, `resumed`, `parked`, `skills` | Started. With `parked: true` a run starts at once and asks the parked call again |
| `reply` | `ref`, `ok`, `code`, `error` | Answer to one input line |
| `approval_request` | As today, plus `suggested_pattern` and `can_allow_always` | Waits for an answer |
| `question_request` | As today | Waits for an answer |
| `steer_returned` | `session_id`, `content` | The model never read this steer. Give it back to the user |
| `run_end` | `session_id`, `outcome`, `error` | The run is over and the session file is complete, unless a `session not saved` notice came before it |
| `warning` | `message` | For example, a skipped whitelist rule |

- `outcome` is `done`, `cancelled`, `denied`, `parked` or `error`. A failed `/compact` ends as `done` with a `notice`; only a `compacted` event means it worked.
- `code` of a failed reply: `running`, `idle`, `waiting` (a steer is already waiting), `stale` (that prompt is not open), `broad_pattern` (send again with `allow_broad`), `invalid`.
- Only one prompt is open at a time, because subagents run one by one. It closes when an answer is accepted, or at `run_end`.

Agent events that callers need. Field names are those of `agent.Event`; durations are in nanoseconds.

| `kind` | Fields besides `sessionID` |
|---|---|
| `sending`, `compacting`, `thinking_done`, `tool_denied`, `run_done` | none |
| `token_delta`, `thinking_delta` | `textDelta`, `thinkingDelta` |
| `tool_call_done`, `tool_started` | `toolCallID`, `toolName`, `inputJSON` |
| `tool_result` | `toolCallID`, `result` {`content`, `isError`, `duration`} |
| `tool_refused` | `toolCallID`, `toolName`, `summary`, `errMessage` |
| `turn_done` | `stopReason`, `turnStats` |
| `usage_updated` | `usage` |
| `retrying` | `retryAttempt`, `retryMax`, `retryDelay`, `errMessage` |
| `error`, `notice` | `errMessage`, `notice` |
| `compacted` | `compactBefore`, `compactAfter` |
| `steer_delivered` | `steerText`, `images` |
| `user_images` | `images` |
| `rewound` | `rewoundText`: the cancelled message was removed (ADR-029) |
| `session_started` | `parentSessionID`, `toolCallID`: a subagent started |
| `session_ended` | `endReason`: a subagent ended |

There is no event for a normal user message, because the caller sent it. `run_done` also comes for subagents, so use `run_end` for the end of a run.

### When the caller goes away

`exit`, a closed stdin and a crash of the caller all do the same:

| State | What happens |
|---|---|
| No run | Exit 0 |
| A prompt is open | The call parks, exit 0 |
| A run is active | It goes on without a caller and parks at the first prompt. The lock changes to `background`, so `gohome --session <id>` in a terminal shows the viewer |

- In yolo mode a detached run usually runs to its end. It parks only at the prompts that yolo does not skip: a write to a config or skill folder, sudo without a password, and a question. With `GOHOME_SUDO_PASSWORD` set, sudo does not ask.
- The lock says policy `yolo` in yolo mode, else `park`. It is only for display.
- SIGTERM parks an open prompt; otherwise it cancels the run. SIGINT always cancels the run. The viewer's stop key and `--stop-session` send SIGINT. After a cancel by signal the exit code is 130.

### Session commands

One-shot flags that print and exit. `--show-session`, `--stop-session` and `--delete-session` look in the folder of `--cwd`, as `--session` does.

| Flag | Output |
|---|---|
| `--list-sessions` | One line per top-level session of **all** projects, newest activity first: `id`, `cwd`, `title`, `startedAt`, `lastActive`, `parked`, `live`, `lockMode` |
| `--show-session <id>` | One object: `id`, `cwd`, `model`, `state`, `live`, `lockMode`, `usage`, `messages`, `subagents` [{`id`, `parentToolUseIDs`, `messages`}] |
| `--stop-session <id>` | Sends the stop signal to a run in the background and does not wait for its end. When nothing is running it says so on stderr and exits 0. Refuses a session that is open in the foreground (exit 1) |
| `--delete-session <id>` | Deletes it as `/resume` does. Refuses a session in use |

- `state` is `running`, `parked`, `finished`, `lost`, or `open` (another gohome has it in the foreground).
- `messages` are `common.Message` values, without thinking signatures and redacted thinking. A skill block becomes `{"kind":"skill","text":"<name>"}`.
- `lockMode` is `foreground` or `background`, and only set when `live` is true.
- List and show never take the lock, so they work while a run is active.

Example:

```
< {"type":"ready","protocol":1,"session_id":"w6xkvhod","mode":"ask","parked":false,...}
> {"ref":"1","type":"user_message","content":"run the tests"}
< {"type":"reply","ref":"1","ok":true}
< {"kind":"sending","sessionID":"w6xkvhod"}
< {"type":"approval_request","id":"call_1","tool":"shell","summary":"go test ./...","suggested_pattern":"^go test",...}
> {"ref":"2","type":"approval_response","id":"call_1","decision":"allow"}
< {"type":"reply","ref":"2","ok":true}
< {"kind":"tool_started","toolCallID":"call_1",...}
< {"type":"run_end","session_id":"w6xkvhod","outcome":"done"}
```

## Global Constraints

- `internal/tui` changes only in the flowchart tests. `internal/control` does not import it.
- Existing headless tests pass unchanged, apart from the rename of `checkAnswers` and the new text of `repairHint` (Task 3).
- The sudo password never appears on stdout, in the log or in the session file.
- `run_end` is written only after the session file holds the whole run. `Writer.Len()` waits for that.
- A cancel is never lost and never hits the next run (Task 3).
- Every commit passes `go test ./gohome/...`, `go vet ./gohome/...` and `golangci-lint run ./gohome/...`. New tests also pass with `-race`.
- A task that changes flowchart nodes regenerates the pages: `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`

## Review Focus

- `cancel` right behind `user_message`, before the run has started: the run must still be cancelled.
- `cancel` that arrives as a run ends: it must not cancel the next run. Clear the flag before `run_end` is written.
- A steer to a subagent that ends before reading it: returned once, and never read by the next subagent.
- An answer and a closed stdin at the same moment: the answer wins, as in `awaitReply` in `tui/frontend.go`.
- The caller dies during a shell command: gohome must not die from SIGPIPE, and the child processes must not inherit an ignored signal.

## Task 1: ADR-032

**Files:** modify `docs/ADR.md`.

- [ ] Write ADR-032 from "Decisions" and "ADRs this touches". Add a "Changed" line to ADR-008, 014, 029, 030 and 031 that points to it.
- [ ] Commit: `docs: ADR-032 headless control mode`.

## Task 2: The control frontend

**Files:** create `gohome/internal/control/control.go`, `prompt.go`, `control_test.go`. Modify `internal/headless/question.go` (export `CheckAnswers`).

**Produces (package `control`):**

```go
type Hooks struct {
	Cancel   func()                  // cancels the run at work, or the one about to start
	SetMode  func(mode string) error
	Detached func()                  // the caller left during a run
	Ended    func()                  // a run ended: forget a cancel that came too late
}
func New(in io.Reader, out io.Writer, mainID, sudoPassword string) *Frontend
func (f *Frontend) Start(h Hooks, parked bool)       // starts reading; parked queues UserInput{ResumeParked: true}
func (f *Frontend) Line(v any)                       // writes one protocol line
func (f *Frontend) RunEnded(outcome, errText string) // steer_returned if needed, then run_end
func (f *Frontend) Terminate() bool                  // SIGTERM: parks an open prompt and reports true
var ErrDone error                                    // AwaitUserInput: no more input
```

It implements `agent.Frontend`, `agent.ChildSteerer`, `guard.Frontend` and `tools.Asker`.

**Design:** one goroutine reads stdin and handles each line under one mutex, which guards `running`, the open prompt, the current subagent and the unread steers. Images are decoded before the mutex is taken. Output has its own mutex. `Hooks` functions run under the state mutex, so they must not call back into the frontend.

- [ ] Write table tests for each input line: accepted and refused states, reply text, code and `ref`. Include invalid JSON, an unknown type, an empty message and a missing image.
- [ ] Write approval tests: every decision; a stale id; `allow` without a needed password; `allow_always` on a config write, with an interpreter pattern (refused by `guard.NormalizeRule`), and with a broad pattern with and without `allow_broad`.
- [ ] Write question tests: answers, answers that do not fit, `deny_stop`.
- [ ] Write steer tests: delivered, returned at the end of a run, returned at the end of a subagent, refused for a subagent that is not running.
- [ ] Write tests for a caller that leaves: idle, with an approval or a question open (both return `tools.ErrParked`), during a run (`Detached` is called once), and with a message accepted just before.
- [ ] Implement. Commit: `feat(control): two-way JSONL frontend`.

## Task 3: The `--control` flag

**Files:** create `gohome/cmd/gohome/control.go`, `control_test.go`. Modify `main.go`, `app.go` (`openOptions.control`: may open a parked session), `loop.go`.

**Produces:**

```go
func runControl(a *app, mode, sudoPassword string, stdin io.Reader, stdout, stderr io.Writer) int
func runOutcome(err error) (outcome, text string)
func (l *inputLoop) cancelRunOrNext() // cancelRun, or cancel the accepted run when it starts
func (l *inputLoop) dropCancel()
```

- [ ] Write flag tests: allowed and refused combinations, exit 2, and exit 1 on Windows.
- [ ] Write a loop test: a cancel between "accepted" and "started" cancels that run, and one after the end does not touch the next.
- [ ] Write end-to-end tests that run the real `main` with the fake model of `pty_test.go` (`startFakeModel`, `sseShell`; no pseudo-terminal needed): message, approval, question, steer, cancel, subagent approval, compaction, images.
- [ ] Implement. Like the TUI, set the classifier in every mode so `set_mode auto` works, and register the question tool. Whitelist and skill warnings become `warning` lines after `ready`.
- [ ] Test and implement `runOutcome`. It checks `tools.ErrParked` itself: `isRunError` counts a parked run as a failure, because `--prompt` never parks.
- [ ] In `inputLoop.run`, call `writer.Len()`, then send the `session not saved` notice, then call `onRunEnd`. Today the notice comes after `onRunEnd`, so a caller would read `run_end` first. Test that the session file is complete each time `run_end` is read, and that after a failed write the notice comes before `run_end`.
- [ ] `repairHint` in `app.go` says "run gohome without --prompt", which is wrong for `--control`. Change it to "run gohome in a terminal to repair it with the setup wizard", with its test in `main_test.go` and the label of flowchart node `st_broken_headless`.
- [ ] Commit: `feat: --control runs a session for another program`.

## Task 4: When the caller goes away

**Files:** modify `gohome/cmd/gohome/control.go`, `control_test.go`.

- [ ] Write tests with the real process: stdin closed while idle, at an approval, at a subagent's approval, at a question, and during a shell command; both pipes closed, as in a crash; SIGTERM at an approval; SIGINT during a detached run.
- [ ] Write tests for a detached run in yolo mode: it parks at a config write, at sudo without a password and at a question, and otherwise runs to its end.
- [ ] Write a test that parks the same call twice, then allows it: it runs once.
- [ ] Implement: `Detached` updates the lock to `LockBackground`. Catch SIGPIPE with `signal.Notify`, not `signal.Ignore`. `session_end` gets the reason `parked` or `exit`.
- [ ] Add a case to `TestPTY`: the viewer opens on a detached control run and takes over when it ends.
- [ ] Commit: `feat: a control run survives its caller`.

## Task 5: Session commands

**Files:** create `gohome/internal/session/listall.go`, `listall_test.go`, `gohome/cmd/gohome/sessioncmd.go`, `sessioncmd_test.go`. Modify `session/list.go` (`Listing` gets `CWD`, `Parked`, `LockMode`), `main.go`.

**Produces:** `func ListAll(home string) ([]Listing, error)` in package `session`.

- [ ] Write `TestListAll`: several projects, subagent files left out, order, live and parked. `Parked` reads only the last line of the file (`session_end` with reason `parked`). It is a hint: after a `kill -9` it can be wrong, and `ready` tells the truth.
- [ ] Write tests for the other three. Show and stop reuse `runWatch.load` and `runWatch.stop` in `viewer.go`; `state` needs its own value `open` for a session in the foreground. `runWatch.stop` returns no error when nothing is running, so `--stop-session` reads the lock first to report that.
- [ ] Set `LockMode` in `List` and `ListAll` from the `ReadLock` call that already sets `Live`.
- [ ] Implement. Listing 500 sessions must stay well under a second (44 ms in the trial).
- [ ] Commit: `feat: list, show, stop and delete sessions from the command line`.

## Task 6: Docs

- [ ] Move the protocol to `docs/CONTROL.md`. Say that a change which breaks callers raises `protocol`, and a new field or event does not.
- [ ] README: the new flags and a short "Control mode" section. AGENTS.md: the new files and package. CHANGELOG: Unreleased.
- [ ] Add flowchart nodes for control mode in `flowchart_nodes_headless_test.go`, and regenerate the pages.
- [ ] Add a section to `docs/MANUAL_TESTING.md`: drive a session by hand with `gohome --control`.
- [ ] Commit: `docs: control mode`.

## Task 7: Live test

- [ ] Run every row of the protocol tables against a real local model on Linux and macOS, with a small script. Include sudo with a real password.
- [ ] Write the results to `docs/reviews/`, and new items to `docs/FOLLOWUP_TASKS.md`.

## Left out

- **Editing settings.** It would put API keys and safety rules on the network path.
- **Several sessions or runs in one process.**
- **Taking control of a detached run again.** The caller can watch it, stop it, or open the session when it ends.
- **A cached sudo password** (`cacheSudoPassword`). Control mode asks each time, unless `GOHOME_SUDO_PASSWORD` is set.
- **The vision notice** at startup.
- **Subagent files of a deleted session.** They stay on disk today when `/resume` deletes a session. `--delete-session` does the same.

## What was tried first

A throwaway version of Tasks 2 to 5 was built outside the repo (about 700 lines, not kept) and driven by scripts with a fake model on Linux, with the race detector for most cases. These worked: every input line, 15 cancels sent right behind a message, parking twice, a subagent's approval, compaction, images, the TUI viewer on a detached run, and a complete session file at each of 20 `run_end` lines. The existing tests for `agent`, `session`, `headless`, `tui` and `cmd/gohome` still passed.

Not tried: macOS, a real model, sudo with a real password, parking at a question, the `code` field, `--stop-session` and `--delete-session`.
