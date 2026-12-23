# Background runs: keep a session running after the terminal goes away

Date: 2026-12-23. Size: project (written design, then a plan).

## Intent

The user runs gohome in a plain remote terminal (SSH, no tmux or screen). If the connection drops, gohome dies with whatever it was doing. The user wants:

1. A run to keep going when the terminal goes away, whether the connection drops or the user leaves on purpose.
2. To come back from another terminal (on the same host), see what the run is doing, and step back into the session.

tmux must not be a requirement. Today `docs/TODO` item 3 asks for this.

## Goals

- **Lost connection (SIGHUP):** gohome keeps running with no screen. It never acts without the user's approval: when a tool call needs approval, it *parks*. It saves a `parked` event and exits cleanly. If the run finishes first, it exits then.
- **Planned detach (Ctrl+Z or `/background`):** a menu lets the user choose how the run behaves without them: park, or carry on under a headless policy (deny, auto or yolo), or go back to the session.
- **Resume a parked session:** the approval prompt for the parked call appears again, and the run carries on from that call, including when the call was inside a subagent.
- **Watch a live background run:** `gohome --resume` or `gohome --session <id>` on a session that a background process is still running opens a read-only *viewer*. It shows the conversation as it grows and a panel with the run's state. The user can stop the run, or quit the viewer and leave the run going. When the run parks or finishes, the viewer takes over and becomes a normal session.
- **logind warning:** on Linux, warn once at startup if logging out will kill gohome anyway.

## Non-goals

- Taking control of a run while it's still working: no typing, steering or answering approvals from the viewer. Control comes only when the run parks or finishes, or after the user stops it.
- A daemon, a socket, or any other channel between processes besides the session file, a lock file and signals (see ADR-014).
- Getting the shell prompt back after a detach. Go can't fork a running process, and starting a new process would drop an LLM request or tool call already in progress. The old terminal shows a message and is safe to close.
- Live token streaming in the viewer. Streamed text isn't saved, so the viewer shows whole messages.
- Reattaching from another machine without logging into the host. The session file lives on the host, and the viewer must run there as the same user.
- Windows background runs. These are a follow-up (see Windows below).
- Moving gohome out of a logind session that will be killed on logout.

## Anti-goals

- **Never act without approval unless the user said so.** Without an explicit choice from the menu, nothing runs that needs approval. Yolo mode already being on counts as the user saying so. In particular, a classifier rejection or failure in auto mode parks the call; it doesn't refuse it and keep going.
- **Never two writers on one session file.** At most one process writes a session file at a time.
- **Don't change headless mode.** `--prompt` keeps its refuse-and-carry-on behaviour (ADR-008). Parking is only for background runs.
- **Never lose a parked call.** A parked call must not be filled in with a `skipped` result on load.

## Decided with the user

- SIGHUP means park. The user didn't agree to anything else.
- The detach key is **Ctrl+Z**, plus a `/background` slash command that does the same thing. (Ctrl+D is taken: it removes the last queued message, and deletes items in lists.)
- The detach menu is one flat list:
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
  If yolo or auto mode is on when the menu opens, "Carry on, deny" is greyed out and can't be chosen.
  The menu title or text should make clear that, unlike Ctrl+Z in a shell, this doesn't suspend the process, and the prompt doesn't come back.
- After a detach, the TUI is replaced by a short message: the pid, the policy, how to watch or take over (`gohome --session <id>`), and that the terminal is safe to close.
- The viewer shows a boxed panel **in place of the editor** (layout B from the mockups):
  ```
  ╭──────────────────────────────────────────────────────────────────────╮
  │ Watching a background run  ·  running                                │
  │ Last activity 12s ago · pid 48213 · policy: park                     │
  │ You can type when it parks or finishes.  s: stop the run  q: quit    │
  ╰──────────────────────────────────────────────────────────────────────╯
  ```
  States: **running** (last activity time), **stopping** (stop sent, waiting for a clean end), **parked** (shows the call waiting for approval, then takes over), **finished** (takes over), **lost** (the process died without a clean end, resumed from the file, and unfinished calls show as skipped).
