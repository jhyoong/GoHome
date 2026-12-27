# Live test: fix/followup-list

- Date: 2026-12-27. Machine: macOS, own tmux server. Endpoint: LiteLLM proxy on the local network, model Studio-General.
- Binaries: the agent tests ran at 8fbc599a and again at 5b5489af. The TUI tests ran at 5b5489af and c742378c. The last commit after that changes only where the diff of an `edit` reads its file.

| Area | `local-openai` | `local-direct-anthropic` |
|---|---|---|
| Headless (tool chain, subagent, JSONL), 2 rounds | Pass | Pass |
| Compaction, 12,000 token window | Pass, 9 runs, see notes 1 and 2 | Pass, 4 runs |
| E2E suite | 12 pass, 1 skipped (no SearXNG address) | not run |

| TUI check | Result |
|---|---|
| Approval prompt, allow once | Pass |
| Ctrl+Z, park, resume | Pass |
| Message sent to a parked session, then deny and stop | Pass, see note 3 |
| Edit after a `cd`: prompt and chat show the file in the new folder | Pass |
| `Press Esc again to cancel` goes away after 2 seconds | Pass |
| Esc Esc before any tool ran: the message is back in the editor | Pass |
| `/model` and `/tokens` in a window of 9 lines | Pass |
| Model switch leaves `settings.json` as it is | Pass |
| Markdown and code colours, `/quit`, double Ctrl+C, resume | Pass |

## Notes

1. At 8fbc599a one of three runs with `local-openai` made `notes2.txt` in turn 1 without being asked, then removed it. This was follow-up 163. The session file showed the cause: the only request of the run had been summarized away, and the summary said that nothing was done yet. Now the latest message of the user stays word for word, and the summary request says that newer messages exist. The 8 runs after the fix made no extra file.
2. In one of those 8 runs the model said that it had listed the files without a call of `ls`. The summary was right and the request was still in the history, so this was a mistake of the model.
3. The bug report was: "With dev6, a message sent to a parked session you then deny and stop stays in the session instead of returning to the input box." A test for the parked case fails on dev6 and passes now. PR #115 fixed it. The TUI check used a scripted model on localhost, with auto mode, because the message must be sent while the classifier runs. The message went back to the input box, and the session file does not hold it.

## Not tested

Windows, Linux, a real terminal, sudo with a password, SearXNG. See section 13 of `docs/MANUAL_TESTING.md`.
