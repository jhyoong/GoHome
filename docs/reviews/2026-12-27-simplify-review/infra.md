# Area: infra (prefix IN)

Scope at `be8bada8`: the test infrastructure of `gohome/internal/tui`, test helpers across the repo, `.github`, `docker/`, `.golangci.yml`, `go.mod`, the user docs and `AGENTS.md`. Paths without a folder are in `gohome/internal/tui`.

## 1. Summary

- No production Go code is in this area. **Test code: -648 lines** (the `_test.go` files of `internal/tui`: 27,133 to 26,485, measured), and one dependency fewer (`teatest`). IN1 to IN9 were built together in a scratch copy.
- The flowchart and the gallery can say the same with less hand-written data. All checks that `AGENTS.md` describes stay, and were tested with mutations. The gallery page is byte-identical. The flowchart page has the same lines in another order, plus two arrows that are missing today (IN-B1).
- CI: the TUI package takes 407 of the 501 seconds of the macOS race run, and 239 of 293 on Ubuntu (run 52061839092). **IN9 is one changed line and the best item here:** one test takes 99 of 223 s with `-race` on this Mac, and 8 s after the change. With all items the package takes 107 s.
- Docs: 9 wrong or stale statements and 11 facts that are written in several places (section 5).
- Largest behaviour finding: the Linux release binary is linked to glibc, although the README says that it has no external runtime dependencies (IN-B2).

Checked on the copy: `go test ./gohome/...`, the TUI tests with `-race`, `go vet` for darwin, linux, windows and the e2e tag, `golangci-lint` 0 issues for the package, `go mod tidy -diff` clean, golden files unchanged, coverage 96.5% before and after with the same 202 uncovered blocks.

Trial copy: `<scratch>/infra` (own git history). Full diff: the patch of this area in `scratch/simplify-review/patches/`. The tui-render trial edits some of the same test files (`chat_test.go`, `sanitize_test.go`, `model_keys_test.go` and others), so apply one after the other.

## 2. Findings: TUI test infrastructure

### IN1. The flowchart anchor check parses whole packages again for each node

- **Where:** `flowchart_anchor_test.go` `fcPkgFiles` :48, `parseAnchor`, `recvString` :111, `resolveAnchor` :128; `flowchart_coverage_test.go` `mustFcLists`, `fcLists`.
- **Needless:** `resolveAnchor` parses every file of the package for each of the 300 nodes. `recvString` is a hand-written `types.ExprString`.
- **Change:** a map keeps the parsed files of each folder. `anchorExists(t, anchor)` replaces `parseAnchor`, `resolveAnchor` and `recvString`.
- **Lines:** -42 (measured). **Time:** `TestFlowchartAnchors` 1.10 s to 0.02 s. With `-race` 8.7 s to under 1.5 s.
- **Behaviour:** the same, and stricter in one point: a node without an anchor now fails. All 300 nodes have one.
- **Risk:** low. **Verify:** renaming an anchored function in the copy made the test fail. **Tried.**

### IN2. `TestFlowchartLists` repeats what two other tests already prove

- **Where:** `flowchart_coverage_test.go:13`, and the walkers `constsOfType`, `varStrings`.
- **Repeated:** the test holds a second hand-written copy of seven lists, and the sizes of three more. `TestFlowchartCoverage` fails when the code has a value that no node covers. `TestFlowchartCoversKnown` fails when a node covers a value that the code does not have. Together they mean that the two sets are equal, so the copy adds nothing. Today a new tool or slash command needs an edit in both places.
- **Change:** remove the test. One `eachValue` walker serves `constsOfType` and `varStrings`.
- **Lines:** -71 (measured).
- **Why no check is lost** (each tried in the copy, each one fails as it should): a new slash command, a new event kind, a renamed tool, each of the four list readers returning nothing, and a list left out of the map.
- **Risk:** low. **Tried.**

### IN3. Edges that `Covers` already states