- **Stop (`s`) and quit (`q`) each ask for confirmation**, in the style of the approval prompt (`[1] Stop the run / [2] Keep watching`, Esc keeps watching). Quitting the viewer leaves the background run going and shows the command to watch it again.
- Stop sends SIGINT to the background pid. The background process cancels the run the normal way (`[Cancelled by the user]`, ADR-027), then exits, and the viewer takes over.
- **Subagents:** a call parked inside a subagent rebuilds both levels on resume: the child carries on from its parked call, then the parent carries on from its `subagent` call.
- **Stale reads:** after a takeover, the `edit` tool's read state (kept in memory, `session.readFiles`) is gone, so the model has to read a file again before editing it. This is intended.
- **Windows:** background runs are a follow-up. For now, see Windows below.
- **logind:** at startup on Linux, if `/proc/self/cgroup` shows a login session scope and logind is set to kill user processes on logout (`KillUserProcesses=yes`), show one notice. It says logging out will end gohome even in the background, and suggests `loginctl enable-linger` with `systemd-run --user --scope gohome`.

## What the code does today (checked)

- `cmd/gohome/tui.go:163` only handles SIGINT and SIGTERM. SIGHUP kills the process.
- When `p.Run()` returns, the shutdown sequence cancels the agent (`tui.go`). The agent's life is tied to the TUI.
- The guard gets its frontend once at startup (`guard.NewGuard`). The TUI frontend's `RequestApproval` (`tui/frontend.go:164`) sends a message to the Bubble Tea program and blocks.
- The assistant message with tool calls is saved before the guard runs (`agent/run.go`). Each tool result is saved as it completes (`recordToolResult`). A cancel writes `skipped: cancelled` for the rest, plus the ADR-027 marker. A hard kill leaves calls with no result, and on load `repairToolResults` (`session/validate.go`) fills them with `skipped: no result recorded`.
- `Run` always starts with a `Turn()`. There's no way to start partway through a message's tool calls.
- Headless policies are in `headless/policy.go`. In every policy, a refusal becomes a tool error and the run continues. `auto` refuses on classifier rejection or failure.
- Shell child processes run in their own session (`tools/shell_unix.go`, `Setsid`), so the terminal's SIGHUP doesn't reach them.
- The session writer queues events on a 64-slot channel (`session/writer.go`) and opens the file with `O_APPEND`. Nothing marks a session as open by a process.
- ADR-014 removed a daemon and says not to add a daemon or client/server split without a new ADR. This design keeps one process per session. The viewer is a second gohome that only reads the file and sends one signal, so it isn't a client/server split. Record this in a new ADR (ADR-031) all the same.

## Design

### 1. Session lock

