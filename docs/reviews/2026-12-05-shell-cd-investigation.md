# Why the model keeps running `cd` to the same folder

Update: telling the model its folder was not enough. The shell folder now
carries over between calls. See `2026-12-06-shell-folder-persistence.md`.

## Finding

The model is never told the working directory. The cwd is applied correctly at
runtime, but nothing in the prompt or tool schemas says what it is.

## How shell calls work today

- Each call starts a new process: `/bin/sh -c` (not the user's login shell),
  or `powershell.exe -Command` on Windows.
- Each process starts in gohome's process cwd, which is the launch folder.
  gohome never changes its own folder, so the start point is the same for
  every call.
- A `cd` inside one call ends with that call. The next call starts in the
  launch folder again.

So the model never needs to set a folder to work in the launch folder.

## Evidence

- `cmd/gohome/main.go:273` `defaultSystemPrompt` has no working directory, OS,
  or shell. It is used at `main.go:619` and `cmd/gohome/headless.go:173`.
- Subagents use the parent's prompt only when the model gives no
  `system_prompt` (`internal/agent/spawn.go:87-89`, `spawn.go:134-136`).
- `internal/tools/shell.go:74` describes `cwd` as "Working directory for the
  command" with no default. When `cwd` is omitted, `cmd.Dir` is left unset
  (`shell.go:177`), so the command runs in the launch folder.
- The shell tool description does not say that each call is a new process, so
  the model does not know whether `cd` carries over.
- `read`, `write`, `edit` take a bare "Path of the file" with no note on how
  relative paths resolve.
- Only the auto mode classifier gets the cwd
  (`internal/autoclass/autoclass.go:113`). The main model does not.
- Session logs (`~/.gohome/sessions`, about 4,300 files) show the model
  guessing. Most common `cd` targets:

  ```
  70  cd /Users/macminijh/projects/GoHome
  13  cd /workspace
   5  cd /testbed
   5  cd /home/user
  ```

  `/workspace`, `/testbed` and `/home/user` do not exist on this machine.

## Effect

- Extra tokens and noisier commands (`cd /x && ...`).
- `hasShellOperator` (`internal/guard/compile.go:115`) rejects any command
  with `&`, so `cd /x && go test ./...` is never whitelisted. Every defensive
  `cd` causes an approval prompt or a classifier call.

## Related issue: the `cwd` field is hidden from the user

Whitelist matching uses only `command` (`internal/guard/compile.go:80-103`).
The approval summary for shell is also only `command`
(`internal/guard/check.go:209`). The TUI never shows `cwd`. A call like
`{command: "rm -rf build", cwd: "/elsewhere"}` can match a whitelist rule or be
approved without anyone seeing the folder.

## Decisions

1. **Remove the `cwd` field (option B).** The model writes `cd X && cmd` when
   it needs another folder. The folder is then always visible in the command,
   and such commands always need approval. These should be rare once the
   model knows its folder.
   Options not chosen: keep `cwd` and show it on approval; a persistent shell
   where `cd` carries over (the guard cannot tell the folder, and timeouts,
   kill and Windows get harder); allow `cwd` only inside the project.
2. **Environment goes into the system prompt, also when the user sets a custom
   `systemPrompt`.** The tools depend on it either way.
3. **Prompt caching is not affected.** The block is fixed for the whole
   session, so the prompt prefix is identical on every turn. It must not
   contain anything that changes during a session (time, git status).
4. **Windows needs no special handling.** PowerShell also runs one process per
   call, and `cd` works there as an alias.

## Plan

1. **Environment block in the agent.** Add `Env string` to `agent.Agent`.
   In `Turn()` (`internal/agent/turn.go:40`) send `a.System + "\n\n" + a.Env`
   when `Env` is set. Build it once at startup:

   ```
   Working directory: <cwd>
   Platform: <GOOS>
   Shell: /bin/sh   (PowerShell on Windows)
   ```

   Set it in `main.go:629` and `headless.go:182`, and copy it to the child
   agent in `spawn.go:172`. This covers the default prompt, a custom
   `systemPrompt`, and subagents with a model-supplied prompt.
2. **Shell description** (`shell.go:46`): each call runs in a new shell that
   starts in the working directory; `cd` does not carry over to the next call;
   use `cd dir && ...` only for a different folder.
3. **Remove the `cwd` field**: schema (`shell.go:74`), `shellInput` (`:83`),
   checks (`:143-151`), `cmd.Dir` (`:177-178`), and the tests at
   `shell_test.go:458` and `:473`. Input is decoded with plain
   `json.Unmarshal` (`shell.go:125`), which ignores unknown fields, so a
   `cwd` sent anyway would silently run in the wrong folder. Reject it with:
   `shell: the cwd field is not supported; use cd <dir> && <command>`.
   This checks only the JSON field. Commands like `pwd` or `cd x && ls` still
   run as normal, so the model can always check where it is.
4. **File tool descriptions** (`read.go`, `write.go`, `edit.go`): "Path of the
   file. A relative path is relative to the working directory."

No change needed to the guard, the auto mode classifier (it already gets the
cwd), or the flowchart (no new decision path; the `cwd` rejection is a normal
tool error).
