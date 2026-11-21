# The base and Claude Code are pinned, so two machines that build from the same gadfly commit run
# the same ones. git and jq come unpinned from the base's Debian release.
FROM python:3.12-slim-bookworm@sha256:935c3c5b12357a7e10caa9c1e6ca5692344d97cf229832ef584be2cec9fc03df

ARG CLAUDE_VERSION=2.1.330
ARG CLAUDE_SHA256_LINUX_ARM64=6016f90cac783e367fb1aa97c768a2efb94a0128a5b46b70fb3d8fcbbd9dd444
ARG CLAUDE_SHA256_LINUX_X64=f390eaa0814e6a1bff74cbb47acb74cb9c89d30ced809fe0af5af00c7bfe8ebb
ARG TARGETARCH

RUN apt-get update \
    && apt-get install -y --no-install-recommends git jq \
    && rm -rf /var/lib/apt/lists/*

RUN set -eu; \
    arch="${TARGETARCH:-$(dpkg --print-architecture)}"; \
    case "${arch}" in \
        arm64) platform=linux-arm64; sum="${CLAUDE_SHA256_LINUX_ARM64}" ;; \
        amd64) platform=linux-x64; sum="${CLAUDE_SHA256_LINUX_X64}" ;; \
        *) echo "no pinned Claude Code build for ${arch}" >&2; exit 1 ;; \
    esac; \
    python3 -c 'import sys, urllib.request; urllib.request.urlretrieve(sys.argv[1], sys.argv[2])' \
        "https://downloads.claude.ai/claude-code-releases/${CLAUDE_VERSION}/${platform}/claude" /usr/local/bin/claude; \
    echo "${sum}  /usr/local/bin/claude" | sha256sum -c -; \
    chmod 755 /usr/local/bin/claude

RUN useradd --create-home --uid 1000 --shell /bin/bash bench

# The version is pinned above, and claude.ai connectors would let account differences reach a review.
ENV DISABLE_AUTOUPDATER=1 \
    ENABLE_CLAUDEAI_MCP_SERVERS=false

COPY entrypoint.sh /usr/local/bin/bench-entrypoint
USER bench
WORKDIR /home/bench
ENTRYPOINT ["/usr/local/bin/bench-entrypoint"]
CMD ["claude", "--version"]
