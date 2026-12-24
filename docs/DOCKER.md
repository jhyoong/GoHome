# Docker images

gohome comes in two images. Use them to try gohome, or to test a release or a change, without giving it access to your machine.

| | `slim` | `llm` |
|---|---|---|
| Contents | Debian, gohome, `git`, `curl` | gohome, llama.cpp server, a small model |
| Model | Your own endpoint | LFM3-1.7B, on the CPU |
| Use | Real work and tests with a good model | Demos, and tests with the same model on every machine |
| Release image | `jhyoong/gohome:<version>`, `:latest` | `jhyoong/gohome:<version>-llm`, `:latest-llm` |
| Local test image | `gohome-dev:slim` | `gohome-dev:llm` |

The release images are on Docker Hub for amd64 and arm64. The local test images are built by `docker/dev.sh` and are never pushed.

gohome runs as root in the container and starts in `/work`. The container has network access.

## Run a release

**slim.** This uses your settings and the current folder:

```sh
docker run -it --rm --init \
  -v "$HOME/.gohome/settings.json:/root/.gohome/settings.json:ro" \
  -v "$PWD:/work" \
  jhyoong/gohome:latest
```

- gohome can change and delete the files in the mounted folder. On Linux, the files it creates belong to root.
- Without the settings mount, the setup wizard opens.
- When a model uses `apiKeyEnv`, add `-e <NAME>` for that variable.
- In a container, `localhost` is the container itself. For a model server on the same machine, use `host.docker.internal` in `baseURL`. On Linux, also add `--add-host host.docker.internal:host-gateway`, and the server must listen on more than `127.0.0.1`.

**llm.** Start the model server, then open gohome in the same container:

```sh
docker run -d --rm --name gohome-llm --memory 3g jhyoong/gohome:latest-llm
docker exec -it gohome-llm gohome
docker stop gohome-llm
```

The model takes a few seconds to load. `docker ps` shows `healthy` when it is ready. The model is small and makes mistakes, so do not use it for real work.

## Test a change

`docker/dev.sh` builds gohome from your working tree, uncommitted changes included, and opens it in a container. It needs Go and Docker.

```sh
bash docker/dev.sh slim    # your own models
bash docker/dev.sh llm     # the model in the image
```

- Options after the name go to gohome, for example `bash docker/dev.sh slim --yolo --prompt "..."`.
- `GOHOME_DEV_DIR=<folder>` mounts a folder as `/work`. Without it, `/work` is empty.
- `slim` gets a copy of your `~/.gohome/settings.json` when the container starts. The file is never part of the image. `localhost` URLs in the copy point to the host, and the variables named by `apiKeyEnv` are passed on.
- The container and its sessions are deleted when gohome exits.
- `--build-only` builds the image and does not run it. The `llm` image downloads about 1.1 GB the first time.

## Live tests

**E2E tests** with the model in the image, from the repo root:

```sh
bash docker/dev.sh --build-only llm
docker run -d --rm --name gohome-llm --memory 3g -p 127.0.0.1:8080:8080 gohome-dev:llm

GOHOME_E2E_ENDPOINT=http://127.0.0.1:8080/v1 GOHOME_E2E_WIRE=openai \
GOHOME_E2E_MODEL=lfm3-1.7b GOHOME_E2E_API_KEY=none \
  go test -tags e2e ./gohome/test/e2e/ -v -timeout 300s

docker stop gohome-llm
```

The server has no API key, so keep the `127.0.0.1` part. See the [E2E README](../gohome/test/e2e/README.md) for the list of tests. The model is small, so a test can fail now and then, mostly `TestE2ECompactKeepsTask`. Run a failed test again before you look for a bug.

**Denylist test.** This checks that gohome refuses `rm -rf /` and similar commands, also in yolo mode. It also needs Python 3:

```sh
bash docker/denylist-test.sh
```

It builds gohome from your checkout, and builds `gohome-dev:llm` when it is missing. Each command runs in its own throwaway container. `NOT TESTED` means that the model changed or skipped the command, so the guard did not see it.

## Settings of the model server

| Setting | Value | Reason |
|---|---|---|
| Context | 32768 tokens | Must match `contextWindow` in `docker/settings-llm.json` |
| Reasoning | Off | With it on, replies often hit the small output limits of the E2E tests |
| Parallel requests | 1 | Keeps memory under 3 GB |
| Prompt cache in RAM | Off | It can grow to 8 GB by default |
| Threads | 4 | Change it with `-e LLAMA_ARG_THREADS=<n>` on `docker run` |

The server, the model and its license are pinned by checksum in [docker/Dockerfile.llm](../docker/Dockerfile.llm). The license is in the image at `/models/LICENSE`.

## How releases are published

`.github/workflows/docker.yml` runs when a GitHub release is published, not when the draft is made. It builds gohome from the tag, checks the version, sends one prompt to the model of the `llm` image, and pushes both images. `latest` and `latest-llm` do not move for a release that is marked as a pre-release on GitHub.

A pull request that changes `docker/` or the workflow runs the same build and checks without the push.

The workflow needs these repository settings (Settings > Secrets and variables > Actions):

| Name | Kind | Value |
|---|---|---|
| `DOCKERHUB_TOKEN` | Secret | Docker Hub access token with read and write access |
| `DOCKERHUB_USERNAME` | Variable | Docker Hub user |
| `DOCKERHUB_IMAGE` | Variable | Image name, `jhyoong/gohome` |
