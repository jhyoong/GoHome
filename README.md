# gohome

`gohome` is a lightweight, single-binary coding agent and terminal UI written in Go. The entire stack compiles to a single small binary with no external runtime dependencies.

## Why am I building this

For fun, mostly. Since I made a dumb choice of buying an annual subscription, I might as well use it. I mainly wanted a terminal tool for custom, local LLM endpoints — for both Anthropic and OpenAI-compatible formats. Other alternatives out there are either massive projects or not exactly what I wanted: a simple and lightweight TUI based coding agent with tool-call guardrails with human approval (plus a skip/"yolo" mode) and built-in sequential subagents you can focus into and approve independently. 

---

## Install

### Download a pre-built binary

Pre-built binaries are attached to each [GitHub release](https://github.com/jhyoong/GoHome/releases). Pick the one matching your platform:

| Platform | Binary name |
|---|---|
| Linux x64 | `gohome-linux-amd64` |
| macOS Apple Silicon | `gohome-darwin-arm64` |
| macOS Intel | `gohome-darwin-amd64` |
| Windows x64 | `gohome-windows-amd64.exe` |

#### macOS / Linux

```sh
# Download (replace the URL with the latest release and your platform)
curl -L -o gohome https://github.com/jhyoong/GoHome/releases/download/v1.0.0-dev6/gohome-darwin-arm64

# Make it executable
chmod +x gohome

# Move it somewhere on your PATH
sudo mv gohome /usr/local/bin/

# Verify
gohome --version
```

#### Windows

1. Download `gohome-windows-amd64.exe` from the [latest release](https://github.com/jhyoong/GoHome/releases/latest).
2. Rename it to `gohome.exe` (optional, for convenience).
3. Move it to a directory on your `PATH`, or run it directly.

### Build from source

The source tree lives under `gohome/` at the repo root. Because the module layout places source in a subdirectory named `gohome/`, the binary **must** be built with an explicit `-o` flag; a bare `go build ./gohome/cmd/gohome` would collide with that directory name.

```sh
git clone https://github.com/jhyoong/GoHome
cd GoHome
go build -ldflags "-X main.version=v1.0.0-dev6" -o bin/gohome ./gohome/cmd/gohome
```

> **Windows note:** Do not use `-ldflags "-s -w"` (strip flags) when building for Windows. Stripped binaries score higher on antivirus heuristics.

### Docker

Each release is also on Docker Hub, as an image without a model and as one with a small CPU-only model. This runs gohome in a container with your settings and the current folder:

```sh
docker run -it --rm --init \
  -v "$HOME/.gohome/settings.json:/root/.gohome/settings.json:ro" \
  -v "$PWD:/work" \
  jhyoong/gohome:latest
```

See [docs/DOCKER.md](docs/DOCKER.md) for the image with a model, and for testing changes in a container.

### Run

```sh
./bin/gohome --model <name>
```

### CLI flags

gohome takes flags only. An extra argument prints the usage and exits with code 2.

| Flag | Description |
|---|---|
| `--model <name>` | Select a configured model config by name |
| `--yolo` | Start with all approval prompts disabled. With `--prompt`, shorthand for `--approve=yolo` |
| `--auto` | Start in auto mode: an LLM classifier allows safe tool calls and prompts only for destructive ones. Cannot be combined with `--yolo` or `--prompt` (use `--approve=auto` for headless runs) |
| `--approve <policy>` | Headless approval policy: `deny` (default), `auto`, `ask` or `yolo`. Requires `--prompt`. See [Headless mode](#headless-mode) |
| `--resume` | Resume the most recent session for the current working directory. If the session cannot be loaded, gohome exits with an error. With no sessions yet, it starts a new one. A session with no messages that another gohome has open is skipped |
| `--session <id>` | Resume the session of the current folder (or of `--cwd`) with this ID, or with its file name without `.jsonl`. The ID is also in the `gohome: resuming session <id>` line and the `Resumed: <id>` status. Works in the TUI, with `--prompt` and with `--control`. An unknown ID is an error. Cannot be combined with `--resume`. A session that a background run still uses opens a viewer (see [Background runs](#background-runs)) |
| `--cwd <dir>` | Run as if gohome was started in `<dir>`: it sets the working directory first, before settings, sessions and relative paths are resolved. A missing folder is an error (exit 2) |
| `--prompt <text>` | Run a single prompt headlessly and exit. No `--yolo` needed: calls that are not whitelisted are refused unless `--approve` says otherwise. Use `--prompt -` for interactive JSONL-over-stdin/stdout mode (requires `--verbose`) |
| `--image <path>` | Attach an image to the `--prompt` message. Can be given more than once. Requires `--prompt <text>`; not allowed with `--prompt -` (use the JSONL `images` field). See [Images](#images) |
| `--control` | Run one session for another program, over JSON lines on stdin and stdout. Not on Windows. Takes only `--cwd`, `--session`, `--resume`, `--model`, `--auto` and `--yolo`. See [Control mode](#control-mode) |
| `--list-sessions` | Print the sessions of all folders as JSON lines and exit. Takes only `--cwd` |
| `--show-session <id>` | Print one session of the folder as JSON and exit |
| `--stop-session <id>` | Stop the background run of a session and exit |
| `--delete-session <id>` | Delete a session and exit |
| `--verbose` | Emit all agent events as JSON lines to stdout (for programmatic use with `--prompt -`) |
| `--silent` | With `--prompt`, do not print notices or denied calls to stderr. Errors are still printed. Cannot be used with `--verbose` |
| `--config` | Print merged configuration and exit |
| `--show-system-prompt` | Print the final system prompt, with each section marked default, custom or removed, and exit |
| `--version` | Print version and the git commit it was built from, then exit |

### Auto-Compaction

Auto-compaction automatically summarizes your conversation history when the context window gets full, preventing the agent from hitting token limits during long sessions.

**How it works:**
- Before each request, the agent estimates its size: the token count the server reported for the last request, plus the bytes added since (mostly tool results) divided by 4. Right after a compaction, or on a resumed session, it estimates the whole history as bytes / 4.
- When the estimate passes the configured threshold, it compacts before sending, so one large tool result cannot push the request past the context window. Older messages are sent to the LLM for summarization; the first 2 and the last 4 are kept. The spinner shows `Compacting` while this runs.
- `/compact` compacts the main session right away, whatever its size. It is refused while a run is active.
- The history is replaced with a concise summary (prefixed with `[Auto-compact summary]`) that preserves:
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
| `autoCompactPct` | `float64` | `0.80` | For percentage mode: compaction triggers when used tokens ≥ `contextWindow × autoCompactPct` |
| `autoCompactLeftover` | `int` | `32000` | For leftover mode: compaction triggers when remaining tokens < `autoCompactLeftover` |
| `autoCompactPrompt` | `string` | (built-in) | Custom prompt for the summarization LLM call. Empty uses the default prompt. |

**Modes:**
- **percentage** (default): Compaction triggers when used tokens reach `autoCompactPct` of the context window (e.g., 80% of 128K = 102K tokens used)
- **leftover**: Compaction triggers when remaining tokens fall below `autoCompactLeftover` (e.g., when less than 32K tokens remain)

**Example:** For a 128K context window with percentage mode at 0.80:
- Compaction triggers at ~102K tokens used
- The LLM summarizes the conversation into a much smaller context
- The agent continues with the summarized history

---

## Quickstart

The easy way is to run `gohome` with no settings file. The setup wizard starts and writes `~/.gohome/settings.json` for you (see [Setup wizard](#setup-wizard)). To write the file by hand instead:

### 1. Create `~/.gohome/settings.json`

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

**Model config fields:**

| Field | Default | Description |
|---|---|---|
| `wire` | — | Wire protocol: `"anthropic"` or `"openai"` |
| `baseURL` | — | Base URL of the LLM endpoint |
| `apiKey` | — | Literal API key (use `apiKeyEnv` instead to avoid storing secrets). Takes precedence over `apiKeyEnv` |
| `apiKeyEnv` | — | Environment variable name whose value is used as the API key. If the variable is unset or empty, `gohome` stops at startup (and `/model` refuses the config), since that is most likely a typo or a missing `export`. With neither `apiKey` nor `apiKeyEnv` set, no key is used and no auth header (`X-API-Key` or `Authorization`) is sent |
| `modelName` | — | Model name sent to the LLM provider |
| `contextWindow` | (required) | Context window size in tokens. Used for the usage display and to decide when auto-compaction runs. A model config without it stops `gohome` at startup. gohome is designed and tested for 128k tokens or more (ADR-025); a smaller window is accepted, but compaction runs often and some features may not fit |
| `maxTokens` | `16384` | Max output tokens per LLM turn |
| `maxTokensField` | `"max_tokens"` | OpenAI wire only: the request field that carries the output limit, `"max_tokens"` or `"max_completion_tokens"` (needed by newer OpenAI models). Any other value is a config error. Ignored on the Anthropic wire |
| `promptCache` | `false` | Anthropic wire only: turn on prompt caching. gohome marks the system prompt (which also caches the tools) and the last message with `cache_control`, so each turn reads the previous turn's prefix at a lower cost. Prompts shorter than the model's minimum cacheable length (512 to 4096 tokens, depending on the model) are not cached. Cache reads and writes show in the turn stats and in `/tokens`. Ignored on the OpenAI wire |
| `thinking` | — | Thinking mode (Anthropic wire; on the OpenAI wire only `"off"` has an effect, and only with `chatTemplateEnableThinking`): `"off"` sends no thinking parameter, `"adaptive"` sends `{"type":"adaptive","display":"summarized"}`, `"budget"` sends `{"type":"enabled","budget_tokens":N}`. When unset: `"budget"` if `thinkingBudget > 0`, otherwise `"adaptive"` |
| `thinkingBudget` | `10240` | Thinking token budget, used only in `"budget"` mode. Must be at least 1024 and below `maxTokens`; gohome refuses the config at startup or on `/model` otherwise |
| `chatTemplateEnableThinking` | `false` | OpenAI wire only. When `true` and thinking is `"off"`, the request also sends `"chat_template_kwargs": {"enable_thinking": false}`. Local servers such as llama.cpp and vLLM pass this to the chat template, which turns thinking off for models like Qwen3. It also applies to the auto mode classifier, which always asks for thinking off. Off by default, because other endpoints may reject the unknown field. Setting it on an Anthropic wire model config stops `gohome` at startup |
| `reasoningEffort` | — | Reasoning effort level, passed through as-is: `reasoning_effort` on the OpenAI wire, `output_config.effort` on the Anthropic wire (e.g. `"low"`, `"medium"`, `"high"`). Omitted when unset |
| `headers` | — | Custom HTTP headers added to every request to this endpoint. Map of header name to value |
| `retry` | — | Retry settings for this model only. Same fields as the top-level [`retry`](#retry-settings) block. Fields set here override the top-level values; unset fields (or `0`, `""`) use the top-level values |
| `headerTimeoutMs` | `300000` (5 min) | Longest wait in milliseconds for the response headers after a request is sent. `0` or unset uses the default; a negative value stops `gohome` at startup. A header timeout is never retried, because the server may still be working on the prompt and a retry would send it again. Raise it for slow local servers that send no headers until the prompt is processed. See [Timeouts](#timeouts) |
| `idleTimeoutMs` | `300000` (5 min) | Longest gap in milliseconds between bytes of a streamed response, including the wait for the first byte after the headers. `0` or unset uses the default; a negative value stops `gohome` at startup. An idle timeout is never retried. See [Timeouts](#timeouts) |

**Top-level fields:**

| Field | Default | Description |
|---|---|---|
| `defaultModel` | — | Name of the model config used when `--model` is not passed |
| `systemPrompt` | — | Object that changes sections of the built-in system prompt (see below) |
| `shellTimeoutMs` | `120000` | Default shell command timeout in milliseconds |
| `maxShellTimeoutMs` | `600000` | Maximum shell command timeout in milliseconds |
| `shellAllowCdOutsideProject` | `false` | The folder a shell call ends in carries over to the next call. By default this only happens inside the project folder; a call that ends outside resets the next call to the project folder. Set to `true` to let it carry over anywhere |
| `contextWarnPct` | `0.80` | Context window usage ratio at which a warning is shown (must be < `contextCritPct`) |
| `contextCritPct` | `0.95` | Context window usage ratio at which a critical warning is shown (must be > `contextWarnPct` and <= 1.0) |
| `renderThrottleMs` | `16` | Minimum interval in milliseconds between TUI redraws during token streaming. `0` uses the default (16 ms); a negative value redraws on every token. Higher values reduce CPU use and terminal flicker |
| `cacheSudoPassword` | `false` | Keep the sudo password in memory after the first entry and reuse it until `gohome` exits. See [Sudo commands](#sudo-commands) |

**`systemPrompt` fields** (all optional):

The system prompt is built from these sections, in this order: `identity`, `tools`, `style`, `environment`, `skills`, `append`. Sections are separated by a blank line. The `skills` section lists the skills found at startup and has no field here; see [Skills](#skills).

| Field | Default | Description |
|---|---|---|
| `identity` | "You are gohome, an AI coding assistant..." | Who the agent is. A subagent `system_prompt` from the model replaces only this section |
| `tools` | Notes on the tools and on subagents running one at a time | Tool usage notes |
| `style` | "Be concise and precise. Ask for clarification when requirements are ambiguous." | How the agent answers |
| `environment` | `true` | `false` removes the generated block with the working directory, platform and shell |
| `append` | — | Text added after all other sections. Use this to add instructions without changing any default |

A field you leave out keeps its default. A text field set to `""` removes that section. A project file overrides only the fields it sets. The old plain-string form (`"systemPrompt": "..."`) is an error. Run `gohome --show-system-prompt` or `/systemprompt` to see the result.

<a id="retry-settings"></a>**Retry settings (`retry`):**

Sets how a failed LLM request is retried. A model config can have its own `retry` block; the fields it sets override these. A bad value stops `gohome` at startup.

| Field | Default | Accepted values | Description |
|---|---|---|---|
| `mode` | `"exponential"` | `"fixed"`, `"exponential"` | `"fixed"` waits `baseMs` before every retry. `"exponential"` waits `baseMs`, then doubles the wait each retry, up to `maxDelayMs` |
| `maxRetries` | `3` | `-1`, `0`, or a positive number | Retries after the first attempt. `-1` retries until the request works or you cancel it (Esc or Ctrl+C). `0` turns retries off |
| `baseMs` | `250` | `1` or more | The first wait in milliseconds, and every wait in fixed mode |
| `maxDelayMs` | `30000` | `1` or more, and not less than `baseMs` in exponential mode | The longest wait in exponential mode. Ignored in fixed mode |

An unset field, or `0` for `baseMs` and `maxDelayMs`, uses the default. Each wait gets a random 0-50% extra (capped at `maxDelayMs` in exponential mode) so that clients do not retry in step. A `Retry-After` header from the server (capped at 60 s) replaces the wait.

Retried failures: connection errors, HTTP 408, 409, 429 and 5xx responses, and these failures inside the stream before any content arrives, on both wires: an overloaded or other transient server error (Anthropic `overloaded_error`, `api_error` and `rate_limit_error`; on the OpenAI wire an error chunk with type `server_error`, `overloaded_error` or `rate_limit_error`, or a code that is 408, 409, 429 or 5xx, or `rate_limit_exceeded`), and a stream that ends before the response is complete, including a body cut off when the server goes away. This applies to every LLM request: replies, compaction and the auto mode classifier. HTTP retries and stream retries of one request share the `maxRetries` count. Other 4xx responses fail at once. A header timeout and an idle timeout are never retried (see [Timeouts](#timeouts)). Each retry of a reply or a compaction shows a notice in the timeline, for example `Retry 2/3 in 500ms: http 503: ...` (or `Retry 7 in 30s: ...` with no limit).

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

<a id="timeouts"></a>**Timeouts:**

Each model config has two timeouts. There is no limit on the total time of a request, because a long answer can stream for many minutes.

- `headerTimeoutMs`: the wait for response headers after the request is sent. When it runs out, the turn fails with `response header timeout: the endpoint sent no response headers within 5m0s (it may be slow or still busy); raise headerTimeoutMs in the model config`.
- `idleTimeoutMs`: the longest gap between bytes of the streamed response. When it runs out, the turn fails with `stream idle timeout: no data received for 5m0s; raise idleTimeoutMs in the model config`.

Neither timeout is retried: the server may still be working on the prompt, and a retry would send the whole prompt again. Some servers send the headers only after the whole prompt is processed; others send them at once and then send nothing until the first token. For a slow local server, raise the timeout that matches how it behaves, or both:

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

**Web search settings (`webSearch`):**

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

**Auto mode settings (`autoMode`):**

Optional. Used only by auto mode (`--auto` or `/auto`). A project block overrides only the fields it sets.

| Field | Default | Description |
|---|---|---|
| `model` | — | Name of a `modelConfig` entry for the auto mode classifier. When unset, the classifier uses the active main model and follows `/model` switches. An unknown name, or an `apiKeyEnv` naming an unset variable, stops `gohome` at startup |
| `maxClassifierRetries` | `1` | Retries for a classifier request: `0` or more. It replaces `maxRetries` of the classifier model's retry settings; the other retry fields still apply. `-1` is not accepted, because an endless retry would hold up every approval prompt. A failed classifier call sends the tool call to the approval prompt |
| `maxTokens` | `512` | Output token limit of a classifier request. `0` or unset uses the default; a negative value stops `gohome` at startup. Raise it for a reasoning model that spends tokens thinking before it answers, or set `chatTemplateEnableThinking` on the classifier model config |
| `timeoutMs` | `30000` (30 s) | Time limit in milliseconds for one classifier call, retries included. `0` or unset uses the default; a negative value stops `gohome` at startup. When it runs out, the tool call goes to the approval prompt |

**Theme settings (`theme`):**

Optional. Sets TUI background colours. Each key in a project block overrides the same key in the global block. Changes need a restart.

| Field | Default | Description |
|---|---|---|
| `selection` | `navy` | Background of the selected timeline entry, selected list rows, the selected option of a prompt and the open tab when the tabs are on one line |
| `inlineCodeHighlights` | `gray` | Background of `inline code` in replies. The text colour does not change |

Each value is a preset name or a hex code (`#rgb` or `#rrggbb`). Presets: `navy` (#00005f), `slate` (#303a4a), `teal` (#1f3a3a), `plum` (#3a2440), `olive` (#33361f), `gray` (#262626). Names are not case-sensitive. An invalid value uses the default and shows a notice in the timeline. On terminals without truecolor, the nearest 256 colour is used.

### 2. Run

```sh
export GOHOME_API_KEY=<your-key>
./bin/gohome --model local-anthropic
```

Project-level settings live in `./.gohome/settings.json` and are merged on top of global settings at startup. A project file overrides only the keys it sets. A key set to `0`, `""` or `false` still overrides the global value (a `0` or `""` then means the built-in default); a `null` value counts as not set. Objects are merged field by field: a project `modelConfig` entry with only `baseURL` keeps the other fields of the global entry with the same name, and the same applies to `webSearch`, `autoMode`, `theme`, `skills` and `headers`. The same applies to `retry`, both top-level and inside a model config. Lists are replaced, not merged.

If `contextWarnPct` >= `contextCritPct`, or either value is outside the (0, 1] range, both are silently reset to their defaults (0.80 and 0.95).

### Settings editor

`/config` opens an editor for the settings files. It edits one file at a time: Tab switches between Global and Project.

- A grey row is not set in this file. It shows the value it inherits and `(global)` or `(default)`. Enter edits it, which adds the key to the file. Del removes the key again.
- Values are checked as you type. An invalid value cannot be accepted.
- Model configs have their own screen (Enter on the model row). Add, rename (`n`) and delete (`x`) work there too.
- A row marked `⟳` applies after a restart: the shell limits, `autoCompact*`, `webSearch`, `autoMode`, `systemPrompt` and `skills`. Everything else applies as soon as you save.
- Lists and long text (`headers`, `skills.disabled`, `systemPrompt`, `autoCompactPrompt`) are edited in your editor. Press Ctrl+E, or Enter on the row. Ctrl+E on any other row opens the whole file.
- Ctrl+S saves, or Esc when there are unsaved edits. Both files are checked together first, and the global file alone too, since it is also used in other folders. Nothing is written if they would not load.

### Setup wizard

The wizard runs at first start (no model configured) and from the "Run setup wizard" row in `/config`. It asks for:

- **Model:**
  - wire, base URL, API key source and value, model name, context window, max output tokens
  - OpenAI wire: reasoning effort and `maxTokensField`
  - Anthropic wire: thinking (and a budget in budget mode), reasoning effort and prompt caching
  - the config name
- **Sudo password cache.**
- **Web search:** off, or SearXNG with a base URL.
- **System prompt:** extra instructions, saved as `systemPrompt.append`.
- **Theme:** selection and inline code colours.

How it saves:
- Every other setting keeps its current value, or its default.
- When a step has a valid value in your global settings file, the first list item is `Keep current: <value>`. A literal API key is shown as `****` plus its last 4 characters.
- The wizard writes only the global file. It sets its own keys and keeps every other key.
- It does not save a file that would fail to load together with your project file.

**A settings file that fails to load:**
- *Interactive start:* if the global `~/.gohome/settings.json` fails to load on its own, or its own `defaultModel` fails the startup checks (an unknown `thinking` or `maxTokensField` value, or a missing entry), and the project file is fine on its own:
  1. gohome copies it to `settings.json.bak-YYYYMMDD-HHMMSS` and opens the wizard in repair mode.
  2. Keep current offers the values from the broken file that are still valid.
  3. On save, the wizard's values are written first. Then every other setting from the broken file that still loads is carried over, one at a time, and a notice lists the ones that were dropped. The model, system prompt and theme apply at once. Other carried-over settings (shell, web search, auto mode, compaction) apply after a restart.
  4. Leaving without saving (Esc on the first step, Cancel on the summary, or Ctrl+C) exits with the original error and keeps the backup.
- *Headless:* `--prompt` exits with the error and a hint to run gohome interactively.
- *Project file:* a project file is never changed. If it fails to load, or makes the startup checks fail while the global file passes them on its own, an interactive start skips it for that run and shows a notice with the error (the global file can still be repaired as above). Fix it with Ctrl+E in `/config` on the Project tab, then restart. Headless runs exit with the error.

---

## Keybindings

| Key | Action |
|---|---|
| `Enter` | Submit input. With an empty editor: on a subagent line, open that subagent's view; on another entry, expand or collapse it |
| `Left` | With an empty editor, in a subagent view: go back to the main view |
| `Up` / `Down` | Move the cursor through timeline entries when input is empty |
| `Shift+Enter` or `Alt+Enter` | Insert newline. Shift+Enter needs a terminal that reports it (iTerm2, Ghostty, WezTerm, kitty; Windows Terminal not yet confirmed) |
| `Esc` `Esc` | Cancel the current run (a single `Esc` shows "Press Esc again to cancel"). `Esc` only cancels; it does not leave a subagent view. If no tool ran yet, the cancel undoes the send: your message leaves the chat and the session file and is back in the editor. Otherwise the text streamed before the cancel stays in the history, followed by `[Cancelled by the user]`, so the model answers only your next message. `Ctrl+C` and `/cancel` do the same |
| `Esc` (once, during a run) | Put unsent messages (`Pending:` and `Queued:`) back in the editor. The next `Esc` counts as the first press of a cancel |
| `Ctrl+C` (once) | Cancel current LLM turn or close approval prompt. At the prompt of a parked call: leave it parked and quit (see [Background runs](#background-runs)) |
| `Ctrl+C` (twice) | Quit |
| `Ctrl+G` | Open current input in external editor (`$VISUAL`, then `$EDITOR`, then `vi`; `notepad` on Windows, the same lookup as `/config`). Arguments in the value are split on spaces, unless the whole value is a program path |
| `Ctrl+A` / `Ctrl+E` | Move to start / end of the input line |
| `Ctrl+P` / `Ctrl+N` | Previous / next submitted prompt (saves and restores the draft) |
| `Ctrl+H` | Open help overlay |
| `Ctrl+Z` | While a run is active: open the menu to send the session to the background (same as `/background`) |
| `Ctrl+Right` / `Ctrl+Shift+Right` | Focus next session (main, then subagents). On macOS use `Ctrl+Shift+Right`: macOS keeps `Ctrl+Right` for switching Spaces |
| `Ctrl+Left` / `Ctrl+Shift+Left` | Focus previous session |
| `Shift+Tab` | Toggle AUTO mode (same as `/auto`) |
| `Ctrl+D` | Pop last queued pending message (in the `/resume` browser: delete the selected session) |
| `PgUp` / `PgDn` | Scroll viewport |
| `@` | Trigger file search popup (type a query after `@`) |
| `/` | Open slash command with inline autocomplete |
| `Tab` | Confirm file search selection |
| `v` | Show the full command or change in an approval prompt, or less of it |
| `1`–`5` | Pick option in approval prompt |
| `↑` / `↓`, `←` / `→` | Move between the options of an approval prompt; left and right switch between Allow and Deny when they are side by side |
| `e` | Edit suggested shell pattern in approval prompt |
| `Esc` | Deny and stop / close overlay / dismiss file search |
| `Ctrl+Y` | Copy selected timeline entry to clipboard (when cursor is active) |
| `Ctrl+V` / `Alt+V` | Paste an image or copied files from the clipboard as a path. Windows Terminal uses Ctrl+V itself, so use Alt+V there |

### Timeline cursor

When the input editor is empty, `Up` and `Down` arrow keys move a `>` cursor through the conversation timeline. The cursor highlights the selected entry. Press `Enter` on a tool or thinking entry to expand or collapse its details. Thinking blocks are expanded by default, so reasoning content is visible as it streams in.

### Spinner

The spinner line shows what the agent is doing, with the elapsed time: `Sending`, `Thinking`, `Generating` (with the time to the first token), `Running <tool>: <arg>`, `Retrying (n/max) in <t>`, `Sending (retry n/max)`, `Compacting`, and `Subagent i/n: <task>`. There is no live token estimate. Token counts in the status bar, `/tokens` and warnings include cache read and write tokens.

### Long tool output

The timeline keeps at most 64 KiB of each tool's output for display: the first and last 32 KiB, with a line saying how many bytes were left out. This also applies to resumed sessions. The cap is for display only: the agent history is not changed.

### Mouse and text selection

Mouse capture stays on, so the wheel always scrolls the chat. To select text, hold a modifier key while you drag:

| Terminal | Hold |
|---|---|
| iTerm2 | `Option` |
| macOS Terminal.app | `Fn` |
| VS Code terminal on macOS | `Option`, after you set `terminal.integrated.macOptionClickForcesSelection` to `true` |
| Other terminals (Ghostty, WezTerm, Alacritty, kitty, Windows Terminal, VS Code on Windows, Linux terminals) | `Shift` |

The status bar shows the right hint when you click. To turn capture off, run `/mouse`; it stays off until you run `/mouse` again. Then text selection is native but the wheel no longer scrolls the chat.

---

## Slash commands

| Command | Status |
|---|---|
| `/yolo` | Toggles yolo mode (skip all approval prompts). Turning it on turns auto off |
| `/auto` | Toggles auto mode (an LLM classifier approves safe tool calls). Turning it on turns yolo off |
| `/tokens` | Opens token usage detail overlay |
| `/systemprompt` | Shows the system prompt sent to the model, with each section marked default, custom or removed |
| `/skills` | Lists the skills found, where each came from, whether it is listed, left out or disabled, and the scan warnings. See [Skills](#skills) |
| `/<skill-name> [text]` | Loads that skill into the message. See [Skills](#skills) |
| `/compact` | Summarize older messages now (only when no run is active) |
| `/quit` | Exits the process |
| `/background` | While a run is active: choose how approvals are handled, then send the session to the background. gohome keeps running in the terminal without a screen; the shell prompt does not come back |
| `/cancel` | Cancels the current run. Pending and queued messages go back into the editor |
| `/new` | Starts a new session. Refused while a run is active |
| `/resume [filter]` | Opens a session browser to resume a previous session. Refused while a run is active. The argument pre-fills the filter. Type to filter, `Enter` resumes, `Ctrl+D` then `y` (or `Ctrl+D` again) deletes the selected session and its image folder. The active session cannot be deleted |
| `/model <name>` | Switches the active model config (rebuilds the LLM client). Without arguments, opens a selector listing all configured model configs |
| `/mouse` | Turns mouse capture on or off. Off gives native text selection but no wheel scrolling |
| `/clear-queue` | Clears all pending queued messages |
| `/config` | Opens the settings editor for the global and project files. Saved settings apply at once, except those marked `⟳` (see Settings editor) |
| `/help` | Opens the help overlay (same as `Ctrl+H`) |

---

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

---

## Guardrails and approval

Before every tool call, `gohome` checks the whitelist. If no rule covers the call, it pauses and shows an approval prompt. The title says what is asked, which subagent asks, and how many more prompts wait. An `edit` shows the diff and a `write` the new content, 8 lines at first; `v` shows all of it. Control characters show as text, with a warning. In a window that is too low for the command and the options, the prompt says so and takes no answer but `Esc` and `Ctrl+C`. There are five options:

- **1 Allow once** — permit this call only.
- **2 Allow always** — write an auto-approve rule to `./.gohome/whitelist.json`. The prompt always shows the whole rule.
- **3 Deny and stop the run** — block the call and end the run. Later calls of the same message are skipped without a prompt. The model sees the denial with your next message. `Esc` does the same.
- **4 Deny and tell it what to do instead** — block the call and send the model a message you type.
- **5 Deny and let it try another way** — block the call and tell the model this was a user decision, so it should try a different approach. The run continues.

If you typed or pasted something less than one second before a prompt opens, the prompt ignores keys (except `Ctrl+C`) for its first second, so that text meant for the editor cannot answer it. The status line says when a key was ignored.

Inside a subagent, option 3 is **Deny and stop the subagent** and ends only that subagent. The parent gets the subagent's last reply and carries on.

The suggested pattern for **Allow always** is the exact full command (ending in `$`) for `sudo` commands, interpreters, wrappers, destructive commands, `python` without `-m`, and one-word commands. Otherwise it is the first two words, for example `^git status`. Leading `NAME=value` words are kept in front, for example `^GOFLAGS=-x go test`. For `npm`, `pnpm` and `yarn run <script>`, and for `python -m <module>`, it is three words. No pattern is suggested when the command has a shell operator or a control character, or when the suggested rule would be refused. You can edit the pattern with `e`.

`write` and `edit` calls to a file under `~/.gohome`, `./.gohome`, `~/.agents/skills` or `./.agents/skills` (symlinks are resolved) always prompt, even when `write` or `edit` is whitelisted. There is no **Allow always** for them, so the model cannot change its own whitelist, settings or skills. In headless mode they are refused, unless `--approve=ask` passes them to the caller.

`/yolo` skips all approval prompts without writing whitelist entries. For `sudo` commands, yolo still opens the password dialog (password only, no approval menu). Writes to gohome config files and skill folders still prompt in yolo mode.

`/auto`, `Shift+Tab` or `--auto` sends each tool call that is not denylisted or whitelisted to a classifier: one extra LLM request that answers "safe" or "dangerous". Safe calls run with no prompt. Dangerous calls show the normal approval prompt with a `Classifier:` line below the command giving the reason. These prompts offer no suggested "Allow always" pattern, because a broad pattern such as `rm*` would skip the classifier for every matching call; press `e` to type one. The verdict is matched without regard to case or surrounding spaces, so `"Safe"` counts as safe. If you turn auto mode off while a classifier call is running, its verdict is ignored and the call goes to the normal approval prompt. If you turn on yolo instead, the call runs without a prompt. If the classifier fails (error, timeout, or a reply it cannot read), the call goes to the prompt with a `Classifier failed:` line; it is never allowed by default. The line names the classifier model as `<config name> (<server model>)`, for example `local-openai (Studio-General)`. A timeout names `autoMode.timeoutMs`; other failures say how long the classifier ran. `read` and `subagent` skip the classifier, and `skill` is always allowed in every mode. `web_search` and `web_fetch` go to the classifier, because a query or URL can carry data out of the machine. Auto and yolo cannot both be on. The classifier uses the active model unless `autoMode.model` is set (see the `autoMode` settings under [Quickstart](#1-create-gohomesettingsjson)). Classifier tokens are not counted in `/tokens`. In headless mode, use `--approve=auto` instead of `--auto`.

### Questions from the model

The model can ask you 1 to 4 questions during a run with the `question` tool, and continues with your answers. The questions show in place of the editor, in whichever view you are in. A question from a subagent starts with its session ID.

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

Questions need no approval, and `/yolo` and auto mode do not answer them. For a question in a background run, see [Background runs](#background-runs). Answers are saved in the session file, so do not type secrets.

### Whitelist file format

`whitelist.json` has three lists. The global and project files are merged.

```json
{
  "tools": ["read"],
  "shell": ["^git status$", "^ls"],
  "webFetchHosts": ["docs.python.org", "*.github.com"]
}
```

- `tools` lists tool names that are always allowed (`read`, `write`, `edit`, `subagent`, `web_search`, `web_fetch`). For example, `{"tools": ["web_search"]}` allows web searches without a prompt. `"web_fetch"` here allows every URL; use `webFetchHosts` to allow only some hosts. The shell tool is checked through `shell` instead.
- `webFetchHosts` lists hosts that `web_fetch` may fetch from without a prompt. A rule is an exact host (`docs.python.org`) or `*.` and a domain (`*.github.com`), which matches every subdomain but not the domain itself. Case, the port and a trailing dot are ignored. Rules with a scheme, path or port, and wildcards as broad as `*.com`, are refused. For a `web_fetch` call, **Allow always** saves the URL's host; press `e` to change it, or clear it to allow every URL. Only the requested URL is checked: if an allowed host redirects to another host, the redirect is followed without a prompt.
- `shell` lists regexes matched against the shell command. A leading `^` is added when missing. A match must be followed by a space or the end of the command, so `^ls` allows `ls -la` but not `lsof`. Commands that contain `;`, `&`, `|`, `<`, `>`, a backtick, `$(` or a newline are never auto-approved. Invalid regexes are skipped with a log warning.

Some rules are refused, because they would let the model run any code:

- A rule that starts with an interpreter (`bash`, `sh`, `zsh`, `dash`, `ksh`, `fish`, `pwsh`, `powershell`, `cmd`, `python`, `python3`, `node`, `deno`, `bun`, `perl`, `ruby`, `php`, `lua`, `awk`, `gawk`, `mawk`, `osascript`, `Rscript`, `julia`, `tclsh`, `wish`) must name a script or module as a fixed word, for example `^python -m pytest` or `^bash scripts/test.sh`. Only `python -m` may come before it; any other flag before it is refused. If the script word is a partial regex, the rest of the rule can have no repeats and at most 2 single-character wildcards. An allowed interpreter rule still lets the interpreter run code from its arguments. The TUI warns about this only for a pattern you edit in the **Allow always** editor (`e`); for a rule loaded from a whitelist file, the warning goes only to the log file in `~/.gohome/logs/`.
- A rule that starts with a wrapper (`env`, `xargs`, `nice`, `nohup`, `timeout`, `exec`, `eval`, `command`, `busybox`, `time`, `stdbuf`, `ionice`, `setsid`, `chrt`, `taskset`, `doas`, `sudo`) must name the wrapped command, which is checked the same way. So `^sudo` is refused, but `^sudo apt` is allowed. `eval` is always refused. An allowed wrapper rule gets the same warning, in the same places.
- A rule whose command word is a regex is refused if it could match an interpreter or wrapper name. Split `^(git|go) test` into `^git test` and `^go test`.
- Leading `NAME=value` words (also `NAME+=value`, `NAME[i]=value` and `NAME[i]+=value`) work like `env`: the word after them is checked as the command. So `^FOO=1 bash` is refused, `^GOFLAGS=-x go test` is allowed, and a rule of only `NAME=value` words (such as `^FOO=1`) is refused. A command that starts with a `NAME=value` word is only auto-approved by a rule that starts with the same text up to the `=` (for example `FOO=` or `FOO+=`), so `^ls.*` does not allow `ls=1 bash -c 'id'`.

A refused rule is skipped when the whitelist loads. The TUI shows a notice, and headless mode prints a `gohome: ...` line on stderr.

Even with a matching rule, a command is never auto-approved when it is a `find` with `-exec`, `-execdir`, `-ok`, `-okdir`, `-delete`, `-fprint`, `-fprint0`, `-fprintf` or `-fls`, or a `git` command with `-c`, `--config-env`, `--exec-path`, `-p` or `--paginate` before the subcommand, or after it with a flag that writes a file or runs a program: `--output`, `--output-directory`, `--exec`, `--upload-pack`, `--receive-pack`, `--ext-diff`, `--textconv`, `--open-files-in-pager` (also shortened, as git allows), `-O`, or the short form of one of them (`-o` for `format-patch` and `archive`, `-u` for `clone`, `-x` for `rebase`). This also applies when the `find` or `git` comes after leading `NAME=value` words or a wrapper, for example `nice -n 5 find` or `timeout 60 git`. Quotes and backslashes are ignored when checking. A command that contains `$'...'`, a `${`, an unbalanced quote, or a `{`, `[`, `*` or `?` outside quotes (and not escaped with a backslash) is never auto-approved and gets no suggested pattern, because bash expands braces, globs and subscripts in ways that can hide flags. On Windows, a command that contains `(` is never auto-approved.

### Denylist

The shell denylist blocks dangerous commands (for example `rm -rf /` and `mkfs`) even in yolo mode. It is a safety net, not a sandbox: it catches common mistakes, not every way to write a harmful command. It only checks the shell tool. Runs of spaces and tabs are squeezed to one space before matching. Entries are plain substrings, or regexes with a `regex:` prefix. Existing `denylist.json` files keep working as written; only new setups get the current built-in patterns.

The denylist lives in `~/.gohome/denylist.json` and `./.gohome/denylist.json`, with the format `{"shell": ["rm -rf /", "regex:^mkfs"]}`. A global file replaces the built-in patterns. Without a global file, the built-in patterns are used. A project file adds its entries to these and never removes any.

### Sudo commands

When a shell command uses `sudo`, the approval menu works as normal. After you choose **Allow once** or **Allow always**, a password prompt opens. Every key goes to the password field. Enter runs the command, Esc goes back to the menu, and Ctrl+C denies. The mouse wheel scrolls the chat; to select text, hold the modifier key for your terminal (see [Mouse and text selection](#mouse-and-text-selection)).

Sudo commands allowed by the whitelist (for example after **Allow always**) skip the menu but still open the password dialog; there, Esc denies the command. Shell commands run without a terminal, so programs that prompt on the terminal (for example sudo without a password, or an ssh password prompt) fail instead of taking over the screen.

When you enter a password, `gohome` first checks it with `sudo -v` in the same shell, then runs the command exactly as written. The password goes to sudo on a separate file descriptor, never on stdin, so commands such as `sudo -n ...` and `echo x | sudo tee file` work. If the check fails, the command does not run; the output shows sudo's own error (for example "Sorry, try again.") followed by `gohome: sudo pre-authentication failed, command not run`.

Limits: sudo started by another program (`bash -c "sudo ..."`, `xargs sudo`, `find -exec sudo`) or inside a subshell (`( ... )`, backticks, or `$(...)` with more than one command), or behind `time` when `/bin/sh` has no `time` keyword (for example dash), may not see the checked password and can fail. A sudoers setting of `timestamp_timeout=0` turns off this check entirely. Detection is text-based, so `sudo` at the start of a line inside a heredoc or a multi-line string, or after `(` in a quoted string, also opens the password dialog.

By default the password is asked for on every sudo command, including whitelisted ones. To reuse it until `gohome` exits, set this in `settings.json` (or choose **Yes** in the setup wizard):

```json
{ "cacheSudoPassword": true }
```

The password is kept in memory only. If sudo rejects a cached password ("Sorry, try again"), the cache is cleared and the next sudo command asks again. Detection relies on sudo's standard messages; if several sudo commands run at once, a late rejection can also clear a newer correct password, which only costs one extra prompt.

---

## Headless mode

`--prompt <text>` runs one prompt and exits. `--prompt -` reads JSONL messages from stdin and writes events to stdout (it needs `--verbose`). The approval policy decides what happens to a tool call that is not whitelisted:

| Policy | Behavior |
|---|---|
| `deny` (default) | The call is refused |
| `auto` | The auto mode classifier decides. Unsafe calls and classifier failures are refused |
| `ask` | JSONL mode only (`--prompt -`). gohome asks the caller for each call |
| `yolo` | Every call is allowed. `--yolo` is shorthand for this |

**Images.** `--image <path>` and the JSONL `images` field attach images. An image path written in the prompt text is attached too, as in the TUI. See [Images](#images).

The denylist applies in every policy. `--yolo` with a different `--approve` value is an error. A refused call returns a tool error that tells the model to try another approach, and the run continues.

`--prompt` with `--resume` or `--session` takes the session lock like the TUI. It refuses a session that another gohome holds, and a session that is parked at a tool call, with exit code 1. Headless mode never parks. See [Background runs](#background-runs).

**Ask protocol.** gohome writes one line to stdout:

```json
{"type":"approval_request","id":"<tool use id>","session_id":"...","tool":"shell","summary":"...","input":{},"needs_sudo_password":false,"password_only":false,"auto_reason":"","auto_error":"","dir":""}
```

`auto_reason` is the classifier's reason when it flagged the call. `auto_error` says why auto mode could not judge the call (the classifier failed or none is configured). Both are empty otherwise.

`dir` is the shell folder when it is not the project folder, and empty otherwise. Shell commands and relative paths in the call use it.

The caller answers on stdin with a line that has the same `id`:

```json
{"type":"approval_response","id":"<tool use id>","decision":"allow"}
```

`decision` is `allow`, `deny` (refuse the call and continue) or `deny_stop` (refuse the call and end the run). Inside a subagent, `deny_stop` ends only that subagent; the parent gets the result and continues. For a sudo command, an `allow` response can carry `"sudo_password"`. `user_message` lines sent while a request is open are queued, and `exit` ends the run. There is no "allow always" in headless mode.

**Questions.** With `ask`, the model also has the `question` tool. gohome writes one line, and waits:

```json
{"type":"question_request","id":"<tool use id>","session_id":"...","questions":[{"label":"Database","question":"Which database?","options":[{"label":"SQLite","description":"Single file"}],"multiple":false}]}
```

The caller answers with one entry per question, in the same order:

```json
{"type":"question_response","id":"<tool use id>","answers":[{"selected":["SQLite"],"text":""}]}
```

`selected` holds option labels and `text` a typed answer. Use one of them, or several labels and text when `multiple` is true. Leave both empty for no answer. An answer that does not fit gets a `warning` line, and gohome keeps waiting. `"decision":"deny_stop"` instead of `answers` ends the run. The other policies do not have the `question` tool.

**Sudo.** Set `GOHOME_SUDO_PASSWORD` to let sudo commands run. gohome reads it at startup and removes it from its own environment, so child processes do not inherit it. Without it, sudo calls are refused (in `ask` mode the caller is asked for the password). The TUI ignores this variable.

**Warning:** removing the variable does not hide the value. Any process of the same user, including shell commands the model runs, can read it from gohome's process environment (for example `ps eww -p <pid>` on macOS or `/proc/<pid>/environ` on Linux), and from the calling process if that process exported it. Safer options: add `NOPASSWD` sudoers rules for only the commands the run needs, or use `--approve=ask` and let the caller supply the password.

**Refused calls.** A call refused by policy (the denylist, the `deny` and `auto` policies, a missing sudo password, or a write to `.gohome` or a skill folder) is reported. Plain-text mode prints `gohome: denied <tool>: <summary>` on stderr. JSONL mode emits an event with `"kind":"tool_refused"`. In `ask` mode, the caller's own deny answers are not counted.

**Notices.** Plain-text mode also prints each notice on stderr, for example `gohome: Retry 2/3 in 4s: <error>` or a compaction failure, so a long retry loop does not look like a hang. Notices from a subagent start with `gohome: subagent <id>:`. JSONL mode emits them as events with `"kind":"notice"`. `--silent` turns off both the notice and denied lines; errors are still printed.

**Exit codes:**

| Code | Meaning |
|---|---|
| `0` | Finished with no errors and no refused calls |
| `1` | An error. JSONL mode does not stop at an agent error: it emits an error event and keeps reading stdin, then exits `1` |
| `2` | Bad flags |
| `3` | Finished, but at least one call was refused by policy |
| `130` | Interrupted |

If a run has both an error and a refused call, the exit code is `1`.

---

## Control mode

`gohome --control` is for another program that runs a full session without the TUI, on Linux and macOS. It reads JSON lines on stdin all the time, so the program can send messages, steer and cancel a run, change the approval mode, and answer approvals and questions. Agent events go to stdout.

```sh
gohome --control --cwd <dir> [--session <id> | --resume] [--model <name>] [--auto | --yolo]
```

Unlike `--prompt -`, it can save "allow always" rules, deny with a message and park: when the program goes away, a run goes on and waits at the first call that needs approval.

Four flags work on saved sessions and exit: `--list-sessions`, `--show-session`, `--stop-session` and `--delete-session`.

The protocol, the output of these flags and the exit codes are in [docs/CONTROL.md](docs/CONTROL.md).

---

## Images

gohome can send images to models that support vision. Every image is resized before it is sent: the longest side is at most 1568 px and the area at most about 1.15 megapixels. Smaller images are not scaled up. Source files can be PNG, JPEG, GIF (first frame) or WebP, up to 20 MB and 50 megapixels. JPEG rotation (EXIF orientation) is applied, so a rotated phone photo is sent upright.

- **TUI:** put the path of an image file in your message. You can paste it, drag the file into the terminal, or type it. Quoted paths, escaped spaces, `file://` URLs and `~` work, and relative paths start from the project folder. The text stays as typed, and the chat shows a line such as `[image: shot.png 1200x800]`. A path that is not an image is left alone.
- **Clipboard paste (TUI):** in the main editor, Ctrl+V (Alt+V in Windows Terminal) pastes a copied image or copied files as paths. An image is saved as `~/.gohome/clipboard/<hash>.png`, and files there older than 24 hours are deleted when the TUI starts. macOS uses `osascript`, Linux needs `wl-paste` (Wayland) or `xclip` (X11), and Windows reads the clipboard directly. It does not work over SSH or in headless mode (use `--image`).
- **`read` tool:** when the model reads an image file, it gets the image. The same approval and whitelist rules apply as for any `read`.
- **`--image <path>`:** attaches an image to the `--prompt` message. It can be repeated. It needs `--prompt <text>` and cannot be used with `--prompt -`. An unreadable image is a usage error (exit code 2) and nothing is sent.
- **JSONL:** with `--prompt -`, a `user_message` can carry an `images` array of paths: `{"type":"user_message","content":"What is this?","images":["a.png"]}`. Relative paths start from the working directory. If a path cannot be read, gohome emits a warning and the whole message is skipped.
- **Paths in headless text:** as in the TUI, an image path written in the `--prompt` text or in a JSONL `content` field is attached too. Relative paths in the text start from the project folder. A path in the text that is not an image is left alone.

gohome saves the resized copy of each image next to the session file, in `sessions/<project>/<session name>-images/`. The session file stores only the path, never the image data. If a copy is deleted, resuming the session shows a warning and the model gets the text `[image missing: <path>]` instead.

**Vision notice.** At startup and after a model switch, the TUI asks the endpoint whether the model supports vision (LiteLLM, oMLX, Ollama and llama.cpp are checked). If it finds no support, it shows once: `Vision support not detected for <modelName>. Images may be ignored or rejected.` This is a warning only. Images are still sent. Headless mode does not run the check.

**Server rejects images.** If the server answers a request that has images with a 4xx error (for example 400 Bad Request, but not 401, 403 or 404, which are about the key or the model name), gohome sends the same request once more with each image replaced by the text `[image not sent: <path>]`. If the server accepts that, gohome shows one notice: `The server rejected the request with images. Images in this session are now sent as text. Switch to a vision model to send images.` For the rest of the session, requests to that model send the text instead of the images, so the session keeps working. This is kept in memory only: switching models or starting a new session sends images again. Timeouts, 5xx and connection errors never trigger this. If the request without images also fails, that error is shown as usual and images stay on.

## Subagents

The `subagent` tool spawns a fresh, isolated agent session from within the agent loop. The subagent shares the parent's guard and tool registry (but cannot itself spawn subagents), runs synchronously, and returns its final text as a tool result to the parent. In the main view each subagent call is one line: a mark (`○` waiting, `◐` running, `✓` done, `✗` failed, `■` stopped or cancelled, `–` skipped), the task, and stats (state, tool count, elapsed time, current context size and %, tokens per second of the latest finished reply, and the reason when it failed or stopped). A running subagent also shows its latest two tool calls under the line. Press `Enter` on the line to open the subagent's view; press `Left` with an empty editor to go back. `Ctrl+Right` / `Ctrl+Left` (`Ctrl+Shift+Right` / `Ctrl+Shift+Left` on macOS) cycle through the sessions. Each view keeps its own cursor and scroll position.

A subagent view starts with `Subagent session <id>` and the task, and ends with a "returned" entry that holds the result.

The strip at the top is hidden until a subagent call is waiting or a subagent session exists. It has a tab for `main` and for each running or waiting subagent. A second line shows what each one does: its latest tool call, `needs approval`, `has a question` or `waiting`. A `!` marks a session that waits for you. Finished subagents fold into one tab, such as `3 done` or `2 done, 1 failed`, or `2 of 3: <task>` while one of them is open. The second line goes away when no subagent is active, and in a window under 60 columns or 20 rows. Tabs that do not fit fold into `+N more`.

While a subagent runs, a message typed in its view steers that subagent: it reads the message after its current tool call or turn. A message typed in the main view goes to the main session: the running subagent finishes, the remaining tool calls of that model reply are not run, and the model reads your message and decides whether to call them again. Once a subagent finishes, its view is read-only. Cancel always stops the main run. Resuming a session also loads its subagent sessions as read-only views.

If the user chooses **Deny and stop the subagent** inside a subagent, the parent gets a normal tool result with the denied call and the subagent's last reply, and the parent continues. If the subagent ends with an error, the parent gets an error tool result with the error and the subagent's last reply. The reply in the result is cut at 50,000 bytes, with a note that the subagent can be resumed for the rest. The denied call and the error text are cut at 2,000 bytes. Every subagent result ends with the subagent ID and a hint on how to resume it. The `subagent` tool takes an optional `resume_id`: with it, `task` is a new message for that earlier subagent of the current session, and the subagent continues from its saved history. The ID is in the tool result and in the subagent's view, not on the main view line.

---

## Background runs

A run can go on after its terminal goes away, and you can come back to it from another terminal on the same host. tmux is not needed. There is one gohome process for the session, and it is the only one that writes the session file.

**Leaving on purpose.** While a run is active, press `Ctrl+Z` or type `/background`. A menu asks what should happen when a tool call needs your approval:

| Policy | What happens at a call that needs approval |
|---|---|
| Park | The run stops at the call and the gohome process exits. The session file records the call, and waits for you. A call that is already allowed and only needs the sudo password runs when that password is cached |
| Carry on, deny | The call is refused, and the model tries another way. Not available while yolo or auto mode is on |
| Carry on, auto | The auto mode classifier decides. Calls it rejects, and classifier failures, are refused |
| Carry on, yolo | Every call is allowed, except writes to gohome config files or skill folders and `sudo` with no known password, which are refused. The denylist still applies |

A question from the model (see [Questions from the model](#questions-from-the-model)) also needs you. With Park, the run stops at the question, and it shows again when you open the session. With the carry-on policies nobody answers it: the model is told to use its own judgement. An answer you gave before you left still counts.

The carry-on policies decide as the headless policies do. Writes to gohome config files or skill folders, and `sudo` calls that need a password gohome does not have, are refused. A sudo password you already gave and cached is used.

While the menu is open, a tool call that needs approval or asks a question waits, and a line above the chat says so. Its prompt shows when you go back to the session. If you pick a policy, the policy decides the call.

Unlike `Ctrl+Z` in a shell, this does not suspend gohome, and the shell prompt does not come back. gohome prints its pid, the policy, how to stop the run and the command to watch it, and keeps running without a screen until the run ends or parks. It is safe to close the terminal. In the old terminal, `Ctrl+C` stops the run cleanly, `Ctrl+\` kills it and `Ctrl+Z` does nothing.

**Losing the connection.** If the terminal goes away (SSH drops, the window closes) while a run is active, gohome goes to the background by itself with the policy Park. With yolo mode on it uses yolo, because you already agreed to every call. gohome never allows a call you did not approve. With no run active, gohome just exits.

**Parking.** A parked run ends, and the gohome process exits with it. Only the session file waits: nothing is running while a session is parked. The call that needs approval, and the calls after it in the same reply, have no result yet. Messages you queued before the detach are dropped when the run parks. When the run ends any other way, they are sent as one message, as in the TUI. Open the session again to carry on: gohome shows the approval prompt for that call, and the run goes on from it. This prompt takes no answer for one second, so a repeated key, or one typed for the viewer, cannot approve the call. Nothing is sent to the model again. This also works for a call inside a subagent. A parked session cannot be used with `--prompt`: headless mode refuses it with exit code 1.

To decide later, press `Ctrl+C` at that prompt: the call stays parked and gohome quits. `Esc` and the deny options refuse the call. At any other prompt `Ctrl+C` denies, as usual.

**Watching.** `gohome --resume` or `gohome --session <id>` on a session that runs in the background opens a read-only viewer. It shows the conversation as it grows, and a panel in place of the editor with the state: running, stopping, parked, finished or lost (the process died without a clean end). Subagent views open as usual. Keys:

| Key | Action |
|---|---|
| `s` | Stop the run (asks first). Works only while the state is `running`. gohome sends SIGINT to the background process, which cancels the run and exits, as after `Esc Esc` |
| `q` or `Ctrl+C` | Quit the viewer (asks first). The run goes on, and gohome prints the command to watch it again |

When the run parks or ends, the viewer becomes a normal session in the same terminal: a parked call shows its approval prompt, and a finished run shows the editor. Settings and the model come from the current settings files, and `edit` needs a new `read` of a file first. A session that is open in the foreground of another terminal is refused, and `/resume` marks every session that another gohome holds `(open)` and does not open or delete it. For one that runs in the background, the message says how to watch it. Headless mode refuses a session that another gohome holds.

`.lock` files next to the session files are harmless and stay on disk.

**Linux logout.** With logind `KillUserProcesses=yes`, logging out ends gohome even in the background. gohome shows a notice at startup when this applies. To keep a run going after logout, run `loginctl enable-linger` once, and start gohome with `systemd-run --user --scope gohome`.

**Control mode.** A `--control` run whose caller goes away also goes on in the background and parks at the first call that needs approval, also with yolo mode on, where only writes to config or skill folders, `sudo` without a password and questions need the user. You can watch it and stop it as above. See [docs/CONTROL.md](docs/CONTROL.md).

**Windows.** Background runs are not supported yet. With no run active, `Ctrl+Z` and `/background` show `Nothing is running`. During a run the menu opens, and after you pick a policy gohome shows `/background: background runs are not supported on Windows yet` and the session stays in the TUI. See ADR-031 and `docs/FOLLOWUP_TASKS.md`.

---

## Skills

A skill is a folder with a `SKILL.md` file that holds instructions for one kind of task, in the [Agent Skills](https://agentskills.io/specification) format that other coding agents also read. The model sees a short list of skills and loads the full text of a skill only when a task needs it.

**Where gohome looks** (one level deep, read once at startup):

| Source | Folder |
|---|---|
| Project | `./.agents/skills/<name>/SKILL.md` (the folder `gohome` starts in; parent folders are not searched) |
| User | `~/.agents/skills/<name>/SKILL.md` |

Symlinked skill folders are followed. Hidden folders are skipped. When a project skill and a user skill have the same name, the project skill is used. gohome does not read `.claude/skills` or other agents' own folders; symlink a skill into `.agents/skills` to share it.

**`SKILL.md` format:**

```markdown
---
name: release-notes
description: Writes release notes from the git log. Use when preparing a release or updating CHANGELOG.md.
---

Instructions for the model...
```

- The file must start with a `---` line, and the frontmatter must end with another `---` line.
- `name` is optional and defaults to the folder name. It must be 1 to 64 lowercase letters, digits and single hyphens, with no hyphen at the start or end. A name that differs from the folder name loads, with a warning.
- `description` is required. It says what the skill does and when to use it. It is cut at 1,024 characters.
- `license`, `compatibility`, `metadata`, `allowed-tools` and any other keys are accepted and ignored. Skills cannot pre-approve tools.
- A skill with no description, a bad name or frontmatter that does not parse is skipped. Startup shows a notice for each skipped skill (on stderr in headless mode).

**How skills are used:**

- The system prompt holds a `skills` section with the name and description of each skill, between the `environment` and `append` sections. The list is capped at 8,000 characters; skills past the cap are left out of the list (with a startup notice) but can still be loaded.
- The model loads a skill with the `skill` tool. It returns the body of `SKILL.md`, the skill's folder and up to 20 file paths in the folder. Paths in a skill are relative to its folder; the model reads them with `read` and runs scripts with `shell`, which go through the usual approval rules. A `SKILL.md` over 100 KiB, or one that is not a regular file, is skipped at startup and refused by the tool.
- You can load a skill yourself by starting a message with `/<skill-name>`, for example `/release-notes v1.2.0`. The skill text is added before your message. This also works in a steer, in a subagent's view and in headless `--prompt` runs. A built-in command with the same name wins.
- Subagents get the same list and the `skill` tool.
- An edited `SKILL.md` body applies the next time the skill is loaded. A new skill or a changed name or description needs a restart.
- `/skills` lists the skills found, where each came from, whether it is listed, left out by the size cap or disabled, and every scan warning.

**Approval:** the `skill` tool runs in every mode without a prompt, because it can only return the text of a skill found at startup. `write` and `edit` calls to a file under `./.agents/skills` or `~/.agents/skills`, or in the folder a skill symlink points to, always prompt, like files under `.gohome`, because a skill the model writes would steer later sessions. File paths in warnings and in `/skills` are quoted when they hold characters that cannot be shown, such as terminal escape codes.

**Compaction:** compaction summarizes the older messages, and a skill loaded there becomes part of the summary. By default the model loads the skill again when it needs it. With `skills.reattachOnCompact` set to `true`, the skills loaded in the summarized messages are added to the summary message instead: up to 5,000 tokens per skill and 25,000 in total, most recently loaded first.

**Skills settings (`skills`):**

| Field | Default | Description |
|---|---|---|
| `enabled` | `true` | `false` turns off scanning, the skills list, the `skill` tool and `/<skill-name>` |
| `reattachOnCompact` | `false` | Add the skills loaded in the summarized messages to the compaction summary |
| `disabled` | `[]` | Names of skills to treat as not found. `/skills` shows them as disabled |

A project `skills` block overrides only the fields it sets; a project `disabled` list replaces the global one. Changes need a restart.

---

## Troubleshooting

### Windows Defender False Positive

Windows Defender may flag gohome as a trojan. This is a false positive caused by the binary's legitimate coding agent features (shell execution, file writes, API communication) overlapping with malware behavioral patterns. Release binaries for Windows are built natively and not stripped, which lowers the risk.

To work around it, add an exclusion for the binary. In **Windows Security**, go to **Virus & threat protection** > **Manage settings** > **Exclusions** > **Add an exclusion** > **File**, and select `gohome.exe`. Or, in an administrator PowerShell:

```powershell
Add-MpPreference -ExclusionPath "C:\path\to\gohome.exe"
```
