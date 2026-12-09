# Lightweight CPU-only LLM endpoint for tests
# llama.cpp server (OpenAI-compatible API) + LFM3-1.7B, Q4_K_M quant (~1.1 GB)
#
# Build:  docker build -t test-llm .
# Run:    docker run --rm -p 8080:8080 test-llm
# API:    http://localhost:8080/v1/chat/completions

# LFM3 needs llama.cpp build b11960 or newer. ":server" tracks the latest
# CPU build; pin a specific build tag for reproducible runs. CI does not use
# this image: the e2e tests and inference/denylist-test.sh run by hand.
ARG LLAMA_IMAGE=ghcr.io/ggml-org/llama.cpp:server
FROM ${LLAMA_IMAGE}

# Model is baked into the image so tests need no network at runtime.
ARG MODEL_URL=https://huggingface.co/LiquidAI/LFM3-1.7B-GGUF/resolve/main/LFM3-1.7B-Q4_K_M.gguf
ADD ${MODEL_URL} /models/model.gguf

EXPOSE 8080

# The base image's entrypoint is llama-server, so these are its arguments.
#   --jinja          use the model's chat template; enables OpenAI "tools" / "tool_calls"
#   -c 8192          small context keeps RAM low on CI runners
#   sampling values  Liquid's recommended settings for tool use
# Reasoning is on by default for LFM3 and is returned in "reasoning_content".
CMD ["-m", "/models/model.gguf", \
     "--host", "0.0.0.0", \
     "--port", "8080", \
     "--alias", "lfm3-1.7b", \
     "--jinja", \
     "-c", "8192", \
     "--temp", "0.1", \
     "--top-k", "50", \
     "--repeat-penalty", "1.1"]