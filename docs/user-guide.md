# User guide

How to use lite-cloud day to day. You need the address of your server and an account;
whoever runs the server creates it for you ([how](#for-the-person-running-the-server)).

- [Finding your way around](#finding-your-way-around)
- [Uploading](#uploading)
- [Viewing and downloading](#viewing-and-downloading)
- [Renaming, moving and deleting](#renaming-moving-and-deleting)
- [Sharing](#sharing)
- [Settings](#settings)
- [Keyboard shortcuts](#keyboard-shortcuts)
- [Common questions](#common-questions)

> **Everyone with an account sees the same files** and can change or delete any of them.
> There are no private folders.

## Finding your way around

Click a folder to open it, and use the path at the top to go back up. The buttons on the
right switch between a list and a grid, and change the sort order. Hidden files (names
starting with a dot) are left out; the sort menu can show them.

**Search** looks for names in the folder you're in and everything below it, so start from
*Files* to search everywhere. Type several words to find names that contain all of them.
It doesn't look inside files.

**Storage**, at the bottom of the sidebar, shows how full the server's disk is. It counts
everything on that disk, including the trash and files that aren't in lite-cloud.

## Uploading

Drag files or folders from your computer onto the window. They go into the folder you're
looking at, unless you drop them on a particular folder. Hold them over a folder for a
second and it opens, so you can go deeper before letting go.

You can also click **Upload**. The arrow next to it uploads a whole folder.

![Upload progress](images/uploads.webp)

- **If a file with that name exists,** you choose between *Replace* and *Skip*, once or for
  all of them. A replaced file does not go to the trash.
- **If the connection drops,** the upload waits and carries on by itself.
- **If you close the page,** uploads stop. Upload the same file to the same folder again
  within 7 days and it continues where it stopped.

## Viewing and downloading

Click a file to open it. Photos, videos, music, PDFs and text open right there; for other
types you get a download button. Use the arrow keys, or swipe on a phone, to go to the next
file in the folder.

Music continues with the next track in the folder when one ends.

To download, choose **Download** from a file's **⋮** menu. A folder downloads as a zip.

## Renaming, moving and deleting

Everything you can do with a file or folder is in its **⋮** menu. On a computer you can
right-click it instead.

![The menu for a file](images/menu.webp)

**Deleted files go to the trash** and stay there for 30 days, unless your server is set up
differently. Open **Trash** to restore one to where it was, or to delete it for good. Files
in the trash still take up space.

## Sharing

Choose **Share link…** from the **⋮** menu to let someone without an account see a file or
folder.

![Creating a share link](images/share-dialog.webp)

1. Choose when the link should stop working. The default is 7 days.
2. Add a password if you like. Send it separately from the link.
3. Click **Create link**. The link is copied, ready to paste.

Anyone who has the link can view and download, but not change anything. For a folder that
includes everything inside it, also files you add later. They see this:

![A shared folder](images/share-page.webp)

In a chat app, the link shows the name and a small picture of what you shared. With a
password it only says that the link is protected.

**Share links** in the sidebar lists the links you've made and how often each was
downloaded. **Revoke** stops one immediately.

A link points to a place, not to a particular file. If you move or rename the item, the
link stops working. If you later put something else with the same name there, the link
shows that instead.

## Settings

![Settings](images/settings.webp)

- **Appearance**: light, dark, or the same as your device. Only affects this browser.
- **Name and colour**: what the server is called and its main colour. This changes it
  for everyone, including on shared pages.
- **Updates**: shows when a newer version of lite-cloud is available.
- **Change password**: at least 8 characters. You're signed out of every browser; app tokens
  keep working.
- **App tokens**: separate passwords for apps and scripts. Make one per app, so you can
  revoke one without disturbing the others. A token is shown only once.
- **WebDAV**: the address for [opening your files on a computer](webdav.md).

## Keyboard shortcuts

| Key | |
|---|---|
| `/` | Search |
| `Enter` | Open the selected file or folder |
| `F2` | Rename it |
| `Delete` | Move it to the trash |
| `←` `→` | Previous or next file in the viewer |
| `Esc` | Close the viewer, a menu or a dialog |

Use `Tab` to select a file or folder.

## Common questions

**I forgot my password.** Ask the person who runs the server to set a new one.

**It says there were too many attempts.** After 10 wrong passwords, sign-in from your
address is paused for up to 15 minutes. Wait and try again.

**A video doesn't play.** The browser has to support its format, and lite-cloud doesn't
convert videos. MP4 with H.264 works everywhere. Otherwise, download it.

**Videos or HEIC photos have no thumbnail.** The server needs ffmpeg for those. The Docker
image includes it.

**I put files in the folder without lite-cloud. Where are they?** They show up the next time
you open that folder.

## For the person running the server

Accounts are managed on the command line, not in the web interface:

```bash
lite-cloud user add bob          # create an account
lite-cloud user passwd bob       # set a new password
lite-cloud user list
lite-cloud user delete bob
```

With Docker, put `docker compose exec lite-cloud` in front. On a Linux host, use
`sudo -u lite-cloud`. The install guides cover [Docker](install-docker.md) and
[Linux](install-host.md) in full.