- **Where:** `flowchart_nodes_*_test.go`, `flowchart_types_test.go` `fcAll`.
- **Repeated:** 38 edges only say "one arrow to the node of each slash command, tool, stream event, headless policy, background policy". The nodes say that already in `Covers`.
- **Change:** a five-row table `fcFans` (`{"ui_slash", "slash"}`, `{"d_exec", "tool"}`, ...) and a loop in `fcAll`.
- **Lines:** -27 (38 edges out, 19 lines in, `fcModel` removed because `sizedModel` does the same; measured).
- **Behaviour:** the page has the same lines in another order, plus the two arrows of IN-B1. A new command or tool gets its arrow by itself. `docs/design/flowchart.html` must be regenerated in the same commit.
- **Risk:** low. **Tried.**

### IN4. One scene type for snapshots, flowchart and gallery

- **Where:** `tui_snapshot_test.go`, `gallery_test.go`, `flowchart_nodes_app_test.go`, `flowchart_nodes_guard_test.go`, `flowchart_nodes_subagent_test.go`.
- **Repeated:** the three users build the same screens with three function shapes. The repair wizard, the clipboard paste, `/systemprompt`, `/skills` and the settings editor are each set up twice. 25 snapshots start with `m := newSized()`, and seven of them only add entries. The gallery writes `sel: -1` 24 times, although 0 already means "no key press".
- **Change:** `type scene = func(*tui.Model) *tui.Model`, already the type of `fcScreen.Build` and `galleryState.build`. `snap(name, scene)` and `snapAt(name, w, h, scene)`, `entries(...)`, and shared scenes `fcRepairWizard`, `fcPasteImage`, `fcSystemPrompt`, `fcSkills`, `fcConfigEditor`. `subagentScene`, `fcBackgroundMenu` and `fcViewer` return scenes.
- **Lines:** -82 (measured: the step with IN1 to IN5 is -359, and this is what is left after the other four).
- **Behaviour:** golden files and `gallery.html` are byte-identical. **Risk:** low. **Tried.**

### IN5. ANSI to HTML with the parser that is already a dependency

- **Where:** `ansihtml_test.go`.
- **Repeated:** a hand-written scanner for escape sequences, colour parameters and the 256 colour table. `charmbracelet/x/ansi` (a direct dependency) has `DecodeSequence`, `ReadStyleColor` and `IndexedColor`.
- **Change:** use them. The nine tests become one table that compares the whole output, not only a part of it.
- **Lines:** 308 to 171, -137 (measured). **Behaviour:** both pages are byte-identical. **Risk:** low. **Tried.**

### IN6. One writer for the two generated pages

- **Where:** `gallery_test.go` `TestGallery`, `flowchart_html_test.go` `TestFlowchart`.
- **Change:** `writePage(t, on, name, page)` holds the skip and the write. The two `if n.Anchor != ""` branches go, because every node has one.
- **Lines:** -19 (measured). **Risk:** low. **Tried.**

### IN7. Use the helpers that exist (package `tui`)

- **Where:** 22 test files, most in `routing_test.go`, `sudo_prompt_test.go`, `subagent_link_test.go`, `steer_pending_test.go`, `chat_test.go`.
- **Repeated:** `m.Update(AgentEventMsg{SessionID: x, Ev: agent.Event{..., SessionID: x}})` where `sendEv(m, x, agent.Event{...})` exists (55 places); `typeRunes` and Enter where `submit` exists (38); `New(nil, "")` and a window size where `sizedModel` exists (20); a 3-line view check where `requireView` exists (15). `ctrlDMsg`, `seRune` and `windowSizeMsg` are second copies of `ctrlD`, `runeKey` and `sizedModel`.
- **Lines:** -176 (measured, by script). `sendEv` also builds the diff of an `edit` call, so calls with an `edit` tool were left as they are.
- **Risk:** low. **Tried.**

## 3. Tests: merges, removals, time

