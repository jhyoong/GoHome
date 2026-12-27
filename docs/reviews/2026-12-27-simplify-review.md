# Simplify review (2026-12-27)

**Status:** applied on 2026-12-27 on branch `refactor/simplify-review`. The decisions are at the end. The live test is in `2026-12-27-refactor-simplify-review-live-test.md`.

**What the branch did, measured against `be8bada8`:**

- 1,146 fewer production lines and 6,554 fewer test lines.
- `internal/tui` tests take 8 s (before: 25 s), and `cmd/gohome` 8 s (before: 15 s). With `-race`, `internal/tui` takes 67 s.
- Fixed: TD-B1, TM-B1, TR-B1, TR-B2, CM-B1, CM-B2, IN-B1 and IN-B2. The other bugs are follow-up items 168 to 175.
- Not done: GU5 is in, but GU6, GU7, IN10 and GT5 are not. Of the repeated facts in the docs, only the clear ones were removed.
- One trial change was wrong and was corrected: three rows of the merged compaction table (AG7) used text so short that the summary was refused, so they checked nothing. The rows now fail if no compaction happens.

The rest of this file is the review as it was written before the work.

Goal: find code, tests and docs that can be simpler without losing a feature. The base is `be8bada8`, on branch `refactor/simplify-review`.

Nine read-only subagents each took one area. Their full reports are in [`2026-12-27-simplify-review/`](2026-12-27-simplify-review/). This file has the results, the order of work and the decisions.

## Result

| Area | Report | Production lines | Test lines |
|---|---|---|---|
| Session, config, skills, vision | [session](2026-12-27-simplify-review/session.md) | -216 | -563 |
| cmd, control, headless, e2e | [cmd](2026-12-27-simplify-review/cmd.md) | -34 | -529 |
| Agent, autoclass, sysprompt | [agent](2026-12-27-simplify-review/agent.md) | -27 | -1,583 |
| Guard | [guard](2026-12-27-simplify-review/guard.md) | -8 | -818 |
| LLM, tools, image, clipboard | [llm-tools](2026-12-27-simplify-review/llm-tools.md) | -125 | -794 |
| TUI: timeline and rendering | [tui-render](2026-12-27-simplify-review/tui-render.md) | -272 | -495 |
| TUI: model, background, viewer | [tui-model](2026-12-27-simplify-review/tui-model.md) | -209 | -709 |
| TUI: dialogs, wizard, settings | [tui-dialogs](2026-12-27-simplify-review/tui-dialogs.md) | -246 | -675 |
| Test infrastructure, CI, docs | [infra](2026-12-27-simplify-review/infra.md) | 0 | -648 |
| **All but infra, applied together** | | **-1,135** | **-6,153** |

That is about 3% of the production code and 9% of the test code. Infra is not in the last row, because it conflicts with the TUI patches in 8 test files and was tested alone.

- **The production code is in good shape.** The gain there is mostly clarity and less work at runtime, not size. A search across packages found one piece of shared logic: cutting text at a character boundary (AG4).
- **Most of the volume is in the tests:** set-up written by hand although a helper exists, and tests that check what another test already checks.
- **Test time drops by more than half.** `internal/tui` goes from 25.1 s to about 10 s, and `cmd/gohome` from 15.3 s to about 8 s (single runs on a busy Mac).
- **Rendering gets cheaper:** streaming markdown 1.8 times faster, a large expanded tool result 2.5 times (TR1).
- **The Windows binary is 42 KB smaller.** It stays under the size guard.
- **The review also found bugs,** one of them a crash in `/config`. They are listed first, because they matter more than the clean-ups.

## Bugs found

These change behaviour, so they are not part of the clean-ups or the totals.

The agent, session and llm-tools reports number these without a prefix: AG-C1 is C1 in the agent report, and LT-B1 is B1 in the llm-tools report. `<scratch>` in the reports was a temporary folder.

