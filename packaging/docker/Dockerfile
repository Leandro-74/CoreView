# syntax=docker/dockerfile:1
# CoreView server image (server only — the agent runs on monitored
# hosts, never in a container). Build context is the repo root:
#   docker build -f packaging/docker/Dockerfile -t coreview-server:local .
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/coreview ./cmd/coreview \
 && mkdir -p /out/data && chown 65534:65534 /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/coreview /usr/local/bin/coreview
COPY --from=build --chown=65534:65534 /out/data /data
VOLUME ["/data"]
EXPOSE 8080
USER 65534:65534
ENTRYPOINT ["/usr/local/bin/coreview", "serve", "-listen", "0.0.0.0:8080", "-data-dir", "/data"]
