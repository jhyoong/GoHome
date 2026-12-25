# Troubleshooting

## Windows Defender False Positive

Windows Defender may flag gohome as a trojan. This is a false positive caused by the binary's legitimate coding agent features (shell execution, file writes, API communication) overlapping with malware behavioral patterns. Release binaries for Windows are built natively and not stripped, which lowers the risk.

To work around it, add an exclusion for the binary. In **Windows Security**, go to **Virus & threat protection** > **Manage settings** > **Exclusions** > **Add an exclusion** > **File**, and select `gohome.exe`. Or, in an administrator PowerShell:

```powershell
Add-MpPreference -ExclusionPath "C:\path\to\gohome.exe"
```

## A Message Is Missing From a Resumed Session

A full disk or a power loss can cut off a line in the session file. A resumed session does not show the event of that line. The lines before and after it are kept, and the next message starts on a new line.

If the lost line was a reply with tool calls, the results of those calls are left out too, because a model API may refuse a result without its call.

The log (`~/.gohome/logs/<YYYY-MM-DD>.log`) has a warning for each such line (`skipping a line that does not decode`), with the file and the line, and for each result that was left out (`dropping a tool result without a call`).

## "The Reply Is Not an Event Stream"

The endpoint answered with status 200, but not with a stream. The error shows the content type and the start of the reply:

- An HTML page: `baseURL` points to a web page or a login page, not to the API. Check the address, the path (often `/v1` on the OpenAI wire) and the API key.
- A JSON reply: the server ignores `stream: true`, or it reports an error with status 200. gohome needs a server that streams.
