# Installing lite-cloud on a Linux host

This guide installs lite-cloud as a systemd service on any Linux machine: a
Raspberry Pi, a home server, a VM, an LXC container or a VPS. Debian, Ubuntu,
Fedora, Arch and Alpine-with-systemd all work. lite-cloud is one static binary
with no runtime dependencies, so the distribution doesn't matter.

Prefer containers? See [install-docker.md](install-docker.md).

**Requirements:** Linux on amd64 or arm64, systemd, about 50 MB of RAM idle, and
optionally ffmpeg for video thumbnails.

## How lite-cloud uses the disk

lite-cloud serves one existing folder (`data_root`) and keeps a few folders of its
own:

| Key | Example | What | Safe to delete |
|---|---|---|---|
| `data_root` | `/srv/lite-cloud/files` | **your files**, served as they are | no |
| `upload_dir` | `/srv/lite-cloud/.lite-cloud/uploads` | unfinished uploads (removed after 7 idle days) | yes, aborts uploads |
| `trash_dir` | `/srv/lite-cloud/.lite-cloud/trash` | deleted items (removed after `trash_days`) | yes, empties the trash |
| `state_dir` | `/var/lib/lite-cloud` | `lite-cloud.db`: users, app tokens, share links | no, back it up |
| `cache_dir` | `/var/cache/lite-cloud` | thumbnails | yes |

Keep `upload_dir` and `trash_dir` **on the same filesystem as `data_root`, but
outside it**. Then deleting a file and finishing an upload are instant renames
instead of copies. If your files are on a separate disk mounted at, say,
`/mnt/storage`, use `/mnt/storage/files` for `data_root` and
`/mnt/storage/.lite-cloud/...` for the other two.

This guide uses `/srv/lite-cloud`. Change the paths to suit your system, and keep
`config.toml` and the unit's `ReadWritePaths=` in step with them.

## 1. Get the binary