### IN8. Drop `teatest`: five tests, one pre-release dependency

- **Where:** `tui_test.go` :14, :62, :92, :144 and `approval_test.go:33`; `go.mod:14`.
- **What they assert, and where it is now:**

| Removed | Kept |
|---|---|
| `TestInputTextareaSubmit`: typed text reaches the input channel and is drawn | `TestModelInARealProgram` (new): the same, in a real `tea.Program` |
| `TestApprovalOverlayShowsAndAllowOnce`: prompt drawn, `1` allows once | `TestApprovalKeys`: `$ ls` is drawn, and its last row presses `1`. `TestModelInARealProgram`: `1` in a real program |
| `TestPendingQueue_EnterWhileStreaming`: "Message pending", then "Queued:" with the text | `TestSendSteerAndQueue` (new): both, without waiting |
| `TestPendingQueue_DequeueOnRunDone`: the queued message is sent after the run | `TestSendSteerAndQueue`: the same steps |
| `TestSpinnerStartsOnSend`: "Sending ·" after Enter | `TestSendSteerAndQueue`: the same check |

- One test in a real program stays on purpose: the PTY tests do not run on Windows.
- **Lines:** -94 tests, -3 in `go.mod` and `go.sum` (measured with `go mod tidy`). `golden` stays, the snapshots use it.
- **Risk:** low. 20 runs with `-race` passed. **Tried.**

### IN9. The slowest TUI test keeps scrolling after it found the text

- **Where:** `approval_args_test.go:184` (`TestArgsInALowWindow`).
- **Needless:** 60 PgDn presses with a full draw for each of the 320 windows. The only use of the collected text is "does it contain `rest`".
- **Change:** `for i := 0; i < 60 && !strings.Contains(seen, rest); i++`. The assertion does not change.
- **Lines:** 0. **Time** (measured): 0.8 s, before 6.5 s (from the tui-render report). With `-race` 99 s (83 s in the second run) to 8.4 s.
- **Why no check is lost:** the loop still makes up to 60 presses when the text does not show up. With the scroll keys switched off in the copy, the test fails as before.
- **Risk:** low. **Tried.**

### Time in CI

Seconds with `-race` on this Mac, one run each on a busy machine, so read them as rough values:

| | Before | IN1 to IN8 | With IN9 |
|---|---|---|---|
| Package `internal/tui` | 223 | 184 | 107 |
| `TestArgsInALowWindow` | 99 | 83 | 8 |
| `TestMdStreamMatchesFullRender` | 33 | 28 | not measured alone |
| `TestFlowchartAnchors` | 8.7 | under 1.5 | under 1.5 |

In CI, run 52061839092: macOS 407 s of the 501 s test step, Ubuntu 239 s of 293 s, Windows (no `-race`) 47 s of 82 s. The effect there is an expectation, not a measurement. TR1 of the tui-render report halves `TestMdStreamMatchesFullRender` too.

## 4. Findings: CI, docker, go.mod

### IN10. The build jobs of CI and release are the same steps (read only)

- **Where:** `gohome-ci.yml` jobs `build` and `build-windows` (:60-107), `release.yml` job `build` (:27-76).
- **Repeated:** checkout, setup, build for four targets, size guard, upload. They differ only in the version, the strip flags and the artifact names.
- **Change:** one reusable workflow `build.yml` (`on: workflow_call`, inputs `version` and `strip`) with the matrix of `release.yml`. CI calls it unstripped, the release stripped, as today.
- **Lines:** about -45 (estimated). **Cost:** CI then uses three Ubuntu jobs in place of one.
- **Risk:** medium. The release path can only be tested with a tag. Do it only when these files change anyway.

### IN11. Settings of the denylist test (read only)

