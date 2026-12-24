#!/usr/bin/env bash
# Builds the test image: model server + gohome from the last commit (HEAD).
# Uncommitted changes to gohome are not included.
#
# Usage:  bash inference/build-image.sh <version> [docker buildx build options]
#   This machine only:   bash inference/build-image.sh v1.0.0-dev6 --load
#   Both, and push:      bash inference/build-image.sh v1.0.0-dev6 \
#                          --platform linux/amd64,linux/arm64 --push
# GOHOME_TEST_IMAGE replaces the image name (default jhyoong/gohome-test-llm).
set -eu

[ "$#" -ge 1 ] || { echo "usage: $0 <version> [docker buildx build options]" >&2; exit 2; }
VERSION=$1
shift
ROOT=$(cd "$(dirname "$0")/.." && pwd)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/gohome-image.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

# A clean clone, so that --version shows the commit without "-dirty".
git clone -q "$ROOT" "$WORK/src"
mkdir "$WORK/context"
for arch in amd64 arm64; do
	(cd "$WORK/src" && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build \
		-ldflags "-s -w -X main.version=$VERSION" -o "$WORK/context/gohome-$arch" ./gohome/cmd/gohome)
done
cp "$ROOT/inference/settings.json" "$WORK/context/"

docker buildx build -f "$ROOT/inference/Dockerfile" \
	-t "${GOHOME_TEST_IMAGE:-jhyoong/gohome-test-llm}:$VERSION" "$@" "$WORK/context"
