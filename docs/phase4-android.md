# Phase 4: the lite-cloud Android app

A plan for the native Android client in `android/`. It talks only to the server's
REST API, described in [`api.md`](api.md), which is the source of truth for every
endpoint, header and error code mentioned here.

## Goal

Your own Android app for your own lite-cloud server, released on GitHub. It covers
the same ground the web UI does on a phone, done properly as a native app:

- browse the files
- view documents, photos, video and music
- upload and manage files
- create and manage public share links
- work on the LAN and from outside home (e.g. `https://cloud.example.com`)

**Out of scope:** photo or camera sync, desktop-style folder sync and offline
mirroring. The server keeps no file index, so the app always lists folders live.

## Server facts the app relies on

| Topic | Detail (see `api.md`) |
|---|---|
| Discovery | `GET /api/info` without auth: name, version, `chunk_size` (32 MiB), `max_chunk_size` (64 MiB), `trash_days`, `video_thumbnails`, `webdav` |
| Login | `POST /api/auth/token` with username and password returns a long-lived, revocable **Bearer token**. Bearer requests don't need the `X-LC-CSRF` header. A `401` means send the user back to login |
| Rate limit | 10 failed logins in 15 minutes per IP (50 per username from any IP) gives `429`. Show the wait time; don't retry automatically |
| Requests | JSON bodies need `Content-Type: application/json`, or the server answers `415` |
| Listing | `GET /api/fs/list?path=`. Entries have `name`, `path`, `type`, `size`, `mtime`, `thumb` |
| Download | `GET /api/fs/download?path=` supports Range, HEAD and ETag. `inline=1` for viewing |
| Thumbnails | `GET /api/fs/thumb?path=&size=`. Video and audio thumbnails only when the server has ffmpeg (`video_thumbnails`) |
| Search | `GET /api/fs/search?path=&q=&limit=` streams NDJSON: one `{"entry":…}` per line, then `{"done":true,…}` |
| Changes | `mkdir`, `move` (also rename) and `delete` (to trash) under `/api/fs/`, all `POST` with JSON |
| Uploads | `POST /api/uploads` → `PUT /api/uploads/{id}` with `Upload-Offset` (optionally `Upload-Checksum-SHA256`) → finished automatically with the last byte. `GET /api/uploads/{id}` returns the offset to resume. `409 offset_mismatch` carries the real offset |
| Trash | List, restore, delete for good, empty |
| Share links | `POST`/`GET`/`DELETE /api/shares`. Public URL `<base_url>/s/<token>`. Optional expiry and password. Can't be edited: revoke and create again |
| Errors | JSON `{"error": {"code": "<code>", "message": "…"}}`, sometimes with extra fields next to `error` (for example `upload`). Branch on `code`. The codes are listed in `api.md` under "Error codes" |

## Tech stack

- Kotlin, Jetpack Compose (Material 3), single activity, Navigation Compose
- minSdk 26, targetSdk at the latest stable version
- OkHttp + kotlinx.serialization for the API (a small hand-written client is enough; Retrofit is optional)
- Coil 3 for images and thumbnails, with an OkHttp client that adds the Bearer header
- Media3 ExoPlayer and `MediaSessionService` for video and music
- Android `PdfRenderer` for PDFs
- WorkManager for uploads and downloads
- DataStore, with the token encrypted by a key in the Android Keystore
- Hilt or plain manual DI (the app is small; manual DI keeps it simple)

## Features

### Login and servers
- First screen: server URL, username, password. Check the URL with `GET /api/info` before logging in, and show the server's name and version.
- Store the token as described above. Logging out revokes the token on the server (`POST /api/auth/logout` with the Bearer token) and clears it locally. At start-up, `GET /api/me` checks that the stored token still works.
- Any `401` returns to login with a short message. One server only (see Decisions).

### Browse
- List and grid views, sorting by name, date and size, folders first, breadcrumbs, pull to refresh.
- Thumbnails where `thumb` is set, file-type icons otherwise.
- Search inside the current folder, reading the NDJSON stream as results arrive and cancelling when the query changes.
- Multi-select for move, delete and download.

