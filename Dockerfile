# syntax=docker/dockerfile:1.7
ARG NODE_IMAGE=node:24-alpine
ARG GO_IMAGE=golang:1.24-alpine
ARG RUNTIME_IMAGE=alpine:3.20

FROM --platform=$BUILDPLATFORM ${NODE_IMAGE} AS admin
WORKDIR /src/web/admin
COPY web/admin/package.json web/admin/pnpm-lock.yaml web/admin/pnpm-workspace.yaml web/admin/.npmrc ./
RUN corepack enable && corepack prepare pnpm@11.28.5 --activate && pnpm install --frozen-lockfile
COPY web/admin/ ./
RUN pnpm build

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS build
WORKDIR /src
RUN apk add --no-cache git
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=admin /src/web/admin/dist ./web/admin/dist
ARG VERSION=1.0.0
ARG TARGETOS=linux
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags "-s -w -X kernpad.Version=${VERSION}" -o /out/kernpad ./cmd/kernpad

FROM ${RUNTIME_IMAGE}
ARG VERSION=1.0.0
LABEL org.opencontainers.image.title="Kernpad" \
      org.opencontainers.image.description="Self-hosted Markdown content platform" \
      org.opencontainers.image.version="${VERSION}"
RUN apk add --no-cache ca-certificates tzdata wget && \
    addgroup -S -g 10001 kernpad && adduser -S -D -H -u 10001 -G kernpad kernpad
WORKDIR /app
COPY --from=build /out/kernpad /app/kernpad
COPY --from=build /src/themes /app/themes
RUN mkdir -p /app/data /app/logs && chown -R kernpad:kernpad /app
USER kernpad
ENV KERNPAD_DATA_DIR=/app/data \
    KERNPAD_ADDR=0.0.0.0:8080
EXPOSE 8080
VOLUME ["/app/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["/app/kernpad"]
CMD ["-addr", "0.0.0.0:8080"]
