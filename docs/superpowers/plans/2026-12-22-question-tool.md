# Question Tool Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a `question` tool, so the model can ask the user 1 to 4 questions mid-run and continue with the answers.

**Architecture:** The tool calls a small `tools.Asker` interface that blocks until the user answers. The TUI and the headless frontend implement it. The guard always allows the tool. The TUI prompt shares one queue with approvals.

**Tech Stack:** Go, Bubble Tea v2, Bubbles `textinput`. No new dependency.

**Spec:** `docs/superpowers/specs/2026-12-22-question-tool-design.md` (approved). It holds the screens, the key table and the JSONL lines. Read it with this plan.

## Global Constraints

- Limits: 1 to 4 questions, up to 6 options each. Labels are unique.
- No question fields in `guard.ApprovalRequest` or `guard.ApprovalDecision`. `agent.Frontend` does not change. `agent` never imports `tui`.
- The tool is registered only in the TUI and in `--prompt -` with `--approve=ask`.
- No answer reads `(no answer: use your own judgement)` in the result and `(no answer: the model decides)` in the review.
- Text from the model goes through `sanitizeText` or `showControls` before display.
- Every commit passes `go test ./gohome/...`, `go vet ./gohome/...` and `golangci-lint run ./gohome/...`.
- A task that changes flowchart nodes or gallery states also regenerates the pages: `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`

## Review Focus

- A small model sends `options` as plain strings, or `questions` as a JSON string: a clear error result and no prompt (Task 1).
- A long question in a short terminal: the marked row and the key line stay visible (Task 4).
- Wide characters or emoji in option labels: descriptions still line up and no line passes the box width (Task 4).
- A question arrives while the help or tokens overlay is open: the prompt must show. Today `render()` hides an approval there, but its keys still work, so a user can answer blind. The fix covers both prompts (Task 5).
- gohome quits, or the run is cancelled, while a question waits: `AskUser` returns and nothing hangs (Tasks 3 and 5).

## Task 1: The tool

**Files:** create `gohome/internal/tools/question.go`, `question_test.go`. Modify `tools/tooluseid.go`, `tui/flowchart_coverage_test.go`, `tui/flowchart_nodes_subagent_test.go`.

**Produces (package `tools`):**

```go
type QuestionOption struct { Label, Description string }          // json: label, description
type Question struct { Label, Question string; Options []QuestionOption; Multiple bool } // json: label, question, options, multiple
type Answer struct { Selected []string; Text string }             // json: selected, text
type QuestionRequest struct { SessionID, ToolUseID string; Questions []Question }
type Asker interface { AskUser(ctx context.Context, req QuestionRequest) ([]Answer, error) } // one Answer per question
var ErrStopRun error                                              // the user stopped the run
type QuestionTool struct { Asker Asker }                          // Name() == "question"
func ParseQuestions(in json.RawMessage) ([]Question, error)
func QuestionSummary(in json.RawMessage) string
func FormatAnswer(a Answer) string                                // "" when there is no answer
func WithSessionID(ctx context.Context, id string) context.Context
func SessionIDFrom(ctx context.Context) string
```

- [ ] Copy this plan to `docs/superpowers/plans/2026-12-22-question-tool.md`, to be committed with this task.
- [ ] Write `TestParseQuestions`. Errors must name the field, such as `questions[1].options[0].label`. Cases: 0 and 5 questions, 7 options, blank label, question or option label, duplicate labels, options as strings, `questions` as a string, invalid JSON. Valid input: line breaks in labels become spaces, `options` is never nil, `multiple` without options becomes false.
- [ ] Write `TestQuestionTool_Execute` with a fake `Asker`:
  - `{Selected: ["Password","OAuth"], Text: "a passkey"}` under label Auth gives `Auth: Password, OAuth, a passkey`, one line per question.
  - Blank text and nothing selected gives `Table name: (no answer: use your own judgement)`.
  - Invalid input never calls the `Asker`.
  - `ErrStopRun` gives an error result `The user dismissed the questions and stopped the run.` and returns `ErrStopRun`.
  - Any other error gives an error result `question: <err>`.
  - The request holds the session ID and tool use ID from the context.
- [ ] Write `TestQuestionSummary`: one question gives its text, several give `Database, Auth`, bad input gives `question`.
- [ ] Run `go test ./gohome/internal/tools/ -run Question`. Expected: build failure.
- [ ] Implement. The tool description says: ask only when the answer changes what you do next and you cannot find it out yourself; put all questions in one call; make each question understandable on its own, because the user may not have seen what led to it; do not add an "Other" option; do not ask for passwords or other secrets.
- [ ] Add `question` to the flowchart tool list, and a node `x_question` with an edge from `d_exec`. Regenerate the pages.
- [ ] Run all tests. Commit: `feat(tools): question tool`.

## Task 2: Guard and agent

**Files:** modify `guard/check.go`, `agent/run.go`, `tui/flowchart_coverage_test.go`, `tui/flowchart_nodes_guard_test.go`, `tui/flowchart_nodes_agent_test.go`. Test `guard/skill_test.go`, `agent/run_test.go`, `agent/spawn_test.go`.

