# lite-cloud server image.
#
#   docker build -t lite-cloud .
#   docker build --build-arg FFMPEG=0 -t lite-cloud:slim .   # without ffmpeg (no video thumbnails)
#
# The web UI bundles are committed under server/internal/server/web/static, so
# this build needs Go only, not Node.

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25 AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w -X github.com/3ig/lite-cloud/server/internal/server.Version=${VERSION}" \
      -o /out/lite-cloud ./cmd/lite-cloud

FROM alpine:3.25
ARG FFMPEG=1
# tzdata: log times in $TZ. ffmpeg: video, audio-cover and HEIC thumbnails.
RUN apk add --no-cache ca-certificates tzdata \
 && if [ "$FFMPEG" = "1" ]; then apk add --no-cache ffmpeg; fi \
 && addgroup -S -g 1000 lite-cloud && adduser -S -D -H -u 1000 -G lite-cloud lite-cloud \
 && mkdir -p /data && chown lite-cloud:lite-cloud /data
COPY --from=build /out/lite-cloud /usr/local/bin/lite-cloud

# Everything lives under /data, which must be ONE mount: the served folder plus
# lite-cloud's own folder next to it. Deletes and finished uploads are renames,
# and a rename can't cross mount points.
ENV LITE_CLOUD_DATA_ROOT=/data/files \
    LITE_CLOUD_STATE_DIR=/data/.lite-cloud/state \
    LITE_CLOUD_CACHE_DIR=/data/.lite-cloud/cache \
    LITE_CLOUD_UPLOAD_DIR=/data/.lite-cloud/uploads \
    LITE_CLOUD_TRASH_DIR=/data/.lite-cloud/trash \
    LITE_CLOUD_LISTEN=:8080 \
    LITE_CLOUD_CONFIG=/etc/lite-cloud/config.toml \
    GOMEMLIMIT=400MiB

USER lite-cloud
EXPOSE 8080
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["lite-cloud"]
CMD ["serve"]

LABEL org.opencontainers.image.title="lite-cloud" \
      org.opencontainers.image.description="A small self-hosted file server: web UI, share links, WebDAV, chunked uploads" \
      org.opencontainers.image.source="https://github.com/3ig/lite-cloud" \
      org.opencontainers.image.licenses="MIT"