- **Where:** `docker/denylist-test.sh:56-69` against `docker/settings-llm.json`.
- **Repeated:** the same model settings, with another host and config name.
- **Change:** `sed 's/localhost/test-llm/' "$ROOT/docker/settings-llm.json" >"$WORK/seed/settings.json"`.
- **Lines:** -14 (estimated). **Difference:** the test then also gets `maxTokens` 4096, as the image has. **Risk:** low, but the script needs Docker and was not run.

### Small

- `.gitattributes`: `* text=auto eol=lf` already covers the six lines below it (-8 lines).
- `release.yml` runs the tests that CI ran on the same commit. This is a safety check before a release, so it stays.

### `go.mod`

- `go mod tidy -diff` is clean. Every direct dependency is imported. Only `teatest` can go (IN8).
- Used for one thing each, and kept: `atotto/clipboard` (writing on Windows only), `dlclark/regexp2` (the Raku lexer), `x/exp/golden` (snapshots), `colorprofile` (`tuitest`), `bubbles` (the text fields of the prompts).

## 5. Docs

### Wrong or stale

| # | Statement | Where | What is true |
|---|---|---|---|
| D1 | A question from a subagent "starts with its session ID" | `APPROVALS.md:47` | The title names the task (`promptSource`, `approval.go:221`). `MANUAL_TESTING.md` Q4 and ADR-035 say so too |
| D2 | `--yolo` starts "with all approval prompts disabled", `/yolo` "skip all approval prompts" | `USAGE.md:17`, `:115`, also `main.go:27` and `help.go` | Config writes still prompt and sudo still asks for the password (`APPROVALS.md:41`, ADR-034) |
| D3 | `e` edits the "suggested shell pattern" | `USAGE.md:64` | Also the host of a `web_fetch` rule (`APPROVALS.md:76`) |
| D4 | The key table has no `Tab` for the full command in the sudo password dialog | `USAGE.md:60` | It exists (`model_approval.go:200`, `help.go`) |
| D5 | Troubleshooting covers "Windows Defender" | `README.md:131` | The file has four topics |
| D6 | "no external runtime dependencies" | `README.md:3` | Not for the Linux release binary (IN-B2) |
| D7 | "A reply containing `]:` falls back to a full render" | `MANUAL_TESTING.md:67` | Only a reply with a real link definition does (`markdown_stream.go:36`) |
| D8 | Title "PRs 86 ... to 111", and an intro that stops at section 12 | `MANUAL_TESTING.md:1-26` | Section 13 covers #122, and rows BG22 and BG23 cover #120 and #121. The PR list and "What changed" (:44-70) repeat the changelog and can go, about 50 lines |
| D9 | Links to `docs/old/...` | `ADR.md:469`, `FOLLOWUP_TASKS.md:13`, `MANUAL_TESTING.md:126` | `.gitignore` leaves out `docs/old/*`. Only one file of that folder is in git, so these paths are dead in every other clone. The 12-12 and 12-15 reviews also point there |

Also missing: `GOHOME_DEBUG` is only in `AGENTS.md:142`, although `TROUBLESHOOTING.md` sends users to the log.

### The same fact in several places

