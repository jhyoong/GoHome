# Final review: feat/clipboard-paste (2026-12-10)

A review of the whole clipboard paste branch (ADR-023), commits `b5d596a..791d04c`, before the merge. Spec: `docs/superpowers/specs/2026-12-10-clipboard-paste-design.md`.

## What was checked

- The full diff against the spec and the plan: the readers for macOS, Windows and Linux, `Save` and `Clean`, the TUI keys and the empty-paste route, the inserted path text, the startup cleanup, ADR-023, the help text, the flowchart and `docs/MANUAL_TESTING.md`.
- Behavior the spec does not name, judged by what a user would expect: home folder shortening, a held Windows clipboard, re-pasted images and cleanup, Linux clipboards that offer more than one type.
- The checks from the last task: `go vet` (also with the `e2e` tag), `golangci-lint` on macOS and for Windows, `go test -race`, `go mod tidy -diff`, the four cross builds and the 22 MB size guard, and the generated docs.

## Findings

1. **Home shortening without a separator check.** `shortenPath` swapped any string prefix. Home `/home/al` turned `/home/alice/x.png` into `~ice/x.png`, and a home with a trailing separator gave `~.gohome/...`. Phase 1 only expands `~`, `~/` and `~\`, so the pasted path attached nothing and no message said so.
2. **Windows clipboard held open during the DIB conversion.** Decoding and encoding a large Print Screen ran while the clipboard was open, so other apps could not open it.
3. **A re-pasted image kept its old file time.** `Save` reused the file without touching it, so startup cleanup could remove it less than 24 hours after the new paste.
4. **Linux URI list with no local files.** When `text/uri-list` held only web links and `image/png` was also offered, the reader said the clipboard was empty.
5. **No guard for an empty clipboard folder.** With no folder set, `Save` wrote the image into the working folder.
6. **ADR-023 time limit wording.** The 5 second limit does not cover `GetClipboardData` on Windows, which can block while another app renders the data.
7. **`docs/MANUAL_TESTING.md`.** Section 7 named follow-up 163 (the `[image N]` item), the title and setup named only PRs 86 to 88 and `main`, rows C2 and C7 were near duplicates, there was no row for a TIFF-only copy on macOS, and "Results" sat before section 7.

Open items that are not code fixes:

- The Windows image path has never run on a real machine. The DIB tests skip until the three clipboard samples are captured (`gohome/internal/clipboard/testdata/README.md`, row C9 in `docs/MANUAL_TESTING.md`).
  - Update: the user captured the samples. The `.dibv5` samples from Snipping Tool and Print Screen failed the pixel check: Windows repeats the three colour masks after the 124-byte header, so the pixels were read 12 bytes early. The decoder now skips the repeated masks, and every sample test passes. All three samples also carried the registered `PNG` format, which the Windows reader prefers, so the DIB path is the fallback in practice.
- The `gohome-full-test` skill has not been run on this branch.
  - Update: run, all checks pass (`docs/reviews/2026-12-10-feat-clipboard-paste-live-test.md`).
- The Linux readers have never run on a real machine (rows L1 and L2).

## Fixed in this pass

- Item 1: `shortenPath` shortens only the home itself or a path inside it (the next character is a separator). Trailing separators on home are ignored. A root home (`/`, `C:\`) leaves the path unchanged. It does not call `filepath.Clean`, because on Windows that turns `/` into `\` and a path written with `/` would no longer match.
- Item 2: the Windows reader copies the files, PNG bytes or DIB bytes out, closes the clipboard, then converts the DIB.
- Item 3: `Save` sets the time of a reused file to now.
- Item 4: on Linux, an empty URI list falls back to `image/png` when it is offered.
- Item 5: an image with no clipboard folder set fails with `Clipboard read failed: no folder for clipboard images`.
- Item 6: ADR-023 Consequences say where the time limit holds.
- Item 7: `docs/MANUAL_TESTING.md` is corrected as listed above.

## What can wait

- Linux: fall back to `xclip` under XWayland when `WAYLAND_DISPLAY` is set but `wl-paste` is missing. Today the user sees `Clipboard needs wl-paste or xclip` and must install wl-clipboard. This matches the spec's tool rule.
- macOS: a newline in a copied file name.
- Unix: backslash and quote edge cases in pasted paths, where `formatPastePaths` and the phase 1 tokenizer may disagree.
- Windows: `DragQueryFileW` returns a 32-bit `UINT`, but the code uses the full return register; it should be cut to `uint32` first.
- Windows: a failed call can report `Errno(0)`, which gives an unclear error text.
