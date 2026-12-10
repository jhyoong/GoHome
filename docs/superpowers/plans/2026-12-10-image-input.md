# Image Input Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let users and the model send images to vision models from the TUI, the `read` tool and headless mode, with a warning-only vision check.

**Architecture:** A new `internal/image` package decodes, resizes and saves a copy of each image in the session's image folder and returns a `common.ImageRef` (path, media type, size). Messages carry `ImageRef`s, never bytes. The wire adapters read the copy and base64-encode it only while building a request body. A background `internal/vision` check asks the endpoint for vision support and shows one notice when none is found.

**Tech Stack:** Go 1.26.11, standard `image` packages, `golang.org/x/image` (WebP decode, `draw` scaling), Bubble Tea v2.

**Spec:** `docs/superpowers/specs/2026-12-10-image-input-design.md`

## Global Constraints

- Session JSONL never contains image bytes or base64. Only `ImageRef` fields.
- The vision check never blocks startup, model switches, or sending a message. It only shows one notice.
- Resize limits: longest side at most 1568 px, area at most 1,150,000 px. Never scale up. Keep aspect ratio.
- Source limits: file at most 20 MB (20 << 20 bytes), at most 50,000,000 px, checked with `image.DecodeConfig` before decoding.
- Output: PNG when the source is PNG or GIF or has transparency, otherwise JPEG at quality 85.
- Copy name: first 16 hex characters of SHA-256 of the encoded bytes, plus `.png` or `.jpg`.
- Image folder for session file `<dir>/<name>.jsonl` is `<dir>/<name>-images/`.
- Image token estimate: `width * height / 750` per image.
- Supported inputs: PNG, JPEG, GIF (first frame), WebP. Format is detected from content.
- Exact user-facing text:
  - Vision notice: `Vision support not detected for <modelName>. Images may be ignored or rejected.`
  - Chat line: `[image: <base name of source> <w>x<h>]`, plus ` (resized from <ow>x<oh>)` when resized.
  - `read` result: `Image: <path> (<w>x<h>)` or `Image: <path> (<w>x<h>, resized from <ow>x<oh>)`.
  - Attach failure notice: `Could not attach image <path>: <err>`.
  - Missing copy placeholder sent to the model: `[image missing: <path>]`.
  - Resume warning: `Saved images missing from this session (sent as text): <path>, <path>`.
  - OpenAI tool-image message text: `Image from tool result <toolUseID>: <source path>`.
- No migrations or fallbacks for old session files beyond what the spec says.
- Any new block kind or agent event kind needs a flowchart node in `gohome/internal/tui/flowchart_nodes_*_test.go` in the same task, then `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`.
- Run Go from the repo root. Build: `go build -ldflags "-X main.version=dev" -o bin/gohome ./gohome/cmd/gohome`.

## Review Focus

1. **Drag-and-drop path forms.** macOS Terminal pastes `/Users/x/My\ Shot.png`, iTerm2 and others paste `'/Users/x/My Shot.png'`, some paste `file:///...` with `%20`, and a sentence can end in `shot.png.`. All should attach. Tests in Task 2 (`TestFindPaths`).
2. **A path that is not a usable image.** A nonexistent file, a `.txt`, or a corrupt `.png` in a message must never stop the message from sending. Only the corrupt `.png` gives a notice. Tests in Task 5 (`TestAddUserMessage_BadImageStillSends`).
3. **Resume after the copy was deleted.** No crash. The request carries the `[image missing: ...]` text and the user sees one warning. Tests in Task 3 (`TestMissingImages`) and Task 4 (`TestTranslate*_MissingImage`).
4. **A huge image.** A file whose header says 10000x10000 is refused before decoding, with a clear reason, and does not use lots of RAM. Test in Task 2 (`TestProcess_RejectsHugePixelCount`).
5. **OpenAI wire: a tool image followed by a user message.** The extra image message merges with the next user message, so there are never two user messages in a row. Test in Task 4 (`TestOpenAI_ToolImageMergesWithNextUser`).

---

### Task 1: Image types in the message model

**Files:**
- Modify: `gohome/internal/llm/common/types.go`
- Create: `gohome/internal/llm/common/image.go`
- Test: `gohome/internal/llm/common/image_test.go`
- Modify: `gohome/internal/tui/flowchart_nodes_agent_test.go` (cover `block:image`)

