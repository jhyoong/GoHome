# Background runs

A run can go on after its terminal goes away, and you can come back to it from another terminal on the same host. tmux is not needed. There is one gohome process for the session, and it is the only one that writes the session file.

**Leaving on purpose.** While a run is active, press `Ctrl+Z` or type `/background`. A menu asks what should happen when a tool call needs your approval:

| Policy | What happens at a call that needs approval |
|---|---|
| Park | The run stops at the call and the gohome process exits. The session file records the call, and waits for you. A call that is already allowed and only needs the sudo password runs when that password is cached. With yolo mode on, Park works as "Carry on, yolo" and the run does not park: turn yolo off with `/yolo` first |
| Carry on, deny | The call is refused, and the model tries another way. Not available while yolo or auto mode is on |
| Carry on, auto | The auto mode classifier decides. Calls it rejects, and classifier failures, are refused |
| Carry on, yolo | Every call is allowed, except the two kinds named below this table. The denylist still applies |

A question from the model (see [Questions from the model](APPROVALS.md#questions-from-the-model)) also needs you. With Park, the run stops at the question, and it shows again when you open the session. With the carry-on policies nobody answers it: the model is told to use its own judgement. An answer you gave before you left still counts.

The carry-on policies decide as the headless policies do. Two kinds of calls are refused under each of them: writes to gohome config files or skill folders, and `sudo` calls that need a password gohome does not have. A sudo password you already gave and cached is used.

While the menu is open, a tool call that needs approval or asks a question waits, and a line above the chat says so. Its prompt shows when you go back to the session. If you pick a policy, the policy decides the call.

Unlike `Ctrl+Z` in a shell, this does not suspend gohome, and the shell prompt does not come back. gohome prints its pid, the policy, how to stop the run and the command to watch it, and keeps running without a screen until the run ends or parks. It is safe to close the terminal. In the old terminal, `Ctrl+C` stops the run cleanly, `Ctrl+\` kills it and `Ctrl+Z` does nothing.

**Losing the connection.** If the terminal goes away (SSH drops, the window closes) while a run is active, gohome goes to the background by itself with the policy Park. With yolo mode on it uses yolo, because you already agreed to every call. gohome never allows a call you did not approve. With no run active, gohome just exits.

**Parking.** A parked run ends, and the gohome process exits with it. Only the session file waits: nothing is running while a session is parked. The call that needs approval, and the calls after it in the same reply, have no result yet. Messages you queued before the detach are dropped when the run parks. When the run ends any other way, they are sent as one message, as in the TUI. A message to the run that the model has not read yet is sent before them, as its own message. A message to a subagent that ends without reading it is lost. When such a message waits at the detach, gohome prints it with the pid and the policy, or writes it to the log if the terminal is gone. Open the session again to carry on: gohome shows the approval prompt for that call, and the run goes on from it. This prompt takes no answer for one second, so a repeated key, or one typed for the viewer, cannot approve the call. Nothing is sent to the model again. This also works for a call inside a subagent. A parked session cannot be used with `--prompt`: headless mode refuses it with exit code 1.

To decide later, press `Ctrl+C` at that prompt: the call stays parked and gohome quits. `Esc` and the deny options refuse the call. At any other prompt `Ctrl+C` denies, as usual.

When you allow the parked call, gohome saves your approval to disk before the call runs. If that fails, for example because the disk is full, the call does not run and still waits, and the error names the cause. Until you open the session again, gohome does not send a message or run `/compact` in it: your text goes back to the editor. Fix the cause, then quit and open the session again, or use `/new` and then `/resume`. An "allow always" rule may already be saved at that point, and then the call runs without a prompt when you open the session again.

If gohome dies after you allowed the call and before its result is saved, the call is not offered again, because it may have run. The model is told so.

**Watching.** `gohome --resume` or `gohome --session <id>` on a session that runs in the background opens a read-only viewer. It shows the conversation as it grows, and a panel in place of the editor with the state: running, stopping, parked, finished or lost (the process died without a clean end). Subagent views open as usual. Keys:

| Key | Action |
|---|---|
| `s` | Stop the run (asks first). Works only while the state is `running`. gohome sends SIGINT to the background process, which cancels the run and exits, as after `Esc Esc`. It cannot stop a run on another host or in another container; the error names the command to use there |
| `q` or `Ctrl+C` | Quit the viewer (asks first). The run goes on, and gohome prints the command to watch it again |

When the run parks or ends, the viewer becomes a normal session in the same terminal: a parked call shows its approval prompt, and a finished run shows the editor. Settings and the model come from the current settings files, and `edit` needs a new `read` of a file first. A session that is open in the foreground of another terminal is refused, and `/resume` marks every session that another gohome holds `(open)` and does not open or delete it. For one that runs in the background, the message says how to watch it. Headless mode refuses a session that another gohome holds.

`.lock` files next to the session files are harmless and stay on disk.

**Linux logout.** With logind `KillUserProcesses=yes`, logging out ends gohome even in the background. gohome shows a notice at startup when this applies. To keep a run going after logout, run `loginctl enable-linger` once, and start gohome with `systemd-run --user --scope gohome`.

**Control mode.** A `--control` run whose caller goes away also goes on in the background and parks at the first call that needs approval, also with yolo mode on, where only writes to config or skill folders, `sudo` without a password and questions need the user. You can watch it and stop it as above. See [CONTROL.md](CONTROL.md).

**Windows.** Background runs are not supported yet. With no run active, `Ctrl+Z` and `/background` show `Nothing is running`. During a run the menu opens, and after you pick a policy gohome shows `/background: background runs are not supported on Windows yet` and the session stays in the TUI. See ADR-031 in [ADR.md](ADR.md) and "Ideas" in [FOLLOWUP_TASKS.md](FOLLOWUP_TASKS.md).
