# Design note: an older queued session swap must not win (follow-up 71)

Review R2 in `2026-12-12-code-quality-review.md`. Decided with the user on 2026-12-19.

## Problem

`Run` and `CompactNow` send `EventRunDone` in a deferred call that runs before the deferred `MarkIdle`. The input loop applies a queued swap later still, in `drainPendingSwap`. So:

1. While the agent is still busy, a swap to X is queued.
2. `MarkIdle` runs. A swap to Y comes in, sees the agent idle and is applied at once.
3. `DrainPending` applies X on top of Y. The user's last action is lost, and the TUI gets `EventSessionSwapped` for X after it already switched to Y.

## How the TUI reaches it today

The TUI refuses `/new` and `/resume` while a main run is active (`runActive`: `InFlight` or `mainRuns > 0`), and `mainRuns` only drops at `EventRunDone`. A swap can therefore only be queued in the gap between `EventRunDone` and `MarkIdle`. Both steps of the sequence must land in gaps of a few microseconds, so a user is unlikely to hit it. The `SessionState` API allows the sequence for any caller.

## Decision

1. **Idle before `RunDone`.** `Run` and `CompactNow` mark the agent idle before they send `EventRunDone`. A TUI swap comes only after `EventRunDone`, when the agent is idle, so it is applied at once and never queued.
2. **A newer swap replaces an older queued one.** When `Swap` applies a swap at once, it also clears any pending swap. This is the rule that already holds while the agent is busy: a second queued swap replaces the first. It fixes the R2 sequence at the `SessionState` level.

## What stays the same

- A swap made while the agent is busy is still queued and applied after the run, also after a cancel (ADR-017, ADR-024). It is only replaced by a newer swap, never dropped without one.
- `drainPendingSwap` and the `EventSessionSwapped` it sends do not change. With (1), the TUI cannot apply a swap while a queued one is being drained, so the session ID it sends matches the state.
- The cancel marker of ADR-027 is written before `MarkIdle`, so it goes to the session file of the run, not to a swapped-in one.

## Tests

- `SessionState`: `MarkBusy`, `Swap(x)` (queued), `MarkIdle`, `Swap(y)` (applied), `DrainPending`: the active session is y, `DrainPending` applies nothing, and x's file is never created.
- `Run` and `CompactNow`: a swap made when the frontend gets `EventRunDone` is applied at once.
