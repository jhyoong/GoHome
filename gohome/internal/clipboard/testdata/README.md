# DIB test samples

The DIB tests use real Windows clipboard data. Capture the samples on Windows.
Until a sample exists, its test is skipped.

Each command copies the current clipboard image into this folder as
`<name>.dib` (or `.dibv5`). Optionally add `<name>.png` with the same image
to check every pixel.

```
go test ./gohome/internal/clipboard/ -run TestCaptureSamples -capture=snip         # after Win+Shift+S
go test ./gohome/internal/clipboard/ -run TestCaptureSamples -capture=printscreen  # after Print Screen
go test ./gohome/internal/clipboard/ -run TestCaptureSamples -capture=alpha        # after Chrome "Copy image" on a transparent PNG
```
