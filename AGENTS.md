## What is gohome

A single-binary terminal coding agent written in Go. It targets custom LLM endpoints (Anthropic and OpenAI wire formats) and provides tool-call guardrails with human approval, plus built-in sequential subagents. The TUI is built with Bubble Tea v2 (`charm.land/bubbletea/v2`). Read docs/GOAL.md.

## Build and run

```sh
# Build (the -o flag is required because the source dir is also named "gohome")
go build -ldflags "-X main.version=dev" -o bin/gohome ./gohome/cmd/gohome

# Run
./bin/gohome --model <name>

# Check which commit the binary was built from
./bin/gohome --version   # e.g. "gohome dev (bad300a)", "-dirty" if uncommitted changes
```

**Windows note:** Do not use `-ldflags "-s -w"` (strip flags) when building for Windows. Stripped binaries score higher on antivirus heuristics. Both workflows build Windows natively on `windows-latest` without strip flags. The release workflow strips only the Linux and macOS binaries.

## Test commands

```sh
# All unit tests
go test ./gohome/...

# Single package
go test ./gohome/internal/tui/

# Single test
go test ./gohome/internal/tui/ -run TestSnapshots

# Update golden snapshot files
go test ./gohome/internal/tui/ -run TestSnapshots -update

# Regenerate docs/design/gallery.html and docs/design/flowchart.html
# (CI fails if the committed files are stale)
go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart

# E2E tests (requires live LLM endpoint, never runs in CI)
go test -tags e2e ./gohome/test/e2e/ \
  -run TestE2ESmokeRoundtrip

# Live denylist test: bare rm -rf / forms in throwaway containers, with the
# small model from docker/Dockerfile.llm (needs Docker, never runs in CI)
bash docker/denylist-test.sh

# Open gohome from the working tree in a container, with your own models
# (slim) or a small CPU-only model (llm). See docs/DOCKER.md
bash docker/dev.sh slim

# Performance test: fills a 128k context with a live model and writes a report
# (never runs in CI). See gohome/test/perf/README.md
go run ./gohome/test/perf

# Lint
golangci-lint run ./gohome/...

# Vet
go vet ./gohome/...
```

## Architecture

All source lives under `gohome/`. Entry point: `gohome/cmd/gohome/main.go`.

### `cmd/gohome`

- `main.go` -- flags, `--version`, `--config` and `--show-system-prompt`, then the choice of frontend.
- `app.go` -- `newApp` loads the settings (with `Settings.WithDefaults()`) and builds what both frontends need: the model client, whitelist, denylist, skills, tools and session. `scanSkills` reads the skill folders once; the result goes to the system prompt, tools, agent and guard. `newClient` is the only place an LLM client is built. `newAgent`, `newGuard` and `systemPrompt` are shared by all frontends.
- `tui.go` -- `runTUI`: the TUI setup, slash command callbacks, setup wizard and shutdown.
- `headless.go` -- `runHeadless` for `--prompt`.
- `control.go` -- `runControl` for `--control`: its flags, signals, the `ready` line and the outcome of `run_end` (ADR-032).
- `sessioncmd.go` -- `--list-sessions`, `--show-session`, `--stop-session` and `--delete-session`. They read no settings and write no log.
- `loop.go` -- `inputLoop`, the input loop for the TUI, headless JSONL mode and control mode: wait for input, add it to the session, run the agent.
- `sessions.go` -- `/new` and `/resume` swaps, and removal of blank session files on exit.
- `auto.go` -- `setupClassifier`: the auto mode classifier client.
- `vision.go` -- the background vision check at TUI startup and after a model switch (ADR-022).
- `background.go` -- going to the background: the policy after a hangup, `enterBackground`, `waitInBackground`, the detach message and the signal watch (ADR-031).
- `viewer.go` -- `runViewer`: the read-only viewer of a run that another process keeps in the background, and its status and stop.
- `signals_*.go`, `stdio_*.go`, `logind_*.go` -- SIGHUP and SIGTSTP, pointing stdio at the null device after a detach, and the logind notice (Linux). Windows has no background runs yet.
- `pty_test.go` -- runs the real `main` in a pseudo-terminal with a fake model: hangup, detach, stop and the viewer (Linux and macOS).
- `version.go` -- the `--version` text.

### Key packages and their roles