**Interfaces:**
- Produces:
  - `const BlockImage BlockKind = "image"`
  - `type ImageRef struct { Path string \`json:"path"\`; MediaType string \`json:"mediaType"\`; Width int \`json:"width"\`; Height int \`json:"height"\`; OrigWidth int \`json:"origWidth,omitempty"\`; OrigHeight int \`json:"origHeight,omitempty"\`; Source string \`json:"source,omitempty"\` }`. `Path` is the saved copy. `Source` is the path the user or model gave.
  - `Block` gains `Image *ImageRef \`json:"image,omitempty"\`` (for `BlockImage`) and `Images []ImageRef \`json:"images,omitempty"\`` (for `BlockToolResult`).
  - `func (r ImageRef) Label() string`: the chat line text from Global Constraints.
  - `func (r ImageRef) Tokens() int`: `Width * Height / 750`.
  - `func (r ImageRef) Resized() bool`: original size known and different from final size.
  - `func (r ImageRef) Base64() (string, error)`: reads `Path` and returns standard base64.

- [ ] **Step 1: Create the branch and commit the spec**

```bash
git checkout -b feat/image-input
git add docs/superpowers/specs/2026-12-10-image-input-design.md docs/superpowers/plans/2026-12-10-image-input.md
git commit -m "docs: image input design and plan"
```

- [ ] **Step 2: Write the failing tests**

`TestImageRefLabel`: `{Source: "/a/shot.png", Width: 1200, Height: 800}` gives `[image: shot.png 1200x800]`. With `OrigWidth: 3024, OrigHeight: 1964` it gives `[image: shot.png 1200x800] (resized from 3024x1964)`.
`TestImageRefTokens`: 1500x750 gives 1500.
`TestImageRefBase64`: writes bytes `{1,2,3}` to a temp file and gets `AQID`; a missing path returns an error.
`TestBlockImageJSON`: a `Block{Kind: BlockImage, Image: &ImageRef{...}}` marshals to JSON that contains `"path"` and no `"data"` key.

- [ ] **Step 3: Run the tests to see them fail**

Run: `go test ./gohome/internal/llm/common/ -run 'TestImageRef|TestBlockImage'`
Expected: FAIL (undefined: ImageRef)

- [ ] **Step 4: Implement the types and methods**

- [ ] **Step 5: Add the flowchart node for `block:image`**

Add it in the agent area with the label `User or tool image: sent as base64 from the saved copy; a missing copy is sent as text`, anchor `internal/llm/common.ImageRef.Base64`, and `Covers: []string{"block:image"}`. Regenerate the docs with the gallery/flowchart command from Global Constraints.

- [ ] **Step 6: Run the tests to see them pass**

Run: `go test ./gohome/internal/llm/common/ ./gohome/internal/tui/`
Expected: PASS

- [ ] **Step 7: Commit**

```bash
git add -A gohome/internal/llm/common gohome/internal/tui docs/design
git commit -m "feat: add image blocks to the message model"
```

---

### Task 2: `internal/image` package (decode, limits, resize, copy, path finding)

**Files:**
- Create: `gohome/internal/image/image.go` (Process, Check, IsImage)
- Create: `gohome/internal/image/paths.go` (FindPaths)
- Test: `gohome/internal/image/image_test.go`, `gohome/internal/image/paths_test.go`
- Modify: `go.mod`, `go.sum` (`golang.org/x/image`)

**Interfaces:**
- Consumes: `common.ImageRef` (Task 1).
- Produces:
  - `func Process(src, dir string) (common.ImageRef, error)`: check limits, decode, resize, encode, and write the copy to `dir` (create `dir` with 0o700; write to a temp file then rename; if the target already exists, reuse it). `Source` is `src`.
  - `func Check(src string) error`: open, check size and `DecodeConfig` limits and format. Does not decode pixels.
  - `func IsImage(path string) bool`: sniffs the first 512 bytes with `http.DetectContentType`. True for `image/png`, `image/jpeg`, `image/gif`, `image/webp`.
  - `func FindPaths(text, baseDir, home string) []string`: absolute paths of existing regular files with extension `.png`, `.jpg`, `.jpeg`, `.gif` or `.webp` (any case), in order, without duplicates.
  - Constants `MaxEdge = 1568`, `MaxPixels = 1_150_000`, `MaxFileBytes = 20 << 20`, `MaxSourcePixels = 50_000_000`, `JPEGQuality = 85`.

- [ ] **Step 1: Add the dependency**

Run: `go get golang.org/x/image@latest && go mod tidy`
Expected: `go.mod` lists `golang.org/x/image`.

- [ ] **Step 2: Write the failing tests for Process and Check**

