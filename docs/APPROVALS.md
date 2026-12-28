# Approvals

- [The approval prompt](#the-approval-prompt)
- [Yolo and auto mode](#yolo-and-auto-mode)
- [Questions from the model](#questions-from-the-model)
- [Whitelist file format](#whitelist-file-format)
- [Denylist](#denylist)
- [Sudo commands](#sudo-commands)

## The approval prompt

Before every tool call, `gohome` checks the whitelist. If no rule covers the call, it pauses and shows an approval prompt. The title says what is asked, which subagent asks, and how many more prompts wait.

What the prompt shows:

- **The change.** An `edit` shows the diff and a `write` the new content, 8 lines at first; `v` shows all of it. `edit` works only on regular files up to 10 MB; for any other file the prompt says `cannot read the file`, and the edit fails.
- **All arguments.** Below the command, path or task, the prompt lists every other key of the call with its value, for example `system_prompt` and `resume_id` of a `subagent` call, or `timeout_ms` of a `shell` call. A long value is cut with `…`, and more than 4 keys are counted; `v` shows all of it. In a low window only a count such as `+2 args` is left.
- **Lines of a command.** A shell command starts with `$ `, and each further line of it with `> `. A row with neither is the wrapped rest of the line above, not a line of its own.
- **Indentation.** The indentation of each line is shown, with a tab as up to four spaces. When the indentation of a line takes more than half of the width, a mark such as `[204 spaces]` (`[204]` in a narrow window) shows how deep it is.
- **Hidden characters.** Control characters and characters that cannot be seen, such as a zero-width space, show as codes such as `\x1b` or `\u200b`, with a warning. So do spaces that are not the normal one, such as a no-break space (`\u00a0`), because a shell does not treat them as a space. Joiners in emoji and between letters that need them stay as they are, and so does a wide space between Chinese or Japanese characters.
- **A low window.** In a window that is too low for the command and the options, the prompt says so and takes no answer but `Esc` and `Ctrl+C`.

There are five options:

- **1 Allow once** — permit this call only.
- **2 Allow always** — write an auto-approve rule to `./.gohome/whitelist.json`. The prompt always shows the whole rule. If the rule cannot be saved (for example because the file is not valid JSON or is read-only), the call runs once and a notice names the file and the cause. For a call of a subagent, the notice shows in the main view and in the view of the subagent.
- **3 Deny and stop the run** — block the call and end the run. Later calls of the same message are skipped without a prompt. The model sees the denial with your next message. A message you sent during the run that the model has not read goes back into the editor. `Esc` does the same.
- **4 Deny and tell it what to do instead** — block the call and send the model a message you type.
- **5 Deny and let it try another way** — block the call and tell the model this was a user decision, so it should try a different approach. The run continues.

If you typed or pasted something less than one second before a prompt opens, the prompt ignores keys (except `Ctrl+C`) for its first second, so that text meant for the editor cannot answer it. The status line says when a key was ignored.

Inside a subagent, option 3 is **Deny and stop the subagent** and ends only that subagent. The parent gets the subagent's last reply and carries on.

The suggested pattern for **Allow always** is the exact full command (ending in `$`) for `sudo` commands, commands in parentheses, interpreters, wrappers, destructive commands, `python` without `-m`, and one-word commands. Otherwise it is the first two words, for example `^git status`. Leading `NAME=value` words are kept in front, for example `^GOFLAGS=-x go test`. For `npm`, `pnpm` and `yarn run <script>`, and for `python -m <module>`, it is three words. For `git`, `go` and `make`, the flags before the subcommand or target and their values are kept, for example `^git -C sub status`. No pattern is suggested when the command has a control character, when no rule can ever allow it (see [Whitelist file format](#whitelist-file-format)), or when the suggested rule would be refused. If the rule lets a program run code from its arguments, a warning shows below the options. In a very low window the words "a risky rule" or "Always, risky" at the option take the place of the warning. You can edit the pattern with `e`.

`write` and `edit` calls to a file under `~/.gohome`, `./.gohome`, `~/.agents/skills` or `./.agents/skills` always prompt, even when `write` or `edit` is whitelisted. Symlinks are resolved, so the target of a linked skill folder or `SKILL.md` prompts too, also when gohome skipped that skill at the start. There is no **Allow always** for them, so the model cannot change its own whitelist, settings or skills with these tools. In headless mode they are refused, unless `--approve=ask` passes them to the caller. Shell commands are not checked for these folders: a command that you allow, or that runs in yolo or auto mode, can still change them.

## Yolo and auto mode

`/yolo` skips all approval prompts without writing whitelist entries. For `sudo` commands, yolo still opens the password dialog (password only, no approval menu). Writes to gohome config files and skill folders still prompt in yolo mode.

`/auto`, `Shift+Tab` or `--auto` sends each tool call that is not denylisted or whitelisted to a classifier: one extra LLM request that answers "safe" or "dangerous". Safe calls run with no prompt. Dangerous calls show the normal approval prompt with a `Classifier:` line below the command giving the reason. These prompts offer no suggested "Allow always" pattern, except the host of a `web_fetch` call, because a broad pattern such as `rm*` would skip the classifier for every matching call; press `e` to type one. The verdict is matched without regard to case or surrounding spaces, so `"Safe"` counts as safe. If you turn auto mode off while a classifier call is running, its verdict is ignored and the call goes to the normal approval prompt. If you turn on yolo instead, the call runs without a prompt. If the classifier fails (error, timeout, or a reply it cannot read), the call goes to the prompt with a `Classifier failed:` line; it is never allowed by default. The line names the classifier model as `<config name> (<server model>)`, for example `local-openai (Studio-General)`. A timeout names `autoMode.timeoutMs`; other failures say how long the classifier ran. `read` and `subagent` skip the classifier, and `skill` is always allowed in every mode. `web_search` and `web_fetch` go to the classifier, because a query or URL can carry data out of the machine. The classifier sees the path, command, URL or query of a call in full. Of any other field longer than 4 KB, such as the content of a `write` or the old and new text of an `edit`, it sees the first 3 KB and the last 1 KB, with a mark that says how much is hidden. It is told that hidden content is a reason for doubt. Auto and yolo cannot both be on. The classifier uses the active model unless `autoMode.model` is set (see [auto mode settings](CONFIGURATION.md#auto-mode-settings-automode)). Classifier tokens are not counted in `/tokens`. In headless mode, use `--approve=auto` instead of `--auto`.

## Questions from the model

The model can ask you 1 to 4 questions during a run with the `question` tool, and continues with your answers. The questions show in place of the editor, in whichever view you are in. The title of a question from a subagent names the task of that subagent.

| Key | Action |
|---|---|
| `↑` / `↓` | Move between the options |
| `1` to `7` | Pick that option. On the last row, type your own answer |
| `Space` | Check or uncheck an option, when you may pick more than one |
| `Enter` | Go on to the next question, or send the answer of a single question |
| `Tab` / `Shift+Tab` | Next or previous question |
| `PgUp` / `PgDn` | Scroll the question when it does not fit, otherwise the chat |
| `Esc` | Dismiss the questions and stop the run (in a subagent, only the subagent) |

With several questions, you review your answers before they are sent. You can leave a question without an answer; the model is then told to use its own judgement.

Questions need no approval, and `/yolo` and auto mode do not answer them. For a question in a background run, see [Background runs](BACKGROUND.md). Answers are saved in the session file, so do not type secrets.

## Whitelist file format

`whitelist.json` has three lists. The global and project files are merged. **Allow always** replaces the project file in one step, so another `gohome` never reads half a file. The empty `whitelist.json.lock` next to it only keeps two saves apart.

```json
{
  "tools": ["read"],
  "shell": ["^git status$", "^ls"],
  "webFetchHosts": ["docs.python.org", "*.github.com"]
}
```

- `tools` lists tool names that are always allowed (`read`, `write`, `edit`, `subagent`, `web_search`, `web_fetch`). For example, `{"tools": ["web_search"]}` allows web searches without a prompt. `"web_fetch"` here allows every URL; use `webFetchHosts` to allow only some hosts. The shell tool is checked through `shell` instead.
- `webFetchHosts` lists hosts that `web_fetch` may fetch from without a prompt. A rule is an exact host (`docs.python.org`) or `*.` and a domain (`*.github.com`), which matches every subdomain but not the domain itself. Case, the port and a trailing dot are ignored. Rules with a scheme, path or port, and wildcards as broad as `*.com`, are refused. A host with other letters than ASCII is saved, compared and shown in its ASCII form (`münchen.de` is `xn--mnchen-3ya.de`), so a host that only looks like another one is visible in the prompt. Below such a URL the prompt says `goes to xn--mnchen-3ya.de`. For a `web_fetch` call, **Allow always** saves the URL's host; press `e` to change it, or clear it to allow every URL. When the URL has no host that a rule can name, the prompt says `no rule yet` and saves nothing until you press `e` and type a host or leave the field empty for every URL. Only the requested URL is checked: if an allowed host redirects to another host, the redirect is followed without a prompt.
- `shell` lists regexes matched against the shell command. A leading `^` is added when missing. A match must be followed by a space or the end of the command, so `^ls` allows `ls -la` but not `lsof`. Spaces and tabs before the command do not count, and a run of them outside quotes counts as one space. Commands that contain `;`, `&`, `|`, `<`, `>`, a backtick, `$(` or a newline are never auto-approved. Invalid regexes are skipped with a warning at the start.

Some rules are refused, because they would let the model run any code:

- A rule that starts with an interpreter (`bash`, `sh`, `zsh`, `dash`, `ksh`, `fish`, `pwsh`, `powershell`, `cmd`, `python`, `python3`, `node`, `deno`, `bun`, `perl`, `ruby`, `php`, `lua`, `awk`, `gawk`, `mawk`, `osascript`, `Rscript`, `julia`, `tclsh`, `wish`) must name a script or module as a fixed word, for example `^python -m pytest` or `^bash scripts/test.sh`. Only `python -m` may come before it; any other flag before it is refused. If the script word is a partial regex, the rest of the rule can have no repeats and at most 2 single-character wildcards. An allowed interpreter rule still lets the interpreter run code from its arguments, unless the rule is one whole command ending in `$`. The approval prompt warns about this, for a suggested rule and for one you edit; for a rule loaded from a whitelist file, the warning goes only to the log file in `~/.gohome/logs/`.
- A rule that starts with a wrapper (`env`, `xargs`, `nice`, `nohup`, `timeout`, `exec`, `eval`, `command`, `busybox`, `time`, `stdbuf`, `ionice`, `setsid`, `chrt`, `taskset`, `strace`, `unshare`, `doas`, `sudo`) must name the wrapped command, which is checked the same way. Flags, numbers, `$` values and `NAME=value` words after the wrapper are skipped, for example `timeout -k 1 5` or `taskset 0x3`. For `taskset`, a hex mask without `0x` (`taskset ff`) is skipped too. So `^sudo` is refused, but `^sudo apt` is allowed. `eval` is always refused. An allowed wrapper rule gets the same warning, in the same places. A rule for `xargs` gets it also when it is one whole command, because `xargs` takes arguments from its input.
- A rule whose command word is a regex is refused if it could match an interpreter or wrapper name. Split `^(git|go) test` into `^git test` and `^go test`.
- Leading `NAME=value` words (also `NAME+=value`, `NAME[i]=value` and `NAME[i]+=value`) work like `env`: the word after them is checked as the command. So `^FOO=1 bash` is refused, `^GOFLAGS=-x go test` is allowed, and a rule of only `NAME=value` words (such as `^FOO=1`) is refused. A command that starts with a `NAME=value` word is only auto-approved by a rule that starts with the same text up to the `=` (for example `FOO=` or `FOO+=`), so `^ls.*` does not allow `ls=1 bash -c 'id'`.

A refused rule is skipped when the whitelist loads. A whitelist file that cannot be read or is not valid JSON is skipped as a whole. The TUI shows a notice, headless mode prints a `gohome: ...` line on stderr, and control mode sends a `warning` line.

Even with a matching rule, some commands are never auto-approved. They get no suggested pattern either:

- A `find` with `-exec`, `-execdir`, `-ok`, `-okdir`, `-delete`, `-fprint`, `-fprint0`, `-fprintf` or `-fls`.
- A `git` command with one of these before the subcommand: `-c`, `--config-env`, `--exec-path`, `-p`, `--paginate`, or any flag that is not on a known list. Known are for example `-C <dir>`, `--no-pager`, `-P`, `--git-dir`, `--work-tree`, `--namespace` and `--attr-source`.
- A `git` command with a flag after the subcommand that writes a file or runs a program:
  - `--output`, `--output-directory`, `--exec`, `--upload-pack`, `--receive-pack`, `--ext-diff`, `--textconv`, `--open-files-in-pager` or `--config` (also shortened, as git allows), or `-O`.
  - The short form of one of them: `-o` for `format-patch` and `archive`, `-u` and `-c` for `clone`, `-x` for `rebase`.
  - `--template` for `clone` and `init`, because hooks from that folder run a program.
  - `--authors-prog` for `svn` and `--access-hook` for `daemon`.
- A `git` subcommand that runs a program: `bisect run`, `bisect view`, `bisect visualize`, `submodule foreach`, `difftool`, `mergetool`, `filter-branch`, `filter-repo`, `send-email`, `merge-index`, `instaweb`, `web--browse` and `remote-ext`.
- A `git config` call that changes a setting, because settings such as `alias.*` and `core.pager` name programs. Reading stays possible, for example `git config --get user.name`, `git config user.name` and `git config --list`.
- A command that starts with a shell keyword (`!`, `if`, `then`, `elif`, `else`, `while`, `until`, `do`), also after a wrapper.
- A command that contains `$'...'`, a `${`, an unbalanced quote, or a `{`, `[`, `*` or `?` outside quotes (and not escaped with a backslash), because bash expands braces, globs and subscripts in ways that can hide flags.
- On Windows, a command that contains `(`, `--%`, `""`, a backslash directly before a quote, a double quote inside single quotes, or a typographic quote or dash. PowerShell reads or passes on these in ways that can hide flags. There, a backslash is a normal character and does not escape a space or a quote.

The checks for `find` and `git` also apply after leading `NAME=value` words or a wrapper, for example `nice -n 5 find` or `timeout 60 git`. Quotes and backslashes are ignored when checking.

## Denylist

The shell denylist blocks dangerous commands (for example `rm -rf /` and `mkfs`) even in yolo mode. It is a safety net, not a sandbox: it catches common mistakes, not every way to write a harmful command. It only checks the shell tool.

How a command is matched:

- Entries are plain substrings, or regexes with a `regex:` prefix. Runs of spaces and tabs are squeezed to one space before matching.
- The built-in patterns for `rm` and `mkfs` also match after a shell keyword, or after a wrapper from the list above with flags, `NAME=value` words, numbers and `$` values. Examples: `timeout 5 rm -rf /`, `nice -n $N rm -rf /` and `if rm -rf /; then`.
- Any flag of a wrapper may be followed by one more word, so `sudo -n echo rm -rf /` is blocked too, although it is harmless.
- A command in quotes is found only directly after `eval`, such as `eval "rm -rf /"`. `bash -c "rm -rf /"` is not found.
- `command -v mkfs` is not blocked, because it only looks for the program.
- When a built-in pattern blocks a command, the message says so without the pattern. For an entry of yours it names the entry.

An existing `denylist.json` is used as written. To add the current built-in patterns, run the denylist step of the [setup wizard](CONFIGURATION.md#setup-wizard), or delete the file if it has no entries of your own. The step keeps your entries and adds the built-in patterns that are missing, so it also turns them on again after `"shell": []`.

The denylist lives in `~/.gohome/denylist.json` and `./.gohome/denylist.json`, with the format `{"shell": ["rm -rf /", "regex:^mkfs"]}`. The `shell` list of a global file replaces the built-in patterns. An empty list (`"shell": []`) turns them off. The built-in patterns stay in use when there is no global file, when the file cannot be read or is not valid JSON, when it has no `shell` list, or when no entry of the list is valid. A project file adds its entries and never removes any.

An empty entry or one with an invalid regex is skipped and the other entries stay. gohome warns at the start about a skipped entry, a file it cannot use, a missing `shell` list and an unknown key (for example a misspelled `shell`). The TUI shows a notice, headless mode prints a `gohome: ...` line on stderr, and control mode sends a `warning` line.

## Sudo commands

This section is for Linux and macOS. On Windows, gohome does not ask for a sudo password.

When a shell command uses `sudo`, the approval menu works as normal. After you choose **Allow once** or **Allow always**, a password prompt opens. Every key goes to the password field. Enter runs the command, Esc goes back to the menu, and Ctrl+C denies. The mouse wheel scrolls the chat; to select text, hold the modifier key for your terminal (see [Mouse and text selection](USAGE.md#mouse-and-text-selection)).

Sudo commands allowed by the whitelist (for example after **Allow always**) skip the menu but still open the password dialog; there, Esc denies the command. Shell commands run without a terminal, so programs that prompt on the terminal (for example sudo without a password, or an ssh password prompt) fail instead of taking over the screen.

When you enter a password, `gohome` first checks it with `sudo -v` in the same shell, then runs the command exactly as written. The password goes to sudo on a separate file descriptor, never on stdin, so commands such as `sudo -n ...` and `echo x | sudo tee file` work. If the check fails, the command does not run; the output shows sudo's own error (for example "Sorry, try again.") followed by `gohome: sudo pre-authentication failed, command not run`.

Limits: sudo started by another program (`bash -c "sudo ..."`, `xargs sudo`, `timeout 5 sudo`, `setsid sudo`, `find -exec sudo`) or inside a subshell (`( ... )`, backticks, or `$(...)` with more than one command), or behind `time` when `/bin/sh` has no `time` keyword (for example dash), may not see the checked password and can fail. A sudoers setting of `timestamp_timeout=0` turns off this check entirely. Detection is text-based. It finds `sudo` after a shell keyword, or after a wrapper with flags, `NAME=value` words, numbers and `$` values (`nice -n 5 sudo`, `timeout $T sudo`, `strace -f sudo`). Only flags that are known to take a value may have one, so `xargs -0 grep sudo` does not ask for the password. It does not find `sudo` inside the quotes of `bash -c` or `eval`, or in `find -exec sudo`. A `sudo` at the start of a line inside a heredoc or a multi-line string, or after `(` in a quoted string, also opens the password dialog.

By default the password is asked for on every sudo command, including whitelisted ones. To reuse it until `gohome` exits, set this in `settings.json` (or choose **Yes** in the setup wizard):

```json
{ "cacheSudoPassword": true }
```

The password is kept in memory only. If the check above fails with a cached password, the cache is cleared and the next sudo command asks again. If several sudo commands run at once, a late rejection can also clear a newer correct password, which only costs one extra prompt.