- **`internal/agent`** -- Drives the agentic loop. `Agent.Run()` repeatedly calls `Turn()` (one LLM request), dispatches tool calls through the guard, and feeds results back. Owns the `Frontend` interface that the TUI implements. Spawns child subagents via `Spawn()`. Adds a skill's text to a message that starts with `/<skill-name>`, and records a cancelled run with `[Cancelled by the user]` (ADR-027). A run that stops at a call that needs approval returns a `ParkedError` and writes a `parked` event; `ResumeParked` carries on from that call (ADR-031).
- **`internal/tui`** -- Bubble Tea v2 TUI. `Model` is the root `tea.Model`. Receives events from the agent via `AgentEventMsg` and renders timeline entries (user, assistant, thinking, tool, notice). Handles approval prompts, slash commands, file search, session browsing, and overlays. `background.go` and `background_menu.go` hold the detached frontend and the Ctrl+Z menu, `viewer.go` the read-only viewer, and `resume_parked.go` the run that carries on from a parked call (ADR-031).
- **`internal/tools`** -- Tool interface and registry. Each tool (shell, read, write, edit, subagent, skill, question, web_search, web_fetch) implements `tools.Tool`. `session.go` is not a tool: it carries per-session file-read state through the context for read-before-edit, including each file's modification time and size, so `edit` refuses a file changed since it was read. `atomic_write.go` writes files through a temp file and rename, or in place when a rename would break hard links or ownership. The registry provides JSON schemas to the LLM and dispatches calls.
- **`internal/guard`** -- Whitelist-based approval system. `Guard.Check()` matches tool calls against compiled whitelist rules; if no rule matches, it calls `Frontend.RequestApproval()` to pause for user input. Also checks the shell denylist first, and supports yolo mode (skip all prompts) and auto mode (an LLM classifier allows safe calls). `write` and `edit` calls into `.gohome` or a skill folder always prompt, and the `skill` and `question` tools are always allowed.
- **`internal/autoclass`** -- Auto mode classifier. Sends one tool call to an LLM and returns a safe or dangerous verdict with a reason.
- **`internal/llm`** -- LLM client factory. `llm.New()` returns a `common.Client` for either Anthropic or OpenAI wire format. Each wire adapter lives in its own subpackage (`anthropic/`, `openai/`); its translator turns SSE frames into stream events as an `iter.Seq`.
- **`internal/config`** -- Settings loading and merging. Global (`~/.gohome/settings.json`) is merged with project-level (`./.gohome/settings.json`). Defaults live in `defaults.go`; `Settings.WithDefaults()` applies them to the settings used at runtime.
- **`internal/session`** -- Session persistence as JSONL files. Handles session creation, listing, loading (replay from JSONL), and writing events. `lock.go` is the session lock (an OS file lock, held by every process that writes a session file), `live.go` loads a session that another process still runs, and a `parked` event keeps a call open on load (ADR-031).
- **`internal/headless`** -- Headless mode for `--prompt`: runs one prompt, or JSONL over stdin/stdout with `--prompt -`. `Decide` in `policy.go` is also used for the background policies of the TUI, and `CheckAnswers` by control mode.
- **`internal/control`** -- The frontend of `--control`: one session over JSON lines on stdin and stdout, for another program. It reads stdin all the time, also during a run. The protocol is in `docs/CONTROL.md`: keep it in step, and raise `controlProtocol` for a change that breaks callers (ADR-032).
- **`internal/sysprompt`** -- Builds the system prompt from named sections (ADR-019). The `skills` section holds the skills list.
- **`internal/skills`** -- Finds Agent Skills (`SKILL.md` folders) in `./.agents/skills` and `~/.agents/skills` once at startup, and renders the system prompt list, the `skill` tool output, the `/skills` view and the markers of skill text in a session history (ADR-026).
- **`internal/image`** -- Checks, rotates (JPEG EXIF orientation), resizes and saves copies of images, and finds image paths in message text (ADR-022).
- **`internal/clipboard`** -- Reads copied files or image data from the OS clipboard, saves pasted images and removes old ones (ADR-023), and copies text.
- **`internal/vision`** -- Asks a model endpoint whether the model supports image input. Used only for a warning.
- **`internal/lexers`** -- A copy of chroma's `lexers` package with the lexer XML stored gzip-compressed, for a smaller binary. After a chroma upgrade, run its `update.sh` (see its `README.md`).
- **Test-only helpers** -- `internal/image/imagetest`, `internal/llm/llmtest`, `internal/session/sessiontest`, `internal/tools/toolstest` and `internal/tui/tuitest` hold shared test helpers. Production code must not import them.

### Key interfaces

- `agent.Frontend` -- the boundary between agent and TUI. The TUI implements `Emit`, `RequestApproval`, `AwaitUserInput` and `SteerCh`. The agent package never imports `tui`.
- `tools.Asker` -- asks the user the questions of a `question` call and blocks until they are answered. The TUI, the headless frontend and the control frontend implement it; the tool is registered only when there is a user to ask (ADR-030).
- `common.Client` -- the LLM wire abstraction. Implemented by `anthropic.Client` and `openai.Client`.
- `tools.Tool` -- all tools implement `Name()`, `Description()`, `InputSchema()`, `Execute()`.

### Data flow

