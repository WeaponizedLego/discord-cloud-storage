# syntax=docker/dockerfile:1
# Targets: `server` (default) and `fakediscord` (offline dev stack).

# Build natively and cross-compile (pure Go): fast on Apple Silicon even for linux/amd64.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    export CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH && \
    go build -trimpath -ldflags="-s -w" -o /out/dcs ./cmd/dcs && \
    go build -trimpath -ldflags="-s -w" -o /out/fakediscord ./cmd/fakediscord && \
    mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot AS fakediscord
COPY --from=build /out/fakediscord /fakediscord
EXPOSE 8081
ENTRYPOINT ["/fakediscord"]

FROM gcr.io/distroless/static-debian12:nonroot AS server
COPY --from=build /out/dcs /dcs
# Owned by the nonroot user so a fresh named volume is writable.
COPY --from=build --chown=65532:65532 /out/data /data
USER nonroot
EXPOSE 8080
ENTRYPOINT ["/dcs"]
