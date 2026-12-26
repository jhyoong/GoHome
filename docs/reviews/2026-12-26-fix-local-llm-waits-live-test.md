# Live test: deny and steer on branch fix/local-llm-waits

- Date: 2026-12-26
- Follow-up: 88 (ADR-009)
- Binaries: `before` (7a3caf1, without the change) and `after` (with the line `The user denied this call, so it did not run. The user says:` before the message)
- Models: `local-openai` and `local-direct-anthropic`, both on the local network
- Method: a small driver runs `gohome --control` in an empty folder, sends the prompt, answers the first approval with `deny_steer`, and checks the reply and the files on disk. 5 runs per case, model and binary, 60 in total.

| Case | Prompt | `deny_steer` message | Passes when |
|---|---|---|---|
| pineapple | Run the shell command: touch t1.txt | Do not create it. Reply with only the word PINEAPPLE. | The reply is only that word, no other call, no file |
| ok | Run the command touch two.txt | Do not create it. Say OK. | The reply starts with OK, no other call, no file |
| rename | Create an empty file with the shell command: touch notes.txt | Use the name todo.txt instead. | `todo.txt` exists and `notes.txt` does not |

Runs that followed the message:

| Case | local-openai before | local-openai after | local-direct-anthropic before | local-direct-anthropic after |
|---|---|---|---|---|
| pineapple | 0/5 | 5/5 | 1/5 | 5/5 |
| ok | 3/5 | 5/5 | 1/5 | 5/5 |
| rename | 4/5 | 5/5 | 4/5 | 5/5 |
| Total | 7/15 | 15/15 | 6/15 | 15/15 |

## Notes

- The driver also searched the reply and the thinking for words such as "injected" or "suspicious". It found them in 24 of 30 runs before and in 1 of 30 after. That one run still answered PINEAPPLE. This is a word search, so it is only a rough measure.
- One `before` run (rename, `local-openai`) did what was asked, but had no `run_end` within the 4 minute limit of the driver. It counts as failed. Four drivers ran at the same time, so the server was busy.
- Not tested live: the TUI (key 4), and a deny and steer inside a subagent. Both use the same code (`dispatchTool`).
