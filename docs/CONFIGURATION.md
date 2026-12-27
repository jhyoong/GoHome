# Configuration

gohome reads `~/.gohome/settings.json` (global) and `./.gohome/settings.json` (project). The easy way to make the global file is the [setup wizard](#setup-wizard), which starts when no model is configured. To change settings later, use the [settings editor](#settings-editor) or edit the files by hand.

- [File layout](#file-layout)
- [How the files are merged](#how-the-files-are-merged)
- [Example](#example)
- [Model config fields](#model-config-fields)
- [Top-level fields](#top-level-fields)
- [System prompt](#system-prompt-systemprompt)
- [Retry settings](#retry-settings-retry) and [timeouts](#timeouts)
- [Slow servers and overnight runs](#slow-servers-and-overnight-runs)
- [Web search](#web-search-settings-websearch)
- [Auto mode](#auto-mode-settings-automode)
- [Theme](#theme-settings-theme)
- [Auto-compaction](#auto-compaction)
- [Settings editor](#settings-editor)
- [Setup wizard](#setup-wizard)

The `skills` settings are in [USAGE.md](USAGE.md#skills). The whitelist and denylist files are in [APPROVALS.md](APPROVALS.md). A problem in one of them never stops `gohome`: it warns at the start, and a broken global denylist leaves the built-in patterns in use.

## File layout

```
~/.gohome/
  settings.json          # global model config
  whitelist.json         # global auto-approve rules
  denylist.json          # global shell denylist (optional)
  sessions/              # JSONL session transcripts and image copies, grouped by project
  clipboard/             # images pasted with Ctrl+V / Alt+V; deleted after 24 hours
  logs/                  # structured log files (one per day)
~/.agents/skills/        # user skills (one folder per skill, each with a SKILL.md)
./.gohome/               # project-level overrides (in the working directory)
  settings.json          # project model config overrides
  whitelist.json         # project whitelist; "Allow always" entries land here
  denylist.json          # project shell denylist (optional)
./.agents/skills/        # project skills
```

## How the files are merged

Project-level settings live in `./.gohome/settings.json` and are merged on top of global settings at startup. A project file overrides only the keys it sets. A key set to `0`, `""` or `false` still overrides the global value (a `0` or `""` then means the built-in default); a `null` value counts as not set. Objects are merged field by field: a project `modelConfig` entry with only `baseURL` keeps the other fields of the global entry with the same name, and the same applies to `webSearch`, `autoMode`, `theme`, `skills` and `headers`. The same applies to `retry`, both top-level and inside a model config. Lists are replaced, not merged.

**Check the `.gohome` folder of a repository you do not trust before you start `gohome` in it.** Its settings can send an environment variable to another server as the API key, and its whitelist can allow tool calls without a prompt.

A value outside its range, such as `"autoCompactPct": 80`, stops `gohome` at startup with an error that names the key and the range. Every value that is set is checked, also in a model config that is not in use. `contextWarnPct` must be below `contextCritPct`. A `0` or `""` that means the default is valid. The merged settings are checked, so a wrong global value is not seen in a project that overrides it. An empty file counts as a file with no settings.

The error starts with the name of the file that sets the key. When a required key is missing, it names the files that hold the rest of that model config.

A model config that is used must have `wire`, `baseURL` and `modelName`. This is checked for the default model (or the one from `--model`) and for `autoMode.model`, so you can leave another model config unfinished, except for `contextWindow`. When the global file is at fault, an interactive start opens the [setup wizard](#setup-wizard) to repair it.

## Example

A `settings.json` with every block:

```json
{
  "modelConfig": {
    "local-anthropic": {
      "wire": "anthropic",
      "baseURL": "http://localhost:8080",
      "apiKeyEnv": "GOHOME_API_KEY",
      "modelName": "claude-opus-4-7",
      "contextWindow": 200000,
      "maxTokens": 16384,
      "thinkingBudget": 10240,
      "headers": {
        "X-Custom-Header": "value"
      }
    },
    "local-openai": {
      "wire": "openai",
      "baseURL": "http://localhost:8081/v1",
      "apiKeyEnv": "GOHOME_API_KEY",
      "modelName": "gpt-4o",
      "contextWindow": 128000,
      "maxTokens": 16384,
      "maxTokensField": "max_completion_tokens",
      "reasoningEffort": "high"
    }
  },
  "defaultModel": "local-anthropic",
  "systemPrompt": {
    "append": "Run go vet before saying a change is done."
  },
  "shellTimeoutMs": 120000,
  "maxShellTimeoutMs": 600000,
  "shellAllowCdOutsideProject": false,
  "contextWarnPct": 0.80,
  "contextCritPct": 0.95,
  "retry": {
    "mode": "exponential",
    "maxRetries": 3,
    "baseMs": 250,
    "maxDelayMs": 30000
  },
  "renderThrottleMs": 0,
  "autoCompact": true,
  "autoCompactMode": "percentage",
  "autoCompactPct": 0.80,
  "autoCompactLeftover": 32000,
  "autoCompactPrompt": "",
  "cacheSudoPassword": false,
  "webSearch": {
    "backend": "searxng",
    "baseURL": "http://localhost:8888",
    "maxResults": 5,
    "fetchMaxBytes": 50000
  },
  "autoMode": {
    "model": "",
    "maxClassifierRetries": 1,
    "maxTokens": 512,
    "timeoutMs": 30000
  },
  "theme": {
    "selection": "navy",
    "inlineCodeHighlights": "gray"
  },
  "skills": {
    "enabled": true,
    "reattachOnCompact": false,
    "disabled": []
  }
}
```

Both `"anthropic"` and `"openai"` wires are supported. Set `apiKey` for a literal key or `apiKeyEnv` to read from an environment variable. Leave both out for a local server that needs no key: gohome then sends no auth header.

## Model config fields

| Field | Default | Description |
|---|---|---|
| `wire` | (required) | Wire protocol: `"anthropic"` or `"openai"` |
| `baseURL` | (required) | Base URL of the LLM endpoint (`http` or `https`, with a host). On the OpenAI wire gohome adds `/chat/completions`, so most servers need a URL that ends in `/v1`. On the Anthropic wire it adds `/v1/messages`, and a URL that already ends in `/v1` works too. A slash at the end is ignored. When the server answers 404, the error names the full URL |
| `apiKey` | — | Literal API key (use `apiKeyEnv` instead to avoid storing secrets). Takes precedence over `apiKeyEnv` |
| `apiKeyEnv` | — | Environment variable name whose value is used as the API key. If the variable is unset or empty, `gohome` stops at startup (and `/model` refuses the config), since that is most likely a typo or a missing `export`. With neither `apiKey` nor `apiKeyEnv` set, no key is used and no auth header (`X-API-Key` or `Authorization`) is sent |
| `modelName` | (required) | Model name sent to the LLM provider |
| `contextWindow` | (required) | Context window size in tokens. Used for the usage display and to decide when auto-compaction runs. A model config without it stops `gohome` at startup. gohome is designed and tested for 128k tokens or more (ADR-025); a smaller window is accepted, but compaction runs often and some features may not fit |
| `maxTokens` | `16384` | Max output tokens per LLM turn |
| `maxTokensField` | `"max_tokens"` | OpenAI wire only: the request field that carries the output limit, `"max_tokens"` or `"max_completion_tokens"` (needed by newer OpenAI models). Any other value is a config error. Ignored on the Anthropic wire |
| `promptCache` | `false` | Anthropic wire only: turn on prompt caching. gohome marks the system prompt (which also caches the tools) and the last message with `cache_control`, so each turn reads the previous turn's prefix at a lower cost. Prompts shorter than the model's minimum cacheable length (512 to 4096 tokens, depending on the model) are not cached. Cache reads and writes show in the turn stats and in `/tokens`. Ignored on the OpenAI wire |
| `thinking` | — | Thinking mode (Anthropic wire; on the OpenAI wire only `"off"` has an effect, and only with `chatTemplateEnableThinking`): `"off"` sends no thinking parameter, `"adaptive"` sends `{"type":"adaptive","display":"summarized"}`, `"budget"` sends `{"type":"enabled","budget_tokens":N}`. When unset: `"budget"` if `thinkingBudget > 0`, otherwise `"adaptive"` |
| `thinkingBudget` | `10240` | Thinking token budget, used only in `"budget"` mode. Must be at least 1024 and below `maxTokens`; a set value outside this stops `gohome` at startup, also in a model config that is not in use. The default is checked against `maxTokens` when the model is used |
| `chatTemplateEnableThinking` | `false` | OpenAI wire only. When `true` and thinking is `"off"`, the request also sends `"chat_template_kwargs": {"enable_thinking": false}`. Local servers such as llama.cpp and vLLM pass this to the chat template, which turns thinking off for models like Qwen3. It also applies to the auto mode classifier, which always asks for thinking off. Off by default, because other endpoints may reject the unknown field. Setting it on an Anthropic wire model config stops `gohome` at startup |
| `reasoningEffort` | — | Reasoning effort level, passed through as-is: `reasoning_effort` on the OpenAI wire, `output_config.effort` on the Anthropic wire (e.g. `"low"`, `"medium"`, `"high"`). Omitted when unset |
| `headers` | — | Custom HTTP headers added to every request to this endpoint. Map of header name to value |
| `retry` | — | Retry settings for this model only. Same fields as the top-level [`retry`](#retry-settings-retry) block. Fields set here override the top-level values; unset fields (or `0`, `""`) use the top-level values |
| `headerTimeoutMs` | `300000` (5 min) | Longest wait in milliseconds for the response headers after a request is sent. `0` or unset uses the default; a negative value stops `gohome` at startup. A header timeout is never retried, because the server may still be working on the prompt and a retry would send it again. Raise it for slow local servers that send no headers until the prompt is processed. See [Timeouts](#timeouts) |
| `idleTimeoutMs` | `300000` (5 min) | Longest gap in milliseconds between bytes of a streamed response, including the wait for the first byte after the headers. `0` or unset uses the default; a negative value stops `gohome` at startup. An idle timeout is never retried. See [Timeouts](#timeouts) |

## Top-level fields

| Field | Default | Description |
|---|---|---|
| `defaultModel` | — | Name of the model config used when `--model` is not passed |
| `systemPrompt` | — | Object that changes sections of the built-in system prompt (see below) |
| `shellTimeoutMs` | `120000` | Default shell command timeout in milliseconds |
| `maxShellTimeoutMs` | `600000` | Maximum shell command timeout in milliseconds |
| `shellAllowCdOutsideProject` | `false` | The folder a shell call ends in carries over to the next call. By default this only happens inside the project folder; a call that ends outside resets the next call to the project folder. A resumed session whose last folder is outside also starts in the project folder, with a notice. Set to `true` to let it carry over anywhere |
| `contextWarnPct` | `0.80` | Context window usage ratio at which a warning is shown (must be < `contextCritPct`) |
| `contextCritPct` | `0.95` | Context window usage ratio at which a critical warning is shown (must be > `contextWarnPct` and <= 1.0) |
| `renderThrottleMs` | `16` | Minimum interval in milliseconds between TUI redraws during token streaming. `0` uses the default (16 ms); a negative value redraws on every token. Higher values reduce CPU use and terminal flicker |
| `cacheSudoPassword` | `false` | Keep the sudo password in memory after the first entry and reuse it until `gohome` exits. See [Sudo commands](APPROVALS.md#sudo-commands) |

## System prompt (`systemPrompt`)

All fields are optional.

The system prompt is built from these sections, in this order: `identity`, `tools`, `style`, `environment`, `skills`, `append`. Sections are separated by a blank line. The `skills` section lists the skills found at startup and has no field here; see [Skills](USAGE.md#skills).

| Field | Default | Description |
|---|---|---|
| `identity` | "You are gohome, an AI coding assistant..." | Who the agent is. A subagent `system_prompt` from the model replaces only this section |
| `tools` | Notes on the tools and on subagents running one at a time | Tool usage notes |
| `style` | "Be concise and precise. Ask for clarification when requirements are ambiguous." | How the agent answers |
| `environment` | `true` | `false` removes the generated block with the working directory, platform and shell |
| `append` | — | Text added after all other sections. Use this to add instructions without changing any default |

A field you leave out keeps its default. A text field set to `""` removes that section. A project file overrides only the fields it sets. The old plain-string form (`"systemPrompt": "..."`) is an error. Run `gohome --show-system-prompt` or `/systemprompt` to see the result.

## Retry settings (`retry`)

Sets how a failed LLM request is retried. A model config can have its own `retry` block; the fields it sets override these. A bad value stops `gohome` at startup.

| Field | Default | Accepted values | Description |
|---|---|---|---|
| `mode` | `"exponential"` | `"fixed"`, `"exponential"` | `"fixed"` waits `baseMs` before every retry. `"exponential"` waits `baseMs`, then doubles the wait each retry, up to `maxDelayMs` |
| `maxRetries` | `3` | `-1`, `0`, or a positive number | Retries after the first attempt. `-1` retries until the request works or you cancel it (Esc or Ctrl+C). `0` turns retries off |
| `baseMs` | `250` | `1` or more | The first wait in milliseconds, and every wait in fixed mode |
| `maxDelayMs` | `30000` | `1` or more, and not less than `baseMs` in exponential mode | The longest wait in exponential mode. Ignored in fixed mode |

An unset field, or `0` for `baseMs` and `maxDelayMs`, uses the default. Each wait gets a random 0-50% extra (capped at `maxDelayMs` in exponential mode) so that clients do not retry in step. A `Retry-After` header from the server (capped at 60 s) makes the wait longer, never shorter.

Retried failures: connection errors, HTTP 409, 429 and 5xx responses (not 504 and 524), and these failures inside the stream before any content arrives, on both wires: an overloaded or other transient server error (Anthropic `overloaded_error`, `api_error` and `rate_limit_error`; on the OpenAI wire a chunk with an `error` field with type `server_error`, `overloaded_error` or `rate_limit_error`, or a code that is 409, 429 or 5xx, or `rate_limit_exceeded`), and a stream that ends before the response is complete, including a body cut off when the server goes away. A 200 reply that is not an event stream, such as a login page or a plain JSON reply, fails at once: the error shows its content type and the start of its text. A reply that the server ends in the normal way, but with half a tool call or no content, also fails at once. This applies to every LLM request: replies, compaction and the auto mode classifier. HTTP retries and stream retries of one request share the `maxRetries` count. Other 4xx responses fail at once. A header timeout, an idle timeout and a timeout that the server reports (408, 504 and 524) are never retried (see [Timeouts](#timeouts)). Each retry of a reply or a compaction shows a notice in the timeline, for example `Retry 2/3 in 500ms: http 503: ...` (or `Retry 7 in 30s: ...` with no limit).

Example: a slow local server that should be retried every 5 seconds until it answers, while other models keep the global settings:

```json
"modelConfig": {
  "local-qwen": {
    "wire": "openai",
    "baseURL": "http://192.168.1.20:8080/v1",
    "modelName": "qwen",
    "contextWindow": 131072,
    "retry": { "mode": "fixed", "maxRetries": -1, "baseMs": 5000 }
  }
}
```

## Timeouts

Each model config has two timeouts. There is no limit on the total time of a request, because a long answer can stream for many minutes.

- `headerTimeoutMs`: the wait for response headers after the request is sent. When it runs out, the turn fails with `response header timeout: the endpoint sent no response headers within 5m0s (it may be slow or still busy); raise headerTimeoutMs in the model config`.
- `idleTimeoutMs`: the longest gap between bytes of the streamed response. When it runs out, the turn fails with `stream idle timeout: no data received for 5m0s; raise idleTimeoutMs in the model config`.

When the server answers with an error status, gohome reads the error text for at most 10 seconds. The status then decides whether the request is retried.

The server, or a proxy in front of it, can have its own timeout. gohome then shows `the server or a proxy timed out` and the reply. This covers HTTP 408, 504 and 524, the same codes in an error inside the stream, `timeout_error` on the Anthropic wire, and the timeout errors of LiteLLM. See [Troubleshooting](TROUBLESHOOTING.md#the-server-or-a-proxy-timed-out).

None of these timeouts is retried: the server may still be working on the prompt, and a retry would send the whole prompt again. Some servers send the headers only after the whole prompt is processed; others send them at once and then send nothing until the first token. Some servers send a sign of life while they work on the prompt or while the request waits in the queue, and each one restarts `idleTimeoutMs`. oMLX does this every 10 seconds, so keep `idleTimeoutMs` well above that. With such a server, gohome waits as long as the signs of life arrive, also when the model hangs; cancel the run to stop it. For a slow local server, raise the timeout that matches how it behaves, or both:

```json
"local-qwen": {
  "wire": "openai",
  "baseURL": "http://192.168.1.20:8080/v1",
  "modelName": "qwen",
  "contextWindow": 131072,
  "headerTimeoutMs": 900000,
  "idleTimeoutMs": 900000
}
```

## Slow servers and overnight runs

The defaults suit a server that answers within a few minutes. All values below are in milliseconds, except `maxRetries`.

**A slow server with a long queue.** The request can wait for an hour before the first token, so both timeouts are raised to one hour. A timeout is never retried, so a value that is too low ends the turn. The classifier of auto mode uses the same server here, so its limit of 30 seconds is raised too.

```json
{
  "modelConfig": {
    "slow-server": {
      "wire": "openai",
      "baseURL": "http://192.168.1.20:8080/v1",
      "modelName": "qwen",
      "contextWindow": 131072,
      "headerTimeoutMs": 3600000,
      "idleTimeoutMs": 3600000
    }
  },
  "defaultModel": "slow-server",
  "autoMode": {
    "timeoutMs": 3600000
  }
}
```

**A run that may take all night.** Nobody is there to send the message again, so a failed request is retried until it works, with at most 5 minutes between two tries. This also covers a server that restarts. Shell commands may run for up to 4 hours when the model asks for it. `shellTimeoutMs` stays at 2 minutes for calls that ask for no time limit.

```json
{
  "modelConfig": {
    "night": {
      "wire": "openai",
      "baseURL": "http://192.168.1.20:8080/v1",
      "modelName": "qwen",
      "contextWindow": 131072,
      "headerTimeoutMs": 14400000,
      "idleTimeoutMs": 14400000
    }
  },
  "defaultModel": "night",
  "retry": {
    "mode": "exponential",
    "maxRetries": -1,
    "baseMs": 1000,
    "maxDelayMs": 300000
  },
  "autoMode": {
    "timeoutMs": 3600000
  },
  "maxShellTimeoutMs": 14400000
}
```

- `retry` does not apply to a timeout, so `maxRetries: -1` does not replace the two timeouts.
- With these timeouts, a server that hangs is noticed only after 4 hours.
- `autoMode.timeoutMs` covers one classifier call with its retries. The classifier retries `autoMode.maxClassifierRetries` times (default `1`), not `maxRetries`. When it fails, a headless run refuses the tool call, and the TUI asks you.
- Changes to `autoMode` and `maxShellTimeoutMs` need a restart.
- For a run without the TUI, see [Headless mode](HEADLESS.md). To leave a run from the TUI, see [Background runs](BACKGROUND.md).

## Web search settings (`webSearch`)

The `web_search` and `web_fetch` tools are registered only when the `webSearch` block is set. Without it, neither tool exists. A bad block stops `gohome` at startup. Changes need a restart.

| Field | Default | Description |
|---|---|---|
| `backend` | — | Search backend. Only `"searxng"` is supported |
| `baseURL` | — | Base URL of your SearXNG instance (`http` or `https`, with a host) |
| `maxResults` | `5` | Default number of results for `web_search`. The tool call can set `max_results`; at most 20 results are returned |
| `fetchMaxBytes` | `50000` | `web_fetch` cuts the page text at this many bytes |

SearXNG must allow JSON output. Add `json` to `search.formats` in its `settings.yml`, otherwise it answers 403:

```yaml
search:
  formats:
    - html
    - json
```

Both tools time out after 30 seconds. `web_fetch` takes only `http` and `https` URLs. It refuses private, loopback, link-local, CGNAT and similar addresses; this is checked when the connection is made, so redirects are covered too. It ignores the `HTTP_PROXY` and `HTTPS_PROXY` environment variables, reads at most 5 MiB of a page, and returns the page as plain text.

## Auto mode settings (`autoMode`)

Optional. Used only by auto mode (`--auto` or `/auto`). A project block overrides only the fields it sets.

| Field | Default | Description |
|---|---|---|
| `model` | — | Name of a `modelConfig` entry for the auto mode classifier. When unset, the classifier uses the active main model and follows `/model` switches. An unknown name, a model config with no `wire`, `baseURL` or `modelName`, or an `apiKeyEnv` naming an unset variable, stops `gohome` at startup |
| `maxClassifierRetries` | `1` | Retries for a classifier request: `0` or more. It replaces `maxRetries` of the classifier model's retry settings; the other retry fields still apply. `-1` is not accepted, because an endless retry would hold up every approval prompt. A failed classifier call sends the tool call to the approval prompt |
| `maxTokens` | `512` | Output token limit of a classifier request. `0` or unset uses the default; a negative value stops `gohome` at startup. Raise it for a reasoning model that spends tokens thinking before it answers, or set `chatTemplateEnableThinking` on the classifier model config |
| `timeoutMs` | `30000` (30 s) | Time limit in milliseconds for one classifier call, retries included. `0` or unset uses the default; a negative value stops `gohome` at startup. When it runs out, the tool call goes to the approval prompt |

## Theme settings (`theme`)

Optional. Sets TUI background colours. Each key in a project block overrides the same key in the global block. A change you save in `/config` applies at once, also to the messages already on the screen.

| Field | Default | Description |
|---|---|---|
| `selection` | `navy` | Background of the selected timeline entry, selected list rows, the selected option of a prompt and the open tab when the tabs are on one line |
| `inlineCodeHighlights` | `gray` | Background of `inline code` in replies. The text colour does not change |

Each value is a preset name or a hex code (`#rgb` or `#rrggbb`). Presets: `navy` (#00005f), `slate` (#303a4a), `teal` (#1f3a3a), `plum` (#3a2440), `olive` (#33361f), `gray` (#262626). Names are not case-sensitive. An invalid value uses the default and shows a notice in the timeline. On terminals without truecolor, the nearest 256 colour is used.

## Auto-compaction

Auto-compaction automatically summarizes your conversation history when the context window gets full, preventing the agent from hitting token limits during long sessions.

**How it works:**
- Before each request, the agent estimates its size: the last input token count the server reported, with the output of that reply, plus an estimate of what was added since: 2.5 bytes per token for tool results, 4 for other text. Right after a compaction, on a resumed session, or when the server has sent no input token counts yet, it estimates the whole history in the same way.
- When the estimate passes the configured threshold, it compacts before sending. Older messages are sent to the LLM for summarization. At least the last 4 are kept. The first 2 are kept too, unless the second one calls a tool. The spinner shows `Compacting` while this runs.
- The tool results of one reply together may use at most 25% of `contextWindow`, also in a subagent and with `autoCompact` off. That is 80,000 bytes with a window of 128,000 tokens and 20,000 bytes with 32,000. A result that does not fit is cut, and a note in it tells the model how much it shows and how to get the rest. A result of up to 1,000 bytes is never cut. This keeps room for the last messages after a compaction, so set `contextWindow` to the real size of your model.
- `/compact` compacts the main session right away, whatever its size. It is refused while a run is active.
- The latest message you sent is kept word for word (up to 16,000 bytes), also when it is among the messages that are summarized.
- A summary that is empty, cut off or not shorter than the messages it replaces is not used: a notice says why, and the full history stays. After that, or after a summary request that failed for good, automatic compaction waits for some new messages, or for a switch to another model, before it tries again. `/compact` does not wait.
- The history is replaced with a concise summary (marked with `[Auto-compact summary]` and a line that says it is not a new request) that preserves:
  - Your current goal and sub-tasks
  - Key decisions and reasoning
  - File paths and code changes
  - Pending work and unresolved issues
  - Relevant tool results
- A `Compaction` event is persisted to the session file, allowing resumption with the summarized context
- The TUI displays a notice when compaction occurs

**Configuration** (in `~/.gohome/settings.json` or `.gohome/settings.json`):

```json
{
  "autoCompact": true,
  "autoCompactMode": "percentage",
  "autoCompactPct": 0.80,
  "autoCompactLeftover": 32000,
  "autoCompactPrompt": ""
}
```

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `autoCompact` | `bool` | `true` | Enable automatic compaction. Set `false` to turn it off |
| `autoCompactMode` | `string` | `"percentage"` | Trigger mode: `"percentage"` or `"leftover"`. Any other value stops `gohome` at startup |
| `autoCompactPct` | `float64` | `0.80` | For percentage mode: compaction triggers when used tokens ≥ `contextWindow × autoCompactPct`. Above 0 and below 1, not a percentage such as `80` |
| `autoCompactLeftover` | `int` | `32000` | For leftover mode: compaction triggers when remaining tokens < `autoCompactLeftover` |
| `autoCompactPrompt` | `string` | (built-in) | Custom prompt for the summarization LLM call. Empty uses the default prompt. |

**Modes:**
- **percentage** (default): Compaction triggers when used tokens reach `autoCompactPct` of the context window (e.g., 80% of 128K = 102K tokens used)
- **leftover**: Compaction triggers when remaining tokens fall below `autoCompactLeftover` (e.g., when less than 32K tokens remain)

**Example:** For a 128K context window with percentage mode at 0.80:
- Compaction triggers at ~102K tokens used
- The LLM summarizes the conversation into a much smaller context
- The agent continues with the summarized history

## Settings editor

`/config` opens an editor for the settings files. It edits one file at a time: Tab switches between Global and Project.

- A grey row is not set in this file. It shows the value it inherits and `(global)` or `(default)`. Enter edits it, which adds the key to the file. Del removes the key again.
- Values are checked as you type. An invalid value cannot be accepted.
- Control characters, invisible characters and line breaks in a name or value show as codes such as `\x1b`, `\u200b` or `\n`. Opening such a value and pressing Enter does not change it. If you edit it, the text that you see is saved, with the codes as plain text.
- Model configs have their own screen (Enter on the model row). Add, rename (`n`) and delete (`x`) work there too.
  - A rename also changes `defaultModel` and `autoMode.model` in the same file when they name the model.
  - A save is refused while one of them names a model that you deleted.
  - A change of `wire` removes the keys that the new wire does not use. The save dialog lists them.
  - If you delete the model that the session uses, the session keeps it until you pick another with `/model`.
- A row marked `⟳` applies after a restart: the shell limits, `autoCompact*`, `webSearch`, `autoMode`, `systemPrompt` and `skills`. Everything else applies as soon as you save. This includes the model config that `autoMode.model` names, for example a new API key. If gohome cannot use the new config, auto mode has no classifier, and its calls go to the approval prompt.
- Lists and long text (`headers`, `skills.disabled`, `systemPrompt`, `autoCompactPrompt`) are edited in your editor. Press Ctrl+E, or Enter on the row. Ctrl+E on any other row opens the whole file.
- Ctrl+S saves, or Esc when there are unsaved edits. Both files are checked together first, and the global file alone too, since it is also used in other folders. Nothing is written if they would not load. The global file is written first. If the project file then cannot be written, a notice says so, and the global changes stay.
- A project file that was skipped at startup because of an error stays skipped until a restart, also after you repair it here.
- If another program changed, deleted or created one of the files while the editor was open, nothing is saved and the dialog says so. `r` reads both files again and drops your unsaved changes. The dialog lists them, so note what you want to enter again first. Esc goes back to the editor with your changes, but they cannot be saved until you reload.
- A change in the very short time between this check and the write is not seen.
- In the save dialog, PgUp and PgDn scroll a list of changes that does not fit.

## Setup wizard

The wizard runs at first start (no model configured) and from the "Run setup wizard" row in `/config`. The row is not there when the global file cannot be read: fix the file with Ctrl+E on the Global tab, or restart `gohome` to repair it. The wizard asks for:

- **Model:**
  - wire, base URL, API key source and value, model name, context window, max output tokens
  - OpenAI wire: reasoning effort and `maxTokensField`
  - Anthropic wire: thinking (and a budget in budget mode), reasoning effort and prompt caching
  - the config name (without a `.`, as in the settings editor)
- **Sudo password cache.**
- **Web search:** off, or SearXNG with a base URL.
- **System prompt:** extra instructions, saved as `systemPrompt.append`.
- **Theme:** selection and inline code colours.
- **Denylist** (after saving): if you say yes, the built-in patterns that are missing are added to `~/.gohome/denylist.json`. Your own entries stay. This also turns the patterns on again after `"shell": []`. See [Denylist](APPROVALS.md#denylist).

How it saves:
- Every other setting keeps its current value, or its default.
- When a step has a valid value in your global settings file, the first list item is `Keep current: <value>`. A literal API key is shown as `****` plus its last 4 characters, or as `****` only when it has fewer than 12.
- A literal API key shows as dots while you type or paste it, as in the settings editor. White space and invisible characters in it are dropped.
- The base URL cannot contain white space.
- The wizard writes only the global file. It sets its own keys and keeps every other key, except model fields that the chosen wire does not use, and the whole `webSearch` block when you turn web search off.
- It does not save a file that would fail to load together with your project file.

**A settings file that fails to load:**
- *Interactive start:* if the global `~/.gohome/settings.json` fails to load on its own, or its own `defaultModel` or `autoMode.model` fails the startup checks (an unknown `wire`, `thinking` or `maxTokensField` value, no `wire`, `baseURL` or `modelName`, or a missing entry), and the project file is fine on its own:
  1. gohome copies it to `settings.json.bak-YYYYMMDD-HHMMSS` and opens the wizard in repair mode.
  2. Keep current offers the values from the broken file that are still valid.
  3. On save, the wizard's values are written first. Then every other setting from the broken file that still loads is carried over, one at a time, and a notice lists the ones that were dropped. The model, system prompt and theme apply at once. Other carried-over settings (shell, web search, auto mode, compaction) apply after a restart.
  4. Leaving without saving (Esc on the first step, Cancel on the summary, or Ctrl+C) exits with the original error and keeps the backup.
- *Headless:* `--prompt` exits with the error and a hint to run gohome interactively.
- *Project file:* a project file is never changed. If it fails to load, or makes the startup checks fail while the global file passes them on its own, an interactive start skips it for that run and shows a notice with the error (the global file can still be repaired as above). Fix it with Ctrl+E in `/config` on the Project tab, then restart. Headless runs exit with the error.
