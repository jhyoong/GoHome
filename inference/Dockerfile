# Test image: CPU-only LLM endpoint + gohome, for tests and manual use in a sandbox
# llama.cpp server (OpenAI-compatible API) + LFM3-1.7B, Q4_K_M quant (~1.1 GB)
#
# Prebuilt for amd64 and arm64:  jhyoong/gohome-test-llm:v1.0.0-dev6
# Build:  bash inference/build-image.sh <version> --load   (needs Go)
#
# Start the model server, then open gohome in the same container:
#   docker run -d --rm --name gohome-sandbox --memory 3g jhyoong/gohome-test-llm:v1.0.0-dev6
#   docker exec -it gohome-sandbox gohome
#   docker stop gohome-sandbox
# Add "-p 127.0.0.1:8080:8080" to use the model from the host, at
# http://localhost:8080/v1/chat/completions
#
# Everything is pinned, so each machine tests against the same model server.
FROM ghcr.io/ggml-org/llama.cpp:server-v1.2.0@sha256:e3f7294ef852457f7eaebcd34bf021e26a5d3433d5f8f01183787debd3e109ca

# Model is baked into the image so tests need no network at runtime.
# The LFM license requires a copy of it with every copy of the model.
ARG MODEL_REPO=https://huggingface.co/LiquidAI/LFM3-1.7B-GGUF/resolve/cd0c74c575b5c416f3011b5b4c298077f26ca8c2
ADD --checksum=sha256:4d28ca14dedc0b3d0fcc2b3339f0e79931faa33874f3d24f522183a8fc70068c ${MODEL_REPO}/LICENSE /models/LICENSE
ADD --checksum=sha256:3793e1e6e2266919d6e015287221b41100175a98eddaba92e111aed3b05c93c4 ${MODEL_REPO}/LFM3-1.7B-Q4_K_M.gguf /models/model.gguf

LABEL org.opencontainers.image.description="CPU-only llama.cpp server with LFM3-1.7B (Liquid AI, LFM Open License v1.0) for GoHome tests" \
      org.opencontainers.image.source="https://github.com/jhyoong/GoHome"

# gohome comes last, so that a new version reuses the model layer.
# settings.json points it at the server in this container.
ARG TARGETARCH
COPY --chmod=755 gohome-${TARGETARCH} /usr/local/bin/gohome
COPY settings.json /root/.gohome/settings.json
# llama-server finds its libraries only from /app, so name that folder.
ENV LD_LIBRARY_PATH=/app
WORKDIR /work

# Override with -e when the container gets more or fewer CPUs.
ENV LLAMA_ARG_THREADS=4

EXPOSE 8080

# The base image's entrypoint is llama-server, so these are its arguments.
#   --jinja            use the model's chat template; enables OpenAI "tools" / "tool_calls"
#   --reasoning off    with thinking on, replies often hit the small output limits of the e2e tests
#   -np 1, --cache-ram 0, --ctx-checkpoints 2
#                      keep memory under 3 GB; the prompt cache can grow to 8 GB by default
#   sampling values    Liquid's recommended settings for tool use
CMD ["-m", "/models/model.gguf", \
     "--host", "0.0.0.0", \
     "--port", "8080", \
     "--alias", "lfm3-1.7b", \
     "--jinja", \
     "--reasoning", "off", \
     "-c", "32768", \
     "-np", "1", \
     "--cache-ram", "0", \
     "--ctx-checkpoints", "2", \
     "--temp", "0.1", \
     "--top-k", "50", \
     "--repeat-penalty", "1.1"]
