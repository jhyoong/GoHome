# Live test: the `question` tool

- Date: 2026-12-22
- Branch: `feat/question-tool`, binary built at 7e3d1d5 (before the scroll hint fix below)
- Model: `localopenai` (Studio-General, openai wire), on Linux
- Setup: a temporary home folder with a copy of the settings. The JSONL runs were driven by a script, the TUI runs by tmux.

## JSONL (`--prompt - --verbose --approve=ask`)

| Prompt | Result |
|---|---|
| "Write me a small script that backs up my stuff." | Pass. One valid call with 3 questions (what, where, how often), 3 to 4 options each, no "Other" option. The script followed the answers. |
| "Write a file hello.txt that contains the single word hello." | Pass. No question. |
| Subagent told to ask for a colour theme | Pass. The request had the child's session ID. The parent reported the answer. |

## TUI (`--yolo`)

| Step | Result |
|---|---|
| Three questions: pick one, pick any, free text | Pass. Shown in yolo mode. A typed answer, two picks and an empty answer reached the model, and the chat shows all three. |
| Resize to 44x16 while a question is open | Fail, fixed. Everything was visible, but the box said `(lines 1-8 of 8, PgUp/PgDn to scroll)`. Fixed on this branch with `TestQuestionRender_NoScrollHintWhenItFits`. |
| A subagent asks while the main view is open | Pass. The question starts with the subagent's ID. |
| Esc on the subagent's question | Pass. Only the subagent stopped, and the main agent replied. |

## Notes

- One run each, with one model. It shows that the tool works, not how often a model misuses it.
- In a subagent the key line also says `Esc: stop the run`, but only the subagent stops.
- The spinner above the prompt says `(Esc Esc to cancel)`, while one Esc dismisses the question. Approval prompts have the same hint.
- Not tested live: Windows, macOS, and an anthropic wire model.
- Binary size, windows/amd64, unstripped: 20,508 KB of the 22,528 KB limit.
