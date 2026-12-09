# Installing lite-cloud (Debian 12)

These steps fit a small unprivileged Debian 12 LXC (512 MB RAM) with the data
disk bind-mounted at `/mnt/datadisk` and the served folder at
`/mnt/datadisk/files`. Adjust paths in `config.toml` for other layouts.

```bash
# 1. Binary (from the GitHub release tarball, or build: see server/README)
install -m 0755 lite-cloud /usr/local/bin/lite-cloud

# 2. Service user. Samba should write as the same user (force user = lite-cloud),
#    so files from SMB and from the app have one owner.
adduser --system --group --no-create-home --home /var/lib/lite-cloud lite-cloud

# 3. Config
install -d -m 0755 /etc/lite-cloud
install -m 0640 -g lite-cloud config.example.toml /etc/lite-cloud/config.toml
$EDITOR /etc/lite-cloud/config.toml

# 4. Upload and trash dirs on the data disk, outside the served folder
install -d -o lite-cloud -g lite-cloud -m 0750 /mnt/datadisk/.lite-cloud \
  /mnt/datadisk/.lite-cloud/uploads /mnt/datadisk/.lite-cloud/trash
chown -R lite-cloud:lite-cloud /mnt/datadisk/files   # if not done already

# 5. Optional: ffmpeg for video thumbnails (~100 MB of packages)
apt install --no-install-recommends ffmpeg

# 6. Service
install -m 0644 lite-cloud.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now lite-cloud
journalctl -u lite-cloud -f

# 7. First user (the state dir must belong to the service user, so run as it)
sudo -u lite-cloud lite-cloud -config /etc/lite-cloud/config.toml user add alice
```

`user add` and `user passwd` ask for the password on the terminal; from a script,
pipe it on stdin. Other commands: `user list`, `user delete <name>`.

## Reverse proxy (Nginx Proxy Manager)

The proxy host forwards `https://cloud.example.com` to `http://<lxc-ip>:80`; TLS
ends at NPM. In the proxy host's *Advanced* tab:

```nginx
client_max_body_size 80m;      # upload chunks are 32 MB (server max 64 MB)
proxy_request_buffering off;   # stream chunks straight through
proxy_buffering off;           # stream downloads and search results
proxy_read_timeout 1h;
proxy_send_timeout 1h;
```

Turn on *Force SSL*. Put NPM's address in `trusted_proxies` so rate limiting sees
real client addresses.

## Files on disk

| Path | What | Safe to delete |
|---|---|---|
| `/var/lib/lite-cloud/lite-cloud.db` | users, app tokens, share links | no (back it up) |
| `/var/cache/lite-cloud/` | thumbnails | yes |
| `/mnt/datadisk/.lite-cloud/uploads/` | unfinished uploads (removed after 7 days idle) | yes, aborts uploads |
| `/mnt/datadisk/.lite-cloud/trash/` | deleted items (removed after `trash_days`) | yes, empties trash |