| Fact | Places | Keep in |
|---|---|---|
| Yolo still asks or refuses config writes and sudo without a password | `APPROVALS.md:37`, `:41`; `BACKGROUND.md:12` and again `:16`, `:45`; `HEADLESS.md:10`, `:56`; `CONTROL.md:276` | `APPROVALS.md`. In `BACKGROUND.md` the table and the paragraph below it say the same |
| A timeout is never retried, and why | `CONFIGURATION.md:149`, `:150`, `:195`, `:222`, `:239`; `TROUBLESHOOTING.md:27` | `CONFIGURATION.md`, "Timeouts" |
| Percentage and leftover mode | `CONFIGURATION.md:371-383`: the table, "Modes" and "Example" | the table (about -9 lines) |
| The five `autoCompact*` settings as JSON | `CONFIGURATION.md:98-102` and `:359-368` | the full example |
| `--image` and the JSONL `images` field | `USAGE.md:24`, `:140`, `:141`; `HEADLESS.md:14` | `USAGE.md`, "Images" |
| Image formats and limits | `USAGE.md:135`; `CONTROL.md:100` | `USAGE.md`. `CONTROL.md` is a contract, so a copy there is fine |
| `GOHOME_SUDO_PASSWORD` is read, removed, and forgotten after a rejection | `HEADLESS.md:52`; `CONTROL.md:31`, `:178` | `HEADLESS.md` |
| Headless refuses a held or parked session, exit 1 | `HEADLESS.md:18`; `BACKGROUND.md:24`, `:39` | `HEADLESS.md` |
| The denylist step also turns the patterns on again after `"shell": []` | `APPROVALS.md:118`; `CONFIGURATION.md:420` | `APPROVALS.md` |
| Do not strip Windows builds | `README.md:56`; `AGENTS.md:18`; `MANUAL_TESTING.md:40`; `release.yml:48` | `AGENTS.md` |
| `CI fails if the generated pages are stale` | `AGENTS.md:36`, `:123`, `:150` | once |

`AGENTS.md`: every file, type and function it names exists, and the interfaces match the code. The links and anchors between the docs all work. The interpreter and wrapper lists in `APPROVALS.md` and the event names in `CONTROL.md` match the code.

History folders: only the `docs/old` links (D9) mislead.

## 6. Bugs and behaviour changes (not in the totals)

- **IN-B1. Missing arrows in the flowchart.** `ui_systemprompt`, `st_logind` and `t_image` have no arrow at all, and `ui_background` has none from the slash command node. No test looks for this. IN3 fixes the two slash commands. The other two need an edge by hand, and a small test "every node has an edge" would keep it that way.
- **IN-B2. The Linux release binary needs glibc.** `release.yml` builds it on Ubuntu with cgo on. `file` on the v1.0.0-dev6 asset says "dynamically linked, interpreter /lib64/ld-linux-x86-64.so.2", and `go version -m` says `CGO_ENABLED=1`. It will not start on Alpine and other systems without glibc. The Docker images and both docker scripts build with `CGO_ENABLED=0`. Fix: `CGO_ENABLED: 0` in the build step of `release.yml` and `gohome-ci.yml`. This changes how host and user names are looked up (Go code in place of glibc), so it needs a decision.

## 7. Checked and left alone

- **Hand-written node labels, areas and the other 447 edges:** they are the content of the page. Taking the area from the ID prefix saves no line, and `vw_` and `b_` nodes are in two areas.
- **`TestFlowchartData`, `...DataRejects`, `...AreasHaveNodes`, `...Screens`, `...Deterministic`, `...HTMLStructure`:** each checks something else.
- **Two test packages in one folder (`tui` and `tui_test`):** this is why `sizedModel`, `sendEv`, `sendReq` and `requireView` exist twice. Moving the 25 `tui_test` files into `tui` would also remove most of `export_test.go`, about 100 lines, but it touches nearly every line of those files.
- **Helpers across packages:** `readFile`, `mustJSON` and `writeFile` are 4 to 9 lines each. A new shared package would save almost nothing. The two `writeTestPNG` already use `imagetest`. `openTestWriter` and `holdLock` in `session` cannot import `sessiontest` (import cycle). The rest is in the session, cmd, agent, guard and llm-tools reports.
- **`go vet` next to the `govet` of golangci-lint:** nearly the same checks, 6 to 28 s for each system. Left, because the lint version and the Go version can differ.
- **The four setup lines in each job:** a composite action needs the checkout first and saves about two lines each.
- **`docker.yml`** builds the image twice, once to test it and once for both platforms. The layers are cached, and the test must come before the push.
- **`dev.sh` and `denylist-test.sh`** both map the Docker architecture (5 lines). A shared file is not simpler.
- **`docs/ADR.md`** was reviewed against the code on 2026-12-26. I read it in part, for contradictions with the user docs, and found none besides D9.
