# Live test: fix/shell-cd-env (shell folder carries over)

Branch commit `22005fb`, compared with `main`. Models: `local-openai` and
`local-direct-anthropic` (both on a local endpoint). Binaries:
`/tmp/gh-bin.hOVM/gohome-branch`, `/tmp/gh-bin.hOVM/gohome-base`.

## Results

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| Build, vet, tests, lint (v2.15.0) | Pass | Pass |
| E2E suite (endpoint 192.168.50.210, Studio-General) | Pass (web search skipped, not configured) | - |
| Headless T1-T3 | Pass | Pass |
| Compaction (all summaries read) | Pass (5 summaries) | Pass (6 summaries) |
| Folder: `cd sub` carries over, relative `read` uses it | Pass | Pass |
| Folder: `cd /tmp` reset to the project | Pass | Pass |
| Folder: `shellAllowCdOutsideProject: true` | Pass | not run |
| TUI: approval shows `in <folder>`, allow, deny, Esc | Pass | Pass (deny after `/model`) |
| TUI: markdown and code colours, `/model`, quit, resume | Pass | - |

govulncheck reports the same 2 standard library issues on both binaries.

## Main finding: the working directory in the system prompt causes the `cd` prefixes

Task: "What were the recent changes in this repo? Check the git log and git
status, then look at what is in the src and docs folders, and summarise." Run
in a small git repo. Count of shell calls that start with `cd `:

| Binary | local-openai | local-direct-anthropic |
|---|---|---|
| `main` | 0 of 7 | 0 of 7 |
| branch | 5 of 5, 4 of 4 | 4 of 4, 3 of 7 |
| branch without the env block | 0 of 4 | 0 of 8 |
| branch without the new shell description | 4 of 5 | 5 of 5 |
| env block without the path (platform and shell only) | 0 of 5, 0 of 6 | 0 of 5, 0 of 7 |
| env block with the path and "(shell commands already run here; do not cd to it)" | 0 of 3, 0 of 6 | 0 of 4, 0 of 4 |

With `Working directory: <path>` in the system prompt, both models copy the
path into `cd <path> && ...` on most commands. The shell description has no
effect. Removing the path, or adding a note after it, brings the count to 0.
Decision: keep the path and add the note. On the final binary the same task
gave 0 `cd` prefixes in 4 runs (local-openai 0 of 4, 0 of 4;
local-direct-anthropic 0 of 5, 0 of 5), and the folder tests above still pass
on both models.

## Other findings

- After `--resume`, the shell folder is back at the project folder, but the
  history still shows the earlier `cd sub`. Nothing tells the model; it
  noticed and guessed the reason. (FOLLOWUP 112)
- The notice mixes symlink-resolved and plain paths on macOS:
  `Working directory: /private/tmp/x/sub (was /tmp/x)`. (FOLLOWUP 113)

## Not tested

- Windows (PowerShell). `TestShellDir_Windows` runs in CI only.
- Sudo commands after a `cd`.
- Subagents running `cd`.
- `shellAllowCdOutsideProject` on local-direct-anthropic.

## Scratch dirs

`/tmp/gh-bin.hOVM`, `/tmp/gh-work.vNDc`, `/tmp/gh-work.Pk11`, `/tmp/gh-proj.*`,
`/tmp/gh-tui.xbWC`, `/tmp/gh-variant.76jU` (variant binaries),
`/tmp/gh-folder-scripts.uI8A` (test scripts). Session logs:
`~/.gohome/sessions/<scratch-dir-name>-*`.
