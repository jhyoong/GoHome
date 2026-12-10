# Clipboard Image Paste Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A paste key in the gohome editor reads the OS clipboard and types the path of the pasted image (saved to `~/.gohome/clipboard/`) or of the copied files at the cursor. Phase 1 then attaches the image when the message is sent.

**Architecture:** A new package `internal/clipboard` reads the clipboard on each OS (osascript JXA on macOS, `wl-paste`/`xclip` on Linux and other Unix systems, the Win32 API on Windows) and returns either file paths or PNG bytes. The TUI runs the read as a `tea.Cmd`, saves image bytes through `clipboard.Save`, and inserts the paths into the editor. No phase 1 code changes.

**Tech Stack:** Go, Bubble Tea v2, `golang.org/x/sys/windows` (promoted from an indirect dependency).

**Spec:** `docs/superpowers/specs/2026-12-10-clipboard-paste-design.md`

## Global Constraints

- No cgo. No `powershell.exe` on Windows. The cross builds and the 22 MB size guard must pass.
- Text paste behavior must not change. The existing tests in `gohome/internal/tui/paste_test.go` must pass unchanged.
- The clipboard read runs in a `tea.Cmd`, never inside `Update`.
- Order of checks on every OS: copied files first, then image data.
- Folder: `<gohome home>/clipboard/` (`~/.gohome/clipboard/`), created 0700. File name: the first 16 hex characters of the SHA-256 of the PNG bytes, plus `.png`. Files are written 0600.
- Cleanup: at TUI startup, delete files in that folder older than 24 hours.
- Time limit: 5 seconds for one clipboard read.
- Keys: `ctrl+v` and `alt+v`. Both are bound on every OS (see the note in the handoff). An empty `tea.PasteMsg` that would reach the main editor does the same.
- Status messages: `No image or file in clipboard`, `Clipboard needs wl-paste or xclip`, `No clipboard on this machine`, `Clipboard read failed: <err>`.
- The new package is imported in `tui` as `clip "github.com/jhyoong/GoHome/gohome/internal/clipboard"`, because `model_keys.go` already imports `github.com/atotto/clipboard`.
- No mock data. The DIB tests use real Windows clipboard samples captured by the user. They skip, with a message that names the missing file, until the samples exist.
- Work on branch `feat/clipboard-paste`. The spec is committed in Task 1.

## Review Focus

1. **macOS screenshot names have spaces** (`Screenshot 2026-12-10 at 07.43.36.png` copied from Finder). The inserted path must be quoted, and `image.FindPaths` must find it. Test in Task 6.
2. **The paste key with only text in the clipboard** must leave the editor unchanged and show `No image or file in clipboard`. Tests in Task 4 (`pickType`) and Task 6.
3. **A Finder or Explorer copy of a `.png`** must give the file path, not the icon. Tests in Task 4 (`pickType` with both types) and the manual test in Task 8.
4. **The paste key while an approval prompt or modal is open** must not read the clipboard. Test in Task 6.
5. **The cursor in the middle of a word, or a double press of the key**, must give one path that is a separate token. Tests in Task 6.

---

### Task 1: Package skeleton, saving and cleanup

**Files:**
- Create: `gohome/internal/clipboard/clipboard.go`
- Create: `gohome/internal/clipboard/save.go`
- Test: `gohome/internal/clipboard/save_test.go`
- Commit as well: `docs/superpowers/specs/2026-12-10-clipboard-paste-design.md`, this plan

**Interfaces:**
- Produces:
  - `type Content struct { Files []string; PNG []byte }`: exactly one of them is set.
  - `var ErrEmpty`, `ErrNoTool`, `ErrNoDisplay` (sentinel errors).
  - `func Save(dir string, png []byte) (string, error)`: returns the absolute path of the saved file.
  - `func Clean(dir string, maxAge time.Duration, now time.Time) error`
  - `const DirName = "clipboard"`

