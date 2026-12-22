# The `question` tool

Date: 2026-12-22. Size: project (full design). Status: approved.

Items marked *(call)* were decided while writing, not by the user.

## Intent

The model can ask the user questions in the middle of a run, with choices, free text or both, and continue with the answers. This is item 2 of `docs/TODO` ("Question tool ... a proper TUI flow will be needed").

Why (our reading, not corrected by the user): settle ambiguity before a slow local model spends a long run on a wrong guess (GOAL.md item 4). So one call can carry several questions: one round trip instead of several.

## Goals

- One call asks 1 to 4 questions. Each is pick one, pick any, or text only. A question with choices always also offers "Type your own answer".
- A single question is answered with one key press: no tabs, no review.
- Several questions are stepped through with tabs, then reviewed and sent together.
- Subagents can ask too.
- A JSONL caller with `--approve=ask` can answer questions.

## Non-goals

- Answering after quitting and `/resume`.
- Image answers, multi-line text answers, default or recommended answers, a time limit on answering.
- A setting to turn the tool off.
- Keeping a draft of the answers after Esc.

## Anti-goals

- An approval prompt before the question is shown.
- A headless run that waits for an answer nobody can give.
- Question fields inside the approval types (`guard.ApprovalRequest`, `guard.ApprovalDecision`).

## Approaches

1. **A separate question path beside approvals (picked by the user).** The tool calls a frontend method that blocks until the answer, as `RequestApproval` does. The guard stays about safety. Cost: a second kind of blocking prompt, which must share the queue with approvals.
2. Reuse the approval prompt. Less wiring, but it puts unrelated fields in safety code, and the answer would have to be returned as a denied call.
3. End the run and send the answers as the next user message. Nothing blocks, but a subagent would have to stop and be resumed just to ask, and other calls in the same message need special handling.

The user also picked several questions per call over one per call.

## The tool

Name: `question`. Input:

| Field | Type | Rule |
|---|---|---|
| `questions` | array | 1 to 4 |
| `questions[].label` | string, required | Short name for the tab, the review and the result. Unique in the call |
| `questions[].question` | string, required | The full question |
| `questions[].options` | array, optional | Up to 6. Left out or empty: a text-only question |
| `questions[].options[].label` | string, required | Unique in the question |
| `questions[].options[].description` | string, optional | One short line |
| `questions[].multiple` | bool, optional | Pick any. Default false. Ignored without options |

The limits are *(call)*: six options plus the own-answer row fit the number keys.

Input that breaks a rule gives an error result that names the field and the rule, and no prompt is shown.

