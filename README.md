# lite-cloud

A small self-hosted file server for a household or a small team. It serves a plain
folder over a mobile-friendly web UI, public share links, WebDAV and a JSON API, with
an Android app on the way. One static Go binary, one config file, about 50 MB of RAM.

**The filesystem is the only source of truth.** There is no file index: every
listing reads the disk, so files copied in over Samba and files uploaded through
the app see each other immediately. The only state the server keeps is users,
app tokens and share links, in a small SQLite file.

| Folder | What |
|---|---|
| [`server/`](server/) | The Go server: one static binary, one config file |
| [`android/`](android/) | The Android app (not started yet) |
| [`deploy/`](deploy/) | example config, systemd unit, Docker Compose file |
| [`docs/`](docs/) | install guides, reverse proxy setup, API reference |

## Features

- A clean web UI (Preact, shadcn-style) with light and dark themes, list and grid views,
  and phone-friendly sheets and menus
- Browse, view (photos, video and music with seeking, PDFs, text), download
- Chunked, resumable uploads (32 MB chunks, atomic rename when finished)
- Rename, move, new folder, delete to a trash (kept 30 days), restore
- Search by name (streamed results)
- Music plays track after track, with next/previous from the car, headset or lock screen
- Thumbnails: images in pure Go, video, audio covers and HEIC via ffmpeg if installed
- Share links for a file or folder: 128-bit tokens, optional expiry and password,
  preview, download, zip of a folder, and a proper card (name, size,
  picture) when the link is sent in a chat app
- Installable as an app from the browser (a PWA): add it to the home screen for its own
  icon and window, and on Android share files into it from any app's share sheet
- App tokens (revocable) for the Android app, scripts and WebDAV
- WebDAV at `/dav/`
- Path safety: all access goes through Go's `os.Root`, so `../` and symlinks can't
  escape the served folder (and a share can't escape its shared folder)

## Install

**Docker Compose**: see the full guide, [docs/install-docker.md](docs/install-docker.md).

```bash
mkdir lite-cloud && cd lite-cloud
curl -LO https://raw.githubusercontent.com/3ig/lite-cloud/main/deploy/docker/compose.yaml
curl -L -o .env https://raw.githubusercontent.com/3ig/lite-cloud/main/deploy/docker/.env.example
mkdir -p data/files && docker compose up -d
docker compose exec lite-cloud lite-cloud user add alice     # then open http://localhost:8080
```

**Linux host with systemd**: a release binary or your own build, as a sandboxed
service. Step by step in [docs/install-host.md](docs/install-host.md).

**Reverse proxy and HTTPS**: Caddy, nginx, Traefik and Nginx Proxy Manager examples in
[docs/reverse-proxy.md](docs/reverse-proxy.md).

**Try it locally** with Go installed:

```bash
cd server && go build -o lite-cloud ./cmd/lite-cloud
mkdir -p /tmp/lc/files
export LITE_CLOUD_DATA_ROOT=/tmp/lc/files LITE_CLOUD_BASE_URL=http://localhost:8080 \
  LITE_CLOUD_STATE_DIR=/tmp/lc/state LITE_CLOUD_CACHE_DIR=/tmp/lc/cache \
  LITE_CLOUD_UPLOAD_DIR=/tmp/lc/uploads LITE_CLOUD_TRASH_DIR=/tmp/lc/trash
./lite-cloud user add me && ./lite-cloud serve
```

## Install on a phone

Open the web UI in Chrome on Android and choose **Install app** (or **Add to Home
screen**) from the menu; on an iPhone, use Safari's **Share → Add to Home Screen**. It
then opens in its own window with its own icon, named after your instance. On Android
the installed app also appears in the share sheet: share photos or other files to it,
pick a folder, and they upload. Installing needs HTTPS (or `localhost`); see
[docs/reverse-proxy.md](docs/reverse-proxy.md). This is in addition to the native
Android app that is planned.

## Releases

Pushing a tag `server-vX.Y.Z` builds static linux/amd64 and linux/arm64 binaries,
attaches them to a GitHub release, and publishes the multi-arch image
`ghcr.io/3ig/lite-cloud` with the tags `X.Y.Z`, `X.Y` and `latest`
(`.github/workflows/server-release.yml`).

## Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities privately as described
in [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE)