| ID | Bug | State |
|---|---|---|
| TD-B1 | **`/config` can crash gohome.** Rename a model without saving (or add two), go to the last row, press Ctrl+E, then `y`: index out of range. | Reproduced on the unchanged code. A 4-line fix in `(*SettingsEditor).discard` works. Needs a test. |
| TM-B1 | **Ctrl+C can quit gohome instead of denying a call.** `parkedCallID` is only cleared by `/resume`. If the server uses a call ID again after a parked call, the new prompt counts as the parked one. | Confirmed with a test. Fix not tried: clear it when the result arrives and in `dropOtherSessions`. |
| TR-B1 | A link with bold or code inside stays open at the end of a wrapped line, and the next lines lose it. | One-line fix in `sgrState.apply` tried. Needs a test. |
| CM-B1 | A headless run on a resumed session writes the end reason `prompt_done`, not `error`, when the auto mode classifier cannot be set up. | Confirmed. One-line fix. |
| AG-C1 | The same skill called twice in one reply is loaded in full twice. Costs tokens only. | Confirmed. |
| LT-B1 | `web_fetch` drops the end of a page over 5 MiB and does not say so. | Confirmed. |
| LT-B2 | `read` stops at the line limit without a note. An `offset` past the end gives an empty result. | Confirmed. May be on purpose. |
| TR-B3 | Backspace in one-line fields removes only a part of an emoji. | Confirmed. |
| IN-B2 | The Linux release binary needs glibc, but the README says it has no external runtime dependencies. | Confirmed on v1.0.0-dev6. See decision 3. |
| TR-B2 | `TestFdSearchMatchesTheRelativePath` is flaky on macOS: the first start of a new script can take longer than the 3 s limit. | Seen several times in trial runs. |
| CM-B2 | `go test -cover ./gohome/cmd/gohome` fails in 3 tests. | Confirmed. One-line fix on top of CM8. |

Very small ones are only in the area reports: IN-B1, TM-B2, TD-B2, TR-B4 and SE-B3 (there B3).

## Findings: production code

Every finding here was tried. "Risk" is the risk of the change itself.

### Best value

| ID | Change | Lines | Risk |
|---|---|---|---|
| TR1 | One step function for "escape sequence or character" in place of 6 copies. Makes rendering faster | -62 | medium |
| SE1 | Load a session file in one pass, not two. Same speed, about 30% less memory without a compaction | -50 | low to medium |
| LT1 | The shell tool drops a second pipe and goroutine that `os/exec` already provides | -25 | low |
| LT2 | `StreamConfig` and `StreamRequest` repeat `Endpoint`; fold them into it | -42 | medium |
| TD1 | The setup wizard lists the keys it owns four times; keep one list | -84 | low to medium |
| TD2 | Select list, model selector and help overlay do work that is not needed | -98 | low |
| TM1 | The TUI tracks a parent for each subagent, but it is always the main session | -37 | low |
| TM2 | The spinner keeps a second copy of the run state | -48 | low |
| AG1 | Split the tool-call loop out of `Agent.run`. Complexity 33 becomes 14 and 17 | +6 | medium |

### The rest

| Area | Findings |
|---|---|
| Session, config, skills | SE2 settings field table (-49), SE3 `asObject` helper (-29), SE4 one default rule (-48), SE5 session listing (-31), SE6, SE7 |
| cmd | CM1 `signal.NotifyContext` in `runHeadless` (-7, medium), CM2 run outcome once, CM3 `exitOn` (-10), CM4 vision check (-6), CM5 session lookup (-8), CM6 shared model set-up |
| Agent | AG2 `appendReply` (-9), AG3 `runChild` parameters (-6), AG4 shared text cutting (-18) |
| Guard | GU1 to GU4: one decoder, one denial builder, no second regex compile, one quote scanner (-40). GU5 splits two long functions (+8, medium). GU6 and GU7 are optional (+23) |
| LLM, tools | LT3 OpenAI user messages (-18), LT4 Anthropic open blocks (-7), LT5 SSE reader (-10), LT6 `htmlToText` and one error helper (-23) |
| TUI | TR2 prompt editor (-71), TR3 chat render (-59), TR4 markdown (-43), TR5 small helpers (-37), TM3 needless guards (-40), TM4 session loading (-26), TM5 notices (-27), TM6, TM7, TD3 settings editor (-50), TD4 approval (-14) |

### Known differences

The clean-ups keep the behaviour, except for these small cases:

- **SE1:** a line of the wrong type before the last compaction is now logged and counts as damaged. gohome never writes one.
- **LT4:** a signature sent for the wrong kind of block is dropped. This only happens in a stream that breaks the protocol.
- **TM2:** in the view of a subagent that has not sent its first request, the status line shows the text of the main session, not an old text.
- **TR1:** none left. One rare link case differed because of TR-B1, which is fixed first.
- **AG2:** a cancelled or failed reply now has its stop reason in memory too, as it already has in the file. Nothing shows it.

## Findings: tests

Each report names the kept test for every removed one, and what it asserts.

- **Time**
  - **IN9** (one line): `TestArgsInALowWindow` pressed PgDn 60 times in each of 320 windows, also after it had found the text. It takes 6.5 s to 6.9 s now and about 0.8 s after the change. With `-race`, 99 s becomes 8 s. TD-T1 is another fix for the same test. Take IN9, it is smaller.
  - **CM7:** let the slow process tests of `cmd/gohome` overlap.
  - **TM-T2:** run tests that wait for real time in `synctest`, about 5.5 s less.
  - **IN1:** the flowchart anchor check parses each package once.
