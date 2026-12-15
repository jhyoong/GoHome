#!/bin/sh
# Copies chroma's lexers package from the Go module cache, at the chroma
# version in go.mod, and stores each embedded XML file gzip-compressed.
# Run it after a chroma upgrade: sh gohome/internal/lexers/update.sh
set -eu

cd "$(dirname "$0")"
go mod download github.com/alecthomas/chroma/v2
src=$(go list -m -f '{{.Dir}}' github.com/alecthomas/chroma/v2)

# Remove the old copy. gzipfs.go and the tests are gohome's own files.
find . -maxdepth 1 -name '*.go' ! -name '*_test.go' ! -name gzipfs.go -delete
rm -rf embedded
mkdir embedded

for f in "$src"/lexers/*.go; do
	case "$f" in
	*_test.go) ;;
	*) cp "$f" . ;;
	esac
done
for f in "$src"/lexers/embedded/*.xml; do
	gzip -n -9 -c "$f" >"embedded/$(basename "$f").gz"
done
cp "$src/COPYING" LICENSE
chmod 644 ./*.go LICENSE embedded/*

# The one change to the copied code: embed the compressed files and read
# them through gzipFS (gzipfs.go), which serves them as plain XML.
sed -e 's|^//go:embed embedded$|//go:embed embedded/*.xml.gz|' \
	-e 's|^var embedded embed\.FS$|var embeddedGzip embed.FS|' \
	lexers.go >lexers.go.new
mv lexers.go.new lexers.go
if ! grep -q '^//go:embed embedded/\*\.xml\.gz$' lexers.go ||
	! grep -q '^var embeddedGzip embed\.FS$' lexers.go; then
	echo "update.sh: lexers.go changed upstream; update the sed lines" >&2
	exit 1
fi

# go vet reports chroma's unkeyed chroma.Rule and chroma.Token literals, and
# vet cannot skip a package. Let vet add the field names; nothing else changes.
go vet -composites -fix .
gofmt -l . | grep . && {
	echo "update.sh: gofmt finds unformatted files" >&2
	exit 1
}
go vet .
