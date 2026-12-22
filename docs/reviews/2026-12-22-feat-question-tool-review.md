# Review: branch `feat/question-tool`

- Date: 2026-12-22. Range: 4261c26..cef4af2, reviewed by a separate agent. Verdict: ready with fixes.

## Fixed after the review

- **Prompt pushed off a short screen (important).** The height limit of a prompt left no room for the Pending and Queued lists, so with messages waiting the key line and then the marked row were cut off. Approvals had the same problem. `render` now gives the prompt the lines that are left, and hides the lines above it when fewer than 12 are left. Test: `TestPrompt_FitsWithPendingMessages`.
- **Question with a line break.** The chat header cut it at the first line. Test: `TestQuestionEntry`.

## Deferred

Follow-up 77. Keys typed for the editor are follow-up 76.

## Kept as designed

- In a pick-any question, Enter goes on; it does not check the marked option.
- On a short screen the prompt opens at the marked row, so the start of a long question can be scrolled away. The position line shows it.
- Picking an option in a pick-one question clears a typed answer.
