# Image input design

- Date: 2026-12-10
- Goal: `docs/GOAL.md` item 9 (accept image input for models with vision)
- Status: Draft

## Intent

Vision models can take images as input, but gohome has no way to send one. This adds image input to the TUI, the `read` tool and headless mode. Clipboard paste comes in a second phase.

The user runs local models behind LiteLLM and oMLX. Requests can be slow (GOAL 4), and gohome must stay light on CPU and RAM (GOAL 5). The design keeps image bytes out of the session files and out of long-lived memory.

## Goals

1. **TUI:** a path to an image file in the editor (pasted, dragged in, or typed) attaches the image to the message.
2. **`read` tool:** when the model reads an image file, the model gets the image.
3. **Headless:** scripts and other agents can send images with `--prompt` and in JSONL mode.
4. **Vision check:** gohome asks the endpoint whether the model supports vision and warns the user if it does not find support. This is a warning only.
5. **Resizing:** every image is resized before it is sent.
6. **Storage:** sessions store a path to a saved copy of each image, never the image bytes.

## Phase 2 (not in this design)

- Paste an image from the clipboard. Terminals cannot paste image bytes, so gohome must read the clipboard itself, with a different method on each OS (macOS `osascript`, Linux `xclip`/`wl-paste`, Windows PowerShell). The pasted image will go through the same resize-and-copy step as the other images.

## Non-goals

- Showing images in the terminal (sixel or kitty). This stays an idea in `FOLLOWUP_TASKS.md`.
- Image generation.
- Images from `web_fetch` or `web_search`.
- PDF or other document input.
- A setting that turns vision on or off for each model.

## Anti-goals (a failure even if it works)

- The vision check delays startup or a model switch.
- The vision check blocks, rejects or changes a message. Images are always sent, even when vision support was not detected. If the server rejects one, its error shows like any other request error.
- Base64 image data ends up in the session JSONL.
- Image bytes for the whole session stay in RAM.
- A message that mentions an image path in passing breaks or fails to send because the file is not a valid image.

## Decisions (from the user)

- All four entry points are needed. TUI, `read` tool and headless now; clipboard in phase 2.
- No vision setting in the config. gohome detects vision support from the endpoint.
- If no check finds vision support, gohome shows one notice at the start. Nothing else changes.
- Sessions store a path, not bytes. gohome saves a copy of each image and the session points at the copy.
- Images are resized.

## What the endpoints report (checked 2026-12-10)

| Server | Where | Field | User's setup |
|---|---|---|---|
| LiteLLM | `GET {baseURL}/model/info` (works with and without `/v1`) | `data[].model_info.supports_vision`, match `data[].model_name` to the configured `modelName` | `Studio-General`: `true` |
| oMLX | `GET {baseURL}/v1/models` (also answers with Anthropic headers) | `data[].model_type == "vlm"`, match `data[].id` | `Studio-General`: `"vlm"` |
| Ollama | `POST /api/show` with `{"model": ...}` | `capabilities` contains `"vision"` | not in use |
| llama.cpp | `GET /props` | `modalities.vision == true` | not in use |

LiteLLM's `/v1/models` does not include `supports_vision`. Only `/model/info` does.

## Design

### Vision check

- Runs in a background goroutine at TUI startup and after each model switch (`/model`, resume with another model). It never blocks the UI or the agent.
- Uses the same base URL, API key and custom headers as the model client. Each request has a short timeout (my call: 5 seconds), and the whole check stops at the first positive answer.
- Base URL handling: OpenAI-wire base URLs end in `/v1`, Anthropic-wire ones do not. Try each check against the host root and against the base URL, so both wires work (for example `/model/info` and `/v1/model/info`).
- Vision is "detected" when any check returns a positive answer for the configured `modelName`. Anything else (field missing, `false`, 404, timeout, network error) counts as "not detected".
- When not detected, the TUI shows one notice: `Vision support not detected for <modelName>. Images may be ignored or rejected.` It is shown once per model config per process. Errors from the checks are not shown, only logged at debug level.
- The result is not saved to disk.
- Headless mode does not run the check (my call). Scripts get the server's error if it rejects an image, and the check would add requests to short runs.
- When the TUI switches models while an earlier check is still running, the earlier result is dropped.

### Image processing (shared by all entry points)

One package (my call: `internal/image`) takes a source path and a session folder and returns an image reference:

