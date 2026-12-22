# lite-cloud

[![CI](https://github.com/3ig/lite-cloud/actions/workflows/server-ci.yml/badge.svg)](https://github.com/3ig/lite-cloud/actions/workflows/server-ci.yml)
[![Release](https://img.shields.io/github/v/release/3ig/lite-cloud)](https://github.com/3ig/lite-cloud/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Your own file cloud, for a household or a small team. Point it at a folder and use it
from any browser, install it on your phone, share links, or mount it over WebDAV.

It is one small program with one config file: no separate database server, no sync
client, no import step. **Your files stay ordinary files in an ordinary folder.**

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/files-dark.webp">
  <img src="docs/images/files-light.webp" alt="A folder of photos in the lite-cloud web interface">
</picture>

## What you can do

- **Browse and view** photos, videos, music, PDFs and text in the browser, in light or dark
- **Upload** by dragging files or whole folders. Large files go up in pieces and carry on
  after a dropped connection
- **Share** a file or folder with a link, with an optional password and expiry date
- **Use it like an app** on your phone: add it to the home screen, and on Android send
  files to it from any other app
- **Play music** track after track, with next and previous from your headset, lock screen
  or car
- **Undo deletes** from the trash, for 30 days by default
- **Mount it** as a drive over WebDAV, or script it with the [JSON API](docs/api.md)
- **Make it yours** with your own name and colour

| Upload | Share |
|---|---|
| ![Several videos uploading, with progress for each](docs/images/uploads.webp) | ![Creating a share link with an expiry and optional password](docs/images/share-dialog.webp) |
| **View** | **What the other person sees** |
| ![A photo open in the full-screen viewer](docs/images/viewer.webp) | ![The public page of a shared folder](docs/images/share-page.webp) |

### On your phone

<p>
  <img src="docs/images/phone-files.webp" width="32%" alt="Photos in a grid on a phone">
  <img src="docs/images/phone-menu.webp" width="32%" alt="The menu for a file on a phone">
  <img src="docs/images/phone-music.webp" width="32%" alt="Playing music on a phone">
</p>

## Install

With Docker Compose:

```bash
mkdir lite-cloud && cd lite-cloud
curl -LO https://raw.githubusercontent.com/3ig/lite-cloud/main/deploy/docker/compose.yaml
curl -L -o .env https://raw.githubusercontent.com/3ig/lite-cloud/main/deploy/docker/.env.example
mkdir -p data/files && docker compose up -d
docker compose exec lite-cloud lite-cloud user add alice
```

Open <http://localhost:8080> and sign in. Anything you put in `data/files` is there.
To open it from other devices, set `LITE_CLOUD_BASE_URL` in `.env` to the address you'll use.

| Guide | For |
|---|---|
| [Docker Compose](docs/install-docker.md) | All settings, existing files, permissions, upgrades, backups |
| [Linux host](docs/install-host.md) | A release binary as a systemd service, without Docker |
| [HTTPS and reverse proxy](docs/reverse-proxy.md) | Access from outside: Caddy, nginx, Traefik, Nginx Proxy Manager |

lite-cloud runs on Linux, amd64 and arm64 (a Raspberry Pi is fine), and uses about
50 MB of RAM when idle.

## Using it

| Guide | |
|---|---|
| [User guide](docs/user-guide.md) | Uploading, sharing, trash, search, settings, keyboard shortcuts |
| [On your phone](docs/phone.md) | Installing it as an app, sharing files to it, backing up photos, music in the car |
| [WebDAV](docs/webdav.md) | Mounting it on Windows, macOS and Linux, and using it with rclone |

## Is it for you?

lite-cloud stays small on purpose. Know these before you choose it:

- **Everyone sees everything.** All accounts can read, change and delete all files. There
  are no private folders, roles or quotas.
- **No sync client.** It doesn't keep a folder on your computer in step with the server.
  WebDAV tools such as rclone can.
- **No editing** of documents in the browser, and no calendar or contacts.
- **Search looks at names,** not at what's inside files.

If you need those, look at Nextcloud or Seafile.

## How it works

The folder on disk is the only source of truth. There is no index: every listing reads the
disk, so files that arrive some other way (Samba, `rsync`, a camera import) show up right
away. If you stop using lite-cloud, your files are simply still there. The only things it
stores itself are accounts, app tokens, share links and settings, in one small SQLite file.

On security: all file access goes through Go's `os.Root`, so neither `../` nor a symlink
can reach outside the served folder, and a share link can't reach outside what was shared.
Passwords and tokens are stored as hashes, failed logins are rate limited, and files are
served so that they can't run scripts on your server's address. Found a problem? See
[SECURITY.md](SECURITY.md).

## Development

You need Go only; the built web interface is committed. To try it from a checkout:

```bash
cd server && go build -o lite-cloud ./cmd/lite-cloud
mkdir -p /tmp/lc/files
export LITE_CLOUD_DATA_ROOT=/tmp/lc/files LITE_CLOUD_BASE_URL=http://localhost:8080 \
  LITE_CLOUD_STATE_DIR=/tmp/lc/state LITE_CLOUD_CACHE_DIR=/tmp/lc/cache \
  LITE_CLOUD_UPLOAD_DIR=/tmp/lc/uploads LITE_CLOUD_TRASH_DIR=/tmp/lc/trash
./lite-cloud user add me && ./lite-cloud serve
```

| Folder | |
|---|---|
| [`server/`](server/) | The Go server and the web interface ([code overview](server/README.md)) |
| [`deploy/`](deploy/) | Compose file, example config, systemd unit |
| [`docs/`](docs/) | [All guides](docs/README.md) and the [API reference](docs/api.md) |

[CONTRIBUTING.md](CONTRIBUTING.md) explains how to propose a change and how releases are made.

## License

[MIT](LICENSE)