Tests build their input images with the standard encoders in a temp folder.
- `TestProcess_SmallPNGKeepsSize`: an opaque 100x50 PNG gives Width 100, Height 50, `OrigWidth` 0 (not resized), MediaType `image/png`, and the file exists in `dir`.
- `TestProcess_ResizesLongEdge`: a 3136x1000 JPEG gives Width 1568, Height 500, Orig 3136x1000, MediaType `image/jpeg`.
- `TestProcess_ResizesByArea`: a 1500x1500 JPEG gives `Width*Height <= 1_150_000`, Width == Height.
- `TestProcess_TransparentStaysPNG`: an RGBA PNG with one transparent pixel gives `image/png`.
- `TestProcess_GIFFirstFrame`: a 2-frame GIF gives `image/png` and the first frame's size.
- `TestProcess_WebP`: decode a small WebP fixture. Write it as a byte literal in the test (a valid lossless 1x1 WebP) and check for `image/jpeg` or `image/png` and size 1x1.
- `TestProcess_SameImageOneCopy`: processing the same file twice gives the same `Path` and one file in `dir`.
- `TestProcess_RejectsHugePixelCount`: a PNG whose IHDR says 10000x10000 (header only, with a correct CRC, built in the test) returns an error that contains `megapixels`.
- `TestProcess_RejectsLargeFile`: a file of `MaxFileBytes+1` bytes returns an error that contains `MB`.
- `TestProcess_NotAnImage`: a text file renamed `.png` returns an error.
- `TestIsImage`: true for PNG bytes, false for `hello`.

- [ ] **Step 3: Run the tests to see them fail**

Run: `go test ./gohome/internal/image/`
Expected: FAIL (package does not exist)

- [ ] **Step 4: Implement `Process`, `Check` and `IsImage` in `image.go`**