1. Decode the file. Supported: PNG, JPEG, GIF (first frame) and WebP. Detect the format from the file content, not only the extension. A file that does not decode is not an image. Before decoding, check the file size and the pixel count from the header (`image.DecodeConfig`), and refuse files over the limits so a huge image cannot use a lot of RAM (my call: 20 MB and 50 megapixels).
2. Resize so the longest side is at most 1568 px and the area is at most about 1.15 megapixels (Anthropic's guidance). Smaller images are not scaled up. Keep the aspect ratio.
3. Encode: PNG when the source is PNG or GIF or has transparency, otherwise JPEG (my call: quality 85).
4. Save the copy in the session's image folder. Name it by a hash of its bytes (my call: first 16 hex characters of SHA-256 plus the extension), so the same image read twice is stored once.
5. Return the copy's path, media type, final width and height, and original width and height.

New dependency: `golang.org/x/image` (WebP decoding and good-quality scaling in `x/image/draw`). The 20 MB binary size guard must still pass.

### Storage

- Image folder: next to the session file, named after it. For `<home>/sessions/<slug>/<date>-<id>.jsonl` the folder is `<home>/sessions/<slug>/<date>-<id>-images/`. Child sessions (subagents) get their own folder in the same way.
- The JSONL stores the copy's path, the media type, and the width and height. No bytes.
- The bytes are read from the copy only when a request is built, and are not kept in the history in memory.
- When a blank session file is removed on exit (`cmd/gohome/sessions.go`), its image folder is removed too.
- On resume, a missing copy gives one warning notice. That image is sent as the text `[image missing: <path>]`. No migration or fallback beyond that.

### Message model

- `common.Block` gains an image kind holding the copy path, media type and size.
- A user message can hold text blocks and image blocks.
- A tool result can hold images as well as text. The session `ToolResult` event and `tools.Result` gain a list of image references.
- The input channel from the frontends to the input loop (`chan string`, `AwaitUserInput` returning `string`) changes to carry text plus image references.

### Wire formats

- **Anthropic:** user images as `{"type":"image","source":{"type":"base64","media_type":...,"data":...}}`. Tool result images go inside the `tool_result` content array next to the text.
- **OpenAI:** user images as `{"type":"image_url","image_url":{"url":"data:<media type>;base64,..."}}` in a content array. OpenAI tool messages cannot hold images, so after the tool messages for an assistant turn, add one user message with the images and a short text line naming the source file and tool call (for example `Image from read of docs/shot.png`). This extra message is built at request time only and is not written to the session. If the next message in the history is also a user message, merge the two into one, because some servers reject two user messages in a row.

### Entry point 1: TUI

- On submit, each whitespace-separated token in the message that is a path to an existing file that decodes as an image is attached. Handle the forms terminals paste on drag-and-drop: quoted paths, backslash-escaped spaces, `file://` URLs and `~`. Relative paths resolve against the project folder.
- The message text stays as typed, so the model also sees the path.
- A token that is not an image is left alone, with no notice. A file that looks like an image (by extension) but fails to decode gives a notice, and the message is sent without it.
- The user entry in the chat shows one line per image: `[image: shot.png 1200x800]`, with `(resized from 3024x1964)` when it was resized.
- Steer messages follow the same rules (my call).

### Entry point 3: `read` tool

- If the file decodes as an image, the tool returns the image instead of numbered lines. The text part says what was returned: `Image: <path> (<w>x<h>, resized from <w>x<h>)`. `offset` and `limit` are ignored for images.
- Approval and whitelist rules are the same as for any `read`. Read-before-edit tracking still marks the file as read.
- The tool description tells the model that `read` can return images.
- The tool entry in the chat shows the image line instead of file content.
- Subagents get this too, because they use the same `read` tool. The subagent task stays text. A parent passes an image to a child by mentioning its path, and the child reads it.

### Entry point 4: headless

- `--image <path>` can be given more than once and attaches the images to the `--prompt` message. It is a usage error with `--prompt -`, where the JSONL `images` field is used instead (my call).
- In JSONL mode, `user_message` gains an optional `images` field (array of paths): `{"type":"user_message","content":"...","images":["a.png"]}`. Relative paths resolve against the working directory.
- `--image` with a path that cannot be read or decoded: exit with an error before anything is sent (usage error exit code, see ADR-008).
- A bad path in a JSONL `images` field: emit a warning event and skip that whole message, so the script sees it was not sent (my call).

### Compaction (extends ADR-013)

- bytes / 4 is wrong for images. A base64 image would count as about 100,000 tokens. Images are counted as `width * height / 750` tokens (Anthropic's formula, at most about 1,600 per image after the resize).
- The compaction summary request sends image blocks as text placeholders (`[image: <path> WxH]`), not image data. Images in the messages that compaction keeps are sent as normal.

## Docs and records

- New ADR for image input: path-based copies, a warning-only vision check, the OpenAI tool-result workaround and the image token estimate. Update ADR-013 to point to it.
- README: how to attach images (TUI, `read`, `--image`, JSONL `images`) and the vision notice.
- Flowchart: new decision nodes for image detection on submit, the vision check, and the `read` image branch. Regenerate `docs/design/`.
- TUI snapshots and gallery: the image line in a user entry, the `read` image entry, and the vision notice.

## Testing

- Unit tests: decode, resize limits and encoding for each format; drag-and-drop path forms; both wire encodings, including the OpenAI extra user message; session write and load with image references; the missing-copy warning; the image token estimate.
- Vision check unit tests use `httptest` servers that return the response shapes recorded above.
- Live test with the `gohome-full-test` skill against the user's local endpoints (LiteLLM and oMLX direct, both wires): send a screenshot from the TUI, have the model `read` an image, run headless with `--image`, and confirm that the vision notice does not show for `Studio-General`.

## Left to the builder

- Package and type names, and where the shared processing code lives.
- How the read-at-request-time step is wired (in the agent before the client call, or in each wire adapter).
- The exact resize filter in `x/image/draw`.
- The order of the vision checks.