1. User types in the TUI editor, text goes through the `Frontend.input` channel to the input loop (`cmd/gohome/loop.go`), which runs on its own goroutine.
2. Agent calls `Turn()` which streams tokens via `Frontend.Emit()`. The TUI receives these as `AgentEventMsg` and appends to the session's `Timeline`.
3. When the LLM returns tool_use blocks, `Agent.Run` calls `Guard.Check()` for each. If not whitelisted, the guard calls `Frontend.RequestApproval()` which blocks until the TUI resolves the approval prompt.
4. Tool results feed back into `sess.History` and the loop continues until the LLM stops requesting tools.

### TUI snapshot tests

Golden-file tests in `tui_snapshot_test.go` use `charmbracelet/x/exp/golden`. All state transitions are synchronous through `Model.Update` -- no goroutines or teatest. Snapshots compare `tuitest.NoColor(m.View().Content)`, which drops colours and keeps text attributes, so the output is the same on every machine. Run with `-update` to regenerate.

## CI

GitHub Actions workflow (`.github/workflows/gohome-ci.yml`):

- `go vet`, `golangci-lint` and `go test` on ubuntu/macos/windows. Tests run with `-race` on ubuntu and macos.
- A checks job: `go mod tidy -diff`, `go vet -tags e2e` (the e2e tests must compile), `govulncheck`, and the generated docs check.
- Cross-builds for linux/amd64, darwin/arm64 and darwin/amd64, and a native build for windows/amd64, with a 22 MB binary size guard (`.github/scripts/size-guard.sh`). The Windows binary is about 1 MB below it (2026-12-27), so a new dependency needs a decision first. Ways to save are in an old review: `git show v1.0.0-dev6:docs/reviews/2026-12-15-simplify-binary-size-review.md`.

The Linux binary is built with cgo, so that the system looks up host names. Without cgo, `.local` names of local LLM servers are not found.

`.github/workflows/pages.yml` publishes `docs/design/` to GitHub Pages on a push to `main`.

The release workflow (`.github/workflows/release.yml`) runs `go vet` and `go test` on all three systems before it builds.

## Go version

The project uses Go 1.26.12. The version is set once, in the `go` line of `go.mod`. The CI, release and Docker workflows read it with `go-version-file: go.mod`.

## Release version

The binary version comes from the tag through `-ldflags "-X main.version=..."`. The Windows file version is separate: before tagging, set it in `gohome/cmd/gohome/versioninfo.json` (`FixedFileInfo` and `StringFileInfo`; a dev release N goes in the build field, so `v1.0.0-dev1` is `1.0.0.1`; a full release has `0` there, so `v1.0.0` is `1.0.0.0`) and run `go generate ./gohome/cmd/gohome/` (needs `goversioninfo` on the PATH) to rebuild `resource_windows.syso`. The release workflow takes the release notes from the `## <tag>` section of `CHANGELOG.md`. It makes a draft release. Publishing the draft starts `.github/workflows/docker.yml`, which pushes the Docker images (docs/DOCKER.md).

## Configuration

Settings file: `~/.gohome/settings.json` (global), `./.gohome/settings.json` (project override). Whitelist files follow the same pattern. See docs/CONFIGURATION.md for the full schema.

## Debug logging

Set `GOHOME_DEBUG=1` to enable debug-level structured JSON logging to `~/.gohome/logs/<YYYY-MM-DD>.log`.

## Ways of working

User docs: README.md is only an overview with install and quickstart. Details go in one place under docs/: CONFIGURATION.md (settings), USAGE.md (flags, keys, slash commands, images, subagents, skills), APPROVALS.md, HEADLESS.md, CONTROL.md, BACKGROUND.md, DOCKER.md and TROUBLESHOOTING.md. When a change adds a setting, flag, key or command, update the matching file.

Investigations, reviews and findings all go into docs/reviews. Subsequent work is then refined and added to either FOLLOWUP_TASKS for future work, or TODO for work to be done next. GOAL.md is for grounding the project direction and core features. Core decisions made are recorded in ADR.md, however, this can be modified as the project grows. Before starting work on, always check against the ADR.md to see if there is any contradictions first.

`docs/design/flowchart.html` maps every decision in the event flow, with links to TUI screens. When a change adds or changes a decision path (guard, agent loop, tool dispatch, approvals, subagents, slash commands), update the flowchart nodes in `gohome/internal/tui/flowchart_nodes_*_test.go` and regenerate `docs/design/`. Tests fail when a node's code anchor disappears or a fixed list (events, outcomes, reasons, tools, slash commands, policies) gains a value no node covers.
Code comments: if a reader must know something to not break the code, show it with a name, a type or a test first. Add a comment only when none of those can, in 7 words or less, tests included. The older comments that name an ADR stay. Each package has a one-line package comment for `go doc`; do not add comments that only describe an exported function or type.
