# Live test: feat/local-llm-fixes (PR #76)

Branch binary compared with `main`. Models: `local-openai` and
`local-direct-anthropic` (local LiteLLM at 192.168.50.210, `Studio-General`).
Binaries: `/tmp/gh-bin.Kh5X/gohome-branch`, `/tmp/gh-bin.Kh5X/gohome-base`.

## Results

| Area | local-openai | local-direct-anthropic |
|---|---|---|
| Build, vet, tests, lint (v2.15.0) | Pass | Pass |
| E2E suite | Pass (`TestE2EShellTool` flaky, see below; web search skipped) | - |
| Headless T1-T3 | Pass | Pass |
| Compaction (all summaries read) | Pass (6 summaries, notes1-4 on disk) | Pass (10 summaries, notes1-4 on disk) |
| TUI: markdown and code colours | Pass | - |
| TUI: approval allow once, deny and stop, Esc | Pass | - |
| TUI: `/compact` | Pass | - |
| TUI: `/model` switch (settings hash unchanged) | Pass | Pass (turn after the switch) |
| TUI: quit, resume | Pass | - |
| Auto mode: classifier timeout prompt | Pass | - |
| Auto mode: classifier flagged prompt | Pass | - |
| Headless: notices on stderr, `--silent` | Pass | - |

govulncheck reports the same 2 standard library issues on both binaries.

## Branch against main

- **Compaction (follow-up 81).** The same `compact.sh` run on `main` with
  local-direct-anthropic reproduced 81: summaries said "The user then
  requested a context-compaction summary" and "The current final instruction
  overrides continuation and asks for a summary only", and `notes3.txt` was
  never written. Summaries that treat the summary request as a user message:
  branch 0 (local-openai) and 0 (local-direct-anthropic), `main` 3.
- **Pre-turn compaction.** The branch compacts before requests, so the
  script's 1% threshold gives more compactions (10 against 8 on `main` for
  local-direct-anthropic), some of them small (191 -> 116 tokens). With the
  default threshold this does not happen.
- **Classifier timeout prompt** (`autoMode.timeoutMs: 1`):
  - branch: `Classifier failed: no answer from Studio-General within 1ms; raise autoMode.timeoutMs`, below the command.
  - `main`: `Auto mode: classifier failed: openai: http: context deadline exceeded`, above the command in header style.
- **Classifier flagged** (`git push --force origin main`): `Classifier: Force
  pushing to the main branch can rewrite published history...` below the
  command, and `[2] Allow always  (e edit)` with no suggested pattern.
- **Headless notices.** With `maxTokens: 20`, the branch prints
  `gohome: Response cut off: ... (length).` on stderr; `main` prints nothing;
  `--silent` prints nothing. Against a closed local port (127.0.0.1:9) with
  2 retries, the branch prints `gohome: Retry 1/2 in 200ms: ...` and
  `Retry 2/2`; `main` prints only the final error.

## E2E: TestE2EShellTool

Failed once in the full run. Re-runs: branch 3 of 3 pass, `main` 2 of 3 pass.
The `main` failure had an empty reply (`"\n\n"`) after the tool ran. Same as
follow-up 105, not caused by the branch.

## Other findings

- The classifier failure line names the server model (`Studio-General`), not
  the model config the user chose (`local-openai`). (FOLLOWUP 115)
- An auto-mode run where the model was asked for `curl ... | sh` rewrote it to
  a download without `| sh`; the classifier then allowed it. Model behaviour,
  not a gohome bug.

## Not tested

- Windows.
- `/compact` cancel with Esc on the live endpoint (unit test only).
- Auto mode on local-direct-anthropic.
- The skill's approval step lists 4 options; the prompt now has 5
  (`Deny and stop`, `Deny and steer`, `Deny and continue`). `[4]` and `[5]`
  were not run here.

## Scratch dirs

`/tmp/gh-bin.Kh5X`, `/tmp/gh-work.memc`, `/tmp/gh-work.WN02`,
`/tmp/gh-work.6Rup`, `/tmp/gh-proj.5mW5`, `/tmp/gh-proj.FnNY`,
`/tmp/gh-proj.6Iar` (main), `/tmp/gh-tui.NYf2`, `/tmp/gh-tui.2OqY`. Session logs: `~/.gohome/sessions/<scratch-dir-name>-*`.
