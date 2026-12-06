# syntax=docker/dockerfile:1

ARG GO_VERSION="1.26.11"
ARG RUNNER_IMAGE="debian:bookworm"

# --------------------------------------------------------
# Builder
# --------------------------------------------------------

FROM golang:${GO_VERSION}-bookworm AS builder

RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive \
    apt-get install --no-install-recommends --assume-yes \
      build-essential \
      libsqlite3-dev

# Download go dependencies
WORKDIR /app
COPY go.* ./
RUN --mount=type=cache,target=/root/.cache/go-build \
  --mount=type=cache,target=/root/go/pkg/mod \
  go mod download

# Copy the remaining files
COPY backend ./backend
COPY .git ./.git

# Build binary
RUN --mount=type=cache,target=/root/.cache/go-build \
  --mount=type=cache,target=/root/go/pkg/mod \
  go build \
  -mod=readonly \
  -o /app/build/zenao-backend \
  ./backend

# --------------------------------------------------------
# Runner
# --------------------------------------------------------

FROM ${RUNNER_IMAGE}

RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive \
    apt-get install --no-install-recommends --assume-yes \
      libsqlite3-0 \
      ca-certificates \
 && rm -rf /var/lib/apt/lists/*

# Run as an unprivileged user
RUN groupadd --system --gid 10001 zenao \
 && useradd --system --uid 10001 --gid zenao --home-dir /app --no-create-home --shell /usr/sbin/nologin zenao \
 && mkdir -p /app \
 && chown zenao:zenao /app

COPY --from=builder /app/build/zenao-backend /bin/zenao-backend

ENV HOME=/app
WORKDIR $HOME

USER zenao

EXPOSE 4242

# Calls the Health RPC, which also checks database reachability.
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD ["/bin/zenao-backend", "healthcheck", "--addr", "127.0.0.1:4242", "--timeout", "4s"]

ENTRYPOINT ["/bin/zenao-backend", "start", "--bind-addr", "0.0.0.0:4242"]
