# lite-cloud on your phone

lite-cloud's website is made for phones, and you can install it so that it works like an
app: its own icon, its own window, no address bar. There's nothing to download from an app
store.

## Install it

Your server needs an `https://` address for this
([how to set that up](reverse-proxy.md)).

**Android (Chrome):** open your lite-cloud address, tap the browser's **⋮** menu, then
**Add to Home screen** or **Install app**.

**iPhone and iPad (Safari):** open your lite-cloud address, tap **Share**, then **Add to
Home Screen**.

The icon carries the name your server was given in Settings.

<p>
  <img src="images/phone-files.webp" width="32%" alt="Photos in a grid">
  <img src="images/phone-menu.webp" width="32%" alt="The menu for a file">
  <img src="images/phone-music.webp" width="32%" alt="Playing music">
</p>

## Send files to it from other apps (Android)

Once it's installed, lite-cloud appears in Android's share menu:

1. In your gallery or any other app, select the files and tap **Share**.
2. Choose lite-cloud.
3. Pick a folder and tap **Upload here**.

It isn't in the menu? Wait a minute after installing, or remove the icon and install it again.
iPhones don't offer this for web apps. There, open lite-cloud and tap **Upload**.

Keep lite-cloud open while it uploads: phones pause websites in the background. An
interrupted upload continues when you upload the same file to the same folder again.

## Back up your photos automatically

A website can't watch your camera folder. An app that uploads over WebDAV can, for example
FolderSync (Android) or PhotoSync (Android and iPhone):

1. In lite-cloud, open **Settings → App tokens** and create a token named after your phone.
2. In the app, add a **WebDAV** account:
   - Address: `https://cloud.example.com/dav/` (yours is under **Settings → WebDAV**)
   - Username: your lite-cloud username
   - Password: the token
3. Set it to copy your camera folder to a folder in lite-cloud, in one direction only: from
   the phone to the server. With two-way sync, deleting a photo in one place deletes it in
   the other.

If you lose the phone, revoke its token in Settings.

## Play music, also in the car

Open a track and the rest of the folder follows. The buttons on the lock screen, on a
headset or in the car (Android Auto, Bluetooth) play, pause, and go to the next or previous
track. *Previous* first goes back to the start of the track.

Tracks play in the order they're listed, so number them (`01 …`, `02 …`) to keep an
album in order. Music streams from your server, so it needs a connection.
