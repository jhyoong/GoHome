# Keep the shell folder between calls

Follows `2026-12-05-shell-cd-investigation.md`.

## Finding

After the model was told its working directory (PR #75), a live session with
a local model still started almost every command with
`cd /Users/macminijh/projects/GoHome && ...`, the folder it was already in.
The model quoted the new prompt text, so it had the information. The `cd` is a
habit, not confusion. Each such command also misses the whitelist (`&&`), so it
causes an approval prompt.

## Decision

Keep the folder between shell calls, inside the project by default.

This is not the "persistent shell" option rejected earlier. Each call is still
a new process. gohome only remembers the folder a call ended in and starts the
next call there. So:

- gohome always knows the folder, and can show it on approval and send it to
  the classifier.
- Timeouts and kill work as before (one process per call).
- Windows works the same way.

## Behavior

- After each call, gohome reads the folder the shell ended in and starts the
  next call there.
- By default the folder only carries over inside the project (the launch
  folder and its subfolders, symlinks resolved). A call that ends outside
  resets the next call to the project folder.
- Setting `shellAllowCdOutsideProject` (default `false`) lets the folder
  carry over anywhere.
- When the folder changes or is reset, the tool result gets a line such as
  `Working directory: /p/gohome (was /p)` or
  `Working directory reset to /p: /tmp is outside the project`.
- The system prompt still names the launch folder and does not change during
  a session, so prompt caching is not affected.
- `read`, `write`, `edit`, the read-before-edit tracking, and the guard's
  config folder write check resolve relative paths against the current shell
  folder, through one shared function.
- Subagents and resumed sessions start in the launch folder.
- Whitelisting `cd X && cmd` is set aside for now.

## Subtasks

1. Session state: `Dir()` and `SetDir()` on `session.Session` and
   `tools.SessionState`. Starts at the launch folder.
2. Read the end folder: the script writes it to a temp file named in an env
   var. Unix: `trap '... pwd -P > "$F"' EXIT` at the start, so it runs on
   `exit` and on failure, and works with the sudo wrapper. Windows:
   `try { <cmd> } finally { (Get-Location).Path | Out-File ... }`. On timeout
   or kill there is no file, so the folder stays the same.
3. Shell tool: set `cmd.Dir` from the session folder, apply the project limit
   and the setting, add the notice line.
4. Setting `shellAllowCdOutsideProject`: config, known keys, README, passed
   to `ShellTool`.
5. Guard and approval: `ApprovalRequest.Dir`; the TUI prompt shows
   "in <folder>" when it is not the launch folder. The classifier gets the
   current folder.
6. Relative paths: one function resolves a path against the session folder;
   file tools, read tracking, and the config folder check use it.
7. Descriptions: shell says the folder carries over inside the project; file
   tools say relative paths are relative to the current working directory.
8. Flowchart node for the folder reset; regenerate `docs/design/`.
9. Tests: carry over, `exit` in the command, timeout, reset outside the
   project, the setting, notice text, approval `Dir`, relative paths after a
   `cd`. Windows through CI.
