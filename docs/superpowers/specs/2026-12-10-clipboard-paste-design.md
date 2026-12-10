# Clipboard Image Paste (Image Input Phase 2)

Date: 2026-12-10
Follow-up: 158
Builds on: `docs/superpowers/specs/2026-12-10-image-input-design.md`, ADR-022

## Intent

The user takes a screenshot, which goes to the clipboard, and then presses the paste key in gohome. Today nothing happens, because terminals can only paste text. Phase 1 (ADR-022) attaches an image when the message contains a path to an image file. This phase makes the paste key produce such a path, so the rest of the image pipeline stays unchanged.

The user mainly runs gohome in iTerm2 on macOS and in PowerShell inside the Windows Terminal app.

## Goals

1. **Screenshot paste:** when the clipboard holds image data, gohome saves it as a PNG file and types the file's path at the editor cursor.
2. **Copied files:** when the clipboard holds copied files (Finder or Explorer), gohome types each file's path at the cursor. Image files are then attached by phase 1. Other files stay as plain text paths.
3. **Normal paste key where possible:** if the terminal sends an empty paste when the clipboard has no text, gohome treats that as a request to read the clipboard.
4. **A key that always works:** gohome adds its own key that reads the clipboard, because the terminal handles Cmd+V (iTerm2) and Ctrl+V (Windows Terminal) itself.
5. **Clear failures:** when there is nothing to paste or the clipboard cannot be read, gohome shows a short status message that says why.

## Non-goals

- **SSH.** Over SSH, gohome reads the remote machine's clipboard, which usually does not exist. The user copies the file to the remote machine and pastes the path. The failure message still shows.
- **Showing `[image 1]` in place of the path.** This is a new follow-up item (see "Docs to update"). The editor shows the full path in this phase.
- **Headless mode.** It already takes `--image` and the JSONL `images` field.
- **Pasting into approval prompts, modals or the sudo password field.** Only the main editor gets clipboard paste.
- **A setting for any of this.**

## Anti-goals (a failure even if it works)

- The UI freezes while the clipboard is read. The read must run as a `tea.Cmd`, off the update loop.
- Pasting a Finder-copied `.png` inserts the file's icon instead of the file. Copied files must be checked before image data.
- gohome starts `powershell.exe` to read the clipboard on Windows. The Windows Defender notes (`docs/old/2026-07-30-windows-defender-mitigations.md`) already list PowerShell use as an antivirus red flag.
- Text paste changes in any way.
- New cgo use. The cross builds and the size guard must keep working.

## Decisions (from the user)

- Insert the path into the editor (option A in the brainstorm). The `[image 1]` display goes to the follow-up list.
- The path should be short: images are saved to `~/.gohome/clipboard/`, not into the session folder.
- SSH is out of scope.
- Copied image files are supported, as suggested.
- No setting.

## Design

### Flow

1. The user presses the clipboard key, or the terminal sends an empty paste while the main editor has focus (no approval prompt, no modal).
2. gohome starts a `tea.Cmd` that reads the clipboard.
3. The reader checks, in this order:
   1. **Copied files.** The result is a list of absolute paths.
   2. **Image data.** The result is PNG bytes, or bytes in another format that are converted to PNG.
   3. **Nothing usable.** The result is an error with a message for the user.
4. The command returns a message to `Model.Update`:
   - **Files:** insert the paths at the cursor, separated by spaces. Quote any path that contains a space, the same way phase 1 reads quoted paths.
   - **Image:** write the PNG to `~/.gohome/clipboard/<name>.png`, then insert `~/.gohome/clipboard/<name>.png` at the cursor. Use the OS path separator.
   - **Error:** set the status message.
5. Add a space before the inserted text when the character before the cursor is not whitespace, and a space after it. This keeps the path a separate token for `image.FindPaths`.
6. When the user sends the message, phase 1 finds the path, resizes the image, copies it into the session's image folder and shows `[image: <name>.png WxH]` in the chat. No phase 1 code changes.

### Keys

- **Clipboard key:** Ctrl+V on macOS and Linux, Alt+V on Windows. iTerm2 does not use Ctrl+V. Windows Terminal binds Ctrl+V to paste, so gohome never sees it there, but Alt+V reaches gohome. (My call. Claude Code uses the same keys.)
- **Empty paste:** a `tea.PasteMsg` with empty content, when the main editor would get it, starts the same clipboard read. Whether each terminal sends an empty paste is unknown. The builder tests iTerm2 and Windows Terminal (PowerShell) and records the result in `docs/MANUAL_TESTING.md`. If a terminal sends nothing, the clipboard key is the only way, and that is acceptable.
- Ctrl+V and Alt+V are not bound today. Ctrl+Y copies a timeline entry and is not affected.
- While a clipboard read is running, another press is ignored. This avoids two inserts from one double press.

### Reading the clipboard on each OS

All readers live in a new package, `internal/clipboard`, with build-tagged files. It has one function: `Read(ctx) (Content, error)`. `Content` holds either a list of file paths or image bytes. The TUI calls it through a function field on `Model`, so tests can provide content without a real clipboard. (My call.)