- **Size**
  - Agent: AG5 to AG7 (-1,562).
  - Guard: GT1 to GT5 (-818).
  - LLM and tools: LT7 to LT11 (-794).
  - TUI: TR-T1, TR-T2, TM-T1 and TD-T1 to TD-T3 (-1,879).
  - Test infrastructure: IN1 to IN8 (-648).
  - Other: T1 to T8 in the session report, CM8 to CM13, AG8.

## Findings: CI, docker and docs

- **IN8:** drop the `teatest` dependency.
- **IN10:** one shared build workflow for CI and release. Read only, medium risk.
- **IN11:** `denylist-test.sh` can use `settings-llm.json`. Read only.
- **Docs:** 9 wrong or stale statements and 11 facts that are written in several places. The [infra report](2026-12-27-simplify-review/infra.md) lists each one. The ones a user would notice:
  - `APPROVALS.md` says that a question from a subagent starts with its session ID. It shows the task.
  - `USAGE.md` says that yolo skips all prompts. Config writes and sudo still prompt.
  - Three docs link to files in `docs/old/`, which git ignores.

## How it was checked

**By the subagents, in copies of the repo:**

- Tests, vet and lint for each area.
- Old and new code were run next to each other on random input for the riskier changes: 65,034 commands and 48,004 full checks for the guard, 1,500 random TUI sessions, about 820,000 lines of dialog output, 400,000 streams. The only differences are listed above.
- Small faults were put into the code to compare the old and new tests: 426 for the agent, 459 for LLM and tools, 211 for the guard, 49 for the TUI. The new tests catch everything the old ones catch.

**Again, for the review:**

- All patches but infra were merged in one copy. There were 5 small conflicts. Build, `go vet` (darwin, linux, windows, e2e tag), lint, `go test` and `go test -race` pass.
- The production changes were read for session, cmd, agent and guard, and the main files of the other areas.
- The TD-B1 crash and its fix were run. TM-B1, IN9 and the main docs claims were checked in the code.

**Not checked:**

- No run with a live model. The e2e tests only compile.
- Windows code was compiled and vetted, but its tests were not run.
- `docker/denylist-test.sh` was not run.
- The table of removed tests was not checked row by row a second time. Read it when the change is made.

## Suggested order

Change production code first, against the old tests, and clean up the tests after that. Then the old tests check the new code.

1. **Bugs:** TD-B1, TM-B1, TR-B1 and CM-B1, each with a test.
2. **Fast tests:** IN9, CM7 with CM8, TM-T2, and the fix for TR-B2. Everything after this is quicker to check.
3. **Low-risk production changes,** one commit for each area.
4. **Medium-risk production changes,** one commit each: TR1, LT2, AG1, GU5, CM1. Then run the `gohome-full-test` skill on both wire formats.
5. **Test clean-ups,** one commit for each area. Infra goes last, because it touches the same TUI test files.
6. **Docs and `denylist-test.sh`.**

**Flowchart:** AG1, GU2, LT2, TM1 and IN3 move an anchor or change the page. Regenerate `docs/design/` in the same commit. ADR-010 names `common.StreamRequest` once, so LT2 needs a name change there. No finding contradicts an ADR.

**Patches:** the trial patch of each area, the merged one and the TD-B1 fix are in `scratch/simplify-review/patches/`. Git ignores that folder, so they exist on this machine only. They are trial code: use them as a start, not as a finished change.

## Decisions (2026-12-27)

1. **Scope:** all steps, one commit for each area or medium-risk change.
2. **GU6 and GU7** (guard, +23 lines): skipped. GU6 saves about 1.4 ms at startup, and GU7 adds risk to safety code for little gain.
3. **Linux release binary (IN-B2):** build with `CGO_ENABLED=0`, as the Docker images already do. Host and user names are then looked up by Go code.
4. **Three tests stay:**
   - `TestCompact_SplitStepsBackOverAllToolMessages`: no other test covers it.
   - `TestApprovalEvent_NoPasswordField`: it guards the sudo password by name.
   - The 3-second limit in `TestWire_IdleTimeoutFromConfig`: without it, a broken setting hangs the test. (Done as a 10-second limit in the shared `collect` helper, so all wire tests have one.)
5. **`validateHistory`** (session report, B2): kept.
6. **IN10** (shared build workflow): not now, because the release path can only be tested with a tag.
7. **LT-B1 and LT-B2** (`web_fetch` and `read` stop early without a note): added to `docs/FOLLOWUP_TASKS.md`.
