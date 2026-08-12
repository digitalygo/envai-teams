FROM golang:1.26.5-alpine3.24 AS builder
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/gateway ./cmd/gateway

# dev: reusable Go toolchain for running go build/test/vet and the live lab suite
# against the mounted working tree. The production image above deliberately has NO
# Go toolchain, so every local dev/test command routes through this stage via
# `docker compose run --rm gateway-dev ...` (see Makefile test-go/test-go-live/go).
FROM golang:1.26.5-alpine3.24 AS dev
WORKDIR /src
# Pre-populate the module cache so live test/run commands work offline against the
# bind-mounted source without re-resolving modules on every invocation.
COPY go.mod go.sum* ./
RUN go mod download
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
