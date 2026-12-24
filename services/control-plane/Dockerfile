# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS builder
WORKDIR /src
ENV GOTOOLCHAIN=auto

COPY services/control-plane/go.mod services/control-plane/go.sum ./
RUN go mod download

COPY services/control-plane/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/control-plane ./cmd/server

FROM alpine:3.21 AS runtime
ARG TARGETARCH
ARG ESBUILD_VERSION=0.25.2

RUN apk add --no-cache ca-certificates git curl tzdata \
    && ARCH="${TARGETARCH:-$(uname -m)}" \
    && case "${ARCH}" in \
         amd64|x86_64) ESBUILD_PKG="linux-x64" ;; \
         arm64|aarch64) ESBUILD_PKG="linux-arm64" ;; \
         *) echo "Unsupported arch: ${ARCH}" && exit 1 ;; \
       esac \
    && curl -fsSL "https://registry.npmjs.org/@esbuild/${ESBUILD_PKG}/-/${ESBUILD_PKG}-${ESBUILD_VERSION}.tgz" \
       | tar -xz -C /tmp \
    && mv /tmp/package/bin/esbuild /usr/local/bin/esbuild \
    && chmod +x /usr/local/bin/esbuild \
    && rm -rf /tmp/package \
    && esbuild --version \
    && git --version

WORKDIR /app
COPY --from=builder /out/control-plane /app/control-plane

ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/app/control-plane"]
