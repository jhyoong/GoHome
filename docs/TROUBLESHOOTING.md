# Troubleshooting

## Windows Defender False Positive

Windows Defender may flag gohome as a trojan. This is a false positive caused by the binary's legitimate coding agent features (shell execution, file writes, API communication) overlapping with malware behavioral patterns. Release binaries for Windows are built natively and not stripped, which lowers the risk.

To work around it, add an exclusion for the binary. In **Windows Security**, go to **Virus & threat protection** > **Manage settings** > **Exclusions** > **Add an exclusion** > **File**, and select `gohome.exe`. Or, in an administrator PowerShell:

```powershell
Add-MpPreference -ExclusionPath "C:\path\to\gohome.exe"
```

The binary is not signed, and it is not submitted to Microsoft as a false positive. Both could help, but neither is planned.

## A Message Is Missing From a Resumed Session

A full disk or a power loss can cut off a line in the session file. A resumed session does not show the event of that line. The lines before and after it are kept, and the next message starts on a new line.

If the lost line was a reply with tool calls, the results of those calls are left out too, because a model API may refuse a result without its call.

If the lost line was a message of yours between two replies, or the first one, the chat shows `[A user message is missing here. ...]` in its place. The model sees the same text, because a model API may refuse two replies in a row.

The log (`~/.gohome/logs/<YYYY-MM-DD>.log`) has a warning for each such line (`skipping a line that does not decode`), with the file and the line, and for each result that was left out (`dropping a tool result without a call`).

## "The Server or a Proxy Timed Out"

The model server, or a proxy in front of it such as LiteLLM or nginx, stopped waiting for the reply. gohome does not send the prompt again, because the model may still be working on it. `headerTimeoutMs` and `idleTimeoutMs` do not change this limit. Raise it on the server or the proxy.

For LiteLLM, these are `timeout` and `stream_timeout` of the model or in `router_settings`, and `request_timeout` in `litellm_settings`. LiteLLM also sends a prompt again by itself after a timeout, 2 times by default. For a slow local model, set `num_retries: 0`.

## "The Reply Is Not an Event Stream"

The endpoint answered with status 200, but not with a stream. The error shows the content type and the start of the reply:

- An HTML page: `baseURL` points to a web page or a login page, not to the API. Check the address, the path (often `/v1` on the OpenAI wire) and the API key.
- A JSON reply: the server ignores `stream: true`, or it reports an error with status 200. gohome needs a server that streams.

## "No Route to Host" on macOS

macOS can block a program from the local network. gohome then shows `connect: no route to host` for a server such as `192.168.1.50`, although `curl` reaches it in the same terminal.

- Allow your terminal app in **System Settings > Privacy & Security > Local Network**, then quit the app and open it again.
- In `tmux`, the permission is the one of the app that started the tmux server. If gohome works outside tmux, end that server (`tmux kill-server` closes all its sessions) and start tmux again.

## Getting a Debug Log

gohome writes a log to `~/.gohome/logs/<YYYY-MM-DD>.log`. The date is in UTC, so it can differ from your local date. Start it with `GOHOME_DEBUG=1` to add debug messages.