- Every gohome process that writes a session file holds a lock for it, both the normal TUI and a background run. The lock is a file next to the session file with: pid, process start time, mode (`foreground` or `background`), the background policy, and the time it was written.
- A lock is *live* if the pid exists and its start time matches. Otherwise it's stale (a crash, or a reused pid) and is ignored and replaced.
- Taking the lock must be atomic, so that two viewers racing to take over can't both win.
- The lock is released only after the session writer has been closed (all queued events flushed).
- Opening a session whose lock is live:
  - `background`: open the viewer.
  - `foreground` (open in another terminal): refuse with a clear message. (Builder's choice on wording.)
- The `/resume` list in the TUI marks live sessions and doesn't swap into them. (My call: keeps the in-TUI swap simple.)

### 2. Going to the background

Both ways end in the same internal mode, *background*, with a policy: `park`, `deny`, `auto` or `yolo`.

- **SIGHUP:** policy `park`. Add SIGHUP to the signals the TUI handles. The terminal is already gone, so terminal restore errors are ignored.
- **Ctrl+Z / `/background`:** opens the menu. "Back" closes it. Any other choice sets the policy.
- **Entering background mode:**
  - Stop the Bubble Tea program without cancelling the agent. The agent's life must no longer be tied to `p.Run()` returning.
  - For Ctrl+Z, print the detach message before letting go of the terminal.
  - After that, nothing may write to the terminal. Point stdout and stderr at the null device: a write to a dead pty fails, and on a pipe Go would kill the process with SIGPIPE.
  - Ignore further SIGHUPs.
  - Update the lock to `background` with the policy.
  - The TUI frontend keeps serving the agent (`Emit`, `RequestApproval`, `AwaitUserInput`, `SteerCh`) in a no-screen mode. The guard keeps the same frontend object.
- **Approvals in background mode** (what the frontend's `RequestApproval` does):
  - `park`: park (section 3).
  - `deny`, `auto`, `yolo`: the same decisions as the headless policies in `headless/policy.go`, refuse-and-continue included. Reuse that logic rather than copy it. For `auto`, the guard must be in auto mode so the classifier runs. For `yolo`, the guard's yolo mode. The denylist applies in every policy.
  - Sudo: a call that needs a password the process doesn't already have parks under `park`, and is refused under the carry-on policies (as in headless).
  - Writes to `.gohome` or skill folders always need the user. They park under `park`, and are refused under the carry-on policies (as in headless).
- **Yolo and auto toggles:** the chosen policy decides the guard's mode. `deny` can't be chosen while yolo or auto is on (greyed out in the menu). `auto` turns auto mode on. `yolo` turns yolo mode on. With yolo on, `park` (from the menu or SIGHUP) is skipped and the run carries on as under `yolo` (decided with the user). The two cases that still reach the frontend under yolo, writes to `.gohome` or skill folders and sudo calls that need a password the process doesn't have, are refused as in headless `yolo`, and the run continues. (My call.) The detach message and the viewer panel show the policy as `yolo`.
- **Auto mode while in `park`:** if the session was in auto mode before the detach, the guard's classifier still runs. A call it allows runs. A call it rejects, or a classifier failure, reaches the frontend and parks.
- **When the run ends** (finished, failed, denied, cancelled, parked): the process runs its normal shutdown (session_end, writer close, blank session cleanup, lock release) and exits. Messages the user queued before the detach are delivered as normal if the run ends any way other than parking, since the user sent them. (My call.)
- **Queued messages and a waiting steer when the run parks are dropped** (decided with the user). They aren't saved. The `parked` event may record how many were dropped so the viewer or resume can show a one-line notice. (Builder's choice.)
- **Ctrl+Z, `/background` or SIGHUP while no run is active:** there's nothing to keep alive. SIGHUP shuts down cleanly. Ctrl+Z and `/background` show a notice saying nothing is running. (My call.)
- **When the menu can open:** only from the main editor, not while an approval prompt, dialog or overlay is open. If a run is waiting on an approval, the user answers it first. (My call.)
- **SIGHUP while a dialog is open** (approval prompt, sudo password, menu): the pending approval is handled under `park`: it parks.

### 3. Parking

- Parking is a new way for a run to end. The agent writes a `parked` event to the session file with the tool_use ID of the call that needs approval (and, inside a subagent, enough to find the child; see subagents). Then it ends the run.
- The parked call and the calls after it in the same message get **no** tool result and no cancel marker. Calls before it already have their results saved.
- The loader treats a session that ends with a `parked` event specially: `repairToolResults` doesn't fill in the parked call and the calls after it. The loaded session carries the parked state: the message and the index of the parked call.
- A `parked` event followed by any later activity in the file is no longer pending. Normal repair applies to it.
- **Resuming a parked session:**
  - The TUI shows the history, then the normal approval prompt for the parked call (through the normal guard path, so a call that a whitelist change now allows runs without asking).
  - The agent carries on from the parked call: dispatch it and the remaining calls of that message, then continue the loop with the next `Turn()`. Nothing is sent to the LLM again (ADR-010). This needs a new entry point in the agent that starts at tool dispatch instead of at `Turn()`.
  - The approval prompt's deny options behave as they do in a live run (ADR-009).
  - Esc Esc at the re-shown prompt cancels the run as normal (ADR-027). ADR-029's clean cancel doesn't apply, because the message wasn't sent in this run.
- **Subagents:** subagents run one at a time inside the parent's `subagent` tool call. When a child parks:
  - The child writes its own `parked` event and ends.
  - The parent's `subagent` call gets no result. The parent writes its own `parked` event for its `subagent` call, which points at the child.
  - On resume, the child carries on first (approval prompt, then the child's remaining loop). Its final result becomes the result of the parent's `subagent` call, and the parent then carries on from there. This reuses the existing child-resume mechanism (ADR-009) where it fits.

### 3a. Headless mode and locked or parked sessions

- `--prompt` with `--resume` or `--session` on a session with a live lock (foreground or background): refuse with a clear error, exit code 1 (decided with the user).
- The same on a parked session: refuse with a clear error saying the session has a parked call and should be opened in the TUI, exit code 1 (decided with the user).
- Headless runs take the session lock like any other writer. Otherwise headless is unchanged: it never parks.

### 4. The viewer

- Opened by `--resume` or `--session <id>` when the session's lock is live and in `background` mode.
- It loads the session and its subagent files the same way resume does, and shows them read-only. It reloads when the file changes. Reloading the whole file each time is fine: compaction replaces history, so trying to apply only the new lines is fragile.
- The panel (see "Decided with the user") replaces the editor. "Last activity" is the time since the newest event in the session file or its child files. While a tool is running, the panel may also show which tool. (Builder's choice.)
- Keys: `s` stop (confirm, then SIGINT to the pid, state becomes "stopping"), `q` quit (confirm, then exit without touching the session). Scrolling and opening subagent views work as they do in a resumed session. Nothing else.
- **Taking over:** when the lock is released (the process has exited), the viewer takes the lock, reloads the file, and becomes a normal session:
  - parked: show the approval prompt and carry on (section 3)
  - finished, failed, denied or cancelled: show the editor
- If the lock goes stale without a clean end (the process was killed), the state is **lost**. The viewer takes the lock and resumes normally, with the usual repair.
- If another viewer takes the lock first, this viewer sees a lock in `foreground` mode and says the session was taken over in another terminal, then stays read-only or exits. (Builder's choice.)
- After a takeover, settings and model come from the current settings files, as with any resume. Runtime yolo or auto toggles from the background process aren't carried over. (My call: same as a normal resume today.)

### 5. Windows

- No background mode for now. Ctrl+Z and `/background` show a notice that background runs aren't supported on Windows yet.
- Closing the console gives about 5 seconds before Windows kills the process. Handle that close event like SIGINT (a clean cancel and shutdown, so the session file is complete), if that fits in the time. (My call: optional, small.)
- Add a follow-up task: try `FreeConsole` for a planned detach, and test whether the Windows OpenSSH server kills the process tree on disconnect.

### 6. logind notice

As described under "Decided with the user". Linux only, shown once per process, at startup.

## Docs and tests

- New ADR-031 (background runs, parking, the viewer, why this is not a client/server split under ADR-014). Update ADR-014's consequences ("there is no reconnecting to a running session") to point at it.
- README: Ctrl+Z, `/background`, the viewer, `--session` to watch, logind and Windows notes.
- Help overlay and the slash command list: Ctrl+Z and `/background`.
- `docs/design/flowchart.html`: new nodes for SIGHUP, the detach menu, background approval policies, parking, resuming a parked call, the viewer and takeover. Regenerate (CI checks it).
- Snapshot tests: detach menu, detach message, viewer panel in each state, stop and quit confirmations, re-shown approval prompt after resume.
- Unit tests: lock (live, stale, reused pid, race), loading a parked session (no repair of parked calls, a later event cancels the parked state), subagent parking, the background approval policies, auto-mode rejection parks.
- `docs/MANUAL_TESTING.md`: SSH disconnect on Linux and macOS, Ctrl+Z with each policy, the viewer stop, takeover after park and after finish.
- `docs/FOLLOWUP_TASKS.md`: Windows background runs.

## Left to the builder

- The lock file's name, format and the atomic-create method.
- How the viewer notices file changes (polling is fine).
- Names of new events, fields and types.
- How the TUI frontend switches into no-screen mode, as long as the guard keeps one frontend object.
- Exact wording of notices and messages.
