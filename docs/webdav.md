# WebDAV

With WebDAV you can open your lite-cloud files in your computer's file manager, or connect
apps that support it.

| | |
|---|---|
| **Address** | `https://cloud.example.com/dav/` (yours is under **Settings → WebDAV**) |
| **Username** | your lite-cloud username |
| **Password** | an app token (recommended) or your password |

**Use an app token.** Create one under **Settings → App tokens** for each computer or app.
You can revoke it without changing your password.

Two things to know:

- Deleting over WebDAV moves files to lite-cloud's trash. **Overwriting does not**: the old
  version is gone.
- WebDAV uploads can't resume. For very large files on a poor connection, use the web
  interface.

## macOS

In Finder, choose **Go → Connect to Server** (`⌘K`), enter the address and click **Connect**.
Then sign in as a registered user.

## Windows

In File Explorer, open **This PC**, choose **Map network drive**, and enter the address as
the folder. Tick **Connect using different credentials**.

- Windows needs an `https://` address. It refuses to send a password over plain `http://`
  by default.
- Windows won't download files over 50 MB this way unless you raise its limit. For large
  files, use the web interface or rclone.

## Linux

In GNOME Files, choose **Other Locations** and connect to `davs://cloud.example.com/dav/`. In
KDE's Dolphin, open `webdavs://cloud.example.com/dav/`. For a server with plain `http://`, use
`dav://` or `webdav://`.

To mount it from the command line, install `davfs2`:

```bash
sudo mkdir -p /mnt/cloud
sudo mount -t davfs https://cloud.example.com/dav/ /mnt/cloud
```

## rclone

[rclone](https://rclone.org) copies and syncs folders from the command line on any system.
Set it up once:

```bash
rclone config create cloud webdav url=https://cloud.example.com/dav/ vendor=other user=alice pass=YOUR_APP_TOKEN --obscure
```

Then, for example, copy a folder to lite-cloud:

```bash
rclone copy ~/Pictures cloud:Photos --progress
```

`rclone copy` never deletes anything at the destination. `rclone sync` does, so try it with
`--dry-run` first.

## If it doesn't work

| Symptom | Try |
|---|---|
| It keeps asking for the password | Check the username, and that the whole token was copied. After 10 failures, wait 15 minutes. |
| Large uploads fail | The reverse proxy limits the upload size. See [reverse-proxy.md](reverse-proxy.md). |
| Not found (404) | Check that the address ends in `/dav/`, and that WebDAV isn't turned off on the server (`webdav = false`). |
| The address in a browser shows an error | That's normal: `/dav/` is for apps. Use the web interface in the browser. |