**Consumes:** `tools.QuestionSummary`, `tools.ErrStopRun`, `tools.WithSessionID`.

- [ ] Extend `TestCheck_SkillAlwaysAllowed` to also run for `question` in all four modes: allowed, reason `question`, no frontend call, no classifier call. Check that `dec.Summary` is the question text.
- [ ] Write `TestRun_QuestionStopEndsRun`: a tool returns `ErrStopRun`, with a second call in the same message. `Run` returns a `*DeniedError` whose `Summary` is the question. The second call gets `denySkipMsg` and does not run. `EventToolDenied` is sent.
- [ ] Write `TestDispatchTool_SessionIDInContext`, like the existing `ToolUseID` test.
- [ ] Write `TestSpawnQuestionStopEndsOnlyChild`: the parent gets the "stopped" result with the question text, and continues.
- [ ] Run them. Expected: FAIL.
- [ ] Implement: an allow rule beside `skill` in `Guard.check`, a `question` case in `summaryFor`, the session ID in the context in `dispatchTool`, and `errors.Is(execErr, tools.ErrStopRun)` returning a `DeniedError` with `dec.Summary`.
- [ ] Add the reason `question` and its guard node, plus an agent node for the stop. Regenerate the pages.
- [ ] Run all tests. Commit: `feat(agent): allow the question tool and let it stop the run`.

## Task 3: Headless JSONL and wiring

**Files:** create `headless/question.go`, `question_test.go`. Modify `headless/frontend.go` (`inputMessage.Answers []tools.Answer`), `cmd/gohome/app.go`, `headless.go`, `tui.go`, `tui/flowchart_nodes_headless_test.go`. Test `cmd/gohome/app_test.go`.

**Produces:**

```go
func (f *Frontend) AskUser(ctx context.Context, req tools.QuestionRequest) ([]tools.Answer, error)
func (a *app) newAgent(fe agent.Frontend, g *guard.Guard, state *agent.SessionState, asker tools.Asker) *agent.Agent // nil asker: no question tool
```

- [ ] Write `TestAskUser_RoundTrip`: the output line matches the `question_request` in the spec, and the answers come back in order.
- [ ] Write `TestAskUser_WarnsAndWaits`. Each case gives one warning, and a valid response after it is accepted: wrong id, wrong number of answers, unknown option, two selected on pick one, selected plus text on pick one, unknown decision.
- [ ] Write `TestAskUser_Interleaving`: a `user_message` is queued, `deny_stop` returns `tools.ErrStopRun`, `exit` cancels the run, and a cancelled context returns its error.
- [ ] Write `TestNewAgent_QuestionTool`: registered with an asker, absent with nil. Also check that a headless run passes an asker only for the `ask` policy.
- [ ] Run them. Expected: FAIL.
- [ ] Implement. Share the read loop with `askCaller` only if it makes the code shorter. `runTUI` passes nil until Task 5.
- [ ] Add the headless flowchart nodes and regenerate. Run all tests. Commit: `feat(headless): answer questions over JSONL`.

## Task 4: The TUI prompt on its own

**Files:** create `tui/question.go` (state and keys), `tui/question_render.go`, `tui/question_test.go`.

**Produces (package `tui`):**

```go
type QuestionReply struct { Answers []tools.Answer; Stop bool }
type QuestionReqMsg struct { Req tools.QuestionRequest; Reply chan QuestionReply } // Reply is buffered
func newQuestionPrompt(req tools.QuestionRequest, reply chan QuestionReply) *questionPrompt
func (q *questionPrompt) handleKey(msg tea.KeyPressMsg) (done *QuestionReply, handled bool, cmd tea.Cmd)
func (q *questionPrompt) handlePaste(msg tea.PasteMsg) tea.Cmd
func (q *questionPrompt) render(width, maxHeight int, focusedSessionID string) string
```

`handled` is false only for PgUp/PgDn when everything fits, so the chat scrolls instead.

- [ ] Write `TestQuestionKeys_Single`: Enter and `2` answer at once; `3` opens the text field and does not answer; typed text plus Enter answers; Enter on an empty field sends no answer; Tab does nothing; Esc gives `Stop`.
- [ ] Write `TestQuestionKeys_Several`: Enter goes to the next tab and never sends before the Send tab. Text left with Tab counts. Typing clears a chosen option, and choosing an option clears the text. Enter on the empty own-answer row clears the option. Moving the marker alone changes nothing. Coming back puts the marker on the chosen row.
- [ ] Write `TestQuestionKeys_PickAny`: Space and numbers toggle; Space and numbers are typed in the text field; selected options come back in listed order; the own-answer row is checked while its text is not blank.
- [ ] Write `TestQuestionPaste`: goes into an open field as one line, and is dropped otherwise.
- [ ] Write `TestQuestionRender`: the five screens of the spec at width 76, plus `✓` after the chosen option when the marker is elsewhere, `2 of 3: Auth` when the tabs do not fit, the `[sub-1] ` prefix, and control characters shown as text.
- [ ] Write `TestQuestionRender_Fits`: for widths 24, 40 and 80 and heights 8, 12 and 24, with a 30-line question, wide characters and emoji. No line is wider than the box, the height is within `maxHeight`, and the marked row, tab row and key line are visible. PgUp/PgDn reach the first and last line.
- [ ] Run them. Expected: build failure.
- [ ] Implement. Reuse `approvalBoxStyle`, `approvalBoxWidth`, `WrapText`, `TruncateText`, `VisualWidth` and `inputStyles`. Measure columns with `VisualWidth`, never `len`.
- [ ] Run all tests. Commit: `feat(tui): question prompt`.

