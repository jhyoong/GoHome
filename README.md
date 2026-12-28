# gohome

`gohome` is a lightweight, single-binary coding agent and terminal UI written in Go. The entire stack compiles to a single small binary with no runtime to install.

## Why am I building this

For fun, mostly. Since I made a dumb choice of buying an annual subscription, I might as well use it. I mainly wanted a terminal tool for custom, local LLM endpoints — for both Anthropic and OpenAI-compatible formats. Other alternatives out there are either massive projects or not exactly what I wanted: a simple and lightweight TUI based coding agent with tool-call guardrails with human approval (plus a skip/"yolo" mode) and built-in sequential subagents you can focus into and approve independently. 

---

## Install

### Download a pre-built binary

Pre-built binaries are attached to each [GitHub release](https://github.com/jhyoong/GoHome/releases). Pick the one matching your platform:

| Platform | Binary name |
|---|---|
| Linux x64 (glibc) | `gohome-linux-amd64` |
| macOS Apple Silicon | `gohome-darwin-arm64` |
| macOS Intel | `gohome-darwin-amd64` |
| Windows x64 | `gohome-windows-amd64.exe` |

#### macOS / Linux

```sh
# Download (replace the URL with the latest release and your platform)
curl -L -o gohome https://github.com/jhyoong/GoHome/releases/download/v1.0.0/gohome-darwin-arm64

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
go build -ldflags "-X main.version=v1.0.0" -o bin/gohome ./gohome/cmd/gohome
```

> **Alpine and other Linux systems without glibc:** build with `CGO_ENABLED=0`. Such a binary does not find `.local` host names.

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

---

## Quickstart

Run `gohome` in your project folder. With no settings file, the [setup wizard](docs/CONFIGURATION.md#setup-wizard) starts and writes `~/.gohome/settings.json` for you.

To write the file by hand instead, this is enough for a local server that needs no API key:

```json
{
  "modelConfig": {
    "local": {
      "wire": "openai",
      "baseURL": "http://localhost:8081/v1",
      "modelName": "my-model",
      "contextWindow": 131072
    }
  },
  "defaultModel": "local"
}
```

`wire` is `"openai"` or `"anthropic"`. Set `apiKeyEnv` to the name of an environment variable when the endpoint needs a key. gohome is designed and tested for models with a context window of 128k tokens or more. All settings are in [docs/CONFIGURATION.md](docs/CONFIGURATION.md).

Then:

```sh
gohome                              # start in the current folder
gohome --resume                     # carry on with the last session here
gohome --prompt "Explain main.go"   # run one prompt without the TUI and exit
```

In the TUI, `Ctrl+H` shows the keys and commands, `Esc` `Esc` cancels a run, and `Ctrl+C` twice quits.

---

## What it does

- **Approvals:** every tool call that is not on your whitelist asks first. `/auto` lets a classifier allow safe calls, and `/yolo` skips the prompts. See [Approvals](docs/APPROVALS.md).
- **Tools:** shell (with `sudo`), read, write, edit, subagents, skills, questions to you, and optional web search through SearXNG.
- **Subagents:** they run one at a time, and you can open each one to watch, steer or approve. See [Subagents](docs/USAGE.md#subagents).
- **Skills:** reads `SKILL.md` folders from `.agents/skills`. See [Skills](docs/USAGE.md#skills).
- **Images:** paste or name an image file, for models with vision. See [Images](docs/USAGE.md#images).
- **Long sessions:** older messages are summarized when the context window fills up. See [Auto-compaction](docs/CONFIGURATION.md#auto-compaction).
- **Background runs (Linux and macOS):** a run goes on when the terminal closes, and waits when it needs you. See [Background runs](docs/BACKGROUND.md).
- **Scripts and other programs:** `--prompt` for single runs, `--control` for a full session over JSON lines. See [Headless mode](docs/HEADLESS.md) and [Control mode](docs/CONTROL.md).

---

## Documentation

| Document | Content |
|---|---|
| [Configuration](docs/CONFIGURATION.md) | Settings files, model configs, retry, timeouts, web search, theme, compaction, settings editor, setup wizard |
| [Usage](docs/USAGE.md) | CLI flags, keys, slash commands, images, subagents, skills |
| [Approvals](docs/APPROVALS.md) | Approval prompt, yolo and auto mode, questions, whitelist, denylist, sudo |
| [Headless mode](docs/HEADLESS.md) | `--prompt`, JSONL mode, exit codes |
| [Control mode](docs/CONTROL.md) | The `--control` protocol and the session commands |
| [Background runs](docs/BACKGROUND.md) | Leaving a run, parking, the viewer |
| [Docker](docs/DOCKER.md) | The release images and local testing |
| [Troubleshooting](docs/TROUBLESHOOTING.md) | Windows Defender, damaged session files, timeouts, replies that are not a stream, the debug log |
| [Changelog](CHANGELOG.md) | Changes in each release |

For contributors: [AGENTS.md](AGENTS.md) has the build, test and architecture notes, [docs/GOAL.md](docs/GOAL.md) the goals, and [docs/ADR.md](docs/ADR.md) the design decisions.

## License

MIT. See [LICENSE](LICENSE).
