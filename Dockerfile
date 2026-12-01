# syntax=docker/dockerfile:1

# Stage 1: build the embedded web player and admin console (Node 24)
FROM --platform=$BUILDPLATFORM node:24-slim AS frontend
ARG NPM_REGISTRY=""
WORKDIR /src

RUN if [ -n "$NPM_REGISTRY" ]; then npm config set registry "$NPM_REGISTRY"; fi

COPY web/package.json web/package-lock.json ./web/
RUN npm --prefix web ci

COPY admin/package.json admin/package-lock.json ./admin/
RUN npm --prefix admin ci

COPY web ./web
RUN npm --prefix web run build

COPY admin ./admin
RUN npm --prefix admin run build

# Stage 2: build the static Go server binary (supports linux/amd64 and linux/arm64)
FROM --platform=$BUILDPLATFORM golang:1.27 AS backend
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=v1.0.0
ARG GOPROXY=""
WORKDIR /src

RUN if [ -n "$GOPROXY" ]; then go env -w GOPROXY="$GOPROXY"; fi

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=frontend /src/web/dist ./web/dist
COPY --from=frontend /src/admin/dist ./admin/dist

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/smplayer ./cmd/smplayer

# Stage 3: minimal Debian runtime with ffmpeg and CJK fonts for generated covers
FROM debian:trixie-slim
ARG APT_MIRROR=""

RUN if [ -n "$APT_MIRROR" ]; then \
      sed -i "s|deb.debian.org|${APT_MIRROR}|g" /etc/apt/sources.list.d/debian.sources; \
    fi \
 && apt-get update \
 && apt-get install -y --no-install-recommends \
      ffmpeg \
      fonts-noto-cjk \
      ca-certificates \
      tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd -g 1000 smplayer \
 && useradd -u 1000 -g 1000 -m -s /usr/sbin/nologin smplayer \
 && mkdir -p /config /data /music \
 && chown -R smplayer:smplayer /config /data /music

COPY --from=backend /out/smplayer /usr/local/bin/smplayer
COPY --chmod=0755 deploy/docker/entrypoint.sh /usr/local/bin/entrypoint.sh

LABEL org.opencontainers.image.title="SMPlayer Music Server" \
      org.opencontainers.image.description="Self-hosted music server with web player, admin console, and Subsonic API" \
      org.opencontainers.image.source="https://github.com/ggttol/smplayer-music-server" \
      org.opencontainers.image.licenses="AGPL-3.0-only"

ENV TZ=UTC \
    SMPLAYER_CONFIG=/config/config.json \
    BACKUP_KEEP=14

USER smplayer
WORKDIR /data
EXPOSE 18100

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD /usr/local/bin/smplayer healthcheck -config "${SMPLAYER_CONFIG:-/config/config.json}"

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