- **macOS:** `osascript`, which is built in. Copied files: read the file URLs from the pasteboard. JXA with `NSPasteboard` handles several files; plain AppleScript `«class furl»` gives only one file. Image: write `the clipboard as «class PNGf»` straight to the target file from the script, because reading the hex text from stdout is slower and needs parsing. If there is no PNG, try TIFF and convert it to PNG in Go.
- **Windows:** call the Win32 clipboard API from Go (`OpenClipboard`, `GetClipboardData`, `DragQueryFileW` from `user32` and `shell32`, through `golang.org/x/sys/windows` or the standard `syscall` package). No PowerShell and no cgo. Copied files: `CF_HDROP`. Image: the registered `PNG` format if present, else `CF_DIBV5` or `CF_DIB`, converted to PNG in Go. Snipping Tool and Print Screen put a DIB on the clipboard. The DIB conversion must keep 32-bit alpha and handle bottom-up rows.
- **Linux:** `wl-paste` when `WAYLAND_DISPLAY` is set, else `xclip -selection clipboard` when `DISPLAY` is set. List the types first. Copied files: `text/uri-list` (parse `file://` URLs, skip comment lines). Image: `image/png`. If neither tool is installed, or there is no display, the error names the tool to install or says that no clipboard is available.
- Every external command gets a timeout (5 seconds, my call) and runs with the context of the command.

### Saved images

- Folder: `<gohome home>/clipboard/`, which is `~/.gohome/clipboard/` by default. Created with 0700 when missing.
- Name: the first 16 hex characters of the SHA-256 of the PNG bytes, the same naming as phase 1 copies. Pasting the same image twice reuses the file, and two gohome windows cannot clash. (My call.)
- The image is not resized here. Phase 1 resizes it when the message is sent and refuses files over its limits (20 MB, 50 megapixels) with its usual message.
- **Cleanup:** at TUI startup, delete files in that folder older than 24 hours. A paste is only needed until it is sent, because phase 1 makes its own copy in the session folder. The 24 hours protect an unsent draft in another open gohome window. Errors are logged at debug level and not shown. (My call.)

### Status messages

Short status-bar messages through `m.statusMsg`, like the existing "Copied to clipboard". The builder picks the exact wording, but there are three cases:

- Nothing usable: "No image or file in clipboard".
- Reader missing on Linux: "Clipboard needs wl-paste or xclip".
- Any other failure: "Clipboard read failed: <error>".

## Testing

- Unit tests in `internal/clipboard` for the parts that do not need a real clipboard: `text/uri-list` parsing, DIB to PNG conversion (bottom-up rows, 24-bit, 32-bit with alpha) using real DIB bytes taken from a Windows clipboard and committed under `testdata/`, and the files-before-image order.
- Unit tests for saving: hash naming, reuse of an existing file, the 24-hour cleanup.
- TUI tests through `Model.Update`: the clipboard key and an empty paste insert the path at the cursor with spacing, quoted paths for spaces, the status message for each error, the ignored second press, and no clipboard read when a modal or approval prompt is open. Use real PNG files from `testdata/`.
- A snapshot for the editor with an inserted path, and for the status message.
- Manual tests in `docs/MANUAL_TESTING.md`: a screenshot paste, a Finder or Explorer file copy (one file and several), text paste unchanged, and the empty-paste behavior of iTerm2 and Windows Terminal.
- Run the `gohome-full-test` skill on the branch before merging. It runs in tmux, so it cannot check iTerm2 or Windows Terminal behavior.

### Windows samples and terminal checks (from the user)

- The builder adds a small capture command that saves the raw clipboard formats (`CF_DIB`, `CF_DIBV5`, `PNG`) to files. The user runs it on their Windows machine and adds the samples to `testdata/` later: a Snipping Tool screenshot, a Print Screen capture, and an image with transparency (for example Chrome's "Copy image" on a transparent PNG).
- Until the samples exist, the DIB conversion tests are skipped with a message that names the missing file. The Windows reader is checked by the CI build and by the user's manual test.
- The user runs the iTerm2 and Windows Terminal paste checks by hand.
- `docs/MANUAL_TESTING.md` keeps its current content. The clipboard checks are added to it, and the whole file is committed on this branch.

## Docs to update

- `docs/ADR.md`: new ADR-023 for clipboard paste (path insertion, keys, Win32 API instead of PowerShell, the `~/.gohome/clipboard/` folder and cleanup). Update the "Phase 2" sentence in ADR-022.
- `docs/FOLLOWUP_TASKS.md`: remove item 158. Add item 163: show a pasted image path in the editor as `[image N]`. The editor stores the path and shows a tag that the cursor, backspace and line wrapping treat as one unit. A setting may choose between the tag and the path.
- Flowchart: a new decision path (clipboard key or empty paste, then files, image or error). Add nodes in `gohome/internal/tui/flowchart_nodes_*_test.go` and regenerate `docs/design/` with `-gallery -flowchart`.
- Help overlay and the README keybinding table: the new key.
- `docs/MANUAL_TESTING.md`: the manual tests above.

## Checked facts (from the builder check)

- The input library (ultraviolet) turns an empty bracketed paste into an empty `PasteEvent`, so goal 3 can work on gohome's side. Whether iTerm2 and Windows Terminal send one is the manual test above.
- `image.FindPaths` already handles `~/` and `~\` and quoted paths, and does not treat backslash as an escape on Windows. Steer messages go through `addUserMessage`, so a path pasted during a run is attached too.
- `github.com/atotto/clipboard` is already imported in `gohome/internal/tui/model_keys.go`. The new `internal/clipboard` package needs an import alias there.
- Follow-up number 163 is free.

## Left to the builder

- Exact status message wording.
- The JXA script text and the AppleScript for TIFF.
- Whether to use `golang.org/x/sys/windows` (already an indirect dependency) or the standard `syscall` package for Win32 calls.
- Whether DIB decoding uses `golang.org/x/image/bmp` (already a dependency) with a file header added, or a small decoder of its own, provided 32-bit alpha works.
- File layout inside `internal/clipboard`.