- [ ] **Step 1: Create the branch** with `git switch -c feat/clipboard-paste`.
- [ ] **Step 2: Write the failing tests** in `save_test.go`. Create the PNG bytes in the test with `image/png` from a 2x2 `image.NRGBA`, as the phase 1 tests do:
  - `TestSaveNamesByHash`: the path is `filepath.Join(dir, hex(sha256(png))[:16]+".png")`, and the file content equals the input.
  - `TestSaveReusesFile`: saving the same bytes twice returns the same path and no error, and the folder holds one file.
  - `TestSaveCreatesDir`: `dir` does not exist. After `Save` it exists, with mode `0700` (skip the mode check on Windows).
  - `TestCleanRemovesOld`: two files. Set one's mtime to `now-25h` and the other's to `now-1h` with `os.Chtimes`. `Clean(dir, 24*time.Hour, now)` leaves only the newer one.
  - `TestCleanMissingDir`: `Clean` on a missing folder returns nil.
- [ ] **Step 3: Run** `go test ./gohome/internal/clipboard/`. Expected: FAIL (undefined: Save).
- [ ] **Step 4: Implement** `clipboard.go` (package doc, `Content`, errors, `DirName`) and `save.go`. `Save` writes to a temporary file in `dir` and renames it, so a reader never sees half a file. `Clean` skips subfolders and ignores files that disappear while it runs.
- [ ] **Step 5: Run** `go test ./gohome/internal/clipboard/`. Expected: PASS.
- [ ] **Step 6: Commit**

```bash
git add gohome/internal/clipboard docs/superpowers/specs/2026-12-10-clipboard-paste-design.md docs/superpowers/plans/2026-12-10-clipboard-paste.md
git commit -m "feat(clipboard): save pasted images by hash and clean old ones"
```

### Task 2: DIB to PNG conversion

**Files:**
- Create: `gohome/internal/clipboard/dib.go` (no build tag, so it is tested on every OS)
- Create: `gohome/internal/clipboard/dib_test.go`
- Create: `gohome/internal/clipboard/testdata/README.md`

**Interfaces:**
- Produces: `func dibToPNG(dib []byte) ([]byte, error)`, used by Task 5.

- [ ] **Step 1: Write `testdata/README.md`.** It lists the three samples the user captures on Windows and the command for each:

```
go test ./gohome/internal/clipboard/ -run TestCaptureSamples -capture=snip         # after Win+Shift+S
go test ./gohome/internal/clipboard/ -run TestCaptureSamples -capture=printscreen  # after Print Screen
go test ./gohome/internal/clipboard/ -run TestCaptureSamples -capture=alpha        # after Chrome "Copy image" on a transparent PNG
```

- [ ] **Step 2: Write the failing tests** in `dib_test.go`:
  - `TestDIBSamples`: for each of `snip`, `printscreen` and `alpha`, if `testdata/<name>.dib` or `.dibv5` is missing, call `t.Skipf("missing testdata/%s.dib: capture it on Windows, see testdata/README.md", name)`. For each sample file that exists, `dibToPNG` succeeds, and the decoded PNG has the width and height from the DIB header. When `testdata/<name>.png` exists, every pixel of the decoded image (as `color.NRGBA`) equals the same pixel of that PNG. This checks the row order and the alpha.
  - `TestDIBOpaqueWhenAlphaZero`: for `snip` and `printscreen` (skip when missing), no pixel of the decoded image has alpha 0. Many apps write 32-bit DIBs with every alpha byte 0.
  - `TestDIBRejectsShortInput`: `dibToPNG(nil)` and `dibToPNG(make([]byte, 10))` return an error and do not panic.
