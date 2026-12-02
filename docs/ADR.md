# Architecture Decision Records

Each record states one decision, why it was made, and what follows from it. Add new records at the end with the next number. Do not edit an accepted record; add a new one that replaces it.

Status values: Proposed, Accepted (decided, not built yet), Implemented, Superseded.

---

## ADR-001: Link subagent sessions to their tool entry by tool_use ID

- Date: 2026-12-02
- Status: Implemented (commit `42ccc6e`, branch `fix/subagent-linking`)
- Review: `docs/reviews/2026-12-02-subagent-investigation.md`, finding 1

### Context

When one assistant message has several `subagent` calls, all their tool entries are on the main timeline before the first child starts. The TUI linked each new child to the last unlinked `subagent` entry, so the links came out reversed (child 1 to entry 3, child 3 to entry 1). The child's tool calls then showed under the wrong entry on the main view.

The agent already knew the correct link: `Spawn` stores the parent's tool_use ID in the child session (`ParentToolUseID`), and `/resume` already links by it.

### Decision

- `EventSessionStarted` carries the parent session ID (`Event.ParentSessionID`) and the parent tool_use ID (`Event.ToolCallID`).
- The TUI links the child to the `subagent` entry with that exact tool_use ID.
- If the event has no ID, or no entry matches, the TUI links to the oldest unlinked `subagent` entry. This is correct because the agent runs the tool calls of one message in order.

### Consequences

- Live linking and `/resume` linking use the same key.
- The `session_started` event in headless JSONL output has two new optional fields: `parentSessionID` and `toolCallID`.

---

## ADR-002: Route steer messages by the focused view

- Date: 2026-12-02
- Status: Accepted (not built yet)
- Review: `docs/reviews/2026-12-02-subagent-investigation.md`, finding 2

### Context

Today a subagent cannot be steered:

- Child views are read-only. Enter shows "switch to the main session to send".
- The child agent gets no steer channel (`noSteerFrontend` in `internal/agent/spawn.go`).
- A steer sent from the main view while a child runs waits in the main steer channel. When the parent loop resumes, it skips every remaining tool call in that message with `skipped: user steered`. With three subagent calls, a steer sent during child 1 cancels children 2 and 3.

### Decision

- A steer sent while a child (subagent) view is focused goes to that running child.
- A steer sent from the main view goes to the main session.

### Consequences

- The child agent needs its own steer channel, and the TUI must send to the channel of the focused session.
- Child views stop being fully read-only while the child runs. They stay read-only once the child is done.
- The main-view behavior (a steer skips the remaining tool calls) is unchanged by this decision. Whether a main-view steer should skip remaining subagent calls is still open.
