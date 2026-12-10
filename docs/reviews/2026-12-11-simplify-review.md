# Simplify review (2026-12-11)

A second pass over the whole project to find code that can be removed or made simpler: reuse, simplification, wasted work, and fixes at the wrong level. Line numbers refer to `main` at commit `a8cdebb` (the clipboard paste merge, #93). The Go code there is the same as `feat/clipboard-paste` at `7f1f9ec`, where the review ran.

The first pass (`docs/reviews/2026-12-09-simplify-review.md`) is fully merged in #90. Most findings here are in code added after it: image input (#92, ADR-022), the vision check, and clipboard paste (#93, ADR-023). Items that the first pass turned down were not proposed again.

## How the project was checked

- Four read-only review passes, one angle each: reuse, simplification, efficiency, altitude (special cases that belong in a shared mechanism). Each covered all production Go under `gohome/` and the CI files. Tests were checked only for copies of shared test helpers.
- `golangci-lint` with `dupl` (thresholds 60, 50, 40), `unparam`, `gocritic`, `nilnil`, `funlen`, `gocognit` and `unused` on top of the normal set. No production `dupl` hits at 60 or 50.
- Each "unused", "only one caller" and "same as" claim was checked with grep. The main claims were checked again by hand: the two save functions, the usage sum, the three bidi lists, `summaryFor` running twice, the second session listing in `/resume`, the startup model check, the classifier and compaction stream handling, and the `/resume` delete path.
- Render benchmarks at the review commit: `BenchmarkWheelStep` 60 µs/op with 7 allocs, `BenchmarkStreamingRender/incremental` 10.5 ms/op.

## Decisions

- **A. One image field.** `common.Block` holds images in one field, `Images []ImageRef`, for both user image blocks and tool results. The `Image *ImageRef` field and its `image` JSON key go. Image input is in no release yet (latest tag `v1.0.0-dev2`), so there is no migration code (see the "no old-version compat" rule). A session saved before this change that holds a user image loads with an empty image block, and the next request fails with "image block without image". Only sessions from the image and clipboard branches and `main` since #92 are affected.
- **B. `/compact` is a field, not a string.** `agent.UserInput` gets `Compact bool`. Today a headless JSONL message whose text is exactly `"\u0000/compact"` starts a compaction; after the change it is sent as normal text. This is a fix. ADR-013 is updated to match.
- **C. Early stream retries in one place: not in this pass.** Moving the "retry a stream that fails before any output" logic from `Turn` into `common.StreamRequest` changes behavior for compaction and the classifier. It is follow-up 164.

## Rules for every step

Same as the first pass. One branch (`refactor/simplify-2`), one commit per step or sub-step. Before the next step:

1. `go vet ./gohome/...`, `golangci-lint run ./gohome/...` and `go test -race ./gohome/...` pass. `go vet -tags e2e ./gohome/test/e2e/` compiles. The Windows-only files build (`GOOS=windows go vet ./gohome/...`).
2. The TUI golden files and `docs/design/*.html` regenerate with no diff, except where a step moves a flowchart anchor on purpose (step 4, `t_image`) or changes a label (step 3.5, `st_vision`).
3. Test coverage per package does not drop below the step 0 baseline.
4. Changes on the render path are checked with `BenchmarkWheelStep` and `BenchmarkStreamingRender`, and must not be slower.
5. Flowchart anchors keep their names unless a step says otherwise. In this plan: `clipboard.Save` (`ui_clip_image`), `slashYolo`, `(*Agent).recordToolResult` (`d_result`, `d_result_err`), `common.WithoutImages` (`t_images_off`), `(CompactConfig).shouldCompact`, `applyModelConfig` (`ss_model`), `vision.Detect` (`st_vision`), `(*Whitelist).AddProject` (`g_always`), `CompactNow` (`ui_compact`).
6. No new dependencies (size guard, follow-up 129).
7. At the end: a live test of the binary with the `gohome-full-test` skill, including a clipboard paste and an image on both wires.

## Plan

### Step 0: baseline

- Record `go test -coverprofile` per package and the two benchmark results.

### Step 1: image and clipboard code

1. **One save-by-hash helper.** `image.save` (`internal/image/image.go:191-213`) and `clipboard.Save` (`internal/clipboard/save.go:16-50`) do the same steps: SHA-256 name (first 16 hex characters plus the extension), reuse the file if it exists, `MkdirAll` 0700, `CreateTemp`, write, close, rename.
   - Export `image.SaveByHash(dir string, data []byte, ext string) (path string, existed bool, err error)`. It refuses an empty `dir`.
   - `Process` (`image.go:150-154`) calls it. `clipboard.Save` keeps its name and becomes `filepath.Abs`, `SaveByHash`, then `os.Chtimes` when the file existed.
   - Drop `errNoClipboardDir` and its branch (`tui/clipboard_paste.go:17-19, 53-56`), the empty-folder check in `Process` (`image.go:110-112`), and the `ImageDir() == ""` part in `tools/read.go:118` (keep `s == nil`). Error text changes only in states production never reaches.
   - Export `image.MaxSourcePixels` and use it for `maxDIBPixels` (`clipboard/dib.go:14-15`).
2. **Linux clipboard type choice** (`clipboard/parse.go:13-41`, `read_unix.go:62-87`). Replace `pickType`, `fallbackType` and the re-read branch with one pure helper, `offeredTypes(types) []string`, that returns the offered types from `[text/uri-list, image/png]` in that order. `Read` loops over them: a URI list with files returns the files, an empty one moves to the next type, non-empty PNG data returns the data, else `ErrEmpty`. The Windows reader already works this way. Drop the `TrimSpace` calls: `types` comes from `strings.Fields`. Keep a unit test for the order on `offeredTypes`.
3. **macOS reader uses `run`.** Move `run` (`read_unix.go:90-107`) to a file with `//go:build !windows` and call it from `read_darwin.go:59-70`. One change in error text: an `osascript` failure with no stderr gets an `osascript: ` prefix.
4. **Windows `openClipboard` and `dropFiles`** (`read_windows.go:106-193`): one retry loop that checks the context once per try, one `runtime.UnlockOSThread`, and one `clipboardData(format)` helper shared by `formatBytes` and `dropFiles`.
5. **One image field (decision A).** Remove `Block.Image` (`llm/common/types.go:39-41`). `userBlocks` (`agent/run.go:253`) sets `Images: []common.ImageRef{ref}`. Update the readers: `anthropic/request.go:189-193`, `openai/request.go:228-233`, `common/image.go:70, 102`, `tui/history_convert.go:22`, `agent/compact.go:97-107, 362-364`, `session/images.go:24-32`. Each walk reads one field. About 16 test files change.
6. **`WithoutImages`** (`common/image.go:67-124`). With one field, `HasImages` and `WithoutImages` test `len(b.Images) > 0`. Drop the `changed` flag and the lazy prefix copy: skip a message with no images, else build its blocks in one pass.
7. **`ImageRef.MissingText()`** next to `placeholder()` in `common/image.go`, used by `anthropic/request.go:59` and `openai/request.go:72` for `[image missing: <path>]`.
8. **Small items in `internal/image`.**
   - `check` returns only `error`; both callers drop the other three values (`image.go:56-87, 62, 118`).
   - Unexport `Check`; its only caller outside tests is `CheckPaths`.
   - `closes` becomes `slices.Contains(runes[i+1:], r)` (`paths.go:98, 116-125`).
   - One `resized` variable for `nw != ow || nh != oh` (`image.go:132, 157`).
   - `math.Min` becomes the built-in `min` (`image.go:173-174`).
9. **`--image` flag.** `flag.Func` in place of the `imageFlags` type (`cmd/gohome/headless.go:100-108`, `main.go:32, 36-38`). The `-h` output stays the same.

### Step 2: helpers repeated across packages

1. **`common.Usage.Total()`.** Replaces the sum of the four token fields in `agent/compact.go:31, 59` and `tui/statusbar.go:31-35`. `contextTokens` and its 4 callers use the method. `chat.go:652`, which sums only the cache fields, stays.
2. **One bidi check.** Export `tools.IsBidiControl` (`tools/clean_text.go:62-67`). `tui/sanitize.go:71-76` (`isBidi`) and `guard/suggest.go:118-119` use it. The three lists are identical today and kept in sync only by comments. Only the bidi test is shared; the two text cleaners keep their own rules (follow-up 147).
3. **`session.Create`.** One helper that builds the session and its path and sets its image folder, used at `cmd/gohome/app.go:196-198`, `cmd/gohome/sessions.go:141-143` and `agent/spawn.go:61-68`. `Load` keeps its own `SetImageDir` line. A new creation site can then not forget the image folder.

### Step 3: structure in `agent`, `cmd/gohome` and the TUI

1. **Startup and shutdown in one place.**
   - `newApp` builds `a.state` after `openSession` and applies the model when the wizard is not pending. This removes the error branches in `cmd/gohome/tui.go:51-58` and `headless.go:178-182`: `startupPlan` has already run the same checks on the same model, so they cannot fire.
   - One `(*app).finish(reason, stderr)` for shutdown: emit `SessionEnd`, `closeWriter`, `removeBlank` (`tui.go:229-231`, `headless.go:154-157`).
   - After the frontend takes over, set `a.sess` and `a.writer` to nil, so a session left with `/new` or `/resume` can be freed.
2. **One model check: `config.ResolveModel(name, mc)`.** It runs `ResolveThinking` and `ValidateMaxTokensField` and applies the `maxTokens` default.
   - Used by `CheckModel` and `globalBroken` (`config/startup.go:22-25, 65-70`) and by `applyModelConfig` (`cmd/gohome/app.go:277-290`).
   - `applyModelConfig` drops its own default and its `contextWindow` check (`app.go:284-286`); `Settings.validate` (`config.go:412`) already requires it at load. `TestApplyModelConfig_ContextWindowRequired` goes.
   - Drop the `default:` case of `pickModel`, which cannot run after `startupPlan`.
   - `config.CheckThinkingBudget(budget, maxTokens)`, shared by `ResolveThinking` and the setup wizard (`tui/config_wizard.go:251-258`). Keep the wizard's error wording.
   - The agent's 4096 fallback (`agent/state.go:126-133`) only runs in tests. Leave it.
3. **Tool results in `run.go`.**
   - `recordToolResult(sess, id string, res tools.Result, elapsed time.Duration)` in place of separate content, images and error arguments (`run.go:107, 113, 120, 131, 384`).
   - The three skip branches (cancelled, steer, invalid input, `run.go:103-122`) pick their message in one switch and pass `errorResult(msg)` (`run.go:354`).
   - `defer a.emit(sess.ID, Event{Kind: EventRunDone})` in place of the 5-line deferred func (`run.go:31-35`), as `compact.go:149` does.
4. **`/compact` as a field (decision B).** Add `Compact bool` to `agent.UserInput` (`agent/events.go:51-54`). `runOnce` checks `in.Compact` (`cmd/gohome/loop.go:84`). `sendInputCmd` takes an `agent.UserInput`, and `/compact` sends `UserInput{Compact: true}` (`tui/model_slash.go:124`). Remove `agent.CompactRequest` (`agent/compact.go:139-142`) and update the two comments in `loop.go:15, 73`. Update `tui/routing_test.go:452`, `cmd/gohome/main_test.go:578`, and the ADR-013 line "The TUI sends it as `agent.CompactRequest` on the input channel". Add a headless test: a JSONL message with text `"\u0000/compact"` is sent as text.
5. **Model switching in the TUI.**
   - One local `activate(name)` in `runTUI` that calls `activateModel` and then `vision.check`, used at startup, `/model` and the wizard save (`cmd/gohome/tui.go:49-59, 86, 101, 121-125, 201-209`).
   - One `Model.SetActiveModel(cfgName, modelName string, contextWindow int)` in place of separate `SetModelName`, `SetConfigName` and `SetContextWindow` calls, also used by `setModel` (`tui/model_slash.go:253-258`). Drop the two guards for a context window of 0 or less (`model.go:423-428` and `setModel`): `contextWindow` is always above 0 after load.
   - At startup with the wizard pending, still show the config name.
   - Update the `st_vision` label, which lists the three call sites.
6. **TUI fields copied from settings.**
   - Read `m.settings.RenderThrottleMs` (`model_agent.go:379-381`) and `cmp.Or(m.settings.ContextWarnPct, config.DefaultContextWarnPct)` and the same for crit (`model_agent.go:514-517`). Drop `contextWarnPct`, `contextCritPct`, `renderThrottleMs`, `SetContextThresholds` and `SetRenderThrottleMs` (`model.go:194-195, 251, 316-317, 386, 430-436`). Tests set `m.settings` directly.
   - Work out the project name from `cwd` in `statusBar`, and drop `projectDir` and `SetProjectDir` (`model.go:199, 341-344`, `statusbar.go:83, 88-91`, `cmd/gohome/tui.go:78`). Drop the `m.cwd != ""` guard before `shortenPath`, which returns "" for "".
7. **Home folder.** Pass `home` from `main` in `appOptions`. Use `filepath.Join(home, "settings.json")` and drop the second `os.UserHomeDir` in `config.DefaultGlobalPath` (`config.go:481-489`) and its error branch, which cannot run (`app.go:84-87`). Make `DefaultGlobalPath` take `home`, or remove it.
8. **Whitelist rule checks.** `guard.NormalizeRule(tool, pattern string) (rule, warn string, err error)`: shell runs `NormalizePattern` then `ValidatePattern`; `web_fetch` runs `NormalizeHost`. Used by `AddProject` (`guard/persist.go:28-46`) and the two approval sites (`tui/model_approval.go:60-86, 196-206`). Drop the redundant `NormalizePattern` call at `model_approval.go:63-66`.
9. **Session ID on events.** The TUI and headless frontends set `ev.SessionID = sessionID` in `Emit`. `cmd/gohome/loop.go:52-56, 121-131` stops setting it by hand. The vision notice (`cmd/gohome/vision.go:69-72`) then carries its session ID too.

### Step 4: wasted work

1. **Image bytes on each request.** Each request copies every image's base64 text 2 to 3 more times than needed, on every turn and every early retry.
   - Replace `ImageRef.Base64() (string, error)` with `ImageRef.Data() ([]byte, error)` (`common/image.go:42-49`).
   - Anthropic: `anthropicImageSource.Data` becomes `[]byte`; `encoding/json` writes it as standard base64 into its buffer (`anthropic/request.go:44-65`).
   - OpenAI: `base64.StdEncoding.AppendEncode([]byte("data:"+mt+";base64,"), data)`, one buffer (`openai/request.go:68-78`).
   - The JSON bodies are byte-identical. The anchor of `t_image` moves to `internal/llm/common.(ImageRef).Data`; regenerate `docs/design`. `TestImageRefBase64` changes. Fits ADR-022: bytes are read from the copy when the request is built and are not kept.
2. **`/resume` lists sessions twice.** Choosing a session runs `session.List` again to find the path of the chosen ID (`cmd/gohome/sessions.go:104-114`), on the Update goroutine. Make `SetOnSelect` pass the `Listing` (as `SetOnDelete` already does) and `ResumeSession` take the path. Only change: a file deleted between opening the browser and choosing it gives `Load`'s open error, not `session "x" not found`.
3. **`summaryFor` runs twice per tool call** (`guard/check.go:48, 72`). Compute it once in `Check` and pass it to `check`.
4. **Vision probe** (`cmd/gohome/vision.go:42-73`). Return before starting a probe when the model config was already warned (bump `gen` first). Keep a cancel func and cancel the previous probe on the next switch. Both kinds of result are dropped today.
5. **Optional, low value.**
   - `read` opens a text file twice: `IsImage` and then `Execute` (`tools/read.go:61, 74`, `image.go:90-103`). Open once, peek 512 bytes.
   - `LoadChildren` parses each child file's header and then loads it (`session/list.go:75-92`). `spawnChild` opens every earlier child file to find used IDs that the file names already give (`agent/spawn.go:52-55`).
   - `dibToPNG` works out the shift and width of each colour mask for every pixel (`clipboard/dib.go:97-134`). Compute them once and write to `img.Pix` directly. Keep the default PNG compression, so the saved file names do not change.

### Step 5: small items

- `SetClipboardReader` (`tui/clipboard_paste.go:31-34`) moves to `tui/export_test.go`; only tests call it.
- Unexport `config.SkeletonJSON`, `session.ProjectSlug`, `guard.IsSudoCommand` and `tui.SpinnerTickCmd`; only their own package uses them.
- `session/list.go:273-276` becomes `return true, os.RemoveAll(ImageDirFor(path))`.
- `slices.Clone` in `clipboard/read_windows.go:181-182`.
- `strings.TrimRight(home, "/"+string(filepath.Separator))` in `tui/statusbar.go:45-48`.
- `slashYolo` and `toggleAuto` share one toggle helper (`tui/model_slash.go:87-98, 432-444`). `slashYolo` keeps its name.
- Fix the stale comment at the top of `clipboard/read_test.go:1-4`: readers exist on all three systems; the test is darwin-only because it drives `osascript`.
- CI: one workflow-level `LDFLAGS` env, so the Windows build step (`gohome-ci.yml:94`) stops writing the flags inline.

### Step 6: tests

- One test-only package `internal/image/imagetest` with `PNG(t, w, h) []byte`, `WritePNG(t, path, w, h)` and `HugePNG(w, h) []byte`. It replaces 8 PNG writers (`tools/read_test.go:214`, `tui/clipboard_paste_test.go:21`, `agent/images_test.go:20`, `image/image_test.go:38`, `headless/frontend_test.go:250`, `clipboard/save_test.go:16`, `cmd/gohome/headless_test.go:192`, the inline block in `cmd/gohome/loop_test.go:37-47`) and 2 hand-built PNG headers (`tools/read_test.go:258-275`, `image/image_test.go:181-195`). The anthropic and openai `writeImage` helpers stay (first-pass decision on wire test helpers).

## Not in the plan

- **The `imagesOff` local in `agent/turn.go:40-44, 128-131`.** It could be derived (`HasImages` is false after `WithoutImages`), but it also stops an endless retry loop if that ever breaks. Keep.
- **One `file://` parser** for `image.resolve` (`paths.go:42-51`) and `parseURIList` (`clipboard/parse.go:51-56`). The host and letter-case rules differ, so merging changes behavior.
- **De-duplicating paths only in `addUserMessage`.** Changes the exported `FindPaths` contract for about 5 lines.
- **A shared "first line" helper in the TUI** (`cutLabel`, `firstLineReason`, `subagentTask`) and a byte-based `tokenize`. Low value.
- **Writing the macOS clipboard PNG once.** Needs a reader API that differs by OS.
- **Faster PNG compression for Windows DIB data.** Changes the saved file names.
- **Dropping the separate `go vet` CI step** because golangci-lint runs `govet`. The analyzer sets may differ, and `AGENTS.md` lists the step.
- **The rest of the first pass's cross-package list.** The session-folder lookup, marshal-or-panic and key masking still follow different rules.
- **Early stream retries in `common.StreamRequest`** (decision C): follow-up 164.

## Problems found

Added to `docs/FOLLOWUP_TASKS.md`:

- 164: early stream retries exist only in `Turn` (decision C).
- 165: deleting a session in the `/resume` browser leaves its image folder.
