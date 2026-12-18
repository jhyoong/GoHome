# lexers

A copy of chroma's `lexers` package (`github.com/alecthomas/chroma/v2/lexers`,
MIT licence, see `LICENSE`), at the chroma version in `go.mod`. gohome imports
it in place of chroma's package for syntax highlighting.

Why: chroma embeds its 279 XML lexer files uncompressed (about 2 MB). This copy
stores each one as `embedded/<name>.xml.gz` and reads them through `gzipfs.go`,
which makes the binary about 1.5 MB smaller and keeps every language. Startup
takes about 6 ms more. See review item A-S5 in
`docs/reviews/2026-12-15-simplify-binary-size-review.md`.

Changes to the copied files, all made by `update.sh`: the `//go:embed` line and
its variable name in `lexers.go`, and the field names that `go vet -fix` adds to
chroma's unkeyed `chroma.Rule` and `chroma.Token` literals. `gzipfs.go` and the
tests are gohome's own files.

After a chroma upgrade, run `sh gohome/internal/lexers/update.sh`, then
`go test ./gohome/internal/lexers/`. The tests compare the copy with chroma's
own package, so they fail while the copy is stale.