**From a release (recommended).** Download the archive for your architecture from
the [releases page](https://github.com/3ig/lite-cloud/releases), check it and unpack it:

```bash
VERSION=v0.1.0                       # the latest release
ARCH=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -LO https://github.com/3ig/lite-cloud/releases/download/server-$VERSION/lite-cloud-$VERSION-linux-$ARCH.tar.gz
curl -LO https://github.com/3ig/lite-cloud/releases/download/server-$VERSION/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
tar xzf lite-cloud-$VERSION-linux-$ARCH.tar.gz
cd lite-cloud-$VERSION-linux-$ARCH
sudo install -m 0755 lite-cloud /usr/local/bin/lite-cloud
```

The archive also contains `config.example.toml` and `lite-cloud.service`, which the
next steps use.

**Or build it yourself** with Go (version in [`server/go.mod`](../server/go.mod)). No
Node is needed, because the web UI bundles are committed:

```bash
git clone https://github.com/3ig/lite-cloud.git && cd lite-cloud/server
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o lite-cloud ./cmd/lite-cloud
sudo install -m 0755 lite-cloud /usr/local/bin/lite-cloud
cd ../deploy                         # config.example.toml and lite-cloud.service
```

Run `lite-cloud version` to check that it works.

## 2. Create a service user

```bash
sudo useradd --system --user-group --no-create-home \
  --home-dir /var/lib/lite-cloud --shell /usr/sbin/nologin lite-cloud
```

lite-cloud reads and writes your files as this user. If other programs also write
into `data_root` (Samba, Syncthing, a desktop user), make them all write as the same
user and group; otherwise each one creates files the others can't modify. For
Samba that means `force user = lite-cloud` and `force group = lite-cloud` on the
share. Alternatively, run the service as your own user by changing `User=` and
`Group=` in the unit.

## 3. Create the folders

```bash
sudo install -d -o lite-cloud -g lite-cloud -m 0750 \
  /srv/lite-cloud/files /srv/lite-cloud/.lite-cloud
```

Already have files somewhere? Point `data_root` at that folder instead, and give
the service user access to it:

```bash
sudo chown -R lite-cloud:lite-cloud /path/to/your/files
```

## 4. Configure

```bash
sudo install -d -m 0755 /etc/lite-cloud
sudo install -m 0640 -g lite-cloud config.example.toml /etc/lite-cloud/config.toml
sudoedit /etc/lite-cloud/config.toml
```

At minimum, set:

- `base_url`: the address people will type, such as `https://cloud.example.com`
  behind a reverse proxy, or `http://192.168.1.20:8080` on a home network.
- `data_root`, `upload_dir`, `trash_dir`, if you don't use the paths above.
- `listen`: `:8080` serves on every interface. With a reverse proxy on the same
  machine, use `127.0.0.1:8080` and set `trusted_proxies = ["127.0.0.1", "::1"]`.

Every key is explained in the file. Any key can also be set through an environment
variable (`LITE_CLOUD_BASE_URL`, `LITE_CLOUD_LISTEN`, ...), for example with
`Environment=` lines in the unit.

## 5. Optional: ffmpeg for video thumbnails

Images get thumbnails without it. ffmpeg adds thumbnails for videos, audio covers
and HEIC photos.

```bash
sudo apt install --no-install-recommends ffmpeg      # Debian, Ubuntu
sudo dnf install ffmpeg-free                         # Fedora
```

lite-cloud finds it in `PATH` when it starts. The log line `lite-cloud started ... ffmpeg=...`
shows whether it did.

## 6. Install and start the service

```bash
sudo install -m 0644 lite-cloud.service /etc/systemd/system/
sudoedit /etc/systemd/system/lite-cloud.service   # only if your paths differ (ReadWritePaths=)
sudo systemctl daemon-reload
sudo systemctl enable --now lite-cloud
systemctl status lite-cloud
journalctl -u lite-cloud -f
```

The unit uses systemd's sandboxing. `ReadWritePaths=` must include `data_root`,
`upload_dir` and `trash_dir`. If any of them are missing, writes fail with
"read-only file system". To listen on a port below 1024, uncomment the two
`CAP_NET_BIND_SERVICE` lines.

## 7. Create the first user

```bash
sudo -u lite-cloud lite-cloud user add alice
```

It asks for the password twice. Run it as the service user, so the database stays
owned by that user. Then open `base_url` in a browser and sign in.

Other user commands are `user list`, `user passwd <name>` (also signs that user out
of the web) and `user delete <name>`. From a script, pass the password on stdin:
`echo "$PW" | sudo -u lite-cloud lite-cloud user add alice`.

## 8. Put it on the internet (optional)

To reach lite-cloud from outside your network, put it behind a reverse proxy that
terminates HTTPS. A proxy needs a few settings for large uploads and streaming. See
[reverse-proxy.md](reverse-proxy.md) for Caddy, nginx, Traefik and Nginx Proxy Manager.

## Upgrading

```bash
sudo install -m 0755 lite-cloud /usr/local/bin/lite-cloud   # the new binary
sudo systemctl restart lite-cloud
```

The database is created and updated on start. Read the release notes for any
change to the config file or the unit.

Settings shows when a newer release is out: once a day the server asks GitHub's
release list (`api.github.com`) for the newest version. It sends no data about
your server beyond its version in the User-Agent, and never installs anything.
To turn it off, set `update_check = false` in the config file (or `LITE_CLOUD_UPDATE_CHECK=false`).

## Backups

Back up `data_root` (your files) and `state_dir/lite-cloud.db` (accounts and share
links). The rest can be recreated. To get a consistent copy of the database
without stopping the service:

```bash
sudo -u lite-cloud sqlite3 /var/lib/lite-cloud/lite-cloud.db ".backup /path/to/backup.db"
```

## Uninstalling

```bash
sudo systemctl disable --now lite-cloud
sudo rm /etc/systemd/system/lite-cloud.service /usr/local/bin/lite-cloud
sudo rm -r /etc/lite-cloud /var/lib/lite-cloud /var/cache/lite-cloud /srv/lite-cloud/.lite-cloud
sudo userdel lite-cloud
```

This leaves your files in `data_root` untouched.

## Troubleshooting

| Symptom | Fix |
|---|---|
| `data_root ... does not exist` | Create the folder first. lite-cloud never creates it, so a typo can't make it serve an empty folder. |
| `status=226/NAMESPACE` when starting | systemd's sandbox isn't available (common in unprivileged LXC containers). Enable nesting for the container, or comment out the `Protect*`/`Private*` lines in the unit. |
| `read-only file system` on upload or delete | A path isn't in the unit's `ReadWritePaths=`. |
| `permission denied` on your files | The service user can't write them. Check ownership with `ls -ln`. |
| Warning: `... is on another filesystem than data_root` | Move `upload_dir`/`trash_dir` onto the same disk as `data_root` (see above). |
| `bind: permission denied` | The port is below 1024. Use 8080, or uncomment `CAP_NET_BIND_SERVICE` in the unit. |
| Share links point to the wrong address | Fix `base_url` and restart. Existing links work again at once; their tokens don't change. |
| Large uploads fail behind a proxy | Raise the proxy's body size limit (see [reverse-proxy.md](reverse-proxy.md)). |