Scale factor: `s = min(1, MaxEdge/max(w,h), sqrt(MaxPixels/(w*h)))`, and the new sides are `max(1, round(w*s))` and `max(1, round(h*s))`. Use a scaler from `golang.org/x/image/draw` (the builder's choice). Detect transparency with the `Opaque() bool` method that the standard image types have. Register the decoders by importing `image/gif`, `image/jpeg`, `image/png` and `golang.org/x/image/webp`.

- [ ] **Step 5: Write the failing tests for FindPaths**

`TestFindPaths` is table-driven. It uses a temp `baseDir` that holds `a.png`, `My Shot.png`, `notes.txt` and `x.jpg`, and `home` set to `baseDir`:
- `look at a.png` gives `[baseDir/a.png]`
- `see a.png.` gives `[baseDir/a.png]` (trailing `.,;:!?)` removed when the raw token does not exist)
- `My\ Shot.png` gives `[baseDir/My Shot.png]` (backslash escape, skipped on Windows with `t.Skip`)
- `'<baseDir>/My Shot.png'` and `"<baseDir>/My Shot.png"` give that path
- `file://<baseDir>/My%20Shot.png` gives that path
- `~/x.jpg` gives `[baseDir/x.jpg]`
- `notes.txt missing.png` gives `nil`
- `a.png a.png` gives one entry

- [ ] **Step 6: Implement `FindPaths` in `paths.go`**

Split the text into tokens like a shell would: whitespace separates tokens, single and double quotes group, and a backslash escapes the next character (not on Windows). Then expand `~/`, decode `file://` URLs, make relative paths absolute against `baseDir`, and keep only existing regular files with an image extension.

- [ ] **Step 7: Run all package tests and the size guard**

Run: `go test ./gohome/internal/image/ && go build -o bin/gohome ./gohome/cmd/gohome && bash .github/scripts/size-guard.sh bin/gohome`
Expected: PASS, and the size guard passes. If the guard script takes other arguments, read it and pass what it expects.

- [ ] **Step 8: Commit**

```bash
git add go.mod go.sum gohome/internal/image
git commit -m "feat: image package to decode, resize and save image copies"
```

---

### Task 3: Session image folder, events and load

**Files:**
- Modify: `gohome/internal/session/paths.go`, `session.go`, `events.go`, `load.go`, and the file that holds `RemoveIfBlank`
- Modify: `gohome/cmd/gohome/app.go:197`, `gohome/cmd/gohome/sessions.go` (`newSession`), `gohome/internal/agent/spawn.go:67`
- Modify: `gohome/internal/tools/session.go` (`SessionState` gains `ImageDir() string`), and the fakes in `internal/tools/toolstest` and other tests that implement it
- Test: `gohome/internal/session/paths_test.go`, `load_test.go`, and the `RemoveIfBlank` test file

**Interfaces:**
- Consumes: `common.ImageRef`, `Block.Image`, `Block.Images` (Task 1).
- Produces:
  - `func ImageDirFor(sessionPath string) string`: `strings.TrimSuffix(path, ".jsonl") + "-images"`.
  - `func (s *Session) ImageDir() string` and `func (s *Session) SetImageDir(dir string)` (mutex-protected like `Dir`).
  - `session.ToolResult` gains `Images []common.ImageRef \`json:"images,omitempty"\``.
  - `Load(path)` sets `ImageDir` to `ImageDirFor(path)` and copies `ToolResult.Images` into the `BlockToolResult` block's `Images`.
  - `func MissingImages(history []common.Message) []string`: copy paths (from image blocks and tool result images) that do not exist on disk.
  - `RemoveIfBlank` also removes `ImageDirFor(path)` when it removes the file.

- [ ] **Step 1: Write the failing tests**

- `TestImageDirFor`: `/h/sessions/p/2026-12-10-abc.jsonl` gives `/h/sessions/p/2026-12-10-abc-images`.
- `TestLoad_ImagesRoundTrip`: write a session with a `UserMessage` that holds a text block and an image block, and a `ToolResult` with one image. `Load` gives the same refs in `History`, and `sess.ImageDir()` equals `ImageDirFor(path)`. The raw file does not contain `base64`.
- `TestMissingImages`: one ref points at an existing temp file and one at a missing path. Only the missing path is returned.
- `TestRemoveIfBlank_RemovesImageDir`: a blank session with an `-images` folder next to it. Both are removed.

- [ ] **Step 2: Run the tests to see them fail**

Run: `go test ./gohome/internal/session/`
Expected: FAIL

- [ ] **Step 3: Implement it, and call `SetImageDir(ImageDirFor(path))` at the three session creation sites**

The sites are `app.go` (new session), `sessions.go` `newSession`, and `spawn.go` (child). Resumed sessions get it from `Load`.

- [ ] **Step 4: Run the tests to see them pass**

Run: `go test ./gohome/internal/session/ ./gohome/internal/tools/ ./gohome/cmd/gohome/ ./gohome/internal/agent/`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add -A gohome/internal/session gohome/internal/tools gohome/cmd/gohome gohome/internal/agent
git commit -m "feat: session image folder and image refs in saved events"
```

---

### Task 4: Wire formats for images

**Files:**
- Modify: `gohome/internal/llm/anthropic/request.go`
- Modify: `gohome/internal/llm/openai/request.go`
- Test: `gohome/internal/llm/anthropic/request_test.go`, `gohome/internal/llm/openai/request_test.go` (or the existing test files for these builders)

**Interfaces:**
- Consumes: `ImageRef.Base64`, `Block.Image`, `Block.Images` (Task 1).
- Produces: no new exported names.

- [ ] **Step 1: Write the failing tests (Anthropic)**

Write a 3-byte file as the image copy (the bytes do not need to be a real image here).
- `TestAnthropic_UserImage`: a user message with a text block and an image block gives content `[{"type":"text",...},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AQID"}}]`.
- `TestAnthropic_ToolResultImage`: a tool result with text `Image: a.png (1x1)` and one image gives `"content":[{"type":"text","text":"Image: a.png (1x1)"},{"type":"image",...}]`. A tool result without images still sends `content` as a string.
- `TestTranslateAnthropic_MissingImage`: a missing copy gives a text block `[image missing: <path>]`.
- `TestAnthropic_PromptCacheWithToolImage`: with prompt cache on, the last tool_result block still gets `cache_control`.

- [ ] **Step 2: Write the failing tests (OpenAI)**

- `TestOpenAI_UserImage`: a user message with text and an image gives `content` as an array: `{"type":"text","text":...}` and `{"type":"image_url","image_url":{"url":"data:image/png;base64,AQID"}}`. A text-only user message still sends `content` as a string.
- `TestOpenAI_ToolImageAddsUserMessage`: a tool message with two results, one of which has an image, gives two `tool` messages, then one `user` message whose parts are the text `Image from tool result <id>: <source>` and the image part.
- `TestOpenAI_ToolImageMergesWithNextUser`: the history `tool (with image)` then `user "next"` gives exactly one user message after the tool messages. Its parts are the image text, the image and `next`.
- `TestTranslateOpenAI_MissingImage`: a missing copy gives a text part `[image missing: <path>]`.

- [ ] **Step 3: Run the tests to see them fail**

Run: `go test ./gohome/internal/llm/...`
Expected: FAIL

- [ ] **Step 4: Implement both adapters**

Anthropic: add `anthropicImageBlock` and `anthropicImageSource` types. Change `anthropicToolResultBlock.Content` to `any` (a string, or `[]any` when there are images). OpenAI: add a user message type whose `Content` is `[]any` of text and `image_url` parts. Merge the extra image message into a directly following user message in `buildOpenAIBody`. Leave all other messages as they are now.

- [ ] **Step 5: Run the tests to see them pass**

Run: `go test ./gohome/internal/llm/...`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add gohome/internal/llm
git commit -m "feat: send image blocks on the Anthropic and OpenAI wires"
```

---

### Task 5: Agent input, attachment, tool result images and compaction

**Files:**
- Modify: `gohome/internal/agent/events.go` (`UserInput`, `Frontend.AwaitUserInput`, `EventUserImages`, `Event.Images`)
- Modify: `gohome/internal/agent/run.go` (`AddUserMessage`, `deliverSteer`, `dispatchTool`, `recordToolResult`)
- Modify: `gohome/internal/agent/compact.go` (`estimateTokens`, the `beforeTokens` loop, `transcript`)
- Modify: `gohome/cmd/gohome/loop.go`, `gohome/cmd/gohome/headless.go:188`, `gohome/internal/tui/frontend.go` (`input chan agent.UserInput`), `gohome/internal/headless/frontend.go` (`queued []agent.UserInput`, `readStdin` return type), and the test fakes that implement `AwaitUserInput`
- Modify: `gohome/internal/tools/tool.go` (`Result.Images []common.ImageRef`)
- Modify: `gohome/internal/tui/flowchart_nodes_agent_test.go` (cover `agent-event:user_images`; add a node for attaching images on input)
- Test: `gohome/internal/agent/run_test.go` (or a new `images_test.go`), `gohome/internal/agent/compact_test.go`

**Interfaces:**
- Consumes: `image.Process`, `image.FindPaths` (Task 2); `Session.ImageDir`, `session.ToolResult.Images` (Task 3).
- Produces:
  - `type UserInput struct { Text string; Images []string }`. `Images` holds source paths given explicitly (headless). The TUI leaves it empty.
  - `Frontend.AwaitUserInput(ctx) (UserInput, error)`. `CompactRequest` is now checked as `in.Text == CompactRequest`.
  - `func (a *Agent) AddUserMessage(sess *session.Session, in UserInput) []common.ImageRef`: builds the paths from `in.Images` followed by `image.FindPaths(in.Text, sess.CWD(), <user home>)` (relative paths resolve against the project folder), without duplicates. It calls `image.Process(p, sess.ImageDir())` for each path. A failure shows the notice `Could not attach image <path>: <err>` and skips that image. It adds one user message (the text block, then the image blocks) to the history and the writer, emits `EventUserImages` with `Images` when there are any, and returns the refs.
  - `deliverSteer` sets `Images` on `EventSteerDelivered`.
  - `const EventUserImages EventKind = "user_images"`, and `Event.Images []common.ImageRef \`json:"images,omitempty"\``.
  - `tools.Result.Images` flows through `dispatchTool` into `recordToolResult(sess, toolUseID, content string, images []common.ImageRef, isError bool, elapsed time.Duration) common.Block`, which saves it in `session.ToolResult.Images` and `Block.Images`.
  - Compaction: `estimateTokens` and the `beforeTokens` count add `ImageRef.Tokens()` for each image block and each tool result image. `transcript` writes `ImageRef.Label()` for image blocks and for each tool result image.

- [ ] **Step 1: Write the failing tests**

Use a fake frontend that records events, a real temp session folder, and real PNG files written in the test.
- `TestAddUserMessage_AttachesPathFromText`: the text `see <tmp>/a.png` gives a history message with a text block (the text unchanged) and an image block. The writer event holds the image ref, and `EventUserImages` is emitted.
- `TestAddUserMessage_ExplicitImages`: `UserInput{Text: "hi", Images: [<tmp>/a.png]}` gives one image block.
- `TestAddUserMessage_BadImageStillSends`: the text `<tmp>/bad.png <tmp>/notes.txt <tmp>/missing.png`, where `bad.png` holds text. The message is added with only a text block, there is exactly one notice that starts with `Could not attach image` and names `bad.png`, and there is no `EventUserImages`.
- `TestRecordToolResult_Images`: a tool result with one image saves `Images` in the writer event and in the history block.
- `TestEstimateTokens_CountsImages`: a history with one 1500x750 image (as a block, and once more as a tool result image) adds 3000 to the estimate. The estimate is not bytes/4 of anything image-related.
- `TestTranscript_ImagePlaceholder`: the transcript contains `[image: a.png 10x10]` and no base64.

- [ ] **Step 2: Run the tests to see them fail**

Run: `go test ./gohome/internal/agent/`
Expected: FAIL

- [ ] **Step 3: Implement it, and update every `AwaitUserInput` implementation and caller**

The headless `--prompt` path calls `a.AddUserMessage(r.sess, agent.UserInput{Text: r.prompt})` for now. Task 8 adds the images.

- [ ] **Step 4: Add the flowchart nodes and regenerate docs/design**

Use one node for "Message text has image paths, or the input has images: each is processed and attached; a failure shows a notice and the message still sends" (anchor `internal/agent.(*Agent).AddUserMessage`, `Covers: []string{"agent-event:user_images"}`).

- [ ] **Step 5: Run all tests**

Run: `go vet ./gohome/... && go test ./gohome/...`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add -A gohome docs/design
git commit -m "feat: attach images to user messages and tool results"
```

---

### Task 6: `read` tool returns images

**Files:**
- Modify: `gohome/internal/tools/read.go`
- Test: `gohome/internal/tools/read_test.go`
- Modify: `gohome/internal/tui/flowchart_nodes_*_test.go` (a node for the read image branch)

**Interfaces:**
- Consumes: `image.IsImage`, `image.Process` (Task 2); `SessionState.ImageDir` (Task 3); `Result.Images` (Task 5).
- Produces: no new exported names.

- [ ] **Step 1: Write the failing tests**

- `TestRead_ImageReturnsImage`: reading a 3136x1000 PNG with a session whose `ImageDir` is a temp folder gives `Content` `Image: <path> (1568x500, resized from 3136x1000)` and one entry in `Images`. The file is marked as read.
- `TestRead_ImageIgnoresOffsetLimit`: `offset: 5, limit: 1` gives the same result.
- `TestRead_ImageTooLarge`: a header-only 10000x10000 PNG gives `IsError` true and a message that contains `megapixels`.
- `TestRead_ImageNoSession`: no session in the context gives `IsError` true with `read: cannot return image without a session`.
- `TestRead_TextUnchanged`: a text file still returns numbered lines.

- [ ] **Step 2: Run the tests to see them fail**

Run: `go test ./gohome/internal/tools/ -run TestRead`
Expected: FAIL

- [ ] **Step 3: Implement it**

After `ResolvePath`, if `image.IsImage(path)`, process the image and return. Add one sentence to the tool description: `Image files (PNG, JPEG, GIF, WebP) are returned as images; offset and limit do not apply.`

- [ ] **Step 4: Add the flowchart node (anchor `internal/tools.ReadTool.Execute`) and regenerate docs/design**

- [ ] **Step 5: Run the tests to see them pass**

Run: `go test ./gohome/internal/tools/ ./gohome/internal/tui/`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add -A gohome docs/design
git commit -m "feat: read tool returns image files as images"
```

---

### Task 7: TUI display of images and the resume warning

**Files:**
- Modify: `gohome/internal/tui/model.go` (`TimelineEntry.Images []string`)
- Modify: `gohome/internal/tui/model_agent.go` (`EventUserImages`, `EventSteerDelivered`)
- Modify: `gohome/internal/tui/history_convert.go`
- Modify: the user-entry renderer in `gohome/internal/tui/chat.go` (or wherever `KindUser` is drawn)
- Modify: `gohome/cmd/gohome/tui.go` and `gohome/cmd/gohome/sessions.go` (resume warning)
- Test: `gohome/internal/tui/tui_snapshot_test.go` (+ golden files), `gohome/internal/tui/history_convert_test.go`

**Interfaces:**
- Consumes: `ImageRef.Label` (Task 1), `session.MissingImages` (Task 3), `EventUserImages` and `Event.Images` (Task 5).
- Produces: `TimelineEntry.Images []string`, which holds sanitized label lines drawn under the user text in the dim style.

- [ ] **Step 1: Write the failing tests**

- `TestHistoryToTimeline_UserImages`: a user message with text and one image gives one `KindUser` entry with `Images == ["[image: a.png 10x10]"]`.
- `TestUserImagesEvent_AttachesToLastUserEntry`: after a submitted user entry, an `EventUserImages` for that session sets `Images` on that entry, and not on any other entry.
- `TestSteerDelivered_WithImages`: the new user entry has the labels.
- Snapshot `user_message_with_images`: one user entry with two images, one of them resized.

- [ ] **Step 2: Run the tests to see them fail**

Run: `go test ./gohome/internal/tui/ -run 'TestHistoryToTimeline_UserImages|TestUserImagesEvent|TestSteerDelivered_WithImages|TestSnapshots'`
Expected: FAIL

- [ ] **Step 3: Implement it, then update the snapshot**

Run: `go test ./gohome/internal/tui/ -run TestSnapshots -update` and look at the new golden file to check that it shows the image lines under the message.

- [ ] **Step 4: Show the resume warning**

When a session is loaded for display (`--resume` at startup and `/resume`), call `session.MissingImages(sess.History)`. If the list is not empty, add one notice with the resume warning text from Global Constraints.

- [ ] **Step 5: Regenerate the gallery and flowchart, and run the TUI tests**

Run: `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart && go test ./gohome/internal/tui/ ./gohome/cmd/gohome/`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add -A gohome docs/design
git commit -m "feat: show attached images in the chat and warn about missing copies"
```

---

### Task 8: Headless `--image` and JSONL `images`

**Files:**
- Modify: `gohome/cmd/gohome/main.go` (the repeatable `--image` flag and the usage checks)
- Modify: `gohome/cmd/gohome/headless.go` (`headlessRun.images []string`, passed to `AddUserMessage`)
- Modify: `gohome/internal/headless/frontend.go` (`inputMessage.Images []string \`json:"images"\``, validation in `readStdin`)
- Test: `gohome/cmd/gohome/headless_test.go` (or the existing main/headless test files), `gohome/internal/headless/frontend_test.go`
- Modify: `gohome/internal/tui/flowchart_nodes_headless_test.go`

**Interfaces:**
- Consumes: `image.Check` (Task 2), `agent.UserInput` (Task 5).
- Produces: no new exported names.

- [ ] **Step 1: Write the failing tests**

- `TestImageFlag_RequiresPrompt`: `--image a.png` without `--prompt` is a usage error (`exitUsage`) with the message `--image requires --prompt`.
- `TestImageFlag_NotWithJSONL`: `--image` with `--prompt -` is a usage error with the message `--image cannot be used with --prompt -; use the images field`.
- `TestImageFlag_BadImageExitsBeforeSend`: `--image notes.txt` exits with `exitUsage`, prints `gohome: --image notes.txt: <err>`, and no session message is written.
- `TestImageFlag_Attaches`: a valid PNG gives a user message with an image block.
- `TestJSONL_ImagesField`: `{"type":"user_message","content":"hi","images":["<tmp>/a.png"]}` gives `UserInput{Text: "hi", Images: [<tmp>/a.png]}`.
- `TestJSONL_BadImageSkipsMessage`: a bad path emits a `warning` event that contains `user_message skipped: image` and the path, then the next valid message is returned.

- [ ] **Step 2: Run the tests to see them fail**

Run: `go test ./gohome/cmd/gohome/ ./gohome/internal/headless/`
Expected: FAIL

- [ ] **Step 3: Implement it**

Use a small `flag.Value` string-slice type for `--image`. Relative paths in both forms resolve against the process working directory.

- [ ] **Step 4: Add the flowchart nodes, regenerate docs/design, and run the tests**

Run: `go test ./gohome/cmd/gohome/ ./gohome/internal/headless/ ./gohome/internal/tui/`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add -A gohome docs/design
git commit -m "feat: headless --image flag and JSONL images field"
```

---

### Task 9: Vision check

**Files:**
- Create: `gohome/internal/vision/vision.go`
- Test: `gohome/internal/vision/vision_test.go`
- Create: `gohome/cmd/gohome/vision.go`
- Modify: `gohome/cmd/gohome/tui.go` (start a check after `applyModelConfig` at startup, in `SetModel`, and in the wizard save callback)
- Modify: `gohome/internal/tui/flowchart_nodes_app_test.go`

**Interfaces:**
- Produces:
  - `func Detect(ctx context.Context, hc *http.Client, mc config.ModelConfig, apiKey string) bool`
  - In `cmd/gohome`: `type visionNotices struct` with `func (v *visionNotices) check(cfgName string, mc config.ModelConfig)`. It resolves the key with `config.ResolveAPIKey`, runs `Detect` in a goroutine, and drops the result if another `check` started since then (a generation counter). When vision is not detected and `cfgName` has not been warned about yet in this process, it sends the vision notice with `fe.Emit(state.Session().ID, agent.Event{Kind: agent.EventNotice, ...})`.

- [ ] **Step 1: Write the failing tests**

Each test uses an `httptest.Server` that returns the response shapes recorded in the spec.
- `TestDetect_LiteLLMModelInfo`: `/v1/model/info` returns `{"data":[{"model_name":"Studio-General","model_info":{"supports_vision":true}}]}` and gives true with BaseURL `<srv>/v1`.
- `TestDetect_LiteLLMOtherModel`: the same data but `modelName` `Other` gives false.
- `TestDetect_OMLXModelType`: `/v1/models` returns `{"data":[{"id":"Studio-General","model_type":"vlm"}]}` and gives true, on both the openai wire (BaseURL `<srv>/v1`) and the anthropic wire (BaseURL `<srv>`).
- `TestDetect_LlamaCppProps`: `/props` returns `{"modalities":{"vision":true}}` and gives true.
- `TestDetect_OllamaShow`: POST `/api/show` returns `{"capabilities":["completion","vision"]}` and gives true.
- `TestDetect_NothingFound`: every path returns 404, which gives false.
- `TestDetect_SendsAuth`: the server sees `Authorization: Bearer k`, `X-API-Key: k` and the custom headers from `mc.Headers`.
- `TestDetect_Timeout`: a handler that sleeps longer than the per-request timeout (make the timeout a package variable so the test can set it to 50 ms) gives false quickly.

- [ ] **Step 2: Run the tests to see them fail**

Run: `go test ./gohome/internal/vision/`
Expected: FAIL

- [ ] **Step 3: Implement `Detect`**

Candidate URLs are tried in order and without duplicates, where root means the scheme and host of `BaseURL`:
1. `{base}/model/info` and `{root}/model/info`
2. `{base}/models` (openai wire) or `{base}/v1/models` (anthropic wire)
3. `{root}/props`
4. `POST {root}/api/show` with `{"model": modelName}`

Each request has a timeout of 5 seconds (the package variable), and each response body is read through `io.LimitReader(body, 1<<20)`. Stop at the first positive answer. Log errors at debug level only.

- [ ] **Step 4: Wire it into `tui.go` and add the flowchart node (anchor `internal/vision.Detect`), then regenerate docs/design**

The TUI does not wait for the check. Headless does not call it.

- [ ] **Step 5: Run the tests**

Run: `go test ./gohome/internal/vision/ ./gohome/cmd/gohome/ ./gohome/internal/tui/`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add -A gohome docs/design
git commit -m "feat: warn when the endpoint does not report vision support"
```

---

### Task 10: Records, docs and full verification

**Files:**
- Modify: `docs/ADR.md` (new ADR-022 for image input; add a line to ADR-013 that points to it for the image token estimate)
- Modify: `README.md` (attaching images: TUI paths, `read`, `--image`, JSONL `images`, the vision notice)
- Modify: `docs/FOLLOWUP_TASKS.md` (phase 2: clipboard image paste, with the per-OS methods from the spec)
- Modify: `CHANGELOG.md` (an unreleased entry, if the file has an unreleased section)

- [ ] **Step 1: Write ADR-022**

Follow the format of the existing ADRs (Date, Status, Goal, Context, Decision, Consequences). Record: copies stored as paths in the session image folder; resize limits; the warning-only vision check and the endpoints it asks; the OpenAI tool-image user message and the merge; the `w*h/750` token estimate; headless skips the check.

- [ ] **Step 2: Update the README, FOLLOWUP_TASKS and CHANGELOG**

- [ ] **Step 3: Run the full checks**

Run: `go vet ./gohome/... && golangci-lint run ./gohome/... && go test -race ./gohome/... && go vet -tags e2e ./gohome/... && go mod tidy -diff && go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart && git diff --exit-code docs/design`
Expected: all pass, and there is no diff in `docs/design`.

- [ ] **Step 4: Live test**

Use the `gohome-full-test` skill against the local endpoints only (`local-openai` through LiteLLM, `local-direct-anthropic`, `local-mac-direct`). Check that:
- The TUI shows no vision notice for `Studio-General`.
- A message with a pasted screenshot path is answered about the screenshot's content.
- Asking the model to `read` an image works on both wires.
- `--prompt "describe this" --image <png>` works.
- `/resume` after deleting a copy shows the warning and still sends.

Write the results to `docs/reviews/2026-12-10-feat-image-input-live-test.md`.

- [ ] **Step 5: Commit**

```bash
git add docs README.md CHANGELOG.md
git commit -m "docs: ADR, README and follow-ups for image input"
```