- [ ] **Step 3: Run** `go test ./gohome/internal/clipboard/ -run DIB`. Expected: `TestDIBRejectsShortInput` FAILS (undefined: dibToPNG). The sample tests skip with the missing-file message.
- [ ] **Step 4: Implement `dibToPNG`** with its own small decoder. `golang.org/x/image/bmp` rejects `BI_BITFIELDS` with a 40-byte header and drops alpha. The decoder handles:
  - headers of 40, 108 and 124 bytes
  - 24 and 32 bits per pixel
  - compression `BI_RGB` (0) and `BI_BITFIELDS` (3). The masks follow a 40-byte header, or sit inside a V4 or V5 header.
  - a negative height, which means rows run top-down; otherwise they run bottom-up
  - rows padded to 4 bytes

  For 32 bits, when every alpha byte is 0, treat the image as opaque. Reject sizes over 50 megapixels before allocating, the same limit as phase 1. Encode the result with `image/png`.
- [ ] **Step 5: Run** `go test ./gohome/internal/clipboard/`. Expected: PASS (the sample tests skip).
- [ ] **Step 6: Commit** with the message `feat(clipboard): convert Windows DIB clipboard images to PNG`.

### Task 3: macOS reader

**Files:**
- Create: `gohome/internal/clipboard/read_darwin.go`
- Create: `gohome/internal/clipboard/read_darwin_test.go`
- Create: `gohome/internal/clipboard/read_test.go` (no build tag)

