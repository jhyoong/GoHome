# Edit unsent messages, and a clean cancel

Date: 2026-12-21. Size: small change (short design).

## Intent

1. **Edit unsent messages.** During a run, a message typed but not yet read by the model (the pending steer, and the queued messages) can only be dropped (Ctrl+D drops the newest queued one). The user wants to get them back to fix or change them, without retyping.
2. **A clean cancel.** Esc Esc keeps the user's message in the history and adds `[Cancelled by the user]` (ADR-027). When nothing outside the conversation has happened yet, the user wants the cancel to undo the send: the conversation looks as if the message was never sent, and the message is back in the editor.

## Goals

- During a run, one Esc puts every unsent message (the pending steer of the focused view, then the queued messages, in order) back into the main editor, one per line, ahead of any text already there. Nothing is left under "Pending:" or "Queued:".
- When a TUI cancel ends a run in which no tool ran, the user message of that run is removed from the history and the session file, and the screen and editor go back to how they were before it was sent.

## Non-goals

- Editing a message in place in the Pending/Queued list, or pulling back one message at a time.
- Undoing anything once a tool has run (file edits, shell commands, subagents).
- Changes to headless mode: its cancel stops the process, and the prompt stays recorded (ADR-027 as is).

## Anti-goals

- The model must never forget something it changed: a run in which any tool ran is never cut.
- A message must never be lost: it is either still on its way to the model, or back in the editor.

## Approaches

1. **The agent decides the cut and tells the TUI (picked).** The agent alone knows for sure whether a tool started and what the history holds, so the rule has no race.
2. The TUI decides from the tool cards it has seen, and asks the agent to drop the message. Rejected: the TUI learns about a tool after the agent starts it, so it can cut a run in which a tool already ran.
3. Do not save the user message until a tool starts. Rejected: a crash or a closed terminal while the model thinks loses the message, and it changes how every run is saved.

For the session file, a plain removal (cut the file back to its length before the message) was picked over a `rewind` entry: the file ends up as if the message was never sent, and loading and `/resume` do not change. A record of a withdrawn message has no use.

## Design

### Esc pulls back unsent messages

- In `handleNormalKey` (`tui/model_keys.go`), before the Esc Esc cancel rule: while a run is active and there is something under "Pending:" or "Queued:", Esc pulls it back and does nothing else. It also clears `lastEsc`, so a second Esc is the first press of the cancel, not the cancel.
- The pending steer is taken with a non-blocking read of the steer channel of the focused view (`steerCh` for the main view, `childSteerCh` for a subagent view):
  - Read succeeds: the text goes back to the editor and `PendingSteer` is cleared.
  - Channel empty: the agent has already taken it, and it shows in the chat shortly (`steer_delivered`). It stays under "Pending:" and the status says the model already has it.
- The queued messages (`pendingMessages`) are all taken.
- The texts go to the editor with `restoreToEditor` (steer first, then the queue in order, then the text already in the editor). The status says the messages are back in the editor.
- With nothing to pull back, Esc works as today.
- Ctrl+D and `/clear-queue` stay. The help overlay lists the new Esc.

### Esc Esc cuts a run in which no tool ran

A run is **cut** when all of these hold; otherwise ADR-027 applies unchanged:

- it was cancelled by the TUI (Esc Esc, `/cancel`, or any other TUI path into `cancelRun`), not by a headless shutdown;
- no tool call was executed in the run (a call skipped, denied or still waiting for approval does not count as executed);
- no compaction ran in the run;
- no steer was delivered in the run.

The model may have thought, streamed part of a reply, or asked for tool calls that never ran; all of that goes.

Agent side (`internal/agent`, `cmd/gohome/loop.go`):

- Before the user message of a run is saved, the agent records where the run starts: the history length and the session file length.
- On a cut, instead of `markCancelled`, the agent truncates the history back to that length and has the writer truncate the file back to that length, then emits a new event (`EventRewound`) carrying the user's message text.
- `session.Writer` gets two requests that go through its write queue, so they stay in order with the writes before them: one returns the current file length, one truncates the file to a given length. Later writes append after the cut.
- Copies of attached images next to the session file are left. Nothing points at them; the editor text still names the source path.

TUI side:

- `cancelRunWith` works as today (unsent messages to the editor, "Cancelled." notice).
- On `EventRewound`, the main timeline is cut back to just before the last user entry (this also removes the partial reply and the notice), the message text goes into the editor ahead of the restored unsent messages (`restoreToEditor` prepends), and a status or notice says the message is back in the editor. Image paths in the text attach again when it is sent.

### Records

- New ADR-029 (amends ADR-027): a TUI cancel before any tool runs removes the request instead of marking it cancelled. ADR-003's cancel note gains the Esc pull-back.
- Flowchart: add nodes for the Esc pull-back and the cut-or-mark decision, and the new event, in `tui/flowchart_nodes_*_test.go`; regenerate `docs/design/`.

## Tests

- TUI: snapshot of Esc with pending and queued messages (editor filled, list gone); Esc when the agent already took the steer; Esc then Esc does not cancel; `EventRewound` cuts the timeline and fills the editor.
- Agent: a cancel during thinking or reply text cuts the history and emits `EventRewound`; a cancel after a tool ran, after a compaction or after a delivered steer marks the run cancelled as today; a headless cancel never cuts.
- Writer: the length request and truncate stay in order with queued writes, and writes after a truncate append at the new end.

## Left to the builder

- How the agent knows a cancel came from the TUI (for example a flag set by `inputLoop.cancelRun`).
- The names of the new event, writer methods and status texts.
- Whether the cut-back state lives on the agent, the session or the input loop.
