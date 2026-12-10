# DIB test samples

The DIB tests use real Windows clipboard data. Capture the samples on Windows.
Until a sample exists, its test is skipped.

Each command saves every image format on the clipboard into this folder:
CF_DIB as `<name>.dib`, CF_DIBV5 as `<name>.dibv5`, and the registered PNG
format as `<name>.png`. Windows usually offers both DIB formats. Only some
apps offer the PNG format. When `<name>.png` exists, the tests check every
pixel of the converted DIB against it. The `-v` flag shows which files were
written.

```
go test ./gohome/internal/clipboard/ -v -run TestCaptureSamples -capture=snip         # after Win+Shift+S
go test ./gohome/internal/clipboard/ -v -run TestCaptureSamples -capture=printscreen  # after Print Screen
go test ./gohome/internal/clipboard/ -v -run TestCaptureSamples -capture=alpha        # after Chrome "Copy image" on a transparent PNG
```
