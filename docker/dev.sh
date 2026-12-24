#!/usr/bin/env bash
# Builds an image with gohome from the working tree, uncommitted changes
# included, and opens gohome in it. For this machine only, never pushed.
#
# Usage (from the repo root):
#   bash docker/dev.sh slim [gohome options]     your own models
#   bash docker/dev.sh llm [gohome options]      the model in the image
#   bash docker/dev.sh --build-only slim|llm     no run
#
# slim gets a copy of ~/.gohome/settings.json when the container starts. The
# file is never part of the image.
# GOHOME_DEV_DIR=<folder> mounts that folder as /work. Without it, /work is
# empty and is deleted with the container.
set -eu

run=1
if [ "${1:-}" = --build-only ]; then
	run=
	shift
fi
kind=${1:-}
case "$kind" in
slim | llm) shift ;;
*) echo "usage: $0 [--build-only] slim|llm [gohome options]" >&2; exit 2 ;;
esac

ROOT=$(cd "$(dirname "$0")/.." && pwd)
SETTINGS=$HOME/.gohome/settings.json
IMAGE=gohome-dev:$kind
if [ -n "$run" ] && [ "$kind" = slim ] && [ ! -f "$SETTINGS" ]; then
	echo "$SETTINGS not found: slim needs your own model settings" >&2
	exit 2
fi

WORK=$(mktemp -d "${TMPDIR:-/tmp}/gohome-image.XXXXXX")
container=
cleanup() {
	rm -rf "$WORK"
	[ -z "$container" ] || docker rm -f "$container" >/dev/null
}
trap cleanup EXIT

case "$(docker info --format '{{.Architecture}}')" in
aarch64 | arm64) arch=arm64 ;;
x86_64 | amd64) arch=amd64 ;;
*) echo "unknown Docker architecture" >&2; exit 2 ;;
esac
(cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build \
	-ldflags "-X main.version=dev" -o "$WORK/gohome-$arch" ./gohome/cmd/gohome)
cp "$ROOT/docker/settings-llm.json" "$WORK/"
# With a local copy of the base image, a build does not look it up online.
if [ "$kind" = slim ]; then
	base=$(sed -n 's/^FROM //p' "$ROOT/docker/Dockerfile.slim")
	docker image inspect "$base" >/dev/null 2>&1 || docker pull "$base" >&2
fi
docker build -t "$IMAGE" -f "$ROOT/docker/Dockerfile.$kind" "$WORK" >&2
[ -n "$run" ] || exit 0

tty=-i
if [ -t 0 ] && [ -t 1 ]; then tty=-it; fi
opts=()
if [ -n "${GOHOME_DEV_DIR:-}" ]; then
	opts+=(-v "$(cd "$GOHOME_DEV_DIR" && pwd):/work")
fi

if [ "$kind" = llm ]; then
	container=$(docker run -d --rm --memory 3g ${opts[@]+"${opts[@]}"} "$IMAGE")
	echo "waiting for the model" >&2
	for _ in $(seq 60); do
		if docker exec "$container" curl -sf http://localhost:8080/health >/dev/null; then
			docker exec "$tty" -e TERM -e COLORTERM "$container" gohome "$@"
			exit
		fi
		sleep 1
	done
	echo "model server did not start" >&2
	exit 1
fi

# Pass on the variables that hold API keys (apiKeyEnv in the settings).
for name in $(sed -nE 's/.*"apiKeyEnv" *: *"([A-Za-z_][A-Za-z0-9_]*)".*/\1/p' "$SETTINGS" | sort -u); do
	opts+=(-e "$name")
done
# In a container, localhost is the container itself, so point such URLs at the
# host. The settings are copied, so gohome can change them without touching
# yours.
# shellcheck disable=SC2016
docker run --rm --init "$tty" -e TERM -e COLORTERM ${opts[@]+"${opts[@]}"} \
	--add-host host.docker.internal:host-gateway \
	-v "$SETTINGS:/run/host-settings.json:ro" --entrypoint sh "$IMAGE" -c '
		mkdir -p /root/.gohome
		sed -E "s#://(localhost|127\.0\.0\.1)([:/\"])#://host.docker.internal\2#g" \
			/run/host-settings.json >/root/.gohome/settings.json
		exec gohome "$@"
	' sh "$@"