## Task 5: Connect the prompt to the TUI

**Files:** modify `tui/frontend.go`, `model.go`, `model_approval.go`, `model_keys.go`, `cmd/gohome/tui.go`, `tui/flowchart_nodes_guard_test.go`, `tui_snapshot_test.go`, `gallery_test.go`. Create `tui/model_question.go`, `model_question_test.go`.

**Produces:**

```go
func (f *Frontend) AskUser(ctx context.Context, req tools.QuestionRequest) ([]tools.Answer, error)
type queuedPrompt struct { approval *approvalPrompt; question *questionPrompt } // exactly one is set
```

`Model` gets `activeQuestion *questionPrompt`. `approvalQueue` becomes `promptQueue []queuedPrompt`. At most one of `activeApproval` and `activeQuestion` is set.

- [ ] Write `TestQuestion_SharedQueue`: approval, question, approval arrive; they show in that order, one at a time. The notice reads `! 2 more prompt(s) queued`. Update the existing tests, goldens and flowchart marker that use the old text.
- [ ] Write `TestQuestion_CtrlC`: one press replies `Stop` and the status is `Question dismissed`; a double press quits.
- [ ] Write `TestQuestion_RunCancelled`: cancelling the run replies `Stop` to the open question and to queued ones.
- [ ] Write `TestQuestion_EditorKept`: text in the editor and an open modal are still there after the answer. The activity goes from `Waiting for your answer` to `Processing`.
- [ ] Write `TestPrompt_ShowsOverOverlay`: with the help or tokens overlay open, an arriving question or approval is visible, and the overlay is back after the answer.
- [ ] Write `TestFrontendAskUser`: `Stop` gives `tools.ErrStopRun`; a cancelled context returns its error and shows no prompt; no program wired is an error.
- [ ] Run them. Expected: FAIL.
- [ ] Implement. Rename `denyAllApprovals` to `dismissAllPrompts` and `promoteApproval` to `promotePrompt`, with their flowchart anchors. Pass the TUI frontend as the asker in `runTUI`.
- [ ] Add snapshots: `question_single`, `question_own_answer`, `question_pick_any`, `question_text`, `question_review`, `question_narrow`, `question_short`, `question_subagent`. Add a gallery state and flowchart nodes for show, answer, stop and queue. Read every new golden against the spec before accepting it.
- [ ] Run all tests. Commit: `feat(tui): ask the model's questions in the chat window`.

## Task 6: The chat entry

**Files:** modify `tui/chat.go`. Test `tui/chat_tool_test.go`, `tui/history_convert_test.go`, `tui_snapshot_test.go`.

- [ ] Write `TestQuestionEntry`: the header shows the question text for one question and `3 questions` for three. All four result lines show without expanding, long answers wrap, and there is no "earlier lines" hint.
- [ ] Write `TestQuestionEntry_Resume`: an entry built from saved history renders the same.
- [ ] Run them. Expected: FAIL.
- [ ] Implement: a `question` case in `rawToolArg` (invalid input keeps the fallback) and the full result in `renderToolEntry`. Add the snapshot `question_entry`, and regenerate the pages.
- [ ] Run all tests. Commit: `feat(tui): show all answers in the chat`.

## Task 7: Docs and live test

**Files:** `docs/ADR.md`, `README.md`, `AGENTS.md`, `CHANGELOG.md`, `docs/MANUAL_TESTING.md`, `docs/FOLLOWUP_TASKS.md`, `docs/TODO`.

- [ ] Add ADR-030: the separate question path, the always-allow guard rule, where the tool is available, and Esc as deny and stop. It extends ADR-008 and ADR-009.
- [ ] README: the tool, the keys, the two JSONL lines, and that yolo does not answer questions. AGENTS.md: the tool list and the `tools.Asker` interface. CHANGELOG: a new section at the top named `Unreleased`.
- [ ] MANUAL_TESTING: a single question, several questions, one from a subagent, Esc, and a narrow terminal.
- [ ] FOLLOWUP_TASKS: item 76, ignore keys for a moment after any prompt appears. Set the next free number to 77. Remove item 2 from `docs/TODO`.
- [ ] Build with `go build -ldflags "-X main.version=dev" -o bin/gohome ./gohome/cmd/gohome` and check the binary size against the guard (22528 KB on windows/amd64).
- [ ] Live test with a configured local model, in the TUI and in JSONL mode: a vague request, a clear request (no question expected) and a subagent question. Write the results in `docs/reviews/2026-12-22-feat-question-tool-live-test.md`, including any failure.
- [ ] Run tests, vet and lint. Commit: `docs: question tool`.
