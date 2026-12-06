# Live test: pre-turn compaction, /compact, and follow-up 81

Branch `feat/local-llm-fixes`. Endpoint: local LiteLLM at 192.168.50.210
(`Studio-General`, OpenAI wire).

## Usage from LiteLLM

The session logs of `local-openai` and `proj-example` record usage on every
assistant message (for example `inputTokens: 1377, outputTokens: 52`). gohome
always sends `stream_options.include_usage`, and LiteLLM returns it. So the
no-usage estimate was split out as follow-up 114 and not built.

## Follow-up 81: compaction read as part of the task

Change: the summary request now sends the old messages as one quoted
transcript (`<conversation>...</conversation>`) in a single user message, with
the ask after the closing tag and "Do not mention this request in the summary".

New e2e test `TestE2ECompactKeepsTask`: the task (create `notes1.txt`) is only
in the part that gets summarized, and the last message says "now carry out
item (1)".

| Test | Runs | Result |
|---|---|---|
| `TestE2ECompactKeepsTask` | 5 | 5 pass: each summary kept the pending task; the file was created each time |
| `TestE2EAutoCompact` | 2 | 2 pass (4089 -> 167 and 4089 -> 143 tokens) |

Not run: a baseline on `main`. The old after-turn check would compact only
after the model had done the task, so the test does not take the same path
there.

## /compact in the TUI (real binary, tmux)

| Step | Result |
|---|---|
| `/compact` on an empty session | `Nothing to compact: the conversation is too short to compact.` |
| `/compact` after 3 exchanges (6 messages) | Same notice: the first 2 and last 4 messages are always kept |
| `/compact` after 4 exchanges | Spinner `Compacting...  (Esc Esc to cancel)`, then `Context compacted`; session log: 361 -> 160 tokens, summary of the linked-list exchange |

Found and fixed: the notice said `0k -> 0k tokens` for counts under 1000. It
now uses the status bar format (`361 -> 160`, `120.0k`).

## Not tested

- Pre-turn compaction triggered by a large tool result on the live endpoint
  (covered by `TestRun_PreTurnCompactsAfterLargeToolResult`).
- Esc during `/compact` on the live endpoint (covered by the agent cancel test).
- local-direct-anthropic.