The description tells the model to: ask only when the answer changes what it does next and it cannot find it out itself; put all its questions in one call; make each question understandable on its own, because the user may not have seen what led to it (a subagent's question shows in the main view); not add an "Other" option; not ask for passwords or other secrets, because answers go into the history and the session file *(call)*.

### Result

One line per question, in order. The model and the chat see the same text *(call)*:

```
Database: SQLite
Auth: Password, OAuth, a passkey
Table name: (no answer: use your own judgement)
```

Chosen options come first, in the order listed, then the typed answer.

### Where it is available

| Mode | Available |
|---|---|
| TUI (normal, auto, yolo), main agent and subagents | yes |
| `--prompt -` with `--approve=ask` | yes |
| Any other headless run | no: the tool is not registered, so the model never sees it |

The built-in system prompt text does not mention the tool, because it is not always there.

## Guard

`question` is allowed in every mode without a prompt or a classifier call, next to the existing `skill` rule in `Guard.check`, with reason `question`. Yolo does not answer questions: it skips approvals only, so the prompt still shows.

## Stopping and cancelling

- **Esc or one Ctrl+C on the prompt** stops the run, exactly as "Deny and stop" does (ADR-009): later calls of the same message are skipped, and the run ends with a `DeniedError`. The tool result is `The user dismissed the questions and stopped the run.` Answers given so far are lost.
- In a subagent this ends only the child. The parent gets the usual "stopped" result.
- The existing texts for a denied call are kept *(call)*. The call's summary is the question for one question, and the labels for several, so the parent agent is told what was dismissed.
- The tool signals this with an error value that `dispatchTool` turns into a `DeniedError`. No other tool uses it.
- **When the run's context is cancelled** (quit, session shutdown), the wait ends. Everything that denies all open approvals also dismisses open questions.
- `question` counts as a tool that ran (`mark.blocked`), so ADR-029 does not cut a run after a question. No special case.

## TUI

The prompt takes the place of the editor, in the approval box style. Text in the editor is kept. The chat stays visible.

### Screens

Single question:

```
╭────────────────────────────────────────────────────────────────────────╮
│ Which database should the cache use?                                   │
│                                                                        │
│ > [1] SQLite        Single file, no server to run                      │
│   [2] Postgres      Needs a running server, handles many writers       │
│   [3] Type your own answer                                             │
│                                                                        │
│ Enter: answer | Esc: stop the run                                      │
╰────────────────────────────────────────────────────────────────────────╯
```

On the own-answer row, the row is a text field:

```
│   [2] Postgres      Needs a running server, handles many writers       │
│ > [3] DuckDB, we already ship it█                                      │
│                                                                        │
│ Enter: answer | Up/Down: back to the choices | Esc: stop the run       │
```

Several questions, pick any:

```
╭────────────────────────────────────────────────────────────────────────╮
│ Database ✓ │ [Auth] │ Table name │ Send                                │
│                                                                        │
│ Which login methods should it support? (pick any)                      │
│                                                                        │
│   [x] 1 Password    Stored as a bcrypt hash                            │
│ > [x] 2 OAuth       GitHub and Google                                  │
│   [ ] 3 Magic link  Needs an email service                             │
│   [ ] 4 Type your own answer                                           │
│                                                                        │
│ Space: toggle | Enter: next | Tab/Shift+Tab: move | Esc: stop the run  │
╰────────────────────────────────────────────────────────────────────────╯
```

Text only:

```
│ Database ✓ │ Auth ✓ │ [Table name] │ Send                              │
│                                                                        │
│ What should the sessions table be called?                              │
│                                                                        │
│ > user_sessions█                                                       │
│                                                                        │
│ Enter: next | Tab/Shift+Tab: move | Esc: stop the run                  │
```

Review:

```
│ Database ✓ │ Auth ✓ │ Table name │ [Send]                              │
│                                                                        │
│   Database      SQLite                                                 │
│   Auth          Password, OAuth                                        │
│   Table name    (no answer: the model decides)                         │
│                                                                        │
│ Enter: send answers | Tab/Shift+Tab: change | Esc: stop the run        │
```

### Keys

| Key | Pick one | Pick any | Text field (own answer or text only) | Send tab |
|---|---|---|---|---|
| Up/Down | move | move | move, if there are options | - |
| 1 to 7 | pick that row and go on | toggle that row | typed | - |
| Space | - | toggle | typed | - |
| Enter | pick and go on | go on | go on with the text | send |
| Tab / Shift+Tab | next / previous tab | same | same | same |
| Esc | stop the run | same | same | same |
| PgUp/PgDn | scroll | same | same | same |

- "Go on" means the next tab, or send when there is only one question.
- The number of the own-answer row moves to that row and opens the field; it does not pick or go on.
- Tab and Shift+Tab stop at the ends and do nothing for a single question.
- Answers are live: what a tab holds is its answer, with no separate draft *(call)*. Typed text counts at once, also when the user leaves with Tab.
- Pick one holds an option or a typed text, never both *(call)*. Picking an option clears the text. Typing text that is not blank clears the option. Enter on the empty own-answer row clears the option, so the question has no answer.
- Moving the marker alone changes nothing. In pick one, the chosen option shows `✓` after its label, so it stays visible when the marker is elsewhere *(call)*.
- Pick any: the own-answer row is checked when its text is not blank. Space and the numbers do not uncheck it; clearing the text does.
- Coming back to a tab shows its earlier answer, and the marker is on the chosen row.
- `✓` marks an answered question. Blank text is no answer.
- A question may be left without an answer, by going on with nothing chosen, or with Tab. This also holds for a single question: Enter on an empty text field, or with nothing checked, sends "no answer" *(call)*.
- A paste goes into the open text field, and is dropped otherwise, as in the approval prompt. The field is one line.
- Keys count as soon as the prompt shows, as in the approval prompt *(call)*. A user who is typing in the editor at that moment can answer by accident.

### Layout

- Question text and option descriptions wrap; wrapped description lines stay in the description column.
- When the box is too tall, the question and options scroll as one block that follows the marker, and PgUp/PgDn move it. The tab row and the key line always show. When everything fits, PgUp/PgDn scroll the chat.
- When the tab row does not fit the width, it becomes `2 of 3: Auth`.
- A question from a session that is not in view starts with `[<session id>] `, as approvals do.
- All text from the model goes through the same control character cleaning as the approval prompt.

### Queue and status

- Questions and approvals share one first-in, first-out queue, and one prompt shows at a time. The queue notice says `! N more prompt(s) queued`.
- While a question waits, the activity text is `Waiting for your answer`. After the answers are sent it goes back to `Processing`, as after an approval.

### Chat entry

The entry is a tool entry with the result text below it. Unlike other tools, it always shows every result line, wrapped, because the usual preview keeps only the last three lines *(call)*. Its header shows the question itself for one question, and the count for several:

```
question: 3 questions
  Database: SQLite
  Auth: Password, OAuth
  Table name: (no answer: use your own judgement)
```

It looks the same after `/resume`, because it is built from the saved call and result.

## JSONL (`--prompt - --approve=ask`)

gohome writes, and then waits:

```json
{"type":"question_request","id":"<tool use id>","session_id":"...","questions":[{"label":"Database","question":"...","options":[{"label":"SQLite","description":"..."}],"multiple":false}]}
```

The caller answers with one entry per question, in order:

```json
{"type":"question_response","id":"<tool use id>","answers":[{"selected":["SQLite"],"text":""}]}
```

or stops the run with `{"type":"question_response","id":"...","decision":"deny_stop"}`.

- An entry with no `selected` and blank `text` is no answer.
- A wrong id, a wrong number of answers, an unknown option label, or more than one answer to a pick-one question (counting `text`) gives a `warning` line, and gohome keeps waiting.
- `user_message` lines that arrive meanwhile are queued, and `exit` cancels the run, both as for approvals.
- A dismissed question is not a refused call, so it does not change the exit code.

## Constraints

- `agent` must not import `tui`. The `tools` package defines the question and answer types and a small interface with `AskUser`; both frontends implement it, and the tool is registered only where there is someone to ask. `agent.Frontend` does not change.
- The tool needs the ID of the session that asks. The context already carries the tool use ID, and the session ID can be added the same way.
- No new dependency.

## Tests and docs

- Unit tests: input rules, result text, guard rule in every mode, stop in the main agent and in a subagent, availability per headless mode, JSONL round trip and each warning, and the TUI keys.
- Snapshots for the five screens, a narrow window, a short window, a subagent's question and the chat entry.
- The flowchart nodes and the gallery, regenerated.
- ADR-030 (this decision; it extends ADR-008 and ADR-009), README (tool, JSONL lines), AGENTS.md tool list, `docs/MANUAL_TESTING.md`, CHANGELOG, and item 2 removed from `docs/TODO`.
- A live test with a local model: does it call the tool with valid input, and only when useful?

## Left to the builder

File layout, type names, how the shared queue is built, exact error texts, and colours within the approval box style.