### View
- **Photos:** full screen with pinch-zoom and swipe between images in the same folder. Use a large thumbnail first, then the full image.
- **Video:** ExoPlayer streams from `download?inline=1` with the Bearer header, so seeking uses Range requests.
- **Music:** a queue built from the folder's audio files, background playback with a `MediaSessionService`, and lock-screen and notification controls.
- **PDF:** download to the cache, render pages with `PdfRenderer`.
- **Text and code:** a simple read-only viewer for small text files.
- **Everything else:** download to the cache and open it with an installed app through `FileProvider` (`ACTION_VIEW`).

### Manage
- **Upload** from the system picker (`ACTION_OPEN_DOCUMENT`, multiple files). Chunks of `chunk_size` bytes, sent by a WorkManager job so uploads survive leaving the app, with a progress notification. Resume after a network drop or app restart with `GET /api/uploads/{id}`. Send `mtime` from the file's metadata when available.
- **Download** to the device's Downloads folder (MediaStore) with progress.
- New folder, rename, move (folder picker dialog), delete (to trash), and a trash screen to restore or delete for good.

### Share links
- Create a link for a file or folder, with optional expiry and password, then open the Android share sheet with the URL.
- A screen listing your links, with copy, share and revoke.

### Settings
- Account (who's logged in, change password), app tokens (list and revoke), theme (system, light, dark), view preferences, and cache size with a clear button.

## Project layout (suggested)

```
android/
  app/src/main/java/ig3/litecloud/
    data/api/        API client, DTOs, error mapping
    data/auth/       token storage, session
    data/work/       upload and download workers
    ui/login/  ui/browse/  ui/viewer/  ui/player/  ui/shares/  ui/settings/
    media/           MediaSessionService for music
  app/build.gradle.kts
  gradle/libs.versions.toml
```

## Testing

- Unit tests for the API client against MockWebServer: auth, `401` handling, NDJSON search, and the upload state machine (offset mismatch, resume, checksum mismatch, `upload_done`).
- A Compose UI test for login and browsing against a fake API.
- Manual end-to-end on a real phone, both on Wi-Fi to the server's LAN address and on mobile data through its public HTTPS address: log in, browse, open a photo, a PDF, a video (seek works) and an MP3 (keeps playing with the screen off), upload a 300 MB file in the background and resume it after switching networks, create a share link and open it in a browser without logging in.

## Release on GitHub

- A GitHub Actions workflow builds a signed release APK (and optionally an AAB) on tags named **`v*`**. Server releases already use `server-v*` tags, so the two don't collide.
- The signing keystore is created by you and stored as GitHub Secrets (keystore as base64, store password, key alias, key password). It is never committed.
- The APK is attached to the GitHub Release. `versionName` comes from the tag and `versionCode` from the run number.
- A CI workflow builds and runs the unit tests on every push that touches `android/`.

## Decisions (settled 2026-12-09)

| Question | Decision |
|---|---|
| Package id | **`ig3.litecloud`** (`applicationId` and Kotlin package). `3ig.litecloud` was the first choice, but Android requires every segment to start with a letter. |
| App name | **lite-cloud** |
| Server accounts | **One server.** LAN versus outside home is handled by the URL entered at login, which can be changed in Settings (this logs out). No multi-account support. |
| Server changes first? | **No.** The app starts against the API as it is in server 0.1. A list ETag or thumbnail size list can be added later if the app needs them. |
| Build order | **Foundation first**, then features in steps (see below). |

Still open, not blocking the foundation:

- The app icon.
- Whether to also publish on F-Droid later (that rules out some proprietary dependencies, which this stack already avoids).

## Build order

1. **Foundation:** Gradle project, API client with MockWebServer tests, encrypted
   token storage, login screen, browse screen with thumbnails, and the Android CI
   workflow.
2. **Viewers:** photos, video, music (with `MediaSessionService`), PDF, text, open-with.
3. **Manage:** uploads and downloads with WorkManager, mkdir, rename, move, delete, trash.
4. **Share links** and **Settings.**
5. **Release workflow** with a signed APK on `v*` tags.

## Toolchain (checked 2026-12-09)

Latest stable versions at the time of writing; re-check when starting.

| Tool | Version |
|---|---|
| Android Gradle Plugin | 9.5.3 |
| Kotlin | 2.5.0 |
| Compose BOM | 2026.12.00 |
| Gradle (local install) | 9.8.2 |
| JDK for the build | 17 (Homebrew `openjdk@17`; the default `java` on this Mac is 1.8 and too old) |
| Android SDK (local) | platform `android-35`, build-tools 34.0.0 and 35.0.0. Install the newest platform for `targetSdk` with `sdkmanager`. |
