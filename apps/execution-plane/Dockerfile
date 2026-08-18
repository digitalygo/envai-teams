FROM golang:1.26.6-alpine3.24 AS builder
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/gateway ./cmd/gateway

# dev: reusable Go toolchain for running go build/test/vet and the live lab suite
# against the mounted working tree. The production image above deliberately has NO
# Go toolchain, so every local dev/test command routes through this stage via
# `docker compose run --rm gateway-dev ...` (see Makefile test-go/test-go-live/go).
FROM golang:1.26.6-alpine3.24 AS dev
WORKDIR /src
# Module cache and build cache live on writable named volumes (see compose
# gateway-dev) so `go mod tidy` / `go get` can resolve new dependencies at run
# time. They are populated here (offline-first) and left world-writable because
# the container runs as the host uid/gid, which is unknown at build time. Go's
# cache only appends new modules, so a shared writable tree is safe.
ENV GOMODCACHE=/gomodcache \
    GOCACHE=/gocache
COPY go.mod go.sum* ./
RUN go mod download && mkdir -p /gomodcache /gocache && chmod -R a+rwX /gomodcache /gocache
# The source tree is provided at container run time (./apps/execution-plane:/src);
# the default command is just a sanity check that the toolchain is present.
CMD ["go", "version"]

FROM alpine:3.24
RUN apk add --no-cache ca-certificates \
    && addgroup -S gateway \
    && adduser -S -G gateway gateway
COPY --from=builder /out/gateway /usr/local/bin/gateway
USER gateway
EXPOSE 8081
ENTRYPOINT ["gateway"]
