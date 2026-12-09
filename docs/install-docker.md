# Installing lite-cloud with Docker Compose

The image is `ghcr.io/3ig/lite-cloud`, for linux/amd64 and linux/arm64. It includes
ffmpeg for video thumbnails, runs as an unprivileged user and listens on port 8080.

Prefer a plain service without containers? See [install-host.md](install-host.md).

## Quick start

```bash
mkdir lite-cloud && cd lite-cloud
curl -LO https://raw.githubusercontent.com/3ig/lite-cloud/main/deploy/docker/compose.yaml
curl -L -o .env https://raw.githubusercontent.com/3ig/lite-cloud/main/deploy/docker/.env.example
$EDITOR .env                       # at least LITE_CLOUD_BASE_URL, PUID and PGID
mkdir -p data/files                # your files go here
docker compose up -d
docker compose exec lite-cloud lite-cloud user add alice
```

Open the address from `LITE_CLOUD_BASE_URL` (by default `http://localhost:8080`)
and sign in.

## The data folder

Everything lives in one host folder, `DATA_DIR` (default `./data`), mounted at
`/data` in the container:

```
data/
├── files/         your files, served as they are
└── .lite-cloud/
    ├── state/     lite-cloud.db: users, app tokens, share links (back this up)
    ├── cache/     thumbnails (safe to delete)
    ├── uploads/   unfinished uploads
    └── trash/     deleted items, kept for LITE_CLOUD_TRASH_DAYS
```

**Keep it as one mount.** Deleting a file and finishing an upload are renames, and a
rename can't cross mount points. Don't mount `files/` and `.lite-cloud/` as two
separate volumes.

**Already have files?** Point `DATA_DIR` at the folder *above* them and name the
folder with your files `files`. For example, files in `/mnt/storage/files` mean
`DATA_DIR=/mnt/storage`; lite-cloud then adds `/mnt/storage/.lite-cloud` next to
them. If your folder has another name, mount the parent and set
`LITE_CLOUD_DATA_ROOT`. For `/mnt/storage/photos`, in `compose.yaml`:

```yaml
    environment:
      LITE_CLOUD_DATA_ROOT: /data/photos
```

`data/files` must exist before the container starts. lite-cloud never creates it,
so a typo can't make it serve an empty folder.

## File ownership

The container runs as `PUID:PGID` from `.env` (default `1000:1000`). Files uploaded
through lite-cloud get that owner, and lite-cloud must be able to write your
existing files. Set both to the owner of your files:

```bash
id -u; id -g                      # your own user
ls -ln /mnt/storage/files         # or whoever owns the files now
```

## Settings

`.env` holds the settings people usually change:

| Variable | Default | What |
|---|---|---|
| `LITE_CLOUD_BASE_URL` | (required) | Public address, used in share links. `https://` also makes cookies Secure. |
| `DATA_DIR` | `./data` | Host folder mounted at `/data` |
| `PUID`, `PGID` | `1000` | User and group the container runs as |
| `LITE_CLOUD_PORT` | `8080` | Port on the host |
| `LITE_CLOUD_TRUSTED_PROXIES` | (empty) | Reverse proxy addresses or CIDRs, comma-separated |
| `LITE_CLOUD_TRASH_DAYS` | `30` | Days deleted items are kept |
| `LITE_CLOUD_WEBDAV` | `true` | WebDAV at `/dav/` |
| `LITE_CLOUD_UPDATE_CHECK` | `true` | Check GitHub daily for a newer release and show it in Settings. Installs nothing. |
| `TZ` | `UTC` | Time zone for logs |

Every key in [`config.example.toml`](../deploy/config.example.toml) has a
`LITE_CLOUD_*` variable: `log_requests` is `LITE_CLOUD_LOG_REQUESTS`, `ffmpeg` is
`LITE_CLOUD_FFMPEG`, and so on. Add them under `environment:` in `compose.yaml`. You
can also mount a config file at `/etc/lite-cloud/config.toml`; environment variables
win over it.

## Behind a reverse proxy

For HTTPS and access from outside, put lite-cloud behind a reverse proxy. Set
`LITE_CLOUD_BASE_URL` to the public `https://` address. Set
`LITE_CLOUD_TRUSTED_PROXIES` to the proxy's address so rate limiting sees real
client IPs. Then either keep the port off the network:

```yaml
    ports:
      - "127.0.0.1:8080:8080"
```

or remove `ports:` and put both containers on a shared Docker network. In that
case, trust the Docker network range, such as `172.16.0.0/12`.
[reverse-proxy.md](reverse-proxy.md) has configurations for Caddy, nginx, Traefik
(Docker labels) and Nginx Proxy Manager.

## Managing users

```bash
docker compose exec lite-cloud lite-cloud user add bob
docker compose exec lite-cloud lite-cloud user list
docker compose exec lite-cloud lite-cloud user passwd bob
docker compose exec lite-cloud lite-cloud user delete bob
```

From a script: `echo "$PW" | docker compose exec -T lite-cloud lite-cloud user add bob`.

## Upgrading

```bash
docker compose pull
docker compose up -d
```

Settings shows when a newer release is out: once a day the server asks GitHub's
release list (`api.github.com`) for the newest version. It sends no data about
your server beyond its version in the User-Agent, and never installs anything.
To turn it off, set `LITE_CLOUD_UPDATE_CHECK=false`.

To pin a version, use a tag such as `ghcr.io/3ig/lite-cloud:0.1.0` instead of
`latest`, or `0.1` to get patch releases only.

## Backups

Back up `DATA_DIR`: your files and `.lite-cloud/state/lite-cloud.db`. The cache,
uploads and trash can be left out. To copy the database consistently while the
container runs, use `sqlite3 data/.lite-cloud/state/lite-cloud.db ".backup backup.db"`
on the host.

## Logs and health

```bash
docker compose logs -f
docker compose ps                  # shows (healthy) once /healthz answers
```

## Building the image yourself

From a checkout of the repository:

```bash
docker build -t lite-cloud .
docker build --build-arg FFMPEG=0 -t lite-cloud:slim .   # without ffmpeg: ~36 MB instead of ~200 MB
```

To use it, replace `image:` in `compose.yaml` with `build: ../..` (relative to
`deploy/docker/`), or with your own tag.

## Without Compose

```bash
docker run -d --name lite-cloud --restart unless-stopped \
  --user 1000:1000 -p 8080:8080 \
  -e LITE_CLOUD_BASE_URL=http://localhost:8080 \
  -v "$PWD/data:/data" \
  ghcr.io/3ig/lite-cloud:latest
docker exec -it lite-cloud lite-cloud user add alice
```

## Troubleshooting

| Symptom | Fix |
|---|---|
| `LITE_CLOUD_BASE_URL ... set LITE_CLOUD_BASE_URL in .env` | Create `.env` next to `compose.yaml` and set it. |
| `data_root /data/files does not exist` | `mkdir -p data/files` (or check `DATA_DIR`). |
| `permission denied` in the logs | `PUID`/`PGID` can't write `DATA_DIR`. Fix the ownership or the IDs. |
| Warning: `trash_dir is on another filesystem` | `files` and `.lite-cloud` are separate mounts. Mount their parent once. |
| Large uploads fail behind a proxy | Raise the proxy's body size limit (see [reverse-proxy.md](reverse-proxy.md)). |
