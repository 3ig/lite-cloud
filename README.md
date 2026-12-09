# lite-cloud

A small self-hosted file server and (soon) Android app for one household. It serves a
plain folder over a JSON API, a mobile-friendly web UI, public share links and
WebDAV.

**The filesystem is the only source of truth.** There is no file index: every
listing reads the disk, so files copied in over Samba and files uploaded through
the app see each other immediately. The only state the server keeps is users,
app tokens and share links, in a small SQLite file.

| Folder | What |
|---|---|
| [`server/`](server/) | The Go server: one static binary, one config file |
| [`android/`](android/) | The Android app (not started yet) |
| [`deploy/`](deploy/) | systemd unit, example config, install notes |
| [`docs/api.md`](docs/api.md) | HTTP API reference |

## Features

- A clean web UI (Preact, shadcn-style) with light and dark themes, list and grid views,
  and phone-friendly sheets and menus
- Browse, view (photos, video and music with seeking, PDFs, text), download
- Chunked, resumable uploads (32 MB chunks, atomic rename when finished)
- Rename, move, new folder, delete to a trash (kept 30 days), restore
- Search by name (streamed results)
- Thumbnails: images in pure Go, video, audio covers and HEIC via ffmpeg if installed
- Share links for a file or folder: 128-bit tokens, optional expiry and password,
  preview, download, zip of a folder
- App tokens (revocable) for the Android app, scripts and WebDAV
- WebDAV at `/dav/`
- Path safety: all access goes through Go's `os.Root`, so `../` and symlinks can't
  escape the served folder (and a share can't escape its shared folder)

## Quick start

```bash
cd server
go build -o lite-cloud ./cmd/lite-cloud
cp ../deploy/config.example.toml config.toml   # edit the paths
./lite-cloud -config config.toml user add me
./lite-cloud -config config.toml serve
```

See [`deploy/INSTALL.md`](deploy/INSTALL.md) for running it as a service.

## Releases

Pushing a tag `server-vX.Y.Z` builds static linux/amd64 and linux/arm64 binaries
and attaches them to a GitHub release (`.github/workflows/server-release.yml`).