**Interfaces:**
- Produces: `func Read(ctx context.Context) (Content, error)` (this OS's version). Also `func parseDarwinOutput(out string) (files []string, image bool, err error)`.
- Consumes: `Content`, `ErrEmpty` (Task 1).

- [ ] **Step 1: Write the failing tests:**
  - `TestParseDarwinOutput` in `read_darwin_test.go`: `"files\n/a/b.png\n/c d/e.go\n"` gives two files; `"image\n"` gives `image=true`; `"empty\n"` gives `ErrEmpty`; any other output is an error.
  - `TestReadIntegration` in `read_test.go` (no build tag), skipped unless `GOHOME_CLIPBOARD_TEST=1`, because it overwrites the user's clipboard. On darwin it sets the clipboard to a PNG made in the test (with `osascript -e 'set the clipboard to (read (POSIX file "<tmp>.png") as «class PNGf»)'`), and `Read` returns PNG bytes that decode to the same size. Then it sets the clipboard to a file reference to that PNG (JXA `writeObjects` with an `NSURL`), and `Read` returns `Files == [<tmp>.png]`, not PNG bytes. That is the Finder icon case. On other OSes it is skipped.
- [ ] **Step 2: Run** `go test ./gohome/internal/clipboard/`. Expected: FAIL (undefined: parseDarwinOutput).
- [ ] **Step 3: Implement** `read_darwin.go`. Run one `osascript -l JavaScript -e <script> <tmpfile>` with `exec.CommandContext`. The JXA script:
  1. reads file URLs from `NSPasteboard.generalPasteboard` (`readObjectsForClassesOptions` with `NSURL` and `NSPasteboardURLReadingFileURLsOnlyKey`). If there are any, it prints `files` and one path per line.
  2. otherwise reads `NSPasteboardTypePNG` data, or else `NSPasteboardTypeTIFF` data converted to PNG with `NSBitmapImageRep`, writes it to `argv[0]` and prints `image`.
  3. otherwise prints `empty`.

  `Read` creates the temporary file with `os.CreateTemp`, reads it back after an `image` result, and removes it in all cases.
- [ ] **Step 4: Run** `go test ./gohome/internal/clipboard/`, then `GOHOME_CLIPBOARD_TEST=1 go test ./gohome/internal/clipboard/ -run TestReadIntegration -v`. Expected: PASS, and the integration test passes for real on this Mac.
- [ ] **Step 5: Commit** with the message `feat(clipboard): read files and images from the macOS clipboard`.

### Task 4: Linux and other Unix reader

**Files:**
- Create: `gohome/internal/clipboard/read_unix.go` (`//go:build !darwin && !windows`)
- Create: `gohome/internal/clipboard/parse.go` (no build tag: `pickType`, `parseURIList`)
- Create: `gohome/internal/clipboard/parse_test.go`

**Interfaces:**
- Produces: `func pickType(types []string) string`, which returns `"text/uri-list"`, `"image/png"` or `""`. Also `func parseURIList(s string) []string`, and `Read` for this OS.

- [ ] **Step 1: Write the failing tests** in `parse_test.go`:
  - `TestPickTypeFilesFirst`: `[]string{"image/png", "text/uri-list"}` gives `"text/uri-list"`.
  - `TestPickTypeImage`: `[]string{"TARGETS", "image/png"}` gives `"image/png"`.
  - `TestPickTypeTextOnly`: `[]string{"text/plain", "UTF8_STRING"}` gives `""`.
  - `TestParseURIList`: `"# comment\r\nfile:///home/u/a%20b.png\r\nfile:///tmp/c.go\r\nhttps://x/y\r\n"` gives `["/home/u/a b.png", "/tmp/c.go"]`. Comment lines and non-file URLs are dropped, and percent-escapes are decoded.
- [ ] **Step 2: Run** `go test ./gohome/internal/clipboard/ -run 'PickType|URIList'`. Expected: FAIL.
- [ ] **Step 3: Implement** `parse.go` and `read_unix.go`:
  - Pick the tool: `wl-paste` when `WAYLAND_DISPLAY` is set, else `xclip` when `DISPLAY` is set. With neither variable set, return `ErrNoDisplay`. When the chosen tool is missing from `PATH` (`exec.LookPath`), return `ErrNoTool`.
  - List the types with `wl-paste --list-types`, or `xclip -selection clipboard -t TARGETS -o`. Fetch the chosen type with `wl-paste --no-newline --type <t>`, or `xclip -selection clipboard -t <t> -o`.
  - An empty `pickType` result gives `ErrEmpty`. So does a URI list with no file paths left.
- [ ] **Step 4: Run** `go test ./gohome/internal/clipboard/`. Expected: PASS.
- [ ] **Step 5: Commit** with the message `feat(clipboard): read files and images with wl-paste or xclip`.

### Task 5: Windows reader

**Files:**
- Create: `gohome/internal/clipboard/read_windows.go`
- Create: `gohome/internal/clipboard/capture_windows_test.go`
- Modify: `go.mod` (`golang.org/x/sys` becomes a direct dependency)

**Interfaces:**
- Produces: `Read` for Windows, and the helpers `openClipboard(ctx context.Context) error`, `closeClipboard()`, `formatBytes(format uint32) ([]byte, error)` that the capture test uses.
- Consumes: `dibToPNG` (Task 2), `Content` and `ErrEmpty` (Task 1).

- [ ] **Step 1: Implement** `read_windows.go`. Load the DLLs with `windows.NewLazySystemDLL`, so only the system folder is searched: `user32` (`OpenClipboard`, `CloseClipboard`, `IsClipboardFormatAvailable`, `GetClipboardData`, `RegisterClipboardFormatW`), `kernel32` (`GlobalLock`, `GlobalUnlock`, `GlobalSize`) and `shell32` (`DragQueryFileW`).
  - Call `runtime.LockOSThread()` between open and close.
  - `OpenClipboard(0)` can fail while another app holds the clipboard. Retry up to 10 times, 20 ms apart, and respect `ctx`.
  - Order of checks: `CF_HDROP` (15) gives the file paths. Then the registered `PNG` format gives PNG bytes. Then `CF_DIBV5` (17), then `CF_DIB` (8), each converted with `dibToPNG`. Otherwise return `ErrEmpty`.
  - Copy the bytes out of the global memory before `GlobalUnlock`.
- [ ] **Step 2: Write the capture test** `TestCaptureSamples` in `capture_windows_test.go`. It runs only when `-capture=<name>` is given (a package-level `flag.String`) and is skipped otherwise. It writes each format present on the clipboard: `CF_DIB` to `testdata/<name>.dib`, `CF_DIBV5` to `testdata/<name>.dibv5`, and the registered `PNG` format to `testdata/<name>.png`. It logs which ones it wrote. The commands are in `testdata/README.md` (Task 2).
- [ ] **Step 3: Run** `go mod tidy`. Check that the only change is that `golang.org/x/sys` moved to the direct block (`git diff go.mod go.sum`).
- [ ] **Step 4: Cross-check** with `GOOS=windows go vet ./gohome/internal/clipboard/`, `GOOS=windows go test -c -o /dev/null ./gohome/internal/clipboard/` and `GOOS=windows golangci-lint run ./gohome/internal/clipboard/`. Expected: no errors. This also compiles the capture test.
- [ ] **Step 5: Cross-build** with `GOOS=windows GOARCH=amd64 go build -o /dev/null ./gohome/cmd/gohome` and `GOOS=linux go build -o /dev/null ./gohome/cmd/gohome`. Expected: success.
- [ ] **Step 6: Commit** with the message `feat(clipboard): read files and images with the Win32 clipboard API`.

### Task 6: TUI paste key, empty paste and insertion

**Files:**
- Create: `gohome/internal/tui/clipboard_paste.go`
- Create: `gohome/internal/tui/clipboard_paste_test.go`
- Modify: `gohome/internal/tui/model.go` (fields, setters, an `Update` case for `clipboardPasteMsg`, a default reader in `New`)
- Modify: `gohome/internal/tui/model_keys.go` (`handleNormalKey`: case `"ctrl+v", "alt+v"`; `handlePaste`: empty content in the editor branch)
- Modify: `gohome/internal/tui/editor.go` (add `InsertToken`)
- Modify: `gohome/internal/tui/tui_snapshot_test.go`, plus new golden files

**Interfaces:**
- Consumes: `clip.Read`, `clip.Save`, `clip.Content`, and the `clip.Err*` errors.
- Produces:
  - `func (m *Model) SetClipboardDir(dir string)`
  - `func (m *Model) SetClipboardReader(r func(context.Context) (clip.Content, error))`. `New` sets it to `clip.Read`.
  - `type clipboardPasteMsg struct { paths []string; err error }`
  - `func (e *EditorComponent) InsertToken(s string)`. It adds a space before `s` when the rune before the cursor exists and is not whitespace, and always adds one space after it.
  - `func formatPastePaths(paths []string, home string) string`. It shortens each path with `shortenPath(p, home)`, wraps a path that contains a space or tab in double quotes (or in single quotes when the path itself contains `"`), and joins the paths with single spaces.
  - Model fields `clipboardDir string`, `readClipboard func(context.Context) (clip.Content, error)`, `clipboardBusy bool`.

- [ ] **Step 1: Write the failing tests** in `clipboard_paste_test.go` (package `tui`, using `pasteModel()` from `paste_test.go`). A helper `runClipboard(m, key)` sends the key (or an empty paste), runs the returned command and feeds its message back to `Update`. Each test sets `m.homeDir`, `m.SetClipboardDir(t.TempDir())`, and a reader that returns fixed content (a PNG encoded in the test, as in Task 1):
  - `TestClipboardKeyInsertsImagePath`: `ctrl+v` with PNG content makes the editor value `<shortened saved path> ` (with the trailing space), and the file exists in the clipboard folder.
  - `TestAltVAndEmptyPasteAlsoRead`: `alt+v`, and `tea.PasteMsg{Content: ""}`, each insert the path.
  - `TestClipboardFilesQuotedAndFound`: the reader returns `Files: []string{dir+"/Screenshot 2026-12-10 at 07.43.36.png", dir+"/b.png"}` (real files written in the test). The editor holds the first path in double quotes and the second without. `image.FindPaths(m.editor.Value(), m.cwd, m.homeDir)` returns both absolute paths.
  - `TestClipboardSpacingMidWord`: editor `"look"` with the cursor at the end gives `"look <path> "`. An empty editor gives `"<path> "` with no leading space.
  - `TestClipboardErrorsSetStatus`: `ErrEmpty`, `ErrNoTool`, `ErrNoDisplay` and `errors.New("boom")` give the four status messages from Global Constraints. The editor is unchanged.
  - `TestClipboardSecondPressIgnored`: two `ctrl+v` presses before the first message returns give one command (the second press returns nil). The reader runs once.
  - `TestClipboardNotReadInApprovalOrModal`: with an approval prompt open (`sendReq`), and with the help overlay open, `ctrl+v` and an empty paste do not call the reader.
  - `TestNonEmptyPasteUnchanged`: `tea.PasteMsg{Content: "x"}` does not call the reader.
- [ ] **Step 2: Run** `go test ./gohome/internal/tui/ -run Clipboard`. Expected: FAIL (undefined: SetClipboardDir).
- [ ] **Step 3: Implement** the code in the files listed. `startClipboardPaste() tea.Cmd` returns nil while `clipboardBusy` is set. Otherwise it sets the flag, copies `readClipboard`, `clipboardDir` and `homeDir` into local variables, and returns a command. The command runs the read under `context.WithTimeout(context.Background(), 5*time.Second)`, saves PNG content with `clip.Save`, and returns `clipboardPasteMsg`. The `Update` case clears `clipboardBusy`, then inserts `formatPastePaths(...)` with `m.editor.InsertToken`, or sets `m.statusMsg`. The empty-paste check sits in `handlePaste` after the approval and modal branches, so those branches stay as they are. Using `errors.Is` for the status mapping is enough.
- [ ] **Step 4: Run** `go test ./gohome/internal/tui/`. Expected: PASS, including the existing `paste_test.go`.
- [ ] **Step 5: Add snapshots** to `tui_snapshot_test.go`: `editor_clipboard_path` (the editor after a pasted image path, with `homeDir` set so the path shows as `~/.gohome/clipboard/<hash>.png`), and `clipboard_empty_status` (the status line `No image or file in clipboard`). Run `go test ./gohome/internal/tui/ -run TestSnapshots -update`, check the two new golden files by eye, then run without `-update`. Expected: PASS.
- [ ] **Step 6: Commit** with the message `feat(tui): paste clipboard images and files as paths`.

### Task 7: Startup wiring and cleanup

**Files:**
- Modify: `gohome/cmd/gohome/tui.go` (next to `m.SetHomeDir(a.userHome)`)

**Interfaces:**
- Consumes: `clip.Clean`, `clip.DirName`, `Model.SetClipboardDir`.

- [ ] **Step 1: Implement.** Set `dir := filepath.Join(a.home, clipboard.DirName)` and call `m.SetClipboardDir(dir)`. Then call `clipboard.Clean(dir, 24*time.Hour, time.Now())`, logging any error with `slog.Debug`. The folder is small, so the cleanup runs before the program starts and does not delay startup.
- [ ] **Step 2: Build and run**: `go build -ldflags "-X main.version=dev" -o bin/gohome ./gohome/cmd/gohome`. Start `./bin/gohome` in iTerm2, take a screenshot to the clipboard (Cmd+Ctrl+Shift+4), and press Ctrl+V. Expected: the editor shows `~/.gohome/clipboard/<hash>.png`. Sending it shows `[image: <hash>.png WxH]` in the chat.
- [ ] **Step 3: Commit** with the message `feat: wire clipboard folder and startup cleanup`.

### Task 8: Docs, help, flowchart and manual tests

**Files:**
- Modify: `gohome/internal/tui/help.go` (a line after `Ctrl+Y`: `"  Ctrl+V/Alt+V  Paste image or copied files from clipboard"`)
- Modify: `README.md` (key table row: `Ctrl+V` / `Alt+V`, which pastes an image or copied files from the clipboard as a path; Windows Terminal uses Ctrl+V itself, so use Alt+V there)
- Modify: `gohome/internal/tui/flowchart_nodes_app_test.go` (user_input nodes and edges)
- Regenerate: `docs/design/gallery.html`, `docs/design/flowchart.html`
- Modify: `docs/ADR.md` (new ADR-023, and the "Phase 2" sentence in ADR-022)
- Modify: `docs/FOLLOWUP_TASKS.md` (remove 158, add 163, set "next: 164")
- Modify and add: `docs/MANUAL_TESTING.md` (keep the current content, add a clipboard section)

- [ ] **Step 1: Add flowchart nodes** in the `user_input` area:
  - `ui_clip_key`: "Ctrl+V or Alt+V, or an empty paste, in the editor: read the clipboard (ignored while a read runs)". Anchor: `internal/tui.(*Model).startClipboardPaste`.
  - `ui_clip_files`: "Copied files: type their paths". Anchor: `internal/tui.formatPastePaths`.
  - `ui_clip_image`: "Image: save to ~/.gohome/clipboard/ and type the path". Anchor: `internal/clipboard.Save`. Give it a `Screen` built like the `editor_clipboard_path` snapshot.
  - `ui_clip_err`: "Nothing usable or no clipboard: status message". Anchor: `internal/tui.(*Model).Update`.

  Add edges from `ui_editor` to `ui_clip_key`, and from `ui_clip_key` to each of the other three nodes.
- [ ] **Step 2: Regenerate and run**: `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`, then `go test ./gohome/internal/tui/`. Expected: PASS.
- [ ] **Step 3: Write ADR-023**, "Clipboard paste inserts a path". Use Context, Decision and Consequences, with the content taken from the spec:
  - inserting a path, not a tag (follow-up 163)
  - the keys, and the empty paste
  - the check order: files, then image
  - each OS reader, and why Windows uses the Win32 API and not PowerShell
  - the folder, the hash names and the 24-hour cleanup
  - SSH out of scope
  - the new direct dependency `golang.org/x/sys`

  In ADR-022, change "Phase 2, clipboard paste, is follow-up 158." to "Phase 2, clipboard paste, is ADR-023."
- [ ] **Step 4: Update `FOLLOWUP_TASKS.md`.** Remove item 158. Add item 163 under the image or TUI area, with the text from the spec's "Docs to update" section. Set "next: 164".
- [ ] **Step 5: Add a "Clipboard paste" section to `docs/MANUAL_TESTING.md`.** It has one checklist row each for iTerm2 and Windows Terminal (PowerShell):
  - a screenshot, then Cmd+V or Ctrl+V. Record whether the terminal sends an empty paste.
  - a screenshot, then Ctrl+V (macOS) or Alt+V (Windows).
  - one file copied in Finder or Explorer. The path appears, not the icon.
  - three files copied, one with a space in its name.
  - text in the clipboard: text paste unchanged, and the gohome key shows `No image or file in clipboard`.
  - send a pasted image: `[image: ...]` in the chat.
  - on Windows: capture the three DIB samples (see `gohome/internal/clipboard/testdata/README.md`).
- [ ] **Step 6: Commit**

```bash
git add gohome/internal/tui/help.go README.md gohome/internal/tui/flowchart_nodes_app_test.go docs/design docs/ADR.md docs/FOLLOWUP_TASKS.md docs/MANUAL_TESTING.md
git commit -m "docs: clipboard paste ADR, help, flowchart and manual tests"
```

### Task 9: Full verification

- [ ] **Step 1:** Run `go vet ./gohome/... && go vet -tags e2e ./gohome/... && golangci-lint run ./gohome/... && go test -race ./gohome/...`. Expected: all pass.
- [ ] **Step 2:** Run `go mod tidy -diff`. Expected: no output.
- [ ] **Step 3:** Cross-build linux/amd64, darwin/arm64, darwin/amd64 and windows/amd64 (no strip flags), and run `.github/scripts/size-guard.sh` on each binary. Expected: each one is under 22 MB.
- [ ] **Step 4:** Run the `gohome-full-test` skill on the branch.
- [ ] **Step 5:** Ask the user to run the manual checks in `docs/MANUAL_TESTING.md` on iTerm2 and Windows Terminal. Record their results there.
