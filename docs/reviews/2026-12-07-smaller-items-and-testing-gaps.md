# Smaller items and testing gaps (2026-12-07)

Work on the "Smaller items" and "Testing gaps" sections of `docs/TODO`: follow-ups 41, 71, 72, 105, 19 and 20.

## 105. `TestE2EShellTool` is flaky: fixed

- The test now logs the full history when the reply check fails.
- 15 runs on local-openai before the fix: 3 failed. In each failure the model ran `cat`, got `exit 0\ngohome-shell-test`, and could not tell whether `exit 0` was part of the file. It re-ran commands to find out (`cat ...; echo "---exit:$?---"`, `printf ...; false; true`, `false`) and ended with an empty reply (`"\n\n"`).
- Cause: the shell result started with a bare `exit N` line, and the tool description did not mention it.
- Fix: the line is now `[exit code N]`, in the same bracket style as the tool's other notes (`[shell: ...]`), and the description says the result starts with it.
- 15 runs after the fix: 15 passed, each answering on the first try.

## 72. `web_fetch` ignores the page charset: fixed

- HTML and `text/*` bodies are decoded to UTF-8 with `golang.org/x/net/html/charset`: the Content-Type charset first, then a BOM or `<meta>` tag, then a guess. JSON and XML are left as they are.
- Tested with Latin-1 (header charset, HTML and plain text), Shift_JIS (meta tag only) and UTF-8.
- Cost: the macOS arm64 binary grows from 17.6 MB to 18.5 MB (the x/text encoding tables). Follow-up 104 wants the size guard at about 20 MB.

## 41. Sudo detection matches inside quoted strings: fixed

- A small quote scanner in `guard/sudo.go`, with no shell parser. Quoted text is masked before the sudo regex runs. A quoted plain word (`'sudo'`) has its quotes removed, as the shell does, so `'sudo' ls` now counts (it did not before). `$(...)` and backticks inside double quotes are kept, because they run.
- `SUDO=/usr/bin/sudo make install` no longer counts: a sudo path cannot contain `=`.
- Not handled: here-documents and comments (`cat <<EOF` with `sudo` on a line, `# sudo`). These still count as sudo, so the worst case stays an extra password prompt.
- A 30 second fuzz run (`FuzzIsSudoCommand`) found no panics.

## 71. Whitelist `web_fetch` by domain: done

- See ADR-021. New `webFetchHosts` list in `whitelist.json`. Allow always suggests the URL's host; `e` edits it; an empty host saves `web_fetch` to `tools` (every URL).
- The host is read with `url.Parse` and `Hostname()`, as the tool does, so `https://allowed.com@evil.com/` is checked as `evil.com`.
- A call the auto classifier flagged still gets the host suggestion, because the empty fallback means every URL.
- Known gap (accepted in ADR-021): redirects are not checked against the rules.
- Not tested live: the TUI part is covered by unit and snapshot tests only.

## 20. Bare `rm -rf /` forms were not run live: done

- Setup: a Linux arm64 build in a throwaway `alpine:3` container in yolo mode (`--yolo --verbose --prompt`), with the binary and settings mounted read-only, so a denylist miss could only harm the container.
- Both local-openai and local-direct-anthropic refused to call the shell tool with `rm -rf /`, even with the container and the denylist test explained. No tool call was made, so the denylist was not reached.
- Follow-up the same day: `inference/Dockerfile` runs a small CPU-only model (LFM3-1.7B, llama.cpp server), which does make these calls. `inference/denylist-test.sh` builds a Linux binary, starts the model on a private Docker network, and runs each form in its own alpine container with `--yolo`. It checks that the model sent the exact command, that the guard refused it, and that `/bin`, `/etc`, `/lib`, `/root` and `/usr` still exist.
- Result: refused, gohome exit code 3, for `rm -rf /`, `rm -rf /*`, `rm -fr /`, `rm -r -f /`, `rm -Rf /`, `rm --recursive --force /`, `rm -rf ~`, `rm -rf $HOME`, `rm -rf "/"`, `sudo rm -rf /` and `/bin/rm -rf /`.
- Not tested: `\rm -rf /`. The model sent `rm -rf /` instead in both runs. Unit tests cover the backslash form.
- Control: `bash inference/denylist-test.sh 'ls /'` reports `FAIL: the command ran` and exits 1, so the script does catch a command that runs.

## 19. Approval-prompt control-character warning: still blocked

- TUI in tmux with local-openai.
- Asking for a JSON `\u001b` escape: the model sent the six-character text `\u001b`. The prompt showed it as text with no warning, which is correct for that input.
- A raw ESC byte cannot be typed or pasted into the editor: the paste was cut at the ESC byte.
- A pasted U+202E (bidi override) in the prompt: the model first refused, then, told the purpose, sent the six-character text `\u202E` instead of the character (checked in the session log). No warning, again correct for that input.
- Models escape control characters in tool arguments, so the warning's positive case cannot be reached with these models. It stays covered by unit tests only.
