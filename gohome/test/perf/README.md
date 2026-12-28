# Performance test

Measures the CPU time, memory and disk writes of gohome while a session grows to a full context window, and writes a report. It runs the real gohome binary with a real model, so it never runs in CI. Use a local endpoint: a run sends many requests of up to 128k tokens.

## Running

From the repo root, on a machine with Go:

```sh
go build -o bin/gohome ./gohome/cmd/gohome
go run ./gohome/test/perf
```

The model comes from `~/.gohome/settings.json` of the machine: the default model, or the one named with `-model`. The settings, sessions and whitelist of the machine are not changed.

For a machine without Go, build both programs for it and copy them, with a folder of source code or text for the model to read (1 MB is enough):

```sh
GOOS=linux GOARCH=amd64 go build -o gohome-linux ./gohome/cmd/gohome
GOOS=linux GOARCH=amd64 go build -o gohome-perf ./gohome/test/perf
# on the other machine
./gohome-perf -gohome ./gohome-linux -files ./some-source-folder
```

| Flag | Default | Description |
|---|---|---|
| `-gohome` | `bin/gohome` | The binary to test |
| `-settings` | `~/.gohome/settings.json` | Settings file with the model configs |
| `-model` | the default model | Name of the model config |
| `-files` | `.` | Folder with source code and text. The model reads copies of it |
| `-context` | `131072` | Context window to fill, in tokens. The server must support it |
| `-compactions` | `2` | Compactions to run after the context is full. More make the test longer |
| `-idle` | `30s` | How long to watch the idle TUI |
| `-step-timeout` | `30m` | Longest wait for one step |
| `-max-rss` | `100` | Memory limit in MB |
| `-max-idle-cpu` | `2` | CPU limit of the idle TUI, in percent of one core |

A short run to try it out: `go run ./gohome/test/perf -context 32768 -compactions 1 -idle 5s`.

## What it does

1. **fill:** in headless mode, the model reads one file after the other until the context is full. Auto-compaction is off. The size is what the server reports. 8,192 tokens stay free for the reply.
2. **tui:** opens that session in the TUI, watches it idle, scrolls 200 pages, and sends one message. Not on Windows.
3. **compact:** goes on in headless mode with auto-compaction on, until the wanted number of compactions is done.

## The result

A new folder `gohome-perf-<host>-<date>` in the current folder:

- `report.md` -- PASS or FAIL for each check, the use of each phase, and one line for each step. It is also printed.
- `samples.csv` -- CPU, memory and disk writes every half second.
- `home` and `work` -- the session file, the logs and the files that the model read. The settings file is deleted at the end, because headers can hold secrets.

The exit code is 0 when all checks pass, 1 when one fails, and 2 when the test cannot start. Ctrl+C stops the test and still writes the report.

"Written" is what the system counts for the gohome process. On Linux it is 0 when the folder is on a RAM disk such as `tmpfs`. On Windows it also counts what gohome sends through pipes.
