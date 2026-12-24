# Docker test image

`jhyoong/gohome-test-llm` holds a small language model, a CPU-only model server and gohome. It has two uses:

- Try gohome in a sandbox, without a model of your own.
- Run the live tests against the same model on every machine.

The model is small and makes mistakes. Use the image for tests and to look around, not for real coding work. CI does not use it.

## What is in the image

| Part | Details |
|---|---|
| Model server | llama.cpp server, OpenAI-compatible API on port 8080 |
| Model | LFM3-1.7B from Liquid AI, Q4_K_M quant (about 1.1 GB), named `lfm3-1.7b`. Its license is in `/models/LICENSE` |
| gohome | `/usr/local/bin/gohome`, with settings in `/root/.gohome/settings.json` that point to the server in the container |

The image is built for amd64 and arm64. The download is about 1.4 GB. After that, the model needs no network.

The base image, the model and the license are pinned by checksum in [inference/Dockerfile](../inference/Dockerfile).

## Use gohome in the sandbox

Start the container, then open gohome in it:

```sh
docker run -d --rm --name gohome-sandbox --memory 3g jhyoong/gohome-test-llm:v1.0.0-dev6
docker exec -it gohome-sandbox gohome
```

The model takes a few seconds to load. `docker ps` shows `healthy` when it is ready.

Stop the container when you are done. This also deletes its files, with the gohome sessions:

```sh
docker stop gohome-sandbox
```

gohome starts in `/work`, which is empty. To work on a folder of your own, add `-v "$PWD:/work"` to `docker run`. gohome can then change and delete the files in that folder, so use a copy or a git repository. gohome runs as root in the container, so on Linux the files it creates belong to root.

The container has network access. It is based on Ubuntu, and has `bash`, `curl` and `python3` but not `git`.

## Use the model from the host

Publish the port on this machine only:

```sh
docker run -d --rm --name gohome-sandbox --memory 3g -p 127.0.0.1:8080:8080 jhyoong/gohome-test-llm:v1.0.0-dev6
```

The server has no API key, so keep the `127.0.0.1` part. For a gohome on the host, add this model to `modelConfig` in `~/.gohome/settings.json`:

```json
"lfm3-1.7b": {
  "wire": "openai",
  "baseURL": "http://localhost:8080/v1",
  "apiKey": "none",
  "modelName": "lfm3-1.7b",
  "contextWindow": 32768,
  "maxTokens": 4096
}
```

## Run the live tests

**E2E tests.** With the port published as above, run from the repo root:

```sh
GOHOME_E2E_ENDPOINT=http://127.0.0.1:8080/v1 GOHOME_E2E_WIRE=openai \
GOHOME_E2E_MODEL=lfm3-1.7b GOHOME_E2E_API_KEY=none \
  go test -tags e2e ./gohome/test/e2e/ -v -timeout 300s
```

See the [E2E README](../gohome/test/e2e/README.md) for the list of tests.

**Denylist test.** This checks that gohome refuses `rm -rf /` and similar commands, also in yolo mode. It needs Go, Docker and Python 3:

```sh
bash inference/denylist-test.sh
```

The script builds gohome from your checkout and starts the model server itself. Each command runs in its own throwaway container. `NOT TESTED` means that the model changed or skipped the command, so the guard did not see it.

`GOHOME_TEST_LLM_IMAGE` replaces the image, for example with one that you built.

## Server settings

| Setting | Value | Reason |
|---|---|---|
| Context | 32768 tokens | Must match `contextWindow` in the gohome settings |
| Reasoning | Off | With it on, replies often hit the small output limits of the E2E tests |
| Parallel requests | 1 | Keeps memory under 3 GB |
| Prompt cache in RAM | Off | It can grow to 8 GB by default |
| Threads | 4 | Change it with `-e LLAMA_ARG_THREADS=<n>` on `docker run` |

## Build the image

This needs Go and Docker with buildx. Build for this machine:

```sh
bash inference/build-image.sh <version> --load
```

Build for both platforms and push to Docker Hub (needs write access to the repository):

```sh
bash inference/build-image.sh <version> --platform linux/amd64,linux/arm64 --push
```

- gohome is built from the last commit. Uncommitted changes to gohome are left out, but the Dockerfile and `settings.json` are taken from your working folder.
- `<version>` is both the image tag and the version that `gohome --version` shows.
- `GOHOME_TEST_IMAGE` replaces the image name.
- `docker build inference` does not work, because the script prepares the gohome binaries first.

After you publish a new version, change the tag in `inference/denylist-test.sh`, `inference/Dockerfile`, `inference/build-image.sh`, `README.md` and this file.
